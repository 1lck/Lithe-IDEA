package settingswindow

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func focusHitByTab(t testing.TB, d *windowDriver, target gfx.ID, label string) {
	t.Helper()
	if d.driver.Snapshot().Focused == target {
		return
	}
	for _, mod := range []gfx.Modifiers{0, gfx.ModifierShift} {
		for range 32 {
			if err := d.driver.Key(gfx.KeyTab, mod); err != nil {
				t.Fatalf("Tab toward %s: %v", label, err)
			}
			d.pump()
			if d.driver.Snapshot().Focused == target {
				return
			}
		}
	}
	t.Fatalf("Tab/Shift+Tab did not reach %s (%v, focused=%v)", label, target, d.driver.Snapshot().Focused)
}

func lastButtonHit(d *windowDriver, label string) (gfx.Hit, bool) {
	hits := d.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		h := hits[i]
		if h.Label == label && !h.IsLabel && h.Role == gfx.RoleButton {
			return h, true
		}
	}
	return gfx.Hit{}, false
}

func hasRoleOption(d *windowDriver, label string) bool {
	_, ok := findRoleHit(d, label, gfx.RoleOption)
	return ok
}

func roleOptionLabels(d *windowDriver) []string {
	var out []string
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleOption {
			out = append(out, h.Label)
		}
	}
	return out
}

type blockingGitExecutionSource struct {
	*fakeGitExecutionSource
	blockWrites atomic.Bool
	writeCalls  atomic.Int32
	started     chan struct{}
	release     chan struct{}
	startOnce   sync.Once
	releaseOnce sync.Once
}

func newBlockingGitExecutionSource(t testing.TB, base *fakeGitExecutionSource) *blockingGitExecutionSource {
	t.Helper()
	src := &blockingGitExecutionSource{
		fakeGitExecutionSource: base,
		started:                make(chan struct{}),
		release:                make(chan struct{}),
	}
	t.Cleanup(src.Release)
	return src
}

func (s *blockingGitExecutionSource) Release() {
	s.releaseOnce.Do(func() { close(s.release) })
}

func (s *blockingGitExecutionSource) AwaitWriteStarted(t testing.TB) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.started:
	case <-timer.C:
		t.Fatal("timed out waiting for Git execution write to start")
	}
}

