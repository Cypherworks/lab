// Command runner-supervisor keeps one Docker runner VM taking one job per
// boot: it restores the VM to its golden snapshot, registers it as a
// single-job Forgejo runner, and resets it when the job ends. Run one per VM.
// SIGTERM drains: an idle VM is stopped and deregistered, a busy one is
// stopped once its job ends. Once a week, between jobs, it patches the
// golden snapshot. See lab-deploy docs/docker-runner-reset.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Cypherworks/lab/automation/internal/incus"
	"github.com/Cypherworks/lab/automation/internal/runners"
	"github.com/Cypherworks/lab/automation/internal/supervisor"
)

// exitFailed tells systemd not to restart a VM whose reset kept failing.
const exitFailed = 3

// timing is the loop's timing, swapped in tests.
var timing = supervisor.DefaultTiming

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stderr))
}

func run(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("runner-supervisor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	vm := fs.String("vm", "", "the Incus VM to supervise (required)")
	org := fs.String("org", "", "the Forgejo org the runner joins; empty makes it the instance's, which takes a site admin's token")
	remote := fs.String("remote", "", "the incus remote holding the VM (required)")
	project := fs.String("project", "", "the Incus project holding the VM (required)")
	labels := fs.String("labels", "docker:host", "comma-separated runner labels")
	tokenFile := fs.String("token-file", "", "file holding the Forgejo token that registers runners (required)")
	incusBin := fs.String("incus", "/usr/bin/incus", "path to the incus CLI")
	metricsDir := fs.String("metrics-dir", "", "node_exporter textfile directory; empty writes no metrics")
	forgejoURL := fs.String("forgejo-url", "", "the Forgejo instance's root URL (required)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	required := []struct{ name, value string }{
		{"vm", *vm}, {"remote", *remote}, {"project", *project},
		{"token-file", *tokenFile}, {"forgejo-url", *forgejoURL},
	}
	for _, f := range required {
		if f.value == "" {
			fmt.Fprintf(stderr, "runner-supervisor: -%s is required\n", f.name)
			return 2
		}
	}
	raw, err := os.ReadFile(*tokenFile)
	if err != nil {
		fmt.Fprintf(stderr, "runner-supervisor: reading the token: %v\n", err)
		return 2
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		fmt.Fprintf(stderr, "runner-supervisor: the token file %s is empty\n", *tokenFile)
		return 2
	}

	log := slog.New(slog.NewTextHandler(stderr, nil))
	forge := &runners.Client{
		BaseURL: strings.TrimSuffix(*forgejoURL, "/"),
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		Token:   token,
		Org:     *org,
	}
	v := &supervisor.VM{
		Name:       *vm,
		Labels:     strings.Split(*labels, ","),
		Forge:      forge,
		Incus:      &incus.Client{Remote: *remote, Project: *project, Run: incus.CLI(*incusBin)},
		Clock:      supervisor.RealClock{},
		Timing:     timing(),
		MetricsDir: *metricsDir,
		Log:        log,
	}
	if err := v.Cleanup(ctx); err != nil {
		log.Warn("cleanup of earlier runners failed", "vm", *vm, "err", err)
	}
	for {
		if err := v.Cycle(ctx); err != nil {
			return exitCode(err, log.With("vm", *vm))
		}
	}
}

// exitCode maps the error that ended the loop to the process's exit code.
func exitCode(err error, log *slog.Logger) int {
	if errors.Is(err, supervisor.ErrFailed) {
		log.Error("VM left stopped", "err", err)
		return exitFailed
	}
	if errors.Is(err, supervisor.ErrNotStopped) {
		log.Error("drain failed", "err", err)
		return 1
	}
	log.Info("drained", "err", err)
	return 0
}
