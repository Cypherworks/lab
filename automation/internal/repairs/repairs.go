// Package repairs runs the repairs that the incident tracker holds for the
// deploy box, one at a time, and tells the tracker how each one ended.
//
// The tracker hands each repair out once: the box may play one only after the
// tracker has recorded its start. A repair that's running when the box looks
// must have been cut off, since the box looks only between plays, so it's
// reported as failed and never repeated. That holds for one box alone. Which
// actions and hosts are allowed is the play's to check, against the allowlist
// in the code that was last deployed.
package repairs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"
)

// maxAge is how old a request may be before the box refuses it.
const maxAge = 30 * time.Minute

const cutOff = "the deploy box stopped before the repair finished"

// ErrTaken means a repair has started or ended, so it can't be started.
var ErrTaken = errors.New("the repair isn't waiting to start")

// name is what an action or a host may be called, as the tracker has it.
var name = regexp.MustCompile(`\A[a-z0-9-]{1,63}\z`)

// Repair is one action for one inventory host.
type Repair struct {
	ID        int64
	Action    string
	Host      string
	Requested time.Time
	Running   bool
}

// Result is how a repair ended.
type Result struct {
	ID        int64
	Succeeded bool
	Detail    string
}

// Tracker holds the repairs. Start returns ErrTaken for all but one caller.
type Tracker interface {
	Waiting(ctx context.Context) ([]Repair, error)
	Start(ctx context.Context, id int64) error
	Finish(ctx context.Context, r Result) error
}

// Box is the one deploy box.
type Box struct {
	Tracker Tracker
	Play    func(context.Context, Repair) error
	Now     func() time.Time
	Log     *slog.Logger

	// owed is a result the tracker hasn't had yet.
	owed *Result
}

// Poll plays the repairs that are waiting. It starts none with a result owed.
func (b *Box) Poll(ctx context.Context) error {
	if err := b.settle(ctx); err != nil {
		return err
	}
	held, err := b.Tracker.Waiting(ctx)
	if err != nil {
		return err
	}
	for _, repair := range held {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := b.handle(ctx, repair); err != nil {
			return err
		}
	}
	return nil
}

func (b *Box) handle(ctx context.Context, r Repair) error {
	log := b.Log.With("repair", r.ID)
	if r.Running {
		log.Warn("a repair was cut off")
		return b.finish(ctx, Result{ID: r.ID, Detail: cutOff})
	}
	if why := b.refusal(r); why != "" {
		log.Warn("refused a repair", "why", why)
		return b.finish(ctx, Result{ID: r.ID, Detail: "refused: " + why})
	}
	log = log.With("action", r.Action, "host", r.Host)
	if err := b.Tracker.Start(ctx, r.ID); errors.Is(err, ErrTaken) {
		log.Warn("left a repair alone, since it isn't waiting any more")
		return nil
	} else if err != nil {
		return err
	}
	log.Info("repair started")
	result := Result{ID: r.ID, Succeeded: true, Detail: "the play finished"}
	// A repair that has started is let finish when the box is told to stop.
	if err := b.Play(context.WithoutCancel(ctx), r); err != nil {
		result.Succeeded, result.Detail = false, err.Error()
	}
	log.Info("repair ended", "succeeded", result.Succeeded, "detail", result.Detail)
	return b.finish(ctx, result)
}

// refusal says why the box won't play a repair, or "".
func (b *Box) refusal(r Repair) string {
	switch {
	case !name.MatchString(r.Action) || !name.MatchString(r.Host):
		return "it must name an action and a host, in lowercase letters, digits and hyphens"
	case b.Now().Sub(r.Requested) > maxAge:
		return fmt.Sprintf("it was asked for over %d minutes ago", int(maxAge.Minutes()))
	}
	return ""
}

func (b *Box) finish(ctx context.Context, r Result) error {
	b.owed = &r
	return b.settle(ctx)
}

// settle sends the result that's owed, even when the box is stopping.
func (b *Box) settle(ctx context.Context) error {
	if b.owed == nil {
		return nil
	}
	if err := b.Tracker.Finish(context.WithoutCancel(ctx), *b.owed); err != nil {
		return err
	}
	b.owed = nil
	return nil
}
