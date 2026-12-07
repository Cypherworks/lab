# apt_proxy

Sends apt through an http(s) proxy, for a host whose only way out is that
proxy. It writes `Acquire::http::Proxy` and `Acquire::https::Proxy` to
`/etc/apt/apt.conf.d/90proxy` and rewrites each mirror in
`apt_proxy_https_hosts` from `http://` to `https://` in `apt_proxy_sources`.
It only swaps the scheme on each mirror's URL, so that file can be a deb822
`.sources` file or a one-line `sources.list`: Incus's
`images:debian/13/cloud` ships the one-line `/etc/apt/sources.list` rather
than the default. Fetching over https lets a proxy that only tunnels `CONNECT` (the
`squid` role) carry apt; apt still checks every Release file's signature, as
it does over http.

The role refuses a proxy URL with credentials in it, since apt.conf is
world-readable, and refuses a host with no CA bundle: there apt couldn't
fetch over https, and through the proxy it couldn't fetch `ca-certificates`
either. Debian's `/cloud` images carry the bundle (cloud-init depends on it
through python3-requests); the plain images may not.

The proxy must allow each https host on 443, e.g. `deb.debian.org` in
`squid_allowed_domains`. Debian 13's security mirror is on the same host.

## Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `apt_proxy_url` | `""` | Required. The proxy, `http://host:port`, with no credentials. |
| `apt_proxy_https_hosts` | `[deb.debian.org]` | Mirrors to fetch over https. |
| `apt_proxy_sources` | `/etc/apt/sources.list.d/debian.sources` | The apt sources file holding them, deb822 or one-line. It must exist. |

## Example

```yaml
- hosts: triage
  become: true
  roles:
    - role: apt_proxy
      vars:
        apt_proxy_url: http://10.0.30.170:3128
```

## Tests

`tests/proxy.yml` runs the `squid` role and this one on systemd in a Debian
13 container, then updates and installs through the proxy, checks every
fetch was a tunnel in Squid's journal and that nothing was refused, and that
a second run changes nothing. It also checks both refusals above. From
`ansible/`:

```bash
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, -c local roles/apt_proxy/tests/proxy.yml
```
