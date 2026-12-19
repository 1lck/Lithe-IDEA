//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

func openVisualGitHubDetailHarness(t *testing.T, look visualDialogLook) (*harness, *pullRequestClientStub, *headless.Session) {
	t.Helper()
	h, session := newVisualDialogHarness(t, &testKernel{Client: core.NewClient()}, look)
	if err := h.driver.Resize(1200, 920); err != nil {
		t.Fatal(err)
	}
	h.open(newTestRepository(t))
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
	h.app.reduceChrome(core.SetChromeOpen(itemGitHub, true))
	h.app.invalidator.Invalidate()
	h.settleChain()
	return h, client, session
}

// TestVisualGitHubAgentReviewAndDetailDisabledInputs captures paired idle and busy screenshots for
// the GitHub PR Agent Review preferences save, Issue reply submission, and PR checkout/merge busy
// states in both dark zh-Hans and light en.
func TestVisualGitHubAgentReviewAndDetailDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("github-agent-review-prefs-"+look.theme, func(t *testing.T) {
			h, _, session := openVisualGitHubDetailHarness(t, look)
			a := h.app
			_, d, _, _ := setupAgentReviewTab(t, h)
			if err := h.driver.Resize(1200, 960); err != nil {
				t.Fatal(err)
			}
			lang := a.language()
			h.clickNamed(i18n.Shared(lang, "desktop.github.agentReview.loadSkills"))
			h.await("review skills loaded", func() bool { return !d.loading && d.queried && len(d.skills) == 1 })
			h.settleChain()

			gate := newBlockingGate(t)
			defer gate.Release()
			a.reviewPrefsIO = func(ctx context.Context, _, _ string, save bool, _ []byte) ([]byte, error) {
				if save {
					if err := gate.SignalAndWait(ctx); err != nil {
						return nil, err
					}
					return nil, errors.New("save paused")
				}
				return nil, os.ErrNotExist
			}
			saveHits := pageHitsNamed(h, i18n.Shared(lang, "desktop.github.agentReview.save"))
			if len(saveHits) < 1 {
				t.Fatal("missing Agent Review save button")
			}
			captureDialogPair(t, out, "github-agent-review-prefs", look.theme, session, func() {
				h.sendClick(center(saveHits[0].Bounds))
				gate.AwaitStarted(t, "reviewPreferences(save)")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("review preferences save settled", func() bool { return !d.preferencesBusy })
			})
		})

		t.Run("github-issue-reply-"+look.theme, func(t *testing.T) {
			h, client, session := openVisualGitHubDetailHarness(t, look)
			a, p := h.app, h.app.project
			tab := showFixtureIssue(h, p.pullRequestTabs.list[0])
			tab.replyField.SetText("Ready to verify on latest main")
			a.invalidator.Invalidate()
			h.settleChain()

			gate := newBlockingGate(t)
			defer gate.Release()
			client.respond = func(ctx context.Context, req core.GitHubRequest) (json.RawMessage, error) {
				if req.Operation == "createIssueComment" {
					if err := gate.SignalAndWait(ctx); err != nil {
						return nil, err
					}
					return nil, errors.New("comment paused")
				}
				return issueFixtureResponse(req)
			}
			captureDialogPair(t, out, "github-issue-reply", look.theme, session, func() {
				h.sendClick(center(h.pageHit(i18n.Shared(a.language(), "desktop.github.issue.send")).Bounds))
				gate.AwaitStarted(t, "createIssueComment")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("issue reply settled", func() bool { return !tab.replyPending })
			})
		})

		t.Run("github-pr-checkout-merge-"+look.theme, func(t *testing.T) {
			h, client, session := openVisualGitHubDetailHarness(t, look)
			a, p := h.app, h.app.project
			pr := p.pullRequestTabs.list[0]
			pr.preview = &core.PullRequestCheckoutPreview{
				Plan: core.GitHubCheckoutPlan{Branch: "pr/7-topic", Allowed: true},
			}
			a.invalidator.Invalidate()
			h.settleChain()

			gate := newBlockingGate(t)
			defer gate.Release()
			client.respond = func(ctx context.Context, req core.GitHubRequest) (json.RawMessage, error) {
				if req.Operation == "mergePullRequest" {
					if err := gate.SignalAndWait(ctx); err != nil {
						return nil, err
					}
					return nil, errors.New("merge paused")
				}
				return pullRequestFixtureResponse(req)
			}
			captureDialogPair(t, out, "github-pr-checkout-merge", look.theme, session, func() {
				a.confirmPullRequestMerge(pr)
				a.mergePullRequest(p, pr)
				gate.AwaitStarted(t, "mergePullRequest")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("PR merge settled", func() bool { return !pr.mergePending })
			})
		})
	}
}
