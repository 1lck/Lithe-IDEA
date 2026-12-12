//go:build vivahead && lithevisual

package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualRunConfigDisabledInputs captures paired idle (focused) and saving (disabled) frames
// across dark/zh-Hans and light/en at 1200x760 for built-in run configuration form fields
// (runconfig_form_view.go, runconfig_shell_view.go) and build provider run configuration editor
// fields (runconfig_view.go) (#1821 Item 1).
func TestVisualRunConfigDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		makeDriver := func(session **headless.Session) func(app.Config) (*app.Driver, func(), error) {
			return func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				s, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				*session = s
				return s.Driver(), s.Close, nil
			}
		}

		t.Run("runconfig-form-"+look.theme, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			kernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{look.language}}, makeDriver(&session))
			shells := syntheticRunConfigShells(t)
			h.app.listShells = func() []localshell.Choice { return slices.Clone(shells) }
			h.open(t.TempDir())
			p := h.app.project
			h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
			awaitStateWithin(t, h, 10*time.Second, "the configuration types", func() bool {
				s := &p.runConfigs
				return s.generation > 0 && !s.loading && s.types != nil
			})

			f := newRunConfigDraft(t, h, p, runProviderShell)
			fillScriptText(t, h, p, f, "Build Script", "echo hi\n")
			awaitStateWithin(t, h, 10*time.Second, "the terminal shells", func() bool {
				return len(h.app.term.shells.list) == len(shells)
			})
			h.settle()

			lang := h.app.language()
			textLabel, _ := runConfigFieldLabel(lang, "text")
			interpreterLabel, _ := runConfigFieldLabel(lang, "interpreter")
			customInterpreterLabel := i18n.Shared(lang, "desktop.runConfig.interpreterCustomField")
			varAddLabel := i18n.Shared(lang, "desktop.runConfig.variableAdd")
			varNameLabel := i18n.Shared(lang, "desktop.runConfig.variableName")
			varValueLabel := i18n.Shared(lang, "desktop.runConfig.variableValue")

			h.click(center(h.pageHit(interpreterLabel).Bounds))
			h.click(center(h.popupHit(i18n.Shared(lang, "desktop.runConfig.interpreterCustom"))))
			h.settle()
			customHit := scrollRunConfigPaneToTextField(t, h, customInterpreterLabel, -1, false)
			h.sendClick(center(customHit.Bounds))
			if err := h.driver.Type("tools/sh"); err != nil {
				t.Fatal(err)
			}
			awaitStateWithin(t, h, 10*time.Second, "custom interpreter refresh", func() bool { return !f.refreshing })

			h.clickNamed(varAddLabel)
			h.settle()
			h.sendClick(center(scrollRunConfigPaneToTextField(t, h, varNameLabel, -1, false).Bounds))
			if err := h.driver.Type("MODE"); err != nil {
				t.Fatal(err)
			}
			awaitStateWithin(t, h, 10*time.Second, "variable name refresh", func() bool { return !f.refreshing })
			h.sendClick(center(scrollRunConfigPaneToTextField(t, h, varValueLabel, -1, false).Bounds))
			if err := h.driver.Type("dev"); err != nil {
				t.Fatal(err)
			}
			awaitStateWithin(t, h, 10*time.Second, "variable value refresh", func() bool { return !f.refreshing })

			textHit := scrollRunConfigPaneToTextField(t, h, textLabel, -1, false)
			h.sendClick(center(textHit.Bounds))
			h.settle()
			if got := h.driver.Snapshot().Focused; got != textHit.ID {
				t.Fatalf("runconfig form idle focused ID = %v, want %v", got, textHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "runconfig-form-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			gate := newBlockingGate(t)
			kernel.setSaveFormErr(errors.New("save form blocked"))
			kernel.saveFormGate.Store(gate)
			d := &p.runConfigs.dialog
			h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
			pumpBusyFrame(t, h)
			gate.AwaitStarted(t, "SaveRunConfiguration")
			pumpBusyFrame(t, h)
			if !d.saving || !f.saving || !h.pageHit(textLabel).Disabled {
				t.Fatalf("runconfig form busy state = d.saving:%v f.saving:%v disabled:%v", d.saving, f.saving, h.pageHit(textLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "runconfig-form-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.saveFormGate.Store(nil)
			gate.Release()
			awaitStateWithin(t, h, 10*time.Second, "runconfig form save settled", func() bool {
				return !d.saving && !f.saving && f.failure != ""
			})
		})

		t.Run("runconfig-editor-"+look.theme, func(t *testing.T) {
			kernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
			var session *headless.Session
			h, p, configID := openRunConfigEditorTestHarness(t, kernel, look.theme, look.language, makeDriver(&session))

			d := &p.runConfigs.dialog
			h.app.post(func(a *App) { a.openRunConfigDialog(p, configID) })
			var e *runConfigEditor
			awaitStateWithin(t, h, 10*time.Second, "provider run editor settled", func() bool {
				draft := d.drafts[configID]
				if draft == nil || draft.editor == nil {
					return false
				}
				e = draft.editor
				return e.ready() && len(e.optionFields) >= 1 && e.optionFields[0].implicit != ""
			})
			h.settle()

			lang := h.app.language()
			envLabel := i18n.Shared(lang, "desktop.runConfig.environment")
			overrideLabel := i18n.Shared(lang, "desktop.build.optionOverride")
			settingsFileLabel := "User settings file"

			envHit := scrollRunConfigPaneToTextField(t, h, envLabel, -1, false)
			h.sendClick(center(envHit.Bounds))
			h.settle()
			if got := h.driver.Snapshot().Focused; got != envHit.ID {
				t.Fatalf("runconfig editor idle focused ID = %v, want %v", got, envHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "runconfig-editor-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			// Scroll down to expose User settings file, enable Override so its editable TextField is
			// shown, then focus it while saving so the busy frame captures overridden & tool inputs.
			scrollRunConfigPaneToTextField(t, h, settingsFileLabel, -1, false)
			h.clickNamed(overrideLabel)
			h.settle()
			optHit := scrollRunConfigPaneToTextField(t, h, settingsFileLabel, -1, false)
			h.sendClick(center(optHit.Bounds))
			h.settle()

			gate := newBlockingGate(t)
			kernel.setUpdateOptErr(errors.New("update options blocked"))
			kernel.updateOptGate.Store(gate)
			h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
			pumpBusyFrame(t, h)
			gate.AwaitStarted(t, "UpdateRunConfigurationOptions")
			pumpBusyFrame(t, h)
			if !d.saving || !e.saving || !h.pageHit(settingsFileLabel).Disabled {
				t.Fatalf("runconfig editor busy state = d.saving:%v e.saving:%v disabled:%v", d.saving, e.saving, h.pageHit(settingsFileLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "runconfig-editor-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.updateOptGate.Store(nil)
			gate.Release()
			awaitStateWithin(t, h, 10*time.Second, "runconfig editor save settled", func() bool {
				return !d.saving && !e.saving && e.failure != ""
			})
		})

		t.Run("runconfig-editor-dialog-saving-"+look.theme, func(t *testing.T) {
			kernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
			var session *headless.Session
			h, p, configID := openRunConfigEditorTestHarness(t, kernel, look.theme, look.language, makeDriver(&session))

			d := &p.runConfigs.dialog
			h.app.post(func(a *App) { a.openRunConfigDialog(p, configID) })
			var e *runConfigEditor
			awaitStateWithin(t, h, 10*time.Second, "provider run editor settled", func() bool {
				draft := d.drafts[configID]
				if draft == nil || draft.editor == nil {
					return false
				}
				e = draft.editor
				return e.ready() && len(e.optionFields) >= 1 && e.optionFields[0].implicit != ""
			})
			h.settle()

			lang := h.app.language()
			argsLabel := i18n.Shared(lang, "desktop.runConfig.arguments")
			dirLabel := i18n.Shared(lang, "desktop.runConfig.workingDirectory")

			argsHit := scrollRunConfigPaneToTextField(t, h, argsLabel, -1, false)
			h.sendClick(center(argsHit.Bounds))
			h.settle()
			if got := h.driver.Snapshot().Focused; got != argsHit.ID {
				t.Fatalf("runconfig editor dialog-saving idle focused ID = %v, want %v", got, argsHit.ID)
			}

			h.app.post(func(a *App) { p.toggleRunConfigDialogSort() })
			h.settle()

			gate := newBlockingGate(t)
			kernel.setArrangeErr(errors.New("arrange blocked"))
			kernel.arrangeGate.Store(gate)
			defer kernel.arrangeGate.Store(nil)
			h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
			pumpBusyFrame(t, h)
			gate.AwaitStarted(t, "ArrangeRunConfigurations")
			pumpBusyFrame(t, h)

			if err := session.Screenshot(filepath.Join(out, "runconfig-editor-dialog-saving-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			if !d.saving || e.saving || !e.ready() || !h.pageHit(argsLabel).Disabled || !h.pageHit(dirLabel).Disabled {
				t.Fatalf("runconfig editor dialog-saving state = d.saving:%v e.saving:%v e.ready:%v argsDisabled:%v dirDisabled:%v",
					d.saving, e.saving, e.ready(), h.pageHit(argsLabel).Disabled, h.pageHit(dirLabel).Disabled)
			}
			if focused := h.driver.Snapshot().Focused; focused == argsHit.ID {
				t.Fatalf("arguments retained focus while dialog saving (focused=%v)", focused)
			}
			kernel.arrangeGate.Store(nil)
			gate.Release()
			awaitStateWithin(t, h, 10*time.Second, "runconfig editor arrange settled", func() bool {
				return !d.saving && d.failure != ""
			})
		})
	}
}
