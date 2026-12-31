# monitoring

Deploys the lab observability stack (VictoriaMetrics, VictoriaLogs, vmalert, Alertmanager to Discord and healthchecks.io, plus exporters) on one Incus host via docker compose, or on several as replicas that each hold every metric.

Part of the [`lab`](https://github.com/Cypherworks/lab) mechanism library: a generic, parameterised role. Supply site data (IPs, secrets, hostnames) from your inventory and SOPS, not from the role.

## Requirements

- `community.docker` collection.
- A container/host the `docker` role can install Docker Engine and Compose v2 onto.
- Secrets (vmauth users and admin keys, Discord and healthchecks.io URLs, SNMPv3 creds, HASS token, bearer scrape tokens, UniFi controller password) supplied from SOPS.
- For unpoller, a local View Only admin on the UniFi controller, with remote access and device adoption off.
- Root via `become`.

## Role variables

### Compose and images

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_compose_dir` | `/opt/monitoring` | Host directory for the compose file, `.env`, and data/config trees. |
| `monitoring_data_dir` | `{{ monitoring_compose_dir }}/data` | Persistent data root. |
| `monitoring_config_dir` | `{{ monitoring_compose_dir }}/config` | Rendered config root (scrape, rules, Alertmanager, exporters, etc.). |
| `monitoring_vmsingle_image` | `victoriametrics/victoria-metrics:v1.102.1` | VictoriaMetrics single-node (storage). |
| `monitoring_vmagent_image` | `victoriametrics/vmagent:v1.102.1` | vmagent, which scrapes and takes writers' imports, then writes to this vmsingle and each peer's. Keep it on vmsingle's version. |
| `monitoring_vmalert_image` | `victoriametrics/vmalert:v1.102.1` | vmalert (rule evaluation). |
| `monitoring_vmauth_image` | `victoriametrics/vmauth:v1.102.1` | vmauth, the only way in to vmsingle and VictoriaLogs from outside the stack. Keep it on vmsingle's version. |
| `monitoring_alertmanager_image` | `prom/alertmanager:v0.34.2` | Alertmanager. `webhook_url_file` needs 0.28 or later. |
| `monitoring_redis_exporter_image` | `oliver006/redis_exporter:v1.62.0` | Redis exporter. |
| `monitoring_blackbox_image` | `prom/blackbox-exporter:v0.25.0` | Blackbox exporter (https probes). |
| `monitoring_snmp_exporter_image` | `prom/snmp-exporter:v0.26.0` | SNMP exporter. |
| `monitoring_unpoller_image` | `ghcr.io/unpoller/unpoller:v5.12.0` | unpoller, the UniFi controller's API as metrics. |
| `monitoring_victorialogs_image` | `victoriametrics/victoria-logs:v1.51.0` | VictoriaLogs (log storage + query). Read it in its own UI at `/select/vmui/`, behind your proxy's login, as a VictoriaLogs reader. |
| `monitoring_vlagent_image` | `victoriametrics/vlagent:v1.51.0` | vlagent, which takes syslog and, with peers, the writers' bulk ingest, and writes it to this VictoriaLogs and each peer's. Runs with `monitoring_victorialogs_syslog_port` or peers. Keep it on VictoriaLogs' version. |

### Retention and scrape

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_logging_driver` | `journald` | Docker logging driver for every service, so the host's log shipper sees the stack's own logs. |
| `monitoring_retention` | `"30d"` | Metric retention. Modest, given constrained storage. |
| `monitoring_logs_retention` | `"30d"` | VictoriaLogs retention, on the same constrained budget. |
| `monitoring_victorialogs_syslog_port` | `null` | Host UDP port published to vlagent's syslog listener, for devices with no log shipper. Lines are stamped on receipt and carry the sender as `remote_ip`; fields are `app_name`, `hostname`, `level` and `_msg`, with `{app_name, hostname}` as the stream. Unauthenticated and cleartext, like the HTTP ingest on 9428. `null` leaves the listener off, and vlagent too unless there are peers. |
| `monitoring_scrape_interval` | `"30s"` | Global scrape interval. |
| `monitoring_vmsingle_latency_offset` | `"30s"` | vmsingle's `-search.latencyOffset`: queries near now leave out samples younger than this, so a dashboard reads at least this far behind. vmalert's own `-rule.evalDelay` (30s) still sets when rules look, so alert timing doesn't follow it. |
| `monitoring_dedup_interval` | `monitoring_scrape_interval` | vmsingle's `-dedup.minScrapeInterval`: it keeps one sample per series per interval, so replicas scraping the same target store one copy. Set it no slower than the fastest scrape job, or that job loses samples. |

### vmsingle access

vmsingle is never published. vmauth answers on 8428 in its place, and only when there are readers or writers; with none, vmsingle is reachable only on the compose network. vmalert stays on the compose network and talks to vmsingle directly. Writers' imports go to vmagent, which writes them to every replica.

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_vmsingle_readers` | `[]` | Secrets. `{name, password}` users who may run instant and range queries (`/api/v1/query`, `/api/v1/query_range`) and nothing else. A reader with `ui: true` may also load vmui at `/vmui/`, which asks under `/prometheus/`: its timezone and custom dashboards, queries, and metric and label names. vmui's cardinality, top queries, relabel and export pages get "missing route". |
| `monitoring_vmsingle_writers` | `[]` | Secrets. `{name, password, job, instance}` users who may import Prometheus text (`/api/v1/import/prometheus`) and nothing else. vmauth pins `job` and `instance` on every series a writer sends and drops any `extra_label` it asks for, so a writer's password can't write under another source's name. |
| `monitoring_vmsingle_admin_key` | `""` | Secret, required. The key vmsingle's admin endpoints (delete, snapshots, force merge and flush, cache reset, config, reload, flags, pprof, metrics), vmagent's (config, reload, flags, pprof, metrics) and vmauth's own (metrics, flags, pprof, reload) want as `authKey`. vmauth routes no admin path to anyone, so only something on the compose network can use it. |

### VictoriaLogs access

VictoriaLogs' HTTP port is never published either. The same vmauth answers on 9428 in its place, only when there are VictoriaLogs readers or writers. vmalert-logs reads it on the compose network directly, and vmagent scrapes its metrics there. The syslog port, when `monitoring_victorialogs_syslog_port` is set, is vlagent's, published as it is: UDP syslog can't sign in, so anything that reaches it can write lines, under any `hostname`.

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_victorialogs_readers` | `[]` | Secrets. `{name, password}` users who may use `/select/`: LogsQL queries and the UI at `/select/vmui/`. They can't ingest or reach the admin endpoints. An optional `filter`, a LogsQL filter such as `'!_TRANSPORT:=audit'`, is added to every query, so that reader never sees a line it doesn't match. |
| `monitoring_victorialogs_writers` | `[]` | Secrets. `{name, password, host}` users who may send Elasticsearch bulk lines (`/insert/elasticsearch/_bulk`, as the vector role ships) and nothing else. vmauth sets `host` on every line a writer sends, over whatever host the line, an `extra_fields` argument or a `VL-Extra-Fields` header names, so a writer's password can't write under another host's name. `host` is letters, digits, dots, dashes and underscores. |
| `monitoring_victorialogs_admin_key` | `""` | Secret, required. The key VictoriaLogs' partition, force merge and flush, new-stream logging, flags and pprof endpoints want as `authKey`; without it anything that reached the port could detach a day's partition and hide its logs. Its `/metrics` stays open for vmagent's scrape. `/delete/*` is off, as the role never passes `-delete.enable`. |

Names are unique across all four lists and `replica`, and a password can't hold `%{`, which vmauth reads as an environment placeholder. vmauth compares passwords in plain text, so its config is a root-only `0600` file.

### Replicas

Each replica runs the whole stack. Its vmagent writes what it scraped or was sent to its own vmsingle and, signed in as `replica`, to each peer's vmauth on 8443, which takes only TLS 1.3 and routes only `/api/v1/write` to vmsingle. vmagent checks the peer's cert against `monitoring_replica_ca_file` and `monitoring_replica_cert_name`. vmauth's users are the same on both of its listeners, so `replica` also works on 8428; keep 8428 closed to the peers so the password only ever crosses inside TLS. vmagent queues writes on disk for a store that is down and sends them once it is back. vlagent does the same with syslog lines, signed in as `replica` to each peer's vmauth on 8443, which routes only `/insert/native` to VictoriaLogs. A device sends syslog to one replica, so its lines stop if that replica is down. With peers, vmagent and vlagent push their own metrics to this replica's vmsingle every 10s, as `job` `vmagent` or `vlagent`, with their URLs shown. `ReplicaWritesFailing` fires when a peer accepted none of an agent's writes for 5 minutes while its own store took them. A peer that drops packets shows no errors for minutes, so the rule counts accepted writes rather than errors. `tests/replica_writes_failing.yml` runs it through promtool. A log writer's bulk ingest goes through vlagent the same way, so a host ships its logs to any one replica and they reach every one. Every replica scrapes every target, and `monitoring_dedup_interval` keeps one copy.

Each vmalert evaluates its own vmsingle and sends only to its own Alertmanager, so no Alertmanager password leaves the host. Every replica holds every metric, so each vmalert fires the same alerts. The Alertmanagers gossip on 9094/tcp over mutual TLS, so the first to send a notification tells the rest, and each alert goes once. A notification is lost only if one replica's vmalert and the other's Alertmanager are down at once. Both ends of every gossip connection must present a cert for `monitoring_replica_cert_name` from the CA in `monitoring_replica_ca_file`, so another cert from the same CA can't join. Alertmanager marks `--cluster.tls-config` experimental. `tests/alertmanager_ha.yml` runs two replicas and an outsider on real images.

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_peer_addresses` | `[]` | The other replicas' host names or IP addresses. Empty runs a lone stack. |
| `monitoring_replica_address` | `""` | This replica's address as its peers reach it, which its Alertmanager advertises. It is also the `instance` of the stack's own series (Alertmanager, vmalert, VictoriaLogs, and the pushed vmagent and vlagent counts), so each replica's stay apart once replicated. Required with peers. |
| `monitoring_replica_password` | `""` | Secret, the same on every replica, needed with peers. Set, vmauth takes the `replica` user; with peers, it is written to a root-only `0400` file vmagent reads. |
| `monitoring_replica_cert_name` | `""` | The DNS name the replicas' shared cert carries, which vmagent and Alertmanager check each other by; also the gossip `--cluster.label`. Required with peers. |
| `monitoring_replica_cert_file` / `monitoring_replica_key_file` / `monitoring_replica_ca_file` | `""` | Host paths of the replicas' shared cert, its key and the CA that signed it, such as `openbao_cert` writes with `openbao_cert_shared_hosts` naming every replica. The key must be readable by `monitoring_alertmanager_uid`. Required with peers. |

### Scrape targets (from inventory, no IPs in the role)

Each `*_targets` list holds `{target: "ip:port", instance: "hostname"}` mappings so scraped series carry the real hostname as their `instance` label. An empty list omits that job. The stack's own metrics are always scraped, as jobs `alertmanager`, `vmalert` and `victorialogs`, so `TargetDown` covers them too.

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_node_targets` | `[]` | node_exporter on bare-metal hosts (`:9100`). |
| `monitoring_node_instance_targets` | `[]` | node_exporter on the Incus instances (`:9100`), scraped as job `node-instance` so a host and an instance stay apart. |
| `monitoring_node_textfile_fast_targets` | `[]` | `monitoring_node_instance_targets` entries whose textfile metrics matching `monitoring_node_textfile_fast_metrics` change between scrapes, such as a runner's busy state. Job `node-textfile-fast` scrapes them with `collect[]=textfile`, so node_exporter runs only its textfile collector, and keeps only those metrics; `node-instance` drops them from the same hosts, so each series has one job. `TargetDown` leaves this job's targets to `node-instance`. Rendered only when both are set. |
| `monitoring_node_textfile_fast_metrics` | `""` | Regex of the metric names job `node-textfile-fast` scrapes, such as `github_runner_.*`. |
| `monitoring_node_textfile_fast_interval` | `"5s"` | How often job `node-textfile-fast` runs. |
| `monitoring_blocky_targets` | `[]` | blocky `/metrics` (`:4000`). |
| `monitoring_patroni_targets` | `[]` | Patroni REST `/metrics` (`:8008`), as `{target, instance, labels: {cluster}}`. `PatroniNoPrimary` and the Patroni tile work per `cluster`, so one cluster's primary can't hide another's loss. |
| `monitoring_etcd_targets` | `[]` | etcd `/metrics` (`:2379`). |
| `monitoring_redis_targets` | `[]` | redis endpoints (`:6379`) via redis_exporter. |
| `monitoring_speedtest_targets` | `[]` | speedtest-tracker native `/prometheus` (`:8080`). |
| `monitoring_incidents_targets` | `[]` | The incident trackers' `/metrics` (`:8080`): `incidents_opened_total`. |
| `monitoring_cypher_targets` | `[]` | Cypher's `/metrics` (`:8080`): how she and her agents are. Her `access.monitoring` has to name the host that reads it. |
| `monitoring_blackbox_targets` | `[]` | Plain list of https URLs for cert-expiry probes; the URL becomes the `instance` label. |
| `monitoring_blackbox_verify_certs` | `false` | Probe `monitoring_blackbox_targets` again with verification, as job `blackbox-https-verified`; its cert series are dropped. `CertUntrusted` fires when a site answers the expiry probe but fails this one for an hour: a wrong name, an expired cert or an unknown issuer. |
| `monitoring_blackbox_verify_interval` | `"5m"` | How often job `blackbox-https-verified` runs. |
| `monitoring_blackbox_icmp_targets` | `[]` | Addresses pinged once per scrape. Scraped as job `icmp`; a failed probe is one lost packet. |
| `monitoring_blackbox_service_targets` | `[]` | Health URLs for the kiosk's up/down tiles: `{url, instance}`. Scraped as job `service-health`; its cert series are dropped. An `https://` URL must answer over TLS; an `http://` one (inside the lab) is probed with the `http_2xx` module instead. With `server_name`, the probe connects to the URL's host but sends `server_name` as both the TLS server name and the Host header, through its own module `https_2xx_<instance>`: a service reached through a front host that routes by SNI, such as an SNI passthrough relaying it over a tunnel, is checked along that whole path. `tests/fronted_probe.yml` checks this on the pinned exporter. `ServiceDown` fires when one fails for five minutes. |
| `monitoring_blackbox_cctv_targets` | `[]` | One frame URL per camera (go2rtc's `/api/frame.jpeg?src=<stream>`), as `{url, instance}`. Scraped as job `cctv` with the `http_jpeg` module, which passes only on a JPEG; its cert series are dropped. |
| `monitoring_blackbox_cctv_interval` | `"60s"` | How often job `cctv` runs. Each probe decodes a frame. |
| `monitoring_blackbox_node_tls_targets` | `[]` | HA nodes to read a cert from directly, past their VIP: `{target: "ip:443", instance}`. Scraped as job `blackbox-tls`. |
| `monitoring_blackbox_node_tls_server_name` | `""` | SNI name those nodes are asked for. |
| `monitoring_blackbox_tls_skip_verify` | `false` | Skip verification on https probes. A cert that fails verification reports no expiry at all, so set this to see an expired cert. |
| `monitoring_cert_expiry_warn_days` | `14` | `CertExpiringSoon` fires under this many days left. `CertNotProbed` fires for each target that reports no cert, named like the others. |
| `monitoring_blackbox_dns_targets` | `[]` | DNS resolvers to probe, as `{target: "ip:53", instance}`. Scraped as job `dns`; `probe_success` is 1 when one answers, and `ServiceDown` fires when one fails for five minutes. |
| `monitoring_blackbox_dns_query` | `""` | The name each resolver is asked. Choose one it answers itself, so the check survives an upstream outage. |
| `monitoring_snmp_targets` | `[]` | SNMPv3 targets (the Synology NAS): `{target: "ip:161", instance}`. |
| `monitoring_incus_metrics_targets` | `[]` | Incus cluster `/1.0/metrics` over mTLS: `{target: "member-ip:8444", instance}`. Empty omits the job. |
| `monitoring_incus_instances` | `[]` | Instance names that should be running. `InstanceNotRunning` fires when Incus reports nothing for one for five minutes, as it drops every series of a stopped instance. It holds off while the `incus` scrape of the node that last reported the instance (within the hour) is down, which `TargetDown` raises once instead. Empty leaves the rule out. |
| `monitoring_pushed_metrics` | `[]` | Sources that push to vmsingle instead of being scraped, as `{name, metric, triage}` with `metric` the source's push timestamp gauge and `triage` the alert's class (`notify` or `wall`), left out to send it to the tracker. `PushedMetricsStale` fires for one whose last push is older than `monitoring_pushed_metrics_stale_seconds`, or that has never pushed, for five minutes. Empty leaves the rule out. |
| `monitoring_pushed_metrics_stale_seconds` | `300` | How old a pushed source's last push may be before `PushedMetricsStale` counts it stopped. |
| `monitoring_vmalert_logs_image` | `victoriametrics/vmalert:v1.154.0` | vmalert-logs' image. LogsQL rules need v1.106.0 or later; the main vmalert stays on `monitoring_vmalert_image`. |
| `monitoring_log_rules` | `[]` | Recording rules over VictoriaLogs, as `{record, expr}` with `expr` LogsQL ending in `stats`. vmalert-logs, a second vmalert since one takes a single datasource, evaluates them and writes the counts to vmsingle, and is scraped as the job `vmalert-logs`, so `TargetDown` names it when it dies; `stats by (field)` fields become labels. Empty leaves vmalert-logs out of the compose. |
| `monitoring_log_rules_interval` | `1m` | How often vmalert-logs evaluates; vmalert appends `_time:<interval>`, so each sample counts that much of the log, and `sum_over_time` adds them up. |
| `monitoring_not_logging_metric` | `""` | A `monitoring_log_rules` record counted `by (host)`. `NotLogging` fires for a system in `monitoring_not_logging_jobs` that is up but has no sample in `monitoring_not_logging_window`, for five minutes; a down system is left to `TargetDown`, and an absent record fires for every system. Empty leaves the rule out. |
| `monitoring_not_logging_jobs` | `[]` | Scrape jobs whose instances must log. |
| `monitoring_not_logging_window` | `30m` | How long a system may go without a log line before `NotLogging` counts it silent. |
| `monitoring_alert_rules` | `[]` | The site's own vmalert alerting rules, each `{alert, expr, for, labels, annotations}` as vmalert reads them, rendered after the role's rules in the same group. Ansible templates the strings, so escape any alert templating (`description: "At {{ '{{ $value }}' }}"`). `tests/site_alert_rules.yml` runs one through promtool and vmalert. A rule's `triage` label picks who hears of it: unset, the tracker's agents when the intake is on, and Discord for a critical, or for a warning too when the intake is off; any other value counts as unset; `notify`, Discord alone; `wall`, nobody, critical or not, since the wall lists every active alert. The role's own rules carry none. `tests/triage_intake.yml` and `tests/warning_wait.yml` check this on real Alertmanager. |
| `monitoring_incus_metrics_cert` | `""` | Metrics scraper client cert (PEM); the TF-generated keypair, mounted as a docker secret. |
| `monitoring_incus_metrics_key` | `""` | Metrics scraper client key (PEM); mounted as a docker secret. |
| `monitoring_headscale_target` | `""` | Headscale control-plane `/metrics` over the overlay (`tailnet-ip:9090`). |
| `monitoring_hass_target` | `""` | Home Assistant Prometheus scrape via Caddy (`host:443`). |
| `monitoring_hass_token` | `""` | HASS long-lived token (SOPS); rendered to a `0600` file mounted into vmagent as a docker secret and read via `credentials_file`, never written into the scrape config. |
| `monitoring_bearer_scrapes` | `[]` | Scrapes that sign in with a bearer token: `{job, target, token}`, plus optional `scheme` (`http`/`https`, default `http`) and `metrics_path` (default `/metrics`). `job` (a-z 0-9 _ -) is also the `instance` label. Each token (SOPS) is a `0600` docker secret read via `credentials_file`, never written into the scrape config; a dropped entry's token is removed. |

### Alert thresholds

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_temp_warn_celsius` | `75` | CPU temperature warning threshold. |
| `monitoring_disk_used_percent` | `85` | Disk-used warning threshold. |
| `monitoring_maintenance_overdue_days` | `8` | Days since a system's last successful `apt_maintenance` run before `MaintenanceOverdue` fires. A system with no good run on record fires at once, as the dashboard counts it. |

### Alert receivers

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_alertmanager_repeat_interval` | `"24h"` | How often Alertmanager re-notifies a still-firing alert. |
| `monitoring_alertmanager_critical_wait` | `"10s"` | How long a new `severity="critical"` alert waits before it is sent. The tracker still hears at once, so a longer wait lets it silence an alert whose cause it knows. `tests/critical_wait.yml` checks it on real Alertmanager. |
| `monitoring_alertmanager_warning_wait` | `"10s"` | How long a new `severity="warning"` alert waits before it is sent. One that resolves inside the wait is never sent; criticals wait `monitoring_alertmanager_critical_wait`, grouped by alert name, so criticals raised together go as one post listing each. `tests/warning_wait.yml` checks it on real Alertmanager. |
| `monitoring_discord_critical_webhook_url` / `monitoring_discord_warning_webhook_url` | `""` | Secrets. Discord webhooks by severity, written to files. A post starts with "Needs you:" or "Resolved:" and the problem, then gives the alert's name and severity, and the rule's description or the list of alerts still firing. `tests/alert_text.yml` checks each kind whole. Text sent there goes through `alert-text.tmpl`, which keeps hostnames but removes addresses and a link's credentials, path and query; a link with no plain host becomes `[link]`, and other text goes as the rule wrote it. Empty leaves Discord out. |
| `monitoring_healthchecks_ping_url` | `""` | Secret. Set, a `Watchdog` alert pings it every minute, so an outside service can notice the lab has gone. A period of 2 minutes with 1 of grace alerts about 3 minutes after the last ping. |
| `monitoring_alertmanager_intake_urls` | `[]` | The incident tracker's intake (kiosk-dashboard `/api/intake/alertmanager`) on each instance. Set, every alert but `Watchdog` and those whose `triage` label is `notify` or `wall` goes to each one at once, grouped by alert name, firing only, then carries on to the other routes. The tracker joins a group already open, so both instances may receive it. Warnings with no `triage` label then go nowhere from here, since the tracker pages for them. |
| `monitoring_alertmanager_intake_repeat_interval` | `"5m"` | How often the intake is sent an alert that is still firing. The tracker joins an open ticket, so a repeat changes nothing until the ticket is closed; then it opens a new one. Silence an alert to keep its ticket closed. At least the 30s `group_interval`. |
| `monitoring_alertmanager_intake_token` | `""` | Secret. The intake's bearer token, sent from a file. Set it with the URLs or not at all; the role refuses one without the other. |
| `monitoring_redis_password` | `""` | SOPS — redis_exporter connection password. |
| `monitoring_alertmanager_api_users` | `[]` | Secrets. Readers of the Alertmanager API from outside the instance, as `{name, password}`. Set, Alertmanager is published on 9093 behind basic auth (`--web.config.file`). Empty keeps it on the compose network only. |
| `monitoring_alertmanager_vmalert_password` | `""` | Secret, needed with API users. vmalert signs in to Alertmanager as `vmalert` with it; that name is reserved. |
| `monitoring_alertmanager_vmsingle_password` | `""` | Secret, needed with API users. vmagent signs in to Alertmanager as `vmsingle` with it to scrape its metrics; that name is reserved. |

### SNMPv3 (Synology NAS, authPriv)

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_snmp_v3_username` | `""` | SOPS. |
| `monitoring_snmp_v3_auth_password` | `""` | SOPS — SNMPv3 auth password. |
| `monitoring_snmp_v3_priv_password` | `""` | SOPS — SNMPv3 privacy (encryption) password. |
| `monitoring_snmp_v3_auth_protocol` | `"SHA"` | Auth protocol (matched on the DSM side). |
| `monitoring_snmp_v3_priv_protocol` | `"AES"` | Privacy protocol (matched on the DSM side). |

### unpoller (UniFi controller)

| Variable | Default | Description |
|----------|---------|-------------|
| `monitoring_unpoller_url` | `""` | The UniFi controller's URL (e.g. `https://unifi.example.com`). Set, unpoller runs in the stack and is scraped as job `unifi`; empty leaves it out and removes its files. |
| `monitoring_unpoller_user` | `""` | The controller admin unpoller signs in as. Required with a URL. |
| `monitoring_unpoller_password` | `""` | SOPS. That admin's password, written to a `0600` file mounted as a docker secret. Required with a URL. |
| `monitoring_unpoller_verify_ssl` | `true` | Verify the controller's certificate. |
| `monitoring_unpoller_interval` | `"60s"` | How often unpoller reads the controller into the cache it serves scrapes from. unpoller warns below 15s; `0s` reads the controller on every scrape. |
| `monitoring_unpoller_scrape_interval` | `monitoring_scrape_interval` | How often job `unifi` scrapes unpoller. |
| `monitoring_unpoller_client_metrics` | `false` | Keep the `unpoller_client_*` series, which name every client by name, MAC and IP. False drops them at scrape; site and device series still count clients. |

## Dependencies

- `docker` role (meta dependency) — installs Docker Engine and Compose v2.

## What it does

Creates the compose and config directories, then renders every config file: the scrape config, alert rules, Alertmanager config and its text template, and the blackbox and snmp exporter configs. It then removes the dropped ntfy and go2rtc config files and Grafana's config directory. Secrets (the `.env`, the HASS token file, each bearer scrape's token, and — when Incus metrics targets are set — the metrics client cert/key, all at mode `0600` docker-secret sources) are rendered separately; a token whose bearer scrape was dropped is removed. With API users set, it hashes each password on the host with `htpasswd` (bcrypt, read from stdin), rehashing only one that changed, drops users the deploy removed, and writes Alertmanager's web config and the password files vmalert and vmagent sign in with; with none, it removes those files. It writes the vmsingle and VictoriaLogs admin keys (`0400`) and, with readers, writers or a replica password set, vmauth's users (`0600`), removing those when there are none. With peers set, it checks the replica cert, key and CA are on the host, then writes the replica password (`0400`) and Alertmanager's gossip TLS config (`0644`, paths only), removing both when there are none. With an unpoller URL set, it writes unpoller's config (`0644`, no password) and its password file (`0600`), and removes both when the URL is empty. It then brings the stack up with `docker_compose_v2`, removing the container of any service the compose doesn't define, and deletes the dropped ntfy volumes, which held its user database, and Grafana's.

vmsingle is used instead of Prometheus for lighter storage and better compaction on the resource- and heat-constrained rig; it is PromQL-compatible, and its own UI, vmui, is the place to run a query by hand (see `monitoring_vmsingle_readers`). Any config, env, or compose change restarts the stack. So does a change to the replica cert, key or CA: the stack mounts each file, and a file replaced by rename (as `openbao_cert` renews one) reaches a container only when it restarts.

## Example

```yaml
- hosts: monitoring_host
  roles:
    - role: monitoring
      vars:
        monitoring_vmsingle_admin_key: "{{ vault_vmsingle_admin_key }}"
        monitoring_victorialogs_admin_key: "{{ vault_victorialogs_admin_key }}"
        monitoring_vmsingle_readers:
          - { name: metricsui, password: "{{ vault_vmsingle_metricsui_password }}", ui: true }
        monitoring_node_targets:
          - { target: "10.0.30.11:9100", instance: "node-a" }
          - { target: "10.0.30.12:9100", instance: "node-b" }
```

## Notes

vmauth uses basic auth over plain HTTP, as Alertmanager's API does, so a password crosses the network in the clear. Containers on the compose network can still query and write vmsingle without signing in (not its admin endpoints): vmauth v1.102.1 couldn't be made to sign in to a vmsingle that demands basic auth. The same goes for VictoriaLogs: containers on the compose network can query and ingest without signing in, though not reach its admin endpoints. Replicas write to each other over TLS on 8443 and gossip over mutual TLS on 9094; still, put them on a network only they and the stack's clients reach. `tests/vmsingle_auth.yml` and `tests/victorialogs_auth.yml` check who gets in where, on real vmsingle, vmagent, VictoriaLogs, vmauth and vmalert; `tests/replication.yml` runs two replicas and checks each holds what the other scraped or was sent, including what it missed while down.

unpoller signs in with a username and password, not an API key: a key makes it use UniFi OS paths, which a self-hosted controller doesn't serve. It finds the controller's API paths itself and logs and skips the newer endpoints a controller lacks. Its port is never published, as client data passes through it. `tests/unpoller.yml` converges its files and starts the real image on them.

The HASS scrape token and each bearer scrape's token are secrets: a `0600` docker secret that the scrape job reads via `credentials_file`, never written in plaintext into the on-disk config. With `scheme: http` the token crosses the network in the clear. `tests/bearer_scrapes.yml` renders the jobs and checks the refused entries offline; `tests/bearer_tokens.yml` converges the token files in a container.
