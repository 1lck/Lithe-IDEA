package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type blockingRunConfigFormAndEditorKernel struct {
	*testKernel
	saveFormGate   atomic.Pointer[blockingGate]
	saveFormCalls  atomic.Int32
	argTextGate    atomic.Pointer[blockingGate]
	updateOptGate  atomic.Pointer[blockingGate]
	updateOptCalls atomic.Int32
	arrangeGate    atomic.Pointer[blockingGate]
	arrangeCalls   atomic.Int32
	mu             sync.Mutex
	saveFormErr    error
	updateOptErr   error
	arrangeErr     error
}

func (k *blockingRunConfigFormAndEditorKernel) setSaveFormErr(err error) {
	k.mu.Lock()
	k.saveFormErr = err
	k.mu.Unlock()
}

func (k *blockingRunConfigFormAndEditorKernel) currentSaveFormErr() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.saveFormErr
}

func (k *blockingRunConfigFormAndEditorKernel) setUpdateOptErr(err error) {
	k.mu.Lock()
	k.updateOptErr = err
	k.mu.Unlock()
}

func (k *blockingRunConfigFormAndEditorKernel) currentUpdateOptErr() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.updateOptErr
}

func (k *blockingRunConfigFormAndEditorKernel) setArrangeErr(err error) {
	k.mu.Lock()
	k.arrangeErr = err
	k.mu.Unlock()
}

func (k *blockingRunConfigFormAndEditorKernel) currentArrangeErr() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.arrangeErr
}

func (k *blockingRunConfigFormAndEditorKernel) SaveRunConfiguration(ctx context.Context, request core.RunConfigurationSave) (core.RunConfigurationSaved, error) {
	k.saveFormCalls.Add(1)
	if gate := k.saveFormGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.RunConfigurationSaved{}, err
		}
	}
	if err := k.currentSaveFormErr(); err != nil {
		return core.RunConfigurationSaved{}, err
	}
	return k.testKernel.SaveRunConfiguration(ctx, request)
}

func (k *blockingRunConfigFormAndEditorKernel) RunArgumentText(ctx context.Context, lists [][]string) ([]string, error) {
	if gate := k.argTextGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return nil, err
		}
	}
	return k.testKernel.RunArgumentText(ctx, lists)
}

func (k *blockingRunConfigFormAndEditorKernel) UpdateRunConfigurationOptions(ctx context.Context, edit core.RunOptionsEdit) ([]core.RunConfigChange, error) {
	k.updateOptCalls.Add(1)
	if gate := k.updateOptGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return nil, err
		}
	}
	if err := k.currentUpdateOptErr(); err != nil {
		return nil, err
	}
	return k.testKernel.UpdateRunConfigurationOptions(ctx, edit)
}

func (k *blockingRunConfigFormAndEditorKernel) ArrangeRunConfigurations(ctx context.Context, request core.RunConfigArrangement) ([]core.RunConfigChange, error) {
	k.arrangeCalls.Add(1)
	if gate := k.arrangeGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return nil, err
		}
	}
	if err := k.currentArrangeErr(); err != nil {
		return nil, err
	}
	return k.testKernel.ArrangeRunConfigurations(ctx, request)
}

// textFieldHitsByLabel lists page hits matching label with RoleTextField in declaration order,
// excluding window caption hits (mirroring findPageHit). Useful when multiple inputs share the
// same accessible label (such as form Name and env var Name).
func textFieldHitsByLabel(h *harness, label string) []gfx.Hit {
	hits := h.driver.Snapshot().Hits
	caption, captioned := uint16(0), false
	for _, hit := range hits {
		if hit.Label == h.app.text.Window.Minimize && !hit.IsLabel {
			caption, captioned = hit.Layer, true
			break
		}
	}
	var matched []gfx.Hit
	for _, hit := range hits {
		if captioned && hit.Layer == caption {
			continue
		}
		if hit.Label == label && hit.Role == gfx.RoleTextField && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			matched = append(matched, hit)
		}
	}
	return matched
}

// assertDisabledHitRejectsEdits verifies disabled input behavior for a specific hit when multiple
// page controls share the same label.
func assertDisabledHitRejectsEdits(t testing.TB, h *harness, label string, hit gfx.Hit, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	if hit.Role != gfx.RoleTextField || !hit.Disabled {
		t.Fatalf("%q hit = role %v disabled %v, want RoleTextField disabled=true", label, hit.Role, hit.Disabled)
	}
	if !priorFocusID.IsZero() {
		if hit.ID != priorFocusID {
			t.Fatalf("%q hit ID = %v, want previously focused ID %v", label, hit.ID, priorFocusID)
		}
		if focused := h.driver.Snapshot().Focused; focused == priorFocusID {
			t.Fatalf("%q retained focus after becoming disabled (snapshot.Focused=%v)", label, focused)
		}
		if err := h.driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q after focused->disabled accepted typing: %v (want app.ErrNoTextInput)", label, err)
		}
		if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatalf("%q backspace after focused->disabled: %v", label, err)
		}
		if got := current(); got != want {
			t.Fatalf("%q text changed after focused->disabled: got %q, want %q", label, got, want)
		}
	} else if h.driver.Snapshot().Focused == hit.ID {
		t.Fatalf("%q disabled hit unexpectedly holds focus", label)
	}

	h.sendClick(center(hit.Bounds))
	if h.driver.Snapshot().Focused == hit.ID {
		t.Fatalf("%q gained focus after click while disabled", label)
	}
	if err := h.driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("%q after click while disabled accepted typing: %v (want app.ErrNoTextInput)", label, err)
	}
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatalf("%q backspace after click: %v", label, err)
	}
	if got := current(); got != want {
		t.Fatalf("%q text changed after click+disabled: got %q, want %q", label, got, want)
	}
}

