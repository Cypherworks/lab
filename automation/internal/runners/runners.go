// Package runners manages an org's or the instance's Actions runners over
// Forgejo's REST API: it registers single-job (ephemeral) runners, reads a
// runner's state, lists the runners and deletes one. Errors carry the method, path and HTTP
// status, never a response body, since a registration's body is a credential.
package runners

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// maxBody bounds every Forgejo response read.
const maxBody = 1 << 20

// pageSize is the page size asked for; the server may cap it lower.
const pageSize = 50

// ErrNotFound means Forgejo has no runner with that id.
var ErrNotFound = errors.New("runner not found")

// Client talks to the runner endpoints of one org with an access token, or
// to the instance's with an empty Org, which takes a site admin's token.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Token   string
	Org     string
}

// Runner is the part of Forgejo's runner record the supervisor acts on.
type Runner struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Busy reports a runner that has reported on a task in the last 10 seconds.
func (r Runner) Busy() bool { return r.Status == "active" }

// Online reports a runner that has talked to Forgejo in the last minute.
func (r Runner) Online() bool { return r.Status != "offline" }

// runnerFile is forgejo-runner's .runner registration file.
type runnerFile struct {
	ID      int64    `json:"id"`
	UUID    string   `json:"uuid"`
	Name    string   `json:"name"`
	Token   string   `json:"token"`
	Address string   `json:"address"`
	Labels  []string `json:"labels"`
}

// Register creates an ephemeral runner and returns its .runner file.
func (c *Client) Register(ctx context.Context, name string, labels []string) (Runner, string, error) {
	body := map[string]any{"name": name, "ephemeral": true}
	var resp struct {
		ID    int64  `json:"id"`
		UUID  string `json:"uuid"`
		Token string `json:"token"`
	}
	if err := c.expect(ctx, http.MethodPost, "", body, http.StatusCreated, &resp); err != nil {
		return Runner{}, "", err
	}
	if resp.UUID == "" || resp.Token == "" {
		return Runner{}, "", fmt.Errorf("POST %s: no uuid or token", c.path(""))
	}
	file, err := json.Marshal(runnerFile{
		ID: resp.ID, UUID: resp.UUID, Name: name, Token: resp.Token,
		Address: c.BaseURL, Labels: labels,
	})
	if err != nil {
		return Runner{}, "", fmt.Errorf("encode the runner file: %w", err)
	}
	return Runner{ID: resp.ID, Name: name, Status: "offline"}, string(file), nil
}

// Get reads one runner; ErrNotFound once Forgejo has removed it.
func (c *Client) Get(ctx context.Context, id int64) (Runner, error) {
	var r Runner
	path := fmt.Sprintf("/%d", id)
	status, err := c.do(ctx, http.MethodGet, path, nil, &r)
	switch {
	case err != nil:
		return Runner{}, err
	case status == http.StatusNotFound:
		return Runner{}, ErrNotFound
	case status != http.StatusOK:
		return Runner{}, fmt.Errorf("GET %s: HTTP %d", c.path(path), status)
	}
	return r, nil
}

// Delete removes a runner. One that's already gone counts as removed.
func (c *Client) Delete(ctx context.Context, id int64) error {
	path := fmt.Sprintf("/%d", id)
	status, err := c.do(ctx, http.MethodDelete, path, nil, nil)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusNotFound {
		return fmt.Errorf("DELETE %s: HTTP %d", c.path(path), status)
	}
	return nil
}

// List reads every runner registered in the org, or the instance's own,
// until an empty page.
func (c *Client) List(ctx context.Context) ([]Runner, error) {
	var all []Runner
	for page := 1; ; page++ {
		var runners []Runner
		path := fmt.Sprintf("?limit=%d&page=%d", pageSize, page)
		if err := c.expect(ctx, http.MethodGet, path, nil, http.StatusOK, &runners); err != nil {
			return nil, err
		}
		if len(runners) == 0 {
			return all, nil
		}
		all = append(all, runners...)
	}
}

// path is the API path of the org's or the instance's runners, with suffix
// appended.
func (c *Client) path(suffix string) string {
	if c.Org == "" {
		return "/api/v1/admin/actions/runners" + suffix
	}
	return "/api/v1/orgs/" + c.Org + "/actions/runners" + suffix
}

// expect is do for calls with a single successful status.
func (c *Client) expect(ctx context.Context, method, path string, in any, want int, out any) error {
	status, err := c.do(ctx, method, path, in, out)
	if err != nil {
		return err
	}
	if status != want {
		return fmt.Errorf("%s %s: HTTP %d", method, c.path(path), status)
	}
	return nil
}

// do sends one request and decodes a 2xx body into out, if out is set.
func (c *Client) do(ctx context.Context, method, path string, in any, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, fmt.Errorf("encode %s %s: %w", method, c.path(path), err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+c.path(path), body)
	if err != nil {
		return 0, fmt.Errorf("build %s %s: %w", method, c.path(path), err)
	}
	req.Header.Set("Authorization", "token "+c.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%s %s: %w", method, c.path(path), err)
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, nil
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out)
	if err != nil {
		return 0, fmt.Errorf("decode %s %s: %w", method, c.path(path), err)
	}
	return resp.StatusCode, nil
}
