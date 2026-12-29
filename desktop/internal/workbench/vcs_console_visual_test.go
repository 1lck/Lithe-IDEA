//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualVcsConsole(t *testing.T) {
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
			visualVcsConsole(t, out, look.theme, look.language)
		})
	}
}

func visualVcsConsole(t *testing.T, out, theme, language string) {
	t.Helper()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	pluginRoot := installVisualFakeVcsPlugin(t, prefs, vcsFixtureManifest)

	root := filepath.Join(t.TempDir(), "VcsConsoleSample")
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "capabilities.json", map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "history": 0,
	})
	writeFakeVcsJSON(t, root, "executions.json", map[string]any{
		"lithe/vcs/status": []map[string]any{
			{
				"command":              []string{"svn", "status", "--xml", "--show-updates"},
				"exitCode":             0,
				"durationMilliseconds": 48,
				"stderr":               "",
			},
			{
				"command":              []string{"svn", "update", "--accept", "postpone"},
				"exitCode":             1,
				"durationMilliseconds": 1340,
				"stderr":               "svn: E155037: Previous operation has not finished; run 'cleanup' if it was interrupted\nsvn: E200030: sqlite[S19]: checksum mismatch in wc.db\n",
			},
		},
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

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.awaitWithin(60*time.Second, "provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[view.root]
		return st != nil && !st.loading && st.status != nil
	})
	view := p.vcs.views[vcsFixtureID]
	view.console.find.debounce = -1
	h.settle()

	h.clickNamed(h.shared("git.console.title"))
	h.settleChain()
	if err := session.Screenshot(filepath.Join(out, "vcs-console-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}

	h.clickNamed(h.shared("desktop.editorFind.find"))
	h.settle()
	if err := h.driver.Type("checksum"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("visual console find matches", func() bool {
		return !view.console.find.pending && len(view.console.find.matches) == 1
	})
	h.settleChain()
	if err := session.Screenshot(filepath.Join(out, "vcs-console-find-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
}
