package workbench

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

func TestMarkdownFormattingBars(t *testing.T) {
	for _, top := range []bool{false, true} {
		t.Run(map[bool]string{true: "top", false: "floating"}[top], func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: "dark", MarkdownToolbar: top, HideMarkdownFloatingBar: top}); err != nil {
				t.Fatal(err)
			}
			h := newHarnessWithOptions(t, Options{Store: prefs, Kernel: &testKernel{Client: core.NewClient()}})
			const source = "# Title\n\n中文🙂"
			d := openMarkdown(t, h, source)
			h.click(center(editorRect(h, d)))
			v := d.view
			v.SetSelection(len(source), len("# Title\n\n"))
			h.settle()
			bold := i18n.Shared(h.app.language(), "desktop.markdown.bold")
			h.await("formatting enabled", func() bool {
				for _, hit := range h.driver.Snapshot().Hits {
					if hit.Label == bold && !hit.IsLabel && !hit.Disabled {
						return true
					}
				}
				return false
			})
			box := h.hitLabeled(bold)
			if sel, ok := v.SelectionBounds(); !ok || (box.Y < sel.Bottom() && box.Bottom() > sel.Y) {
				t.Fatal("bar overlaps selection")
			}
			h.click(center(box))
			h.await("bold change", func() bool { return v.TextSnapshot().String() == "# Title\n\n**中文🙂**" })
			if v.SelectedText() != "中文🙂" || !v.Undo() || v.TextSnapshot().String() != source {
				t.Fatal("wrong selection or undo")
			}
			if a, b := v.SelectionOffsets(); a != len(source) || b != len("# Title\n\n") {
				t.Fatal("lost backward selection")
			}
			for _, tc := range []struct{ id, mark string }{{"strikethrough", "~~"}, {"inlineCode", "`"}} {
				for _, expected := range []string{"# Title\n\n" + tc.mark + "中文🙂" + tc.mark, source} {
					h.await(tc.id+" enabled", func() bool {
						s := h.app.markdownEditing
						return s.current(d) && s.index(tc.id) >= 0
					})
					h.click(center(h.hitLabeled(h.app.markdownActionLabel(tc.id))))
					h.await(tc.id+" toggle", func() bool {
						return v.TextSnapshot().String() == expected && v.SelectedText() == "中文🙂"
					})
				}
			}
			h.typeText("next")
			if !strings.HasSuffix(v.TextSnapshot().String(), "\nnext") {
				t.Fatal("lost editor focus")
			}
		})
	}
}

func TestMarkdownSlashGuards(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, "\n")
	h.click(center(editorRect(h, d)))
	d.view.SetSelection(0, 0)
	if err := h.driver.Compose("/"); err != nil {
		t.Fatal(err)
	}
	h.typeText("/")
	if h.app.markdownEditing != nil {
		t.Fatal("a committed composition started a query")
	}
	h.key(gfx.KeyBackspace)
	h.typeText("/")
	h.typeText("table")
	h.await("template", func() bool { return controlShown(h, i18n.Shared(h.app.language(), "desktop.markdown.table")) })
	s := h.app.markdownEditing
	candidate := s.items[0]
	notices := h.app.notifications.nextID
	d.view.SetSelection(0, 0)
	h.app.applyMarkdownEdit(s, candidate)
	d.view.SetSelection(6, 6)
	d.view.SetReadOnly(true)
	h.app.applyMarkdownEdit(s, candidate)
	if got := d.view.TextSnapshot().String(); got != "/table\n" || h.app.notifications.nextID != notices {
		t.Fatalf("stale edit: %q", got)
	}
	d.view.SetReadOnly(false)
	h.key(gfx.KeyEnter)
	if got := d.view.TextSnapshot().String(); got != "/table\n\n" {
		t.Fatalf("unselected Enter changed the path: %q", got)
	}
}

func TestMarkdownSlashVisibility(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, "\n")
	h.click(center(editorRect(h, d)))
	d.view.SetSelection(0, 0)
	h.typeText("/")
	h.typeText("table")
	table := h.app.markdownActionLabel("table")
	h.await("visible slash menu", func() bool { return controlShown(h, table) })
	h.key(gfx.KeyDown)
	if err := h.driver.Resize(800, 110); err != nil {
		t.Fatal(err)
	}
	h.await("menu hidden after resize", func() bool { return !controlShown(h, table) })
	for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown, gfx.KeyEnter, gfx.KeyEscape} {
		if h.app.markdownKey(d, gfx.KeyEvent{Key: key}) {
			t.Fatalf("hidden menu consumed %v", key)
		}
	}
	if err := h.driver.Resize(1180, 700); err != nil {
		t.Fatal(err)
	}
	h.await("menu after restoring window", func() bool { return controlShown(h, table) })
	h.key(gfx.KeyEnter)
	if got := d.view.TextSnapshot().String(); got != "/table\n\n" {
		t.Fatalf("restoring the menu rearmed a hidden choice: %q", got)
	}
}

