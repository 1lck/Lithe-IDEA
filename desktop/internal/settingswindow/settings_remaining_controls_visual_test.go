//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestVisualSettingsRemainingNativeControls(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("installed-chips", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				f := &installedFixture{enabled: map[string]bool{"dev.example.go": true}}
				w := f.window()
				lang := tc.language
				w.ctrl.opts.Text = func() *i18n.Messages { return i18n.For(lang) }
				w.ctrl.opts.Language = func() i18n.Language { return lang }
				w.ctrl.opts.SystemLanguage = lang
				w.ctrl.opts.SystemDark = func() bool { return tc.theme == "dark" }
				w.sess.values.Language = lang.Code()
				w.sess.values.Theme = tc.theme
				w.sess.page = pagePlugins
				config := w.config()
				config.Width, config.Height = 1100, 800
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.until("marketplace index", func() bool { return w.market.status == marketReady })
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "installed-chips-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	})

	t.Run("file-type-mappings", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				lang := tc.language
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
				w := newWindow(NewController(Options{
					Text:             func() *i18n.Messages { return i18n.For(lang) },
					Language:         func() i18n.Language { return lang },
					SystemLanguage:   lang,
					SystemDark:       func() bool { return tc.theme == "dark" },
					FileTypeMappings: src,
				}), Values{Language: lang.Code(), Theme: tc.theme})
				w.sess.page = pageFileTypeMappings
				config := w.config()
				config.Width, config.Height = 1120, 860
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				t.Cleanup(src.Release)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				waitSettingsEffect(t, d, "file type mappings load", func() bool {
					return w.fileTypeDraft.ready && !w.fileTypeDraft.busy
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "file-type-mappings-enabled-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				src.blockSaves.Store(true)
				saveSnap := cloneFileTypeMappingsSnapshot(w.fileTypeDraft.working)
				w.startFileTypeMappings(&fileTypeMappingsWork{source: src, base: w.fileTypeDraft.snapshot, save: &saveSnap})
				w.inv.Invalidate()
				d.pump()
				src.AwaitSaveStarted(t)
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "file-type-mappings-busy-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
				src.Release()
				waitSettingsEffect(t, d, "file type mappings save", func() bool { return !w.fileTypeDraft.busy })
			})
		}
	})

	t.Run("keymap-import", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				lang := tc.language
				w, _ := importWindow(t)
				w.ctrl.opts.Text = func() *i18n.Messages { return i18n.For(lang) }
				w.ctrl.opts.Language = func() i18n.Language { return lang }
				w.ctrl.opts.SystemLanguage = lang
				w.ctrl.opts.SystemDark = func() bool { return tc.theme == "dark" }
				w.sess.values.Language = lang.Code()
				w.sess.values.Theme = tc.theme
				preview := importPreview(t, w, shortcutImportFile(t))
				w.keyImport.name.SetText("Imported keys")

				started := make(chan struct{})
				release := make(chan struct{})
				var startOnce, relOnce sync.Once
				stop := func() { relOnce.Do(func() { close(release) }) }
				w.keyImport.effect = ui.NewEffectKeyed[keymapImportResult, *keymapImportWork](func(ctx context.Context, work *keymapImportWork) (keymapImportResult, error) {
					if work.Apply {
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
				config := w.config()
				config.Width, config.Height = 1120, 860
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				t.Cleanup(stop)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "keymap-import-enabled-"+tc.name+".png")); err != nil {
					t.Fatal(err)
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
				w.inv.Invalidate()
				d.pump()
				timer := time.NewTimer(5 * time.Second)
				defer timer.Stop()
				select {
				case <-started:
				case <-timer.C:
					t.Fatal("timed out waiting for keymap import apply to start")
				}
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "keymap-import-applying-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
				stop()
				waitSettingsEffect(t, d, "keymap import apply finish", func() bool { return !w.keyImport.busy })
			})
		}
	})

	t.Run("git-settings", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				lang := tc.language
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
					},
				}
				src := newBlockingGitIdentitySource(t, base)
				w := newWindow(NewController(Options{
					Text:           func() *i18n.Messages { return i18n.For(lang) },
					Language:       func() i18n.Language { return lang },
					SystemLanguage: lang,
					SystemDark:     func() bool { return tc.theme == "dark" },
					ProbeGitExecutable: func(context.Context, string) (core.GitExecutableInfo, error) {
						return core.GitExecutableInfo{Executable: strPtr("/usr/bin/git"), Version: strPtr("git version 2.49.0")}, nil
					},
					SetGitExecutable: func(string) {},
					GitIdentity:      src,
				}), Values{Language: lang.Code(), Theme: tc.theme})
				w.sess.page = pageGit
				w.sess.open[pageAppearance] = false
				w.sess.open[pageVersionControl] = true
				config := w.config()
				config.Width, config.Height = 1120, 1080
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				// Release blocking write before session.Close in LIFO order.
				t.Cleanup(src.Release)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				waitSettingsEffect(t, d, "git settings load", func() bool {
					return w.gitIdentity.ready && !w.gitIdentity.busy && w.gitExecutable.ready && !w.gitExecutable.busy
				})
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "git-settings-enabled-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				src.blockWrites.Store(true)
				w.startGitIdentityWrite(core.GitIdentityGpgSign, strPtr("true"), strPtr("false"))
				w.inv.Invalidate()
				d.pump()
				src.AwaitWriteStarted(t)
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "git-settings-busy-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
				src.Release()
				waitSettingsEffect(t, d, "git settings write", func() bool { return !w.gitIdentity.busy })
			})
		}
	})
}

