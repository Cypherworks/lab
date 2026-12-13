# forgejo_ephemeral_runner

Installs a Forgejo Actions runner (`forgejo-runner`, pinned by checksum)
that takes one job per boot on the host itself, plus a pinned Node for
JavaScript actions. Nothing registers at deploy time and the role holds no
token: a supervisor outside the host registers an ephemeral runner over
Forgejo's API and hands its `.runner` file in with `start-forgejo-runner`.
Built for VMs that are reset to a clean snapshot after every job (lab-deploy
`docs/docker-runner-reset.md` and `docs/forgejo-runners.md`).

## Requirements

Ubuntu 24.04 with systemd, as root (or `become`). Internet access to
`code.forgejo.org` and `nodejs.org` for the downloads. The binaries are
linux-amd64 only.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `forgejo_ephemeral_runner_version` | `13.3.0` | forgejo-runner release to install. |
| `forgejo_ephemeral_runner_sha256` | the v13.3.0 linux-amd64 checksum | SHA-256 of the binary, from the release's `.sha256` asset. Must be 64 lowercase hex digits. |
| `forgejo_ephemeral_runner_release_base` | `https://code.forgejo.org/forgejo/runner/releases/download` | Release download base. |
| `forgejo_ephemeral_runner_url` | built from the above | Binary URL. |
| `forgejo_ephemeral_runner_node_version` | `24.24.0` | Node release on `PATH` for JavaScript actions. |
| `forgejo_ephemeral_runner_node_sha256` | the v24.24.0 linux-x64 `.tar.xz` checksum | From the release's `SHASUMS256.txt`. |
| `forgejo_ephemeral_runner_node_release_base` | `https://nodejs.org/dist` | Node download base. |
| `forgejo_ephemeral_runner_user` | `runner` | The user jobs run as. |
| `forgejo_ephemeral_runner_groups` | `[]` | Extra groups for that user, such as `[docker]` where jobs drive the host's daemon. The groups must exist. |
| `forgejo_ephemeral_runner_sudo` | `false` | Passwordless sudo for that user (see Notes). |
| `forgejo_ephemeral_runner_packages` | `git`, `xz-utils`, `libatomic1`, `ca-certificates` | What jobs and node expect: node's linux-x64 build links `libatomic.so.1`. |

## Dependencies

None. Install Docker (the `docker` role) before this one when jobs need it,
so the `docker` group exists for `forgejo_ephemeral_runner_groups`.

## What it does

1. Asserts both checksums are well formed.
2. Installs the packages, and `sudo` when sudo is on.
3. Creates the job user with its extra groups, and sets or removes
   `/etc/sudoers.d/forgejo-runner` (checked with `visudo`).
4. Downloads `forgejo-runner` to `/usr/local/bin` (root, `0755`) with its
   checksum checked.
5. When `/opt/node/node-v<version>-linux-x64` is missing, downloads node's
   tarball with its checksum checked and unpacks it as root's; links
   `/usr/local/bin/node` to it and removes other versions under `/opt/node`.
6. Writes `/etc/forgejo-runner/config.yml`: the runner file on tmpfs,
   capacity 1, the cache server off.
7. Installs `forgejo-runner.service`, which runs `forgejo-runner one-job
   --wait` as the job user. It has no `[Install]` section, so it is never
   enabled and a boot never starts it.
8. Installs `/usr/local/sbin/start-forgejo-runner` and
   `/usr/local/sbin/check-golden` (root, `0700`).

`start-forgejo-runner` reads a `.runner` file from stdin, writes it to
`/run/forgejo-runner/.runner` (tmpfs, owned by the job user, `0400`, in a
root-owned directory so a job can't replace or remove it) and starts the
unit. It refuses empty stdin, leaving nothing behind, and refuses a second
file in the same boot.

`check-golden` says whether the host is fit to be snapshotted as the golden
image every job boots from: the binary matches its checksum, the pinned node
alone is installed, no `.runner` file exists, the unit isn't running and
`start-forgejo-runner` is in place. It runs every check, prints one `ok:` or
`FAIL:` line each, naming files but never their contents, and exits 1 if any
failed.

## Example

```yaml
- name: Docker runner VMs
  hosts: docker_runner
  become: true
  roles:
    - role: docker
    - role: forgejo_ephemeral_runner
      vars:
        forgejo_ephemeral_runner_groups: [docker]
        forgejo_ephemeral_runner_sudo: true
```

The supervisor then hands in a runner file it registered:

```bash
incus exec <remote>:<vm> -- /usr/local/sbin/start-forgejo-runner < .runner
```

## Notes

Jobs use the runner's `host` backend: steps run directly on the host as the
job user, and JavaScript actions run with the `node` on `PATH`, since the
runner downloads none. A label such as `docker:host` in the runner file
makes the runner offer the name `docker`, which workflows ask for with
`runs-on: docker`.

The runner file is the runner's only credential and Forgejo deletes the
runner once its one job has a result. The job runs as the job user, which can
read the file, so it's no more protected than the job's own token. That's
why the host must be reset before it registers again, and why the script
refuses a second hand-off.

Passwordless sudo matches GitHub-hosted runners, so workflows that `apt-get`
work unchanged. Where the job user is in the `docker` group it's
root-equivalent anyway. Turn sudo on only on a host that's reset after every
job: a job can then rewrite the runner, node or the hand-off script, which is
harmless only because the next job boots from the snapshot.

## Testing

`tests/ephemeral_runner.yml` converges the role in a privileged Ubuntu 24.04
systemd container with sudo on. It checks the packages, the user and its
groups, sudo, the binary's checksum and owner, node on the job user's `PATH`,
the config, that the unit isn't enabled, that a stale node version is
removed and a further run changes nothing. `check-golden` must pass the
converged host, then fail on a stale node version, a `.runner` file and an
altered binary. It then swaps `forgejo-runner` for a stub and drives
`start-forgejo-runner` as a supervisor would: empty stdin, one file, then a
second. A run with sudo off must take sudo away, and a malformed checksum must
fail the run. Its header says how to run it.
