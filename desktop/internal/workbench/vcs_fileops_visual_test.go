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
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestVisualVcsFileOps(t *testing.T) {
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
			visualVcsFileOps(t, out, look.theme, look.language)
		})
	}
}

func visualVcsFileOps(t *testing.T, out, theme, language string) {
	t.Helper()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	pluginRoot := installVisualFakeVcsPlugin(t, prefs, vcsFixtureManifest)

	root := filepath.Join(t.TempDir(), "VcsFileOpsSample")
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTreeFiles(t, root, "src/main.txt", "notes.txt")
	writeFakeVcsJSON(t, root, "capabilities.json", map[string]int{
		"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0, "fileOperations": 0,
	})
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "notes.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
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
		config.Width, config.Height = 1280, 960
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
	h.awaitWithin(20*time.Second, "plugin VCS chrome item", func() bool {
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
	h.settle()

	// 1. Change row context menu showing Add to VCS + Delete….
	h.rightClickNamed("notes.txt")
	if !h.hasPopupItem(h.shared("vcs.commitFiles.addToVcs")) || !h.hasPopupItem(h.shared("vcs.commitFiles.deleteAction")) {
		t.Fatal("expected Add to VCS and Delete… in change row context menu")
	}
	if err := session.Screenshot(filepath.Join(out, "vcs-change-menu-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 2. Tracked Delete… confirmation modal in VCS tool window.
	h.rightClickNamed("src/main.txt")
	h.click(center(h.menuItemHit(h.shared("vcs.commitFiles.deleteAction"))))
	h.await("VCS delete modal", func() bool {
		return h.shows(h.shared("vcs.commitFiles.vcsDeleteWarning"))
	})
	h.settle()
	if err := session.Screenshot(filepath.Join(out, "vcs-delete-modal-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
	h.clickNamed(h.shared("desktop.files.cancel"))
	h.settle()

	// 3. Project tree Delete confirmation modal with VCS provider warning.
	h.app.post(func(*App) { h.app.openTreeRemoval(p, []string{"src/main.txt"}) })
	h.redraw()
	h.await("tree delete modal with VCS warning", func() bool {
		return p.tree.removal.open && h.shows(h.shared("vcs.commitFiles.vcsDeleteWarning"))
	})
	h.settle()
	if err := session.Screenshot(filepath.Join(out, "tree-delete-vcs-warning-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
}
