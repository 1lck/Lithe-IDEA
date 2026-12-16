package workbench

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestGitHubRepositoryBatch(t *testing.T) {
	parse := core.NewClient().GitHubParseRemote
	repos, err := parseGitHubRepositories(t.Context(), "Alice/lib, org/lib\nALICE/LIB\tteam/tools.git", parse)
	if err != nil || len(repos) != 3 || repos[1].Owner != "org" || repos[2].Name != "tools" {
		t.Fatalf("batch = %+v, err = %v", repos, err)
	}
	var saved githubRepositories
	saved.register(repos)
	saved.register(repos)
	if len(saved.Registered) != 3 || saved.Selected != repos[0] {
		t.Fatalf("registration = %+v", saved)
	}
	for _, input := range []string{", ", "alice/lib, invalid"} {
		if partial, err := parseGitHubRepositories(t.Context(), input, parse); err == nil || partial != nil {
			t.Fatalf("accepted invalid batch %q: %+v", input, partial)
		}
	}
}

func TestGitHubSignedOutDoesNotShowEmptyPullRequests(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a := h.app
	a.github.mu.Lock()
	a.github.token = ""
	a.github.mu.Unlock()
	a.loadPullRequests(a.project)
	a.invalidator.Invalidate()
	h.settleChain()
	empty := i18n.Shared(a.language(), "desktop.github.noPullRequests")
	if !h.showsWrapped(i18n.Shared(a.language(), "desktop.github.signInFirst")) || h.showsWrapped(empty) {
		t.Fatal("signed-out sidebar must show the login prompt without the empty result message")
	}
	a.github.mu.Lock()
	a.github.token = "fixture-token"
	a.github.mu.Unlock()
	client.respond = func(context.Context, core.GitHubRequest) (json.RawMessage, error) {
		return json.RawMessage(`[]`), nil
	}
	a.loadPullRequests(a.project)
	h.settleChain()
	if !h.showsWrapped(empty) {
		t.Fatal("a successful empty response must still show the empty result message")
	}
}
