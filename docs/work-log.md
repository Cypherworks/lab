# Work log

## The workbench's tty1 login prompt (27 December 2026)

Branch `fix/workbench-tty1-getty`.

### What's finished

The `workbench` role masks `getty@tty1`, which had failed and raised an alert. The machine is a VM with a real tty1. Tests of other roles run systemd in privileged containers, which share that tty1. Each one hangs up whatever is on the terminal, so the VM's login prompt was killed and restarted until systemd gave up. Both failures in the journal happened while such containers were running.

The check failed before the change and passes after it. The masking task was applied twice in the scenario's container: it stopped a running prompt, the prompt couldn't be started again, and the second run changed nothing.

### Not tested yet

The role's whole Molecule scenario hasn't passed with this change. Three runs were stopped because the machine's disk was nearly full, not by a failed check. The furthest one installed the whole role, and its second run changed nothing. It was stopped on the first task of `verify`, so the full set of checks hasn't run against a finished machine.

To check it, run `molecule test` in `ansible/roles/workbench` with about 5 GB of disk free. Ansible Galaxy is down, so CI's Molecule job may fail at its install step. Rerun that job once Galaxy is back.

### Waiting for Lloyd

- Will you merge this and run the workbench playbook? I recommend it once the Molecule scenario has passed. Until then the alert can come back after any restart of the VM.

### Decisions made for you

- Masked on the machine, not in each test. About 30 tests start such containers, and one missed would bring the alert back. To undo it, remove the task and run `systemctl unmask getty@tty1`.
- Kept the alert rule as it is, so a real failure of any unit is still reported.

### Left as it is

- The serial console keeps its login prompt.
- Masking doesn't clear a failure already recorded. `systemctl reset-failed getty@tty1` does.
