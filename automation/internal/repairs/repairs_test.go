package repairs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Cypherworks/lab/automation/internal/dispatch"
)

const (
	tracker = 7
	person  = 2
)

var now = time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)

// lab stands in for Forgejo, the play and the tracker, which can't run here.
type lab struct {
	runs     []dispatch.Run
	forgeErr error
	repairs  []Repair
	playErr  error
	onPlay   func()
	reported []Result
	report   func(Result) error
	log      bytes.Buffer
	state    string
}

func (l *lab) Since(_ context.Context, last int64) ([]dispatch.Run, error) {
	var newer []dispatch.Run
	for _, r := range l.runs {
		if r.ID > last {
			newer = append(newer, r)
		}
	}
	return newer, l.forgeErr
}

func (l *lab) Newest(context.Context) (int64, error) {
	if len(l.runs) == 0 {
		return 0, l.forgeErr
	}
	return l.runs[len(l.runs)-1].ID, l.forgeErr
}

func (l *lab) play(ctx context.Context, r Repair) error {
	l.repairs = append(l.repairs, r)
	if l.onPlay != nil {
		l.onPlay()
	}
	if ctx.Err() != nil {
		return errors.New("the play was cut off")
	}
	return l.playErr
}

func (l *lab) Report(_ context.Context, r Result) error {
	if l.report != nil {
		if err := l.report(r); err != nil {
			return err
		}
	}
	l.reported = append(l.reported, r)
	return nil
}

func newLab(t *testing.T) *lab {
	t.Helper()
	return &lab{state: filepath.Join(t.TempDir(), "state.json")}
}

func (l *lab) open(t *testing.T) (*Box, error) {
	t.Helper()
	return Open(context.Background(), Config{Forge: l, Requester: tracker, Workflow: "remediate.yml",
		StateFile: l.state, Play: l.play, Tracker: l, Now: func() time.Time { return now },
		Log: slog.New(slog.NewTextHandler(&l.log, nil))})
}

// started is a box that has already seen every run up to 10.
func started(t *testing.T) (*lab, *Box) {
	t.Helper()
	l := newLab(t)
	l.runs = []dispatch.Run{asked(10)}
	return l, l.reopen(t)
}

func (l *lab) reopen(t *testing.T) *Box {
	t.Helper()
	b, err := l.open(t)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func asked(id int64) dispatch.Run {
	return dispatch.Run{ID: id, Workflow: "remediate.yml", Event: "workflow_dispatch", UserID: tracker,
		Created: now.Add(-time.Minute), Inputs: map[string]string{"action": "start-apt-maintenance", "host": "speedtest"}}
}

func poll(t *testing.T, b *Box) {
	t.Helper()
	if err := b.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestARunSomeoneElseStartedNeverRuns(t *testing.T) {
	cases := map[string]func(*dispatch.Run){
		"started by a person":   func(r *dispatch.Run) { r.UserID = person },
		"started by nobody":     func(r *dispatch.Run) { r.UserID = 0 },
		"started by a push":     func(r *dispatch.Run) { r.Event = "push" },
		"no event":              func(r *dispatch.Run) { r.Event = "" },
		"of another workflow":   func(r *dispatch.Run) { r.Workflow = "deploy.yml" },
		"of a lookalike's name": func(r *dispatch.Run) { r.Workflow = "remediate.yml.yml" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			l, b := started(t)
			r := asked(11)
			change(&r)
			l.runs = append(l.runs, r)
			poll(t, b)
			if len(l.repairs) != 0 || len(l.reported) != 0 {
				t.Errorf("repairs = %v, reported = %v", l.repairs, l.reported)
			}
			if !strings.Contains(l.log.String(), "ignored") {
				t.Errorf("log doesn't say it was ignored: %s", l.log.String())
			}
		})
	}
}

func TestARequestTheBoxCannotTrustIsRefusedAndReported(t *testing.T) {
	cases := map[string]func(*dispatch.Run){
		"no inputs":        func(r *dispatch.Run) { r.Inputs = nil },
		"no host":          func(r *dispatch.Run) { delete(r.Inputs, "host") },
		"empty action":     func(r *dispatch.Run) { r.Inputs["action"] = "" },
		"an extra input":   func(r *dispatch.Run) { r.Inputs["limit"] = "all" },
		"a jinja host":     func(r *dispatch.Run) { r.Inputs["host"] = "{{ x }}" },
		"a second line":    func(r *dispatch.Run) { r.Inputs["host"] = "speedtest\n" },
		"a pattern":        func(r *dispatch.Run) { r.Inputs["host"] = "all:!x" },
		"an extra setting": func(r *dispatch.Run) { r.Inputs["action"] = "a b=c" },
		"too long":         func(r *dispatch.Run) { r.Inputs["host"] = strings.Repeat("a", 64) },
		"too old":          func(r *dispatch.Run) { r.Created = now.Add(-31 * time.Minute) },
		"no date":          func(r *dispatch.Run) { r.Created = time.Time{} },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			l, b := started(t)
			r := asked(11)
			change(&r)
			l.runs = append(l.runs, r)
			poll(t, b)
			if len(l.repairs) != 0 {
				t.Fatalf("it ran: %v", l.repairs)
			}
			if len(l.reported) != 1 || l.reported[0].RunID != 11 || l.reported[0].Succeeded ||
				!strings.HasPrefix(l.reported[0].Detail, "refused: ") {
				t.Errorf("reported = %+v", l.reported)
			}
		})
	}
}

