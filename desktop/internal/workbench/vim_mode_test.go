package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func openVimDoc(t *testing.T, h *harness, p *project, root, name string) *document {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	h.app.openFile(p, path)
	h.await("open "+name, func() bool {
		d := p.docs.byPath(path)
		return d != nil && p.selectedDocument(p.docs.group) == d && !d.checking && !d.checkPending
	})
	doc := p.docs.byPath(path)
	if doc == nil {
		t.Fatalf("document %s did not open", name)
	}
	h.frames()
	return doc
}

func waitSettingsSaved(t *testing.T, a *App) {
	t.Helper()
	if idle := a.settingsPublication.settingsSaveIdle(); idle != nil {
		select {
		case <-idle:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for settings save")
		}
	}
}

func TestVimModeToggleStatusBarAndPersistence(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeTreeFiles(t, root, "main.txt")

	first := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(dir),
		Languages: []string{"en-US"},
	})
	first.app.settings.DisableAutoSave = true
	first.open(root)
	p := first.app.project
	d := openVimDoc(t, first, p, root, "main.txt")

	vimIdx, ok := first.app.chrome.index[itemVim]
	if !ok {
		t.Fatal("itemVim missing from status bar catalog")
	}
	if first.app.settings.VimMode || first.app.vimStatusShown(vimIdx) || d.view.VimOn() || d.view.VimStatus() != "" {
		t.Fatalf("initial Vim state = setting:%v shown:%v view:%v status:%q",
			first.app.settings.VimMode, first.app.vimStatusShown(vimIdx), d.view.VimOn(), d.view.VimStatus())
	}

	if !runCommand(first.app, "editor.vimMode") {
		t.Fatal("editor.vimMode command not runnable")
	}
	first.settle()
	// First paint applies VimMode to d.view during Draw; a follow-up invalidated paint updates statusBar.
	first.app.invalidator.Invalidate()
	if err := first.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	first.frames()
	if !first.app.settings.VimMode || !first.app.vimStatusShown(vimIdx) || !d.view.VimOn() {
		t.Fatalf("after command toggle on: setting=%v shown=%v view=%v",
			first.app.settings.VimMode, first.app.vimStatusShown(vimIdx), d.view.VimOn())
	}

	words := first.app.editorMessages()
	if got := first.app.vimStatusText(); got != words.VimNormal {
		t.Fatalf("vimStatusText = %q, want %q", got, words.VimNormal)
	}
	if !first.shows(words.VimNormal) {
		t.Fatalf("status bar did not render %q", words.VimNormal)
	}

	// Focus the editor and drive mode transitions reflected in the status bar.
	first.click(center(first.hit(d.hit)))
	first.settleChain()
	for _, step := range []struct {
		typeText string
		key      gfx.Key
		want     string
	}{
		{typeText: "i", want: words.VimInsert},
		{key: gfx.KeyEscape, want: words.VimNormal},
		{typeText: "v", want: words.VimVisual},
		{typeText: "V", want: words.VimVisualLine},
		{key: gfx.KeyEscape, want: words.VimNormal},
		{typeText: "/", want: "/"},
		{key: gfx.KeyEscape, want: words.VimNormal},
	} {
		if step.typeText != "" {
			if err := first.driver.Type(step.typeText); err != nil {
				t.Fatal(err)
			}
		} else if err := first.driver.Key(step.key, 0); err != nil {
			t.Fatal(err)
		}
		first.frames()
		if got := first.app.vimStatusText(); got != step.want {
			t.Fatalf("after step %+v vimStatusText = %q, want %q", step, got, step.want)
		}
		if !first.shows(step.want) {
			t.Fatalf("status bar did not render %q", step.want)
		}
	}

	// Toggling off hides the status bar item and disables Vim on open editors.
	if !runCommand(first.app, "editor.vimMode") {
		t.Fatal("editor.vimMode command not runnable")
	}
	first.settle()
	first.frames()
	if first.app.settings.VimMode || first.app.vimStatusShown(vimIdx) || d.view.VimOn() {
		t.Fatalf("after toggling off: setting=%v shown=%v view=%v",
			first.app.settings.VimMode, first.app.vimStatusShown(vimIdx), d.view.VimOn())
	}

	// Toggle back on, wait for persistence, and confirm a reopened workbench restores Vim mode.
	if !runCommand(first.app, "editor.vimMode") {
		t.Fatal("editor.vimMode command not runnable")
	}
	first.settle()
	first.frames()
	waitSettingsSaved(t, first.app)

	var saved settings
	if found, err := first.store.Load(settingsFile, &saved); err != nil || !found || !saved.VimMode {
		t.Fatalf("persisted VimMode = %v (found=%v err=%v), want true", saved.VimMode, found, err)
	}

	reopened := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(dir),
		Languages: []string{"en-US"},
	})
	reopened.open(root)
	doc2 := openVimDoc(t, reopened, reopened.app.project, root, "main.txt")
	if !reopened.app.settings.VimMode || !doc2.view.VimOn() {
		t.Fatalf("reopened VimMode=%v view.VimOn=%v, want true", reopened.app.settings.VimMode, doc2.view.VimOn())
	}
}

