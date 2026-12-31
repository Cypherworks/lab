// Package supervisor runs one Docker runner VM: it restores the VM to its
// golden snapshot, registers it as a single-job Forgejo runner, waits for the
// job to end by watching Forgejo and Incus, and starts again. The signal that
// a job ended never comes from the VM, since the job controls the VM. Once a
// week, between jobs, it patches the golden snapshot.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Cypherworks/lab/automation/internal/runners"
)

// startRunner is the golden image's hand-off script; it reads the runner file.
const startRunner = "/usr/local/sbin/start-forgejo-runner"

// nameTime stamps runner and golden snapshot names in UTC.
const nameTime = "20060102T150405Z"

// goldenPrefix starts every golden snapshot's name.
const goldenPrefix = "golden-"

// checkGolden is the golden image's own check that it's fit to snapshot.
const checkGolden = "/usr/local/sbin/check-golden"

// keepGoldens is how many golden snapshots a refresh leaves, newest first.
const keepGoldens = 2

// upgrade patches the VM from every origin, keeping its own config files.
var upgrade = []string{"sh", "-c", "export DEBIAN_FRONTEND=noninteractive; apt-get update -q &&" +
	" apt-get full-upgrade -y -q -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold"}

// Forge is the part of the runners client the loop uses.
type Forge interface {
	Register(ctx context.Context, name string, labels []string) (runners.Runner, string, error)
	Get(ctx context.Context, id int64) (runners.Runner, error)
	Delete(ctx context.Context, id int64) error
	List(ctx context.Context) ([]runners.Runner, error)
}

// Incus is the part of the incus client the loop uses.
type Incus interface {
	Stop(ctx context.Context, vm string) error
	Start(ctx context.Context, vm string) error
	Restore(ctx context.Context, vm, snapshot string) error
	NewestGolden(ctx context.Context, vm string) (string, error)
	Goldens(ctx context.Context, vm string) ([]string, error)
	Shutdown(ctx context.Context, vm string, timeout time.Duration) error
	Snapshot(ctx context.Context, vm, name string) error
	DeleteSnapshot(ctx context.Context, vm, name string) error
	Running(ctx context.Context, vm string) (bool, error)
	Exec(ctx context.Context, vm string, stdin io.Reader, command ...string) error
}

// Clock tells the time and waits, so tests can run hours in microseconds.
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
	After(d time.Duration) <-chan time.Time
}

// RealClock is the wall clock.
type RealClock struct{}

// Now is time.Now.
func (RealClock) Now() time.Time { return time.Now() }

