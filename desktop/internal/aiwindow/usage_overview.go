package aiwindow

import (
	"context"
	"sort"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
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

// value is what a summary counts for the metric, and whether it has anything to count: a group
// with no call that has a speed has no speed, which the chart leaves as a gap and not as zero.
func (m usageMetric) value(s agents.Summary) (float64, bool) {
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
	return float64(sums(s.Tokens).total()), true
}

// usageSplit is what the chart and the list divide the usage by.
type usageSplit uint8

const (
	splitModel usageSplit = iota
	splitModelProvider
	splitProvider
	splitAgent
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
	}
	return "model"
}

// groupID tells the groups of one split apart: the parts of the key the split names.
func groupID(key agents.GroupKey) string {
	return key.Agent + "\x00" + key.Model + "\x00" + key.Provider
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

// rankGroups is summaries as rows, the one that used the most tokens first.
func rankGroups(summaries []agents.Summary) []groupRow {
	rows := make([]groupRow, 0, len(summaries))
	for _, summary := range summaries {
		rows = append(rows, groupRow{id: groupID(summary.Key), key: summary.Key, summary: summary})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := sums(rows[i].summary.Tokens).total(), sums(rows[j].summary.Tokens).total()
		if a != b {
			return a > b
		}
		return rows[i].id < rows[j].id
	})
	return rows
}

// slot is a bar of the chart: an hour, a day or a week, with what each group used in it.
type slot struct {
	// x is where the bar sits: the days since 1970 of its first day, or the hours since 1970 on
	// the wall clock of the offset the days were counted with.
	x      float32
	week   bool
	groups map[string]agents.Summary
}

