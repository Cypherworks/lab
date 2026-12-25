# firewall

A host firewall with ufw: inbound denied by default, SSH left open so Ansible keeps its way in, and whatever else a host serves listed in its variables. Run it before a role that starts a service, so nothing listens unprotected.

Part of the `lab` mechanism library: a generic, parameterised role. Supply the rules from your inventory, not from the role.

## How it works

All rules go in before ufw is enabled, so default-deny can't cut the connection that's applying them. SSH is held apart from `firewall_rules`, so setting those can't drop it by accident. The role refuses to run when this run came in on a port other than `firewall_ssh_port`, or from a source that isn't in `firewall_ssh_sources` when that's set. A run that isn't over SSH, such as one against a container, skips both checks.

The variables are the whole list. After adding the declared rules, the role removes every other rule ufw holds, including ones added by hand or by another role, and SSH rules that `firewall_ssh_sources` no longer covers. To keep a rule, put it in `firewall_rules`.

Nothing is removed unless ufw lists every declared rule first, so write addresses as ufw stores them (`10.0.1.0/24`, not `10.0.1.5/24`) or the run stops there. If `firewall_ssh_sources` is set and the run's SSH source can't be read, undeclared rules are reported and left. `--check` reports what a real run would remove.

`tests/firewall.yml` runs ufw inside a throwaway container and tries each port with a real connection from clients at fixed addresses. It needs Docker, `community.docker`, and internet for its apt packages.

## Requirements

- Ubuntu or Debian with `ufw` in apt.
- `community.general`.

## Role variables

| Variable | Default | Purpose |
| --- | --- | --- |
| `firewall_enabled` | `true` | `false` writes the rules without turning ufw on. |
| `firewall_default_incoming` | `deny` | Default inbound policy. |
| `firewall_default_outgoing` | `allow` | Default outbound policy. |
| `firewall_allow_loopback` | `true` | Allow traffic on `lo`. |
| `firewall_ssh_port` | `22` | SSH port. |
| `firewall_ssh_sources` | `[]` | Who may SSH in; empty is anywhere. |
| `firewall_rules` | `[]` | The host's other rules: `port`, and optionally `proto`, `from`, `rule` and `comment`. |
