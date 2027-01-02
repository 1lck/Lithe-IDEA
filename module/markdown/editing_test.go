//go:build vivahead

package main

import (
	"runtime"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Each case is the document, the keys and the document afterwards. The
// first `|` marks the caret.
func TestTyporaEditing(t *testing.T) {
	cases := []struct{ name, before, keys, after string }{
		// Enter
		{"enter opens a paragraph", "Hello|", "enter", "Hello\n\n|"},
		{"enter twice leaves an empty paragraph", "Hello|", "enter enter", "Hello\n\n\n\n|"},
		{"enter between paragraphs", "A|\n\nB", "enter", "A\n\n|\n\nB"},
		{"enter splits and drops the space", "one| two", "enter", "one\n\n|two"},
		{"enter at a soft line end", "one|\ntwo", "enter", "one\n\n|two"},
		{"enter before a tight block", "# T|\ntext", "enter", "# T\n\n|\n\ntext"},
		{"enter above a heading", "A\n\n## |T", "enter", "A\n\n\n\n## |T"},
		{"enter splits a heading", "## on|e", "enter", "## on\n\n|e"},
		{"enter on an empty paragraph", "A\n\n|\n\nB", "enter", "A\n\n\n\n|\n\nB"},
		{"shift enter breaks the line", "one|", "shift+enter", "one\n|"},
		{"dashes on the first line start the properties", "---|\n\ntext", "enter 'T", "---\ntitle: T|\ntags: []\n---\n\ntext"},
		{"dashes further down are a rule", "A\n\n---|", "enter", "A\n\n---\n\n|"},
		{"enter in an empty footnote", "a[^1]\n\n[^1]: |", "enter", "a[^1]\n\n|"},
		// Quotes
		{"enter stays in the quote", "> a|", "enter", "> a\n>\n> |"},
		{"enter twice leaves the quote", "> a|", "enter enter", "> a\n\n|"},
		{"enter leaves one quote level", "> > a|", "enter enter", "> > a\n>\n> |"},
		{"leaving a quote keeps the rest", "> a\n>\n> |\n>\n> b", "enter", "> a\n\n|\n\n> b"},
		{"backspace takes the quote off", "> |a", "backspace", "|a"},
		{"backspace joins quoted paragraphs", "> a\n>\n> |b", "backspace", "> a|b"},
		{"backspace joins quoted soft lines", "> a\n> |b", "backspace", "> a|b"},
		// Lists
		{"enter adds an item", "- a|", "enter", "- a\n- |"},
		{"enter splits an item", "- a|b", "enter", "- a\n- |b"},
		{"enter continues a task", "- [x] a|", "enter", "- [x] a\n- [ ] |"},
		{"enter leaves the list", "- a|", "enter enter", "- a\n\n|"},
		{"enter splits the list", "- a\n- |\n- b", "enter", "- a\n\n|\n\n- b"},
		{"enter moves a nested empty item out", "- a\n  - |", "enter", "- a\n- |"},
		{"enter keeps a loose list loose", "- a\n\n- b|", "enter", "- a\n\n- b\n\n- |"},
		{"enter renumbers", "1. a|\n2. b\n3. c", "enter", "1. a\n2. |\n3. b\n4. c"},
		{"enter renumbers past nested items", "1. a|\n   - x\n2. b", "enter", "1. a\n2. |\n   - x\n3. b"},
		{"enter keeps a list's first number", "5. a|\n6. b", "enter", "5. a\n6. |\n7. b"},
		{"enter at ten moves nested text", "9. a|\n10. b", "enter", "9. a\n10. |\n11. b"},
		{"enter in an item of a quote", "> - a|", "enter", "> - a\n> - |"},
		{"enter in the second paragraph of an item", "- a\n\n  b|", "enter", "- a\n\n  b\n\n  |"},
		{"enter after it starts the next item", "- a\n\n  b|", "enter enter", "- a\n\n  b\n\n- |"},
		{"tab nests under a bullet", "- a\n- |b", "tab", "- a\n  - |b"},
		{"tab nests under a number", "1. a\n2. |b\n3. c", "tab", "1. a\n   1. |b\n2. c"},
		{"tab needs an item above", "- |a", "tab", "- |a"},
		{"tab takes nested items along", "- a\n- |b\n  - c", "tab", "- a\n  - |b\n    - c"},
		{"shift tab", "1. a\n   1. |b\n2. c", "shift+tab", "1. a\n2. |b\n3. c"},
		{"backspace first item", "- |a\n- b", "backspace", "|a\n\n- b"},
		{"backspace keeps the text in the list", "- a\n- |b", "backspace", "- a\n\n  |b"},
		{"backspace again joins it", "- a\n- |b", "backspace backspace", "- a|b"},
		{"backspace on an empty item", "1. a\n2. |\n3. c", "backspace", "1. a\n\n   |\n2. c"},
		{"and again", "1. a\n2. |\n3. c", "backspace backspace", "1. a|\n2. c"},
		{"backspace in a nested item", "- a\n  - |b", "backspace", "- a\n\n  |b"},
		{"shift tab leaves the list", "- a\n- b|\n- c", "shift+tab", "- a\n\nb|\n\n- c"},
		{"shift tab leaves the quote", "> a|", "shift+tab", "a|"},
		{"tab takes a paragraph into the list", "- a\n\nb|\nc", "tab", "- a\n\n  b|\n  c"},
		{"tab at the start changes nothing", "|a", "tab", "|a"},
		{"backspace joins a paragraph to an item", "- a\n\n|b", "backspace", "- a|b"},
		{"backspace first task", "- [ ] |a", "backspace", "|a"},
		{"backspace task", "- [ ] a\n- [x] |b", "backspace", "- [ ] a\n\n  |b"},
		{"backspace drops the empty item above", "- \n- |b", "backspace", "- |b"},
		{"tab in the only item is text", "- a|b", "tab", "- a\t|b"},
		// Backspace and Delete between blocks
		{"backspace heading", "## |T", "backspace", "|T"},
		{"backspace joins paragraphs", "A\n\n|B", "backspace", "A|B"},
		{"backspace joins to a heading", "# A\n\n|B", "backspace", "# A|B"},
		{"backspace removes an empty paragraph", "A\n\n|\n\nB", "backspace", "A|\n\nB"},
		{"backspace removes the empty paragraph above", "A\n\n\n\n|B", "backspace", "A\n\n|B"},
		{"backspace twice over empty paragraphs", "A\n\n\n\n|", "backspace backspace", "A|"},
		{"backspace after a fence goes into it", "```\nx\n```\n\n|B", "backspace", "```\nx|\n```\n\nB"},
		{"backspace after a fence drops an empty paragraph", "```\nx\n```\n\n|", "backspace", "```\nx|\n```"},
		{"backspace removes a rule", "A\n\n---\n\n|B", "backspace", "A\n\n|B"},
		{"backspace at the top", "|A", "backspace", "|A"},
		{"backspace drops the empty paragraph before the heading", "A\n\n\n\n## |T", "backspace", "A\n\n## |T"},
		{"backspace twice turns it into a paragraph", "A\n\n\n\n## |T", "backspace backspace", "A\n\n|T"},
		{"backspace drops the empty paragraph before a list", "A\n\n\n\n- |T", "backspace", "A\n\n\n\n|T"},
		{"tab is text in a paragraph", "a|b", "tab", "a\t|b"},
		{"delete joins paragraphs", "A|\n\nB", "delete", "A|B"},
		{"delete joins a heading", "A|\n\n## B", "delete", "A|B"},
		{"delete joins an item", "- A|\n- B", "delete", "- A|B"},
		{"delete removes an empty paragraph", "A\n\n|\n\nB", "delete", "A\n\n|B"},
		// Moving around
		{"left skips the blank line", "A\n\n|B", "left", "A|\n\nB"},
		{"right skips the blank line", "A|\n\nB", "right", "A\n\n|B"},
		{"left skips a list marker", "- a\n- |b", "left", "- a|\n- b"},
		{"right skips a list marker", "- a|\n- b", "right", "- a\n- |b"},
		{"left skips a heading marker", "A\n\n## |B", "left", "A|\n\n## B"},
		{"down skips the blank line", "ab|\n\ncd", "down", "ab\n\ncd|"},
		{"up skips the blank line", "ab\n\ncd|", "up", "ab|\n\ncd"},
		{"down stops in an empty paragraph", "ab|\n\n\n\ncd", "down", "ab\n\n|\n\ncd"},
		{"down at the end stays in the text", "a|b\n", "down", "ab|\n"},
		// Pairs
		{"bracket pair", "a |", "'(", "a (|)"},
		{"type over a bracket", "a |", "'( ')", "a ()|"},
		{"backspace empties a pair", "a |", "'( backspace", "a |"},
		{"apostrophe stays single", "don|", "''", "don'|"},
		{"code fence typing", "|", "'` '` '`", "```|"},
		{"bracket before a word", "|a", "'(", "(|a"},
		{"quote pair", "say |", "'\"", "say \"|\""},
		{"closing quote stays single", "say \"hi |", "'\"", "say \"hi \"|"},
		{"quote after a word", "say|", "'\"", "say\"|"},
		{"backtick stays single", "a |", "'`", "a `|"},
		// Moving blocks
		{"move a paragraph up", "A\n\nB|b\n\nC", "alt+up", "B|b\n\nA\n\nC"},
		{"move a paragraph down", "A|\n\nB", "alt+down", "B\n\nA|"},
		{"move at the edge", "A|\n\nB", "alt+up", "A|\n\nB"},
		{"move an item with its children", "- a\n- b|\n  - c\n- d", "alt+down", "- a\n- d\n- b|\n  - c"},
		{"move an ordered item", "1. a\n2. b|\n3. c", "alt+up", "1. b|\n2. a\n3. c"},
		{"move a nested item", "- a\n  - b\n  - c|", "alt+up", "- a\n  - c|\n  - b"},
		{"the first nested item moves its parent", "- x\n- a\n  - b|", "alt+up", "- a\n  - b|\n- x"},
		{"the first item moves the list", "P\n\n- a|\n- b\n\nQ", "alt+up", "- a|\n- b\n\nP\n\nQ"},
		{"a paragraph moves over a list", "P|\n- a\n- b", "alt+down", "- a\n- b\n\nP|"},
		{"move in a quote", "> a\n>\n> b|\n\nc", "alt+up", "> b|\n>\n> a\n\nc"},
		{"move the quote", "> a\n>\n> b|\n\nc", "alt+down", "c\n\n> a\n>\n> b|"},
		{"move code", "A\n\n```\nx|\n```", "alt+up", "```\nx|\n```\n\nA"},
		// Code and formulas
		{"fence", "```go|", "enter 'x", "```go\nx|\n```"},
		{"enter in code keeps the indentation", "```\n  a|\n```", "enter", "```\n  a\n  |\n```"},
		{"backspace at the start of code", "```\n|a\n```", "backspace", "```\n|a\n```"},
		{"delete at the end of code", "```\na|\n```", "delete", "```\na|\n```"},
		{"backspace removes an empty fence", "A\n\n```\n|\n```", "backspace", "A\n\n|"},
		{"left leaves code", "A\n\n```\n|a\n```", "left", "A|\n\n```\na\n```"},
		{"right leaves code", "```\na|\n```\n\nB", "right", "```\na\n```\n\n|B"},
		{"down leaves the last code block", "```\na|\n```", "down", "```\na\n```\n\n|"},
		{"formula", "$$|", "enter 'x", "$$\nx|\n$$"},
		// Shortcuts on every platform
		{"raise a paragraph", "a|", "mod+=", "###### a|"},
		{"lower a heading", "###### a|", "mod+-", "a|"},
		{"underline a word", "ab|c d", "mod+u", "<u>abc|</u> d"},
		{"underline off", "<u>ab|c</u> d", "mod+u", "abc| d"},
		{"clear format", "a **b _c|d_ e** f", "mod+\\", "a b c|d e f"},
		{"outdent", "- a\n  - |b", "mod+[", "- a\n- |b"},
		// Markers go with the last of their text
		{"backspace the last bold letter", "a **b|** c", "backspace", "a | c"},
		{"backspace the last nested letter", "a ***b|*** c", "backspace", "a | c"},
		{"delete the last code letter", "a `|b` c", "delete", "a | c"},
		{"backspace keeps the rest bold", "a **bc|** d", "backspace", "a **b|** d"},
		{"bold off at the end", "a **b|**", "mod+b 'c", "a **b**c|"},
		{"bold on again at the end", "a **b**|", "mod+b 'c", "a **bc|**"},
		{"backspace on a closing fence", "```\na\n```|\n\nB", "backspace", "```\na|\n```\n\nB"},
		{"a marker alone is text", "-|", "enter", "-\n\n|"},
		{"clear format at the end", "a **b|**", "mod+\\", "a b|"},
		{"delete a word", "a bc|d e", "mod+shift+d", "a | e"},
		{"indent", "- a\n- |b", "mod+]", "- a\n  - |b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, nl := range []string{"\n", "\r\n"} {
				if nl == "\r\n" && !strings.Contains(c.before, "\n") {
					continue // Nothing says this document uses CRLF.
				}
				synctest.Test(t, func(t *testing.T) {
					before := strings.ReplaceAll(c.before, "\n", nl)
					after := strings.ReplaceAll(c.after, "\n", nl)
					got := typeKeys(t, before, c.keys)
					if got != after {
						t.Errorf("%q + %s\n got %q\nwant %q", before, c.keys, got, after)
					}
				})
			}
		})
	}
}

