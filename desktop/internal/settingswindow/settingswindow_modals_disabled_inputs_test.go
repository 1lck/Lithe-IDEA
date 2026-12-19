package settingswindow

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestPluginInstallModalBlocksDismissWhileCommitting(t *testing.T) {
	var feedback PluginInstallFeedback
	started := make(chan struct{})
	var startOnce sync.Once
	w := newWindow(NewController(Options{
		Language: func() i18n.Language { return i18n.English },
		InstallPlugin: func(_ core.MarketplacePlugin, value PluginInstallFeedback) {
			feedback = value
			startOnce.Do(func() { close(started) })
		},
	}), Values{})
	w.startMarketplaceInstall(core.MarketplacePlugin{
		ID:           "dev.lithe.test.commit-modal",
		Name:         "Example Installer",
		Availability: core.MarketplaceAvailability{Status: "available", Version: "2.0.0"},
	})
	d := openWindow(t, w)
	t.Cleanup(func() {
		w.dismissPluginInstall()
	})

	d.click(en("native.download"))
	waitSettingsSignal(t, d, "install worker to start", started)

	review := plugintrust.Review{Permissions: []string{"example.read"}}
	decision := make(chan bool, 1)
	reviewDone := make(chan struct{})
	go func() {
		defer close(reviewDone)
		decision <- feedback.Review("2.0.0", review, false)
	}()
	t.Cleanup(func() {
		w.dismissPluginInstall()
		<-reviewDone
	})

	waitSettingsEffect(t, d, "review confirmation", func() bool {
		return d.has(en("desktop.marketplace.confirmInstall"))
	})
	if !d.has("Close dialog") {
		t.Fatal("review modal missing Close dialog button before commit")
	}

	d.click(en("desktop.marketplace.confirmInstall"))
	if !waitSettingsValue(t, d, "install approval decision", decision) {
		t.Fatal("install review was not approved")
	}
	waitSettingsEffect(t, d, "commit stage after approval", func() bool {
		return d.text(en("desktop.marketplace.installTitle"))
	})

	if d.has("Close dialog") {
		t.Fatal("Close dialog button shown while committing plugin install")
	}
	d.key(gfx.KeyEscape)
	d.pump()
	if w.install == nil || !d.text(en("desktop.marketplace.installTitle")) {
		t.Fatal("Escape dismissed plugin install modal while committing")
	}
	if err := feedback.Context.Err(); err != nil {
		t.Fatalf("Escape cancelled plugin install context while committing: %v", err)
	}

	feedback.Finish(false)
	w.inv.Invalidate()
	waitSettingsEffect(t, d, "install completion", func() bool {
		return d.has(en("ui.done"))
	})
	if !d.has("Close dialog") {
		t.Fatal("Close dialog button did not return after install finished")
	}
	d.key(gfx.KeyEscape)
	d.pump()
	waitSettingsEffect(t, d, "completed modal to close on Escape", func() bool {
		return w.install == nil
	})
}

