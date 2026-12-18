//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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

type blockingGitTrackingVisualKernel struct {
	gitKernel
	gate atomic.Pointer[blockingGate]
}

func (k *blockingGitTrackingVisualKernel) GitSetPushDefault(ctx context.Context, root, remote string) error {
	if gate := k.gate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	return k.gitKernel.GitSetPushDefault(ctx, root, remote)
}

// TestVisualGitTrackingBusyLocked captures paired idle and busy-locked states for the Branch
// Tracking & Push Targets modal in dark (zh-Hans) and light (en), showing NoClose hiding the
// corner Close dialog button and disabling the footer Close/Refresh/Apply/selectors while running.
func TestVisualGitTrackingBusyLocked(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range visualDialogLooks {
		t.Run("git-tracking-lock-"+look.theme, func(t *testing.T) {
			origin := t.TempDir()
			gitRun(t, origin, "init", "--bare")
			upstream := t.TempDir()
			gitRun(t, upstream, "init", "--bare")
			dir := newTestRepository(t)
			gitRun(t, dir, "remote", "add", "origin", origin)
			gitRun(t, dir, "remote", "add", "upstream", upstream)
			branch := strings.TrimSpace(gitRun(t, dir, "rev-parse", "--abbrev-ref", "HEAD"))
			gitRun(t, dir, "push", "-u", "origin", branch)
			gitRun(t, dir, "push", "upstream", branch)
			gitRun(t, dir, "checkout", "-b", "feat/merge-ui")
			gitRun(t, dir, "push", "-u", "origin", "feat/merge-ui")
			gitRun(t, dir, "push", "upstream", "feat/merge-ui")
			gitRun(t, dir, "push", "origin", "--delete", "feat/merge-ui")
			gitRun(t, dir, "fetch", "--prune", "origin")
			gitRun(t, dir, "checkout", branch)

			kernel := &blockingGitTrackingVisualKernel{gitKernel: gitKernel{core.NewClient()}}
			h, session := newVisualDialogHarness(t, kernel, look)
			gate := newBlockingGate(t)

			p := h.openCommit(dir)
			s := &p.tracking
			h.app.openGitTracking(p, surfacePalette, "feat/merge-ui")
			h.await("tracking overview", func() bool { return !s.loading && !s.running && len(s.overview.Branches) >= 2 })
			h.app.post(func(a *App) {
				if idx := slices.IndexFunc(s.overview.Branches, func(b core.GitTrackedBranch) bool { return b.Name == "feat/merge-ui" }); idx >= 0 {
					s.selected = idx
				}
				s.draftPushDefault = "upstream"
			})
			h.redraw()
			h.settleChain()

			applyLabel := i18n.Shared(h.app.language(), "desktop.gitTracking.apply")
			captureDialogPair(t, out, "git-tracking-lock", look.theme, session, func() {
				kernel.gate.Store(gate)
				h.sendClick(center(h.pageHit(applyLabel).Bounds))
				gate.AwaitStarted(t, "GitSetPushDefault")
				pumpBusyFrame(t, h)
			}, func() {
				kernel.gate.Store(nil)
				gate.Release()
				h.await("tracking apply settled", func() bool { return !s.running && !s.loading })
			})
		})
	}
}
