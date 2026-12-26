package core

import (
	"context"
	"encoding/json"
)

// This file wraps Rust Core's GitHub planning commands (Lithe-core-rust rust/contracts/github.md). Core plans
// every request and normalizes every response; the host performs the HTTPS calls itself (see
// internal/githubapi) and never builds a path or a body of its own.

// GitHubRepo is a repository identity Core derives from a remote: its owner and name.
type GitHubRepo struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// GitHubRequest holds the marketplace inputs for listReleases and latestCommit.
type GitHubRequest struct {
	Operation  string      `json:"operation"`
	Repository *GitHubRepo `json:"repository,omitempty"`
	// Ref is the branch, tag or HEAD whose newest commit latestCommit looks up.
	Ref string `json:"ref,omitempty"`
	// TagPrefix makes listReleases keep only the releases tagged this prefix followed by
	// MAJOR.MINOR.PATCH (a marketplace entry's releaseTagPrefix); nil keeps every release. The
	// same value goes to github.normalizeResponse, which does the filtering.
	TagPrefix *string `json:"tagPrefix,omitempty"`
}

// GitHubPlan is the HTTP request Core planned: the host it goes to, the method, the path and the
// query on that host, the JSON body, and whether authentication is required.
type GitHubPlan struct {
	Host                   string            `json:"host"`
	Method                 string            `json:"method"`
	Path                   string            `json:"path"`
	Query                  map[string]string `json:"query"`
	Body                   *string           `json:"body"`
	RequiresAuthentication bool              `json:"requiresAuthentication"`
}

// GitHubRequestPlan plans the request of one operation.
func (c *Client) GitHubRequestPlan(ctx context.Context, request GitHubRequest) (GitHubPlan, error) {
	var plan GitHubPlan
	if err := c.Execute(ctx, "github.requestPlan", request, &plan); err != nil {
		return GitHubPlan{}, err
	}
	return plan, nil
}

// GitHubNormalizeResponse turns the status and body of one response into the operation's normalized
// value, or the standard Core error. tagPrefix is the TagPrefix the request was planned with.
func (c *Client) GitHubNormalizeResponse(ctx context.Context, operation string, tagPrefix *string, status int, body string) (json.RawMessage, error) {
	var value json.RawMessage
	payload := struct {
		Operation string  `json:"operation"`
		TagPrefix *string `json:"tagPrefix,omitempty"`
		Status    int     `json:"status"`
		Body      string  `json:"body"`
	}{operation, tagPrefix, status, body}
	if err := c.Execute(ctx, "github.normalizeResponse", payload, &value); err != nil {
		return nil, err
	}
	return value, nil
}

// GitHubParseRemote derives the GitHub repository of a remote URL.
func (c *Client) GitHubParseRemote(ctx context.Context, remoteURL string) (GitHubRepo, error) {
	var repo GitHubRepo
	if err := c.Execute(ctx, "github.parseRemote", struct {
		RemoteURL string `json:"remoteUrl"`
	}{remoteURL}, &repo); err != nil {
		return GitHubRepo{}, err
	}
	return repo, nil
}