func TestPluginUpdateAllModalBlocksDismissWhileCommitting(t *testing.T) {
	f := newUpdateAllFixture()
	f.facts = f.facts[:2]
	f.index.Plugins = f.index.Plugins[:2]
	f.enabled = map[string]bool{
		"dev.lithe.test.alpha": true,
		"dev.lithe.test.beta":  true,
	}

	w := f.window()
	w.sess.page = pagePlugins
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	t.Cleanup(func() {
		w.dismissUpdateAll()
	})
	waitSettingsEffect(t, d, "marketplace index ready", func() bool {
		return w.market.status == marketReady
	})
	d.pump()

	buttonLabel := i18n.SharedFormat(i18n.English, "desktop.marketplace.updateAll", map[string]string{"count": "2"})
	d.click(buttonLabel)
	waitSettingsEffect(t, d, "update all confirmation", func() bool {
		return d.has(en("desktop.marketplace.updateAllStart"))
	})
	d.click(en("desktop.marketplace.updateAllStart"))

	if got := waitSettingsValue(t, d, "alpha update to start", f.started); got != "dev.lithe.test.alpha" {
		t.Fatalf("started plugin = %q, want %q", got, "dev.lithe.test.alpha")
	}
	f.mu.Lock()
	alphaFeedback := f.feedback["dev.lithe.test.alpha"]
	f.mu.Unlock()

	alphaDecision := make(chan bool, 1)
	alphaDone := make(chan struct{})
	go func() {
		defer close(alphaDone)
		alphaDecision <- alphaFeedback.Review("2.0.0", plugintrust.Review{Permissions: []string{"example.read"}}, true)
	}()
	t.Cleanup(func() {
		w.dismissUpdateAll()
		<-alphaDone
	})

	if !waitSettingsValue(t, d, "alpha approval decision", alphaDecision) {
		t.Fatal("alpha reused approval returned false")
	}
	waitSettingsEffect(t, d, "alpha committing view", func() bool {
		return d.text(en("desktop.marketplace.installTitle"))
	})
	if d.has("Close dialog") {
		t.Fatal("Close dialog button shown while committing batch plugin update")
	}
	d.key(gfx.KeyEscape)
	d.pump()
	if w.updateAll == nil || !d.text(en("desktop.marketplace.installTitle")) {
		t.Fatal("Escape dismissed Update All modal while committing")
	}
	if err := alphaFeedback.Context.Err(); err != nil {
		t.Fatalf("Escape cancelled active update step context while committing: %v", err)
	}

	alphaFeedback.Finish(false)
	w.inv.Invalidate()
	if got := waitSettingsValue(t, d, "beta update to start", f.started); got != "dev.lithe.test.beta" {
		t.Fatalf("started plugin = %q, want %q", got, "dev.lithe.test.beta")
	}
	f.mu.Lock()
	betaFeedback := f.feedback["dev.lithe.test.beta"]
	f.mu.Unlock()
	betaFeedback.Finish(false)
	w.inv.Invalidate()

	waitSettingsEffect(t, d, "update all done modal", func() bool {
		return w.updateAll != nil && w.updateAll.phase == updateAllDone && d.has(en("ui.done"))
	})
	if !d.has("Close dialog") {
		t.Fatal("Close dialog button did not return on Update All done modal")
	}
	d.key(gfx.KeyEscape)
	d.pump()
	waitSettingsEffect(t, d, "done modal to close on Escape", func() bool {
		return w.updateAll == nil
	})
}

type gatedActionSaveSource struct {
	headlessActionSource
	saveStarted chan struct{}
	saveRelease chan struct{}
	startOnce   sync.Once
}

func (s *gatedActionSaveSource) Save(ctx context.Context, editor pluginservice.SettingsEditor, scope string, edits []core.PluginSettingEdit) (pluginsettings.SaveResult, error) {
	s.startOnce.Do(func() { close(s.saveStarted) })
	select {
	case <-s.saveRelease:
	case <-ctx.Done():
		return pluginsettings.SaveResult{}, ctx.Err()
	}
	return s.headlessActionSource.Save(ctx, editor, scope, edits)
}

