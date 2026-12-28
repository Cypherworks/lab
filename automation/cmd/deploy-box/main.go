// Command deploy-box runs the repairs that the incident tracker asks for by
// dispatching a workflow in Forgejo. It polls Forgejo for new runs, acts only
// on those the tracker's own account started, runs each with ansible-playbook
// from the last deployed code, and reports the result to the tracker. It
// accepts no connections and never runs anything a workflow file says.
//
// Both tokens are read from files. The play sees only the environment
// variables that -pass-env names. Exit code 2 means a setting is wrong.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Cypherworks/lab/automation/internal/dispatch"
	"github.com/Cypherworks/lab/automation/internal/play"
	"github.com/Cypherworks/lab/automation/internal/repairs"
	"github.com/Cypherworks/lab/automation/internal/tracker"
)

const requestTimeout = 30 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stderr))
}

type settings struct {
	forgejoURL, repo, workflow, forgejoTokenFile string
	trackerURL, trackerTokenFile                 string
	record, ansible, dir, playbook, incusConf    string
	passEnv                                      string
	requester                                    int64
	poll, timeout                                time.Duration

	forgejoToken, trackerToken string
	env                        []string
}

func run(ctx context.Context, args []string, stderr io.Writer) int {
	s, err := parse(args, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "deploy-box: %v\n", err)
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	client := &http.Client{Timeout: requestTimeout}
	runner := &play.Play{Ansible: s.ansible, Dir: s.dir, Playbook: s.playbook,
		IncusConf: s.incusConf, Env: s.env, Timeout: s.timeout, Output: stderr}
	box, err := repairs.Open(ctx, repairs.Config{
		Forge: &dispatch.Client{BaseURL: s.forgejoURL, HTTP: client, Token: s.forgejoToken,
			Repo: s.repo, Workflow: s.workflow},
		Requester: s.requester,
		Workflow:  s.workflow,
		StateFile: s.record,
		Play:      runner.Run,
		Tracker:   &tracker.Client{BaseURL: s.trackerURL, HTTP: client, Token: s.trackerToken},
		Now:       time.Now,
		Log:       log,
	})
	if err != nil {
		log.Error("not started", "err", err)
		return 1
	}
	tick := time.NewTicker(s.poll)
	defer tick.Stop()
	for {
		if err := box.Poll(ctx); err != nil && ctx.Err() == nil {
			log.Error("poll failed", "err", err)
		}
		select {
		case <-ctx.Done():
			log.Info("stopped")
			return 0
		case <-tick.C:
		}
	}
}

func parse(args []string, stderr io.Writer) (settings, error) {
	var s settings
	fs := flag.NewFlagSet("deploy-box", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&s.forgejoURL, "forgejo-url", "", "the Forgejo instance's root URL")
	fs.StringVar(&s.repo, "repo", "", "owner/name of the repository holding the workflow")
	fs.StringVar(&s.workflow, "workflow", "remediate.yml", "file name of the workflow the tracker dispatches")
	fs.Int64Var(&s.requester, "requester", 0, "Forgejo ID of the tracker's account")
	fs.StringVar(&s.forgejoTokenFile, "forgejo-token-file", "", "file holding a token that can read Actions runs")
	fs.StringVar(&s.trackerURL, "tracker-url", "", "the incident tracker's root URL")
	fs.StringVar(&s.trackerTokenFile, "tracker-token-file", "", "file holding the box's token for the tracker")
	fs.StringVar(&s.record, "record", "", "file recording which runs have been used")
	fs.StringVar(&s.ansible, "ansible", "", "path to ansible-playbook")
	fs.StringVar(&s.dir, "dir", "", "directory of the deployed code to run it from")
	fs.StringVar(&s.playbook, "playbook", "", "the repair playbook, relative to -dir")
	fs.StringVar(&s.incusConf, "incus-conf", "", "the Incus client's config directory, copied for each play")
	fs.StringVar(&s.passEnv, "pass-env", "", "comma-separated environment variables the play may see")
	fs.DurationVar(&s.poll, "poll", 15*time.Second, "how often to look for new runs")
	fs.DurationVar(&s.timeout, "timeout", 10*time.Minute, "how long a play may take")
	if err := fs.Parse(args); err != nil {
		return s, err
	}
	return s, s.check()
}

// check refuses settings that are missing or unsafe and reads the tokens.
func (s *settings) check() error {
	for _, f := range []struct{ name, value string }{
		{"forgejo-url", s.forgejoURL}, {"repo", s.repo}, {"workflow", s.workflow},
		{"forgejo-token-file", s.forgejoTokenFile}, {"tracker-url", s.trackerURL},
		{"tracker-token-file", s.trackerTokenFile}, {"record", s.record}, {"ansible", s.ansible},
		{"dir", s.dir}, {"playbook", s.playbook}, {"incus-conf", s.incusConf},
	} {
		if f.value == "" {
			return fmt.Errorf("-%s is required", f.name)
		}
	}
	switch {
	case s.requester <= 0:
		return errors.New("-requester must be a Forgejo account ID")
	case s.poll <= 0:
		return errors.New("-poll must be positive")
	case s.timeout <= 0:
		return errors.New("-timeout must be positive")
	}
	var err error
	if s.forgejoURL, err = rootURL("forgejo-url", s.forgejoURL); err != nil {
		return err
	}
	if s.trackerURL, err = rootURL("tracker-url", s.trackerURL); err != nil {
		return err
	}
	if s.forgejoToken, err = token("forgejo-token-file", s.forgejoTokenFile); err != nil {
		return err
	}
	if s.trackerToken, err = token("tracker-token-file", s.trackerTokenFile); err != nil {
		return err
	}
	for _, name := range strings.FieldsFunc(s.passEnv, func(r rune) bool { return r == ',' }) {
		value, ok := os.LookupEnv(name)
		if !ok {
			return fmt.Errorf("-pass-env: %s isn't set", name)
		}
		s.env = append(s.env, name+"="+value)
	}
	return nil
}

// rootURL allows plain HTTP to this machine alone: the answers are trusted.
func rootURL(flag, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("-%s must be a URL with no sign-in in it", flag)
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return "", fmt.Errorf("-%s must use https", flag)
	}
	return strings.TrimSuffix(raw, "/"), nil
}

func token(flag, path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("-%s: %w", flag, err)
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text, nil
	}
	return "", fmt.Errorf("-%s: %s is empty", flag, path)
}
