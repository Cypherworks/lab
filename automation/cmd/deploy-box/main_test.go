package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	forgeToken   = "forgejo-token-example"
	trackerToken = "tracker-token-example"
)

// site is a Forgejo and a tracker on this machine, and the box's files.
type site struct {
	t        *testing.T
	mu       sync.Mutex
	runs     []map[string]any
	down     bool
	reported []string
	srv      *httptest.Server
	dir      string
}

func newSite(t *testing.T, script string) *site {
	t.Helper()
	s := &site{t: t, dir: t.TempDir(), runs: []map[string]any{}}
	s.srv = httptest.NewServer(s)
	t.Cleanup(s.srv.Close)
	t.Setenv("TMPDIR", t.TempDir())
	for _, dir := range []string{"incus", "code"} {
		if err := os.Mkdir(filepath.Join(s.dir, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s.write("ansible-playbook", "#!/bin/sh\n"+script+"\n", 0o700)
	s.write("forgejo-token", forgeToken+"\n", 0o600)
	s.write("tracker-token", trackerToken+"\n", 0o600)
	return s
}

func (s *site) write(name, text string, mode os.FileMode) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(text), mode); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.down:
		w.WriteHeader(http.StatusBadGateway)
	case r.URL.Path == "/api/v1/repos/acme/deploy/actions/runs" && r.Header.Get("Authorization") == "token "+forgeToken:
		_ = json.NewEncoder(w).Encode(map[string]any{"workflow_runs": s.runs})
	case strings.HasPrefix(r.URL.Path, "/api/repairs/") && r.Header.Get("Authorization") == "Bearer "+trackerToken:
		body, _ := io.ReadAll(r.Body)
		s.reported = append(s.reported, r.URL.Path+" "+string(body))
	default:
		w.WriteHeader(http.StatusUnauthorized)
	}
}

func (s *site) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

func (s *site) ask(id int) {
	s.set(func() {
		s.runs = append([]map[string]any{{"id": id, "workflow_id": "remediate.yml", "trigger_event": "workflow_dispatch",
			"trigger_user": map[string]any{"id": 7}, "created": time.Now().UTC().Format(time.RFC3339),
			"event_payload": `{"inputs":{"action":"start-apt-maintenance","host":"speedtest"}}`}}, s.runs...)
	})
}

func (s *site) args(change map[string]string) []string {
	flags := map[string]string{
		"forgejo-url": s.srv.URL, "repo": "acme/deploy", "requester": "7",
		"forgejo-token-file": filepath.Join(s.dir, "forgejo-token"),
		"tracker-url":        s.srv.URL, "tracker-token-file": filepath.Join(s.dir, "tracker-token"),
		"record": filepath.Join(s.dir, "record.json"), "ansible": filepath.Join(s.dir, "ansible-playbook"),
		"dir": filepath.Join(s.dir, "code"), "playbook": "playbooks/repair.yml",
		"incus-conf": filepath.Join(s.dir, "incus"), "poll": "20ms",
	}
	for name, value := range change {
		flags[name] = value
	}
	var args []string
	for name, value := range flags {
		args = append(args, "-"+name+"="+value)
	}
	return args
}

// start runs the box until stop, which returns its exit code and its log.
func (s *site) start(change map[string]string) (stop func() (int, string)) {
	ctx, cancel := context.WithCancel(context.Background())
	var log bytes.Buffer
	code := make(chan int, 1)
	go func() { code <- run(ctx, s.args(change), &log) }()
	return func() (int, string) {
		cancel()
		return <-code, log.String()
	}
}

