//go:build vivahead

package main

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/vivaui/viva/headless"
)

func openLiveEditor(t testing.TB, source string) (*testHost, *headless.Session) {
	t.Helper()
	h := newTestHost(t)
	w := h.w
	w.rootID = "root"
	if err := w.m.settings.update(func(s *moduleSettings) {
		s.RememberFileMode = true
	}); err != nil {
		t.Fatal(err)
	}
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "notes.md", Version: 1, Text: source, editSelections: true})
	cfg := w.config()
	cfg.Width, cfg.Height = 1000, 640
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.mode != modePreview || w.sourceView == nil {
		t.Fatal("default live editor did not open")
	}
	return h, session
}

func TestLiveEditingInFileTab(t *testing.T) {
	// A scheduler pause during font layout can trip the editor's slow-block
	// fallback. Keep time fixed while testing selection and IME in rendered text.
	synctest.Test(t, testLiveEditingInFileTab)
}

func testLiveEditingInFileTab(t *testing.T) {
	const original = "# 标题\r\n\r\n**同文🙂**\r\n\r\n**同文🙂**\r\n\r\n~~~go\r\n# code\r\n~~~"
	h, session := openLiveEditor(t, original)
	w := h.w
	v := w.sourceView
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if v.DocBlockRendered(0) || !v.DocBlockRendered(4) || !v.DocBlockRendered(6) || len(w.headings) != 1 {
		t.Fatalf("wrong initial projection: %d/%d rendered", v.ActiveDocBlockCount(), v.DocBlockCount())
	}
	check(session.Click(v.TextLeft()+1, v.LineTop(4)+v.LineHeight()/2))
	if _, at := v.SelectionOffsets(); at != strings.LastIndex(original, "同文") || v.DocBlockRendered(4) || !v.DocBlockRendered(2) {
		t.Fatalf("click at repeated paragraph landed at byte %d", at)
	}
	check(session.Compose("zhong"))
	if !v.IsComposing() || len(w.edits) != 0 || v.DocBlockRendered(4) {
		t.Fatal("preedit reached host or collapsed the active block")
	}
	check(session.Type("中🙂"))
	id, params := h.request("editor/applyEdits")
	edit := params["edits"].([]any)[0].(object)
	pos := edit["range"].(object)["start"].(object)
	if pos["line"] != float64(5) || pos["column"] != float64(3) || edit["text"] != "中🙂" {
		t.Fatal(params)
	}
	h.reply(id, object{"documentID": "doc", "version": 2, "applied": true})
	h.dispatch()
	updated := strings.Replace(original, "**同文🙂**\r\n\r\n~~~", "**中🙂同文🙂**\r\n\r\n~~~", 1)
	if w.draftText() != updated || !w.previewDirty {
		t.Fatalf("draft %q", w.draftText())
	}
	w.finishRefresh(&documentSnapshot{DocumentID: "doc", Path: w.path, Version: 2, Text: updated}, nil)
	check(session.Keys("down"))
	check(session.Frame())
	if text, ok := v.RenderedDocBlockText(4); !ok || text != "中🙂同文🙂" {
		t.Fatalf("edited block rendered as %q", text)
	}
	check(session.Keys("shift+up"))
	start, end := v.Selection()
	if start == end || v.DocBlockRendered(4) {
		t.Fatal("arrow selection skipped rendered block")
	}
	for _, mode := range []viewMode{modeSource, modeSplit, modePreview} {
		check(session.ClickLabel(tr(w.lang, "mode."+string(mode))))
		check(session.Frame())
		a, b := v.Selection()
		if w.sourceView != v || w.mode != mode || start != a || end != b || w.rawSource != updated || len(w.edits) != 0 {
			t.Fatalf("mode %q changed source, selection or host edits (%d,%d)", mode, a, b)
		}
	}
	key := modeMemoryKey(w.rootID, w.path)
	if got := resolveLayout(w.m.settings.get(), 0, 0, 0, key); !got.FromFileMemory || got.EffectiveMode != modePreview {
		t.Fatal(got)
	}
	if !v.Undo() || w.draftText() != original {
		t.Fatalf("undo lost source: %q", w.draftText())
	}
	id, _ = h.request("editor/applyEdits")
	h.reply(id, object{"documentID": "doc", "version": 3, "applied": true})
	h.dispatch()
	if !v.Redo() || w.draftText() != updated {
		t.Fatalf("redo lost source: %q", w.draftText())
	}
	id, _ = h.request("editor/applyEdits")
	h.send(object{"id": id, "error": object{"code": -32017, "message": "version conflict"}})
	h.dispatch()
	check(session.Frame())
	if !v.ReadOnly() || !w.editFailed || w.draftText() != updated {
		t.Fatal("conflict discarded local draft")
	}
}

