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
	"github.com/vivaui/viva/headless"
)

func TestVisualVcsConflicts(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			visualVcsConflicts(t, out, look.theme, look.language)
		})
	}
}

func visualVcsConflicts(t *testing.T, out, theme, language string) {
	t.Helper()
	baseText := "heading\norig\nbetween\nb\n"
	conflictText := "heading\n<<<<<<< .mine\nleft\n=======\nright\n>>>>>>> .r12\nbetween\n<<<<<<< .mine\na\n=======\nc\n>>>>>>> .r12\n"

	dir := t.TempDir()
	preferences := store.At(dir)
	if err := preferences.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.provider-tests", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(vcsFixtureManifest), 0o600); err != nil {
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

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	conflictPath := filepath.Join(root, "conflict.txt")
	if err := os.WriteFile(conflictPath, []byte(conflictText), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("base line\nnew line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "conflict.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})
	writeFakeVcsJSON(t, root, "base_contents.json", map[string]any{
		"conflict.txt": map[string]any{"content": baseText, "binary": false},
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

	shot := func(scene string) {
		t.Helper()
		if err := session.Screenshot(filepath.Join(out, "vcs-conflicts-"+scene+"-"+theme+"-"+language+".png")); err != nil {
			t.Fatal(err)
		}
	}

	shot("panel")

	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	h.await("VCS conflict dialog opened", func() bool { return p.gitHistory.conflicts.open })
	h.clickNamed("conflict.txt")
	h.await("three-pane merge active", func() bool {
		s := p.gitHistory.conflicts.selection
		if s == nil {
			return false
		}
		d := p.docs.find(s.document)
		return d != nil && s.merge.cleanActive() && s.merge.fresh(d) && s.merge.unresolvedCount() == 2
	})
	docID := p.gitHistory.conflicts.selection.document
	h.settleChain()
	shot("dialog")

	h.clickNamed(h.shared("desktop.gitConflicts.openEditor"))
	h.await("editor conflict banner ready", func() bool {
		d := p.docs.find(docID)
		return !p.gitHistory.conflicts.open && d != nil && d.gitConflicts.computed && !d.gitConflicts.pending && len(d.gitConflicts.lines) == 2
	})
	h.settleChain()
	shot("editor")
}
