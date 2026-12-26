package aiwindow

import (
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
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

// lowerUsage is richUsage over a year of history and the allowance of two agents, so the calendar has
// days to shade, the cards of allowance have windows to arrange and the rankings have rows.
func lowerUsage(m *Model) {
	source := m.opts.Source.(*fakeSource)
	yearOfUsage(source)
	source.mu.Lock()
	source.limits = manyAgentsLimits()
	source.mu.Unlock()
	richUsage(m)
	m.wait()
}

// allowanceUsage is richUsage with the allowance of two agents carrying alerts: Alpha's five-hour
// window has thresholds it has not reached, and Beta's has reached its 90% one.
func allowanceUsage(m *Model) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	limits := manyAgentsLimits()
	limits[0].Windows[0].Alert = &agents.RateAlert{Thresholds: []uint8{50, 90}}
	limits[1].Windows[0].Alert = &agents.RateAlert{Thresholds: []uint8{80, 90}, Reached: 90}
	limits[1].Windows[1].Alert = &agents.RateAlert{Thresholds: []uint8{75}}
	source.limits = limits
	source.mu.Unlock()
	richUsage(m)
	m.wait()
}

// currencyUsage is richUsage shown in yuan, with the rates of three currencies Alpha's plugin
// reported an hour ago.
func currencyUsage(m *Model) {
	source := m.opts.Source.(*fakeSource)
	at := ago(time.Hour)
	source.mu.Lock()
	source.pricingFake.settings.Currency = "CNY"
	source.pricingFake.settings.ExchangeRates = []agents.ExchangeRate{
		{Currency: "CNY", PerUSD: 7.21, AtMs: at, PluginID: testPlugin, AgentID: "alpha"},
		{Currency: "EUR", PerUSD: 0.95, AtMs: at, PluginID: testPlugin, AgentID: "alpha"},
		{Currency: "JPY", PerUSD: 151.4, AtMs: at, PluginID: testPlugin, AgentID: "alpha"},
	}
	source.mu.Unlock()
	m.loadPricing()
	richUsage(m)
	m.wait()
}

// longSession gives session a-1 a long main thread whose context grows until the agent compacts it,
// then grows again, and a subagent's requests beside it, so the context curve has a shape to draw.
func longSession(m *Model) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	// The long thread takes the place of the session's few requests, from the first of them.
	var first agents.CallRow
	kept := source.calls[:0]
	for _, row := range source.calls {
		if row.Call.SessionID != "a-1" {
			kept = append(kept, row)
		} else {
			first = row
		}
	}
	source.calls = kept
	window := uint64(200_000)
	prompt := uint64(14_000)
	for n := range 36 {
		row := first
		call := row.Call
		call.Key, call.StartedAtMs = fmt.Sprintf("a-1-long-%02d", n), ago(110*time.Minute-time.Duration(n)*150*time.Second)
		call.Compaction = n == 22
		if n%7 == 3 {
			call.ThreadID = "sub-1"
		}
		row.Call = call
		switch {
		case call.Compaction:
			prompt = 26_000
		case call.ThreadID == "":
			prompt += uint64(4_200 + (n%5)*1_900)
		}
		tokens := prompt
		if call.ThreadID != "" {
			tokens = 9_000
		}
		// The prompt is the input, the cache reads and the cache writes, as Core adds them up.
		input, written := *call.Tokens.Input, *call.Tokens.CacheWrite5m
		cached := tokens - input - written
		hit := float64(cached) / float64(cached+input)
		row.Call.Tokens.CacheRead, row.CacheHitRate = &cached, &hit
		row.Call.RequestID = "req-" + call.Key
		share := float64(tokens) / float64(window)
		row.Context = &agents.CallContext{Tokens: tokens, Window: &window, Share: &share}
		source.calls = append(source.calls, row)
	}
	sort.SliceStable(source.calls, func(i, j int) bool { return source.calls[i].Call.StartedAtMs > source.calls[j].Call.StartedAtMs })
	source.mu.Unlock()
	richUsage(m)
	m.wait()
}

// pricedUsage is richUsage with a price the user set for Alpha's large model, and the prices dialog
// open on Alpha.
func pricedUsage(m *Model) {
	source := m.opts.Source.(*fakeSource)
	cacheRead := 0.3
	source.mu.Lock()
	source.pricingFake.settings.Agents = []agents.AgentUsageSettings{{PluginID: testPlugin, AgentID: "alpha", Prices: []agents.ModelPrice{
		{Model: "test-model-large", Price: agents.Price{Input: 3, Output: 15, CacheRead: &cacheRead}},
	}}}
	source.mu.Unlock()
	m.loadPricing()
	richUsage(m)
	m.wait()
	m.openPrices()
	m.wait()
}