// After is time.After.
func (RealClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Sleep waits d, or returns early with ctx's error.
func (RealClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// State is where a VM is in its cycle.
type State int

const (
	Resetting State = iota
	Registering
	Idle
	Busy
	Failed
	Drained
	Refreshing
)

var stateNames = [...]string{"resetting", "registering", "idle", "busy", "failed", "drained", "refreshing"}

func (s State) String() string { return stateNames[s] }

// ErrFailed means the VM's reset kept failing and the VM is stopped.
var ErrFailed = errors.New("reset kept failing")

// ErrDrained means the loop was told to stop and has stopped the VM.
var ErrDrained = errors.New("drained")

// ErrNotStopped means the loop was told to stop but couldn't stop the VM.
var ErrNotStopped = errors.New("VM may still be running")

// Timing holds the loop's intervals, deadlines and backoffs.
type Timing struct {
	Poll             time.Duration
	Online           time.Duration
	Lifetime         time.Duration
	Ready            time.Duration
	ReadyPoll        time.Duration
	Exec             time.Duration
	ResetBackoff     []time.Duration
	MintBackoffStart time.Duration
	MintBackoffMax   time.Duration
	RefreshAfter     time.Duration
	RefreshRetry     time.Duration
	Upgrade          time.Duration
	Shutdown         time.Duration
}

// DefaultTiming is lab-deploy docs/docker-runner-reset.md's timing.
func DefaultTiming() Timing {
	return Timing{
		Poll:             15 * time.Second,
		Online:           5 * time.Minute,
		Lifetime:         time.Hour,
		Ready:            5 * time.Minute,
		ReadyPoll:        2 * time.Second,
		Exec:             time.Minute,
		ResetBackoff:     []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute},
		MintBackoffStart: 15 * time.Second,
		MintBackoffMax:   5 * time.Minute,
		RefreshAfter:     7 * 24 * time.Hour,
		RefreshRetry:     24 * time.Hour,
		Upgrade:          30 * time.Minute,
		Shutdown:         5 * time.Minute,
	}
}

// VM supervises one Docker runner VM. Use it from one goroutine.
type VM struct {
	Name       string
	Labels     []string
	Forge      Forge
	Incus      Incus
	Clock      Clock
	Timing     Timing
	MetricsDir string
	Log        *slog.Logger

	state        State
	since        time.Time
	golden       string
	jobs         int
	mintFailures int
	resetsOK     int
	resetsFailed int
	undeleted    []int64
	refreshFail  time.Time
	stopErr      error
}

// Cycle runs one reset, registration and job, and leaves the VM stopped.
func (v *VM) Cycle(ctx context.Context) (err error) {
	defer func() {
		if !errors.Is(err, ErrDrained) {
			return
		}
		if v.stopErr != nil {
			v.setState(Failed)
			err = fmt.Errorf("%s: %w: %v", v.Name, ErrNotStopped, v.stopErr)
			return
		}
		v.setState(Drained)
	}()
	v.retryDeletes(ctx)
	if v.refreshDue() {
		if err := v.refresh(ctx); err != nil {
			v.stop(ctx)
			if ctx.Err() != nil {
				return ErrDrained
			}
			v.refreshFail = v.Clock.Now()
			v.log().Warn("golden refresh failed, keeping the old golden", "err", err)
		}
	}
	started, err := v.reset(ctx)
	if err != nil {
		return err
	}
	runner, file, err := v.mint(ctx)
	if err != nil {
		v.stop(ctx)
		return ErrDrained
	}
	v.setState(Registering)
	err = v.exec(ctx, strings.NewReader(file), startRunner)
	if err != nil {
		v.log().Warn("hand-off failed", "runner", runner.ID, "err", err)
		v.finish(ctx, runner.ID)
		if ctx.Err() != nil {
			return ErrDrained
		}
		return nil
	}
	return v.watch(ctx, runner.ID, started)
}

// Cleanup stops the VM and deletes any runner that an earlier loop left it.
func (v *VM) Cleanup(ctx context.Context) error {
	all, err := v.Forge.List(ctx)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	mine := regexp.MustCompile(`^` + regexp.QuoteMeta(v.Name) + `-\d{8}T\d{6}Z$`)
	if slices.ContainsFunc(all, func(r runners.Runner) bool { return mine.MatchString(r.Name) }) {
		v.stop(ctx)
	}
	var errs []error
	for _, r := range all {
		if mine.MatchString(r.Name) {
			v.log().Info("deleting a runner left by an earlier run", "runner", r.ID, "name", r.Name)
			errs = append(errs, v.Forge.Delete(ctx, r.ID))
		}
	}
	return errors.Join(errs...)
}

// State reports where the VM is in its cycle.
func (v *VM) State() State { return v.state }

// Jobs counts the jobs the VM has run.
func (v *VM) Jobs() int { return v.jobs }

// MintFailures counts failed runner registrations.
func (v *VM) MintFailures() int { return v.mintFailures }

// reset restores the newest golden snapshot and boots it, with backoff.
func (v *VM) reset(ctx context.Context) (time.Time, error) {
	for attempt := 0; ; attempt++ {
		v.setState(Resetting)
		started, err := v.resetOnce(ctx)
		if err == nil {
			v.resetsOK++
			v.publish()
			return started, nil
		}
		if ctx.Err() != nil {
			v.stop(ctx)
			return time.Time{}, ErrDrained
		}
		v.resetsFailed++
		v.log().Warn("reset failed", "attempt", attempt+1, "err", err)
		if attempt == len(v.Timing.ResetBackoff) {
			v.stop(ctx)
			v.setState(Failed)
			return time.Time{}, fmt.Errorf("%s: %w: %v", v.Name, ErrFailed, err)
		}
		if v.pause(ctx, v.Timing.ResetBackoff[attempt]) != nil {
			v.stop(ctx)
			return time.Time{}, ErrDrained
		}
	}
}

func (v *VM) resetOnce(ctx context.Context) (time.Time, error) {
	if err := v.Incus.Stop(ctx, v.Name); err != nil {
		return time.Time{}, err
	}
	golden, err := v.Incus.NewestGolden(ctx, v.Name)
	if err != nil {
		return time.Time{}, err
	}
	if err := v.Incus.Restore(ctx, v.Name, golden); err != nil {
		return time.Time{}, err
	}
	if err := v.Incus.Start(ctx, v.Name); err != nil {
		return time.Time{}, err
	}
	started := v.Clock.Now()
	v.golden = golden
	return started, v.waitReady(ctx)
}

// refreshDue reports whether the golden the last reset restored is a week
// old, and no refresh has failed in the last day.
func (v *VM) refreshDue() bool {
	built, err := time.Parse(nameTime, strings.TrimPrefix(v.golden, goldenPrefix))
	if err != nil {
		return false
	}
	now := v.Clock.Now()
	return now.Sub(built) >= v.Timing.RefreshAfter &&
		(v.refreshFail.IsZero() || now.Sub(v.refreshFail) >= v.Timing.RefreshRetry)
}

// refresh patches the golden snapshot: it boots the newest golden, which no
// job has touched, upgrades it, boots the result so the checks see what
// every job will, and snapshots it cleanly stopped. Any failure takes no
// snapshot, so the old golden stands.
func (v *VM) refresh(ctx context.Context) error {
	v.setState(Refreshing)
	from := v.golden
	if _, err := v.resetOnce(ctx); err != nil {
		return err
	}
	if err := v.execFor(ctx, v.Timing.Upgrade, upgrade...); err != nil {
		return fmt.Errorf("upgrade: %w", err)
	}
	if err := v.shutdown(ctx); err != nil {
		return err
	}
	if err := v.Incus.Start(ctx, v.Name); err != nil {
		return err
	}
	if err := v.waitReady(ctx); err != nil {
		return err
	}
	if err := v.execFor(ctx, v.Timing.Upgrade, checkGolden); err != nil {
		return fmt.Errorf("golden checks: %w", err)
	}
	if err := v.shutdown(ctx); err != nil {
		return err
	}
	name := goldenPrefix + v.Clock.Now().UTC().Format(nameTime)
	if err := v.Incus.Snapshot(ctx, v.Name, name); err != nil {
		return err
	}
	v.golden = name
	v.log().Info("golden refreshed", "from", from, "to", name)
	v.prune(ctx)
	return nil
}

// prune deletes all but the newest goldens; a failure is only logged.
func (v *VM) prune(ctx context.Context) {
	goldens, err := v.Incus.Goldens(ctx, v.Name)
	var errs []error
	for _, g := range goldens[:max(0, len(goldens)-keepGoldens)] {
		errs = append(errs, v.Incus.DeleteSnapshot(ctx, v.Name, g))
	}
	if err := errors.Join(append(errs, err)...); err != nil {
		v.log().Warn("pruning old goldens failed", "err", err)
	}
}

// shutdown stops the VM cleanly, as a snapshot must be of a clean stop.
func (v *VM) shutdown(ctx context.Context) error {
	return v.await(ctx, v.Timing.Shutdown, func(ctx context.Context) error {
		return v.Incus.Shutdown(ctx, v.Name, v.Timing.Shutdown)
	})
}

// execFor runs command in the VM with a deadline of d.
func (v *VM) execFor(ctx context.Context, d time.Duration, command ...string) error {
	return v.await(ctx, d, func(ctx context.Context) error {
		return v.Incus.Exec(ctx, v.Name, nil, command...)
	})
}

// await runs do with a deadline of d, refreshing the heartbeat each poll
// while it runs, so a long step never reads as a dead loop. The deadline
// is on the loop's clock, and do gets a context that ends with it.
func (v *VM) await(ctx context.Context, d time.Duration, do func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- do(ctx) }()
	deadline := v.Clock.Now().Add(d)
	for {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			<-done
			return ctx.Err()
		case <-v.Clock.After(v.Timing.Poll):
			v.publish()
			if !v.Clock.Now().Before(deadline) {
				cancel()
				<-done
				return fmt.Errorf("still running after %v", d)
			}
		}
	}
}

