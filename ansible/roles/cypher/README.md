# cypher

One part of Cypher, an assistant that watches a home lab, in a container of its
own. Cypher has nine parts: the database, the gate that decides what may run,
the collector that reads monitoring, Cypher itself, which serves the page, the
notifier, which sends a message when something needs you, Research, which looks
things up on the web, Coder, which writes pull requests, Optimiser, which
reviews the week and proposes changes, and Builder, which runs your playbooks on
test hosts. Each one can reach only what it needs, so taking one over doesn't
give you the rest. The last five can be left out, and so can the gate's approval
page.

## Requirements

- Debian 13 for each part, with systemd.
- Ansible has to reach the hosts some other way than the network, such as
  through Incus. The firewall allows no SSH unless you list it.
- Git and Go on the control node, which builds the programs. The Go version has
  to match the one in Cypher's `go.mod`, as nothing is downloaded to fit it.
- For Builder, also [uv](https://docs.astral.sh/uv/) 0.14.0 or newer on the control
  node, which gathers the Ansible that Cypher pins, by its checksums.
- A certificate and key for Postgres, already on the database's host, that name
  its IPv4 address. Postgres has to be able to read the key.
- A proxy that signs people in, in front of Cypher's page, and of the approval
  page if there is one. That page needs a host name of its own.
- Another way out for the host's own updates. The role installs packages before
  it sets the firewall, and only when they're missing. After that apt gets out
  only if `cypher_host_outbound` lists its user, `_apt`, and a proxy.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `cypher_part` | `""` | `database`, `gate`, `collector`, `cypher`, `notifier`, `research`, `coder`, `optimiser` or `builder`. |
| `cypher_source_repo` | `""` | The Git repository to build from. An address with a user name or token in it is refused, unless it's SSH and only names the user. |
| `cypher_source_version` | `""` | The full commit to build. Branches and tags are refused. |
| `cypher_goarch` | `amd64` | The architecture to build for. |
| `cypher_database_address` | `""` | The database's IPv4 address. |
| `cypher_database_name` | `cypher` | The database's name: lower case letters, digits and `_`. |
| `cypher_postgres_version` | `"17"` | Debian's own Postgres version. |
| `cypher_database_tls_cert` | `""` | On the database: the path of its certificate. |
| `cypher_database_tls_key` | `""` | On the database: the path of its key. |
| `cypher_database_clients` | `{}` | On the database: for each of `gate`, `collector` and `cypher`, and for `notifier`, `research`, `coder`, `optimiser` and `builder` if you have them, the `address` it connects from and its `password`, of at least 20 characters. |
| `cypher_database_ca_pem` | `""` | The PEM of the authority that signed the certificate. |
| `cypher_database_password` | `""` | On the other parts: the password. |
| `cypher_private_names` | `[]` | Names to take out of everything that's stored or sent to a model. Required for every part but the database and the gate. |
| `cypher_settings` | `{}` | The part's own settings, as in Cypher's `examples/`. The role adds the rest, and adds the private names to any `redact` patterns here. |
| `cypher_secrets` | `{}` | Files to write in `/etc/cypher/secrets`, by name. |
| `cypher_outbound` | `[]` | Where else the part may connect. Each entry has `to`, a list of IPv4 addresses, and `port`. |
| `cypher_hosts` | `{}` | Names that the part looks up, each with its IPv4 address, for a host with no DNS. Only the part's own service sees them. Connecting to one also takes an entry in `cypher_outbound`. The database has no use for them. |
| `cypher_claude_api_key` | `""` | For `cypher`, `research`, `coder` and `optimiser`: its key for the Claude API. Give each one of its own. |
| `cypher_claude_proxy` | `""` | For `cypher`, `research`, `coder` and `optimiser`: the proxy to the Claude API, as `http://address:port`. |
| `cypher_access_proxies` | `[]` | For `cypher`, and for a `gate` with an approval page: each address that signs people in. Nobody else reaches the page. |
| `cypher_playbooks_repo` | `""` | For `builder`: the Git repository with your playbooks. An address with a user name or token in it is refused, unless it's SSH and only names the user. |
| `cypher_playbooks_version` | `""` | For `builder`: the full commit to use. Branches and tags are refused. |
| `cypher_playbooks_folder` | `""` | For `builder`: the folder in it that has the playbooks, with their roles and collections beside them. Empty is the top. |
| `cypher_known_hosts` | `[]` | For `builder`: each test host's own key, as a line of `known_hosts`. A host with another key is refused. |
| `cypher_host_inbound` | `[]` | Who else may connect to the host, as in `strict_firewall`. |
| `cypher_host_outbound` | `[]` | What the host's own users may connect to, as in `strict_firewall`. |

## Dependencies

`strict_firewall`, which the role applies itself.

## What it does

On the database it installs Postgres and allows each login from one address,
over TLS 1.3, to Cypher's database only. A login also works on the database's
own host, where the role tries its password. It runs Cypher's `setup.sql`, sets the
logins' passwords and applies the migrations. The login that owns the tables can
sign in only while the migrations run, with a new password each time that runs
out after 15 minutes, in case the run is cut off.

On each other part it makes a user, sets the firewall, builds and installs the
program, and writes its settings and secrets so that only that user can read
them. No service, Postgres included, starts if the firewall isn't loaded.

A service is restarted if it's older than anything it reads, and the firewall is
loaded again if the rules in force differ from the file. So a run that was cut
off is put right by the next one.

## Example

```yaml
# One bad setting stops them all, before anything changes.
- hosts: cypher
  gather_facts: false
  any_errors_fatal: true
  tasks:
    - ansible.builtin.include_role: {name: cypher, tasks_from: validate}

- hosts: cypher_database
  roles: [cypher]

- hosts: cypher_gate:cypher_collector:cypher_web:cypher_notifier:cypher_research:cypher_coder:cypher_optimiser:cypher_builder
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

The gate has an approval page only if both of these are set, and the run stops if
just one is. So don't set `cypher_access_proxies` for every host if the gate has
no page. It listens on port 8081, and Cypher's own page on 8080.

```yaml
# host_vars for the gate
cypher_access_proxies: [192.0.2.21, 192.0.2.22]
cypher_settings:
  approvals: {origin: "https://approve.example.com"}
  access: {header: X-Forwarded-User, owner: alex}
```

```yaml
# host_vars for the notifier
cypher_part: notifier
cypher_secrets: {discord-webhook: "{{ vault_discord_webhook }}"}
cypher_outbound: [{to: [192.0.2.30], port: 3128}]
cypher_settings:
  discord: {url_file: /etc/cypher/secrets/discord-webhook, proxy: "http://192.0.2.30:3128"}
  page_url: https://cypher.example.com
  approve_url: https://approve.example.com
```

Research searches on Anthropic's side, so the proxy is its only way out:

```yaml
# host_vars for Research
cypher_part: research
cypher_claude_api_key: "{{ vault_research_api_key }}"
cypher_claude_proxy: http://192.0.2.30:3128
cypher_settings:
  # A question goes to a search service, so take your own names out of it.
  redact: ['(?i)\b(?:[\w-]+\.)*example\.com\b']
```

It also needs a share of the budget on the gate, and `research: true` in the
page's `cypher_settings` to be asked anything. One look-up may cost $2, and the
gate doesn't start if Research's share of the month is less than that.

Coder also goes to the forge, with a token of its own. The part has no DNS, so
it's told that one name:

```yaml
# host_vars for Coder
cypher_part: coder
cypher_claude_api_key: "{{ vault_coder_api_key }}"
cypher_claude_proxy: http://192.0.2.30:3128
cypher_secrets: {forge-token: "{{ vault_coder_forge_token }}"}
cypher_outbound: [{to: [192.0.2.40], port: 443}]
cypher_hosts: {forge.example.com: 192.0.2.40}
cypher_settings:
  forge:
    service: {url: "https://forge.example.com", token_file: /etc/cypher/secrets/forge-token}
    repositories: {alex/notes: {base: main, fork: cypher-coder/notes}}
```

The token has to come from an account that can only read those repositories and
write to its own forks. Protect their main branches at the forge as well. It
needs a share of the gate's budget, as Research does, and the gate needs a forge
token of its own to check what Coder changed.

Optimiser is set up like Coder, with another key and another token. Its account
only needs to read. Coder makes the changes, so it needs each repository as well:

```yaml
# host_vars for Optimiser, beside the same settings as Coder's
cypher_part: optimiser
cypher_settings:
  forge:
    service: {url: "https://forge.example.com", token_file: /etc/cypher/secrets/forge-token}
    repositories: {alex/notes: {base: main, about: How the lab is set up}}
```

One review may cost $1, and the gate doesn't start if Optimiser's share of the
month is less than that. It runs when a schedule in the gate's settings says so.
That gives Coder work as well, since a small proposal goes straight to it. With
`reviews: true` in the page's settings, you can ask for the last one again.

Builder has no key for Claude and never talks to it. It runs the playbooks you
name on the hosts you name, over SSH, with a key of its own:

```yaml
# host_vars for Builder
cypher_part: builder
cypher_secrets: {ssh-key: "{{ vault_builder_ssh_key }}"}
cypher_known_hosts: ["192.0.2.51 ssh-ed25519 AAAA..."]
cypher_outbound: [{to: [192.0.2.51], port: 22}]
cypher_playbooks_repo: https://git.example.com/alex/playbooks.git
cypher_playbooks_version: 0123456789abcdef0123456789abcdef01234567
cypher_settings:
  playbooks: {update-app: {file: update-app.yml}}
  hosts: {test-01: {address: 192.0.2.51, user: automation}}
```

**No other host may accept that key.** That's what keeps Builder off production,
and only you can make sure of it. The firewall lets it connect only to what
`cypher_outbound` lists, so list your test hosts there as well, and in
`cypher_hosts` if you give them by name. A host on another port has its key under
`[192.0.2.51]:2222`.

Read a playbook before you list it. One can also run commands in Builder's own
container, where it can read that key, Builder's database password and your
private names. It can't change what the next one runs. The gate needs the same names under `hosts.test`, and cancels a
build for any other. The page needs `playbooks` and `test_hosts`, which say what
each one is, to be asked for a build.

## Notes

- Nothing can be approved until you add a passkey. Run this on the gate, and open
  the address it prints within ten minutes:
  `runuser -u cypher -- cypher-gate passkey-code --settings /etc/cypher/settings.yaml`
- To add the notifier or an agent later, apply the role to the database again
  first, which makes its login. For an agent, do the gate next, with its share.
- A private name is found in any case, inside a host name, and with any
  punctuation or none between its words. "Example & Sons" also covers
  `example-sons-fw01`, and a name that's encoded for an address, HTML or JSON.
  Another spelling needs its own entry: initials, "and" for "&", or a letter
  without its accent.
- A short name can match inside ordinary words, so list a longer form where
  there is one.
- An empty or missing list stops the run. The first play above is what makes
  that happen before any host has changed. A refusal says which setting is wrong
  and never shows its value.
- A secret that's taken out of `cypher_secrets` stays on the host until you
  delete it.
- Ansible doesn't print the names or the secrets, even with `--diff -vvv`.
- Restoring a backup isn't covered. The database holds the briefings, the
  conversation's jobs and what was spent.
- The Molecule scenario builds small stand-ins for the programs, so it needs
  nothing from Cypher's repository. To test the real ones, set
  `CYPHER_TEST_REPO` and `CYPHER_TEST_VERSION`.
