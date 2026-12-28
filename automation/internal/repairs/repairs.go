// Package repairs decides which dispatched runs the deploy box acts on, runs
// each one's repair once, and tells the incident tracker how it ended.
//
// A run counts only if the tracker's own account started it by hand from the
// right workflow. Forgejo lets anyone with Actions write re-run somebody
// else's run under its first name and ID, so an ID works once: the box writes
// it down, as failed, before the repair starts. A crash can lose a repair but
// never repeat one. Which actions and hosts are allowed is the play's to
// check, against the allowlist in the code that was last deployed.
package repairs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"slices"
	"time"

	"github.com/Cypherworks/lab/automation/internal/dispatch"
)

// maxAge is how old a request may be before the box refuses it.
const maxAge = 30 * time.Minute

const cutOff = "the deploy box stopped before the repair finished"

// ErrUnknownRun means the tracker has no repair with that run.
var ErrUnknownRun = errors.New("the tracker doesn't know the run")

// name is what an action or a host may be called, as the tracker has it.
var name = regexp.MustCompile(`\A[a-z0-9-]{1,63}\z`)

// Repair is one action for one inventory host.
type Repair struct{ Action, Host string }

// Result is how the repair that a run asked for ended.
type Result struct {
	RunID     int64  `json:"run_id"`
	Succeeded bool   `json:"succeeded"`
	Detail    string `json:"detail"`
}

// Forge lists the runs of the repair workflow.
type Forge interface {
	Since(ctx context.Context, last int64) ([]dispatch.Run, error)
	Newest(ctx context.Context) (int64, error)
}

// Tracker hears how each repair ended.
type Tracker interface {
	Report(ctx context.Context, r Result) error
}

// Config is what a Box needs. Requester is the tracker's Forgejo account ID.
type Config struct {
	Forge     Forge
	Requester int64
	Workflow  string
	StateFile string
	Play      func(context.Context, Repair) error
	Tracker   Tracker
	Now       func() time.Time
	Log       *slog.Logger
}

// Box runs repairs one at a time.
type Box struct {
	cfg Config
	rec record
}

// Open reads the box's record. A new box counts every existing run as used.
func Open(ctx context.Context, cfg Config) (*Box, error) {
	if cfg.Requester <= 0 {
		return nil, fmt.Errorf("%d is no Forgejo account ID", cfg.Requester)
	}
	rec, err := readRecord(cfg.StateFile)
	if errors.Is(err, fs.ErrNotExist) {
		newest, err := cfg.Forge.Newest(ctx)
		if err != nil {
			return nil, fmt.Errorf("find the newest run: %w", err)
		}
		rec = record{LastRun: &newest}
		if err := rec.write(cfg.StateFile); err != nil {
			return nil, err
		}
		cfg.Log.Info("new record: every run so far is ignored", "last_run", newest)
	} else if err != nil {
		return nil, err
	}
	return &Box{cfg: cfg, rec: rec}, nil
}

// Poll runs the repairs asked for since the last poll and reports them.
func (b *Box) Poll(ctx context.Context) error {
	runs, err := b.cfg.Forge.Since(ctx, *b.rec.LastRun)
	if err != nil {
		return errors.Join(err, b.report(ctx))
	}
	for _, run := range runs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := b.handle(ctx, run); err != nil {
			return err
		}
	}
	return b.report(ctx)
}

// handle uses up one run. It returns an error only if it can't record it.
func (b *Box) handle(ctx context.Context, run dispatch.Run) error {
	log := b.cfg.Log.With("run", run.ID)
	next := record{LastRun: &run.ID, Unreported: b.rec.Unreported}
	if why := b.notOurs(run); why != "" {
		log.Warn("ignored a run", "why", why, "user", run.UserID)
		return b.save(next)
	}
	repair, why := b.read(run)
	result := Result{RunID: run.ID, Detail: cutOff}
	if why != "" {
		result.Detail = "refused: " + why
	}
	next.Unreported = append(slices.Clone(next.Unreported), result)
	if err := b.save(next); err != nil {
		return err
	}
	if why != "" {
		log.Warn("refused a repair", "why", why)
		return nil
	}
	log = log.With("action", repair.Action, "host", repair.Host)
	log.Info("repair started")
	result.Succeeded, result.Detail = true, "the play finished"
	// A repair that has started is let finish when the box is told to stop.
	if err := b.cfg.Play(context.WithoutCancel(ctx), repair); err != nil {
		result.Succeeded, result.Detail = false, err.Error()
	}
	log.Info("repair ended", "succeeded", result.Succeeded, "detail", result.Detail)
	next.Unreported = slices.Clone(next.Unreported)
	next.Unreported[len(next.Unreported)-1] = result
	return b.save(next)
}

// notOurs says why a run isn't a request from the tracker, or "".
func (b *Box) notOurs(run dispatch.Run) string {
	switch {
	case run.Event != "workflow_dispatch":
		return "it wasn't started by hand"
	case run.Workflow != b.cfg.Workflow:
		return "it's another workflow's"
	case run.UserID != b.cfg.Requester:
		return "the tracker didn't start it"
	}
	return ""
}

// read takes the repair out of the tracker's run, or says why it can't.
func (b *Box) read(run dispatch.Run) (Repair, string) {
	repair := Repair{Action: run.Inputs["action"], Host: run.Inputs["host"]}
	switch {
	case len(run.Inputs) != 2 || !name.MatchString(repair.Action) || !name.MatchString(repair.Host):
		return Repair{}, "it must name an action and a host, in lowercase letters, digits and hyphens"
	case b.cfg.Now().Sub(run.Created) > maxAge:
		return Repair{}, fmt.Sprintf("it was asked for over %d minutes ago", int(maxAge.Minutes()))
	}
	return repair, ""
}

// report sends each result the tracker hasn't had, oldest first.
func (b *Box) report(ctx context.Context) error {
	for len(b.rec.Unreported) > 0 {
		result := b.rec.Unreported[0]
		err := b.cfg.Tracker.Report(ctx, result)
		if errors.Is(err, ErrUnknownRun) {
			b.cfg.Log.Warn("dropped a result, since the tracker doesn't know the run", "run", result.RunID)
		} else if err != nil {
			return fmt.Errorf("report run %d: %w", result.RunID, err)
		}
		if err := b.save(record{LastRun: b.rec.LastRun, Unreported: slices.Clone(b.rec.Unreported[1:])}); err != nil {
			return err
		}
	}
	return nil
}

func (b *Box) save(next record) error {
	if err := next.write(b.cfg.StateFile); err != nil {
		return err
	}
	b.rec = next
	return nil
}
