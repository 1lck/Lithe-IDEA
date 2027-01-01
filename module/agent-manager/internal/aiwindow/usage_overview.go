package aiwindow

import (
	"context"
	"sort"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// usageMetric is what the Overview chart plots for each bar.
type usageMetric uint8

const (
	metricTokens usageMetric = iota
	metricCost
	metricRequests
	metricSpeed
	metricFirstToken
)

// additive says the metric of two groups adds up to the metric of both: tokens, cost and
// requests do; a median speed and an average first-token time do not.
func (m usageMetric) additive() bool { return m != metricSpeed && m != metricFirstToken }

// value is what a summary counts for the metric, tokens with the cache's, and whether it has
// anything to count: a group with no call that has a speed has no speed, which the chart leaves as
// a gap and not as zero.
func (m usageMetric) value(s agents.Summary) (float64, bool) { return m.valueOn(s, false) }

// valueOn is value with the tokens counted without the cache's when excludeCache says so.
func (m usageMetric) valueOn(s agents.Summary, excludeCache bool) (float64, bool) {
	switch m {
	case metricCost:
		if s.Cost != nil && s.Cost.PricedCalls > 0 {
			return s.Cost.USD, true
		}
		return 0, false
	case metricRequests:
		return float64(s.Calls), true
	case metricSpeed:
		if s.Speed != nil && s.Speed.Calls > 0 {
			return s.Speed.MedianTokensPerSecond, true
		}
		return 0, false
	case metricFirstToken:
		if s.FirstToken != nil && s.FirstToken.Calls > 0 {
			return s.FirstToken.AverageMs, true
		}
		return 0, false
	}
	if excludeCache {
		return float64(sums(s.Tokens).uncached()), true
	}
	return float64(sums(s.Tokens).total()), true
}

// usageSplit is what the chart and the list divide the usage by.
type usageSplit uint8

const (
	splitModel usageSplit = iota
	splitModelProvider
	splitProvider
	splitAgent
	// splitPurpose divides it by what the agents' plugins say the requests were for.
	splitPurpose
)

// name is how Core names the split, both as a grouping and as a split.
func (s usageSplit) name() string {
	switch s {
	case splitModelProvider:
		return "modelProvider"
	case splitProvider:
		return "provider"
	case splitAgent:
		return "agent"
	case splitPurpose:
		return "purpose"
	}
	return "model"
}

// groupID tells the groups of one split apart: the parts of the key the split names.
func groupID(key agents.GroupKey) string {
	return key.Agent + "\x00" + key.Model + "\x00" + key.Provider + "\x00" + key.Purpose
}

// maxGroupColors is how many groups of the chart and the list have a color of their own; the
// ones after them share the last color of the palette, the color of "other".
const maxGroupColors = 6

// groupRow is a group of the list beside the chart: a model, a provider, a model of a provider
// or an agent, with what it used over the period.
type groupRow struct {
	id      string
	key     agents.GroupKey
	summary agents.Summary
}

// rankGroups is summaries as rows, the one that used the most tokens first, counting them without
// the cache's when excludeCache says so.
func rankGroups(summaries []agents.Summary, excludeCache bool) []groupRow {
	rows := make([]groupRow, 0, len(summaries))
	for _, summary := range summaries {
		rows = append(rows, groupRow{id: groupID(summary.Key), key: summary.Key, summary: summary})
	}
	sortGroups(rows, excludeCache)
	return rows
}

// sortGroups puts the group that used the most tokens first.
func sortGroups(rows []groupRow, excludeCache bool) {
	used := func(r groupRow) uint64 {
		if excludeCache {
			return sums(r.summary.Tokens).uncached()
		}
		return sums(r.summary.Tokens).total()
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := used(rows[i]), used(rows[j])
		if a != b {
			return a > b
		}
		return rows[i].id < rows[j].id
	})
}

// withBasis is content with its groups ranked by what the page counts: the tokens with the cache's
// or without. The answer is shared with the cache and is not changed; the groups are a copy.
func (m *Model) withBasis(content overviewContent) overviewContent {
	content.groups = append([]groupRow(nil), content.groups...)
	sortGroups(content.groups, m.usage.excludeCache)
	content.projects = rankProjects(content.projects, m.usage.excludeCache)
	content.sessionRanks = rankSessions(content.sessionRanks, m.usage.excludeCache)
	return content
}

