//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualSplitterKeyboardResize captures before/after screenshots of workbench tool window
// splitters resized via Viva Page-routed keyboard arrows in both dark (zh-Hans) and light (en).
func TestVisualSplitterKeyboardResize(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: gitKernel{core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			dir := newTestRepository(t)
			h.openLog(t, dir)
			if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
				h.click(center(h.button(itemProject)))
				h.settle()
			}
			if err := session.Screenshot(filepath.Join(out, "splitter-kb-before-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}

			leftBefore := h.app.layout.frame.leftW
			focusSplitter(t, h, h.app.layout.split[shellSplitLeft].ID)
			for range 4 {
				h.key(gfx.KeyRight)
			}
			if h.app.layout.frame.leftW != leftBefore+64 {
				t.Fatalf("leftW = %v, want %v", h.app.layout.frame.leftW, leftBefore+64)
			}

			bottomBefore := h.app.layout.frame.bottomH
			focusSplitter(t, h, h.app.layout.split[shellSplitBottom].ID)
			for range 3 {
				h.key(gfx.KeyUp)
			}
			if h.app.layout.frame.bottomH != bottomBefore+48 {
				t.Fatalf("bottomH = %v, want %v", h.app.layout.frame.bottomH, bottomBefore+48)
			}

			if err := session.Screenshot(filepath.Join(out, "splitter-kb-after-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
