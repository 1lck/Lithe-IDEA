package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type pullRequestPreviewCall struct {
	root    string
	number  uint64
	headRef string
	repo    *core.GitHubRepo
}

type pullRequestCheckoutCall struct {
	root     string
	number   uint64
	headRef  string
	reviewed core.PullRequestCheckoutPreview
	repo     *core.GitHubRepo
}

type pullRequestCheckoutKernel struct {
	*testKernel
	mu        sync.Mutex
	previews  []pullRequestPreviewCall
	checkouts []pullRequestCheckoutCall
	onPreview func(ctx context.Context, root string, number uint64, headRef string, repo *core.GitHubRepo) (core.PullRequestCheckoutPreview, error)
	onApply   func(ctx context.Context, root string, number uint64, headRef string, reviewed core.PullRequestCheckoutPreview, repo *core.GitHubRepo) error
}

func (k *pullRequestCheckoutKernel) GitPullRequestCheckoutPreview(ctx context.Context, root string, number uint64, headRef string, repo *core.GitHubRepo) (core.PullRequestCheckoutPreview, error) {
	var copiedRepo *core.GitHubRepo
	if repo != nil {
		copyVal := *repo
		copiedRepo = &copyVal
	}
	k.mu.Lock()
	k.previews = append(k.previews, pullRequestPreviewCall{root: root, number: number, headRef: headRef, repo: copiedRepo})
	fn := k.onPreview
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root, number, headRef, copiedRepo)
	}
	branch := "refs/heads/main"
	return core.PullRequestCheckoutPreview{
		Plan: core.GitHubCheckoutPlan{
			Allowed: true,
			Branch:  "pr/7-topic",
			Actions: []string{"fetchPullRequest", "createBranch"},
		},
		Head:              "0123456789abcdef0123456789abcdef01234567",
		CurrentBranch:     &branch,
		OriginFingerprint: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}, nil
}

func (k *pullRequestCheckoutKernel) GitPullRequestCheckout(ctx context.Context, root string, number uint64, headRef string, reviewed core.PullRequestCheckoutPreview, repo *core.GitHubRepo) error {
	var copiedRepo *core.GitHubRepo
	if repo != nil {
		copyVal := *repo
		copiedRepo = &copyVal
	}
	k.mu.Lock()
	k.checkouts = append(k.checkouts, pullRequestCheckoutCall{
		root:     root,
		number:   number,
		headRef:  headRef,
		reviewed: reviewed,
		repo:     copiedRepo,
	})
	fn := k.onApply
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root, number, headRef, reviewed, copiedRepo)
	}
	return nil
}

func (k *pullRequestCheckoutKernel) previewCalls() []pullRequestPreviewCall {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([]pullRequestPreviewCall, len(k.previews))
	copy(out, k.previews)
	return out
}

func (k *pullRequestCheckoutKernel) checkoutCalls() []pullRequestCheckoutCall {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([]pullRequestCheckoutCall, len(k.checkouts))
	copy(out, k.checkouts)
	return out
}

func newPullRequestHarnessWithKernel(t *testing.T, root string, kernel Kernel) (*harness, *pullRequestClientStub) {
	t.Helper()
	h := newHarness(t, kernel)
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
	installFixturePullRequestTab(h, &pullRequestTab{
		open: true, root: p.root, repo: h.app.pullRequests.repo, selected: 7,
		tab: pullRequestOverview, detail: &detail, detailGen: 1, mergeMethod: "squash",
		descriptionText: newPullRequestMarkdown(detail.Body),
	})
	h.app.layout.bottom = 600
	h.app.reduceChrome(core.SetChromeOpen(itemGitHub, true))
	h.app.invalidator.Invalidate()
	h.settleChain()
	return h, client
}

