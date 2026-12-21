package workbench

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// The GitHub tool window follows origin or a registered repository.
// Core plans and normalizes every request; this file owns the window's asynchronous I/O
// and presentation state, including the explicit confirmation of a merge.
// Note: 生命周期与固定 Core 限制见 .agents/notes/implemented/feature/2026-12-07-github-tool-window-and-merge.md。

// pullRequestFilters are the lists the panel offers, in the order its buttons show them.
var pullRequestFilters = []string{"open", "closed", "all"}

const (
	pullRequestOverview = "overview"
	pullRequestFiles    = "files"
	pullRequestChecks   = "checks"
)

// pullRequestState owns the independently docked sidebar. PR details belong to
// editor tabs, so hiding this sidebar never disposes an open review.
type pullRequestState struct {
	open                 bool
	owner                *project
	gen                  int
	root                 string
	repo                 *core.GitHubRepo
	repositories         githubRepositories
	inbox                githubInboxState
	repositoryList       githubInboxState
	restoring            bool
	repositoryWrite      <-chan struct{}
	repositoryForm       *githubRepositoryForm
	err                  string
	filter               string
	loaded               bool
	items                []githubapi.PullRequest
	listIDs              map[string]int
	rowIDs               []int
	listIndices          map[uint64]int
	listNextID           int
	listSelectionPending bool
	list                 ui.ListState
	selected             uint64
	listCancel           context.CancelFunc
}

// pullRequestTab owns one repository/number's editor view and cancellable reads.
// Each tab keeps independent section navigation, comments, files and merge state.
type pullRequestTab struct {
	issue            *githubIssueTab
	agentReview      *githubAgentReviewDraft
	history          *githubReviewRead
	id               int
	open             bool
	root             string
	repo             *core.GitHubRepo
	selected         uint64
	tab              string
	detail           *githubapi.PullRequest
	comments         []githubapi.Comment
	descriptionText  *pullRequestMarkdown
	commentTexts     []*pullRequestMarkdown
	detailErr        string
	detailGen        int
	replyField       ui.Field
	replyMarkdown    pullRequestMarkdownDraft
	replyPending     bool
	preview          *core.PullRequestCheckoutPreview
	checkoutOK       bool
	busy             bool
	checks           []githubapi.CheckRun
	checksErr        string
	checksLoaded     bool
	checkGen         int
	threads          []githubapi.ReviewComment
	threadsErr       string
	reviewRows       []pullRequestReviewRow
	files            []githubapi.PullRequestFile
	diffErr          string
	filesLoaded      bool
	filesErr         string
	conversationList ui.ListState
	reviewsList      ui.ListState
	filesList        ui.ListState
	inlineDiffs      []*pullRequestInlineDiff
	detailCancel     context.CancelFunc
	checkCancel      context.CancelFunc
	refreshCancel    context.CancelFunc
	filesCancel      context.CancelFunc
	diffCancel       context.CancelFunc
	mergeMethod      string
	mergeConfirm     *pullRequestMergeConfirmation
	mergePending     bool
}

type pullRequestMergeConfirmation struct {
	detailGen int
	number    uint64
	method    string
}

// submitPullRequestReview submits a review of the selected pull request with the text typed in the
// reply box: a comment, an approval, or a request for changes, which needs the text.
func (a *App) submitPullRequestReview(p *project, pr *pullRequestTab, event string) {
	client := a.githubAPI()
	token := a.githubToken()
	body := strings.TrimSpace(pr.replyField.Text())
	if client == nil || token == "" || pr.repo == nil || pr.selected == 0 || pr.replyPending {
		return
	}
	if event == "REQUEST_CHANGES" && body == "" {
		pr.detailErr = i18n.Shared(a.language(), "desktop.github.reviewNeedsBody")
		a.operationRejected("github_pull_request_review", "body_required")
		return
	}
	repo, number, gen := *pr.repo, pr.selected, pr.detailGen
	pr.replyPending = true
	a.performed("github.pullRequest.review", surfaceButton)
	a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		_, err := client.Do(ctx, core.GitHubRequest{Operation: "createPullRequestReview", Repository: &repo, PullNumber: number, Event: event, Body: &body}, token)
		a.githubOperationFailedIn(ctx, "github_pull_request_review", err)
		return func(a *App) {
			if err == nil && token == a.githubToken() && (a.pullRequests.filter == "open" || a.pullRequests.inbox.open) {
				a.refreshGitHubAfterChange(p, repo)
			}
			if !pr.open || pr.detailGen != gen {
				return
			}
			pr.replyPending = false
			if err != nil {
				pr.detailErr = githubFailure(a.language(), err)
				return
			}
			pr.replyField.SetText("")
			pr.replyMarkdown.preview.close()
			pr.replyMarkdown = pullRequestMarkdownDraft{}
			a.loadPullRequestDetail(p, pr)
		}
	})
}

