# openbao_cert

Issues a host's TLS cert from OpenBao PKI and keeps it current. Each run reads the
cert the host already holds and reissues only when it is missing, has fewer than
`openbao_cert_renew_days` left, names a different common name or SANs, or was issued
by a CA other than the one OpenBao serves now (a rebuilt PKI). A re-run with nothing
due changes nothing, and any deploy inside the renewal window renews it.

Part of the `lab` mechanism library: callers pass the cert's name, directory and
names; the deploy supplies OpenBao's address, the PKI role and the SSM parameter.

## How it works

Issuance runs on the controller (`delegate_to: localhost`). It reads the AppRole
(`{"role_id", "secret_id"}` JSON) from SSM with the AWS CLI, logs in once for all the
hosts that need a cert, and issues each host its own. The AppRole secret and the AWS
access never reach the host; only the finished cert and key do. The SSM read, login
and issue run under `no_log`, and the task after each reports a failure's cause
without the secret.

On the host it writes `<dir>/<name>.key` (0600), `<name>.crt` and `<name>-ca.crt`
(OpenBao's CA, for clients on the host to verify against), all owned by
`openbao_cert_owner`/`_group`. With `openbao_cert_metrics_dir` set it also creates
that directory if it's missing and writes `openbao-cert-<name>.prom` there, holding
`tls_cert_not_after_seconds{cert="<name>"}`, so an alert can see a cert nobody has
renewed.

After the role, `openbao_cert_needs_issue` is true on each host that got a new cert
this run, so a caller can reload whatever serves it.

Every call to OpenBao verifies TLS: the CA fetch, the AppRole login and the issue.
The CA fetch is included because the CA it returns is what clients on the host trust,
so an unchecked fetch would let anyone on the path swap it. By default the controller
checks OpenBao's cert against its system trust store, which is enough when a publicly
trusted cert fronts OpenBao (the lab's Caddy route, with its ACME wildcard). There is
no switch to turn verification off; see below for a private CA.

### Hosts sharing one cert

Hosts that serve one name between them, such as the nodes a client fails over
across, can hold one cert. List all of them in `openbao_cert_shared_hosts`, with SANs
that cover every one. Each host then reads the cert every listed host holds and keeps
the first one that passes the checks above, in list order; a listed host that's down
or has no cert drops out of the choice. Only when none passes does the batch issue a
cert, once, and every host in it writes that one. A host that holds no cert or a
different one (a rebuild, say) takes the chosen holder's cert and key, read from that
host through the controller.

This works under `serial`, since each batch reads the hosts written by the ones
before it, and under `--limit`, since the list names hosts outside the play. List
every sharing host, not just the play's. A host running the role that isn't in the
list stops with a message saying so. `openbao_cert_needs_issue` stays true only where
the batch issued; a host that took another's cert shows it as a changed write.

### OpenBao behind a private CA

When the controller reaches OpenBao's own listener (`https://<openbao>:8200`), or a
front whose cert comes from a private CA, set `openbao_cert_ca_path` to a PEM file on
the controller holding that CA. For a listener on a self-signed cert, such as the
package's bootstrap cert, the file is that cert itself:

```yaml
openbao_cert_bao_addr: https://openbao-1.example.internal:8200
openbao_cert_ca_path: "{{ inventory_dir }}/files/openbao-listener-ca.pem"
```

The path is read on the controller, not on the managed host, and the file is passed
as `ca_path` to each `ansible.builtin.uri` call.

## Requirements

- The AWS CLI on the controller, and `community.crypto` (its `cryptography` comes
  with `ansible-core`).
- An AppRole whose policy may `update` `<mount>/issue/<role>`.

## Role variables

| Variable | Default | Purpose |
|---|---|---|
| `openbao_cert_bao_addr` | `""` | OpenBao's API, e.g. `https://<openbao>:8200`. |
| `openbao_cert_ca_path` | `""` | Controller-side PEM CA for OpenBao's TLS cert; empty uses the system store. |
| `openbao_cert_pki_mount` | `pki` | PKI mount to issue from. |
| `openbao_cert_pki_role` | `""` | PKI role to issue from. |
| `openbao_cert_ssm_param` | `""` | SSM parameter holding the AppRole JSON. |
| `openbao_cert_aws_env` | `{}` | Environment for the controller's AWS CLI. |
| `openbao_cert_common_name` | `""` | Common name; always a DNS SAN as well. |
| `openbao_cert_dns_sans` | `[]` | Extra DNS SANs. |
| `openbao_cert_ip_sans` | `[]` | IP SANs. |
| `openbao_cert_ttl` | `8760h` | Lifetime asked for; the PKI role caps it. |
| `openbao_cert_renew_days` | `30` | Reissue once fewer days than this are left. |
| `openbao_cert_name` | `""` | File stem, and the metric's `cert` label. |
| `openbao_cert_dir` | `""` | Directory for the files (created 0750). |
| `openbao_cert_owner` / `_group` | `root` | Owner of the directory and files. |
| `openbao_cert_shared_hosts` | `[]` | Every host that serves this one cert; empty gives each host its own. |
| `openbao_cert_metrics_dir` | `""` | node_exporter textfile dir; empty writes no metric. |

## Tests

`tests/issue.yml` issues to a throwaway Debian 13 container from a dev OpenBao, with
moto standing in for SSM. It checks the names, key, CA and metric, that a re-run
changes nothing, that a changed SAN, the renewal window and a new CA each reissue,
that a failed SSM read or a missing setting stops with a clear message and leaves
the cert alone, and that through a Caddy TLS front with its own internal CA the run
stops on certificate verification until `openbao_cert_ca_path` names that CA. Needs
Docker, the AWS CLI and internet for the images. From
`ansible/`:

```sh
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, roles/openbao_cert/tests/issue.yml
```

`tests/shared.yml` runs the role one host at a time on two containers sharing a cert.
It checks that the first run issues one cert both hold with its key, a re-run changes
nothing, a rebuilt host takes its peer's cert, a changed SAN issues once for both, a
host holding a different cert takes the first listed host's, a peer that's down
doesn't stop the run, and a host missing from the list stops with a clear message. It
uses the same services and ports as `issue.yml`, so run the two one after the other:

```sh
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, roles/openbao_cert/tests/shared.yml
```
