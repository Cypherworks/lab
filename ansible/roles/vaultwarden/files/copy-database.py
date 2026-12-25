#!/usr/bin/env python3
"""Copy a Vaultwarden database from SQLite to PostgreSQL, or back again.

Use it to move a vault onto PostgreSQL, and to undo that move without losing
what was saved since. Vaultwarden has no supported way to do either.

Both databases must already hold the same Vaultwarden version's tables, so let
that version start once on an empty target first. Stop every Vaultwarden that
uses the target, and the source's as well when it's the real move.

It's all or nothing. The rows go in as one transaction, and before it commits
every row is read back and compared with the source. If anything differs or
fails, the target is left as it was. Errors name tables and columns, never the
values in them.

PostgreSQL's address and login come from libpq's own variables: PGHOST, PGPORT,
PGDATABASE, PGUSER, PGPASSFILE, PGSSLMODE and PGSSLROOTCERT.

    copy-database.py --to postgres --sqlite /data/db.sqlite3
    copy-database.py --to sqlite --sqlite /data/db.sqlite3 --replace
"""
import argparse
import graphlib
import sqlite3
import sys
import time
from collections import Counter
from datetime import datetime
from urllib.parse import quote

import psycopg2
import psycopg2.extras
from psycopg2 import sql

MIGRATIONS = "__diesel_schema_migrations"
APP_STOP_SECONDS = 15


class CopyError(Exception):
    """Something the operator has to fix; the target hasn't changed."""


def expect(kind):
    def check(value):
        if type(value) is not kind:
            raise ValueError
        return value
    return check


def flag(value):
    if type(value) is not int or value not in (0, 1):
        raise ValueError
    return bool(value)


def moment(value):
    """SQLite keeps up to nanoseconds; PostgreSQL and the clients, microseconds."""
    whole, _, fraction = expect(str)(value).replace("T", " ").partition(".")
    if fraction and not fraction.isdigit():
        raise ValueError
    return datetime.strptime(whole, "%Y-%m-%d %H:%M:%S").replace(microsecond=int(fraction[:6].ljust(6, "0")))


# How SQLite holds each PostgreSQL type. Any other type stops the copy.
FROM_SQLITE = {
    "integer": expect(int),
    "bigint": expect(int),
    "text": expect(str),
    "character varying": expect(str),
    "character": expect(str),
    "bytea": expect(bytes),
    "boolean": flag,
    "timestamp without time zone": moment,
}


def to_sqlite(value):
    if isinstance(value, bool):
        return int(value)
    if isinstance(value, datetime):
        return value.isoformat(sep=" ")
    return value


