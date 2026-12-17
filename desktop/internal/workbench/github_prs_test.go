package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// pullRequestClientStub replaces native I/O, keeping UI tests independent of the
// network and account store. Responses already have Core's normalized shape.
type pullRequestClientStub struct {
	githubClient
	mu      sync.Mutex
	calls   []core.GitHubRequest
	respond func(context.Context, core.GitHubRequest) (json.RawMessage, error)
}

func TestPullRequestFileOpensRemoteReadOnlyDiff(t *testing.T) {
	h, client := newPullRequestHarnessIn(t, newTestRepository(t))
	a, p := h.app, h.app.project
	pr := p.pullRequestTabs.list[0]
	path := filepath.Join(pr.root, "remote.go")
	if err := os.WriteFile(path, []byte("local working copy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, head := gitRun(t, pr.root, "status", "--porcelain"), gitRun(t, pr.root, "rev-parse", "HEAD")
	patch := "@@ -40,2 +40,2 @@\n package example\n-func Value() int { return 1 }\n+func Value() int { return 2 }"
	pr.files, pr.filesLoaded, pr.tab = []githubapi.PullRequestFile{{Path: "remote.go", Patch: &patch, Status: "modified", Additions: 1, Deletions: 1}}, true, pullRequestFiles
	p.diffs.split = false
	openDiff := i18n.Shared(a.language(), "desktop.github.diff.open")
	a.invalidator.Invalidate()
	h.settleChain()
	h.await("expanded remote patch", func() bool { return h.shows("return 2") && h.shows("return 1") })
	if len(p.diffs.list) != 0 || h.shows("local working copy") || !h.shows("40 40") {
		t.Fatal("expected only the numbered remote patch inline")
	}
	h.clickNamed("remote.go")
	if h.shows("return 2") || len(p.diffs.list) != 0 {
		t.Fatal("file name should collapse the patch without opening an editor")
	}
	h.clickNamed(openDiff)
	h.await("remote PR diff editor and grammar", func() bool {
		return len(p.diffs.list) == 1 && p.diffs.list[0].grammar != nil && p.diffs.list[0].after != nil
	})
	diff := p.diffs.list[0]
	if !diff.split || p.diffs.split || diff.file == nil || !diff.readOnly() || diff.plan != nil || diff.saved == nil || diff.before == nil ||
		!diff.after.view.ReadOnly() || !diff.before.view.ReadOnly() || !strings.Contains(diff.after.view.TextSnapshot().String(), "return 2") ||
		strings.Contains(diff.after.view.TextSnapshot().String(), "local working copy") {
		t.Fatal("GitHub file did not open as the remote snapshot in the existing read-only diff editor")
	}
	if diff.file.Lines[1].OldLine == nil || *diff.file.Lines[1].OldLine != 40 {
		t.Fatal("remote hunk lost its original line numbers")
	}
	h.clickNamed(i18n.Shared(a.language(), "git.diff.unified"))
	if diff.split || diff.before != nil || !diff.after.view.ReadOnly() {
		t.Fatal("remote diff did not reuse the existing unified mode")
	}
	a.selectPullRequestEditorTab(p, pr.id)
	a.invalidator.Invalidate()
	h.settleChain()
	h.clickNamed(openDiff)
	if len(p.diffs.list) != 1 || p.selectedPullRequestTab(p.docs.group) != nil {
		t.Fatal("opening the same PR file duplicated its diff tab")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "local working copy\n" ||
		gitRun(t, pr.root, "status", "--porcelain") != status || gitRun(t, pr.root, "rev-parse", "HEAD") != head {
		t.Fatal("opening a remote diff changed local content, the index or HEAD")
	}
	for _, operation := range []string{"createPullRequestComment", "createPullRequestReview", "createPullRequest", "mergePullRequest"} {
		if len(client.requests(operation)) != 0 {
			t.Fatalf("viewing a remote diff sent %s", operation)
		}
	}
}

func (c *pullRequestClientStub) Do(ctx context.Context, request core.GitHubRequest, _ string) (json.RawMessage, error) {
	c.mu.Lock()
	c.calls = append(c.calls, request)
	c.mu.Unlock()
	if c.respond != nil {
		return c.respond(ctx, request)
	}
	return pullRequestFixtureResponse(request)
}

func (c *pullRequestClientStub) requests(operation string) []core.GitHubRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	var result []core.GitHubRequest
	for _, call := range c.calls {
		if call.Operation == operation {
			result = append(result, call)
		}
	}
	return result
}

func fixtureMergeablePullRequest(number uint64) githubapi.PullRequest {
	mergeable := true
	return githubapi.PullRequest{Number: number, Title: "Fixture change", Body: "A fixture description.", State: "open", HeadRef: "topic", BaseRef: "main", Author: githubapi.User{Login: "contributor"}, IsMergeable: &mergeable}
}

func pullRequestFixtureResponse(request core.GitHubRequest) (json.RawMessage, error) {
	switch request.Operation {
	case "getPullRequest":
		return json.Marshal(fixtureMergeablePullRequest(request.PullNumber))
	case "listRepositoryInbox":
		return json.Marshal([]githubapi.InboxItem{
			{Kind: "pullRequest", Number: 7, Title: "Restore editor tabs", Author: githubapi.User{Login: "maya"}, Viewer: "dev", RequestedReviewers: []string{"dev"}, ReviewStatus: "reviewRequested", Labels: []string{"fix"}},
			{Kind: "issue", Number: 9, Title: "Editor loses focus", Author: githubapi.User{Login: "alice"}, Labels: []string{"bug"}},
			{Kind: "pullRequest", Number: 8, Title: "Preview markdown", Author: githubapi.User{Login: "sam"}, ReviewStatus: "draft"},
		})
	case "listPullRequests":
		return json.Marshal([]githubapi.PullRequest{fixtureMergeablePullRequest(7), fixtureMergeablePullRequest(8)})
	case "mergePullRequest":
		return json.RawMessage(`{"merged":true,"message":"merged","sha":null}`), nil
	case "listPullRequestFiles":
		return json.RawMessage(`[{"path":"first.go","status":"modified","additions":1,"deletions":1,"patch":"-old\n+new"}]`), nil
	default:
		return json.RawMessage(`[]`), nil
	}
}

func newPullRequestHarness(t *testing.T) (*harness, *pullRequestClientStub) {
	t.Helper()
	return newPullRequestHarnessIn(t, t.TempDir())
}

func newPullRequestHarnessIn(t *testing.T, root string) (*harness, *pullRequestClientStub) {
	t.Helper()
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	client := &pullRequestClientStub{}
	h.app.github.mu.Lock()
	h.app.github.client, h.app.github.token = client, "fixture-token"
	h.app.github.mu.Unlock()
	p := h.app.project
	detail := fixtureMergeablePullRequest(7)
	h.app.pullRequests = pullRequestState{
		open: true, owner: p, root: p.git.repositoryRoot(p.root),
		repo: &core.GitHubRepo{Owner: "fixture", Name: "workspace"}, filter: "open",
		loaded: true, items: []githubapi.PullRequest{detail, fixtureMergeablePullRequest(8)}, selected: 7,
	}
	installFixturePullRequestTab(h, &pullRequestTab{open: true, root: p.root, repo: h.app.pullRequests.repo, selected: 7,
		tab: pullRequestOverview, detail: &detail, detailGen: 1, mergeMethod: "squash", descriptionText: newPullRequestMarkdown(detail.Body)})
	h.app.layout.bottom = 600
	h.app.reduceChrome(core.SetChromeOpen(itemGitHub, true))
	h.app.invalidator.Invalidate()
	h.settleChain()
	return h, client
}

func installFixturePullRequestTab(h *harness, tab *pullRequestTab) {
	p := h.app.project
	p.pullRequestTabs.next++
	tab.id = p.pullRequestTabs.next
	if _, ok := h.app.placeEditorMember(p, pullRequestMember(tab.id)); !ok {
		h.t.Fatal("fixture PR tab was rejected by Core")
	}
	p.pullRequestTabs.list = append(p.pullRequestTabs.list, tab)
	h.app.selectPullRequestEditorTab(p, tab.id)
}

func typePullRequestMarkdown(t *testing.T, h *harness, label string, text string) {
	t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && hit.Role == gfx.RoleTextField && !hit.IsLabel {
			h.click(center(hit.Bounds))
			if err := h.driver.Type(text); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			return
		}
	}
	t.Fatalf("no Markdown source field named %q", label)
}

// Exercise the actual controls: a preview must not expose the raw field, and
// changing presentation must neither submit the draft nor replace another PR's.
func TestPullRequestMarkdownDraftPreviewAndEdit(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	pr := p.pullRequestTabs.list[0]
	lang := a.language()
	edit := i18n.Shared(lang, "desktop.github.markdown.edit")
	preview := i18n.Shared(lang, "desktop.github.markdown.preview")
	reply := i18n.Shared(lang, "desktop.github.reply")
	hasEditor := func() bool {
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == reply && hit.Role == gfx.RoleTextField {
				return true
			}
		}
		return false
	}
	if hasEditor() {
		t.Fatal("the local Markdown draft initially exposes its raw editor instead of a preview")
	}
	h.clickNamed(edit)
	typePullRequestMarkdown(t, h, reply, "## Local draft\n\nKeep **this text** and `code`.")
	h.clickNamed(preview)
	if hasEditor() || !h.shows("Local draft") || h.shows("## Local draft") {
		t.Fatalf("switching back did not render the edited Markdown: editor=%v draft=%q", hasEditor(), pr.replyField.Text())
	}
	want := pr.replyField.Text()
	a.selectPullRequest(p, 8)
	second := p.pullRequestTabs.list[1]
	h.await("second PR detail", func() bool { return second.detail != nil })
	a.selectPullRequest(p, 7)
	a.showPullRequestTab(p, pr, pullRequestChecks)
	a.showPullRequestTab(p, pr, pullRequestOverview)
	a.dropTab(pullRequestMember(second.id), dropTarget{kind: dropSplit, group: p.docs.group, edge: edgeRight})
	a.reduceChrome(core.SetChromeOpen(itemGitHub, false))
	h.settleChain()
	if pr.replyField.Text() != want || second.replyField.Text() != "" || pr.replyMarkdown.editing {
		t.Fatal("tab navigation, splitting or hiding the sidebar replaced a local draft or preview mode")
	}
	a.selectPullRequestEditorTab(p, pr.id)
	h.settleChain()
	h.clickNamed(edit)
	if !hasEditor() || pr.replyField.Text() != want {
		t.Fatal("editing the preview did not retain its original Markdown")
	}
	for _, operation := range []string{"createPullRequestComment", "createPullRequestReview", "createPullRequest", "mergePullRequest"} {
		if len(client.requests(operation)) != 0 {
			t.Fatalf("preview/edit unexpectedly sent %s", operation)
		}
	}
}