func TestVisualMarketplaceBusyUninstall(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	installedPlugin := core.MarketplacePlugin{
		ID:            "dev.lithe.test.installed",
		Name:          "Alpha Installed",
		Author:        "Test",
		Repository:    "https://github.com/example/alpha",
		Description:   "Synthetic plugin installed at the latest version offered by the marketplace.",
		LatestVersion: "1.0.0",
		Availability:  core.MarketplaceAvailability{Status: "available", Version: "1.0.0"},
		Versions:      []core.MarketplaceVersion{{Version: "1.0.0"}},
	}
	for _, tc := range visualLooks() {
		t.Run(tc.name, func(t *testing.T) {
			lang := tc.language
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(lang) },
				Language:       func() i18n.Language { return lang },
				SystemLanguage: lang,
				SystemDark:     func() bool { return tc.theme == "dark" },
				Marketplace: func(context.Context) (marketplace.Snapshot, error) {
					return marketplace.Snapshot{
						Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{installedPlugin}},
					}, nil
				},
				PluginState: func(id string) PluginState {
					if id == installedPlugin.ID {
						return PluginState{Installed: true, Version: "1.0.0"}
					}
					return PluginState{}
				},
				InstallPlugin:   func(core.MarketplacePlugin, PluginInstallFeedback) {},
				UninstallPlugin: func(string) {},
			}), Values{Language: lang.Code(), Theme: tc.theme})
			w.sess.page = pagePlugins
			w.pluginTab = pluginTabMarketplace
			w.market.selected = installedPlugin.ID
			config := w.config()
			config.Width, config.Height = 1100, 720
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			t.Cleanup(func() { w.install = nil })
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			waitSettingsEffect(t, d, "marketplace loaded", func() bool { return w.market.status == marketReady })
			settleVisualTransitions(t, d)
			if err := session.Screenshot(filepath.Join(out, "marketplace-uninstall-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			w.install = &pluginInstallDialog{name: "Busy", version: "1.0.0", open: false, background: true, cancel: func() {}}
			w.inv.Invalidate()
			settleVisualTransitions(t, d)
			if err := session.Screenshot(filepath.Join(out, "marketplace-uninstall-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
