# Work log

## The workbench role installs other people's skills, pinned (29 December 2026)

Branch `feat/workbench-agent-skills`, from `main`. `lab-deploy`'s branch of the same name says which skills, and the hooks in `Claude-Config` get them used.

### What's finished

- `workbench_plugin_marketplaces` puts Claude Code plugins in `/opt/workbench/plugins`, owned by root, each at one commit. The role adds the settings that load them to the managed ones.
- `workbench_gstack_commit` installs gstack's core skills for the user, with Bun, which its scripts need. Its hooks, telemetry, update check, reviews by another vendor's model and updater are off.
- Anything but a full commit is refused, since a branch or tag can move.

### How it was tested

- The new tasks were applied twice in the scenario's own image, and the second run changed nothing. Then the scenario's new checks passed: a session loads the plugin and gstack, not gstack's updater, the plugin files are root's, and a branch name is refused.
- The checks failed first, against the role without the change.
- Starting a gstack skill with those settings opened no network connection, by `strace`. That was one skill, `review`.

### Not tested, or unsure

- The whole Molecule scenario wasn't run here, as its toolchain might not fit in the 6 GB free on the workbench. CI runs it on the pull request.
- gstack takes 650 MB, most of it for browser tools that the core skills don't use.

### Waiting for Lloyd

Nothing but the merge. This one goes in before `lab-deploy`'s.

## Shipped logs can be kept for days, not months (28 December 2026)

Branch `feat/limit-local-logs`, on top of `feat/ship-all-logs`.

### What's finished

- `vector` can limit the host's own journal by time and size (`vector_journal_keep_time`, `vector_journal_keep_size`). It's in this role so that only a host that ships its logs can have them cut. No limit is set by default, and unsetting one lifts it.
- `vector` marks a line as read only once the store has it. Before, restarting Vector while the store was away lost every line it had picked up. That mattered less while hosts kept months of logs.
- `technitium_dns` holds how many days of log files the server keeps (`technitium_dns_log_file_days`). The default is the server's own, 365.

### How it was tested

- `vector`'s Molecule scenario: a line past its time goes from the host and stays in the store, a newer line stays on the host, and a host with no limit keeps both. Bad times and sizes are refused.
- The same scenario stops the store, logs 500 lines, restarts Vector and starts the store. None of the 500 arrived before the fix, and all do now.
- `vector/tests/https_ingest.yml`, `signed_ingest.yml` and `offline_install.yml`. The first two had stopped working when the `caddy` role gained two settings, so they now set them.
- `technitium_dns/tests/blocking.yml` and `cluster.yml`.
- Rerun on this branch after running out of time on the first: `monitoring/tests/alertmanager_api.yml` and `openbao/tests/restore.yml` pass.

### Waiting for Lloyd

Nothing on this branch but the merge. `lab-deploy`'s work log says what to check before deploying it, as it deletes logs.

### Decisions made for you

- Fixed `technitium_dns/tests/cluster.yml`, which failed on `main` too on a busy machine. The servers query each other and count as clients, so a wait for two clients could end early. It now waits for the client by name. Its checks are unchanged.

### Not tested, or unsure

- journald deletes whole files, one a day, so a line can last up to a day past its time.
- A line can now be stored twice, if Vector stops after sending it and before the store's answer.

## Every log reaches the log store (28 December 2026)

Branch `feat/ship-all-logs`. Hosts can now send what only sat in files on them, so their local copies can be cut to a few days. That cut is the next branch, `feat/limit-local-logs`. This one deletes nothing.

### What's finished

- `vector` can open journald's audit socket (`vector_audit_to_journal`) and copy chosen files under `/var/log` into the journal (`vector_journal_files`). Each file has its own copier, which isn't root, can't write and has no network. Vector gains no access.
- `openbao` writes its audit records to the journal as well as its file. On by default.
- `sssd` logs to the journal rather than its own files.
- `technitium_dns` can log to the journal (`technitium_dns_logging_type`). The default stays the file. Client queries aren't logged.
- `monitoring`, `speedtest` and `go2rtc` containers log to journald by default.
- A log reader in `monitoring` can have a `filter`, which hides lines from it whatever it asks.

### How it was tested

