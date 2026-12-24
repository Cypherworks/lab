# forgejo_runner

Runs a long-lived Forgejo Actions runner (`forgejo-runner daemon`, pinned by
checksum) that takes one job at a time and runs each in a fresh container
from a job image built on the host. Jobs get no Docker socket, no privilege
and no volumes, and the container is removed when the job ends, so nothing
one job leaves behind reaches the next. The runner registers once, from the
control node, with an API token that never reaches the host: the host holds
only the runner's own credential.

For jobs that need a Docker daemon, use `forgejo_ephemeral_runner` on hosts
reset after every job instead: a job with the socket is root on its host.

## Requirements

Ubuntu 24.04 with systemd, as root (or `become`), able to run Docker (an
Incus container needs `security.nesting`). Internet access to
`code.forgejo.org`, `nodejs.org`, Docker Hub and the Ubuntu archive. The
binaries are linux-amd64 only. The control node must reach the Forgejo API
to register.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `forgejo_runner_version` | `13.3.0` | forgejo-runner release to install. |
| `forgejo_runner_sha256` | the v13.3.0 linux-amd64 checksum | SHA-256 of the binary, from the release's `.sha256` asset. Must be 64 lowercase hex digits. |
| `forgejo_runner_release_base` | `https://code.forgejo.org/forgejo/runner/releases/download` | Release download base. |
| `forgejo_runner_url` | built from the above | Binary URL. |
| `forgejo_runner_instance_url` | `""` | The Forgejo instance, e.g. `https://git.example.com`. Required to register. |
| `forgejo_runner_org` | `""` | The org whose repositories the runner serves. With neither this nor `forgejo_runner_repo`, the runner is the instance's, for every org's repositories. |
| `forgejo_runner_repo` | `""` | One repository the runner serves alone, as `owner/name`. Set at most one of this and `forgejo_runner_org`. |
| `forgejo_runner_api_token` | `""` | A Forgejo API token from the vault: `write:organization` on that org, `write:repository` from an admin of that repository, or with neither a site admin's with `write:admin`. Used only on the control node, only when the host has no registration. |
| `forgejo_runner_name` | `inventory_hostname` | The runner's name in Forgejo, and the `runner` label on its metrics. |
| `forgejo_runner_label` | `lab` | Workflows target the runner with `runs-on: <label>`. |
| `forgejo_runner_job_base_image` | `""` | The job image's base as `name@sha256:<digest>`. Required. |
| `forgejo_runner_job_packages` | `ca-certificates`, `curl`, `git`, `libatomic1`, `python3`, `unzip`, `xz-utils` | Installed in the job image (see Notes). |
| `forgejo_runner_job_downloads` | `[]` | Files for the job image, each `{name, url, sha256}`: downloaded with the checksum checked, checked again in the build, and left at `/opt/job-downloads/<name>`. `url` must be https. |
| `forgejo_runner_job_build_steps` | `[]` | Shell commands for the image build, each its own `RUN`, after the packages, node and downloads: what installs the downloads. |
| `forgejo_runner_valid_volumes` | `[]` | Host paths (globs) a job may bind-mount with `container: volumes:` (see Notes). |
| `forgejo_runner_container_options` | `""` | `docker run` flags for every job container, such as `--volume=<path>:<target>:ro` for one of `forgejo_runner_valid_volumes`. Mounts here are filtered by that list too. |
| `forgejo_runner_node_version` | `24.24.0` | Node in the job image for JavaScript actions. |
| `forgejo_runner_node_sha256` | the v24.24.0 linux-x64 `.tar.xz` checksum | From the release's `SHASUMS256.txt`. |
| `forgejo_runner_node_release_base` | `https://nodejs.org/dist` | Node download base. |
| `forgejo_runner_metrics_interval` | `15s` | How often the state and job count are written. |
| `forgejo_runner_textfile_dir` | `/var/lib/prometheus/node-exporter` | node_exporter's textfile directory. |

## Dependencies

`docker` (meta), for Docker Engine from Docker's repository.

## What it does

1. Asserts the checksums and downloads are well formed, at most one of an
   org and a repository is set, and the base image is pinned by digest.
2. Installs `docker-buildx-plugin` and creates the `forgejo-runner` system
   user in the `docker` group, with its home `/var/lib/forgejo-runner` kept
   at `0700`.
3. Downloads `forgejo-runner` to `/usr/local/bin` (root, `0755`) with its
   checksum checked.
