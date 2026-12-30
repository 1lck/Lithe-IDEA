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

func TestLiveInlineWriting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "# Title\n\n正文 **粗体** and *italic* `code` [link](https://example.org)\n\n## Next"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		expect := func(line int, want string) {
			t.Helper()
			check(s.Frame())
			if got, ok := v.RenderedDocBlockText(line); !ok || got != want {
				t.Fatalf("line %d: rendered=%v text=%q want %q", line, ok, got, want)
			}
		}
		expect(0, "Title")
		check(s.Keys("left"))
		expect(0, "# Title")
		check(s.Keys("right"))
		expect(0, "Title")
		at := strings.Index(src, "粗体") + len("粗")
		v.SetSelection(at, at)
		expect(2, "正文 **粗体** and italic code link")
		check(s.Type("新"))
		h.acceptEdit()
		expect(2, "正文 **粗新体** and italic code link")
		at = strings.Index(h.w.draftText(), "example")
		v.SetSelection(at, at)
		expect(2, "正文 粗新体 and italic code [link](https://example.org)")
		v.SetSelection(2, v.TextSnapshot().Len())
		expect(0, "Title")
		expect(2, "正文 粗新体 and italic code link")
		expect(4, "Next")
		if h.w.draftText() != strings.Replace(src, "粗体", "粗新体", 1) {
			t.Fatal(h.w.draftText())
		}
	})
}

func TestLiveClosingDelimiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "- ==重点== and **bold*"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		v.SetSelection(len(src), len(src))
		if err := s.Type("*"); err != nil {
			t.Fatal(err)
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if text, ok := v.RenderedDocBlockText(0); !ok || text != "重点 and bold" {
			t.Fatalf("after typing: %q rendered=%v", text, ok)
		}
		if err := s.Keys("left"); err != nil {
			t.Fatal(err)
		}
		if text, ok := v.RenderedDocBlockText(0); !ok || text != "重点 and **bold**" {
			t.Fatalf("inside emphasis: %q rendered=%v", text, ok)
		}
	})
}

func TestLiveDragAcrossFormattedParagraphs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "# Title\n\n**first** and *second*\n\n**last**"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Press(v.TextLeft()+1, v.LineTop(2)+v.LineHeight()/2))
		x, y := v.TextLeft()+150, v.LineTop(4)+v.LineHeight()/2
		check(s.Move(x, y))
		check(s.Release(x, y))
		check(s.Frame())
		a, b := v.Selection()
		if a != strings.Index(src, "first") || b != len(src)-2 || !v.DocBlockRendered(2) || !v.DocBlockRendered(4) {
			t.Fatalf("drag selected %q at %d..%d", src[a:b], a, b)
		}
	})
}

func TestLiveTableCellEditing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "Title\r\n\r\n| A | B |\r\n| --- | :---: |\r\n| 一 |   |"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		at := strings.Index(src, "A")
		v.SetSelection(at, at)
		check(s.Frame())
		if !v.DocBlockRendered(2) {
			t.Fatal("entering a cell exposed the table source")
		}
		for _, want := range []string{"B", "一", ""} {
			check(s.Keys("tab"))
			if v.SelectedText() != want || !v.DocBlockRendered(2) {
				t.Fatalf("selected %q, want %q", v.SelectedText(), want)
			}
		}
		r, ok := v.CaretRect()
		if !ok {
			t.Fatal("missing empty cell caret")
		}
		check(s.Click(r.X+1, r.Y+r.Height/2))
		check(s.Keys("backspace"))
		check(s.Keys("delete"))
		if h.w.draftText() != src {
			t.Fatal("empty cell deletion changed separators")
		}
		check(s.Type("二"))
		h.acceptEdit()
		check(s.Frame())
		if got := h.w.draftText(); got != strings.Replace(src, "   |", " 二  |", 1) {
			t.Fatalf("empty cell: %q", got)
		}
		check(s.Keys("shift+tab"))
		if v.SelectedText() != "一" {
			t.Fatal(v.SelectedText())
		}
		check(s.Keys("tab"))
		check(s.Keys("tab"))
		h.acceptEdit()
		check(s.Frame())
		if !strings.HasSuffix(h.w.draftText(), "\r\n|   |   |") || !v.DocBlockRendered(2) {
			t.Fatalf("append row: %q", h.w.draftText())
		}
		check(s.Keys("tab"))
		check(s.Keys("enter"))
		h.acceptEdit()
		check(s.Frame())
		check(s.Type("third"))
		h.acceptEdit()
		check(s.Frame())
		if !strings.HasSuffix(h.w.draftText(), "\r\n|   | third  |") {
			t.Fatal(h.w.draftText())
		}
	})
}

func TestLiveTableInlineMarkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "| A | B |\n| --- | --- |\n| **one** | ==two== |"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		for _, tc := range []struct{ word, shown, hidden string }{{"one", "**one**", "=="}, {"two", "==two==", "**"}} {
			at := strings.Index(src, tc.word) + 1
			v.SetSelection(at, at)
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			if got, ok := v.RenderedDocBlockText(0); !ok || !strings.Contains(got, tc.shown) || strings.Contains(got, tc.hidden) {
				t.Fatalf("inside %s: %q", tc.word, got)
			}
		}
	})
}

func TestLiveTableTrailingSpace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "| A | B |\n| --- | --- |\n| first | next |"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		at := strings.Index(src, "first") + len("first")
		v.SetSelection(at, at)
		if err := s.Type(" "); err != nil {
			t.Fatal(err)
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		r, ok := v.CaretRect()
		v.SetSelection(at, at)
		before, found := v.CaretRect()
		if !ok || !found || r.X != before.X {
			t.Fatalf("trailing space moved caret to another cell: %v -> %v", before, r)
		}
		v.SetSelection(at+1, at+1)
		if err := s.Keys("tab"); err != nil {
			t.Fatal(err)
		}
		if v.SelectedText() != "next" {
			t.Fatal(v.SelectedText())
		}
	})
}

func TestLiveTaskBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "- [ ] **Plan** today"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		v.SetSelection(len(src), len(src))
		if err := s.Type("!"); err != nil {
			t.Fatal(err)
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if got, ok := v.RenderedDocBlockText(0); !ok || !strings.HasSuffix(got, "Plan today!") || strings.Contains(got, "[ ]") {
			t.Fatalf("task after edit: %q", got)
		}
		v.SetSelection(len(src), len(src)-5)
		if !h.w.toggleTaskOnLine(0) {
			t.Fatal("toggle failed")
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if a, c := v.SelectionOffsets(); a != len(src) || c != len(src)-5 || !strings.HasPrefix(h.w.draftText(), "- [x]") {
			t.Fatalf("toggle: %d %d %q", a, c, h.w.draftText())
		}
	})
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
	if !v.DocBlockRendered(0) || !v.DocBlockRendered(4) || !v.DocBlockRendered(6) || len(w.headings) != 1 {
		t.Fatalf("wrong initial projection: %d/%d rendered", v.ActiveDocBlockCount(), v.DocBlockCount())
	}
	check(session.Click(v.TextLeft()+1, v.LineTop(4)+v.LineHeight()/2))
	if _, at := v.SelectionOffsets(); at != strings.LastIndex(original, "同文") || !v.DocBlockRendered(4) || !v.DocBlockRendered(2) {
		t.Fatalf("click at repeated paragraph landed at byte %d", at)
	}
	check(session.Compose("zhong"))
	if !v.IsComposing() || len(w.edits) != 0 || !v.DocBlockRendered(4) {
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
	if start == end || !v.DocBlockRendered(4) {
		t.Fatal("arrow selection skipped rendered block")
	}
	for _, mode := range []viewMode{modeSource, modeSplit, modePreview} {
		openMarkdownTools(t, session, w)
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
