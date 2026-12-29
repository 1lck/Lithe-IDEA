package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// addBareRemote attaches a bare remote named origin to dir, pushes main, and sets its upstream.
func addBareRemote(t *testing.T, dir string) string {
	t.Helper()
	remote := filepath.Join(t.TempDir(), filepath.Base(dir)+".git")
	gitRun(t, filepath.Dir(remote), "init", "--bare", "-b", "main", remote)
	gitRun(t, dir, "remote", "add", "origin", remote)
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	return remote
}

// pushRemoteCommit clones remote, commits a new file on main, and pushes it back, returning the
// new commit hash.
func pushRemoteCommit(t *testing.T, remote, file, message string) string {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "clone")
	gitRun(t, filepath.Dir(clone), "clone", "-q", "-b", "main", remote, clone)
	gitRun(t, clone, "config", "user.name", "Test")
	gitRun(t, clone, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(clone, file), []byte(message+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, clone, "add", file)
	gitRun(t, clone, "commit", "-q", "-m", message)
	gitRun(t, clone, "push", "-q", "origin", "main")
	return strings.TrimSpace(gitRun(t, clone, "rev-parse", "HEAD"))
}

// The multi-repository branch popup offers Update Project, Commit, Push, Pull, and New Branch
// (enabled while every repository is on the same common branch), and shows Fetch while searching.
func TestWorkspaceBranchPopupShowsSharedActionsAndOpensPushAndPull(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	addBareRemote(t, alpha)
	addBareRemote(t, beta)

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.openCommonBranches()

	lang := h.app.language()
	updateLabel := i18n.Shared(lang, "desktop.branch.updateProject")
	commitLabel := i18n.Shared(lang, "desktop.command.commit")
	pushLabel := i18n.Shared(lang, "git.contextMenu.push")
	pullLabel := h.app.text.Sync.Pull.MenuItem
	newBranchLabel := h.app.text.Branch.NewBranch
	fetchLabel := h.app.text.Git.Fetch

	for _, label := range []string{updateLabel, commitLabel, pushLabel, pullLabel, newBranchLabel} {
		if !h.shows(label) {
			t.Fatalf("multi-repository branch popup does not show %q", label)
		}
	}
	if h.shows(fetchLabel) {
		t.Fatalf("Fetch should stay hidden until searched")
	}

	// Push opens the workspace Push Commits dialog covering both repositories.
	h.sendNamed(pushLabel)
	h.settleUntil("workspace push review", func() bool {
		return p.review.workspacePush.open && p.review.workspacePush.reviewed
	})
	if len(p.review.workspacePush.repos) != 2 {
		t.Fatalf("workspace push repos = %d, want 2", len(p.review.workspacePush.repos))
	}
	h.app.closeWorkspacePush(p)
	h.settle()

	// Pull opens the Pull dialog with both repositories available.
	h.openCommonBranches()
	h.sendNamed(pullLabel)
	h.settleUntil("pull dialog", func() bool {
		return p.log.sync.dialog == syncDialogPull && !p.log.sync.pull.loading
	})
	if len(p.log.sync.pull.repos) != 2 {
		t.Fatalf("pull dialog repos = %d, want 2", len(p.log.sync.pull.repos))
	}
	p.log.sync.dialog = syncDialogNone
	h.settle()

	// New Branch opens the across-workspace create dialog when both repositories share main.
	h.openCommonBranches()
	h.sendNamed(newBranchLabel)
	h.settle()
	if h.app.branch.dialog != branchDialogCreate || !h.app.branch.across || h.app.branch.target.ShortName != "main" {
		t.Fatalf("new branch dialog = (%v, across=%v, target=%q), want (create, true, main)",
			h.app.branch.dialog, h.app.branch.across, h.app.branch.target.ShortName)
	}
	h.app.cancelBranchDialog()
	h.settle()

	// When repositories are on different branches, New Branch stays visible but disabled.
	gitRun(t, beta, "switch", "-q", "-c", "develop")
	h.openCommonBranches()
	hit := h.pageHit(newBranchLabel)
	if !hit.Disabled {
		t.Fatalf("New Branch should be disabled when repositories are on different branches")
	}
}

