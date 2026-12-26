package settingswindow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

func shortcutImportFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "keybindings.json")
	if err := os.WriteFile(path, []byte(`[{"command":"workbench.action.gotoLine","key":"ctrl+alt+g"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func importWindow(t *testing.T) (*window, *[]core.KeymapSchemeResult) {
	t.Helper()
	var saved []core.KeymapSchemeResult
	w := newWindow(NewController(Options{SetKeymapSchemes: func(value core.KeymapSchemeResult) { saved = append(saved, value) }}), Values{Language: "en"})
	w.sess.page = pageKeymap
	// Normalize through the same read-only reducer used by opening the Keymap page.
	if !w.reduceScheme(core.KeymapSchemeRequest{}) {
		t.Fatal(w.scheme.failure)
	}
	w.openKeymapImport()
	return w, &saved
}
func importPreview(t *testing.T, w *window, path string) keymapImportResult {
	t.Helper()
	state, current := w.keymapImportInputs()
	work := &keymapImportWork{Path: path, Format: "vscode", State: state, Current: current}
	result, err := runKeymapImport(t.Context(), work)
	if err != nil {
		t.Fatal(err)
	}
	w.keyImport.request = work
	w.finishKeymapImport(result, nil)
	return result
}
func TestBuiltinKeymapImportCreatesIndependentSchemeOnlyAfterConfirmation(t *testing.T) {
	w, saved := importWindow(t)
	original := w.sess.values.KeymapSchemes
	preview := importPreview(t, w, shortcutImportFile(t))
	if len(*saved) != 0 || !reflect.DeepEqual(w.sess.values.KeymapSchemes, original) {
		t.Fatal("preview wrote settings")
	}
	state, current := w.keymapImportInputs()
	work := &keymapImportWork{Format: "vscode", Name: "Imported keys", Snapshot: preview.Snapshot, State: state, Current: current, Apply: true}
	result, err := runKeymapImport(t.Context(), work)
	if err != nil {
		t.Fatal(err)
	}
	if len(*saved) != 0 {
		t.Fatal("background work published before baseline check")
	}
	w.keyImport.request = work
	w.finishKeymapImport(result, nil)
	if len(*saved) != 1 || len(w.sess.values.KeymapSchemes.Schemes) != 4 || w.sess.values.KeymapSchemes.Active == "default" {
		t.Fatalf("scheme not published: %+v", w.sess.values.KeymapSchemes)
	}
	if !reflect.DeepEqual(w.sess.values.Keymap[shortcuts.GoToLine], []string{"ctrl+alt+g"}) {
		t.Fatal("keys not applied")
	}
	if !w.reduceScheme(core.KeymapSchemeRequest{Operation: "select", ID: "default"}) || len(w.sess.values.Keymap) != 0 {
		t.Fatal("original scheme changed")
	}
}
func TestBuiltinKeymapImportCancelAndStaleResultNeverPublish(t *testing.T) {
	for _, mode := range []string{"cancel", "changed"} {
		t.Run(mode, func(t *testing.T) {
			w, saved := importWindow(t)
			preview := importPreview(t, w, shortcutImportFile(t))
			state, current := w.keymapImportInputs()
			work := &keymapImportWork{Format: "vscode", Name: "Imported keys", Snapshot: preview.Snapshot, State: state, Current: current, Apply: true}
			result, err := runKeymapImport(t.Context(), work)
			if err != nil {
				t.Fatal(err)
			}
			w.keyImport.request = work
			if mode == "cancel" {
				w.keyImport.open = false
			} else {
				w.sess.values.Keymap = shortcuts.Overrides{shortcuts.GoToLine: []string{"alt+g"}}
			}
			w.finishKeymapImport(result, nil)
			if len(*saved) != 0 || len(w.sess.values.KeymapSchemes.Schemes) != 3 {
				t.Fatal("stale/canceled result published")
			}
			if mode == "changed" && !errors.Is(w.keyImport.failure, errKeymapImportStale) {
				t.Fatal("missing stale diagnostic")
			}
		})
	}
}
func TestBuiltinKeymapImportRejectsEditedSourceAndDuplicateNamesWithoutPartialScheme(t *testing.T) {
	w, saved := importWindow(t)
	path := shortcutImportFile(t)
	preview := importPreview(t, w, path)
	state, current := w.keymapImportInputs()
	work := &keymapImportWork{Format: "vscode", Name: "Copy", Snapshot: preview.Snapshot, State: state, Current: current, Apply: true}
	if err := os.WriteFile(path, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runKeymapImport(t.Context(), work); !errors.Is(err, keymapimport.ErrChanged) {
		t.Fatalf("stale source allowed: %v", err)
	}
	preview = importPreview(t, w, shortcutImportFile(t))
	// Existing user name participates in the same scheme reducer validation.
	state.Schemes = append(state.Schemes, core.KeymapScheme{ID: "existing", Name: "Copy", Bindings: map[string][]string{}})
	work.Snapshot, work.State = preview.Snapshot, state
	if _, err := runKeymapImport(t.Context(), work); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if len(*saved) != 0 || len(w.sess.values.KeymapSchemes.Schemes) != 3 {
		t.Fatal("failure partially published")
	}
}
func TestBuiltinKeymapImportVivaPreviewAndCancel(t *testing.T) {
	w, saved := importWindow(t)
	importPreview(t, w, shortcutImportFile(t))
	w.keyImport.name.SetText("Imported keys")
	d := openWindow(t, w)
	d.pump()
	if !d.has(i18n.Shared(i18n.English, "desktop.keymapImport.apply")) || !d.text(w.keymapImportActionTitle(shortcuts.GoToLine)) {
		t.Fatal("preview controls missing")
	}
	d.click(w.text.Settings.Cancel)
	d.pump()
	if w.keyImport.open || len(*saved) != 0 {
		t.Fatal("Cancel did not preserve settings")
	}
}
func TestBuiltinKeymapImportCopiesExplicitEmptyBindingsAndLogsSafeFailures(t *testing.T) {
	w, _ := importWindow(t)
	w.sess.values.Keymap = shortcuts.Overrides{"editor.find": []string{}}
	_, current := w.keymapImportInputs()
	if !reflect.DeepEqual(current, w.sess.values.Keymap) {
		t.Fatal("empty binding baseline changed during capture")
	}
	var logged error
	w.ctrl.opts.SettingsError = func(operation string, err error) {
		if operation != "keymap_import" {
			t.Fatalf("wrong operation %s", operation)
		}
		logged = err
	}
	state, current := w.keymapImportInputs()
	w.keyImport.request = &keymapImportWork{State: state, Current: current}
	w.finishKeymapImport(keymapImportResult{}, keymapimport.ErrDocument)
	if logged == nil || strings.Contains(logged.Error(), "keybindings.json") {
		t.Fatal("missing safe diagnostic")
	}
}

// Drive the real page-owned effect instead of injecting its completed result.
func TestBuiltinKeymapImportPageEffectFinishesAndPublishes(t *testing.T) {
	w, saved := importWindow(t)
	state, current := w.keymapImportInputs()
	w.startKeymapImport(&keymapImportWork{Path: shortcutImportFile(t), Format: "vscode", State: state, Current: current})
	d := openWindow(t, w)
	d.until("shortcut preview effect", func() bool { return !w.keyImport.busy })
	if !w.keyImport.ready || len(*saved) != 0 {
		t.Fatalf("preview did not finish: ready=%v err=%v", w.keyImport.ready, w.keyImport.failure)
	}
	d.click(i18n.Shared(i18n.English, "desktop.keymapImport.name"))
	d.typeText("Native effect scheme")
	apply := d.hit(i18n.Shared(i18n.English, "desktop.keymapImport.apply"))
	if apply.Disabled {
		t.Fatal("entering a scheme name did not enable the import button")
	}
	d.clickHit(apply)
	d.until("shortcut scheme publication", func() bool { return len(*saved) == 1 || w.keyImport.failure != nil })
	if w.keyImport.failure != nil {
		t.Fatalf("scheme import failed: %v", w.keyImport.failure)
	}
	if w.keyImport.open {
		t.Fatal("successful import did not close")
	}
}

// A file picker returns after the frame's After callbacks. Starting work there
// must wake an otherwise idle native window; forced repaints would hide this bug.
func TestBuiltinKeymapImportFilePickerCompletionWakesIdlePage(t *testing.T) {
	w, _ := importWindow(t)
	d := openWindow(t, w)
	d.pump()
	started := make(chan struct{}, 1)
	w.keyImport.effect = ui.NewEffectKeyed[keymapImportResult, *keymapImportWork](func(ctx context.Context, work *keymapImportWork) (keymapImportResult, error) {
		started <- struct{}{}
		return runKeymapImport(ctx, work)
	})
	state, current := w.keymapImportInputs()
	w.startKeymapImport(&keymapImportWork{Path: shortcutImportFile(t), Format: "vscode", State: state, Current: current})
	d.pump()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("file picker completion did not wake the idle page or start the import")
	}
	d.until("shortcut preview completion", func() bool { return !w.keyImport.busy })
	if !w.keyImport.ready {
		t.Fatal(w.keyImport.failure)
	}
}

func TestBuiltinKeymapImportDisplacesPresetKeysAndProtectsUserChanges(t *testing.T) {
	w, saved := importWindow(t)
	if !w.reduceScheme(core.KeymapSchemeRequest{Operation: "select", ID: "builtin:vscode"}) {
		t.Fatalf("select builtin:vscode: %s", w.scheme.failure)
	}
	savedBefore := len(*saved)
	path := filepath.Join(t.TempDir(), "vscode-f5.json")
	if err := os.WriteFile(path, []byte(`[{"command":"workbench.action.gotoLine","key":"f5"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	preview := importPreview(t, w, path)
	if len(preview.Preview.Conflicts) != 0 {
		t.Fatalf("unmodified builtin:vscode conflicted on f5: %+v", preview.Preview.Conflicts)
	}
	if len(preview.Preview.Displaced) != 1 || preview.Preview.Displaced[0].ID != shortcuts.StartOrContinue {
		t.Fatalf("displaced = %+v, want %s", preview.Preview.Displaced, shortcuts.StartOrContinue)
	}
	if !reflect.DeepEqual(preview.Preview.Proposal[shortcuts.Rename], []string{"f2"}) {
		t.Fatalf("untouched VS Code rename binding lost: %+v", preview.Preview.Proposal[shortcuts.Rename])
	}
	state, current := w.keymapImportInputs()
	work := &keymapImportWork{Format: "vscode", Name: "From VS Code", Snapshot: preview.Snapshot, State: state, Current: current, Apply: true}
	result, err := runKeymapImport(t.Context(), work)
	if err != nil {
		t.Fatalf("apply on unmodified builtin:vscode failed: %v", err)
	}
	w.keyImport.request = work
	w.finishKeymapImport(result, nil)
	if len(*saved) != savedBefore+1 {
		t.Fatalf("expected published scheme, got %d writes", len(*saved)-savedBefore)
	}
	if !reflect.DeepEqual(w.sess.values.Keymap[shortcuts.GoToLine], []string{"f5"}) || !reflect.DeepEqual(w.sess.values.Keymap[shortcuts.Rename], []string{"f2"}) {
		t.Fatalf("applied bindings = %+v", w.sess.values.Keymap)
	}

	// Switch back to builtin:vscode and explicitly customize an action; importing
	// that same key must conflict instead of silently displacing user changes.
	if !w.reduceScheme(core.KeymapSchemeRequest{Operation: "select", ID: "builtin:vscode"}) {
		t.Fatalf("reselect builtin:vscode: %s", w.scheme.failure)
	}
	if !reflect.DeepEqual(w.sess.values.Keymap[shortcuts.StartOrContinue], []string{"f5"}) {
		t.Fatalf("builtin:vscode preset was mutated: %+v", w.sess.values.Keymap[shortcuts.StartOrContinue])
	}
	if !w.updateKeymapScheme(shortcuts.Overrides{"editor.find": {"ctrl+alt+z"}}) {
		t.Fatalf("customize builtin:vscode: %s", w.scheme.failure)
	}
	w.openKeymapImport()
	conflictPath := filepath.Join(t.TempDir(), "vscode-conflict.json")
	if err := os.WriteFile(conflictPath, []byte(`[{"command":"workbench.action.gotoLine","key":"ctrl+alt+z"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	conflictPreview := importPreview(t, w, conflictPath)
	if len(conflictPreview.Preview.Conflicts) != 1 || conflictPreview.Preview.Conflicts[0].Owner != "editor.find" {
		t.Fatalf("expected conflict with user customization on builtin:vscode, got %+v", conflictPreview.Preview)
	}
	state, current = w.keymapImportInputs()
	applyConflict := &keymapImportWork{Format: "vscode", Name: "Should Fail", Snapshot: conflictPreview.Snapshot, State: state, Current: current, Apply: true}
	if _, err := runKeymapImport(t.Context(), applyConflict); !errors.Is(err, errKeymapImportConflict) {
		t.Fatalf("expected errKeymapImportConflict, got %v", err)
	}
}

func TestPluginKeymapImportFlowRevalidationAndGuards(t *testing.T) {
	origDirPicker := openKeymapImportDirectory
	t.Cleanup(func() { openKeymapImportDirectory = origDirPicker })

	var saved []core.KeymapSchemeResult
	var logged []string
	var sawGoToLine bool
	revalErr := error(nil)
	importErr := error(nil)
	selectedDir := t.TempDir()
	provider := KeymapImportProvider{PluginID: "dev.lithe.test.keymap", ProviderID: "fixture", DisplayName: "Fixture Keymap"}
	opts := Options{
		Language: func() i18n.Language { return i18n.English },
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		SetKeymapSchemes: func(value core.KeymapSchemeResult) {
			saved = append(saved, value)
		},
		SettingsError: func(op string, err error) {
			logged = append(logged, op+":"+err.Error())
		},
		KeymapImportProviders: func(context.Context) []KeymapImportProvider {
			return []KeymapImportProvider{provider}
		},
		ImportKeymapFromProvider: func(ctx context.Context, pluginID, providerID, sourceDir string, commandIDs []string) (PluginKeymapImportResult, error) {
			if importErr != nil {
				return PluginKeymapImportResult{}, importErr
			}
			if pluginID != provider.PluginID || providerID != provider.ProviderID || sourceDir != selectedDir {
				return PluginKeymapImportResult{}, errors.New("unexpected provider arguments")
			}
			sawGoToLine = false
			for _, id := range commandIDs {
				if id == shortcuts.GoToLine {
					sawGoToLine = true
					break
				}
			}
			if !sawGoToLine {
				return PluginKeymapImportResult{}, errors.New("commandIDs missing shortcuts.GoToLine")
			}
			return PluginKeymapImportResult{
				Path: sourceDir,
				Incoming: core.KeymapImportIncoming{
					Bindings: []core.KeymapImportCommandBindings{{
						CommandID: shortcuts.GoToLine,
						Keys:      []core.KeymapImportShortcut{{Key: "g", Modifiers: []string{"control", "alt"}}},
					}},
				},
				Revalidate: func(context.Context) error { return revalErr },
			}, nil
		},
	}
	w := newWindow(NewController(opts), Values{Language: "en"})
	w.sess.page = pageKeymap
	if !w.reduceScheme(core.KeymapSchemeRequest{}) {
		t.Fatal(w.scheme.failure)
	}
	w.openKeymapImport()
	d := openWindow(t, w)
	d.until("plugin providers loaded", func() bool { return w.keyImport.providersLoaded })
	if len(w.keyImport.providers) != 1 || w.keyImport.providers[0].ProviderID != "fixture" {
		t.Fatalf("providers = %+v", w.keyImport.providers)
	}

	// Switch to the plugin provider through the real ui.Select control.
	sourceLabel := i18n.Shared(i18n.English, "desktop.keymapImport.source")
	d.click(sourceLabel)
	d.click(provider.DisplayName)
	chooseLabel := i18n.Shared(i18n.English, "desktop.keymapImport.chooseFolder")
	if d.hit(chooseLabel).Disabled {
		t.Fatalf("folder button %q unexpectedly disabled", chooseLabel)
	}

	// Canceling the folder picker logs nothing and starts no import.
	openKeymapImportDirectory = func(app.OpenDirectoryOptions) (string, error) { return "", app.ErrCanceled }
	d.click(chooseLabel)
	if w.keyImport.busy || w.keyImport.failure != nil || len(logged) != 0 {
		t.Fatalf("cancel dirtied state: busy=%v failure=%v logged=%v", w.keyImport.busy, w.keyImport.failure, logged)
	}

	// Non-cancel picker error sets ErrSource and logs.
	openKeymapImportDirectory = func(app.OpenDirectoryOptions) (string, error) { return "", errors.New("picker broke") }
	d.click(chooseLabel)
	if !errors.Is(w.keyImport.failure, keymapimport.ErrSource) || len(logged) != 1 {
		t.Fatalf("picker error unexpected: failure=%v logged=%v", w.keyImport.failure, logged)
	}

	// Valid folder selection runs preview via the real Choose folder button.
	openKeymapImportDirectory = func(app.OpenDirectoryOptions) (string, error) { return selectedDir, nil }
	d.click(chooseLabel)
	d.until("plugin preview finished", func() bool { return !w.keyImport.busy && w.keyImport.ready })
	if w.keyImport.failure != nil || w.keyImport.result.Path != selectedDir || !sawGoToLine {
		t.Fatalf("preview failed: failure=%v path=%q sawGoToLine=%v", w.keyImport.failure, w.keyImport.result.Path, sawGoToLine)
	}

	// Switching source through ui.Select clears the existing plugin preview.
	d.click(sourceLabel)
	d.click(i18n.Shared(i18n.English, "desktop.keymapImport.idea"))
	if w.keyImport.ready || w.keyImport.result.Path != "" {
		t.Fatalf("switching source did not clear plugin preview: ready=%v path=%q", w.keyImport.ready, w.keyImport.result.Path)
	}
	d.click(sourceLabel)
	d.click(provider.DisplayName)

	// Unrecognized error maps to the dedicated localized message.
	importErr = ErrKeymapImportUnrecognized
	d.click(chooseLabel)
	d.until("unrecognized failure finished", func() bool { return !w.keyImport.busy && w.keyImport.failure != nil })
	if got, want := w.keymapImportFailure(w.keyImport.failure), i18n.Shared(i18n.English, "desktop.keymapImport.unrecognized"); got != want {
		t.Fatalf("unrecognized text = %q, want %q", got, want)
	}

	// Refresh valid preview.
	importErr = nil
	d.click(chooseLabel)
	d.until("plugin preview refreshed", func() bool { return !w.keyImport.busy && w.keyImport.ready })

	// Late directory picker result after switching source or closing dialog is ignored.
	openKeymapImportDirectory = func(app.OpenDirectoryOptions) (string, error) {
		w.keyImport.format = "idea"
		return "/late/provider-dir", nil
	}
	d.click(chooseLabel)
	if w.keyImport.busy {
		t.Fatal("late directory picker result after format switch started import")
	}
	w.keyImport.format = pluginKeymapSource(provider.PluginID, provider.ProviderID)
	d.pump()
	openKeymapImportDirectory = func(app.OpenDirectoryOptions) (string, error) {
		w.closeKeymapImport()
		return "/late/closed-dir", nil
	}
	d.click(chooseLabel)
	if w.keyImport.open || w.keyImport.busy {
		t.Fatal("late directory picker result after closing dialog started import")
	}

	// Reopen, preview, and test Apply revalidation through the real Apply button.
	w.openKeymapImport()
	d.until("plugin providers reloaded", func() bool { return w.keyImport.providersLoaded })
	d.click(sourceLabel)
	d.click(provider.DisplayName)
	openKeymapImportDirectory = func(app.OpenDirectoryOptions) (string, error) { return selectedDir, nil }
	d.click(chooseLabel)
	d.until("plugin preview ready for apply", func() bool { return !w.keyImport.busy && w.keyImport.ready })
	w.keyImport.name.SetText("Plugin Keys")
	d.pump()

	// Revalidation preserves context.Canceled and context.DeadlineExceeded.
	for _, ctxErr := range []error{context.Canceled, context.DeadlineExceeded} {
		revalErr = ctxErr
		state, current := w.keymapImportInputs()
		work := &keymapImportWork{
			Format:       w.keyImport.format,
			PluginID:     provider.PluginID,
			ProviderID:   provider.ProviderID,
			Name:         "Plugin Keys",
			PluginResult: w.keyImport.result.PluginResult,
			State:        state,
			Current:      current,
			Apply:        true,
		}
		if _, err := runKeymapImport(t.Context(), work); !errors.Is(err, ctxErr) {
			t.Fatalf("revalidation err = %v, want %v", err, ctxErr)
		}
	}

	// Source change during Apply button click fails with ErrChanged, disables Apply, and saves nothing.
	applyLabel := i18n.Shared(i18n.English, "desktop.keymapImport.apply")
	revalErr = errors.New("changed on disk")
	d.click(applyLabel)
	d.until("apply failure finished", func() bool { return !w.keyImport.busy && w.keyImport.failure != nil })
	if !errors.Is(w.keyImport.failure, keymapimport.ErrChanged) || len(saved) != 0 {
		t.Fatalf("changed source apply unexpected: failure=%v saved=%d", w.keyImport.failure, len(saved))
	}
	if !d.hit(applyLabel).Disabled {
		t.Fatal("apply button remained enabled after ErrChanged")
	}

	// Refresh preview after source change; passing revalidation publishes the new independent scheme.
	revalErr = nil
	d.click(chooseLabel)
	d.until("plugin preview refreshed for apply", func() bool { return !w.keyImport.busy && w.keyImport.ready })
	d.click(applyLabel)
	d.until("apply completed", func() bool { return !w.keyImport.open })
	if len(saved) != 1 || !reflect.DeepEqual(w.sess.values.Keymap[shortcuts.GoToLine], []string{"ctrl+alt+g"}) {
		t.Fatalf("plugin import not saved: saved=%d keymap=%+v", len(saved), w.sess.values.Keymap)
	}
	if len(logged) == 0 {
		t.Fatalf("expected logged errors, got %v", logged)
	}
}
