# lab

A library of generic, parameterised infrastructure-as-code for building a secure-by-design network, virtualisation platform, and service estate. It holds mechanism only: Ansible roles and Terraform modules with no site data. Addresses, hostnames, account IDs, and secrets are supplied by a separate private deployment repository that consumes this one.

The code was written for a defence/government-oriented home lab and follows secure-by-design and zero-trust principles throughout, but every role and module is a reusable building block you can adopt in your own environment.

## Design principles

- **Mechanism, not data.** Roles and modules take behaviour from variables and defaults. Site-specific values (IPs, users, secrets) stay in the consuming repository's inventory, `group_vars`/`host_vars`, and SOPS-encrypted files. Nothing in this repository is specific to one deployment.
- **Secure by design.** Default-deny where a choice exists: signups off, admin panels disabled until a token is set, additive SSH changes that never weaken authentication, secrets passed by environment file rather than written to config, and validate-before-reload on every service that supports a config check.
- **Idempotent and safe to re-run.** Destructive or identity-bearing operations are guarded so a re-run can never repeat them: certificate authorities are generated exactly once, database clusters are protected by marker files, and clustered services that rewrite their own configuration are written once and left alone.
- **Continuous re-assertion.** The design assumes these roles and modules are applied repeatedly to converge state, not run once. Steady state is a clean no-op.

## Layout

```
ansible/roles/     39 roles — OS baseline, DNS, ingress, HA data tier, virtualisation, identity, secrets, observability, CI and control hosts, backup, Pi hardware
terraform/modules/ 5 UniFi network modules — networks, firewall, switch ports, port forwards, WLANs
scripts/           host imaging and operational helpers
```

## Ansible roles

Each role has its own README with variables, dependencies, and an example. Roles are grouped by function below.

### OS baseline and access

| Role | Purpose |
|------|---------|
| [`base`](ansible/roles/base) | Hostname, packages, timezone, operator SSH keys, static netplan. Applied to every host. |
| [`docker`](ansible/roles/docker) | Docker Engine + Compose v2 from Docker's APT repository. Shared dependency. |
| [`unattended_upgrades`](ansible/roles/unattended_upgrades) | Automatic security updates with a quiet-window reboot. |
| [`apt_maintenance`](ansible/roles/apt_maintenance) | Weekly upgrade from every origin and a reboot, each host in its own slot behind a health gate, so no central run or stored credential. |
| [`apt_proxy`](ansible/roles/apt_proxy) | Sends apt through a proxy, fetching mirrors over https so a CONNECT-only proxy can carry them. |
| [`ssh_ca_trust`](ansible/roles/ssh_ca_trust) | Trust an SSH certificate authority for user certificates via an additive sshd drop-in. |
| [`sssd`](ansible/roles/sssd) | SSSD LDAP client against an Authentik LDAP outpost; identity by default, optional PAM login. |
| [`tailscale`](ansible/roles/tailscale) | Join a host to a Headscale/Tailscale overlay. |
| [`oob_tunnel`](ansible/roles/oob_tunnel) | Break-glass out-of-band access: a persistent outbound reverse SSH tunnel (autossh) to a relay's loopback, independent of the primary overlay. |

### DNS, network, and ingress

| Role | Purpose |
|------|---------|
| [`blocky`](ansible/roles/blocky) | DNS frontend with blocklists and local records, forwarding to a local recursive resolver. |
| [`unbound`](ansible/roles/unbound) | Recursive validating resolver on loopback, behind blocky. |
| [`keepalived`](ansible/roles/keepalived) | VRRP floating IP across DNS nodes with a real DNS-query health check. |
| [`caddy`](ansible/roles/caddy) | Manage the Caddy reverse-proxy configuration and trusted internal CAs; refuses requests whose Host doesn't match the TLS SNI (`strict_sni_host`). |
| [`sni_router`](ansible/roles/sni_router) | L4 SNI passthrough router (nginx stream) that terminates no TLS. |
| [`squid`](ansible/roles/squid) | Forward proxy that only tunnels CONNECT to allowlisted names, for hosts with no other way out. |
| [`strict_firewall`](ansible/roles/strict_firewall) | Host firewall that refuses everything unlisted, both ways, and ties each connection out to a user. |
| [`headscale`](ansible/roles/headscale) | Headscale control server from a pinned upstream package, with optional OIDC. |

