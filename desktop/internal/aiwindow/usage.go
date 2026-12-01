package aiwindow

import (
	"context"
	"sort"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// usageTab is a tab of the Usage page.
type usageTab uint8

const (
	// usageOverview sums the period: the allowance, the totals, the tokens by day, the agents
	// and the models.
	usageOverview usageTab = iota
	// usageRequests lists the period's requests one by one.
	usageRequests
	// usageSessions lists the period's sessions with what each used.
	usageSessions
)

// usagePeriod is the stretch of time the Usage page sums, counted on the local calendar.
type usagePeriod uint8

const (
	periodToday usagePeriod = iota
	period24h
	period7d
	period30d
	periodAll
)

// periodCount is how many periods there are, for the cache that keeps an answer of each.
const periodCount = int(periodAll) + 1

const (
	// requestsPage is how many requests one page of the table holds.
	requestsPage = 100
	// maxRequestsOffset is the furthest page agentSessions.calls reaches.
	maxRequestsOffset = 50_000
	// usageSessionsShown is how many sessions the Sessions tab shows at first and adds on each
	// "Show more".
	usageSessionsShown = 50
	// weeklyAfterDays is the span past which a bar of the chart is a week, not a day.
	weeklyAfterDays = 60
)

// loadState is where one read stands: running, answered for the query shown, failed with a
// code, and whether any answer has arrived yet, so a reload keeps the last answer on screen.
type loadState struct {
	seq             int
	loading, loaded bool
	answered        bool
	err             string
	// at is when the last read of the Usage page started, which decides whether the answer is
	// fresh enough to show without reading again.
	at time.Time
}

// begin marks a read as started.
func (s *loadState) begin() { s.loading = true }

// finish records how a read ended.
func (s *loadState) finish(err error) {
	s.loading, s.loaded = false, true
	s.err = ""
	if err != nil {
		s.err = errorCode(err)
		return
	}
	s.answered = true
}

// settle marks the answer as the one read at at, which the next show reads again once it is old.
func (s *loadState) settle(at time.Time) {
	s.answered, s.loaded, s.loading, s.err, s.at = true, true, false, "", at
}

// reset marks the tab as having no answer.
func (s *loadState) reset() {
	s.answered, s.loaded, s.err = false, false, ""
}

// stale marks the answer as one for another query, so the next show reads again. A read still
// running is for the old query too: its answer is dropped when it comes, and the next show starts
// a read of its own.
func (s *loadState) stale() {
	s.loaded = false
	if s.loading {
		s.seq++
		s.loading = false
	}
}

// usageModel is the state of the Usage page.
type usageModel struct {
	tab      usageTab
	period   usagePeriod
	overview overviewModel
	requests requestsModel
	sessions usageSessionsModel
}

// overviewModel is the Overview tab: the state of its read and its answer.
type overviewModel struct {
	loadState
	overviewContent
	// version changes with the content, so the chart draws its labels afresh.
	version uint32
}

// overviewContent is the Overview tab's answer: the period's calls summed by agent, by model and
// by day, the models' speeds and the agents' latest allowance. The slices are never changed once
// they are set, so the cache and the tab share them.
type overviewContent struct {
	since            int64
	byAgent, byModel []agents.Summary
	byDay            []agents.Summary
	daily            bool
	speeds           map[string]agents.SpeedRank
	limits           []agents.RateSnapshot
	totals           tokenSums
	calls, failed    uint64
	cost             float64
	priced           bool
	compactions      uint64
}

// requestsModel is the Requests tab: the filters, the page shown, the totals of the same
// filters, and the request whose details are open.
type requestsModel struct {
	loadState
	requestsContent
	failedOnly bool
	session    *sessionFilter
	offset     int
	detail     *agents.CallRow
}

// requestsContent is the page of requests shown and the totals of the filters it was read with.
type requestsContent struct {
	list   agents.CallList
	totals tokenSums
	calls  uint64
	failed uint64
	cost   float64
	priced bool
}

// plain says the tab shows the first page of every request of the period: the one page the cache
// keeps.
func (r *requestsModel) plain() bool { return !r.failedOnly && r.session == nil && r.offset == 0 }

// sessionFilter keeps the requests of one session.
type sessionFilter struct {
	agent, id, title string
}

// usageSessionsModel is the Sessions tab: the period's sessions with what each used, latest
// first, and what the session list records of them.
type usageSessionsModel struct {
	loadState
	usageSessionsContent
	shown int
}

// usageSessionsContent is the Sessions tab's answer.
type usageSessionsContent struct {
	rows     []agents.Summary
	sessions map[sessionRef]agents.RecordedSession
	priced   bool
}

// sessionRef names a session of an agent.
type sessionRef struct{ agent, id string }

func (u *usageModel) init() {
	u.period = period7d
	u.sessions.shown = usageSessionsShown
}

// busy says the shown tab is reading.
func (u *usageModel) busy() bool {
	switch u.tab {
	case usageRequests:
		return u.requests.loading
	case usageSessions:
		return u.sessions.loading
	}
	return u.overview.loading
}

// since is where period starts at now: local midnight for today and the calendar days before it
// for seven and thirty days, a day back for the last 24 hours, and the beginning for all.
func since(period usagePeriod, now time.Time) int64 {
	y, mo, d := now.Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	switch period {
	case periodToday:
		return midnight.UnixMilli()
	case period24h:
		return now.Add(-24 * time.Hour).UnixMilli()
	case period7d:
		return midnight.AddDate(0, 0, -6).UnixMilli()
	case period30d:
		return midnight.AddDate(0, 0, -29).UnixMilli()
	}
	return 0
}

// utcOffset is the local offset from UTC at now, which Core needs to count calendar days.
func utcOffset(now time.Time) int {
	_, offset := now.Zone()
	return offset
}

// needsRead says a tab has no answer for the shown period, or has one older than usageFreshFor.
func (m *Model) needsRead(s *loadState) bool {
	if s.loading {
		return false
	}
	return !s.loaded || m.now().Sub(s.at) > usageFreshFor
}

// ensureUsage reads the shown tab when it has no fresh answer for the shown period. A tab with
// an older answer keeps showing it while the read runs.
func (m *Model) ensureUsage() {
	u := &m.usage
	switch u.tab {
	case usageRequests:
		if m.needsRead(&u.requests.loadState) {
			m.loadRequests()
		}
	case usageSessions:
		if m.needsRead(&u.sessions.loadState) {
			m.loadUsageSessions()
		}
	default:
		if m.needsRead(&u.overview.loadState) {
			m.loadOverview()
		}
	}
}

// loadUsage reads the shown tab again, and the days of the chart with it.
func (m *Model) loadUsage() {
	m.cache.days.invalidate()
	switch m.usage.tab {
	case usageRequests:
		m.loadRequests()
	case usageSessions:
		m.loadUsageSessions()
	default:
		m.loadOverview()
	}
}

// showUsageTab switches the Usage page to tab.
func (m *Model) showUsageTab(tab usageTab) {
	m.usage.tab = tab
	m.ensureUsage()
}

// setPeriod sums another period: it shows what the cache kept for it at once, and reads again
// when that is not fresh.
func (m *Model) setPeriod(period usagePeriod) {
	if m.usage.period == period {
		return
	}
	m.applyPeriod(period)
	m.ensureUsage()
}

// applyPeriod makes period the shown one. The answers on the tabs are for the old period, so a
// read that is still running is dropped, and each tab shows the answer the cache kept for the
// new period, or none: the numbers of another period are never shown under this one's name.
func (m *Model) applyPeriod(period usagePeriod) {
	u := &m.usage
	u.period = period
	u.overview.stale()
	u.requests.stale()
	u.sessions.stale()
	u.requests.offset = 0
	u.requests.detail = nil
	u.sessions.shown = usageSessionsShown
	m.restoreUsage(true)
}

// restoreUsage puts what the cache kept for the shown period on the tabs. A tab without a kept
// answer is emptied when clear says the answer on it is for another period, and keeps its
// answer otherwise.
func (m *Model) restoreUsage(clear bool) {
	u := &m.usage
	now := m.now()
	if entry, ok := m.cache.overview.get(u.period, now); ok {
		u.overview.overviewContent = entry.content
		u.overview.version++
		u.overview.settle(entry.at)
	} else if clear {
		u.overview.overviewContent = overviewContent{}
		u.overview.reset()
	}
	if entry, ok := m.cache.sessions.get(u.period, now); ok {
		u.sessions.usageSessionsContent = entry.content
		u.sessions.settle(entry.at)
	} else if clear {
		u.sessions.usageSessionsContent = usageSessionsContent{}
		u.sessions.reset()
	}
	m.restoreRequests(clear)
}

// restoreRequests puts the cached first page of the period on the Requests tab when it shows
// every request; with a filter or a later page there is nothing kept for it.
func (m *Model) restoreRequests(clear bool) {
	r := &m.usage.requests
	if r.plain() {
		if entry, ok := m.cache.requests.get(m.usage.period, m.now()); ok {
			r.requestsContent = entry.content
			r.settle(entry.at)
			return
		}
	}
	if clear {
		r.requestsContent = requestsContent{}
		r.reset()
	}
}

// overviewAnswer is what the Overview tab reads in one go: the sums by agent and by model, and
// for the chart the days the cache did not keep.
type overviewAnswer struct {
	byAgent, byModel agents.Stats
	// tail and head are the days read for the chart: from where the cache ends up to today, and
	// before where it begins.
	tail, head []agents.Summary
}

// loadOverview reads the period's sums by agent and by model and, for a period of days, by day.
// The days that are over come from the cache; only the days since the last read, and the days
// before it when the period grew, are asked of Core.
func (m *Model) loadOverview() {
	o := &m.usage.overview
	now := m.now()
	period := m.usage.period
	from := since(period, now)
	offset := utcOffset(now)
	daily := period != periodToday && period != period24h
	var days dayRead
	if daily {
		days = m.cache.days.plan(from, now, offset)
	}
	source := m.opts.Source
	o.begin()
	load(m, &o.seq, "agentSessions.stats", func(ctx context.Context) (overviewAnswer, error) {
		var answer overviewAnswer
		var err error
		query := agents.StatsQuery{SinceMs: from, GroupBy: "agent", UTCOffsetSeconds: offset}
		if answer.byAgent, err = source.Stats(ctx, query); err != nil {
			return answer, err
		}
		query.GroupBy = "model"
		if answer.byModel, err = source.Stats(ctx, query); err != nil {
			return answer, err
		}
		if !daily {
			return answer, nil
		}
		query.GroupBy, query.SinceMs = "day", days.since
		tail, err := source.Stats(ctx, query)
		if err != nil {
			return answer, err
		}
		answer.tail = tail.Summaries
		if days.headUntil != 0 {
			query.SinceMs, query.UntilMs = days.headSince, days.headUntil
			head, err := source.Stats(ctx, query)
			if err != nil {
				return answer, err
			}
			answer.head = head.Summaries
		}
		return answer, nil
	}, func(answer overviewAnswer, err error) {
		o.finish(err)
		o.at = now
		if err != nil {
			return
		}
		content := overviewContent{since: from, daily: daily}
		content.byAgent = byTotal(answer.byAgent.Summaries)
		content.byModel = byTotal(answer.byModel.Summaries)
		if daily {
			content.byDay = m.cache.days.merge(days, now, answer.tail, answer.head)
		}
		content.limits = answer.byAgent.RateLimits
		content.speeds = make(map[string]agents.SpeedRank, len(answer.byModel.Speeds))
		for _, rank := range answer.byModel.Speeds {
			content.speeds[rank.Model] = rank
		}
		content.totals, content.calls, content.failed, content.cost, content.priced = sumUp(content.byAgent)
		for _, summary := range content.byAgent {
			content.compactions += summary.CompactionCalls
		}
		o.overviewContent = content
		o.version++
		m.cache.overview.put(period, now, content)
	})
}

// requestsAnswer is what the Requests tab reads in one go: the page and the sums of the same
// filters.
type requestsAnswer struct {
	list   agents.CallList
	totals agents.Stats
}

// loadRequests reads the shown page of the period's requests and the totals of the same
// filters.
func (m *Model) loadRequests() {
	r := &m.usage.requests
	now := m.now()
	period := m.usage.period
	from := since(period, now)
	keep := r.plain()
	calls := agents.CallsQuery{SinceMs: from, Offset: r.offset, Limit: requestsPage}
	stats := agents.StatsQuery{SinceMs: from, GroupBy: "agent", UTCOffsetSeconds: utcOffset(now)}
	if r.failedOnly {
		failed := true
		calls.Failed = &failed
	}
	if r.session != nil {
		calls.Agents, calls.SessionID = []string{r.session.agent}, r.session.id
		stats.Agents, stats.SessionID = calls.Agents, r.session.id
	}
	source := m.opts.Source
	r.begin()
	load(m, &r.seq, "agentSessions.calls", func(ctx context.Context) (requestsAnswer, error) {
		var answer requestsAnswer
		var err error
		if answer.list, err = source.Calls(ctx, calls); err != nil {
			return answer, err
		}
		answer.totals, err = source.Stats(ctx, stats)
		return answer, err
	}, func(answer requestsAnswer, err error) {
		r.finish(err)
		r.at = now
		if err != nil {
			return
		}
		r.list = answer.list
		r.totals, r.calls, r.failed, r.cost, r.priced = sumUp(answer.totals.Summaries)
		if keep {
			m.cache.requests.put(period, now, r.requestsContent)
		}
	})
}

// showRequests filters the requests, from the first page.
func (m *Model) showRequests(failedOnly bool, session *sessionFilter) {
	r := &m.usage.requests
	r.failedOnly, r.session = failedOnly, session
	r.offset, r.detail = 0, nil
	r.stale()
	m.restoreRequests(false)
	m.usage.tab = usageRequests
	m.ensureUsage()
}

// pageRequests moves to the page that starts at offset.
func (m *Model) pageRequests(offset int) {
	r := &m.usage.requests
	r.offset = max(0, min(offset, maxRequestsOffset))
	m.loadRequests()
}

// usageSessionsAnswer is what the Sessions tab reads in one go: the sums by session and the
// sessions the list records over the period, for their titles and directories.
type usageSessionsAnswer struct {
	stats agents.Stats
	list  agents.SessionList
}

// loadUsageSessions reads the period's sums by session and the recorded sessions they name.
func (m *Model) loadUsageSessions() {
	s := &m.usage.sessions
	now := m.now()
	period := m.usage.period
	from := since(period, now)
	stats := agents.StatsQuery{SinceMs: from, GroupBy: "session", UTCOffsetSeconds: utcOffset(now)}
	list := agents.ListQuery{ActiveSinceMs: from, Titles: true, Limit: maxListPage}
	source := m.opts.Source
	s.begin()
	load(m, &s.seq, "agentSessions.stats", func(ctx context.Context) (usageSessionsAnswer, error) {
		var answer usageSessionsAnswer
		var err error
		if answer.stats, err = source.Stats(ctx, stats); err != nil {
			return answer, err
		}
		answer.list, err = source.ListPage(ctx, list)
		return answer, err
	}, func(answer usageSessionsAnswer, err error) {
		s.finish(err)
		s.at = now
		if err != nil {
			return
		}
		rows := append([]agents.Summary(nil), answer.stats.Summaries...)
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].LastStartedAt > rows[j].LastStartedAt })
		s.rows = rows
		s.sessions = make(map[sessionRef]agents.RecordedSession, len(answer.list.Sessions))
		for _, session := range answer.list.Sessions {
			s.sessions[sessionRef{session.Agent, session.SessionID}] = session
		}
		_, _, _, _, s.priced = sumUp(rows)
		m.cache.sessions.put(period, now, s.usageSessionsContent)
	})
}

