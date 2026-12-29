package aiwindow

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// statsPage is the state of a page that shows one answer of agentSessions.stats over the last
// 30 days, the period the Usage page calls 30d: the Agents page reads it by agent, the Providers
// page by provider and by model and provider, each split by agent. Core sums the requests; the
// page only lays the groups out.
type statsPage struct {
	loadState
	summaries []agents.Summary
	// limits are the agents' latest allowance, which every answer of agentSessions.stats carries: the
	// Providers page shows each agent's windows under its head, from the same source as the Usage
	// page's allowance cards.
	limits []agents.RateSnapshot
}

// loadStatsPage reads the requests of the last 30 days grouped by groupBy, and split by splitBy
// when it is not empty, into s.
func (m *Model) loadStatsPage(s *statsPage, groupBy, splitBy string) {
	now := m.now()
	query := agents.StatsQuery{SinceMs: since(period30d, now), GroupBy: groupBy, SplitBy: splitBy, UTCOffsetSeconds: utcOffset(now)}
	source := m.opts.Source
	s.begin()
	load(m, &s.seq, "agentSessions.stats", func(ctx context.Context) (agents.Stats, error) {
		return source.Stats(ctx, query)
	}, func(stats agents.Stats, err error) {
		s.finish(err)
		if err == nil {
			s.summaries, s.limits = stats.Summaries, stats.RateLimits
		}
	})
}

// forgetStats drops what s read, and the answer of a read still running: both are of records Core
// forgot.
func (s *statsPage) forgetStats() {
	s.summaries, s.limits = nil, nil
	s.forget()
}

// loadAgentsPage reads what the Agents page shows: the requests by agent; the library, whose items
// each agent has on and whose files it keeps; the agents' providers, with their model and account; and
// the agents' CLIs, with their versions. Each is read unless it is read already. Opening the page
// sends the check for the newest CLI versions once, and reading again only reads what Core keeps.
func (m *Model) loadAgentsPage(again bool) {
	if again || (!m.agentsPage.loaded && !m.agentsPage.loading) {
		m.loadStatsPage(&m.agentsPage, "agent", "")
	}
	if again || (!m.library.loaded && !m.library.loading) {
		m.loadLibrary()
	}
	if again || (!m.providers.loaded && !m.providers.loading) {
		m.readProviders()
	}
	if m.opts.GlobalProviders != nil && (again || (!m.globalProviders.loaded && !m.globalProviders.loading)) {
		m.loadGlobalProviders()
	}
	if again || (!m.plans.loaded && !m.plans.loading) {
		m.loadPlans()
	}
	if again {
		m.rereadCLIs()
	} else {
		m.syncCLIs()
	}
}
