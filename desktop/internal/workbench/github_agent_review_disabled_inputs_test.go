package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type blockingReviewAgentCore struct {
	agentCore
	mu   sync.Mutex
	gate *blockingGate
	err  error
}

func (f *blockingReviewAgentCore) Execute(ctx context.Context, command string, payload, result any) error {
	if command == "agents.composerSuggest" {
		f.mu.Lock()
		gate, err := f.gate, f.err
		f.mu.Unlock()
		if gate != nil {
			if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
				return waitErr
			}
		}
		if err != nil {
			return err
		}
		answer := agents.ComposerSuggestResult{
			Source: "session",
			Items: []agents.ComposerSuggestion{{
				ComposerItem: agents.ComposerItem{
					Kind:        "skill",
					ID:          "review-skill",
					Name:        "review-pr",
					Description: "Inspect pull request diff",
					Source:      "User",
				},
				InsertText: "$review-pr ",
			}},
		}
		encoded, marshalErr := json.Marshal(answer)
		if marshalErr != nil {
			return marshalErr
		}
		return json.Unmarshal(encoded, result)
	}
	return f.agentCore.Execute(ctx, command, payload, result)
}

func pageHitsNamed(h *harness, label string) []gfx.Hit {
	var matched []gfx.Hit
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel {
			matched = append(matched, hit)
		}
	}
	return matched
}

func setupAgentReviewTab(t *testing.T, h *harness) (*pullRequestTab, *githubAgentReviewDraft, *agentConversation, *blockingReviewAgentCore) {
	t.Helper()
	if err := h.driver.Resize(1280, 960); err != nil {
		t.Fatal(err)
	}
	agentStub := &blockingReviewAgentCore{}
	h.app.agentKernel = agents.NewClient(agentStub)

	tr := agents.NewTranscript("review-session-1", "dev.lithe.test.agent", "Review Agent")
	tr.CanPrompt = true
	conv := &agentConversation{
		agent:      agents.CatalogAgent{PluginID: "dev.lithe.test.agent", AgentID: "reviewer", DisplayName: "Review Agent"},
		transcript: tr,
	}
	h.app.agentsView.conversations = []*agentConversation{conv}

	p := h.app.project
	pr := p.pullRequestTabs.list[0]
	headSHA := "abc123def456"
	pr.detail.HeadSHA = &headSHA
	pr.filesLoaded = true
	pr.tab = pullRequestAgentReview
	pr.agentReview = newGitHubAgentReview(h.app.language())
	pr.history = &githubReviewRead{
		repo:       *pr.repo,
		number:     pr.selected,
		generation: pr.detailGen,
		head:       headSHA,
		login:      h.app.githubAccountSnapshot().login,
		rows:       []string{"headSha=" + headSHA},
	}
	h.app.invalidator.Invalidate()
	h.settleChain()
	return pr, pr.agentReview, conv, agentStub
}

