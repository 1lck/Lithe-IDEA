//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualLocalHistorySelection captures the editor Local History submenu (with Show History
// for Selection enabled) and the selection-scoped Local History modal across dark zh-Hans and
// light en looks.
func TestVisualLocalHistorySelection(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	const oldCode = "package demo\n\n// Compute returns the baseline score.\nfunc Compute(value int) int {\n\treturn value*2 + 1\n}\n\nfunc Helper() int { return 7 }\n"
	const newCode = "package demo // updated header\n\n// Compute returns the weighted score.\nfunc Compute(value int) int {\n\treturn value*3 + 5\n}\n\nfunc Helper() int { return 9 }\n"

	for _, look := range []struct {
		theme, language string
	}{
		{"dark", "zh-Hans"},
		{"light", "en"},
	} {
		t.Run("submenu-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "src/compute.go")
			path := filepath.Join(root, "src", "compute.go")
			if err := os.WriteFile(path, []byte(newCode), 0o600); err != nil {
				t.Fatal(err)
			}

			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 800
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			p := h.openTree(t, root)
			d := openVisualDocument(t, h, p, path)
			h.app.focusDocument(d.id)
			h.settleChain()
			selectEditorLines(t, h, d, 2, 4, 8)
			rightClickInsideEditorSelection(t, h, d)
			h.popupClick(h.shared("native.localHistory"))
			item, found := h.popupHitEntry(h.shared("desktop.contextMenu.showSelectionHistory"))
			if !found || item.Disabled {
				t.Fatalf("missing enabled %q item (found=%v disabled=%v)", h.shared("desktop.contextMenu.showSelectionHistory"), found, item.Disabled)
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "editor-local-history-selection-submenu-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("modal-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "src/compute.go")
			path := filepath.Join(root, "src", "compute.go")
			if err := os.WriteFile(path, []byte(oldCode), 0o600); err != nil {
				t.Fatal(err)
			}

			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 800
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			p := h.openTree(t, root)
			h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(oldCode), after: []byte(newCode)}, historyByUser)
			h.settleChain()
			d := openVisualDocument(t, h, p, path)
			cur, _ := d.view.Text()
			if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(cur)}, Text: newCode}}); err != nil {
				t.Fatal(err)
			}
			h.app.focusDocument(d.id)
			h.settleChain()
			selectEditorLines(t, h, d, 2, 4, 8)
			rightClickInsideEditorSelection(t, h, d)
			h.popupClick(h.shared("native.localHistory"))
			h.popupClick(h.shared("desktop.contextMenu.showSelectionHistory"))
			h.await("selection local history modal ready", func() bool {
				return p.history.open && !p.history.loading && len(p.history.entries) >= 2 &&
					p.history.ready && p.history.diff != nil && p.history.diff.file != nil && !p.history.diff.loading
			})
			h.app.selectLocalHistory(p, len(p.history.entries)-1)
			h.await("older snapshot diff ready", func() bool {
				return p.history.ready && p.history.diff != nil && p.history.diff.file != nil && !p.history.diff.loading && p.history.diff.differences() > 0
			})
			// Dismiss focus from rename button if any and settle UI.
			if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "local-history-selection-modal-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
