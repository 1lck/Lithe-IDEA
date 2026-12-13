package workbench

import (
	"path/filepath"
	"slices"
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

// TestManageRemotesAddsEditsAndRemovesRemotes drives the Manage Remotes dialog against a real
// repository: an add, an edit that renames and repoints, a refused add that keeps the form open
// with Git's reason, and a removal.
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
	s.url.SetText("https://example.com/one.git")
	h.app.submitGitRemoteForm(p)
	settled("the add")
	if s.form != gitRemoteNoForm || s.formErr != "" {
		t.Fatalf("add left form %d open with %q", s.form, s.formErr)
	}
	if want := []core.GitRemote{{Name: "origin", URL: "https://example.com/one.git"}}; !slices.Equal(s.remotes, want) || !slices.Equal(remotes(), want) {
		t.Fatalf("after the add the dialog lists %+v and Git has %+v, want %+v", s.remotes, remotes(), want)
	}

	h.app.openGitRemoteForm(p, gitRemoteEditForm)
	if s.gitRemoteFormReady() {
		t.Fatal("an unchanged edit can be submitted")
	}
	s.name.SetText("upstream")
	s.url.SetText("https://example.com/two.git")
	h.app.submitGitRemoteForm(p)
	settled("the edit")
	if want := []core.GitRemote{{Name: "upstream", URL: "https://example.com/two.git"}}; !slices.Equal(remotes(), want) || !slices.Equal(s.remotes, want) {
		t.Fatalf("after the edit Git has %+v and the dialog lists %+v, want %+v", remotes(), s.remotes, want)
	}

	h.app.openGitRemoteForm(p, gitRemoteAddForm)
	if s.name.Text() != "" {
		t.Fatalf("a second remote is offered the name %q, want none", s.name.Text())
	}
	s.name.SetText("upstream")
	s.url.SetText("https://example.com/three.git")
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