func TestGitHubAgentReviewDisabledInputsWhilePreferencesBusyAndLoading(t *testing.T) {
	h, client := newPullRequestHarnessIn(t, newTestRepository(t))
	a, p := h.app, h.app.project
	pr, d, conv, agentStub := setupAgentReviewTab(t, h)
	lang := a.language()

	promptLabel := i18n.Shared(lang, "desktop.github.agentReview.prompt")
	replyLabel := i18n.Shared(lang, "desktop.github.agentReview.reply")
	sessionLabel := i18n.Shared(lang, "desktop.github.agentReview.session")
	skillLabel := i18n.Shared(lang, "desktop.github.agentReview.skill")
	loadSkillsLabel := i18n.Shared(lang, "desktop.github.agentReview.loadSkills")
	saveLabel := i18n.Shared(lang, "desktop.github.agentReview.save")
	restoreLabel := i18n.Shared(lang, "desktop.github.agentReview.restore")
	stageLabel := i18n.Shared(lang, "desktop.github.agentReview.stage")
	busyText := i18n.Shared(lang, "desktop.github.agentReview.busy")
	retryLabel := i18n.Shared(lang, "desktop.github.agentReview.retry")

	// Load skills once so the skill selector is mounted alongside the session selector.
	h.clickNamed(loadSkillsLabel)
	h.await("review skills loaded", func() bool { return !d.loading && d.queried && len(d.skills) == 1 })
	h.settleChain()
	if h.pageHit(sessionLabel).Disabled || h.pageHit(skillLabel).Disabled {
		t.Fatal("session or skill select disabled while idle")
	}

	// Focus prompt and type a custom draft while idle.
	promptHit := h.pageHit(promptLabel)
	h.sendClick(center(promptHit.Bounds))
	if err := h.driver.SelectText(0, len([]rune(d.instructions().prompt.Text()))); err != nil {
		t.Fatalf("select prompt: %v", err)
	}
	if err := h.driver.Type("Saved prompt draft"); err != nil {
		t.Fatalf("type prompt: %v", err)
	}
	h.settle()
	if got := d.instructions().prompt.Text(); got != "Saved prompt draft" {
		t.Fatalf("prompt before save = %q, want %q", got, "Saved prompt draft")
	}
	replyWant := d.instructions().reply.Text()
	promptFocusID := h.driver.Snapshot().Focused
	if promptFocusID != h.pageHit(promptLabel).ID {
		t.Fatalf("focused = %v, want prompt %v", promptFocusID, h.pageHit(promptLabel).ID)
	}

	// 1) Pause preferences save on I/O gate (d.preferencesBusy == true).
	saveGate := newBlockingGate(t)
	defer saveGate.Release()
	var saveCalls atomic.Int32
	a.reviewPrefsIO = func(ctx context.Context, dir, path string, save bool, data []byte) ([]byte, error) {
		if save {
			saveCalls.Add(1)
			if err := saveGate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, err
			}
			return nil, atomicfile.Write(path, data, 0o600)
		}
		return os.ReadFile(path)
	}
	saveHits := pageHitsNamed(h, saveLabel)
	if len(saveHits) < 1 {
		t.Fatalf("missing %q button", saveLabel)
	}
	h.sendClick(center(saveHits[0].Bounds))
	saveGate.AwaitStarted(t, "reviewPreferences(save)")
	pumpBusyFrame(t, h)
	if !d.preferencesBusy {
		t.Fatal("review draft did not enter preferencesBusy while saving")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, promptLabel, promptFocusID, d.instructions().prompt.Text, "Saved prompt draft")
	assertClickedDisabledInputRejectsEdits(t, h, replyLabel, d.instructions().reply.Text, replyWant)
	for _, label := range []string{sessionLabel, skillLabel, loadSkillsLabel, stageLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while preferencesBusy, want true", label)
		}
	}
	for _, hit := range pageHitsNamed(h, saveLabel) {
		if !hit.Disabled {
			t.Fatalf("%q disabled = false while preferencesBusy, want true", saveLabel)
		}
	}
	for _, hit := range pageHitsNamed(h, restoreLabel) {
		if !hit.Disabled {
			t.Fatalf("%q disabled = false while preferencesBusy, want true", restoreLabel)
		}
	}
	if h.shows(busyText) {
		t.Fatalf("showed conversation busy text %q while preferencesBusy", busyText)
	}

	a.loadReviewSkills(p, pr, d)
	a.reviewPreferences(d, nil, false)
	if d.stage(conv, lang, pr) || conv.prompt != "" {
		t.Fatal("d.stage succeeded while preferencesBusy")
	}
	if d.loading || saveCalls.Load() != 1 {
		t.Fatalf("reentry during save mutated state: loading=%v saveCalls=%d", d.loading, saveCalls.Load())
	}

	saveGate.Release()
	h.await("review preferences saved", func() bool { return !d.preferencesBusy })
	h.settleChain()
	if got := d.notice; got != i18n.Shared(lang, "desktop.github.agentReview.saved") {
		t.Fatalf("notice after save = %q, want saved", got)
	}
	if h.pageHit(promptLabel).Disabled || h.pageHit(replyLabel).Disabled || h.pageHit(loadSkillsLabel).Disabled || h.pageHit(stageLabel).Disabled {
		t.Fatal("controls remained disabled after preferences save finished")
	}

	// 2) Edit prompt locally, then pause Restore on I/O gate and verify restore completes cleanly.
	h.sendClick(center(h.pageHit(promptLabel).Bounds))
	if err := h.driver.Type(" unsaved"); err != nil {
		t.Fatalf("edit prompt before restore: %v", err)
	}
	h.settle()
	if got := d.instructions().prompt.Text(); got != "Saved prompt draft unsaved" {
		t.Fatalf("prompt before restore = %q, want %q", got, "Saved prompt draft unsaved")
	}
	restoreFocusID := h.driver.Snapshot().Focused
	restoreGate := newBlockingGate(t)
	defer restoreGate.Release()
	a.reviewPrefsIO = func(ctx context.Context, dir, path string, save bool, data []byte) ([]byte, error) {
		if !save {
			if err := restoreGate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			return os.ReadFile(path)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		return nil, atomicfile.Write(path, data, 0o600)
	}
	restoreHits := pageHitsNamed(h, restoreLabel)
	if len(restoreHits) < 1 {
		t.Fatalf("missing %q button", restoreLabel)
	}
	h.sendClick(center(restoreHits[0].Bounds))
	restoreGate.AwaitStarted(t, "reviewPreferences(restore)")
	pumpBusyFrame(t, h)
	if !d.preferencesBusy {
		t.Fatal("review draft did not enter preferencesBusy while restoring")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, promptLabel, restoreFocusID, d.instructions().prompt.Text, "Saved prompt draft unsaved")
	for _, label := range []string{sessionLabel, skillLabel, loadSkillsLabel, stageLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while restoring preferences, want true", label)
		}
	}

	restoreGate.Release()
	h.await("review preferences restored", func() bool { return !d.preferencesBusy })
	h.settleChain()
	if got := d.notice; got != i18n.Shared(lang, "desktop.github.agentReview.restored") {
		t.Fatalf("notice after restore = %q, want restored", got)
	}
	if got := d.instructions().prompt.Text(); got != "Saved prompt draft" {
		t.Fatalf("prompt after restore = %q, want %q", got, "Saved prompt draft")
	}
	a.reviewPrefsIO = nil

	// 3) Pause Load skills (d.loading == true) and assert Save, Restore, and skill Select are disabled.
	skillGate := newBlockingGate(t)
	defer skillGate.Release()
	agentStub.mu.Lock()
	agentStub.gate = skillGate
	agentStub.mu.Unlock()
	h.sendClick(center(h.pageHit(loadSkillsLabel).Bounds))
	skillGate.AwaitStarted(t, "ComposerSuggest")
	pumpBusyFrame(t, h)
	if !d.loading {
		t.Fatal("review draft did not enter loading while loading skills")
	}
	if !h.shows(i18n.Shared(lang, "desktop.github.loading")) {
		t.Fatal("expected loading indicator while loading skills")
	}
	if !h.pageHit(loadSkillsLabel).Disabled {
		t.Fatalf("%q disabled = false while loading skills, want true", loadSkillsLabel)
	}
	if _, shown := h.findPageHit(skillLabel); shown {
		t.Fatalf("%q select should be replaced by loading indicator while loading skills", skillLabel)
	}
	for _, hit := range pageHitsNamed(h, saveLabel) {
		if !hit.Disabled {
			t.Fatalf("%q disabled = false while loading skills, want true", saveLabel)
		}
	}
	for _, hit := range pageHitsNamed(h, restoreLabel) {
		if !hit.Disabled {
			t.Fatalf("%q disabled = false while loading skills, want true", restoreLabel)
		}
	}
	a.reviewPreferences(d, nil, false)
	if d.preferencesBusy {
		t.Fatal("reviewPreferences(restore) started while d.loading is true")
	}

	agentStub.mu.Lock()
	agentStub.gate = nil
	agentStub.mu.Unlock()
	skillGate.Release()
	h.await("review skills reload finished", func() bool { return !d.loading })
	h.settleChain()

	// 4) With failed review history and merge in flight (pr.mergePending == true), Retry must be disabled.
	mergeGate := newBlockingGate(t)
	defer mergeGate.Release()
	client.respond = func(ctx context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation == "mergePullRequest" {
			if err := mergeGate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			return nil, errors.New("merge blocked")
		}
		return pullRequestFixtureResponse(req)
	}
	pr.history.failed = true
	a.confirmPullRequestMerge(pr)
	a.mergePullRequest(p, pr)
	mergeGate.AwaitStarted(t, "mergePullRequest")
	pumpBusyFrame(t, h)
	if !pr.mergePending {
		t.Fatal("PR tab did not enter mergePending")
	}
	retryHit := h.pageHit(retryLabel)
	if !retryHit.Disabled {
		t.Fatalf("%q disabled = false while mergePending, want true", retryLabel)
	}
	beforeGets := len(client.requests("getPullRequest"))
	h.sendClick(center(retryHit.Bounds))
	pumpBusyFrame(t, h)
	if len(client.requests("getPullRequest")) != beforeGets || !pr.mergePending {
		t.Fatal("Retry during mergePending triggered reload or cleared mergePending")
	}
	mergeGate.Release()
	h.await("merge finished", func() bool { return !pr.mergePending })
	h.settleChain()
	if h.pageHit(retryLabel).Disabled {
		t.Fatalf("%q remained disabled after mergePending cleared", retryLabel)
	}
}

