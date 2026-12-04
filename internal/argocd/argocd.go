// Package argocd is a small client for the two Argo CD calls a rollout needs.
package argocd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// Status is the part of an Application a rollout cares about.
type Status struct {
	Sync   string // Synced, OutOfSync
	Health string // Healthy, Progressing, Degraded, Missing, Suspended
}

func (c *Client) Sync(ctx context.Context, app string) error {
	_, err := c.do(ctx, http.MethodPost, "/api/v1/applications/"+url.PathEscape(app)+"/sync", strings.NewReader("{}"))
	return err
}

func (c *Client) Get(ctx context.Context, app string) (Status, error) {
	body, err := c.do(ctx, http.MethodGet, "/api/v1/applications/"+url.PathEscape(app), nil)
	if err != nil {
		return Status{}, err
	}
	var a struct {
		Status struct {
			Sync   struct{ Status string } `json:"sync"`
			Health struct{ Status string } `json:"health"`
		} `json:"status"`
	}
	if err := json.Unmarshal(body, &a); err != nil {
		return Status{}, err
	}
	return Status{Sync: a.Status.Sync.Status, Health: a.Status.Health.Status}, nil
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("argocd %s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(b)))
	}
	return b, nil
}
