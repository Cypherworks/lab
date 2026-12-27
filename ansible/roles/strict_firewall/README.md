# strict_firewall

A host firewall for a container with one job. It refuses every connection, in
and out, unless a rule lists it, and a rule for a connection out also names the
user that may make it. So a program that's taken over can reach only what its
own user could.

## Requirements

Debian 13. Ansible has to reach the host some other way than the network, such
as through Incus, because the role allows no SSH unless you list it. Each user
in a rule has to exist already.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `strict_firewall_inbound` | `[]` | Who may connect in. Each entry has `from`, a list of IPv4 addresses, and `port`. |
| `strict_firewall_outbound` | `[]` | Who may connect out. Each entry has `user`, `to`, a list of IPv4 addresses, and `port`. |

## Dependencies

None.

## What it does

It writes `/etc/nftables.conf`, checks it with `nft --check` before it replaces
the old one, and loads it at every boot. It loads it at once too if the rules in
force differ, whoever changed them. Loopback and replies always
pass. IPv6, UDP and anything else that isn't listed is refused, DNS included.

A refused connection out fails at once. A refused connection in gets no answer.

## Example

```yaml
- hosts: collector
  roles:
    - role: strict_firewall
      vars:
        strict_firewall_inbound:
          - {from: [192.0.2.70], port: 9100}
        strict_firewall_outbound:
          - {user: collector, to: [192.0.2.11], port: 5432}
```

## Notes

A connection that's already open survives a change of rules. Restart its program
to close it.

apt can't get out afterwards unless a rule lists its user, `_apt`, and a proxy.

Root in the container can change the rules, so run its programs as other users.
The `cypher` role's Molecule scenario tests this role: every pair of user and
address there is tried, allowed or not.
