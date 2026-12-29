//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualGitFetchPlanValidation captures the Fetch Options dialog before and
// after Core git.fetchPlan rejects an incompatible prune/tags selection across
// dark/light themes and zh-Hans/en languages.
func TestVisualGitFetchPlanValidation(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	looks := []visualDialogLook{
		{theme: "dark", language: "zh-Hans"},
		{theme: "light", language: "en"},
		{theme: "dark", language: "en"},
		{theme: "light", language: "zh-Hans"},
	}
	for _, look := range looks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			requireTestGit(t)
			dir := newTestRepository(t)
			gitRun(t, dir, "commit", "-am", "second")
			initRepoWithBareOrigin(t, dir)
			h, session := newVisualDialogHarness(t, gitKernel{Client: core.NewClient()}, look)
			h.app.delays = logDelays{}
			p := h.openLog(t, dir)
			s := &p.log.sync

			h.app.post(func(a *App) { a.openFetchOptions(p) })
			h.await("fetch dialog defaults loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
			h.redraw()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "fetch-plan-valid-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}

			h.app.post(func(a *App) {
				s.keepStale = true
				s.tags = 3 // core.GitFetchTagsPrune without prune
				a.submitFetchOptions(p)
			})
			h.await("fetch plan validation error visible", func() bool { return s.dialog == syncDialogFetch && s.fetchPlanErr != "" })
			h.redraw()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "fetch-plan-invalid-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