// maxListPage is the most sessions one agentSessions.list page holds.
const maxListPage = 500

// byTotal is summaries with the one that used the most tokens first.
func byTotal(summaries []agents.Summary) []agents.Summary {
	out := append([]agents.Summary(nil), summaries...)
	sort.SliceStable(out, func(i, j int) bool { return sums(out[i].Tokens).total() > sums(out[j].Tokens).total() })
	return out
}

// sums are a summary's tokens as the window adds them.
func sums(tokens agents.Tokens) tokenSums {
	return tokenSums{
		input: tokens.Input, output: tokens.Output, cacheRead: tokens.CacheRead,
		cacheWrite: tokens.CacheWrite5m + tokens.CacheWrite1h, reasoning: tokens.Reasoning,
	}
}

// add adds o to t.
func (t *tokenSums) add(o tokenSums) {
	t.input += o.input
	t.output += o.output
	t.cacheRead += o.cacheRead
	t.cacheWrite += o.cacheWrite
	t.reasoning += o.reasoning
}

// sumUp adds summaries up: their tokens, calls, failed calls and cost, and whether any call of
// them has a price.
func sumUp(summaries []agents.Summary) (totals tokenSums, calls, failed uint64, cost float64, priced bool) {
	for _, summary := range summaries {
		totals.add(sums(summary.Tokens))
		calls += summary.Calls
		failed += summary.FailedCalls
		if summary.Cost != nil && summary.Cost.PricedCalls > 0 {
			cost += summary.Cost.USD
			priced = true
		}
	}
	return totals, calls, failed, cost, priced
}