func TestPullRequestCreateMarkdownPreviewKeepsDraftAndShowsAIResult(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a := h.app
	a.prCreate = prCreateState{open: true, gen: 4, repo: a.pullRequests.repo, branches: []string{"main"}, base: "main", head: "topic"}
	cr := &a.prCreate
	cr.title.SetText("Local PR")
	cr.body.SetText("## Original description\n\n- Keep **formatting**")
	a.invalidator.Invalidate()
	h.settleChain()
	edit := i18n.Shared(a.language(), "desktop.github.markdown.edit")
	preview := i18n.Shared(a.language(), "desktop.github.markdown.preview")
	editDescription := func() {
		t.Helper()
		var leftmost *gfx.Hit
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == edit && !hit.IsLabel && (leftmost == nil || hit.Bounds.X < leftmost.Bounds.X) {
				copy := hit
				leftmost = &copy
			}
		}
		if leftmost == nil {
			t.Fatal("create form has no edit button")
		}
		h.click(center(leftmost.Bounds))
	}
	if !h.shows("Original description") || h.shows("## Original description") {
		t.Fatal("create form did not initially render its Markdown")
	}
	editDescription()
	cr.body.SetText("")
	a.invalidator.Invalidate()
	h.settleChain()
	typePullRequestMarkdown(t, h, i18n.Shared(a.language(), "desktop.github.prBody"), "## Edited description\n\n> Keep this draft")
	h.clickNamed(preview)
	if !h.shows("Edited description") || h.shows("## Edited description") {
		t.Fatal("create form did not preview the edited Markdown")
	}
	want := cr.body.Text()
	a.reduceChrome(core.SetChromeOpen(itemGitHub, false))
	a.reduceChrome(core.SetChromeOpen(itemGitHub, true))
	h.settleChain()
	if cr.body.Text() != want || cr.bodyMarkdown.editing {
		t.Fatal("hiding and restoring the create form lost its draft or presentation")
	}
	editDescription()
	cr.generating = true
	a.finishPullRequestDraft(cr.gen, "AI title", "## Generated description\n\n- Ready to read", nil)(a)
	a.invalidator.Invalidate()
	h.settleChain()
	if cr.bodyMarkdown.editing || !h.shows("Generated description") || h.shows("## Generated description") {
		t.Fatal("an AI draft was not immediately rendered")
	}
	if len(client.requests("createPullRequest")) != 0 {
		t.Fatal("previewing a local or AI draft published a PR")
	}
}

