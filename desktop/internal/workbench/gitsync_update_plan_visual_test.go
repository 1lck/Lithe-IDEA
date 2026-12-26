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
				return !p.log.sync.active() && h.app.notice == wantNotice
			})
			h.redraw()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "update-plan-blocked-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestVisualLogMenuUpdateBranchState captures the Git actions menu in dark (zh-Hans) and
// light (en) themes while checked out on a branch (Update Current Branch enabled) and on
// detached HEAD with stale log.current (Update Current Branch disabled).
func TestVisualLogMenuUpdateBranchState(t *testing.T) {
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			dir := newTestRepository(t)
			h, _, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, look.theme, look.language, "log-menu-update")
			p := h.openLog(t, dir)
			h.awaitLogReady(p)

			h.clickNamed(h.app.text.Git.Actions)
			if hit, ok := h.popupHitEntry(h.app.text.Git.UpdateBranch); !ok || hit.Disabled {
				t.Fatalf("branch menu hit = (%v, %+v), want enabled", ok, hit)
			}
			h.redraw()
			h.settle()
			shot("branch")

			h.app.post(func(a *App) { p.log.popover = logPopoverNone })
			h.settle()

			gitRun(t, dir, "checkout", "--detach", "HEAD")
			h.app.reloadGit(p)
			h.await("detached git status", func() bool { return p.git.branch() == "detached" })
			p.log.current = "main"
			h.settle()

			h.clickNamed(h.app.text.Git.Actions)
			if hit, ok := h.popupHitEntry(h.app.text.Git.UpdateBranch); !ok || !hit.Disabled {
				t.Fatalf("detached menu hit = (%v, %+v), want disabled", ok, hit)
			}
			h.redraw()
			h.settle()
			shot("detached")
		})
	}
}

// TestVisualGitCurrentBranchConfirmation captures a real strategy prompt and
// the warning shown if the remote advances before the user confirms it.
func TestVisualGitCurrentBranchConfirmation(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range visualDialogLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			dir, other := syncRepositories(t)
			publishCommit(t, other, "remote.txt")
			commitFile(t, dir, "mine.txt", "mine")
			h, session := newVisualDialogHarness(t, gitKernel{core.NewClient()}, look)
			h.app.delays = logDelays{}
			p := h.openLog(t, dir)
			capture := func(name string) {
				t.Helper()
				h.redraw()
				h.settle()
				if err := session.Screenshot(filepath.Join(out, "current-update-"+name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			}
			h.updateLogBranch(p)
			if p.log.sync.dialog != syncDialogDiverged {
				t.Fatalf("expected a strategy question, got %v", p.log.sync.dialog)
			}
			capture("diverged")

			publishCommit(t, other, "another.txt")
			h.app.resolveDiverged(p, core.GitPullRebase)
			notice := i18n.SharedFormat(h.app.language(), "desktop.sync.stateChanged", map[string]string{"name": "main"})
			h.await("stale confirmation warning", func() bool {
				return !p.log.sync.active() && h.app.notice == notice
			})
			capture("changed")
		})
	}
}