// githubReadTimeout bounds one GitHub read or write of the panel.
const githubReadTimeout = githubAccountTimeout

// Log before queuing the UI result: closing or replacing a project can drop that
// result, but it must not discard the reason a request failed.
func (a *App) githubOperationFailedIn(ctx context.Context, operation string, err error) {
	// log-exempt: 用户取消：隐藏工具窗口、切换 PR 或关闭项目会撤销过期请求。
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	a.operationFailedIn(ctx, operation, err)
}

// githubToken is the signed-in account's token, empty when none is connected.
func (a *App) githubToken() string {
	g := a.github
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.token
}

// openPullRequests opens the project's GitHub sidebar.
func (a *App) openPullRequests(p *project) {
	a.performed("github.pullRequests.open", surfaceMenu)
	a.openToolWindow(itemGitHub)
	a.ensurePullRequests(p)
}

// ensurePullRequests also serves a restored dock layout. It starts no work until
// GitHub is visible, and keeps a user's selection and form when another tool hides it.
func (a *App) ensurePullRequests(p *project) {
	if p == nil || !p.git.loaded || !a.chrome.isOpen(catalogIndex[itemGitHub]) {
		return
	}
	pr := &a.pullRequests
	root := p.git.repositoryRoot(p.root)
	if pr.owner == p && pr.root == root {
		if !pr.open {
			pr.open = true
			if pr.restoring {
				a.restoreGitHubRepositories(p)
			} else if a.prCreate.open {
				// Hiding cleared the list but kept the draft. Restore the
				// sidebar data without refreshing editor tabs or the form.
				a.refreshGitHubInbox(p)
				a.loadPullRequests(p)
			} else {
				a.refreshPullRequests(p)
			}
		}
		return
	}
	a.closePullRequests()
	a.closeCreatePullRequest()
	gen := pr.gen + 1
	*pr = pullRequestState{open: true, owner: p, gen: gen, root: root, filter: "open", repositoryWrite: pr.repositoryWrite}
	a.restoreGitHubRepositories(p)
}

func (a *App) resolvePullRequestRepository(p *project) {
	client := a.githubAPI()
	kernel, ok := a.kernel.(interface {
		GitRemoteURL(ctx context.Context, root, remote string) (*string, error)
		GitHubParseRemote(ctx context.Context, remoteURL string) (core.GitHubRepo, error)
	})
	pr := &a.pullRequests
	pr.gen++
	gen := pr.gen
	pr.err = ""
	if client == nil || !ok {
		pr.err = i18n.Shared(a.language(), "desktop.github.unavailable")
		a.operationRejected("github_repository", "unavailable")
		return
	}
	root := pr.root
	if pr.listCancel != nil {
		pr.listCancel()
	}
	pr.listCancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		url, err := kernel.GitRemoteURL(ctx, root, "origin")
		var repo core.GitHubRepo
		if err == nil {
			if url == nil {
				err = errNoOrigin
			} else {
				repo, err = kernel.GitHubParseRemote(ctx, *url)
			}
		}
		a.githubOperationFailedIn(ctx, "github_repository", err)
		return func(a *App) {
			if !pr.open || pr.gen != gen {
				return
			}
			pr.listCancel = nil
			defer a.refreshGitHubInbox(p)
			if err != nil {
				pr.err = i18n.Shared(a.language(), "desktop.github.repository.noOrigin")
				return
			}
			pr.repo = &repo
			a.loadPullRequests(p)
		}
	})
}