func TestGitHubToolWindowDefaultsToClosedLeftSidebar(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	index := catalogIndex[itemGitHub]
	if h.app.chrome.isOpen(index) || h.app.chrome.zoneOf(index) != zoneLeftTop || h.app.pullRequests.open || h.app.pullRequests.repo != nil {
		t.Fatal("GitHub did not start closed in the left rail without repository reads")
	}
	h.pageHit(h.app.text.Tools.GitHub)
}

type pullRequestRepositoryKernel struct {
	*testKernel
	mu    sync.Mutex
	roots []string
}

func (k *pullRequestRepositoryKernel) GitRemoteURL(_ context.Context, root, _ string) (*string, error) {
	k.mu.Lock()
	k.roots = append(k.roots, root)
	k.mu.Unlock()
	remote := "https://github.com/fixture/workspace.git"
	return &remote, nil
}

func TestGitHubToolWindowRestoredBeforeProjectStartsLoadingWithoutInput(t *testing.T) {
	kernel := &pullRequestRepositoryKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	a := h.app
	client := &pullRequestClientStub{}
	a.github.mu.Lock()
	a.github.client, a.github.token = client, "fixture-token"
	a.github.mu.Unlock()
	a.reduceChrome(core.SetChromeOpen(itemGitHub, true))
	a.chrome.apply(defaultLayout())
	a.loadChrome()
	if !a.chrome.isOpen(catalogIndex[itemGitHub]) || a.pullRequests.open || len(client.requests("listRepositoryInbox")) != 0 {
		t.Fatal("restoring a sidebar without a project started a repository read")
	}
	root := t.TempDir()
	h.open(root)
	h.await("restored GitHub sidebar repository and list", func() bool { return a.pullRequests.loaded })
	if !a.pullRequests.open || a.pullRequests.repo == nil || a.pullRequests.repo.Owner != "fixture" || len(client.requests("listRepositoryInbox")) != 1 {
		t.Fatal("restored sidebar waited for pointer input or did not use its project repository")
	}
	kernel.mu.Lock()
	defer kernel.mu.Unlock()
	if !slices.Equal(kernel.roots, []string{root}) {
		t.Fatalf("repository roots = %v, want only %s", kernel.roots, root)
	}
}

