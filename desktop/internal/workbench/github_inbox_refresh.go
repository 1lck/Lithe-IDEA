package workbench

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
)

func githubInboxRepositories(registered []core.GitHubRepo, origin *core.GitHubRepo) []core.GitHubRepo {
	var repos []core.GitHubRepo
	seen := make(map[string]bool)
	for _, repo := range append(slices.Clone(registered), inboxOriginOrZero(origin)) {
		name := strings.ToLower(githubRepositoryName(repo))
		if repo.Owner != "" && repo.Name != "" && !seen[name] {
			seen[name] = true
			repos = append(repos, repo)
		}
	}
	return repos
}

func inboxOriginOrZero(repo *core.GitHubRepo) core.GitHubRepo {
	if repo == nil {
		return core.GitHubRepo{}
	}
	return *repo
}

func readGitHubRepositoryInbox(ctx context.Context, client githubClient, token string, repo core.GitHubRepo) githubInboxResult {
	r := githubInboxResult{repo: repo}
	raw, err := client.Do(ctx, core.GitHubRequest{Operation: "listRepositoryInbox", Repository: &repo, State: "open"}, token)
	r.err = err
	if err == nil {
		r.items, r.err = githubapi.DecodeRepositoryInbox(raw)
	}
	return r
}

// A slow repository should neither block every other one nor cause unbounded
// parallel requests. Workers write only to their own result slots.
func readGitHubInbox(ctx context.Context, client githubClient, token string, repos []core.GitHubRepo) []githubInboxResult {
	results := make([]githubInboxResult, len(repos))
	var wg sync.WaitGroup
	workers := min(4, len(repos))
	for start := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := start; i < len(repos); i += workers {
				if err := ctx.Err(); err != nil {
					results[i] = githubInboxResult{repo: repos[i], err: err}
					continue
				}
				results[i] = readGitHubRepositoryInbox(ctx, client, token, repos[i])
			}
		}()
	}
	wg.Wait()
	return results
}

func (a *App) resetGitHubInbox() {
	s := &a.pullRequests.inbox
	s.stop()
	*s = githubInboxState{open: s.open, generation: s.generation}
}

func (a *App) githubInboxVisible(p *project) bool {
	pr := &a.pullRequests
	return p != nil && a.project == p && pr.owner == p && pr.open && pr.inbox.open && !pr.restoring && !a.prCreate.open && a.chrome.isOpen(catalogIndex[itemGitHub])
}

func (a *App) refreshGitHubInbox(p *project) {
	pr := &a.pullRequests
	s := &pr.inbox
	if !a.githubInboxVisible(p) {
		if pr.owner == p {
			s.stop()
		}
		return
	}
	client, token := a.githubAPI(), a.githubToken()
	if client == nil || token == "" {
		a.resetGitHubInbox()
		return
	}
	// Never resolve or wait for origin here. The sidebar calls us again when
	// its repository becomes available; registered repositories can load now.
	repos := githubInboxRepositories(pr.repositories.Registered, pr.repo)
	if s.loading && slices.Equal(s.pending, repos) {
		return
	}
	s.stop()
	gen, root := s.generation, pr.root
	s.pending = repos
	s.loading = true
	s.cancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		results := readGitHubInbox(ctx, client, token, repos)
		for _, result := range results {
			a.githubOperationFailedIn(ctx, "github_inbox", result.err)
		}
		return func(a *App) {
			if pr.owner != p || pr.root != root || s.generation != gen {
				return
			}
			if !a.githubInboxVisible(p) || token != a.githubToken() {
				s.stop()
				return
			}
			s.cancel, s.loading, s.pending = nil, false, nil
			s.apply(results)
			s.timer = time.AfterFunc(githubInboxInterval, func() {
				a.post(func(a *App) {
					if a.project == p && pr.owner == p && pr.root == root && s.generation == gen {
						a.refreshGitHubInbox(p)
					}
				})
			})
		}
	})
}
