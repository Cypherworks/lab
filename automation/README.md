# automation

Go code for the AWS Lambdas that hold the lab automation's root of trust: the broker (issues short-lived apply credentials and down-scoped GitHub App tokens to verified workflow runs), the registrar (mints single-job runner configs for enrolled hosts) and the manifest function (creates the GitHub App and stores its key in SSM). Generic mechanism only; the deploy repo supplies account, org, repository and actor IDs.

It also holds `runner-supervisor`, a daemon that runs on a lab host rather than in AWS: it resets a Docker runner VM to its golden Incus snapshot after every job and registers the clean VM as an ephemeral (single-job) Forgejo runner, so the registration credential never enters the VM. Once a week, between jobs, it patches the golden snapshot. Design: lab-deploy `docs/docker-runner-reset.md` and `docs/forgejo-runners.md`.

And it holds `deploy-box`, a service for the one host that has credentials for the lab. It runs the repairs that the incident tracker asks for, so that host needs no Forgejo runner and a pushed branch has no credentials to take. Design: lab-deploy `docs/releases.md`.

Design: Cypherworks/lab-deploy#245.

## Layout

- `internal/oidc` verifies GitHub Actions OIDC ID tokens (RS256 against GitHub's JWKS, issuer, audience, exp/nbf/iat with 30s leeway) and returns the claims. It doesn't authorise them.
- `internal/runners` registers ephemeral Forgejo runners and returns each one's `.runner` file, and reads, lists and deletes an org's runners with an access token. Its errors never carry a response body, since a registration's body is a credential.
- `internal/incus` drives instances in one Incus project through the `incus` CLI, so a client certificate restricted to that project is all it needs.
- `internal/supervisor` is the per-VM loop: restore, boot, register, hand the runner file in on stdin, then watch Forgejo and Incus (never the VM) for the job's end. It writes node_exporter textfile metrics.
- `cmd/runner-supervisor` runs one VM's loop. SIGTERM drains it; exit code 3 means the VM's reset kept failing and it's left stopped.
- `internal/dispatch` reads the runs of one Forgejo workflow that were started by hand: who started each and with what inputs. Nothing uses it yet; it's for the deploy buttons, part two of the design.
- `internal/repairs` runs the repairs the tracker holds, each at most once, and refuses those that are old or badly named.
- `internal/play` runs one repair with `ansible-playbook`, with a private copy of the Incus config and none of the service's own environment.
- `internal/tracker` collects repairs from the incident tracker and tells it how they ended.
- `cmd/deploy-box` joins the last three. `deploy-box -help` lists its settings.

More packages and the `cmd/<function>` entry points land in later PRs.

## The deploy box

The incident tracker holds the repairs, and the box asks it for them every 15 seconds. The box accepts no connections. For each repair:

1. It refuses one whose action or host isn't lowercase letters, digits and hyphens, or that was asked for over 30 minutes ago.
2. It tells the tracker the repair is starting. The tracker allows that once, so a repair can't run twice.
3. It runs the playbook, which checks the action and the host against the allowlist in the code that was last deployed.
4. It tells the tracker how the repair ended. If the tracker can't be reached, the box keeps trying and starts nothing else.

The box looks only between plays, so a repair that's already running when it looks was cut off by a crash. It reports that one as failed and doesn't repeat it. This means only one box may run.

The `deploy_box` role installs it.

The tracker's answers decide what runs, so `-tracker-url` must be HTTPS, and a redirect counts as an error. The calls are in the `kiosk-dashboard` README, under `/api/box/fixes`.

What Forgejo 17.0.2 does, for part two, checked against a running instance on 2026-12-28 (`internal/dispatch/forgejo_integration_test.go` repeats it):

- A dispatched run names the account that started it in `trigger_user`. Its `event` is empty, so read `trigger_event`.
- Re-running a run keeps its ID and its first `trigger_user`, whoever pressed the button. An account with Actions write can re-run anyone's run, so an ID must work only once.
- An account whose only access is Actions read, with a `read:repository` token, can see a run's inputs and can't start, re-run or cancel one.

## Build and test

Go 1.25, standard library only so far.

```bash
cd automation
go vet ./...
go test -race ./...
go test -tags integration ./internal/dispatch   # starts Forgejo in Docker
```

Tests run real logic: tokens are signed with RSA keys generated per test, and an `httptest` server stands in for GitHub's JWKS endpoint. The supervisor's tests drive the loop with a fake clock against in-memory Forgejo and Incus stand-ins, and the `incus` wrapper's tests run a stand-in `incus` script. `httptest` binds a local port, so the tests fail inside a sandbox that forbids local binding.

`runner-supervisor` ships as a static binary: `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o runner-supervisor ./cmd/runner-supervisor`.

Lambdas run on the `provided.al2023` runtime as a single static `bootstrap` binary (`CGO_ENABLED=0`, `-trimpath`, `-tags lambda.norpc`).
