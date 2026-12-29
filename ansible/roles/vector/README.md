# vector

A per-host log-shipping agent. Installs [Vector](https://vector.dev/) from a pinned,
checksum-verified `.deb` and ships the systemd journal (and any extra file sources) to
VictoriaLogs via its Elasticsearch bulk ingestion endpoint. Run it on every host and
container so system and service logs land in one searchable place.

Part of the `lab` mechanism library: a generic, parameterised role. Supply the VictoriaLogs
endpoint from your inventory; the role holds no site data.

## How it works

The `.deb` ships the `vector` user and a systemd unit. The role holds the Vector package
(`dpkg_selections … selection: hold`) so unattended-upgrades can't change or autoremove it,
adds the `vector` user to
`systemd-journal` so it can read the journal, renders a single config to
`/etc/vector/vector.yaml`, and pins the service to that file with a systemd drop-in (so the
packaged default config can't also load). Logs are grouped into VictoriaLogs streams by
`host` + systemd unit.

Some logs never reach the journal. `vector_audit_to_journal` brings in the kernel's audit
events. `vector_journal_files` runs one `journal-file@` unit per file, which follows it
across rotations with `tail`. That unit may read any file but isn't root, can't write and
has no network, so Vector, which does have a network, needs no more access than the journal.
A copier starts at the end of its file: what was there before isn't shipped, nor is what's
written while it's stopped.

Vector marks a line as read only once a store has taken it. If it stops while no store can
be reached, it sends those lines again when it's back, so a line can arrive twice.

After a restart of the host, Vector reads only the new boot's journal, so lines it hadn't
sent when the host went down stay on the host. Vector 0.56 can't read earlier boots on
systemd 250 to 257, which covers Ubuntu 24.04 and Debian 13.

## Requirements

- Debian/Ubuntu with systemd; `amd64` or `arm64`.
- Network reachability to the VictoriaLogs endpoint.

## Role variables

| Variable | Default | Purpose |
|---|---|---|
| `vector_version` | `0.56.0` | Pinned Vector version. |
| `vector_arch` | derived | `amd64` on x86_64, else `arm64`. |
| `vector_deb_checksums` | (per-arch) | SHA256 of each `.deb`, verified on download. |
| `vector_fetch_on_controller` | `false` | Download the `.deb` on the controller and copy it over, for a host with no route to GitHub (one behind an allowlisting proxy). Same pin and checksum. |
| `vector_controller_dir` | `~/.cache/lab-vector` | The controller's own directory for that download, made `0700`. Either way the host checks the package's sha256 again just before installing it. |
| `vector_victorialogs_endpoints` | `[]` | Required. Each VictoriaLogs replica's `host:port` (e.g. `[192.0.2.50:9428]`), all in one sink. A batch that fails on a replica that is down still lands through another (`tests/signed_ingest.yml`). The role refuses the old single `vector_victorialogs_endpoint`, so a stale inventory fails rather than ships nowhere. |
| `vector_victorialogs_scheme` | `http` | `https` for a host that reaches VictoriaLogs through a TLS proxy. Give a host on an untrusted network a proxy route limited to `/insert/elasticsearch/_bulk`, not the port, so its password crosses that network inside TLS and nothing else on the port is in reach. Set `vector_victorialogs_endpoints` to the proxy's `host:443`. |
| `vector_victorialogs_user` | `""` | Who the agent signs in as, with basic auth, to a vmauth in front of VictoriaLogs (the monitoring role's VictoriaLogs writers). Empty sends no credentials. |
| `vector_victorialogs_password` | `""` | Secret. Its password, required with a user; kept in the `0640` `root:vector` config. A `$` in it reaches vmauth as written. |
| `vector_stream_fields` | `host,_SYSTEMD_UNIT` | Fields VictoriaLogs groups streams by. |
| `vector_audit_to_journal` | `false` | Open journald's audit socket, so the kernel's audit events reach the journal and ship. auditd keeps its own log as well. For the machine itself: a container gets no audit events. |
| `vector_journal_files` | `[]` | Log files under `/var/log` to copy into the journal, and so ship, each line under the file's path as `SYSLOG_IDENTIFIER`. Whole paths, no wildcards. For files Vector's user can't read. |
| `vector_journal_keep_time` | `""` | How long the host keeps its own journal, as systemd writes it, such as `3day`. Whole files go, one a day, so lines last up to a day longer. |
| `vector_journal_keep_size` | `""` | How big the host lets its journal grow, such as `500M`. The older lines go first. |
| `vector_file_sources` | `[]` | Extra file sources: `{ id, path }` (glob). Vector's own user has to be able to read them. |

## Example

```yaml
- hosts: all
  roles:
    - role: vector
  vars:
    vector_victorialogs_endpoints: ["192.0.2.50:9428", "192.0.2.51:9428"]
    vector_file_sources:
      - { id: nginx, path: "/var/log/nginx/*.log" }
```

## Tests

`molecule test` applies the role twice on Ubuntu 24.04 and Debian 13, shipping to a real
VictoriaLogs, and checks what arrives. It can't check an audit event, as the kernel only
hands those to the machine's own network namespace.

`tests/signed_ingest.yml` and `tests/https_ingest.yml` ship through real
VictoriaLogs behind vmauth. `tests/offline_install.yml` installs Vector on a
systemd host with no route out, through the controller. From `ansible/`:

```bash
ANSIBLE_ROLES_PATH=$PWD/roles ansible-playbook -i localhost, -c local roles/vector/tests/offline_install.yml
```
