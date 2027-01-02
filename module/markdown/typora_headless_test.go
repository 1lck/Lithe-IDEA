//go:build vivahead

package main

import (
	"runtime"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func primaryModString() string {
	if runtime.GOOS == "darwin" {
		return "cmd+"
	}
	return "ctrl+"
}

func TestTyporaEmptyStructuresHaveVisibleCaret(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"empty-h1", "# "},
		{"empty-bullet", "- "},
		{"empty-ordered", "1. "},
		{"empty-task", "- [ ] "},
		{"empty-quote", "> "},
		{"multiline-empty-quote", "> first\n> "},
		{"empty-code-fence", "```go\n\n```"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, s := openLiveEditor(t, tc.src)
				v := h.w.sourceView
				at := len(tc.src)
				if tc.name == "empty-code-fence" {
					at = len("```go\n")
				}
				v.SetSelection(at, at)
				if err := s.Frame(); err != nil {
					t.Fatal(err)
				}
				r, ok := v.CaretRect()
				if !ok || r.Height <= 0 {
					t.Fatalf("%s: expected visible caret rect at offset %d, got %v ok=%v", tc.name, at, r, ok)
				}
			})
		})
	}
}

func TestTyporaParagraphEnterShiftEnterSmartBackspaceAndOrderedList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, s := openLiveEditor(t, "First paragraph")
		w, v := h.w, h.w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}

		// Enter in a non-empty paragraph inserts a real Markdown paragraph break (\n\n).
		end := v.TextSnapshot().Len()
		v.SetSelection(end, end)
		check(s.Keys("enter"))
		h.acceptEdit()
		check(s.Frame())
		if got := w.draftText(); got != "First paragraph\n\n" {
			t.Fatalf("Typora Enter = %q, want %q", got, "First paragraph\n\n")
		}

		// Immediate Backspace collapses the paragraph break cleanly in one keystroke.
		check(s.Keys("backspace"))
		h.acceptEdit()
		check(s.Frame())
		if got := w.draftText(); got != "First paragraph" {
			t.Fatalf("symmetric Backspace = %q, want %q", got, "First paragraph")
		}

		// Shift+Enter inserts a soft single-newline break.
		check(s.Keys("shift+enter"))
		h.acceptEdit()
		check(s.Frame())
		if got := w.draftText(); got != "First paragraph\n" {
			t.Fatalf("Shift+Enter = %q, want %q", got, "First paragraph\n")
		}

		// Smart Backspace strips heading, list, task, and quote prefixes cleanly.
		for _, tc := range []struct{ start, want string }{
			{"## Title", "Title"},
			{"- Item", "Item"},
			{"1. Item", "Item"},
			{"- [ ] Task", "Task"},
			{"- [ ] ", ""},
			{"> Quote", "Quote"},
		} {
			w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "notes.md", Version: w.version + 1, Text: tc.start})
			check(s.Frame())
			pos := len(tc.start)
			if i := strings.LastIndexByte(tc.start, ' '); i >= 0 && i+1 < len(tc.start) {
				pos = i + 1
			}
			v.SetSelection(pos, pos)
			check(s.Frame())
			check(s.Keys("backspace"))
			h.acceptEdit()
			check(s.Frame())
			if got := w.draftText(); got != tc.want {
				t.Fatalf("smart Backspace on %q = %q, want %q", tc.start, got, tc.want)
			}
		}

		// Ordered list Enter auto-renumbers following siblings in one undoable edit.
		w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "notes.md", Version: w.version + 1, Text: "1. Alpha\n2. Beta\n3. Gamma"})
		check(s.Frame())
		v.SetSelection(len("1. Alpha"), len("1. Alpha"))
		check(s.Keys("enter"))
		h.acceptEdit()
		check(s.Frame())
		wantList := "1. Alpha\n2. \n3. Beta\n4. Gamma"
		if got := w.draftText(); got != wantList {
			t.Fatalf("ordered renumber = %q, want %q", got, wantList)
		}
		if !v.Undo() {
			t.Fatal("undo ordered renumber failed")
		}
		h.acceptEdit()
		if got := w.draftText(); got != "1. Alpha\n2. Beta\n3. Gamma" {
			t.Fatalf("undo did not restore original ordered list: %q", got)
		}

		// $$ + Enter auto-closes display math block.
		w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "notes.md", Version: w.version + 1, Text: "$$"})
		check(s.Frame())
		v.SetSelection(2, 2)
		check(s.Keys("enter"))
		h.acceptEdit()
		check(s.Frame())
		if got := w.draftText(); got != "$$\n\n$$" {
			t.Fatalf("math auto-close = %q, want %q", got, "$$\n\n$$")
		}
	})
}