- `vector` has its first Molecule scenario: Ubuntu 24.04 and Debian 13 shipping to a real VictoriaLogs, applied twice. Lines from a file only root can read arrive, before and after it's rotated. It's in CI.
- `openbao/tests/upgrade.yml` takes a server with only the file device onto both. The records arrive in the journal, and the secret it reads isn't in them.
- `sssd/tests/responder_sockets.yml`, `technitium_dns/tests/blocking.yml`, `monitoring/tests/victorialogs_auth.yml`, and two new ones, `go2rtc/tests/logs.yml` and `speedtest/tests/compose_logging.yml`.
- `go2rtc` logs a camera's whole address, password included, when the connection drops. It hides values that come from the env, as the role's do, and the new test holds it to that.

### Waiting for Lloyd

Nothing on this branch but the merge. Deploying is in `lab-deploy`'s work log.

### Decisions made for you

- OpenBao's second audit device is the journal, not a file reader, so nothing new can read the audit file. To undo it, set `openbao_audit_to_journal: false`.
- SSSD's setting is a drop-in for its service. Editing `/etc/default/sssd` would hold back its unattended upgrades.
- Fixed an unquoted condition in `go2rtc/tests/converge.yml` that current Ansible refuses.

### Not tested, or unsure

- No test shows an audit event arriving. The kernel only hands them to the machine's own network namespace, so a container can't. After the deploy on 29 December they arrived from every host that should send them.
- Lines that Vector hadn't sent when a host went down stay in that host's journal. Vector 0.56 can't read an earlier boot's journal on these systemd versions.
- A copier doesn't send what's written to its file while it's stopped.

## The workbench's tty1 login prompt (27 December 2026)

Branch `fix/workbench-tty1-getty`.

Its first pull request, 19, was closed unmerged on 28 December and the branch was deleted. It was asked for again the same day, as pull request 29.

### What's finished

The `workbench` role masks `getty@tty1`, which had failed and raised an alert. The machine is a VM with a real tty1. Tests of other roles run systemd in privileged containers, which share that tty1. Each one hangs up whatever is on the terminal, so the VM's login prompt was killed and restarted until systemd gave up. Both failures in the journal happened while such containers were running.

The check failed before the change and passes after it. The masking task was applied twice in the scenario's container: it stopped a running prompt, the prompt couldn't be started again, and the second run changed nothing.

The role's whole Molecule scenario passes with `main` of 28 December merged in, run as CI runs it: the role was applied twice, the second run changed nothing, and every check passed. The script tests, yamllint and ansible-lint on every role pass too.

### Not tested yet

- The real machine. After the playbook, `systemctl is-enabled getty@tty1` should print `masked`.

### Waiting for a decision

- Will you merge this and run the workbench playbook? I recommend it. Until then the alert can come back after any restart of the VM.

### Decisions made for you

- Masked on the machine, not in each test. About 30 tests start such containers, and one missed would bring the alert back. To undo it, remove the task and run `systemctl unmask getty@tty1`.
- Kept the alert rule as it is, so a real failure of any unit is still reported.

### Left as it is

- The serial console keeps its login prompt.
- Masking doesn't clear a failure already recorded. `systemctl reset-failed getty@tty1` does.

## Fewer repeat alerts from one fault (28 December 2026)

Branch `feat/quieter-outages`. Every alert was checked for others that the same fault sets off. The tracker will link those. These are the parts that belong in the generic monitoring role.

### What's finished

- `monitoring_alertmanager_critical_wait` sets how long a new critical waits before it's posted. The tracker still hears at once, so it can silence an alarm whose cause it knows. The default stays at 10 seconds.
- `DiskFilling` leaves out each VM's config mount, as `FilesystemReadOnly` already does. That mount is the node's storage pool again, so one full pool raised an alarm for itself and for every VM.
- vmalert-logs is scraped, as the job `vmalert-logs`. When it dies no logs are counted, `NotLogging` fires for every system, and until now nothing named the cause.

### How it was tested

- Each change had a failing test first: `critical_wait.yml` on real Alertmanager, `filesystem_readonly.yml` in promtool, and `log_rules.yml` with a real vmsingle scraping vmalert-logs.
- The role's `warning_wait`, `alert_timing`, `not_logging`, `discord`, `triage_intake` and `replication` tests pass, and `ansible-lint` passes on its `basic` profile.
- With the new Discord wording merged in, `critical_wait`, `warning_wait`, `alert_text`, `discord`, `triage_intake` and `filesystem_readonly` were run again and pass.
- Not tried on the live lab.

### Decisions made for you

