package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// openOptionalPartPage opens a headless settings driver whose View declares body(w) followed by
// an unnamed ui.Text("after") and a clickable ui.Button("Trailing"). In -tags dev, any unconsumed
// ui.Part/ui.Key leaked from body triggers Viva's unusedName panic on the trailing Text.
func openOptionalPartPage(t *testing.T, opts Options, prepare func(*window), body func(*window)) (*window, *windowDriver, *int) {
	t.Helper()
	w := newWindow(NewController(opts), Values{Theme: "dark", Language: "en"})
	if prepare != nil {
		prepare(w)
	}
	w.prepare(gfx.Size{Width: 960, Height: 700})
	trailingClicks := 0
	p := ui.NewPage(ui.PageConfig{
		View: func() {
			w.prepare(gfx.Size{Width: 960, Height: 700})
			ui.Column().Fill().Children(func() {
				body(w)
				ui.Text("after")
				ui.Row().Children(func() {
					ui.Part("trailing")
					if ui.Button("Trailing").Clicked() {
						trailingClicks++
					}
				})
			})
		},
		Theme:            &w.theme,
		Background:       &w.background,
		Invalidator:      &w.inv,
		BarStyle:         uistyle.Bars,
		EllipsisTooltips: true,
	})
	w.page = p
	config := desktop.Configure(p, app.Config{
		Title:       "test",
		Width:       960,
		Height:      700,
		Invalidator: &w.inv,
		OnWake:      w.wake,
	})
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return w, &windowDriver{t: t, w: w, driver: driver}, &trailingClicks
}