### High-availability data tier

| Role | Purpose |
|------|---------|
| [`etcd`](ansible/roles/etcd) | etcd cluster serving as the Patroni distributed configuration store. |
| [`postgres_patroni`](ansible/roles/postgres_patroni) | PostgreSQL under Patroni with automatic failover via etcd. |
| [`haproxy_patroni`](ansible/roles/haproxy_patroni) | Node-local HAProxy routing to the current Patroni primary and Redis master. |
| [`redis_sentinel`](ansible/roles/redis_sentinel) | Redis with Sentinel for automatic master promotion. |

### Virtualisation, secrets, identity

| Role | Purpose |
|------|---------|
| [`incus`](ansible/roles/incus) | Incus (CLI and API, no web UI) with per-VLAN bridges, dedicated storage, and optional clustering. |
| [`proxmox`](ansible/roles/proxmox) | Configure a standalone Proxmox VE host (PVE 9.x / Debian 13) on top of a stock install. |
| [`esxi`](ansible/roles/esxi) | Configure a standalone ESXi 8 host on top of a stock install. |
| [`vcsa`](ansible/roles/vcsa) | Deploy a vCenter Server Appliance (VCSA 8) onto a standalone ESXi host and replace its self-issued machine SSL certificate with a CA-signed one. |
| [`vcenter_cluster`](ansible/roles/vcenter_cluster) | Create a vCenter Datacenter and Cluster (HA/DRS/vSAN off) and add the standalone ESXi host to it. |
| [`vcenter_network`](ansible/roles/vcenter_network) | Manage VM port groups (VLAN, binding, closed security policy) on an existing vSphere Distributed Switch. |
| [`vcenter_vm_ovf`](ansible/roles/vcenter_vm_ovf) | Deploy a VM from an OVA through vCenter, seeded by cloud-init, sized, and waited on for its address; plus NIC move, rename and delete for rebuilds. |
| [`technitium_dns`](ansible/roles/technitium_dns) | Technitium DNS Server with recursion, its ACL, forwarders and the HTTPS console held to code through the API; host firewall; config carry-over for rebuilds. |
| [`firewall`](ansible/roles/firewall) | Host firewall (ufw): default-deny inbound, SSH left open, each host's rules from its variables. |
| [`vcenter_oidc`](ansible/roles/vcenter_oidc) | vCenter identity provider federation against an external OIDC provider (Authentik). |
| [`openbao`](ansible/roles/openbao) | OpenBao secrets manager — PKI, AWS-KMS auto-unseal, OIDC, SSH CA, S3 snapshots. |
| [`authentik_app`](ansible/roles/authentik_app) | Authentik app tier against an external HA database, with blueprint integrations and an LDAP outpost. |

### Observability and logging

| Role | Purpose |
|------|---------|
| [`monitoring`](ansible/roles/monitoring) | VictoriaMetrics, vmalert, Alertmanager, VictoriaLogs, and exporters on one host. |
| [`node_exporter`](ansible/roles/node_exporter) | Prometheus node_exporter on bare-metal hosts. |
| [`cable_modem_metrics`](ansible/roles/cable_modem_metrics) | A DOCSIS cable modem's line state (upstream T3 timeouts, power, modulation, downstream errors, fault events) for node_exporter's textfile collector. |
| [`vector`](ansible/roles/vector) | Per-host log-shipping agent: ships the systemd journal to VictoriaLogs over the Elasticsearch bulk endpoint. |

### Applications and endpoints

