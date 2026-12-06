# github_runner

Deploys a self-hosted GitHub Actions runner as a container on a Docker host.
The runner registers **ephemeral** — it de-registers after every job, so no
state carries between runs — against a single repository or a whole
organisation, using a fine-grained PAT.

It runs jobs **natively**: no Docker socket is mounted, so workflows must use
downloaded tools (pip, release binaries, `setup-*` actions) rather than
container actions. This keeps the runner unprivileged.

The one exception is `github_runner_mount_docker_socket` (see below).

## What it does

1. Asserts the image pin, the access token, and the registration target (repo URL
   for `repo` scope, org name for `org` scope) are set, failing early otherwise.
2. Creates the data + work directories on the host. The work dir is mounted
   into the runner at its host path, so a job's `docker run -v "$PWD:..."`
   (resolved by the host's daemon when the socket is mounted) sees the checkout.
3. Renders the job-start hook when the cleanup or the job count is on, and
   installs the job count's exporter and timer, which also report what the
   runner is doing, when the count is on.
4. Renders `compose.yaml` (mode `0600`, it holds the PAT) from the image and
   registration settings.
5. Brings the stack up with `docker_compose_v2` (idempotent).

Docker Engine and Compose come from the `docker` role (`meta/main.yml` dependency).

## Required variables

| Variable | Purpose |
|----------|---------|
| `github_runner_image` | Pinned `myoung34/github-runner` tag. |
| `github_runner_access_token` | Fine-grained PAT, from SOPS (repo admin for repo scope; org self-hosted-runner admin for org scope). |
| `github_runner_repo_url` | Repo URL to register against (repo scope only). |
| `github_runner_org` | Org name to register against (org scope only). |

## Key defaults

| Variable | Default | Purpose |
|----------|---------|---------|
| `github_runner_name` | `<host>-ci` | Runner + container name. |
| `github_runner_labels` | `self-hosted,nas` | `runs-on` targeting labels. |
| `github_runner_scope` | `repo` | Register scope: `repo`, `org`, or `ent`. |
| `github_runner_group` | `""` | Runner group to join (`RUNNER_GROUP`). Empty leaves it unset, so the runner joins the Default group. |
| `github_runner_data_dir` | `/opt/github-runner` | Compose + work root. |
| `github_runner_ephemeral` | `true` | De-register after each job. |
| `github_runner_pull` | `always` | Re-pull the image each run so a deprecated runner version self-heals. |
| `github_runner_security_opt` | `[]` | Extra container `security_opt` entries; empty keeps the default seccomp profile. |
| `github_runner_mount_docker_socket` | `false` | Bind-mount the host's `/var/run/docker.sock` into the runner so jobs can drive Docker (Molecule's docker driver). Read the section below first. |
| `github_runner_job_started_cleanup` | `false` | Before each job, remove what earlier jobs left on the host's daemon. Needs the socket mount. See below. |
| `github_runner_job_count` | `false` | Count the jobs this runner starts as `github_runner_jobs_total{runner}`, and report `github_runner_state{runner,state}`, for node_exporter. See below. |
| `github_runner_metrics_interval` | `15s` | How often the host writes the count and state. The timer fires within a second of it. |
| `github_runner_textfile_dir` | `/var/lib/prometheus/node-exporter` | node_exporter's textfile directory, where the count is written. |

`github_runner_docker_cli` has no default: it is unset in the role and falls back to
`default(omit)` at the compose step, so `docker` is found on PATH. Set it to the Synology
docker path only when `docker` is not on the ansible user's PATH.

## Mounting the Docker socket

Off by default, and it should stay off everywhere except a runner built for it.
Access to the Docker socket is root on the host: any job can
`docker run --privileged -v /:/host` and own the machine the runner sits on,
read every container's environment with `docker inspect` (including this
runner's own `ACCESS_TOKEN`), and reach anything the host can reach on the
network. The runner container is no longer a boundary.

That trade is only acceptable when the host has nothing worth taking. It must
be single-purpose, running this runner and nothing else, so owning it yields
no other service, data or co-tenant. It must hold no credentials beyond the
runner's own registration PAT: no lab secrets, SSH keys, cloud creds or
Incus/OpenBao access. (Job code can read that PAT with or without the socket,
so scope it to runner registration and nothing more.) It must be a VM on its
own kernel, not an LXC container sharing a node's kernel, with the runner
registered `ephemeral` and the VM rebuildable from code, so a compromised host
is rebuilt rather than cleaned. And it should sit on a segment with internet
egress only, firewalled off from the lab and management networks.

If any of that doesn't hold, don't enable it. Jobs that only need to build or
lint run fine natively on the default runners.

