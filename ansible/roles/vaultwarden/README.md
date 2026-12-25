# vaultwarden

Runs Vaultwarden (Bitwarden-compatible password manager) on one Incus instance via docker compose, SQLite-backed.

Part of the [`lab`](https://github.com/Cypherworks/lab) mechanism library: a generic, parameterised role. Supply site data (IPs, secrets, hostnames) from your inventory and SOPS, not from the role.

## Requirements

- `community.docker` collection.
- A container/host the `docker` role can install Docker Engine and Compose v2 onto.
- `vaultwarden_domain` set, and `vaultwarden_admin_token` supplied from SOPS if the admin panel is wanted.
- Root via `become`.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `vaultwarden_compose_dir` | `/opt/vaultwarden` | Host directory for the compose file and `vaultwarden.env`. The SQLite `/data` data lives in the named Docker volume `vaultwardendata`, not here. |
| `vaultwarden_image` | `vaultwarden/server:1.38.0` | Pinned container image. Confirm the registry tag exists before apply. |
| `vaultwarden_http_port` | `8080` | Host port mapped to the container's HTTP (`:80`); Caddy reverse-proxies to this and carries the websocket upgrade for live sync. |
| `vaultwarden_domain` | `""` | Public URL Caddy serves it on. Required for WebAuthn/2FA, attachments, and links. Set by the deploy. |
| `vaultwarden_rsa_key` | `""` | The PEM private key that signs login tokens, from SOPS. Written to `vaultwarden_compose_dir` as `rsa_key.pem`, mode `0600`, and mounted as a Compose secret. Empty leaves Vaultwarden to make its own in the `/data` volume. A changed key signs every client out. |
| `vaultwarden_file_uploads` | `true` | Whether file attachments and file Sends are accepted. `false` sets all three of Vaultwarden's upload limits to 0; text Sends still work. |
| `vaultwarden_signups_allowed` | `false` | Whether public signups are open. Off by default. |
| `vaultwarden_signups_domains_whitelist` | `""` | Comma-separated email domains signups are restricted to (rendered as `SIGNUPS_DOMAINS_WHITELIST`). Empty means no restriction. |
| `vaultwarden_admin_token` | `""` | Admin panel token, an argon2 PHC string from SOPS. Generate with `docker run --rm -it vaultwarden/server /vaultwarden hash`. Empty disables the admin panel entirely. |
| `vaultwarden_logging_driver` | `journald` | The container's Docker logging driver. journald puts Vaultwarden's log, failed sign-ins included (`Username or password is incorrect. Try again. IP: … Username: …`), where the host's log shipper reads it. |

## Dependencies

- `docker` role (meta dependency) — installs Docker Engine and Compose v2.

## What it does

Creates `vaultwarden_compose_dir`, renders the env file (config plus the admin token, mode `0600`) and the compose file, then brings the stack up with `docker_compose_v2` and waits for `/alive`, which needs the database open. Data lives in SQLite in the `/data` volume, so the service is self-contained with the fewest possible dependencies, as befits a root-of-trust service.

A changed env, compose or signing key recreates the container once per run, so nothing interrupts a new version's database migrations.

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

## Notes

Vaultwarden is deliberately not placed behind Authentik forward-auth. The vault is already zero-knowledge (the master password derives the encryption key; the server cannot decrypt the data), and fronting it with the IdP whose own password it stores would create a circular lock-out and break the native Bitwarden clients. It is protected instead by its master password plus in-app 2FA, and kept LAN/overlay-only via Caddy.

Signups off (`vaultwarden_signups_allowed: false`) is the secure default. Bootstrap the first account via an admin-panel invite, which works with signups disabled, or flip the flag true for a single registration and back.

## Tests

From `ansible/`. `tests/compose_logging.yml` and `tests/settings.yml` only render templates. `tests/converge.yml` needs Docker and internet: it upgrades an older Vaultwarden, hands it back its own signing key, and checks the vault still answers.

```sh
ansible-playbook -i localhost, roles/vaultwarden/tests/compose_logging.yml
ansible-playbook -i localhost, roles/vaultwarden/tests/settings.yml
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, -c local roles/vaultwarden/tests/converge.yml
```