// waitReady waits for the incus agent and Docker to answer inside the VM.
func (v *VM) waitReady(ctx context.Context) error {
	deadline := v.Clock.Now().Add(v.Timing.Ready)
	for {
		err := v.exec(ctx, nil, "docker", "info")
		if err == nil {
			return nil
		}
		if !v.Clock.Now().Before(deadline) {
			return fmt.Errorf("docker not ready within %v: %w", v.Timing.Ready, err)
		}
		if err := v.pause(ctx, v.Timing.ReadyPoll); err != nil {
			return err
		}
	}
}

// mint registers a single-job runner, retrying with backoff until ctx ends.
func (v *VM) mint(ctx context.Context) (runners.Runner, string, error) {
	backoff := v.Timing.MintBackoffStart
	for {
		name := v.Name + "-" + v.Clock.Now().UTC().Format(nameTime)
		r, file, err := v.Forge.Register(ctx, name, v.Labels)
		if err == nil {
			return r, file, nil
		}
		if ctx.Err() != nil {
			return runners.Runner{}, "", ctx.Err()
		}
		v.mintFailures++
		v.publish()
		v.log().Warn("mint failed", "name", name, "err", err)
		if err := v.pause(ctx, backoff); err != nil {
			return runners.Runner{}, "", err
		}
		backoff = min(2*backoff, v.Timing.MintBackoffMax)
	}
}