// slot is a bar of the chart: an hour, a day or a week, with what each group used in it.
type slot struct {
	// x is where the bar sits: the days since 1970 of its first day, or the hours since 1970 on
	// the wall clock of the offset the days were counted with.
	x      float32
	week   bool
	groups map[string]agents.Summary
	// from and until are the stretch of the bar in Unix milliseconds, for the click that narrows the
	// page to it.
	from, until int64
}

// overviewContent is the Overview tab's answer: the period's total, its groups for the list, its
// bars for the chart and the agents' latest allowance. Nothing in it is changed once it is set,
// so the cache and the tab share it.
type overviewContent struct {
	// since and until bound the period, in Unix milliseconds; until is 0 for a period that is
	// still going. coveredUntilMs is the inclusive watermark of calls already folded into this
	// snapshot; fromSnapshot is true until the first incremental refresh merges unmarked calls.
	since, until   int64
	coveredUntilMs int64
	fromSnapshot   bool
	// hourly says the bars are hours, not days.
	hourly bool
	split  usageSplit
	total  agents.Summary
	groups []groupRow
	slots  []slot
	limits []agents.RateSnapshot

	// What the total sums to, as the cards show it.
	totals        tokenSums
	calls, failed uint64
	cost          float64
	priced        bool
	compactions   uint64
	// unpriced is how many requests have no price, which the cost leaves out.
	unpriced uint64
	// speeds rank the models by median output speed over the same requests, which Core answers with
	// the Overview's snapshot; speedsOK says it did.
	speeds   []agents.SpeedRank
	speedsOK bool
	// projects and sessionRanks are the folders the requests ran in and the sessions they belong to,
	// ranked: the folders by tokens and the sessions by cost, as the cards under the chart rank them;
	// projectsTotal and sessionRanksTotal are the full counts before Core's top-N limit;
	// titles are the sessions the list records, for the names of the sessions ranked; ranksOK says
	// Core answered them.
	projects          []agents.Summary
	projectsTotal     int
	sessionRanks      []agents.Summary
	sessionRanksTotal int
	titles            map[sessionRef]agents.RecordedSession
	ranksOK           bool
	// messages is how many messages the sessions hold over the stretch, which Core counts with the
	// snapshot when the filter narrows by agent alone; messagesOK says it did.
	messages   uint64
	messagesOK bool
	// perSession are Core's figures per session over the same requests, read with the folders; nil
	// until then.
	perSession *agents.SessionFigures
}

// rank is the position of the group in the list, or -1.
func (o *overviewContent) rank(id string) int {
	for i, group := range o.groups {
		if group.id == id {
			return i
		}
	}
	return -1
}

// addSummary adds s to dst: the counts and the cost add up, and the speed and the first-token
// time become the mean of both weighted by the calls they come from. A median does not add up, so
// the speed of a week is that mean of its days' medians.
func addSummary(dst *agents.Summary, s agents.Summary) {
	dst.Calls += s.Calls
	dst.FailedCalls += s.FailedCalls
	dst.CompactionCalls += s.CompactionCalls
	dst.CancelledCalls += s.CancelledCalls
	dst.ToolUses += s.ToolUses
	dst.LastStartedAt = max(dst.LastStartedAt, s.LastStartedAt)
	dst.Tokens.Input += s.Tokens.Input
	dst.Tokens.Output += s.Tokens.Output
	dst.Tokens.CacheRead += s.Tokens.CacheRead
	dst.Tokens.CacheWrite5m += s.Tokens.CacheWrite5m
	dst.Tokens.CacheWrite1h += s.Tokens.CacheWrite1h
	dst.Tokens.Reasoning += s.Tokens.Reasoning
	if s.Cost != nil {
		if dst.Cost == nil {
			cost := *s.Cost
			dst.Cost = &cost
		} else {
			dst.Cost.USD += s.Cost.USD
			dst.Cost.PricedCalls += s.Cost.PricedCalls
			dst.Cost.UnpricedCalls += s.Cost.UnpricedCalls
			dst.Cost.NoTokenCalls += s.Cost.NoTokenCalls
			dst.Cost.ApproximateCalls += s.Cost.ApproximateCalls
		}
	}
	if s.Speed != nil {
		if dst.Speed == nil {
			speed := *s.Speed
			dst.Speed = &speed
		} else {
			total := dst.Speed.Calls + s.Speed.Calls
			if total > 0 {
				dst.Speed.MedianTokensPerSecond = (dst.Speed.MedianTokensPerSecond*float64(dst.Speed.Calls) +
					s.Speed.MedianTokensPerSecond*float64(s.Speed.Calls)) / float64(total)
			}
			dst.Speed.Calls = total
			dst.Speed.LowerBound = dst.Speed.LowerBound || s.Speed.LowerBound
		}
	}
	if s.FirstToken != nil {
		if dst.FirstToken == nil {
			first := *s.FirstToken
			dst.FirstToken = &first
		} else {
			total := dst.FirstToken.Calls + s.FirstToken.Calls
			if total > 0 {
				dst.FirstToken.AverageMs = (dst.FirstToken.AverageMs*float64(dst.FirstToken.Calls) +
					s.FirstToken.AverageMs*float64(s.FirstToken.Calls)) / float64(total)
			}
			dst.FirstToken.Calls = total
		}
	}
}

