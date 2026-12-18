package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// TestGitTrackingOverviewPushRemotesAndStaleRepair drives the Branch Tracking & Push Targets
// dialog against real repositories: draft editing with explicit Apply, discard on Close,
// external-conflict protection, multiple remotes, remote.pushDefault, per-branch pushRemote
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

	// Draft changes must NOT write Git config until Apply; Close discards them.
	s.draftPushDefault = "upstream"
	if !s.hasDraftChanges() {
		t.Fatal("draft change not detected")
	}
	h.app.closeGitTracking(p)
	if got, err := core.NewClient().GitTrackingOverview(t.Context(), dir); err != nil || got.PushDefault != "" {
		t.Fatalf("Close wrote unapplied draft remote.pushDefault = %q, err=%v", got.PushDefault, err)
	}

	// Re-open, edit remote.pushDefault draft, and explicitly Apply.
	h.app.openGitTracking(p, surfacePalette, "")
	settled("reopen tracking overview")
	s.draftPushDefault = "upstream"
	h.app.applyGitTrackingDrafts(p)
	settled("apply pushDefault")
	if s.overview.PushDefault != "upstream" || s.writeErr != "" {
		t.Fatalf("PushDefault = %q, writeErr = %q, want upstream", s.overview.PushDefault, s.writeErr)
	}
	cur, ok := s.selectedBranch()
	if !ok || cur.Name != branch || cur.EffectivePushRemote != "upstream" || cur.PushSource != "default" {
		t.Fatalf("current branch after pushDefault = %+v", cur)
	}

	// Edit per-branch pushRemote draft and Apply; branch override wins over pushDefault.
	s.draftPushRemotes[branch] = "origin"
	h.app.applyGitTrackingDrafts(p)
	settled("apply branch pushRemote")
	cur, _ = s.selectedBranch()
	if cur.PushRemote != "origin" || cur.EffectivePushRemote != "origin" || cur.PushSource != "branch" {
		t.Fatalf("current branch after branch pushRemote = %+v", cur)
	}
	autoLabel := h.app.gitTrackingPushAutoLabel(i18n.English, s.overview, s.draftPushDefault, cur)
	if !strings.Contains(autoLabel, "upstream") {
		t.Fatalf("autoLabel = %q, want effective fallback remote 'upstream' shown", autoLabel)
	}

	// External config change before Apply must be detected as a conflict and not overwritten.
	s.draftPushDefault = "origin"
	gitRun(t, dir, "config", "--unset", "remote.pushDefault")
	h.app.applyGitTrackingDrafts(p)
	settled("conflict check on apply")
	if s.writeErr == "" {
		t.Fatal("expected external config conflict error, got none")
	}
	if s.overview.PushDefault != "" {
		t.Fatalf("conflict should have reloaded PushDefault='', got %q", s.overview.PushDefault)
	}

	// Clear per-branch pushRemote via draft + Apply.
	s.draftPushRemotes[branch] = ""
	h.app.applyGitTrackingDrafts(p)
	settled("clear branch pushRemote")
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

func TestGitTrackingNestedRepositoriesAndRemotesHandoff(t *testing.T) {
	requireTestGit(t)
	parent := newWorkspaceFolder(t, "alpha", "beta")
	gitRun(t, filepath.Join(parent, "alpha"), "remote", "add", "origin", "https://example.invalid/alpha")
	gitRun(t, filepath.Join(parent, "beta"), "remote", "add", "upstream", "https://example.invalid/beta")
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openWorkspaceFolder(parent)

	// Switch Manage Remotes to beta, then jump to Tracking via its footer button:
	// Tracking must open on beta, not alpha.
	h.app.openGitRemotes(p, surfacePalette)
	h.settleUntil("read alpha remotes", func() bool { return !p.remotes.loading })
	h.clickNamed(h.app.text.Sync.Pull.Repository)
	h.clickNamed("beta")
	h.settleUntil("switch remotes to beta", func() bool { return !p.remotes.loading })
	h.clickNamed(h.shared("desktop.git.branchTracking"))
	s := &p.tracking
	h.settleUntil("tracking opened on beta", func() bool { return s.open && !s.loading })
	if !slices.Equal(s.overview.Remotes, []string{"upstream"}) {
		t.Fatalf("tracking from Manage Remotes(beta) opened on remotes = %v, want [upstream]", s.overview.Remotes)
	}

	// Switching back to alpha in Tracking updates remotes.
	h.clickNamed(h.app.text.Sync.Pull.Repository)
	h.clickNamed("alpha")
	h.settleUntil("switch tracking to alpha", func() bool { return !s.loading })
	if !slices.Equal(s.overview.Remotes, []string{"origin"}) {
		t.Fatalf("alpha remotes = %v", s.overview.Remotes)
	}
}