// errNoOrigin reports that the repository has no origin remote to name the GitHub repository.
var errNoOrigin = errors.New("the repository has no origin remote")

// closePullRequests closes the panel and drops the reads it waits for.
func (a *App) closePullRequests() {
	pr := &a.pullRequests
	if !pr.open {
		return
	}
	pr.open = false
	pr.repositoryForm = nil
	pr.inbox.stop()
	pr.resetList()
}

func (pr *pullRequestState) cancelList() {
	pr.gen++
	if pr.listCancel != nil {
		pr.listCancel()
		pr.listCancel = nil
	}
}

// Hiding keeps the selected number and create draft. A repository change
// also clears the selection, but never disposes editor tabs.
func (pr *pullRequestState) resetList() {
	pr.cancelList()
	pr.repositoryList = githubInboxState{}
	pr.listSelectionPending = false
	pr.items, pr.listIDs, pr.rowIDs, pr.listIndices = nil, nil, nil, nil
	pr.listNextID, pr.list = 0, ui.ListState{}
	pr.loaded = false
}

func (a *App) refreshPullRequests(p *project) {
	a.refreshGitHubInbox(p)
	pr := &a.pullRequests
	if !pr.open || pr.owner != p || pr.restoring || a.prCreate.open {
		return
	}
	for _, tab := range p.pullRequestTabs.list {
		if tab.issue != nil && tab.open && tab.root == pr.root && tab.repo != nil &&
			(pr.inbox.open || (pr.repo != nil && sameGitHubRepository(*tab.repo, *pr.repo))) {
			a.loadIssuePage(p, tab, 1)
		}
	}
	if pr.repo == nil {
		a.resolvePullRequestRepository(p)
		return
	}
	a.loadPullRequests(p)
	for _, tab := range p.pullRequestTabs.list {
		if tab.issue == nil && tab.open && !tab.mergePending && !tab.busy && !tab.replyPending && tab.root == pr.root && tab.repo != nil && sameGitHubRepository(*tab.repo, *pr.repo) {
			a.loadPullRequestDetail(p, tab)
		}
	}
}

func (a *App) refreshGitHubAfterChange(p *project, repo core.GitHubRepo) {
	pr := &a.pullRequests
	if a.githubInboxVisible(p) {
		if pr.repo != nil && sameGitHubRepository(*pr.repo, repo) {
			// Reload the repository only on return from the bell.
			pr.loaded = false
		}
		pr.inbox.stop()
		a.refreshGitHubInbox(p)
	} else if pr.repo != nil && sameGitHubRepository(*pr.repo, repo) {
		a.loadPullRequests(p)
	}
}

// setPullRequestFilter changes the list shown and reads it again.
func (a *App) setPullRequestFilter(p *project, filter string) {
	pr := &a.pullRequests
	if !pr.open || pr.owner != p || pr.restoring || pr.repo == nil || pr.filter == filter {
		return
	}
	pr.resetList()
	pr.filter = filter
	a.loadPullRequests(p)
}