// hourMillis is an hour in Unix milliseconds.
const hourMillis = int64(time.Hour / time.Millisecond)

// layoutSlots lays the series out on the calendar from the period's start to now, or to its end:
// an hour or a day, with the ones nothing was recorded in as bars of nothing, folded into weeks
// when there are more than weeklyAfterDays days. rows are the series' summaries, by hour start
// or by date, each with its group in Split.
func layoutSlots(rows []agents.Summary, hourly bool, from, until int64, now time.Time, offset int) []slot {
	if hourly {
		return hourSlots(rows, from, until, now, offset)
	}
	return daySlots(rows, from, until, now)
}

// groupsOf is a bar's groups from the summaries of one hour or day.
func groupsOf(rows []agents.Summary) map[string]agents.Summary {
	groups := make(map[string]agents.Summary, len(rows))
	for _, row := range rows {
		key := row.Key
		if row.Split != nil {
			key = *row.Split
		}
		groups[groupID(key)] = row
	}
	return groups
}

// hourSlots is the hours from the one the period starts in to the one it ends in or now is in.
func hourSlots(rows []agents.Summary, from, until int64, now time.Time, offset int) []slot {
	shift := int64(offset) * 1000
	floor := func(ms int64) int64 {
		rest := (ms + shift) % hourMillis
		if rest < 0 {
			rest += hourMillis
		}
		return ms - rest
	}
	byStart := make(map[int64][]agents.Summary)
	for _, row := range rows {
		byStart[row.Key.StartMs] = append(byStart[row.Key.StartMs], row)
	}
	end := now.UnixMilli()
	if until > 0 && until-1 < end {
		end = until - 1
	}
	var out []slot
	for at := floor(from); at <= floor(end); at += hourMillis {
		out = append(out, slot{x: float32((at + shift) / hourMillis), groups: groupsOf(byStart[at]), from: at, until: at + hourMillis})
	}
	return out
}

// daySlots is the days from the period's first to its last, or today.
func daySlots(rows []agents.Summary, from, until int64, now time.Time) []slot {
	location := now.Location()
	byDate := make(map[string][]agents.Summary)
	first := ""
	for _, row := range rows {
		byDate[row.Key.Date] = append(byDate[row.Key.Date], row)
		if first == "" || row.Key.Date < first {
			first = row.Key.Date
		}
	}
	today := civilDate(now)
	start, last := today, today
	switch {
	case from > 0:
		start = civilDate(time.UnixMilli(from).In(location))
	case first != "":
		if parsed, err := time.Parse(time.DateOnly, first); err == nil {
			start = parsed
		}
	}
	if until > 0 {
		if end := civilDate(time.UnixMilli(until - 1).In(location)); end.Before(last) {
			last = end
		}
	}
	type day struct {
		start  time.Time
		groups map[string]agents.Summary
	}
	var days []day
	for at := start; !at.After(last); at = at.AddDate(0, 0, 1) {
		days = append(days, day{start: at, groups: groupsOf(byDate[at.Format("2006-01-02")])})
	}
	number := func(at time.Time) float32 {
		return float32(at.Unix() / 86400)
	}
	out := make([]slot, 0, len(days))
	if len(days) <= weeklyAfterDays {
		for _, d := range days {
			out = append(out, slot{
				x: number(d.start), groups: d.groups,
				from: localDayStart(d.start, location).UnixMilli(), until: localDayStart(d.start.AddDate(0, 0, 1), location).UnixMilli(),
			})
		}
		return out
	}
	for _, d := range days {
		monday := d.start.AddDate(0, 0, -((int(d.start.Weekday()) + 6) % 7))
		if len(out) == 0 || out[len(out)-1].x != number(monday) {
			out = append(out, slot{
				x: number(monday), week: true, groups: map[string]agents.Summary{},
				from: localDayStart(monday, location).UnixMilli(), until: localDayStart(monday.AddDate(0, 0, 7), location).UnixMilli(),
			})
		}
		week := out[len(out)-1].groups
		for id, summary := range d.groups {
			merged := week[id]
			addSummary(&merged, summary)
			week[id] = merged
		}
	}
	return out
}