- The role's default wait didn't change, so another site sees no difference. `lab-deploy` has to set it to `60s`, the wait already agreed.
- `AlertDeliveryFailing` in `lab-deploy` counts the jobs `alertmanager` and `vmalert` and expects four. The new job has a name of its own so that count stays right.

### Waiting for a decision

1. Will you merge this? I recommend it. It's safe before the tracker's linking change, as the wait stays at 10 seconds until `lab-deploy` sets it.

## Alertmanager's Discord posts read like the tracker's (28 December 2026)

Branch `feat/simpler-alert-messages`. Lloyd asked for every Discord message to be as simple as the "Needs you" ones. The tracker's own messages are done in `kiosk-dashboard`, on `feat/clearer-discord-messages`. This does the posts Alertmanager sends itself, which are mostly the criticals.

### What's finished

- A post starts with "Needs you:" or "Resolved:" and the problem, then the alert's name and severity, then the rule's description.
- A resolve doesn't repeat the description of what was wrong.
- A group lists only the alerts still firing, and counts only those. Before, it counted the ones that had cleared too.
- What's hidden from Discord hasn't changed.

### How it was tested

- `tests/alert_text.yml` is new. It renders six kinds of message with Alertmanager's own `amtool` and compares each one whole. It failed on the old text first.
- `tests/discord.yml`, `triage_intake.yml` and `warning_wait.yml` pass on a real Alertmanager.

### Decisions made for you

- A critical can't link to its ticket, since Alertmanager doesn't know the ticket's number when it posts.

### Not tested

- How the posts look in Discord itself.
- CI doesn't run any of the monitoring role's tests, this one included. They were run on the workbench.

### Waiting for Lloyd

1. Will you merge this, then run `playbooks/monitoring.yml` from `lab-deploy`? I recommend it. It needs no new settings.

## The deploy box installs without Ansible Galaxy (28 December 2026)

Branch `feat/deploy-box-without-galaxy`.

### What's finished

- `deploy_box` takes its collections from git at fixed commits. Galaxy answered 503 to everything on 28 December, which stopped the box being installed.
- The role refuses a branch or a tag where it wants a commit.
- An install of the collections that stops partway is finished on the next run. Before, the next run took it for done.
- CI's Molecule steps are named after the role they test.

### How it was tested

- The role's Molecule scenario from scratch, ansible-lint, yamllint, and the CI list's own tests.

### Decisions made for you

- `deploy_box_collections` takes `{repo, commit}` and no longer takes tarballs. A commit fixes the contents as a checksum does, and CI already works this way.

### Waiting for Lloyd

1. Will you merge this before the `lab-deploy` pull request that uses it? I recommend it. The older role can't read the new setting.

## The role that installs the deploy box (28 December 2026)

Branch `feat/deploy-box-role`, on top of `feat/box-asks-tracker`.

### What's finished

- `ansible/roles/deploy_box` installs the service, Ansible and its tools, and a merged commit of the code it runs.
- The service runs as its own user, which can't read the original credentials and can't change anything it runs.
- CI runs its Molecule scenario.

### How it was tested

- The Molecule scenario, from scratch, on Debian 13. The second run changes nothing. The real service runs a real play, reports one success and one failure, picks up a renewed credential, and the role refuses unmerged code, a missing token and a tracker without TLS.
- ansible-lint and yamllint.

### Not tested yet

- An unprivileged Incus container. The scenario's container is privileged, as the other roles' are.
- The real tools and collections. The scenario installs stand-ins for those, because Ansible Galaxy was down.

### Waiting for Lloyd

1. Will you merge this after `feat/box-asks-tracker`, once pull requests can be opened again? I recommend it. Nothing changes in the lab until the deployment uses the role.

### Decisions made for you

- Ansible is 2.18.20, the newest 2.18, because 2.18.6 has a known vulnerability (CVE-2026-11332). To change it, set `deploy_box_wheels`.
- The service has no metrics. If it stops, each repair fails after 30 minutes and pages, but nothing says so before a repair is needed, unless the service has failed outright.
- Commits it deployed before stay in `/srv/deploy-box`. They're small, and removing one could break a repair that's running.

## The deploy box asks the tracker for repairs (28 December 2026)

Branch `feat/box-asks-tracker`. The box no longer reads Forgejo for repairs. That changes the decision of 24 December, and was agreed on 28 December.

### What's finished