// The repository and PR history share one request owner. Only the bell polls.
func (a *App) loadPullRequests(p *project) {
	pr := &a.pullRequests
	if !pr.open || pr.owner != p || pr.repo == nil || pr.inbox.open {
		return
	}
	client := a.githubAPI()
	token := a.githubToken()
	if client == nil || token == "" {
		pr.err = i18n.Shared(a.language(), "desktop.github.signInFirst")
		pr.resetList()
		pr.loaded = true
		a.operationRejected("github_pull_requests", "not_signed_in")
		return
	}
	pr.cancelList()
	gen := pr.gen
	pr.err, pr.loaded = "", false
	repo, filter := *pr.repo, pr.filter
	if filter == "open" {
		pr.listCancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
			result := readGitHubRepositoryInbox(ctx, client, token, repo)
			a.githubOperationFailedIn(ctx, "github_inbox", result.err)
			return func(a *App) {
				if pr.gen != gen || !pr.open || token != a.githubToken() {
					return
				}
				pr.loaded, pr.listCancel = true, nil
				pr.repositoryList.apply([]githubInboxResult{result})
			}
		})
		return
	}
	previousIDs, nextID := pr.listIDs, pr.listNextID
	pr.listCancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		raw, err := client.Do(ctx, core.GitHubRequest{Operation: "listPullRequests", Repository: &repo, State: filter}, token)
		var items []githubapi.PullRequest
		if err == nil {
			items, err = githubapi.DecodePullRequests(raw)
		}
		rowIDs, ids, nextID := pullRequestListIDs(items, previousIDs, nextID)
		indices := make(map[uint64]int, len(items))
		for i := len(items) - 1; i >= 0; i-- {
			indices[items[i].Number] = i
		}
		a.githubOperationFailedIn(ctx, "github_pull_requests", err)
		return func(a *App) {
			if pr.gen != gen || !pr.open || token != a.githubToken() {
				return
			}
			pr.loaded, pr.listCancel = true, nil
			if err != nil {
				pr.err = i18n.Shared(a.language(), "desktop.github.repository.listFailed")
				pr.items = nil
				return
			}
			pr.items = items
			pr.listSelectionPending = true
			pr.rowIDs, pr.listIDs, pr.listIndices, pr.listNextID = rowIDs, ids, indices, nextID
		}
	})
}

// pullRequestRowID gives a PR a small, stable Viva row identity across list refreshes.
func (pr *pullRequestState) pullRequestRowID(index int) int {
	if index < len(pr.rowIDs) {
		return pr.rowIDs[index]
	}
	// Synthetic fixtures may install items without running a native read.
	return index
}

// Prepare compact, unique Viva identities off the window thread. Keep only the
// current response's map, and tolerate a repeated number in an external response.
func pullRequestListIDs(items []githubapi.PullRequest, previous map[string]int, next int) ([]int, map[string]int, int) {
	ids := make(map[string]int, len(items))
	rows := make([]int, len(items))
	var keys rowkey.Keys
	for i, item := range items {
		key := keys.Next(strconv.FormatUint(item.Number, 10))
		id, exists := previous[key]
		if !exists {
			next++
			id = next
		}
		ids[key], rows[i] = id, id
	}
	return rows, ids, next
}

// selectPullRequest opens or focuses an editor tab; the sidebar stays available
// for creating another PR or opening more reviews.
func (a *App) selectPullRequest(p *project, number uint64) {
	pr := &a.pullRequests
	if pr.repo == nil || number == 0 {
		return
	}
	a.performed("github.pullRequest.select", surfaceButton)
	a.openPullRequestTab(p, pr.root, *pr.repo, number)
}

