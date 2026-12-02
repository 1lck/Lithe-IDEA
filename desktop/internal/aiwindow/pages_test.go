package aiwindow

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// pageScenario puts the window on one page, tab or dialog over the synthetic data.
type pageScenario struct {
	id    string
	page  Page
	setUp func(m *Model)
	// captured scenarios are the ones the visual capture saves as screenshots.
	captured bool
}

// pageScenarios are every page, tab and dialog of the window: the visual capture saves the
// captured ones, and TestEveryPagePaints paints all of them.
func pageScenarios() []pageScenario {
	return []pageScenario{
		{id: "sessions", page: PageSessions, captured: true, setUp: func(m *Model) { m.toggleFolder(testHome + "/work/atlas") }},
		{id: "sessions-detail", page: PageSessions, captured: true, setUp: func(m *Model) {
			m.toggleFolder(testHome + "/work/atlas")
			m.wait()
			m.toggleDetail(m.sessions.folderSessions(testHome + "/work/atlas")[0])
		}},
		{id: "sessions-agent", page: PageSessions, setUp: func(m *Model) { m.showAgent(alphaKey) }},
		{id: "agents", page: PageAgents, captured: true},
		{id: "providers", page: PageProviders, captured: true},
		{id: "providers-open", page: PageProviders, captured: true, setUp: func(m *Model) {
			for _, group := range providerGroups(m.providers.summaries) {
				m.providers.toggleProvider(group.name)
			}
		}},
		{id: "library-instructions", page: PageLibrary, captured: true},
		{id: "library-instructions-new-set", page: PageLibrary, setUp: func(m *Model) { m.newSet() }},
		{id: "library-confirm", page: PageLibrary, setUp: func(m *Model) {
			m.ask("Replace the file?", "It has lines Lithe did not write.", "Replace", func() {})
		}},
		{id: "library-servers", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(libraryServers) }},
		{id: "library-server-dialog", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.openServer("docs-search")
		}},
		{id: "library-server-new", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.openServer("")
		}},
		{id: "library-servers-found", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.library.foundOpen[libraryServers] = true
		}},
		{id: "library-toast", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.written("Written to Alpha Agent")
		}},
		{id: "library-skills", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(librarySkills) }},
		{id: "library-hooks", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(libraryHooks) }},
		{id: "library-hook-dialog", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryHooks)
			m.openHook("hook-1")
		}},
		{id: "library-hook-new", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryHooks)
			m.openHook("")
		}},
		{id: "usage-overview", page: PageUsage, captured: true},
		{id: "usage-overview-reset", page: PageUsage, captured: true, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.limits = testResetLimits()
			source.mu.Unlock()
			m.refresh()
		}},
		// The chart's metrics, lines, splits and ranges, and the filters over them.
		{id: "usage-overview-speed-line", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.usage.metric, m.usage.line = metricSpeed, true
		}},
		{id: "usage-overview-cost-by-provider", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.usage.metric = metricCost
			m.setSplit(splitProvider)
		}},
		{id: "usage-overview-first-token-by-agent", page: PageUsage, setUp: func(m *Model) {
			m.usage.metric = metricFirstToken
			m.setSplit(splitAgent)
		}},
		{id: "usage-overview-requests-by-model-provider", page: PageUsage, setUp: func(m *Model) {
			m.usage.metric = metricRequests
			m.setSplit(splitModelProvider)
		}},
		{id: "usage-overview-today", page: PageUsage, captured: true, setUp: func(m *Model) { m.setPeriod(periodToday) }},
		{id: "usage-overview-all-time", page: PageUsage, setUp: func(m *Model) { m.setPeriod(periodAll) }},
		{id: "usage-overview-custom", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.setCustomRange(novDay(24), novDay(27))
		}},
		{id: "usage-overview-filtered", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.setFilter(usageFilter{providers: []string{"second-provider"}, outcome: outcomeSucceeded})
		}},
		{id: "usage-overview-filtered-empty", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.setFilter(usageFilter{models: []string{"no-such-model"}})
		}},
		{id: "usage-overview-refresh-every-minute", page: PageUsage, setUp: func(m *Model) {
			m.setRefreshInterval(time.Minute)
			m.usage.export = exportModel{phase: exportSaved, rows: 12, total: 12}
		}},
		{id: "usage-overview-export-failed", page: PageUsage, setUp: func(m *Model) {
			m.usage.export = exportModel{phase: exportFailed, code: "unknown"}
		}},
		{id: "usage-requests", page: PageUsage, captured: true, setUp: func(m *Model) { m.showUsageTab(usageRequests) }},
		{id: "usage-requests-failed", page: PageUsage, setUp: func(m *Model) {
			m.showUsageTab(usageRequests)
			m.wait()
			m.showRequests(true, nil)
		}},
		{id: "usage-request-detail", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.showUsageTab(usageRequests)
			m.wait()
			picked := m.usage.requests.list.Calls[0]
			m.usage.requests.detail = &picked
		}},
		{id: "usage-sessions", page: PageUsage, captured: true, setUp: func(m *Model) { m.showUsageTab(usageSessions) }},
	}
}

// openScenario builds the production window for one scenario in a language and appearance and
// starts its model; the caller opens a driver over its config and settles the scenario.
func openScenario(t *testing.T, language i18n.Language, dark bool, page Page) (*window, *hostLog) {
	t.Helper()
	log := &hostLog{}
	opts := testOptions(newFakeSource(), log)
	opts.Language = func() i18n.Language { return language }
	opts.Dark = func() bool { return dark }
	w := &window{ctrl: NewController(opts)}
	w.model = newModel(opts, page, func() { w.inv.Invalidate() })
	t.Cleanup(func() {
		w.model.close()
		w.model.running.Wait()
	})
	return w, log
}

// Every page, tab and dialog paints in both appearances. Run with -tags dev (scripts/desktop/check.sh
// does), Viva's attribute checks stop the paint at an attribute an element does not support, which
// is a panic in a development build of the app.
func TestEveryPagePaints(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scenario := range pageScenarios() {
			name := scenario.id + "-light"
			if dark {
				name = scenario.id + "-dark"
			}
			t.Run(name, func(t *testing.T) {
				w, log := openScenario(t, i18n.English, dark, scenario.page)
				driver, err := app.NewDriver(w.config(), nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(driver.Close)
				settle(t, w.model)
				if scenario.setUp != nil {
					scenario.setUp(w.model)
					settle(t, w.model)
				}
				if err := driver.Paint(); err != nil {
					t.Fatal(err)
				}
				if len(log.failures) != 0 {
					t.Fatalf("calls failed: %v", log.failures)
				}
			})
		}
	}
}
