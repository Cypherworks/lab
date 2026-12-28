# workbench

A machine an AI coding agent works on, driven over SSH from a desktop: the build and test toolchain, Docker, Claude Code, Playwright's Chromium, and one local user.

## Requirements

Ubuntu 24.04 on amd64, internet access, and the `community.general` collection. Use a VM: the user is in the `docker` group and has full sudo, so it's root on the machine. Limit what the machine can reach from outside it, and hold no credential on it that you wouldn't give the agent.

## Role variables

| Variable | Default | Meaning |
|---|---|---|
| `workbench_user` | `claude` | The local user |
| `workbench_authorized_keys` | `[]`, required | `[{key, from: [addresses]}]`. The whole list of who may sign in |
| `workbench_git_name`, `workbench_git_email` | empty, required | The identity on commits |
| `workbench_git_ssh_hosts` | `[]` | Git hosts the user signs in to with the SSH key made here |
| `workbench_managed_settings` | `{}` | Claude Code's managed settings, as data |
| `workbench_hook_files` | `[]` | Files on the controller that the managed settings' hooks run, copied to `/etc/claude-code/hooks` |
| `workbench_instructions_file` | empty | A file on the controller that every session reads, copied to `/etc/claude-code/CLAUDE.md` |
| `workbench_skills` | `[]` | Skill directories on the controller, copied to the user's `~/.claude/skills`. Dropping one here doesn't remove it from the machine |
| `workbench_apt_packages` | see defaults | Distro packages |
| `workbench_go_version`, `workbench_terraform_version`, `workbench_actionlint_version` | see defaults | Release archives, checked against the publisher's sums |
| `workbench_node_major` | `24` | Node's major version, from NodeSource |
| `workbench_playwright_version`, `workbench_claude_code_version` | see defaults | npm packages |
| `workbench_python_tools` | see defaults | `[{name, packages, commands}]`, each in its own virtual environment |

## Dependencies

The `docker` role.

## What it does

- Installs the toolchain, with every command in `/usr/local/bin` or `/usr/bin` so that a non-login SSH command finds it.
- Accepts SSH only as the user, only by key, and only from each key's addresses. SFTP stays on, as the desktop app needs it.
- Makes two keys on the machine: SSH for signing in to git hosts, and GPG for signing commits as `workbench_git_name <workbench_git_email>`. It prints the public halves. The private halves have no passphrase and never leave the machine.
- Masks the login prompt on tty1, the VM's graphical console. A privileged test container running systemd shares that terminal and hangs it up, which leaves `getty@tty1` failed. The serial console's prompt stays.
- Writes `/etc/claude-code/managed-settings.json`, the hook files it names, the instructions every session reads, and the user's skills.

## Example

```yaml
- hosts: workbench
  become: true
  roles:
    - workbench
  vars:
    workbench_authorized_keys:
      - key: ssh-ed25519 AAAA... admin
        from: [192.0.2.10]
    workbench_git_name: Example Bot
    workbench_git_email: bot@example.com
    workbench_git_ssh_hosts: [git.example.com]
```

## Notes

Commits are signed with GPG because Forgejo 17 verifies an SSH signing key only through its website, which a bot account may be unable to sign in to. A GPG key can be added with an access token. Changing the identity makes a new GPG key and keeps the old one.

A git host is trusted on first contact (`accept-new`), and a changed host key is refused after that.

CI runs the Molecule scenario on an amd64 Docker runner. By hand it's `molecule test` from this directory, and it needs an amd64 Docker host, since the toolchain is amd64 only.
