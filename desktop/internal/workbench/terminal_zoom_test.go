package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func openFocusedTerminalForZoom(t *testing.T, h *harness, root string) *terminal {
	t.Helper()
	h.open(root)
	if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		h.app.reduceChrome(core.SetChromeOpen(itemTerminal, true))
		h.settle()
	}
	p := h.app.project
	if len(p.terms.list) == 0 {
		t.Fatal("Terminal tool window opened no terminal")
	}
	term := p.terms.list[0]
	h.app.focusTerminal(term.id)
	h.settle()
	awaitDocumentState(t, h, func() bool { return term.view.Owns(h.driver.Snapshot().Focused) })
	return term
}

func waitSettingsFlush(t *testing.T, a *App) {
	t.Helper()
	idle := a.settingsPublication.settingsSaveIdle()
	if idle == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	select {
	case <-idle:
	case <-ctx.Done():
		t.Fatal("settings save did not finish within deadline")
	}
}

func TestTerminalZoomShortcutsStepClampResetAndPersist(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	prefs := h.store
	openFocusedTerminalForZoom(t, h, t.TempDir())

	primary := primaryModifier()
	for _, tc := range []struct {
		name string
		mods gfx.Modifiers
		key  rune
		want float32
	}{
		{"primary+=", primary, '=', 14},
		{"primary+shift++", primary | gfx.ModifierShift, '+', 15},
		{"primary+shift+=", primary | gfx.ModifierShift, '=', 16},
		{"primary++", primary, '+', 17},
		{"primary+-", primary, '-', 16},
		{"primary+0", primary, '0', fontprefs.DefaultSize},
	} {
		handled, err := h.driver.ShortcutChord(tc.mods, tc.key)
		if err != nil || !handled {
			t.Fatalf("%s: handled=%v err=%v", tc.name, handled, err)
		}
		h.settle()
		if got := h.app.terminalFont().Size; got != tc.want {
			t.Fatalf("%s: terminal font size = %v, want %v", tc.name, got, tc.want)
		}
		if got := h.app.editorFont().Size; got != fontprefs.DefaultSize {
			t.Fatalf("%s: editor font size changed to %v, want %v", tc.name, got, fontprefs.DefaultSize)
		}
		if got := h.app.outputFont().Size; got != fontprefs.DefaultSize {
			t.Fatalf("%s: output font size changed to %v, want %v", tc.name, got, fontprefs.DefaultSize)
		}
	}

	// Resetting a default terminal font collapses settings.Fonts back to nil.
	if h.app.settings.Fonts != nil {
		t.Fatalf("after reset, settings.Fonts = %+v, want nil", h.app.settings.Fonts)
	}

	// Zooming persists to settings.json and survives reload.
	if handled, err := h.driver.ShortcutChord(primary, '='); err != nil || !handled {
		t.Fatalf("zoom in for persistence: handled=%v err=%v", handled, err)
	}
	h.settle()
	waitSettingsFlush(t, h.app)

	var saved settings
	found, err := prefs.Load(settingsFile, &saved)
	if err != nil || !found {
		t.Fatalf("reload settings: found=%v err=%v", found, err)
	}
	if got := fontprefs.For(saved.Fonts, fontprefs.Terminal).Size; got != 14 {
		t.Fatalf("persisted terminal font size = %v, want 14", got)
	}
	if got := fontprefs.For(saved.Fonts, fontprefs.Editor).Size; got != fontprefs.DefaultSize {
		t.Fatalf("persisted editor font size = %v, want %v", got, fontprefs.DefaultSize)
	}

	// Clamping holds at both ends, including large negative deltas (never jumping to DefaultSize).
	h.app.zoomTerminal(100, false)
	if got := h.app.terminalFontSize(); got != fontprefs.MaxSize {
		t.Fatalf("zoom in past max = %v, want %v", got, fontprefs.MaxSize)
	}
	h.app.zoomTerminal(-200, false)
	if got := h.app.terminalFontSize(); got != fontprefs.MinSize {
		t.Fatalf("zoom out past min = %v, want %v", got, fontprefs.MinSize)
	}

	// Custom terminal family, line spacing and ligatures are preserved across zoom and reset.
	custom := fontprefs.Font{
		Family:      "JetBrains Mono",
		Size:        15,
		LineSpacing: 1.2,
		Ligatures:   true,
		Scopes:      []fontprefs.Scope{fontprefs.Terminal},
	}
	h.app.setFonts([]fontprefs.Font{custom})
	h.app.zoomTerminal(2, false)
	got := terminalStoredFont(h.app.settings.Fonts)
	if got.Family != "JetBrains Mono" || got.Size != 17 || got.LineSpacing != 1.2 || !got.Ligatures {
		t.Fatalf("zoomed custom terminal font = %+v", got)
	}
	h.app.zoomTerminal(0, true)
	got = terminalStoredFont(h.app.settings.Fonts)
	if got.Family != "JetBrains Mono" || got.Size != fontprefs.DefaultSize || got.LineSpacing != 1.2 || !got.Ligatures {
		t.Fatalf("reset custom terminal font = %+v", got)
	}
	waitSettingsFlush(t, h.app)
}

