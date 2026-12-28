package tracker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Cypherworks/lab/automation/internal/repairs"
)

const token = "tracker-token-example"

func answer(t *testing.T, status int) (*Client, *string) {
	t.Helper()
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + r.Header.Get("Authorization") + " " + r.Header.Get("Content-Type") + " " + string(body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "secret-looking body")
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, HTTP: srv.Client(), Token: token}, &got
}

func TestTellsTheTrackerHowARunEnded(t *testing.T) {
	c, got := answer(t, http.StatusOK)
	err := c.Report(context.Background(), repairs.Result{RunID: 11, Detail: "the play failed: exit status 2"})
	if err != nil {
		t.Fatal(err)
	}
	want := `POST /api/repairs/11/result Bearer ` + token +
		` application/json {"succeeded":false,"detail":"the play failed: exit status 2"}`
	if *got != want {
		t.Errorf("sent %q, want %q", *got, want)
	}
}

func TestARunTheTrackerDoesNotHaveIsNamedAsSuch(t *testing.T) {
	c, _ := answer(t, http.StatusNotFound)
	if err := c.Report(context.Background(), repairs.Result{RunID: 11}); !errors.Is(err, repairs.ErrUnknownRun) {
		t.Errorf("err = %v", err)
	}
}

func TestEveryOtherAnswerMeansTryAgain(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusUnauthorized, http.StatusMethodNotAllowed, http.StatusBadGateway} {
		c, _ := answer(t, status)
		err := c.Report(context.Background(), repairs.Result{RunID: 11})
		if err == nil || errors.Is(err, repairs.ErrUnknownRun) {
			t.Errorf("HTTP %d: err = %v", status, err)
			continue
		}
		if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "secret-looking") {
			t.Errorf("HTTP %d: error leaks: %v", status, err)
		}
	}
}

func TestATrackerThatIsDownIsAnError(t *testing.T) {
	c, _ := answer(t, http.StatusOK)
	c.BaseURL = "http://127.0.0.1:1"
	if err := c.Report(context.Background(), repairs.Result{RunID: 11}); err == nil {
		t.Error("no error")
	}
}

func TestASignInPageIsNotADelivery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sign-in" {
			http.Redirect(w, r, "/sign-in", http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client(), Token: token}
	if err := c.Report(context.Background(), repairs.Result{RunID: 11}); err == nil {
		t.Error("a redirect to a sign-in page counted as delivered")
	}
}
