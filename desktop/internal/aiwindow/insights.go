package aiwindow

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// statsPage is the state of a page that shows one answer of agentSessions.stats over the last
// 30 days, the period the Usage page calls 30d: the Agents page reads it by agent, the Providers
// page by model and provider. Core sums the requests; the page only lays the groups out.
type statsPage struct {
	loadState
	summaries []agents.Summary
}

// providersModel is the state of the Providers page: the requests by model and provider, and the
// providers whose models are open.
type providersModel struct {
	statsPage
	open map[string]bool
}

// loadStatsPage reads the requests of the last 30 days grouped by groupBy into s.
func (m *Model) loadStatsPage(s *statsPage, groupBy string) {
	now := m.now()
	query := agents.StatsQuery{SinceMs: since(period30d, now), GroupBy: groupBy, UTCOffsetSeconds: utcOffset(now)}
	source := m.opts.Source
	s.begin()
	load(m, &s.seq, "agentSessions.stats", func(ctx context.Context) (agents.Stats, error) {
		return source.Stats(ctx, query)
	}, func(stats agents.Stats, err error) {
		s.finish(err)
		if err == nil {
			s.summaries = stats.Summaries
		}
	})
}

// forgetStats drops what s read, and the answer of a read still running: both are of records Core
// forgot.
func (s *statsPage) forgetStats() {
	s.summaries = nil
	s.forget()
}

// loadAgentsPage reads what the Agents page shows: the requests by agent, and the library, whose
// items each agent has on and whose files it keeps, unless the library is read already.
func (m *Model) loadAgentsPage(again bool) {
	if again || (!m.agentsPage.loaded && !m.agentsPage.loading) {
		m.loadStatsPage(&m.agentsPage, "agent")
	}
	if again || (!m.library.loaded && !m.library.loading) {
		m.loadLibrary()
	}
}

// loadProviders reads what the Providers page shows.
func (m *Model) loadProviders(again bool) {
	p := &m.providers
	if again || (!p.loaded && !p.loading) {
		m.loadStatsPage(&p.statsPage, "modelProvider")
	}
}

// providerGroup is a provider of the Providers page: its requests summed over its models, and
// each model's own.
type providerGroup struct {
	name   string
	models []agents.Summary
	tokens tokenSums
	calls  uint64
	cost   float64
	priced bool
	last   int64
}

// providerGroups gathers the rows Core answered by model and provider under their providers, in
// the order Core answered them; the window sums each provider's models only to show them together.
func providerGroups(summaries []agents.Summary) []providerGroup {
	var groups []providerGroup
	at := map[string]int{}
	for _, summary := range summaries {
		name := summary.Key.Provider
		i, ok := at[name]
		if !ok {
			i = len(groups)
			at[name] = i
			groups = append(groups, providerGroup{name: name})
		}
		group := &groups[i]
		group.models = append(group.models, summary)
		group.tokens.add(sums(summary.Tokens))
		group.calls += summary.Calls
		if summary.Cost != nil && summary.Cost.PricedCalls > 0 {
			group.cost += summary.Cost.USD
			group.priced = true
		}
		group.last = max(group.last, summary.LastStartedAt)
	}
	return groups
}

// toggleProvider opens a provider's models or closes them.
func (p *providersModel) toggleProvider(name string) {
	if p.open == nil {
		p.open = map[string]bool{}
	}
	p.open[name] = !p.open[name]
}