func TestPullRequestCheckoutPreviewCancelAndConfirm(t *testing.T) {
	kernel := &pullRequestCheckoutKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h, _ := newPullRequestHarnessWithKernel(t, t.TempDir(), kernel)
	a, p := h.app, h.app.project
	pr := p.pullRequestTabs.list[0]
	lang := a.language()
	logger := &opRecordingLog{}
	a.logSink = logger

	confirmLabel := i18n.Shared(lang, "desktop.github.confirmCheckout")
	checkedOutHint := i18n.Shared(lang, "desktop.github.checkedOutHint")
	branchText := i18n.SharedFormat(lang, "desktop.github.checkoutBranch", map[string]string{"branch": "pr/7-topic"})

	if pr.preview != nil || pr.checkoutOK || h.showsControl(confirmLabel) || h.shows(checkedOutHint) {
		t.Fatal("PR tab started with an active checkout preview or completed state")
	}

	h.clickShared("desktop.github.reviewCheckout")
	h.await("checkout preview", func() bool { return pr.preview != nil && !pr.busy })
	h.settleChain()

	previews := kernel.previewCalls()
	if len(previews) != 1 || previews[0].root != pr.root || previews[0].number != 7 || previews[0].headRef != "topic" ||
		previews[0].repo == nil || *previews[0].repo != (core.GitHubRepo{Owner: "fixture", Name: "workspace"}) {
		t.Fatalf("preview calls = %+v, want single call for PR #7", previews)
	}
	if len(kernel.checkoutCalls()) != 0 {
		t.Fatal("previewing checkout executed git.pullRequestCheckout")
	}
	if !h.shows(branchText) || !h.showsControl(confirmLabel) {
		t.Fatalf("checkout preview did not render branch %q and confirm button", branchText)
	}

	// Refreshing/canceling without confirmation discards the preview without touching the repository.
	h.clickShared("desktop.github.refresh")
	h.await("reloaded detail clears preview", func() bool { return pr.detail != nil && pr.preview == nil })
	h.settleChain()
	if pr.checkoutOK || len(kernel.checkoutCalls()) != 0 || h.showsControl(confirmLabel) {
		t.Fatal("dismissing checkout preview ran checkout or left confirm button visible")
	}

	// Re-preview and confirm checkout.
	h.clickShared("desktop.github.reviewCheckout")
	h.await("re-opened checkout preview", func() bool { return pr.preview != nil && !pr.busy })
	h.settleChain()
	wantPreview := *pr.preview

	h.clickShared("desktop.github.confirmCheckout")
	h.await("checkout completion", func() bool { return pr.checkoutOK && !pr.busy })
	h.settleChain()

	checkouts := kernel.checkoutCalls()
	if len(checkouts) != 1 {
		t.Fatalf("checkout calls = %d, want 1", len(checkouts))
	}
	gotCall := checkouts[0]
	if gotCall.root != pr.root || gotCall.number != 7 || gotCall.headRef != "topic" ||
		gotCall.reviewed.Head != wantPreview.Head ||
		gotCall.reviewed.OriginFingerprint != wantPreview.OriginFingerprint ||
		gotCall.repo == nil || *gotCall.repo != (core.GitHubRepo{Owner: "fixture", Name: "workspace"}) {
		t.Fatalf("checkout call = %+v, want reviewed preview %+v", gotCall, wantPreview)
	}
	if pr.preview != nil || !pr.checkoutOK || !h.shows(checkedOutHint) || h.showsControl(confirmLabel) {
		t.Fatalf("post-checkout UI state invalid: preview=%v checkoutOK=%v", pr.preview, pr.checkoutOK)
	}
	wantToast := i18n.SharedFormat(lang, "desktop.github.checkedOut", map[string]string{"branch": "pr/7-topic"})
	if !h.notified(wantToast) {
		t.Fatalf("missing success notification %q", wantToast)
	}
	if len(logger.ops(operationFailedEvent)) != 0 {
		t.Fatalf("unexpected failed operation logs: %v", logger.ops(operationFailedEvent))
	}
}

