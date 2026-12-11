//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualTerminalZoom captures the integrated terminal before and after zooming in
// via Primary+=, plus its context menu showing the zoom entries and keycaps, across
// dark/light themes and zh-Hans/en-US languages. Set LITHE_VISUAL_OUTPUT_DIR to run.
func TestVisualTerminalZoom(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"dark", "light"} {
		for _, language := range []string{"zh-Hans", "en-US"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1000, 640
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(t.TempDir())
				term := busyTerminal(t, h, "printf 'Lithe Terminal Font Zoom (13pt -> 17pt)\\n$ echo hello world\\nhello world\\n'; read line")
				h.await("terminal output", func() bool {
					return strings.Contains(term.view.RetainedText(4096), "hello world")
				})
				if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
					h.app.reduceChrome(core.SetChromeOpen(itemTerminal, true))
				}
				h.app.focusTerminal(term.id)
				h.settleChain()
				awaitDocumentState(t, h, func() bool { return term.view.Owns(h.driver.Snapshot().Focused) })

				suffix := theme + "-" + language + ".png"
				if err := session.Screenshot(filepath.Join(out, "terminal-zoom-before-"+suffix)); err != nil {
					t.Fatal(err)
				}

				// Press Primary+= four times (13pt -> 17pt).
				primary := primaryModifier()
				for range 4 {
					handled, err := h.driver.ShortcutChord(primary, '=')
					if err != nil || !handled {
						t.Fatalf("Primary+= failed: handled=%v err=%v", handled, err)
					}
					h.settle()
				}
				if got := h.app.terminalFont().Size; got != fontprefs.DefaultSize+4 {
					t.Fatalf("zoomed terminal size = %v, want %v", got, fontprefs.DefaultSize+4)
				}
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "terminal-zoom-after-"+suffix)); err != nil {
					t.Fatal(err)
				}

				// Open the terminal context menu showing the zoom entries and keycaps.
				h.rightClickAt(h.topHit(term.hit))
				if !h.hasPopupItem(h.shared("desktop.terminal.zoomIn")) {
					t.Fatal("terminal context menu did not show Zoom In")
				}
				if err := session.Screenshot(filepath.Join(out, "terminal-zoom-menu-"+suffix)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
