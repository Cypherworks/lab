package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cypherworks/lab/automation/internal/supervisor"
)

// fakeForgejo serves the runner list startup reads, the org's or the
// instance's, and records deletes.
type fakeForgejo struct {
	mu      sync.Mutex
	deleted []string
}

func (g *fakeForgejo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Header.Get("Authorization") != "token forgejo-token-example" {
		http.Error(w, "bad credentials", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && (r.URL.Path == "/api/v1/orgs/example/actions/runners" ||
		r.URL.Path == "/api/v1/admin/actions/runners"):
		page := []map[string]any{}
		if r.URL.Query().Get("page") == "1" {
			page = []map[string]any{
				{"id": 7, "name": "docker-runner-1-20261122T140000Z", "status": "offline"},
				{"id": 8, "name": "docker-runner-2-20261122T140000Z", "status": "idle"},
			}
		}
		_ = json.NewEncoder(w).Encode(page)
	case r.Method == http.MethodDelete:
		g.deleted = append(g.deleted, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

// fakeIncus writes an incus stand-in whose every command exits with code.
func fakeIncus(t *testing.T, code string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "incus")
	script := "#!/bin/sh\ncase \"$1\" in query) echo '{\"status\":\"Stopped\"}';; esac\nexit " + code + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func tokenFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func args(srv *httptest.Server, incus, token string, extra ...string) []string {
	return append([]string{
		"-vm", "docker-runner-1", "-org", "example", "-remote", "lab",
		"-project", "docker-runners", "-incus", incus, "-token-file", token,
		"-forgejo-url", srv.URL,
	}, extra...)
}

func TestMissingRequiredFlagsAreAUsageError(t *testing.T) {
	var stderr bytes.Buffer
	if code := run(context.Background(), []string{"-org", "example", "-forgejo-url", "https://git.example"}, &stderr); code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "-vm") {
		t.Fatalf("stderr = %q, want the missing flag named", stderr.String())
	}
}

func TestUnknownFlagsAreAUsageError(t *testing.T) {
	var stderr bytes.Buffer
	if code := run(context.Background(), []string{"-nope"}, &stderr); code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
}

func TestAnUnreadableOrEmptyTokenFileIsAUsageError(t *testing.T) {
	srv := httptest.NewServer(&fakeForgejo{})
	defer srv.Close()
	for name, path := range map[string]string{
		"missing": filepath.Join(t.TempDir(), "absent"),
		"empty":   tokenFile(t, " \n"),
	} {
		var stderr bytes.Buffer
		code := run(context.Background(), args(srv, fakeIncus(t, "0"), path), &stderr)
		if code != 2 {
			t.Fatalf("%s token: exit = %d, want 2", name, code)
		}
		if !strings.Contains(stderr.String(), "token") {
			t.Fatalf("%s token: stderr = %q", name, stderr.String())
		}
	}
}

// instantTiming drops the loop's waits for the test's duration.
func instantTiming(t *testing.T) {
	t.Helper()
	instant := supervisor.DefaultTiming()
	instant.ResetBackoff = []time.Duration{0, 0, 0}
	instant.MintBackoffStart = 0
	timing = func() supervisor.Timing { return instant }
	t.Cleanup(func() { timing = supervisor.DefaultTiming })
}

func TestAVMWhoseResetKeepsFailingExitsWithTheFailedCode(t *testing.T) {
	g := &fakeForgejo{}
	srv := httptest.NewServer(g)
	defer srv.Close()
	instantTiming(t)
	var stderr bytes.Buffer
	a := args(srv, fakeIncus(t, "1"), tokenFile(t, "forgejo-token-example\n"))
	if code := run(context.Background(), a, &stderr); code != exitFailed {
		t.Fatalf("exit = %d, want %d; stderr:\n%s", code, exitFailed, stderr.String())
	}
	if !strings.Contains(stderr.String(), "reset kept failing") {
		t.Fatalf("stderr lacks the failed reset:\n%s", stderr.String())
	}
	if len(g.deleted) != 1 || g.deleted[0] != "/api/v1/orgs/example/actions/runners/7" {
		t.Fatalf("deleted = %v, want only the VM's leftover runner", g.deleted)
	}
}

func TestWithoutAnOrgItSupervisesInstanceRunners(t *testing.T) {
	g := &fakeForgejo{}
	srv := httptest.NewServer(g)
	defer srv.Close()
	instantTiming(t)
	var stderr bytes.Buffer
	a := []string{"-vm", "docker-runner-1", "-remote", "lab", "-project", "docker-runners",
		"-incus", fakeIncus(t, "1"), "-token-file", tokenFile(t, "forgejo-token-example\n"),
		"-forgejo-url", srv.URL}
	if code := run(context.Background(), a, &stderr); code != exitFailed {
		t.Fatalf("exit = %d, want %d; stderr:\n%s", code, exitFailed, stderr.String())
	}
	if len(g.deleted) != 1 || g.deleted[0] != "/api/v1/admin/actions/runners/7" {
		t.Fatalf("deleted = %v, want the VM's leftover instance runner", g.deleted)
	}
}

func TestTheLoopsEndMapsToItsExitCode(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	failed := fmt.Errorf("docker-runner-1: %w: start failed", supervisor.ErrFailed)
	if code := exitCode(failed, log); code != exitFailed {
		t.Fatalf("failed: exit = %d, want %d", code, exitFailed)
	}
	if code := exitCode(supervisor.ErrDrained, log); code != 0 {
		t.Fatalf("drained: exit = %d, want 0", code)
	}
	stuck := fmt.Errorf("docker-runner-1: %w: timed out", supervisor.ErrNotStopped)
	if code := exitCode(stuck, log); code != 1 {
		t.Fatalf("not stopped: exit = %d, want 1", code)
	}
	for _, want := range []string{"VM left stopped", "drained", "VM may still be running"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("logs lack %q:\n%s", want, logs.String())
		}
	}
}

func TestAMissingForgejoURLIsAUsageError(t *testing.T) {
	var stderr bytes.Buffer
	a := []string{"-vm", "docker-runner-1", "-org", "example", "-remote", "lab",
		"-project", "docker-runners", "-token-file", tokenFile(t, "forgejo-token-example")}
	if code := run(context.Background(), a, &stderr); code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "-forgejo-url") {
		t.Fatalf("stderr = %q, want the missing flag named", stderr.String())
	}
}

func TestADrainAtStartupExitsCleanly(t *testing.T) {
	srv := httptest.NewServer(&fakeForgejo{})
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stderr bytes.Buffer
	a := args(srv, fakeIncus(t, "0"), tokenFile(t, "forgejo-token-example"))
	if code := run(ctx, a, &stderr); code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, stderr.String())
	}
}