func TestTheTrackersRequestRunsOnceAndIsReported(t *testing.T) {
	l, b := started(t)
	l.runs = append(l.runs, asked(11))
	poll(t, b)
	poll(t, b)
	poll(t, l.reopen(t))
	if want := []Repair{{Action: "start-apt-maintenance", Host: "speedtest"}}; !reflect.DeepEqual(l.repairs, want) {
		t.Errorf("repairs = %v, want %v", l.repairs, want)
	}
	if want := []Result{{RunID: 11, Succeeded: true, Detail: "the play finished"}}; !reflect.DeepEqual(l.reported, want) {
		t.Errorf("reported = %+v, want %+v", l.reported, want)
	}
}

func TestAFailedPlayIsReportedAndTheNextOneStillRuns(t *testing.T) {
	l, b := started(t)
	l.runs = append(l.runs, asked(11), asked(12))
	l.playErr = errors.New("the play failed: exit status 2")
	poll(t, b)
	if len(l.repairs) != 2 || len(l.reported) != 2 {
		t.Fatalf("repairs = %v, reported = %+v", l.repairs, l.reported)
	}
	if got := l.reported[0]; got.Succeeded || got.Detail != "the play failed: exit status 2" {
		t.Errorf("reported = %+v", got)
	}
}

func TestANewBoxIgnoresEveryRunThatCameBeforeIt(t *testing.T) {
	l := newLab(t)
	l.runs = []dispatch.Run{asked(1), asked(2)}
	b := l.reopen(t)
	poll(t, b)
	if len(l.repairs) != 0 {
		t.Errorf("an old request ran: %v", l.repairs)
	}
}

func TestABoxThatCannotReadForgejoFirstDoesNotStart(t *testing.T) {
	l := newLab(t)
	l.forgeErr = errors.New("no answer")
	if _, err := l.open(t); err == nil {
		t.Fatal("it started without knowing which runs are old")
	}
	if _, err := os.Stat(l.state); !os.IsNotExist(err) {
		t.Errorf("it left a state file: %v", err)
	}
}

func TestABoxWithNoRequesterDoesNotStart(t *testing.T) {
	l := newLab(t)
	_, err := Open(context.Background(), Config{Forge: l, Workflow: "remediate.yml", StateFile: l.state,
		Play: l.play, Tracker: l, Now: time.Now, Log: slog.New(slog.NewTextHandler(&l.log, nil))})
	if err == nil {
		t.Error("it started without an account to trust")
	}
}

func TestResultsStillGoOutWhenForgejoIsDown(t *testing.T) {
	l, b := started(t)
	l.runs = append(l.runs, asked(11))
	l.report = func(Result) error { return errors.New("no answer") }
	_ = b.Poll(context.Background())
	l.report, l.forgeErr = nil, errors.New("no answer")
	if err := b.Poll(context.Background()); err == nil {
		t.Error("Forgejo being down is not an error")
	}
	if len(l.reported) != 1 {
		t.Errorf("reported = %+v", l.reported)
	}
}