func (s *blockingGitExecutionSource) Configure(ctx context.Context, target GitExecutionTarget, req core.GitExecutionConfigureRequest) (GitExecutionSnapshot, error) {
	s.writeCalls.Add(1)
	if s.blockWrites.Load() {
		s.startOnce.Do(func() { close(s.started) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return GitExecutionSnapshot{}, ctx.Err()
		}
	}
	return s.fakeGitExecutionSource.Configure(ctx, target, req)
}

func TestInstalledFilterChipsUseNativeRadioBaseAndGuardUninstallWhileInstalling(t *testing.T) {
	f := &installedFixture{enabled: map[string]bool{"dev.example.go": true}}
	w := f.window()
	w.sess.page = pagePlugins
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("marketplace index", func() bool { return w.market.status == marketReady })
	d.pump()

	allLabel := installedFilterTitle(i18n.English, installedAll)
	buildLabel := installedFilterTitle(i18n.English, installedBuild)

	allHit, ok := findRoleHit(d, allLabel, gfx.RoleRadio)
	if !ok {
		t.Fatalf("All filter chip missing RoleRadio hit")
	}
	if allHit.Value != allLabel || !allHit.Checked || !allHit.Selected {
		t.Fatalf("All chip hit = %+v, want Value=%q Checked=true Selected=true (native RadioBase)", allHit, allLabel)
	}
	buildHit, ok := findRoleHit(d, buildLabel, gfx.RoleRadio)
	if !ok {
		t.Fatalf("Build filter chip missing RoleRadio hit")
	}
	if buildHit.Value != buildLabel || buildHit.Checked || buildHit.Selected {
		t.Fatalf("Build chip hit = %+v, want Value=%q Checked=false Selected=false (native RadioBase)", buildHit, buildLabel)
	}

	// Switch via pointer click, then via keyboard Space on another chip.
	d.clickHit(buildHit)
	d.pump()
	if w.installed.filter != installedBuild {
		t.Fatalf("filter after click = %d, want %d", w.installed.filter, installedBuild)
	}
	buildHit, ok = findRoleHit(d, buildLabel, gfx.RoleRadio)
	if !ok || !buildHit.Checked || !buildHit.Selected {
		t.Fatalf("Build chip hit after click = %+v (ok=%v), want Checked=true Selected=true", buildHit, ok)
	}
	allHit, ok = findRoleHit(d, allLabel, gfx.RoleRadio)
	if !ok {
		t.Fatalf("All chip hit missing after Build click")
	}
	focusedAll := d.driver.Snapshot().Focused == allHit.ID
	for range 12 {
		if focusedAll {
			break
		}
		if err := d.driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
			t.Fatalf("Shift+Tab toward All chip: %v", err)
		}
		d.pump()
		focusedAll = d.driver.Snapshot().Focused == allHit.ID
	}
	if !focusedAll {
		t.Fatalf("Shift+Tab did not reach All chip %v (focused=%v)", allHit.ID, d.driver.Snapshot().Focused)
	}
	d.key(gfx.KeySpace)
	d.pump()
	if w.installed.filter != installedAll {
		t.Fatalf("filter after keyboard Space = %d, want %d", w.installed.filter, installedAll)
	}

	// Select dev.example.go so both Update and Uninstall buttons are visible on the detail panel.
	w.installed.selected = "dev.example.go"
	w.inv.Invalidate()
	d.pump()

	// Open the uninstall confirmation modal while idle, then enter installing state.
	uninstallLabel := i18n.Shared(i18n.English, "desktop.marketplace.uninstall")
	updateLabel := i18n.SharedFormat(i18n.English, "native.updateTo.variant2", map[string]string{"arg1": "2.0.0"})
	d.click(uninstallLabel)
	d.pump()
	if !w.installed.uninstallOpen {
		t.Fatal("uninstall modal did not open while idle")
	}
	w.install = &pluginInstallDialog{name: "Go", version: "2.0.0", open: false, background: true, cancel: func() {}}
	t.Cleanup(func() { w.install = nil })
	w.inv.Invalidate()
	d.pump()

	modalUninstall, ok := lastButtonHit(d, uninstallLabel)
	if !ok || !modalUninstall.Disabled {
		t.Fatalf("modal Uninstall hit while installing = %+v (ok=%v), want disabled", modalUninstall, ok)
	}
	d.clickHit(modalUninstall)
	d.pump()
	if len(f.uninstalled) != 0 {
		t.Fatalf("modal Uninstall fired while installing: %v", f.uninstalled)
	}

	// Close the modal and confirm detail panel Uninstall and Update buttons stay disabled while installing.
	d.click(i18n.Shared(i18n.English, "ui.cancel"))
	d.pump()
	detailUninstall, ok := findRoleHit(d, uninstallLabel, gfx.RoleButton)
	if !ok || !detailUninstall.Disabled {
		t.Fatalf("detail Uninstall hit while installing = %+v (ok=%v), want disabled", detailUninstall, ok)
	}
	d.clickHit(detailUninstall)
	d.pump()
	if w.installed.uninstallOpen {
		t.Fatal("detail Uninstall opened modal while installing")
	}
	updateHit, ok := findRoleHit(d, updateLabel, gfx.RoleButton)
	if !ok || !updateHit.Disabled {
		t.Fatalf("Update hit while installing = %+v (ok=%v), want disabled", updateHit, ok)
	}
	updateAllHit := gfx.Hit{}
	foundUpdateAll := false
	for _, h := range d.driver.Snapshot().Hits {
		if h.Role == gfx.RoleButton && !h.IsLabel && strings.HasPrefix(h.Label, "Update All (") {
			updateAllHit = h
			foundUpdateAll = true
			break
		}
	}
	if !foundUpdateAll || !updateAllHit.Disabled {
		t.Fatalf("Update All hit while installing = %+v (ok=%v), want disabled", updateAllHit, foundUpdateAll)
	}
	d.clickHit(updateAllHit)
	d.pump()
	if w.updateAll != nil {
		t.Fatal("Update All opened batch update modal while installing")
	}
	w.install = nil
	w.inv.Invalidate()
	d.pump()
	detailUninstall, ok = findRoleHit(d, uninstallLabel, gfx.RoleButton)
	if !ok || detailUninstall.Disabled {
		t.Fatalf("detail Uninstall hit after install finished = %+v (ok=%v), want enabled", detailUninstall, ok)
	}
}

