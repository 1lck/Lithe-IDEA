package aiwindow

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// groupKeyOf is the group a request falls in for kind, the way Core names it: days and hours by
// the wall clock of zone.
func groupKeyOf(kind string, row agents.CallRow, zone *time.Location) agents.GroupKey {
	switch kind {
	case "agent":
		return agents.GroupKey{Kind: kind, Agent: row.Agent}
	case "model":
		return agents.GroupKey{Kind: kind, Model: row.Call.Model}
	case "provider":
		return agents.GroupKey{Kind: kind, Provider: row.Call.Provider}
	case "modelProvider":
		return agents.GroupKey{Kind: kind, Model: row.Call.Model, Provider: row.Call.Provider}
	case "purpose":
		return agents.GroupKey{Kind: kind, Purpose: row.Call.Purpose}
	case "day":
		return agents.GroupKey{Kind: kind, Date: time.UnixMilli(row.Call.StartedAtMs).In(zone).Format("2006-01-02")}
	case "hour":
		at := time.UnixMilli(row.Call.StartedAtMs).In(zone)
		return agents.GroupKey{Kind: kind, StartMs: at.Truncate(time.Hour).UnixMilli()}
	case "session":
		return agents.GroupKey{Kind: kind, Agent: row.Agent, SessionID: row.Call.SessionID}
	case "cwd":
		return agents.GroupKey{Kind: kind, Cwd: row.Cwd, Category: folderCategoryOf(row.Cwd)}
	}
	return agents.GroupKey{Kind: "all"}
}

// matches says a request passes the filters of a query: the models, the providers, the outcome
// and the words of the search, all of which have to hold.
func matches(row agents.CallRow, models, providers []string, failed *bool, search string) bool {
	if len(models) > 0 && !contains(models, row.Call.Model) {
		return false
	}
	if len(providers) > 0 && !contains(providers, row.Call.Provider) {
		return false
	}
	if failed != nil && row.Failed() != *failed {
		return false
	}
	haystack := strings.ToLower(strings.Join([]string{row.Call.Model, row.Call.Provider, row.Call.Purpose, row.Agent, row.Call.SessionID, row.Cwd}, "\n"))
	for _, word := range strings.Fields(strings.ToLower(search)) {
		if !strings.Contains(haystack, word) {
			return false
		}
	}
	return true
}

// inPurposes says a request has one of purposes, the empty one standing for the requests that name
// none; no purposes keeps every request.
func inPurposes(row agents.CallRow, purposes []string) bool {
	return len(purposes) == 0 || contains(purposes, row.Call.Purpose)
}

// medianOf is the middle of values, which it sorts.
func medianOf(values []float64) float64 {
	sort.Float64s(values)
	middle := len(values) / 2
	if len(values)%2 == 1 {
		return values[middle]
	}
	return (values[middle-1] + values[middle]) / 2
}

// statsGroup is a group of requests while a query is summed, with what the detail needs.
type statsGroup struct {
	summary agents.Summary
	hit     [2]uint64
	speeds  []float64
	firsts  []float64
}

// overviewReads are the stats queries the Overview itself makes: the sums by session that follow
// them, to rank its sessions, are left out, as the reads of the calendar and of the projects are.
func (f *fakeSource) overviewReads() []agents.StatsQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	var reads []agents.StatsQuery
	for _, query := range f.statsQueries {
		if query.Overview != nil || query.GroupBy != "session" {
			reads = append(reads, query)
		}
	}
	return reads
}

// isHeatQuery says a query is the activity calendar's read: the days split by agent, the first of
// which is 52 weeks and up to six days before today.
func isHeatQuery(query agents.StatsQuery) bool {
	if query.Overview == nil || query.GroupBy != "day" || query.SplitBy != "agent" || !query.Detail {
		return false
	}
	span := time.UnixMilli(query.Overview.TodayMs).Sub(time.UnixMilli(query.SinceMs))
	return span >= 364*24*time.Hour-2*time.Hour && span <= 370*24*time.Hour+2*time.Hour
}