func TestOptionalPartIdentityInDevMode(t *testing.T) {
	t.Run("workbench_background_without_remove_wide_and_narrow", func(t *testing.T) {
		for _, narrow := range []bool{false, true} {
			name := "wide"
			if narrow {
				name = "narrow"
			}
			t.Run(name, func(t *testing.T) {
				state := WorkbenchBackground{Status: en("native.noBackgroundImageSelected")}
				chosen, removed := 0, 0
				opts := Options{
					WorkbenchBackground:       func(i18n.Language) WorkbenchBackground { return state },
					ChooseWorkbenchBackground: func() { chosen++ },
					RemoveWorkbenchBackground: func() { removed++ },
				}
				_, d, clicks := openOptionalPartPage(t, opts, nil, func(w *window) {
					w.workbenchBackgroundRows(narrow)
				})
				removeLabel := en("desktop.workbenchBackground.remove")
				chooseLabel := en("native.chooseImage")
				if d.has(removeLabel) {
					t.Fatal("Remove button should be hidden when background.Set is false")
				}
				d.click("Trailing")
				if *clicks != 1 {
					t.Fatalf("trailing clicks = %d, want 1", *clicks)
				}
				d.click(chooseLabel)
				if chosen != 1 {
					t.Fatalf("choose clicks = %d, want 1", chosen)
				}

				// Toggle Set -> true: Remove appears and clicks cleanly.
				state = WorkbenchBackground{Set: true, Status: "bg.png"}
				d.w.inv.Invalidate()
				d.pump()
				if !d.has(removeLabel) {
					t.Fatal("Remove button should appear when background.Set is true")
				}
				d.click(removeLabel)
				if removed != 1 {
					t.Fatalf("remove clicks = %d, want 1", removed)
				}

				// Toggle Set -> false again: no Part("background-remove") leak, Trailing clickable.
				state = WorkbenchBackground{Set: false, Status: en("native.noBackgroundImageSelected")}
				d.w.inv.Invalidate()
				d.pump()
				if d.has(removeLabel) {
					t.Fatal("Remove button should be hidden again")
				}
				d.click("Trailing")
				if *clicks != 2 {
					t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
				}
			})
		}
	})

	t.Run("languages_empty_without_marketplace", func(t *testing.T) {
		browseLabel := en("desktop.languageSettings.browse")
		opts := Options{Marketplace: nil}
		w, d, clicks := openOptionalPartPage(t, opts, nil, func(w *window) {
			w.languagesEmpty(i18n.English)
		})
		if d.has(browseLabel) {
			t.Fatal("Browse marketplace button should be hidden when Marketplace is nil")
		}
		d.click("Trailing")
		if *clicks != 1 {
			t.Fatalf("trailing clicks = %d, want 1", *clicks)
		}

		// Toggle Marketplace -> non-nil, click Browse, then toggle back to nil.
		w.ctrl.opts.Marketplace = func(context.Context) (marketplace.Snapshot, error) { return marketplace.Snapshot{}, nil }
		w.inv.Invalidate()
		d.pump()
		if !d.has(browseLabel) {
			t.Fatal("Browse marketplace button should show when Marketplace is non-nil")
		}
		d.click(browseLabel)
		if w.sess.page != pagePlugins || w.pluginTab != pluginTabMarketplace {
			t.Fatalf("page=%v tab=%v, want pagePlugins marketplace", w.sess.page, w.pluginTab)
		}

		w.ctrl.opts.Marketplace = nil
		w.inv.Invalidate()
		d.pump()
		d.click("Trailing")
		if *clicks != 2 {
			t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
		}
	})

	t.Run("stepping_without_restore", func(t *testing.T) {
		var saved []core.DebugSteppingFilters
		w := newWindow(NewController(Options{
			SteppingAdapters: func(context.Context) ([]SteppingAdapter, error) {
				return []SteppingAdapter{{
					ID:       "dev.lithe.test.debugger",
					Name:     "Test Debugger",
					Defaults: core.DebugSteppingFilters{ClassNameFilters: []string{"test.*"}, SkipSynthetics: true},
				}}, nil
			},
			NormalizeSteppingFilters: func(_ context.Context, _ string, filters core.DebugSteppingFilters) (core.DebugSteppingFilters, error) {
				return filters, nil
			},
			SetSteppingFilters: func(_ string, filters *core.DebugSteppingFilters) {
				if filters != nil {
					saved = append(saved, *filters)
				}
			},
		}), Values{})
		w.sess.page = pageDebuggers
		d := openWindow(t, w)
		d.until("debuggers loaded", func() bool { return w.stepping.loaded })
		d.pump()

		restoreLabel := en("desktop.settings.stepping.restoreDefaults")
		if d.has(restoreLabel) {
			t.Fatal("Restore defaults should be hidden while using defaults")
		}
		// Toggle customized -> true by flipping a switch, verify Restore defaults clicks cleanly,
		// then verify customized -> false keeps adjacent switches clickable.
		d.click(en("desktop.settings.stepping.skipConstructors"))
		d.pump()
		if !d.has(restoreLabel) {
			t.Fatal("Restore defaults should appear once customized")
		}
		d.click(restoreLabel)
		d.pump()
		if d.has(restoreLabel) {
			t.Fatal("Restore defaults should hide again after restoring defaults")
		}
		d.click(en("desktop.settings.stepping.skipConstructors"))
		d.pump()
		if !d.has(restoreLabel) || len(saved) != 0 {
			t.Fatalf("adjacent switch click failed or saved unexpectedly: hasRestore=%v saved=%v", d.has(restoreLabel), saved)
		}
	})

	t.Run("toolchains_banner_and_problem_without_optional_actions", func(t *testing.T) {
		untrusted := toolchain.Snapshot{
			Root:               "/fixture/project",
			Directory:          ".",
			ProjectCodeAllowed: false,
			Tools: []toolchain.Tool{{
				ID:             "dev.lithe.test.toolchain:tool",
				DisplayName:    "Test Tool",
				PluginID:       "dev.lithe.test.toolchain",
				ManagedRuntime: true,
				Project:        []core.ToolchainProjectCandidate{{Path: "tool.toml", Reason: "projectCodeRequiresAction"}},
			}},
		}
		loader := &fakeToolchainLoader{snapshot: untrusted}

		t.Run("notices_banner_without_trust_effect", func(t *testing.T) {
			w, d, clicks := openOptionalPartPage(t, Options{Toolchains: loader}, func(w *window) {
				w.toolchains.scope = scopeProject
				scope := w.toolchains.current()
				scope.loaded = true
				scope.snapshot = untrusted
				w.toolchains.trustEffect = nil
			}, func(w *window) {
				w.toolchainsNotices(i18n.English, w.toolchains.current())
			})
			trustLabel := en("desktop.buildSettings.trustProject")
			if d.has(trustLabel) {
				t.Fatal("banner trust button should be hidden when trustEffect is nil")
			}
			d.click("Trailing")
			if *clicks != 1 {
				t.Fatalf("trailing clicks = %d, want 1", *clicks)
			}

			// Restore trustEffect and verify button shows and toggles off cleanly.
			triggered := 0
			w.toolchains.trustEffect = ui.NewEffect[toolchain.Snapshot, int](func(context.Context) (toolchain.Snapshot, error) {
				triggered++
				return untrusted, nil
			})
			w.inv.Invalidate()
			d.pump()
			if !d.has(trustLabel) {
				t.Fatal("banner trust button should appear when trustEffect is non-nil")
			}
			w.toolchains.trustEffect = nil
			w.inv.Invalidate()
			d.pump()
			d.click("Trailing")
			if *clicks != 2 {
				t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
			}
			_ = triggered
		})

		t.Run("problem_without_trust_and_prepare_runtime", func(t *testing.T) {
			reason := "notFound"
			var entry *toolchainEntry
			w, d, clicks := openOptionalPartPage(t, Options{Toolchains: loader}, func(w *window) {
				w.toolchains.trustEffect = nil
				w.toolchains.runtimeEffect = nil
				entry = &toolchainEntry{tool: untrusted.Tools[0]}
			}, func(w *window) {
				w.toolchainProblem(i18n.English, w.toolchains.current(), entry, toolchainResult{reason: reason}, "warning", "Test Tool", "Test Plugin")
			})
			prepareLabel := en("desktop.toolchains.prepareRuntime")
			trustLabel := en("desktop.buildSettings.trustProject")
			if d.has(prepareLabel) || d.has(trustLabel) {
				t.Fatal("trust and prepare-runtime buttons should both be hidden")
			}
			d.click("Trailing")
			if *clicks != 1 {
				t.Fatalf("trailing clicks = %d, want 1", *clicks)
			}

			// trust = true, prepareRuntime = false: Part("prepare-runtime") must not leak.
			reason = "projectCodeRequiresAction"
			w.toolchains.trustEffect = ui.NewEffect[toolchain.Snapshot, int](func(context.Context) (toolchain.Snapshot, error) {
				return untrusted, nil
			})
			w.inv.Invalidate()
			d.pump()
			if !d.has(trustLabel) || d.has(prepareLabel) {
				t.Fatalf("expected trust=%v prepare=%v", d.has(trustLabel), d.has(prepareLabel))
			}
			d.click("Trailing")
			if *clicks != 2 {
				t.Fatalf("trailing clicks with trust only = %d, want 2", *clicks)
			}

			// trust = false, prepareRuntime = true -> then back to false.
			reason = "notFound"
			w.toolchains.trustEffect = nil
			w.toolchains.runtimeEffect = ui.NewEffect[toolchain.Snapshot, int](func(context.Context) (toolchain.Snapshot, error) {
				return untrusted, nil
			})
			w.inv.Invalidate()
			d.pump()
			if d.has(trustLabel) || !d.has(prepareLabel) {
				t.Fatalf("expected trust=false prepare=true, got trust=%v prepare=%v", d.has(trustLabel), d.has(prepareLabel))
			}
			w.toolchains.runtimeEffect = nil
			w.inv.Invalidate()
			d.pump()
			d.click("Trailing")
			if *clicks != 3 {
				t.Fatalf("trailing clicks after hide = %d, want 3", *clicks)
			}
		})
	})

	t.Run("remote_trust_shared_path_and_unloaded_error", func(t *testing.T) {
		t.Run("duplicate_path_across_targets", func(t *testing.T) {
			loader := &fakeRemoteTrustLoader{}
			loader.set(
				core.RemoteWorkspaceTrustTarget{
					Target:            json.RawMessage(devboxTarget),
					Label:             "Dev box",
					TrustedWorkspaces: []string{"/srv/app"},
				},
				core.RemoteWorkspaceTrustTarget{
					Target:            json.RawMessage(labTarget),
					Label:             "Lab box",
					TrustedWorkspaces: []string{"/srv/app"},
				},
			)
			_, d, _ := remoteTrustWindow(t, loader)
			if !d.text("Dev box") || !d.text("Lab box") {
				t.Fatal("expected both remote target groups to render")
			}
			d.removeRemoteRecords(1)
			if got := revokedEntries(d.w.toolchains.remote); len(got) != 1 {
				t.Fatalf("revoked = %v, want 1 entry on second target", got)
			}
		})

		t.Run("unloaded_failure_and_groups_toggle", func(t *testing.T) {
			loader := &fakeRemoteTrustLoader{}
			loader.set(devboxRecords(), labRecords())
			w, d, clicks := openOptionalPartPage(t, Options{Toolchains: loader}, func(w *window) {
				r := w.toolchains.remote
				r.loaded = false
				r.readFailed = errors.New("boom")
			}, func(w *window) {
				w.trustedLocationsPage()
			})
			d.click("Trailing")
			if *clicks != 1 {
				t.Fatalf("trailing clicks = %d, want 1", *clicks)
			}

			r := w.toolchains.remote
			r.readFailed = nil
			r.loaded = true
			r.source.State.Document.Targets = []core.RemoteWorkspaceTrustTarget{devboxRecords(), labRecords()}
			w.inv.Invalidate()
			d.pump()
			if !d.text("Dev box") || !d.text("lab → docker:web") {
				t.Fatal("expected remote trust groups after load")
			}

			r.loaded = false
			r.readFailed = errors.New("boom")
			w.inv.Invalidate()
			d.pump()
			d.click("Trailing")
			if *clicks != 2 {
				t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
			}

			// Direct remoteTrustList check with !loaded && readFailed != nil must emit no leaked Part.
			_, listDriver, listClicks := openOptionalPartPage(t, Options{Toolchains: loader}, func(w *window) {
				w.toolchains.remote.loaded = false
				w.toolchains.remote.readFailed = errors.New("boom")
			}, func(w *window) {
				w.remoteTrustList(i18n.English, w.toolchains.remote)
			})
			listDriver.click("Trailing")
			if *listClicks != 1 {
				t.Fatalf("direct remoteTrustList trailing clicks = %d, want 1", *listClicks)
			}
		})
	})

	t.Run("remote_workspace_idle_timeout_row", func(t *testing.T) {
		loader := newCorePreferencesLoader(t)
		w, d, clicks := openOptionalPartPage(t, Options{Toolchains: loader}, func(w *window) {
			w.toolchains.prefs.source.Saved.State.Closing.IdleTimeoutSeconds = 300
		}, func(w *window) {
			w.remoteIdleTimeoutRow(i18n.English, w.toolchains.prefs)
		})
		if !d.text(remoteDuration(i18n.English, 300)) {
			t.Fatal("expected idle timeout duration to render")
		}
		d.click("Trailing")
		if *clicks != 1 {
			t.Fatalf("trailing clicks = %d, want 1", *clicks)
		}

		w.toolchains.prefs.source.Saved.State.Closing.IdleTimeoutSeconds = 0
		w.inv.Invalidate()
		d.pump()
		d.click("Trailing")
		if *clicks != 2 {
			t.Fatalf("trailing clicks when idle timeout hidden = %d, want 2", *clicks)
		}
	})
}