func TestADamagedRecordStopsTheBox(t *testing.T) {
	for _, damaged := range []string{"", "{", `{"last_run":-1}`, `{}`, `{"last_run":3,"extra":1}`, `{"last_run":3} {}`} {
		l := newLab(t)
		if err := os.WriteFile(l.state, []byte(damaged), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := l.open(t); err == nil {
			t.Errorf("it started with the record %q", damaged)
		}
	}
}

func TestNothingRunsUnlessTheRunIsRecordedFirst(t *testing.T) {
	l, b := started(t)
	l.runs = append(l.runs, asked(11))
	if err := os.RemoveAll(filepath.Dir(l.state)); err != nil {
		t.Fatal(err)
	}
	if err := b.Poll(context.Background()); err == nil {
		t.Error("no error, though the record can't be written")
	}
	if len(l.repairs) != 0 {
		t.Errorf("it ran without a record: %v", l.repairs)
	}
}

func TestARepairCutOffByACrashIsReportedAsFailedAndNotRepeated(t *testing.T) {
	l, b := started(t)
	l.runs = append(l.runs, asked(11))
	l.onPlay = func() { panic("the box lost power") }
	func() {
		defer func() { _ = recover() }()
		_ = b.Poll(context.Background())
	}()
	l.onPlay = nil
	poll(t, l.reopen(t))
	if len(l.repairs) != 1 {
		t.Errorf("the repair ran %d times", len(l.repairs))
	}
	if len(l.reported) != 1 || l.reported[0].Succeeded || !strings.Contains(l.reported[0].Detail, "stopped") {
		t.Errorf("reported = %+v", l.reported)
	}
}

func TestAResultWaitsForTheTrackerAcrossARestart(t *testing.T) {
	l, b := started(t)
	l.runs = append(l.runs, asked(11))
	l.report = func(Result) error { return errors.New("no answer") }
	if err := b.Poll(context.Background()); err == nil {
		t.Error("an unreported result is not an error")
	}
	l.report = nil
	poll(t, l.reopen(t))
	if len(l.reported) != 1 || !l.reported[0].Succeeded || len(l.repairs) != 1 {
		t.Errorf("reported = %+v after %d repairs", l.reported, len(l.repairs))
	}
}

func TestAResultTheTrackerDoesNotKnowIsDropped(t *testing.T) {
	l, b := started(t)
	l.runs = append(l.runs, asked(11), asked(12))
	l.report = func(r Result) error {
		if r.RunID == 11 {
			return ErrUnknownRun
		}
		return nil
	}
	poll(t, b)
	poll(t, b)
	if len(l.reported) != 1 || l.reported[0].RunID != 12 {
		t.Errorf("reported = %+v", l.reported)
	}
	if !strings.Contains(l.log.String(), "doesn't know") {
		t.Errorf("log = %s", l.log.String())
	}
}

func TestATrackerThatIsDownDoesNotHoldUpRepairs(t *testing.T) {
	l, b := started(t)
	l.report = func(Result) error { return errors.New("no answer") }
	l.runs = append(l.runs, asked(11))
	_ = b.Poll(context.Background())
	l.runs = append(l.runs, asked(12))
	_ = b.Poll(context.Background())
	if len(l.repairs) != 2 {
		t.Errorf("%d repairs ran, want 2", len(l.repairs))
	}
}

func TestStoppingTheBoxStartsNoMoreRepairs(t *testing.T) {
	l, b := started(t)
	l.runs = append(l.runs, asked(11), asked(12))
	ctx, stop := context.WithCancel(context.Background())
	l.onPlay = stop
	_ = b.Poll(ctx)
	if len(l.repairs) != 1 {
		t.Fatalf("%d repairs ran, want 1", len(l.repairs))
	}
	l.onPlay = nil
	poll(t, l.reopen(t))
	if len(l.repairs) != 2 || len(l.reported) != 2 || !l.reported[0].Succeeded {
		t.Errorf("after a restart: %d repairs, reported %+v", len(l.repairs), l.reported)
	}
}

func TestTheRecordIsForItsOwnerAlone(t *testing.T) {
	l, _ := started(t)
	info, err := os.Stat(l.state)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %o, want 600", got)
	}
}