func TestFileTypeMappingsScopeAndSelectsCloseAndRejectEditsWhileBusy(t *testing.T) {
	src := newBlockingFileTypeMappingsSource(&fakeFileTypeMappingsSource{
		snap: FileTypeMappingsSnapshot{
			HasWorkspace:       true,
			GlobalConfigPath:   "/tmp/store/file-type-mappings.json",
			ProjectConfigPath:  "/tmp/workspace/.lithe/file-type-mappings.json",
			GlobalFingerprint:  "g1",
			ProjectFingerprint: "p1",
			KnownLanguageIDs:   []string{"toml", "json", "yaml"},
			Global:             []core.FileTypeMapping{{Pattern: "*.envx", LanguageID: "toml"}},
		},
	})
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:             func() *i18n.Messages { return i18n.For(language) },
		Language:         func() i18n.Language { return language },
		SystemLanguage:   language,
		FileTypeMappings: src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageFileTypeMappings
	d := openWindow(t, w)
	t.Cleanup(src.Release)
	waitSettingsEffect(t, d, "file type mappings load", func() bool {
		return w.fileTypeDraft.ready && !w.fileTypeDraft.busy
	})

	langLabel := i18n.Shared(language, "desktop.fileTypeMappings.languageLabel")
	projectLabel := i18n.Shared(language, "desktop.fileTypeMappings.scopeProject")

	// Open the first language dropdown (add-language), then start a blocking save.
	var langHits []gfx.Hit
	for _, h := range d.driver.Snapshot().Hits {
		if h.Label == langLabel && h.Role == gfx.RoleCombobox && !h.IsLabel {
			langHits = append(langHits, h)
		}
	}
	if len(langHits) < 2 {
		t.Fatalf("expected add-language and rule-lang comboboxes, got %d", len(langHits))
	}
	d.clickHit(langHits[0])
	d.pump()
	if !hasRoleOption(d, "yaml") {
		t.Fatal("add-language popup did not open before save")
	}

	src.blockSaves.Store(true)
	saveSnap := cloneFileTypeMappingsSnapshot(w.fileTypeDraft.working)
	w.startFileTypeMappings(&fileTypeMappingsWork{source: src, base: w.fileTypeDraft.snapshot, save: &saveSnap})
	w.inv.Invalidate()
	d.pump()
	src.AwaitSaveStarted(t)
	w.inv.Invalidate()
	d.pump()

	if hasRoleOption(d, "yaml") {
		t.Fatal("add-language popup stayed open after entering busy state")
	}
	projectHit := d.hit(projectLabel)
	if !projectHit.Disabled {
		t.Fatalf("Project scope choice remained enabled while saving: %+v", projectHit)
	}
	d.clickHit(projectHit)
	d.pump()
	if w.fileTypeDraft.scope != fileTypeScopeGlobal {
		t.Fatalf("scope mutated while saving: got %q, want %q", w.fileTypeDraft.scope, fileTypeScopeGlobal)
	}

	src.Release()
	waitSettingsEffect(t, d, "file type mappings save", func() bool { return !w.fileTypeDraft.busy })

	// Repeat with the custom rule row's language dropdown (rule-lang).
	langHits = langHits[:0]
	for _, h := range d.driver.Snapshot().Hits {
		if h.Label == langLabel && h.Role == gfx.RoleCombobox && !h.IsLabel {
			langHits = append(langHits, h)
		}
	}
	if len(langHits) < 2 {
		t.Fatalf("expected add-language and rule-lang comboboxes after save, got %d", len(langHits))
	}
	d.clickHit(langHits[1])
	d.pump()
	if !hasRoleOption(d, "json") {
		t.Fatal("rule-lang popup did not open before busy transition")
	}
	w.fileTypeDraft.busy = true
	w.inv.Invalidate()
	d.pump()
	if hasRoleOption(d, "json") {
		t.Fatal("rule-lang popup stayed open after entering busy state")
	}
	if got := w.fileTypeDraft.working.Global[0].LanguageID; got != "toml" {
		t.Fatalf("rule language mutated while busy: got %q, want %q", got, "toml")
	}
	// Pump a second frame while busy so Viva sweeps the omitted SelectState (2-paint retention).
	w.inv.Invalidate()
	d.pump()
	w.fileTypeDraft.busy = false
	w.inv.Invalidate()
	d.pump()
	projectHit = d.hit(projectLabel)
	if projectHit.Disabled {
		t.Fatal("Project scope choice remained disabled after save finished")
	}

	// Verify keyboard selection on rule-lang commits the new language ID and marks the draft dirty.
	langHits = langHits[:0]
	for _, h := range d.driver.Snapshot().Hits {
		if h.Label == langLabel && h.Role == gfx.RoleCombobox && !h.IsLabel {
			langHits = append(langHits, h)
		}
	}
	if len(langHits) < 2 {
		t.Fatalf("expected add-language and rule-lang comboboxes for keyboard check, got %d", len(langHits))
	}
	focusHitByTab(t, d, langHits[1].ID, "rule-lang")
	d.key(gfx.KeyEnter)
	d.pump()
	if !hasRoleOption(d, "json") {
		t.Fatal("rule-lang popup did not open with Enter")
	}
	d.key(gfx.KeyDown)
	d.key(gfx.KeyEnter)
	d.pump()
	if got := w.fileTypeDraft.working.Global[0].LanguageID; got != "json" || !w.fileTypeDraft.dirty {
		t.Fatalf("rule-lang keyboard change = (lang=%q dirty=%v), want (\"json\", true)", got, w.fileTypeDraft.dirty)
	}
}

