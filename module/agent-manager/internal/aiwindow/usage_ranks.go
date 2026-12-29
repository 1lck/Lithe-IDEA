package aiwindow

import (
	"context"
	"sort"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// maxRankRows is how many rows a ranking card of the Overview shows.
const maxRankRows = 5

// ranksAnswer is what the cards under the chart read in one go: Core's sums by folder and by session
// over the requests the page shows, its figures per session of the same requests, and the sessions
// the list records over the stretch, for the titles and folders of the sessions the sums name.
type ranksAnswer struct {
	projects      []agents.Summary
	projectsTotal int
	sessions      []agents.Summary
	sessionsTotal int
	perSession    *agents.SessionFigures
	list          agents.SessionList
}

// tokensOf is the tokens a summary counts as the page counts them: with the cache's, or without.
func tokensOf(s agents.Summary, excludeCache bool) uint64 {
	if excludeCache {
		return sums(s.Tokens).uncached()
	}
	return sums(s.Tokens).total()
}

// hasPrice says some request of the summary has a price, so its cost is a figure.
func hasPrice(s agents.Summary) bool { return s.Cost != nil && s.Cost.PricedCalls > 0 }

// rankProjects is the summaries by folder with the one that used the most tokens first, then by
// folder. It returns a copy: the answer is shared with the cache.
func rankProjects(rows []agents.Summary, excludeCache bool) []agents.Summary {
	out := append([]agents.Summary(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := tokensOf(out[i], excludeCache), tokensOf(out[j], excludeCache)
		if a != b {
			return a > b
		}
		return out[i].Key.Cwd < out[j].Key.Cwd
	})
	return out
}

// rankSessions is the summaries by session with the costliest first. A session with no price has no
// cost to rank by, so those follow the priced ones, by tokens; when none has a price they are all
// ranked by tokens.
func rankSessions(rows []agents.Summary, excludeCache bool) []agents.Summary {
	out := append([]agents.Summary(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if hasPrice(a) != hasPrice(b) {
			return hasPrice(a)
		}
		if hasPrice(a) && a.Cost.USD != b.Cost.USD {
			return a.Cost.USD > b.Cost.USD
		}
		if x, y := tokensOf(a, excludeCache), tokensOf(b, excludeCache); x != y {
			return x > y
		}
		return a.Key.SessionID < b.Key.SessionID
	})
	return out
}

// loadRanks reads the top folders and sessions over the requests the filter keeps in the stretch
// of the overview shown, and the figures per session of the same requests. Core orders and slices
// to maxRankRows so the window never pulls every group or bulk session titles.
func (m *Model) loadRanks(version uint32, from, until int64, now time.Time, filter usageFilter, plain bool, period usagePeriod) {
	o := &m.usage.overview
	offset := usageOffset(until, now)
	projectOrder, sessionOrder := "tokens", "cost"
	if m.usage.excludeCache {
		projectOrder, sessionOrder = "uncachedTokens", "costUncached"
	}
	projects := agents.StatsQuery{
		GroupBy: "cwd", SinceMs: from, UntilMs: until, UTCOffsetSeconds: offset,
		OrderBy: projectOrder, Limit: maxRankRows,
		Sessions: &agents.SessionsQuery{},
	}
	sessions := agents.StatsQuery{
		GroupBy: "session", SinceMs: from, UntilMs: until, UTCOffsetSeconds: offset,
		OrderBy: sessionOrder, Limit: maxRankRows,
	}
	filter.applyStats(&projects)
	filter.applyStats(&sessions)
	source := m.opts.Source
	load(m, &o.ranksSeq, "agentSessions.stats", func(ctx context.Context) (ranksAnswer, error) {
		var answer ranksAnswer
		stats, err := source.Stats(ctx, projects)
		if err != nil {
			return answer, err
		}
		answer.projects, answer.projectsTotal, answer.perSession = stats.Summaries, stats.TotalSummaries, stats.Sessions
		if stats, err = source.Stats(ctx, sessions); err != nil {
			return answer, err
		}
		answer.sessions, answer.sessionsTotal = stats.Summaries, stats.TotalSummaries
		if ids := uniqueSummarySessionIDs(answer.sessions); len(ids) > 0 {
			answer.list, err = source.ListPage(ctx, agents.ListQuery{
				SessionIDs: ids,
				Titles:     true,
				Limit:      len(ids),
			})
		}
		return answer, err
	}, func(answer ranksAnswer, err error) {
		if err != nil || o.version != version {
			return
		}
		excludeCache := m.usage.excludeCache
		o.projects = rankProjects(answer.projects, excludeCache)
		o.projectsTotal = max(answer.projectsTotal, len(o.projects))
		o.sessionRanks = rankSessions(answer.sessions, excludeCache)
		o.sessionRanksTotal = max(answer.sessionsTotal, len(o.sessionRanks))
		o.perSession = answer.perSession
		o.titles = make(map[sessionRef]agents.RecordedSession, len(answer.list.Sessions))
		for _, session := range answer.list.Sessions {
			o.titles[sessionRef{session.Agent, session.SessionID}] = session
		}
		o.ranksOK = true
		if plain {
			m.cache.overview.put(period, o.at, o.overviewContent)
		}
	})
}

// uniqueSummarySessionIDs returns the deduplicated non-empty session IDs of summaries in order.
func uniqueSummarySessionIDs(summaries []agents.Summary) []string {
	if len(summaries) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(summaries))
	ids := make([]string, 0, len(summaries))
	for _, s := range summaries {
		id := s.Key.SessionID
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// toggleProject narrows the page to the requests that ran in a folder, or takes the narrowing off
// when the page is narrowed to it already. Core compares the folder as the whole path, so a folder
// inside it is not kept.
func (m *Model) toggleProject(cwd string) {
	if cwd == "" {
		return
	}
	filter := m.usage.filter
	if filter.cwd == cwd {
		filter.cwd = ""
	} else {
		filter.cwd = cwd
	}
	m.setFilter(filter)
}

// projectOpen says the page is narrowed to the folder.
func (u *usageModel) projectOpen(cwd string) bool {
	return cwd != "" && u.filter.cwd == cwd
}

// showSession shows a session on the Sessions page through that page's own entries: its agent,
// its folder opened, and its details. A session that the page's first pages of its folder do not
// reach is not among the sessions listed, so only the agent and the folder open.
func (m *Model) showSession(ref sessionRef, cwd string) {
	m.show(PageSessions)
	m.showAgent(ref.agent)
	s := &m.sessions
	if _, open := s.open[cwd]; cwd != "" && !open {
		m.toggleFolder(cwd)
	}
	if s.detail == nil || *s.detail != ref {
		m.toggleDetail(agents.RecordedSession{Agent: ref.agent, SessionID: ref.id})
	}
}