func TestPullRequestCheckoutConflictAndErrorHandling(t *testing.T) {
	t.Run("preview-plan-not-allowed", func(t *testing.T) {
		conflict := "branchExists"
		kernel := &pullRequestCheckoutKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onPreview: func(context.Context, string, uint64, string, *core.GitHubRepo) (core.PullRequestCheckoutPreview, error) {
				return core.PullRequestCheckoutPreview{
					Plan: core.GitHubCheckoutPlan{
						Allowed:  false,
						Branch:   "pr/7-topic",
						Conflict: &conflict,
					},
				}, nil
			},
		}
		h, _ := newPullRequestHarnessWithKernel(t, t.TempDir(), kernel)
		a, p := h.app, h.app.project
		pr := p.pullRequestTabs.list[0]
		lang := a.language()

		h.clickShared("desktop.github.reviewCheckout")
		h.await("conflict preview", func() bool { return pr.preview != nil && !pr.busy })
		h.settleChain()

		if !h.shows(i18n.SharedFormat(lang, "desktop.github.checkoutBranch", map[string]string{"branch": "pr/7-topic"})) {
			t.Fatal("disallowed plan hid branch name")
		}
		if !h.showsWrapped(i18n.Shared(lang, "desktop.github.branchExists")) {
			t.Fatal("disallowed plan did not render branchExists warning")
		}
		if h.showsControl(i18n.Shared(lang, "desktop.github.confirmCheckout")) {
			t.Fatal("disallowed plan still offered confirm button")
		}
		a.checkoutPullRequest(p, pr)
		if pr.busy || len(kernel.checkoutCalls()) != 0 {
			t.Fatal("checkoutPullRequest ran on disallowed plan")
		}
	})

	t.Run("preview-error-branch-exists", func(t *testing.T) {
		kernel := &pullRequestCheckoutKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onPreview: func(context.Context, string, uint64, string, *core.GitHubRepo) (core.PullRequestCheckoutPreview, error) {
				return core.PullRequestCheckoutPreview{}, &core.Error{
					Code:    core.CodeGitBranchExists,
					Message: "The pull-request branch already exists",
				}
			},
		}
		h, _ := newPullRequestHarnessWithKernel(t, t.TempDir(), kernel)
		a, p := h.app, h.app.project
		pr := p.pullRequestTabs.list[0]
		logger := &opRecordingLog{}
		a.logSink = logger

		h.clickShared("desktop.github.reviewCheckout")
		h.await("preview error", func() bool { return !pr.busy && pr.detailErr != "" })
		h.settleChain()

		if pr.preview != nil || pr.checkoutOK || !h.showsWrapped(pr.detailErr) {
			t.Fatalf("unexpected state after preview error: preview=%v checkoutOK=%v err=%q", pr.preview, pr.checkoutOK, pr.detailErr)
		}
		if len(kernel.checkoutCalls()) != 0 || len(logger.ops(operationFailedEvent)) != 1 {
			t.Fatalf("checkout calls=%d failed logs=%v", len(kernel.checkoutCalls()), logger.ops(operationFailedEvent))
		}
	})

	for _, tc := range []struct {
		name string
		code core.ErrorCode
		msg  string
	}{
		{name: "apply-rejected-checkout-changed", code: core.CodeGitCheckoutChanged, msg: "The checkout changed after review"},
		{name: "apply-rejected-branch-exists", code: core.CodeGitBranchExists, msg: "The pull-request branch already exists"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kernel := &pullRequestCheckoutKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				onApply: func(context.Context, string, uint64, string, core.PullRequestCheckoutPreview, *core.GitHubRepo) error {
					return &core.Error{Code: tc.code, Message: tc.msg}
				},
			}
			h, _ := newPullRequestHarnessWithKernel(t, t.TempDir(), kernel)
			a, p := h.app, h.app.project
			pr := p.pullRequestTabs.list[0]
			logger := &opRecordingLog{}
			a.logSink = logger

			h.clickShared("desktop.github.reviewCheckout")
			h.await("preview ready", func() bool { return pr.preview != nil && !pr.busy })
			h.settleChain()

			h.clickShared("desktop.github.confirmCheckout")
			h.await("apply rejected", func() bool { return !pr.busy && pr.preview == nil && pr.detailErr != "" })
			h.settleChain()

			if pr.checkoutOK || !h.showsWrapped(pr.detailErr) {
				t.Fatalf("unexpected state after rejected checkout: checkoutOK=%v err=%q", pr.checkoutOK, pr.detailErr)
			}
			wantToast := i18n.SharedFormat(a.language(), "desktop.github.checkedOut", map[string]string{"branch": "pr/7-topic"})
			if h.notified(wantToast) || len(logger.ops(operationFailedEvent)) != 1 {
				t.Fatalf("notified=%v failed logs=%v", h.notified(wantToast), logger.ops(operationFailedEvent))
			}
		})
	}
}

