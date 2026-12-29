# go2rtc

Runs [go2rtc](https://github.com/AlexxIT/go2rtc) on one host via docker compose, restreaming cameras to browsers over MSE on a single HTTP port, so a reverse proxy can front it on one TLS port. Optionally transcodes a stream to H.264 with a frame rate limit and an ffmpeg video filter.

## Requirements

- Debian or Ubuntu host the `docker` role supports. For an Incus container, Docker-in-LXC needs `security.nesting` and the mknod/setxattr syscall intercepts.
- `community.docker` collection on the controller.
- Each stream's source, usually an RTSP URL carrying an access token, supplied from the consuming repo's vault (SOPS).

## Role variables

| Variable | Default | Description |
|---|---|---|
| `go2rtc_compose_dir` | `/opt/go2rtc` | Holds `compose.yaml`, `go2rtc.yaml` and the `0600` `.env`. |
| `go2rtc_image` | `alexxit/go2rtc:1.9.14` | go2rtc image, pinned by tag. |
| `go2rtc_logging_driver` | `journald` | Docker logging driver, so the host's log shipper sees go2rtc's logs. go2rtc hides the sources in them, as they reach it through the env (`tests/logs.yml`). |
| `go2rtc_api_port` | `1984` | go2rtc's HTTP port (API, MSE, HLS, player pages), published on the host. |
| `go2rtc_api_allow_paths` | `[/, /api/ws, /api/frame.jpeg]` | The only HTTP paths go2rtc registers: `/` (its player files, a catch-all), `/api/ws` (MSE) and `/api/frame.jpeg` (snapshots). Anything else falls through to the file server's 404. Add `/api/streams` to list streams, and only on a trusted network: unauthenticated, go2rtc's full API adds streams from any source, serves and rewrites its config, and restarts or stops it. |
| `go2rtc_streams` | `[]` | The streams, at least one. Each is `{name, url, transcode, video_filter}`, described below. |
| `go2rtc_video_fps` | `0` | Frame rate limit on transcoded streams; `0` keeps the source's rate. A limit also puts keyframes 2 seconds apart: go2rtc's MSE player keeps only 5 seconds and drops a whole keyframe group at a time, so its default 50-frame group (5 seconds at 10 fps) made the picture vanish at every keyframe. |
| `go2rtc_username` | `""` | Optional Basic auth on go2rtc itself. Set with `go2rtc_password`, or leave both empty. |
| `go2rtc_password` | `""` | Optional Basic auth password (secret). |

Each `go2rtc_streams` entry:

| Key | Required | Description |
|---|---|---|
| `name` | yes | Stream name viewers ask for (`?src=<name>`). Lower case letters, digits and `_`, unique, and not ending in `_source`. |
| `url` | yes | The stream's source, any go2rtc source (`rtsp://...`, `exec:...`). A secret: it only ever sits in the `.env`, as `GO2RTC_<NAME>_URL`. |
| `transcode` | no, `false` | Re-encode to H.264 through go2rtc's bundled ffmpeg: for H.265 cameras (browser MSE only plays H.264), and for sources with no H.264 parameter sets in their SDP, which MSE draws at 4:3. Software encoding, so it costs CPU for as long as someone watches. |
| `video_filter` | no, `""` | ffmpeg `-vf` chain for a transcoded stream, e.g. `drawbox` to dim a camera's clock or `delogo` to hide its name. Ignored without `transcode`. go2rtc splits stream options on `#` and the command on spaces, so the chain can hold neither: write colours as `0x110d0c`. |

## Dependencies

- `docker` (meta dependency): Docker Engine and the Compose v2 plugin.

## What it does

Checks the input first and fails before writing anything if there is no stream, a name is invalid, repeated or ends in `_source`, a stream has no source, a filter holds a space or `#`, the API path list is empty or holds a path without its leading `/`, or only one of the Basic auth pair is set. Failure messages name streams, never their sources.

It then renders the `.env` (each stream's source and the Basic auth pair, `0600`, under `no_log`), `go2rtc.yaml` (each stream reads `${GO2RTC_<NAME>_URL}`, which go2rtc expands from its environment at load time, so no source is written into the config) and `compose.yaml`, and brings go2rtc up. A transcoded stream `<name>` is served from a separate `<name>_source` stream through ffmpeg, so viewers asking for `<name>` only ever get the re-encoded picture. Any change restarts go2rtc.

## Example

```yaml
- name: CCTV restream
  hosts: cctv
  become: true
  roles:
    - role: go2rtc
      vars:
        go2rtc_video_fps: 10
        go2rtc_streams:
          - name: front
            url: "{{ vault_front_camera_url }}"
            transcode: true
            video_filter: delogo=x=10:y=10:w=200:h=30
          - name: yard
            url: "{{ vault_yard_camera_url }}"
```

## Notes

- WebRTC needs direct UDP/TCP 8555 and is not published; viewers play MSE over the HTTP port, which proxies cleanly.
- `go2rtc.yaml` is mounted read-only, so even with `/api/config` allowed go2rtc can't rewrite it.
- go2rtc's Basic auth makes a browser prompt inside any iframe embedding the player, so leave it off when a proxy with its own access control fronts go2rtc.
- `tests/streams.yml` (no Docker) checks the rendered config and env and every input check; `tests/converge.yml` (Docker) runs the role and real go2rtc in a systemd container against ffmpeg's test pattern.
