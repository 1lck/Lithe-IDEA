package workbench

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// TestGitTrackingOverviewPushRemotesAndStaleRepair drives the Branch Tracking & Push Targets
// dialog against real repositories: multiple remotes, remote.pushDefault, per-branch pushRemote
// precedence, and detecting and repairing a gone upstream.
func TestGitTrackingOverviewPushRemotesAndStaleRepair(t *testing.T) {
	requireTestGit(t)
	origin := t.TempDir()
	gitRun(t, origin, "init", "--bare")
	upstream := t.TempDir()
	gitRun(t, upstream, "init", "--bare")

	dir := newTestRepository(t)
	gitRun(t, dir, "remote", "add", "origin", origin)
	gitRun(t, dir, "remote", "add", "upstream", upstream)
	branch := strings.TrimSpace(gitRun(t, dir, "rev-parse", "--abbrev-ref", "HEAD"))
	gitRun(t, dir, "push", "-u", "origin", branch)
	gitRun(t, dir, "push", "upstream", branch)

	// Create a second branch whose remote tracking branch disappears (gone).
	gitRun(t, dir, "checkout", "-b", "feature")
	gitRun(t, dir, "push", "-u", "origin", "feature")
	gitRun(t, dir, "push", "upstream", "feature")
	gitRun(t, dir, "push", "origin", "--delete", "feature")
	gitRun(t, dir, "fetch", "--prune", "origin")
	gitRun(t, dir, "checkout", branch)

	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openCommit(dir)
	s := &p.tracking
	settled := func(what string) {
		t.Helper()
		h.await(what, func() bool { return !s.loading && !s.running })
		h.settle()
	}

	h.app.openGitTracking(p, surfacePalette, "")
	settled("initial tracking overview")
	if !s.open || s.loadErr != "" {
		t.Fatalf("dialog open=%v loadErr=%q", s.open, s.loadErr)
	}
	if s.staleCount() != 1 {
		t.Fatalf("staleCount = %d, branches = %+v", s.staleCount(), s.overview.Branches)
	}

	// Set remote.pushDefault to upstream and verify effective push remote changes.
	h.app.setGitTrackingPushDefault(p, "upstream")
	settled("set pushDefault")
	if s.overview.PushDefault != "upstream" {
		t.Fatalf("PushDefault = %q, want upstream", s.overview.PushDefault)
	}
	cur, ok := s.selectedBranch()
	if !ok || cur.Name != branch || cur.EffectivePushRemote != "upstream" || cur.PushSource != "default" {
		t.Fatalf("current branch after pushDefault = %+v", cur)
	}

	// Set per-branch pushRemote to origin and verify branch override wins over pushDefault.
	h.app.setGitTrackingPushRemote(p, branch, "origin")
	settled("set branch pushRemote")
	cur, _ = s.selectedBranch()
	if cur.PushRemote != "origin" || cur.EffectivePushRemote != "origin" || cur.PushSource != "branch" {
		t.Fatalf("current branch after branch pushRemote = %+v", cur)
	}
	autoLabel := h.app.gitTrackingPushAutoLabel(i18n.English, s.overview, cur)
	if !strings.Contains(autoLabel, "upstream") {
		t.Fatalf("autoLabel = %q, want effective fallback remote 'upstream' shown", autoLabel)
	}

	// Clear per-branch pushRemote and remote.pushDefault.
	h.app.setGitTrackingPushRemote(p, branch, "")
	settled("clear branch pushRemote")
	h.app.setGitTrackingPushDefault(p, "")
	settled("clear pushDefault")
	cur, _ = s.selectedBranch()
	if cur.PushRemote != "" || s.overview.PushDefault != "" || cur.EffectivePushRemote != "origin" || cur.PushSource != "upstream" {
		t.Fatalf("after clearing push overrides: default=%q branch=%+v", s.overview.PushDefault, cur)
	}

	// Select the gone 'feature' branch and repair it via the candidate button.
	featIdx := slices.IndexFunc(s.overview.Branches, func(b core.GitTrackedBranch) bool { return b.Name == "feature" })
	if featIdx < 0 {
		t.Fatalf("feature branch not found in %+v", s.overview.Branches)
	}
	s.selected = featIdx
	h.redraw()
	h.settleChain()
	h.clickNamed("Track upstream/feature")
	settled("repoint gone upstream")
	if s.staleCount() != 0 {
		t.Fatalf("staleCount after repair = %d, branches = %+v", s.staleCount(), s.overview.Branches)
	}
	feat, _ := s.selectedBranch()
	if feat.State != "tracking" || feat.Upstream != "upstream/feature" {
		t.Fatalf("repaired feature = %+v", feat)
	}

	h.app.closeGitTracking(p)
	if s.open {
		t.Fatal("tracking dialog stayed open")
	}
}

func TestGitTrackingNestedRepositories(t *testing.T) {
	requireTestGit(t)
	parent := newWorkspaceFolder(t, "alpha", "beta")
	gitRun(t, filepath.Join(parent, "alpha"), "remote", "add", "origin", "https://example.invalid/alpha")
	gitRun(t, filepath.Join(parent, "beta"), "remote", "add", "upstream", "https://example.invalid/beta")
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openWorkspaceFolder(parent)
	h.app.openGitTracking(p, surfacePalette, "")
	s := &p.tracking
	h.settleUntil("read alpha tracking", func() bool { return !s.loading })
	if !slices.Equal(s.overview.Remotes, []string{"origin"}) {
		t.Fatalf("alpha remotes = %v", s.overview.Remotes)
	}
	h.clickNamed(h.app.text.Sync.Pull.Repository)
	h.clickNamed("beta")
	h.settleUntil("switch to beta tracking", func() bool { return !s.loading })
	if !slices.Equal(s.overview.Remotes, []string{"upstream"}) {
		t.Fatalf("beta remotes = %v", s.overview.Remotes)
	}
}
