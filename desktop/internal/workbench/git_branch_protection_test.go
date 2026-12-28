package workbench

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestGitBranchProtectionDefaultsAndEmptyPersistenceAcrossReload(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	prefs := store.At(t.TempDir())

	h := newHarnessWithOptions(t, Options{Kernel: &gitKernel{Client: core.NewClient()}, Store: prefs})
	p := h.openCommit(dir)

	defaults := h.app.effectiveBranchProtectionRules(p, dir)
	if !reflect.DeepEqual(defaults, core.DefaultBranchProtectionRules()) {
		t.Fatalf("effectiveBranchProtectionRules() = %+v, want defaults %+v", defaults, core.DefaultBranchProtectionRules())
	}

	// Clearing all global rules persists as explicitly empty and never resurrects defaults on reload.
	h.app.setGitBranchProtectionRules(nil)
	h.app.flushSettings(settingsFlushTimeout, func() {})
	h.awaitWithin(settingsFlushTimeout, "settings save flush", func() bool {
		return h.app.settingsPublication.settingsSaveIdle() == nil
	})

	var saved settings
	ok, err := prefs.Load(settingsFile, &saved)
	if err != nil || !ok {
		t.Fatalf("prefs.Load(settingsFile) = ok:%v err:%v", ok, err)
	}
	if !saved.BranchProtectionConfigured || len(saved.BranchProtectionRules) != 0 {
		t.Fatalf("saved settings = configured:%v rules:%+v, want configured:true and 0 rules", saved.BranchProtectionConfigured, saved.BranchProtectionRules)
	}

	h2 := newHarnessWithOptions(t, Options{Kernel: &gitKernel{Client: core.NewClient()}, Store: prefs})
	p2 := h2.openCommit(dir)
	if got := h2.app.effectiveBranchProtectionRules(p2, dir); len(got) != 0 {
		t.Fatalf("reloaded effectiveBranchProtectionRules() = %+v, want explicitly empty (no resurrected defaults)", got)
	}
}

func TestGitBranchProtectionGlobalAndPerRepoOverrides(t *testing.T) {
	requireTestGit(t)
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha := filepath.Join(parent, "alpha")
	beta := filepath.Join(parent, "beta")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)

	alphaRule := []core.BranchProtectionRule{{Pattern: "release/*", BlockDirectPush: true, Source: core.BranchProtectionSourceLocal}}
	h.app.setGitBranchProtectionRepoOverride(branchOrgRepoKey(p, alpha), alphaRule)
	// Explicit empty override on beta clears global rules for beta.
	h.app.setGitBranchProtectionRepoOverride(branchOrgRepoKey(p, beta), []core.BranchProtectionRule{})

	if got := h.app.effectiveBranchProtectionRules(p, alpha); !reflect.DeepEqual(got, alphaRule) {
		t.Fatalf("alpha rules = %+v, want %+v", got, alphaRule)
	}
	if got := h.app.effectiveBranchProtectionRules(p, beta); len(got) != 0 {
		t.Fatalf("beta rules = %+v, want explicit empty override", got)
	}

	snap := h.app.branchProtectionReposSnapshot()
	if len(snap) != 2 {
		t.Fatalf("branchProtectionReposSnapshot() len = %d, want 2 (%+v)", len(snap), snap)
	}

	// Clearing beta override falls back to global defaults.
	h.app.clearGitBranchProtectionRepoOverride(branchOrgRepoKey(p, beta))
	if got := h.app.effectiveBranchProtectionRules(p, beta); !reflect.DeepEqual(got, core.DefaultBranchProtectionRules()) {
		t.Fatalf("beta rules after clear = %+v, want defaults", got)
	}
}