| Role | Purpose |
|------|---------|
| [`unifi_controller`](ansible/roles/unifi_controller) | Self-hosted UniFi Network controller and MongoDB. |
| [`vaultwarden`](ansible/roles/vaultwarden) | Vaultwarden password manager. |
| [`speedtest`](ansible/roles/speedtest) | Speedtest Tracker with a Prometheus endpoint. |
| [`searxng`](ansible/roles/searxng) | Private SearXNG metasearch, stateless, so two hosts behind one proxy make a pair. |
| [`forgejo`](ansible/roles/forgejo) | Forgejo git forge on SQLite, signing in through an OpenID Connect provider, with a dump script for backups. |
| [`go2rtc`](ansible/roles/go2rtc) | go2rtc camera restream to browsers over MSE, with an optional H.264 transcode, frame rate limit and video filter per stream. |
| [`kiosk`](ansible/roles/kiosk) | Turn a headless Ubuntu host into a wall-mounted fullscreen Chromium kiosk (X11), managed as a systemd service. |
| [`cypher`](ansible/roles/cypher) | One part of Cypher, a home lab assistant, in a container that can reach only what the part needs. |
| [`cypher_speech`](ansible/roles/cypher_speech) | Cypher's own voice: a speech service in a container that can reach nothing. |
| [`wol`](ansible/roles/wol) | Wake-on-LAN web app for powering on burst hosts, behind the ingress. |

### CI and control hosts

| Role | Purpose |
|------|---------|
| [`github_runner`](ansible/roles/github_runner) | Self-hosted, ephemeral GitHub Actions runner as a container on a Docker host; registers against a single repository or a whole organisation, optionally into a runner group. |
| [`github_jit_runner`](ansible/roles/github_jit_runner) | Native GitHub Actions runner from the pinned tarball, holding no token: a supervisor hands in a single-job JIT config at runtime, for VMs reset after every job. |
| [`forgejo_ephemeral_runner`](ansible/roles/forgejo_ephemeral_runner) | Forgejo Actions runner (pinned `forgejo-runner` and Node) that takes one job per boot on the host, holding no token: a supervisor hands in a single-job runner file at runtime, for VMs reset after every job. |
| [`forgejo_runner`](ansible/roles/forgejo_runner) | Long-lived Forgejo Actions runner (pinned `forgejo-runner`) that runs each job in a fresh container from a job image built on the host, with no Docker socket in the job; registered once from the control node, so the API token never reaches the host. |
| [`incus_client`](ansible/roles/incus_client) | An incus CLI config directory for one TLS remote: a client key generated on the host that never leaves, a self-signed certificate fetched back for the cluster to trust, and the server certificate pinned. |
| [`deploy_box`](ansible/roles/deploy_box) | A service that asks an incident tracker for repairs and runs each once with `ansible-playbook`, from merged code alone, as a user that can change nothing it runs. |
| [`runner_supervisor`](ansible/roles/runner_supervisor) | One systemd instance per Incus VM that restores it to its golden snapshot, registers an ephemeral Forgejo runner and hands its runner file in, so the Forgejo token never enters the VM; the binary is built from `automation/` on the control node. |
| [`infra_runner`](ansible/roles/infra_runner) | x86_64 Linux control host an operator SSHes into to run Terraform and Ansible plays by hand; also the native host for the VCSA deploy. |
| [`workbench`](ansible/roles/workbench) | A machine an AI coding agent works on over SSH: the build and test toolchain, Docker, Claude Code and Playwright's Chromium, with key-only sign-in from listed addresses. |

### Backup

| Role | Purpose |
|------|---------|
| [`s3_backup`](ansible/roles/s3_backup) | Generic scheduled backup to S3: a systemd oneshot + timer that runs a caller-supplied dump command and uploads to a bucket. |

### Raspberry Pi hardware

| Role | Purpose |
|------|---------|
| [`rpi_poe_fan`](ansible/roles/rpi_poe_fan) | Quiet PoE HAT fan temperature thresholds. |
| [`rpi_radios`](ansible/roles/rpi_radios) | Disable onboard WiFi and Bluetooth at firmware level. |

## Terraform modules

Data-driven UniFi network modules. Each takes a map of objects and iterates with `for_each`. See [`terraform/modules`](terraform/modules) for the collection overview and the provider decision.

