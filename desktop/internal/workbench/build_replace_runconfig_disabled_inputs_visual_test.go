//go:build vivahead && lithevisual

package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualBuildReplaceAndRunConfigBusyDisabledInputs captures paired idle and busy states for
// the Build Options dialog, Replace in Files preview modal, and Run/Debug Configurations dialog
// in dark zh-Hans and light en.
func TestVisualBuildReplaceAndRunConfigBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("build-options-"+look.theme, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:           themeChoice(look.theme),
				Language:        look.language,
				DisableAutoSave: true,
			}); err != nil {
				t.Fatal(err)
			}
			kernel := &blockingBuildOptionsKernel{testKernel: &testKernel{Client: core.NewClient()}}
			var session *headless.Session
			h, p := openIgnoredPathsProjectWithDriver(t, prefs, []string{look.language}, kernel, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})

			lang := h.app.language()
			patternsLabel := i18n.Shared(lang, "desktop.build.ignoredPaths")
			saveLabel := i18n.Shared(lang, "ui.save")

			h.app.post(func(a *App) { a.openBuildOptions(p, nil) })
			h.awaitIgnoredPathsLoaded(p)
			h.sendClick(center(h.pageHit(patternsLabel).Bounds))
			if err := h.driver.Type("\nbuild-out/"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			gate := newBlockingGate(t)
			kernel.setEditErr(errors.New("save ignored paths blocked"))
			kernel.editGate.Store(gate)

			captureDialogPair(t, out, "build-options", look.theme, session, func() {
				h.sendClick(center(h.pageHit(saveLabel).Bounds))
				gate.AwaitStarted(t, "EditBuildIgnoredPaths")
				pumpBusyFrame(t, h)
			}, func() {
				kernel.editGate.Store(nil)
				gate.Release()
				h.settleUntil("build options visual settled", func() bool {
					return !p.build.options.saving && !p.build.optionSaving
				})
				h.app.post(func(a *App) { a.closeBuildOptions(p) })
			})
		})

		t.Run("search-replace-preview-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range []string{"a.txt", "b.txt"} {
				if err := os.WriteFile(filepath.Join(root, name), []byte("needle "+name+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			kernel := &blockingSearchReplacerKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h, session := newVisualDialogHarness(t, kernel, look)
			h.open(root)
			p := h.app.project
			lang := h.app.language()
			replaceAllLabel := i18n.Shared(lang, "desktop.search.replaceAll")

			h.app.post(func(a *App) { a.openFindInFiles(p, true) })
			h.settle()
			h.sendClick(center(h.hit(searchQueryID)))
			if err := h.driver.Type("needle"); err != nil {
				t.Fatal(err)
			}
			awaitStateWithin(t, h, 10*time.Second, "visual search matches", func() bool {
				return !p.search.loading && len(p.search.matches) == 2
			})
			h.sendClick(center(h.hit(searchReplaceID)))
			if err := h.driver.Type("thread"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			rowReplaceBtn, ok := topmostPageHit(h, replaceAllLabel, gfx.RoleButton)
			if !ok {
				t.Fatalf("missing %q button in search replace row", replaceAllLabel)
			}
			h.sendClick(center(rowReplaceBtn.Bounds))
			awaitStateWithin(t, h, 10*time.Second, "visual replace preview loaded", func() bool {
				return p.replace.open && !p.replace.loading && len(p.replace.files) == 2
			})
			h.settle()

			gate := newBlockingGate(t)
			kernel.applyGate.Store(gate)
			modalReplaceBtn, ok := topmostPageHit(h, replaceAllLabel, gfx.RoleButton)
			if !ok {
				t.Fatalf("missing modal %q button", replaceAllLabel)
			}

			captureDialogPair(t, out, "search-replace-preview", look.theme, session, func() {
				h.sendClick(center(modalReplaceBtn.Bounds))
				gate.AwaitStarted(t, "ReplaceText")
				pumpBusyFrame(t, h)
			}, func() {
				kernel.applyGate.Store(nil)
				gate.Release()
				awaitStateWithin(t, h, 10*time.Second, "visual replace apply settled", func() bool {
					return !p.replace.open && !p.replace.applying
				})
			})
		})

		t.Run("runconfig-dialog-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			baseKernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
			kernel := &blockingRunConfigDialogKernel{blockingRunConfigFormAndEditorKernel: baseKernel}
			h, session := newVisualDialogHarness(t, kernel, look)
			h.open(root)
			p := h.app.project
			h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
			awaitStateWithin(t, h, 10*time.Second, "visual run configs settled", func() bool {
				s := &p.runConfigs
				return s.generation > 0 && !s.loading && s.types != nil
			})

			d := &p.runConfigs.dialog
			one := newRunConfigDraft(t, h, p, runProviderShell)
			fillScriptText(t, h, p, one, "One", "echo one\n")
			var two *runConfigForm
			h.app.post(func(a *App) {
				a.addRunConfigDraft(p, builtInKind(runProviderShell), nil)
				two = d.drafts[d.selected].form
			})
			awaitStateWithin(t, h, 10*time.Second, "visual second form ready", func() bool { return two != nil && two.ready() })
			fillScriptText(t, h, p, two, "Two", "echo two\n")
			h.settle()
			applyDialog(t, h, p, runConfigDialogOK)
			oneID := p.runConfigs.list[0].ID
			if p.runConfigs.list[0].Name != "One" {
				oneID = p.runConfigs.list[1].ID
			}

			lang := h.app.language()
			applyLabel := i18n.Shared(lang, "desktop.runConfig.apply")
			nameLabel := i18n.Shared(lang, "desktop.runConfig.fieldName")

			h.app.post(func(a *App) { a.openRunConfigDialog(p, oneID) })
			awaitStateWithin(t, h, 10*time.Second, "visual reopened One ready", func() bool {
				draft := d.drafts[oneID]
				return d.open && draft != nil && draft.form != nil && draft.form.ready()
			})
			h.settle()

			nameHits := textFieldHitsByLabel(h, nameLabel)
			if len(nameHits) == 0 {
				t.Fatalf("missing %q field hit", nameLabel)
			}
			h.sendClick(center(nameHits[0].Bounds))
			if err := h.driver.Type(" Edited"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			gate := newBlockingGate(t)
			kernel.setSaveFormErr(errors.New("save run config blocked"))
			kernel.saveFormGate.Store(gate)

			captureDialogPair(t, out, "runconfig-dialog", look.theme, session, func() {
				h.sendClick(center(h.pageHit(applyLabel).Bounds))
				gate.AwaitStarted(t, "SaveRunConfiguration")
				pumpBusyFrame(t, h)
			}, func() {
				kernel.saveFormGate.Store(nil)
				gate.Release()
				awaitStateWithin(t, h, 10*time.Second, "visual run config save settled", func() bool {
					draft := d.drafts[oneID]
					return !d.saving && draft != nil && draft.form != nil && !draft.form.saving
				})
				h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
			})
		})
	}
}