func TestTerminalZoomDoesNotStealEditorFoldingShortcuts(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.go")
	source := "package main\n\nfunc demo() {\n\ta := 1\n\tb := 2\n\t_ = a + b\n}\n"
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	term := openFocusedTerminalForZoom(t, h, root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	d := p.selectedDocument(p.docs.group)
	if d == nil {
		t.Fatal("document did not open")
	}
	d.view.SetFoldRanges([]editorview.FoldRange{{StartLine: 2, EndLine: 6}})
	d.view.GoToNavigation(3, 1, false)
	h.settle()

	primary := primaryModifier()

	// With the editor focused, Primary+- folds and Primary+= unfolds without changing terminal size.
	h.app.focusDocument(d.id)
	h.settle()
	awaitDocumentState(t, h, func() bool { return d.hit == h.driver.Snapshot().Focused })
	if handled, err := h.driver.ShortcutChord(primary, '-'); err != nil || !handled {
		t.Fatalf("editor fold: handled=%v err=%v", handled, err)
	}
	h.settle()
	if !d.view.Folded(2) {
		t.Fatal("Primary+- in editor did not fold")
	}
	if got := h.app.terminalFontSize(); got != fontprefs.DefaultSize {
		t.Fatalf("editor fold changed terminal font size to %v", got)
	}
	if handled, err := h.driver.ShortcutChord(primary, '='); err != nil || !handled {
		t.Fatalf("editor unfold: handled=%v err=%v", handled, err)
	}
	h.settle()
	if d.view.Folded(2) {
		t.Fatal("Primary+= in editor did not unfold")
	}
	if got := h.app.terminalFontSize(); got != fontprefs.DefaultSize {
		t.Fatalf("editor unfold changed terminal font size to %v", got)
	}

	// With the terminal focused, Primary+- and Primary+= zoom the terminal and leave editor folding alone.
	h.app.focusTerminal(term.id)
	h.settle()
	awaitDocumentState(t, h, func() bool { return term.view.Owns(h.driver.Snapshot().Focused) })
	if handled, err := h.driver.ShortcutChord(primary, '-'); err != nil || !handled {
		t.Fatalf("terminal zoom out: handled=%v err=%v", handled, err)
	}
	h.settle()
	if d.view.Folded(2) {
		t.Fatal("Primary+- in terminal folded the editor")
	}
	if got := h.app.terminalFontSize(); got != fontprefs.DefaultSize-1 {
		t.Fatalf("terminal font size = %v, want %v", got, fontprefs.DefaultSize-1)
	}
	if handled, err := h.driver.ShortcutChord(primary, '='); err != nil || !handled {
		t.Fatalf("terminal zoom in: handled=%v err=%v", handled, err)
	}
	h.settle()
	if got := h.app.terminalFontSize(); got != fontprefs.DefaultSize {
		t.Fatalf("terminal font size = %v, want %v", got, fontprefs.DefaultSize)
	}
}

func TestTerminalZoomWheelDebouncesSaveAndFlushesOnClose(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	prefs := h.store
	openFocusedTerminalForZoom(t, h, t.TempDir())

	var scheduled []func()
	h.app.termZoom.after = func(d time.Duration, fn func()) *time.Timer {
		if d != terminalZoomSaveDelay {
			t.Errorf("debounce delay = %v, want %v", d, terminalZoomSaveDelay)
		}
		scheduled = append(scheduled, fn)
		// Return a stopped timer so Stop() is safe and nothing fires asynchronously.
		timer := time.NewTimer(time.Hour)
		timer.Stop()
		return timer
	}

	// Several wheel steps update memory immediately without writing to disk yet.
	h.app.zoomTerminalWheel(1)
	h.app.zoomTerminalWheel(1)
	h.app.zoomTerminalWheel(1)
	if got := h.app.terminalFontSize(); got != 16 {
		t.Fatalf("in-memory size after 3 wheel steps = %v, want 16", got)
	}
	if len(scheduled) != 3 {
		t.Fatalf("scheduled %d timers, want 3", len(scheduled))
	}
	var disk settings
	if found, err := prefs.Load(settingsFile, &disk); err != nil {
		t.Fatal(err)
	} else if found && fontprefs.For(disk.Fonts, fontprefs.Terminal).Size == 16 {
		t.Fatal("wheel zoom wrote to disk before debounce settled")
	}

	// Firing an older superseded callback must not save.
	scheduled[0]()
	h.settle()
	if !h.app.termZoom.pending {
		t.Fatal("stale timer cleared pending flag")
	}

	// Firing the latest callback persists once.
	scheduled[2]()
	h.settle()
	waitSettingsFlush(t, h.app)
	if h.app.termZoom.pending {
		t.Fatal("latest timer left pending flag set")
	}
	if found, err := prefs.Load(settingsFile, &disk); err != nil || !found || fontprefs.For(disk.Fonts, fontprefs.Terminal).Size != 16 {
		t.Fatalf("after debounce fire: found=%v err=%v size=%v", found, err, fontprefs.For(disk.Fonts, fontprefs.Terminal).Size)
	}

	// Closing terminals while a wheel save is pending flushes it immediately.
	h.app.zoomTerminalWheel(2)
	if !h.app.termZoom.pending || h.app.terminalFontSize() != 18 {
		t.Fatalf("pending=%v size=%v", h.app.termZoom.pending, h.app.terminalFontSize())
	}
	h.app.closeTerminals(h.app.project)
	waitSettingsFlush(t, h.app)
	if h.app.termZoom.pending {
		t.Fatal("closeTerminals left wheel save pending")
	}
	if found, err := prefs.Load(settingsFile, &disk); err != nil || !found || fontprefs.For(disk.Fonts, fontprefs.Terminal).Size != 18 {
		t.Fatalf("after close flush: found=%v err=%v size=%v", found, err, fontprefs.For(disk.Fonts, fontprefs.Terminal).Size)
	}
}

func TestTerminalZoomContextMenuAndCommands(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	term := openFocusedTerminalForZoom(t, h, t.TempDir())

	// Context menu zooms in and resets.
	h.rightClickAt(h.topHit(term.hit))
	h.click(center(h.popupHit(h.shared("desktop.terminal.zoomIn"))))
	if got := h.app.terminalFontSize(); got != 14 {
		t.Fatalf("after context menu Zoom In, size = %v, want 14", got)
	}
	h.rightClickAt(h.topHit(term.hit))
	h.click(center(h.popupHit(h.shared("desktop.terminal.zoomReset"))))
	if got := h.app.terminalFontSize(); got != fontprefs.DefaultSize {
		t.Fatalf("after context menu Reset, size = %v, want %v", got, fontprefs.DefaultSize)
	}

	// Command palette exposes all three actions under GroupTerminal with accurate enabled states.
	findCmd := func(id string) command {
		t.Helper()
		list := h.app.commands()
		i := slices.IndexFunc(list, func(c command) bool { return c.id == id })
		if i < 0 {
			t.Fatalf("command %q not found", id)
		}
		return list[i]
	}
	wantGroup := i18n.For(i18n.English).Commands.GroupTerminal
	zoomIn := findCmd("terminal.zoomIn")
	zoomOut := findCmd("terminal.zoomOut")
	zoomReset := findCmd("terminal.zoomReset")
	if zoomIn.group != wantGroup || zoomOut.group != wantGroup || zoomReset.group != wantGroup {
		t.Fatalf("groups = %q, %q, %q; want %q", zoomIn.group, zoomOut.group, zoomReset.group, wantGroup)
	}
	if !zoomIn.enabled || !zoomOut.enabled || zoomReset.enabled {
		t.Fatalf("at default size: enabled in=%v out=%v reset=%v, want true/true/false", zoomIn.enabled, zoomOut.enabled, zoomReset.enabled)
	}
	h.app.startCommand(zoomIn, surfacePalette)
	if got := h.app.terminalFontSize(); got != 14 {
		t.Fatalf("after command terminal.zoomIn, size = %v, want 14", got)
	}
	if !findCmd("terminal.zoomReset").enabled {
		t.Fatal("terminal.zoomReset should be enabled when size != DefaultSize")
	}
}
