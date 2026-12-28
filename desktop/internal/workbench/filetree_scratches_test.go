package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestProjectScratchTreeCreatesReopensAndRemovesSavedDraft(t *testing.T) {
	h, p, original := essentialsDocument(t, "source")
	a := h.app
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("scratch tree", func() bool { return h.shows("Scratches and Consoles") })
	h.clickNamed("Scratches and Consoles")
	h.clickNamed("Scratches")
	h.clickNamed("New Scratch File")
	if p.selectedDocument(p.docs.group) != original || len(p.tree.batchTargets()) != 0 {
		t.Fatal("selecting New must neither create a document nor target a project file")
	}
	h.key(gfx.KeyEnter)
	h.await("new scratch editor", func() bool { d := p.selectedDocument(p.docs.group); return d != nil && d.scratch })
	scratch := p.selectedDocument(p.docs.group)
	a.insertForTest(scratch, "草稿 😀")
	a.closeDocument(p, scratch.id)
	h.await("persisted scratch row", func() bool { return p.docs.byPath(scratch.path) == nil && h.shows(scratch.name) })
	h.clickNamed(scratch.name)
	if p.docs.byPath(scratch.path) != nil || len(p.tree.batchTargets()) != 0 {
		t.Fatal("single click opened a scratch or left a file selected")
	}
	h.doubleClickNamed(scratch.name)
	h.await("restored text", func() bool {
		d := p.selectedDocument(p.docs.group)
		return d != nil && d.path == scratch.path && d.view.TextSnapshot().String() == "草稿 😀"
	})
	a.discardScratch(p, p.docs.byPath(scratch.path))
	h.await("removed scratch", func() bool { return !h.shows(scratch.name) })
	h.clickNamed("Scratches and Consoles")
	h.clickNamed("Scratches and Consoles")
	h.clickNamed("Scratches")
	h.settleChain()
	if h.shows(scratch.name) || !h.shows("New Scratch File") {
		t.Fatal("reopening the tree exposed a discarded scratch")
	}
}

func TestProjectConsolesSelectCurrentSessionWithoutRerunning(t *testing.T) {
	h, p, _ := essentialsDocument(t, "source")
	a := h.app
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("scratch tree", func() bool { return h.shows("Scratches and Consoles") })
	h.clickNamed("Scratches and Consoles")
	h.clickNamed("Consoles")
	a.addRunSession(p, &runEntry{id: "first", label: "Preview output"})
	a.addRunSession(p, &runEntry{id: "other", label: "Other output"})
	h.redraw()
	h.clickNamed("Preview output")
	if p.build.view != "other" || len(p.tree.batchTargets()) != 0 {
		t.Fatal("single click changed the console or selected files")
	}
	h.key(gfx.KeyEnter)
	h.await("existing console", func() bool { return a.chrome.isOpen(a.chrome.index[itemRun]) && p.build.view == "first" })
	if len(p.build.runs) != 2 {
		t.Fatal("unexpected new run")
	}
	h.chromeAction(core.SetChromeOpen(itemRun, false))
	p.closeRunSession("first")
	h.redraw()
	if h.shows("Preview output") || !h.shows("Other output") {
		t.Fatal("closed session remained in the tree")
	}
	a.collapseProjectTree(p)
	h.redraw()
	if _, visible := h.findPageHit("Consoles"); visible || h.shows("Other output") || !h.shows("Scratches and Consoles") {
		t.Fatal("Collapse All left a console visible")
	}
}