func TestGitHubPullRequestToolbarAndCheckoutGuardsWhileBusy(t *testing.T) {
	h, client := newPullRequestHarnessIn(t, newTestRepository(t))
	a, p := h.app, h.app.project
	pr := p.pullRequestTabs.list[0]
	lang := a.language()

	removeRepoLabel := i18n.Shared(lang, "desktop.github.repository.remove")
	filterLabel := i18n.Shared(lang, "desktop.github.filter.label")
	confirmCheckoutLabel := i18n.Shared(lang, "desktop.github.confirmCheckout")
	reviewCheckoutLabel := i18n.Shared(lang, "desktop.github.reviewCheckout")
	mergeMethodLabel := i18n.Shared(lang, "desktop.github.merge.method")
	refreshLabel := i18n.Shared(lang, "desktop.github.refresh")
	mergeBusyLabel := i18n.Shared(lang, "desktop.github.merge.busy")

	// 1) While pr.restoring is true with a registered non-origin repository selected, remove and filter stay locked.
	registered := core.GitHubRepo{Owner: "other", Name: "repo"}
	a.pullRequests.repositories = githubRepositories{
		Registered: []core.GitHubRepo{registered},
		Selected:   registered,
	}
	a.pullRequests.restoring = true
	pumpBusyFrame(t, h)

	if !h.pageHit(removeRepoLabel).Disabled {
		t.Fatalf("%q disabled = false while pr.restoring, want true", removeRepoLabel)
	}
	if !h.pageHit(filterLabel).Disabled {
		t.Fatalf("%q disabled = false while pr.restoring, want true", filterLabel)
	}
	a.setPullRequestFilter(p, "closed")
	a.changeGitHubRepository(p, registered, true)
	if a.pullRequests.filter != "open" || len(a.pullRequests.repositories.Registered) != 1 {
		t.Fatalf("toolbar mutated state while restoring: filter=%q registered=%d", a.pullRequests.filter, len(a.pullRequests.repositories.Registered))
	}

	// Restore origin selection and idle state.
	a.pullRequests.restoring = false
	a.pullRequests.repositories = githubRepositories{}
	pumpBusyFrame(t, h)
	if h.pageHit(filterLabel).Disabled {
		t.Fatalf("%q remained disabled after restoring cleared", filterLabel)
	}

	// 2) With checkout preview ready and pr.busy set, mergeMethod must stay locked.
	pr.busy = true
	pumpBusyFrame(t, h)
	if !h.pageHit(mergeMethodLabel).Disabled {
		t.Fatalf("%q disabled = false while pr.busy, want true", mergeMethodLabel)
	}
	a.setPullRequestMergeMethod(pr, "rebase")
	if pr.mergeMethod != "squash" {
		t.Fatalf("pr.busy guard failed on mergeMethod: got %q, want squash", pr.mergeMethod)
	}
	pr.busy = false
	pumpBusyFrame(t, h)
	if h.pageHit(mergeMethodLabel).Disabled {
		t.Fatalf("%q remained disabled after pr.busy cleared", mergeMethodLabel)
	}

	// 3) With checkout preview ready and merge in flight, checkout, method, and refresh stay locked.
	pr.preview = &core.PullRequestCheckoutPreview{
		Plan: core.GitHubCheckoutPlan{Branch: "pr/7-topic", Allowed: true},
	}
	mergeGate := newBlockingGate(t)
	defer mergeGate.Release()
	client.respond = func(ctx context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation == "mergePullRequest" {
			if err := mergeGate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			return nil, errors.New("merge refused")
		}
		return pullRequestFixtureResponse(req)
	}
	a.confirmPullRequestMerge(pr)
	a.mergePullRequest(p, pr)
	mergeGate.AwaitStarted(t, "mergePullRequest")
	pumpBusyFrame(t, h)
	if !pr.mergePending {
		t.Fatal("PR did not enter mergePending")
	}

	for _, label := range []string{confirmCheckoutLabel, reviewCheckoutLabel, mergeMethodLabel, refreshLabel, mergeBusyLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while mergePending, want true", label)
		}
	}
	a.checkoutPullRequest(p, pr)
	a.previewPullRequestCheckout(p, pr)
	a.setPullRequestMergeMethod(pr, "rebase")
	if pr.busy || pr.mergeMethod != "squash" {
		t.Fatalf("mergePending guards failed: busy=%v method=%q, want busy=false method=squash", pr.busy, pr.mergeMethod)
	}

	mergeGate.Release()
	h.await("merge cleared after error", func() bool { return !pr.mergePending })
	h.settleChain()
	for _, label := range []string{confirmCheckoutLabel, reviewCheckoutLabel, mergeMethodLabel, refreshLabel} {
		if h.pageHit(label).Disabled {
			t.Fatalf("%q remained disabled after mergePending cleared", label)
		}
	}
}

