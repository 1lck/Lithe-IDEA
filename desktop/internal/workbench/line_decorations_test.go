package workbench

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
)

// viewFills reports whether a painted frame of view fills a rectangle in color.
func viewFills(view *editorview.View, color uint32) bool {
	canvas := new(gfx.Canvas)
	view.Paint(canvas, gfx.Rect{Width: 600, Height: 200}, editorview.Look{})
	for _, rectangle := range canvas.Rectangles() {
		if rectangle.Color == gfx.RGB24(color) {
			return true
		}
	}
	return false
}

func TestLineDecorationsKeepMovedBandsUntilTheLatestAnswer(t *testing.T) {
	p := &project{ctx: t.Context()}
	view := editorview.New(editorview.Config{Content: editorview.Prepare([]byte("one\ntwo\nthree"))})
	t.Cleanup(view.Close)
	d := &document{id: 1, path: "/work/sample.src", languageID: "sample", view: view}
	p.docs.list = []*document{d}
	a := &App{project: p}
	// The provider was looked up when the document opened; no plugin service is attached, so a
	// second lookup finds none.
	state := &documentLineDecorations{path: d.path, language: d.languageID, known: true, provided: true}
	a.editor.lineDecorations.docs = map[int]*documentLineDecorations{d.id: state}
	t.Cleanup(func() { a.dropLineDecorations(d) })
	answer := func(light string) editorview.PreparedLineDecorations {
		return editorview.PrepareLineDecorations(view.TextSnapshot(), lineDecorations([]core.PluginLineDecoration{
			{StartLine: 1, EndLine: 1, Light: light, Dark: light},
		}), nil)
	}
	old := answer("#C00050")
	view.SetPreparedLineDecorations(old)
	before := view.Revision()

	view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: 0}, Text: "x"}})
	a.scheduleLineDecorations(p, d, time.Hour)
	first, stale := state.timer, state.generation
	if first == nil || !viewFills(view, 0xC00050) {
		t.Fatal("the edit should restart the pause and keep the band")
	}
	a.scheduleLineDecorations(p, d, time.Hour)
	if first.Stop() {
		t.Fatal("the next keystroke left the earlier pause running")
	}
	if a.finishLineDecorations(p, d, state, stale, view, view.Revision(), answer("#0050C0"), nil) {
		t.Fatal("an answer to an overtaken request was applied")
	}
	if a.finishLineDecorations(p, d, state, state.generation, view, before, old, nil) {
		t.Fatal("an answer for the old text was applied")
	}
	if !a.finishLineDecorations(p, d, state, state.generation, view, view.Revision(), answer("#0050C0"), nil) || !viewFills(view, 0x0050C0) {
		t.Fatal("the latest answer was not applied")
	}

	a.lineProvidersChanged(p)
	if !state.known || state.provided || viewFills(view, 0x0050C0) {
		t.Fatal("a withdrawn provider kept its bands")
	}
}

func TestClosingADocumentDropsItsLineDecorations(t *testing.T) {
	p := &project{ctx: t.Context()}
	view := editorview.New(editorview.Config{Content: editorview.Prepare([]byte("one"))})
	t.Cleanup(view.Close)
	d := &document{id: 1, view: view}
	p.docs.list = []*document{d}
	a := &App{project: p}
	cancelled := false
	state := &documentLineDecorations{cancel: func() { cancelled = true }}
	a.editor.lineDecorations.docs = map[int]*documentLineDecorations{d.id: state}
	generation := state.generation
	a.dropPluginDecorations(d)
	band := editorview.PrepareLineDecorations(view.TextSnapshot(), []editorview.LineDecoration{{Light: "#C00050", Dark: "#C00050"}}, nil)
	if !cancelled || a.finishLineDecorations(p, d, state, generation, view, view.Revision(), band, nil) {
		t.Fatal("a request outlived its document")
	}
}
