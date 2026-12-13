//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualGitTracking captures the Branch Tracking & Push Targets dialog in dark (Chinese) and
// light (English) themes, showing multi-remote tracking, pushDefault, branch override, and a gone
// upstream with one-click repair.
func TestVisualGitTracking(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			origin := t.TempDir()
			gitRun(t, origin, "init", "--bare")
			upstream := t.TempDir()
			gitRun(t, upstream, "init", "--bare")
			dir := newTestRepository(t)
			gitRun(t, dir, "remote", "add", "origin", origin)
			gitRun(t, dir, "remote", "add", "upstream", upstream)
			branch := strings.TrimSpace(gitRun(t, dir, "rev-parse", "--abbrev-ref", "HEAD"))
			gitRun(t, dir, "push", "-u", "upstream", branch)
			gitRun(t, dir, "push", "origin", branch)
			gitRun(t, dir, "config", "remote.pushDefault", "origin")
			gitRun(t, dir, "checkout", "-b", "feat/merge-ui")
			gitRun(t, dir, "push", "-u", "origin", "feat/merge-ui")
			gitRun(t, dir, "push", "upstream", "feat/merge-ui")
			gitRun(t, dir, "push", "origin", "--delete", "feat/merge-ui")
			gitRun(t, dir, "fetch", "--prune", "origin")
			gitRun(t, dir, "checkout", "-b", "release/1.0")
			gitRun(t, dir, "config", "branch.release/1.0.pushRemote", "upstream")
			gitRun(t, dir, "checkout", branch)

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
			p := h.openCommit(dir)
			s := &p.tracking
			h.app.openGitTracking(p, surfacePalette, "feat/merge-ui")
			h.await("tracking overview", func() bool { return !s.loading && !s.running && len(s.overview.Branches) >= 3 })
			if idx := slices.IndexFunc(s.overview.Branches, func(b core.GitTrackedBranch) bool { return b.Name == "feat/merge-ui" }); idx >= 0 {
				s.selected = idx
			}
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "git-tracking-stale-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