func TestGitHubIssueReplyDisabledInputsWhilePending(t *testing.T) {
	h, client := newPullRequestHarnessIn(t, newTestRepository(t))
	if err := h.driver.Resize(1280, 960); err != nil {
		t.Fatal(err)
	}
	a, p := h.app, h.app.project
	tab := showFixtureIssue(h, p.pullRequestTabs.list[0])
	h.app.invalidator.Invalidate()
	h.settleChain()
	lang := a.language()

	replyLabel := i18n.Shared(lang, "desktop.github.reply")
	previewLabel := i18n.Shared(lang, "desktop.github.markdown.preview")
	editLabel := i18n.Shared(lang, "desktop.github.markdown.edit")
	sendLabel := i18n.Shared(lang, "desktop.github.issue.send")
	refreshLabel := i18n.Shared(lang, "desktop.github.refresh")
	moreLabel := i18n.Shared(lang, "desktop.github.issue.more")

	replyHit := h.pageHit(replyLabel)
	if replyHit.Disabled {
		t.Fatal("issue reply editor disabled while idle")
	}
	h.sendClick(center(replyHit.Bounds))
	if err := h.driver.Type("Issue reply draft"); err != nil {
		t.Fatalf("type issue reply: %v", err)
	}
	h.settle()
	if got := tab.replyField.Text(); got != "Issue reply draft" {
		t.Fatalf("issue reply before pending = %q, want %q", got, "Issue reply draft")
	}
	focusID := h.driver.Snapshot().Focused
	if focusID != h.pageHit(replyLabel).ID {
		t.Fatalf("focused = %v, want issue reply %v", focusID, h.pageHit(replyLabel).ID)
	}

	gate := newBlockingGate(t)
	defer gate.Release()
	client.respond = func(ctx context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation == "createIssueComment" {
			if err := gate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			return nil, errors.New("comment blocked")
		}
		return issueFixtureResponse(req)
	}

	a.postIssueComment(p, tab)
	gate.AwaitStarted(t, "createIssueComment")
	pumpBusyFrame(t, h)
	if !tab.replyPending {
		t.Fatal("issue tab did not enter replyPending")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, replyLabel, focusID, tab.replyField.Text, "Issue reply draft")
	for _, label := range []string{previewLabel, sendLabel, refreshLabel, moreLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while replyPending, want true", label)
		}
	}
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	a.postIssueComment(p, tab)
	a.loadIssuePage(p, tab, 2)
	if got := gate.calls.Load(); got != 1 || len(client.requests("listIssueComments")) != 0 {
		t.Fatalf("reentry while replyPending: commentCalls=%d listCalls=%d", got, len(client.requests("listIssueComments")))
	}

	gate.Release()
	h.await("issue reply finished", func() bool { return !tab.replyPending })
	h.settleChain()
	if tab.detailErr == "" || tab.replyField.Text() != "Issue reply draft" {
		t.Fatalf("expected error and retained draft after failure: err=%q text=%q", tab.detailErr, tab.replyField.Text())
	}
	recovered := h.pageHit(replyLabel)
	if recovered.Disabled {
		t.Fatal("issue reply editor remained disabled after failure")
	}
	h.sendClick(center(recovered.Bounds))
	if err := h.driver.Type(" fixed"); err != nil {
		t.Fatalf("type after recovery: %v", err)
	}
	h.settle()
	if got := tab.replyField.Text(); got != "Issue reply draft fixed" {
		t.Fatalf("issue reply after recovery = %q, want %q", got, "Issue reply draft fixed")
	}
	h.sendClick(center(h.pageHit(previewLabel).Bounds))
	h.settle()
	if tab.replyMarkdown.editing || !h.showsControl(editLabel) {
		t.Fatal("markdown preview toggle did not recover after replyPending cleared")
	}
}

