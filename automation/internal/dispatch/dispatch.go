// Package dispatch reads the runs that people and services started by hand
// for one workflow, from Forgejo 17's REST API. It says what Forgejo recorded
// and decides nothing: a caller must still check who started a run. Nothing
// here reads the workflow file or the branch, which a pushed branch controls.
// Errors carry the path and HTTP status, never the token or a response body.
package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

const (
	// Each run carries its whole event, so a page is large for its count.
	maxBody  = 4 << 20
	pageSize = 20
	maxPages = 10
)

// Client reads one workflow's runs in one repository.
type Client struct {
	BaseURL  string
	HTTP     *http.Client
	Token    string
	Repo     string
	Workflow string
}

// Run is one dispatched run, as Forgejo recorded it.
type Run struct {
	ID       int64
	Workflow string
	Event    string
	UserID   int64
	Created  time.Time
	Inputs   map[string]string
}

// record is Forgejo's run. Its "event" field is empty for a dispatch.
type record struct {
	ID       int64     `json:"id"`
	Workflow string    `json:"workflow_id"`
	Event    string    `json:"trigger_event"`
	Created  time.Time `json:"created"`
	Payload  string    `json:"event_payload"`
	User     struct {
		ID int64 `json:"id"`
	} `json:"trigger_user"`
}

// run keeps no inputs when the payload isn't an object of text inputs.
func (r record) run() Run {
	var payload struct {
		Inputs map[string]string `json:"inputs"`
	}
	if err := json.Unmarshal([]byte(r.Payload), &payload); err != nil {
		payload.Inputs = nil
	}
	return Run{ID: r.ID, Workflow: r.Workflow, Event: r.Event,
		UserID: r.User.ID, Created: r.Created, Inputs: payload.Inputs}
}

// Since lists the runs with an ID above last, oldest first.
func (c *Client) Since(ctx context.Context, last int64) ([]Run, error) {
	found := map[int64]Run{}
	for page := 1; page <= maxPages; page++ {
		records, err := c.page(ctx, page, pageSize)
		if err != nil {
			return nil, err
		}
		done := len(records) < pageSize
		for _, r := range records {
			if r.ID <= last {
				done = true
				continue
			}
			found[r.ID] = r.run()
		}
		if done {
			return inOrder(found), nil
		}
	}
	return nil, fmt.Errorf("too many new runs: %d or more since run %d", maxPages*pageSize, last)
}

func inOrder(found map[int64]Run) []Run {
	runs := make([]Run, 0, len(found))
	for _, r := range found {
		runs = append(runs, r)
	}
	slices.SortFunc(runs, func(a, b Run) int { return int(a.ID - b.ID) })
	return runs
}

// Newest is the highest run ID, or 0 when the workflow has no runs.
func (c *Client) Newest(ctx context.Context) (int64, error) {
	records, err := c.page(ctx, 1, 1)
	if err != nil || len(records) == 0 {
		return 0, err
	}
	return records[0].ID, nil
}

// page reads one page of runs, newest first.
func (c *Client) page(ctx context.Context, page, limit int) ([]record, error) {
	path := "/api/v1/repos/" + c.Repo + "/actions/runs"
	query := url.Values{"event": {"workflow_dispatch"}, "workflow_id": {c.Workflow},
		"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(limit)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("build GET %s: %w", path, err)
	}
	req.Header.Set("Authorization", "token "+c.Token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", path, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("GET %s: the answer is over %d bytes", path, maxBody)
	}
	var list struct {
		Runs *[]record `json:"workflow_runs"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if list.Runs == nil {
		return nil, errors.New("GET " + path + ": no workflow_runs in the answer")
	}
	return *list.Runs, nil
}
