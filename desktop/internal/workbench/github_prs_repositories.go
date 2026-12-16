package workbench

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/ui"
)

const githubRepositoriesFile = "github-repositories.json"

// Only explicit registrations are persisted. An empty selection follows the
// current project's origin; neither its URL nor the account is a preference.
type githubRepositories struct {
	Registered []core.GitHubRepo `json:"registered"`
	Selected   core.GitHubRepo   `json:"selected,omitzero"`
}

type githubRepositoryForm struct {
	field ui.Field
	busy  bool
	err   string
}

func githubRepositoryName(repo core.GitHubRepo) string { return repo.Owner + "/" + repo.Name }

func sameGitHubRepository(a, b core.GitHubRepo) bool {
	return strings.EqualFold(a.Owner, b.Owner) && strings.EqualFold(a.Name, b.Name)
}

func (r *githubRepositories) index(repo core.GitHubRepo) int {
	return slices.IndexFunc(r.Registered, func(item core.GitHubRepo) bool { return sameGitHubRepository(item, repo) })
}

func (r *githubRepositories) followOrigin() bool { return r.Selected == (core.GitHubRepo{}) }

// A registration is a browsing target, never evidence that a checkout
// belongs to that repository. Local actions require the resolved origin.
func (pr *pullRequestState) localRepository(p *project, repo *core.GitHubRepo) bool {
	return p != nil && pr.owner == p && pr.root == p.git.repositoryRoot(p.root) && pr.repositories.followOrigin() &&
		pr.repo != nil && repo != nil && sameGitHubRepository(*pr.repo, *repo)
}

func (a *App) canCheckoutPullRequest(p *project, tab *pullRequestTab) bool {
	return tab.open && tab.root == a.pullRequests.root && a.pullRequests.localRepository(p, tab.repo)
}

func (a *App) addGitHubRepository(p *project) {
	pr := &a.pullRequests
	form := pr.repositoryForm
	if !pr.open || pr.owner != p || form == nil || form.busy || pr.restoring {
		return
	}
	kernel, ok := a.kernel.(interface {
		GitHubParseRemote(context.Context, string) (core.GitHubRepo, error)
	})
	if !ok {
		form.err = i18n.Shared(a.language(), "desktop.github.unavailable")
		a.operationRejected("github_repository_add", "unavailable")
		return
	}
	a.performed("github.repository.add", surfaceButton)
	input := form.field.Text()
	form.busy, form.err = true, ""
	a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		repos, err := parseGitHubRepositories(ctx, input, kernel.GitHubParseRemote)
		a.githubOperationFailedIn(ctx, "github_repository_add", err)
		return func(a *App) {
			if !pr.open || pr.repositoryForm != form {
				return
			}
			form.busy = false
			if err != nil {
				form.err = i18n.Shared(a.language(), "desktop.github.repository.invalid")
				return
			}
			a.editGitHubRepositories(p, func(r *githubRepositories) { r.register(repos) })
		}
	})
}

func parseGitHubRepositories(ctx context.Context, input string, parse func(context.Context, string) (core.GitHubRepo, error)) ([]core.GitHubRepo, error) {
	parts := strings.FieldsFunc(input, func(r rune) bool { return r == ',' || r == '，' || unicode.IsSpace(r) })
	if len(parts) == 0 {
		return nil, errors.New("missing GitHub repository")
	}
	var repos []core.GitHubRepo
	seen := make(map[string]bool)
	for _, part := range parts {
		repo, err := parse(ctx, "https://github.com/"+part)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(githubRepositoryName(repo))
		if !seen[key] {
			seen[key] = true
			repos = append(repos, repo)
		}
	}
	return repos, nil
}

func (r *githubRepositories) register(repos []core.GitHubRepo) {
	for _, repo := range repos {
		r.change(repo, false)
	}
	r.Selected = r.Registered[r.index(repos[0])]
}

