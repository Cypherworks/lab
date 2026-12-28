//go:build integration

package dispatch

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// image is the version the forgejo role installs, from Forgejo's own mirror.
const image = "data.forgejo.org/forgejo/forgejo@sha256:39362ab93a94c0c9b8b330d2a877ddbb3f02fa8c0cba1b8d686d437b39f36a04"

const workflow = `on:
  workflow_dispatch:
    inputs:
      action: {type: string, required: true}
      host: {type: string, required: true}
jobs:
  remediate:
    runs-on: nowhere
    steps:
      - run: echo asked
`

// forge is a throwaway Forgejo with a token for each account in it.
type forge struct {
	t         *testing.T
	url       string
	container string
	tokens    map[string]string
}

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", args[0], err, out)
	}
	return strings.TrimSpace(string(out))
}

func startForgejo(t *testing.T) *forge {
	t.Helper()
	id := docker(t, "run", "-d", "--rm", "-p", "127.0.0.1::3000",
		"-e", "FORGEJO__security__INSTALL_LOCK=true",
		"-e", "FORGEJO__database__DB_TYPE=sqlite3",
		"-e", "FORGEJO__actions__ENABLED=true", image)
	id = id[strings.LastIndex(id, "\n")+1:]
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", id).Run() })
	f := &forge{t: t, url: "http://" + docker(t, "port", id, "3000"), container: id, tokens: map[string]string{}}
	for range 120 {
		resp, err := http.Get(f.url + "/api/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return f
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("Forgejo didn't start")
	return nil
}

func (f *forge) account(name, scopes string, flags ...string) {
	f.t.Helper()
	args := []string{"exec", f.container, "forgejo", "admin", "user"}
	docker(f.t, append(append(args, "create", "--username", name, "--email", name+"@example.test",
		"--random-password", "--must-change-password=false"), flags...)...)
	out := docker(f.t, append(args, "generate-access-token", "-u", name, "-t", "test", "--scopes", scopes, "--raw")...)
	f.tokens[name] = out[strings.LastIndex(out, "\n")+1:]
}

// call sends one request as an account and returns the status and the answer.
func (f *forge) call(who, method, path string, in any) (int, map[string]any) {
	f.t.Helper()
	body, _ := json.Marshal(in)
	req, err := http.NewRequest(method, f.url+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set("Authorization", "token "+f.tokens[who])
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (f *forge) must(who, method, path string, in any) map[string]any {
	f.t.Helper()
	status, out := f.call(who, method, path, in)
	if status < 200 || status > 299 {
		f.t.Fatalf("%s %s as %s: HTTP %d", method, path, who, status)
	}
	return out
}

func (f *forge) team(name, user string, units map[string]string) {
	f.t.Helper()
	var names []string
	for unit := range units {
		names = append(names, unit)
	}
	team := f.must("owner", http.MethodPost, "/orgs/acme/teams", map[string]any{"name": name, "permission": "read",
		"units": names, "units_map": units, "includes_all_repositories": true})
	f.must("owner", http.MethodPut, fmt.Sprintf("/teams/%.0f/members/%s", team["id"], user), nil)
}

func (f *forge) userID(name string) int64 {
	f.t.Helper()
	return int64(f.must("owner", http.MethodGet, "/users/"+name, nil)["id"].(float64))
}

func TestARealForgejoSaysWhoAskedEvenAfterARerun(t *testing.T) {
	f := startForgejo(t)
	f.account("owner", "all", "--admin")
	f.account("triage", "write:repository", "--restricted")
	f.account("reader", "read:repository", "--restricted")
	f.must("owner", http.MethodPost, "/orgs", map[string]any{"username": "acme", "visibility": "private"})
	f.must("owner", http.MethodPost, "/orgs/acme/repos",
		map[string]any{"name": "deploy", "private": true, "auto_init": true, "default_branch": "main"})
	f.team("dispatch", "triage", map[string]string{"repo.code": "read", "repo.actions": "write"})
	f.team("read", "reader", map[string]string{"repo.actions": "read"})
	f.must("owner", http.MethodPost, "/repos/acme/deploy/contents/.forgejo/workflows/remediate.yml",
		map[string]any{"content": base64.StdEncoding.EncodeToString([]byte(workflow)), "message": "add", "branch": "main"})

	const actions = "/repos/acme/deploy/actions"
	c := &Client{BaseURL: f.url, HTTP: http.DefaultClient, Token: f.tokens["reader"], Repo: "acme/deploy", Workflow: "remediate.yml"}
	if id, err := c.Newest(context.Background()); err != nil || id != 0 {
		t.Fatalf("newest before any run = %d, err = %v", id, err)
	}
	for _, who := range []string{"owner", "triage"} {
		f.must(who, http.MethodPost, actions+"/workflows/remediate.yml/dispatches",
			map[string]any{"ref": "main", "inputs": map[string]string{"action": "start-x", "host": "host-" + who}})
	}
	before, err := c.Since(context.Background(), 0)
	if err != nil || len(before) != 2 {
		t.Fatalf("runs = %+v, err = %v", before, err)
	}
	for i, who := range []string{"owner", "triage"} {
		r := before[i]
		if r.UserID != f.userID(who) || r.Event != "workflow_dispatch" || r.Workflow != "remediate.yml" ||
			r.Inputs["action"] != "start-x" || r.Inputs["host"] != "host-"+who {
			t.Errorf("%s's run = %+v", who, r)
		}
	}

	first := fmt.Sprintf("%s/runs/%d", actions, before[0].ID)
	f.must("triage", http.MethodPost, first+"/cancel", nil)
	f.must("triage", http.MethodPost, first+"/rerun", nil)
	after, err := c.Since(context.Background(), 0)
	if err != nil || len(after) != 2 || after[0].ID != before[0].ID || after[0].UserID != f.userID("owner") {
		t.Errorf("after triage re-ran the owner's run: %+v, err = %v", after, err)
	}
	if again, err := c.Since(context.Background(), before[1].ID); err != nil || len(again) != 0 {
		t.Errorf("a re-run counted as new: %+v, err = %v", again, err)
	}
	if status, _ := f.call("reader", http.MethodPost, first+"/rerun", nil); status != http.StatusForbidden {
		t.Errorf("the reading account re-ran a run: HTTP %d", status)
	}
}
