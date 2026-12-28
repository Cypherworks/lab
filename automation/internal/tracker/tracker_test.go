package tracker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Cypherworks/lab/automation/internal/repairs"
)

const token = "tracker-token-example"

// answer is a tracker that gives one answer and keeps the last request.
func answer(t *testing.T, status int, body string) (*Client, *string) {
	t.Helper()
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body)
		got = strings.TrimSpace(strings.Join([]string{r.Method, r.URL.Path, r.Header.Get("Authorization"),
			r.Header.Get("Content-Type"), string(sent)}, " "))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, HTTP: srv.Client(), Token: token}, &got
}

func TestReadsTheRepairsTheTrackerHolds(t *testing.T) {
	c, got := answer(t, http.StatusOK, `[
		{"id":11,"incident_id":4,"action":"restart-db","host":"pg-1","requested_at":"2027-01-04T09:00:00Z","status":"requested"},
		{"id":12,"incident_id":5,"action":"restart-db","host":"pg-2","requested_at":"2027-01-04T09:01:00Z","status":"running"}]`)
	repairsHeld, err := c.Waiting(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	want := []repairs.Repair{{ID: 11, Action: "restart-db", Host: "pg-1", Requested: at},
		{ID: 12, Action: "restart-db", Host: "pg-2", Requested: at.Add(time.Minute), Running: true}}
	if !reflect.DeepEqual(repairsHeld, want) {
		t.Errorf("repairs = %+v, want %+v", repairsHeld, want)
	}
	if *got != "GET /api/box/fixes Bearer "+token {
		t.Errorf("sent %q", *got)
	}
}

func TestAnAnswerThatIsNotAListOfRepairsIsRefused(t *testing.T) {
	for name, body := range map[string]string{
		"a page":            "<html>",
		"nothing":           "null",
		"an unknown status": `[{"id":11,"action":"a","host":"b","requested_at":"2027-01-04T09:00:00Z","status":"succeeded"}]`,
		"no ID":             `[{"action":"a","host":"b","requested_at":"2027-01-04T09:00:00Z","status":"requested"}]`,
		"too much":          `["` + strings.Repeat("x", maxBody) + `"]`,
	} {
		c, _ := answer(t, http.StatusOK, body)
		if got, err := c.Waiting(context.Background()); err == nil {
			t.Errorf("%s: repairs = %+v, want an error", name, got)
		}
	}
}

func TestStartsARepair(t *testing.T) {
	c, got := answer(t, http.StatusNoContent, "")
	if err := c.Start(context.Background(), 11); err != nil {
		t.Fatal(err)
	}
	if want := "POST /api/box/fixes/11/start Bearer " + token + " application/json {}"; *got != want {
		t.Errorf("sent %q, want %q", *got, want)
	}
	c, _ = answer(t, http.StatusConflict, "")
	if err := c.Start(context.Background(), 11); !errors.Is(err, repairs.ErrTaken) {
		t.Errorf("err = %v, want ErrTaken", err)
	}
}

func TestSaysHowARepairEnded(t *testing.T) {
	c, got := answer(t, http.StatusNoContent, "")
	err := c.Finish(context.Background(), repairs.Result{ID: 11, Detail: "the play failed: exit status 2"})
	if err != nil {
		t.Fatal(err)
	}
	want := `POST /api/box/fixes/11/result Bearer ` + token +
		` application/json {"succeeded":false,"detail":"the play failed: exit status 2"}`
	if *got != want {
		t.Errorf("sent %q, want %q", *got, want)
	}
}

func calls(c *Client) map[string]error {
	_, list := c.Waiting(context.Background())
	return map[string]error{"list": list, "start": c.Start(context.Background(), 11),
		"finish": c.Finish(context.Background(), repairs.Result{ID: 11})}
}

func TestEveryOtherAnswerIsAnErrorThatLeaksNothing(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway} {
		c, _ := answer(t, status, "secret-looking body")
		for call, err := range calls(c) {
			if err == nil || errors.Is(err, repairs.ErrTaken) {
				t.Errorf("%s with HTTP %d: err = %v", call, status, err)
			} else if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "secret-looking") {
				t.Errorf("%s with HTTP %d leaks: %v", call, status, err)
			}
		}
	}
}

func TestASignInPageIsNotAnAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sign-in" {
			http.Redirect(w, r, "/sign-in", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "[]")
	}))
	t.Cleanup(srv.Close)
	for call, err := range calls(&Client{BaseURL: srv.URL, HTTP: srv.Client(), Token: token}) {
		if err == nil {
			t.Errorf("%s: a redirect to a sign-in page counted as an answer", call)
		}
	}
}