func (a *App) loadPullRequestDetail(p *project, pr *pullRequestTab) {
	if pr.issue != nil {
		a.loadIssuePage(p, pr, 1)
		return
	}
	pr.resetReviewHistory()
	number := pr.selected
	client := a.githubAPI()
	token := a.githubToken()
	if !pr.open || pr.repo == nil || client == nil || token == "" {
		return
	}
	pr.closeMarkdown()
	pr.detailGen++
	gen := pr.detailGen
	pr.mergeConfirm, pr.replyPending = nil, false
	pr.busy = false
	pr.selected, pr.detail, pr.comments, pr.detailErr, pr.preview, pr.checkoutOK = number, nil, nil, "", nil, false
	pr.descriptionText, pr.commentTexts = nil, nil
	pr.diffErr = ""
	pr.checks, pr.checksErr, pr.checksLoaded, pr.threads, pr.threadsErr = nil, "", false, nil, ""
	pr.resetInlineDiffs()
	pr.files, pr.filesErr, pr.filesLoaded, pr.filesList = nil, "", false, ui.ListState{}
	pr.conversationList, pr.reviewsList = ui.ListState{}, ui.ListState{}
	pr.reviewRows = nil
	pr.checkGen++
	for _, cancel := range []context.CancelFunc{pr.detailCancel, pr.checkCancel, pr.refreshCancel, pr.filesCancel, pr.diffCancel} {
		if cancel != nil {
			cancel()
		}
	}
	pr.detailCancel, pr.checkCancel, pr.refreshCancel, pr.filesCancel = nil, nil, nil, nil
	pr.diffCancel = nil
	repo := *pr.repo
	pr.detailCancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		raw, err := client.Do(ctx, core.GitHubRequest{Operation: "getPullRequest", Repository: &repo, PullNumber: number}, token)
		var detail githubapi.PullRequest
		if err == nil {
			detail, err = githubapi.DecodePullRequest(raw)
		}
		var comments []githubapi.Comment
		if err == nil {
			commentsRaw, cerr := client.Do(ctx, core.GitHubRequest{Operation: "listPullRequestComments", Repository: &repo, PullNumber: number}, token)
			if cerr != nil {
				err = cerr
			} else {
				comments, err = githubapi.DecodeComments(commentsRaw)
			}
		}
		// The line review threads are read beside the conversation; their failure does not hide it.
		var threads []githubapi.ReviewComment
		var threadsErr error
		if err == nil {
			threadsRaw, terr := client.Do(ctx, core.GitHubRequest{Operation: "listReviewComments", Repository: &repo, PullNumber: number}, token)
			if terr != nil {
				threadsErr = terr
			} else {
				threads, threadsErr = githubapi.DecodeReviewComments(threadsRaw)
			}
		}
		reviewRows := pullRequestReviewRows(threads)
		descriptionText := newPullRequestMarkdown(detail.Body)
		commentTexts := make([]*pullRequestMarkdown, len(comments))
		for i := range comments {
			commentTexts[i] = newPullRequestMarkdown(comments[i].Body)
		}
		a.githubOperationFailedIn(ctx, "github_pull_request_detail", err)
		a.githubOperationFailedIn(ctx, "github_pull_request_reviews", threadsErr)
		return func(a *App) {
			if pr.detailGen != gen || !pr.open {
				return
			}
			if err != nil {
				pr.detailErr = githubFailure(a.language(), err)
				return
			}
			pr.detail, pr.comments = &detail, comments
			pr.descriptionText, pr.commentTexts = descriptionText, commentTexts
			pr.threads, pr.threadsErr = threads, ""
			pr.reviewRows = reviewRows
			if threadsErr != nil {
				pr.threadsErr = githubFailure(a.language(), threadsErr)
			}
			a.loadPullRequestChecks(p, pr)
			if pr.tab == pullRequestFiles || pr.tab == pullRequestAgentReview {
				a.loadPullRequestFiles(p, pr)
			}
		}
	})
}

// showPullRequestTab keeps navigation local to the detail and reads files only on demand.
func (a *App) showPullRequestTab(p *project, pr *pullRequestTab, tab string) {
	if tab != pullRequestAgentReview {
		pr.resetReviewHistory()
	}
	pr.tab = tab
	if tab == pullRequestAgentReview && pr.history == nil {
		a.loadReviewHistory(p, pr)
	}
	if (tab == pullRequestFiles || tab == pullRequestAgentReview) && !pr.filesLoaded && pr.filesCancel == nil {
		a.loadPullRequestFiles(p, pr)
	}
}

func (a *App) loadPullRequestFiles(p *project, pr *pullRequestTab) {
	client, token := a.githubAPI(), a.githubToken()
	if client == nil || token == "" || pr.repo == nil || pr.detail == nil {
		return
	}
	repo, number, gen := *pr.repo, pr.selected, pr.detailGen
	pr.filesLoaded, pr.filesErr = false, ""
	pr.filesCancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		raw, err := client.Do(ctx, core.GitHubRequest{Operation: "listPullRequestFiles", Repository: &repo, PullNumber: number}, token)
		var files []githubapi.PullRequestFile
		if err == nil {
			files, err = githubapi.DecodePullRequestFiles(raw)
		}
		a.githubOperationFailedIn(ctx, "github_pull_request_files", err)
		return func(a *App) {
			if !pr.open || pr.detailGen != gen {
				return
			}
			pr.filesCancel, pr.filesLoaded = nil, true
			if err != nil {
				pr.filesErr = githubFailure(a.language(), err)
				return
			}
			pr.resetInlineDiffs()
			pr.files = files
		}
	})
}

