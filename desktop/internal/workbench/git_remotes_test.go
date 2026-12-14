package workbench

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestManageRemotesNestedOnly(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	for _, name := range []string{"alpha", "beta"} {
		gitRun(t, filepath.Join(parent, name), "remote", "add", "origin", "https://example.invalid/"+name)
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.app.openGitRemotes(p, surfacePalette)
	s := &p.remotes
	h.settleUntil("read nested remotes", func() bool { return !s.loading })
	if len(s.remotes) != 1 || s.remotes[0].URL != "https://example.invalid/alpha" {
		t.Fatalf("initial remotes = %+v, err=%q", s.remotes, s.loadErr)
	}
	h.clickNamed(h.app.text.Sync.Pull.Repository)
	h.clickNamed("beta")
	h.settleUntil("switch repository", func() bool { return !s.loading })
	if len(s.remotes) != 1 || s.remotes[0].URL != "https://example.invalid/beta" {
		t.Fatalf("selected remotes = %+v", s.remotes)
	}
	h.app.openGitRemoteForm(p, gitRemoteRemoveForm)
	h.app.submitGitRemoteForm(p)
	h.settleUntil("remove from beta", func() bool { return !s.loading && !s.running })
	if gitRun(t, filepath.Join(parent, "alpha"), "remote") != "origin" || gitRun(t, filepath.Join(parent, "beta"), "remote") != "" {
		t.Fatal("wrong repository changed")
	}
}

// remoteURLs is each remote's name with its fetch and push URLs, which tells two lists of
// remotes apart.
func remoteURLs(remotes []core.GitRemote) []string {
	out := make([]string, 0, len(remotes))
	for _, remote := range remotes {
		out = append(out, remote.Name+" "+strings.Join(remote.URLs, ",")+" push="+strings.Join(remote.PushURLs, ","))
	}
	return out
}

// TestManageRemotesAddsEditsAndRemovesRemotes drives the Manage Remotes dialog against a real
// repository: an add, an edit that renames, repoints, adds a second fetch URL and a push URL and
// reorders them, an edit that clears the push URLs, a refused add that keeps the form open with
// Git's reason, and a removal.
func TestManageRemotesAddsEditsAndRemovesRemotes(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	s := &p.remotes
	settled := func(what string) {
		t.Helper()
		h.await(what, func() bool { return !s.loading && !s.running })
		h.settle()
	}
	remotes := func() []core.GitRemote {
		t.Helper()
		got, err := core.NewClient().GitRemotes(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	h.app.openGitRemotes(p, surfacePalette)
	settled("the remotes read")
	if !s.open || len(s.remotes) != 0 || s.loadErr != "" {
		t.Fatalf("dialog opened with %+v, %q; want no remotes", s.remotes, s.loadErr)
	}

	h.app.openGitRemoteForm(p, gitRemoteAddForm)
	if s.name.Text() != "origin" {
		t.Fatalf("the first remote is offered the name %q, want origin", s.name.Text())
	}
	s.urls[0].field.SetText("https://example.com/one.git")
	h.app.submitGitRemoteForm(p)
	settled("the add")
	if s.form != gitRemoteNoForm || s.formErr != "" {
		t.Fatalf("add left form %d open with %q", s.form, s.formErr)
	}
	if want := []string{"origin https://example.com/one.git push="}; !slices.Equal(remoteURLs(s.remotes), want) || !slices.Equal(remoteURLs(remotes()), want) {
		t.Fatalf("after the add the dialog lists %+v and Git has %+v, want %+v", s.remotes, remotes(), want)
	}

	h.app.openGitRemoteForm(p, gitRemoteEditForm)
	if s.gitRemoteFormReady() || !s.target.Editable {
		t.Fatalf("an unchanged edit can be submitted, or %+v cannot be edited", s.target)
	}
	s.name.SetText("upstream")
	s.urls[0].field.SetText("https://example.com/two.git")
	s.addGitRemoteURL(false)
	s.urls[1].field.SetText("https://example.com/mirror.git")
	s.moveGitRemoteURL(false, 1, -1)
	s.addGitRemoteURL(true)
	s.pushURLs[0].field.SetText("https://example.com/push.git")
	s.addGitRemoteURL(true) // left empty, so dropped
	h.app.submitGitRemoteForm(p)
	settled("the edit")
	if want := []string{"upstream https://example.com/mirror.git,https://example.com/two.git push=https://example.com/push.git"}; !slices.Equal(remoteURLs(remotes()), want) || !slices.Equal(remoteURLs(s.remotes), want) {
		t.Fatalf("after the edit Git has %+v and the dialog lists %+v, want %+v", remotes(), s.remotes, want)
	}

	h.app.openGitRemoteForm(p, gitRemoteEditForm)
	s.moveGitRemoteURL(true, 0, 0)
	s.moveGitRemoteURL(false, 0, 0)
	h.app.submitGitRemoteForm(p)
	settled("the second edit")
	if want := []string{"upstream https://example.com/two.git push="}; !slices.Equal(remoteURLs(remotes()), want) {
		t.Fatalf("after clearing the push URLs Git has %+v, want %+v", remotes(), want)
	}

	h.app.openGitRemoteForm(p, gitRemoteAddForm)
	if s.name.Text() != "" {
		t.Fatalf("a second remote is offered the name %q, want none", s.name.Text())
	}
	s.name.SetText("upstream")
	s.urls[0].field.SetText("https://example.com/three.git")
	h.app.submitGitRemoteForm(p)
	settled("the refused add")
	if s.form != gitRemoteAddForm || s.formErr == "" {
		t.Fatalf("a name in use left form %d with %q, want the add form and Git's reason", s.form, s.formErr)
	}
	h.app.closeGitRemoteForm(p)

	h.app.openGitRemoteForm(p, gitRemoteRemoveForm)
	if s.target.Name != "upstream" {
		t.Fatalf("removal targets %q, want upstream", s.target.Name)
	}
	h.app.submitGitRemoteForm(p)
	settled("the removal")
	if len(remotes()) != 0 || len(s.remotes) != 0 {
		t.Fatalf("after the removal Git has %+v and the dialog lists %+v", remotes(), s.remotes)
	}

	h.app.closeGitRemotes(p)
	if s.open {
		t.Fatal("the dialog stayed open")
	}
}

// TestManageRemotesTestsConnections tests a URL of the remote form against a reachable bare
// repository and an unreachable path, and drops the result once the field changes.
func TestManageRemotesTestsConnections(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	bare := filepath.Join(t.TempDir(), "remote.git")
	gitRun(t, dir, "init", "--bare", "--quiet", bare)
	gitRun(t, dir, "push", "--quiet", bare, "HEAD:refs/heads/main")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	s := &p.remotes
	h.app.openGitRemotes(p, surfacePalette)
	h.await("the remotes read", func() bool { return !s.loading })
	h.app.openGitRemoteForm(p, gitRemoteAddForm)
	row := s.urls[0]

	row.field.SetText(bare)
	h.app.testGitRemoteURL(p, row)
	h.await("the reachable test", func() bool { return !row.testing })
	if !row.testShown() || row.testErr != "" || !row.result.Reachable || row.result.Branches == nil || *row.result.Branches != 1 {
		t.Fatalf("testing %s gave %+v, %q; want reachable with one branch", bare, row.result, row.testErr)
	}

	row.field.SetText(filepath.Join(t.TempDir(), "missing.git"))
	if row.testShown() {
		t.Fatal("a result stays shown for a URL the field no longer holds")
	}
	h.app.testGitRemoteURL(p, row)
	h.await("the unreachable test", func() bool { return !row.testing })
	if !row.testShown() || row.testErr != "" || row.result.Reachable || row.result.Message == nil || *row.result.Message == "" {
		t.Fatalf("testing a missing path gave %+v, %q; want unreachable with Git's reason", row.result, row.testErr)
	}
}
