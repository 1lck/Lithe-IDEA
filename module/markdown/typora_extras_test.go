//go:build vivahead

package main

import (
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

func projectedText(t *testing.T, w *previewWindow, line int) string {
	t.Helper()
	text, ok := w.sourceView.RenderedDocBlockText(line)
	if !ok {
		t.Fatalf("line %d is not rendered", line)
	}
	return text
}

func TestTyporaFootnotes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "`[^a]` Text[^a] and [^b].\n\n```\n[^b]: no\n```\n\n[^a]: The **note**"
		h, s := openLiveEditor(t, src)
		w, v := h.w, h.w.sourceView
		if got := projectedText(t, w, 6); got != "[^a]: The note ↩" {
			t.Fatalf("definition shows %q", got)
		}
		x := w.footnotes()
		if got := x.defs["a"].text; got != "The **note**" {
			t.Fatalf("note text %q", got)
		}
		if _, ok := x.defs["b"]; ok {
			t.Fatal("found a definition in a code block")
		}
		caret := func() int { _, at := v.SelectionOffsets(); return at }
		if !w.followNote(noteScheme+"a") || caret() != strings.Index(src, "The **note**") {
			t.Fatalf("the reference led to %d", caret())
		}
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := s.ClickLabel(noteBackText); err != nil {
			t.Fatal(err)
		}
		if want := strings.Index(src, "Text[^a]") + 8; caret() != want {
			t.Fatalf("the way back led to %d, want %d", caret(), want)
		}
		before := caret()
		if !w.followNote(noteScheme+"b") || caret() != before {
			t.Fatal("a reference without a note moved the caret")
		}
		// The arrow is not part of the text.
		v.SetSelection(strings.Index(src, "The"), strings.Index(src, "The"))
		if err := s.Keys("end"); err != nil {
			t.Fatal(err)
		}
		if want := len(src); caret() != want {
			t.Fatalf("End went to %d, want %d", caret(), want)
		}
	})
}

func TestTyporaDefinitionLines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := openLiveEditor(t, "a\n\n[^a]: x\n[^b]: \n[c]: http://d.e")
		for line, want := range map[int]string{2: "[^a]: x ↩", 3: "[^b]: input description here ↩", 4: "[c]: http://d.e"} {
			if got := projectedText(t, h.w, line); got != want {
				t.Errorf("line %d shows %q, want %q", line, got, want)
			}
		}
	})
	for _, c := range []struct{ name, before, keys, after string }{
		{"typing into an empty note", "[^a]: x\n[^b]: |\n[^c]: y", "'n 'o", "[^a]: x\n[^b]: no|\n[^c]: y"},
		{"breaking the marker joins the lines", "[^a]: x\n[^b]: y\n[^c]:| z", "backspace", "[^a]: x\n[^b]: y\n[^c]| z"},
		{"and restoring it splits them", "[^a]: x\n[^b]: y\n[^c]| z", "':", "[^a]: x\n[^b]: y\n[^c]:| z"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				if got := typeKeys(t, c.before, c.keys); got != c.after {
					t.Errorf("got %q, want %q", got, c.after)
				}
			})
		})
	}
}

func TestTyporaEmojiMenu(t *testing.T) {
	for _, c := range []struct{ name, before, keys, after string }{
		{"enter ends the line", ":smil|", "'e enter", ":smile\n\n|"},
		{"down then enter", ":smil|", "'e down enter", ":smile:|"},
		{"down moves on", ":smil|", "'e down down enter", ":smile_cat:|"},
		{"up before choosing closes it", ":smil|", "'e up enter", "|"},
		{"escape closes it", ":smil|", "'e escape down enter", ":smile\n\n|"},
		{"the rest of the name is replaced", ":s|ile: x", "'m down enter", ":smile:| x"},
		{"backspace searches again", ":smilx|", "backspace 'e down enter", ":smile:|"},
		{"not in code", "`:smil|`", "'e down enter", ""},
		{"not inside a word", ":smil|y-x", "'e down enter", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				got := typeKeys(t, c.before, c.keys)
				switch {
				case c.after == "" && strings.Contains(got, ":smile:"):
					t.Errorf("inserted an emoji: %q", got)
				case c.after == "|" && strings.Contains(got, ":smile:"):
					t.Errorf("inserted an emoji: %q", got)
				case c.after != "" && c.after != "|" && got != c.after:
					t.Errorf("got %q, want %q", got, c.after)
				}
			})
		})
	}
	found := searchEmoji("cat")
	if found[0].name != "cat" || found[1].name != "cat2" || found[len(found)-1].name != "smirk_cat" {
		t.Errorf("order: %v", found)
	}
}

func TestTyporaImageUnderItsSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "![a](a.png)\n\n![gone](gone.png)\n\nend"
		h, s := openLiveEditor(t, src)
		w, v := h.w, h.w.sourceView
		w.cacheImageBitmap("a.png", gfx.Bitmap{ID: 9, Width: 120, Height: 60, Pix: make([]byte, 120*60*4)})
		w.invalidateImageLayouts()
		top := func(line int) float32 {
			t.Helper()
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			return v.LineTop(line) - v.LineTop(0)
		}
		v.SetSelection(len(src), len(src))
		closed := top(2)
		v.SetSelection(3, 3)
		if open := top(2); open != closed {
			t.Fatalf("caret inside image shifted layout height: %v, was %v", open, closed)
		}
		// A missing image stays stable as well.
		v.SetSelection(len(src), len(src))
		closed = top(4)
		at := strings.Index(src, "gone")
		v.SetSelection(at, at)
		if open := top(4); open != closed {
			t.Fatalf("a missing image took %v, was %v", open, closed)
		}
	})
}

func TestTyporaDroppedFiles(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	png := makeTestPNG(t, 8, 8, color.RGBA{1, 2, 3, 255})
	write := func(path string, data []byte) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	inside := write(filepath.Join(root, "img", "in side.png"), png)
	picture := write(filepath.Join(outside, "pic.png"), png)
	write(filepath.Join(root, "docs", "pic.png"), []byte("another picture"))
	other := write(filepath.Join(outside, "data.zip"), png)

	h, s := openLiveEditor(t, "Hello\n\nWorld")
	w, v := h.w, h.w.sourceView
	w.rootPath, w.path = root, "docs/note.md"
	v.SetSelection(5, 5)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	at, ok := v.CaretRect()
	if !ok {
		t.Fatal("no caret")
	}
	if handled, err := s.Driver().Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: at.X + 1, Y: at.Y + 5, Paths: []string{inside, picture, other}}); err != nil || !handled {
		t.Fatalf("drop: %v %v", handled, err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	h.dispatch()
	h.acceptEdit()
	zip := "file://" + filepath.ToSlash(other)
	if runtime.GOOS == "windows" {
		zip = "file:///" + filepath.ToSlash(other)
	}
	want := "Hello![in side](../img/in%20side.png)\n\n![pic](pic-1.png)\n\n[data](" + zip + ")\n\nWorld"
	if got := w.draftText(); got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "pic-1.png")); err != nil {
		t.Error(err)
	}
	// The same picture again keeps one copy.
	link, err := droppedLink(w.m.settings.get(), root, w.path, picture)
	if err != nil || link != "![pic](pic-1.png)" {
		t.Errorf("again: %q %v", link, err)
	}
	doc := write(filepath.Join(root, "docs", "b.md"), nil)
	if !w.openDroppedDocument(doc) {
		t.Fatal("a document of the workspace was not opened")
	}
	id, params := h.request("editor/open")
	if got := params["resource"].(object)["path"]; got != "docs/b.md" {
		t.Errorf("opened %v", got)
	}
	h.reply(id, object{"opened": true})
}

func TestTyporaTableOfContents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "[toc]\n\n# One **b**\n\n### Three\n\ntext\n\n# Two\n\nend"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		v.SetSelection(len(src), len(src))
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if got := projectedText(t, h.w, 0); got != "One b\n\u2003\u2003\u2003\u2003Three\nTwo" {
			t.Fatalf("contents %q", got)
		}
		if err := s.ClickLabel("Three"); err != nil {
			t.Fatal(err)
		}
		if _, at := v.SelectionOffsets(); at != strings.Index(src, "Three") {
			t.Fatalf("the entry led to %d", at)
		}
		v.SetSelection(3, 3)
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if got := projectedText(t, h.w, 0); got != "[toc]" {
			t.Fatalf("editing shows %q", got)
		}
	})
}