## Clearing the daemon before each job

A runner with the socket shares one daemon across every job it runs, so a
container a cancelled job left behind (or a fixed `--name` it used) can break
the next job. `github_runner_job_started_cleanup: true` renders
`<data_dir>/hooks/job-started.sh`, mounts it read-only and points
`ACTIONS_RUNNER_HOOK_JOB_STARTED` at it, so the runner runs it before every
job. It removes every container except the runner's own, then runs
`docker system prune --all` (networks, every image no container uses, build
cache) and removes all unused volumes. So no job builds on an image or cache
layer an earlier job made, which matters when jobs from different
repositories share the daemon, at the cost of cold builds. The runner's own
image stays, as its container uses it. A non-zero exit fails the job before
its first step. It removes every other container on the daemon, so use it
only on a host that runs nothing but this runner. Turning it off drops the
env var and mount, and the script too unless the job count still uses it.
The `docker` role's prune timer stays enabled once installed; rebuild the
host to clear it, as these runners are rebuilt rather than cleaned.

## Counting jobs

An ephemeral runner leaves no record of the jobs it ran.
`github_runner_job_count: true` has the job-start hook add one to
`<data_dir>/jobs/started` before each job; that directory is the only one the
runner can write outside its work dir. A root timer on the host reads the
count every `github_runner_metrics_interval` and writes
`github_runner_jobs_total{runner}` into
`github_runner_textfile_dir` for node_exporter. Jobs run in the runner's
container, so a job can rewrite the count: the hook starts again from zero on
anything but a plain number, and the timer refuses it and keeps the last
metric, so the worst a job can do is make its own runner's count wrong. Both
read it with `dd iflag=nofollow,nonblock`, so a link a job plants there (to a
root-only file on the host, say) is refused rather than followed, and a pipe
reads as empty rather than hanging the timer or the next job. The hook writes
through `mktemp`, so a pipe planted beside the count can't hang it either. It
never writes to node_exporter's directory, where a forged backup or apt
metric would matter. A count the hook can't write is reported but doesn't
fail the job. Turning it off removes the exporter, its units and its metric,
and leaves the count file. The hook runs as the runner's user, root in the
myoung34 image by default, which can write the root-owned count directory.

On the same timer it writes `github_runner_state{runner,state}`, one-hot
over `offline`, `idle` and `busy`, the way GitHub shows a runner: busy while
a `Runner.Worker` process runs a job, idle while only `Runner.Listener`
waits for one, and offline with neither, which an ephemeral runner is for a
few seconds while it registers again after each job. It reads the host's
process names with `pgrep -x`, so it assumes one runner on the host, and a
job can fake its own runner's state the same way it can its count. The state
is written before the count is read, so a count the timer refuses doesn't
stop it. The unit logs at `warning` with `LogLevelMax=notice`, so a refused
count still reaches the journal but a run every few seconds leaves nothing
there.

## Prerequisites

The PAT is fine-grained. For **repo** scope, scope it to the one repository with
**Administration: Read and write**. For **org** scope, use an **organization**
PAT with self-hosted-runner management. Either is used to fetch a runner
registration token. Store it in SOPS and pass it as `github_runner_access_token`.

## Testing

`molecule/default` converges the role (with its `docker` dependency) in two
privileged Debian 13 containers: `runner-default` on the role defaults and
`runner-socket` with the socket mount and `github_runner_group` set. The verifier
checks the socket mount and `RUNNER_GROUP` in both the rendered compose file and
the running container.

`tests/docker_runner.yml` converges the role in a privileged systemd container
with its own dockerd, on Ubuntu 24.04 or (with `-e _image=debian:13`) Debian
13, as a socket-mounted runner with the cleanup hook and the docker role's
prune timer on. It checks the work dir path, that the hook clears leftovers
(images included) but keeps the runner and its image, the prune, idempotence
and the refusal of the hook without the socket. Its header says how to run
it.

`tests/job_count.yml` converges the role the same way, without the socket,
as a runner that counts its jobs. It runs the hook twice and checks the timer
exports a count of 2, that a count carrying a metric of its own is refused
and the next job starts again from 1, that neither the timer nor the hook
follows a link to a root-only file or waits on a planted pipe, idempotence,
that the timer runs at the interval set and reports the runner offline, then
idle and busy as a stand-in listener and worker start, that a successful run
leaves nothing in the journal while a refused count does, and that turning
the count off removes the hook, the timer and both metrics.
The test runs the hook on the host's GNU coreutils; the myoung34 image ships
uutils coreutils, whose `dd` and `mktemp` behave the same for this.