// bucket is a bar of the chart: a day, or a week starting on Monday.
type bucket struct {
	start   time.Time
	week    bool
	in, out uint64
}

// buckets lays the daily sums out on the calendar from the period's first day to today, with
// the days nothing was recorded as bars of nothing, and folds them into weeks when there are more
// than weeklyAfterDays of them.
func buckets(byDay []agents.Summary, from int64, now time.Time) []bucket {
	location := now.Location()
	days := make(map[string]agents.Summary, len(byDay))
	first := ""
	for _, summary := range byDay {
		days[summary.Key.Date] = summary
		if first == "" || summary.Key.Date < first {
			first = summary.Key.Date
		}
	}
	y, mo, d := now.Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, location)
	start := today
	if from > 0 {
		at := time.UnixMilli(from).In(location)
		y, mo, d = at.Date()
		start = time.Date(y, mo, d, 0, 0, 0, 0, location)
	} else if first != "" {
		if parsed, err := time.ParseInLocation("2006-01-02", first, location); err == nil {
			start = parsed
		}
	}
	var out []bucket
	for day := start; !day.After(today); day = day.AddDate(0, 0, 1) {
		summary, ok := days[day.Format("2006-01-02")]
		b := bucket{start: day}
		if ok {
			t := sums(summary.Tokens)
			b.in, b.out = t.prompt(), t.output
		}
		out = append(out, b)
	}
	if len(out) <= weeklyAfterDays {
		return out
	}
	var weeks []bucket
	for _, day := range out {
		monday := day.start.AddDate(0, 0, -((int(day.start.Weekday()) + 6) % 7))
		if len(weeks) == 0 || !weeks[len(weeks)-1].start.Equal(monday) {
			weeks = append(weeks, bucket{start: monday, week: true})
		}
		week := &weeks[len(weeks)-1]
		week.in += day.in
		week.out += day.out
	}
	return weeks
}
