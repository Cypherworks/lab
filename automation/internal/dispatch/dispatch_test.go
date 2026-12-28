package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

const token = "forgejo-token-example"

// server answers the runs API with runs, newest first, as Forgejo does.
type server struct {
	runs   []map[string]any
	status int
	body   string
	pages  int
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.Method != http.MethodGet || r.URL.Path != "/api/v1/repos/acme/deploy/actions/runs" ||
		r.Header.Get("Authorization") != "token "+token ||
		q.Get("event") != "workflow_dispatch" || q.Get("workflow_id") != "remediate.yml" {
		http.Error(w, "unexpected request", http.StatusBadRequest)
		return
	}
	s.pages++
	if s.status != 0 {
		w.WriteHeader(s.status)
	}
	if s.body != "" {
		fmt.Fprint(w, s.body)
		return
	}
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	from := min((page-1)*limit, len(s.runs))
	to := min(from+limit, len(s.runs))
	// Forgejo sends an empty list, never null.
	shown := append([]map[string]any{}, s.runs[from:to]...)
	_ = json.NewEncoder(w).Encode(map[string]any{"workflow_runs": shown, "total_count": len(s.runs)})
}

func start(t *testing.T, s *server) *Client {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, HTTP: srv.Client(), Token: token, Repo: "acme/deploy", Workflow: "remediate.yml"}
}

func numbered(newest, count int) []map[string]any {
	var runs []map[string]any
	for id := newest; id > newest-count; id-- {
		runs = append(runs, map[string]any{"id": id, "event_payload": `{"inputs":{}}`})
	}
	return runs
}

func ids(runs []Run) []int64 {
	var got []int64
	for _, r := range runs {
		got = append(got, r.ID)
	}
	return got
}

func TestReadsWhatARealForgejoRecords(t *testing.T) {
	raw, err := os.ReadFile("testdata/runs.json")
	if err != nil {
		t.Fatal(err)
	}
	runs, err := start(t, &server{body: string(raw)}).Since(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{3}; !reflect.DeepEqual(ids(runs[:1]), want) {
		t.Fatalf("runs = %v, want %v first", ids(runs), want)
	}
	push, sent := runs[0], runs[1]
	if push.Event != "push" || push.Workflow != "steal.yml" || push.Inputs != nil {
		t.Errorf("push run = %+v", push)
	}
	if sent.Event != "workflow_dispatch" || sent.Workflow != "remediate.yml" || sent.UserID != 2 {
		t.Errorf("dispatched run = %+v", sent)
	}
	if want := map[string]string{"action": "a", "host": "b"}; !reflect.DeepEqual(sent.Inputs, want) {
		t.Errorf("inputs = %v, want %v", sent.Inputs, want)
	}
	if sent.Created.IsZero() || time.Since(sent.Created) < 0 {
		t.Errorf("created = %v", sent.Created)
	}
}

func TestListsOnlyNewerRunsOldestFirst(t *testing.T) {
	runs, err := start(t, &server{runs: numbered(9, 9)}).Since(context.Background(), 6)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{7, 8, 9}; !reflect.DeepEqual(ids(runs), want) {
		t.Errorf("runs = %v, want %v", ids(runs), want)
	}
}

func TestReadsEveryPageBackToTheLastRunSeen(t *testing.T) {
	s := &server{runs: numbered(100, 100)}
	runs, err := start(t, s).Since(context.Background(), 100-int64(pageSize)-5)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != pageSize+5 || s.pages != 2 {
		t.Errorf("read %d runs in %d pages, want %d in 2", len(runs), s.pages, pageSize+5)
	}
}

func TestNoRunsIsNotAnError(t *testing.T) {
	c := start(t, &server{})
	runs, err := c.Since(context.Background(), 0)
	if err != nil || len(runs) != 0 {
		t.Errorf("runs = %v, err = %v", runs, err)
	}
	if id, err := c.Newest(context.Background()); err != nil || id != 0 {
		t.Errorf("newest = %d, err = %v", id, err)
	}
}

func TestNewestIsTheHighestRunID(t *testing.T) {
	id, err := start(t, &server{runs: numbered(41, 41)}).Newest(context.Background())
	if err != nil || id != 41 {
		t.Errorf("newest = %d, err = %v, want 41", id, err)
	}
}

func TestTooManyNewRunsIsRefused(t *testing.T) {
	count := pageSize*maxPages + 1
	_, err := start(t, &server{runs: numbered(count, count)}).Since(context.Background(), 0)
	if err == nil || !strings.Contains(err.Error(), "too many") {
		t.Errorf("err = %v, want too many runs", err)
	}
}

func TestInputsThatAreNotTextLeaveTheRunWithoutInputs(t *testing.T) {
	for _, payload := range []string{`{"inputs":{"action":{"a":1}}}`, `{"inputs":`, ``} {
		s := &server{runs: []map[string]any{{"id": 5, "event_payload": payload}}}
		runs, err := start(t, s).Since(context.Background(), 0)
		if err != nil || len(runs) != 1 || runs[0].Inputs != nil {
			t.Errorf("payload %q: runs = %+v, err = %v", payload, runs, err)
		}
	}
}

func TestErrorsNeverCarryTheTokenOrTheBody(t *testing.T) {
	cases := map[string]*server{
		"refused":  {status: http.StatusForbidden, body: "secret-looking body"},
		"not JSON": {body: "secret-looking body"},
		"too big":  {body: `{"workflow_runs":[],"pad":"` + strings.Repeat("x", maxBody) + `"}`},
	}
	for name, s := range cases {
		_, err := start(t, s).Since(context.Background(), 0)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "secret-looking") {
			t.Errorf("%s: error leaks: %v", name, err)
		}
	}
}