func TestTyporaMacCommands(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS menu shortcuts")
	}
	const table = "| a | b |\n| :--- | ---: |\n| 1 | 2 |"
	for _, c := range []struct{ name, before, keys, after string }{
		{"task", "- [ ] a^", "ctrl+x", "- [x] a^"},
		{"task off", "- [x] a^", "ctrl+x", "- [ ] a^"},
		{"delete the paragraph", "A\n\nb^c\nd\n\nE", "meta+alt+shift+p", "A\n\n^E"},
		{"delete the line", "A\n\nb^c\nd", "meta+alt+shift+l", "A\n\n^\nd"},
		{"delete the formatted text", "a **b^c** d", "meta+alt+shift+e", "a **^** d"},
		{"select the paragraph", "A\n\nb^c\nd\n\nE", "meta+alt+p 'x", "A\n\nx^\n\nE"},
		{"delete the row", strings.Replace(table, "1", "1^", 1), "meta+alt+shift+l", "| ^a | b |\n| :--- | ---: |"},
		{"move a column", strings.Replace(table, "1", "1^", 1), "meta+ctrl+right", "| b | a |\n| ---: | :--- |\n| 2 | ^1 |"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				if got := typeKeysAt(t, c.before, "^", c.keys); got != c.after {
					t.Errorf("got %q\nwant %q", got, c.after)
				}
			})
		})
	}
}

