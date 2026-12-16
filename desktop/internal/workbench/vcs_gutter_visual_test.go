//go:build vivahead && lithevisual

package workbench

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestVisualVcsGutterPeek(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"dark", "zh-Hans"},
		{"light", "en-US"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			visualVcsGutterPeek(t, out, look.theme, look.language)
		})
	}
}

func visualVcsGutterPeek(t *testing.T, out, theme, language string) {
	t.Helper()
	const baseSource = `package server

import (
	"context"
	"net/http"
)

// Serve handles one workspace request.
func Serve(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(ctx, 5)
	defer cancel()
	http.NotFound(w, r.WithContext(ctx))
}
`
	const workingSource = `package server

import (
	"context"
	"net/http"
	"time"
)

// Serve handles one workspace request.
func Serve(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	http.NotFound(w, r.WithContext(ctx))
	_ = time.Second
}
`
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	pluginRoot := installVisualFakeVcsPlugin(t, prefs, vcsFixtureManifest)

	root := filepath.Join(t.TempDir(), "VcsGutterPeekSample")
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "src", "main.go")
	if err := os.WriteFile(filePath, []byte(workingSource), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "capabilities.json", map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0,
	})
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/main.go", "oldPath": nil, "status": "modified", "flags": []string{}},
	})
	writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
		"src/main.go": map[string]any{"content": baseSource, "binary": false},
	})

	var session *headless.Session
	h := newHarnessWithDriver(t, Options{
		Kernel:                  &testKernel{Client: core.NewClient()},
		PluginKernel:            &testKernel{Client: core.NewClient()},
		PluginRoot:              pluginRoot,
		Store:                   prefs,
		Languages:               []string{language},
		PluginInitializeTimeout: 60 * time.Second,
	}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1000, 640
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project
	h.awaitWithin(20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok && p.vcs.detected && !p.vcs.detecting
	})

	h.app.openFile(p, filePath)
	h.settleChain()
	d := p.docs.byPath(filePath)
	if d == nil {
		t.Fatal("expected src/main.go to open")
	}
	h.app.focusDocument(d.id)

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider gutter markers loaded for visual peek", func() bool {
		return d.gutter.provider != nil && len(d.gutter.hunks) >= 2
	})
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, false))
	h.settle()
	h.redraw()

	// Click the modified hunk at line 11 (zero-based 10) to open the provider gutter peek.
	lineTop := d.view.LineTop(10)
	h.click(gfx.Point{X: d.lastArea.X + 3, Y: lineTop + d.view.LineHeight()/2})
	h.settle()
	if !d.gutter.peekOpen || d.gutter.provider == nil {
		t.Fatalf("expected provider gutter peek open, got peekOpen=%v provider=%+v", d.gutter.peekOpen, d.gutter.provider)
	}

	if err := session.Screenshot(filepath.Join(out, "vcs-gutter-peek-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
}

func installVisualFakeVcsPlugin(t *testing.T, preferences *store.Store, manifest string) string {
	t.Helper()
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.provider-tests", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(filepath.Join(installed, "provider"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		source.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(target, source)
	closeTargetErr := target.Close()
	closeSourceErr := source.Close()
	if copyErr != nil || closeTargetErr != nil || closeSourceErr != nil {
		t.Fatalf("copy provider: %v, close: %v, %v", copyErr, closeTargetErr, closeSourceErr)
	}
	if err := pluginstate.New(preferences).SetEnabled("dev.lithe.test.provider-tests", true); err != nil {
		t.Fatal(err)
	}
	return pluginRoot
}
