# searxng

Runs [SearXNG](https://docs.searxng.org/), a private metasearch engine, on one host via docker compose. It's meant for a private instance behind a reverse proxy that does the sign-in, so SearXNG's limiter, the Valkey database the limiter needs, and its public-instance features all stay off. SearXNG keeps no state beyond a favicon cache, so two hosts behind one proxy make an HA pair.

## Requirements

- Debian or Ubuntu host the `docker` role supports. For an Incus container, Docker-in-LXC needs `security.nesting` and the mknod/setxattr syscall intercepts.
- `community.docker` collection on the controller.
- Outbound HTTPS from the host to the search engines SearXNG queries.
- A secret key from the consuming repo's vault (SOPS).

## Role variables

| Variable | Default | Description |
|---|---|---|
| `searxng_compose_dir` | `/opt/searxng` | Holds `compose.yaml`, `settings.yml` and the `0600` `.env`. |
| `searxng_image` | `searxng/searxng:2026.12.6-410179429` | SearXNG image, pinned by tag. SearXNG has no stable channel: it publishes rolling releases tagged `<date>-<commit>`. |
| `searxng_logging_driver` | `journald` | Docker logging driver, so the host's log shipper sees SearXNG's logs. |
| `searxng_http_port` | `8080` | Host port published for the container's HTTP port (8080). The proxy forwards here and can health-check `/healthz`, which answers `OK`. |
| `searxng_base_url` | `""` | Required. The URL the proxy serves SearXNG on, with its trailing slash, e.g. `https://search.example.com/`. SearXNG builds its links and its OpenSearch description (what a browser adds as a search engine) from it. |
| `searxng_instance_name` | `SearXNG` | Name shown in SearXNG's pages. |
| `searxng_secret_key` | `""` | Required secret, at least 32 characters. SearXNG signs its tokens with it. Every host of a pair takes the same key. |

## Dependencies

- `docker` (meta dependency): Docker Engine and the Compose v2 plugin.

## What it does

Checks the input first and fails before writing anything if the secret key is missing or shorter than 32 characters, or the base URL is missing or doesn't start with `http://` or `https://`. Failure messages never print the key. The length floor also rules out SearXNG's sample key, `ultrasecretkey`, on which SearXNG refuses to start.

It then renders the `.env` (the secret key as `SEARXNG_SECRET`, `0600`, under `no_log`, with `$` doubled because compose interpolates env files), `settings.yml` and `compose.yaml`, and brings SearXNG up. `settings.yml` sets `use_default_settings: true`, so it carries only this instance's values over SearXNG's own defaults: the instance name, the base URL, and the limiter, public-instance features, image proxy and Valkey turned off. The key never goes in it. It's mounted read-only, so the image's entrypoint can't rewrite it. Any change restarts SearXNG.

## Example

```yaml
- name: Search
  hosts: search
  become: true
  roles:
    - role: searxng
      vars:
        searxng_base_url: https://search.example.com/
        searxng_instance_name: Example Search
        searxng_secret_key: "{{ vault_searxng_secret_key }}"
```

## Notes

- Without the limiter, anyone who can reach SearXNG can search through it. Keep it behind the proxy's sign-in and off the public internet.
- A search goes from the host to the engines, so the engines see the host's address, not the browser's.
- Tests: `tests/settings.yml` renders the templates and checks the input checks without Docker. `tests/converge.yml` converges the role in a systemd container with its own dockerd and checks SearXNG serves its settings; it needs Docker and internet. Each file's header says how to run it.
