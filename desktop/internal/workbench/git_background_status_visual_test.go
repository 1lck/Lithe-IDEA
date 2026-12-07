//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualGitBackgroundStatusAndNotifications captures the bottom status bar's IDEA-style
// background Git progress indicator alongside the Notifications tool window and toast in dark
// Chinese and light English.
func TestVisualGitBackgroundStatusAndNotifications(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		theme    string
		language string
	}{
		{name: "dark-zh", theme: "dark", language: "zh-Hans"},
		{name: "light-en", theme: "light", language: "en-US"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := newTestRepository(t)
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": tc.theme}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:    &gitKernel{Client: core.NewClient()},
				Store:     prefs,
				Languages: []string{tc.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1180, 720
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.app.openProject(dir)
			h.settle()
			p := h.app.project
			h.await("repository status", func() bool { return p.git.loaded })

			lang := h.app.language()
			percent := 65
			p.log.sync.busy = true
			p.log.sync.label = i18n.Shared(lang, "git.pushing")
			p.log.sync.hasProgress = true
			p.log.sync.progress = core.GitProgress{Stage: "Writing objects", Percent: &percent}

			h.app.notifySuccess(i18n.Shared(lang, "desktop.gitReview.rollbackDone"))
			h.app.notifyOperationAction(
				i18n.SharedFormat(lang, "desktop.gitReview.operationFailed", map[string]string{"reason": "rejected (non-fast-forward)"}),
				"",
				i18n.Shared(lang, "desktop.gitReview.pushReviewAction"),
				func(*App) {},
			)
			if !h.app.chrome.isOpen(catalogIndex[itemNotifications]) {
				h.app.activate(catalogIndex[itemNotifications])
			}
			h.settle()
			h.settle()

			if err := session.Screenshot(filepath.Join(out, "git-background-status-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