func TestTyporaShortcutsWordWrapAndExitBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		primary := primaryModString()
		h, s := openLiveEditor(t, "Hello world")
		w, v := h.w, h.w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}

		// Cmd/Ctrl+2 turns paragraph into H2; pressing Cmd/Ctrl+2 again toggles back to paragraph.
		v.SetSelection(2, 2)
		check(s.Keys(primary + "2"))
		h.acceptEdit()
		if got := w.draftText(); got != "## Hello world" {
			t.Fatalf("Cmd+2 = %q", got)
		}
		check(s.Keys(primary + "2"))
		h.acceptEdit()
		if got := w.draftText(); got != "Hello world" {
			t.Fatalf("Cmd+2 toggle off = %q", got)
		}

		// Cmd/Ctrl+1 then Cmd/Ctrl+0 returns to paragraph.
		check(s.Keys(primary + "1"))
		h.acceptEdit()
		check(s.Keys(primary + "0"))
		h.acceptEdit()
		if got := w.draftText(); got != "Hello world" {
			t.Fatalf("Cmd+1 then Cmd+0 = %q", got)
		}

		// Collapsed caret inside word + Cmd/Ctrl+B wraps the whole word.
		v.SetSelection(2, 2)
		check(s.Keys(primary + "b"))
		h.acceptEdit()
		if got := w.draftText(); got != "**Hello** world" {
			t.Fatalf("word-at-caret bold = %q", got)
		}

		// Cmd/Ctrl+E selects the formatted text around the caret, then Ctrl+`
		// (Ctrl+Shift+` elsewhere) makes inline code.
		check(s.Keys(primary + "e"))
		if got := v.SelectedText(); got != "Hello" {
			t.Fatalf("Cmd+E selected %q", got)
		}
		at := strings.Index(w.draftText(), "world")
		v.SetSelection(at, at+len("world"))
		code := "ctrl+shift+`"
		if runtime.GOOS == "darwin" {
			code = "ctrl+`"
		}
		check(s.Keys(code))
		h.acceptEdit()
		if !strings.Contains(w.draftText(), "`world`") {
			t.Fatalf("%s inline code = %q", code, w.draftText())
		}

		// Cmd/Ctrl+Enter exits a fenced code block cleanly into a new paragraph below.
		const fenced = "```go\nfmt.Println(1)\n```"
		w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "notes.md", Version: w.version + 1, Text: fenced})
		check(s.Frame())
		v.SetSelection(len("```go\nfmt"), len("```go\nfmt"))
		check(s.Keys(primary + "enter"))
		h.acceptEdit()
		check(s.Frame())
		if got := w.draftText(); got != fenced+"\n\n" {
			t.Fatalf("Cmd+Enter exit code fence = %q, want %q", got, fenced+"\n\n")
		}
	})
}