// usageScenarios are the Usage page's states the second half of its work added, over the synthetic
// data: the visual capture saves the captured ones and TestUsageScenariosPaint paints all of them.
func usageScenarios() []pageScenario {
	return []pageScenario{
		{id: "usage-overview-cards", page: PageUsage, captured: true, setUp: richUsage},
		// The cache of one model serves almost none of its prompts, which its row says in red.
		{id: "usage-overview-low-hit", page: PageUsage, captured: true, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			for i := range source.calls {
				if call := &source.calls[i].Call; call.Model == "test-model-large" {
					call.Tokens.CacheRead = tokens(600)
				}
			}
			source.mu.Unlock()
			richUsage(m)
		}},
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
		// The usage divided by what the plugins say the requests were for, and the requests of one
		// purpose with the detail of one of them, which names its purpose.
		// The window is tall for "lower-" scenes, so the list under the chart shows its purposes.
		{id: "lower-usage-by-purpose", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.setSplit(splitPurpose)
		}},
		{id: "usage-requests-purpose", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.showUsageTab(usageRequests)
			m.wait()
			m.setFilter(usageFilter{purposes: []string{"subagent"}})
		}},
		{id: "usage-request-detail-purpose", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.showUsageTab(usageRequests)
			m.wait()
			m.setFilter(usageFilter{purposes: []string{"subagent"}})
			m.wait()
			row := m.usage.requests.list.Calls[0]
			m.usage.requests.detail = &row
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
		{id: "usage-session-jump", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.showSession(sessionRef{alphaKey, "a-1"}, testHome+"/work/atlas")
		}},
		{id: "usage-sessions-filtered", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.showUsageTab(usageSessions)
			m.wait()
			m.setFilter(usageFilter{models: []string{"test-model-small"}})
		}},
		{id: "usage-sessions-filtered-empty", page: PageUsage, captured: true, setUp: func(m *Model) {
			richUsage(m)
			m.showUsageTab(usageSessions)
			m.wait()
			m.setFilter(usageFilter{search: "no such text anywhere"})
		}},
		{id: "lower-heatmap", page: PageUsage, captured: true, setUp: lowerUsage},
		{id: "lower-heatmap-day", page: PageUsage, captured: true, setUp: func(m *Model) {
			lowerUsage(m)
			// A day of the 7-day period that has requests: the page is narrowed to it as by a bar of the chart.
			m.pickHeatDay(civilDate(testNow.AddDate(0, 0, -4)))
		}},
		{id: "lower-heatmap-custom-day", page: PageUsage, captured: true, setUp: func(m *Model) {
			lowerUsage(m)
			// A day outside the period: the page sums that day on its own.
			m.pickHeatDay(civilDate(testNow.AddDate(0, 0, -20)))
		}},
		// Two of the folders are a temporary one and a worktree under a hidden folder: their rows of the
		// ranking say so.
		{id: "lower-project-other-folders", page: PageUsage, captured: true, setUp: func(m *Model) {
			lowerUsage(m)
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			for i := range source.calls {
				switch source.calls[i].Cwd {
				case "/srv/shared/tools":
					source.calls[i].Cwd = "/tmp/scratch-41"
				case testHome + "/work/harbor":
					source.calls[i].Cwd = testHome + "/.alpha/worktrees/harbor"
				}
			}
			source.mu.Unlock()
			m.refresh()
		}},
		{id: "lower-project-narrowed", page: PageUsage, captured: true, setUp: func(m *Model) {
			lowerUsage(m)
			m.toggleProject(testHome + "/work/atlas")
		}},
		{id: "lower-quota-by-window", page: PageUsage, captured: true, setUp: func(m *Model) {
			lowerUsage(m)
			m.setQuotaGroup(quotaByWindow)
			m.setQuotaSort(quotaSortUsed)
		}},
		{id: "lower-quota-by-agent-reset", page: PageUsage, captured: true, setUp: func(m *Model) {
			lowerUsage(m)
			m.setQuotaSort(quotaSortReset)
		}},
		{id: "usage-allowance-alerts", page: PageUsage, captured: true, setUp: allowanceUsage},
		{id: "usage-allowance-alerts-dialog", page: PageUsage, captured: true, setUp: func(m *Model) {
			allowanceUsage(m)
			for _, snapshot := range m.usage.overview.limits {
				if snapshot.AgentID == "alpha" {
					m.openAlerts(snapshot)
				}
			}
			m.usage.allowance.alerts.windows[1].text = "80, 95, 120"
		}},
		{id: "usage-allowance-history", page: PageUsage, captured: true, setUp: func(m *Model) {
			allowanceUsage(m)
			m.openHistory(alphaKey)
		}},
		{id: "usage-currency", page: PageUsage, captured: true, setUp: currencyUsage},
		{id: "usage-prices-dialog", page: PageUsage, captured: true, setUp: pricedUsage},
		{id: "usage-prices-form", page: PageUsage, captured: true, setUp: func(m *Model) {
			pricedUsage(m)
			m.editPrice("test-model-small")
			e := m.pricing.prices.edit
			e.fields[priceInput], e.fields[priceOutput], e.fields[priceCacheWrite] = "0.8", "4", "-1"
		}},
		{id: "lower-breakdown-table", page: PageUsage, captured: true, setUp: func(m *Model) {
			lowerUsage(m)
			m.setBreakdownMode(breakdownTable)
		}},
		{id: "usage-session-context", page: PageUsage, captured: true, setUp: func(m *Model) {
			longSession(m)
			m.showRequests(false, &sessionFilter{agent: alphaKey, id: "a-1", title: "Speed up the search index"})
		}},
		{id: "usage-request-context", page: PageUsage, captured: true, setUp: func(m *Model) {
			longSession(m)
			m.showRequests(false, &sessionFilter{agent: alphaKey, id: "a-1", title: "Speed up the search index"})
			m.wait()
			row := m.usage.requests.list.Calls[0]
			m.usage.requests.detail = &row
		}},
		{id: "lower-breakdown-table-no-cache", page: PageUsage, captured: true, setUp: func(m *Model) {
			lowerUsage(m)
			m.setBreakdownMode(breakdownTable)
			m.setSplit(splitModelProvider)
			m.setExcludeCache(true)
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
