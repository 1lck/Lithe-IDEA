package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file creates a pull request from the checkout (matrix id ai-pull-request-description): the
// form takes a title, a Markdown description, the base and the head branch, and whether the pull
// request starts as a draft. The description can be drafted by the configured AI provider from the
// comparison of the two branches: GitHub supplies the commits and the patches, Core shapes the
// prompt, the provider answers, and Core decodes the title and description. The draft is only text
// in the form; the pull request is created only when the user confirms. An unpublished branch
// can be published first; a detached HEAD blocks creation.

// prCreateState is the create form of the GitHub tool window.
type prCreateState struct {
	open bool
	gen  int
	busy bool
	// generating says an AI draft runs; a second draft is not started meanwhile.
	generating bool
	err        string
	repo       *core.GitHubRepo
	branches   []string
	base       string
	head       string
	draft      bool
	// blocked is why creation cannot start from this checkout, empty when it can.
	blocked string
	// publishable says the block is an unpublished branch, which Publish Branch can clear.
	publishable  bool
	title        ui.Field
	body         ui.Field
	bodyMarkdown pullRequestMarkdownDraft
}

// openCreatePullRequest opens the create form for the project's checkout: it reads the
// repository, the branches, and the facts Core needs to decide whether creation can start.
func (a *App) openCreatePullRequest(p *project) {
	a.openToolWindow(itemGitHub)
	a.ensurePullRequests(p)
	pr := &a.pullRequests
	if !pr.open || !pr.localRepository(p, pr.repo) || pr.repositoryForm != nil {
		return
	}
	expected := *pr.repo
	cr := &a.prCreate
	kernel, ok := a.kernel.(interface {
		GitRemoteURL(ctx context.Context, root, remote string) (*string, error)
		GitHubParseRemote(ctx context.Context, remoteURL string) (core.GitHubRepo, error)
		GitPullRequestContext(ctx context.Context, root string) (core.PullRequestContext, error)
	})
	client := a.githubAPI()
	token := a.githubToken()
	cr.gen++
	gen := cr.gen
	cr.bodyMarkdown.preview.close()
	*cr = prCreateState{open: true, gen: gen, busy: true, head: p.git.branch()}
	if !ok || client == nil || token == "" {
		cr.err = i18n.Shared(a.language(), "desktop.github.signInFirst")
		cr.busy = false
		a.operationRejected("github_pull_request_create", "not_signed_in")
		return
	}
	a.performed("github.createPullRequest.open", surfaceButton)
	root := p.git.repositoryRoot(p.root)
	a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		url, err := kernel.GitRemoteURL(ctx, root, "origin")
		var repo core.GitHubRepo
		var facts core.PullRequestContext
		var raw json.RawMessage
		if err == nil && url == nil {
			err = errNoOrigin
		}
		if err == nil {
			repo, err = kernel.GitHubParseRemote(ctx, *url)
			if err == nil && !sameGitHubRepository(repo, expected) {
				err = errPullRequestOriginChanged
			}
		}
		if err == nil {
			facts, err = kernel.GitPullRequestContext(ctx, root)
		}
		if err == nil {
			raw, err = client.Do(ctx, core.GitHubRequest{Operation: "listBranches", Repository: &repo}, token)
		}
		var branches []githubapi.Branch
		if err == nil {
			branches, err = githubapi.DecodeBranches(raw)
		}
		a.githubOperationFailedIn(ctx, "github_pull_request_create_context", err)
		return func(a *App) {
			cr := &a.prCreate
			if !cr.open || cr.gen != gen {
				return
			}
			cr.busy = false
			if errors.Is(err, errPullRequestOriginChanged) || !pr.localRepository(p, &expected) {
				cr.err = i18n.Shared(a.language(), "desktop.github.repository.originChanged")
				return
			}
			if err != nil {
				cr.err = githubFailure(a.language(), err)
				return
			}
			cr.repo = &repo
			for _, b := range branches {
				cr.branches = append(cr.branches, b.Name)
			}
			cr.base = defaultBaseBranch(cr.branches, facts.SuggestedBaseBranch)
			cr.blocked = creationBlockedReason(a.language(), facts)
			cr.publishable = facts.RequiresPublish && !facts.Detached
			if facts.CurrentBranch != nil {
				cr.head = *facts.CurrentBranch
			}
		}
	})
}

var errPullRequestOriginChanged = errors.New("the GitHub origin changed before creating the pull request")

// defaultBaseBranch is the suggested base when it is a branch the repository has, else main, master
// or the first branch.
func defaultBaseBranch(branches []string, suggested *string) string {
	if suggested != nil {
		for _, b := range branches {
			if b == *suggested {
				return b
			}
		}
	}
	for _, preferred := range []string{"main", "master"} {
		for _, b := range branches {
			if b == preferred {
				return b
			}
		}
	}
	if len(branches) > 0 {
		return branches[0]
	}
	return ""
}

