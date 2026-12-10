//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualPluginCodeLenses captures the titles a synthetic code lens provider answers, shown after
// the lines they belong to. The provider answers LSP CodeLens[]; no installed plugin is required.
func TestVisualPluginCodeLenses(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const filename = "Main.java"
	const text = "class Main {\n    public static void main(String[] args) {\n        System.out.println(\"hi\");\n    }\n}\n"
	// The titles are the plugin's own text, so the host's language does not change them.
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			options, kernel := editorActionFixture(t, json.RawMessage(`{"actions":[]}`), nil)
			options.Store = themedTestStore(t, theme)
			kernel.codeLensFn = func(json.RawMessage) json.RawMessage {
				return json.RawMessage(`[` +
					`{"range":{"start":{"line":0,"character":6},"end":{"line":0,"character":10}},"command":{"title":"2 usages","command":"nav.invoke"}},` +
					`{"range":{"start":{"line":1,"character":23},"end":{"line":1,"character":27}},"command":{"title":"Run Main","command":"nav.invoke","arguments":[{"source":"lens"}]}}]`)
			}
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
			root := t.TempDir()
			writeFixture(t, root, map[string]string{filename: text})
			h.open(root)
			p := h.app.project
			h.app.openFile(p, filepath.Join(root, filename))
			h.settle()
			d := documentNamed(p, filename)
			if d == nil {
				t.Fatal("the test document was not opened")
			}
			t.Cleanup(func() {
				if d.actionTimer != nil {
					d.actionTimer.Stop()
				}
			})

			registerFixtureEditorActions(t, h, kernel, p)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			backend, err := h.app.plugins.Host.EnsureBackend(ctx, navFixturePluginID)
			if err != nil {
				t.Fatal(err)
			}
			caller := pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: navFixturePluginID, SessionID: backend.Session.ID})
			registration, err := json.Marshal(map[string]any{
				"context":   h.app.plugins.Contexts.Open(p.root).ContextRef,
				"id":        "nav-lenses",
				"selector":  map[string]any{"fileExtensions": []string{"java"}},
				"providers": map[string]any{"codeLens": map[string]any{"function": "nav.lens"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, failure := h.app.plugins.HostServices.Respond(caller, pluginhost.MethodPrefix+"editor/registerProviders", registration); failure != nil {
				t.Fatalf("registerProviders failed: %+v", failure)
			}

			h.app.collectEditorActions(p, d)
			h.await("the code lenses", func() bool { return len(d.actions) == 2 })
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "plugin-code-lenses-"+theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
