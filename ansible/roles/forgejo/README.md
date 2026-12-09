# forgejo

Runs [Forgejo](https://forgejo.org/), a git forge, on one host via docker compose, with SQLite on the host's disk. It uses the rootless image and an `app.ini` the role renders and mounts read-only. People sign in through an OpenID Connect provider, because the password form is off. Git over SSH goes to the image's built-in SSH server. It's meant to sit behind a reverse proxy that terminates TLS.

## Requirements

- A Debian or Ubuntu host that the `docker` role supports. In an Incus container, Docker-in-LXC needs `security.nesting` and the mknod/setxattr syscall intercepts.
- A kernel with the `getrandom` syscall (Linux 3.17 or later). The image's git can't create a temporary file without it, so a Synology NAS on a 3.10 kernel can't run this.
- `community.docker` collection on the controller.
- Secrets from the consuming repo's vault (SOPS). See Notes for how to generate each one.
- For sign-in: an OpenID Connect client at the provider. Forgejo's callback route is `/user/oauth2/<source name>/callback`, so the redirect URI is that path under the root URL.

## Role variables

| Variable | Default | Description |
|---|---|---|
| `forgejo_compose_dir` | `/opt/forgejo` | Holds `compose.yaml`, the `app.ini` and the sign-in source record. |
| `forgejo_image` | `codeberg.org/forgejo/forgejo:17.0.2-rootless@sha256:3936…6a04` | The rootless image, pinned by tag and the tag's index digest. |
| `forgejo_logging_driver` | `journald` | Docker logging driver, so the host's log shipper sees Forgejo's logs. |
| `forgejo_http_port` | `3000` | Host port published for the container's HTTP port (3000). The proxy forwards here and can health-check `/api/healthz`. |
| `forgejo_ssh_port` | `2222` | Host port published for the container's SSH server (2222). Set `22` to clone without a port. |
| `forgejo_app_name` | `Forgejo` | Name shown in Forgejo's pages. |
| `forgejo_domain` | `""` | Required. The name Forgejo is served on. |
| `forgejo_root_url` | `""` | Required. The proxied URL, with its trailing slash, e.g. `https://git.example.com/`. |
| `forgejo_ssh_domain` | `forgejo_domain` | Name shown in SSH clone URLs. |
| `forgejo_ssh_clone_port` | `forgejo_ssh_port` | Port shown in SSH clone URLs, if something in front changes it. |
| `forgejo_secret_key` | `""` | Required. At least 32 of `A-Z a-z 0-9 _ -`. |
| `forgejo_internal_token` | `""` | Required. Forgejo's internal API token. |
| `forgejo_jwt_secret` | `""` | Required. The OAuth2 signing key: 43 characters of unpadded base64url (32 bytes). |
| `forgejo_metrics_token` | `""` | Bearer token for `/metrics`. Empty leaves `/metrics` off. |
| `forgejo_oidc_name` | `""` | Name of the OpenID Connect sign-in source. Empty adds none. |
| `forgejo_oidc_discovery_url` | `""` | The provider's `.well-known/openid-configuration` URL. Required with a name. |
| `forgejo_oidc_client_id` | `""` | The client ID. Required with a name. |
| `forgejo_oidc_client_secret` | `""` | The client secret. Required with a name. |
| `forgejo_oidc_scopes` | `[email, profile]` | Scopes asked for besides `openid`. |
| `forgejo_oidc_group_claim` | `groups` | Claim holding the user's groups. |
| `forgejo_oidc_admin_group` | `""` | Members of this group get admin when they sign in. Whether leaving the group removes admin at the next sign-in isn't verified. Empty leaves admin to be set by hand. |
| `forgejo_oidc_skip_local_2fa` | `true` | Skip Forgejo's own second factor for this source, as the provider already asks for one. |

## Dependencies

- `docker` (meta dependency): Docker Engine and the Compose v2 plugin.

## What it does

It checks the input first and fails before writing anything if a required value is missing. It also fails if a secret holds characters that would break `app.ini` (`;` and `#` start a comment there), if the JWT secret isn't 43 base64url characters, or if a URL isn't a web address. Failure messages never print a secret.

It then renders `app.ini` (`0640`, root-owned, group 1000 so the container's `git` user can read it) and `compose.yaml`, and brings Forgejo up. `app.ini` holds every secret Forgejo would otherwise generate and save into it at start. Being read-only, it can't take that write, so a missing or malformed one fails Forgejo's start rather than drifting. It sets SQLite, the image's own data paths, the built-in SSH server, LFS off and `REQUIRE_SIGNIN_VIEW`. It turns off password sign-in (`ENABLE_INTERNAL_SIGNIN = false`). It also sets registration on first sign-in through the source, usernames from `preferred_username`, and `ACCOUNT_LINKING = disabled`, so a provider account is never matched to an existing one by email. API tokens are accepted only in the `Authorization` header (`DISABLE_QUERY_AUTH_TOKEN = true`), so none ends up in a proxy's access log through a `?token=` URL. Any change restarts Forgejo.

Once `/api/healthz` answers, it creates the repositories directory if it's missing, since a fresh instance has none until its first repository and `forgejo dump` fails without it. Then it manages the sign-in source with `forgejo admin auth`. If no source has the name, it adds one. If the settings differ from the ones last applied (kept in `oidc-source.json`, `0600`, written only after the CLI succeeds), it updates the source in place. Either way it restarts Forgejo, which loads sources when it starts. Forgejo fetches the discovery document when the source is added or updated, and refuses the change if it can't.

It also installs `/usr/local/bin/forgejo-dump <file>`. That stops Forgejo, writes `forgejo dump` (repositories, the database and data) as a tar.gz to the file, and starts Forgejo again even if the dump fails. Forgejo's backup guide advises stopping it for a consistent copy. The `s3_backup` role can take it as its command.

## Example

```yaml
- name: Git
  hosts: forgejo
  become: true
  roles:
    - role: forgejo
      vars:
        forgejo_domain: git.example.com
        forgejo_root_url: https://git.example.com/
        forgejo_ssh_domain: git-ssh.example.com
        forgejo_ssh_port: 22
        forgejo_secret_key: "{{ vault_forgejo_secret_key }}"
        forgejo_internal_token: "{{ vault_forgejo_internal_token }}"
        forgejo_jwt_secret: "{{ vault_forgejo_jwt_secret }}"
        forgejo_metrics_token: "{{ vault_forgejo_metrics_token }}"
        forgejo_oidc_name: sso
        forgejo_oidc_discovery_url: https://auth.example.com/application/o/forgejo/.well-known/openid-configuration
        forgejo_oidc_client_id: "{{ vault_forgejo_oidc_client_id }}"
        forgejo_oidc_client_secret: "{{ vault_forgejo_oidc_client_secret }}"
        forgejo_oidc_admin_group: forgejo-admins
```

## Notes

- Generating the secrets: the internal token and the JWT secret come from the image, with `docker run --rm --entrypoint forgejo <image> generate secret INTERNAL_TOKEN` and `... generate secret JWT_SECRET`. The secret key can be `openssl rand -hex 32`. Forgejo's own `generate secret SECRET_KEY` may print characters the check refuses.
- Who may sign in is decided at the provider, for example by binding the application to a group. The source itself admits anyone the provider lets through.
- Break-glass: with password sign-in off, the web login refuses every password, an admin's included. Without the provider, work through the CLI on the host: `docker compose exec forgejo forgejo -c /etc/forgejo/app.ini admin ...` in `forgejo_compose_dir`.
- Data lives in the `forgejo-data` docker volume. Restoring a dump means restoring that data and the SQLite file, then running the SSH-key and index rebuilds from Forgejo's admin panel (Forgejo's backup guide). The secrets must be the same ones the dump was taken with.
- Upgrades: Forgejo refuses to start on a database a newer version has migrated, so take a dump before bumping `forgejo_image`. Forgejo also asks for a backup before every major upgrade.
- Tests: `tests/settings.yml` renders the templates and checks the input checks, the source-list parsing and the CLI flags without Docker. `tests/converge.yml` converges the role in a systemd container with its own dockerd. It uses Forgejo's own discovery document in place of a provider, and checks sign-in, metrics, the source, a rerun and the dump script. It needs Docker and internet. Each file's header says how to run it.
