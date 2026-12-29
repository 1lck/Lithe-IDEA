//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualVcsCommitChecks(t *testing.T) {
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
				visualVcsCommitChecks(t, out, theme, language)
			})
		}
	}
}

func visualVcsCommitChecks(t *testing.T, out, theme, language string) {
	t.Helper()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{
		Theme:             themeChoice(theme),
		Language:          language,
		CommitAnalyzeCode: true,
		DisableAutoSave:   true,
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "VcsCommitChecksSample")
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	mainFile := filepath.Join(root, "src", "main.txt")
	if err := os.WriteFile(mainFile, []byte("base line\nnew line\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1280, 900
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
		core.VcsStatus:            0,
		core.VcsCheckin:           0,
		core.VcsCapabilityHistory: 0,
	}
	loc := "https://vcs.example.invalid/trunk"
	state := view.rootView("")
	state.status = &core.VcsStatusReply{
		Head: core.VcsHead{Revision: &core.VcsRevision{ID: "7", Display: "r7"}, Location: &loc},
		Changes: []core.VcsChange{
			{Path: "src/main.txt", Status: "modified"},
			{Path: "notes.txt", Status: "unversioned"},
		},
	}
	state.collectRows()
	view.message.SetText("feat(vcs): verify host pre-commit checks")

	h.chromeAction(core.SetChromeOpen(id, true))
	h.settleUntil("vcs options button", func() bool {
		_, ok := h.findPageHit(h.app.text.Commit.Options)
		return ok
	})

	shot := func(scene string) {
		t.Helper()
		if err := session.Screenshot(filepath.Join(out, "vcs-commit-checks-"+scene+"-"+theme+"-"+language+".png")); err != nil {
			t.Fatal(err)
		}
	}

	h.app.settings.CommitBlockMessage = true
	h.app.settings.CommitReformatCode = true
	h.app.settings.CommitRunTests = true
	h.app.settings.CommitBlockRunTests = true
	h.app.settings.CommitRunConfigID = "user:tests"
	p.runConfigs.list = []core.RunConfiguration{{ID: "user:tests", Name: "Unit Tests"}}
	h.app.invalidator.Invalidate()
	h.clickNamed(h.app.text.Commit.Options)
	h.pageHit(h.shared("desktop.commitChecks.runTests"))
	shot("options")

	h.clickNamed(h.app.text.Commit.Options)
	view.checks = &commitCheckReport{
		defaultRoot: root,
		message:     []core.GitCommitFinding{{Kind: core.CommitFindingMissingBlank}},
		problems:    []commitProblemFile{{name: "src/main.txt", path: mainFile, line: 2, errors: 1, warnings: 2}},
	}
	h.app.invalidator.Invalidate()
	h.settleUntil("vcs checks report layout", func() bool {
		_, ok := h.findPageHit("src/main.txt:2")
		return ok
	})
	shot("report")

	exitCode := 1
	p.build.runs = []*runEntry{{id: "run-1", label: "Unit Tests"}}
	view.checks = &commitCheckReport{
		defaultRoot:     root,
		message:         []core.GitCommitFinding{{Kind: core.CommitFindingMissingBlank}},
		messageBlocking: true,
		actions: []commitActionFailure{{
			kind:       commitActionReformat,
			name:       "src/main.txt",
			path:       mainFile,
			reasonKind: actionReasonTimedOut,
			blocking:   true,
		}},
		run: &commitRunFailure{
			configID:   "user:tests",
			configName: "Unit Tests",
			state:      "failed",
			exitCode:   &exitCode,
			sessionID:  "run-1",
			blocking:   true,
		},
	}
	h.app.invalidator.Invalidate()
	h.settleUntil("vcs blocked report layout", func() bool {
		_, ok := h.findPageHit(h.shared("desktop.commitChecks.openRunWindow"))
		return ok
	})
	shot("blocked")
}
