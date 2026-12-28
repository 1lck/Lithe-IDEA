//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualPluginFileEditors captures a Markdown file whose plugin offers two editors, the one it
// draws in place of the text, and the context menus of files it adds entries to or has its own for.
func TestVisualPluginFileEditors(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, variant := range []struct {
		theme, language, page, outline string
		menu                           [4]string
	}{
		{"light", "zh-Hans", "墨页", "大纲", [4]string{"导出", "导出为 HTML", "导出为 PDF", "编辑泳道"}},
		{"dark", "zh-Hans", "墨页", "大纲", [4]string{"导出", "导出为 HTML", "导出为 PDF", "编辑泳道"}},
		{"light", "en-US", "Page", "Outline", [4]string{"Export", "As HTML", "As PDF", "Edit Lanes"}},
		{"dark", "en-US", "Page", "Outline", [4]string{"Export", "As HTML", "As PDF", "Edit Lanes"}},
	} {
		name := variant.theme + "-" + variant.language
		open := func(t *testing.T, options Options) (*harness, func(string)) {
			var session *headless.Session
			h := newHarnessWithDriver(t, options, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1100, 720
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			openUIPlugin(h)
			return h, func(scene string) {
				t.Helper()
				if err := session.Screenshot(filepath.Join(out, "file-editors-"+scene+"-"+name+".png")); err != nil {
					t.Fatal(err)
				}
			}
		}
		t.Run("editor-"+name, func(t *testing.T) {
			kernel := newWorkbenchPluginViewKernel()
			drawnByAProcess(t, kernel, 200)
			h, screenshot := open(t, customEditorOptions(t, kernel, variant.theme, variant.language, variant.page, variant.outline))
			button := func(editor string) string {
				return i18n.SharedFormat(h.app.language(), "desktop.customEditor.openWith", map[string]string{"editor": editor})
			}
			h.openMarkdown("docs/notes.md")
			text := h.shared("desktop.customEditor.text")
			h.clickNamed(button(text))
			screenshot("choose")
			h.popupClick(variant.page)
			h.awaitWithin(20*time.Second, "the plugin's picture", func() bool { return h.shows("Amber 100") })
			screenshot("open")
			h.clickNamed(button(variant.page))
			screenshot("default")
		})
		t.Run("menu-"+name, func(t *testing.T) {
			kernel := newWorkbenchPluginViewKernel()
			kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
				kernel.complete(events, call.operation, nil)
			}
			h, screenshot := open(t, fileMenuOptions(t, kernel, variant.theme, variant.language, variant.menu))
			p := h.app.project
			writeTreeFiles(t, p.root, "notes.md", "plan.board")
			for _, file := range []struct{ name, scene, entry string }{
				{"notes.md", "menu-added", variant.menu[0]}, {"plan.board", "menu-replaced", h.shared("desktop.fileMenu.host")},
			} {
				h.openTreeFileTab(p, filepath.Join(p.root, file.name))
				h.rightClickAt(h.hit(p.selectedDocument(p.docs.group).hit))
				h.popupClick(file.entry)
				screenshot(file.scene)
				for range 2 {
					h.key(gfx.KeyEscape)
				}
			}
		})
	}
}