func TestKeymapImportSelectModalAndPickerGuardsWhileBusy(t *testing.T) {
	w, saved := importWindow(t)
	preview := importPreview(t, w, shortcutImportFile(t))
	w.keyImport.name.SetText("Imported keys")

	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, relOnce sync.Once
	var applyCalls atomic.Int32
	stop := func() { relOnce.Do(func() { close(release) }) }
	w.keyImport.effect = ui.NewEffectKeyed[keymapImportResult, *keymapImportWork](func(ctx context.Context, work *keymapImportWork) (keymapImportResult, error) {
		if work.Apply {
			applyCalls.Add(1)
			startOnce.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return keymapImportResult{}, ctx.Err()
			}
			return keymapImportResult{}, keymapimport.ErrChanged
		}
		return runKeymapImport(ctx, work)
	})

	d := openWindow(t, w)
	t.Cleanup(stop)
	d.pump()

	language := i18n.English
	sourceLabel := i18n.Shared(language, "desktop.keymapImport.source")
	ideaLabel := i18n.Shared(language, "desktop.keymapImport.idea")
	cancelLabel := w.text.Settings.Cancel

	// Open the source dropdown, then start a blocking Apply request.
	sourceHit, ok := findRoleHit(d, sourceLabel, gfx.RoleCombobox)
	if !ok || sourceHit.Disabled {
		t.Fatalf("idle source combobox = %+v (ok=%v)", sourceHit, ok)
	}
	d.clickHit(sourceHit)
	d.pump()
	if !hasRoleOption(d, ideaLabel) {
		t.Fatal("source dropdown did not open before apply")
	}

	previous := w.keyImport.request
	w.startKeymapImport(&keymapImportWork{
		Format:   w.keyImport.format,
		Name:     w.keyImport.name.Text(),
		Snapshot: preview.Snapshot,
		State:    previous.State,
		Current:  previous.Current,
		Apply:    true,
	})
	// Reentry guard: calling startKeymapImport while busy must not replace the active request.
	firstReq := w.keyImport.request
	w.startKeymapImport(&keymapImportWork{Format: "idea", Apply: false})
	if w.keyImport.request != firstReq {
		t.Fatal("startKeymapImport replaced an in-flight request while busy")
	}

	w.inv.Invalidate()
	d.pump()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-started:
	case <-timer.C:
		t.Fatal("timed out waiting for keymap import apply to start")
	}
	w.inv.Invalidate()
	d.pump()

	if hasRoleOption(d, ideaLabel) {
		t.Fatal("source dropdown stayed open after entering apply busy state")
	}
	if got := w.keyImport.format; got != "vscode" {
		t.Fatalf("format mutated while busy: got %q, want %q", got, "vscode")
	}
	cancelHit := d.hit(cancelLabel)
	if !cancelHit.Disabled {
		t.Fatalf("Cancel button remained enabled while applying: %+v", cancelHit)
	}
	d.key(gfx.KeyEscape)
	d.pump()
	if !w.keyImport.open {
		t.Fatal("Escape closed keymap import dialog while applying")
	}
	if w.sess.finished.Load() {
		t.Fatal("Escape closed settings window while applying keymap import")
	}
	if len(*saved) != 0 || applyCalls.Load() != 1 {
		t.Fatalf("unexpected apply/save state: calls=%d saved=%d", applyCalls.Load(), len(*saved))
	}

	stop()
	waitSettingsEffect(t, d, "keymap import apply finish", func() bool { return !w.keyImport.busy })

	// Preview mode (!Apply) must keep Cancel enabled.
	w.keyImport.busy = true
	w.keyImport.request = &keymapImportWork{Format: "vscode", Apply: false}
	w.inv.Invalidate()
	d.pump()
	if d.hit(cancelLabel).Disabled {
		t.Fatal("Cancel button unexpectedly disabled during preview read")
	}
	w.keyImport.busy = false
	w.keyImport.failure = nil
	w.inv.Invalidate()
	d.pump()

	// Picker guards: drop late path/error when dialog closed, format changed, or entered busy while picker was open.
	origPicker := openKeymapImportFiles
	t.Cleanup(func() { openKeymapImportFiles = origPicker })
	var logged []error
	origErrFn := w.ctrl.opts.SettingsError
	t.Cleanup(func() { w.ctrl.opts.SettingsError = origErrFn })
	w.ctrl.opts.SettingsError = func(_ string, err error) { logged = append(logged, err) }

	chooseLabel := i18n.Shared(language, "desktop.keymapImport.chooseFile")
	openKeymapImportFiles = func(app.OpenFileOptions) ([]string, error) {
		w.keyImport.format = "idea"
		return []string{"/late/keybindings.json"}, nil
	}
	d.click(chooseLabel)
	d.pump()
	if w.keyImport.busy || w.keyImport.request != nil && w.keyImport.request.Path == "/late/keybindings.json" {
		t.Fatalf("format-changed picker result started import: busy=%v req=%+v", w.keyImport.busy, w.keyImport.request)
	}

	w.keyImport.format = "vscode"
	w.keyImport.failure = nil
	openKeymapImportFiles = func(app.OpenFileOptions) ([]string, error) {
		w.keyImport.busy = true
		return nil, errors.New("late picker failure")
	}
	d.click(chooseLabel)
	d.pump()
	if w.keyImport.failure != nil || len(logged) != 0 {
		t.Fatalf("stale picker error leaked while busy: failure=%v logged=%v", w.keyImport.failure, logged)
	}
	w.keyImport.busy = false

	openKeymapImportFiles = func(app.OpenFileOptions) ([]string, error) {
		w.closeKeymapImport()
		return nil, errors.New("late failure after close")
	}
	w.inv.Invalidate()
	d.pump()
	d.click(chooseLabel)
	d.pump()
	if w.keyImport.failure != nil || len(logged) != 0 {
		t.Fatalf("stale picker error leaked after close: failure=%v logged=%v", w.keyImport.failure, logged)
	}
}