// defaultSplit is the split the Overview opens with, and the only one the cache keeps.
const defaultSplit = splitModel

// plainOverview says the Overview shows every request split the usual way over a period that
// the cache keeps: the one answer it holds for a period.
func (m *Model) plainOverview() bool {
	u := &m.usage
	return u.period.cached() && u.focus == nil && u.filter.none() && u.split == defaultSplit
}

// usageOffset is the local offset from UTC for the days and hours of a stretch ending at until, in
// Unix milliseconds, 0 for one that reaches now.
func usageOffset(until int64, now time.Time) int {
	if until > 0 {
		return utcOffset(time.UnixMilli(until - 1).In(now.Location()))
	}
	return utcOffset(now)
}

// overviewQuery is the one snapshot Core answers with the total, the groups, the bars and the
// allowance of the requests the filter keeps over from to until, narrowed to a session when there
// is one.
func overviewQuery(from, until int64, now time.Time, hourly bool, filter usageFilter, split usageSplit, session *sessionFilter) agents.StatsQuery {
	group := "day"
	if hourly {
		group = "hour"
	}
	query := agents.StatsQuery{GroupBy: group, SplitBy: split.name(), SinceMs: from,
		UntilMs: until, UTCOffsetSeconds: usageOffset(until, now), Detail: true, Overview: usageCalendar(from, until, now)}
	filter.applyStats(&query)
	if session != nil {
		query.Agents, query.SessionID = []string{session.agent}, session.id
	}
	return query
}

// sumMessages adds up the messages of every hour or day of an answer.
func sumMessages(counts []agents.MessageCount) uint64 {
	var total uint64
	for _, c := range counts {
		total += c.Messages
	}
	return total
}

// buildOverview is the content of an overview snapshot: Core's total as the cards show it, its
// groups ranked by tokens, and its series laid out on the calendar.
func buildOverview(answer agents.Stats, from, until int64, hourly bool, split usageSplit, now time.Time, offset int, excludeCache bool) overviewContent {
	content := overviewContent{since: from, until: until, coveredUntilMs: statsWatermark(answer), hourly: hourly, split: split}
	if len(answer.Summaries) > 0 {
		content.total = answer.Summaries[0]
	}
	content.groups = rankGroups(answer.Groups, excludeCache)
	content.limits = answer.RateLimits
	content.slots = layoutSlots(answer.Series, hourly, from, until, now, offset)
	content.recomputeTotals()
	return content
}