type trackingMemoryKernel struct {
	*testKernel
	mu                  sync.Mutex
	remotes             []string
	pushDefault         string
	branchPushRemote    map[string]string
	upstream            map[string]string
	failNextSetDefault  bool
	failNextSetPush     bool
	setUpstreamErr      error
	overviewGate        atomic.Pointer[blockingGate]
	setPushDefaultGate  atomic.Pointer[blockingGate]
	setPushRemoteGate   atomic.Pointer[blockingGate]
	setUpstreamGate     atomic.Pointer[blockingGate]
	setPushDefaultCalls atomic.Int32
	setPushRemoteCalls  atomic.Int32
	setUpstreamCalls    atomic.Int32
}

func (k *trackingMemoryKernel) GitTrackingOverview(ctx context.Context, _ string) (core.GitTrackingOverview, error) {
	if gate := k.overviewGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.GitTrackingOverview{}, err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	up := k.upstream["main"]
	pushRemote := k.branchPushRemote["main"]
	effective := pushRemote
	source := "branch"
	if effective == "" && k.pushDefault != "" {
		effective = k.pushDefault
		source = "default"
	}
	if effective == "" {
		effective = "origin"
		source = "upstream"
	}
	return core.GitTrackingOverview{
		Remotes:     slices.Clone(k.remotes),
		PushDefault: k.pushDefault,
		Branches: []core.GitTrackedBranch{{
			Name:                "main",
			Current:             true,
			State:               "tracking",
			UpstreamRemote:      "origin",
			UpstreamBranch:      "main",
			Upstream:            up,
			PushRemote:          pushRemote,
			EffectivePushRemote: effective,
			PushSource:          source,
		}},
	}, nil
}

func (k *trackingMemoryKernel) GitReferences(context.Context, string) (core.GitReferences, error) {
	return core.GitReferences{
		References: []core.GitReference{
			{Kind: "remote", ShortName: "origin/main", FullName: "refs/remotes/origin/main"},
			{Kind: "remote", ShortName: "upstream/main", FullName: "refs/remotes/upstream/main"},
		},
	}, nil
}

func (k *trackingMemoryKernel) GitSetPushDefault(ctx context.Context, _, remote string) error {
	k.setPushDefaultCalls.Add(1)
	if gate := k.setPushDefaultGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failNextSetDefault {
		k.failNextSetDefault = false
		return errors.New("simulated git pushDefault lock failure")
	}
	k.pushDefault = remote
	return nil
}

func (k *trackingMemoryKernel) GitSetPushRemote(ctx context.Context, _, branch, remote string) error {
	k.setPushRemoteCalls.Add(1)
	if gate := k.setPushRemoteGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failNextSetPush {
		k.failNextSetPush = false
		return errors.New("simulated git config lock failure")
	}
	if k.branchPushRemote == nil {
		k.branchPushRemote = map[string]string{}
	}
	k.branchPushRemote[branch] = remote
	return nil
}