// watch polls Forgejo and Incus until the job ends: Forgejo deletes the runner then.
func (v *VM) watch(ctx context.Context, id int64, started time.Time) error {
	handedOff := v.Clock.Now()
	online, busy, ran, draining := false, false, false, false
	for {
		if err := v.Clock.Sleep(ctx, v.Timing.Poll); err != nil && !draining {
			if !busy {
				v.finish(ctx, id)
				return ErrDrained
			}
			v.log().Info("draining after the running job")
			draining = true
			ctx = context.WithoutCancel(ctx)
		}
		v.publish()
		now := v.Clock.Now()
		if now.Sub(started) >= v.Timing.Lifetime {
			v.log().Warn("lifetime cap reached, killing the job", "runner", id)
			break
		}
		if !online && now.Sub(handedOff) >= v.Timing.Online {
			v.log().Warn("runner never came online", "runner", id)
			break
		}
		up, err := v.Incus.Running(ctx, v.Name)
		if err != nil {
			v.log().Warn("VM state lookup failed", "err", err)
			continue
		}
		if !up {
			v.log().Info("VM is not running", "runner", id)
			break
		}
		r, err := v.Forge.Get(ctx, id)
		if errors.Is(err, runners.ErrNotFound) {
			ran = true
			break
		}
		if err != nil {
			v.log().Warn("runner lookup failed", "runner", id, "err", err)
			continue
		}
		if r.Busy() {
			online, busy, ran = true, true, true
			v.setState(Busy)
			continue
		}
		if !r.Online() {
			if online {
				break
			}
			continue
		}
		online = true
		v.setState(Idle)
	}
	if ran {
		v.jobs++
	}
	v.finish(ctx, id)
	if draining {
		return ErrDrained
	}
	return nil
}

// exec runs command in the VM, bounded so a hung guest can't hold the loop.
func (v *VM) exec(ctx context.Context, stdin io.Reader, command ...string) error {
	ctx, cancel := context.WithTimeout(ctx, v.Timing.Exec)
	defer cancel()
	return v.Incus.Exec(ctx, v.Name, stdin, command...)
}