class Sqlite:
    name = "SQLite"

    def __init__(self, path, writable):
        mode = "rw" if writable else "ro"
        self.db = sqlite3.connect(f"file:{quote(path)}?mode={mode}", uri=True, isolation_level=None, timeout=5)
        self.db.execute("BEGIN EXCLUSIVE" if writable else "BEGIN")

    def tables(self):
        names = [row[0] for row in self.db.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")]
        return {name: {row[1]: row[2] for row in self.db.execute(f'PRAGMA table_info("{name}")')} for name in names}

    def read(self, table, types):
        columns = ", ".join(f'"{column}"' for column in types)
        readers = [(column, FROM_SQLITE[kind]) for column, kind in types.items()]
        rows = []
        for row in self.db.execute(f'SELECT {columns} FROM "{table}"'):
            values = []
            for (column, reader), value in zip(readers, row):
                try:
                    values.append(None if value is None else reader(value))
                except ValueError:
                    raise CopyError(f"{table}.{column} holds a value that isn't a {types[column]}") from None
            rows.append(tuple(values))
        return rows

    def empty(self, tables):
        for table in tables:
            self.db.execute(f'DELETE FROM "{table}"')

    def write(self, table, columns, rows):
        names = ", ".join(f'"{column}"' for column in columns)
        marks = ", ".join("?" * len(columns))
        self.db.executemany(f'INSERT INTO "{table}" ({names}) VALUES ({marks})',
                            [tuple(to_sqlite(value) for value in row) for row in rows])

    def commit(self):
        self.db.execute("COMMIT")


class Postgres:
    name = "PostgreSQL"

    def __init__(self, writable):
        self.db = psycopg2.connect("")
        self.db.set_session(isolation_level="REPEATABLE READ", readonly=not writable)
        self.cursor = self.db.cursor()

    def rows(self, query, values=None):
        self.cursor.execute(query, values)
        return self.cursor.fetchall()

    def wait_until_unused(self):
        """A stopped app's connections can take a moment to go."""
        deadline = time.monotonic() + APP_STOP_SECONDS
        while self.rows("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()"
                        " AND usename = current_user AND pid <> pg_backend_pid()")[0][0]:
            self.db.rollback()
            if time.monotonic() > deadline:
                raise CopyError("something is still connected to the PostgreSQL database; stop every Vaultwarden on it")
            time.sleep(1)
        self.db.rollback()

    def tables(self):
        found = {}
        for table, column, kind in self.rows(
                "SELECT c.table_name, c.column_name, c.data_type FROM information_schema.columns c"
                " JOIN information_schema.tables t USING (table_schema, table_name)"
                " WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE'"
                " ORDER BY c.table_name, c.ordinal_position"):
            found.setdefault(table, {})[column] = kind
        return found

    def parents_first(self, tables):
        needs = {table: set() for table in tables}
        for child, parent in self.rows(
                "SELECT child.relname, parent.relname FROM pg_constraint k"
                " JOIN pg_class child ON child.oid = k.conrelid JOIN pg_class parent ON parent.oid = k.confrelid"
                " WHERE k.contype = 'f' AND k.connamespace = 'public'::regnamespace"):
            needs[child].add(parent)
        return list(graphlib.TopologicalSorter(needs).static_order())

    def read(self, table, types):
        query = sql.SQL("SELECT {} FROM {}").format(
            sql.SQL(", ").join(map(sql.Identifier, types)), sql.Identifier(table))
        return [tuple(bytes(value) if isinstance(value, memoryview) else value for value in row)
                for row in self.rows(query)]

    def empty(self, tables):
        self.cursor.execute(sql.SQL("TRUNCATE {}").format(sql.SQL(", ").join(map(sql.Identifier, tables))))

    def write(self, table, columns, rows):
        query = sql.SQL("INSERT INTO {} ({}) VALUES %s").format(
            sql.Identifier(table), sql.SQL(", ").join(map(sql.Identifier, columns)))
        psycopg2.extras.execute_values(self.cursor, query.as_string(self.cursor), rows)

    def commit(self):
        self.db.commit()


def vault_tables(source, target):
    """The tables both sides share, or an error saying how they differ."""
    ours, theirs = source.tables(), target.tables()
    for side, tables in ((source, ours), (target, theirs)):
        if MIGRATIONS not in tables:
            raise CopyError(f"{side.name} has no Vaultwarden tables; start Vaultwarden on it once first")
    if differ := sorted(name for name in ours.keys() | theirs.keys()
                        if set(ours.get(name, ())) != set(theirs.get(name, ()))):
        raise CopyError(f"the two sides' tables differ, so they're from different versions: {', '.join(differ)}")
    return sorted(ours.keys() - {MIGRATIONS})


def copy(source, target, postgres, replace):
    tables = vault_tables(source, target)
    types = {name: kinds for name, kinds in postgres.tables().items() if name in tables}
    if unknown := sorted({kind for kinds in types.values() for kind in kinds.values()} - FROM_SQLITE.keys()):
        raise CopyError(f"no rule for copying these PostgreSQL types: {', '.join(unknown)}")

    held = [table for table in tables if target.read(table, types[table])]
    if held and not replace:
        raise CopyError(f"{target.name} already holds a vault (rows in {', '.join(held)}); --replace overwrites it")
    target.empty(tables)

    total = 0
    for table in postgres.parents_first(tables):
        rows = source.read(table, types[table])
        if rows:
            try:
                target.write(table, list(types[table]), rows)
            except ValueError:
                raise CopyError(f"{table} holds text {target.name} can't store") from None
        if Counter(target.read(table, types[table])) != Counter(rows):
            raise CopyError(f"{table} read back differently from {target.name}")
        total += len(rows)
    if not total:
        raise CopyError(f"{source.name} holds no rows at all; is it the right database?")
    target.commit()
    print(f"copied {total} rows in {len(tables)} tables from {source.name} to {target.name};"
          " every row read back the same")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--to", choices=["postgres", "sqlite"], required=True, help="which side to write")
    parser.add_argument("--sqlite", required=True, metavar="PATH", help="the SQLite file; it must exist")
    parser.add_argument("--replace", action="store_true", help="overwrite a target that already holds a vault")
    args = parser.parse_args()
    try:
        postgres = Postgres(writable=args.to == "postgres")
        postgres.wait_until_unused()
        sqlite = Sqlite(args.sqlite, writable=args.to == "sqlite")
        source, target = (sqlite, postgres) if args.to == "postgres" else (postgres, sqlite)
        copy(source, target, postgres, args.replace)
    except CopyError as error:
        sys.exit(f"nothing was copied: {error}")
    except psycopg2.Error as error:
        # The full text can quote a row, so print only the summary line.
        sys.exit(f"nothing was copied: PostgreSQL: {error.diag.message_primary or str(error).strip()}")
    except sqlite3.Error as error:
        sys.exit(f"nothing was copied: SQLite: {error}")


if __name__ == "__main__":
    main()
