//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualLocalHistoryCreateEntry captures the Local History submenu in the editor context menu
// and the Create Local History Entry modal dialog across dark zh-Hans and light en looks.
func TestVisualLocalHistoryCreateEntry(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const sampleCode = "package demo\n\n// Compute calculates the checkpoint checksum.\nfunc Compute(value int) int {\n\treturn value*2 + 1\n}\n"

	for _, look := range []struct {
		theme, language, label string
	}{
		{"dark", "zh-Hans", "发布前检查点"},
		{"light", "en", "Before refactor"},
	} {
		t.Run("submenu-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "src/compute.go")
			path := filepath.Join(root, "src", "compute.go")
			if err := os.WriteFile(path, []byte(sampleCode), 0o600); err != nil {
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
			d.view.GoToLine(4)
			h.app.focusDocument(d.id)
			h.settleChain()
			h.rightClickAt(h.topHit(d.hit))
			h.popupClick(h.shared("native.localHistory"))
			if !h.hasPopupItem(h.shared("desktop.contextMenu.createLocalHistoryEntry")) {
				t.Fatalf("missing %q in Local History submenu", h.shared("desktop.contextMenu.createLocalHistoryEntry"))
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "editor-local-history-submenu-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("modal-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "src/compute.go")
			path := filepath.Join(root, "src", "compute.go")
			if err := os.WriteFile(path, []byte(sampleCode), 0o600); err != nil {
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
			h.rightClickAt(h.topHit(d.hit))
			h.popupClick(h.shared("native.localHistory"))
			h.popupClick(h.shared("desktop.contextMenu.createLocalHistoryEntry"))
			h.settleChain()
			h.typeInto(h.app.text.History.NamePrompt, func() { p.history.create.label.SetText("") }, look.label)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "create-local-history-modal-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