func TestPullRequestCheckoutBusyGuardAndStaleIsolation(t *testing.T) {
	t.Run("preview-busy-and-stale-detailGen", func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }

		kernel := &pullRequestCheckoutKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onPreview: func(ctx context.Context, _ string, _ uint64, _ string, _ *core.GitHubRepo) (core.PullRequestCheckoutPreview, error) {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return core.PullRequestCheckoutPreview{}, ctx.Err()
				}
				return core.PullRequestCheckoutPreview{
					Plan: core.GitHubCheckoutPlan{Allowed: true, Branch: "pr/7-stale", Actions: []string{"fetchPullRequest", "createBranch"}},
				}, nil
			},
		}
		h, _ := newPullRequestHarnessWithKernel(t, t.TempDir(), kernel)
		t.Cleanup(unblock)
		a, p := h.app, h.app.project
		pr := p.pullRequestTabs.list[0]

		a.previewPullRequestCheckout(p, pr)
		waitPullRequestSignal(t, started, "preview start")

		// While preview is in flight, duplicate preview or checkout requests must be ignored.
		a.previewPullRequestCheckout(p, pr)
		a.checkoutPullRequest(p, pr)
		if !pr.busy || len(kernel.previewCalls()) != 1 || len(kernel.checkoutCalls()) != 0 {
			t.Fatalf("busy guard failed: busy=%v previews=%d checkouts=%d", pr.busy, len(kernel.previewCalls()), len(kernel.checkoutCalls()))
		}

		// Reloading PR detail advances detailGen so the returning preview is stale and discarded.
		a.loadPullRequestDetail(p, pr)
		h.await("reloaded detail", func() bool { return pr.detail != nil })
		unblock()
		h.settle()
		h.settleChain()

		if pr.preview != nil || pr.checkoutOK {
			t.Fatalf("stale preview mutated reloaded PR tab: preview=%+v checkoutOK=%v", pr.preview, pr.checkoutOK)
		}
	})

	t.Run("checkout-busy-and-closed-tab", func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }

		kernel := &pullRequestCheckoutKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onApply: func(ctx context.Context, _ string, _ uint64, _ string, _ core.PullRequestCheckoutPreview, _ *core.GitHubRepo) error {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
				return errors.New("late failure after close")
			},
		}
		h, _ := newPullRequestHarnessWithKernel(t, t.TempDir(), kernel)
		t.Cleanup(unblock)
		a, p := h.app, h.app.project
		pr := p.pullRequestTabs.list[0]

		h.clickShared("desktop.github.reviewCheckout")
		h.await("preview before checkout", func() bool { return pr.preview != nil && !pr.busy })
		h.settleChain()

		a.checkoutPullRequest(p, pr)
		waitPullRequestSignal(t, started, "checkout start")

		a.checkoutPullRequest(p, pr)
		a.previewPullRequestCheckout(p, pr)
		if !pr.busy || len(kernel.checkoutCalls()) != 1 || len(kernel.previewCalls()) != 1 {
			t.Fatalf("checkout busy guard failed: busy=%v previews=%d checkouts=%d", pr.busy, len(kernel.previewCalls()), len(kernel.checkoutCalls()))
		}

		a.closePullRequestTab(p, pr)
		unblock()
		h.settle()
		h.settleChain()

		if pr.open || len(p.pullRequestTabs.list) != 0 || pr.checkoutOK || pr.detailErr != "" || h.showsWrapped("late failure after close") {
			t.Fatalf("late checkout result mutated or resurrected closed tab: open=%v tabs=%d checkoutOK=%v err=%q", pr.open, len(p.pullRequestTabs.list), pr.checkoutOK, pr.detailErr)
		}
	})

	t.Run("checkout-stale-detailGen-discards-success", func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }

		kernel := &pullRequestCheckoutKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onApply: func(ctx context.Context, _ string, _ uint64, _ string, _ core.PullRequestCheckoutPreview, _ *core.GitHubRepo) error {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
				return nil
			},
		}
		h, _ := newPullRequestHarnessWithKernel(t, t.TempDir(), kernel)
		t.Cleanup(unblock)
		a, p := h.app, h.app.project
		pr := p.pullRequestTabs.list[0]

		h.clickShared("desktop.github.reviewCheckout")
		h.await("preview before stale checkout", func() bool { return pr.preview != nil && !pr.busy })
		h.settleChain()

		a.checkoutPullRequest(p, pr)
		waitPullRequestSignal(t, started, "stale checkout start")

		a.loadPullRequestDetail(p, pr)
		h.await("reloaded detail during checkout", func() bool { return pr.detail != nil && pr.preview == nil })
		unblock()
		h.settle()
		h.settleChain()

		if pr.checkoutOK || pr.preview != nil {
			t.Fatalf("stale checkout completion mutated reloaded PR tab: checkoutOK=%v preview=%+v", pr.checkoutOK, pr.preview)
		}
	})
}