func TestGitBranchProtectionSingleRepoPushDialog(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "clone", "--bare", dir, bare)
	gitRun(t, dir, "remote", "add", "origin", bare)
	gitRun(t, dir, "push", "-u", "origin", "main")
	gitRun(t, dir, "commit", "-am", "ahead")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	// Default rules on main: force push disabled with inline hint, direct push allowed.
	h.app.openPush(p, surfaceButton)
	h.awaitWithin(reviewTimeout, "push preview", func() bool { return p.review.push.hasPrev && !p.review.push.loading })
	h.settleChain()

	s := &p.review.push
	if s.force || !s.canPush() {
		t.Fatalf("push state = %+v, want force=false and canPush=true under default rules", s)
	}
	lang := h.app.language()
	inlineHint := i18n.SharedFormat(lang, "desktop.git.branchProtection.forcePushBlockedInline", map[string]string{"patterns": "main"})
	if !h.shows(inlineHint) {
		t.Fatalf("push dialog missing compact inline hint %q", inlineHint)
	}
	forceHit, ok := topmostPageHit(h, i18n.Shared(lang, "git.pushDialog.forcePush"), 0)
	if !ok || !forceHit.Disabled {
		t.Fatalf("force push checkbox hit = %+v (ok=%v), want Disabled=true", forceHit, ok)
	}
	h.app.closePush(p)
	h.settleChain()

	// Enable BlockDirectPush for main -> Push button disabled and danger banner displayed.
	h.app.setGitBranchProtectionRules([]core.BranchProtectionRule{
		{Pattern: "main", BlockForcePush: true, BlockDelete: true, BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
	})
	h.app.openPush(p, surfaceButton)
	h.awaitWithin(reviewTimeout, "push preview with direct push blocked", func() bool { return p.review.push.hasPrev && !p.review.push.loading })
	h.settleChain()

	if s.canPush() {
		t.Fatalf("canPush() = true, want false when BlockDirectPush is true")
	}
	banner := i18n.SharedFormat(lang, "desktop.git.branchProtection.directPushBlocked", map[string]string{"branch": "main", "patterns": "main"})
	if !h.showsWrapped(banner) {
		t.Fatalf("push dialog missing direct-push blocked banner %q", banner)
	}
	pushBtn, ok := topmostPageHit(h, i18n.Shared(lang, "git.push"), 0)
	if !ok || !pushBtn.Disabled {
		t.Fatalf("push button hit = %+v (ok=%v), want Disabled=true", pushBtn, ok)
	}

	// Verify localized failure message helper for Core's GitBranchProtectedError.
	protectedErr := &core.GitBranchProtectedError{
		Kernel: &core.Error{Command: "git.write", Code: core.CodeGitBranchProtected, Message: "blocked"},
		Violation: core.BranchProtectionViolation{
			Branch: "main",
			Action: core.BranchProtectionActionDirectPush,
			MatchedRules: []core.BranchProtectionMatch{
				{Pattern: "main", BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
			},
		},
	}
	if got, want := pushFailureReason(lang, protectedErr), i18n.SharedFormat(lang, "desktop.git.branchProtection.rejectedDirectPush", map[string]string{"branch": "main", "patterns": "main"}); got != want {
		t.Fatalf("pushFailureReason() = %q, want %q", got, want)
	}
}

func TestGitBranchProtectionWorkspacePushBlocksProtectedRepoAndPushesUnprotectedRepo(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	alphaRemote := pushedRepository(t, alpha, root, "alpha")
	betaRemote := pushedRepository(t, beta, root, "beta")
	commitFile(t, alpha, "a.txt", "alpha change")
	commitFile(t, beta, "b.txt", "beta change")
	betaBefore := remoteHead(t, betaRemote)

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(root)

	// Block direct push only on beta via per-repo override.
	h.app.setGitBranchProtectionRepoOverride(branchOrgRepoKey(p, beta), []core.BranchProtectionRule{
		{Pattern: "main", BlockForcePush: true, BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
	})

	bindings := []core.WorkspaceCommitRepository{
		{ID: "alpha", Root: alpha},
		{ID: "beta", Root: beta},
	}
	names := map[string]string{"alpha": "alpha", "beta": "beta"}
	h.app.openWorkspacePush(p, bindings, names, nil, surfaceButton)
	s := h.awaitWorkspacePush(p)
	h.settleChain()

	if !s.checked["alpha"] {
		t.Fatalf("expected unprotected alpha to be checked")
	}
	if s.checked["beta"] {
		t.Fatalf("expected protected beta to be unchecked")
	}
	if !s.canPushWorkspace() {
		t.Fatalf("expected canPushWorkspace() = true when alpha is ready and unchecked beta is excluded")
	}
	lang := h.app.language()
	blockedMsg := i18n.SharedFormat(lang, "desktop.git.branchProtection.workspaceDirectPushBlocked", map[string]string{"patterns": "main"})
	if !h.showsWrapped(blockedMsg) {
		t.Fatalf("workspace push dialog missing inline blocked message %q", blockedMsg)
	}

	h.sendNamed(i18n.Shared(lang, "desktop.git.pushAll.push"))
	h.awaitWithin(reviewTimeout, "workspace push", func() bool { return !s.busy && !s.open })

	if got, want := remoteHead(t, alphaRemote), gitRun(t, alpha, "rev-parse", "HEAD"); got != want {
		t.Fatalf("alpha remote = %s, want pushed %s", got, want)
	}
	if got := remoteHead(t, betaRemote); got != betaBefore {
		t.Fatalf("beta remote = %s, want untouched %s", got, betaBefore)
	}
}

func TestGitBranchProtectionDeleteDialogAllProtectedAndMixedBatch(t *testing.T) {
	if got := branchNameForProtection(core.GitReference{FullName: "refs/remotes/origin/release/1.0", ShortName: "origin/release/1.0", Kind: "remote"}); got != "release/1.0" {
		t.Fatalf("branchNameForProtection(origin/release/1.0) = %q, want release/1.0", got)
	}
	h, p, dir, other := branchDeleteFixture(t)
	gitRun(t, dir, "branch", "release-1.0")
	gitRun(t, dir, "branch", "scratch")
	h.publishBranch(t, dir, other, "release-1.0")

	// Protect release-* against deletion.
	h.app.setGitBranchProtectionRules([]core.BranchProtectionRule{
		{Pattern: "release-*", BlockDelete: true, Source: core.BranchProtectionSourceLocal},
	})
	lang := h.app.language()

	// 1) All selected branches are protected (single remote branch origin/release-1.0) -> Delete disabled.
	h.logRefMenu("origin/release-1.0")
	h.sendClick(center(h.popupHit(h.app.text.Branch.Delete)))
	b := &h.app.branch
	if b.dialog != branchDialogDelete {
		t.Fatalf("dialog = %v, want branchDialogDelete", b.dialog)
	}
	singleMsg := i18n.SharedFormat(lang, "desktop.branch.deleteProtectedSingle", map[string]string{
		"branch": "origin/release-1.0", "patterns": "release-*",
	})
	if !h.showsWrapped(singleMsg) {
		t.Fatalf("delete dialog missing protected warning %q", singleMsg)
	}
	delBtn := popupHitInfo(t, h, h.app.text.Branch.DeleteButton)
	if !delBtn.Disabled {
		t.Fatalf("DeleteButton = %+v, want Disabled=true when all selected branches are protected", delBtn)
	}
	h.app.cancelBranchDialog()
	h.settleChain()

	// 2) Mixed batch: scratch (unprotected) + release-1.0 (local protected) + origin/release-1.0 (remote protected).
	h.markLogRefs("scratch", "release-1.0", "origin/release-1.0")
	h.sendNamed(h.app.text.Git.DeleteBranch)
	if b.dialog != branchDialogDelete || len(b.deleting) != 3 {
		t.Fatalf("dialog = %v, deleting = %d; want 3", b.dialog, len(b.deleting))
	}
	mixedMsg := i18n.SharedFormat(lang, "desktop.branch.deleteProtectedSomeSkipped", map[string]string{
		"protected": strconv.Itoa(2),
		"deletable": strconv.Itoa(1),
	})
	if !h.showsWrapped(mixedMsg) {
		t.Fatalf("delete dialog missing skip summary %q", mixedMsg)
	}
	delBtn = popupHitInfo(t, h, h.app.text.Branch.DeleteButton)
	if delBtn.Disabled {
		t.Fatalf("DeleteButton should stay enabled when at least one branch is unprotected")
	}

	h.sendClick(center(delBtn.Bounds))
	h.awaitWithin(branchOperationTimeout, "mixed deletion", func() bool { return !b.busy && b.dialog == branchDialogNone })
	h.awaitLogReady(p)

	if got := gitRun(t, dir, "branch", "--list", "scratch"); got != "" {
		t.Fatalf("unprotected scratch should be deleted, got %q", got)
	}
	if got := gitRun(t, dir, "branch", "--list", "release-1.0"); !strings.Contains(got, "release-1.0") {
		t.Fatalf("protected local release-1.0 should remain, got %q", got)
	}
	if got := remoteHeads(t, dir, "release-1.0"); got == "" {
		t.Fatalf("protected remote origin/release-1.0 should remain on origin")
	}
}

func TestGitBranchProtectionWorkspaceRollbackExemptsProtectedBranch(t *testing.T) {
	requireTestGit(t)
	parent := newWorkspaceFolder(t, "alpha")
	alpha := filepath.Join(parent, "alpha")
	gitRun(t, alpha, "branch", "rollback-feature", "HEAD")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)

	// Protect every branch including rollback-* against deletion.
	h.app.setGitBranchProtectionRules([]core.BranchProtectionRule{
		{Pattern: "**", BlockForcePush: true, BlockDelete: true, BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
	})

	// Rollback of a newly created branch in a failed multi-repo creation must omit branch protection.
	w := commonWrite{
		repos: p.workspaceRepositories(),
		done: []core.WorkspaceBranchStep{
			{
				Repository: p.workspaceRepositories()[0].id,
				Rollback: []core.WorkspaceBranchRollback{
					{
						Operation: core.WorkspaceRollbackDeleteBranch,
						Reference: core.GitReference{FullName: "refs/heads/rollback-feature", ShortName: "rollback-feature", Kind: "local"},
					},
				},
			},
		},
	}
	rolled, failed, err := rollbackCommonSteps(context.Background(), h.app.kernel, &w)
	if err != nil || failed != "" || !slices.Equal(rolled, []string{p.workspaceRepositories()[0].id}) {
		t.Fatalf("rollbackCommonSteps() = rolled:%v failed:%q err:%v, want rollback to succeed despite ** protection", rolled, failed, err)
	}
	if got := gitRun(t, alpha, "branch", "--list", "rollback-feature"); got != "" {
		t.Fatalf("rollback-feature was not deleted by rollback: %q", got)
	}
	_ = os.ErrNotExist
}

func TestGitBranchProtectionConcurrentGlobalSettingsPublication(t *testing.T) {
	openPair := func(t *testing.T, initial settings) (string, *harness, *harness) {
		t.Helper()
		dir := t.TempDir()
		if err := store.At(dir).Save(settingsFile, initial); err != nil {
			t.Fatal(err)
		}
		open := func() *harness {
			h := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en"}})
			h.settle()
			return h
		}
		return dir, open(), open()
	}

	flushAndLoad := func(t *testing.T, dir string, publisher, other *harness) settings {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), settingsFlushTimeout)
		defer cancel()
		if err := publisher.app.queueSettingsSave().wait(ctx); err != nil {
			t.Fatal(err)
		}
		other.app.drainSettings()
		var disk settings
		if found, err := store.At(dir).Load(settingsFile, &disk); err != nil || !found {
			t.Fatalf("store.Load(settingsFile) = found:%v err:%v", found, err)
		}
		return disk
	}

	releaseRule := core.BranchProtectionRule{
		Pattern:        "release/*",
		BlockForcePush: true,
		Source:         core.BranchProtectionSourceLocal,
	}
	hotfixRule := core.BranchProtectionRule{
		Pattern:        "hotfix/*",
		BlockDelete:    true,
		Source:         core.BranchProtectionSourceLocal,
	}
	customRule := core.BranchProtectionRule{
		Pattern:         "custom",
		BlockDirectPush: true,
		Source:          core.BranchProtectionSourceLocal,
	}

	t.Run("reset_vs_concurrent_rule_edit_keeps_configured_true", func(t *testing.T) {
		dir, first, second := openPair(t, settings{
			BranchProtectionConfigured: true,
			BranchProtectionRules:      []core.BranchProtectionRule{releaseRule},
		})
		// Window A resets to defaults while Window B concurrently adds hotfix/* before draining.
		first.app.resetGitGlobalBranchProtection()
		wantRules := []core.BranchProtectionRule{releaseRule, hotfixRule}
		second.app.setGitBranchProtectionRules(wantRules)

		disk := flushAndLoad(t, dir, second, first)
		for owner, got := range map[string]settings{"first": first.app.settings, "second": second.app.settings, "disk": disk} {
			if !got.BranchProtectionConfigured || !slices.Equal(got.BranchProtectionRules, wantRules) {
				t.Fatalf("%s = configured:%v rules:%+v, want configured:true rules:%+v", owner, got.BranchProtectionConfigured, got.BranchProtectionRules, wantRules)
			}
		}
	})

	t.Run("clear_all_from_unconfigured_baseline_clears_concurrent_rules", func(t *testing.T) {
		dir, first, second := openPair(t, settings{})
		// Window A configures custom rules while Window B concurrently clears all rules to explicit empty.
		first.app.setGitBranchProtectionRules([]core.BranchProtectionRule{customRule})
		second.app.setGitBranchProtectionRules(nil)

		disk := flushAndLoad(t, dir, second, first)
		for owner, got := range map[string]settings{"first": first.app.settings, "second": second.app.settings, "disk": disk} {
			if !got.BranchProtectionConfigured || len(got.BranchProtectionRules) != 0 {
				t.Fatalf("%s = configured:%v rules:%+v, want configured:true and 0 rules", owner, got.BranchProtectionConfigured, got.BranchProtectionRules)
			}
		}
	})

	t.Run("concurrent_rule_edit_vs_reset_clears_orphaned_rules", func(t *testing.T) {
		dir, first, second := openPair(t, settings{
			BranchProtectionConfigured: true,
			BranchProtectionRules:      []core.BranchProtectionRule{releaseRule},
		})
		// Window A edits rules while Window B concurrently resets to defaults before draining.
		first.app.setGitBranchProtectionRules([]core.BranchProtectionRule{releaseRule, hotfixRule})
		second.app.resetGitGlobalBranchProtection()

		disk := flushAndLoad(t, dir, second, first)
		for owner, got := range map[string]settings{"first": first.app.settings, "second": second.app.settings, "disk": disk} {
			if got.BranchProtectionConfigured || got.BranchProtectionRules != nil {
				t.Fatalf("%s = configured:%v rules:%+v, want configured:false rules:nil", owner, got.BranchProtectionConfigured, got.BranchProtectionRules)
			}
		}
	})

	t.Run("atomic_pair_overlay_and_external_reload_protection", func(t *testing.T) {
		// overlayAppSettings treats either field key as covering the pair and normalizes Configured=false.
		dst := settings{
			BranchProtectionConfigured: true,
			BranchProtectionRules:      []core.BranchProtectionRule{customRule},
		}
		overlayAppSettings(&dst, settings{
			BranchProtectionConfigured: false,
			BranchProtectionRules:      []core.BranchProtectionRule{releaseRule},
		}, map[string]uint64{"BranchProtectionConfigured": 1})
		if dst.BranchProtectionConfigured || dst.BranchProtectionRules != nil {
			t.Fatalf("overlayAppSettings() = configured:%v rules:%+v, want configured:false rules:nil", dst.BranchProtectionConfigured, dst.BranchProtectionRules)
		}

		// overlayExternalAppSettings protects both fields when either is dirty.
		live := settings{
			BranchProtectionConfigured: false,
			BranchProtectionRules:      nil,
		}
		if overlayExternalAppSettings(&live, settings{
			BranchProtectionConfigured: true,
			BranchProtectionRules:      []core.BranchProtectionRule{customRule},
		}, map[string]uint64{"BranchProtectionConfigured": 2}, true) {
			t.Fatalf("overlayExternalAppSettings() overwrote dirty BranchProtection pair: %+v", live)
		}

		// Clean external reload normalizes contradictory {Configured: false, Rules: non-empty}.
		live = settings{
			BranchProtectionConfigured: true,
			BranchProtectionRules:      []core.BranchProtectionRule{customRule},
		}
		if !overlayExternalAppSettings(&live, settings{
			BranchProtectionConfigured: false,
			BranchProtectionRules:      []core.BranchProtectionRule{releaseRule},
		}, nil, true) {
			t.Fatal("overlayExternalAppSettings() expected change when resetting from disk")
		}
		if live.BranchProtectionConfigured || live.BranchProtectionRules != nil {
			t.Fatalf("overlayExternalAppSettings() = configured:%v rules:%+v, want configured:false rules:nil", live.BranchProtectionConfigured, live.BranchProtectionRules)
		}
	})
}
