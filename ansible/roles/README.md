# Ansible roles

Generic, parameterised roles. Each is a mechanism: it takes behaviour from variables and defaults and expects site data (addresses, hostnames, secrets) from the consuming inventory and SOPS. Each role has its own README with variables, dependencies, and an example.

The grouped index with one-line descriptions is in the [repository README](../../README.md#ansible-roles).

| Role | Purpose |
|------|---------|
| `base` | Baseline OS configuration for every host. |
| `firewall` | Host firewall (ufw): default-deny inbound, SSH left open, each host's rules from its variables. |
| `docker` | Docker Engine and Compose v2. Shared dependency. |
| `unattended_upgrades` | Automatic security updates with a quiet-window reboot. |
| `apt_maintenance` | Weekly upgrade from every origin and a reboot, in a per-host slot behind a health gate. |
| `apt_proxy` | Sends apt through a proxy, fetching mirrors over https so a CONNECT-only proxy can carry them. |
| `ssh_ca_trust` | Trust an SSH CA for user certificates via an additive sshd drop-in. |
| `sssd` | SSSD LDAP client against an Authentik LDAP outpost. |
| `tailscale` | Join a host to a Headscale/Tailscale overlay. |
| `oob_tunnel` | Break-glass out-of-band access over a persistent outbound reverse SSH tunnel. |
| `blocky` | DNS frontend with blocklists, forwarding to a local recursive resolver. |
| `unbound` | Recursive validating resolver on loopback. |
| `keepalived` | VRRP floating VIP for an active/passive pair, with an optional service health check. |
| `caddy` | Caddy reverse-proxy configuration and trusted internal CAs. |
| `sni_router` | L4 SNI passthrough router (nginx stream). |
| `squid` | Forward proxy that only tunnels CONNECT to allowlisted names, for hosts with no other way out. |
| `strict_firewall` | Host firewall that refuses everything unlisted, both ways, and ties each connection out to a user. |
| `headscale` | Headscale control server with optional OIDC. |
| `etcd` | etcd cluster serving as the Patroni configuration store. |
| `postgres_patroni` | PostgreSQL under Patroni with automatic failover. |
| `haproxy_patroni` | Node-local HAProxy routing to the Patroni primary and Redis master. |
| `redis_sentinel` | Redis with Sentinel for automatic master promotion. |
| `incus` | Incus (CLI and API, no web UI) with per-VLAN bridges, storage, and optional clustering. |
| `proxmox` | Standalone Proxmox VE host (PVE 9.x / Debian 13) on a stock install. |
| `esxi` | Standalone ESXi 8 host on a stock install. |
| `vcsa` | vCenter Server Appliance deployed onto a standalone ESXi host, with a CA-signed machine SSL certificate. |
| `vcenter_cluster` | vCenter Datacenter and Cluster (HA/DRS/vSAN off) with the ESXi host added. |
| `vcenter_oidc` | vCenter identity provider federation against an external OIDC provider. |
| `openbao` | OpenBao secrets manager — PKI, KMS auto-unseal, OIDC, SSH CA, snapshots. |
| `openbao_cert` | A host's TLS cert from OpenBao PKI, reissued only when due. |
| `authentik_app` | Authentik app tier against an external HA database, with an LDAP outpost. |
| `monitoring` | VictoriaMetrics, vmalert, Alertmanager, VictoriaLogs, and exporters. |
| `node_exporter` | Prometheus node_exporter on bare-metal hosts. |
| `cable_modem_metrics` | A cable modem's upstream and downstream line state for node_exporter's textfile collector. |
| `vector` | Per-host log shipping of the systemd journal to VictoriaLogs, with audit events and chosen files brought into it. |
| `journal_pull` | Copies a host's journal to the control host, for a host that can't ship its own. |
| `unifi_controller` | Self-hosted UniFi Network controller and MongoDB. |
| `vaultwarden` | Vaultwarden password manager. |
| `speedtest` | Speedtest Tracker with a Prometheus endpoint. |
| `searxng` | Private SearXNG metasearch, stateless, so two hosts behind one proxy make a pair. |
| `forgejo` | Forgejo git forge on SQLite, signing in through an OpenID Connect provider, with a dump script for backups. |
| `snipe_it` | Snipe-IT asset register with a MariaDB sidecar, secrets as files, SAML-only sign-in once set up, with a backup script. |
| `go2rtc` | go2rtc camera restream to browsers over MSE, with optional H.264 transcode. |
| `kiosk` | Fullscreen Chromium kiosk (X11) on a headless Ubuntu host, as a systemd service. |
| `cypher` | One part of Cypher, a home lab assistant, in a container that can reach only what the part needs. |
| `cypher_speech` | Cypher's own voice: a speech service in a container that can reach nothing. |
| `wol` | Wake-on-LAN web app for powering on burst hosts. |
| `github_runner` | Self-hosted, ephemeral GitHub Actions runner as a container on a Docker host. |
| `github_jit_runner` | Native GitHub Actions runner that runs one job from a JIT config handed in at runtime, for hosts reset after every job. |
| `forgejo_ephemeral_runner` | Forgejo Actions runner that takes one job per boot on the host from a runner file handed in at runtime, for hosts reset after every job. |
| `forgejo_runner` | Long-lived Forgejo Actions runner that runs each job in a fresh, socketless container from a job image built on the host. |
| `incus_client` | incus CLI config directory for one TLS remote: host-generated key, fetched client certificate, pinned server certificate. |
| `deploy_box` | Service that runs the repairs an incident tracker holds, with Ansible, from merged code alone. |
| `runner_supervisor` | Per-VM service that resets an Incus VM to its golden snapshot after every job and registers it as an ephemeral Forgejo runner. |
| `infra_runner` | x86_64 Linux control host an operator runs the estate's Terraform and Ansible from. |
| `s3_backup` | Scheduled backup to S3 via a systemd oneshot and timer. |
| `rpi_poe_fan` | Quiet PoE HAT fan thresholds. |
| `rpi_radios` | Disable onboard WiFi and Bluetooth at firmware level. |
