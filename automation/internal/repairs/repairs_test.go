package repairs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)

// lab stands in for the tracker and the play, which can't run here.
type lab struct {
	repairs   []Repair
	listErr   error
	startErr  error
	finishErr error
	playErr   error
	onPlay    func()
	started   []int64
	played    []Repair
	finished  []Result
	log       bytes.Buffer
}

func (l *lab) Waiting(context.Context) ([]Repair, error) { return l.repairs, l.listErr }

func (l *lab) Start(_ context.Context, id int64) error {
	if l.startErr != nil {
		return l.startErr
	}
	l.started = append(l.started, id)
	for i := range l.repairs {
		if l.repairs[i].ID == id {
			l.repairs[i].Running = true
		}
	}
	return nil
}

func (l *lab) Finish(_ context.Context, r Result) error {
	if l.finishErr != nil {
		return l.finishErr
	}
	l.finished = append(l.finished, r)
	var left []Repair
	for _, repair := range l.repairs {
		if repair.ID != r.ID {
			left = append(left, repair)
		}
	}
	l.repairs = left
	return nil
}

func (l *lab) play(ctx context.Context, r Repair) error {
	l.played = append(l.played, r)
	if l.onPlay != nil {
		l.onPlay()
	}
	if ctx.Err() != nil {
		return errors.New("the play was cut off")
	}
	return l.playErr
}

// box is a deploy box that has just started.
func (l *lab) box() *Box {
	return &Box{Tracker: l, Play: l.play, Now: func() time.Time { return now },
		Log: slog.New(slog.NewTextHandler(&l.log, nil))}
}

func asked(id int64) Repair {
	return Repair{ID: id, Action: "start-apt-maintenance", Host: "web-1", Requested: now.Add(-time.Minute)}
}

func poll(t *testing.T, b *Box) {
	t.Helper()
	if err := b.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestARepairTheBoxCannotTrustIsRefusedAndReported(t *testing.T) {
	cases := map[string]func(*Repair){
		"no host":          func(r *Repair) { r.Host = "" },
		"no action":        func(r *Repair) { r.Action = "" },
		"a jinja host":     func(r *Repair) { r.Host = "{{ x }}" },
		"a second line":    func(r *Repair) { r.Host = "web-1\n" },
		"a pattern":        func(r *Repair) { r.Host = "all:!x" },
		"an extra setting": func(r *Repair) { r.Action = "a b=c" },
		"too long":         func(r *Repair) { r.Host = strings.Repeat("a", 64) },
		"too old":          func(r *Repair) { r.Requested = now.Add(-31 * time.Minute) },
		"no date":          func(r *Repair) { r.Requested = time.Time{} },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r := asked(11)
			change(&r)
			l := &lab{repairs: []Repair{r}}
			poll(t, l.box())
			if len(l.played) != 0 || len(l.started) != 0 {
				t.Fatalf("started %v, played %v", l.started, l.played)
			}
			if len(l.finished) != 1 || l.finished[0].ID != 11 || l.finished[0].Succeeded ||
				!strings.HasPrefix(l.finished[0].Detail, "refused: ") {
				t.Errorf("finished = %+v", l.finished)
			}
		})
	}
}

func TestARepairIsStartedPlayedOnceAndReported(t *testing.T) {
	l := &lab{repairs: []Repair{asked(11)}}
	b := l.box()
	l.onPlay = func() {
		if !reflect.DeepEqual(l.started, []int64{11}) {
			t.Errorf("played with %v started; want the tracker told first", l.started)
		}
	}
	poll(t, b)
	poll(t, b)
	if len(l.played) != 1 || l.played[0].Host != "web-1" || l.played[0].Action != "start-apt-maintenance" {
		t.Errorf("played %+v, want one repair", l.played)
	}
	if want := []Result{{ID: 11, Succeeded: true, Detail: "the play finished"}}; !reflect.DeepEqual(l.finished, want) {
		t.Errorf("finished = %+v, want %+v", l.finished, want)
	}
}

func TestAFailedPlayIsReportedAndTheNextOneStillRuns(t *testing.T) {
	l := &lab{repairs: []Repair{asked(11), asked(12)}, playErr: errors.New("the play failed: exit status 2")}
	poll(t, l.box())
	if len(l.played) != 2 || len(l.finished) != 2 {
		t.Fatalf("played %+v, finished %+v", l.played, l.finished)
	}
	if got := l.finished[0]; got.Succeeded || got.Detail != "the play failed: exit status 2" {
		t.Errorf("finished = %+v", got)
	}
}

func TestNothingPlaysUnlessTheTrackerRecordsTheStart(t *testing.T) {
	l := &lab{repairs: []Repair{asked(11)}, startErr: errors.New("no answer")}
	if err := l.box().Poll(context.Background()); err == nil {
		t.Error("no error, though the start wasn't recorded")
	}
	if len(l.played) != 0 {
		t.Errorf("played %+v", l.played)
	}
}

func TestARepairSomethingElseTookIsLeftAlone(t *testing.T) {
	l := &lab{repairs: []Repair{asked(11)}, startErr: ErrTaken}
	poll(t, l.box())
	if len(l.played) != 0 || len(l.finished) != 0 {
		t.Errorf("played %+v, finished %+v", l.played, l.finished)
	}
}

func TestARepairCutOffByACrashIsReportedAsFailedAndNotRepeated(t *testing.T) {
	l := &lab{repairs: []Repair{asked(11)}}
	l.onPlay = func() { panic("the box lost power") }
	func() {
		defer func() { _ = recover() }()
		_ = l.box().Poll(context.Background())
	}()
	l.onPlay = nil
	poll(t, l.box())
	if len(l.played) != 1 {
		t.Errorf("it played %d times", len(l.played))
	}
	if len(l.finished) != 1 || l.finished[0].Succeeded || !strings.Contains(l.finished[0].Detail, "stopped") {
		t.Errorf("finished = %+v", l.finished)
	}
}

func TestAResultIsKeptUntilTheTrackerHasIt(t *testing.T) {
	l := &lab{repairs: []Repair{asked(11), asked(12)}, finishErr: errors.New("no answer")}
	b := l.box()
	for range 2 {
		if err := b.Poll(context.Background()); err == nil {
			t.Error("an unreported result is not an error")
		}
	}
	if len(l.played) != 1 {
		t.Errorf("%d repairs played with a result owed, want 1", len(l.played))
	}
	l.finishErr = nil
	poll(t, b)
	want := []Result{{ID: 11, Succeeded: true, Detail: "the play finished"}, {ID: 12, Succeeded: true, Detail: "the play finished"}}
	if !reflect.DeepEqual(l.finished, want) || len(l.played) != 2 {
		t.Errorf("finished = %+v after %d plays, want %+v", l.finished, len(l.played), want)
	}
}

func TestATrackerThatIsDownIsAnError(t *testing.T) {
	l := &lab{listErr: errors.New("no answer")}
	if err := l.box().Poll(context.Background()); err == nil {
		t.Error("no error")
	}
}

func TestStoppingTheBoxFinishesTheRepairAndStartsNoMore(t *testing.T) {
	l := &lab{repairs: []Repair{asked(11), asked(12)}}
	ctx, stop := context.WithCancel(context.Background())
	l.onPlay = stop
	_ = l.box().Poll(ctx)
	if len(l.played) != 1 || len(l.finished) != 1 || !l.finished[0].Succeeded {
		t.Errorf("played %+v, finished %+v; want the first alone, and reported", l.played, l.finished)
	}
}