func TestPullRequestEditorTabsKeepIndependentViewsAndUseNativeSplitClose(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	first := p.pullRequestTabs.list[0]
	first.replyField.SetText("Unsubmitted review for PR 7")
	first.tab = pullRequestFiles
	a.confirmPullRequestMerge(first)
	a.selectPullRequest(p, 8)
	second := p.pullRequestTabs.list[1]
	h.await("second editor detail", func() bool { return second.detail != nil })
	if first.mergeConfirm != nil {
		t.Fatal("switching editor tabs retained a stale merge confirmation")
	}
	second.replyField.SetText("Review for PR 8")
	a.selectPullRequest(p, 7)
	if len(p.pullRequestTabs.list) != 2 || p.selectedPullRequestTab(p.docs.group) != first || first.tab != pullRequestFiles || first.replyField.Text() != "Unsubmitted review for PR 7" {
		t.Fatal("opening an existing PR duplicated the tab or replaced its view state")
	}
	if len(client.requests("getPullRequest")) != 1 {
		t.Fatal("focusing an existing PR unnecessarily reread its detail")
	}
	a.dropTab(pullRequestMember(second.id), dropTarget{kind: dropSplit, group: p.docs.group, edge: edgeRight})
	left := p.terms.bench.GroupOf(pullRequestMember(first.id))
	right := p.terms.bench.GroupOf(pullRequestMember(second.id))
	if left == nil || right == nil || left.ID == right.ID || p.selectedPullRequestTab(left.ID) != first || p.selectedPullRequestTab(right.ID) != second {
		t.Fatal("native editor split did not preserve two independently selected PRs")
	}
	for _, tab := range []*pullRequestTab{first, second} {
		label, _, found := a.tabLook(pullRequestMember(tab.id))
		if !found || label != a.pullRequestEditorTitle(tab) {
			t.Fatal("PR drag ghost did not use its editor label and icon")
		}
	}
	a.closeTab(shownTab{pr: second})
	if len(p.pullRequestTabs.list) != 1 || p.terms.bench.GroupOf(pullRequestMember(second.id)) != nil || second.detail != nil || second.open {
		t.Fatal("native tab close did not release the PR view and editor member")
	}
	if first.replyField.Text() != "Unsubmitted review for PR 7" {
		t.Fatal("closing another tab discarded the remaining review")
	}
	h.settleChain()
}

// A closed tab's response arrives after a new tab for the same PR has opened.
// Ignore cancellation at the fake I/O boundary to exercise the stale-result guard.
func TestPullRequestEditorCloseCancelsReadAndDiscardsLateResponse(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	started, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var firstRead, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	client.respond = func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
		block := false
		if request.Operation == "getPullRequest" && request.PullNumber == 8 {
			firstRead.Do(func() { block = true })
		}
		if block {
			close(started)
			<-ctx.Done() // Bounded by the tab cancellation and githubReadTimeout.
			close(canceled)
			select {
			case <-release:
			case <-p.ctx.Done():
				return nil, p.ctx.Err()
			}
			old := fixtureMergeablePullRequest(8)
			old.Title = "Stale closed-tab response"
			return json.Marshal(old)
		}
		return pullRequestFixtureResponse(request)
	}
	a.selectPullRequest(p, 8)
	old := p.pullRequestTabs.list[1]
	waitPullRequestSignal(t, started, "detail request start")
	a.closePullRequestTab(p, old)
	waitPullRequestSignal(t, canceled, "closed-tab read cancellation")
	a.selectPullRequest(p, 8)
	fresh := p.pullRequestTabs.list[1]
	h.await("replacement tab detail", func() bool { return fresh.detail != nil })
	unblock()
	h.await("closed detail response returned", func() bool { return a.tasks.running.Count() == 0 })
	h.settleChain()
	if old == fresh || old.detail != nil || fresh.detail.Title == "Stale closed-tab response" || !fresh.open {
		t.Fatal("a closed tab's late response replaced the newly opened review")
	}
}