func TestPluginSettingsActionConfirmModalBlocksDismissWhileRunning(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/settings-documents.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ Manifest map[string]any }
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	fixture.Manifest["settings"] = []any{map[string]any{"id": "count", "type": "integer", "title": "Count", "default": 3, "minimum": 1, "maximum": 10}}
	fixture.Manifest["settingActions"] = []any{map[string]any{"id": "refresh", "title": "Refresh fixture", "function": "snapshot.refresh", "confirm": true}}
	manifest, err := json.Marshal(fixture.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	source := &gatedActionSaveSource{
		headlessActionSource: headlessActionSource{
			settingsFormSource: settingsFormSource{
				store:     pluginsettings.New(core.NewClient(), t.TempDir()),
				manifest:  manifest,
				workspace: t.TempDir(),
			},
			calls: make(chan bool, 4),
		},
		saveStarted: make(chan struct{}),
		saveRelease: make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseSave := func() { releaseOnce.Do(func() { close(source.saveRelease) }) }

	fetch := func(context.Context) (marketplace.Snapshot, error) {
		return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: "dev.example.settings", Name: "Settings", LatestVersion: "1.0.0"}}}}, nil
	}
	w := newWindow(NewController(Options{
		Language:             func() i18n.Language { return i18n.English },
		PluginSettings:       source,
		Marketplace:          fetch,
		MarketplaceInstalled: fetch,
		PluginState:          func(string) PluginState { return PluginState{Installed: true} },
		InstalledPlugins: func() []PluginFacts {
			return []PluginFacts{{ID: "dev.example.settings", Name: "Settings", Version: "1.0.0", Settings: 1}}
		},
	}), Values{})
	w.sess.page = pagePlugins
	w.installed.tab = installedSettings
	d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
	t.Cleanup(releaseSave)

	waitSettingsEffect(t, d, "settings form loaded", func() bool {
		return w.pluginSettings.loaded
	})
	d.click("Count")
	if err := d.driver.SelectText(0, 1); err != nil {
		t.Fatal(err)
	}
	d.typeText("7")
	d.pump()

	words := func(key string) string { return i18n.Shared(i18n.English, "desktop.pluginSettings."+key) }
	d.click("Refresh fixture")
	waitSettingsEffect(t, d, "action confirmation modal", func() bool {
		return w.pluginSettings.actionConfirmation != nil && d.has(words("actionCancel"))
	})
	if !d.has("Close dialog") {
		t.Fatal("confirmation modal missing Close dialog before running")
	}

	w.pluginSettings.save()
	waitSettingsSignal(t, d, "save operation in flight", source.saveStarted)
	if !w.pluginSettings.running {
		t.Fatal("plugin settings form did not enter running state while saving")
	}
	d.pump()

	if d.has("Close dialog") {
		t.Fatal("Close dialog button shown while plugin settings operation is running")
	}
	if !d.hit(words("actionCancel")).Disabled || !d.hit(words("actionContinue")).Disabled {
		t.Fatal("confirmation modal buttons were not disabled while running")
	}
	d.key(gfx.KeyEscape)
	d.pump()
	if w.pluginSettings.actionConfirmation == nil || !w.pluginSettings.confirmOpen {
		t.Fatal("Escape dismissed action confirmation modal while operation is running")
	}
	d.clickHit(d.hit(words("actionContinue")))
	d.pump()
	select {
	case confirmed := <-source.calls:
		if confirmed {
			t.Fatal("disabled Continue button triggered confirmed action while running")
		}
	default:
	}

	releaseSave()
	waitSettingsEffect(t, d, "running operation to finish", func() bool {
		return !w.pluginSettings.running
	})
	if !d.has("Close dialog") {
		t.Fatal("Close dialog button did not return once running finished")
	}
	d.key(gfx.KeyEscape)
	d.pump()
	waitSettingsEffect(t, d, "confirmation modal to close on Escape after idle", func() bool {
		return w.pluginSettings.actionConfirmation == nil
	})
}

type gatedToolchainLoader struct {
	*runtimePrepareLoader
	inspectStarted chan struct{}
	inspectRelease chan struct{}
	startOnce      sync.Once
}

func (l *gatedToolchainLoader) Inspect(ctx context.Context, snapshot toolchain.Snapshot, tool, home string) (core.ToolchainSelection, error) {
	l.startOnce.Do(func() { close(l.inspectStarted) })
	select {
	case <-l.inspectRelease:
	case <-ctx.Done():
		return core.ToolchainSelection{}, ctx.Err()
	}
	return l.runtimePrepareLoader.Inspect(ctx, snapshot, tool, home)
}

