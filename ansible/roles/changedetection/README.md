# changedetection

Runs [changedetection.io](https://github.com/dgtlmoon/changedetection.io), which watches web pages and notifies when they change, on one host via docker compose. It's meant to sit behind a reverse proxy that does the sign-in, so changedetection.io's own password stays off. It fetches pages over plain HTTP only. Upstream's JavaScript fetcher is a separate headless Chrome container that needs `SYS_ADMIN`; this role leaves it out.

## Requirements

- Debian or Ubuntu host the `docker` role supports. For an Incus container, Docker-in-LXC needs `security.nesting` and the mknod/setxattr syscall intercepts.
- `community.docker` collection on the controller.
- Outbound HTTP and HTTPS from the host to the pages it watches.

## Role variables

| Variable | Default | Description |
|---|---|---|
| `changedetection_compose_dir` | `/opt/changedetection` | Holds `compose.yaml`. |
| `changedetection_image` | `ghcr.io/dgtlmoon/changedetection.io:0.71.1` | changedetection.io image, pinned by release tag. |
| `changedetection_logging_driver` | `journald` | Docker logging driver, so the host's log shipper sees changedetection.io's logs. |
| `changedetection_http_port` | `5000` | Host port published for the container's HTTP port (5000). The proxy forwards here. |
| `changedetection_base_url` | `""` | Required. The URL the proxy serves changedetection.io on, e.g. `https://watch.example.com`. Notifications link back to it. |

## Dependencies

- `docker` (meta dependency): Docker Engine and the Compose v2 plugin.

## What it does

Checks the input first and fails before writing anything if the base URL is missing or doesn't start with `http://` or `https://`.

It then renders `compose.yaml` and brings changedetection.io up. The compose passes the base URL as `BASE_URL`, turns off the daily version check (`DISABLE_VERSION_CHECK`, which would otherwise send the install's ID and watch count to changedetection.io), and sets `HIDE_REFERER`, so a click from the UI through to a watched page carries no Referer. Watches, their history and the app's own secret live in the `changedetection-data` named volume, mounted at `/datastore`. Any change restarts changedetection.io.

## Example

```yaml
- name: Change detection
  hosts: changedetection
  become: true
  roles:
    - role: changedetection
      vars:
        changedetection_base_url: https://watch.example.com
```

## Notes

- With its password off, anyone who can reach the published port can read and change every watch. Keep the port reachable only from the proxy's network and do the sign-in there.
- The host fetches each watched page, so the watched sites see the host's address. It can also fetch addresses the host can reach on its own network.
- To back up, copy the volume's directory (`/var/lib/docker/volumes/changedetection_changedetection-data/_data` with the default compose directory).
- Tests: `tests/settings.yml` renders the compose and checks the input checks without Docker. `tests/converge.yml` converges the role in a systemd container with its own dockerd, adds a watch through the UI and checks it survives a restart; it needs Docker and internet. Each file's header says how to run it.