func focusNamedByTab(t *testing.T, h *harness, name string) {
	t.Helper()
	var seen []string
	for range 80 {
		cur := h.focusedName()
		if cur == name {
			return
		}
		if len(seen) == 0 || seen[len(seen)-1] != cur {
			seen = append(seen, cur)
		}
		h.key(gfx.KeyTab)
	}
	t.Fatalf("Tab did not focus %q (seen=%q)", name, seen)
}

func TestGitHubSelectKeyboardSelectionApplies(t *testing.T) {
	t.Run("filter-select", func(t *testing.T) {
		h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
		if err := h.driver.Resize(1280, 960); err != nil {
			t.Fatal(err)
		}
		h.app.invalidator.Invalidate()
		h.settleChain()

		lang := h.app.language()
		filterLabel := i18n.Shared(lang, "desktop.github.filter.label")
		if got := h.app.pullRequests.filter; got != "open" {
			t.Fatalf("initial filter = %q, want open", got)
		}
		focusNamedByTab(t, h, filterLabel)
		h.key(gfx.KeyEnter)
		h.key(gfx.KeyDown)
		h.key(gfx.KeyEnter)
		h.settleChain()
		if got := h.app.pullRequests.filter; got != "closed" {
			t.Fatalf("keyboard selection in filter select = %q, want closed", got)
		}
	})

	t.Run("skill-select", func(t *testing.T) {
		h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
		_, d, _, _ := setupAgentReviewTab(t, h)
		lang := h.app.language()
		loadSkillsLabel := i18n.Shared(lang, "desktop.github.agentReview.loadSkills")
		skillLabel := i18n.Shared(lang, "desktop.github.agentReview.skill")

		h.clickNamed(loadSkillsLabel)
		h.await("review skills loaded", func() bool { return !d.loading && d.queried && len(d.skills) == 1 })
		h.settleChain()
		if d.skill != nil {
			t.Fatalf("initial skill = %+v, want nil", d.skill)
		}
		focusNamedByTab(t, h, skillLabel)
		h.key(gfx.KeyEnter)
		h.key(gfx.KeyDown)
		h.key(gfx.KeyEnter)
		h.settleChain()
		if d.skill == nil || d.skill.Name != "review-pr" {
			t.Fatalf("keyboard selection in skill select was dropped: d.skill=%+v, want review-pr", d.skill)
		}
	})

	t.Run("session-select", func(t *testing.T) {
		h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
		_, d, _, _ := setupAgentReviewTab(t, h)
		tr2 := agents.NewTranscript("review-session-2", "dev.lithe.test.agent", "Review Agent")
		tr2.CanPrompt = true
		conv2 := &agentConversation{
			agent:      agents.CatalogAgent{PluginID: "dev.lithe.test.agent", AgentID: "reviewer-2", DisplayName: "Review Agent Two"},
			transcript: tr2,
		}
		h.app.agentsView.conversations = append(h.app.agentsView.conversations, conv2)
		h.app.invalidator.Invalidate()
		h.settleChain()

		lang := h.app.language()
		sessionLabel := i18n.Shared(lang, "desktop.github.agentReview.session")
		if d.session != "review-session-1" {
			t.Fatalf("initial session = %q, want review-session-1", d.session)
		}
		focusNamedByTab(t, h, sessionLabel)
		h.key(gfx.KeyEnter)
		h.key(gfx.KeyDown)
		h.key(gfx.KeyEnter)
		h.settleChain()
		if d.session != "review-session-2" {
			t.Fatalf("keyboard selection in session select was dropped: d.session=%q, want review-session-2", d.session)
		}
	})

	t.Run("model-select", func(t *testing.T) {
		h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
		_, _, conv, agentStub := setupAgentReviewTab(t, h)
		modelOpt := agents.ConfigOption{
			ID:           "model",
			Name:         "Model",
			Category:     "model",
			CurrentValue: "alpha",
			Options: []agents.ConfigValue{
				{Value: "alpha", Name: "Alpha"},
				{Value: "beta", Name: "Beta"},
			},
		}
		conv.transcript.ConfigOptions = []agents.ConfigOption{modelOpt}
		h.app.invalidator.Invalidate()
		h.settleChain()

		modelLabel := agentSettingHeading(h.app.language(), &modelOpt)
		focusNamedByTab(t, h, modelLabel)
		h.key(gfx.KeyEnter)
		h.key(gfx.KeyDown)
		h.key(gfx.KeyEnter)
		h.settleChain()
		if conv.picks["model"] != "beta" || agentStub.count("agents.setConfigOption") != 1 {
			t.Fatalf("keyboard selection in model select was dropped: pick=%q calls=%d, want beta/1", conv.picks["model"], agentStub.count("agents.setConfigOption"))
		}
	})

	t.Run("merge-method-select", func(t *testing.T) {
		h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
		if err := h.driver.Resize(1280, 960); err != nil {
			t.Fatal(err)
		}
		h.app.invalidator.Invalidate()
		h.settleChain()

		pr := h.app.project.pullRequestTabs.list[0]
		if pr.mergeMethod != "squash" {
			t.Fatalf("initial mergeMethod = %q, want squash", pr.mergeMethod)
		}
		mergeMethodLabel := i18n.Shared(h.app.language(), "desktop.github.merge.method")
		focusNamedByTab(t, h, mergeMethodLabel)
		h.key(gfx.KeyEnter)
		h.key(gfx.KeyDown)
		h.key(gfx.KeyEnter)
		h.settleChain()
		if pr.mergeMethod != "rebase" {
			t.Fatalf("keyboard selection in mergeMethod select was dropped: got %q, want rebase", pr.mergeMethod)
		}
	})

	t.Run("create-base-select", func(t *testing.T) {
		state := newCreatePRDisabledHarness(t)
		h := state.h
		cr := &h.app.prCreate
		cr.branches = []string{"main", "release"}
		cr.base = "main"
		h.app.invalidator.Invalidate()
		h.settleChain()

		baseLabel := i18n.Shared(h.app.language(), "desktop.github.create.base")
		focusNamedByTab(t, h, baseLabel)
		h.key(gfx.KeyEnter)
		h.key(gfx.KeyDown)
		h.key(gfx.KeyEnter)
		h.settleChain()
		if cr.base != "release" {
			t.Fatalf("keyboard selection in create base select was dropped: got %q, want release", cr.base)
		}
	})
}

