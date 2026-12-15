//go:build vivahead && lithevisual

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualEditorRefactorMenu captures the editor context menu's Refactor submenu while
// prefetching ("Fetching…" / "正在获取…") and after Core-normalized refactor actions arrive
// across dark zh-Hans and light en looks.
func TestVisualEditorRefactorMenu(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const sampleCode = "package demo\n\n// Compute calculates the checkpoint checksum.\nfunc Compute(value int) int {\n\treturn value*2 + 1\n}\n"

	for _, look := range []struct {
		theme, language string
		actions         []core.PluginSemanticCodeAction
	}{
		{
			theme:    "dark",
			language: "zh-Hans",
			actions: []core.PluginSemanticCodeAction{
				{Title: "提取局部变量…", Group: "refactor"},
				{Title: "提取方法…", Group: "refactor"},
				{Title: "内联常量", Group: "refactor"},
			},
		},
		{
			theme:    "light",
			language: "en",
			actions: []core.PluginSemanticCodeAction{
				{Title: "Extract local variable…", Group: "refactor"},
				{Title: "Extract method…", Group: "refactor"},
				{Title: "Inline constant", Group: "refactor"},
			},
		},
	} {
		t.Run(look.theme, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "compute.go")
			if err := os.WriteFile(path, []byte(sampleCode), 0o600); err != nil {
				t.Fatal(err)
			}
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			p := h.openTree(t, root)
			d := openVisualDocument(t, h, p, path)

			service, err := pluginservice.Open(kernel, prefs, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			h.app.plugins = service
			const pluginID = "dev.lithe.test.refactor-visual"
			tracker := pluginlsp.New(&closeRecordKernel{}, "refactor-visual")
			uri := "file://" + filepath.ToSlash(path)
			if _, err := tracker.Open(t.Context(), pluginlsp.Document{URI: uri, LanguageID: "visual-go", Text: sampleCode}); err != nil {
				t.Fatal(err)
			}
			server := &pluginServer{
				session: &pluginservice.LanguageSession{
					PluginID:  pluginID,
					Session:   pluginbackend.Session{ID: "refactor-visual"},
					Documents: tracker,
				},
				project:    p,
				buildReady: true,
				cancel:     func() {},
				features:   map[string]bool{featureCodeActions: true, "codeAction.refactor": true},
			}
			h.app.pluginServerMu.Lock()
			h.app.pluginServers = map[string]*pluginServer{pluginID: server}
			h.app.pluginServerLanguages = map[string]string{"visual-go": pluginID}
			h.app.pluginServerMu.Unlock()
			d.languageID = "visual-go"
			d.sync.opened, d.sync.pluginID, d.sync.uri = true, pluginID, uri

			h.app.focusDocument(d.id)
			start := strings.Index(sampleCode, "value*2")
			d.view.SetSelection(start, start+len("value*2"))
			h.settleChain()
			cell, ok := d.view.CaretRect()
			if !ok {
				t.Fatal("missing editor caret geometry")
			}

			h.rightClickAt(cell)
			awaitDocumentState(t, h, func() bool { return kernel.requestCount() >= 1 })
			refactorHit := popupMenuItemHit(t, h, h.shared("desktop.contextMenu.refactor"))
			if refactorHit.Disabled {
				t.Fatal("Refactor submenu should be enabled")
			}
			h.sendClick(center(refactorHit.Bounds))
			fetchingLabel := h.shared("desktop.contextMenu.refactorFetching")
			if !h.hasPopupMenuItem(fetchingLabel) {
				t.Fatalf("missing fetching placeholder %q", fetchingLabel)
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "refactor-fetching-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			payload, err := json.Marshal(map[string]any{"actions": look.actions})
			if err != nil {
				t.Fatal(err)
			}
			h.app.applyPluginSemanticEvent(server, core.BackendEvent{
				Type:        pluginSemanticCompleted,
				OperationID: "op-1",
				Method:      pluginMethodCodeActions,
				Result:      payload,
			})
			h.app.invalidator.Invalidate()
			h.await("refactor actions painted", func() bool {
				return h.hasPopupMenuItem(look.actions[0].Title) && !h.hasPopupMenuItem(fetchingLabel)
			})
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "refactor-ready-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
