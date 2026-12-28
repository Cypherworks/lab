// Package tracker collects repairs from the incident tracker and tells it how
// they ended. What it answers decides what the deploy box runs, so anything
// but the expected answer is an error, a redirect to a sign-in page included.
// Errors carry the path and HTTP status, never the token or a response body.
package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Cypherworks/lab/automation/internal/repairs"
)

const maxBody = 1 << 20

const path = "/api/box/fixes"

// Client calls one tracker with the deploy box's own token.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Token   string
}

// Waiting lists the repairs that are waiting to start or already running.
func (c *Client) Waiting(ctx context.Context) ([]repairs.Repair, error) {
	status, body, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", path, status)
	}
	var fixes []struct {
		ID        int64     `json:"id"`
		Action    string    `json:"action"`
		Host      string    `json:"host"`
		Requested time.Time `json:"requested_at"`
		Status    string    `json:"status"`
	}
	if err := json.Unmarshal(body, &fixes); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if fixes == nil {
		return nil, errors.New("GET " + path + ": no list in the answer")
	}
	held := make([]repairs.Repair, 0, len(fixes))
	for _, f := range fixes {
		if f.ID <= 0 || (f.Status != "requested" && f.Status != "running") {
			return nil, fmt.Errorf("GET %s: repair %d has no ID or an unknown status", path, f.ID)
		}
		held = append(held, repairs.Repair{ID: f.ID, Action: f.Action, Host: f.Host,
			Requested: f.Requested, Running: f.Status == "running"})
	}
	return held, nil
}

// Start takes a waiting repair, or returns repairs.ErrTaken.
func (c *Client) Start(ctx context.Context, id int64) error {
	return c.post(ctx, fmt.Sprintf("%s/%d/start", path, id), struct{}{})
}

// Finish says how a repair ended. Saying it twice is harmless.
func (c *Client) Finish(ctx context.Context, r repairs.Result) error {
	return c.post(ctx, fmt.Sprintf("%s/%d/result", path, r.ID), struct {
		Succeeded bool   `json:"succeeded"`
		Detail    string `json:"detail"`
	}{r.Succeeded, r.Detail})
}

func (c *Client) post(ctx context.Context, path string, in any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode POST %s: %w", path, err)
	}
	status, _, err := c.do(ctx, http.MethodPost, path, body)
	switch {
	case err != nil:
		return err
	case status == http.StatusConflict:
		return repairs.ErrTaken
	case status != http.StatusNoContent:
		return fmt.Errorf("POST %s: HTTP %d", path, status)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, in []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(in))
	if err != nil {
		return 0, nil, fmt.Errorf("build %s %s: %w", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// Following a redirect to a sign-in page would look like an answer.
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return 0, nil, fmt.Errorf("read %s %s: %w", method, path, err)
	}
	if len(body) > maxBody {
		return 0, nil, fmt.Errorf("%s %s: the answer is over %d bytes", method, path, maxBody)
	}
	return resp.StatusCode, body, nil
}
