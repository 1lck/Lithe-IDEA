// Package githubapi sends the marketplace's anonymous release and commit queries.
// Core plans the requests and normalizes their responses.
package githubapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

const (
	apiBase          = "https://api.github.com"
	maxResponseBytes = 8 << 20
	requestTimeout   = 30 * time.Second
	userAgent        = "Lithe"
)

// Planner is the part of Rust Core the transport uses. *core.Client implements it.
type Planner interface {
	GitHubRequestPlan(ctx context.Context, request core.GitHubRequest) (core.GitHubPlan, error)
	GitHubNormalizeResponse(ctx context.Context, operation string, tagPrefix *string, status int, body string) (json.RawMessage, error)
}

// Client sends GitHub requests planned by Core.
type Client struct {
	planner Planner
	http    *http.Client
}

// New returns a client that never follows redirects outside the planned endpoint.
func New(planner Planner) *Client {
	return &Client{
		planner: planner,
		http: &http.Client{
			Timeout:       requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Do returns the normalized value of a public marketplace lookup.
func (c *Client) Do(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
	if request.Operation != "listReleases" && request.Operation != "latestCommit" {
		return nil, errors.New("github: unsupported marketplace operation")
	}
	plan, err := c.planner.GitHubRequestPlan(ctx, request)
	if err != nil {
		return nil, err
	}
	if plan.Host != "api" || plan.Method != http.MethodGet || plan.RequiresAuthentication || plan.Body != nil || !strings.HasPrefix(plan.Path, "/") {
		return nil, errors.New("github: expected an anonymous API read")
	}
	target, err := url.Parse(apiBase + plan.Path)
	if err != nil {
		return nil, errors.New("github: invalid planned path")
	}
	query := url.Values{}
	for key, value := range plan.Query {
		query.Set(key, value)
	}
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, errors.New("github: could not build the request")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("github: request failed: %w", ctx.Err())
		}
		return nil, errors.New("github: request failed: network error")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, errors.New("github: could not read the response")
	}
	if len(data) > maxResponseBytes {
		return nil, errors.New("github: response is too large")
	}
	return c.planner.GitHubNormalizeResponse(ctx, request.Operation, request.TagPrefix, resp.StatusCode, string(data))
}
