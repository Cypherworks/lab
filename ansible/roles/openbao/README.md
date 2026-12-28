# openbao

Installs a single-node, integrated-raft OpenBao secrets manager with AWS-KMS auto-unseal, and reconciles its audit device, PKI, listener cert, OIDC login, SSH CA, and raft snapshots.

Part of the [`lab`](https://github.com/Cypherworks/lab) mechanism library: a generic, parameterised role. Supply site data (IPs, secrets, hostnames) from your inventory and SOPS, not from the role.

## Requirements

- A Debian-family host (installs from the upstream `.deb`); an unprivileged LXC container is the intended target.
- AWS KMS key for auto-unseal, plus AWS credentials for the seal and (optionally) the snapshot uploader, supplied from SOPS.
- Initialisation, either way:
  - **Auto (`openbao_auto_init: true`)** — the role runs `operator init` itself on first bring-up, writes the recovery keys to SSM under a dedicated host-write-only CMK, mints + stores the `provisioner` AppRole creds in SSM, and revokes the standing root token. Zero-touch; break-glass is `bao operator generate-root` from the SSM recovery keys (an account-admin action). Needs the SSM/KMS site values (`openbao_ssm_recovery_param`, `openbao_ssm_provisioner_param`, `openbao_recovery_kms_key_id`) supplied from the infra state.
  - **Manual (default)** — `bao operator init` run once by hand after first start; the root token supplied back as `openbao_root_token` and the AppRole creds seeded via SOPS.
- Caddy (or equivalent) terminating TLS in front of the listener and serving the PKI issuing/CRL URLs.
- For snapshots: an S3 bucket and a scoped `openbao-snapshot` IAM user.

## Role variables

### Core

| Variable | Default | Description |
| --- | --- | --- |
| `openbao_version` | `2.7.2` | Pinned upstream release. |
| `openbao_deb_sha256` | *pinned* | sha256 of the `.deb` for this version and architecture. |
| `openbao_plugin_dir` | `/opt/openbao/plugins` | Root-owned plugin directory. |
| `openbao_kms_plugin_version` | `0.1.1` | `openbao-plugins` kms-aws release. awskms is a plugin from 2.7. Empty leaves it out, for earlier versions. |
| `openbao_kms_plugin_binary` | `openbao-plugin-kms-aws_linux_amd64_v1` | Release asset and binary name. |
| `openbao_kms_plugin_url` | *derived* | Plugin download URL. |
| `openbao_kms_plugin_sha256` | *pinned* | sha256 of the plugin `.tar.gz`. |
| `openbao_running_retries` / `openbao_running_delay` | `24` / `5` | How long a run waits for the pinned version to be running and unsealed. |
| `openbao_kms_endpoint` | `""` | KMS API endpoint, for a VPC endpoint. |
| `openbao_arch` | `amd64` | Package architecture. |
| `openbao_release_base` | `https://github.com/openbao/openbao/releases/download/v{{ openbao_version }}` | Release download base. |
| `openbao_deb_url` | `{{ openbao_release_base }}/openbao_{{ openbao_version }}_linux_{{ openbao_arch }}.deb` | Full `.deb` URL. |
| `openbao_data_dir` | `/opt/openbao/data` | Raft data directory. |
| `openbao_tls_dir` | `/opt/openbao/tls` | Listener cert/key directory. |
| `openbao_tls_cert_file` | `{{ openbao_tls_dir }}/tls.crt` | Listener cert path (overwritten in place by the PKI-issued cert). |
| `openbao_tls_key_file` | `{{ openbao_tls_dir }}/tls.key` | Listener key path. |
| `openbao_listen_address` | `0.0.0.0:8200` | Listener bind; pin to the instance's own address in the deploy. |
| `openbao_api_addr` | `""` | Advertised API address, e.g. `https://<instance-ip>:8200` (site data). |
| `openbao_cluster_addr` | `""` | Advertised raft cluster address, e.g. `https://<instance-ip>:8201` (site data). |
| `openbao_node_id` | `{{ inventory_hostname }}` | Raft node id. |
| `openbao_retry_join` | `[]` | API addresses of the raft peers a fresh node joins, e.g. `https://<peer-ip>:8200`. Each becomes a `retry_join` stanza. Empty leaves the node on its own (see Notes). |
| `openbao_retry_join_ca_pem` | `""` | Site data. PEM of the CA that signed the peers' listener certs, the internal PKI root once it exists. Empty leaves the joiner on the system roots. |
| `openbao_retry_join_ca_file` | `{{ openbao_tls_dir }}/retry-join-ca.pem` | Where that CA is written for `leader_ca_cert_file`. |
| `openbao_retry_join_tls_servername` | `{{ openbao_listener_common_name }}` | The name a joiner checks on a peer's cert. The listener cert carries its common name as a DNS SAN on every member, so peers verify without per-member IP SANs. |
| `openbao_ui` | `true` | Enable the web UI. |
| `openbao_disable_mlock` | `true` | Disable mlock (LXC lacks `CAP_IPC_LOCK`); the unit sets `MemorySwapMax=0` instead. |
| `openbao_kms_key_id` | `""` | AWS KMS key id for auto-unseal (not secret; lives in the config). |
| `openbao_aws_region` | `""` | AWS region for the KMS seal. |
| `openbao_aws_access_key_id` | `""` | AWS access key for the seal (secret; via EnvironmentFile, from SOPS). |
| `openbao_aws_secret_access_key` | `""` | AWS secret key for the seal (secret; from SOPS). |

### Management auth

The reconcile (PKI, listener cert, OIDC, SSH CA, snapshots) authenticates with a management token resolved at run time: the `provisioner` AppRole if its creds are set (from SOPS), otherwise `openbao_root_token` for first-time bootstrap. This is what lets the standing root token be revoked once the AppRole is established.

| Variable | Default | Description |
| --- | --- | --- |
| `openbao_root_token` | `""` | Bootstrap/break-glass management token from SOPS. Used only when no provisioner AppRole creds are set. Revoke and clear once the AppRole is in place. |
| `openbao_provisioner_role_id` | `""` | Provisioner AppRole role_id (from SOPS). Setting this + the secret_id switches the reconcile off the root token. |
| `openbao_provisioner_secret_id` | `""` | Provisioner AppRole secret_id (from SOPS, or read from SSM under auto-init). |
| `openbao_auto_init` | `false` | Initialise OpenBao without a human: recovery keys → SSM, AppRole creds → SSM, root revoked. |
| `openbao_restore_snapshot` | `""` | Restore mode, with auto-init: a raft snapshot on the host to restore into a fresh node (see Notes). Ignored once a node is initialised. |
| `openbao_replace_lost_cluster` | `false` | Lets the init host start a new cluster although SSM shows one was initialised before (see Notes). Pass it with `-e` for the one run, and only once that cluster is gone for good. |
| `openbao_init_host` | `{{ inventory_hostname }}` | The one host that may initialise, or restore into, a fresh cluster under auto-init. Set it to one member for a multi-node cluster (see Notes). |
| `openbao_recovery_shares` / `openbao_recovery_threshold` | `5` / `3` | Shamir recovery-key split used at auto-init. |
| `openbao_ssm_recovery_param` | `""` | SSM path the recovery keys are written to (recovery CMK; host write-only). |
| `openbao_ssm_provisioner_param` | `""` | SSM path the AppRole creds are written to/read from (unseal CMK; host-readable). |
| `openbao_recovery_kms_key_id` | `""` | Dedicated recovery CMK id (distinct from the unseal key). |
| `openbao_provisioner_approle` | `provisioner` | AppRole role name. |
| `openbao_provisioner_policy_name` | `provisioner` | ACL policy name. |
| `openbao_provisioner_token_ttl` | `15m` | TTL of the short-lived reconcile token. |
| `openbao_provisioner_token_max_ttl` | `30m` | Max TTL of the reconcile token. |
| `openbao_provisioner_policy_rules` | *path-scoped HCL* | The provisioner policy: create/read/update on the mount/auth/audit/policy/pki/ssh/oidc/approle/identity paths the reconcile writes. On the SSH mount only `config/ca` and `roles/*`, so it can't sign certs. `sudo` only on `sys/mounts`, `sys/auth`, and `sys/audit` (OpenBao requires it there); no delete, no seal/raw/token-root. |
| `openbao_aws_cli_env` | *derived from the seal creds* | Internal env map (access key/secret/region) the auto-init steps pass to the `aws` CLI for SSM I/O; do not set directly. (The snapshot job reads its own uploader creds from `aws.env`.) |
| `openbao_mgmt_token` | `""` | Computed at run time (the AppRole login token, else the root token); do not set. |

### Audit device

A file audit device logs every request/response (as hashed records) on the root-of-trust. On by default and declared in `openbao.hcl` (an `audit "file"` stanza OpenBao enables at boot), so it is live before the secret-engine reconcile and their own setup is audited too. The log is a local file, rotated by logrotate.

A second device, `syslog/`, writes the same records to the journal as `openbao-audit`, where a log shipper reads them. OpenBao blocks requests only when every audit device fails, so it also keeps serving if the file's disk fills. In a cluster, members gain the device as each restarts on the new config; until the active one has, the others log that it's missing.

| Variable | Default | Description |
| --- | --- | --- |
| `openbao_audit_enabled` | `true` | Enable the audit devices and the file's log rotation. |
| `openbao_audit_path` | `file` | The `sys/audit` device name. |
| `openbao_audit_to_journal` | `true` | Write the audit records to the journal too. |
| `openbao_audit_log_dir` | `/var/log/openbao` | Directory holding the audit log. |
| `openbao_audit_log_file` | `{{ openbao_audit_log_dir }}/audit.log` | Audit log path. |
| `openbao_audit_log_rotate_count` | `14` | Rotated audit logs kept (~2 weeks of daily logs). |
| `openbao_audit_log_maxsize` | `100M` | Rotate early if the log grows past this within a day. |

### PKI

The PKI reconcile runs only when a management token is available (see Management auth). The root CA is generated exactly once (guarded on an existing CA).

| Variable | Default | Description |
| --- | --- | --- |
| `openbao_pki_mount` | `pki` | PKI secrets engine mount path. |
| `openbao_pki_max_lease_ttl` | `87600h` | PKI max lease TTL (10y ceiling). |
| `openbao_pki_root_ttl` | `87600h` | Root CA TTL. |
| `openbao_pki_root_common_name` | `""` | Root CA common name (site data). |
| `openbao_pki_issuing_url` | `""` | Where clients fetch the CA (served via Caddy; site data). |
| `openbao_pki_crl_url` | `""` | CRL distribution point (site data). |
| `openbao_pki_roles` | `[]` | Issuing roles, each `{name, allowed_domains, allow_subdomains, max_ttl}`. |
| `openbao_pki_intermediates` | `[]` | Intermediate CAs, each `{mount, common_name, ttl, permitted_dns_domains?, issuing_url?, crl_url?, roles}`. Each gets its own mount, is signed once by the root with path length 0 (and a DNS name constraint when `permitted_dns_domains` is set), and is never re-signed while it has a CA. The provisioner policy covers each mount. |
| `openbao_pki_intermediate_role_defaults` | *exact name, no IPs/wildcards, CA:FALSE marked, 72h* | Parameters every intermediate role starts from; a role's own keys override them and are written as-is to `<mount>/roles/<name>`. |

An intermediate for one service's client certificates, issued only for its exact name:

```yaml
openbao_pki_intermediates:
  - mount: pki-broker
    common_name: "Example Broker Intermediate CA"
    ttl: "43800h"
    permitted_dns_domains: broker.example.com
    roles:
      - { name: broker, allowed_domains: broker.example.com, server_flag: false, max_ttl: "24h" }
```

Nothing renews an intermediate: it's signed once, so pick a `ttl` well past the service's life and watch its expiry.

### Listener cert

| Variable | Default | Description |
| --- | --- | --- |
| `openbao_listener_cert_role` | `""` | Issuing role for the listener cert; empty leaves the bootstrap self-signed cert. |
| `openbao_listener_cert_ttl` | `2160h` | Listener cert TTL (90d). |
| `openbao_listener_common_name` | `""` | Listener cert CN (the address Caddy dials; site data). |
| `openbao_listener_ip_sans` | `""` | Listener cert IP SANs (site data). |

### OIDC (human login via Authentik)

| Variable | Default | Description |
| --- | --- | --- |
| `openbao_oidc_enabled` | `false` | Enable `bao login -method=oidc`; machine auth stays on AppRole/token. |
| `openbao_oidc_discovery_url` | `""` | Authentik OIDC discovery URL. |
| `openbao_oidc_client_id` | `""` | OIDC client id. |
| `openbao_oidc_client_secret` | `""` | OIDC client secret (from SOPS). |
| `openbao_oidc_default_role` | `default` | Default OIDC login role. |
| `openbao_oidc_roles` | `[]` | Login roles, each `{name, token_policies, allowed_redirect_uris}` plus optional `user_claim`/`groups_claim`/`oidc_scopes`/`ttl`. |
| `openbao_policies` | `[]` | Named ACL policies to manage, each `{name, rules}`, for OIDC groups and app AppRoles. Written whether or not OIDC is on. |
| `openbao_kv_mounts` | `[]` | kv-v2 mount paths to enable, e.g. `[kv]`. |
| `openbao_approles` | `[]` | AppRoles for apps, each `{name, policies, ssm_param}` plus optional `token_ttl` (`5m`) and `token_max_ttl` (`10m`). The role writes each role with a non-expiring secret_id and stores `{"role_id", "secret_id"}` as a SecureString at `ssm_param` under `openbao_kms_key_id`, once. |
| `openbao_oidc_group_policies` | `[]` | Map IdP groups to policies via external identity groups, each `{group, policies}`. A member gets the policies automatically on login (no role selection); consumes the login role's `groups_claim`. |

### SSH CA (audited short-lived SSH)

The CA is generated exactly once (guarded); regenerating it would invalidate every host's trust.

| Variable | Default | Description |
| --- | --- | --- |
| `openbao_ssh_enabled` | `false` | Enable the SSH CA. |
| `openbao_ssh_mount` | `ssh-client-signer` | SSH secrets engine mount path. |
| `openbao_ssh_default_extensions` | `{permit-pty: ""}` | Default cert extensions (a map field). |
| `openbao_ssh_allowed_extensions` | `permit-pty,permit-port-forwarding` | Allowed cert extensions. |
| `openbao_ssh_roles` | `[]` | Signing roles, each `{name, allowed_users}` plus optional `ttl`/`max_ttl` (the longest TTL a signer may ask for)/`default_extensions`/`allowed_extensions`; set `principals_from_oidc: true` to lock the principal to the caller's OIDC identity. |

### Snapshots (raft DR backups to S3)

| Variable | Default | Description |
| --- | --- | --- |
| `openbao_snapshot_enabled` | `false` | Enable daily raft snapshots; empty bucket also disables. |
| `openbao_snapshot_bucket` | `""` | S3 bucket for snapshots (site data). |
| `openbao_snapshot_schedule` | `*-*-* 03:00:00` | systemd `OnCalendar` schedule (daily 03:00). |
| `openbao_snapshot_dir` | `/var/lib/openbao-snapshots` | Snapshot working directory. |
| `openbao_snapshot_approle` | `snapshot` | AppRole role name for the snapshot job. |
| `openbao_snapshot_policy_name` | `snapshot` | Snapshot-only ACL policy name. |
| `openbao_snapshot_aws_access_key_id` | `""` | S3 uploader access key (scoped IAM user; from SOPS). |
| `openbao_snapshot_aws_secret_access_key` | `""` | S3 uploader secret key (from SOPS). |
| `openbao_snapshot_aws_region` | `""` | S3 uploader region. |
| `openbao_snapshot_metrics_dir` | `""` | node_exporter's textfile directory. After each snapshot upload the script writes `openbao-snapshot.prom` there holding `backup_last_success_timestamp_seconds{backup="openbao"}`; a failed upload leaves it alone. Empty writes none. `tests/snapshot_metrics.yml` takes real raft snapshots to moto's S3. |

## Dependencies

None (no `meta/main.yml`). The reconcile steps call the `bao` CLI shipped by the package. Auto-init and snapshots install `awscli` from apt for their SSM/S3 I/O.

## What it does

1. Downloads the pinned OpenBao `.deb` (checked against the release's `checksums-linux.txt`), installs it and holds the package; the package creates the `openbao` user, the systemd unit, `/etc/openbao/`, and a self-signed bootstrap TLS cert.
2. Renders the auto-unseal credentials as the systemd `EnvironmentFile` (`/etc/openbao/openbao.env`) and the config (`/etc/openbao/openbao.hcl`) — AWS creds never touch the config file.
3. Creates the audit log directory, installs a systemd drop-in that sets `StartLimitIntervalSec=0` (so a transient KMS/DNS failure at boot can't leave it sealed) and asserts it is in effect, then enables and starts the service. It comes up **sealed and uninitialised**. With `openbao_auto_init: true` the role then initialises it (recovery-key mode), stores the recovery keys in SSM under the recovery CMK, stashes the `provisioner` AppRole creds in SSM, and revokes root — no human step. Any other host with `openbao_retry_join` set waits instead to join the cluster. Otherwise, run `bao operator init` once by hand and capture the recovery keys + root token into the break-glass kit and SOPS. Either way, the KMS seal auto-unseals on every restart afterwards.
4. Resolves the management token — logs in with the `provisioner` AppRole if its creds are set, else falls back to `openbao_root_token` — then asserts the provisioner AppRole + policy (idempotent; written with root on first bootstrap, self-maintaining thereafter).
5. With a management token available, flushes any pending restart, verifies the file audit device is live and configures logrotate for its log (`audit.yml`).
6. Reconciles the PKI (mount, tune, root CA once, URLs, issuing roles).
7. Optionally swaps the bootstrap listener cert for one issued by the internal CA (guarded on a `.ca-issued` marker), so Caddy can verify the upstream against the CA.
8. Writes the named ACL policies, enables the kv-v2 mounts, and writes the app AppRoles, minting and storing creds in SSM for any whose parameter doesn't exist yet.
9. Optionally configures OIDC login (auth method, config, roles, group mappings).
10. Optionally configures daily raft snapshots: a snapshot-only AppRole (secret_id generated once, guarded on its creds file), the uploader creds, the snapshot script, and a systemd service + timer.
11. Optionally configures the SSH CA (engine, CA keypair once, signing roles; `principals_from_oidc` roles look up the OIDC accessor).
12. On a first auto-init run only, revokes the bootstrap root token.

## Example

```yaml
- hosts: openbao
  become: true
  roles:
    - role: openbao
      vars:
        openbao_api_addr: "https://10.30.0.10:8200"
        openbao_cluster_addr: "https://10.30.0.10:8201"
        openbao_kms_key_id: "{{ vault_openbao_kms_key_id }}"
        openbao_aws_region: eu-west-2
        openbao_aws_access_key_id: "{{ vault_openbao_seal_access_key }}"
        openbao_aws_secret_access_key: "{{ vault_openbao_seal_secret_key }}"
        openbao_root_token: "{{ vault_openbao_root_token }}"
        openbao_pki_root_common_name: "Lab Root CA"
        openbao_pki_issuing_url: "https://pki.example.com/ca"
        openbao_pki_crl_url: "https://pki.example.com/crl"
        openbao_pki_roles:
          - name: lab
            allowed_domains: "example.com"
            allow_subdomains: true
            max_ttl: "720h"
        openbao_listener_cert_role: lab
        openbao_listener_common_name: openbao.example.com
        openbao_listener_ip_sans: "10.30.0.10"
```

## Notes

- The whole PKI/listener-cert/OIDC/SSH/snapshot reconcile is gated on a management token being resolvable (the provisioner AppRole or `openbao_root_token`). Without auto-init both stay empty until after the manual `bao operator init`, so the reconcile stays skipped until then; with `openbao_auto_init: true` the first run uses the in-memory bootstrap root token.
- The `provisioner` AppRole is the non-root identity the reconcile runs as. Its policy is path-scoped — enough to provision, with `sudo` only on `sys/mounts/*`, `sys/auth/*`, and `sys/audit`/`sys/audit/*` (OpenBao requires it to mount engines, enable auth methods, and enable audit devices), and no delete, no seal/raw/step-down, no token-root. So once its creds are stored, the standing root token can be revoked (regenerate it later via `bao operator generate-root` + recovery keys).
- The root CA and the SSH CA are generated exactly once and never regenerated (guarded), so re-runs and post-restore runs preserve trust continuity across a rebuild. Regenerating either would invalidate all existing trust.
- Restore mode (`openbao_restore_snapshot`, with `openbao_auto_init: true`) brings a fresh node up on another node's data. The role initialises it, keeps that init's recovery keys and root token in memory only, restores the snapshot with `-force`, waits for the KMS seal to unseal the restored data, and then runs as an existing node: it reads the provisioner AppRole from `openbao_ssm_provisioner_param` and reconciles as usual. OpenBao keeps the recovery key inside the raft data, so the restore brings the old one back and the role never writes the recovery or AppRole parameters. The host needs the snapshot's unseal key. A node that is already initialised is never restored over. `tests/restore.yml` proves all of this on moto.
- Under auto-init only `openbao_init_host` initialises a fresh cluster. Every node of a new cluster reports itself uninitialised until it joins, so without the gate each one would start its own cluster and overwrite the recovery keys in SSM. Any other fresh host is left installed and uninitialised, writes nothing to SSM, and fails the run if asked to restore a snapshot. The default is each host itself, so a single node behaves as before. `tests/init_host.yml` proves the gate on moto.
- With `openbao_retry_join` set, any other fresh host joins a peer through raft `retry_join` and the role waits for it to join and unseal. It then reads the provisioner AppRole from SSM and reconciles as a member, so it gets its own listener cert; standbys forward the writes to the active node. If it doesn't join within `openbao_running_retries` × `openbao_running_delay`, the run fails naming the peers, the CA and the server name. OpenBao only uses `retry_join` while a node is uninitialised, so it does nothing on a running member.
- Give the init host the peer list and the CA too. Before a fresh init host initialises, it runs `bao status` against each peer, verifying the peer's cert against `openbao_retry_join_ca_pem` under `openbao_retry_join_tls_servername` as `retry_join` does. If any verified peer reports itself initialised, a cluster already exists, so it joins that instead. Without this, an init host rebuilt on empty storage would start a second cluster and overwrite the recovery keys in SSM. The very first run has no CA yet and skips the check, as there's no cluster to find.
- When no peer verifies as initialised, the init host asks SSM. The first init writes `openbao_ssm_provisioner_param`, so if that parameter exists, a cluster was initialised before, and the run fails rather than start a second one. That covers a rebuild during a network partition, with every peer down, without the CA, and a single node rebuilt on empty storage. Only a definite `ParameterNotFound` lets it initialise: any other SSM error fails the run too. The ways on are to bring a peer back, restore a snapshot (`openbao_restore_snapshot`), or, once the old cluster is gone for good, pass `-e openbao_replace_lost_cluster=true` for one run, which overwrites its recovery keys in SSM. The check needs only `ssm:GetParameter` on the provisioner parameter, which the role already reads on every run, and it never decrypts it.
- With `openbao_retry_join` set, the role refuses a batch of more than one host, so converge members with `serial: 1`. A parallel batch writes the same cluster state from every member at once (OpenBao answers `transaction commit failed`), and a config or package change would restart every member together, taking the cluster down.
- `tests/retry_join.yml` builds three members on moto, fails the leader over, rebuilds the init host on empty storage and checks it rejoins with the recovery keys untouched, refuses a two-member batch, and shows a host trusting the wrong CA is refused. With every member down it shows the SSM check refusing an init, refusing when SSM can't be reached, and letting `openbao_replace_lost_cluster` through.
- The listener cert is issued once and guarded on `.ca-issued`; delete the marker (or the future renewal timer) to rotate before expiry.
- The snapshot AppRole `secret_id` is generated once and guarded on its creds file, so re-runs don't rotate it.
- An app AppRole's creds are stored once and never overwritten, so the copy its consumer fetches stays valid. The check reads only the parameter's version, never decrypting it. The unseal identity needs `ssm:GetParameter` and `ssm:PutParameter` on each `ssm_param`. A restore brings the old AppRoles back, so the stored creds still work; after `openbao_replace_lost_cluster` they don't, so delete each `ssm_param` and the next run stores fresh ones. To rotate, delete the parameter and converge: before minting, the role destroys every secret_id the AppRole already holds, so the old one stops working (as does one left by a store that failed). `tests/kv_approles.yml` proves on moto that the creds are stored once, log in, read their path and nothing else, can't write, and that a rotation revokes the old secret_id.
- `disable_mlock` is set because the unprivileged LXC container can't grant `CAP_IPC_LOCK`; the unit's `MemorySwapMax=0` keeps secrets off swap.
- `Restart openbao` re-reads config and (once initialised) auto-unseals via KMS — no manual unseal needed.