func TestVimOwnsControlChordsOnlyWhenEnabledAndEditorFocused(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "one.txt", "two.txt")
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	// Bind Ctrl+W to CloseTab so we can verify windowShortcuts defers to Vim only while focused on the editor.
	ctrlW, ok := keymap.Parse(gfx.ModifierControl, "w")
	if !ok {
		t.Fatal("failed to parse ctrl+w")
	}
	h.app.settings.Keymap = h.app.settings.Keymap.With(shortcuts.CloseTab, []keymap.Chord{ctrlW})
	h.open(root)
	p := h.app.project
	_ = openVimDoc(t, h, p, root, "one.txt")
	d2 := openVimDoc(t, h, p, root, "two.txt")

	for _, name := range []string{"r", "b", "f", "w", "t"} {
		if h.app.editorVimOwnsChord(gfx.ModifierControl, name) {
			t.Fatalf("editorVimOwnsChord(Ctrl+%s) = true with VimMode off", name)
		}
	}

	h.app.setVimMode(true)
	h.settle()
	h.frames()
	for _, name := range []string{"r", "b", "f", "w", "t"} {
		if !h.app.editorVimOwnsChord(gfx.ModifierControl, name) {
			t.Fatalf("editorVimOwnsChord(Ctrl+%s) = false with VimMode on", name)
		}
	}
	if h.app.editorVimOwnsChord(gfx.ModifierControl, "p") || h.app.editorVimOwnsChord(gfx.ModifierMeta, "r") {
		t.Fatal("editorVimOwnsChord claimed a non-Vim chord")
	}

	// Focus the editor and make an edit, undo with u, then Redo with Ctrl+R.
	h.click(center(h.hit(d2.hit)))
	h.settleChain()
	if err := h.driver.Type("ggi"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("a"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("u"); err != nil {
		t.Fatal(err)
	}
	h.frames()
	if got := d2.view.TextSnapshot().String(); got != "two.txt\n" {
		t.Fatalf("after u text = %q, want %q", got, "two.txt\n")
	}
	if handled, err := h.driver.ShortcutChord(gfx.ModifierControl, 'r'); err != nil || !handled {
		t.Fatalf("Ctrl+R handled=%v err=%v, want handled", handled, err)
	}
	h.frames()
	if got := d2.view.TextSnapshot().String(); got != "atwo.txt\n" {
		t.Fatalf("after Ctrl+R text = %q, want %q", got, "atwo.txt\n")
	}

	// Ctrl+W belongs to Vim while the editor is focused, so CloseTab must not close two.txt.
	if handled, err := h.driver.ShortcutChord(gfx.ModifierControl, 'w'); err != nil || !handled {
		t.Fatalf("Ctrl+W in Vim editor handled=%v err=%v", handled, err)
	}
	h.frames()
	if p.docs.find(d2.id) == nil {
		t.Fatal("Ctrl+W closed two.txt while Vim editor had focus")
	}

	// Move focus out of the editor into the project tree: Ctrl+W now triggers CloseTab.
	if len(p.tree.rows) == 0 {
		t.Fatal("project tree rows unavailable for unfocusing editor")
	}
	h.click(center(h.hit(p.tree.view.RowID(0))))
	h.settleChain()
	if got := h.driver.Snapshot().Focused; got == d2.hit {
		t.Fatal("focus remained on editor after clicking project tree")
	}
	if _, err := h.driver.ShortcutChord(gfx.ModifierControl, 'w'); err != nil {
		t.Fatal(err)
	}
	h.await("two.txt closed by Ctrl+W outside editor", func() bool { return p.docs.find(d2.id) == nil })
}

func TestVimExitCommandsSaveAndCloseDocuments(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"save.txt":    "orig-save",
		"close.txt":   "orig-close",
		"discard.txt": "orig-discard",
		"wq.txt":      "orig-wq",
		"x.txt":       "orig-x",
		"unknown.txt": "orig-unknown",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	h.open(root)
	p := h.app.project
	h.app.setVimMode(true)
	h.settle()
	h.frames()

	runEx := func(d *document, cmd string) {
		h.click(center(h.hit(d.hit)))
		h.settleChain()
		if err := h.driver.Type(":" + cmd); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		h.frames()
	}
	prependText := func(d *document, text string) {
		h.click(center(h.hit(d.hit)))
		h.settleChain()
		if err := h.driver.Type("0i" + text); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.frames()
	}

	// :w saves modified contents without closing the tab.
	docSave := openVimDoc(t, h, p, root, "save.txt")
	prependText(docSave, "NEW-")
	runEx(docSave, "w")
	h.await("save.txt saved by :w", func() bool { return !docSave.saving && !docSave.dirty() })
	if p.docs.find(docSave.id) == nil {
		t.Fatal(":w closed save.txt")
	}
	if data, err := os.ReadFile(docSave.path); err != nil || string(data) != "NEW-orig-save" {
		t.Fatalf("save.txt disk = %q err=%v, want NEW-orig-save", data, err)
	}

	// :q closes an unmodified tab.
	docClose := openVimDoc(t, h, p, root, "close.txt")
	runEx(docClose, "q")
	h.await("close.txt closed by :q", func() bool { return p.docs.find(docClose.id) == nil })

	// :q! closes a dirty tab immediately without writing edits to disk.
	docDiscard := openVimDoc(t, h, p, root, "discard.txt")
	prependText(docDiscard, "DROP-")
	runEx(docDiscard, "q!")
	h.await("discard.txt closed by :q!", func() bool { return p.docs.find(docDiscard.id) == nil })
	if data, err := os.ReadFile(docDiscard.path); err != nil || string(data) != "orig-discard" {
		t.Fatalf("discard.txt disk = %q err=%v, want orig-discard", data, err)
	}

	// :wq and :x save edited contents to disk and close their tabs.
	for _, tc := range []struct {
		name string
		cmd  string
		want string
	}{
		{name: "wq.txt", cmd: "wq", want: "WQ-orig-wq"},
		{name: "x.txt", cmd: "x", want: "X-orig-x"},
	} {
		doc := openVimDoc(t, h, p, root, tc.name)
		prefix := tc.want[:len(tc.want)-len(files[tc.name])]
		prependText(doc, prefix)
		runEx(doc, tc.cmd)
		h.await(tc.name+" closed by :"+tc.cmd, func() bool { return p.docs.find(doc.id) == nil })
		if data, err := os.ReadFile(filepath.Join(root, tc.name)); err != nil || string(data) != tc.want {
			t.Fatalf("%s disk = %q err=%v, want %q", tc.name, data, err, tc.want)
		}
	}

	// Unknown command leaves the tab open and surfaces the localized VimUnknown message.
	docUnknown := openVimDoc(t, h, p, root, "unknown.txt")
	runEx(docUnknown, "notacommand")
	if p.docs.find(docUnknown.id) == nil {
		t.Fatal("unknown command closed tab")
	}
	wantUnknown := h.app.editorMessages().VimUnknown("notacommand")
	if got := docUnknown.view.VimStatus(); got != wantUnknown {
		t.Fatalf("VimStatus after unknown command = %q, want %q", got, wantUnknown)
	}
}