// loadOverview reads the totals, groups, chart and the models' speeds from one Core snapshot, and
// then the folders and sessions ranked under the chart. When an in-memory or restored snapshot
// already covers this plain period up to coveredUntilMs, it performs an incremental read for
// unmarked calls strictly after coveredUntilMs and merges the delta.
func (m *Model) loadOverview() {
	u := &m.usage
	o := &u.overview
	now := m.now()
	period := u.period
	from, until := m.bounds(now)
	offset := usageOffset(until, now)
	filter, split := u.filter, u.split
	hourly := m.hourly(now)
	plain := m.plainOverview()

	incremental := plain && o.fromSnapshot && until == 0 && o.coveredUntilMs > 0 && sameDay(o.at, now) &&
		o.since == from && o.until == until && o.hourly == hourly && o.split == split
	base := o.overviewContent
	querySince := from
	if incremental {
		querySince = o.coveredUntilMs + 1
	}

	query := overviewQuery(querySince, until, now, hourly, filter, split, nil)
	query.Overview.Speeds = true
	query.Messages = filter.byAgentOnly()
	source := m.opts.Source
	o.begin()
	load(m, &o.seq, "agentSessions.stats", func(ctx context.Context) (agents.Stats, error) {
		return source.Stats(ctx, query)
	}, func(answer agents.Stats, err error) {
		o.finish(err)
		o.at = now
		if err != nil {
			return
		}
		if incremental {
			merged, changed := mergeOverviewDelta(base, answer, from, until, hourly, split, now, offset, u.excludeCache)
			o.overviewContent = merged
			o.version++
			m.cache.overview.put(period, now, merged)
			if changed || !merged.ranksOK {
				m.loadRanks(o.version, from, until, now, filter, plain, period)
			}
			return
		}
		content := buildOverview(answer, from, until, hourly, split, now, offset, u.excludeCache)
		content.speeds, content.speedsOK = answer.Speeds, true
		content.messages, content.messagesOK = sumMessages(answer.Messages), query.Messages
		o.overviewContent = content
		o.version++
		if plain {
			m.cache.overview.put(period, now, content)
		}
		m.loadRanks(o.version, from, until, now, filter, plain, period)
	})
}

// loadOptions reads the models, the providers and the purposes the filter's menus offer for the
// shown period, in one read grouped by model and provider and split by purpose.
// It runs when a menu opens, and again when the period has changed since.
func (m *Model) loadOptions() {
	u := &m.usage
	f := &u.options
	now := m.now()
	from, until := m.bounds(now)
	if f.loading || (f.loaded && f.since == from && f.until == until && m.now().Sub(f.at) <= usageFreshFor) {
		return
	}
	query := agents.StatsQuery{SinceMs: from, UntilMs: until, GroupBy: "modelProvider", SplitBy: "purpose", UTCOffsetSeconds: utcOffset(now)}
	source := m.opts.Source
	f.begin()
	load(m, &f.seq, "agentSessions.stats", func(ctx context.Context) (agents.Stats, error) {
		return source.Stats(ctx, query)
	}, func(stats agents.Stats, err error) {
		f.finish(err)
		f.at = now
		if err != nil {
			return
		}
		f.since, f.until = from, until
		f.models, f.providers, f.purposes = optionNames(stats.Summaries)
	})
}

// setFilter sums only the requests the filter keeps, on the Overview, the Requests tab and the
// Sessions tab. The answers on the tabs are for the old filter, so they are dropped and read again.
func (m *Model) setFilter(filter usageFilter) {
	m.usage.filter = filter
	m.queryChanged()
}

// setSplit divides the usage by another dimension.
func (m *Model) setSplit(split usageSplit) {
	if m.usage.split == split {
		return
	}
	m.usage.split = split
	m.queryChanged()
}

// setExcludeCache counts the tokens without the cache's, or with them again. When Core only sent
// the top few ranked folders or sessions, those cards are read again for the new ranking basis.
func (m *Model) setExcludeCache(exclude bool) {
	u := &m.usage
	if u.excludeCache == exclude {
		return
	}
	u.excludeCache = exclude
	u.overview.overviewContent = m.withBasis(u.overview.overviewContent)
	u.overview.version++
	u.requests.version++
	o := &u.overview
	if o.ranksOK && (o.projectsTotal > len(o.projects) || o.sessionRanksTotal > len(o.sessionRanks)) {
		now := m.now()
		from, until := m.bounds(now)
		m.loadRanks(o.version, from, until, now, u.filter, m.plainOverview(), u.period)
	}
}

// queryChanged drops the answers of the three tabs, which are for another query, and reads the shown
// one again, showing what the cache kept when the query is the plain one.
func (m *Model) queryChanged() {
	u := &m.usage
	ss := &u.sessions
	ss.stale()
	ss.usageSessionsContent = usageSessionsContent{}
	ss.reset()
	ss.shown = usageSessionsShown
	o := &u.overview
	o.stale()
	o.overviewContent = overviewContent{}
	o.reset()
	o.version++
	r := &u.requests
	r.stale()
	r.requestsContent = requestsContent{}
	r.reset()
	r.offset, r.detail = 0, nil
	r.version++
	if m.plainOverview() || m.plainRequests() || m.plainSessions() {
		m.restoreUsage(false)
	}
	m.ensureUsage()
}