func TestGitHubAgentReviewPreferencesBusyLocksModelRetryAndSession(t *testing.T) {
	h, client := newPullRequestHarnessIn(t, newTestRepository(t))
	a := h.app
	pr, d, conv, _ := setupAgentReviewTab(t, h)
	lang := a.language()

	modelOpt := agents.ConfigOption{
		ID:           "model",
		Name:         "Model",
		Category:     "model",
		CurrentValue: "alpha",
		Options: []agents.ConfigValue{
			{Value: "alpha", Name: "Alpha"},
			{Value: "beta", Name: "Beta"},
		},
	}
	conv.transcript.ConfigOptions = []agents.ConfigOption{modelOpt}
	pr.history.failed = true
	h.app.invalidator.Invalidate()
	h.settleChain()

	modelLabel := agentSettingHeading(lang, &modelOpt)
	retryLabel := i18n.Shared(lang, "desktop.github.agentReview.retry")
	saveLabel := i18n.Shared(lang, "desktop.github.agentReview.save")
	if h.pageHit(modelLabel).Disabled || h.pageHit(retryLabel).Disabled {
		t.Fatal("model select or retry button disabled while idle")
	}

	gate := newBlockingGate(t)
	defer gate.Release()
	a.reviewPrefsIO = func(ctx context.Context, _, _ string, save bool, _ []byte) ([]byte, error) {
		if save {
			if err := gate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			return nil, errors.New("save aborted")
		}
		return nil, os.ErrNotExist
	}
	saveHits := pageHitsNamed(h, saveLabel)
	h.sendClick(center(saveHits[0].Bounds))
	gate.AwaitStarted(t, "reviewPreferences(save)")
	pumpBusyFrame(t, h)

	if d.notice != i18n.Shared(lang, "desktop.github.agentReview.saving") {
		t.Fatalf("saving preferences notice = %q, want saving notice", d.notice)
	}
	if !h.pageHit(modelLabel).Disabled {
		t.Fatalf("%q disabled = false while preferencesBusy, want true", modelLabel)
	}
	if !h.pageHit(retryLabel).Disabled {
		t.Fatalf("%q disabled = false while preferencesBusy, want true", retryLabel)
	}
	beforeGets := len(client.requests("getPullRequest"))
	h.sendClick(center(h.pageHit(retryLabel).Bounds))
	pumpBusyFrame(t, h)
	if len(client.requests("getPullRequest")) != beforeGets {
		t.Fatal("Retry triggered loadPullRequestDetail while preferencesBusy")
	}

	// If the active session exits while preferencesBusy, drawReviewTarget must not
	// mutate d.session or dereference a nil conversation until preferencesBusy clears.
	tr2 := agents.NewTranscript("review-session-2", "dev.lithe.test.agent", "Review Agent")
	tr2.CanPrompt = true
	a.agentsView.conversations = append(a.agentsView.conversations, &agentConversation{
		agent:      agents.CatalogAgent{PluginID: "dev.lithe.test.agent", AgentID: "reviewer-2", DisplayName: "Review Agent Two"},
		transcript: tr2,
	})
	conv.transcript.Exit = &agents.Exit{Reason: "exited"}
	pumpBusyFrame(t, h)
	if d.session != "review-session-1" {
		t.Fatalf("drawReviewTarget switched session while preferencesBusy: got %q, want review-session-1", d.session)
	}

	gate.Release()
	h.await("save finished", func() bool { return !d.preferencesBusy })
	h.settleChain()
	if d.session != "review-session-2" {
		t.Fatalf("drawReviewTarget did not switch to live session after preferencesBusy cleared: got %q, want review-session-2", d.session)
	}
	if h.pageHit(retryLabel).Disabled {
		t.Fatalf("%q remained disabled after preferencesBusy cleared", retryLabel)
	}
}

