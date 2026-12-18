//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/vivaui/viva/headless"
)

func visualLooks() []struct {
	name     string
	theme    string
	language i18n.Language
} {
	return []struct {
		name     string
		theme    string
		language i18n.Language
	}{
		{name: "dark", theme: "dark", language: i18n.Chinese},
		{name: "light", theme: "light", language: i18n.English},
	}
}

func settleVisualTransitions(t *testing.T, d *windowDriver) {
	t.Helper()
	d.pump()
	for step := 0; step < 40 && d.driver.Transitioning(); step++ {
		if err := d.driver.Advance(50 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	d.pump()
}

func TestSettingsWindowModalsAndInputsVisual(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("plugin-install-modal", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				var feedback PluginInstallFeedback
				started := make(chan struct{})
				var startOnce sync.Once
				language := tc.language
				w := newWindow(NewController(Options{
					Language:       func() i18n.Language { return language },
					SystemLanguage: language,
					SystemDark:     func() bool { return tc.theme == "dark" },
					InstallPlugin: func(_ core.MarketplacePlugin, value PluginInstallFeedback) {
						feedback = value
						startOnce.Do(func() { close(started) })
					},
				}), Values{Language: language.Code(), Theme: tc.theme})
				w.startMarketplaceInstall(core.MarketplacePlugin{
					ID:           "dev.lithe.test.commit-modal",
					Name:         "Example Installer",
					Availability: core.MarketplaceAvailability{Status: "available", Version: "2.0.0"},
				})
				config := w.config()
				config.Width, config.Height = 960, 720
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.pump()

				d.click(i18n.Shared(language, "native.download"))
				waitSettingsEffect(t, d, "install start", func() bool {
					select {
					case <-started:
						return true
					default:
						return false
					}
				})
				done := make(chan struct{})
				go func() {
					defer close(done)
					feedback.Review("2.0.0", plugintrust.Review{Permissions: []string{"example.read"}}, false)
				}()
				t.Cleanup(func() {
					w.dismissPluginInstall()
					<-done
				})

				waitSettingsEffect(t, d, "install review", func() bool {
					return d.has(i18n.Shared(language, "desktop.marketplace.confirmInstall"))
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "plugin-install-review-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				d.click(i18n.Shared(language, "desktop.marketplace.confirmInstall"))
				waitSettingsEffect(t, d, "install committing", func() bool {
					return d.text(i18n.Shared(language, "desktop.marketplace.installTitle"))
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "plugin-install-committing-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
				feedback.Finish(false)
			})
		}
	})

	t.Run("plugin-update-all-modal", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				f := newUpdateAllFixture()
				f.facts = f.facts[:2]
				f.index.Plugins = f.index.Plugins[:2]
				f.enabled = map[string]bool{"dev.lithe.test.alpha": true, "dev.lithe.test.beta": true}
				language := tc.language
				w := f.window()
				w.ctrl.opts.Language = func() i18n.Language { return language }
				w.ctrl.opts.SystemLanguage = language
				w.ctrl.opts.SystemDark = func() bool { return tc.theme == "dark" }
				w.sess.values.Theme = tc.theme
				w.sess.values.Language = language.Code()
				w.sess.page = pagePlugins

				config := w.config()
				config.Width, config.Height = 1040, 760
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				waitSettingsEffect(t, d, "marketplace index", func() bool { return w.market.status == marketReady })
				d.pump()

				buttonLabel := i18n.SharedFormat(language, "desktop.marketplace.updateAll", map[string]string{"count": "2"})
				d.click(buttonLabel)
				waitSettingsEffect(t, d, "update all confirm", func() bool {
					return d.has(i18n.Shared(language, "desktop.marketplace.updateAllStart"))
				})
				d.click(i18n.Shared(language, "desktop.marketplace.updateAllStart"))
				waitSettingsEffect(t, d, "alpha start", func() bool {
					select {
					case got := <-f.started:
						return got == "dev.lithe.test.alpha"
					default:
						return false
					}
				})
				f.mu.Lock()
				alphaFeedback := f.feedback["dev.lithe.test.alpha"]
				f.mu.Unlock()
				done := make(chan struct{})
				go func() {
					defer close(done)
					alphaFeedback.Review("2.0.0", plugintrust.Review{Permissions: []string{"example.read"}}, false)
				}()
				t.Cleanup(func() {
					w.dismissUpdateAll()
					<-done
				})
				waitSettingsEffect(t, d, "update all review", func() bool {
					return d.has(i18n.Shared(language, "desktop.marketplace.confirmInstall"))
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "plugin-update-all-review-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				d.click(i18n.Shared(language, "desktop.marketplace.confirmInstall"))
				waitSettingsEffect(t, d, "update all committing", func() bool {
					return d.text(i18n.Shared(language, "desktop.marketplace.installTitle"))
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "plugin-update-all-committing-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
				alphaFeedback.Finish(false)
			})
		}
	})

	t.Run("action-confirm-and-tool-download", func(t *testing.T) {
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

		for _, tc := range visualLooks() {
			t.Run("action-confirm-"+tc.name, func(t *testing.T) {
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
				language := tc.language
				fetch := func(context.Context) (marketplace.Snapshot, error) {
					return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: "dev.example.settings", Name: "Settings", LatestVersion: "1.0.0"}}}}, nil
				}
				w := newWindow(NewController(Options{
					Language:             func() i18n.Language { return language },
					SystemLanguage:       language,
					SystemDark:           func() bool { return tc.theme == "dark" },
					PluginSettings:       source,
					Marketplace:          fetch,
					MarketplaceInstalled: fetch,
					PluginState:          func(string) PluginState { return PluginState{Installed: true} },
					InstalledPlugins: func() []PluginFacts {
						return []PluginFacts{{ID: "dev.example.settings", Name: "Settings", Version: "1.0.0", Settings: 1}}
					},
				}), Values{Language: language.Code(), Theme: tc.theme})
				w.sess.page = pagePlugins
				w.installed.tab = installedSettings
				config := w.config()
				config.Width, config.Height = 1040, 820
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				t.Cleanup(releaseSave)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				waitSettingsEffect(t, d, "settings loaded", func() bool { return w.pluginSettings.loaded })

				d.click("Count")
				if err := d.driver.SelectText(0, 1); err != nil {
					t.Fatal(err)
				}
				d.typeText("7")
				d.pump()
				d.click("Refresh fixture")
				cancelLabel := i18n.Shared(language, "desktop.pluginSettings.actionCancel")
				waitSettingsEffect(t, d, "confirmation open", func() bool {
					return w.pluginSettings.actionConfirmation != nil && d.has(cancelLabel)
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "action-confirm-idle-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				w.pluginSettings.save()
				waitSettingsEffect(t, d, "save running", func() bool {
					select {
					case <-source.saveStarted:
						return w.pluginSettings.running
					default:
						return false
					}
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "action-confirm-running-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})

			t.Run("tool-download-"+tc.name, func(t *testing.T) {
				loader := &gatedToolchainLoader{
					runtimePrepareLoader: downloadLoader(),
					inspectStarted:       make(chan struct{}),
					inspectRelease:       make(chan struct{}),
				}
				var releaseOnce sync.Once
				releaseInspect := func() { releaseOnce.Do(func() { close(loader.inspectRelease) }) }
				language := tc.language
				w := newWindow(NewController(Options{
					Language:       func() i18n.Language { return language },
					SystemLanguage: language,
					SystemDark:     func() bool { return tc.theme == "dark" },
					Toolchains:     loader,
				}), Values{Language: language.Code(), Theme: tc.theme})
				w.sess.page = pageToolchains
				config := w.config()
				config.Width, config.Height = 1040, 780
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				t.Cleanup(releaseInspect)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				waitSettingsEffect(t, d, "toolchains loaded", func() bool {
					return w.toolchains.current().loaded && w.toolchains.view.ready
				})
				tool := &loader.snapshot.Tools[0]
				open := i18n.SharedFormat(language, "desktop.toolDownloads.open", map[string]string{"tool": toolchainName(tool)})
				d.click(open)
				downloadBtn := i18n.Shared(language, "desktop.toolDownloads.download")
				waitSettingsEffect(t, d, "tool download modal", func() bool {
					return w.toolchains.review != nil && d.has(downloadBtn)
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "tool-download-idle-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				w.toolchains.beginInspect(tool.ID, platformAbsolute("opt", "pending"))
				waitSettingsEffect(t, d, "toolchains busy", func() bool {
					select {
					case <-loader.inspectStarted:
						return w.toolchains.busy()
					default:
						return false
					}
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "tool-download-busy-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	})

	t.Run("toolchain-add-stepping-and-update-channel", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run("toolchain-add-row-"+tc.name, func(t *testing.T) {
				loader := &gatedToolchainLoader{
					runtimePrepareLoader: downloadLoader(),
					inspectStarted:       make(chan struct{}),
					inspectRelease:       make(chan struct{}),
				}
				var releaseOnce sync.Once
				releaseInspect := func() { releaseOnce.Do(func() { close(loader.inspectRelease) }) }
				language := tc.language
				w := newWindow(NewController(Options{
					Language:       func() i18n.Language { return language },
					SystemLanguage: language,
					SystemDark:     func() bool { return tc.theme == "dark" },
					Toolchains:     loader,
				}), Values{Language: language.Code(), Theme: tc.theme})
				w.sess.page = pageToolchains
				config := w.config()
				config.Width, config.Height = 1040, 760
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				t.Cleanup(releaseInspect)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				waitSettingsEffect(t, d, "toolchains loaded", func() bool {
					return w.toolchains.current().loaded && w.toolchains.view.ready
				})
				d.click(i18n.Shared(language, "desktop.buildSettings.addDirectory"))
				dirLabel := i18n.Shared(language, "desktop.toolchains.directory")
				waitSettingsEffect(t, d, "add directory input", func() bool { return d.has(dirLabel) })
				d.click(dirLabel)
				d.typeText(platformAbsolute("opt", "sdk", "one"))
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "toolchain-add-idle-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				d.click(i18n.Shared(language, "desktop.buildSettings.checkAndUse"))
				waitSettingsEffect(t, d, "toolchains inspect busy", func() bool {
					select {
					case <-loader.inspectStarted:
						return w.toolchains.busy()
					default:
						return false
					}
				})
				if err := d.driver.Move(2, 2); err != nil {
					t.Fatal(err)
				}
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "toolchain-add-busy-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})

			t.Run("stepping-pattern-"+tc.name, func(t *testing.T) {
				normStarted := make(chan struct{})
				normRelease := make(chan struct{})
				var startOnce sync.Once
				var releaseOnce sync.Once
				releaseNorm := func() { releaseOnce.Do(func() { close(normRelease) }) }
				language := tc.language
				w := newWindow(NewController(Options{
					Language:       func() i18n.Language { return language },
					SystemLanguage: language,
					SystemDark:     func() bool { return tc.theme == "dark" },
					SteppingAdapters: func(context.Context) ([]SteppingAdapter, error) {
						return []SteppingAdapter{{ID: "java", Name: "Java Debugger", Defaults: core.DebugSteppingFilters{ClassNameFilters: []string{"java.*"}, SkipSynthetics: true}}}, nil
					},
					NormalizeSteppingFilters: func(ctx context.Context, _ string, filters core.DebugSteppingFilters) (core.DebugSteppingFilters, error) {
						startOnce.Do(func() { close(normStarted) })
						select {
						case <-normRelease:
						case <-ctx.Done():
							return core.DebugSteppingFilters{}, ctx.Err()
						}
						return filters, nil
					},
					SetSteppingFilters: func(string, *core.DebugSteppingFilters) {},
				}), Values{Language: language.Code(), Theme: tc.theme})
				w.sess.page = pageDebuggers
				config := w.config()
				config.Width, config.Height = 1040, 760
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				t.Cleanup(releaseNorm)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				skipLabel := i18n.Shared(language, "desktop.settings.stepping.skipSynthetics")
				waitSettingsEffect(t, d, "debuggers loaded", func() bool {
					return w.stepping.loaded && d.has(skipLabel)
				})
				d.click(skipLabel)
				patternLabel := i18n.Shared(language, "desktop.buildSettings.addPattern")
				d.click(patternLabel)
				d.typeText("org.example.*")
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "stepping-pattern-idle-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				d.click(i18n.Shared(language, "desktop.buildSettings.apply"))
				waitSettingsEffect(t, d, "stepping saving", func() bool {
					select {
					case <-normStarted:
						return w.stepping.saving
					default:
						return false
					}
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "stepping-pattern-busy-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})

			t.Run("update-channel-"+tc.name, func(t *testing.T) {
				language := tc.language
				status := UpdateStatus{
					Configured: true,
					Installed:  buildinfo.ChannelAutoBuild,
					Channel:    buildinfo.ChannelAutoBuild,
					UpToDate:   true,
					Restorable: []string{buildinfo.ChannelStable},
				}
				for _, channel := range buildinfo.Channels {
					status.Sources = append(status.Sources, UpdateSource{Channel: channel, URL: buildinfo.FeedURLForSource(channel, status.effectiveDownloadSource())})
				}
				w := newWindow(NewController(Options{
					Version:        "0.8.0-autobuild.20261116",
					Language:       func() i18n.Language { return language },
					SystemLanguage: language,
					SystemDark:     func() bool { return tc.theme == "dark" },
					UpdateStatus:   func() UpdateStatus { return status },
					SetUpdateChannel: func(channel string, _, _ bool) {
						status.Channel = channel
					},
				}), Values{Language: language.Code(), Theme: tc.theme})
				w.sess.page = pageAbout
				config := w.config()
				config.Width, config.Height = 960, 720
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				channelSelect := i18n.Shared(language, "desktop.settings.updates.channel")
				stableEntry := channelEntry(language, buildinfo.ChannelStable, status.Installed)
				waitSettingsEffect(t, d, "updates page", func() bool { return d.has(channelSelect) })
				d.click(channelSelect)
				d.pump()
				d.click(stableEntry)
				restoreLabel := i18n.SharedFormat(language, "desktop.settings.updates.restore", map[string]string{
					"channel": ChannelName(language, buildinfo.ChannelStable),
				})
				waitSettingsEffect(t, d, "update channel modal", func() bool { return d.has(restoreLabel) })
				d.click(restoreLabel)
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "update-channel-idle-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				status.Downloading = true
				w.inv.Invalidate()
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "update-channel-busy-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	})
}
