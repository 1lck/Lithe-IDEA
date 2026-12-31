package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/vivaui/viva/gfx"
)

func queryCoreBranchProtectionDefaults(t *testing.T, client *core.Client) []core.BranchProtectionRule {
	t.Helper()
	res, err := client.GitBranchProtectionCheck(context.Background(), core.BranchProtectionCheckRequest{})
	if err != nil {
		t.Fatalf("GitBranchProtectionCheck({}) error = %v", err)
	}
	return res.EffectiveRules
}

func TestGitBranchProtectionDefaultsAndEmptyPersistenceAcrossReload(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: "dark", Language: "en"}); err != nil {
		t.Fatal(err)
	}
	client := core.NewClient()
	coreDefaults := queryCoreBranchProtectionDefaults(t, client)

	h := newHarnessWithOptions(t, Options{Kernel: &gitKernel{Client: client}, Store: prefs})
	p := h.openCommit(dir)

	defaultPolicy := h.app.branchProtectionPolicy(p, dir)
	if defaultPolicy.rules != nil || defaultPolicy.repositoryRules != nil {
		t.Fatalf("branchProtectionPolicy() = %+v, want nil pointers (defer to Core defaults)", defaultPolicy)
	}
	resolvedDefaults, err := resolveBranchProtectionRules(context.Background(), h.app.branchProtectionChecker(), defaultPolicy)
	if err != nil {
		t.Fatalf("resolveBranchProtectionRules() error = %v", err)
	}
	if !reflect.DeepEqual(resolvedDefaults, coreDefaults) {
		t.Fatalf("effective rules = %+v, want Core defaults %+v", resolvedDefaults, coreDefaults)
	}

	// Verify nil marshals with branchProtectionRules omitted.
	defaultJSON, err := json.Marshal(settings{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(defaultJSON), "branchProtectionRules") {
		t.Fatalf("default settings JSON unexpectedly contains branchProtectionRules: %s", defaultJSON)
	}

	// Verify deep-clone isolation on settings.clone().
	srcRules := []core.BranchProtectionRule{{Pattern: "main", BlockForcePush: true, Source: core.BranchProtectionSourceLocal}}
	orig := settings{BranchProtectionRules: &srcRules}
	cloned := orig.clone()
	srcRules[0].Pattern = "mutated"
	if cloned.BranchProtectionRules == nil || (*cloned.BranchProtectionRules)[0].Pattern != "main" {
		t.Fatalf("settings.clone() did not deep-clone BranchProtectionRules: %+v", cloned.BranchProtectionRules)
	}

	// Clearing all global rules persists as "branchProtectionRules":[] and never resurrects defaults on reload.
	h.app.setGitBranchProtectionRules(nil)
	h.app.flushSettings(settingsFlushTimeout, func() {})
	h.awaitWithin(settingsFlushTimeout, "settings save flush", func() bool {
		return h.app.settingsPublication.settingsSaveIdle() == nil
	})

	rawBytes, err := os.ReadFile(filepath.Join(prefs.Dir(), settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, rawBytes); err != nil {
		t.Fatalf("json.Compact(settings JSON) error = %v", err)
	}
	if !strings.Contains(compacted.String(), `"branchProtectionRules":[]`) {
		t.Fatalf("settings JSON = %s, want explicit \"branchProtectionRules\":[]", compacted.String())
	}
	if strings.Contains(compacted.String(), `"branchProtectionRules":null`) {
		t.Fatalf("settings JSON must never contain null: %s", compacted.String())
	}

	var saved settings
	ok, err := prefs.Load(settingsFile, &saved)
	if err != nil || !ok {
		t.Fatalf("prefs.Load(settingsFile) = ok:%v err:%v", ok, err)
	}
	if saved.BranchProtectionRules == nil || *saved.BranchProtectionRules == nil || len(*saved.BranchProtectionRules) != 0 {
		t.Fatalf("saved BranchProtectionRules = %#v, want non-nil pointer to empty slice", saved.BranchProtectionRules)
	}

	h2 := newHarnessWithOptions(t, Options{Kernel: &gitKernel{Client: client}, Store: prefs})
	p2 := h2.openCommit(dir)
	reloadedPolicy := h2.app.branchProtectionPolicy(p2, dir)
	if reloadedPolicy.rules == nil || len(*reloadedPolicy.rules) != 0 {
		t.Fatalf("reloaded branchProtectionPolicy() = %#v, want explicit empty rules", reloadedPolicy)
	}
	reloadedRules, err := resolveBranchProtectionRules(context.Background(), h2.app.branchProtectionChecker(), reloadedPolicy)
	if err != nil {
		t.Fatalf("resolveBranchProtectionRules(reloaded) error = %v", err)
	}
	if len(reloadedRules) != 0 {
		t.Fatalf("reloaded EffectiveRules = %+v, want empty (no resurrected defaults)", reloadedRules)
	}
}

func TestGitBranchProtectionGlobalAndPerRepoOverrides(t *testing.T) {
	requireTestGit(t)
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha := filepath.Join(parent, "alpha")
	beta := filepath.Join(parent, "beta")
	client := core.NewClient()
	coreDefaults := queryCoreBranchProtectionDefaults(t, client)

	h := newHarness(t, &gitKernel{Client: client})
	p := h.openWorkspaceFolder(parent)

	alphaRule := []core.BranchProtectionRule{{Pattern: "release/*", BlockDirectPush: true, Source: core.BranchProtectionSourceLocal}}
	h.app.setGitBranchProtectionRepoOverride(branchOrgRepoKey(p, alpha), alphaRule)
	// Explicit empty override on beta clears global rules and Core defaults for beta.
	h.app.setGitBranchProtectionRepoOverride(branchOrgRepoKey(p, beta), []core.BranchProtectionRule{})

	alphaPolicy := h.app.branchProtectionPolicy(p, alpha)
	if alphaPolicy.repositoryRules == nil || !reflect.DeepEqual(*alphaPolicy.repositoryRules, alphaRule) {
		t.Fatalf("alpha policy = %#v, want repository override %+v", alphaPolicy, alphaRule)
	}
	betaPolicy := h.app.branchProtectionPolicy(p, beta)
	if betaPolicy.repositoryRules == nil || len(*betaPolicy.repositoryRules) != 0 {
		t.Fatalf("beta policy = %#v, want explicit empty repository override", betaPolicy)
	}
	betaRules, err := resolveBranchProtectionRules(context.Background(), h.app.branchProtectionChecker(), betaPolicy)
	if err != nil || len(betaRules) != 0 {
		t.Fatalf("beta EffectiveRules = %+v (err=%v), want empty", betaRules, err)
	}

	snap := h.app.branchProtectionReposSnapshot()
	if len(snap) != 2 {
		t.Fatalf("branchProtectionReposSnapshot() len = %d, want 2 (%+v)", len(snap), snap)
	}

	// Clearing beta override falls back to Core defaults.
	h.app.clearGitBranchProtectionRepoOverride(branchOrgRepoKey(p, beta))
	clearedPolicy := h.app.branchProtectionPolicy(p, beta)
	if clearedPolicy.repositoryRules != nil {
		t.Fatalf("beta policy after clear = %#v, want repositoryRules nil", clearedPolicy)
	}
	clearedRules, err := resolveBranchProtectionRules(context.Background(), h.app.branchProtectionChecker(), clearedPolicy)
	if err != nil || !reflect.DeepEqual(clearedRules, coreDefaults) {
		t.Fatalf("beta EffectiveRules after clear = %+v (err=%v), want defaults %+v", clearedRules, err, coreDefaults)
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

	// Default rules on main (from Core): force push disabled with inline hint, direct push allowed.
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

func TestGitBranchProtectionSingleRepoPushDivergentTargetSwitch(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "clone", "--bare", dir, bare)
	gitRun(t, dir, "remote", "add", "origin", bare)
	gitRun(t, dir, "push", "-u", "origin", "main")
	gitRun(t, dir, "switch", "-q", "-c", "feature")
	gitRun(t, dir, "branch", "--set-upstream-to=origin/main", "feature")
	commitFile(t, dir, "feature.txt", "feature commit")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	// Protect main against direct and force push while leaving feature unprotected.
	h.app.setGitBranchProtectionRules([]core.BranchProtectionRule{
		{Pattern: "main", BlockForcePush: true, BlockDelete: true, BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
	})

	h.app.openPush(p, surfaceButton)
	h.awaitWithin(reviewTimeout, "divergent push preview", func() bool { return p.review.push.hasPrev && !p.review.push.loading })
	h.settleChain()

	lang := h.app.language()
	publishLabel := i18n.SharedFormat(lang, "git.pushDialog.publishSameName", map[string]string{"remote": "origin", "branch": "feature"})
	upstreamLabel := i18n.SharedFormat(lang, "git.pushDialog.pushToUpstream", map[string]string{"branch": "origin/main"})
	forceLabel := i18n.Shared(lang, "git.pushDialog.forcePush")
	pushBtnLabel := i18n.Shared(lang, "git.push")
	banner := i18n.SharedFormat(lang, "desktop.git.branchProtection.directPushBlocked", map[string]string{"branch": "main", "patterns": "main"})
	forceHint := i18n.Shared(lang, "git.pushDialog.forcePushHint")

	s := &p.review.push
	if s.preview.TargetKind != "divergent" || s.canPush() {
		t.Fatalf("initial divergent state = targetKind:%q canPush:%v, want divergent & false", s.preview.TargetKind, s.canPush())
	}

	// 1) Switch to Upstream (origin/main, protected): banner shown, Force Push and Push disabled.
	h.sendClick(center(h.pageHit(upstreamLabel).Bounds))
	h.awaitWithin(reviewTimeout, "upstream push preview", func() bool {
		return !s.loading && s.hasPrev && s.target == core.PushTargetUpstream && s.preview.RemoteBranch == "main"
	})
	h.settleChain()
	if s.canPush() || !h.showsWrapped(banner) {
		t.Fatalf("upstream main should block direct push: canPush=%v, banner=%v", s.canPush(), h.showsWrapped(banner))
	}
	if hit, ok := topmostPageHit(h, forceLabel, gfx.RoleCheckbox); !ok || !hit.Disabled {
		t.Fatalf("force checkbox on protected upstream = %+v (ok=%v), want Disabled=true", hit, ok)
	}
	if hit, ok := topmostPageHit(h, pushBtnLabel, gfx.RoleButton); !ok || !hit.Disabled {
		t.Fatalf("push button on protected upstream = %+v (ok=%v), want Disabled=true", hit, ok)
	}

	// 2) Switch to Publish (origin/feature, unprotected): banner clears, Force Push and Push enable.
	h.sendClick(center(h.pageHit(publishLabel).Bounds))
	h.awaitWithin(reviewTimeout, "publish push preview", func() bool {
		return !s.loading && s.hasPrev && s.target == core.PushTargetPublish && s.preview.RemoteBranch == "feature"
	})
	h.settleChain()
	if !s.canPush() || h.showsWrapped(banner) {
		t.Fatalf("publish feature should be allowed without banner: canPush=%v, banner=%v", s.canPush(), h.showsWrapped(banner))
	}
	forceHit, ok := topmostPageHit(h, forceLabel, gfx.RoleCheckbox)
	if !ok || forceHit.Disabled {
		t.Fatalf("force checkbox on unprotected publish = %+v (ok=%v), want Disabled=false", forceHit, ok)
	}
	if hit, ok := topmostPageHit(h, pushBtnLabel, gfx.RoleButton); !ok || hit.Disabled {
		t.Fatalf("push button on unprotected publish = %+v (ok=%v), want Disabled=false", hit, ok)
	}

	// 3) Enable Force Push on Publish, then switch back to Upstream -> s.force clears cleanly.
	h.sendClick(center(forceHit.Bounds))
	h.settleChain()
	if !s.force || !h.showsWrapped(forceHint) {
		t.Fatalf("expected force push checked with hint, force=%v", s.force)
	}
	h.sendClick(center(h.pageHit(upstreamLabel).Bounds))
	h.awaitWithin(reviewTimeout, "upstream reload clears force", func() bool {
		return !s.loading && s.hasPrev && s.target == core.PushTargetUpstream && s.preview.RemoteBranch == "main"
	})
	h.settleChain()
	if s.force || h.showsWrapped(forceHint) || !h.showsWrapped(banner) || s.canPush() {
		t.Fatalf("stale state after switching back to upstream: force=%v canPush=%v", s.force, s.canPush())
	}

	// 4) Switch back to Publish -> force stays false (no stale resurrect) and push succeeds.
	h.sendClick(center(h.pageHit(publishLabel).Bounds))
	h.awaitWithin(reviewTimeout, "publish reload after clear", func() bool {
		return !s.loading && s.hasPrev && s.target == core.PushTargetPublish && s.preview.RemoteBranch == "feature"
	})
	h.settleChain()
	if s.force || !s.canPush() {
		t.Fatalf("expected force=false and canPush=true on publish, got force=%v canPush=%v", s.force, s.canPush())
	}
	h.sendNamed(pushBtnLabel)
	h.awaitWithin(reviewTimeout, "divergent publish push", func() bool { return !s.busy && !s.open })
	if got, want := gitRun(t, bare, "rev-parse", "refs/heads/feature"), gitRun(t, dir, "rev-parse", "HEAD"); got != want {
		t.Fatalf("remote feature = %s, want pushed %s", got, want)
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
	betaCheck, ok := topmostPageHit(h, "beta", gfx.RoleCheckbox)
	if !ok || !betaCheck.Disabled || betaCheck.Checked {
		t.Fatalf("protected beta checkbox = %+v (ok=%v), want Disabled=true Checked=false", betaCheck, ok)
	}
	h.sendClick(center(betaCheck.Bounds))
	h.settleChain()
	if s.checked["beta"] {
		t.Fatalf("clicking disabled protected beta checkbox mutated checked state")
	}

	// Uncheck unprotected alpha -> Push button disables cleanly.
	alphaCheck, ok := topmostPageHit(h, "alpha", gfx.RoleCheckbox)
	if !ok || alphaCheck.Disabled || !alphaCheck.Checked {
		t.Fatalf("alpha checkbox = %+v (ok=%v), want Disabled=false Checked=true", alphaCheck, ok)
	}
	h.sendClick(center(alphaCheck.Bounds))
	h.settleChain()
	pushBtnLabel := i18n.Shared(lang, "desktop.git.pushAll.push")
	if pushBtn, ok := topmostPageHit(h, pushBtnLabel, gfx.RoleButton); !ok || !pushBtn.Disabled || s.canPushWorkspace() {
		t.Fatalf("push button with no pushable repos checked = %+v (ok=%v canPush=%v), want Disabled=true", pushBtn, ok, s.canPushWorkspace())
	}
	// Re-check alpha and push.
	h.sendClick(center(h.pageHit("alpha").Bounds))
	h.settleChain()

	h.sendNamed(pushBtnLabel)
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

	lang := h.app.language()

	// 0) Default Core policy (rules == nil) still triggers pre-check and blocks deleting origin/main.
	h.logRefMenu("origin/main")
	h.sendClick(center(h.popupHit(h.app.text.Branch.Delete)))
	b := &h.app.branch
	if b.dialog != branchDialogDelete || !b.deleteReport.isProtected(b.deleting[0]) {
		t.Fatalf("default policy did not mark origin/main protected: dialog=%v report=%+v", b.dialog, b.deleteReport)
	}
	h.app.cancelBranchDialog()
	h.settleChain()

	// Protect release-* against deletion.
	h.app.setGitBranchProtectionRules([]core.BranchProtectionRule{
		{Pattern: "release-*", BlockDelete: true, Source: core.BranchProtectionSourceLocal},
	})

	// 1) All selected branches are protected (single remote branch origin/release-1.0) -> Delete disabled.
	h.logRefMenu("origin/release-1.0")
	h.sendClick(center(h.popupHit(h.app.text.Branch.Delete)))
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

	// 2) Multi-branch all-protected batch: release-1.0 + origin/release-1.0 -> Delete disabled and confirmDelete is a no-op.
	h.clickLogRef("release-1.0")
	h.markLogRefs("origin/release-1.0")
	h.sendNamed(h.app.text.Git.DeleteBranch)
	if b.dialog != branchDialogDelete || len(b.deleting) != 2 {
		t.Fatalf("all-protected batch dialog = %v, deleting = %d; want 2", b.dialog, len(b.deleting))
	}
	allSkippedMsg := i18n.SharedFormat(lang, "desktop.branch.deleteProtectedAllSkipped", map[string]string{"count": "2"})
	if !h.showsWrapped(allSkippedMsg) {
		t.Fatalf("delete dialog missing all-protected warning %q", allSkippedMsg)
	}
	delBtn = popupHitInfo(t, h, h.app.text.Branch.DeleteButton)
	if !delBtn.Disabled {
		t.Fatalf("DeleteButton = %+v, want Disabled=true when all batch branches are protected", delBtn)
	}
	h.app.confirmDelete(p)
	if b.busy || b.dialog != branchDialogDelete {
		t.Fatalf("confirmDelete mutated all-protected dialog: busy=%v dialog=%v", b.busy, b.dialog)
	}
	h.app.cancelBranchDialog()
	h.settleChain()

	// 3) Mixed batch: scratch (unprotected) + release-1.0 (local protected) + origin/release-1.0 (remote protected).
	h.clickLogRef("scratch")
	h.markLogRefs("release-1.0", "origin/release-1.0")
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
}

func TestGitBranchProtectionConcurrentGlobalSettingsPublication(t *testing.T) {
	openPair := func(t *testing.T, initial settings) (string, *harness, *harness) {
		t.Helper()
		dir := t.TempDir()
		initial.Theme = "dark"
		initial.Language = "en"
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
		Pattern:     "hotfix/*",
		BlockDelete: true,
		Source:      core.BranchProtectionSourceLocal,
	}
	customRule := core.BranchProtectionRule{
		Pattern:         "custom",
		BlockDirectPush: true,
		Source:          core.BranchProtectionSourceLocal,
	}

	t.Run("reset_vs_concurrent_rule_edit_preserves_rules", func(t *testing.T) {
		initialRules := []core.BranchProtectionRule{releaseRule}
		dir, first, second := openPair(t, settings{
			BranchProtectionRules: &initialRules,
		})
		// Window A resets to defaults while Window B concurrently adds hotfix/* before draining.
		first.app.resetGitGlobalBranchProtection()
		wantRules := []core.BranchProtectionRule{releaseRule, hotfixRule}
		second.app.setGitBranchProtectionRules(wantRules)

		disk := flushAndLoad(t, dir, second, first)
		for owner, got := range map[string]settings{"first": first.app.settings, "second": second.app.settings, "disk": disk} {
			if got.BranchProtectionRules == nil || !slices.Equal(*got.BranchProtectionRules, wantRules) {
				t.Fatalf("%s = rules:%#v, want rules:%+v", owner, got.BranchProtectionRules, wantRules)
			}
		}
	})

	t.Run("clear_all_from_default_baseline_clears_concurrent_rules", func(t *testing.T) {
		dir, first, second := openPair(t, settings{})
		// Window A configures custom rules while Window B concurrently clears all rules to explicit empty.
		first.app.setGitBranchProtectionRules([]core.BranchProtectionRule{customRule})
		second.app.setGitBranchProtectionRules(nil)

		disk := flushAndLoad(t, dir, second, first)
		for owner, got := range map[string]settings{"first": first.app.settings, "second": second.app.settings, "disk": disk} {
			if got.BranchProtectionRules == nil || len(*got.BranchProtectionRules) != 0 {
				t.Fatalf("%s = rules:%#v, want non-nil pointer to empty slice", owner, got.BranchProtectionRules)
			}
		}
	})

	t.Run("concurrent_rule_edit_vs_reset_returns_to_nil", func(t *testing.T) {
		initialRules := []core.BranchProtectionRule{releaseRule}
		dir, first, second := openPair(t, settings{
			BranchProtectionRules: &initialRules,
		})
		// Window A edits rules while Window B concurrently resets to defaults before draining.
		first.app.setGitBranchProtectionRules([]core.BranchProtectionRule{releaseRule, hotfixRule})
		second.app.resetGitGlobalBranchProtection()

		disk := flushAndLoad(t, dir, second, first)
		for owner, got := range map[string]settings{"first": first.app.settings, "second": second.app.settings, "disk": disk} {
			if got.BranchProtectionRules != nil {
				t.Fatalf("%s = rules:%#v, want nil (Core defaults)", owner, got.BranchProtectionRules)
			}
		}
	})

	t.Run("single_pointer_overlay_and_external_reload_protection", func(t *testing.T) {
		customSlice := []core.BranchProtectionRule{customRule}
		releaseSlice := []core.BranchProtectionRule{releaseRule}

		dst := settings{BranchProtectionRules: &customSlice}
		overlayAppSettings(&dst, settings{BranchProtectionRules: nil}, map[string]uint64{"BranchProtectionRules": 1})
		if dst.BranchProtectionRules != nil {
			t.Fatalf("overlayAppSettings() = %#v, want nil", dst.BranchProtectionRules)
		}

		live := settings{BranchProtectionRules: nil}
		if overlayExternalAppSettings(&live, settings{BranchProtectionRules: &customSlice}, map[string]uint64{"BranchProtectionRules": 2}, true) {
			t.Fatalf("overlayExternalAppSettings() overwrote dirty BranchProtectionRules: %#v", live.BranchProtectionRules)
		}

		live = settings{BranchProtectionRules: &customSlice}
		if !overlayExternalAppSettings(&live, settings{BranchProtectionRules: &releaseSlice}, nil, true) {
			t.Fatal("overlayExternalAppSettings() expected change when reloading from disk")
		}
		if live.BranchProtectionRules == nil || !slices.Equal(*live.BranchProtectionRules, releaseSlice) {
			t.Fatalf("overlayExternalAppSettings() = %#v, want %+v", live.BranchProtectionRules, releaseSlice)
		}
	})
}

type failingBranchProtectionKernel struct {
	*gitKernel
	err error
}

func (k *failingBranchProtectionKernel) GitBranchProtectionCheck(context.Context, core.BranchProtectionCheckRequest) (core.BranchProtectionCheckResponse, error) {
	return core.BranchProtectionCheckResponse{}, k.err
}

func TestGitBranchProtectionFailClosedOnResolverError(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "clone", "--bare", dir, bare)
	gitRun(t, dir, "remote", "add", "origin", bare)
	gitRun(t, dir, "push", "-u", "origin", "main")
	gitRun(t, dir, "commit", "-am", "ahead")
	gitRun(t, dir, "branch", "scratch")

	kernel := &failingBranchProtectionKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		err:       errors.New("invalid stored branch protection rule"),
	}
	h := newHarness(t, kernel)
	p := h.openCommit(dir)

	// 1) Single-repo push preview fails closed.
	h.app.openPush(p, surfaceButton)
	h.awaitWithin(reviewTimeout, "failed push preview", func() bool { return !p.review.push.loading })
	if p.review.push.hasPrev || p.review.push.err == "" {
		t.Fatalf("loadPush must fail closed: hasPrev=%v err=%q", p.review.push.hasPrev, p.review.push.err)
	}
	h.app.closePush(p)
	h.settleChain()

	// 2) Workspace push preview fails closed.
	bindings := []core.WorkspaceCommitRepository{{ID: ".", Root: dir}}
	h.app.openWorkspacePush(p, bindings, map[string]string{".": "repo"}, nil, surfaceButton)
	h.awaitWithin(reviewTimeout, "failed workspace push preview", func() bool { return !p.review.workspacePush.loading })
	if len(p.review.workspacePush.repos) != 0 || p.review.workspacePush.err == "" {
		t.Fatalf("loadWorkspacePush must fail closed: repos=%d err=%q", len(p.review.workspacePush.repos), p.review.workspacePush.err)
	}
	h.app.closeWorkspacePush(p)
	h.settleChain()

	// 3) Branch delete confirmation fails closed without deleting scratch.
	ref := core.GitReference{FullName: "refs/heads/scratch", ShortName: "scratch", Kind: "local"}
	h.app.beginDelete(ref)
	h.settleChain()
	h.app.confirmDelete(p)
	h.awaitWithin(branchOperationTimeout, "failed branch delete", func() bool { return !h.app.branch.busy })
	if got := gitRun(t, dir, "branch", "--list", "scratch"); !strings.Contains(got, "scratch") {
		t.Fatalf("confirmDelete must fail closed and keep scratch, got %q", got)
	}
	if h.app.branch.deleteError == "" && len(h.app.notifications.list) == 0 {
		t.Fatalf("expected error reported when confirmDelete fails closed")
	}
}

func TestGitBranchProtectionStartupNormalizesOmittedSource(t *testing.T) {
	dir := t.TempDir()
	raw := `{
  "theme": "dark",
  "language": "en",
  "branchProtectionRules": [
    {"pattern": "main", "blockForcePush": true, "blockDelete": true, "blockDirectPush": false}
  ],
  "branchProtectionRepoOverrides": {
    "org.example/repo": [
      {"pattern": "release/*", "blockForcePush": true, "blockDelete": true, "blockDirectPush": true}
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	open := func() *harness {
		h := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en"}})
		h.settle()
		return h
	}
	first := open()
	if changed := diffAppSettings(first.app.settingsBase, first.app.settings); len(changed) != 0 {
		t.Fatalf("diffAppSettings(settingsBase, settings) at startup = %+v, want empty", changed)
	}
	if first.app.settings.BranchProtectionRules == nil || (*first.app.settings.BranchProtectionRules)[0].Source != core.BranchProtectionSourceLocal {
		t.Fatalf("startup BranchProtectionRules = %#v, want normalized source=%q", first.app.settings.BranchProtectionRules, core.BranchProtectionSourceLocal)
	}
	if ov := first.app.settings.BranchProtectionRepoOverrides["org.example/repo"]; len(ov) != 1 || ov[0].Source != core.BranchProtectionSourceLocal {
		t.Fatalf("startup BranchProtectionRepoOverrides = %#v, want normalized source=%q", first.app.settings.BranchProtectionRepoOverrides, core.BranchProtectionSourceLocal)
	}

	second := open()
	updatedRules := []core.BranchProtectionRule{
		{Pattern: "main", BlockForcePush: true, BlockDelete: true, Source: core.BranchProtectionSourceLocal},
		{Pattern: "hotfix/*", BlockDelete: true, Source: core.BranchProtectionSourceLocal},
	}
	otherOverride := []core.BranchProtectionRule{
		{Pattern: "staging/*", BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
	}
	second.app.setGitBranchProtectionRules(updatedRules)
	second.app.setGitBranchProtectionRepoOverride("org.example/other", otherOverride)

	// Window A saves an unrelated setting before draining Window B's updates.
	// Without startup source normalization, Window A would treat both branch
	// protection fields as locally dirty and overwrite Window B's edits.
	first.app.setVimMode(true)
	ctx, cancel := context.WithTimeout(t.Context(), settingsFlushTimeout)
	defer cancel()
	if err := first.app.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	second.app.drainSettings()
	first.app.drainSettings()

	var disk settings
	if found, err := store.At(dir).Load(settingsFile, &disk); err != nil || !found {
		t.Fatalf("store.Load(settingsFile) = found:%v err:%v", found, err)
	}
	wantOverrides := map[string][]core.BranchProtectionRule{
		"org.example/repo": {
			{Pattern: "release/*", BlockForcePush: true, BlockDelete: true, BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
		},
		"org.example/other": otherOverride,
	}
	for owner, got := range map[string]settings{"first": first.app.settings, "second": second.app.settings, "disk": disk} {
		if !got.VimMode {
			t.Fatalf("%s VimMode = false, want true", owner)
		}
		if got.BranchProtectionRules == nil || !slices.Equal(*got.BranchProtectionRules, updatedRules) {
			t.Fatalf("%s BranchProtectionRules = %#v, want %+v", owner, got.BranchProtectionRules, updatedRules)
		}
		if !reflect.DeepEqual(got.BranchProtectionRepoOverrides, wantOverrides) {
			t.Fatalf("%s BranchProtectionRepoOverrides = %#v, want %#v", owner, got.BranchProtectionRepoOverrides, wantOverrides)
		}
	}
}

func TestGitBranchProtectionNewTabsInheritOrLoadDefaults(t *testing.T) {
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	createProjectFiles(t, alpha, map[string]string{"a.txt": "a\n"})
	createProjectFiles(t, beta, map[string]string{"b.txt": "b\n"})
	noteFile := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(noteFile, []byte("standalone note\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	coreDefaults := queryCoreBranchProtectionDefaults(t, core.NewClient())

	t.Run("document_tab_inherits_defaults", func(t *testing.T) {
		h := newSessionHarness(t, t.TempDir(), nil)
		h.app.loadBranchProtectionDefaults()
		h.await("first tab branchProtectionDefaults", func() bool {
			return len(h.app.branchProtectionDefaults) > 0
		})
		wantDefaults := slices.Clone(h.app.branchProtectionDefaults)

		h.app.sessions.openDocumentTab(noteFile)
		if len(h.app.sessions.list) != 2 {
			t.Fatalf("sessions len = %d, want 2", len(h.app.sessions.list))
		}
		docTab := h.app.sessions.list[1]
		if !reflect.DeepEqual(docTab.branchProtectionDefaults, wantDefaults) {
			t.Fatalf("document tab branchProtectionDefaults = %+v, want %+v", docTab.branchProtectionDefaults, wantDefaults)
		}
		h.await("document tab opened", func() bool { return docTab.documentOnly && docTab.project != nil })
		h.settleTabs()
	})

	t.Run("restored_tab_inherits_defaults", func(t *testing.T) {
		h := newSessionHarness(t, t.TempDir(), nil)
		h.app.loadBranchProtectionDefaults()
		h.await("first tab branchProtectionDefaults", func() bool {
			return len(h.app.branchProtectionDefaults) > 0
		})
		wantDefaults := slices.Clone(h.app.branchProtectionDefaults)

		h.app.sessions.restoreProjects([]string{alpha, beta}, alpha)
		if len(h.app.sessions.list) != 2 {
			t.Fatalf("sessions len = %d, want 2", len(h.app.sessions.list))
		}
		restoredTab := h.app.sessions.list[1]
		if !reflect.DeepEqual(restoredTab.branchProtectionDefaults, wantDefaults) {
			t.Fatalf("restored tab branchProtectionDefaults = %+v, want %+v", restoredTab.branchProtectionDefaults, wantDefaults)
		}
		h.await("restored tabs opened", func() bool {
			return h.app.sessions.list[0].project != nil && restoredTab.project != nil
		})
		h.settleTabs()
	})

	t.Run("restored_tab_loads_defaults_when_unseeded", func(t *testing.T) {
		h := newSessionHarness(t, t.TempDir(), nil)
		if len(h.app.branchProtectionDefaults) != 0 {
			t.Fatalf("expected unseeded first tab, got %+v", h.app.branchProtectionDefaults)
		}
		h.app.sessions.restoreProjects([]string{alpha, beta}, alpha)
		h.await("restored tab loads branchProtectionDefaults", func() bool {
			return len(h.app.sessions.list) == 2 && len(h.app.sessions.list[1].branchProtectionDefaults) > 0
		})
		if !reflect.DeepEqual(h.app.sessions.list[1].branchProtectionDefaults, coreDefaults) {
			t.Fatalf("restored tab branchProtectionDefaults = %+v, want Core defaults %+v", h.app.sessions.list[1].branchProtectionDefaults, coreDefaults)
		}
		h.await("restored tabs opened", func() bool {
			return h.app.sessions.list[0].project != nil && h.app.sessions.list[1].project != nil
		})
		h.settleTabs()
	})
}