func TestGitSettingsSelectsSwitchAndPickersGuardedWhileBusyOrUntrusted(t *testing.T) {
	language := i18n.English

	t.Run("identity-and-signing", func(t *testing.T) {
		base := &fakeGitIdentitySource{
			isRepo:          true,
			localFile:       "/repo/.git/config",
			globalFile:      "/home/.gitconfig",
			localName:       strPtr("Ada"),
			localEmail:      strPtr("ada@example.com"),
			localGpgSign:    strPtr("false"),
			localGpgFormat:  strPtr("ssh"),
			localSigningKey: strPtr("/keys/id_ed25519.pub"),
			availableSigningKeys: []core.GitSigningKeyCandidate{
				{Format: "ssh", KeyID: "/keys/id_ed25519.pub", Label: "Primary SSH"},
				{Format: "ssh", KeyID: "/keys/alt_ed25519.pub", Label: "Alt SSH"},
			},
		}
		src := newBlockingGitIdentitySource(t, base)
		w := newWindow(NewController(Options{
			Text:           func() *i18n.Messages { return i18n.For(language) },
			Language:       func() i18n.Language { return language },
			SystemLanguage: language,
			GitIdentity:    src,
		}), Values{Language: language.Code(), Theme: "dark"})
		w.sess.page = pageGit
		d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
		t.Cleanup(src.Release)
		waitSettingsEffect(t, d, "git identity load", func() bool { return w.gitIdentity.ready && !w.gitIdentity.busy })

		scopeLabel := i18n.Shared(language, "desktop.git.settings.identityScope")
		formatLabel := i18n.Shared(language, "desktop.git.settings.signingFormat")
		pickerLabel := i18n.Shared(language, "desktop.git.settings.signingKeyPicker")
		signLabel := i18n.Shared(language, "desktop.git.settings.signingEnable")
		globalLabel := i18n.Shared(language, "desktop.git.settings.scopeGlobal")
		x509Label := i18n.Shared(language, "desktop.git.settings.signingFormatX509")
		browseLabel := i18n.Shared(language, "desktop.git.settings.executableBrowse")

		// Scope popup must close when entering busy.
		scopeHit, ok := findRoleHit(d, scopeLabel, gfx.RoleCombobox)
		if !ok || scopeHit.Disabled {
			t.Fatalf("scope hit = %+v (ok=%v)", scopeHit, ok)
		}
		d.clickHit(scopeHit)
		d.pump()
		if !hasRoleOption(d, globalLabel) {
			t.Fatal("git identity scope popup did not open")
		}
		w.gitIdentity.busy = true
		w.inv.Invalidate()
		d.pump()
		if hasRoleOption(d, globalLabel) {
			t.Fatal("git identity scope popup stayed open while busy")
		}
		// Pump a second frame while busy so Viva sweeps the omitted SelectState (2-paint retention).
		w.inv.Invalidate()
		d.pump()
		w.gitIdentity.busy = false
		w.inv.Invalidate()
		d.pump()

		// Keyboard selection on git identity scope must trigger Inspect for Global (and switch back to Local).
		base.mu.Lock()
		inspectBefore := base.inspectCalls
		base.mu.Unlock()
		scopeHit, ok = findRoleHit(d, scopeLabel, gfx.RoleCombobox)
		if !ok || scopeHit.Disabled {
			t.Fatalf("scope hit for keyboard switch = %+v (ok=%v)", scopeHit, ok)
		}
		focusHitByTab(t, d, scopeHit.ID, "git identity scope")
		d.key(gfx.KeyEnter)
		d.pump()
		d.key(gfx.KeyDown)
		d.key(gfx.KeyEnter)
		waitSettingsEffect(t, d, "git identity keyboard switch to global", func() bool {
			return w.gitIdentity.scope == core.GitIdentityGlobal && w.gitIdentity.state.Scope == core.GitIdentityGlobal && !w.gitIdentity.busy
		})
		base.mu.Lock()
		inspectAfter := base.inspectCalls
		base.mu.Unlock()
		if inspectAfter <= inspectBefore {
			t.Fatalf("git identity keyboard scope switch did not call Inspect: before=%d after=%d", inspectBefore, inspectAfter)
		}
		scopeHit, ok = findRoleHit(d, scopeLabel, gfx.RoleCombobox)
		if !ok || scopeHit.Disabled {
			t.Fatalf("scope hit for keyboard switch back = %+v (ok=%v)", scopeHit, ok)
		}
		focusHitByTab(t, d, scopeHit.ID, "git identity scope")
		d.key(gfx.KeyEnter)
		d.pump()
		d.key(gfx.KeyUp)
		d.key(gfx.KeyEnter)
		waitSettingsEffect(t, d, "git identity keyboard switch back to local", func() bool {
			return w.gitIdentity.scope == core.GitIdentityLocal && w.gitIdentity.state.Scope == core.GitIdentityLocal && !w.gitIdentity.busy
		})

		// Signing format popup must close when entering untrusted/busy.
		formatHit, ok := findRoleHit(d, formatLabel, gfx.RoleCombobox)
		if !ok || formatHit.Disabled {
			t.Fatalf("format hit = %+v (ok=%v)", formatHit, ok)
		}
		d.clickHit(formatHit)
		d.pump()
		if !hasRoleOption(d, x509Label) {
			t.Fatalf("signing format popup did not open; optsAfter=%v", roleOptionLabels(d))
		}
		w.gitIdentity.untrusted = true
		w.inv.Invalidate()
		d.pump()
		if hasRoleOption(d, x509Label) {
			t.Fatal("signing format popup stayed open while untrusted")
		}
		// Switch must remain disabled and reject click/Space while untrusted.
		signHit, ok := findRoleHit(d, signLabel, gfx.RoleSwitch)
		if !ok || !signHit.Disabled {
			t.Fatalf("signing switch while untrusted = %+v (ok=%v), want disabled", signHit, ok)
		}
		d.clickHit(signHit)
		d.key(gfx.KeySpace)
		d.pump()
		if w.gitIdentity.gpgSignDraft {
			t.Fatal("signing switch mutated draft while untrusted")
		}
		// Pump a second frame while untrusted so Viva sweeps the omitted SelectState (2-paint retention).
		w.inv.Invalidate()
		d.pump()
		w.gitIdentity.untrusted = false
		w.inv.Invalidate()
		d.pump()

		// Key picker popup must close on busy.
		pickerHit, ok := findRoleHit(d, pickerLabel, gfx.RoleCombobox)
		if !ok || pickerHit.Disabled {
			t.Fatalf("key picker hit = %+v (ok=%v)", pickerHit, ok)
		}
		d.clickHit(pickerHit)
		d.pump()
		if !hasRoleOption(d, "Alt SSH") {
			t.Fatal("signing key picker popup did not open")
		}
		src.blockWrites.Store(true)
		w.startGitIdentityWrite(core.GitIdentityGpgSign, strPtr("true"), strPtr("false"))
		w.inv.Invalidate()
		d.pump()
		src.AwaitWriteStarted(t)
		w.inv.Invalidate()
		d.pump()
		if hasRoleOption(d, "Alt SSH") {
			t.Fatal("signing key picker popup stayed open while writing")
		}
		src.Release()
		waitSettingsEffect(t, d, "git identity write", func() bool { return !w.gitIdentity.busy })

		// Signing key file picker must drop late result if format/scope/busy changes while open.
		origKeyPicker := openSigningKeyFiles
		t.Cleanup(func() { openSigningKeyFiles = origKeyPicker })
		beforeKey := w.gitIdentity.signingKey.Text()
		openSigningKeyFiles = func(app.OpenFileOptions) ([]string, error) {
			w.gitIdentity.gpgFormatDraft = "openpgp"
			return []string{"/late/key.pub"}, nil
		}
		d.click(browseLabel)
		d.pump()
		if got := w.gitIdentity.signingKey.Text(); got != beforeKey {
			t.Fatalf("format-changed signing key picker overwrote field: got %q, want %q", got, beforeKey)
		}
	})

	t.Run("execution-policy", func(t *testing.T) {
		src := newBlockingGitExecutionSource(t, &fakeGitExecutionSource{
			local:  map[string][]string{"fetch.prune": {"false"}},
			global: map[string][]string{},
		})
		w := newWindow(NewController(Options{
			Text:           func() *i18n.Messages { return i18n.For(language) },
			Language:       func() i18n.Language { return language },
			SystemLanguage: language,
			GitExecution:   src,
		}), Values{Language: language.Code(), Theme: "dark"})
		w.sess.page = pageGit
		d := openWindow(t, w, func(config *app.Config) { config.Height = 900 })
		t.Cleanup(src.Release)
		waitSettingsEffect(t, d, "git execution load", func() bool { return w.gitExecution.ready && !w.gitExecution.busy })

		scopeLabel := i18n.Shared(language, "desktop.git.settings.identityScope")
		globalLabel := i18n.Shared(language, "desktop.git.settings.scopeGlobal")
		pruneLabel, _ := gitExecutionFieldText(language, "fetch.prune")

		scopeHit, ok := findRoleHit(d, scopeLabel, gfx.RoleCombobox)
		if !ok || scopeHit.Disabled {
			t.Fatalf("execution scope hit = %+v (ok=%v)", scopeHit, ok)
		}
		d.clickHit(scopeHit)
		d.pump()
		if !hasRoleOption(d, globalLabel) {
			t.Fatal("execution scope popup did not open")
		}
		w.gitExecution.busy = true
		w.inv.Invalidate()
		d.pump()
		if hasRoleOption(d, globalLabel) {
			t.Fatal("execution scope popup stayed open while busy")
		}
		// Pump a second frame while busy so Viva sweeps the omitted SelectState (2-paint retention).
		w.inv.Invalidate()
		d.pump()
		w.gitExecution.busy = false
		w.inv.Invalidate()
		d.pump()

		// Keyboard selection on execution scope must trigger Inspect for Global (and switch back to Local).
		scopeHit, ok = findRoleHit(d, scopeLabel, gfx.RoleCombobox)
		if !ok || scopeHit.Disabled {
			t.Fatalf("execution scope hit for keyboard switch = %+v (ok=%v)", scopeHit, ok)
		}
		focusHitByTab(t, d, scopeHit.ID, "git execution scope")
		d.key(gfx.KeyEnter)
		d.pump()
		d.key(gfx.KeyDown)
		d.key(gfx.KeyEnter)
		waitSettingsEffect(t, d, "git execution keyboard switch to global", func() bool {
			return w.gitExecution.scope == core.GitIdentityGlobal && w.gitExecution.snapshot.Policy.Scope == core.GitIdentityGlobal && !w.gitExecution.busy
		})
		scopeHit, ok = findRoleHit(d, scopeLabel, gfx.RoleCombobox)
		if !ok || scopeHit.Disabled {
			t.Fatalf("execution scope hit for keyboard switch back = %+v (ok=%v)", scopeHit, ok)
		}
		focusHitByTab(t, d, scopeHit.ID, "git execution scope")
		d.key(gfx.KeyEnter)
		d.pump()
		d.key(gfx.KeyUp)
		d.key(gfx.KeyEnter)
		waitSettingsEffect(t, d, "git execution keyboard switch back to local", func() bool {
			return w.gitExecution.scope == core.GitIdentityLocal && w.gitExecution.snapshot.Policy.Scope == core.GitIdentityLocal && !w.gitExecution.busy
		})

		valueHit, ok := findRoleHit(d, pruneLabel, gfx.RoleCombobox)
		if !ok || valueHit.Disabled {
			t.Fatalf("fetch.prune hit = %+v (ok=%v)", valueHit, ok)
		}
		d.clickHit(valueHit)
		d.pump()
		pruneTrueLabel := gitExecutionValueLabel(language, "fetch.prune", "true")
		if !hasRoleOption(d, pruneTrueLabel) {
			t.Fatalf("fetch.prune popup did not open (missing %q); valueHit=%+v opts=%v", pruneTrueLabel, valueHit, roleOptionLabels(d))
		}
		src.blockWrites.Store(true)
		field := executionTestField(t, w, "fetch.prune")
		w.startGitExecutionWrite(field, strPtr("true"))
		w.inv.Invalidate()
		d.pump()
		src.AwaitWriteStarted(t)
		w.inv.Invalidate()
		d.pump()
		if hasRoleOption(d, pruneTrueLabel) {
			t.Fatal("fetch.prune popup stayed open while writing")
		}
		if !slices.Equal(src.local["fetch.prune"], []string{"false"}) {
			t.Fatalf("unexpected early write: %v", src.local["fetch.prune"])
		}
		src.Release()
		waitSettingsEffect(t, d, "git execution write", func() bool { return !w.gitExecution.busy })
	})

	t.Run("executable", func(t *testing.T) {
		var savedPaths []string
		w := newWindow(NewController(Options{
			Text:           func() *i18n.Messages { return i18n.For(language) },
			Language:       func() i18n.Language { return language },
			SystemLanguage: language,
			ProbeGitExecutable: func(context.Context, string) (core.GitExecutableInfo, error) {
				execPath := "/usr/bin/git"
				return core.GitExecutableInfo{Executable: &execPath}, nil
			},
			SetGitExecutable: func(path string) { savedPaths = append(savedPaths, path) },
		}), Values{Language: language.Code(), Theme: "dark", GitExecutable: "/custom/git"})
		w.sess.page = pageGit
		d := openWindow(t, w)
		waitSettingsEffect(t, d, "git executable probe", func() bool { return w.gitExecutable.ready && !w.gitExecutable.busy })

		// saveGitExecutable("") must be blocked while busy.
		w.gitExecutable.busy = true
		w.gitExecutable.testNote = "keep-note"
		w.saveGitExecutable("")
		if w.sess.values.GitExecutable != "/custom/git" || len(savedPaths) != 0 || w.gitExecutable.testNote != "keep-note" {
			t.Fatalf("saveGitExecutable ran while busy: value=%q saved=%v note=%q", w.sess.values.GitExecutable, savedPaths, w.gitExecutable.testNote)
		}
		w.gitExecutable.busy = false
		w.inv.Invalidate()
		d.pump()

		// Late file picker result must be discarded when probe enters busy while picker is open.
		origExecPicker := openGitExecutableFiles
		t.Cleanup(func() { openGitExecutableFiles = origExecPicker })
		beforeInput := w.gitExecutable.input.Text()
		openGitExecutableFiles = func(app.OpenFileOptions) ([]string, error) {
			w.gitExecutable.busy = true
			return []string{"/late/git"}, nil
		}
		d.click(i18n.Shared(language, "desktop.git.settings.executableBrowse"))
		d.pump()
		if got := w.gitExecutable.input.Text(); got != beforeInput {
			t.Fatalf("late executable picker overwrote field: got %q, want %q", got, beforeInput)
		}
	})
}