// Apply the same edit to the visible choices and to the latest disk copy, so
// registering in one project does not overwrite another window's additions.
func (r *githubRepositories) change(repo core.GitHubRepo, remove bool) {
	i := r.index(repo)
	switch {
	case remove:
		if i >= 0 {
			r.Registered = slices.Delete(r.Registered, i, i+1)
		}
		r.Selected = core.GitHubRepo{}
	case repo == (core.GitHubRepo{}):
		r.Selected = repo
	case i >= 0:
		r.Selected = r.Registered[i]
	default:
		r.Registered = append(r.Registered, repo)
		r.Selected = repo
	}
}

func (a *App) changeGitHubRepository(p *project, repo core.GitHubRepo, remove bool) {
	a.editGitHubRepositories(p, func(r *githubRepositories) { r.change(repo, remove) })
}

func (a *App) editGitHubRepositories(p *project, edit func(*githubRepositories)) {
	pr := &a.pullRequests
	if !pr.open || pr.owner != p || pr.restoring || a.prCreate.open {
		return
	}
	pr.repositoryForm = nil
	edit(&pr.repositories)
	a.saveGitHubRepositoryChange(edit)
	pr.resetList()
	pr.repo, pr.selected, pr.err = nil, 0, ""
	a.refreshGitHubInbox(p)
	if pr.repositories.followOrigin() {
		a.resolvePullRequestRepository(p)
		return
	}
	selected := pr.repositories.Selected
	pr.repo = &selected
	a.loadPullRequests(p)
}

func loadGitHubRepositories(prefs *store.Store) (githubRepositories, error) {
	var saved githubRepositories
	if _, err := prefs.Load(githubRepositoriesFile, &saved); err != nil {
		return githubRepositories{}, err
	}
	if err := prefs.Unread(githubRepositoriesFile); err != nil {
		return githubRepositories{}, err
	}
	if i := saved.index(saved.Selected); i >= 0 {
		saved.Selected = saved.Registered[i]
	} else {
		saved.Selected = core.GitHubRepo{}
	}
	return saved, nil
}

func (a *App) restoreGitHubRepositories(p *project) {
	pr := &a.pullRequests
	pr.restoring = true
	gen, prefs, previous := pr.gen, a.store, pr.repositoryWrite
	pr.listCancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		if previous != nil {
			select {
			case <-previous:
			case <-ctx.Done():
				return nil
			}
		}
		saved, err := loadGitHubRepositories(prefs)
		if err != nil {
			a.backgroundFailedIn(ctx, "github_repositories_load", documentLogError(err))
		}
		return func(a *App) {
			if !pr.open || pr.gen != gen {
				return
			}
			pr.restoring, pr.repositories = false, saved
			a.refreshGitHubInbox(p)
			if err != nil {
				a.notifyError(i18n.Shared(a.language(), "desktop.github.repository.preferencesFailed"))
			}
			if saved.followOrigin() {
				a.resolvePullRequestRepository(p)
				return
			}
			pr.repo = &saved.Selected
			a.loadPullRequests(p)
		}
	})
}

// Writes outlive the project. Order rapid switches before taking the same
// kind of cross-window preference lock used by the recent projects list.
func (a *App) saveGitHubRepositoryChange(edit func(*githubRepositories)) {
	prefs, previous, done := a.store, a.pullRequests.repositoryWrite, make(chan struct{})
	a.pullRequests.repositoryWrite = done
	a.background(nil, githubReadTimeout, func(ctx context.Context) func(*App) {
		defer close(done)
		if previous != nil {
			<-previous
		}
		err := saveGitHubRepositoryChange(ctx, prefs, edit)
		if err == nil {
			return nil
		}
		a.operationFailedIn(ctx, "github_repositories_save", documentLogError(err))
		return func(a *App) {
			a.notifyError(i18n.Shared(a.language(), "desktop.github.repository.preferencesFailed"))
		}
	})
}

func saveGitHubRepositoryChange(ctx context.Context, prefs *store.Store, edit func(*githubRepositories)) (err error) {
	if err := os.MkdirAll(prefs.Dir(), 0o700); err != nil {
		return err
	}
	release, err := filelock.Acquire(ctx, prefs.Path(githubRepositoriesFile+".lock"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	saved, err := loadGitHubRepositories(prefs)
	if err != nil {
		return err
	}
	edit(&saved)
	return prefs.Save(githubRepositoriesFile, saved)
}
