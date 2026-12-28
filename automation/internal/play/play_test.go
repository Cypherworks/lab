package play

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cypherworks/lab/automation/internal/repairs"
)

var repair = repairs.Repair{Action: "start-apt-maintenance", Host: "speedtest"}

// box is a play whose ansible-playbook is a script with the given body.
func box(t *testing.T, script string) (*Play, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "ansible-playbook")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "incus")
	if err := os.MkdirAll(filepath.Join(conf, "servercerts"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"client.key": "key", "servercerts/lab.crt": "cert"} {
		if err := os.WriteFile(filepath.Join(conf, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	code := filepath.Join(dir, "code")
	if err := os.Mkdir(code, 0o700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	t.Setenv("TMPDIR", t.TempDir())
	return &Play{Ansible: bin, Dir: code, Playbook: "playbooks/repair.yml", IncusConf: conf,
		Timeout: 10 * time.Second, Output: &out}, &out
}

func scratchLeft(t *testing.T) int {
	t.Helper()
	left, err := os.ReadDir(os.Getenv("TMPDIR"))
	if err != nil {
		t.Fatal(err)
	}
	return len(left)
}

func TestRunsThePlaybookFromTheDeployedCode(t *testing.T) {
	p, out := box(t, `pwd; printf '%s\n' "$@"`)
	if err := p.Run(context.Background(), repair); err != nil {
		t.Fatal(err)
	}
	want := p.Dir + "\nplaybooks/repair.yml\n-e\nremediation_action=start-apt-maintenance\n-e\nremediation_host=speedtest\n"
	if out.String() != want {
		t.Errorf("ran %q, want %q", out.String(), want)
	}
}

func TestThePlayGetsOnlyTheEnvironmentItIsGiven(t *testing.T) {
	p, out := box(t, "env")
	t.Setenv("FORGEJO_TOKEN", "a-fake-token")
	p.Env = []string{"AWS_PROFILE=ansible-apply"}
	if err := p.Run(context.Background(), repair); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "a-fake-token") {
		t.Error("the play can read the box's own environment")
	}
	if !strings.Contains(out.String(), "AWS_PROFILE=ansible-apply\n") {
		t.Errorf("env = %s", out.String())
	}
}

func TestThePlayChangesOnlyItsOwnCopyOfTheIncusConfig(t *testing.T) {
	p, out := box(t, `cat "$INCUS_CONF/client.key" "$INCUS_CONF/servercerts/lab.crt"; echo x > "$INCUS_CONF/client.key"; stat -c ' %a' "$INCUS_CONF"`)
	if err := p.Run(context.Background(), repair); err != nil {
		t.Fatal(err)
	}
	if out.String() != "keycert 700\n" {
		t.Errorf("the play saw %q", out.String())
	}
	key, err := os.ReadFile(filepath.Join(p.IncusConf, "client.key"))
	if err != nil || string(key) != "key" {
		t.Errorf("the box's own key is now %q, err = %v", key, err)
	}
	if n := scratchLeft(t); n != 0 {
		t.Errorf("%d copies left behind", n)
	}
}

func TestAPlayThatFailsSaysSoWithoutItsOutput(t *testing.T) {
	p, out := box(t, "echo the unit is masked; exit 2")
	err := p.Run(context.Background(), repair)
	if err == nil || err.Error() != "the play failed: exit status 2" {
		t.Errorf("err = %v", err)
	}
	if out.String() != "the unit is masked\n" {
		t.Errorf("output = %q", out.String())
	}
	if n := scratchLeft(t); n != 0 {
		t.Errorf("%d copies left behind", n)
	}
}

func TestAPlayOverItsTimeIsStoppedWithEverythingItStarted(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "survived")
	p, _ := box(t, "(sleep 1; touch "+marker+") &\nwait")
	p.Timeout = 200 * time.Millisecond
	began := time.Now()
	err := p.Run(context.Background(), repair)
	if err == nil || !strings.Contains(err.Error(), "took over 200ms") {
		t.Errorf("err = %v", err)
	}
	if took := time.Since(began); took > 900*time.Millisecond {
		t.Errorf("stopping it took %s", took)
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("a process the play started outlived it")
	}
}

func TestAPlayThatCannotStartIsAnError(t *testing.T) {
	p, _ := box(t, "")
	p.Ansible += "-missing"
	if err := p.Run(context.Background(), repair); err == nil {
		t.Error("no error")
	}
	p, _ = box(t, "")
	p.IncusConf += "-missing"
	if err := p.Run(context.Background(), repair); err == nil || strings.Contains(err.Error(), "play failed") {
		t.Errorf("err = %v, want one about the Incus config", err)
	}
}
