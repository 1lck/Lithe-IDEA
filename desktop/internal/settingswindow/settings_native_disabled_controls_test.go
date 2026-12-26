package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func pluginSettingsNativeControlsFixture(t *testing.T, theme string, language i18n.Language) (*window, *blockingPluginSettingsSource) {
	t.Helper()
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/settings-documents.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest json.RawMessage `json:"manifest"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(fixture.Manifest, &manifest); err != nil {
		t.Fatal(err)
	}
	const pluginID = "dev.example.native-settings-controls"
	manifest["id"] = json.RawMessage(`"` + pluginID + `"`)
	manifest["settings"] = json.RawMessage(`[
		{"id":"mode","type":"enum","title":"Mode","default":"auto","options":[{"value":"auto","title":"Auto"},{"value":"strict","title":"Strict"}]},
		{"id":"flavor","type":"enum","title":"Flavor","default":"fast","scope":"project","options":[{"value":"fast","title":"Fast"},{"value":"safe","title":"Safe"}]},
		{"id":"toolPath","type":"file","title":"ToolPath","default":"","scope":"project"}
	]`)
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	src := newBlockingPluginSettingsSource(settingsFormSource{
		store:     pluginsettings.New(core.NewClient(), t.TempDir()),
		manifest:  encoded,
		workspace: t.TempDir(),
	})
	fetch := func(context.Context) (marketplace.Snapshot, error) {
		return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: pluginID, Name: "Native Controls", LatestVersion: "1.0.0"}}}}, nil
	}
	w := newWindow(NewController(Options{
		Text:                 func() *i18n.Messages { return i18n.For(language) },
		Language:             func() i18n.Language { return language },
		SystemLanguage:       language,
		SystemDark:           func() bool { return theme == "dark" },
		PluginSettings:       src,
		Marketplace:          fetch,
		MarketplaceInstalled: fetch,
		PluginState:          func(string) PluginState { return PluginState{Installed: true, Enabled: true, Version: "1.0.0"} },
		InstalledPlugins: func() []PluginFacts {
			return []PluginFacts{{ID: pluginID, Name: "Native Controls", Version: "1.0.0", Settings: 3}}
		},
	}), Values{Language: language.Code(), Theme: theme})
	w.sess.page = pagePlugins
	w.installed.tab = installedSettings
	return w, src
}

func findRoleHit(d *windowDriver, label string, role gfx.Role) (gfx.Hit, bool) {
	for _, h := range d.driver.Snapshot().Hits {
		if h.Label == label && h.Role == role && !h.IsLabel {
			return h, true
		}
	}
	return gfx.Hit{}, false
}

func pluginSettingIndexByID(p *pluginSettingsForm, id string) int {
	for i, row := range p.editor.Snapshot.State.Rows {
		if row.Declaration.ID == id {
			return i
		}
	}
	return -1
}

func TestPluginSettingsNativeDisabledSelectsAndPickerGuard(t *testing.T) {
	language := i18n.English
	w, src := pluginSettingsNativeControlsFixture(t, "dark", language)
	d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
	t.Cleanup(src.Release)
	waitSettingsEffect(t, d, "plugin settings load", func() bool {
		if w.pluginSettings.failed != nil {
			t.Fatalf("plugin settings load failed: %v", w.pluginSettings.failed)
		}
		return w.pluginSettings.loaded && !w.pluginSettings.running
	})

	scopeLabel := i18n.Shared(language, "desktop.pluginSettings.scope")
	// Switch to Project scope while clean so Flavor (project-editable) and Mode (global-only) are both visible.
	scopeHit, ok := findRoleHit(d, scopeLabel, gfx.RoleCombobox)
	if !ok || scopeHit.Disabled {
		t.Fatalf("idle scope hit = %+v (ok=%v), want enabled RoleCombobox", scopeHit, ok)
	}
	d.clickHit(scopeHit)
	d.click(i18n.Shared(language, "desktop.pluginSettings.project"))
	d.pump()

	// Mode is global-only: in Project scope it must stay a disabled native RoleCombobox.
	modeDisabled, ok := findRoleHit(d, "Mode", gfx.RoleCombobox)
	if !ok || !modeDisabled.Disabled {
		t.Fatalf("global-only Mode hit in project scope = %+v (ok=%v), want disabled RoleCombobox", modeDisabled, ok)
	}
	d.clickHit(modeDisabled)
	d.pump()
	if d.has("Strict") {
		t.Fatal("disabled Mode select opened its popup")
	}

	// Open Flavor dropdown, then start a blocking Save to verify popup closes immediately and selection does not change.
	flavorBefore, ok := findRoleHit(d, "Flavor", gfx.RoleCombobox)
	if !ok || flavorBefore.Disabled {
		t.Fatalf("Flavor hit before edit = %+v (ok=%v), want enabled RoleCombobox", flavorBefore, ok)
	}
	d.clickHit(flavorBefore)
	d.pump()
	safeOpt, ok := findRoleHit(d, "Safe", gfx.RoleOption)
	if !ok {
		t.Fatalf("Safe option not found after opening Flavor dropdown; hits=%v", d.driver.Snapshot().Hits)
	}
	d.clickHit(safeOpt)
	d.pump()
	flavorIdx := pluginSettingIndexByID(w.pluginSettings, "flavor")
	toolPathIdx := pluginSettingIndexByID(w.pluginSettings, "toolPath")
	if flavorIdx < 0 || toolPathIdx < 0 {
		t.Fatalf("missing fixture settings: flavor=%d toolPath=%d", flavorIdx, toolPathIdx)
	}
	if !w.pluginSettings.hasDraft() || w.pluginSettings.controls[1][flavorIdx].input.Selected != 1 {
		t.Fatalf("expected Flavor draft selected=1, hasDraft=%v input=%+v", w.pluginSettings.hasDraft(), w.pluginSettings.controls[1][flavorIdx].input)
	}
	// With a draft present, scope selector must remain rendered as a disabled native RoleCombobox.
	scopeDraft, ok := findRoleHit(d, scopeLabel, gfx.RoleCombobox)
	if !ok || !scopeDraft.Disabled {
		t.Fatalf("draft scope hit = %+v (ok=%v), want disabled RoleCombobox", scopeDraft, ok)
	}

	flavorHit, ok := findRoleHit(d, "Flavor", gfx.RoleCombobox)
	if !ok || flavorHit.Disabled {
		t.Fatalf("idle Flavor hit = %+v (ok=%v), want enabled RoleCombobox", flavorHit, ok)
	}
	d.clickHit(flavorHit)
	d.pump()
	if !d.has("Fast") {
		t.Fatal("expected Flavor popup to open before save")
	}

	src.blockSaves.Store(true)
	w.pluginSettings.save()
	w.inv.Invalidate()
	d.pump()
	src.AwaitSaveStarted(t)
	w.inv.Invalidate()
	d.pump()
	if !w.pluginSettings.running {
		t.Fatal("expected plugin settings form to be running while saving")
	}

	flavorBusy, ok := findRoleHit(d, "Flavor", gfx.RoleCombobox)
	if !ok || !flavorBusy.Disabled {
		t.Fatalf("busy Flavor hit = %+v (ok=%v), want disabled RoleCombobox", flavorBusy, ok)
	}
	if d.has("Fast") {
		t.Fatal("Flavor popup stayed open after entering running/disabled state")
	}
	scopeBusy, ok := findRoleHit(d, scopeLabel, gfx.RoleCombobox)
	if !ok || !scopeBusy.Disabled {
		t.Fatalf("busy scope hit = %+v (ok=%v), want disabled RoleCombobox", scopeBusy, ok)
	}
	if got := w.pluginSettings.controls[1][flavorIdx].input.Selected; got != 1 {
		t.Fatalf("Flavor selection mutated while busy: got %d, want 1", got)
	}

	src.Release()
	waitSettingsEffect(t, d, "plugin settings save", func() bool { return !w.pluginSettings.running })
	flavorAfter, ok := findRoleHit(d, "Flavor", gfx.RoleCombobox)
	if !ok || flavorAfter.Disabled {
		t.Fatalf("Flavor after save = %+v (ok=%v), want enabled RoleCombobox", flavorAfter, ok)
	}
	scopeAfter, ok := findRoleHit(d, scopeLabel, gfx.RoleCombobox)
	if !ok || scopeAfter.Disabled {
		t.Fatalf("scope after clean save = %+v (ok=%v), want enabled RoleCombobox", scopeAfter, ok)
	}
	if d.has("Fast") {
		t.Fatal("Flavor popup reopened after save completed")
	}

	// Verify pickPluginSettingPath handles a nil form safely without panicking.
	origForm := w.pluginSettings
	w.pluginSettings = nil
	w.pickPluginSettingPath(0)
	w.pluginSettings = origForm

	// Verify pickPluginSettingPath drops a late picker result if running/scope changed while open.
	origFiles := openPluginSettingFiles
	t.Cleanup(func() { openPluginSettingFiles = origFiles })
	pickerCalls := 0
	openPluginSettingFiles = func(app.OpenFileOptions) ([]string, error) {
		pickerCalls++
		w.pluginSettings.running = true
		return []string{"/late/tool"}, nil
	}
	toolPath := &w.pluginSettings.controls[1][toolPathIdx]
	beforeTool := toolPath.text
	d.click(i18n.Shared(language, "desktop.pluginSettings.browse"))
	d.pump()
	if pickerCalls != 1 {
		t.Fatalf("plugin setting picker calls = %d, want 1", pickerCalls)
	}
	if toolPath.text != beforeTool {
		t.Fatalf("late plugin setting picker mutated text: got %q, want %q", toolPath.text, beforeTool)
	}
	w.pluginSettings.running = false
	w.inv.Invalidate()
	d.pump()
	globalToolPath := &w.pluginSettings.controls[0][toolPathIdx]
	beforeGlobalTool := globalToolPath.text
	openPluginSettingFiles = func(app.OpenFileOptions) ([]string, error) {
		pickerCalls++
		w.pluginSettings.scope = 0
		return []string{"/wrong-scope/tool"}, nil
	}
	d.click(i18n.Shared(language, "desktop.pluginSettings.browse"))
	d.pump()
	if pickerCalls != 2 || toolPath.text != beforeTool || globalToolPath.text != beforeGlobalTool {
		t.Fatalf("scope-changed picker mutated text: calls=%d project=%q (want %q) global=%q (want %q)", pickerCalls, toolPath.text, beforeTool, globalToolPath.text, beforeGlobalTool)
	}

	// Verify a non-cancel picker error arriving after the form enters running does not record p.failed or call MarketplaceError.
	w.pluginSettings.scope = 1
	w.pluginSettings.failed = nil
	w.inv.Invalidate()
	d.pump()
	origMarketErr := w.ctrl.opts.MarketplaceError
	t.Cleanup(func() { w.ctrl.opts.MarketplaceError = origMarketErr })
	marketErrCalls := 0
	w.ctrl.opts.MarketplaceError = func(error) { marketErrCalls++ }
	openPluginSettingFiles = func(app.OpenFileOptions) ([]string, error) {
		pickerCalls++
		w.pluginSettings.running = true
		return nil, errors.New("picker failed while closing")
	}
	d.click(i18n.Shared(language, "desktop.pluginSettings.browse"))
	d.pump()
	if pickerCalls != 3 || marketErrCalls != 0 || w.pluginSettings.failed != nil {
		t.Fatalf("stale plugin picker error leaked: calls=%d marketErrCalls=%d failed=%v", pickerCalls, marketErrCalls, w.pluginSettings.failed)
	}
}

func TestSourceSettingsEntriesNativeDisabledControlsAndChooserGuard(t *testing.T) {
	language := i18n.English
	t.Run("entries_and_chooser", func(t *testing.T) {
		source := newBlockingNativeFormFixture(moduleFormSource(t))
		w := sourceFormWindow(t, source, "dark")
		d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1120, 1100 })
		t.Cleanup(source.Release)
		openNativeForm(t, w, d)
		p := w.pluginSettings.sources

		d.click("app")
		d.pump()
		d.click("Dependencies")
		d.pump()

		exportHit, ok := findRoleHit(d, "Export one.zip", gfx.RoleCheckbox)
		if !ok || exportHit.Disabled {
			t.Fatalf("idle Export checkbox = %+v (ok=%v), want enabled RoleCheckbox", exportHit, ok)
		}
		if !exportHit.Focusable {
			t.Fatal("Export checkbox is not focusable (still using hand-drawn HitWith instead of CheckboxBase)")
		}
		// Verify native CheckboxBase toggles with keyboard Space when idle.
		d.clickHit(exportHit)
		d.pump()
		if !entryBool(p.controls["app"]["dependencies"].input.Entries[0], "exported") {
			t.Fatal("clicking Export checkbox did not enable it")
		}
		d.key(gfx.KeySpace)
		d.pump()
		if entryBool(p.controls["app"]["dependencies"].input.Entries[0], "exported") {
			t.Fatal("pressing Space on focused Export checkbox did not toggle it back off")
		}
		scopeAttrHit, ok := findRoleHit(d, "Scope one.zip", gfx.RoleCombobox)
		if !ok || scopeAttrHit.Disabled {
			t.Fatalf("idle Scope enum = %+v (ok=%v), want enabled RoleCombobox", scopeAttrHit, ok)
		}

		// Open the Scope dropdown, then flip busy to verify popup closes immediately and value stays intact.
		d.clickHit(scopeAttrHit)
		d.pump()
		if !d.has("Test") {
			t.Fatal("expected Scope enum popup to open before busy")
		}
		p.busy = true
		w.inv.Invalidate()
		d.pump()
		scopeBusy, ok := findRoleHit(d, "Scope one.zip", gfx.RoleCombobox)
		if !ok || !scopeBusy.Disabled {
			t.Fatalf("busy Scope enum = %+v (ok=%v), want disabled RoleCombobox", scopeBusy, ok)
		}
		if d.has("Test") {
			t.Fatal("Scope enum popup stayed open when form became busy")
		}
		exportBusy, ok := findRoleHit(d, "Export one.zip", gfx.RoleCheckbox)
		if !ok || !exportBusy.Disabled {
			t.Fatalf("busy Export checkbox = %+v (ok=%v), want disabled RoleCheckbox", exportBusy, ok)
		}
		d.clickHit(exportBusy)
		d.pump()
		if entryBool(p.controls["app"]["dependencies"].input.Entries[0], "exported") {
			t.Fatal("disabled Export checkbox toggled while busy")
		}

		// Verify stale also disables controls and closes an open toolbar Add menu.
		p.busy = false
		w.inv.Invalidate()
		d.pump()
		if d.has("Test") {
			t.Fatal("Scope enum popup reopened after leaving busy state")
		}
		d.click(i18n.Shared(language, "desktop.sourceSettings.entryAdd"))
		d.pump()
		kindLabel := i18n.SharedFormat(language, "desktop.sourceSettings.entryKind", map[string]string{"title": "Library"})
		if !d.has(kindLabel) {
			t.Fatal("expected entry Add menu to open while idle")
		}
		p.stale = true
		w.inv.Invalidate()
		d.pump()
		if d.has(kindLabel) {
			t.Fatal("entry Add menu stayed open when form became stale")
		}
		scopeStale, ok := findRoleHit(d, "Scope one.zip", gfx.RoleCombobox)
		if !ok || !scopeStale.Disabled {
			t.Fatalf("stale Scope enum = %+v (ok=%v), want disabled RoleCombobox", scopeStale, ok)
		}

		// Recover idle, open chooser modal, then mark stale to verify checkboxes and Add button disable.
		p.stale = false
		w.inv.Invalidate()
		d.pump()
		d.click(i18n.Shared(language, "desktop.sourceSettings.entryAdd"))
		d.pump()
		d.click(kindLabel)
		d.until("library chooser", func() bool { return p.chooser.open })
		p.chooser.picked[0] = true
		p.stale = true
		w.inv.Invalidate()
		d.pump()
		choiceHit, ok := findRoleHit(d, "Shared library", gfx.RoleCheckbox)
		if !ok || !choiceHit.Disabled {
			t.Fatalf("stale chooser checkbox = %+v (ok=%v), want disabled RoleCheckbox", choiceHit, ok)
		}
		d.clickHit(choiceHit)
		d.pump()
		if !p.chooser.picked[0] {
			t.Fatal("stale chooser checkbox mutated selection")
		}
		addBtn, ok := findRoleHit(d, i18n.Shared(language, "desktop.sourceSettings.entryAdd"), gfx.RoleButton)
		if !ok || !addBtn.Disabled {
			t.Fatalf("stale chooser Add button = %+v (ok=%v), want disabled RoleButton", addBtn, ok)
		}
		// Close chooser and verify late file picker results are dropped when form becomes stale/busy.
		d.click(i18n.Shared(language, "desktop.sourceSettings.cancel"))
		d.pump()
		p.stale = false
		w.inv.Invalidate()
		d.pump()
		origEntryFiles := openSourceEntryFiles
		t.Cleanup(func() { openSourceEntryFiles = origEntryFiles })
		entryCountBefore := len(p.controls["app"]["dependencies"].input.Entries)
		entryPickerCalls := 0
		openSourceEntryFiles = func(app.OpenFileOptions) ([]string, error) {
			entryPickerCalls++
			p.stale = true
			return []string{"/late/lib.jar"}, nil
		}
		d.click(i18n.Shared(language, "desktop.sourceSettings.entryAdd"))
		d.pump()
		d.click(i18n.SharedFormat(language, "desktop.sourceSettings.entryKind", map[string]string{"title": "Archives"}))
		d.pump()
		if entryPickerCalls != 1 {
			t.Fatalf("source entry picker calls = %d, want 1", entryPickerCalls)
		}
		if got := len(p.controls["app"]["dependencies"].input.Entries); got != entryCountBefore {
			t.Fatalf("late source entry picker mutated entries: got %d, want %d", got, entryCountBefore)
		}
		// Verify a non-cancel entry picker error arriving after stale does not write p.failed or call MarketplaceError.
		p.stale = false
		p.failed = nil
		w.inv.Invalidate()
		d.pump()
		origMarketErr := w.ctrl.opts.MarketplaceError
		t.Cleanup(func() { w.ctrl.opts.MarketplaceError = origMarketErr })
		marketErrCalls := 0
		w.ctrl.opts.MarketplaceError = func(error) { marketErrCalls++ }
		openSourceEntryFiles = func(app.OpenFileOptions) ([]string, error) {
			entryPickerCalls++
			p.stale = true
			return nil, errors.New("entry picker failed while stale")
		}
		d.click(i18n.Shared(language, "desktop.sourceSettings.entryAdd"))
		d.pump()
		d.click(i18n.SharedFormat(language, "desktop.sourceSettings.entryKind", map[string]string{"title": "Archives"}))
		d.pump()
		if entryPickerCalls != 2 || marketErrCalls != 0 || p.failed != nil {
			t.Fatalf("stale source entry picker error leaked: calls=%d marketErrCalls=%d failed=%v", entryPickerCalls, marketErrCalls, p.failed)
		}
	})

	t.Run("table_stale_guards", func(t *testing.T) {
		source := newBlockingNativeFormFixture(nativeFormSource(t))
		w := sourceFormWindow(t, source, "light")
		d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
		t.Cleanup(source.Release)
		openNativeForm(t, w, d)
		p := w.pluginSettings.sources

		// Verify fileList Browse drops late picker result when stale.
		origFileList := openSourceFileListFiles
		t.Cleanup(func() { openSourceFileListFiles = origFileList })
		filesBefore := p.controls["root"]["files"].input.Text
		fileListCalls := 0
		openSourceFileListFiles = func(app.OpenFileOptions) ([]string, error) {
			fileListCalls++
			p.stale = true
			return []string{"/late/extra.txt"}, nil
		}
		d.click(i18n.Shared(language, "desktop.pluginSettings.browse"))
		d.pump()
		if fileListCalls != 1 || p.controls["root"]["files"].input.Text != filesBefore {
			t.Fatalf("late fileList picker mutated text: calls=%d got %q want %q", fileListCalls, p.controls["root"]["files"].input.Text, filesBefore)
		}
		// Verify a non-cancel fileList picker error arriving after stale does not write p.failed or call MarketplaceError.
		p.stale = false
		p.failed = nil
		w.inv.Invalidate()
		d.pump()
		origMarketErr := w.ctrl.opts.MarketplaceError
		t.Cleanup(func() { w.ctrl.opts.MarketplaceError = origMarketErr })
		marketErrCalls := 0
		w.ctrl.opts.MarketplaceError = func(error) { marketErrCalls++ }
		openSourceFileListFiles = func(app.OpenFileOptions) ([]string, error) {
			fileListCalls++
			p.stale = true
			return nil, errors.New("filelist picker failed while stale")
		}
		d.click(i18n.Shared(language, "desktop.pluginSettings.browse"))
		d.pump()
		if fileListCalls != 2 || marketErrCalls != 0 || p.failed != nil {
			t.Fatalf("stale fileList picker error leaked: calls=%d marketErrCalls=%d failed=%v", fileListCalls, marketErrCalls, p.failed)
		}

		p.stale = true
		w.inv.Invalidate()
		d.pump()
		removeHit, ok := findRoleHit(d, i18n.Shared(language, "desktop.sourceSettings.remove"), gfx.RoleButton)
		if !ok || !removeHit.Disabled {
			t.Fatalf("stale table Remove button = %+v (ok=%v), want disabled RoleButton", removeHit, ok)
		}
		// Reset child override to make the table group Add select & button appear while idle,
		// open the Add dropdown, then flip stale to verify popup closes and controls disable.
		p.stale = false
		for id, control := range p.controls["child"] {
			control.input = cloneSourceInput(control.inherited)
			control.selected = 0
			p.changed("child", id)
		}
		p.layoutDirty = true
		w.inv.Invalidate()
		d.pump()
		addSelectIdle, ok := findRoleHit(d, "Module overrides", gfx.RoleCombobox)
		if !ok || addSelectIdle.Disabled {
			t.Fatalf("idle table Add select = %+v (ok=%v), want enabled RoleCombobox", addSelectIdle, ok)
		}
		d.clickHit(addSelectIdle)
		d.pump()
		if opt, ok := findRoleHit(d, "Child module", gfx.RoleOption); !ok || opt.Disabled {
			t.Fatalf("expected table Add dropdown option %q to open before stale; hit=%+v ok=%v", "Child module", opt, ok)
		}
		p.stale = true
		w.inv.Invalidate()
		d.pump()
		addHit, ok := findRoleHit(d, i18n.Shared(language, "desktop.sourceSettings.add"), gfx.RoleButton)
		if !ok || !addHit.Disabled {
			t.Fatalf("stale table Add button = %+v (ok=%v), want disabled RoleButton", addHit, ok)
		}
		addSelect, ok := findRoleHit(d, "Module overrides", gfx.RoleCombobox)
		if !ok || !addSelect.Disabled {
			t.Fatalf("stale table Add select = %+v (ok=%v), want disabled RoleCombobox", addSelect, ok)
		}
		if d.has("Child module") {
			for _, h := range d.driver.Snapshot().Hits {
				if h.Role == gfx.RoleOption && h.Label == "Child module" {
					t.Fatal("table Add dropdown stayed open when form became stale")
				}
			}
		}
	})
}

func TestCommandInstallRadioUsesNativeDisabledRadioBase(t *testing.T) {
	f := newFakeCommandInstaller()
	w := commandInstallWindow(f)
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	missing := i18n.SharedFormat(i18n.English, "desktop.plugins.commandMissing", map[string]string{"commands": "fixture-ls"})
	d.until("missing launch", func() bool { return d.text(missing) })
	d.click(i18n.Shared(i18n.English, "desktop.marketplace.install"))
	prompt := i18n.SharedFormat(i18n.English, "desktop.plugins.commandInstallPrompt", map[string]string{"tool": "Builder", "commands": "fixture-ls"})
	d.until("offer loaded", func() bool { return d.text(prompt) })

	managedLabel, _ := commandinstall.TargetWords(i18n.English, "Builder", core.CommandInstallManaged)
	defaultLabel, _ := commandinstall.TargetWords(i18n.English, "Builder", core.CommandInstallToolDefault)

	managedHit, ok := findRoleHit(d, managedLabel, gfx.RoleRadio)
	if !ok || managedHit.Disabled || !managedHit.Focusable {
		t.Fatalf("managed radio hit = %+v (ok=%v), want enabled focusable RoleRadio", managedHit, ok)
	}
	defaultHit, ok := findRoleHit(d, defaultLabel, gfx.RoleRadio)
	if !ok || !defaultHit.Disabled || defaultHit.Focusable {
		t.Fatalf("default radio hit = %+v (ok=%v), want disabled non-focusable RoleRadio", defaultHit, ok)
	}
	d.clickHit(defaultHit)
	d.pump()
	if got := w.commands.dialog.target; got != core.CommandInstallManaged {
		t.Fatalf("clicking disabled target changed dialog.target to %q", got)
	}

	// Verify w.radio does not mutate *value on an enabled->disabled click transition frame.
	value := "first"
	disabled := false
	_, radioDriver, _ := openOptionalPartPage(t, Options{Language: func() i18n.Language { return i18n.English }}, nil, func(w *window) {
		ui.Column().Children(func() {
			w.radio(&value, "first", "First option", false)
			w.radio(&value, "second", "Second option", disabled)
		})
	})
	second := radioDriver.hit("Second option")
	if !second.Focusable {
		t.Fatal("enabled Second option radio should be focusable")
	}
	disabled = true
	radioDriver.clickHit(second)
	if value != "first" {
		t.Fatalf("w.radio mutated *value to %q on enabled->disabled click transition frame", value)
	}
	secondDisabled, ok := findRoleHit(radioDriver, "Second option", gfx.RoleRadio)
	if !ok || !secondDisabled.Disabled || secondDisabled.Focusable {
		t.Fatalf("disabled Second option hit = %+v (ok=%v), want disabled non-focusable RoleRadio", secondDisabled, ok)
	}
}