4. Builds the job image in `/opt/forgejo-runner/job-image` from a Dockerfile
   holding every input: the base digest, the packages, node's tarball and
   each of `forgejo_runner_job_downloads`, downloaded with their checksums
   checked and checked again in the build, then the build steps. The
   image is `forgejo-runner-job:<first 16 hex digits of the Dockerfile's
   SHA-256>`, built only when that tag is missing; other tags are removed.
5. When `/var/lib/forgejo-runner/.runner` is missing, registers the runner
   with `POST /api/v1/repos/<owner>/<name>/actions/runners` for a
   repository, `POST /api/v1/orgs/<org>/actions/runners` for an org, or with
   neither `POST /api/v1/admin/actions/runners`, (not ephemeral) from the
   control node, and writes the returned id, uuid and token there, owned by
   the runner user, `0600`. A refused registration fails the run with
   Forgejo's status and writes nothing.
6. Writes `/etc/forgejo-runner/config.yml`: capacity 1, the one label
   `<label>:docker://forgejo-runner-job:<tag>`, the cache server off, and for
   job containers an automatic network, no Docker host, no privilege, no
   pulling, no host volumes beyond `forgejo_runner_valid_volumes`, and
  `forgejo_runner_container_options` for every job container. The label is declared to Forgejo on every start.
7. Installs, enables and starts `forgejo-runner.service`, running `daemon` as
   the runner user, restarted after a change to the binary, config, unit or
   registration.
8. Installs `/usr/local/sbin/forgejo-runner-idle` and a timer that writes
   `forgejo_runner_state{runner,state}` (offline, idle or busy) and
   `forgejo_runner_jobs_total{runner}` to the textfile directory.

## Example

```yaml
- hosts: ci_runner
  roles:
    - role: forgejo_runner
      vars:
        forgejo_runner_instance_url: https://git.example.com
        forgejo_runner_org: example
        forgejo_runner_api_token: "{{ vault_forgejo_runner_api_token }}"
        forgejo_runner_job_base_image: ubuntu:24.04@sha256:<digest>
```

A maintenance gate that waits for jobs: `apt_maintenance_gate_checks:
[forgejo-runner-idle]`.

## Notes

- Jobs run as root inside their container. The container is unprivileged,
  has no Docker socket and no host volumes unless the deploy allows some,
  and is removed after the job, so
  root there is root in a throwaway container under Docker's default
  seccomp profile, not on the host. A job can still reach whatever the host
  can reach on the network.
- `forgejo_runner_valid_volumes` is checked against a mount's host path
  only (gobwas glob), and a mount that doesn't match is dropped with a
  warning, not failed. The runner doesn't enforce `:ro` on a workflow's own
  mounts (Docker does for the mounts in `forgejo_runner_container_options`):
  any workflow the runner serves can mount an allowed path read-write, so
  root in its job container can change or delete what's there. Allow a path only on a runner
  whose every workflow may read it, and treat it as writable by them.
  Forgejo can't limit a runner to a branch, so a repository runner serves
  workflows on every branch of that repository.
- The job image holds what lint, test and scan jobs need. `python3` brings in
  the shared libraries `actions/setup-python`'s builds link; `unzip` is for
  `hashicorp/setup-terraform`. A job needing more installs it itself or the
  deploy adds it to `forgejo_runner_job_packages`, which builds a new image.
- The packages come from the Ubuntu archive at build time and aren't rebuilt
  until an input changes: bump the base digest to pick up updates.
- The runner finds the job image locally and never pulls it, so a scheduled
  `docker system prune --all` (the `docker` role's `docker_prune_on_calendar`)
  would remove it while idle and fail the next job. Leave pruning off here.
- To register again (a lost or revoked runner), delete `.runner` on the host
  and the old runner in Forgejo, then re-run the role with the token.
- Restarting the daemon (a config or binary change) ends a running job.
- `forgejo-runner-idle` exits 0 when no job container runs, 1 while one
  does, and 2 when Docker doesn't answer. The job count counts each task id
  seen in a container name once; a job that starts and ends between two
  writes isn't counted.

## Tests

`tests/daemon_runner.yml` (see its header), from `ansible/`:

```bash
ANSIBLE_ROLES_PATH=roles ansible-playbook -i localhost, -c local \
  roles/forgejo_runner/tests/daemon_runner.yml
```
