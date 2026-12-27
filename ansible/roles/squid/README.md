# squid

A forward proxy that only tunnels. A client from `squid_clients` may send
`CONNECT` for a name in `squid_allowed_domains` on a port in
`squid_allowed_ports`, and Squid opens a TCP tunnel for it. Everything else
is refused with 403: plain HTTP requests, other names, other ports, an
address instead of a name, any name that resolves to an address that isn't
public unicast (private, loopback, link-local, multicast, reserved,
benchmarking, `::`, v4-mapped, NAT64 or 6to4), and any other client. Nothing is cached and TLS is never
decrypted, so the client checks the far end's certificate itself.

Names are matched as the client sent them (`dstdomain -n`), never by
reverse lookup, so an allowed name's address can't be used to reach
something else on it. A leading dot (`.example.com`) allows subdomains; a
bare name allows only itself.

`squid_client_rules` gives other clients names of their own. They can't
reach the names in `squid_allowed_domains`, and `squid_clients` can't reach
theirs. A name is looked up only once it's known to be allowed for that
client, so a client can't use lookups to carry data out.

Each request is logged to syslog (`daemon.info`, identifier `squid`), so
the journal holds it and the host's log shipping carries it on. Squid's own
`cache.log` stays in `/var/log/squid`.

The role checks its config with `squid -k parse` before writing it, so a bad
change never replaces a good one, and refuses empty clients, names or ports.

## Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `squid_port` | `3128` | Port it listens on, on every address. |
| `squid_clients` | `[]` | Required. Client addresses or CIDRs allowed to use it. |
| `squid_allowed_domains` | `[]` | Required. Names a client may reach; a leading dot allows subdomains. |
| `squid_allowed_ports` | `[443]` | Ports a client may tunnel to. |
| `squid_client_rules` | `[]` | More clients, each group with its own names. Each entry has `clients` and `domains`, written as above. |

## Example

```yaml
- hosts: egress_proxies
  become: true
  roles:
    - role: squid
      vars:
        squid_clients: [10.0.56.0/24]
        squid_allowed_domains: [api.anthropic.com, github.com]
        squid_client_rules:
          - {clients: [10.0.30.5], domains: [deb.debian.org]}
```

For a pair, put a `keepalived` VIP in front and point clients at it.

## Tests

`tests/proxy.yml` runs the role on systemd in a Debian 13 container and
checks every refusal above against real requests, that a second run changes
nothing, and that an empty allowlist or client rule is refused. From `ansible/`:

```bash
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, -c local roles/squid/tests/proxy.yml
```