func TestMarkdownSlashEscapeBeforeResults(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, "/\n")
	h.click(center(editorRect(h, d)))
	d.view.SetSelection(1, 1)
	// Dispatch before the next frame starts the effect, without racing its timer.
	h.app.startMarkdownEdit(d, "slash", 0)
	for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown, gfx.KeyEnter} {
		if h.app.markdownKey(d, gfx.KeyEvent{Key: key}) {
			t.Fatalf("pending query consumed %v", key)
		}
	}
	if !h.app.markdownKey(d, gfx.KeyEvent{Key: gfx.KeyEscape}) || h.app.markdownEditing != nil {
		t.Fatal("Escape did not cancel the pending query")
	}
	if d.view.TextSnapshot().String() != "/\n" || h.app.markdownKey(d, gfx.KeyEvent{Key: gfx.KeyEscape}) {
		t.Fatal("dismissed query changed the source or consumed another Escape")
	}
}

func TestMarkdownSlashNoMatchPassesEscape(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, "\n")
	h.click(center(editorRect(h, d)))
	d.view.SetSelection(0, 0)
	h.typeText("/")
	h.typeText("zzzz")
	h.await("empty result", func() bool {
		s := h.app.markdownEditing
		return s != nil && s.items != nil && len(s.items) == 0
	})
	if h.app.markdownKey(d, gfx.KeyEvent{Key: gfx.KeyEscape}) {
		t.Fatal("empty slash menu consumed Escape")
	}
}

func TestMarkdownInvalidPlan(t *testing.T) {
	for _, selectOnly := range []bool{true, false} {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		d := openMarkdown(t, h, "word")
		h.click(center(editorRect(h, d)))
		d.view.SetSelection(0, 4)
		h.await("format actions", func() bool { return controlShown(h, h.app.markdownActionLabel("bold")) })
		before := h.app.notifications.nextID
		h.app.applyMarkdownEdit(h.app.markdownEditing, core.MarkdownEdit{SelectOnly: selectOnly, SelectionStart: 99, Text: "bad"})
		if h.app.notifications.nextID == before || d.view.TextSnapshot().String() != "word" || d.view.SelectedText() != "word" {
			t.Errorf("invalid plan should report failure without editing (selectOnly=%v)", selectOnly)
		}
	}
}

func TestMarkdownSlashTyping(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, "# Title\n\n")
	h.click(center(editorRect(h, d)))
	v := d.view
	v.SetSelection(v.TextSnapshot().Len(), v.TextSnapshot().Len())
	h.typeText("/")
	if err := h.driver.Compose("biao"); err != nil {
		t.Fatal(err)
	}
	h.typeText("表")
	table := i18n.Shared(h.app.language(), "desktop.markdown.table")
	h.await("table choice", func() bool { return controlShown(h, table) })
	h.key(gfx.KeyDown)
	h.key(gfx.KeyEnter)
	h.typeText("名称")
	if got := v.TextSnapshot().String(); !strings.Contains(got, "| 名称 |  |\n| --- | --- |") {
		t.Fatalf("table: %q", got)
	}
	if !v.Undo() || !v.Undo() || v.TextSnapshot().String() != "# Title\n\n/表" {
		t.Fatal("one undo for typing, one for insertion")
	}
	h.settle()
	if controlShown(h, table) {
		t.Fatal("undo reopened menu")
	}
	v.SetSelection(len("# Title\n\n"), v.TextSnapshot().Len())
	h.key(gfx.KeyBackspace)
	h.typeText("/")
	h.typeText("列表")
	h.await("three list choices", func() bool {
		s := h.app.markdownEditing
		return s != nil && len(s.items) == 3 && controlShown(h, h.app.markdownActionLabel("taskList"))
	})
	h.key(gfx.KeyUp)
	h.key(gfx.KeyEnter)
	if v.TextSnapshot().String() != "# Title\n\n- [ ] " || !v.Undo() || v.TextSnapshot().String() != "# Title\n\n/列表" {
		t.Fatal("task list insertion or undo changed the original query")
	}
	h.settle()
	v.SetSelection(len("# Title\n\n"), v.TextSnapshot().Len())
	h.key(gfx.KeyBackspace)
	h.typeText("/")
	h.typeText("table")
	h.await("table choice again", func() bool { return controlShown(h, table) })
	h.key(gfx.KeyEscape)
	if controlShown(h, table) || !strings.HasSuffix(v.TextSnapshot().String(), "/table") {
		t.Fatal("escape changed input")
	}
}
