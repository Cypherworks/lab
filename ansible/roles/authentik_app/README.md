# authentik_app

Deploys the Authentik app tier (server and worker only) against external HA Postgres/Redis via node-local HAProxy, renders twelve integration blueprints, and ships an LDAP outpost.

Part of the [`lab`](https://github.com/Cypherworks/lab) mechanism library: a generic, parameterised role. Supply site data (IPs, secrets, hostnames) from your inventory and SOPS, not from the role.

## Requirements

- Docker (pulled in via the `docker` meta dependency) and the `community.docker` collection.
- External HA PostgreSQL and Redis reachable through the node-local HAProxy frontends (Postgres on `authentik_pg_port`, Redis via the role:master frontend on `authentik_redis_port`).
- Secrets from SOPS: `authentik_secret_key`, `authentik_pg_password`, `authentik_redis_password`, `authentik_bootstrap_password`, the per-integration OIDC client id/secret pairs, and `ldap_outpost_token`.
- Caddy load-balancing the server instances across cluster members.

## Role variables

| Variable | Default | Description |
| --- | --- | --- |
| `authentik_image` | `ghcr.io/goauthentik/server:2025.6.4` | Server/worker image; pin to a confirmed current stable before apply. |
| `authentik_ldap_outpost_image` | `ghcr.io/goauthentik/ldap:2025.6.4` | LDAP outpost image; must track the server version. |
| `authentik_compose_dir` | `/opt/authentik` | Host directory for the compose file, `.env`, and bind-mounts. |
| `authentik_server_port` | `9000` | Server HTTP port. |
| `authentik_pg_host` | `{{ ansible_default_ipv4.address }}` | The address `authentik_pg_tls_name` maps to in the containers: the node's lab IP (HAProxy frontend), not loopback. |
| `authentik_pg_tls_name` | `""` | Required. The DNS name in the database's cert. Authentik dials it with `sslmode=verify-full`; compose `extra_hosts` maps it to `authentik_pg_host`. |
| `authentik_pg_ca_cert` | `""` | Required. PEM of the CA that issued the database's cert, mounted at `/postgres/ca.crt` (not `/certs`, which Authentik imports from). |
| `authentik_pg_port` | `5000` | Postgres HAProxy frontend port. |
| `authentik_pg_name` | `authentik` | Postgres database name. |
| `authentik_pg_user` | `authentik` | Postgres user. |
| `authentik_redis_host` | `{{ ansible_default_ipv4.address }}` | Redis host — the node's lab IP (HAProxy role:master frontend). |
| `authentik_redis_port` | `6379` | Redis HAProxy frontend port. |
| `authentik_blueprints_dir` | `{{ authentik_compose_dir }}/blueprints` | Where blueprints are rendered; mounted read-only at `/blueprints/custom`. |
| `authentik_media_dir` | `{{ authentik_compose_dir }}/media` | Media dir mounted at `/media` for served assets. |
| `authentik_branding_files` | `[]` | Branding files copied into `<media>/public` (site data). |
| `authentik_branding_logo_path` | `""` | Brand logo path, e.g. `/media/public/<name>` (site data). |
| `authentik_branding_favicon_path` | `""` | Brand favicon path (site data). |
| `authentik_login_title` | `""` | Login card heading (default flow title); empty keeps the stock text. |
| `headscale_oidc_redirect_uri` | `""` | Headscale OIDC callback (site data). |
| `nas_oidc_redirect_uris` | `[]` | NAS (DSM) OIDC base URLs, internal + external (site data). |
| `authentik_admin_email` | `""` | Email set on the bootstrap superuser (akadmin) by the core blueprint (site data). |
| `authentik_admin_user_enabled` | `false` | Provision an operator admin account via the user blueprint (email + password from SOPS). |
| `authentik_admin_user_groups` | `[]` | Groups the operator admin account joins (superadmin + per-app + host login). |
| `authentik_ldap_base_dn` | `""` | Base DN the LDAP outpost serves (site data). |
| `authentik_ldap_outpost_host` | `""` | Public Authentik URL the outpost dials back on (site data). |
| `ldap_outpost_token` | `""` | Outpost service-account token / `AUTHENTIK_TOKEN` (from SOPS). |
| `ldap_search_password` | `""` | App-password for the `ldap-search` bind account (SSSD bind credential; from SOPS). |
| `ldaps_cert` | `""` | LDAPS server cert (PEM) for the outpost's 6636 listener (published on host port 636); set from the node's issued cert when `authentik_ldaps_pki_role` is set, else empty = self-signed. |
| `ldaps_key` | `""` | LDAPS server key (PEM); set alongside `ldaps_cert`. |
| `authentik_ldaps_pki_role` | `""` | OpenBao PKI role that issues the LDAPS cert; empty skips live issuance. |
| `authentik_ldaps_pki_mount` | `pki` | OpenBao PKI mount the cert is issued from. |
| `authentik_ldaps_common_name` | `""` | Common name on the issued LDAPS cert (site data). |
| `authentik_ldaps_ip_sans` | `[]` | IP SANs on the issued LDAPS cert; must be every app-node IP SSSD dials (site data). |
| `authentik_ldaps_ttl` | `8760h` | TTL of the issued LDAPS cert. |
| `authentik_ldaps_hosts` | `ansible_play_hosts_all` | Every app node sharing the LDAPS cert; set it to the inventory group so a `--limit` run still finds the others. |
| `authentik_ldaps_metrics_dir` | `""` | node_exporter textfile dir for the cert's `tls_cert_not_after_seconds{cert="ldaps"}`; empty writes no metric. |
| `authentik_secret_key` | `""` | Authentik secret key (from SOPS). |
| `authentik_pg_password` | `""` | Postgres password (from SOPS). |
| `authentik_redis_password` | `""` | Redis password (from SOPS). |
| `authentik_bootstrap_password` | `""` | Bootstrap superuser password (from SOPS). |
| `headscale_oidc_client_id` | `""` | Headscale OIDC client id (from SOPS; blueprint reads via `!Env`). |
| `headscale_oidc_client_secret` | `""` | Headscale OIDC client secret (from SOPS). |
| `nas_oidc_client_id` | `""` | NAS OIDC client id (from SOPS). |
| `nas_oidc_client_secret` | `""` | NAS OIDC client secret (from SOPS). |
| `openbao_oidc_client_id` | `""` | OpenBao OIDC client id (from SOPS; blueprint reads via `!Env`). |
| `openbao_oidc_client_secret` | `""` | OpenBao OIDC client secret (from SOPS). |
| `openbao_oidc_redirect_uris` | `[]` | OpenBao UI + CLI callbacks; must match the openbao role's `allowed_redirect_uris` (site data). |
| `proxmox_oidc_client_id` | `""` | Proxmox VE OIDC client id (from SOPS; blueprint reads via `!Env`). |
| `proxmox_oidc_client_secret` | `""` | Proxmox VE OIDC client secret (from SOPS). |
| `proxmox_oidc_redirect_uris` | `[]` | Proxmox VE UI base URL callbacks (site data). The `proxmox` blueprint is no longer in the render loop, so these only reach the `.env`. |
| `vcenter_oidc_client_id` | `""` | vCenter OIDC client id (from SOPS; blueprint reads via `!Env`; shared with the `vcenter_oidc` spec). |
| `vcenter_oidc_client_secret` | `""` | vCenter OIDC client secret (from SOPS). |
| `technitium_oidc_client_id` | `""` | Technitium OIDC client id, shared with `technitium_dns`. |
| `technitium_oidc_client_secret` | `""` | Technitium OIDC client secret. |
| `technitium_oidc_redirect_uri` | `""` | Technitium's `/sso/callback` URL. |
| `forgejo_oidc_client_id` | `""` | Forgejo OIDC client id, shared with the `forgejo` role. |
| `forgejo_oidc_client_secret` | `""` | Forgejo OIDC client secret, shared with the `forgejo` role. |
| `forgejo_oidc_redirect_uri` | `""` | Forgejo's callback, `/user/oauth2/<source name>/callback`, where the source name is the `forgejo` role's `forgejo_oidc_name`. Empty renders the `forgejo` blueprint with no entries. Members of `forgejo-users` or `forgejo-admins` may sign in; set the `forgejo` role's `forgejo_oidc_admin_group` to `forgejo-admins`. `tests/forgejo_blueprint.yml` checks it. |
| `snipe_it_saml_url` | `""` | Snipe-IT's `APP_URL` with no trailing slash, which is its SAML entity ID. The `snipe_it` blueprint makes a SAML provider that posts to `<url>/saml/acs` with the audience set to the URL, NameID set to the Authentik username and email as the only attribute. Members of `snipe-it-users` may sign in. Authentik serves the IdP metadata for Snipe-IT's SAML settings at `/application/saml/snipe-it/metadata/`. Empty renders the blueprint with no entries. `tests/snipe_it_blueprint.yml` checks it. |
| `vcenter_oidc_redirect_uris` | `[]` | vCenter OIDC callbacks (site data). |
| `authentik_forward_auth_apps` | none | Required. Apps Caddy gates through the embedded outpost: `{slug, name, external_host, group}` each. `state: absent` deletes an app's application, provider and group; drop the entry once every authentik deploy has run it. Any state but `present` or `absent` stops the run. `signed_in_for` is how long a sign-in to the app lasts, as `hours=N` or `days=N` up to 30 days, and `hours=1` if it's left out. After that Authentik is asked again, which needs no password while you're still signed in there. It never outlasts the sign-in to Authentik itself. When that ends, Authentik ends the app's as well. By default that's a day after it was last used, so a longer `signed_in_for` needs the login stage to keep people signed in for longer, which this role doesn't set. Someone taken out of the group can use the app until their sign-in to it ends, so end their sessions in Authentik too. `tests/forward_auth_blueprint.yml` checks all of it. |
| `authentik_logging_driver` | `journald` | Docker logging driver for the server, worker and LDAP outpost. journald puts Authentik's event log, failed sign-ins included (a `"Created Event"` line with `"action": "login_failed"`), where the host's log shipper reads it. |

## Dependencies

`docker` (via `meta/main.yml`) — installs Docker Engine and Compose v2. `openbao_cert` (included by `ldaps_cert.yml`) keeps the LDAPS cert. It reads the OpenBao connection from the site's own `openbao_cert_bao_addr`, `openbao_cert_ssm_param`, `openbao_cert_aws_env` and `openbao_cert_ca_path`; this role passes none of them, so a site that aliases one of them to another of its vars can't loop.

## What it does

1. Creates the compose, blueprints, and media directories, and writes the database CA beside the compose (`postgres_ca.yml`), stopping first if `authentik_pg_tls_name` or `authentik_pg_ca_cert` is unset.
2. Copies branding assets into `<media>/public`.
3. When `authentik_ldaps_pki_role` is set, keeps the LDAPS outpost cert in `<compose dir>/ldaps` through `openbao_cert` (`ldaps_cert.yml`) before the blueprint and compose consume it. The app nodes share one cert, because authentik's LDAP provider names one keypair for every outpost: the role keeps the cert while it's good and issues once for all nodes when it isn't, so a re-run renders the same blueprint and compose and restarts nothing. The keypair is always `ldaps-outpost` and is updated in place; the blueprint carries the cert's hash in a comment, so a new cert changes the file and authentik re-applies it. `tests/ldaps_cert.yml` checks it.
4. Renders the thirteen integration blueprints into `authentik_blueprints_dir`: `headscale`, `core`, `recovery`, `invitation`, `nas`, `openbao`, `vcenter`, `technitium`, `forgejo`, `snipe_it`, `ldap`, `user`, `forward_auth`. Removes dropped ones (`grafana`) from the directory; authentik then deletes their instances but keeps the objects they made, so a dropped integration's objects need a `state: absent` blueprint first. `tests/dropped_blueprints.yml` checks it.
5. Renders the `.env` and compose file.
6. Starts the stack (server + worker) with `docker_compose_v2`, pulling missing images.
7. When LDAPS issuance is enabled, compares the cert the outpost serves with the node's, and only if they differ bounces the outpost until it serves the node's cert.

## Example

```yaml
- hosts: authentik_app
  become: true
  roles:
    - role: authentik_app
      vars:
        authentik_secret_key: "{{ vault_authentik_secret_key }}"
        authentik_pg_password: "{{ vault_authentik_pg_password }}"
        authentik_pg_tls_name: db.example.com
        authentik_pg_ca_cert: "{{ lookup('ansible.builtin.file', 'internal-ca.pem') }}"
        authentik_redis_password: "{{ vault_authentik_redis_password }}"
        authentik_bootstrap_password: "{{ vault_authentik_bootstrap_password }}"
        authentik_admin_email: admin@example.com
        headscale_oidc_redirect_uri: "https://headscale.example.com/oidc/callback"
        headscale_oidc_client_id: "{{ vault_headscale_oidc_client_id }}"
        headscale_oidc_client_secret: "{{ vault_headscale_oidc_client_secret }}"
        openbao_oidc_client_id: "{{ vault_openbao_oidc_client_id }}"
        openbao_oidc_client_secret: "{{ vault_openbao_oidc_client_secret }}"
        openbao_oidc_redirect_uris:
          - "https://openbao.example.com/ui/vault/auth/oidc/oidc/callback"
        authentik_ldap_base_dn: "dc=example,dc=com"
        authentik_ldap_outpost_host: "https://authentik.example.com"
        ldap_outpost_token: "{{ vault_ldap_outpost_token }}"
```

## Notes

- This is the app tier only (server + worker). The HA Postgres/Redis data tier is external, reached via the node-local HAProxy frontends on the node's lab IP (not loopback, because the containers run on the compose bridge, not host networking). Redis is a single endpoint — Authentik has no Sentinel support, so Sentinel drives the failover behind HAProxy.
- Blueprints are discovered at worker startup, not via a live file-watch, so a re-rendered blueprint is only picked up on restart — hence every render notifies `Restart authentik`. Add an integration by dropping `templates/blueprints/<name>.yaml.j2` and adding `<name>` to the render loop.
- The outpost image must track the server version — the outpost protocol is tied to the core release. Pin the same tag as `authentik_image`.
- Blueprints read OIDC creds via `!Env` from the `.env`, keeping one source of truth shared with the consuming roles' own SOPS-sourced config.
