package aiwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// richUsage gives the synthetic data what the plainer set lacks: requests without a price and
// reasoning tokens, so the cards that only show with them have something to say.
func richUsage(m *Model) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	withoutPrice(source)
	source.mu.Unlock()
	m.refresh()
}

// usageScenarios are the Usage page's states the second half of its work added, over the synthetic
// data: the visual capture saves the captured ones and TestUsageScenariosPaint paints all of them.
func usageScenarios() []pageScenario {
	return []pageScenario{
		{id: "usage-overview-cards", page: PageUsage, captured: true, setUp: richUsage},
		{id: "usage-overview-no-cache", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.setExcludeCache(true)
		}},
		{id: "usage-overview-last-hours", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.setHours(30)
		}},
		{id: "usage-overview-custom-times", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.setCustomWindow(novDay(28), novDay(29), 9*60+30, 18*60+45)
		}},
		{id: "usage-requests-filters", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.showUsageTab(usageRequests)
			m.wait()
			m.setFilter(usageFilter{models: []string{"test-model-small"}, outcome: outcomeSucceeded})
		}},
		{id: "usage-requests-unfiltered", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.showUsageTab(usageRequests)
		}},
		{id: "usage-overview-narrowed", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.wait()
			m.toggleModel("test-model-small")
			m.wait()
			// The latest day the model answered something.
			slots := m.usage.overview.slots
			for i := len(slots) - 1; i >= 0; i-- {
				if len(slots[i].groups) > 0 {
					m.toggleFocus(slots[i])
					break
				}
			}
		}},
	}
}

// Every state of the second half of the Usage page paints in both appearances. Run with -tags dev like
// TestEveryPagePaints.
func TestUsageScenariosPaint(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scenario := range usageScenarios() {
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
				scenario.setUp(w.model)
				settle(t, w.model)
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
