# caddy

Manages the Caddyfile and internal CA trust for an existing Caddy reverse proxy; the Caddy binary itself is installed elsewhere.

Part of the [`lab`](https://github.com/Cypherworks/lab) mechanism library: a generic, parameterised role. Supply site data (IPs, secrets, hostnames) from your inventory and SOPS, not from the role.

## Requirements

- Debian/Ubuntu on the target (systemd, `update-ca-certificates`).
- Caddy already installed and running as a systemd service. In this library Caddy is provisioned by Terraform cloud-init on the incus instance (in the deploy repo); this role owns only the config and trust store, so a route change is an Ansible run plus reload, not an instance rebuild.
- The Caddy binary must include the `dns.providers.route53` module (the template uses `tls { dns route53 }` for a wildcard cert), and Route53 credentials must be available to the running service.
- Setting `caddy_l4_proxies` requires the `caddy-l4` plugin in the binary build; without it the rendered `layer4` block fails at runtime.
- Ansible `ansible.builtin` only. No external collections.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `caddy_domain` | `example.com` | Base domain; the site block serves `*.{{ caddy_domain }}` and routes by Host header. |
| `caddy_acme_email` | `admin@example.com` | ACME account email in the global block. |
| `caddy_config_path` | `/etc/caddy/Caddyfile` | Where the Caddyfile is written. |
| `caddy_binary` | `/usr/local/bin/caddy` | Caddy binary used for `validate` and `reload`. |
| `caddy_routes` | `[]` | Site data. Declarative list of routes (see below). |
| `caddy_stream_close_delay` | `10s` | How long a proxied websocket outlives a reload before Caddy closes it. Keep it nonzero (see `Reload Caddy` below). Short, as a stream stays on its old upstream until it's closed. |
| `caddy_authentik_upstreams` | `[]` | Authentik embedded-outpost upstreams (server on `:9000`) that back a route's `authentik_gated` forward-auth. Empty means gating is unavailable. |
| `caddy_allowed_sources` | `[]` | Source CIDRs allowed to reach the site. Others get 403, except on routes with `any_source: true`. Covers the fallback response and any new route. Empty leaves every route open. Layer4 proxies aren't covered. |
| `caddy_confined_sources` | `[]` | Addresses that get only the routes whose own `sources` list them, within the `paths` and `methods` of those routes. They get 403 for everything else, `any_source` routes and the fallback included. Write each one the same way in both lists, or it gets nothing. Use it for a client that has no sign-in and that you'd rather not trust with the rest. Layer4 proxies aren't covered. |
| `caddy_l4_proxies` | `[]` | Raw-TCP (layer4) passthrough proxies. Each entry renders a `:port` block proxying to `upstreams` with no TLS termination. |
| `caddy_bound_hosts` | `[]` | Site data. Hosts that also get a site of their own, bound to `addresses` (a list) that then serve that host and nothing else, not even the fallback. Each entry: `host`, one of the routes' hosts, and `addresses`. The host keeps answering on every other address too. Caddy binds them at start and fails to start if one isn't on the host, so an address that floats, a keepalived VIP held by the other member say, needs `net.ipv4.ip_nonlocal_bind=1`. |
| `caddy_secret_env` | `{}` | Secrets. Map of `NAME` to value that routes read at run time as `{env.NAME}`, in `header_up` say. Kept in a root-only env file the service loads, so the value is in neither the Caddyfile nor the admin API's config. Names are upper case letters, digits and `_`; values have no whitespace, quotes or backslashes. |
| `caddy_trusted_ca_certs` | `{}` | Site data. Map of name to PEM content, installed into the system trust store so routes can verify internal HTTPS upstreams. |

Each `caddy_routes` entry: `name` (matcher id), `host` (FQDN), and one of `upstream` (single backend), `upstreams` (a list, load-balanced), `page` (a fixed HTML page served from the Caddyfile, which can't contain a backtick; give it `paths`) or `redirect` (a path or URL the route answers with a 302, temporary so browsers don't cache it; give it `paths`). Optional: `lb_policy` (defaults to `round_robin` when more than one upstream), `health_uri` and `health_interval` (default `10s`) for active health checks, `lb_try_duration` (how long a request keeps trying the other upstreams when the one it picked refuses it; Caddy doesn't retry by default, so without it a dead upstream fails requests until a health check marks it down), `stream_timeout` (the age at which Caddy closes a websocket, so its client reconnects; without it a client that moved during a failover stays on that upstream after a preferred one returns), `tls_skip_verify` for self-signed backends, `header_up` (a map of headers to set upstream), `header_up_remove` (a list of headers to strip), `authentik_gated` (front the route with an Authentik login via `caddy_authentik_upstreams`), `any_source` (exempt the host from `caddy_allowed_sources`), and `sources`, `paths` and `methods` (lists that narrow the route to those client CIDRs, request paths and HTTP methods). A narrowed route has to come before the host's main route in `caddy_routes`, as the first match wins. That's how one client skips a gate: a narrowed route with no `authentik_gated`. Two narrowed routes of one host with a single path each are the exception: Caddy tries the longer path first, whatever their order here. A request that a narrowed route doesn't take isn't refused, but goes on to the host's next route, and with none left it gets the fallback's 200. So end with a route that's gated. `methods` are upper case, `GET` doesn't include `HEAD`, and a websocket starts as a `GET`. A route with `methods` also takes out the headers that ask a backend to act on another method. The role refuses a route with a setting that isn't listed here, since a misspelt limit would leave it open.

Each `caddy_l4_proxies` entry: `port`, `upstreams` (a list of `host:port`), `lb_policy` (default `round_robin`), and `health_interval` (default `5s`).

## Dependencies

None.

## What it does

It checks `caddy_routes` before it changes anything. Then it:

1. Installs each entry of `caddy_trusted_ca_certs` to `/usr/local/share/ca-certificates/<name>.crt` (`0644`). A change notifies both `Update CA trust` and `Restart Caddy`.
2. Writes `caddy_secret_env` to `secrets.env` beside the Caddyfile (`0600` `root`) and a `caddy.service.d/secrets.conf` drop-in that loads it, or removes both when the map is empty. A change notifies `Restart Caddy`, as Caddy reads its environment only at start.
3. Renders the Caddyfile to `caddy_config_path` (`0644`) from `Caddyfile.j2`: one `*.{{ caddy_domain }}` site with a Route53 DNS-01 wildcard cert, a `handle` block per route, and a default `respond "lab ingress" 200`. Before the routes, it answers 400 to any path with a `.` or `..` part, encoded or not. Caddy resolves those when it matches `paths` but sends the path on as it came, so a backend could serve something that `paths` leaves out. The routes sit in a `routes` snippet that the wildcard site and each `caddy_bound_hosts` site import; Caddy doesn't share virtual hosts across listeners, and the OS hands a connection to the more specific bound address over the wildcard one, so a bound address serves only its host. The global `servers` block sets `strict_sni_host on`, so a request whose Host differs from its TLS SNI gets 421 Misdirected Request. When `caddy_l4_proxies` is set, a global `layer4` block renders each raw-TCP passthrough (no TLS termination, so mutual-TLS backends and cert-pinning clients survive end to end). Notifies `Reload Caddy`.
4. Runs `caddy validate --adapter caddyfile` against the rendered file (`changed_when: false`). This gates the change: a bad config fails the play before any handler runs, so Caddy keeps serving the previous config.

Handlers, ordered deliberately:
- `Update CA trust` runs `update-ca-certificates`. Defined before `Reload Caddy` so the store is refreshed first.
- `Reload Caddy` swaps the config with `caddy reload`, which returns once the new config is serving. In-flight requests and layer4 sessions carry on through it. Proxied websockets get `caddy_stream_close_delay` more, then Caddy closes them and clients reconnect to the new config. The delay must stay nonzero: Caddy closes each websocket with a write that has no deadline, and with no delay that write runs inside the reload, so one viewer that has stopped reading (a phone asleep on a camera stream) hangs `caddy reload`, and the play with it, forever. With the delay the same write blocks a timer instead, until the viewer reads or its connection dies.
- `Restart Caddy` (three handlers listening on that name) reloads systemd and does a full restart, only for a trust-store or secret env change. Caddy caches the system cert pool and reads its environment at startup, so a graceful reload keeps the stale pool and the old environment. A transient systemd timer runs the restart 3s after the handler returns, because Ansible's own connection can pass through this Caddy: the lab reaches its Incus API through Caddy's layer4 proxy, and a restart inside the task cut the connection the task reports back on. The role then waits for the host to answer again and checks Caddy is active. The defer doesn't stagger hosts: every host in one batch restarts at once, and keepalived (`fall 2` at a 2s interval) is slower than a restart, so for an HA pair run the play with `serial: 1`, and each Caddy is back before the next one restarts. Defined last so if a run also changed the Caddyfile, the reload runs first and the restart lands on the current config.

## Example

```yaml
- hosts: ingress
  roles:
    - role: caddy
      vars:
        caddy_routes:
          - name: unifi
            host: unifi.example.com
            upstream: 10.0.30.20:8443
            tls_skip_verify: true
            header_up:
              Host: "{http.reverse_proxy.upstream.hostport}"
          - name: bao
            host: bao.example.com
            upstream: https://10.0.30.30:8200
        caddy_trusted_ca_certs:
          openbao-internal: "{{ openbao_ca_pem }}"
```

## Notes

- This role does not install or update Caddy. If the deployed binary lacks the Route53 DNS module, the wildcard cert block fails at runtime even though `caddy validate` passes.
- Trust and secret env changes require the full restart (brief connection drop, including any Incus or SSH session proxied through this Caddy). Ordinary route changes reload without dropping requests or layer4 sessions; websockets reconnect after `caddy_stream_close_delay`.
- Prefer trusting an internal CA via `caddy_trusted_ca_certs` over `tls_skip_verify`, so upstream identity is actually verified.
- `strict_sni_host` is what makes an L4 SNI passthrough in front of this role safe. Without it the single wildcard site routes on Host alone, so a passthrough that forwards one SNI exposes every route. Verify a live path with `scripts/check-sni-host-binding.sh --ip <relay> --sni <forwarded-name> <other-host>...`. Browsers that reuse one HTTP/2 connection across hostnames on the same wildcard cert get a 421, which HTTP allows them to retry on a fresh connection.
