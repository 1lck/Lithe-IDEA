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

// TestVisualGitUpdatePlanBlocked captures the workbench when Core git.updatePlan blocks a
// linked-worktree branch update due to tracked local changes, showing the localized warning
// toast in dark (zh-Hans) and light (en) themes.
func TestVisualGitUpdatePlanBlocked(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			dir, wtFeature, otherFeature := linkedWorktreeSyncFixture(t)
			if err := os.WriteFile(filepath.Join(otherFeature, "remote-only.txt"), []byte("remote\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, otherFeature, "add", "remote-only.txt")
			gitRun(t, otherFeature, "commit", "-m", "remote-only")
			gitRun(t, otherFeature, "push", "origin", "HEAD")
			if err := os.WriteFile(filepath.Join(wtFeature, "feature.txt"), []byte("dirty local\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: gitKernel{core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			p := h.openLog(t, dir)
			featureRef, ok := p.log.findReference("refs/heads/feature")
			if !ok {
				t.Fatal("missing feature ref")
			}
			h.app.updateBranchAt(p, dir, featureRef, surfaceContextMenu)
			wantNotice := i18n.SharedFormat(h.app.language(), "desktop.sync.localChanges", map[string]string{"name": "feature"})
			h.await("blocked update toast visible", func() bool {
				return !p.log.sync.busy && h.app.notice == wantNotice
			})
			h.redraw()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "update-plan-blocked-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