// finish stops the VM, then deletes the runner, which would go on polling.
func (v *VM) finish(ctx context.Context, id int64) {
	ctx = context.WithoutCancel(ctx)
	v.setState(Resetting)
	v.stop(ctx)
	if err := v.Forge.Delete(ctx, id); err != nil {
		v.log().Warn("delete failed, retrying next cycle", "runner", id, "err", err)
		v.undeleted = append(v.undeleted, id)
	}
}

func (v *VM) retryDeletes(ctx context.Context) {
	var left []int64
	for _, id := range v.undeleted {
		if err := v.Forge.Delete(ctx, id); err != nil {
			v.log().Warn("delete failed again", "runner", id, "err", err)
			left = append(left, id)
		}
	}
	v.undeleted = left
}

// pause waits d in poll-sized steps, refreshing the heartbeat after each.
func (v *VM) pause(ctx context.Context, d time.Duration) error {
	for {
		step := min(d, v.Timing.Poll)
		if err := v.Clock.Sleep(ctx, step); err != nil {
			return err
		}
		v.publish()
		if d -= step; d <= 0 {
			return nil
		}
	}
}

// stop stops the VM even if ctx is cancelled, but only waits so long for it.
func (v *VM) stop(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), v.Timing.Exec)
	defer cancel()
	v.stopErr = v.Incus.Stop(ctx, v.Name)
	if v.stopErr != nil {
		v.log().Error("stop failed", "err", v.stopErr)
	}
}

func (v *VM) setState(s State) {
	if s != v.state || v.since.IsZero() {
		v.state = s
		v.since = v.Clock.Now()
	}
	v.publish()
}

func (v *VM) log() *slog.Logger {
	if v.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return v.Log.With("vm", v.Name)
}

// publish writes the VM's metrics for node_exporter's textfile collector.
func (v *VM) publish() {
	if v.MetricsDir == "" {
		return
	}
	path := filepath.Join(v.MetricsDir, "docker_runner_"+v.Name+".prom")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(v.metrics()), 0o644); err != nil {
		v.log().Error("writing metrics failed", "err", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		v.log().Error("writing metrics failed", "err", err)
	}
}

func (v *VM) metrics() string {
	var b strings.Builder
	vm := fmt.Sprintf(`vm=%q`, v.Name)
	b.WriteString("# TYPE docker_runner_state gauge\n")
	for s, name := range stateNames {
		on := 0
		if State(s) == v.state {
			on = 1
		}
		fmt.Fprintf(&b, "docker_runner_state{%s,state=%q} %d\n", vm, name, on)
	}
	fmt.Fprintf(&b, "# TYPE docker_runner_state_since_seconds gauge\n")
	fmt.Fprintf(&b, "docker_runner_state_since_seconds{%s} %d\n", vm, v.since.Unix())
	fmt.Fprintf(&b, "# TYPE docker_runner_resets_total counter\n")
	fmt.Fprintf(&b, "docker_runner_resets_total{%s,result=\"ok\"} %d\n", vm, v.resetsOK)
	fmt.Fprintf(&b, "docker_runner_resets_total{%s,result=\"failed\"} %d\n", vm, v.resetsFailed)
	fmt.Fprintf(&b, "# TYPE docker_runner_jobs_total counter\n")
	fmt.Fprintf(&b, "docker_runner_jobs_total{%s} %d\n", vm, v.jobs)
	fmt.Fprintf(&b, "# TYPE docker_runner_mint_failures_total counter\n")
	fmt.Fprintf(&b, "docker_runner_mint_failures_total{%s} %d\n", vm, v.mintFailures)
	if t, err := time.Parse(nameTime, strings.TrimPrefix(v.golden, goldenPrefix)); err == nil {
		fmt.Fprintf(&b, "# TYPE docker_runner_golden_timestamp_seconds gauge\n")
		fmt.Fprintf(&b, "docker_runner_golden_timestamp_seconds{%s} %d\n", vm, t.Unix())
	}
	fmt.Fprintf(&b, "# TYPE docker_runner_heartbeat_timestamp_seconds gauge\n")
	fmt.Fprintf(&b, "docker_runner_heartbeat_timestamp_seconds{%s} %d\n", vm, v.Clock.Now().Unix())
	return b.String()
}