func (s *site) eventually(what string, ok func() bool) {
	s.t.Helper()
	for range 250 {
		s.mu.Lock()
		done := ok()
		s.mu.Unlock()
		if done {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.t.Errorf("never happened: %s", what)
}

func (s *site) recorded() bool {
	_, err := os.Stat(filepath.Join(s.dir, "record.json"))
	return err == nil
}

func TestARequestBecomesARepairAndAResult(t *testing.T) {
	s := newSite(t, `echo "$AWS_PROFILE $@"`)
	t.Setenv("AWS_PROFILE", "ansible-apply")
	s.ask(3)
	stop := s.start(map[string]string{"pass-env": "AWS_PROFILE"})
	s.eventually("a record", s.recorded)
	s.ask(4)
	s.eventually("a result", func() bool { return len(s.reported) > 0 })
	code, log := stop()
	if want := `/api/repairs/4/result {"succeeded":true,"detail":"the play finished"}`; len(s.reported) != 1 || s.reported[0] != want {
		t.Errorf("reported %q, want only %q", s.reported, want)
	}
	if want := "ansible-apply playbooks/repair.yml -e remediation_action=start-apt-maintenance -e remediation_host=speedtest"; !strings.Contains(log, want) {
		t.Errorf("log lacks the play's output: %s", log)
	}
	if code != 0 || strings.Contains(log, forgeToken) || strings.Contains(log, trackerToken) {
		t.Errorf("exit code %d, log: %s", code, log)
	}
}

func TestTheBoxCarriesOnOnceForgejoIsBack(t *testing.T) {
	s := newSite(t, "true")
	stop := s.start(nil)
	s.eventually("a record", s.recorded)
	s.set(func() { s.down = true })
	s.ask(4)
	time.Sleep(100 * time.Millisecond)
	s.set(func() { s.down = false })
	s.eventually("a result", func() bool { return len(s.reported) == 1 })
	if code, log := stop(); code != 0 || !strings.Contains(log, "HTTP 502") {
		t.Errorf("exit code %d, log: %s", code, log)
	}
}

func TestTheBoxDoesNotStartWithoutForgejo(t *testing.T) {
	s := newSite(t, "true")
	s.down = true
	var log bytes.Buffer
	if code := run(context.Background(), s.args(nil), &log); code != 1 {
		t.Errorf("exit code %d, log: %s", code, log.String())
	}
}

func TestSettingsThatAreMissingOrUnsafeAreRefused(t *testing.T) {
	cases := map[string]struct {
		change map[string]string
		want   string
	}{
		"no requester":          {map[string]string{"requester": "0"}, "-requester"},
		"no repo":               {map[string]string{"repo": ""}, "-repo"},
		"no record":             {map[string]string{"record": ""}, "-record"},
		"plain Forgejo":         {map[string]string{"forgejo-url": "http://git.example.test"}, "-forgejo-url"},
		"plain tracker":         {map[string]string{"tracker-url": "http://tracker.example.test"}, "-tracker-url"},
		"lookalike of loopback": {map[string]string{"forgejo-url": "http://localhost.example.test"}, "-forgejo-url"},
		"a login in the URL":    {map[string]string{"forgejo-url": "https://a:b@git.example.test"}, "-forgejo-url"},
		"no token file":         {map[string]string{"tracker-token-file": "/nonexistent"}, "-tracker-token-file"},
		"no such variable":      {map[string]string{"pass-env": "REPAIR_TEST_UNSET"}, "REPAIR_TEST_UNSET"},
		"no time between polls": {map[string]string{"poll": "0s"}, "-poll"},
		"no time for a play":    {map[string]string{"timeout": "0s"}, "-timeout"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, "true")
			var log bytes.Buffer
			if code := run(context.Background(), s.args(c.change), &log); code != 2 || !strings.Contains(log.String(), c.want) {
				t.Errorf("exit code %d, log: %s", code, log.String())
			}
			if s.recorded() {
				t.Error("it began a record")
			}
		})
	}
}

func TestAnEmptyTokenIsRefused(t *testing.T) {
	s := newSite(t, "true")
	s.write("forgejo-token", "\n", 0o600)
	var log bytes.Buffer
	if code := run(context.Background(), s.args(nil), &log); code != 2 || !strings.Contains(log.String(), "empty") {
		t.Errorf("exit code %d, log: %s", code, log.String())
	}
}

func TestAnUnknownFlagIsRefused(t *testing.T) {
	var log bytes.Buffer
	if code := run(context.Background(), []string{"-nonsense"}, &log); code != 2 {
		t.Errorf("exit code %d", code)
	}
}