// Switching away cancels the selected tab's check read. The fake then returns
// stale checks anyway; selecting that tab again must request fresh checks.
func TestPullRequestEditorChecksResumeWithoutApplyingInactiveResponse(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	pr := p.pullRequestTabs.list[0]
	head := "fixture-head"
	pr.detail.HeadSHA = &head
	started, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var firstRead, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	client.respond = func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
		if request.Operation != "listCheckRuns" {
			return pullRequestFixtureResponse(request)
		}
		block := false
		firstRead.Do(func() { block = true })
		if block {
			close(started)
			<-ctx.Done() // Owned by tab visibility and bounded by githubReadTimeout.
			close(canceled)
			select {
			case <-release:
			case <-p.ctx.Done():
				return nil, p.ctx.Err()
			}
			return json.RawMessage(`[{"name":"stale","status":"in_progress"}]`), nil
		}
		return json.RawMessage(`[{"name":"fresh","status":"completed","conclusion":"success"}]`), nil
	}
	a.loadPullRequestChecks(p, pr)
	waitPullRequestSignal(t, started, "visible-tab check read")
	a.selectPullRequest(p, 8)
	waitPullRequestSignal(t, canceled, "inactive-tab check cancellation")
	second := p.pullRequestTabs.list[1]
	h.await("second editor detail", func() bool { return second.detail != nil })
	unblock()
	h.await("inactive check response returned", func() bool { return a.tasks.running.Count() == 0 })
	h.settleChain()
	if len(pr.checks) != 0 || len(client.requests("listCheckRuns")) != 1 {
		t.Fatal("inactive checks were applied or automatically restarted")
	}
	a.selectPullRequest(p, 7)
	a.invalidator.Invalidate()
	h.settleChain()
	if !pr.checksLoaded || len(pr.checks) != 1 || pr.checks[0].Name != "fresh" || len(client.requests("listCheckRuns")) != 2 {
		t.Fatalf("returning to a PR reused its canceled check read: loaded=%v checks=%+v requests=%d selected=%p original=%p detail=%+v cancel=%v token=%v", pr.checksLoaded, pr.checks, len(client.requests("listCheckRuns")), p.selectedPullRequestTab(p.docs.group), pr, pr.detail, pr.checkCancel != nil, a.githubToken() != "")
	}
}

func TestPullRequestEditorDetailFailureCanRefreshWithSidebarHidden(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	logger := &opRecordingLog{}
	a.logSink = logger
	var firstRead sync.Once
	client.respond = func(_ context.Context, request core.GitHubRequest) (json.RawMessage, error) {
		fail := false
		if request.Operation == "getPullRequest" {
			firstRead.Do(func() { fail = true })
		}
		if fail {
			return nil, errors.New("fixture detail read failed")
		}
		return pullRequestFixtureResponse(request)
	}
	pr := p.pullRequestTabs.list[0]
	a.reduceChrome(core.SetChromeOpen(itemGitHub, false))
	a.loadPullRequestDetail(p, pr)
	h.await("detail failure", func() bool { return pr.detailErr != "" })
	h.settleChain()
	h.clickShared("desktop.github.refresh")
	h.await("detail retry", func() bool { return pr.detail != nil })
	if a.pullRequests.open || pr.detailErr != "" || len(client.requests("getPullRequest")) != 2 || len(logger.ops(operationFailedEvent)) != 1 {
		t.Fatal("detail retry reopened the sidebar, lost the error log or failed to refresh")
	}
}

func TestPullRequestMergeBusySurvivesClosingAndReopeningEditorTab(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	client.respond = func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
		if request.Operation == "mergePullRequest" {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return pullRequestFixtureResponse(request)
	}
	pr := p.pullRequestTabs.list[0]
	a.confirmPullRequestMerge(pr)
	a.mergePullRequest(p, pr)
	waitPullRequestSignal(t, started, "merge request start")
	a.closePullRequestTab(p, pr)
	a.selectPullRequest(p, 7)
	h.await("reopened detail during merge", func() bool { return pr.detail != nil })
	a.confirmPullRequestMerge(pr)
	a.mergePullRequest(p, pr)
	if len(p.pullRequestTabs.list) != 1 || p.pullRequestTabs.list[0] != pr || !pr.mergePending || len(client.requests("mergePullRequest")) != 1 {
		t.Fatal("reopening an in-flight merge enabled a duplicate submission")
	}
	unblock()
	h.await("merge completes in reopened tab", func() bool {
		return !pr.mergePending && pr.detail != nil && len(client.requests("getPullRequest")) == 2
	})
}