func TestLiveViewportAndFallback(t *testing.T) {
	text := strings.Repeat("# Section\n\nEnglish **中文** 🙂\n\n", 2500)
	h, session := openLiveEditor(t, text)
	w := h.w
	v := w.sourceView
	// Crossing the top of a projected block while the bottom is laying out
	// new paragraphs must not restore the previous frame's scroll offset.
	for range 25 {
		first, _, _ := v.VisibleLineRange()
		_, y := v.ScrollOffset()
		v.SetScrollOffset(0, y+4*v.LineHeight())
		if err := session.Frame(); err != nil {
			t.Fatal(err)
		}
		if next, _, ok := v.VisibleLineRange(); !ok || next <= first {
			t.Fatalf("scroll stopped at line %v, next line %v", first, next)
		}
	}
	v.SetScrollOffset(0, v.LineHeight()*8000)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	first, last, ok := v.VisibleLineRange()
	if !ok || first < 5000 || v.DocBlockCount() > last-first+2*liveMargin+1 || v.ActiveDocBlockCount() == 0 {
		t.Fatalf("unexpected viewport %d..%d, %d blocks, %d active", first, last, v.DocBlockCount(), v.ActiveDocBlockCount())
	}
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: w.path, Version: 2, Text: strings.Repeat("\n", maxLiveLines)})
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if !session.HasText(tr(w.lang, "live.large")) || v.DocBlockCount() != 0 || v.ReadOnly() {
		t.Fatal("large file did not fall back to editable source")
	}
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: w.path, Version: 3, Text: "# Short", ReadOnly: true})
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if !v.DocBlockRendered(0) || !v.ReadOnly() {
		t.Fatal("read-only document did not render")
	}
}

func BenchmarkMarkdownLiveTyping(b *testing.B) {
	h, session := openLiveEditor(b, "# Guide\n\n"+strings.Repeat("## Heading\n\nSome **text** and a link [here](guide.md).\n\n", 2500))
	v := h.w.sourceView
	next := "g"
	if v.ActiveDocBlockCount() == 0 || v.TextSnapshot().Line(0) != "# Guide" {
		b.Fatal("missing live document")
	}
	b.ReportAllocs()
	for b.Loop() {
		v.SetSelection(2, 3)
		if err := session.Type(next); err != nil {
			b.Fatal(err)
		}
		if err := session.Frame(); err != nil {
			b.Fatal(err)
		}
		id, _ := h.request("editor/applyEdits")
		h.reply(id, object{"documentID": "doc", "version": h.w.version + 1, "applied": true})
		h.dispatch()
		if v.TextSnapshot().Line(0) != "# "+next+"uide" {
			b.Fatal("edit missed heading")
		}
		if next == "g" {
			next = "G"
		} else {
			next = "g"
		}
	}
}

func BenchmarkMarkdownLiveScroll(b *testing.B) {
	h, session := openLiveEditor(b, strings.Repeat("## Heading\n\nSome **text** and a link [here](guide.md).\n\n", 2500))
	v := h.w.sourceView
	if v.ActiveDocBlockCount() == 0 {
		b.Fatal("missing rendered blocks")
	}
	b.ReportAllocs()
	for b.Loop() {
		first, _, _ := v.VisibleLineRange()
		_, before := v.ScrollOffset()
		next := before + 4*v.LineHeight()
		if next > 9000*v.LineHeight() {
			next = 0
		}
		v.SetScrollOffset(0, next)
		if err := session.Frame(); err != nil {
			b.Fatal(err)
		}
		if after, _, ok := v.VisibleLineRange(); !ok || after == first {
			b.Fatalf("document did not scroll past line %v", first)
		}
	}
}