// Update Project fast-forwards every repository in the workspace and reports when all are up to
// date on a second run.
func TestWorkspaceBranchPopupUpdateProjectFastForwardsAllRepositories(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	remoteAlpha := addBareRemote(t, alpha)
	remoteBeta := addBareRemote(t, beta)

	wantAlpha := pushRemoteCommit(t, remoteAlpha, "a.txt", "upstream alpha")
	wantBeta := pushRemoteCommit(t, remoteBeta, "b.txt", "upstream beta")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.openCommonBranches()

	lang := h.app.language()
	updateLabel := i18n.Shared(lang, "desktop.branch.updateProject")
	h.sendNamed(updateLabel)
	h.awaitWithin(syncTimeout, "workspace update", func() bool { return !p.log.sync.active() })
	h.settle()

	if got := strings.TrimSpace(gitRun(t, alpha, "rev-parse", "HEAD")); got != wantAlpha {
		t.Fatalf("alpha HEAD = %s, want %s", got, wantAlpha)
	}
	if got := strings.TrimSpace(gitRun(t, beta, "rev-parse", "HEAD")); got != wantBeta {
		t.Fatalf("beta HEAD = %s, want %s", got, wantBeta)
	}
	sep := i18n.Shared(lang, "desktop.branch.repositorySeparator")
	wantNotice := i18n.SharedFormat(lang, "desktop.sync.workspaceUpdated", map[string]string{
		"repositories": "alpha" + sep + "beta",
	})
	if h.app.notice != wantNotice {
		t.Fatalf("notice = %q, want %q", h.app.notice, wantNotice)
	}

	// Running Update Project again when everything is up to date reports up-to-date.
	h.openCommonBranches()
	h.sendNamed(updateLabel)
	h.awaitWithin(syncTimeout, "workspace update up-to-date", func() bool { return !p.log.sync.active() })
	h.settle()
	wantUpToDate := i18n.Shared(lang, "desktop.sync.workspaceUpToDate")
	if h.app.notice != wantUpToDate {
		t.Fatalf("notice = %q, want %q", h.app.notice, wantUpToDate)
	}
}

// A diverged repository does not block Update Project from updating the other repositories, and
// the notification names the diverged repository for manual resolution.
func TestWorkspaceBranchPopupUpdateProjectReportsDivergedAndStillUpdatesOthers(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	remoteAlpha := addBareRemote(t, alpha)
	remoteBeta := addBareRemote(t, beta)

	wantAlpha := pushRemoteCommit(t, remoteAlpha, "a.txt", "upstream alpha")
	pushRemoteCommit(t, remoteBeta, "remote-b.txt", "upstream beta")
	if err := os.WriteFile(filepath.Join(beta, "local-b.txt"), []byte("local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, beta, "add", "local-b.txt")
	gitRun(t, beta, "commit", "-q", "-m", "local beta")
	wantBetaLocal := strings.TrimSpace(gitRun(t, beta, "rev-parse", "HEAD"))

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.openCommonBranches()

	lang := h.app.language()
	h.sendNamed(i18n.Shared(lang, "desktop.branch.updateProject"))
	h.awaitWithin(syncTimeout, "workspace update with diverged repo", func() bool { return !p.log.sync.active() })
	h.settle()

	if got := strings.TrimSpace(gitRun(t, alpha, "rev-parse", "HEAD")); got != wantAlpha {
		t.Fatalf("alpha HEAD = %s, want %s", got, wantAlpha)
	}
	if got := strings.TrimSpace(gitRun(t, beta, "rev-parse", "HEAD")); got != wantBetaLocal {
		t.Fatalf("beta HEAD changed to %s, want local %s untouched", got, wantBetaLocal)
	}
	wantNotice := i18n.SharedFormat(lang, "desktop.sync.workspaceUpdateDiverged", map[string]string{
		"repositories": "beta",
	})
	if h.app.notice != wantNotice {
		t.Fatalf("notice = %q, want %q", h.app.notice, wantNotice)
	}
}

// Searching for Fetch in the multi-repository branch popup reveals Fetch and fetches every
// repository's remotes.
func TestWorkspaceBranchPopupFetchAllFromSearch(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	remoteAlpha := addBareRemote(t, alpha)
	remoteBeta := addBareRemote(t, beta)

	for _, remote := range []string{remoteAlpha, remoteBeta} {
		clone := filepath.Join(t.TempDir(), "clone")
		gitRun(t, filepath.Dir(clone), "clone", "-q", "-b", "main", remote, clone)
		gitRun(t, clone, "checkout", "-q", "-b", "remote-only")
		gitRun(t, clone, "push", "-q", "origin", "remote-only")
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.openCommonBranches()

	fetchLabel := h.app.text.Git.Fetch
	h.app.branch.search.SetText(fetchLabel)
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !h.shows(fetchLabel) {
		t.Fatalf("searching %q did not reveal Fetch action", fetchLabel)
	}
	h.sendNamed(fetchLabel)
	h.awaitWithin(syncTimeout, "workspace fetch", func() bool { return !p.log.sync.active() })
	h.settle()

	for _, dir := range []string{alpha, beta} {
		refs := gitRun(t, dir, "branch", "-r", "--format=%(refname:short)")
		if !strings.Contains(refs, "origin/remote-only") {
			t.Fatalf("%s remote branches = %q, want origin/remote-only", filepath.Base(dir), refs)
		}
	}
	wantNotice := i18n.Shared(h.app.language(), "desktop.sync.workspaceFetched")
	if h.app.notice != wantNotice {
		t.Fatalf("notice = %q, want %q", h.app.notice, wantNotice)
	}
}
