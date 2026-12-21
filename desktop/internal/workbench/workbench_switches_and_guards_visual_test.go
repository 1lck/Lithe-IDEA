//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualWorkbenchSwitchesAndGuards captures paired headless screenshots for the native
// ui.SwitchBase migrations (editor soft-wrap and SVG interactive switch) and busy-state identity
// splits (inline edit provider select, create worktree dialog, and commit check options) in dark
// zh-Hans and light en-US (#1821).
func TestVisualWorkbenchSwitchesAndGuards(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("editor-soft-wrap-"+look.theme, func(t *testing.T) {
			h, session := newVisualDialogHarness(t, &testKernel{Client: core.NewClient()}, look)
			root := t.TempDir()
			path := filepath.Join(root, "long.txt")
			if err := os.WriteFile(path, []byte(strings.Repeat("word ", 120)+"\nend\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			h.open(root)
			h.app.openFile(h.app.project, path)
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "editor-soft-wrap-off-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			h.app.post(func(a *App) { a.softWrap = true })
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "editor-soft-wrap-on-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("svg-interactive-switch-"+look.theme, func(t *testing.T) {
			heldSVGWaits(t)
			h, session := newVisualDialogHarness(t, &testKernel{Client: core.NewClient()}, look)
			fakePreviews(h)
			openSVG(t, h, testSVG)
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "svg-interactive-switch-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			h.app.post(func(a *App) { a.previews.siteFailed = true })
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "svg-interactive-switch-unavailable-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("inline-edit-provider-"+look.theme, func(t *testing.T) {
			client := core.NewClient()
			aiKernel := &blockingAIKernel{Client: ai.NewClient(client)}
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:           themeChoice(look.theme),
				Language:        look.language,
				DisableAutoSave: true,
			}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:    &testKernel{Client: client},
				AIKernel:  aiKernel,
				Store:     prefs,
				Languages: []string{look.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.open(t.TempDir())
			p, d := openSyncDocumentText(t, h, h.app.project.root, "main.go", "package main\nfunc demo() {}\n")
			d.view.GoToNavigation(0, 1, false)
			h.app.requestInlineEdit(p, d.view)
			h.app.invalidator.Invalidate()
			h.settle()
			gate := newBlockingGate(t)
			captureDialogPair(t, out, "inline-edit-provider", look.theme, session, func() {
				aiKernel.gate.Store(gate)
				h.app.post(func(a *App) { a.runInlineEdit(p) })
				pumpBusyFrame(t, h)
				gate.AwaitStarted(t, "AI ConfigurationSources")
				pumpBusyFrame(t, h)
			}, func() {
				aiKernel.gate.Store(nil)
				gate.Release()
				h.await("inline edit settled", func() bool { return !h.app.inline.running })
			})
		})

		t.Run("worktree-create-busy-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			kernel := &blockingWorktreeWriteKernel{
				gitKernel: &gitKernel{Client: core.NewClient()},
				err:       os.ErrInvalid,
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			w := h.openWorktrees(t, dir)
			p := h.app.project
			h.clickNamed(h.app.text.Worktrees.New)
			h.await("create worktree references loaded", func() bool { return w.create.refsLoaded })
			h.sendClick(center(h.pageHit(h.app.text.Worktrees.BranchName).Bounds))
			if err := h.driver.Type("wt-visual"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			gate := newBlockingGate(t)
			captureDialogPair(t, out, "worktree-create-busy", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.gate = gate
				kernel.mu.Unlock()
				h.app.post(func(a *App) { a.submitCreateWorktree(p) })
				pumpBusyFrame(t, h)
				gate.AwaitStarted(t, "GitCreateWorktree(visual)")
				pumpBusyFrame(t, h)
			}, func() {
				kernel.mu.Lock()
				kernel.gate = nil
				kernel.mu.Unlock()
				gate.Release()
				h.await("worktree create settled", func() bool { return !w.busy })
			})
		})

		t.Run("commit-check-options-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			h, session := newVisualDialogHarness(t, gitKernel{core.NewClient()}, look)
			p := h.openCommit(dir)
			h.app.post(func(a *App) {
				a.settings.CommitRunTests = true
				p.runConfigs.list = []core.RunConfiguration{{ID: "cfg-test", Name: "Unit Tests"}}
			})
			h.settle()
			h.clickNamed(h.app.text.Commit.Options)
			h.settle()
			captureDialogPair(t, out, "commit-check-options", look.theme, session, func() {
				h.app.post(func(a *App) { p.commit.busy = true })
				pumpBusyFrame(t, h)
			}, func() {
				h.app.post(func(a *App) { p.commit.busy = false })
				h.settle()
			})
		})
	}
}