func TestToolDownloadModalDisablesControlsWhileBusy(t *testing.T) {
	loader := &gatedToolchainLoader{
		runtimePrepareLoader: downloadLoader(),
		inspectStarted:       make(chan struct{}),
		inspectRelease:       make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseInspect := func() { releaseOnce.Do(func() { close(loader.inspectRelease) }) }

	w, d := toolchainWindow(t, loader)
	t.Cleanup(releaseInspect)

	tool := &loader.snapshot.Tools[0]
	open := i18n.SharedFormat(i18n.English, "desktop.toolDownloads.open", map[string]string{"tool": toolchainName(tool)})
	d.click(open)
	downloadBtn := en("desktop.toolDownloads.download")
	locationLabel := en("desktop.toolDownloads.location")
	optionsLabel := en("desktop.toolDownloads.locationOptions")
	versionLabel := en("desktop.toolDownloads.version")
	vendorLabel := en("desktop.toolDownloads.vendor")
	browseLabel := en("desktop.pluginSettings.browse")
	waitSettingsEffect(t, d, "tool download modal", func() bool {
		return w.toolchains.review != nil && d.has(downloadBtn) && d.has(locationLabel)
	})

	d.click(locationLabel)
	wantLocation := platformAbsolute("opt", "custom-compiler")
	d.typeText(wantLocation)
	d.pump()
	priorFocusID := d.hit(locationLabel).ID
	if d.focusedLabel() != locationLabel {
		t.Fatalf("focused = %q, want %q", d.focusedLabel(), locationLabel)
	}
	w.toolchains.review.menu = true
	d.pump()

	w.toolchains.beginInspect(tool.ID, platformAbsolute("opt", "pending"))
	waitSettingsSignal(t, d, "inspect to make toolchains busy", loader.inspectStarted)
	if !w.toolchains.busy() {
		t.Fatal("toolchains did not enter busy state while inspecting")
	}
	d.pump()

	if w.toolchains.review.menu {
		t.Fatal("location options menu stayed open while toolchains became busy")
	}
	assertSettingsDisabledControlRejectsEdits(t, d, locationLabel, priorFocusID, func() string {
		return w.toolchains.review.location
	}, wantLocation)

	if !d.hit(versionLabel).Disabled {
		t.Fatal("version Select stayed enabled while toolchains busy")
	}
	d.clickHit(d.hit(versionLabel))
	d.pump()
	if w.toolchains.review.release != 0 {
		t.Fatalf("disabled version Select changed release to %d", w.toolchains.review.release)
	}

	if !d.hit(vendorLabel).Disabled {
		t.Fatal("vendor Select stayed enabled while toolchains busy")
	}

	optHit := d.hit(optionsLabel)
	if !optHit.Disabled {
		t.Fatal("location options button stayed enabled while toolchains busy")
	}
	d.clickHit(optHit)
	d.pump()
	if w.toolchains.review.menu {
		t.Fatal("disabled location options button opened menu while toolchains busy")
	}

	if !d.hit(browseLabel).Disabled {
		t.Fatal("Browse button in tool download modal stayed enabled while toolchains busy")
	}
	if !d.hit(downloadBtn).Disabled {
		t.Fatal("Download button stayed enabled while toolchains busy")
	}
	d.clickHit(d.hit(downloadBtn))
	d.pump()
	if w.toolchains.review == nil || loader.prepared.Load() {
		t.Fatal("disabled Download button triggered runtime preparation while busy")
	}

	releaseInspect()
	waitSettingsEffect(t, d, "toolchains to become idle", func() bool {
		return !w.toolchains.busy()
	})
	if d.hit(locationLabel).Disabled || d.hit(versionLabel).Disabled || d.hit(vendorLabel).Disabled || d.hit(optionsLabel).Disabled || d.hit(browseLabel).Disabled || d.hit(downloadBtn).Disabled {
		t.Fatal("tool download modal controls stayed disabled after toolchains became idle")
	}
}

func TestToolchainAddRowAndSteppingPatternFieldDisableWhileBusy(t *testing.T) {
	t.Run("toolchains add row", func(t *testing.T) {
		loader := &gatedToolchainLoader{
			runtimePrepareLoader: downloadLoader(),
			inspectStarted:       make(chan struct{}),
			inspectRelease:       make(chan struct{}),
		}
		var releaseOnce sync.Once
		releaseInspect := func() { releaseOnce.Do(func() { close(loader.inspectRelease) }) }

		w, d := toolchainWindow(t, loader)
		t.Cleanup(releaseInspect)

		toolID := loader.snapshot.Tools[0].ID
		d.click(en("desktop.buildSettings.addDirectory"))
		dirLabel := en("desktop.toolchains.directory")
		waitSettingsEffect(t, d, "add directory row", func() bool {
			return d.has(dirLabel)
		})
		d.click(dirLabel)
		wantHome := platformAbsolute("opt", "sdk", "one")
		d.typeText(wantHome)
		d.pump()
		priorFocusID := d.hit(dirLabel).ID
		if d.focusedLabel() != dirLabel {
			t.Fatalf("focused = %q, want %q", d.focusedLabel(), dirLabel)
		}

		d.click(en("desktop.buildSettings.checkAndUse"))
		waitSettingsSignal(t, d, "inspect to block in add row", loader.inspectStarted)
		if !w.toolchains.busy() {
			t.Fatal("toolchains did not enter busy state while inspecting add row")
		}
		d.pump()

		assertSettingsDisabledControlRejectsEdits(t, d, dirLabel, priorFocusID, func() string {
			return *w.toolchains.current().input(toolID)
		}, wantHome)
		if !d.hit(en("desktop.pluginSettings.browse")).Disabled {
			t.Fatal("add row Browse button stayed enabled while busy")
		}
		if !d.hit(en("desktop.buildSettings.checkAndUse")).Disabled {
			t.Fatal("add row Check and Use button stayed enabled while busy")
		}
		cancelHit := d.first(en("desktop.buildSettings.cancel"))
		if !cancelHit.Disabled {
			t.Fatal("add row Cancel button stayed enabled while busy")
		}
		d.clickHit(cancelHit)
		d.pump()
		if w.toolchains.adding != toolID {
			t.Fatalf("disabled Cancel cleared adding row while busy: got %q, want %q", w.toolchains.adding, toolID)
		}

		releaseInspect()
		waitSettingsEffect(t, d, "inspect to complete", func() bool {
			return !w.toolchains.busy()
		})
	})

	t.Run("stepping pattern field", func(t *testing.T) {
		normStarted := make(chan struct{})
		normRelease := make(chan struct{})
		var normStartOnce sync.Once
		var releaseOnce sync.Once
		releaseNorm := func() { releaseOnce.Do(func() { close(normRelease) }) }

		w := newWindow(NewController(Options{
			Language: func() i18n.Language { return i18n.English },
			SteppingAdapters: func(context.Context) ([]SteppingAdapter, error) {
				return []SteppingAdapter{{ID: "java", Name: "Java Debugger", Defaults: core.DebugSteppingFilters{ClassNameFilters: []string{"java.*"}, SkipSynthetics: true}}}, nil
			},
			NormalizeSteppingFilters: func(ctx context.Context, _ string, filters core.DebugSteppingFilters) (core.DebugSteppingFilters, error) {
				normStartOnce.Do(func() { close(normStarted) })
				select {
				case <-normRelease:
				case <-ctx.Done():
					return core.DebugSteppingFilters{}, ctx.Err()
				}
				return filters, nil
			},
			SetSteppingFilters: func(string, *core.DebugSteppingFilters) {},
		}), Values{})
		w.sess.page = pageDebuggers
		d := openWindow(t, w)
		t.Cleanup(releaseNorm)

		waitSettingsEffect(t, d, "debuggers loaded", func() bool {
			return w.stepping.loaded && d.has(en("desktop.settings.stepping.skipSynthetics"))
		})
		d.click(en("desktop.settings.stepping.skipSynthetics"))
		d.pump()

		patternLabel := en("desktop.buildSettings.addPattern")
		d.click(patternLabel)
		d.typeText("org.example.*")
		d.pump()
		priorFocusID := d.hit(patternLabel).ID
		if d.focusedLabel() != patternLabel {
			t.Fatalf("focused = %q, want %q", d.focusedLabel(), patternLabel)
		}

		d.click(en("desktop.buildSettings.apply"))
		waitSettingsSignal(t, d, "stepping save in flight", normStarted)
		if !w.stepping.saving {
			t.Fatal("stepping settings did not enter saving state")
		}
		d.pump()

		assertSettingsDisabledControlRejectsEdits(t, d, patternLabel, priorFocusID, func() string {
			return w.stepping.add
		}, "org.example.*")
		if !d.hit(en("ai.add")).Disabled {
			t.Fatal("stepping Add button stayed enabled while saving")
		}
		d.key(gfx.KeyEnter)
		d.pump()
		if w.stepping.add != "org.example.*" || slices.Contains(w.stepping.drafts["java"].patterns, "org.example.*") {
			t.Fatal("Enter added pattern while stepping save was running")
		}

		releaseNorm()
		waitSettingsEffect(t, d, "stepping save to finish", func() bool {
			return !w.stepping.saving && !w.apply.active()
		})
		if d.hit(patternLabel).Disabled || d.hit(en("ai.add")).Disabled {
			t.Fatal("stepping pattern field stayed disabled after save finished")
		}
		d.click(patternLabel)
		if err := d.driver.Type("x"); err != nil {
			t.Fatalf("pattern field did not re-enable after save: %v", err)
		}
	})
}

func TestUpdateChannelDialogDisablesRestoreCheckboxWhileBusy(t *testing.T) {
	p, d := newUpdatesPage(t, "0.8.0-autobuild.20261116", UpdateStatus{
		Configured: true,
		Installed:  buildinfo.ChannelAutoBuild,
		UpToDate:   true,
		Restorable: []string{buildinfo.ChannelStable},
	})
	restoreLabel := i18n.SharedFormat(i18n.English, "desktop.settings.updates.restore", map[string]string{
		"channel": ChannelName(i18n.English, buildinfo.ChannelStable),
	})

	d.pick(buildinfo.ChannelStable)
	waitSettingsEffect(t, d, "channel switch dialog", func() bool {
		return d.has(restoreLabel)
	})
	if d.hit(restoreLabel).Disabled {
		t.Fatal("restore checkbox disabled while updates idle")
	}
	d.click(restoreLabel)
	d.pump()
	if !d.w.updates.restore {
		t.Fatal("restore checkbox did not check while updates idle")
	}

	p.status.Downloading = true
	d.w.inv.Invalidate()
	d.pump()

	restoreHit := d.hit(restoreLabel)
	if !restoreHit.Disabled {
		t.Fatal("restore checkbox stayed enabled while updates busy")
	}
	if !d.hit(en("desktop.settings.updates.toStable.now")).Disabled || !d.hit(en("desktop.settings.updates.toStable.wait")).Disabled {
		t.Fatal("update channel confirmation buttons stayed enabled while busy")
	}
	d.clickHit(restoreHit)
	d.pump()
	if !d.w.updates.restore {
		t.Fatal("disabled restore checkbox toggled while updates busy")
	}

	p.status.Downloading = false
	d.w.inv.Invalidate()
	d.pump()

	if d.hit(restoreLabel).Disabled {
		t.Fatal("restore checkbox stayed disabled after updates became idle")
	}
	d.click(restoreLabel)
	d.pump()
	if d.w.updates.restore {
		t.Fatal("restore checkbox did not toggle after updates became idle")
	}
}

func TestWaitSettingsSignalWakesWithoutWindowInvalidation(t *testing.T) {
	t.Run("signal", func(t *testing.T) {
		firstRender := make(chan struct{})
		var firstOnce sync.Once
		var armed atomic.Bool
		w := newWindow(NewController(Options{
			Language: func() i18n.Language {
				if armed.Load() {
					firstOnce.Do(func() { close(firstRender) })
				}
				return i18n.English
			},
		}), Values{})
		d := openWindow(t, w)

		ch := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			<-firstRender
			close(ch)
		}()
		t.Cleanup(func() {
			firstOnce.Do(func() { close(firstRender) })
			<-done
		})
		armed.Store(true)
		waitSettingsSignal(t, d, "signal without window invalidation", ch)
	})

	t.Run("value", func(t *testing.T) {
		firstRender := make(chan struct{})
		var firstOnce sync.Once
		var armed atomic.Bool
		w := newWindow(NewController(Options{
			Language: func() i18n.Language {
				if armed.Load() {
					firstOnce.Do(func() { close(firstRender) })
				}
				return i18n.English
			},
		}), Values{})
		d := openWindow(t, w)

		ch := make(chan string)
		done := make(chan struct{})
		stop := make(chan struct{})
		var stopOnce sync.Once
		go func() {
			defer close(done)
			<-firstRender
			select {
			case ch <- "ready":
			case <-stop:
			}
		}()
		t.Cleanup(func() {
			stopOnce.Do(func() { close(stop) })
			firstOnce.Do(func() { close(firstRender) })
			<-done
		})
		armed.Store(true)
		if got := waitSettingsValue(t, d, "value without window invalidation", ch); got != "ready" {
			t.Fatalf("value = %q, want %q", got, "ready")
		}
	})
}