// pullRequestMergeReady presents GitHub's mergeability facts conservatively. Unknown
// mergeability is disabled until a refresh supplies a positive answer from GitHub.
func (pr *pullRequestTab) pullRequestMergeReady() bool {
	d := pr.detail
	return pr.open && pr.repo != nil && d != nil && pr.selected == d.Number &&
		strings.EqualFold(d.State, "open") && !d.IsMerged && !d.IsDraft &&
		d.IsMergeable != nil && *d.IsMergeable && !pr.mergePending && !pr.busy
}

func (a *App) setPullRequestMergeMethod(pr *pullRequestTab, method string) {
	if pr.mergePending || pr.busy {
		return
	}
	pr.mergeMethod = method
	pr.mergeConfirm = nil
}

// confirmPullRequestMerge opens a second, explicit action inside the detail. It
// captures the selected detail and method, so a later selection cannot reuse it.
func (a *App) confirmPullRequestMerge(pr *pullRequestTab) {
	if !pr.pullRequestMergeReady() || a.githubToken() == "" {
		return
	}
	a.performed("github.pullRequest.confirmMerge", surfaceButton)
	pr.mergeConfirm = &pullRequestMergeConfirmation{detailGen: pr.detailGen, number: pr.selected, method: pr.mergeMethod}
}

func (a *App) mergePullRequest(p *project, pr *pullRequestTab) {
	confirmation := pr.mergeConfirm
	client, token := a.githubAPI(), a.githubToken()
	if confirmation == nil || !pr.pullRequestMergeReady() || client == nil || token == "" ||
		confirmation.detailGen != pr.detailGen ||
		confirmation.number != pr.selected || confirmation.method != pr.mergeMethod {
		return
	}
	repo, number, method := *pr.repo, confirmation.number, confirmation.method
	pr.mergeConfirm, pr.mergePending, pr.detailErr = nil, true, ""
	a.performed("github.pullRequest.merge", surfaceButton)
	a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		// The pinned Core accepts only merge_method. Do not bypass its plan to add
		// unsupported commit title/message fields to the HTTP request.
		raw, err := client.Do(ctx, core.GitHubRequest{Operation: "mergePullRequest", Repository: &repo, PullNumber: number, MergeMethod: method}, token)
		var result githubapi.MergeResult
		if err == nil {
			result, err = githubapi.DecodeMergeResult(raw)
		}
		if err == nil && !result.Merged {
			err = errPullRequestNotMerged
			if result.Message != "" {
				err = errors.New(result.Message)
			}
		}
		a.githubOperationFailedIn(ctx, "github_pull_request_merge", err)
		return func(a *App) {
			pr.mergePending = false
			if !pr.open {
				p.pullRequestTabs.remove(pr)
			}
			if err != nil {
				if pr.open {
					pr.detailErr = githubFailure(a.language(), err)
				}
				return
			}
			a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.github.merge.success", map[string]string{"number": strconv.FormatUint(number, 10)}))
			if a.pullRequests.root == pr.root && token == a.githubToken() {
				a.refreshGitHubAfterChange(p, repo)
			}
			if pr.open {
				a.loadPullRequestDetail(p, pr)
			}
		}
	})
}

var errPullRequestNotMerged = errors.New("GitHub did not merge the pull request")

// openPullRequestInBrowser opens the pull request's page on GitHub.
func (a *App) openPullRequestInBrowser(url string) {
	if url == "" {
		return
	}
	a.performed("github.pullRequest.openBrowser", surfaceButton)
	if err := app.OpenURL(url); err != nil {
		a.operationFailed("open_url", err)
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.github.openFailed", map[string]string{"reason": err.Error()}))
	}
}