func TestPullRequestCheckoutEndToEndWithRealCore(t *testing.T) {
	repo := newTestRepository(t)
	gitRun(t, repo, "add", "changed.txt")
	gitRun(t, repo, "commit", "-m", "clean base")
	initialHead := gitRun(t, repo, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(repo, "pr.txt"), []byte("pull request change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", "pr.txt")
	gitRun(t, repo, "commit", "-m", "pr commit")
	prHead := gitRun(t, repo, "rev-parse", "HEAD")

	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, filepath.Dir(bare), "init", "--bare", bare)
	gitRun(t, repo, "push", bare, "HEAD:refs/pull/7/head")
	gitRun(t, repo, "reset", "--hard", initialHead)

	// Keep remote.origin.url matching the displayed GitHub repo while git fetch resolves locally.
	const remoteURL = "https://github.com/fixture/workspace.git"
	gitRun(t, repo, "remote", "add", "origin", remoteURL)
	gitRun(t, repo, "config", "url."+filepath.ToSlash(bare)+".insteadOf", remoteURL)

	h, _ := newPullRequestHarnessWithKernel(t, repo, &testKernel{Client: core.NewClient()})
	a, p := h.app, h.app.project
	pr := p.pullRequestTabs.list[0]
	lang := a.language()

	// 1. Preview inspects without mutating HEAD or branch.
	h.clickShared("desktop.github.reviewCheckout")
	h.await("real core checkout preview", func() bool { return pr.preview != nil && !pr.busy })
	h.settleChain()
	if !pr.preview.Plan.Allowed || pr.preview.Plan.Branch != "pr/7-topic" {
		t.Fatalf("unexpected real core plan: %+v", pr.preview.Plan)
	}
	if gitRun(t, repo, "rev-parse", "HEAD") != initialHead || gitRun(t, repo, "branch", "--show-current") != "main" {
		t.Fatal("preview mutated repository")
	}

	// 2. Moving HEAD after preview causes Core to reject confirm checkout.
	if err := os.WriteFile(filepath.Join(repo, "moved.txt"), []byte("moved\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", "moved.txt")
	gitRun(t, repo, "commit", "-m", "moved head")
	movedHead := gitRun(t, repo, "rev-parse", "HEAD")

	h.clickShared("desktop.github.confirmCheckout")
	h.await("stale checkout rejected", func() bool { return !pr.busy && pr.preview == nil && pr.detailErr != "" })
	h.settleChain()
	if pr.checkoutOK || gitRun(t, repo, "branch", "--show-current") != "main" || gitRun(t, repo, "rev-parse", "HEAD") != movedHead {
		t.Fatal("stale preview checked out or modified HEAD")
	}

	// Refresh clears previous error banner before next review cycle.
	h.clickShared("desktop.github.refresh")
	h.await("refresh after stale error", func() bool { return pr.detail != nil && pr.detailErr == "" })
	h.settleChain()

	// 3. Creating conflicting local branch after preview rejects without resetting existing branch.
	h.clickShared("desktop.github.reviewCheckout")
	h.await("preview before branch conflict", func() bool { return pr.preview != nil && !pr.busy })
	h.settleChain()
	gitRun(t, repo, "branch", "pr/7-topic", movedHead)

	h.clickShared("desktop.github.confirmCheckout")
	h.await("branch conflict rejected", func() bool { return !pr.busy && pr.preview == nil && pr.detailErr != "" })
	h.settleChain()
	if pr.checkoutOK || gitRun(t, repo, "rev-parse", "refs/heads/pr/7-topic") != movedHead || gitRun(t, repo, "branch", "--show-current") != "main" {
		t.Fatal("conflicting branch checkout mutated or reset existing local branch")
	}

	// Refresh and delete conflicting branch, then complete clean checkout end-to-end.
	h.clickShared("desktop.github.refresh")
	h.await("refresh before clean checkout", func() bool { return pr.detail != nil && pr.detailErr == "" })
	h.settleChain()
	gitRun(t, repo, "branch", "-D", "pr/7-topic")

	h.clickShared("desktop.github.reviewCheckout")
	h.await("clean preview", func() bool { return pr.preview != nil && !pr.busy })
	h.settleChain()
	h.clickShared("desktop.github.confirmCheckout")
	h.await("clean checkout applied", func() bool { return pr.checkoutOK && !pr.busy })
	h.settleChain()

	if got := gitRun(t, repo, "branch", "--show-current"); got != "pr/7-topic" {
		t.Fatalf("current branch = %q, want pr/7-topic", got)
	}
	if got := gitRun(t, repo, "rev-parse", "HEAD"); got != prHead {
		t.Fatalf("HEAD = %q, want PR head %q", got, prHead)
	}
	wantToast := i18n.SharedFormat(lang, "desktop.github.checkedOut", map[string]string{"branch": "pr/7-topic"})
	if !h.notified(wantToast) || !h.shows(i18n.Shared(lang, "desktop.github.checkedOutHint")) {
		t.Fatalf("missing post-checkout feedback (toast=%v, hint=%v)", h.notified(wantToast), h.shows(i18n.Shared(lang, "desktop.github.checkedOutHint")))
	}
}