func TestGitHubToolWindowIsIndependentAndPersistsDockPlacement(t *testing.T) {
	h, _ := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	git, github := catalogIndex[itemGit], catalogIndex[itemGitHub]
	if !a.chrome.isOpen(github) || a.chrome.isOpen(git) || !a.chrome.catalog[github].panel || a.chrome.catalog[github].icon == nil {
		t.Fatal("GitHub was not registered as an independent tool window")
	}
	h.pageHit(a.text.Tools.GitHub)
	a.reduceChrome(core.SetChromeOpen(itemGit, true))
	if !a.pullRequests.open || !a.chrome.isOpen(git) || !a.chrome.isOpen(github) {
		t.Fatal("Git and the default left GitHub sidebar cannot remain open together")
	}
	a.openPullRequests(p) // The existing Git Log action uses this entry point.
	h.settleChain()
	if !a.chrome.isOpen(github) || !a.chrome.isOpen(git) || !a.pullRequests.open {
		t.Fatal("Pull Requests did not focus the standalone GitHub tool window")
	}
	a.reduceChrome(core.MoveChrome(itemGitHub, core.ZoneRightTop, ""))
	a.reduceChrome(core.SetChromeOpen(itemGit, true))
	h.settleChain()
	if !a.chrome.isOpen(git) || !a.chrome.isOpen(github) {
		t.Fatal("Git and GitHub in separate dock slots cannot remain open together")
	}
	var saved core.ChromeLayout
	if found, err := h.store.Load(layoutFile, &saved); err != nil || !found || !slices.Contains(saved.Open, itemGitHub) {
		t.Fatalf("saved dock = %+v, found=%v, error=%v", saved, found, err)
	}
	a.loadChrome()
	if a.chrome.zoneOf(github) != zoneRightTop || !a.chrome.isOpen(github) {
		t.Fatal("reload lost GitHub dock placement or open state")
	}
	for _, wantOpen := range []bool{false, true} {
		if handled, err := h.driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'g'); err != nil || !handled {
			t.Fatalf("GitHub shortcut handled=%v, error=%v", handled, err)
		}
		h.settleChain()
		if a.chrome.isOpen(github) != wantOpen {
			t.Fatalf("GitHub shortcut open=%v, want %v", a.chrome.isOpen(github), wantOpen)
		}
	}
}

func TestPullRequestMergeRequiresFreshConfirmationAndMergeableDetail(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	pr := p.pullRequestTabs.list[0]
	a.mergePullRequest(p, pr)
	if pr.mergePending || len(client.requests("mergePullRequest")) != 0 {
		t.Fatal("merge started without confirmation")
	}
	a.confirmPullRequestMerge(pr)
	a.setPullRequestMergeMethod(pr, "rebase")
	a.mergePullRequest(p, pr)
	if pr.mergePending || pr.mergeConfirm != nil {
		t.Fatal("changing merge method reused the old confirmation")
	}
	for _, change := range []struct {
		name  string
		apply func(*pullRequestTab)
	}{
		{"closed", func(pr *pullRequestTab) { pr.detail.State = "closed" }},
		{"draft", func(pr *pullRequestTab) { pr.detail.IsDraft = true }},
		{"merged", func(pr *pullRequestTab) { pr.detail.IsMerged = true }},
		{"unknown", func(pr *pullRequestTab) { pr.detail.IsMergeable = nil }},
		{"conflicted", func(pr *pullRequestTab) { value := false; pr.detail.IsMergeable = &value }},
		{"checkout-busy", func(pr *pullRequestTab) { pr.busy = true }},
		{"hidden", func(pr *pullRequestTab) { pr.open = false }},
		{"different-selection", func(pr *pullRequestTab) { pr.selected = 8 }},
	} {
		t.Run(change.name, func(t *testing.T) {
			detail := fixtureMergeablePullRequest(7)
			pr.detail, pr.selected, pr.open, pr.busy = &detail, 7, true, false
			change.apply(pr)
			a.confirmPullRequestMerge(pr)
			a.mergePullRequest(p, pr)
			if pr.mergePending || pr.mergeConfirm != nil {
				t.Fatal("unavailable PR allowed merge confirmation")
			}
		})
	}
	pr.detail, pr.selected, pr.open, pr.busy = ptrPullRequest(fixtureMergeablePullRequest(7)), 7, true, false
	for _, invalidate := range []func(){func() { pr.detailGen++ }, func() { a.closePullRequestTab(p, pr) }} {
		pr.open = true
		a.confirmPullRequestMerge(pr)
		invalidate()
		a.mergePullRequest(p, pr)
		if pr.mergePending {
			t.Fatal("stale confirmation started merge")
		}
		pr.mergeConfirm = nil
	}
	if got := client.requests("mergePullRequest"); len(got) != 0 {
		t.Fatalf("guard sent %d unexpected merge requests", len(got))
	}
}

func ptrPullRequest(value githubapi.PullRequest) *githubapi.PullRequest { return &value }

