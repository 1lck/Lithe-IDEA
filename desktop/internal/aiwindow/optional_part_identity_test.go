package aiwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// openOptionalPartHarness opens a headless driver whose View renders body(w) followed by an
// unnamed ui.Text("after") and a clickable ui.Button("Trailing"). In -tags dev, any unconsumed
// ui.Part/ui.Key leaked from body triggers Viva's unusedName panic on the trailing Text.
func openOptionalPartHarness(t *testing.T, page Page, prepare func(*window), body func(*window)) (*window, *app.Driver, *hostLog, *int) {
	t.Helper()
	w, log := openScenario(t, i18n.English, false, page)
	w.model.start()
	settle(t, w.model)
	if prepare != nil {
		prepare(w)
	}
	w.look()
	trailingClicks := 0
	p := ui.NewPage(ui.PageConfig{
		View: func() {
			ui.Column().Fill().Children(func() {
				body(w)
				ui.Text("after")
				ui.Row().Children(func() {
					ui.Part("trailing")
					if ui.Button("Trailing").Clicked() {
						ui.After(func() { trailingClicks++ })
					}
				})
			})
		},
		Theme:       &w.theme,
		Background:  &w.background,
		Invalidator: &w.inv,
		BarStyle:    uistyle.Bars,
	})
	w.page = p
	config := desktop.Configure(p, app.Config{
		Title:       "test",
		Width:       windowWidth,
		Height:      windowHeight,
		Invalidator: &w.inv,
		OnWake:      w.model.drain,
	})
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
	return w, driver, log, &trailingClicks
}

func findDriverHit(t *testing.T, driver *app.Driver, label string) gfx.Hit {
	t.Helper()
	var target gfx.Hit
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() && !hit.Offscreen {
			target = hit
			found = true
		}
	}
	if !found {
		t.Fatalf("no hit labeled %q", label)
	}
	return target
}

func clickDriverLabel(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	target := findDriverHit(t, driver, label)
	if err := driver.Click(target.Bounds.X+target.Bounds.Width/2, target.Bounds.Y+target.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
}

func hasDriverLabel(driver *app.Driver, label string) bool {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			return true
		}
	}
	return false
}

