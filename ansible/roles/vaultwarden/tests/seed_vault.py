#!/usr/bin/env python3
"""Fill every table of an empty Vaultwarden SQLite file with test rows.

copy_database.yml and postgres_failover.yml copy this vault. Row 1 of each
table sets every column and row 2 leaves out what may be NULL. The values are
the ones a careless copy would spoil: quotes, a percent sign, accents, bytes
that aren't text, both booleans, and times with and without nanoseconds. Rows
share one id per number, so every foreign key has its parent.

    seed_vault.py /data/db.sqlite3
"""
import sqlite3
import sys

IDS = {"id", "request_device_identifier", "response_device_id"}


def value(number, column, kind):
    kind = kind.upper()
    if "uuid" in column or column in IDS:
        return f"{number:08d}-0000-4000-8000-000000000000"
    if "BOOL" in kind:
        return number % 2
    if "INT" in kind:
        return 2**40 + number if "BIG" in kind else number
    if "BLOB" in kind or "BINARY" in kind:
        return bytes([0, 255, 39, 92, number])
    if "DATE" in kind or "TIME" in kind:
        return "2026-12-25 16:19:04" + (".123456789" if number == 1 else "")
    return f"é'\"%s\\ {number}"


def main():
    db = sqlite3.connect(sys.argv[1])
    tables = [row[0] for row in db.execute(
        "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '\\_\\_%' ESCAPE '\\'")]
    for table in tables:
        columns = list(db.execute(f'PRAGMA table_info("{table}")'))
        for number in (1, 2):
            row = [None if number == 2 and not required and not key else value(number, name, kind)
                   for _, name, kind, required, _, key in columns]
            db.execute(f'INSERT INTO "{table}" VALUES ({", ".join("?" * len(row))})', row)
    db.commit()
    print(f"seeded {2 * len(tables)} rows in {len(tables)} tables")


if __name__ == "__main__":
    main()
