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
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const trackerToken = "tracker-token-example"

// site is a tracker on this machine, and the box's files.
type site struct {
	t     *testing.T
	mu    sync.Mutex
	fixes []map[string]any
	down  bool
	told  []string
	srv   *httptest.Server
	dir   string
}

func newSite(t *testing.T, script string) *site {
	t.Helper()
	s := &site{t: t, dir: t.TempDir(), fixes: []map[string]any{}}
	s.srv = httptest.NewServer(s)
	t.Cleanup(s.srv.Close)
	t.Setenv("TMPDIR", t.TempDir())
	for _, dir := range []string{"incus", "code"} {
		if err := os.Mkdir(filepath.Join(s.dir, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s.write("ansible-playbook", "#!/bin/sh\n"+script+"\n", 0o700)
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
	case r.Header.Get("Authorization") != "Bearer "+trackerToken:
		w.WriteHeader(http.StatusUnauthorized)
	case r.Method == http.MethodGet && r.URL.Path == "/api/box/fixes":
		_ = json.NewEncoder(w).Encode(s.fixes)
	case r.Method == http.MethodPost:
		body, _ := io.ReadAll(r.Body)
		s.told = append(s.told, r.URL.Path+" "+string(body))
		if strings.HasSuffix(r.URL.Path, "/result") {
			s.fixes = []map[string]any{}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *site) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

func (s *site) ask(id int) {
	s.set(func() {
		s.fixes = []map[string]any{{"id": id, "action": "start-apt-maintenance", "host": "speedtest",
			"requested_at": time.Now().UTC().Format(time.RFC3339), "status": "requested"}}
	})
}

func (s *site) args(change map[string]string) []string {
	flags := map[string]string{
		"tracker-url": s.srv.URL, "tracker-token-file": filepath.Join(s.dir, "tracker-token"),
		"ansible": filepath.Join(s.dir, "ansible-playbook"),
		"dir":     filepath.Join(s.dir, "code"), "playbook": "playbooks/repair.yml",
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

func TestARequestBecomesARepairAndAResult(t *testing.T) {
	s := newSite(t, `echo "$AWS_PROFILE $@"`)
	t.Setenv("AWS_PROFILE", "ansible-apply")
	s.ask(4)
	stop := s.start(map[string]string{"pass-env": "AWS_PROFILE"})
	s.eventually("a result", func() bool { return len(s.told) > 1 })
	code, log := stop()
	want := []string{"/api/box/fixes/4/start {}",
		`/api/box/fixes/4/result {"succeeded":true,"detail":"the play finished"}`}
	if !slices.Equal(s.told, want) {
		t.Errorf("told the tracker %q, want %q", s.told, want)
	}
	if want := "ansible-apply playbooks/repair.yml -e remediation_action=start-apt-maintenance -e remediation_host=speedtest"; !strings.Contains(log, want) {
		t.Errorf("log lacks the play's output: %s", log)
	}
	if code != 0 || strings.Contains(log, trackerToken) {
		t.Errorf("exit code %d, log: %s", code, log)
	}
}

func TestTheBoxWaitsForATrackerThatIsDown(t *testing.T) {
	s := newSite(t, "true")
	s.down = true
	s.ask(4)
	stop := s.start(nil)
	time.Sleep(100 * time.Millisecond)
	s.set(func() { s.down = false })
	s.eventually("a result", func() bool { return len(s.told) == 2 })
	if code, log := stop(); code != 0 || !strings.Contains(log, "HTTP 502") {
		t.Errorf("exit code %d, log: %s", code, log)
	}
}

func TestSettingsThatAreMissingOrUnsafeAreRefused(t *testing.T) {
	cases := map[string]struct {
		change map[string]string
		want   string
	}{
		"no tracker":            {map[string]string{"tracker-url": ""}, "-tracker-url"},
		"plain tracker":         {map[string]string{"tracker-url": "http://tracker.example.test"}, "-tracker-url"},
		"lookalike of loopback": {map[string]string{"tracker-url": "http://localhost.example.test"}, "-tracker-url"},
		"a login in the URL":    {map[string]string{"tracker-url": "https://a:b@tracker.example.test"}, "-tracker-url"},
		"no token file":         {map[string]string{"tracker-token-file": "/nonexistent"}, "-tracker-token-file"},
		"no such variable":      {map[string]string{"pass-env": "REPAIR_TEST_UNSET"}, "REPAIR_TEST_UNSET"},
		"no time between polls": {map[string]string{"poll": "0s"}, "-poll"},
		"no time for a play":    {map[string]string{"timeout": "0s"}, "-timeout"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, "true")
			s.ask(4)
			var log bytes.Buffer
			if code := run(context.Background(), s.args(c.change), &log); code != 2 || !strings.Contains(log.String(), c.want) {
				t.Errorf("exit code %d, log: %s", code, log.String())
			}
			if len(s.told) != 0 {
				t.Errorf("it told the tracker %q", s.told)
			}
		})
	}
}

func TestAnEmptyTokenIsRefused(t *testing.T) {
	s := newSite(t, "true")
	s.write("tracker-token", "\n", 0o600)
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