// previewPullRequestCheckout asks Core for the checkout of the selected pull request and keeps the
// answer for the user to review. A conflicting branch name is reported as Core's error.
func (a *App) previewPullRequestCheckout(p *project, pr *pullRequestTab) {
	kernel, ok := a.kernel.(interface {
		GitPullRequestCheckoutPreview(ctx context.Context, root string, number uint64, headRef string, repo *core.GitHubRepo) (core.PullRequestCheckoutPreview, error)
	})
	if !ok || pr.detail == nil || pr.busy || pr.mergePending || !a.canCheckoutPullRequest(p, pr) {
		return
	}
	number, head, repo, root, gen := pr.detail.Number, pr.detail.HeadRef, *pr.repo, pr.root, pr.detailGen
	pr.busy = true
	a.performed("github.pullRequest.previewCheckout", surfaceButton)
	a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		preview, err := kernel.GitPullRequestCheckoutPreview(ctx, root, number, head, &repo)
		a.githubOperationFailedIn(ctx, "github_pull_request_checkout_preview", err)
		return func(a *App) {
			if !pr.open || pr.detailGen != gen {
				return
			}
			pr.busy = false
			if !a.canCheckoutPullRequest(p, pr) {
				pr.preview = nil
				return
			}
			if err != nil {
				pr.detailErr = githubFailure(a.language(), err)
				pr.preview = nil
				return
			}
			pr.preview = &preview
		}
	})
}

// checkoutPullRequest checks out the reviewed preview. Core refuses a preview the checkout has
// moved away from; the user is then asked to review again.
func (a *App) checkoutPullRequest(p *project, pr *pullRequestTab) {
	kernel, ok := a.kernel.(interface {
		GitPullRequestCheckout(ctx context.Context, root string, number uint64, headRef string, reviewed core.PullRequestCheckoutPreview, repo *core.GitHubRepo) error
	})
	if !ok || pr.preview == nil || pr.detail == nil || pr.busy || pr.mergePending || !a.canCheckoutPullRequest(p, pr) || !pr.preview.Plan.Allowed {
		return
	}
	number, head, repo, root, gen := pr.detail.Number, pr.detail.HeadRef, *pr.repo, pr.root, pr.detailGen
	reviewed := *pr.preview
	pr.busy = true
	a.performed("github.pullRequest.checkout", surfaceButton)
	// The checkout fetches the pull request's head, which waits on the network, and on the user
	// while it asks for credentials, as any fetch.
	a.background(p, syncTimeout, func(ctx context.Context) func(*App) {
		err := kernel.GitPullRequestCheckout(a.gitAuthentication(ctx), root, number, head, reviewed, &repo)
		a.githubOperationFailedIn(ctx, "github_pull_request_checkout", err)
		return func(a *App) {
			if err == nil {
				a.checkoutWritten(p, root)
				a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.github.checkedOut", map[string]string{"branch": reviewed.Plan.Branch}))
			}
			if !pr.open || pr.detailGen != gen {
				return
			}
			pr.busy = false
			pr.preview = nil
			if err != nil {
				pr.detailErr = githubFailure(a.language(), err)
				return
			}
			pr.checkoutOK = true
		}
	})
}

// postPullRequestComment adds a conversation comment to the selected pull request and reads the
// conversation again.
func (a *App) postPullRequestComment(p *project, pr *pullRequestTab) {
	client := a.githubAPI()
	token := a.githubToken()
	body := strings.TrimSpace(pr.replyField.Text())
	if client == nil || token == "" || body == "" || pr.repo == nil || pr.selected == 0 || pr.replyPending {
		return
	}
	repo, number, gen := *pr.repo, pr.selected, pr.detailGen
	pr.replyPending = true
	a.performed("github.pullRequest.comment", surfaceButton)
	a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		_, err := client.Do(ctx, core.GitHubRequest{Operation: "createPullRequestComment", Repository: &repo, PullNumber: number, Body: &body}, token)
		a.githubOperationFailedIn(ctx, "github_pull_request_comment", err)
		return func(a *App) {
			if !pr.open || pr.detailGen != gen {
				return
			}
			pr.replyPending = false
			if err != nil {
				pr.detailErr = githubFailure(a.language(), err)
				return
			}
			pr.replyField.SetText("")
			pr.replyMarkdown.preview.close()
			pr.replyMarkdown = pullRequestMarkdownDraft{}
			a.loadPullRequestDetail(p, pr)
		}
	})
}