func (f *fakeSource) Stats(ctx context.Context, query agents.StatsQuery) (agents.Stats, error) {
	if err := f.held(ctx, "Stats"); err != nil {
		return agents.Stats{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case isHeatQuery(query):
		// The activity calendar's read has its own filter and the last year to read, so the reads
		// the pages count are the others.
		f.heatQueries = append(f.heatQueries, query)
	case query.Overview == nil && query.GroupBy == "cwd":
		// And the sums by folder that rank the projects.
		f.rankQueries = append(f.rankQueries, query)
	default:
		f.statsQueries = append(f.statsQueries, query)
	}
	if err := f.failure("Stats"); err != nil {
		return agents.Stats{}, err
	}
	messages := f.messagesOf(query)
	if query.Overview == nil {
		stats := f.statsProjection(query)
		stats.Sessions = f.sessionFigures(query)
		stats.Messages = messages
		return stats, nil
	}
	series := f.statsProjection(query)
	query.GroupBy, query.SplitBy = query.SplitBy, ""
	groups := f.statsProjection(query)
	query.GroupBy = "all"
	all := f.statsProjection(query)
	all.Series, all.Groups = series.Summaries, groups.Summaries
	// Core ranks the models of an overview only when it is asked to.
	if !query.Overview.Speeds {
		all.Speeds = nil
	}
	all.Sessions = f.sessionFigures(query)
	all.Messages = messages
	return all, nil
}

// messagesOf counts the messages of each hour or day of a query that asks for them, as Core does:
// the agent, session and time filters hold and the filters of calls do not. The synthetic sessions
// hold two messages a request, its prompt and its reply.
func (f *fakeSource) messagesOf(query agents.StatsQuery) []agents.MessageCount {
	if !query.Messages {
		return nil
	}
	plain := agents.StatsQuery{
		GroupBy: query.GroupBy, Agents: query.Agents, SessionID: query.SessionID, SinceMs: query.SinceMs, UntilMs: query.UntilMs,
		UTCOffsetSeconds: query.UTCOffsetSeconds, HourAnchorMs: query.HourAnchorMs, Overview: query.Overview,
	}
	var counts []agents.MessageCount
	for _, row := range f.statsProjection(plain).Summaries {
		counts = append(counts, agents.MessageCount{Key: row.Key, Messages: 2 * row.Calls})
	}
	return counts
}

// inCwds says a request ran in one of the folders, or that there are none to keep: Core compares the
// whole path.
func inCwds(row agents.CallRow, cwds []string) bool {
	return len(cwds) == 0 || contains(cwds, row.Cwd)
}

// sessionFigures are the figures per session of the requests a query keeps, as Core works them out:
// nearest-rank quantiles over the sessions that have each figure. It is nil when the query does not
// ask for them.
func (f *fakeSource) sessionFigures(query agents.StatsQuery) *agents.SessionFigures {
	if query.Sessions == nil {
		return nil
	}
	type tally struct {
		calls, tokens, uncached uint64
		cost                    float64
		priced                  bool
		first, last             int64
	}
	var order []sessionRef
	sessions := map[sessionRef]*tally{}
	for _, row := range f.kept(query.SinceMs, query.UntilMs, query.Agents, query.SessionID) {
		if (len(query.SessionIDs) > 0 && !contains(query.SessionIDs, row.Call.SessionID)) ||
			!matches(row, query.Models, query.Providers, query.Failed, query.Search) || !inCwds(row, query.Cwds) ||
			!inPurposes(row, query.Purposes) {
			continue
		}
		ref := sessionRef{row.Agent, row.Call.SessionID}
		t := sessions[ref]
		if t == nil {
			t = &tally{first: row.Call.StartedAtMs}
			sessions[ref] = t
			order = append(order, ref)
		}
		tokens := row.Call.Tokens
		t.calls++
		t.uncached += value(tokens.Input) + value(tokens.Output)
		t.tokens += value(tokens.Input) + value(tokens.Output) + value(tokens.CacheRead) + value(tokens.CacheWrite5m) + value(tokens.CacheWrite1h)
		if row.Cost != nil {
			t.cost += row.Cost.USD
			t.priced = true
		}
		end := row.Call.StartedAtMs
		if row.Call.DurationMs != nil {
			end += int64(*row.Call.DurationMs)
		}
		t.first, t.last = min(t.first, row.Call.StartedAtMs), max(t.last, end)
	}
	figures := &agents.SessionFigures{Count: uint64(len(order)), Costliest: []agents.SessionTotals{}}
	var calls, tokens, uncached, cost, duration []float64
	for _, ref := range order {
		t := sessions[ref]
		calls, tokens, uncached = append(calls, float64(t.calls)), append(tokens, float64(t.tokens)), append(uncached, float64(t.uncached))
		duration = append(duration, float64(t.last-t.first))
		if t.priced {
			cost = append(cost, t.cost)
		}
	}
	figures.Calls, figures.Tokens, figures.UncachedTokens = quantilesOf(calls), quantilesOf(tokens), quantilesOf(uncached)
	figures.CostUSD, figures.DurationMs = quantilesOf(cost), quantilesOf(duration)
	return figures
}

// quantilesOf are the nearest-rank quantiles of values, which it sorts, or nil for none.
func quantilesOf(values []float64) *agents.Quantiles {
	if len(values) == 0 {
		return nil
	}
	sort.Float64s(values)
	n := len(values)
	at := func(percent int) float64 { return values[max((percent*n+99)/100, 1)-1] }
	var sum float64
	for _, v := range values {
		sum += v
	}
	return &agents.Quantiles{Sessions: uint64(n), Mean: sum / float64(n), P50: at(50), P90: at(90), P99: at(99), Max: values[n-1]}
}

func (f *fakeSource) statsProjection(query agents.StatsQuery) agents.Stats {
	zone := time.FixedZone("query", query.UTCOffsetSeconds)
	type groupID struct{ key, split agents.GroupKey }
	var order []groupID
	groups := map[groupID]*statsGroup{}
	speedsOf := map[string]*speedSamples{}
	for _, row := range f.kept(query.SinceMs, query.UntilMs, query.Agents, query.SessionID) {
		if (len(query.SessionIDs) > 0 && !contains(query.SessionIDs, row.Call.SessionID)) ||
			!matches(row, query.Models, query.Providers, query.Failed, query.Search) || !inCwds(row, query.Cwds) ||
			!inPurposes(row, query.Purposes) {
			continue
		}
		// Exercise the offset table sent by the desktop. Core verifies local-day bucketing
		// against the shared calendar fixture and exact call records.
		if query.GroupBy == "day" && query.Overview != nil {
			offset := query.Overview.InitialOffset
			for _, change := range query.Overview.Offsets {
				if change.AtMs > row.Call.StartedAtMs {
					break
				}
				offset = change.Seconds
			}
			zone = time.FixedZone("query", offset)
		}
		id := groupID{key: groupKeyOf(query.GroupBy, row, zone)}
		if query.SplitBy != "" {
			id.split = groupKeyOf(query.SplitBy, row, zone)
		}
		group := groups[id]
		if group == nil {
			group = &statsGroup{summary: agents.Summary{Key: id.key, Cost: &agents.CostTotal{Basis: "api"}, FirstStartedAt: row.Call.StartedAtMs}}
			if query.SplitBy != "" {
				split := id.split
				group.summary.Split = &split
			}
			groups[id] = group
			order = append(order, id)
		}
		summary := &group.summary
		summary.Calls++
		if row.Failed() {
			summary.FailedCalls++
		}
		if row.Cancelled() {
			summary.CancelledCalls++
		}
		summary.ToolUses += value(row.Call.ToolUses)
		tokens := row.Call.Tokens
		summary.Tokens.Input += value(tokens.Input)
		summary.Tokens.Output += value(tokens.Output)
		summary.Tokens.CacheRead += value(tokens.CacheRead)
		summary.Tokens.CacheWrite5m += value(tokens.CacheWrite5m)
		summary.Tokens.Reasoning += value(tokens.Reasoning)
		if row.Cost != nil {
			summary.Cost.USD += row.Cost.USD
			summary.Cost.PricedCalls++
		} else {
			summary.Cost.UnpricedCalls++
		}
		summary.FirstStartedAt = min(summary.FirstStartedAt, row.Call.StartedAtMs)
		summary.LastStartedAt = max(summary.LastStartedAt, row.Call.StartedAtMs)
		group.hit = [2]uint64{group.hit[0] + value(tokens.CacheRead), group.hit[1] + value(tokens.CacheRead) + value(tokens.Input)}
		if row.Speed != nil {
			group.speeds = append(group.speeds, row.Speed.TokensPerSecond)
			if name := rankedModel(row); name != "" && value(tokens.Output) >= minRankedOutput {
				samples := speedsOf[name]
				if samples == nil {
					samples = &speedSamples{}
					speedsOf[name] = samples
				}
				samples.values = append(samples.values, row.Speed.TokensPerSecond)
				samples.lowerBound = samples.lowerBound || row.Speed.Kind == "atLeast"
			}
		}
		if row.Call.FirstTokenMs != nil {
			group.firsts = append(group.firsts, float64(*row.Call.FirstTokenMs))
		}
	}
	var stats agents.Stats
	for _, id := range order {
		group := groups[id]
		summary := group.summary
		if group.hit[1] > 0 {
			rate := float64(group.hit[0]) / float64(group.hit[1])
			summary.CacheHitRate = &rate
		}
		if query.Detail {
			if len(group.speeds) > 0 {
				summary.Speed = &agents.SpeedSummary{Calls: uint64(len(group.speeds)), MedianTokensPerSecond: medianOf(group.speeds)}
			}
			if len(group.firsts) > 0 {
				var sum float64
				for _, first := range group.firsts {
					sum += first
				}
				summary.FirstToken = &agents.FirstTokenSummary{Calls: uint64(len(group.firsts)), AverageMs: sum / float64(len(group.firsts))}
			}
		}
		stats.Summaries = append(stats.Summaries, summary)
	}
	if query.Overview == nil && (query.OrderBy != "" || query.Offset > 0 || query.Limit > 0) {
		stats.TotalSummaries = len(stats.Summaries)
		switch query.OrderBy {
		case "tokens":
			stats.Summaries = rankProjects(stats.Summaries, false)
		case "uncachedTokens":
			stats.Summaries = rankProjects(stats.Summaries, true)
		case "cost":
			stats.Summaries = rankSessions(stats.Summaries, false)
		case "costUncached":
			stats.Summaries = rankSessions(stats.Summaries, true)
		case "lastStartedAt":
			sort.SliceStable(stats.Summaries, func(i, j int) bool {
				return stats.Summaries[i].LastStartedAt > stats.Summaries[j].LastStartedAt
			})
		}
		if query.Offset > 0 || query.Limit > 0 {
			start := min(query.Offset, len(stats.Summaries))
			end := len(stats.Summaries)
			if query.Limit > 0 {
				end = min(start+query.Limit, len(stats.Summaries))
			}
			stats.Summaries = stats.Summaries[start:end]
		}
	}
	stats.Speeds = rankSpeeds(speedsOf)
	// Core reads the allowance with every stats answer.
	stats.RateLimits = f.limits
	return stats
}

// minRankedOutput is how many output tokens a request needs to count in a model's speed: Core's
// rule, so a very short answer does not rank a model.
const minRankedOutput = 100

// speedSamples are the speeds of the requests a model answered.
type speedSamples struct {
	values     []float64
	lowerBound bool
}

// rankedModel is the model a request counts under: the one that answered, or the one asked for.
func rankedModel(row agents.CallRow) string {
	if row.Call.Model != "" {
		return row.Call.Model
	}
	return row.Call.RequestedModel
}

// rankSpeeds are the models by median speed, the fastest first, as Core ranks them.
func rankSpeeds(byModel map[string]*speedSamples) []agents.SpeedRank {
	var ranks []agents.SpeedRank
	for model, samples := range byModel {
		ranks = append(ranks, agents.SpeedRank{
			Model: model, Calls: uint64(len(samples.values)),
			MedianTokensPerSecond: medianOf(samples.values), LowerBound: samples.lowerBound,
		})
	}
	sort.Slice(ranks, func(i, j int) bool {
		if ranks[i].MedianTokensPerSecond != ranks[j].MedianTokensPerSecond {
			return ranks[i].MedianTokensPerSecond > ranks[j].MedianTokensPerSecond
		}
		return ranks[i].Model < ranks[j].Model
	})
	return ranks
}

func value(count *uint64) uint64 {
	if count == nil {
		return 0
	}
	return *count
}

func (f *fakeSource) Calls(_ context.Context, query agents.CallsQuery) (agents.CallList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callsQueries = append(f.callsQueries, query)
	if err := f.failure("Calls"); err != nil {
		return agents.CallList{}, err
	}
	var rows []agents.CallRow
	for _, row := range f.kept(query.SinceMs, query.UntilMs, query.Agents, query.SessionID) {
		if !matches(row, query.Models, query.Providers, query.Failed, query.Search) || !inCwds(row, query.Cwds) ||
			!inPurposes(row, query.Purposes) {
			continue
		}
		// Core reads a prompt's start only when the query asks for it.
		if !query.Previews {
			row.PromptPreview = ""
		}
		rows = append(rows, row)
	}
	list := agents.CallList{Total: uint64(len(rows)), Calls: []agents.CallRow{}}
	if query.Offset < len(rows) {
		list.Calls = rows[query.Offset:min(len(rows), query.Offset+query.Limit)]
	}
	return list, nil
}