func TestTyporaInlineForms(t *testing.T) {
	for src, want := range map[string]string{
		"a <u>b</u> c":                 "a b c",
		"a <kbd>Cmd</kbd>":             "a Cmd",
		"a :smile: :nosuch:":           "a 😄 :nosuch:",
		"a[^1]":                        "a1",
		"[x]: http://a.b \"T\"":        "[x]: http://a.b \"T\"",
		"a <u>b":                       "a <u>b",
		"a </u>b":                      "a </u>b",
		"List<String> **x**":           "List<String> x",
		"a [b]( **x**":                 "a [b]( x",
		"a [b]() **x**":                "a [b]() x",
		"a [**b**](https:) c":          "a [b](https:) c",
		"<u>":                          "<u>",
		"a <span style=\"x\">b</span>": "",
	} {
		var doc markdown.Document
		doc.Parse(src)
		p := newInlineProjection(&doc, src, "")
		if want == "" {
			if p != nil {
				t.Errorf("%q has a projection", src)
			}
			continue
		}
		if p == nil {
			t.Errorf("%q has no projection", src)
			continue
		}
		p.SetCaret(&doc, -1)
		var got strings.Builder
		for _, sp := range doc.Spans(&doc.Blocks[0]) {
			got.WriteString(sp.Text)
		}
		if got.String() != want {
			t.Errorf("%q shows %q, want %q", src, got.String(), want)
		}
	}
}

func TestTyporaLineBreakTag(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "one<br />two\n\n| a<br> | b |\n| --- | --- |\n| c | d |"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		at := strings.Index(src, "two")
		if got := projectedText(t, h.w, 0); got != "one<br />\ntwo" {
			t.Fatalf("paragraph shows %q", got)
		}
		if got := projectedText(t, h.w, 2); !strings.HasPrefix(got, "a<br>\n\u200b b") {
			t.Fatalf("table shows %q", got)
		}
		caret := func(at int) gfx.Rect {
			t.Helper()
			v.SetSelection(at, at)
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			r, ok := v.CaretRect()
			if !ok {
				t.Fatalf("no caret at %d", at)
			}
			return r
		}
		if before, after := caret(at-1), caret(at); after.Y <= before.Y || after.X >= before.X {
			t.Errorf("the caret after the tag is at %v, before its end at %v", after, before)
		}
		cell := strings.Index(src, "<br> |")
		if before, after := caret(cell), caret(cell+4); after.Y <= before.Y {
			t.Errorf("in a cell the caret after the tag is at %v, before it at %v", after, before)
		}
	})
}

func TestEquationRows(t *testing.T) {
	for body, want := range map[string]int{
		"x":                                    1,
		"x \\tag{a}":                           0,
		"x \\notag":                            0,
		"\\begin{align}a\\\\b\\end{align}":     2,
		"\\begin{align}a\\\\b\\\\\\end{align}": 2,
		"\\begin{align}a\\notag\\\\b\\end{align}": 1,
		"\\begin{align*}a\\\\b\\end{align*}":      0,
		"\\begin{matrix}a\\\\b\\end{matrix}":      1,
		"":                                        0,
	} {
		got := 0
		for _, numbered := range equationRows(body) {
			if numbered {
				got++
			}
		}
		if got != want {
			t.Errorf("%q has %d numbers, want %d", body, got, want)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		const src = "$$\nx\n$$\n\ntext\n\n```math\n\\begin{align}a\\\\b\\end{align}\n```\n\n$$y$$"
		h, _ := openLiveEditor(t, src)
		for line, want := range map[int]int{0: 1, 4: 0, 6: 2, 10: 4} {
			if got := h.w.firstEquation(line); got != want {
				t.Errorf("line %d starts at %d, want %d", line, got, want)
			}
		}
	})
}

// A narrow page has the tools button over the end of the first table's bar.
func TestTyporaTableBarAvoidsTheToolsButton(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "| a | b |\n| --- | --- |\n| 1 | 2 |\n\nx"
		h, s := openLiveEditor(t, src)
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Resize(420, 640))
		at := strings.Index(src, "1")
		h.w.sourceView.SetSelection(at, at)
		check(s.Frame())
		check(s.Frame())
		tools, ok := s.Hit(tr(h.w.lang, "preview.tools"))
		if !ok {
			t.Fatal("no tools button")
		}
		remove, ok := s.Hit(tr(h.w.lang, "table.delete"))
		if !ok {
			t.Fatal("no button to delete the table")
		}
		a, b := remove.Bounds, tools.Bounds
		overlapX := a.X < b.Right() && a.Right() > b.X
		overlapY := a.Y < b.Bottom() && a.Bottom() > b.Y
		if overlapX && overlapY {
			t.Fatalf("the tools at %+v overlap the table delete button at %+v", b, a)
		}
		check(s.ClickLabel(tr(h.w.lang, "table.delete")))
		if text := h.w.draftText(); strings.Contains(text, "|") {
			t.Fatalf("the table is still there: %q", text)
		}
	})
}
