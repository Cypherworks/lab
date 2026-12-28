# deploy_box

Installs `deploy-box` (`automation/cmd/deploy-box`): a service that asks an
incident tracker for repairs and runs each one with `ansible-playbook`, from
code that's been merged. It's for the one host that holds credentials for the
lab. It accepts no connections, so nothing but the tracker's answers can start
a repair, and the playbook checks those against its own allowlist.

Run it on one host only. The service treats a repair that's already running
when it looks as cut off, so a second box would fail the first one's repairs.

## Requirements

Debian 13 on x86_64, as root (or `become`). Go 1.25 and git on the control
node. The Python wheels in the defaults are for that release's Python 3.13;
give your own `deploy_box_wheels` for another.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `deploy_box_tracker_url` | `""` | The tracker's root URL. HTTPS, unless it's `127.0.0.1`. Required. |
| `deploy_box_tracker_token` | `""` | The box's token for the tracker. Required, from SOPS. |
| `deploy_box_code_repo` | `""` | The control node's checkout to deploy. Required. |
| `deploy_box_code_merged_ref` | `origin/main` | The checkout's `HEAD` must be part of this. |
| `deploy_box_playbook_dir` | `ansible` | The directory in the code to run from. |
| `deploy_box_playbook` | `""` | The repair playbook, relative to that. It gets `remediation_action` and `remediation_host`. Required. |
| `deploy_box_incus_dir` | `""` | The incus CLI config directory on the host, as `incus_client` writes it. Required. |
| `deploy_box_credential_dirs` | `{}` | Other credential directories, by name. A play finds each at `/run/deploy-box/<name>`. |
| `deploy_box_environment` | `{}` | Environment variables for the plays. No secrets: the unit file shows them. |
| `deploy_box_poll_seconds` | `15` | How often to ask for repairs. |
| `deploy_box_play_seconds` | `600` | How long a repair may take. |
| `deploy_box_wheels` | ansible-core 2.18.20 and its dependencies | Python wheels, `{url, sha256}`. |
| `deploy_box_collections` | `[]` | Collections as git repositories, `{repo, commit}`, with a full commit. List the ones they depend on too: nothing is looked up on Ansible Galaxy. |
| `deploy_box_binaries` | `[]` | Programs for `/usr/local/bin`, `{name, url, sha256}`. |
| `deploy_box_source_dir` | this checkout's `automation` | The service's Go module. |

## Dependencies

The `incus` role, for the Zabbly repository that the incus CLI comes from.

## What it does

1. Refuses missing settings, a tracker without TLS, a collection without a full commit, and a checkout whose `HEAD` isn't merged.
2. Installs Ansible, the collections, the programs and the incus CLI. The collections come from git at fixed commits. Everything else but the CLI is checked against its SHA-256, and Ansible is installed with no access to a package index.
3. Copies the `HEAD` commit to `/srv/deploy-box/<commit>` and points `current` at it. Files that aren't committed stay behind. Earlier commits are kept.
4. Builds the service on the control node and starts it as the user `deploy-box`, which can change nothing that it runs.

The credentials stay root's. When the service starts, root copies them into
`/run/deploy-box`, which only the service's user can read, and which goes when
the service stops. Run this role after the ones that write them: it restarts
the service when one has changed.

Stopping the service lets the repair that's running finish first. To stop all
repairs, stop it: `systemctl disable --now deploy-box`.

## Example

```yaml
- hosts: deploy_box
  become: true
  roles:
    - incus_client
    - role: deploy_box
      vars:
        deploy_box_tracker_url: https://incidents.example.com
        deploy_box_tracker_token: "{{ my_box_token }}"
        deploy_box_code_repo: "{{ playbook_dir }}/../.."
        deploy_box_playbook: playbooks/repair.yml
        deploy_box_incus_dir: /etc/deploy-box-credentials/incus
```

## Tests

`molecule test` from this directory. It needs Docker, Go and internet access.
