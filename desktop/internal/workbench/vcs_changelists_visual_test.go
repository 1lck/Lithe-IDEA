//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualVcsChangeLists(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				visualVcsChangeLists(t, out, theme, language)
			})
		}
	}
}

func visualVcsChangeLists(t *testing.T, out, theme, language string) {
	t.Helper()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{
		Theme:           themeChoice(theme),
		Language:        language,
		DisableAutoSave: true,
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "VcsChangeListsSample")
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("base line\nnew line\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	client := core.NewClient()
	spec := vcsChangeListStore("fakevcs", root)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	files := []core.ChangeListFile{
		{Root: root, Path: "notes.txt"},
		{Root: root, Path: "src/gone.txt"},
		{Root: root, Path: "src/main.txt"},
	}
	laterID := "later"
	if _, err := reduceStoredChangeListsAt(ctx, prefs, spec, client, files, changeListJob{
		action: &core.ChangeListAction{Type: "create", ID: laterID, Name: "Later"},
		follow: func(core.ChangeListState) *core.ChangeListAction {
			move := []core.ChangeListFile{{Root: root, Path: "src/gone.txt"}}
			return &core.ChangeListAction{Type: "move", ID: laterID, Files: &move}
		},
	}); err != nil {
		t.Fatal(err)
	}

	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: client}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1280, 1450
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.open(root)
	p := h.app.project

	window := vcsWindow{PluginID: "dev.lithe.test.vcs-visual", Vcs: "fakevcs", DisplayName: "Fake VCS"}
	h.app.setPluginTools(nil, []vcsWindow{window})
	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{{ID: "", Vcs: window.Vcs, Path: root}}
	id := vcsItemID(&window)
	view := p.vcs.view(id)
	view.root = ""
	view.capabilities = map[string]int{
		core.VcsStatus:              0,
		core.VcsCheckin:             0,
		core.VcsCapabilityHistory:   0,
		core.VcsCapabilityConflicts: 0,
	}
	loc := "https://vcs.example.invalid/trunk"
	state := view.rootView("")
	state.status = &core.VcsStatusReply{
		Head: core.VcsHead{Revision: &core.VcsRevision{ID: "7", Display: "r7"}, Location: &loc},
		Changes: []core.VcsChange{
			{Path: "conflict.txt", Status: "conflicted"},
			{Path: "src/main.txt", Status: "modified"},
			{Path: "src/gone.txt", Status: "missing"},
			{Path: "notes.txt", Status: "unversioned"},
		},
	}
	state.collectRows()
	view.message.SetText("feat(vcs): verify ChangeLists in VCS window")

	h.chromeAction(core.SetChromeOpen(id, true))
	h.settleUntil("vcs changelists grouped", func() bool {
		return state.lists.read && state.lists.inUse() && h.shows("Later")
	})

	shot := func(scene string) {
		t.Helper()
		if err := session.Screenshot(filepath.Join(out, "vcs-changelists-"+scene+"-"+theme+"-"+language+".png")); err != nil {
			t.Fatal(err)
		}
	}

	shot("grouped")

	h.click(center(h.pageHit(h.shared("native.newChangeList")).Bounds))
	h.sendClick(center(h.pageHit(h.shared("native.name")).Bounds))
	if err := h.driver.Type("Refactor"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	shot("dialog")
	state.lists.running = true
	pumpBusyFrame(t, h)
	shot("saving")
	state.lists.running = false
	pumpBusyFrame(t, h)

	h.clickNamed(h.shared("desktop.git.cancel"))
	h.settle()

	if err := os.WriteFile(prefs.Path(spec.file), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) {
		target := p.vcsTargetOfRoot(id, &window, p.vcs.detection.Roots[0])
		state.lists.statusGen++
		a.queueVcsChangeLists(p, target, changeListJob{})
	})
	h.settleUntil("vcs changelists unavailable banner", func() bool {
		return state.lists.failed != nil && h.showsWrapped(h.shared("desktop.vcs.changelists.unavailable"))
	})
	shot("unavailable")
	if state.activeIncluded != 1 || state.lists.members["src/gone.txt"] != laterID {
		t.Fatalf("unavailable view lost the last verified grouping: included=%d, members=%v", state.activeIncluded, state.lists.members)
	}
}