- `deploy-box` collects repairs from the incident tracker, takes each one once, runs it and reports the result.
- Its Forgejo settings, its Forgejo token and its record file are gone. The tracker's database now makes sure a repair runs once.
- `internal/dispatch` stays, unused, for the deploy buttons in part two.
- CI's lint and role tests get their Ansible collections from fixed commits on GitHub, listed in `.forgejo/collections.yml`. Ansible Galaxy was answering 503 to everything on 28 December, which failed both jobs. A test refuses an install that would ask Galaxy, and a role that uses a collection the list doesn't have. To move to a newer release, change its commit there.

### How it was tested

- Unit tests with the race detector, for every refusal and for a crash, a stop, a tracker that's down and a redirect to a sign-in page.
- The real `deploy-box` against the real tracker from `kiosk-dashboard`'s `feat/box-repairs`, on Postgres 16.15. One repair worked, one play failed, one was too old and one had been cut off. The tracker recorded all four correctly. `ansible-playbook` was a stand-in.

### Not tested yet

- A real repair in the lab. It needs the pieces below.

### Waiting for Lloyd

1. Will you merge this once pull requests can be opened again? I recommend it, in either order with `feat/box-repairs`. Nothing in the lab runs the box yet.

### Decisions made for you

- The box keeps nothing on disk. If it crashes in the middle of a repair, that repair is reported as failed when it returns, and isn't repeated.
- While a result can't be delivered, no other repair starts.

## The deploy box's repair service (28 December 2026)

Branch `feat/deploy-box`. It's the first piece of part one of lab-deploy's `docs/releases.md`: a service that takes the Forgejo runner's place on the host that holds the lab's credentials.

### What's finished

`automation/cmd/deploy-box`. It reads the repair workflow's runs from Forgejo, acts once on each run the tracker's own account started, runs the repair from the deployed code, and reports the result. `automation/README.md` says how it decides.

### How it was tested

- Unit tests with the race detector. Every refusal has a test: someone else's run, a push, another workflow, bad inputs, an old request, a damaged record.
- The part that reads Forgejo was also run against a real Forgejo 17.0.2 in Docker, the version the `forgejo` role installs. The test re-runs one account's run from another account.
- `ansible-playbook`, the incus CLI and the tracker are stand-ins in these tests.

### Not tested yet

- A real repair, from ticket to result. It needs the pieces below.
- The new CI job `forgejo-runs`. It pulls an image from `data.forgejo.org`, and I don't know if the Docker runners can reach that.

### Waiting for Lloyd

1. Will you merge this? Nothing uses it until the role exists, so it changes nothing in the lab. I recommend it.
2. Should the box collect repairs from the tracker instead of from Forgejo's run list? I recommend yes: the tracker's Forgejo account and token would go, and with them most of the checks in this branch. It would change the decision of 24 December, so I built what was agreed. `internal/dispatch` and the checks on who started a run would be replaced. The rest stays.

### Still to build for part one

- The role that installs the service, with a Molecule scenario.
- The tracker's side, in `kiosk-dashboard`: `POST /api/repairs/<run ID>/result`, and no longer reading a repair's result from the Forgejo run.
- In `lab-deploy`: the play, the old runner's removal, `remediate.yml` cut down to one step on the ordinary runners, and exact versions for the collections and the CIS role.

### Decisions made for you

- A run counts by its ID alone, and the box remembers only the highest one it has seen. If Forgejo ever listed a lower ID after a higher one, that request would never run. To change it, keep a list of IDs in `internal/repairs/record.go`.
- A request over 30 minutes old is refused, so a box that was down doesn't run stale repairs when it returns. It's `maxAge` in `internal/repairs/repairs.go`.
- A play may take 10 minutes, and the box looks for new runs every 15 seconds. Both are flags.
- The allowlist is still checked by the playbook, not a second time by the service.
- None of the earlier broker's code is used. That branch isn't on Forgejo, and the policy package here checks GitHub's tokens, which this service doesn't get.

### Unsure of

- The service writes no metrics, so a box that can't reach Forgejo shows only in its log. The role should add an alert for that.

### A correction for lab-deploy's `docs/releases.md`

Section 2 says a run's event must be `workflow_dispatch`. In Forgejo 17 the `event` field is empty for a dispatched run, and `trigger_event` has the value. Checks 1 and 2 in section 10 are answered: Forgejo records who dispatched a run and keeps that name after a re-run, and an account with Actions read alone can see the inputs.
