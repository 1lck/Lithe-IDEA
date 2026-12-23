package workbench

import (
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestPullRemoteSwitchRequiresExplicitBranch(t *testing.T) {
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	for _, remote := range []string{"origin", "upstream"} {
		bare := filepath.Join(t.TempDir(), remote+".git")
		gitRun(t, dir, "clone", "--bare", dir, bare)
		gitRun(t, dir, "remote", "add", remote, bare)
		if remote == "upstream" {
			gitRun(t, bare, "branch", "aaa", "main")
		}
		gitRun(t, dir, "fetch", remote)
	}
	gitRun(t, dir, "branch", "-u", "origin/main", "main")
	other := filepath.Join(t.TempDir(), "other")
	gitRun(t, dir, "clone", gitRun(t, dir, "remote", "get-url", "upstream"), other)
	publishCommit(t, other, "upstream-only.txt")
	h, p := openGitLogFixture(t, dir)
	h.app.openPullDialog(p)
	pull := &p.log.sync.pull
	h.await("pull sources", func() bool { return !pull.loading })
	labels := h.app.text.Sync.Pull
	if _, source, _, ok := pull.selection(); !ok || source.FullName != "refs/remotes/origin/main" {
		t.Fatalf("initial source = %+v", source)
	}
	h.clickNamed(labels.Remote)
	h.clickNamed("upstream")
	branches := pull.pickedBranches()
	if len(branches) < 2 || branches[0].ShortName == "upstream/main" {
		t.Fatalf("expected another branch before upstream/main, got %+v", branches)
	}
	if _, source, _, ok := pull.selection(); ok || !h.pageHit(labels.Button).Disabled {
		t.Fatalf("switching remote enabled Pull without a branch choice: %+v", source)
	}
	h.clickNamed(labels.RemoteBranch)
	h.clickNamed("upstream/main")
	if _, source, _, ok := pull.selection(); !ok || source.FullName != "refs/remotes/upstream/main" || h.pageHit(labels.Button).Disabled {
		t.Fatalf("explicit source = %+v", source)
	}
	h.clickNamed(labels.Button)
	h.await("pull from selected remote", func() bool { return p.log.sync.dialog == syncDialogNone && !p.log.sync.active() })
	if got, want := gitRun(t, dir, "rev-parse", "HEAD"), gitRun(t, other, "rev-parse", "HEAD"); got != want {
		t.Fatalf("HEAD = %s, want upstream/main %s", got, want)
	}
	if got := gitRun(t, dir, "rev-parse", "--abbrev-ref", "main@{upstream}"); got != "origin/main" {
		t.Fatalf("one-off pull changed tracking to %q", got)
	}
}

// Both remotes have main. Only origin/main shares the local tip when tracking changes.
func TestLogSwitchUpstreamAcrossSameNamedRemoteBranches(t *testing.T) {
	dir := newTestRepository(t)
	addRemote := func(name string) string {
		t.Helper()
		bare := filepath.Join(t.TempDir(), name+".git")
		gitRun(t, dir, "clone", "--bare", dir, bare)
		gitRun(t, dir, "remote", "add", name, bare)
		gitRun(t, dir, "fetch", name)
		return bare
	}
	fork := addRemote("upstream")
	gitRun(t, dir, "commit", "-am", "second")
	origin := addRemote("origin")
	tip := gitRun(t, dir, "rev-parse", "HEAD")
	gitRun(t, dir, "branch", "-u", "origin/main", "main")
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	if got := h.app.logView.upstreams(&p.log)["main"]; got != "origin/main" {
		t.Fatalf("initial graph upstream = %q", got)
	}
	h.logRefMenu("main")
	h.click(center(h.popupHit(h.shared("native.trackingBranch"))))
	h.click(center(h.popupHit("upstream")))
	h.click(center(h.popupHit("main")))
	h.await("updated tracking reference", func() bool {
		return !h.app.branch.busy && !p.log.loading && p.log.currentReference().UpstreamShortName == "upstream/main"
	})
	if got := gitRun(t, dir, "rev-parse", "--abbrev-ref", "main@{upstream}"); got != "upstream/main" {
		t.Fatalf("main tracks %q", got)
	}
	if got := h.app.logView.upstreams(&p.log)["main"]; got != "upstream/main" {
		t.Fatalf("graph still uses %q after switching upstream", got)
	}

	h.app.openPush(p, surfaceButton)
	s := &p.review.push
	h.await("push preview", func() bool { return !s.loading })
	if !s.canPush() || s.preview.Remote != "upstream" || s.preview.RemoteBranch != "main" {
		t.Fatalf("unexpected preview %+v, error %q", s.preview, s.err)
	}
	h.clickNamed(h.shared("git.push"))
	h.await("push to upstream", func() bool { return !s.busy && !s.open && !p.log.sync.active() && !p.log.loading })
	if got := gitRun(t, fork, "rev-parse", "main"); got != tip {
		t.Fatalf("upstream/main = %s, want %s", got, tip)
	}

	other := filepath.Join(t.TempDir(), "other")
	gitRun(t, dir, "clone", fork, other)
	publishCommit(t, other, "from-upstream.txt")
	h.app.openPullDialog(p)
	h.await("pull sources", func() bool { return !p.log.sync.pull.loading })
	_, source, _, ok := p.log.sync.pull.selection()
	if !ok || source.FullName != "refs/remotes/upstream/main" {
		t.Fatalf("pull source = %+v", source)
	}
	h.clickNamed(h.app.text.Sync.Pull.Button)
	h.await("pull from upstream", func() bool { return p.log.sync.dialog == syncDialogNone && !p.log.sync.active() })
	if got, want := gitRun(t, dir, "rev-parse", "HEAD"), gitRun(t, fork, "rev-parse", "main"); got != want {
		t.Fatalf("HEAD = %s, want upstream/main %s", got, want)
	}
	if got := gitRun(t, origin, "rev-parse", "main"); got != tip {
		t.Fatalf("origin/main changed to %s", got)
	}
}
