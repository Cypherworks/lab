# vaultwarden

Runs Vaultwarden (Bitwarden-compatible password manager) via docker compose, on SQLite or, for more than one host, a PostgreSQL cluster.

Part of the [`lab`](https://github.com/Cypherworks/lab) mechanism library: a generic, parameterised role. Supply site data (IPs, secrets, hostnames) from your inventory and SOPS, not from the role.

## Requirements

- `community.docker` collection.
- A container/host the `docker` role can install Docker Engine and Compose v2 onto.
- `vaultwarden_domain` set, and `vaultwarden_admin_token` supplied from SOPS if the admin panel is wanted.
- Root via `become`.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `vaultwarden_compose_dir` | `/opt/vaultwarden` | Host directory for the compose file and `vaultwarden.env`. The `/data` volume, with the SQLite database if that's in use, is the named Docker volume `vaultwardendata`, not here. |
| `vaultwarden_image` | `vaultwarden/server:1.38.0` | Pinned container image. Confirm the registry tag exists before apply. |
| `vaultwarden_http_port` | `8080` | Host port mapped to the container's HTTP (`:80`); Caddy reverse-proxies to this and carries the websocket upgrade for live sync. |
| `vaultwarden_domain` | `""` | Public URL Caddy serves it on. Required for WebAuthn/2FA, attachments, and links. Set by the deploy. |
| `vaultwarden_db_hosts` | `[]` | PostgreSQL servers, as a list of addresses each named in its server's certificate. The app uses whichever takes writes, so list every member of a cluster. Empty keeps SQLite. |
| `vaultwarden_db_port` | `5432` | The servers' port. |
| `vaultwarden_db_name` | `vaultwarden` | The database, which must exist. Vaultwarden makes its own tables. |
| `vaultwarden_db_user` | `vaultwarden` | The database's owner. |
| `vaultwarden_db_password` | `""` | Secret, from SOPS. Required with `vaultwarden_db_hosts`. Written to `vaultwarden_compose_dir` as `database_url`, mode `0600`, and mounted as a Compose secret. |
| `vaultwarden_db_ca_cert` | `""` | The PEM CA certificate the servers are verified against. Required with `vaultwarden_db_hosts`. |
| `vaultwarden_rsa_key` | `""` | The PEM private key that signs login tokens, from SOPS. Written to `vaultwarden_compose_dir` as `rsa_key.pem`, mode `0600`, and mounted as a Compose secret. Empty leaves Vaultwarden to make its own in the `/data` volume. A changed key signs every client out, and several hosts need the same one. |
| `vaultwarden_file_uploads` | `true` | Whether file attachments and file Sends are accepted. `false` sets all three of Vaultwarden's upload limits to 0; text Sends still work. |
| `vaultwarden_signups_allowed` | `false` | Whether public signups are open. Off by default. |
| `vaultwarden_signups_domains_whitelist` | `""` | Comma-separated email domains signups are restricted to (rendered as `SIGNUPS_DOMAINS_WHITELIST`). Empty means no restriction. |
| `vaultwarden_admin_token` | `""` | Admin panel token, an argon2 PHC string from SOPS. Generate with `docker run --rm -it vaultwarden/server /vaultwarden hash`. Empty disables the admin panel entirely. |
| `vaultwarden_logging_driver` | `journald` | The container's Docker logging driver. journald puts Vaultwarden's log, failed sign-ins included (`Username or password is incorrect. Try again. IP: … Username: …`), where the host's log shipper reads it. |

## Dependencies

- `docker` role (meta dependency) — installs Docker Engine and Compose v2.

## What it does

Creates `vaultwarden_compose_dir`, renders the env file (config plus the admin token, mode `0600`) and the compose file, then brings the stack up with `docker_compose_v2` and waits for `/alive`, which needs the database open. By default data lives in SQLite in the `/data` volume, so the service is self-contained with the fewest possible dependencies.

With `vaultwarden_db_hosts` set it lives in PostgreSQL. The connection string names every host with `target_session_attrs=read-write` and `sslmode=verify-full`, so the app finds the new leader after a failover by itself, and gives up on a host that vanished after 15 seconds.

A changed env, compose, signing key or database login recreates the container once per run, so nothing interrupts a new version's database migrations.

## Example

```yaml
- hosts: vaultwarden_host
  roles:
    - role: vaultwarden
      vars:
        vaultwarden_domain: "https://vault.example.com"
        vaultwarden_admin_token: "{{ vault_vaultwarden_admin_token }}"
```

Open signups for a single registration, then set it back to `false`:

```yaml
        vaultwarden_signups_allowed: true
```

Two hosts on one PostgreSQL cluster. A new version changes the tables as it starts, so stop every host before any of them upgrades, then start them one at a time:

```yaml
- hosts: vaultwarden_hosts
  tasks:
    - ansible.builtin.include_role:
        name: vaultwarden
        tasks_from: stop_before_upgrade

- hosts: vaultwarden_hosts
  serial: 1
  roles:
    - role: vaultwarden
      vars:
        vaultwarden_domain: "https://vault.example.com"
        vaultwarden_rsa_key: "{{ vault_vaultwarden_rsa_key }}"
        vaultwarden_file_uploads: false
        vaultwarden_db_hosts: [192.0.2.11, 192.0.2.12]
        vaultwarden_db_password: "{{ vault_vaultwarden_db_password }}"
        vaultwarden_db_ca_cert: "{{ internal_ca_pem }}"
```

## Moving a vault between SQLite and PostgreSQL

`tasks_from: copy_database` copies a whole vault either way, as one transaction that reads every row back and compares it before it commits. Run it on the host with the SQLite file, with the `vaultwarden_db_*` variables set and:

- `vaultwarden_copy_to`: `postgres` or `sqlite`.
- `vaultwarden_copy_sqlite`: the SQLite file's path on that host. It must exist.
- `vaultwarden_copy_replace`: `true` to overwrite a target that already holds a vault. Without it the copy refuses.

Both sides need the same Vaultwarden version's tables, so start that version on an empty target once first. Then stop every Vaultwarden on the target, and on the source too if it's the real move. The copy refuses while anything is connected to the PostgreSQL database as that user. Times keep their microseconds, which is as fine as PostgreSQL and the clients go. It installs `python3-psycopg2`.

## Notes

Caddy should send everyone to one host at a time (`lb_policy: first`). Vaultwarden tells clients about changes from memory, so clients on different hosts miss each other's live updates until their next sync. File uploads sit on one host's disk, so turn them off.

Vaultwarden is deliberately not placed behind Authentik forward-auth. The vault is already zero-knowledge (the master password derives the encryption key; the server cannot decrypt the data), and fronting it with the IdP whose own password it stores would create a circular lock-out and break the native Bitwarden clients. It is protected instead by its master password plus in-app 2FA, and kept LAN/overlay-only via Caddy.

Signups off (`vaultwarden_signups_allowed: false`) is the secure default. Bootstrap the first account via an admin-panel invite, which works with signups disabled, or flip the flag true for a single registration and back.

## Tests

From `ansible/`. `tests/compose_logging.yml` and `tests/settings.yml` only render templates. The rest need Docker and internet. `tests/copy_database.yml` copies a seeded vault to PostgreSQL and back. `tests/postgres_failover.yml` moves one onto a Patroni cluster and kills its leader; it can't run alongside `postgres_patroni`'s tests. `tests/converge.yml` upgrades an older Vaultwarden, hands it back its own signing key, and checks the vault still answers.

```sh
ansible-playbook -i localhost, roles/vaultwarden/tests/compose_logging.yml
ansible-playbook -i localhost, roles/vaultwarden/tests/settings.yml
ansible-playbook -i localhost, roles/vaultwarden/tests/copy_database.yml
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, -c local roles/vaultwarden/tests/postgres_failover.yml
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, -c local roles/vaultwarden/tests/converge.yml
```
