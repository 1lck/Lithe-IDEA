//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualLSPLog captures the LSP Logs tab across light/dark themes and en/zh-Hans locales,
// showing the server selector, minimum level selector, Core filter field, and v2 colored records.
func TestVisualLSPLog(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en", "zh-Hans"} {
			t.Run(theme+"/"+language, func(t *testing.T) {
				visualLSPLogTab(t, out, theme, language)
			})
		}
	}
}

func visualLSPLogTab(t *testing.T, out, theme, language string) {
	t.Helper()
	client := core.NewClient()
	logs, err := logstore.Open(logstore.Options{
		Kernel:  client,
		Dir:     t.TempDir(),
		Version: "0.1.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logs.Close)
	logs.ConfigureDiagnostics(false)

	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: client}}
	var session *headless.Session
	h := newHarnessWithDriver(t, Options{
		Kernel:    kernel,
		Logs:      logs,
		Store:     prefs,
		Languages: []string{language},
	}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1200, 760
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.app.editor.lsp.debounce = 0
	h.app.editor.lsp.debounceSet = true
	f := openSemanticFixture(t, h, kernel)
	subject := resolveServerSegment(t, client, f.server.session.PluginID)

	h.app.recordEngineFact(core.LevelDebug, "lsp.stderr.received", map[string]any{
		"server":     subject.Segment,
		"diagnostic": "indexing workspace symbols",
	})
	emitLSPLogMessage(h.app, subject.Segment, "info", "server initialized cleanly")
	emitLSPLogMessage(h.app, subject.Segment, "warn", "slow dependency resolution")
	emitLSPLogMessage(h.app, subject.Segment, "error", "failed to load project model")
	if err := logs.Flush(); err != nil {
		t.Fatal(err)
	}

	h.app.openLSPLog(f.p)
	h.await("lsp log visual lines", func() bool {
		return h.shows("indexing workspace symbols") && h.shows("server initialized cleanly") && h.shows("failed to load project model")
	})
	h.settleChain()
	if err := session.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if err := session.Screenshot(filepath.Join(out, "lsp-log-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
}
