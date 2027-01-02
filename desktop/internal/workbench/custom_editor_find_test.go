package workbench

import (
	"os"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type findingSaveEditor struct {
	*delayedEditor
	enabled, reveal, once, passive bool
	requests                       int
	first                          ui.Field
	auto                           bool
}

func (v *findingSaveEditor) Find() bool {
	v.requests++
	v.reveal = v.enabled && !v.passive
	return v.enabled
}

func (v *findingSaveEditor) Draw(_ pluginview.Palette, _ bool) {
	if v.auto {
		ui.TextField(&v.first, "Title text", "").FillWidth().AutoFocus()
	}
	ui.TextField(&v.field, "Page text", "").FillWidth()
	ui.Part("editor-find-test")
	id := ui.ID()
	if v.reveal {
		if v.once {
			ui.Canvas().RequestFocusOnce(id)
		} else {
			ui.Canvas().RequestFocus(id)
		}
		v.reveal = false
	}
	ui.TextField(&v.filter, "Filter", "", ui.WithID(id)).FillWidth()
}

func TestNativeCustomEditorFindAndDocumentComposition(t *testing.T) {
	for _, mode := range []string{"request", "once", "shortcut", "delayed", "no request", "expired", "intervening save", "intervening key", "window blur"} {
		t.Run(mode, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			f := &findingSaveEditor{delayedEditor: editor, once: mode == "once" || mode == "delayed", passive: mode != "request" && mode != "once" && mode != "shortcut", auto: mode == "delayed"}
			v := d.custom.view
			v.native.native = f
			h.app.invalidator.Invalidate()
			h.settle()
			h.clickNamed("Page text")
			page := v.focus
			if page.IsZero() {
				t.Fatal("missing initial document control")
			}
			h.app.openEditorFind(false, surfaceShortcut)
			if f.requests != 1 || d.find.open {
				t.Fatal("unhandled native find stole focus")
			}
			f.enabled = true
			if mode == "shortcut" || mode == "delayed" {
				if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
					t.Fatalf("find shortcut handled=%v, error=%v", handled, err)
				}
			} else {
				h.app.openEditorFind(true, surfaceShortcut)
			}
			if f.requests != 2 || d.find.open {
				t.Fatal("find did not ask the native editor")
			}
			h.app.invalidator.Invalidate()
			h.settle()
			if f.passive {
				if !v.input.find.IsZero() || v.focus != page {
					t.Fatal("handling find without a focus request changed the editing control")
				}
				switch mode {
				case "delayed":
					for range 3 {
						h.app.invalidator.Invalidate()
						h.settle()
					}
				case "expired":
					if err := h.driver.Advance(time.Second); err != nil {
						t.Fatal(err)
					}
				case "intervening key":
					if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
						t.Fatal(err)
					}
				case "window blur":
					h.app.settings.DisableAutoSave = true
					h.app.onFocusLost()
				case "intervening save":
					editor.reply <- nil
					saveEditorChord(t, h)
					h.await("save before a new focus request", func() bool { return editor.released && !d.saving })
				}
				if mode == "no request" {
					h.clickNamed("Filter")
				} else {
					f.reveal = true
					h.app.invalidator.Invalidate()
					h.settle()
				}
				if v.focus.IsZero() || v.focus == page {
					t.Fatal("missing focus change after a passive find")
				}
			}
			if f.passive && mode != "delayed" {
				if !v.input.find.IsZero() {
					t.Fatal("a later control was classified as a find request")
				}
				if err := h.driver.Compose("ni"); err != nil {
					t.Fatal(err)
				}
				if !v.composing() {
					t.Fatal("an unrelated focus change was classified as a find request")
				}
				if err := h.driver.CancelComposition(); err != nil {
					t.Fatal(err)
				}
				return
			}
			if v.focus.IsZero() || v.focus == page || v.focus != v.input.find {
				t.Fatalf("actual focus %v, remembered find control %v, original control %v", v.focus, v.input.find, page)
			}
			if err := h.driver.Compose("ni"); err != nil {
				t.Fatal(err)
			}
			if v.composing() {
				t.Fatal("search IME was misclassified as document input")
			}
			insertFirst(t, d, "persist ")
			editor.reply <- nil
			saveEditorChord(t, h)
			h.await("save while composing a search", func() bool { return editor.released && !d.saving })
			if data, err := os.ReadFile(d.path); err != nil || string(data) != "persist # Title\n" || d.dirty() {
				t.Fatalf("disk=%q err=%v dirty=%v", data, err, d.dirty())
			}
			if err := h.driver.CancelComposition(); err != nil {
				t.Fatal(err)
			}
			h.clickNamed("Page text")
			if err := h.driver.Compose("ni"); err != nil {
				t.Fatal(err)
			}
			if !v.composing() {
				t.Fatal("editing IME no longer protects document after find")
			}
			if err := h.driver.CancelComposition(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// An AutoFocus declaration remains on the canvas after the user has moved on.
// It is not a request from the find hook, even when it belongs to this editor.
func TestNativeCustomEditorFindDoesNotExemptPersistentAutoFocus(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	a, v := h.app, d.custom.view
	a.settings.DisableAutoSave = true
	v.native.native = &findingSaveEditor{delayedEditor: editor, enabled: true, passive: true, auto: true}
	a.invalidator.Invalidate()
	h.settle()
	h.clickNamed("Title text")
	title := v.focus
	h.clickNamed("Page text")
	if title.IsZero() || v.focus.IsZero() || v.focus == title {
		t.Fatal("expected two distinct editing controls")
	}
	a.openEditorFind(false, surfaceShortcut)
	a.invalidator.Invalidate()
	h.settle()
	if v.focus == title {
		t.Fatal("persistent autofocus unexpectedly moved focus")
	}
	h.clickNamed("Title text")
	if err := h.driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	if v.focus != title || !v.composing() || v.input.find == title {
		t.Fatalf("title IME lost its protection, focus=%v find=%v composing=%t", v.focus, v.input.find, v.composing())
	}
	insertFirst(t, d, "pending ")
	saveEditorChord(t, h)
	refused := false
	a.saveBeforeClose(a.project, d, func(ok bool) { refused = !ok })
	if !refused || editor.calls != 0 || v.save != nil || d.saving || !d.dirty() {
		t.Fatalf("close refused=%v calls=%d saving=%v dirty=%v", refused, editor.calls, d.saving, d.dirty())
	}
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" {
		t.Fatalf("disk=%q err=%v", data, err)
	}
	if err := h.driver.CancelComposition(); err != nil {
		t.Fatal(err)
	}
}