func TestTyporaTableProtectionToolbarAndCodeLangPicker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "Before\n\n| A | B |\n| --- | --- |\n| one | two |\n\n```go\nfmt.Println(1)\n```"
		h, s := openLiveEditor(t, src)
		w, v := h.w, h.w.sourceView
		w.lang = i18n.English
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Frame())

		// Place caret inside cell "one" and verify Cmd/Ctrl+Backspace never deletes the leading pipe.
		at := strings.Index(src, "one") + 2
		v.SetSelection(at, at)
		check(s.Frame())
		check(s.Keys(primaryModString() + "backspace"))
		h.acceptEdit()
		check(s.Frame())
		if !strings.Contains(w.draftText(), "| e | two |") {
			t.Fatalf("Cmd+Backspace in table cell corrupted pipes: %q", w.draftText())
		}
		if !v.Undo() {
			t.Fatal("undo table cell delete failed")
		}
		h.acceptEdit()
		check(s.Frame())

		// Pasting multi-line piped text inside a cell sanitizes `|` and `\n`.
		at = strings.Index(w.draftText(), "one") + 3
		v.SetSelection(at, at)
		check(s.Frame())
		if !w.escapeTableTextInput(at, at, " x | y\nz") {
			t.Fatal("escapeTableTextInput did not sanitize piped multiline text")
		}
		h.acceptEdit()
		if !strings.Contains(w.draftText(), `| one x \| y<br>z | two |`) {
			t.Fatalf("sanitized cell text = %q", w.draftText())
		}
		if !v.Undo() {
			t.Fatal("undo sanitized paste failed")
		}
		h.acceptEdit()
		check(s.Frame())

		// Click live table toolbar actions: Align Center, +Row, +Col.
		at = strings.Index(w.draftText(), "one") + 1
		v.SetSelection(at, at)
		check(s.Frame())
		check(s.ClickLabel(tr(w.lang, "table.alignCenter")))
		h.acceptEdit()
		check(s.Frame())
		if !strings.Contains(w.draftText(), "| :---: | --- |") {
			t.Fatalf("table align center button failed: %q", w.draftText())
		}
		check(s.ClickLabel(tr(w.lang, "table.resize")))
		check(s.Frame())
		check(s.ClickLabel("2 × 3"))
		h.acceptEdit()
		check(s.Frame())
		if !strings.Contains(w.draftText(), "| one | two |\n|  |  |") {
			t.Fatalf("table add row button failed: %q", w.draftText())
		}

		// Left at cell 0 exits above the table cleanly.
		cell0 := strings.Index(w.draftText(), "A")
		v.SetSelection(cell0, cell0)
		check(s.Frame())
		check(s.Keys("left"))
		if _, caret := v.Selection(); caret >= cell0 {
			t.Fatalf("Left at cell 0 remained trapped at %d", caret)
		}

		// The language shows while the caret is in the code. Switch it there
		// without tearing down live mode.
		at = strings.Index(w.draftText(), "Println")
		v.SetSelection(at, at)
		check(s.Frame())
		check(s.ClickLabel(tr(w.lang, "code.language")))
		check(s.Frame())
		check(s.ClickLabel("python"))
		h.acceptEdit()
		check(s.Frame())
		if !strings.Contains(w.draftText(), "```python\n") {
			t.Fatalf("code language switch failed: %q", w.draftText())
		}
		if w.live == nil {
			t.Fatal("changing code language tore down live mode")
		}
	})
}

func TestTyporaPlainClickEditsLinkAndCmdClickOpens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "Read [Guide](guide.md) here"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Frame())
		// Plain click places caret inside link label without expanding raw URL inline
		// and opens the anchored inline inspector pill instead of following the link.
		check(s.ClickLabel("Guide"))
		check(s.Frame())
		if got, ok := v.RenderedDocBlockText(0); !ok || got != "Read Guide here" {
			t.Fatalf("plain click should keep link text zero-jump: ok=%v text=%q", ok, got)
		}
		if _, err := s.Locate(tr(h.w.lang, "inspector.edit")); err != nil {
			t.Fatalf("anchored link inspector did not appear: %v", err)
		}
		// Leave link so it renders cleanly again, then Cmd/Ctrl+Click to open.
		v.SetSelection(0, 0)
		check(s.Frame())
		modKey := gfx.KeyControlLeft
		if runtime.GOOS == "darwin" {
			modKey = gfx.KeyMetaLeft
		}
		check(s.Driver().KeyDown(modKey, ""))
		err := s.ClickLabel("Guide")
		_ = s.Driver().KeyUp(modKey, "")
		check(err)
		id, params := h.request("editor/open")
		if params["resource"].(object)["path"] != "guide.md" {
			t.Fatalf("unexpected open params: %v", params)
		}
		h.reply(id, object{"opened": true})
	})
}
