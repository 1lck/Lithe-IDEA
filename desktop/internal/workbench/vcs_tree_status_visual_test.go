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

func TestVisualVcsTreeStatus(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			visualVcsTreeStatus(t, out, look.theme, look.language)
		})
	}
}

func visualVcsTreeStatus(t *testing.T, out, theme, language string) {
	t.Helper()
	dir := t.TempDir()
	preferences := store.At(dir)
	if err := preferences.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	pluginRoot := installVisualFakeVcsPlugin(t, preferences, vcsFixtureManifest)

	root := t.TempDir()
	for _, sub := range []string{
		filepath.Join(root, ".fakevcs"),
		filepath.Join(root, "src"),
		filepath.Join(root, "docs"),
		filepath.Join(root, "logs"),
	} {
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []struct {
		rel  string
		body string
	}{
		{"conflict.txt", "<<<<<<< .mine\nlocal\n=======\nremote\n>>>>>>> .r12\n"},
		{"notes.txt", "unversioned note\n"},
		{"src/main.txt", "modified file\n"},
		{"src/clean.txt", "clean file\n"},
		{"docs/added.md", "added doc\n"},
		{"logs/ignored.log", "ignored output\n"},
	} {
		if err := os.WriteFile(filepath.Join(root, f.rel), []byte(f.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "conflict.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "docs/added.md", "oldPath": nil, "status": "added", "flags": []string{}},
		{"path": "notes.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
		{"path": "logs/ignored.log", "oldPath": nil, "status": "ignored", "flags": []string{}},
	})

	var session *headless.Session
	h := newHarnessWithDriver(t, Options{
		Kernel:                  &testKernel{Client: core.NewClient()},
		PluginKernel:            &testKernel{Client: core.NewClient()},
		PluginRoot:              pluginRoot,
		Store:                   preferences,
		Languages:               []string{language},
		PluginInitializeTimeout: 60 * time.Second,
	}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1320, 760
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

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "src", "docs", "logs")

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	var view *vcsView
	var state *vcsRootView
	awaitStateWithin(t, h, 60*time.Second, "provider status", func() bool {
		view = p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		state = view.roots[view.root]
		return state != nil && !state.loading && (state.status != nil || state.failure != "")
	})
	if state.failure != "" || view.failure != "" {
		t.Fatalf("provider status failed: %q %q", state.failure, view.failure)
	}
	h.settleChain()

	if err := session.Screenshot(filepath.Join(out, "vcs-tree-status-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
}
