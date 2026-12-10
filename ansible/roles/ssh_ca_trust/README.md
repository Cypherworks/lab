# ssh_ca_trust

Configures sshd to trust an OpenBao SSH CA for user certificates by installing the CA public key and an additive `TrustedUserCAKeys` drop-in.

Part of the [`lab`](https://github.com/Cypherworks/lab) mechanism library: a generic, parameterised role. Supply site data (IPs, secrets, hostnames) from your inventory and SOPS, not from the role.

## Requirements

- Debian/Ubuntu host whose `sshd_config` keeps its default `Include /etc/ssh/sshd_config.d/*.conf` line.
- Core `ansible.builtin` modules only: `copy` and `shell`.
- `/usr/sbin/sshd` present for config validation.
- Privilege escalation (`become`) to root.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `ssh_ca_public_key` | `""` | The CA public key from OpenBao (`bao read -field=public_key ssh-client-signer/config/ca`). Site data; empty string makes the whole role a no-op. |
| `ssh_ca_trust_file` | `/etc/ssh/openbao_ssh_ca.pub` | Path the CA public key is written to. |
| `ssh_ca_dropin_file` | `/etc/ssh/sshd_config.d/50-openbao-ca.conf` | Path of the sshd drop-in that adds the trust directive. |
| `ssh_ca_sshd_service` | `ssh` | systemd unit for the SSH daemon (Debian/Ubuntu: `ssh`; some distros: `sshd`). |
| `ssh_ca_principals_user` | `""` | One local user whose certs must carry a principal from `ssh_ca_principals` instead of its username, such as the automation account. Set together with `ssh_ca_principals`, or leave both empty. |
| `ssh_ca_principals` | `[]` | The principals that user's certs may carry, such as a per-host name. No whitespace, commas or patterns. |
| `ssh_ca_principals_file` | `/etc/ssh/openbao_ca_principals` | Path of the principals file. |

`ssh_ca_public_key` is the only value that must be supplied. It is a public key, not a secret, but it comes from site infrastructure (OpenBao) rather than the role.

## Dependencies

None.

## What it does

It first checks the principals settings and fails the run, before touching the host, if only one of the pair is set, the user isn't a plain username, or a principal holds whitespace, a comma or a pattern. Every other task is guarded on `ssh_ca_public_key | length > 0`, so an empty key leaves the host untouched.

1. Writes `ssh_ca_public_key` to `ssh_ca_trust_file` (root:root, mode `0644`).
2. With `ssh_ca_principals_user` set, writes `ssh_ca_principals` one per line to `ssh_ca_principals_file` (root:root, mode `0644`); with it empty, removes that file.
3. Writes an additive drop-in at `ssh_ca_dropin_file` (root:root, mode `0644`) containing a `TrustedUserCAKeys` directive pointing at the trust file and, with `ssh_ca_principals_user` set, a `Match User` block that points that user's `AuthorizedPrincipalsFile` at the principals file.

Without a principals file sshd accepts a cert for a user when the cert lists the username as a principal, so a cert for `ansible` works on every host that trusts the CA. With one, sshd ignores the username and wants one of the file's names instead, and refuses every cert when the file is missing. The `Match` block keeps that to the one user, so people's own certs still match on their username. sshd ends a `Match` block at the end of the drop-in it's in, so it can't capture the directives that follow the `Include` line in `sshd_config`.

The CA key and drop-in tasks notify the `Reload sshd` handler, which runs `/usr/sbin/sshd -t && systemctl reload <service>` as one command: validation gates the reload, so a bad config short-circuits, the handler fails loudly, and the running sshd keeps serving its last-good config.

## Example

```yaml
- hosts: ssh_ca_clients
  roles:
    - role: ssh_ca_trust
      vars:
        ssh_ca_public_key: "{{ vault_openbao_ssh_ca_public_key }}"
        ssh_ca_principals_user: deploy
        ssh_ca_principals: ["host-{{ inventory_hostname }}"]
```

## Notes

The role writes only a `TrustedUserCAKeys` directive and, when asked, one user's `AuthorizedPrincipalsFile`. It never touches `PubkeyAuthentication`, `AuthorizedKeysFile`, or `AuthenticationMethods`, so existing key-based logins (the ansible user) are unaffected; certificate trust is purely additive. Holding a user to principals narrows only that user's cert logins, never its key logins.

Tests: `tests/principals.yml` logs in over real SSH with certs from a test CA (see its header for what it proves and how to run it).

Reload, not restart, means live SSH connections are not dropped when trust is applied or updated.

The drop-in depends on the stock `Include /etc/ssh/sshd_config.d/*.conf` line in `sshd_config`. If a hardening layer removes that include, the trust directive will not take effect.