// scrollRunConfigPaneToHit scrolls the right pane of the Run/Debug Configurations dialog so
// that the hit returned by find sits inside the visible viewport above the dialog footer. When
// find initially reports false (for example because the control is culled outside the scroll
// viewport) and searchDeltaY != 0, it scrolls by searchDeltaY until the control appears.
func scrollRunConfigPaneToHit(t testing.TB, h *harness, label string, find func() (gfx.Hit, bool), searchDeltaY float32, busy bool) gfx.Hit {
	t.Helper()
	language := h.app.language()
	titleRect := h.labelBounds(i18n.Shared(language, "desktop.runConfig.dialogTitle"))
	okHit := h.pageHit(i18n.Shared(language, "desktop.runConfig.ok"))
	visibleMinY := titleRect.Bottom() + 12
	visibleMaxY := okHit.Bounds.Y - 12
	if visibleMaxY <= visibleMinY {
		t.Fatalf("invalid run config viewport bounds [%v, %v]", visibleMinY, visibleMaxY)
	}

	scrollY := (visibleMinY + visibleMaxY) / 2
	paneScrollX := center(okHit.Bounds).X - 120
	for step := 0; step < 16; step++ {
		hit, ok := find()
		var delta, scrollX float32
		if !ok {
			if searchDeltaY == 0 {
				t.Fatalf("no control named %q", label)
			}
			delta, scrollX = searchDeltaY, paneScrollX
		} else {
			cy := center(hit.Bounds).Y
			// A scrolled-away keyboard stop has zero area at the clip edge,
			// which can still fall between the dialog title and footer.
			if !hit.Offscreen && cy >= visibleMinY && cy <= visibleMaxY {
				return hit
			}
			delta = cy - scrollY
			if delta > 220 {
				delta = 220
			} else if delta < -220 {
				delta = -220
			}
			scrollX = hit.Bounds.X + min(hit.Bounds.Width/2, 40)
		}
		if err := h.driver.Scroll(gfx.ScrollEvent{X: scrollX, Y: scrollY, DeltaY: delta, Precise: true}); err != nil {
			t.Fatal(err)
		}
		if busy {
			pumpBusyFrame(t, h)
		} else {
			h.settle()
		}
	}
	if hit, ok := find(); ok {
		t.Fatalf("%q bounds=%v offscreen=%v never became clickable in run config viewport [%v, %v]", label, hit.Bounds, hit.Offscreen, visibleMinY, visibleMaxY)
	} else {
		t.Fatalf("no control named %q became visible in run config viewport", label)
	}
	return gfx.Hit{}
}

func findRunConfigTextFieldHit(t testing.TB, h *harness, label string, index int) (gfx.Hit, bool) {
	t.Helper()
	hits := textFieldHitsByLabel(h, label)
	if len(hits) == 0 {
		return gfx.Hit{}, false
	}
	if index < 0 {
		return hits[len(hits)-1], true
	}
	if index >= len(hits) {
		t.Fatalf("hit index %d out of range for %q (%d hits)", index, label, len(hits))
	}
	return hits[index], true
}

// scrollRunConfigPaneToTextField scrolls the right pane of the Run/Debug Configurations dialog so
// that the matching RoleTextField hit (index < 0 selects the last match) sits inside the visible
// viewport above the dialog footer, returning the updated hit.
func scrollRunConfigPaneToTextField(t testing.TB, h *harness, label string, index int, busy bool) gfx.Hit {
	t.Helper()
	return scrollRunConfigPaneToHit(t, h, label, func() (gfx.Hit, bool) {
		return findRunConfigTextFieldHit(t, h, label, index)
	}, 0, busy)
}

func syntheticRunConfigShells(t *testing.T) []localshell.Choice {
	t.Helper()
	shellDir := t.TempDir()
	writeTreeFiles(t, shellDir, "zsh", "bash")
	shells := testTerminalShells()
	for i, shell := range shells {
		if !strings.HasPrefix(shell.Path, "wsl:") {
			shells[i].Path = filepath.Join(shellDir, shell.Name)
		}
	}
	return shells
}

