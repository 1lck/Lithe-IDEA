package workbench

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVcsOwnerOfSelectsNestedWorkingCopyAndRespectsAmbiguity(t *testing.T) {
	h, p, d := essentialsDocument(t, "current file")
	window := &vcsWindow{Vcs: "fakevcs"}
	view := p.vcs.view("owner-test")
	view.root = "unrelated"
	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{
		{ID: "", Vcs: "fakevcs", Path: p.root},
		{ID: "nested", Vcs: "fakevcs", Path: filepath.Join(p.root, "nested")},
	}
	target := vcsTarget{id: "owner-test", window: window, view: view}
	d.path = filepath.Join(p.root, "nested", "file.txt")
	h.app.locateVcsOwner(p, target)
	h.await("nested working-copy owner", func() bool { return !view.locating })
	if view.root != "nested" || view.rootView("nested").selected != "file.txt" {
		t.Fatalf("owner selection = %q, %q", view.root, view.rootView("nested").selected)
	}
	// Ambiguous descendants must not fall back to the enclosing root.
	p.vcs.detection.Ambiguous = []core.VcsAmbiguous{{ID: "mixed", Vcs: []string{"fakevcs", "other"}}}
	d.path = filepath.Join(p.root, "mixed", "file.txt")
	h.app.locateVcsOwner(p, target)
	h.await("ambiguous ownership", func() bool { return !view.locating })
	if view.root != "nested" || h.app.notice != h.shared("desktop.vcsOwner.unowned") {
		t.Fatalf("ambiguous owner selected %q with notice %q", view.root, h.app.notice)
	}
	// Another provider's deeper root also prevents this window claiming the file.
	p.vcs.detection.Roots = append(p.vcs.detection.Roots, core.VcsRoot{ID: "other", Vcs: "other", Path: filepath.Join(p.root, "other")})
	d.path = filepath.Join(p.root, "other", "file.txt")
	h.app.locateVcsOwner(p, target)
	h.await("other provider ownership", func() bool { return !view.locating })
	if view.root != "nested" {
		t.Fatalf("another provider's file changed selection to %q", view.root)
	}
	p.vcs.detection.Truncated = true
	d.path = filepath.Join(p.root, "file.txt")
	h.app.locateVcsOwner(p, target)
	if view.locating || view.root != "nested" || h.app.notice != h.shared("desktop.vcsOwner.unowned") {
		t.Fatal("truncated root discovery allowed an incomplete ownership answer")
	}
}

type gatedOwnerKernel struct {
	*testKernel
	started chan struct{}
	gate    chan struct{}
}

func (k *gatedOwnerKernel) VcsOwnerOf(ctx context.Context, roots, ambiguous, paths []string) ([]core.VcsFileOwner, error) {
	close(k.started)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-k.gate:
		return k.Client.VcsOwnerOf(ctx, roots, ambiguous, paths)
	}
}

func TestVcsOwnerOfIgnoresAnswerAfterCurrentFileChanges(t *testing.T) {
	kernel := &gatedOwnerKernel{testKernel: conflictTestKernel(""), started: make(chan struct{}), gate: make(chan struct{})}
	h, p, d := conflictDocument(t, kernel, "current file\n")
	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{{ID: "", Vcs: "fakevcs", Path: p.root}}
	view := p.vcs.view("owner-test")
	view.root = "previous"
	target := vcsTarget{id: "owner-test", window: &vcsWindow{Vcs: "fakevcs"}, view: view}
	released := false
	t.Cleanup(func() {
		if !released {
			close(kernel.gate)
		}
	})
	h.app.locateVcsOwner(p, target)
	awaitTaskGroupSignal(t, kernel.started, "ownership query start")
	d.path = filepath.Join(p.root, "different.txt")
	close(kernel.gate)
	released = true
	h.await("stale ownership answer", func() bool { return !view.locating })
	if view.root != "previous" {
		t.Fatalf("late ownership answer selected %q", view.root)
	}
}