func typeKeys(t *testing.T, before, keys string) string {
	t.Helper()
	return typeKeysAt(t, before, "|", keys)
}

func typeKeysAt(t *testing.T, before, mark, keys string) string {
	t.Helper()
	keys = strings.ReplaceAll(keys, "mod+", primaryModString())
	at := strings.Index(before, mark)
	h, s := openLiveEditor(t, before[:at]+before[at+len(mark):])
	v := h.w.sourceView
	v.SetSelection(at, at)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Frame())
	for key := range strings.FieldsSeq(keys) {
		if text, ok := strings.CutPrefix(key, "'"); ok {
			check(s.Type(text))
		} else if name, ok := strings.CutPrefix(key, primaryModString()); ok && strings.Contains(`[]\`, name) {
			// The headless driver turns these into {, } and |.
			mods := gfx.ModifierControl
			if runtime.GOOS == "darwin" {
				mods = gfx.ModifierMeta
			}
			if !h.w.typoraShortcut(mods, name) {
				t.Fatalf("%s is not a shortcut", key)
			}
		} else {
			check(s.Keys(key))
		}
		for len(h.w.edits) > 0 {
			h.acceptEdit()
		}
		check(s.Frame())
		// A local index must match one built from the whole document.
		checkLiveIndex(t, h.w)
	}
	_, caret := v.SelectionOffsets()
	text := v.TextSnapshot().String()
	return text[:caret] + mark + text[caret:]
}

func TestTyporaTableEditing(t *testing.T) {
	const table = "| a | b |\n| --- | --- |\n| 1 | 2 |"
	for _, c := range []struct{ name, before, keys, after string }{
		{"typed header", "|a|b|^", "enter", "| a | b |\n| --- | --- |\n| ^ |  |"},
		{"typed header before text", "|a|b|^\n\nx", "enter", "| a | b |\n| --- | --- |\n| ^ |  |\n\nx"},
		{"add a row", strings.Replace(table, "1", "1^", 1), "mod+enter", "| a | b |\n| --- | --- |\n| 1 | 2 |\n| ^ |  |"},
		{"up leaves the table", "x\n\n" + strings.Replace(table, "a", "a^", 1), "up", "x^\n\n" + table},
		{"down leaves the table", strings.Replace(table, "1", "1^", 1) + "\n\nx", "down", table + "\n\n^x"},
		{"down below the last table", strings.Replace(table, "1", "1^", 1), "down", table + "\n\n^"},
		{"backspace after a table", table + "\n\n^x", "backspace", strings.Replace(table, "2", "2^", 1) + "\n\nx"},
		{"shift enter breaks the cell's line", strings.Replace(table, "1", "1^", 1), "shift+enter", strings.Replace(table, "1", "1<br />^", 1)},
		{"enter in the last row leaves the table", strings.Replace(table, "1", "1^", 1) + "\n\nx", "enter", table + "\n\n^x"},
		{"tab after the last cell adds a row", strings.Replace(table, "2", "2^", 1), "tab", table + "\n| ^ |  |"},
		{"move a row", strings.Replace(table, "1", "1^", 1), "alt+up", "| ^1 | 2 |\n| --- | --- |\n| a | b |"},
		{"backspace removes an empty table after code", "```\nx\n```\n\n| ^ |  |\n| --- | --- |\n|  |  |\n\ny", "backspace 'z", "```\nx\n```\n\nz^\n\ny"},
		{"typing in a new row", strings.Replace(table, "2", "2^", 1), "tab 'x tab 'y", table + "\n| x | y^ |"},
		{"enter goes to the cell below", strings.Replace(table, "a", "^a", 1), "enter 'x", strings.Replace(table, "1", "x^", 1)},
		{"backspace goes back a cell", strings.Replace(table, "2", "^2", 1), "backspace", strings.Replace(table, "1", "1^", 1)},
		{"backspace removes an empty table", "x\n\n| ^  |   |\n| --- | --- |\n|   |   |", "backspace", "x^"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				if got := typeKeysAt(t, c.before, "^", c.keys); got != c.after {
					t.Errorf("%q + %s\n got %q\nwant %q", c.before, c.keys, got, c.after)
				}
			})
		})
	}
}

func checkLiveIndex(t *testing.T, w *previewWindow) {
	t.Helper()
	got := append([]liveBlock(nil), w.live.blocks...)
	w.rebuildLiveIndex()
	if len(got) != len(w.live.blocks) {
		t.Fatalf("local index has %d blocks, want %d\n%+v\n%+v", len(got), len(w.live.blocks), got, w.live.blocks)
	}
	for i := range got {
		if got[i] != w.live.blocks[i] {
			t.Fatalf("block %d: %+v want %+v", i, got[i], w.live.blocks[i])
		}
	}
}

func TestTyporaPasteHTML(t *testing.T) {
	const page = `<h2>H</h2><p>x <b>y</b></p><ul><li>z</li></ul>`
	for _, c := range []struct{ name, before, html, plain, after string }{
		{"inline in a paragraph", "a ^ c", "<i>b</i>", "b", "a *b*^ c"},
		{"blocks in an empty paragraph", "A\n\n^\n\nB", page, "", "A\n\n## H\n\nx **y**\n\n- z^\n\nB"},
		{"blocks in the middle of text", "a ^b", page, "", "a \n\n## H\n\nx **y**\n\n- z^\n\nb"},
		{"paragraphs join the text", "a ^", "<p>b</p><p><b>c</b></p>", "", "a b\n\n**c**^"},
		{"blocks in an item", "- a\n- ^", "<p>b</p><p><b>c</b></p>", "", "- a\n- b\n\n  **c**^"},
		{"blocks in a quote", "> ^", "<p>b</p><p><b>c</b></p>", "", "> b\n>\n> **c**^"},
		{"into a heading", "# a ^", "<b>b</b>", "", "# a **b**^"},
		{"code takes the text", "```\n^\n```", "<b>b</b>", "b", "```\nb^\n```"},
		{"own copies keep their source", "^", copyMarker + "<p><b>b</b></p>", "__b__", "__b__^"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				at := strings.Index(c.before, "^")
				h, s := openLiveEditor(t, c.before[:at]+c.before[at+1:])
				h.w.sourceView.SetSelection(at, at)
				s.Driver().SetClipboardHTML(c.html, c.plain)
				if err := s.Keys(primaryModString() + "v"); err != nil {
					t.Fatal(err)
				}
				for len(h.w.edits) > 0 {
					h.acceptEdit()
				}
				_, caret := h.w.sourceView.SelectionOffsets()
				text := h.w.sourceView.TextSnapshot().String()
				if got := text[:caret] + "^" + text[caret:]; got != c.after {
					t.Errorf("\n got %q\nwant %q", got, c.after)
				}
			})
		})
	}
}

func TestTyporaCopyAsHTML(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "a **b** c\n\n- d"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		v.SetSelection(2, 7)
		copied := func(key, html, plain string) {
			t.Helper()
			if err := s.Keys(primaryModString() + key); err != nil {
				t.Fatal(err)
			}
			if got := s.Driver().ClipboardHTML(); got != copyMarker+html {
				t.Errorf("html = %q, want %q", got, html)
			}
			if got, _ := app.ClipboardText(); got != plain {
				t.Errorf("text = %q, want %q", got, plain)
			}
		}
		copied("c", "<strong>b</strong>", "**b**")
		v.SetSelection(0, len(src))
		copied("c", "<p>a <strong>b</strong> c</p>\n<ul>\n<li>d</li>\n</ul>", src)
		v.SetSelection(1, 7)
		copied("x", "<strong>b</strong>", " **b**")
		h.acceptEdit()
		if got := h.w.draftText(); got != "a c\n\n- d" {
			t.Errorf("after cut: %q", got)
		}
	})
}