// TestRunConfigFormDisabledInputsRejectEditsWhileSaving verifies that all text inputs in the
// built-in runProviderShell configuration form (exercising shared fields in
// `runconfig_form_view.go:401,412,421,484,487` and `runconfig_shell_view.go:148`) drop focus when
// becoming disabled, reject edits while SaveRunConfiguration is in flight, and restore editability
// after both save failure and save success (#1821 Item 1).
func TestRunConfigFormDisabledInputsRejectEditsWhileSaving(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"sub", "sub2", "tools"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "tools", "sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	kernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	if err := h.driver.Resize(1280, 960); err != nil {
		t.Fatal(err)
	}
	shells := syntheticRunConfigShells(t)
	h.app.listShells = func() []localshell.Choice { return slices.Clone(shells) }
	h.open(root)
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

	language := h.app.language()
	nameLabel, _ := runConfigFieldLabel(language, "name")
	textLabel, _ := runConfigFieldLabel(language, "text")
	scriptOptionsLabel, _ := runConfigFieldLabel(language, "scriptOptions")
	interpreterLabel, _ := runConfigFieldLabel(language, "interpreter")
	customInterpreterLabel := i18n.Shared(language, "desktop.runConfig.interpreterCustomField")
	workDirLabel, _ := runConfigFieldLabel(language, "workingDirectory")
	varNameLabel := i18n.Shared(language, "desktop.runConfig.variableName")
	varValueLabel := i18n.Shared(language, "desktop.runConfig.variableValue")
	varAddLabel := i18n.Shared(language, "desktop.runConfig.variableAdd")
	applyLabel := i18n.Shared(language, "desktop.runConfig.apply")
	okLabel := i18n.Shared(language, "desktop.runConfig.ok")

	typeFormField := func(label string, text string) {
		t.Helper()
		hit := scrollRunConfigPaneToTextField(t, h, label, -1, false)
		h.sendClick(center(hit.Bounds))
		if err := h.driver.Type(text); err != nil {
			t.Fatalf("typing %q into %q: %v", text, label, err)
		}
		awaitStateWithin(t, h, 10*time.Second, "form refresh after "+label, func() bool { return !f.refreshing })
		h.settle()
	}

	typeFormField(scriptOptionsLabel, "--flag")
	if *f.texts["workingDirectory"] != "." {
		t.Fatalf("initial workingDirectory = %q, want \".\"", *f.texts["workingDirectory"])
	}
	h.app.post(func(*App) { *f.texts["workingDirectory"] = "" })
	h.settle()
	typeFormField(workDirLabel, "sub")

	h.click(center(h.pageHit(interpreterLabel).Bounds))
	h.click(center(h.popupHit(i18n.Shared(language, "desktop.runConfig.interpreterCustom"))))
	h.settle()
	typeFormField(customInterpreterLabel, "tools/sh")

	h.clickNamed(varAddLabel)
	h.settle()
	typeFormField(varNameLabel, "MODE")
	typeFormField(varValueLabel, "dev")

	// Confirm all target form fields hold the expected idle values and are enabled.
	nameHits := textFieldHitsByLabel(h, nameLabel)
	if len(nameHits) != 2 || nameHits[0].Disabled || nameHits[1].Disabled {
		t.Fatalf("expected header Name and env var Name hits enabled, got %+v", nameHits)
	}
	if *f.texts["name"] != "Build Script" ||
		*f.texts["text"] != "echo hi\n" ||
		*f.texts["scriptOptions"] != "--flag" ||
		*f.texts["workingDirectory"] != "sub" ||
		*f.texts["interpreter"] != "tools/sh" ||
		len(f.environment) != 1 || f.environment[0].name != "MODE" || f.environment[0].value != "dev" {
		gotTexts := map[string]string{}
		for key, ptr := range f.texts {
			if ptr != nil {
				gotTexts[key] = *ptr
			}
		}
		var gotEnv []runConfigVariable
		for _, v := range f.environment {
			if v != nil {
				gotEnv = append(gotEnv, *v)
			}
		}
		t.Fatalf("unexpected form state before save: texts=%q env=%+v", gotTexts, gotEnv)
	}

	// Cycle 1: focus multiline TextArea (`text`), block SaveRunConfiguration with an error, and
	// confirm every input across `runconfig_form_view.go` & `runconfig_shell_view.go` rejects edits.
	textHit := scrollRunConfigPaneToTextField(t, h, textLabel, -1, false)
	h.sendClick(center(textHit.Bounds))
	h.settle()
	textFocusID := h.driver.Snapshot().Focused
	if textFocusID != textHit.ID {
		t.Fatalf("focused ID = %v, want %q field %v", textFocusID, textLabel, textHit.ID)
	}

	gate1 := newBlockingGate(t)
	kernel.setSaveFormErr(errors.New("save form blocked"))
	kernel.saveFormGate.Store(gate1)
	d := &p.runConfigs.dialog
	h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
	pumpBusyFrame(t, h)
	gate1.AwaitStarted(t, "SaveRunConfiguration")
	pumpBusyFrame(t, h)
	if !d.saving || !f.saving || f.ready() {
		t.Fatalf("form state while saving = dialogSaving:%v formSaving:%v ready:%v", d.saving, f.saving, f.ready())
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, textLabel, textFocusID, func() string { return *f.texts["text"] }, "echo hi\n")

	headerNameHit := scrollRunConfigPaneToTextField(t, h, nameLabel, 0, true)
	assertDisabledHitRejectsEdits(t, h, nameLabel+" (header)", headerNameHit, gfx.ID{}, func() string { return *f.texts["name"] }, "Build Script")

	for _, sibling := range []struct {
		label string
		read  func() string
		want  string
	}{
		{scriptOptionsLabel, func() string { return *f.texts["scriptOptions"] }, "--flag"},
		{customInterpreterLabel, func() string { return *f.texts["interpreter"] }, "tools/sh"},
		{workDirLabel, func() string { return *f.texts["workingDirectory"] }, "sub"},
		{varNameLabel, func() string { return f.environment[0].name }, "MODE"},
		{varValueLabel, func() string { return f.environment[0].value }, "dev"},
	} {
		hit := scrollRunConfigPaneToTextField(t, h, sibling.label, -1, true)
		assertDisabledHitRejectsEdits(t, h, sibling.label, hit, gfx.ID{}, sibling.read, sibling.want)
	}

	for _, btnLabel := range []string{applyLabel, okLabel} {
		btnHit := h.pageHit(btnLabel)
		if !btnHit.Disabled {
			t.Fatalf("%q button disabled = false while saving, want true", btnLabel)
		}
		h.sendClick(center(btnHit.Bounds))
	}
	pumpBusyFrame(t, h)
	if got := kernel.saveFormCalls.Load(); got != 1 {
		t.Fatalf("SaveRunConfiguration calls while busy = %d, want 1", got)
	}

	// Release Cycle 1 with error and confirm all fields recover and accept typing.
	kernel.saveFormGate.Store(nil)
	gate1.Release()
	awaitStateWithin(t, h, 10*time.Second, "failed SaveRunConfiguration settled", func() bool {
		return !d.saving && !f.saving
	})
	if f.failure == "" {
		t.Fatalf("expected non-empty form failure after failed save, got empty (errors=%v, dialogFailure=%q)", f.errors, d.failure)
	}
	h.settle()

	typeFormField(textLabel, "echo 2\n")
	typeFormField(scriptOptionsLabel, " -v")
	typeFormField(workDirLabel, "2")
	typeFormField(varNameLabel, "_1")
	typeFormField(varValueLabel, "2")
	headerNameHit = scrollRunConfigPaneToTextField(t, h, nameLabel, 0, false)
	h.sendClick(center(headerNameHit.Bounds))
	if err := h.driver.Type(" v2"); err != nil {
		t.Fatalf("typing header name after recovery: %v", err)
	}
	awaitStateWithin(t, h, 10*time.Second, "header name refresh after recovery", func() bool { return !f.refreshing })
	h.settle()

	if *f.texts["name"] != "Build Script v2" ||
		*f.texts["text"] != "echo hi\necho 2\n" ||
		*f.texts["scriptOptions"] != "--flag -v" ||
		*f.texts["workingDirectory"] != "sub2" ||
		f.environment[0].name != "MODE_1" ||
		f.environment[0].value != "dev2" {
		t.Fatalf("recovered form values mismatch: texts=%v env=%+v", f.texts, f.environment)
	}

	// Cycle 2: focus custom interpreter TextField (`runconfig_shell_view.go:148`), succeed on
	// SaveRunConfiguration, and confirm focused->disabled transition and post-save recovery.
	customHit := scrollRunConfigPaneToTextField(t, h, customInterpreterLabel, -1, false)
	h.sendClick(center(customHit.Bounds))
	h.settle()
	customFocusID := h.driver.Snapshot().Focused
	if customFocusID != customHit.ID {
		t.Fatalf("focused ID = %v, want %q field %v", customFocusID, customInterpreterLabel, customHit.ID)
	}

	gate2 := newBlockingGate(t)
	kernel.setSaveFormErr(nil)
	kernel.saveFormGate.Store(gate2)
	h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
	pumpBusyFrame(t, h)
	gate2.AwaitStarted(t, "SaveRunConfiguration cycle 2")
	pumpBusyFrame(t, h)
	if !d.saving || !f.saving || f.ready() {
		t.Fatalf("form state in cycle 2 = dialogSaving:%v formSaving:%v ready:%v", d.saving, f.saving, f.ready())
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, customInterpreterLabel, customFocusID, func() string { return *f.texts["interpreter"] }, "tools/sh")

	kernel.saveFormGate.Store(nil)
	gate2.Release()
	awaitStateWithin(t, h, 10*time.Second, "successful SaveRunConfiguration settled", func() bool {
		return !d.saving && !f.saving && !p.runConfigs.loading
	})
	if f.failure != "" || len(f.errors) != 0 || d.failure != "" || f.dirty {
		t.Fatalf("unexpected state after successful save: f.failure=%q f.errors=%v d.failure=%q f.dirty=%v", f.failure, f.errors, d.failure, f.dirty)
	}
	h.settle()

	savedCustom := scrollRunConfigPaneToTextField(t, h, customInterpreterLabel, -1, false)
	if savedCustom.Disabled {
		t.Fatal("custom interpreter field stayed disabled after Apply succeeded")
	}
	h.sendClick(center(savedCustom.Bounds))
	if err := h.driver.Type(" -x"); err != nil {
		t.Fatalf("typing custom interpreter after successful Apply: %v", err)
	}
	awaitStateWithin(t, h, 10*time.Second, "post-save custom interpreter edit", func() bool { return !f.refreshing })
	h.settle()
	if *f.texts["interpreter"] != "tools/sh -x" {
		t.Fatalf("custom interpreter after post-save edit = %q, want %q", *f.texts["interpreter"], "tools/sh -x")
	}
}

