package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/vivaui/viva/app"
)

type updateAllFixture struct {
	mu       sync.Mutex
	facts    []PluginFacts
	enabled  map[string]bool
	index    core.MarketplaceIndex
	installs []string
	feedback map[string]PluginInstallFeedback
	started  chan string
}

func newUpdateAllFixture() *updateAllFixture {
	return &updateAllFixture{
		facts: []PluginFacts{
			{ID: "dev.lithe.test.alpha", Name: "Alpha", Vendor: "Test", Version: "1.0.0", Source: PluginSourceMarketplace},
			{ID: "dev.lithe.test.beta", Name: "Beta", Vendor: "Test", Version: "1.0.0", Source: PluginSourceMarketplace},
			{ID: "dev.lithe.test.gamma", Name: "Gamma", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk},
			{ID: "dev.lithe.test.delta", Name: "Delta", Vendor: "Test", Version: "1.0.0", Source: PluginSourceMarketplace},
			{ID: "dev.lithe.test.current", Name: "Current", Vendor: "Test", Version: "1.0.0", Source: PluginSourceMarketplace},
		},
		enabled: map[string]bool{
			"dev.lithe.test.alpha":   true,
			"dev.lithe.test.beta":    true,
			"dev.lithe.test.gamma":   false,
			"dev.lithe.test.delta":   true,
			"dev.lithe.test.current": true,
		},
		index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{
			{ID: "dev.lithe.test.alpha", Name: "Alpha", LatestVersion: "2.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "2.0.0"}, Versions: []core.MarketplaceVersion{{Version: "2.0.0"}, {Version: "1.0.0"}}},
			{ID: "dev.lithe.test.beta", Name: "Beta", LatestVersion: "2.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "2.0.0"}, Versions: []core.MarketplaceVersion{{Version: "2.0.0"}, {Version: "1.0.0"}}},
			{ID: "dev.lithe.test.gamma", Name: "Gamma", LatestVersion: "2.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "2.0.0"}, Versions: []core.MarketplaceVersion{{Version: "2.0.0"}, {Version: "1.0.0"}}},
			{ID: "dev.lithe.test.delta", Name: "Delta", LatestVersion: "2.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "2.0.0"}, Versions: []core.MarketplaceVersion{{Version: "2.0.0"}, {Version: "1.0.0"}}},
			{ID: "dev.lithe.test.current", Name: "Current", LatestVersion: "1.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "1.0.0"}, Versions: []core.MarketplaceVersion{{Version: "1.0.0"}}},
		}},
		feedback: make(map[string]PluginInstallFeedback),
		started:  make(chan string, 16),
	}
}

func (f *updateAllFixture) window() *window {
	return newWindow(NewController(Options{
		Language: func() i18n.Language { return i18n.English },
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			return marketplace.Snapshot{Index: f.index}, nil
		},
		InstalledPlugins: func() []PluginFacts { return f.facts },
		PluginState: func(id string) PluginState {
			for _, fact := range f.facts {
				if fact.ID == id {
					return PluginState{Installed: true, Version: fact.Version, Enabled: f.enabled[id]}
				}
			}
			return PluginState{}
		},
		InstallPlugin: func(plugin core.MarketplacePlugin, feedback PluginInstallFeedback) {
			f.mu.Lock()
			f.installs = append(f.installs, plugin.ID)
			f.feedback[plugin.ID] = feedback
			f.mu.Unlock()
			f.started <- plugin.ID
		},
	}), Values{})
}

func (f *updateAllFixture) getFeedback(t *testing.T, d *windowDriver, id string) PluginInstallFeedback {
	t.Helper()
	var got string
	var ok bool
	d.until(id+" to start", func() bool {
		select {
		case got = <-f.started:
			ok = true
			return true
		default:
			return false
		}
	})
	if !ok || got != id {
		t.Fatalf("started plugin %q, want %q", got, id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.feedback[id]
}

func TestInstalledTabUpdateAllButtonReflectsAvailableUpdates(t *testing.T) {
	f := newUpdateAllFixture()
	w := f.window()
	w.sess.page = pagePlugins
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the marketplace index", func() bool { return w.market.status == marketReady })
	d.pump()

	buttonLabel := i18n.SharedFormat(i18n.English, "desktop.marketplace.updateAll", map[string]string{"count": "4"})
	if !d.has(buttonLabel) {
		t.Fatalf("missing Update All button %q", buttonLabel)
	}

	// Filtering the sidebar list (e.g. to Disabled) must still show the full Update All count.
	d.click(i18n.Shared(i18n.English, "native.disabled.variant2"))
	d.pump()
	if !d.has(buttonLabel) {
		t.Fatalf("Update All button disappeared after filtering")
	}

	// When no installed plugins have updates, the Update All button must be hidden.
	f.index = core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{
		{ID: "dev.lithe.test.current", Name: "Current", LatestVersion: "1.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "1.0.0"}, Versions: []core.MarketplaceVersion{{Version: "1.0.0"}}},
	}}
	w.refreshMarket()
	d.until("updated marketplace index", func() bool {
		return w.market.status == marketReady && len(w.installedUpdates(f.facts)) == 0
	})
	d.pump()
	if d.has(buttonLabel) {
		t.Fatal("Update All button shown when no updates exist")
	}
}

func TestInstalledUpdateAllFlowHandlesReuseSkipApproveFailureAndRetry(t *testing.T) {
	f := newUpdateAllFixture()
	w := f.window()
	w.sess.page = pagePlugins
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the marketplace index", func() bool { return w.market.status == marketReady })
	d.pump()

	words := func(key string) string { return i18n.Shared(i18n.English, key) }
	d.click(i18n.SharedFormat(i18n.English, "desktop.marketplace.updateAll", map[string]string{"count": "4"}))
	d.pump()
	if !d.text(words("desktop.marketplace.updateAllTitle")) {
		t.Fatal("confirmation modal did not open")
	}
	d.click(words("desktop.marketplace.updateAllStart"))
	d.pump()

	runWorker := func(t *testing.T, fn func()) <-chan struct{} {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			fn()
		}()
		t.Cleanup(func() {
			w.dismissUpdateAll()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("update worker did not exit")
			}
		})
		return done
	}

	// 1. Alpha: reused=true -> auto-approves without prompting.
	alphaFB := f.getFeedback(t, d, "dev.lithe.test.alpha")
	if !alphaFB.ReuseInstalledApproval {
		t.Fatal("ReuseInstalledApproval was false")
	}
	alphaDone := runWorker(t, func() {
		if !alphaFB.Review("2.0.0", plugintrust.Review{}, true) {
			t.Error("alpha Review returned false despite reused=true")
			return
		}
		alphaFB.Finish(false)
	})
	select {
	case <-alphaDone:
	case <-time.After(5 * time.Second):
		t.Fatal("alpha did not finish")
	}
	d.pump()

	// 2. Beta: reused=false -> pauses for confirmation -> user clicks Skip.
	betaFB := f.getFeedback(t, d, "dev.lithe.test.beta")
	betaDecision := make(chan bool, 1)
	betaDone := runWorker(t, func() {
		betaDecision <- betaFB.Review("2.0.0", plugintrust.Review{Permissions: []string{"example.beta"}}, false)
	})
	d.until("beta review", func() bool { return d.text("example.beta") })
	d.click(words("desktop.marketplace.updateAllSkip"))
	select {
	case approved := <-betaDecision:
		if approved {
			t.Fatal("skipped plugin was approved")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("beta review did not unblock after Skip")
	}
	select {
	case <-betaDone:
	case <-time.After(5 * time.Second):
		t.Fatal("beta worker did not exit")
	}
	d.pump()

	// 3. Gamma (disabled plugin): reused=false -> pauses -> user clicks Install.
	gammaFB := f.getFeedback(t, d, "dev.lithe.test.gamma")
	gammaDecision := make(chan bool, 1)
	gammaDone := runWorker(t, func() {
		approved := gammaFB.Review("2.0.0", plugintrust.Review{
			Permissions: []string{"example.gamma"},
			Programs:    []json.RawMessage{json.RawMessage(`{"kind":"packagedBackend","path":"bin/gamma"}`)},
		}, false)
		gammaDecision <- approved
		if approved {
			gammaFB.Finish(false)
		}
	})
	d.until("gamma review", func() bool { return d.text("example.gamma") })
	d.click(words("desktop.marketplace.confirmInstall"))
	select {
	case approved := <-gammaDecision:
		if !approved {
			t.Fatal("gamma install was not approved")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("gamma review did not unblock after Install")
	}
	select {
	case <-gammaDone:
	case <-time.After(5 * time.Second):
		t.Fatal("gamma worker did not exit")
	}
	d.pump()

	// 4. Delta: fails download.
	deltaFB := f.getFeedback(t, d, "dev.lithe.test.delta")
	deltaFB.Failure(errors.New("timeout"))
	deltaFB.Finish(true)
	d.pump()

	summary := i18n.SharedFormat(i18n.English, "desktop.marketplace.updateAllSummary", map[string]string{
		"updated": "2",
		"skipped": "1",
		"failed":  "1",
	})
	d.until("batch summary", func() bool { return d.text(words("desktop.marketplace.updateAllFinished")) && d.text(summary) })
	if !d.has(words("desktop.marketplace.updateAllRetryFailed")) {
		t.Fatal("Retry Failed button missing")
	}

	// Retry Failed should only re-run Delta.
	d.click(words("desktop.marketplace.updateAllRetryFailed"))
	d.pump()
	retryDeltaFB := f.getFeedback(t, d, "dev.lithe.test.delta")
	retryDeltaFB.Finish(false)
	d.pump()

	retrySummary := i18n.SharedFormat(i18n.English, "desktop.marketplace.updateAllSummary", map[string]string{
		"updated": "1",
		"skipped": "0",
		"failed":  "0",
	})
	d.until("retry summary", func() bool { return d.text(words("desktop.marketplace.updateAllComplete")) && d.text(retrySummary) })
	d.click(words("ui.done"))
	d.pump()
	if w.updateAll != nil {
		t.Fatal("Done did not close the update-all modal")
	}
}

func TestInstalledUpdateAllCancelAllAbortsRemainingPlugins(t *testing.T) {
	for _, phase := range []string{"downloading", "review"} {
		t.Run(phase, func(t *testing.T) {
			f := newUpdateAllFixture()
			w := f.window()
			w.sess.page = pagePlugins
			d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
			d.until("the marketplace index", func() bool { return w.market.status == marketReady })
			d.pump()

			words := func(key string) string { return i18n.Shared(i18n.English, key) }
			d.click(i18n.SharedFormat(i18n.English, "desktop.marketplace.updateAll", map[string]string{"count": "4"}))
			d.click(words("desktop.marketplace.updateAllStart"))
			d.pump()

			alphaFB := f.getFeedback(t, d, "dev.lithe.test.alpha")
			if phase == "review" {
				decision := make(chan bool, 1)
				done := make(chan struct{})
				go func() {
					defer close(done)
					decision <- alphaFB.Review("2.0.0", plugintrust.Review{Permissions: []string{"example.alpha"}}, false)
				}()
				t.Cleanup(func() {
					w.dismissUpdateAll()
					select {
					case <-done:
					case <-time.After(5 * time.Second):
						t.Error("review goroutine did not exit")
					}
				})
				d.until("alpha review", func() bool { return d.text("example.alpha") })
				d.click(words("desktop.marketplace.updateAllCancelAll"))
				select {
				case approved := <-decision:
					if approved {
						t.Fatal("cancelled review approved installation")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("cancelled review did not unblock")
				}
			} else {
				d.click(words("desktop.marketplace.updateAllCancelAll"))
				select {
				case <-alphaFB.Context.Done():
				case <-time.After(5 * time.Second):
					t.Fatal("Cancel All did not cancel the active context")
				}
			}
			d.pump()
			if w.updateAll != nil {
				t.Fatal("Cancel All left the modal open")
			}
			f.mu.Lock()
			count := len(f.installs)
			f.mu.Unlock()
			if count != 1 {
				t.Fatalf("installs = %d, want 1 (remaining plugins must not start)", count)
			}
		})
	}
}
