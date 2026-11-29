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

// overviewModel is the Overview tab's answer: the period's calls summed by agent, by model and
// by day, the models' speeds and the agents' latest allowance.
type overviewModel struct {
	loadState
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
	failedOnly bool
	session    *sessionFilter
	offset     int
	list       agents.CallList
	totals     tokenSums
	calls      uint64
	failed     uint64
	cost       float64
	priced     bool
	detail     *agents.CallRow
}

// sessionFilter keeps the requests of one session.
type sessionFilter struct {
	agent, id, title string
}

// usageSessionsModel is the Sessions tab: the period's sessions with what each used, latest
// first, and what the session list records of them.
type usageSessionsModel struct {
	loadState
	rows     []agents.Summary
	sessions map[sessionRef]agents.RecordedSession
	priced   bool
	shown    int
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

// ensureUsage reads the shown tab when it has no answer for the shown period.
func (m *Model) ensureUsage() {
	u := &m.usage
	switch u.tab {
	case usageRequests:
		if !u.requests.loaded && !u.requests.loading {
			m.loadRequests()
		}
	case usageSessions:
		if !u.sessions.loaded && !u.sessions.loading {
			m.loadUsageSessions()
		}
	default:
		if !u.overview.loaded && !u.overview.loading {
			m.loadOverview()
		}
	}
}

// loadUsage reads the shown tab again.
func (m *Model) loadUsage() {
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

// setPeriod sums another period: every tab's answer is for the old one, so each reads again
// when shown, and the requests start from the newest.
func (m *Model) setPeriod(period usagePeriod) {
	u := &m.usage
	if u.period == period {
		return
	}
	u.period = period
	u.overview.stale()
	u.requests.stale()
	u.requests.offset = 0
	u.requests.detail = nil
	u.sessions.stale()
	u.sessions.shown = usageSessionsShown
	m.ensureUsage()
}

// overviewAnswer is what the Overview tab reads in one go.
type overviewAnswer struct {
	byAgent, byModel, byDay agents.Stats
}

// loadOverview reads the period's sums by agent and by model and, for a period of days, by day.
func (m *Model) loadOverview() {
	o := &m.usage.overview
	now := m.now()
	from := since(m.usage.period, now)
	offset := utcOffset(now)
	daily := m.usage.period != periodToday && m.usage.period != period24h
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
		if daily {
			query.GroupBy = "day"
			answer.byDay, err = source.Stats(ctx, query)
		}
		return answer, err
	}, func(answer overviewAnswer, err error) {
		o.finish(err)
		if err != nil {
			return
		}
		o.since, o.daily = from, daily
		o.byAgent = byTotal(answer.byAgent.Summaries)
		o.byModel = byTotal(answer.byModel.Summaries)
		o.byDay = answer.byDay.Summaries
		o.limits = answer.byAgent.RateLimits
		o.speeds = make(map[string]agents.SpeedRank, len(answer.byModel.Speeds))
		for _, rank := range answer.byModel.Speeds {
			o.speeds[rank.Model] = rank
		}
		o.totals, o.calls, o.failed, o.cost, o.priced = sumUp(o.byAgent)
		o.compactions = 0
		for _, summary := range o.byAgent {
			o.compactions += summary.CompactionCalls
		}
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
	from := since(m.usage.period, now)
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
		if err != nil {
			return
		}
		r.list = answer.list
		r.totals, r.calls, r.failed, r.cost, r.priced = sumUp(answer.totals.Summaries)
	})
}

// showRequests filters the requests, from the first page.
func (m *Model) showRequests(failedOnly bool, session *sessionFilter) {
	r := &m.usage.requests
	r.failedOnly, r.session = failedOnly, session
	r.offset, r.detail = 0, nil
	r.stale()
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
	from := since(m.usage.period, now)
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
	calls   uint64
	empty   bool
}

// buckets lays the daily sums out on the calendar from the period's first day to today, with
// the days nothing was recorded as empty bars, and folds them into weeks when there are more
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
		b := bucket{start: day, empty: !ok}
		if ok {
			t := sums(summary.Tokens)
			b.in, b.out, b.calls = t.prompt(), t.output, summary.Calls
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
			weeks = append(weeks, bucket{start: monday, week: true, empty: true})
		}
		week := &weeks[len(weeks)-1]
		week.in += day.in
		week.out += day.out
		week.calls += day.calls
		week.empty = week.empty && day.empty
	}
	return weeks
}
