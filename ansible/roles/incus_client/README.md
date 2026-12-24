# incus_client

Writes an incus CLI config directory for a host whose programs drive one
Incus remote over TLS. The client key is generated on the host and never
leaves it; the self-signed client certificate is fetched back to the control
node, where the deploy commits it for the cluster to trust (Terraform's
`incus_certificate`, usually `restricted` to some projects). The server
certificate is pinned, so the remote is never trusted on first use. Programs
use it with `INCUS_CONF=<dir>`.

The role installs no incus CLI: the programs that use the directory bring
their own (a job image, say).

## Requirements

Debian or Ubuntu, as root (or `become`). `community.crypto` on the control
node.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `incus_client_dir` | `""` | The config directory. Required. |
| `incus_client_cert_name` | `inventory_hostname` | The client certificate's common name. |
| `incus_client_cert_days` | `3650` | The self-signed certificate's lifetime. |
| `incus_client_remote_name` | `lab` | The remote's name, also the default remote. |
| `incus_client_remote_address` | `""` | The remote's address; port 8443 is added. Required. |
| `incus_client_remote_project` | `default` | The remote's default project. |
| `incus_client_server_cert` | `""` | The cluster's PEM server certificate. Required. |
| `incus_client_cert_dest` | `""` | Where on the control node the client certificate is fetched to. Required. |

## Dependencies

None.

## What it does

1. Asserts the server certificate, directory, address and fetch path are set.
2. Installs `python3-cryptography` for the certificate tasks.
3. Creates `<dir>` and `<dir>/servercerts`, root `0700`.
4. Generates `client.key` (ECC secp384r1, `0600`) once, and a self-signed
   `client.crt` for the common name, valid for client auth only.
5. Fetches `client.crt` to `incus_client_cert_dest`.
6. Pins the server certificate as `servercerts/<remote>.crt` and writes
   `config.yml` naming the one remote (plus the public `images` remote).

## Example

```yaml
- hosts: deploy_runner
  roles:
    - role: incus_client
      vars:
        incus_client_dir: /etc/deploy-runner/incus
        incus_client_remote_address: 10.0.0.10
        incus_client_server_cert: "{{ lookup('file', '~/.config/incus/servercerts/lab.crt') }}"
        incus_client_cert_dest: "{{ inventory_dir }}/../files/deploy-runner.crt"
```

## Notes

- The incus CLI rewrites `config.yml` in its own layout as it runs. A
  program that can only read the directory (a read-only mount) should copy
  it somewhere writable and point `INCUS_CONF` there.
- Rerunning the role keeps the key and certificate; delete both to rotate,
  then commit the new certificate and apply the trust.

## Tests

`tests/incus_client.yml` (see its header), from `ansible/`:

```sh
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, -c local \
  roles/incus_client/tests/incus_client.yml
```
