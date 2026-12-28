// Package play runs one allowlisted repair with ansible-playbook, from the
// code that was last deployed. The play gets the environment it's given and
// nothing of the service's own, so it never sees a token. The incus CLI
// writes to its config directory, so each play gets a private copy of it.
package play

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Cypherworks/lab/automation/internal/repairs"
)

// drain is how long to wait for output once a play has been stopped.
const drain = 2 * time.Second

// Play is the playbook that carries out repairs. Env holds NAME=value pairs.
type Play struct {
	Ansible   string
	Dir       string
	Playbook  string
	IncusConf string
	Env       []string
	Timeout   time.Duration
	Output    io.Writer
}

// Run carries out one repair. Its errors never hold the play's output.
func (p *Play) Run(ctx context.Context, r repairs.Repair) error {
	scratch, err := os.MkdirTemp("", "repair-")
	if err != nil {
		return fmt.Errorf("make the play's directory: %w", err)
	}
	defer os.RemoveAll(scratch)
	conf := filepath.Join(scratch, "incus")
	if err := os.Mkdir(conf, 0o700); err != nil {
		return fmt.Errorf("make the play's Incus config: %w", err)
	}
	if err := os.CopyFS(conf, os.DirFS(p.IncusConf)); err != nil {
		return fmt.Errorf("copy the Incus config: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Ansible, p.Playbook,
		"-e", "remediation_action="+r.Action, "-e", "remediation_host="+r.Host)
	cmd.Dir = p.Dir
	cmd.Env = append([]string{"PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8",
		"HOME=" + scratch, "INCUS_CONF=" + conf}, p.Env...)
	cmd.Stdout, cmd.Stderr = p.Output, p.Output
	// A group of its own lets a stop reach every process the play started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = drain
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("the play took over %s, so it was stopped", p.Timeout)
	case errors.As(err, &exit):
		return fmt.Errorf("the play failed: %w", err)
	}
	return fmt.Errorf("the play didn't start: %w", err)
}