func (k *trackingMemoryKernel) GitSetUpstream(ctx context.Context, _ string, branch, upstream core.GitReference) error {
	k.setUpstreamCalls.Add(1)
	if gate := k.setUpstreamGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.setUpstreamErr != nil {
		return k.setUpstreamErr
	}
	if k.upstream == nil {
		k.upstream = map[string]string{}
	}
	k.upstream[branch.ShortName] = upstream.ShortName
	return nil
}

func (k *trackingMemoryKernel) GitUnsetUpstream(_ context.Context, _ string, branch core.GitReference) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.upstream, branch.ShortName)
	return nil
}

func TestGitTrackingDraftPreservationPartialRetryAndMissingRemotes(t *testing.T) {
	t.Run("PartialApplyFailureRetrySucceedsWithoutFalseConflict", func(t *testing.T) {
		root := t.TempDir()
		k := &trackingMemoryKernel{
			testKernel:      conflictTestKernel(root),
			remotes:         []string{"origin", "upstream"},
			upstream:        map[string]string{"main": "origin/main"},
			failNextSetPush: true,
		}
		h := newHarnessWithLanguages(t, k, []string{"en-US"})
		p := h.openCommit(root)
		s := &p.tracking
		h.app.openGitTracking(p, surfacePalette, "")
		h.await("tracking loaded", func() bool { return !s.loading })

		s.draftPushDefault = "upstream"
		s.draftPushRemotes["main"] = "origin"
		h.app.applyGitTrackingDrafts(p)
		h.await("first apply failed partway", func() bool { return !s.running })
		if s.writeErr == "" {
			t.Fatal("expected partial failure on first apply")
		}

		h.app.applyGitTrackingDrafts(p)
		h.await("retry apply finished", func() bool { return !s.running && !s.loading })
		if s.writeErr != "" {
			t.Fatalf("retrying Apply after partial write failure failed with %q", s.writeErr)
		}
	})

	t.Run("UpstreamWritePreservesUnappliedPushDrafts", func(t *testing.T) {
		root := t.TempDir()
		k := &trackingMemoryKernel{
			testKernel: conflictTestKernel(root),
			remotes:    []string{"origin", "upstream"},
			upstream:   map[string]string{"main": "origin/main"},
		}
		h := newHarnessWithLanguages(t, k, []string{"en-US"})
		p := h.openCommit(root)
		s := &p.tracking
		h.app.openGitTracking(p, surfacePalette, "")
		h.await("tracking loaded", func() bool { return !s.loading })

		s.draftPushDefault = "upstream"
		s.draftPushRemotes["main"] = "upstream"
		ref := core.GitReference{Kind: "remote", ShortName: "upstream/main", FullName: "refs/remotes/upstream/main"}
		h.app.setGitTrackingUpstream(p, "main", &ref)
		h.await("upstream updated", func() bool { return !s.running && !s.loading })

		if s.draftPushDefault != "upstream" || s.draftPushRemotes["main"] != "upstream" {
			t.Fatalf("changing upstream wiped unapplied push drafts: default=%q branch=%q",
				s.draftPushDefault, s.draftPushRemotes["main"])
		}
	})

	t.Run("DeletedPushRemoteShownInSelects", func(t *testing.T) {
		root := t.TempDir()
		k := &trackingMemoryKernel{
			testKernel:       conflictTestKernel(root),
			remotes:          []string{"origin"},
			pushDefault:      "deleted-remote",
			branchPushRemote: map[string]string{"main": "deleted-remote"},
			upstream:         map[string]string{"main": "origin/main"},
		}
		h := newHarnessWithLanguages(t, k, []string{"en-US"})
		p := h.openCommit(root)
		s := &p.tracking
		h.app.openGitTracking(p, surfacePalette, "")
		h.await("tracking loaded", func() bool { return !s.loading })
		h.settle()

		pushDefaultHit := h.pageHit(h.shared("desktop.gitTracking.defaultPush"))
		branchPushHit := h.pageHit(h.shared("desktop.gitTracking.pushSection"))
		if !strings.Contains(pushDefaultHit.Value, "deleted-remote") || !strings.Contains(branchPushHit.Value, "deleted-remote") {
			t.Fatalf("deleted push remote not shown in selects: pushDefault=%q, branchPush=%q",
				pushDefaultHit.Value, branchPushHit.Value)
		}
	})
}