// creationBlockedReason is why the checkout cannot be the head of a pull request yet, empty when
// it can.
func creationBlockedReason(language i18n.Language, facts core.PullRequestContext) string {
	switch {
	case facts.Detached:
		return i18n.Shared(language, "desktop.github.createDetached")
	case facts.RequiresPublish:
		return i18n.Shared(language, "desktop.github.createUnpublished")
	}
	return ""
}

// closeCreatePullRequest closes the form and drops the reads it waits for.
func (a *App) closeCreatePullRequest() {
	gen := a.prCreate.gen + 1
	a.prCreate.bodyMarkdown.preview.close()
	a.prCreate = prCreateState{gen: gen}
}

// setCreatePullRequestBase updates the selected base branch while the form is idle and advances
// the generation so any stale asynchronous draft comparison for the previous base is discarded.
func (a *App) setCreatePullRequestBase(base string) {
	cr := &a.prCreate
	if !cr.open || cr.busy || cr.generating || cr.base == base {
		return
	}
	cr.base = base
	cr.gen++
}

// submitCreatePullRequest creates the pull request from the form's fields and opens it in the
// panel.
func (a *App) submitCreatePullRequest(p *project) {
	cr := &a.prCreate
	client := a.githubAPI()
	token := a.githubToken()
	title := strings.TrimSpace(cr.title.Text())
	if !cr.open || client == nil || token == "" || !a.pullRequests.localRepository(p, cr.repo) || cr.busy || cr.generating || cr.blocked != "" || title == "" || cr.base == "" || cr.head == "" {
		return
	}
	repo, base, head, draft := *cr.repo, cr.base, cr.head, cr.draft
	cr.gen++
	gen := cr.gen
	body := cr.body.Text()
	cr.busy = true
	a.performed("github.createPullRequest.submit", surfaceButton)
	a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		raw, err := client.Do(ctx, core.GitHubRequest{
			Operation: "createPullRequest", Repository: &repo, Title: &title, Body: &body,
			Head: head, Base: base, Draft: &draft,
		}, token)
		var created githubapi.PullRequest
		if err == nil {
			created, err = githubapi.DecodePullRequest(raw)
		}
		a.githubOperationFailedIn(ctx, "github_pull_request_create", err)
		return func(a *App) {
			cr := &a.prCreate
			if !cr.open || !cr.busy || cr.gen != gen {
				return
			}
			cr.busy = false
			if err != nil {
				cr.err = githubFailure(a.language(), err)
				return
			}
			cr.open = false
			cr.gen++
			a.openCreatedPullRequest(p, created.Number)
		}
	})
}

// openCreatedPullRequest shows the pull request just created in the panel.
func (a *App) openCreatedPullRequest(p *project, number uint64) {
	pr := &a.pullRequests
	if !pr.localRepository(p, a.prCreate.repo) {
		return
	}
	a.openToolWindow(itemGitHub)
	pr.filter = "open"
	a.loadPullRequests(p)
	a.openPullRequestTab(p, pr.root, *pr.repo, number)
}

// generatePullRequestDescription drafts the title and description from the comparison of base and
// head through the configured AI provider. The text the user typed is replaced by the draft, which
// the user edits; a failure says why and keeps what was typed.
func (a *App) generatePullRequestDescription(p *project) {
	cr := &a.prCreate
	client := a.githubAPI()
	token := a.githubToken()
	kernel := a.aiKernel
	if !cr.open || kernel == nil || client == nil || token == "" || !a.pullRequests.localRepository(p, cr.repo) || cr.busy || cr.generating || cr.blocked != "" || cr.base == "" || cr.head == "" {
		return
	}
	repo, base, head := *cr.repo, cr.base, cr.head
	cr.gen++
	gen := cr.gen
	cr.generating, cr.err = true, ""
	a.performed("ai.pullRequestDescription", surfaceButton)
	options := ai.PullRequestOptionsFor(a.aiCommitOptions())
	selection := a.aiGenerationSelection()
	a.background(p, aiRequestTimeoutPR, func(ctx context.Context) func(*App) {
		finish := func(title, description string, err error) func(*App) {
			a.githubOperationFailedIn(ctx, "ai_pull_request_description", err)
			return a.finishPullRequestDraft(gen, title, description, err)
		}
		provider, err := selection.Provider(ctx, kernel)
		if err != nil {
			return finish("", "", err)
		}
		raw, err := client.Do(ctx, core.GitHubRequest{Operation: "compareBranches", Repository: &repo, Base: base, Head: head}, token)
		var comparison githubapi.Comparison
		if err == nil {
			comparison, err = githubapi.DecodeComparison(raw)
		}
		if err != nil {
			return finish("", "", err)
		}
		title, description, err := ai.DraftPullRequest(ctx, kernel, provider, options, comparisonForCore(repo, base, head, comparison))
		return finish(title, description, err)
	})
}