// overviewContent is the Overview tab's answer: the period's total, its groups for the list, its
// bars for the chart and the agents' latest allowance. Nothing in it is changed once it is set,
// so the cache and the tab share it.
type overviewContent struct {
	// since and until bound the period, in Unix milliseconds; until is 0 for a period that is
	// still going.
	since, until int64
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
		out = append(out, slot{x: float32((at + shift) / hourMillis), groups: groupsOf(byStart[at])})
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
	midnight := func(at time.Time) time.Time {
		y, mo, d := at.Date()
		return time.Date(y, mo, d, 0, 0, 0, 0, location)
	}
	today := midnight(now)
	start, last := today, today
	switch {
	case from > 0:
		start = midnight(time.UnixMilli(from).In(location))
	case first != "":
		if parsed, err := time.ParseInLocation("2006-01-02", first, location); err == nil {
			start = parsed
		}
	}
	if until > 0 {
		if end := midnight(time.UnixMilli(until - 1).In(location)); end.Before(last) {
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
		y, mo, d := at.Date()
		return float32(time.Date(y, mo, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	}
	out := make([]slot, 0, len(days))
	if len(days) <= weeklyAfterDays {
		for _, d := range days {
			out = append(out, slot{x: number(d.start), groups: d.groups})
		}
		return out
	}
	for _, d := range days {
		monday := d.start.AddDate(0, 0, -((int(d.start.Weekday()) + 6) % 7))
		if len(out) == 0 || out[len(out)-1].x != number(monday) {
			out = append(out, slot{x: number(monday), week: true, groups: map[string]agents.Summary{}})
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

// overviewAnswer is what the Overview tab reads in one go: the total with the allowance, the
// groups, and for the chart the hours or the days the cache did not keep.
type overviewAnswer struct {
	all, list agents.Stats
	// tail and head are the series read for the chart: from where the cache ends up to today, and
	// before where it begins.
	tail, head []agents.Summary
}

// defaultSplit is the split the Overview opens with, and the only one the cache keeps.
const defaultSplit = splitModel

// plainOverview says the Overview shows every request split the usual way over a period that
// the cache keeps: the one answer it holds for a period.
func (m *Model) plainOverview() bool {
	u := &m.usage
	return u.period != periodCustom && u.filter.none() && u.split == defaultSplit
}

// loadOverview reads the period's total, its groups and its series. The days that are over come
// from the cache; only the days since the last read, and the days before it when the period
// grew, are asked of Core.
func (m *Model) loadOverview() {
	u := &m.usage
	o := &u.overview
	now := m.now()
	period := u.period
	from, until := m.bounds(now)
	// The hours of the chart are named by the wall clock at the end of the period, which for a range
	// in the past is the clock it had then, not the one of today. The days of the chart are read a
	// piece at a time, each with the offset of its own days (see readDays).
	offset := utcOffset(now)
	if until > 0 {
		offset = utcOffset(time.UnixMilli(until - 1).In(now.Location()))
	}
	filter, split := u.filter, u.split
	hourly := m.hourly(now)
	cached := !hourly && period != periodCustom
	shape := filter.key() + "\x02" + split.name()
	plain := m.plainOverview()
	var days dayRead
	if !hourly {
		days = m.cache.days.plan(shape, from, now)
		if !cached {
			days = dayRead{full: true, since: from, from: from}
		}
	}
	source := m.opts.Source
	o.begin()
	load(m, &o.seq, "agentSessions.stats", func(ctx context.Context) (overviewAnswer, error) {
		var answer overviewAnswer
		var err error
		base := agents.StatsQuery{SinceMs: from, UntilMs: until, UTCOffsetSeconds: offset, Detail: true}
		filter.applyStats(&base)
		query := base
		query.GroupBy = "all"
		if answer.all, err = source.Stats(ctx, query); err != nil {
			return answer, err
		}
		query.GroupBy = split.name()
		if answer.list, err = source.Stats(ctx, query); err != nil {
			return answer, err
		}
		query.SplitBy = split.name()
		if hourly {
			query.GroupBy = "hour"
			series, err := source.Stats(ctx, query)
			answer.tail = series.Summaries
			return answer, err
		}
		// The days are read over the same requests the total counts, so with none there is nothing to
		// read; with some, the records of the period begin at the first of them.
		if len(answer.all.Summaries) == 0 || answer.all.Summaries[0].Calls == 0 {
			return answer, nil
		}
		firstAt := answer.all.Summaries[0].FirstStartedAt
		query.GroupBy = "day"
		if answer.tail, err = readDays(ctx, source, query, days.since, until, firstAt, now); err != nil {
			return answer, err
		}
		if days.headUntil != 0 {
			if answer.head, err = readDays(ctx, source, query, days.headSince, days.headUntil, firstAt, now); err != nil {
				return answer, err
			}
		}
		return answer, nil
	}, func(answer overviewAnswer, err error) {
		o.finish(err)
		o.at = now
		if err != nil {
			return
		}
		content := overviewContent{since: from, until: until, hourly: hourly, split: split}
		if len(answer.all.Summaries) > 0 {
			content.total = answer.all.Summaries[0]
		}
		content.groups = rankGroups(answer.list.Summaries)
		content.limits = answer.all.RateLimits
		series := answer.tail
		if !hourly && cached {
			series = m.cache.days.merge(days, now, answer.tail, answer.head)
		} else if !hourly {
			series = append(append([]agents.Summary(nil), answer.head...), answer.tail...)
		}
		content.slots = layoutSlots(series, hourly, from, until, now, offset)
		total := content.total
		content.totals = sums(total.Tokens)
		content.calls, content.failed, content.compactions = total.Calls, total.FailedCalls, total.CompactionCalls
		if total.Cost != nil && total.Cost.PricedCalls > 0 {
			content.cost, content.priced = total.Cost.USD, true
		}
		o.overviewContent = content
		o.version++
		if plain {
			m.cache.overview.put(period, now, content)
		}
	})
}

// loadOptions reads the models and the providers the filter's menus offer for the shown period.
// It runs when a menu opens, and again when the period has changed since.
func (m *Model) loadOptions() {
	u := &m.usage
	f := &u.options
	now := m.now()
	from, until := m.bounds(now)
	if f.loading || (f.loaded && f.since == from && f.until == until && m.now().Sub(f.at) <= usageFreshFor) {
		return
	}
	query := agents.StatsQuery{SinceMs: from, UntilMs: until, GroupBy: "modelProvider", UTCOffsetSeconds: utcOffset(now)}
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
		f.models, f.providers = optionNames(stats.Summaries)
	})
}

// setFilter sums only the requests the filter keeps. The answer on the tab is for the old filter,
// so it is dropped and read again.
func (m *Model) setFilter(filter usageFilter) {
	m.usage.filter = filter
	m.overviewQueryChanged()
}

// setSplit divides the usage by another dimension.
func (m *Model) setSplit(split usageSplit) {
	if m.usage.split == split {
		return
	}
	m.usage.split = split
	m.overviewQueryChanged()
}

// overviewQueryChanged drops the answer of the Overview tab, which is for another query, and
// reads again, showing what the cache kept when the query is the plain one.
func (m *Model) overviewQueryChanged() {
	o := &m.usage.overview
	o.stale()
	o.overviewContent = overviewContent{}
	o.reset()
	o.version++
	if m.plainOverview() {
		m.restoreUsage(false)
	}
	m.ensureUsage()
}