func findDismissBackdropHit(t *testing.T, h *harness) gfx.Hit {
	t.Helper()
	hits := h.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if hit.Label == "Dismiss dialog" && hit.Backdrop && !hit.ID.IsZero() && !hit.Offscreen {
			return hit
		}
	}
	t.Fatal("Dismiss dialog backdrop hit not found")
	return gfx.Hit{}
}

// TestGitTrackingModalLockedWhileRunningAndClosableWhileLoading verifies that read-only loading
// keeps the dialog closable while active Git writes lock modal dismissal (NoClose, Escape, scrim,
// Close button, closeGitTracking, and re-open), preserve generation/state for completion and
// conflict/error callbacks, and re-enable dismissal once the write finishes (#1821 follow-up).
func TestGitTrackingModalLockedWhileRunningAndClosableWhileLoading(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	t.Run("ClosableWhileReadOnlyLoading", func(t *testing.T) {
		root := t.TempDir()
		k := &trackingMemoryKernel{
			testKernel: conflictTestKernel(root),
			remotes:    []string{"origin", "upstream"},
			upstream:   map[string]string{"main": "origin/main"},
		}
		h := newHarnessWithLanguages(t, k, []string{"en-US"})
		gate := newBlockingGate(t)
		k.overviewGate.Store(gate)
		p := h.openCommit(root)
		s := &p.tracking

		h.app.post(func(a *App) { a.openGitTracking(p, surfacePalette, "") })
		pumpBusyFrame(t, h)
		gate.AwaitStarted(t, "GitTrackingOverview read-only load")
		pumpBusyFrame(t, h)
		if !s.open || !s.loading || s.running {
			t.Fatalf("state while loading = open:%v loading:%v running:%v, want open && loading && !running",
				s.open, s.loading, s.running)
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("expected Close dialog button during read-only loading")
		}
		closeHit := h.pageHit(h.shared("desktop.gitTracking.close"))
		if closeHit.Disabled {
			t.Fatal("Close button disabled during read-only loading, want enabled")
		}

		// Dismissing while read-only loading must close the dialog and invalidate the stale read.
		h.sendClick(center(closeHit.Bounds))
		pumpBusyFrame(t, h)
		if s.open || s.loading {
			t.Fatalf("dialog remained open/loading after Close during read-only load: open:%v loading:%v",
				s.open, s.loading)
		}
		k.overviewGate.Store(nil)
		gate.Release()
		h.settle()
		if s.open || len(s.overview.Branches) != 0 {
			t.Fatalf("stale read-only overview mutated closed dialog: open:%v branches:%d",
				s.open, len(s.overview.Branches))
		}
	})

	t.Run("ApplyWriteLocksDismissalAndRecoversOnSuccess", func(t *testing.T) {
		root := t.TempDir()
		k := &trackingMemoryKernel{
			testKernel: conflictTestKernel(root),
			remotes:    []string{"origin", "upstream"},
			upstream:   map[string]string{"main": "origin/main"},
		}
		h := newHarnessWithLanguages(t, k, []string{"en-US"})
		gate := newBlockingGate(t)
		p := h.openCommit(root)
		s := &p.tracking
		lang := h.app.language()
		applyLabel := i18n.Shared(lang, "desktop.gitTracking.apply")
		closeLabel := i18n.Shared(lang, "desktop.gitTracking.close")
		refreshLabel := i18n.Shared(lang, "desktop.gitTracking.refresh")
		defaultPushLabel := i18n.Shared(lang, "desktop.gitTracking.defaultPush")
		upstreamSelectLabel := i18n.Shared(lang, "desktop.gitTracking.upstreamSelect")
		pushSectionLabel := i18n.Shared(lang, "desktop.gitTracking.pushSection")

		h.app.post(func(a *App) { a.openGitTracking(p, surfacePalette, "") })
		h.await("tracking loaded", func() bool { return s.open && !s.loading })
		h.settle()
		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("expected Close dialog button while idle")
		}
		if h.pageHit(closeLabel).Disabled {
			t.Fatal("Close button disabled while idle")
		}

		// Edit draft through the UI Select so Apply becomes enabled, then block inside GitSetPushDefault.
		h.clickNamed(defaultPushLabel)
		h.clickNamed("upstream")
		h.settleChain()
		if s.draftPushDefault != "upstream" {
			t.Fatalf("draftPushDefault after UI select = %q, want %q", s.draftPushDefault, "upstream")
		}
		if h.pageHit(applyLabel).Disabled {
			t.Fatal("Apply button stayed disabled with modified draft")
		}

		k.setPushDefaultGate.Store(gate)
		h.sendClick(center(h.pageHit(applyLabel).Bounds))
		gate.AwaitStarted(t, "GitSetPushDefault")
		pumpBusyFrame(t, h)
		if !s.open || !s.running {
			t.Fatalf("state while applying = open:%v running:%v, want both true", s.open, s.running)
		}
		genWhileRunning := s.gen

		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while applyGitTrackingDrafts is running")
		}
		for _, label := range []string{refreshLabel, applyLabel, closeLabel, defaultPushLabel, upstreamSelectLabel, pushSectionLabel} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q control disabled = false while running, want true", label)
			}
		}

		// Exercise every close/re-open path while running: footer Close click, Escape, scrim click,
		// direct closeGitTracking, and re-open attempt.
		h.sendClick(center(h.pageHit(closeLabel).Bounds))
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("sending Escape while running: %v", err)
		}
		dismissHit := findDismissBackdropHit(t, h)
		scrimCorner := gfx.Point{X: dismissHit.Bounds.X + 4, Y: dismissHit.Bounds.Y + 4}
		h.sendClick(scrimCorner)
		h.app.post(func(a *App) {
			a.closeGitTracking(p)
			a.openGitTracking(p, surfacePalette, "")
		})
		pumpBusyFrame(t, h)

		if !s.open || !s.running || s.gen != genWhileRunning || s.draftPushDefault != "upstream" {
			t.Fatalf("close/reopen during running write corrupted state: open:%v running:%v gen:%d/%d draft:%q",
				s.open, s.running, s.gen, genWhileRunning, s.draftPushDefault)
		}
		if got := k.setPushDefaultCalls.Load(); got != 1 {
			t.Fatalf("concurrent GitSetPushDefault calls while running = %d, want 1", got)
		}

		// Release the write: completion reload must run (not be dropped by gen++) and recover controls.
		k.setPushDefaultGate.Store(nil)
		gate.Release()
		h.await("apply completed and reloaded", func() bool {
			return !s.running && !s.loading && s.overview.PushDefault == "upstream"
		})
		h.settle()
		if !s.open || s.writeErr != "" {
			t.Fatalf("post-apply state = open:%v writeErr:%q, want open && empty writeErr", s.open, s.writeErr)
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("Close dialog button did not reappear after apply finished")
		}
		for _, label := range []string{refreshLabel, closeLabel, defaultPushLabel, upstreamSelectLabel, pushSectionLabel} {
			if h.pageHit(label).Disabled {
				t.Fatalf("%q control remained disabled after apply finished", label)
			}
		}
		// Clicking the exact same scrim corner after recovery must dismiss the modal, confirming the
		// earlier scrim click hit the backdrop outside the dialog surface.
		h.sendClick(scrimCorner)
		pumpBusyFrame(t, h)
		if s.open {
			t.Fatal("scrim click failed to close dialog after apply finished")
		}
	})

	t.Run("ApplyConflictNotDroppedWhenCloseAttemptedWhileRunning", func(t *testing.T) {
		root := t.TempDir()
		k := &trackingMemoryKernel{
			testKernel: conflictTestKernel(root),
			remotes:    []string{"origin", "upstream"},
			upstream:   map[string]string{"main": "origin/main"},
		}
		h := newHarnessWithLanguages(t, k, []string{"en-US"})
		gate := newBlockingGate(t)
		p := h.openCommit(root)
		s := &p.tracking
		lang := h.app.language()
		applyLabel := i18n.Shared(lang, "desktop.gitTracking.apply")

		h.app.post(func(a *App) { a.openGitTracking(p, surfacePalette, "") })
		h.await("tracking loaded", func() bool { return s.open && !s.loading })
		h.app.post(func(a *App) { s.draftPushDefault = "upstream" })
		h.redraw()
		h.settleChain()

		// Block the pre-write conflict check inside applyGitTrackingDrafts and mutate underlying Git config.
		k.overviewGate.Store(gate)
		h.sendClick(center(h.pageHit(applyLabel).Bounds))
		gate.AwaitStarted(t, "applyGitTrackingDrafts conflict check")
		pumpBusyFrame(t, h)

		k.mu.Lock()
		k.pushDefault = "origin"
		k.mu.Unlock()

		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("Escape while apply running: %v", err)
		}
		h.app.post(func(a *App) { a.closeGitTracking(p) })
		pumpBusyFrame(t, h)
		if !s.open || !s.running {
			t.Fatalf("dialog closed while apply running: open:%v running:%v", s.open, s.running)
		}

		k.overviewGate.Store(nil)
		gate.Release()
		h.await("conflict surfaced and reloaded", func() bool {
			return !s.running && !s.loading && s.writeErr != ""
		})
		if !s.open || s.overview.PushDefault != "origin" {
			t.Fatalf("conflict reload lost: open:%v pushDefault:%q writeErr:%q",
				s.open, s.overview.PushDefault, s.writeErr)
		}
		h.app.post(func(a *App) { a.closeGitTracking(p) })
	})

	t.Run("ImmediateUpstreamWriteLocksDismissalAndSurfacesError", func(t *testing.T) {
		root := t.TempDir()
		k := &trackingMemoryKernel{
			testKernel:     conflictTestKernel(root),
			remotes:        []string{"origin", "upstream"},
			upstream:       map[string]string{"main": "origin/main"},
			setUpstreamErr: errors.New("simulated upstream write failure"),
		}
		h := newHarnessWithLanguages(t, k, []string{"en-US"})
		gate := newBlockingGate(t)
		p := h.openCommit(root)
		s := &p.tracking
		lang := h.app.language()
		closeLabel := i18n.Shared(lang, "desktop.gitTracking.close")
		refreshLabel := i18n.Shared(lang, "desktop.gitTracking.refresh")
		defaultPushLabel := i18n.Shared(lang, "desktop.gitTracking.defaultPush")
		upstreamSelectLabel := i18n.Shared(lang, "desktop.gitTracking.upstreamSelect")
		pushSectionLabel := i18n.Shared(lang, "desktop.gitTracking.pushSection")

		h.app.post(func(a *App) { a.openGitTracking(p, surfacePalette, "") })
		h.await("tracking loaded", func() bool { return s.open && !s.loading })
		h.settle()

		// Trigger immediate upstream write through the real UI upstream Select control.
		k.setUpstreamGate.Store(gate)
		h.clickNamed(upstreamSelectLabel)
		h.sendClick(center(h.popupHit("upstream/main")))
		gate.AwaitStarted(t, "GitSetUpstream")
		pumpBusyFrame(t, h)
		if !s.open || !s.running {
			t.Fatalf("state during upstream write = open:%v running:%v", s.open, s.running)
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while GitSetUpstream is running")
		}
		for _, label := range []string{refreshLabel, closeLabel, defaultPushLabel, upstreamSelectLabel, pushSectionLabel} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q control disabled = false while GitSetUpstream is running, want true", label)
			}
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("Escape while upstream write running: %v", err)
		}
		h.app.post(func(a *App) { a.closeGitTracking(p) })
		pumpBusyFrame(t, h)
		if !s.open || !s.running {
			t.Fatalf("dialog closed while GitSetUpstream was running: open:%v running:%v", s.open, s.running)
		}

		k.setUpstreamGate.Store(nil)
		gate.Release()
		h.await("upstream write error surfaced", func() bool {
			return !s.running && !s.loading && s.writeErr != ""
		})
		if !s.open || !strings.Contains(s.writeErr, "simulated upstream write failure") {
			t.Fatalf("post-upstream state = open:%v writeErr:%q", s.open, s.writeErr)
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("Close dialog button did not reappear after upstream write settled")
		}
		if h.pageHit(closeLabel).Disabled {
			t.Fatal("Close button remained disabled after upstream write settled")
		}
		h.app.post(func(a *App) { a.closeGitTracking(p) })
		pumpBusyFrame(t, h)
		if s.open {
			t.Fatal("dialog stayed open after settled close")
		}
	})

	t.Run("ApplyPushRemoteWriteFailurePreservesDraftAndRecovers", func(t *testing.T) {
		root := t.TempDir()
		k := &trackingMemoryKernel{
			testKernel:      conflictTestKernel(root),
			remotes:         []string{"origin", "upstream"},
			upstream:        map[string]string{"main": "origin/main"},
			failNextSetPush: true,
		}
		h := newHarnessWithLanguages(t, k, []string{"en-US"})
		gate := newBlockingGate(t)
		p := h.openCommit(root)
		s := &p.tracking
		lang := h.app.language()
		applyLabel := i18n.Shared(lang, "desktop.gitTracking.apply")
		closeLabel := i18n.Shared(lang, "desktop.gitTracking.close")

		h.app.post(func(a *App) { a.openGitTracking(p, surfacePalette, "") })
		h.await("tracking loaded", func() bool { return s.open && !s.loading })
		h.app.post(func(a *App) { s.draftPushRemotes["main"] = "upstream" })
		h.redraw()
		h.settleChain()

		k.setPushRemoteGate.Store(gate)
		h.sendClick(center(h.pageHit(applyLabel).Bounds))
		gate.AwaitStarted(t, "GitSetPushRemote")
		pumpBusyFrame(t, h)
		if !s.open || !s.running {
			t.Fatalf("state during GitSetPushRemote = open:%v running:%v", s.open, s.running)
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while GitSetPushRemote is running")
		}
		if !h.pageHit(closeLabel).Disabled {
			t.Fatal("Close button enabled while GitSetPushRemote is running")
		}
		h.app.post(func(a *App) { a.closeGitTracking(p) })
		pumpBusyFrame(t, h)
		if !s.open || !s.running {
			t.Fatalf("closeGitTracking closed running GitSetPushRemote dialog: open:%v running:%v", s.open, s.running)
		}

		k.setPushRemoteGate.Store(nil)
		gate.Release()
		h.await("pushRemote failure surfaced", func() bool {
			return !s.running && !s.loading && s.writeErr != ""
		})
		if !s.open || !strings.Contains(s.writeErr, "simulated git config lock failure") {
			t.Fatalf("post-failure state = open:%v writeErr:%q", s.open, s.writeErr)
		}
		if got := s.draftPushRemotes["main"]; got != "upstream" {
			t.Fatalf("draftPushRemotes[main] = %q, want preserved %q", got, "upstream")
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("Close dialog button did not reappear after GitSetPushRemote failure")
		}
		if h.pageHit(closeLabel).Disabled {
			t.Fatal("Close button remained disabled after GitSetPushRemote failure")
		}
		h.sendClick(center(h.pageHit(closeLabel).Bounds))
		pumpBusyFrame(t, h)
		if s.open {
			t.Fatal("Close button failed after GitSetPushRemote failure")
		}
	})
}