func TestGitHubAgentReviewStaleRestorePreservesNotice(t *testing.T) {
	t.Run("session-changed-preserves-notice", func(t *testing.T) {
		h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
		a := h.app
		_, d, _, _ := setupAgentReviewTab(t, h)
		saved, err := json.Marshal(githubReviewPreferences{
			InitialPrompt: "Restored initial",
			RepeatPrompt:  "Restored repeat",
		})
		if err != nil {
			t.Fatal(err)
		}
		gate := newBlockingGate(t)
		defer gate.Release()
		a.reviewPrefsIO = func(ctx context.Context, _, _ string, save bool, _ []byte) ([]byte, error) {
			if err := gate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			return saved, nil
		}
		beforePrompt := d.instructions().prompt.Text()
		a.reviewPreferences(d, nil, false)
		gate.AwaitStarted(t, "reviewPreferences(restore)")
		if d.notice != i18n.Shared(a.language(), "desktop.github.agentReview.restoring") {
			t.Fatalf("restoring preferences notice = %q, want restoring notice", d.notice)
		}
		d.selectSession("other-session")
		d.notice = "current session notice"
		gate.Release()
		h.await("restore settled", func() bool { return !d.preferencesBusy })
		if d.notice != "current session notice" {
			t.Fatalf("stale restore overwrote notice: got %q, want %q", d.notice, "current session notice")
		}
		if d.instructions().prompt.Text() != beforePrompt {
			t.Fatalf("stale restore overwrote prompt: got %q, want %q", d.instructions().prompt.Text(), beforePrompt)
		}
	})

	t.Run("draft-edited-clears-loading-notice", func(t *testing.T) {
		h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
		a := h.app
		_, d, _, _ := setupAgentReviewTab(t, h)
		saved, err := json.Marshal(githubReviewPreferences{
			InitialPrompt: "Restored initial",
			RepeatPrompt:  "Restored repeat",
		})
		if err != nil {
			t.Fatal(err)
		}
		gate := newBlockingGate(t)
		defer gate.Release()
		a.reviewPrefsIO = func(ctx context.Context, _, _ string, save bool, _ []byte) ([]byte, error) {
			if err := gate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			return saved, nil
		}
		a.reviewPreferences(d, nil, false)
		gate.AwaitStarted(t, "reviewPreferences(restore)")
		d.instructions().prompt.SetText("edited while restoring")
		gate.Release()
		h.await("restore settled", func() bool { return !d.preferencesBusy })
		if d.notice != "" {
			t.Fatalf("stale restore left notice %q, want empty", d.notice)
		}
		if d.instructions().prompt.Text() != "edited while restoring" {
			t.Fatalf("stale restore overwrote edited prompt: got %q", d.instructions().prompt.Text())
		}
	})

	t.Run("session-changed-error-preserves-notice", func(t *testing.T) {
		h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
		a := h.app
		_, d, _, _ := setupAgentReviewTab(t, h)
		gate := newBlockingGate(t)
		defer gate.Release()
		a.reviewPrefsIO = func(ctx context.Context, _, _ string, save bool, _ []byte) ([]byte, error) {
			if err := gate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			return nil, errors.New("read failed")
		}
		a.reviewPreferences(d, nil, false)
		gate.AwaitStarted(t, "reviewPreferences(restore)")
		d.selectSession("other-session")
		d.notice = "current session notice"
		gate.Release()
		h.await("restore settled", func() bool { return !d.preferencesBusy })
		if d.notice != "current session notice" {
			t.Fatalf("stale restore error overwrote notice: got %q, want %q", d.notice, "current session notice")
		}
	})
}