| Module | Purpose |
|--------|---------|
| [`unifi-networks`](terraform/modules/unifi-networks) | VLANs from a data map. |
| [`unifi-firewall`](terraform/modules/unifi-firewall) | USG firewall groups and rules. |
| [`unifi-switch-ports`](terraform/modules/unifi-switch-ports) | Full switch port configuration, including LACP aggregates. |
| [`unifi-port-forwards`](terraform/modules/unifi-port-forwards) | WAN-to-LAN port forwards. |
| [`unifi-wlans`](terraform/modules/unifi-wlans) | WLANs/SSIDs. |

All modules require Terraform `>= 1.10` and provider `filipowm/unifi` `1.0.0`.

## Scripts

| Script | Purpose |
|--------|---------|
| [`already-passed.py`](scripts/already-passed.py) | Say whether every job of a CI workflow already passed on this commit in its pull request, so `main` doesn't run it again. |
| [`flash-pi.sh`](scripts/flash-pi.sh) | Write an Ubuntu arm64 image to SD/USB and inject headless cloud-init for a Raspberry Pi. macOS only. |
| [`flash-x86.sh`](scripts/flash-x86.sh) | Build an Ubuntu 24.04 autoinstall USB/ISO: one generic unattended image for the headless x86 nodes, or the `sheepdip` profile for the air-gapped scanning station. macOS only. |
| [`provision-poller.sh`](scripts/provision-poller.sh) | Wait for freshly-flashed hosts to answer SSH and run a smoke check. |
| [`bao-ssh-sign.sh`](scripts/bao-ssh-sign.sh) | Sign an SSH public key with the OpenBao SSH CA for short-lived, identity-locked access. |
| [`check-sops-encrypted.sh`](scripts/check-sops-encrypted.sh) | Pre-commit guard that fails if a file that should be SOPS-encrypted is staged in plaintext. |
| [`build-caddy.sh`](scripts/build-caddy.sh) | Build Caddy with the Route53 DNS module and caddy-l4 at pinned versions, or check a binary carries them. The `caddy-release` workflow runs it on Forgejo on a `caddy-v*` tag and publishes the binary and its sha256 as a release on the GitHub mirror, where a rebuilt Caddy can fetch it without Caddy. Tested by `scripts/tests/test-build-caddy.sh`. |
| [`check-sni-host-binding.sh`](scripts/check-sni-host-binding.sh) | Probe an HTTPS ingress from outside and fail unless a Host that doesn't match the TLS SNI gets 421. |

## Using this in your own environment

These roles and modules are consumed by a separate private repository that holds your site data. There is no `requirements.yml` in this repository; roles are referenced directly.

**Ansible.** Clone this repository alongside your deployment repository and point `roles_path` at it in your `ansible.cfg`:

```ini
[defaults]
roles_path = roles:../lab/ansible/roles
```

Supply every value marked as site data or a secret in the role READMEs from your own inventory and SOPS-encrypted vars. The roles target Ubuntu (22.04/24.04) and Debian 13 hosts (the `esxi`, `vcsa` and `vcenter_*` roles target ESXi and vCenter instead) and use the `community.general`, `ansible.posix`, `community.docker`, `community.postgresql`, `community.vmware`, and `community.crypto` collections.

**Terraform.** Reference modules by Git source, pinned to a specific commit or tag:

```hcl
module "networks" {
  source = "github.com/Cypherworks/lab//terraform/modules/unifi-networks?ref=<commit-sha>"
  # ...
}
```

Pin `ref` to an immutable commit or tag, never a moving branch.

## Prerequisites

- Ansible (2.15+) with the collections listed above
- Terraform `>= 1.10`
- SOPS with an age key for encrypted variables
- For host imaging: macOS with `xorriso` (x86) and admin rights to write removable media

## Authorship

The roles, modules, and documentation in this repository were designed and written by Claude (Anthropic's Claude Code), maintained under human review and developed alongside the private deployment that consumes them. Changes land through reviewed pull requests.

## Security posture

The roles implement segmentation-friendly defaults, identity-gated access, no standing credentials in code, and CIS-aligned hardening applied by the consuming repository. Secrets are expected to be SOPS-encrypted at rest and delivered to hosts by environment file, never committed in plaintext. The full trust model and control set live in the private deployment repository's design documentation.

No warranty. Review every role and module against your own threat model and change control before use.
