# snipe_it

Runs [Snipe-IT](https://snipeitapp.com/), an asset register, on one host via docker compose, with MariaDB as a sidecar on the host's disk. The secrets reach both containers as files, never as environment values. It's meant to sit behind a reverse proxy that terminates TLS. Sign-in is meant to go through SAML, which is set up in Snipe-IT's own admin pages, with `snipe_it_require_saml` then turning passwords off.

## Requirements

- A Debian or Ubuntu host that the `docker` role supports. In an Incus container, Docker-in-LXC needs `security.nesting` and the mknod/setxattr syscall intercepts.
- `community.docker` collection on the controller.
- Secrets from the consuming repo's vault (SOPS). See Notes for how to generate each one.
- For SAML: a SAML provider at the identity provider. Snipe-IT gives its service provider metadata, ACS URL and certificate on its SAML settings page once SAML is turned on there.

## Role variables

| Variable | Default | Description |
|---|---|---|
| `snipe_it_compose_dir` | `/opt/snipe-it` | Holds `compose.yaml`, `app.env` and `secrets/`. |
| `snipe_it_image` | `snipe/snipe-it:v8.8.6@sha256:9a97…e889` | The app image, pinned by tag and the tag's index digest. |
| `snipe_it_mariadb_image` | `mariadb:12.3.4@sha256:6278…3bba` | The database image, pinned the same way. 12.3 is MariaDB's newest long-term support series. |
| `snipe_it_logging_driver` | `journald` | Docker logging driver for both containers, so the host's log shipper sees them. |
| `snipe_it_http_port` | `80` | Host port published for the app's HTTP port (80). The proxy forwards here and monitoring can probe `/health`. |
| `snipe_it_url` | `""` | Required. The proxied URL with no trailing slash, e.g. `https://assets.example.com`. An `https://` URL also turns on TLS-only links and cookies. |
| `snipe_it_timezone` | `UTC` | `APP_TIMEZONE`. |
| `snipe_it_locale` | `en-US` | `APP_LOCALE`. |
| `snipe_it_trusted_proxies` | `[]` | Addresses or CIDR ranges whose `X-Forwarded-*` headers Snipe-IT believes. Empty trusts none. |
| `snipe_it_require_saml` | `false` | Sends every sign-in to SAML and refuses passwords, an admin's included. Turn it on once SAML works. |
| `snipe_it_app_key` | `""` | Required. Laravel's key: `base64:` and 32 bytes of base64. Encrypts Snipe-IT's encrypted fields. |
| `snipe_it_db_password` | `""` | Required. The `snipeit` database user's password: at least 24 of `A-Z a-z 0-9 _ -`. |
| `snipe_it_db_root_password` | `""` | Required. MariaDB's root password, the same form. Snipe-IT never uses it. |

## Dependencies

- `docker` (meta dependency): Docker Engine and the Compose v2 plugin.

## What it does

It checks the input first and fails before writing anything if a required value is missing or malformed, if the URL ends in a slash (Snipe-IT appends paths straight onto it), or if a trusted proxy isn't an address or range. Failure messages never print a secret.

It writes the three secrets to `secrets/` (directory `0700`, files `0600`, root-owned). Both images read their `*_FILE` variables as root before dropping privileges. MariaDB creates the `snipeit` database and user from them on first start, and Snipe-IT's start script reads the app key and database password the same way. It renders `app.env` (no secrets) and `compose.yaml`, and brings both containers up, the app waiting for MariaDB's health check. A changed `app.env`, compose or secret recreates the containers in the same single step, so nothing restarts the app during its first migrations, and the run ends when `/health` answers 200.

`app.env` sets production mode, the MariaDB sidecar, `REQUIRE_SAML`, mail to the log (`MAIL_MAILER=log`; there is no relay), logs to stderr, and backups that dump in one transaction, leave the image's `.env` out and can't be deleted or purged from the web pages.

It also installs `/usr/local/bin/snipe-it-backup <file>`. That runs Snipe-IT's own `snipeit:backup` as the app's `docker` user, copies the zip (the database dump, uploads and the API's OAuth keys) to the file, and removes the copy from the data volume even if a step fails. The app keeps running. The `s3_backup` role can take it as its command.

## Example

```yaml
- name: Assets
  hosts: snipe_it
  become: true
  roles:
    - role: snipe_it
      vars:
        snipe_it_url: https://assets.example.com
        snipe_it_trusted_proxies: [192.0.2.11, 192.0.2.12]
        snipe_it_require_saml: true
        snipe_it_app_key: "{{ vault_snipe_it_app_key }}"
        snipe_it_db_password: "{{ vault_snipe_it_db_password }}"
        snipe_it_db_root_password: "{{ vault_snipe_it_db_root_password }}"
```

## Notes

- Generating the secrets: the app key is `echo "base64:$(openssl rand -base64 32)"`, the form `php artisan key:generate --show` prints. The passwords can be `openssl rand -hex 24`.
- First run: until someone completes the setup wizard, every page sends a visitor to `/setup`, and whoever finishes it becomes the first superuser. Complete it straight after the first converge, through the proxy and with `snipe_it_require_saml` off. Snipe-IT closes the wizard once it's done.
- Turning on SAML: as that admin, set up SAML in Snipe-IT's admin pages (the identity provider's metadata can be a URL), sign in once through SAML to check it, then converge with `snipe_it_require_saml: true`. A SAML username matching an existing user signs in as that user; with auto-create on, an unknown one becomes a user with no permissions.
- Break-glass: with `REQUIRE_SAML` on, the web login refuses every password. Converge with `snipe_it_require_saml: false` to bring the password form back, or run `docker compose exec -T -u docker app php artisan snipeit:saml-disable` in `snipe_it_compose_dir` if bad SAML settings in the database are the problem.
- Restore: `php artisan snipeit:restore` takes the zip, into MySQL or MariaDB only. It needs the app key the backup was taken with, which the zip doesn't hold.
- Upgrades: the app's start script runs the database migrations on every start, so a new image migrates the database at once and only a restore goes back. Take a backup before bumping `snipe_it_image`.
- Tests: `tests/settings.yml` renders the templates and checks the input checks without Docker. `tests/converge.yml` converges the role in a systemd container with its own dockerd, completes the setup wizard, signs in with a password, then checks `REQUIRE_SAML` refuses the same password, a rerun changes nothing and the backup script works. It needs Docker and internet. Each file's header says how to run it.