func TestGitHubPullRequestToolbarTransitionGuards(t *testing.T) {
	h, client := newPullRequestHarnessIn(t, newTestRepository(t))
	a, p := h.app, h.app.project

	// refreshPullRequests must not reload behind the open PR creation form.
	a.prCreate.open = true
	beforeInbox := len(client.requests("listRepositoryInbox"))
	beforeDetail := len(client.requests("getPullRequest"))
	a.refreshPullRequests(p)
	h.settleChain()
	if len(client.requests("listRepositoryInbox")) != beforeInbox || len(client.requests("getPullRequest")) != beforeDetail {
		t.Fatalf("refreshPullRequests issued requests while prCreate.open: inbox=%d detail=%d",
			len(client.requests("listRepositoryInbox"))-beforeInbox,
			len(client.requests("getPullRequest"))-beforeDetail)
	}
	a.prCreate.open = false

	// selectPullRequest must not record a performed action when guarded out.
	savedRepo := a.pullRequests.repo
	a.pullRequests.repo = nil
	beforeOp := a.op
	a.selectPullRequest(p, 7)
	if a.op != beforeOp {
		t.Fatalf("selectPullRequest recorded performed action %q when repo was nil", a.op.trigger)
	}
	a.pullRequests.repo = savedRepo
}
