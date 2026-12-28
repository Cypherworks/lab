// Package tracker tells the incident tracker how a repair ended. Errors carry
// the path and HTTP status, never the token or a response body.
package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Cypherworks/lab/automation/internal/repairs"
)

// Client reports to one tracker with the deploy box's own token.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Token   string
}

// Report returns repairs.ErrUnknownRun if no repair there has that run.
func (c *Client) Report(ctx context.Context, r repairs.Result) error {
	body, err := json.Marshal(struct {
		Succeeded bool   `json:"succeeded"`
		Detail    string `json:"detail"`
	}{r.Succeeded, r.Detail})
	if err != nil {
		return fmt.Errorf("encode the result: %w", err)
	}
	path := fmt.Sprintf("/api/repairs/%d/result", r.RunID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build POST %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	// Following a redirect to a sign-in page would look like a delivery.
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("POST %s: %w", path, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		return repairs.ErrUnknownRun
	}
	return fmt.Errorf("POST %s: HTTP %d", path, resp.StatusCode)
}
