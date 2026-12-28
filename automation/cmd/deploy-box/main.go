// Command deploy-box runs the repairs that the incident tracker holds for it.
// It polls the tracker over HTTPS, takes each waiting repair once, runs it
// with ansible-playbook from the last deployed code, and tells the tracker
// how it ended. It accepts no connections. Run only one: a second would report
// the first one's running repair as cut off.
//
// The token is read from a file. The play sees only the environment variables
// that -pass-env names. Exit code 2 means a setting is wrong.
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
	trackerURL, trackerTokenFile      string
	ansible, dir, playbook, incusConf string
	passEnv                           string
	poll, timeout                     time.Duration

	trackerToken string
	env          []string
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
	box := &repairs.Box{Play: runner.Run, Now: time.Now, Log: log,
		Tracker: &tracker.Client{BaseURL: s.trackerURL, HTTP: client, Token: s.trackerToken}}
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
	fs.StringVar(&s.trackerURL, "tracker-url", "", "the incident tracker's root URL")
	fs.StringVar(&s.trackerTokenFile, "tracker-token-file", "", "file holding the box's token for the tracker")
	fs.StringVar(&s.ansible, "ansible", "", "path to ansible-playbook")
	fs.StringVar(&s.dir, "dir", "", "directory of the deployed code to run it from")
	fs.StringVar(&s.playbook, "playbook", "", "the repair playbook, relative to -dir")
	fs.StringVar(&s.incusConf, "incus-conf", "", "the Incus client's config directory, copied for each play")
	fs.StringVar(&s.passEnv, "pass-env", "", "comma-separated environment variables the play may see")
	fs.DurationVar(&s.poll, "poll", 15*time.Second, "how often to ask for repairs")
	fs.DurationVar(&s.timeout, "timeout", 10*time.Minute, "how long a play may take")
	if err := fs.Parse(args); err != nil {
		return s, err
	}
	return s, s.check()
}

// check refuses settings that are missing or unsafe and reads the tokens.
func (s *settings) check() error {
	for _, f := range []struct{ name, value string }{
		{"tracker-url", s.trackerURL}, {"tracker-token-file", s.trackerTokenFile}, {"ansible", s.ansible},
		{"dir", s.dir}, {"playbook", s.playbook}, {"incus-conf", s.incusConf},
	} {
		if f.value == "" {
			return fmt.Errorf("-%s is required", f.name)
		}
	}
	switch {
	case s.poll <= 0:
		return errors.New("-poll must be positive")
	case s.timeout <= 0:
		return errors.New("-timeout must be positive")
	}
	var err error
	if s.trackerURL, err = rootURL("tracker-url", s.trackerURL); err != nil {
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
