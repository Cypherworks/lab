# Work log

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