func openRunConfigEditorTestHarness(t *testing.T, kernel *blockingRunConfigFormAndEditorKernel, theme, lang string, driverFactory func(app.Config) (*app.Driver, func(), error)) (*harness, *project, string) {
	t.Helper()
	prefs, pluginRoot, root := treeOptionsWorkspace(t, treeOptionsPathOverrideManifest, theme)
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: lang, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "app", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	var h *harness
	opts := Options{
		Kernel:       kernel,
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        prefs,
		Languages:    []string{lang},
	}
	if driverFactory != nil {
		h = newHarnessWithDriver(t, opts, driverFactory)
	} else {
		h = newHarnessWithOptions(t, opts)
	}
	p := showTreeOptionsProject(t, h, root)
	awaitStateWithin(t, h, 10*time.Second, "provider run configuration listed", func() bool {
		return !p.runConfigs.loading && len(p.runConfigs.list) == 1
	})
	configID := p.runConfigs.list[0].ID

	rawProviderOpts, err := json.Marshal(core.ProviderRunOptionsSnapshot{
		RuntimeArguments: []string{"-Dmode=test"},
		Entrypoint:       "com.example.Main",
		Options:          map[string]json.RawMessage{},
		Tools: map[string]map[string]string{
			"dev.lithe.test.tree-options:tool": {"home": "/opt/test-tool"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := h.app.saveRunConfigOptions(ctx, core.RunOptionsEdit{
		Root:               root,
		Scope:              "local",
		ConfigurationID:    configID,
		WorkingDirectory:   "app",
		Arguments:          "--port 8080",
		Environment:        map[string]string{"MODE": "dev"},
		ProviderRunOptions: rawProviderOpts,
	}); err != nil {
		t.Fatalf("seed provider run options: %v", err)
	}
	since := p.runConfigs.generation
	h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
	awaitRunConfigsAfter(t, h, p, since)
	cfg := p.runConfigs.configuration(configID)
	if cfg == nil || len(cfg.Args) != 2 || cfg.Cwd != "app" {
		t.Fatalf("seeded provider configuration = %+v", cfg)
	}
	return h, p, configID
}

// TestRunConfigEditorDisabledInputsRejectEditsWhileLoadingAndSaving verifies that all editable and
// implicit inputs in `drawRunConfigEditorPane` (`runconfig_view.go:308-318,334-335,397,401`) reject
// edits while loading (`e.loading`), when un-overridden (`!field.override`), and while saving
// (`e.saving`), drop focus cleanly on focused->disabled transitions, and recover after both failed
// and successful saves (#1821 Item 1).
func TestRunConfigEditorDisabledInputsRejectEditsWhileLoadingAndSaving(t *testing.T) {
	kernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h, p, configID := openRunConfigEditorTestHarness(t, kernel, "dark", "en-US", nil)
	if err := h.driver.Resize(1280, 960); err != nil {
		t.Fatal(err)
	}
	language := h.app.language()
	argsLabel := i18n.Shared(language, "desktop.runConfig.arguments")
	dirLabel := i18n.Shared(language, "desktop.runConfig.workingDirectory")
	envLabel := i18n.Shared(language, "desktop.runConfig.environment")
	runtimeArgsLabel := i18n.Shared(language, "desktop.runConfig.runtimeArguments")
	entrypointLabel := i18n.Shared(language, "desktop.runConfig.entrypoint")
	toolLabel := i18n.SharedFormat(language, "desktop.runConfig.toolPath", map[string]string{
		"arg1": "dev.lithe.test.tree-options:tool",
		"arg2": "home",
	})
	settingsFileLabel := "User settings file"
	overrideLabel := i18n.Shared(language, "desktop.build.optionOverride")
	applyLabel := i18n.Shared(language, "desktop.runConfig.apply")
	okLabel := i18n.Shared(language, "desktop.runConfig.ok")

	// Phase A: block RunArgumentText while opening so e.loading == true and !e.ready().
	argGate := newBlockingGate(t)
	kernel.argTextGate.Store(argGate)
	d := &p.runConfigs.dialog
	h.app.post(func(a *App) { a.openRunConfigDialog(p, configID) })
	pumpBusyFrame(t, h)
	argGate.AwaitStarted(t, "RunArgumentText")
	pumpBusyFrame(t, h)

	draft := d.drafts[configID]
	if draft == nil || draft.editor == nil || !draft.editor.loading || draft.editor.ready() {
		t.Fatalf("editor state while loading = %+v", draft)
	}
	e := draft.editor

	for _, item := range []struct {
		label string
		read  func() string
		want  string
	}{
		{argsLabel, func() string { return e.arguments }, ""},
		{dirLabel, func() string { return e.directory }, "app"},
		{envLabel, func() string { return e.environment }, "MODE=dev"},
		{runtimeArgsLabel, func() string { return e.runtimeArguments }, "-Dmode=test"},
		{entrypointLabel, func() string { return e.entrypoint }, "com.example.Main"},
		{toolLabel, func() string { return e.tools[0].path }, "/opt/test-tool"},
		{settingsFileLabel, func() string { return e.optionFields[0].text }, ""},
	} {
		scrollRunConfigPaneToTextField(t, h, item.label, -1, true)
		assertClickedDisabledInputRejectsEdits(t, h, item.label, item.read, item.want)
	}

	// Finish loading and verify resolved option implicit value.
	kernel.argTextGate.Store(nil)
	argGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "editor resolved", func() bool {
		return e.ready() && len(e.optionFields) >= 1 && e.optionFields[0].implicit != ""
	})
	h.settle()

	var settingsOpt *runOptionField
	for i := range e.optionFields {
		if e.optionFields[i].id == "settingsFile" {
			settingsOpt = &e.optionFields[i]
			break
		}
	}
	if settingsOpt == nil || settingsOpt.override || settingsOpt.implicit != "/home/me/.fixture/settings.xml" {
		t.Fatalf("settingsFile option = %+v", settingsOpt)
	}

	// Phase B: un-overridden implicit field (`runconfig_view.go:397`, Disabled(true)) rejects edits,
	// then checking Override unlocks `runconfig_view.go:401` (`value`).
	scrollRunConfigPaneToTextField(t, h, settingsFileLabel, -1, false)
	assertClickedDisabledInputRejectsEdits(t, h, settingsFileLabel, func() string { return settingsOpt.text }, "")

	h.clickNamed(overrideLabel)
	h.settle()
	if !settingsOpt.override || settingsOpt.text != settingsOpt.implicit {
		t.Fatalf("after Override click = override:%v text:%q, want true %q", settingsOpt.override, settingsOpt.text, settingsOpt.implicit)
	}
	optHit := scrollRunConfigPaneToTextField(t, h, settingsFileLabel, -1, false)
	if optHit.Disabled {
		t.Fatal("overridden option field stayed disabled")
	}
	h.sendClick(center(optHit.Bounds))
	if err := h.driver.Type(".custom"); err != nil {
		t.Fatalf("typing overridden option path: %v", err)
	}
	h.settle()
	wantOptText := settingsOpt.implicit + ".custom"
	if settingsOpt.text != wantOptText {
		t.Fatalf("overridden option text = %q, want %q", settingsOpt.text, wantOptText)
	}

	// Phase C: focus `environment` TextArea, block UpdateRunConfigurationOptions with error, verify
	// focused->disabled focus drop and all editor inputs disabled during e.saving.
	envHit := scrollRunConfigPaneToTextField(t, h, envLabel, -1, false)
	h.sendClick(center(envHit.Bounds))
	h.settle()
	envFocusID := h.driver.Snapshot().Focused
	if envFocusID != envHit.ID {
		t.Fatalf("focused ID = %v, want %q field %v", envFocusID, envLabel, envHit.ID)
	}

	optGate1 := newBlockingGate(t)
	beforeSaveCalls := kernel.updateOptCalls.Load()
	kernel.setUpdateOptErr(errors.New("update options blocked"))
	kernel.updateOptGate.Store(optGate1)
	h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
	pumpBusyFrame(t, h)
	optGate1.AwaitStarted(t, "UpdateRunConfigurationOptions")
	pumpBusyFrame(t, h)
	if !d.saving || !e.saving || e.ready() {
		t.Fatalf("editor state while saving = dialogSaving:%v editorSaving:%v ready:%v", d.saving, e.saving, e.ready())
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, envLabel, envFocusID, func() string { return e.environment }, "MODE=dev")

	for _, item := range []struct {
		label string
		read  func() string
		want  string
	}{
		{argsLabel, func() string { return e.arguments }, "--port 8080"},
		{dirLabel, func() string { return e.directory }, "app"},
		{runtimeArgsLabel, func() string { return e.runtimeArguments }, "-Dmode=test"},
		{entrypointLabel, func() string { return e.entrypoint }, "com.example.Main"},
		{toolLabel, func() string { return e.tools[0].path }, "/opt/test-tool"},
		{settingsFileLabel, func() string { return settingsOpt.text }, wantOptText},
	} {
		scrollRunConfigPaneToTextField(t, h, item.label, -1, true)
		assertClickedDisabledInputRejectsEdits(t, h, item.label, item.read, item.want)
	}

	for _, btnLabel := range []string{applyLabel, okLabel} {
		btnHit := h.pageHit(btnLabel)
		if !btnHit.Disabled {
			t.Fatalf("%q button disabled = false while saving, want true", btnLabel)
		}
		h.sendClick(center(btnHit.Bounds))
	}
	pumpBusyFrame(t, h)
	if got := kernel.updateOptCalls.Load(); got != beforeSaveCalls+1 {
		t.Fatalf("UpdateRunConfigurationOptions calls while busy = %d, want %d", got, beforeSaveCalls+1)
	}

	// Release Phase C with error and confirm all fields recover and accept edits.
	kernel.updateOptGate.Store(nil)
	optGate1.Release()
	awaitStateWithin(t, h, 10*time.Second, "failed UpdateRunConfigurationOptions settled", func() bool {
		return !d.saving && !e.saving && e.failure != ""
	})
	h.settle()

	typeEditorField := func(label, suffix string) {
		t.Helper()
		hit := scrollRunConfigPaneToTextField(t, h, label, -1, false)
		if hit.Disabled {
			t.Fatalf("%q stayed disabled after failed save", label)
		}
		h.sendClick(center(hit.Bounds))
		if err := h.driver.Type(suffix); err != nil {
			t.Fatalf("typing %q into %q after recovery: %v", suffix, label, err)
		}
		h.settle()
	}

	typeEditorField(argsLabel, " --v")
	typeEditorField(dirLabel, "/sub")
	typeEditorField(envLabel, "\nLOG=1")
	typeEditorField(runtimeArgsLabel, "\n-Xmx1g")
	typeEditorField(entrypointLabel, "2")
	typeEditorField(toolLabel, "/bin")
	typeEditorField(settingsFileLabel, ".bak")

	if e.arguments != "--port 8080 --v" ||
		e.directory != "app/sub" ||
		e.environment != "MODE=dev\nLOG=1" ||
		e.runtimeArguments != "-Dmode=test\n-Xmx1g" ||
		e.entrypoint != "com.example.Main2" ||
		e.tools[0].path != "/opt/test-tool/bin" ||
		settingsOpt.text != wantOptText+".bak" {
		t.Fatalf("recovered editor values mismatch: %+v opt=%q", *e, settingsOpt.text)
	}

	// Phase D: focus `arguments` TextField, succeed on UpdateRunConfigurationOptions, and verify
	// focused->disabled transition and post-save recovery.
	argsHit := scrollRunConfigPaneToTextField(t, h, argsLabel, -1, false)
	h.sendClick(center(argsHit.Bounds))
	h.settle()
	argsFocusID := h.driver.Snapshot().Focused
	if argsFocusID != argsHit.ID {
		t.Fatalf("focused ID = %v, want %q field %v", argsFocusID, argsLabel, argsHit.ID)
	}

	optGate2 := newBlockingGate(t)
	kernel.setUpdateOptErr(nil)
	kernel.updateOptGate.Store(optGate2)
	h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
	pumpBusyFrame(t, h)
	optGate2.AwaitStarted(t, "UpdateRunConfigurationOptions cycle 2")
	pumpBusyFrame(t, h)
	if !d.saving || !e.saving || e.ready() {
		t.Fatalf("editor state in phase D = dialogSaving:%v editorSaving:%v ready:%v", d.saving, e.saving, e.ready())
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, argsLabel, argsFocusID, func() string { return e.arguments }, "--port 8080 --v")

	kernel.updateOptGate.Store(nil)
	optGate2.Release()
	awaitStateWithin(t, h, 10*time.Second, "successful UpdateRunConfigurationOptions settled", func() bool {
		return !d.saving && !e.saving && !p.runConfigs.loading && e.failure == "" && !e.dirty()
	})
	h.settle()

	savedArgsHit := scrollRunConfigPaneToTextField(t, h, argsLabel, -1, false)
	if savedArgsHit.Disabled {
		t.Fatal("arguments field stayed disabled after Apply succeeded")
	}
	h.sendClick(center(savedArgsHit.Bounds))
	if err := h.driver.Type(" --next"); err != nil {
		t.Fatalf("typing arguments after successful Apply: %v", err)
	}
	h.settle()
	if e.arguments != "--port 8080 --v --next" {
		t.Fatalf("arguments after post-save edit = %q, want %q", e.arguments, "--port 8080 --v --next")
	}
}

// TestRunConfigEditorDisabledInputsRejectEditsWhileDialogSavingOtherTask verifies that
// drawRunConfigEditorPane disables all fields, selectors, option overrides, and Before Launch
// actions whenever d.saving is true even while e.saving is false: both before saveRunConfigEditor
// starts (while an earlier draft saves) and after saveRunConfigEditor finishes (while later dialog
// tasks like ArrangeRunConfigurations run), as well as when ArrangeRunConfigurations runs on a
// clean provider editor (#2949).
func TestRunConfigEditorDisabledInputsRejectEditsWhileDialogSavingOtherTask(t *testing.T) {
	kernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h, p, configID := openRunConfigEditorTestHarness(t, kernel, "dark", "en-US", nil)
	shells := syntheticRunConfigShells(t)
	h.app.listShells = func() []localshell.Choice { return slices.Clone(shells) }
	if err := h.driver.Resize(1280, 960); err != nil {
		t.Fatal(err)
	}

	language := h.app.language()
	argsLabel := i18n.Shared(language, "desktop.runConfig.arguments")
	dirLabel := i18n.Shared(language, "desktop.runConfig.workingDirectory")
	envLabel := i18n.Shared(language, "desktop.runConfig.environment")
	runtimeArgsLabel := i18n.Shared(language, "desktop.runConfig.runtimeArguments")
	entrypointLabel := i18n.Shared(language, "desktop.runConfig.entrypoint")
	toolLabel := i18n.SharedFormat(language, "desktop.runConfig.toolPath", map[string]string{
		"arg1": "dev.lithe.test.tree-options:tool",
		"arg2": "home",
	})
	settingsFileLabel := "User settings file"
	overrideLabel := i18n.Shared(language, "desktop.build.optionOverride")
	scopeLabel := i18n.Shared(language, "desktop.runConfig.scope")
	beforeLaunchAddLabel := i18n.Shared(language, "desktop.runConfig.beforeLaunchAdd")
	applyLabel := i18n.Shared(language, "desktop.runConfig.apply")
	okLabel := i18n.Shared(language, "desktop.runConfig.ok")

	d := &p.runConfigs.dialog
	h.app.post(func(a *App) { a.openRunConfigDialog(p, configID) })
	var e *runConfigEditor
	awaitStateWithin(t, h, 10*time.Second, "provider editor and configuration types settled", func() bool {
		draft := d.drafts[configID]
		if draft == nil || draft.editor == nil {
			return false
		}
		e = draft.editor
		return e.ready() && len(e.optionFields) >= 1 && e.optionFields[0].implicit != "" && e.beforeLaunch != nil && p.runConfigs.types != nil
	})
	h.settle()

	var settingsOpt *runOptionField
	for i := range e.optionFields {
		if e.optionFields[i].id == "settingsFile" {
			settingsOpt = &e.optionFields[i]
			break
		}
	}
	if settingsOpt == nil {
		t.Fatal("missing settingsFile option field")
	}

	// Enable Override so both Override and User settings file are editable and e is dirty.
	scrollRunConfigPaneToHit(t, h, overrideLabel, func() (gfx.Hit, bool) { return h.findPageHit(overrideLabel) }, 220, false)
	h.clickNamed(overrideLabel)
	h.settle()
	wantOptText := settingsOpt.implicit
	if !settingsOpt.override || settingsOpt.text != wantOptText || !e.dirty() {
		t.Fatalf("after Override click = override:%v text:%q dirty:%v", settingsOpt.override, settingsOpt.text, e.dirty())
	}

	// Add a dirty built-in shell draft inside the same open dialog; built-in kinds sort earlier
	// than build providers, so SaveRunConfiguration runs before saveRunConfigEditor.
	h.app.post(func(a *App) { a.addRunConfigDraft(p, builtInKind(runProviderShell), nil) })
	var f *runConfigForm
	awaitStateWithin(t, h, 10*time.Second, "added shell form ready", func() bool {
		if draft := d.drafts[d.selected]; d.open && draft != nil && draft.form != nil {
			f = draft.form
		}
		return f != nil && f.ready()
	})
	fillScriptText(t, h, p, f, "Build Script", "echo hi\n")
	awaitStateWithin(t, h, 10*time.Second, "shell form settled", func() bool {
		return !f.refreshing && f.ready() && len(h.app.term.shells.list) == len(shells)
	})

	// Switch back to the build-provider editor and mark sort order dirty so ArrangeRunConfigurations
	// runs after saveRunConfigEditor finishes.
	h.app.post(func(a *App) {
		a.selectRunConfigDraft(p, configID)
		p.toggleRunConfigDialogSort()
	})
	h.settle()
	if d.selected != configID || !d.rearranged || !e.dirty() {
		t.Fatalf("pre-apply dialog state = selected:%q rearranged:%v e.dirty:%v", d.selected, d.rearranged, e.dirty())
	}

	argsHit := scrollRunConfigPaneToTextField(t, h, argsLabel, -1, false)
	h.sendClick(center(argsHit.Bounds))
	h.settle()
	argsFocusID := h.driver.Snapshot().Focused
	if argsFocusID != argsHit.ID {
		t.Fatalf("focused ID = %v, want %q field %v", argsFocusID, argsLabel, argsHit.ID)
	}

	assertEditorNonTextControlsDisabled := func(phase string, busy bool) {
		t.Helper()
		overrideHit := scrollRunConfigPaneToHit(t, h, overrideLabel, func() (gfx.Hit, bool) { return h.findPageHit(overrideLabel) }, 220, busy)
		if !overrideHit.Disabled {
			t.Fatalf("%s: %q checkbox disabled = false while d.saving, want true", phase, overrideLabel)
		}
		h.sendClick(center(overrideHit.Bounds))
		pumpBusyFrame(t, h)
		if !settingsOpt.override {
			t.Fatalf("%s: clicking disabled %q flipped override to false", phase, overrideLabel)
		}

		scopeHit := scrollRunConfigPaneToHit(t, h, scopeLabel, func() (gfx.Hit, bool) { return h.findPageHit(scopeLabel) }, 220, busy)
		if !scopeHit.Disabled {
			t.Fatalf("%s: %q select disabled = false while d.saving, want true", phase, scopeLabel)
		}

		beforeAddHit := scrollRunConfigPaneToHit(t, h, beforeLaunchAddLabel, func() (gfx.Hit, bool) { return h.findPageHit(beforeLaunchAddLabel) }, 220, busy)
		if !beforeAddHit.Disabled {
			t.Fatalf("%s: %q button disabled = false while d.saving, want true", phase, beforeLaunchAddLabel)
		}
		h.sendClick(center(beforeAddHit.Bounds))
		pumpBusyFrame(t, h)
		if e.beforeLaunch.menu || e.beforeLaunch.choose {
			t.Fatalf("%s: clicking disabled %q opened menu/chooser", phase, beforeLaunchAddLabel)
		}
	}

	assertEditorInputsDisabled := func(phase string, priorArgsFocus gfx.ID) {
		t.Helper()
		scrollRunConfigPaneToHit(t, h, argsLabel, func() (gfx.Hit, bool) { return findRunConfigTextFieldHit(t, h, argsLabel, -1) }, -220, true)
		if priorArgsFocus.IsZero() {
			assertClickedDisabledInputRejectsEdits(t, h, argsLabel, func() string { return e.arguments }, "--port 8080")
		} else {
			assertFocusedInputDisabledAndRejectsEdits(t, h, argsLabel, priorArgsFocus, func() string { return e.arguments }, "--port 8080")
		}
		for _, item := range []struct {
			label string
			read  func() string
			want  string
		}{
			{dirLabel, func() string { return e.directory }, "app"},
			{envLabel, func() string { return e.environment }, "MODE=dev"},
			{runtimeArgsLabel, func() string { return e.runtimeArguments }, "-Dmode=test"},
			{entrypointLabel, func() string { return e.entrypoint }, "com.example.Main"},
			{toolLabel, func() string { return e.tools[0].path }, "/opt/test-tool"},
			{settingsFileLabel, func() string { return settingsOpt.text }, wantOptText},
		} {
			scrollRunConfigPaneToHit(t, h, item.label, func() (gfx.Hit, bool) { return findRunConfigTextFieldHit(t, h, item.label, -1) }, 220, true)
			assertClickedDisabledInputRejectsEdits(t, h, item.label, item.read, item.want)
		}
		assertEditorNonTextControlsDisabled(phase, true)
	}

	// Window 1: preceding shell form save is running (d.saving == true && !e.saving && e.ready()).
	saveFormGate := newBlockingGate(t)
	arrangeGate1 := newBlockingGate(t)
	kernel.setArrangeErr(errors.New("arrange blocked"))
	kernel.saveFormGate.Store(saveFormGate)
	defer kernel.saveFormGate.Store(nil)
	kernel.arrangeGate.Store(arrangeGate1)
	defer kernel.arrangeGate.Store(nil)

	h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
	pumpBusyFrame(t, h)
	saveFormGate.AwaitStarted(t, "SaveRunConfiguration")
	pumpBusyFrame(t, h)
	if !d.saving || e.saving || !e.ready() || d.selected != configID {
		t.Fatalf("window 1 state = d.saving:%v e.saving:%v e.ready:%v selected:%q", d.saving, e.saving, e.ready(), d.selected)
	}
	assertEditorInputsDisabled("window-1-shell-saving", argsFocusID)

	// Window 2: release SaveRunConfiguration; pump UI turns so saveRunConfigForm and
	// saveRunConfigEditor callbacks advance the dialog save chain to ArrangeRunConfigurations
	// (d.saving == true && !e.saving && e.ready()).
	kernel.saveFormGate.Store(nil)
	saveFormGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "ArrangeRunConfigurations started", func() bool {
		select {
		case <-arrangeGate1.started:
			return true
		default:
			return !d.saving
		}
	})
	pumpBusyFrame(t, h)
	if !d.saving || e.saving || !e.ready() || d.selected != configID || kernel.updateOptCalls.Load() < 1 {
		t.Fatalf("window 2 state = d.saving:%v e.saving:%v e.ready:%v selected:%q updateCalls:%d d.failure:%q e.failure:%q f.failure:%q f.errors:%v",
			d.saving, e.saving, e.ready(), d.selected, kernel.updateOptCalls.Load(), d.failure, e.failure, f.failure, f.errors)
	}
	assertEditorInputsDisabled("window-2-arrange-saving", gfx.ID{})

	for _, btnLabel := range []string{applyLabel, okLabel} {
		btnHit := h.pageHit(btnLabel)
		if !btnHit.Disabled {
			t.Fatalf("%q button disabled = false while saving, want true", btnLabel)
		}
		h.sendClick(center(btnHit.Bounds))
	}
	pumpBusyFrame(t, h)
	if got := kernel.arrangeCalls.Load(); got != 1 {
		t.Fatalf("ArrangeRunConfigurations calls while busy = %d, want 1", got)
	}

	// Release ArrangeRunConfigurations with failure and verify all editor controls recover.
	kernel.arrangeGate.Store(nil)
	arrangeGate1.Release()
	awaitStateWithin(t, h, 10*time.Second, "failed ArrangeRunConfigurations settled", func() bool {
		return !d.saving && !e.saving && !p.runConfigs.loading && d.failure != ""
	})
	h.settle()

	for _, label := range []string{beforeLaunchAddLabel, scopeLabel, overrideLabel} {
		hit := scrollRunConfigPaneToHit(t, h, label, func() (gfx.Hit, bool) { return h.findPageHit(label) }, -220, false)
		if hit.Disabled {
			t.Fatalf("%q remained disabled after arrange failed", label)
		}
	}
	dirHit := scrollRunConfigPaneToHit(t, h, dirLabel, func() (gfx.Hit, bool) { return findRunConfigTextFieldHit(t, h, dirLabel, -1) }, -220, false)
	if dirHit.Disabled {
		t.Fatalf("%q remained disabled after arrange failed", dirLabel)
	}
	h.sendClick(center(dirHit.Bounds))
	if err := h.driver.Type("x"); err != nil {
		t.Fatalf("typing directory after failed arrange: %v", err)
	}
	h.settle()
	if e.directory != "appx" {
		t.Fatalf("directory after failure recovery typing = %q, want %q", e.directory, "appx")
	}
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatalf("restoring directory with backspace: %v", err)
	}
	h.settle()
	if e.directory != "app" || e.dirty() {
		t.Fatalf("after backspace directory=%q e.dirty=%v, want \"app\" false", e.directory, e.dirty())
	}

	// Window 3: focus directory on the clean editor and trigger ArrangeRunConfigurations again so
	// d.saving drops focus without e.saving ever becoming true, then succeed and verify recovery.
	dirFocusID := h.driver.Snapshot().Focused
	if dirFocusID != dirHit.ID {
		t.Fatalf("focused ID = %v, want %q field %v", dirFocusID, dirLabel, dirHit.ID)
	}
	arrangeGate2 := newBlockingGate(t)
	kernel.setArrangeErr(nil)
	kernel.arrangeGate.Store(arrangeGate2)
	beforeUpdateCalls := kernel.updateOptCalls.Load()

	h.app.post(func(a *App) { a.applyRunConfigDialog(p, runConfigDialogApply) })
	pumpBusyFrame(t, h)
	arrangeGate2.AwaitStarted(t, "ArrangeRunConfigurations cycle 2")
	pumpBusyFrame(t, h)
	if !d.saving || e.saving || !e.ready() || kernel.updateOptCalls.Load() != beforeUpdateCalls {
		t.Fatalf("window 3 state = d.saving:%v e.saving:%v e.ready:%v updateCalls:%d/%d",
			d.saving, e.saving, e.ready(), kernel.updateOptCalls.Load(), beforeUpdateCalls)
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, dirLabel, dirFocusID, func() string { return e.directory }, "app")

	kernel.arrangeGate.Store(nil)
	arrangeGate2.Release()
	awaitStateWithin(t, h, 10*time.Second, "successful ArrangeRunConfigurations settled", func() bool {
		return !d.saving && !e.saving && !p.runConfigs.loading && d.failure == "" && !d.rearranged
	})
	h.settle()

	savedDirHit := scrollRunConfigPaneToTextField(t, h, dirLabel, -1, false)
	if savedDirHit.Disabled {
		t.Fatal("directory field stayed disabled after ArrangeRunConfigurations succeeded")
	}
	h.sendClick(center(savedDirHit.Bounds))
	if err := h.driver.Type("/sub"); err != nil {
		t.Fatalf("typing directory after successful Apply: %v", err)
	}
	h.settle()
	if e.directory != "app/sub" {
		t.Fatalf("directory after post-arrange edit = %q, want %q", e.directory, "app/sub")
	}
}