// Event order is controlled explicitly: merge starts, a duplicate is refused,
// the HTTP result is released, then both list and detail must refresh.
func TestPullRequestMergeMethodsBusyAndRefresh(t *testing.T) {
	for _, method := range []string{"merge", "squash", "rebase"} {
		t.Run(method, func(t *testing.T) {
			h, client := newPullRequestHarness(t)
			started, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			t.Cleanup(unblock) // Releases the gate before harness teardown, even on failure.
			client.respond = func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
				if request.Operation == "mergePullRequest" {
					close(started)
					select {
					case <-release:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return pullRequestFixtureResponse(request)
			}
			a, p := h.app, h.app.project
			a.setPullRequestMergeMethod(p.pullRequestTabs.list[0], method)
			a.confirmPullRequestMerge(p.pullRequestTabs.list[0])
			a.mergePullRequest(p, p.pullRequestTabs.list[0])
			waitPullRequestSignal(t, started, "merge request start")
			a.confirmPullRequestMerge(p.pullRequestTabs.list[0])
			a.mergePullRequest(p, p.pullRequestTabs.list[0])
			if !p.pullRequestTabs.list[0].mergePending || p.pullRequestTabs.list[0].pullRequestMergeReady() || len(client.requests("mergePullRequest")) != 1 {
				t.Fatal("in-flight merge did not disable repeated merge")
			}
			unblock()
			h.await("post-merge list and detail", func() bool {
				return !p.pullRequestTabs.list[0].mergePending && a.pullRequests.loaded && p.pullRequestTabs.list[0].detail != nil && len(client.requests("getPullRequest")) == 1 && len(client.requests("listRepositoryInbox")) == 1
			})
			h.settleChain()
			calls := client.requests("mergePullRequest")
			if len(calls) != 1 || calls[0].MergeMethod != method || calls[0].PullNumber != 7 || calls[0].Repository.Owner != "fixture" {
				t.Fatalf("merge calls = %+v", calls)
			}
		})
	}
}

func waitPullRequestSignal(t *testing.T, signal <-chan struct{}, what string) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	select {
	case <-signal:
	case <-deadline.C:
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestPullRequestMergeFailureLogsAndKeepsDetail(t *testing.T) {
	for _, kind := range []string{"request-error", "not-merged", "invalid-response"} {
		t.Run(kind, func(t *testing.T) {
			h, client := newPullRequestHarness(t)
			logger := &opRecordingLog{}
			h.app.logSink = logger
			client.respond = func(_ context.Context, request core.GitHubRequest) (json.RawMessage, error) {
				if request.Operation != "mergePullRequest" {
					return pullRequestFixtureResponse(request)
				}
				switch kind {
				case "request-error":
					return nil, errors.New("fixture request failed")
				case "not-merged":
					return json.RawMessage(`{"merged":false,"message":"fixture conflict","sha":null}`), nil
				default:
					return json.RawMessage(`{`), nil
				}
			}
			h.app.confirmPullRequestMerge(h.app.project.pullRequestTabs.list[0])
			h.app.mergePullRequest(h.app.project, h.app.project.pullRequestTabs.list[0])
			h.await("merge failure", func() bool { return !h.app.project.pullRequestTabs.list[0].mergePending })
			pr := h.app.project.pullRequestTabs.list[0]
			if pr.detail == nil || pr.detail.Number != 7 || pr.detailErr == "" || len(logger.ops(operationFailedEvent)) != 1 {
				t.Fatalf("failed merge detail=%+v, error=%q, logs=%v", pr.detail, pr.detailErr, logger.ops(operationFailedEvent))
			}
			if len(client.requests("listRepositoryInbox")) != 0 {
				t.Fatal("failed merge presented a completed refresh")
			}
		})
	}
}

func TestPullRequestMergeCompletionPreservesOtherEditorTab(t *testing.T) {
	h, client := newPullRequestHarness(t)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	client.respond = func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
		if request.Operation == "mergePullRequest" {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return pullRequestFixtureResponse(request)
	}
	a, p := h.app, h.app.project
	first := p.pullRequestTabs.list[0]
	a.confirmPullRequestMerge(first)
	a.mergePullRequest(p, first)
	waitPullRequestSignal(t, started, "merge request start")
	a.selectPullRequest(p, 8)
	second := p.pullRequestTabs.list[1]
	h.await("second tab detail", func() bool { return second.detail != nil })
	unblock()
	h.await("merge completion", func() bool {
		return !first.mergePending && first.detail != nil && len(client.requests("listRepositoryInbox")) == 1
	})
	h.settleChain()
	if p.selectedPullRequestTab(p.docs.group) != second || second.detail.Number != 8 || len(client.requests("getPullRequest")) != 2 {
		t.Fatal("merging PR 7 replaced or focused PR 8's independent editor tab")
	}
}

func TestPullRequestFilesLoadOnlyWhenRequestedAndFiltersReachCore(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	a.showPullRequestTab(p, p.pullRequestTabs.list[0], pullRequestOverview)
	if len(client.requests("listPullRequestFiles")) != 0 {
		t.Fatal("overview eagerly read file patches")
	}
	a.showPullRequestTab(p, p.pullRequestTabs.list[0], pullRequestFiles)
	a.showPullRequestTab(p, p.pullRequestTabs.list[0], pullRequestFiles)
	h.await("PR files", func() bool { return p.pullRequestTabs.list[0].filesLoaded })
	if len(client.requests("listPullRequestFiles")) != 1 || len(p.pullRequestTabs.list[0].files) != 1 || p.pullRequestTabs.list[0].files[0].Path != "first.go" {
		t.Fatal("file tab did not load exactly one normalized file response")
	}
	for _, filter := range []string{"closed", "all", "open"} {
		a.setPullRequestFilter(p, filter)
		h.await("filtered list", func() bool { return a.pullRequests.loaded })
		operation := "listPullRequests"
		if filter == "open" {
			operation = "listRepositoryInbox"
		}
		calls := client.requests(operation)
		if len(calls) == 0 || calls[len(calls)-1].State != filter {
			t.Fatalf("filter %q was not sent unchanged to Core", filter)
		}
	}
}

// Sidebar cancellation is independent from an editor tab's review and merge.
func TestGitHubToolWindowHideCancelsOnlySidebarReads(t *testing.T) {
	h, client := newPullRequestHarness(t)
	a, p := h.app, h.app.project
	started, canceled := make(chan struct{}), make(chan struct{})
	var firstList sync.Once
	client.respond = func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
		block := false
		if request.Operation == "listRepositoryInbox" {
			firstList.Do(func() { block = true })
		}
		if block {
			close(started)
			<-ctx.Done() // The project-owned context is bounded by githubReadTimeout.
			close(canceled)
			return nil, ctx.Err()
		}
		return pullRequestFixtureResponse(request)
	}
	logger := &opRecordingLog{}
	a.logSink = logger
	a.prCreate = prCreateState{open: true, gen: 3}
	a.prCreate.title.SetText("Unsubmitted title")
	pr := p.pullRequestTabs.list[0]
	a.confirmPullRequestMerge(pr)
	a.loadPullRequests(p)
	waitPullRequestSignal(t, started, "list request start")
	a.reduceChrome(core.SetChromeOpen(itemGitHub, false))
	waitPullRequestSignal(t, canceled, "hidden list cancellation")
	if a.pullRequests.open || a.pullRequests.items != nil || a.pullRequests.repositoryList.rows != nil || pr.detail == nil || pr.mergeConfirm == nil {
		t.Fatal("hiding the sidebar discarded an independent PR tab or retained list data")
	}
	if !a.prCreate.open || a.prCreate.title.Text() != "Unsubmitted title" {
		t.Fatal("hiding GitHub discarded the unsubmitted create form")
	}
	h.settleChain()
	if !h.shows(pr.detail.Title) {
		t.Fatal("PR editor content disappeared with its sidebar")
	}
	a.openPullRequests(p)
	h.await("reopened list", func() bool { return a.pullRequests.loaded })
	h.settleChain()
	if len(p.pullRequestTabs.list) != 1 || len(client.requests("listRepositoryInbox")) != 2 || len(logger.ops(operationFailedEvent)) != 0 {
		t.Fatal("reopening did not replace canceled sidebar data without duplicating a tab")
	}
}

func TestPullRequestListRendersDuplicateExternalNumbers(t *testing.T) {
	h, client := newPullRequestHarness(t)
	client.respond = func(_ context.Context, request core.GitHubRequest) (json.RawMessage, error) {
		if request.Operation == "listPullRequests" {
			first, second := fixtureMergeablePullRequest(7), fixtureMergeablePullRequest(7)
			first.Title, second.Title = "First external row", "Repeated external row"
			return json.Marshal([]githubapi.PullRequest{first, second})
		}
		return pullRequestFixtureResponse(request)
	}
	h.app.setPullRequestFilter(h.app.project, "all")
	h.await("duplicate-number PR list", func() bool { return h.app.pullRequests.loaded })
	h.settleChain() // A dev-tag render panics if external values reuse a Viva row key.
	h.pageHit("First external row")
	h.pageHit("Repeated external row")
}

func TestPullRequestDraftResultCannotReplaceAnotherCreateForm(t *testing.T) {
	h, _ := newPullRequestHarness(t)
	a := h.app
	a.prCreate = prCreateState{open: true, gen: 1, generating: true}
	finish := a.finishPullRequestDraft(1, "old title", "old body", nil)
	a.closeCreatePullRequest()
	a.prCreate.open = true
	a.prCreate.title.SetText("new title")
	finish(a)
	if a.prCreate.title.Text() != "new title" || a.prCreate.body.Text() != "" {
		t.Fatal("stale AI draft replaced another create form")
	}
}

func TestPullRequestDetailShowsLabels(t *testing.T) {
	h, _ := newPullRequestHarness(t)
	a := h.app
	pr := a.project.pullRequestTabs.list[0]
	pr.detail.Labels = []githubapi.Label{{Name: "needs-review"}, {Name: "priority: high"}}
	a.invalidator.Invalidate()
	h.settleChain()
	if !h.shows("needs-review") || !h.shows("priority: high") {
		t.Fatal("PR detail header must show labels")
	}
}
