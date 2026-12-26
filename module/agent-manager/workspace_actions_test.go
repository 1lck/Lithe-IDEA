package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/aiwindow"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

func TestResumeRejectsReplacedProjectEvenWhenFolderMatches(t *testing.T) {
	ref, err := lithe.NewWorkspaceContext("target", 1)
	if err != nil {
		t.Fatal(err)
	}
	dest := &place{reference: ref, root: t.TempDir(), trusted: true}
	w := &workspace{project: &agentchat.Project{Root: t.TempDir(), Context: t.Context()}}
	w.m = &module{workspaces: map[string]*workspace{ref.ID(): w}}
	w.place.Store(dest)
	resume := aiwindow.Resume{Cwd: dest.root, Prompt: "continue"}
	if w.resumeInPlace(resume, dest) {
		t.Fatal("a refreshed folder routed the next turn into an older chat project")
	}
	w.project.Root = dest.root
	delete(w.m.workspaces, ref.ID())
	if w.resumeInPlace(resume, dest) {
		t.Fatal("a detached project accepted the next turn")
	}
}

func TestWorkspaceActionTrustRequiresLiveMatchingContext(t *testing.T) {
	ref, err := lithe.NewWorkspaceContext("workspace", 1)
	if err != nil {
		t.Fatal(err)
	}
	next, err := lithe.NewWorkspaceContext("workspace", 2)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	root := t.TempDir()
	w := &workspace{project: &agentchat.Project{Root: root, Context: ctx}}
	w.m = &module{workspaces: map[string]*workspace{ref.ID(): w}}
	w.place.Store(&place{reference: ref, root: root})
	for _, p := range []*place{
		nil,
		{reference: ref, root: root},
		{reference: ref, root: root, trusted: true, remote: true},
		{reference: next, root: root, trusted: true},
		{reference: ref, root: t.TempDir(), trusted: true},
	} {
		if w.confirmedTrust(ref, p) {
			t.Fatalf("invalid confirmation accepted: %+v", p)
		}
	}
	trusted := &place{reference: ref, root: root, trusted: true}
	if !w.confirmedTrust(ref, trusted) || !w.SafeMode() {
		t.Fatal("matching the host's answer must not grant trust by itself")
	}
	cancel()
	if w.confirmedTrust(ref, trusted) {
		t.Fatal("closed project accepted a late confirmation")
	}
}

func TestWorkspaceActionResumeOnlyMatchesItsLocalFolder(t *testing.T) {
	a := &place{root: t.TempDir()}
	b := &place{root: t.TempDir()}
	places := map[string]*place{"a": a, "b": b}
	if actionPlace(places, b.root) != b || actionPlace(places, "") != nil {
		t.Fatal("management window chose an unrelated project")
	}
	if a.matchesFolder(b.root) || a.matchesFolder("") || a.matchesFolder(filepath.Base(a.root)) {
		t.Fatal("resume matched a missing, relative or different folder")
	}
	b.remote = true
	if b.matchesFolder(b.root) || actionPlace(places, "") != a {
		t.Fatal("remote context used for a local action")
	}
}

// A workspace comparison must not take over the per-file saved diff fallback.
func TestWorkspaceChangesPreserveSavedDiff(t *testing.T) {
	var _ interface{ ShowWorkspaceChanges() } = (*workspace)(nil)
	if len(new(workspace).Changes()) != 0 {
		t.Fatal("workspace action replaced the conversation's saved file comparison")
	}
}
