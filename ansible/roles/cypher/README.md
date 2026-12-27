# cypher

One part of Cypher, an assistant that watches a home lab, in a container of its
own. Cypher has four parts: the database, the gate that decides what may run,
the collector that reads monitoring, and Cypher itself, which serves the page.
Each one can reach only what it needs, so taking one over doesn't give you the
rest.

## Requirements

- Debian 13 for each part, with systemd.
- Ansible has to reach the hosts some other way than the network, such as
  through Incus. The firewall allows no SSH unless you list it.
- Git and Go on the control node, which builds the programs. The Go version has
  to match the one in Cypher's `go.mod`, as nothing is downloaded to fit it.
- A certificate and key for Postgres, already on the database's host, that name
  its IPv4 address. Postgres has to be able to read the key.
- A proxy that signs people in, in front of Cypher's page.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `cypher_part` | `""` | `database`, `gate`, `collector` or `cypher`. |
| `cypher_source_repo` | `""` | The Git repository to build from. |
| `cypher_source_version` | `""` | The full commit to build. Branches and tags are refused. |
| `cypher_goarch` | `amd64` | The architecture to build for. |
| `cypher_database_address` | `""` | The database's IPv4 address. |
| `cypher_database_name` | `cypher` | The database's name. |
| `cypher_postgres_version` | `"17"` | Debian's own Postgres version. |
| `cypher_database_tls_cert` | `""` | On the database: the path of its certificate. |
| `cypher_database_tls_key` | `""` | On the database: the path of its key. |
| `cypher_database_clients` | `{}` | On the database: for `gate`, `collector` and `cypher`, the `address` it connects from and its `password`, of at least 20 characters. |
| `cypher_database_ca_pem` | `""` | The PEM of the authority that signed the certificate. |
| `cypher_database_password` | `""` | On the other parts: the password. |
| `cypher_private_names` | `[]` | Names to take out of everything that's stored or sent to a model. Required for `collector` and `cypher`. |
| `cypher_settings` | `{}` | The part's own settings, as in Cypher's `examples/`. |
| `cypher_secrets` | `{}` | Files to write in `/etc/cypher/secrets`, by name. |
| `cypher_outbound` | `[]` | Where else the part may connect. Each entry has `to`, a list of IPv4 addresses, and `port`. |
| `cypher_claude_api_key` | `""` | For `cypher`: its key for the Claude API. |
| `cypher_claude_proxy` | `""` | For `cypher`: the proxy to the Claude API, as `http://address:port`. |
| `cypher_access_proxies` | `[]` | For `cypher`: each address that signs people in. Nobody else reaches the page. |
| `cypher_host_inbound` | `[]` | Who else may connect to the host, as in `strict_firewall`. |
| `cypher_host_outbound` | `[]` | What the host's own users may connect to, as in `strict_firewall`. |

## Dependencies

`strict_firewall`, which the role applies itself.

## What it does

On the database it installs Postgres and allows each login from one address,
over TLS 1.3, to Cypher's database only. It runs Cypher's `setup.sql`, sets the
logins' passwords and applies the migrations. The login that owns the tables can
sign in only while the migrations run, with a new password each time.

On each other part it makes a user, sets the firewall, builds and installs the
program, and writes its settings and secrets so that only that user can read
them. The service doesn't start if the firewall isn't loaded.

## Example

```yaml
- hosts: cypher_database
  roles: [cypher]

- hosts: cypher_gate:cypher_collector:cypher_web
  roles: [cypher]
```

```yaml
# host_vars for the page
cypher_part: cypher
cypher_source_repo: https://git.example.com/cypher/cypher.git
cypher_source_version: 0123456789abcdef0123456789abcdef01234567
cypher_database_address: 192.0.2.11
cypher_database_password: "{{ vault_cypher_password }}"
cypher_database_ca_pem: "{{ internal_ca_pem }}"
cypher_private_names: "{{ vault_client_names }}"
cypher_claude_api_key: "{{ vault_claude_api_key }}"
cypher_claude_proxy: http://192.0.2.30:3128
cypher_access_proxies: [192.0.2.21, 192.0.2.22]
cypher_settings:
  timezone: Europe/London
  access: {header: X-Forwarded-User, owner: alex, origin: "https://cypher.example.com"}
```

## Notes

- A private name is found in any case, inside a host name, and with any
  punctuation or none between its words. "Example & Sons" also covers
  `example-sons-fw01`. Another spelling needs its own entry: initials, "and" for
  "&", or a letter without its accent.
- A short name can match inside ordinary words, so list a longer form where
  there is one.
- An empty or missing list stops the run before it changes anything. A refusal
  says which setting is wrong and never shows its value.
- Ansible doesn't print the names or the secrets, even with `--diff -vvv`.
- Restoring a backup isn't covered. The database holds the briefings, the
  conversation's jobs and what was spent.
- The Molecule scenario builds small stand-ins for the programs, so it needs
  nothing from Cypher's repository. To test the real ones, set
  `CYPHER_TEST_REPO` and `CYPHER_TEST_VERSION`.
