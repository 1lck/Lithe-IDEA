package aiwindow

import (
	"errors"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// cliScene is a state of the Agents page over the CLI catalog (cliAgents): the page read the newest
// versions, and the user opened a row's details or a dialog.
type cliScene struct {
	id string
	// setUp changes what the fake Core and the fake host answer before the page opens.
	setUp func(h *cliHarness)
	// act brings the open page to the state the scene shows.
	act func(t *testing.T, h *cliHarness)
	// logged says a call fails on purpose, as an update that exits with a code does: the failure is
	// logged, and the scene shows what the window then says.
	logged bool
	// narrow says the visual capture also saves the scene at the window's minimum width.
	narrow bool
}

// cliInstallers has the fake host prepare the offers of Beta's two installers.
func cliInstallers(h *cliHarness) {
	h.cli.offers["install-beta"] = cliOffer("install-beta", false)
	h.cli.offers["install-beta-pkg"] = cliOffer("install-beta-pkg", true)
}

// cliScenes are the states of the page the newest-version check and the install area added. The
// overview shows every state at once: Alpha and Delta behind, Epsilon current, Zeta whose check
// failed and Beta whose CLI is missing. TestCLIScenesPaint paints them in both appearances and
// TestVisualCLI saves each as a screenshot.
func cliScenes() []cliScene {
	details := func(key string) func(t *testing.T, h *cliHarness) {
		return func(t *testing.T, h *cliHarness) { h.w.model.toggleAgentDetail(key) }
	}
	return []cliScene{
		{id: "cli-agents", narrow: true},
		{id: "cli-update-available", act: details(alphaKey)},
		{id: "cli-latest", act: details(epsilonKey)},
		{id: "cli-check-failed", act: details(zetaKey)},
		// A plugin that no longer lets Lithe run its CLI: the reason of the failed check changes.
		{id: "cli-check-refused", setUp: func(h *cliHarness) {
			h.source.versionSpecs[zetaKey] = versionSpec{failed: "agents.runNotGranted"}
		}, act: details(zetaKey)},
		// The check on opening is off in Settings and Core keeps no answer yet: the toolbar says so,
		// and Check for updates still asks.
		{id: "cli-check-off", setUp: func(h *cliHarness) {
			h.host.checkOff = true
			h.source.versionSpecs = map[string]versionSpec{}
		}},
		{id: "cli-update-all", narrow: true, act: func(t *testing.T, h *cliHarness) {
			h.w.model.askUpdate([]string{alphaKey, deltaKey})
		}},
		// Both ran: Alpha updated and Delta failed, which did not stop the dialog from ending.
		{id: "cli-update-finished", logged: true, setUp: func(h *cliHarness) {
			h.cli.outcomes[alphaKey] = fakeRun{lines: []string{"alpha: downloading 1.5.0", "alpha: updated to 1.5.0"}, version: "1.5.0"}
			h.cli.outcomes[deltaKey] = fakeRun{lines: []string{"delta: downloading 2.1.0", "delta: permission denied"}, exit: 1}
		}, act: func(t *testing.T, h *cliHarness) {
			m := h.w.model
			m.askUpdate([]string{alphaKey, deltaKey})
			m.runUpdates()
			settle(t, m)
		}},
		{id: "cli-install", setUp: cliInstallers, narrow: true, act: details(betaKey)},
		{id: "cli-install-dialog", setUp: cliInstallers, act: func(t *testing.T, h *cliHarness) {
			m := h.w.model
			m.toggleAgentDetail(betaKey)
			m.askInstall(betaKey, "install-beta-pkg")
			settle(t, m)
		}},
		{id: "cli-install-failed", logged: true, setUp: func(h *cliHarness) {
			cliInstallers(h)
			h.cli.installLines = []string{"beta-installer: fetching beta", "beta-installer: no such module"}
			h.cli.installErr = errors.New("installer exited with code 3")
		}, act: func(t *testing.T, h *cliHarness) {
			m := h.w.model
			m.askInstall(betaKey, "install-beta")
			settle(t, m)
			m.runInstall()
			settle(t, m)
		}},
	}
}

// Every CLI scene paints in both appearances and both languages. Run with -tags dev, Viva's attribute
// checks stop the paint at an attribute an element does not support.
func TestCLIScenesPaint(t *testing.T) {
	looks := []struct {
		language i18n.Language
		dark     bool
	}{{i18n.English, false}, {i18n.Chinese, false}, {i18n.English, true}, {i18n.Chinese, true}}
	for _, look := range looks {
		for _, scene := range cliScenes() {
			name := scene.id + "-" + look.language.Code()
			if look.dark {
				name += "-dark"
			}
			t.Run(name, func(t *testing.T) {
				h := newCLIHarness(t, look.language, look.dark, scene.setUp)
				driver, err := app.NewDriver(h.w.config(), nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(driver.Close)
				settle(t, h.w.model)
				if scene.act != nil {
					scene.act(t, h)
					settle(t, h.w.model)
				}
				if err := driver.Paint(); err != nil {
					t.Fatal(err)
				}
				if len(h.log.failures) != 0 && !scene.logged {
					t.Fatalf("calls failed: %v", h.log.failures)
				}
			})
		}
	}
}
