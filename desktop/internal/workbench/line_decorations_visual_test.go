//go:build vivahead && lithevisual

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// This captures the workbench editor with line backgrounds and gutter bars of a synthetic plugin,
// merged by Core as a provider's answer is.
func TestVisualLineDecorations(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
				t.Fatal(err)
			}
			kernel := &testKernel{Client: core.NewClient()}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{"zh-Hans"}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1000, 640
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			root := t.TempDir()
			text := "package sample\n\nfunc clamp(value, low, high int) int {\n\tif value < low {\n\t\treturn low\n\t}\n\tif value > high {\n\t\treturn high\n\t}\n\treturn value\n}\n"
			path := filepath.Join(root, "sample.go")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			h.open(root)
			p := h.app.project
			if p == nil {
				t.Fatal("project did not open")
			}
			h.app.openFile(p, path)
			h.await("source opened", func() bool { return p.docs.byPath(path) != nil })
			d := p.docs.byPath(path)
			// The selection lies on a colored line, so the picture shows which one is on top.
			selected := strings.Index(text, "low {")
			d.view.SetSelection(selected, selected+len("low"))
			h.settle()
			base := filepath.Join(out, "line-decorations-"+theme)
			if err := session.Screenshot(base + "-before.png"); err != nil {
				t.Fatal(err)
			}

			pair := func(light, dark string) map[string]string {
				return map[string]string{"light": light, "dark": dark}
			}
			styles := []map[string]any{
				{"id": "covered", "background": pair("#E3F5E3", "#22382A"), "gutter": pair("#2E9E44", "#4CC265")},
				{"id": "missed", "background": pair("#FBE4E4", "#452A2C"), "gutter": pair("#D23C3C", "#F06A6A")},
				{"id": "partial", "gutter": pair("#D99A00", "#F2C14E")},
			}
			lines := []map[string]any{
				{"startLine": 2, "endLine": 3, "styleId": "covered"},
				{"startLine": 4, "endLine": 4, "styleId": "missed"},
				{"startLine": 6, "endLine": 6, "styleId": "partial"},
				{"startLine": 7, "endLine": 9, "styleId": "covered"},
			}
			answer, err := kernel.DecodeEditorProviders(t.Context(), map[string]any{"kind": "mergeLineDecorations", "value": map[string]any{"sources": []any{map[string]any{"sourceId": "dev.lithe.test.lines/marks", "styleLegend": styles, "value": map[string]any{"decorations": lines}}}}})
			if err != nil {
				t.Fatal(err)
			}
			var merged core.PluginLineDecorations
			if err := json.Unmarshal(answer, &merged); err != nil {
				t.Fatal(err)
			}
			prepared := editorview.PrepareLineDecorations(d.view.TextSnapshot(), lineDecorations(merged.Backgrounds), lineDecorations(merged.Gutters))
			if !d.view.SetPreparedLineDecorations(prepared) {
				t.Fatal("the decorations were not applied")
			}
			h.settle()
			if err := session.Screenshot(base + "-after.png"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
