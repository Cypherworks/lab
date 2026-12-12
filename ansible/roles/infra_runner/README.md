# infra_runner

Builds the estate's **infra runner** (lab-deploy D29): an x86_64 Linux control
host an operator connects to and runs the estate's Terraform and Ansible plays
from by hand, on a stock `images:debian/13/cloud` host. Not a GitHub Actions
self-hosted runner and not a converge-on-merge executor — a system you SSH into
and run plays on, the Linux in-lab counterpart to the admin MacBook. It is also
the native control host for the VCSA deploy, since the mac OVF Tool can't stream
the appliance disks.

Part of the `lab` mechanism library: a generic, parameterised role. Supply site
data (the age key at run time, AWS credentials, which repos to clone) from your
inventory and SOPS, not from the role.

## What it does

Installs the run toolchain, with every release binary checksum-verified:

1. The distro packages (`ansible`, `git`, `age`, python, pipx, …) via apt.
2. Enables `sshd` (the cloud image ships only the client).
3. Terraform, from the HashiCorp release zip, verified against `SHA256SUMS`.
4. sops, the raw getsops release binary, verified against the release checksums.
5. The AWS CLI, isolated on `PATH` via pipx.
6. mitogen (the fast Ansible strategy) and `pyvmomi` (for `community.vmware`)
   into the system Python with `--break-system-packages` (PEP 668), so they
   import under the interpreter Ansible uses.
7. lego (the `vcsa` cert step), the release tarball binary, on `PATH`.
8. Go, the go.dev release tarball verified against its published `.sha256`,
   in `/usr/local/go` with `go` on `PATH`, for building lab's `automation/`
   binaries (the `runner_supervisor` role builds there). Another release in
   `/usr/local/go` is removed first.
9. Creates the `infra_runner_user`, clones both repos side-by-side under
   `~/git/cw` for `roles_path` and installs the galaxy collections/roles, using
   the clone identity from `repos.yml` (the role's own
   `cw-claude-token`/`cw-claude-credential` scripts). The age key is not delivered — supplied at run time (D29).

## Role variables

| Variable | Default | Purpose |
| --- | --- | --- |
| `infra_runner_apt_packages` | see defaults | Distro toolchain. |
| `infra_runner_terraform_version` | `1.11.4` | Terraform release, level with the CI images. |
| `infra_runner_sops_version` | `3.9.4` | getsops release binary; confirm current. |
| `infra_runner_pipx_packages` | `[awscli]` | Python CLIs installed isolated on `PATH`. |
| `infra_runner_pip_packages` | `mitogen==0.3.52`, `pyvmomi` | System-python libs Ansible imports. |
| `infra_runner_lego_version` | `5.4.0` | lego release for the `vcsa` cert step. |
| `infra_runner_go_version` | `go1.27.4` | Go release, as go.dev names it. |
| `infra_runner_user` | `runner` | User that owns the repos and runs the plays. |
| `infra_runner_home` | `/home/runner` | That user's home; repos land in `~/git/cw`. |
| `infra_runner_repos` | lab, lab-deploy | Repos cloned side-by-side (only when the App id and key are set). |
| `infra_runner_github_app_id` | `""` | cw-claude App id for the clone identity. |
| `infra_runner_github_app_private_key` | `""` | **Secret (SOPS).** App private key (PEM). |
| `infra_runner_github_app_key_path` | `~/.config/cw-claude/app.pem` | Where the App key is written (`0600`). |

## Example

```yaml
- name: Infra runner
  hosts: infra_runner
  become: true
  roles:
    - infra_runner
```

## Testing

`tests/go.yml` runs the Go tasks against a Debian 13 container on the
control node's architecture. It checks `go` on `PATH` is the pin, that a
second run changes nothing, and that a host left on another release moves
to the pin with none of the old tree left. `tests/clone_scripts.yml` checks
the role ships both clone scripts, then runs `repos.yml` with no App set and
checks they land in `/usr/local/bin` as root-owned `0755` copies and that a
second run changes nothing. Each header says how to run it. The scripts'
own unit tests are `files/*.test.sh`. The toolchain tasks have no test yet.