// aiRequestTimeoutPR bounds a whole draft: the comparison, the provider call and the decode.
const aiRequestTimeoutPR = ai.RequestTimeout

// comparisonForCore is the comparison Core plans from: the repository as owner/name, the branches,
// the commit messages, and each file with its patch (an empty patch for a file without one).
func comparisonForCore(repo core.GitHubRepo, base, head string, comparison githubapi.Comparison) ai.PullRequestComparison {
	out := ai.PullRequestComparison{Repository: repo.Owner + "/" + repo.Name, Base: base, Head: head}
	for _, commit := range comparison.Commits {
		out.CommitMessages = append(out.CommitMessages, commit.Message)
	}
	for _, file := range comparison.Files {
		diff := ""
		if file.Patch != nil {
			diff = *file.Patch
		}
		out.Files = append(out.Files, ai.PullRequestFile{Path: file.Path, ChangeKind: file.Status, Diff: diff})
	}
	return out
}

// finishPullRequestDraft applies a drafted title and description on the window thread, or reports
// why there is none.
func (a *App) finishPullRequestDraft(gen int, title, description string, err error) func(*App) {
	return func(a *App) {
		cr := &a.prCreate
		if !cr.open || !cr.generating || cr.busy || cr.gen != gen {
			return
		}
		cr.generating = false
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			cr.err = aiPullRequestFailure(a.language(), err)
			return
		}
		cr.title.SetText(strings.TrimSpace(title))
		cr.body.SetText(description)
		cr.bodyMarkdown.editing = false
	}
}

// aiPullRequestFailure is the text a failed description draft shows.
func aiPullRequestFailure(language i18n.Language, err error) string {
	if errors.Is(err, ai.ErrNoProvider) {
		return i18n.Shared(language, "desktop.github.draftNoProvider")
	}
	var unavailable *ai.UnavailableError
	if errors.As(err, &unavailable) {
		return i18n.AIProviderUnavailable(language, unavailable.Reason)
	}
	return i18n.SharedFormat(language, "desktop.github.draftFailed", map[string]string{"reason": err.Error()})
}

// publishCreateBranch publishes the checkout's branch so a pull request can be created from it. It
// reviews the push the way the Push dialog does and sends it with Core, then asks Core again whether
// creation is still blocked. A divergent destination needs the Push dialog's choice, so it is not
// pushed here.
func (a *App) publishCreateBranch(p *project) {
	cr := &a.prCreate
	kernel, ok := a.kernel.(interface {
		GitPushPreviewOf(ctx context.Context, root string, branch core.GitReference, tags core.GitPushTags, target core.PushTargetChoice) (core.GitPushPreview, error)
		GitPush(ctx context.Context, root string, preview core.GitPushPreview, tags core.GitPushTags, target core.PushTargetChoice, force bool) error
		GitPullRequestContext(ctx context.Context, root string) (core.PullRequestContext, error)
	})
	if !ok || !cr.open || !a.pullRequests.localRepository(p, cr.repo) || cr.busy || cr.generating || cr.blocked == "" {
		return
	}
	root := p.git.repositoryRoot(p.root)
	cr.gen++
	gen := cr.gen
	cr.busy, cr.err = true, ""
	a.performed("git.publishBranch", surfaceButton)
	language := a.language()
	// The push waits on the network, and on the user while it asks for credentials, as any push.
	a.background(p, syncTimeout, func(ctx context.Context) func(*App) {
		preview, err := kernel.GitPushPreviewOf(ctx, root, core.GitReference{}, core.GitPushTagsNone, "")
		if err == nil && preview.TargetKind == "divergent" {
			err = errPublishDivergent
		}
		if err == nil {
			err = kernel.GitPush(a.gitAuthentication(ctx), root, preview, core.GitPushTagsNone, "", false)
		}
		var facts core.PullRequestContext
		if err == nil {
			facts, err = kernel.GitPullRequestContext(ctx, root)
		}
		a.githubOperationFailedIn(ctx, "git_publish_branch", err)
		return func(a *App) {
			if err == nil {
				a.reloadGit(p)
			}
			cr := &a.prCreate
			if !cr.open || !cr.busy || cr.gen != gen {
				return
			}
			cr.busy = false
			if err != nil {
				if errors.Is(err, errPublishDivergent) {
					cr.err = i18n.Shared(language, "desktop.github.publishDivergent")
				} else {
					cr.err = githubFailure(language, err)
				}
				return
			}
			cr.blocked = creationBlockedReason(language, facts)
			cr.publishable = facts.RequiresPublish && !facts.Detached
		}
	})
}

// errPublishDivergent reports that the branch's remote differs from it and the Push dialog must
// decide how to publish.
var errPublishDivergent = errors.New("the remote branch diverged")