func TestOptionalPartIdentityInDevMode(t *testing.T) {
	t.Run("sessions_row_not_resumable_inline_and_stacked", func(t *testing.T) {
		for _, layout := range []struct {
			name   string
			layout sessionLayout
		}{
			{"inline", sessionLayout{tokens: true, inline: true}},
			{"stacked", sessionLayout{tokens: false, inline: false}},
		} {
			t.Run(layout.name, func(t *testing.T) {
				session := testSession("a-1")
				resumed := 0
				resumeLabel := i18n.Shared(i18n.English, "desktop.aiWindow.sessions.resume")

				// Start with resumable == false (Resume callback nil).
				w, driver, _, clicks := openOptionalPartHarness(t, PageSessions, func(w *window) {
					w.model.opts.Resume = nil
				}, func(w *window) {
					w.sessionRow(session, layout.layout)
				})
				if hasDriverLabel(driver, resumeLabel) {
					t.Fatal("Resume button should be hidden when Resume callback is nil")
				}
				clickDriverLabel(t, driver, "Trailing")
				if *clicks != 1 {
					t.Fatalf("trailing clicks = %d, want 1", *clicks)
				}

				// Toggle resumable -> true: Resume button renders and clicks cleanly.
				w.model.opts.Resume = func(Resume) { resumed++ }
				paint(t, driver)
				clickDriverLabel(t, driver, resumeLabel)
				if resumed != 1 {
					t.Fatalf("resumed = %d, want 1", resumed)
				}

				// Toggle resumable -> false again: no leaked Part("resume"), Trailing stays clickable.
				w.model.opts.Resume = nil
				paint(t, driver)
				clickDriverLabel(t, driver, "Trailing")
				if *clicks != 2 {
					t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
				}
			})
		}
	})

	t.Run("folder_menu_without_reveal", func(t *testing.T) {
		cwd := testHome + "/work/atlas"
		revealed := 0
		copied := 0
		copyLabel := i18n.Shared(i18n.English, "desktop.aiWindow.sessions.copyPath")

		w, driver, _, clicks := openOptionalPartHarness(t, PageSessions, func(w *window) {
			w.model.opts.Reveal = nil
			w.model.opts.Clipboard = func(string) error { copied++; return nil }
			w.model.sessions.menu = cwd
			w.model.sessions.menuOpen = true
		}, func(w *window) {
			ui.PopupLayer(1)
			row := ui.Row().FillWidth().Height(28).Hit(ui.ID(), cwd)
			row.Children(func() {
				ui.Spacer()
				w.folderMenu(row, cwd)
			})
		})
		revealLabel := w.revealLabel()
		if hasDriverLabel(driver, revealLabel) {
			t.Fatal("Reveal item should be hidden when opts.Reveal is nil")
		}
		copyHitHidden := findDriverHit(t, driver, copyLabel)
		// First click outside dismisses ConsumeOutsidePress popover; second clicks Trailing.
		clickDriverLabel(t, driver, "Trailing")
		paint(t, driver)
		clickDriverLabel(t, driver, "Trailing")
		if *clicks != 1 {
			t.Fatalf("trailing clicks = %d, want 1", *clicks)
		}

		// Re-open menu with Reveal enabled: Copy Path precedes Reveal and keeps a stable
		// non-Reveal identity across toggles (while openOptionalPartHarness catches any
		// leaked Part("reveal") exiting the Popover when opts.Reveal is nil).
		w.model.sessions.menu, w.model.sessions.menuOpen = cwd, true
		w.model.opts.Reveal = func(string) error { revealed++; return nil }
		paint(t, driver)
		if !hasDriverLabel(driver, copyLabel) || !hasDriverLabel(driver, revealLabel) {
			t.Fatalf("expected Copy Path and Reveal items when opts.Reveal is set")
		}
		copyHitShown := findDriverHit(t, driver, copyLabel)
		revealHit := findDriverHit(t, driver, revealLabel)
		if copyHitHidden.ID == revealHit.ID || copyHitHidden.ID != copyHitShown.ID {
			t.Fatalf("Copy Path identity shifted or matched Reveal when opts.Reveal was nil: hidden=%+v shown=%+v reveal=%+v", copyHitHidden.ID, copyHitShown.ID, revealHit.ID)
		}
		clickDriverLabel(t, driver, revealLabel)
		settle(t, w.model)
		if revealed != 1 {
			t.Fatalf("revealed = %d, want 1", revealed)
		}

		w.model.sessions.menu, w.model.sessions.menuOpen = cwd, true
		w.model.opts.Reveal = nil
		paint(t, driver)
		clickDriverLabel(t, driver, copyLabel)
		if copied != 1 {
			t.Fatalf("copied = %d, want 1", copied)
		}
	})

	t.Run("consent_card_without_settings", func(t *testing.T) {
		waiting := testAgents()[:1]
		opened := 0
		settingsLabel := i18n.Shared(i18n.English, "desktop.agents.history.openSettings")

		w, driver, _, clicks := openOptionalPartHarness(t, PageSessions, func(w *window) {
			w.model.opts.OpenSessionSettings = nil
		}, func(w *window) {
			w.consentCard(waiting, false)
		})
		if hasDriverLabel(driver, settingsLabel) {
			t.Fatal("Open Settings button should be hidden when OpenSessionSettings is nil")
		}
		clickDriverLabel(t, driver, "Trailing")
		if *clicks != 1 {
			t.Fatalf("trailing clicks = %d, want 1", *clicks)
		}

		w.model.opts.OpenSessionSettings = func() { opened++ }
		paint(t, driver)
		clickDriverLabel(t, driver, settingsLabel)
		if opened != 1 {
			t.Fatalf("opened = %d, want 1", opened)
		}

		w.model.opts.OpenSessionSettings = nil
		paint(t, driver)
		clickDriverLabel(t, driver, "Trailing")
		if *clicks != 2 {
			t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
		}
	})

	t.Run("error_banner_without_retry", func(t *testing.T) {
		retried := 0
		var retryFn func()
		retryLabel := i18n.Shared(i18n.English, "desktop.aiWindow.retry")

		_, driver, _, clicks := openOptionalPartHarness(t, PageUsage, nil, func(w *window) {
			w.errorBanner("agentUsage.notConfigured", retryFn)
		})
		if hasDriverLabel(driver, retryLabel) {
			t.Fatal("Retry button should be hidden when retry callback is nil")
		}
		clickDriverLabel(t, driver, "Trailing")
		if *clicks != 1 {
			t.Fatalf("trailing clicks = %d, want 1", *clicks)
		}

		retryFn = func() { retried++ }
		paint(t, driver)
		clickDriverLabel(t, driver, retryLabel)
		if retried != 1 {
			t.Fatalf("retried = %d, want 1", retried)
		}

		retryFn = nil
		paint(t, driver)
		clickDriverLabel(t, driver, "Trailing")
		if *clicks != 2 {
			t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
		}
	})

	t.Run("price_row_without_custom_price_remove", func(t *testing.T) {
		alpha := testAgents()[0]
		set := false
		editLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.priceEdit")
		removeLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.priceRemove")

		w, driver, _, clicks := openOptionalPartHarness(t, PageUsage, func(w *window) {
			w.model.pricing.prices.agent = alpha.Key
		}, func(w *window) {
			w.priceRow(alpha, "test-model-small", nil, agents.Price{Input: 1, Output: 2}, set)
		})
		if hasDriverLabel(driver, removeLabel) {
			t.Fatal("Remove price button should be hidden when set is false")
		}
		if !hasDriverLabel(driver, editLabel) {
			t.Fatal("Edit price button should be shown")
		}
		clickDriverLabel(t, driver, "Trailing")
		if *clicks != 1 {
			t.Fatalf("trailing clicks = %d, want 1", *clicks)
		}

		// Toggle set -> true and verify Remove renders, then toggle back to false.
		set = true
		paint(t, driver)
		if !hasDriverLabel(driver, removeLabel) {
			t.Fatal("Remove price button should be shown when set is true")
		}
		clickDriverLabel(t, driver, editLabel)
		paint(t, driver)
		if w.model.pricing.prices.edit == nil {
			t.Fatal("Edit price button did not open editor dialog")
		}
		w.model.pricing.prices.edit = nil

		set = false
		paint(t, driver)
		clickDriverLabel(t, driver, "Trailing")
		if *clicks != 2 {
			t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
		}
	})
}
