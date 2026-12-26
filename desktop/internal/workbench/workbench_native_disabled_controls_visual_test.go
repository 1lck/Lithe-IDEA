//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// TestVisualWorkbenchNativeDisabledControls captures paired visual snapshots for the New Project
// locked generator form (all 5 native disabled field kinds), Manage Remotes loading state on a
// multi-repository workspace, and the Markdown preview native RadioBase mode switch in dark zh-Hans
// and light en (#1821).
func TestVisualWorkbenchNativeDisabledControls(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("new-project-generator-fields-"+look.theme, func(t *testing.T) {
			parent := t.TempDir()
			h, session := newVisualDialogHarness(t, &failingNewProjectGitKernel{&testKernel{Client: core.NewClient()}}, look)
			plugin := syntheticLockedFormGeneratorPlugin(t)
			h.app.generatorPlugins = func(context.Context) ([]pluginservice.GeneratorPlugin, error) {
				return []pluginservice.GeneratorPlugin{plugin}, nil
			}
			offerLockedFormTools(h)

			h.openNewProjectSheet()
			h.chooseGenerator("Synthetic Locked Form", "dev.lithe.test.locked-form/locked-form")
			n := &h.app.newProject
			n.parent = parent
			n.name = "locked-gen"
			n.git = true
			h.app.invalidator.Invalidate()
			lang := h.app.language()
			createLabel := i18n.Shared(lang, "desktop.newProject.create")
			h.await("generator form valid", func() bool {
				form := n.form()
				return form != nil && form.toolsLoaded && form.form != nil && form.formKey == form.currentKey && n.checked && n.check.key == n.parent+"\x00"+n.name && !h.pageHit(createLabel).Disabled
			})
			captureDialogPair(t, out, "new-project-generator-fields", look.theme, session, func() {
				h.app.post(func(a *App) {
					a.newProject.created = filepath.Join(parent, "locked-gen")
					a.newProject.err = i18n.Shared(lang, "desktop.newProject.gitFailed")
				})
				pumpBusyFrame(t, h)
				h.settle()
			}, func() {
				h.app.post(func(a *App) {
					a.newProject.created = ""
					a.newProject.err = ""
				})
				h.settle()
			})
		})

		t.Run("git-remotes-loading-"+look.theme, func(t *testing.T) {
			requireTestGit(t)
			parent := newWorkspaceFolder(t, "alpha", "beta")
			for _, name := range []string{"alpha", "beta"} {
				gitRun(t, filepath.Join(parent, name), "remote", "add", "origin", "https://example.invalid/"+name)
			}
			kernel := &blockingMultiGitRemotesKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
			h, session := newVisualDialogHarness(t, kernel, look)
			p := h.openWorkspaceFolder(parent)
			s := &p.remotes

			h.app.openGitRemotes(p, surfacePalette)
			h.settleUntil("initial remotes loaded", func() bool { return !s.loading && len(s.remotes) == 1 })
			h.settle()

			listGate := newBlockingGate(t)
			captureDialogPair(t, out, "git-remotes-loading", look.theme, session, func() {
				kernel.listGate.Store(listGate)
				h.app.post(func(a *App) { a.loadGitRemotes(p, "") })
				pumpBusyFrame(t, h)
				listGate.AwaitStarted(t, "GitRemotes reload")
				pumpBusyFrame(t, h)
			}, func() {
				kernel.listGate.Store(nil)
				listGate.Release()
				h.await("remotes reload finished", func() bool { return !s.loading })
			})
		})

		t.Run("markdown-page-mode-"+look.theme, func(t *testing.T) {
			h, session := newVisualDialogHarness(t, &testKernel{Client: core.NewClient()}, look)
			openMarkdown(t, h, "# Preview Mode\n\nNative `ui.RadioBase` mode switcher.\n\n## Section\n\nContent.\n")
			h.settle()

			if err := session.Screenshot(filepath.Join(out, "markdown-page-mode-split-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			h.clickNamed(i18n.Shared(h.app.language(), "editor.markdownPreviewView"))
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "markdown-page-mode-preview-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
