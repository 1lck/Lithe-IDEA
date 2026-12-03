package aiwindow

import (
	"context"
	"sort"
	"strings"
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
	// periodCustom is the stretch of whole days the user picked with the date fields.
	periodCustom
)

// periodCount is how many periods there are, for the cache that keeps an answer of each. The
// custom period is never kept: its days are the user's to change.
const periodCount = int(periodCustom) + 1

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

// forget drops the answer and, with a read still running, its answer too: both are of records that
// are gone.
func (s *loadState) forget() {
	s.reset()
	s.stale()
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
	tab    usageTab
	period usagePeriod
	// custom is the range of periodCustom.
	custom dateRange
	// filter, metric, line and split are how the Overview narrows, plots and divides what it sums;
	// they outlive a change of period.
	filter usageFilter
	metric usageMetric
	line   bool
	split  usageSplit
	// searchText is the search field's text; searchTyped is the text the delay last started for,
	// and searchSeq tells the delays apart, so only the last one applies.
	searchText, searchTyped string
	searchSeq               int
	// refreshEvery is how often the shown tab reads again by itself; 0 is never. stopRefresh ends
	// the timer that does it.
	refreshEvery time.Duration
	stopRefresh  context.CancelFunc
	options      filterOptions
	export       exportModel
	overview     overviewModel
	requests     requestsModel
	sessions     usageSessionsModel
}

// overviewModel is the Overview tab: the state of its read and its answer.
type overviewModel struct {
	loadState
	overviewContent
	// version changes with the content, so the chart draws its labels afresh.
	version uint32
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

// civilDate keeps a displayed date in UTC so calendar arithmetic never crosses a clock change.
func civilDate(at time.Time) time.Time {
	y, m, d := at.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// localDayStart converts a civil date to its first actual instant in location.
func localDayStart(date time.Time, location *time.Location) time.Time {
	// Trying the preceding offset first selects the earlier midnight when it occurs twice.
	prior := utcOffset(date.Add(-24 * time.Hour).In(location))
	candidate := date.Add(-time.Duration(prior) * time.Second).In(location)
	offset := utcOffset(candidate)
	if offset == prior {
		return candidate
	}
	midnight := date.Add(-time.Duration(offset) * time.Second).In(location)
	start, _ := candidate.ZoneBounds()
	if !start.IsZero() && midnight.Before(start) {
		// Midnight falls in a gap. The day begins when the new offset takes effect.
		return start
	}
	return midnight
}

// since returns the first instant in the selected period.
func since(period usagePeriod, now time.Time) int64 {
	date := civilDate(now)
	switch period {
	case periodToday:
	case period7d:
		date = date.AddDate(0, 0, -6)
	case period30d:
		date = date.AddDate(0, 0, -29)
	case period24h:
		return now.Add(-24 * time.Hour).UnixMilli()
	default:
		return 0
	}
	return localDayStart(date, now.Location()).UnixMilli()
}

// dateRange holds inclusive civil dates as UTC midnights, as used by the date pickers.
type dateRange struct{ from, to time.Time }

// defaultRange is the last seven days: where the custom period starts when it is first chosen.
func defaultRange(now time.Time) dateRange {
	today := civilDate(now)
	return dateRange{from: today.AddDate(0, 0, -6), to: today}
}

// bounds are where the shown period starts and ends in Unix milliseconds, the starts of local days for a
// custom range. The end is exclusive; it is 0 for a period that reaches now, which keeps counting
// what is recorded from now on.
func (m *Model) bounds(now time.Time) (from, until int64) {
	u := &m.usage
	if u.period != periodCustom {
		return since(u.period, now), 0
	}
	location := now.Location()
	first := localDayStart(u.custom.from, location)
	end := localDayStart(u.custom.to.AddDate(0, 0, 1), location)
	if end.Before(first) {
		end = localDayStart(u.custom.from.AddDate(0, 0, 1), location)
	}
	if !end.After(now) {
		return first.UnixMilli(), end.UnixMilli()
	}
	return first.UnixMilli(), 0
}

// hourly says the chart of the shown period has a bar for each hour: the last day, today, and a
// custom range of at most two days.
func (m *Model) hourly(now time.Time) bool {
	u := &m.usage
	switch u.period {
	case periodToday, period24h:
		return true
	case periodCustom:
		from, until := m.bounds(now)
		if until == 0 {
			until = now.UnixMilli()
		}
		return until-from <= 2*24*hourMillis+hourMillis
	}
	return false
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

// setPeriod sums another period: it shows what the cache kept for it at once, and reads again
// when that is not fresh.
func (m *Model) setPeriod(period usagePeriod) {
	if m.usage.period == period {
		return
	}
	if period == periodCustom && m.usage.custom.from.IsZero() {
		m.usage.custom = defaultRange(m.now())
	}
	m.applyPeriod(period)
	m.ensureUsage()
}

// setCustomRange sums the days from first to last, both included. A range that runs backwards is
// turned around, and one that reaches past today ends today: nothing is recorded in the future.
func (m *Model) setCustomRange(first, last time.Time) {
	now := m.now()
	first, last = civilDate(first), civilDate(last)
	if last.Before(first) {
		first, last = last, first
	}
	today := civilDate(now)
	if first.After(today) {
		first = today
	}
	if last.After(today) {
		last = today
	}
	u := &m.usage
	if u.period == periodCustom && u.custom.from.Equal(first) && u.custom.to.Equal(last) {
		return
	}
	u.custom = dateRange{from: first, to: last}
	m.applyPeriod(periodCustom)
	m.ensureUsage()
}

// typedSearch starts the delay of the search when the field's text changed since the last paint:
// the Overview is narrowed once the user has stopped typing for searchDelay, and an emptied field
// shows every request again at once.
func (m *Model) typedSearch() {
	u := &m.usage
	if u.searchText == u.searchTyped {
		return
	}
	u.searchTyped = u.searchText
	u.searchSeq++
	mine, text := u.searchSeq, strings.TrimSpace(u.searchText)
	if text == "" {
		m.applySearch("")
		return
	}
	done := m.ctx.Done()
	m.spawn(func() {
		timer := time.NewTimer(searchDelay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-done:
			return
		}
		m.post(func() {
			if u.searchSeq == mine {
				m.applySearch(text)
			}
		})
	})
}

// applySearch narrows the Overview to the requests that hold every word of text, "" for all of
// them. The same words as before change nothing.
func (m *Model) applySearch(text string) {
	filter := m.usage.filter
	if strings.TrimSpace(filter.search) == text {
		return
	}
	filter.search = text
	m.setFilter(filter)
}

// clearFilters shows every request again: it empties the search field and every part of the
// filter.
func (m *Model) clearFilters() {
	u := &m.usage
	u.searchText, u.searchTyped = "", ""
	u.searchSeq++
	if u.filter.none() {
		return
	}
	m.setFilter(usageFilter{})
}

// refreshIntervals are the choices of how often the shown tab reads again by itself; the first,
// 0, is never.
var refreshIntervals = []time.Duration{0, 30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute}

// setRefreshInterval makes the shown tab read again by itself every every, or never when it is 0.
// The timer belongs to the window: it stops with it.
func (m *Model) setRefreshInterval(every time.Duration) {
	u := &m.usage
	if u.stopRefresh != nil {
		u.stopRefresh()
		u.stopRefresh = nil
	}
	u.refreshEvery = max(every, 0)
	if u.refreshEvery == 0 {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	u.stopRefresh = cancel
	ticker := time.NewTicker(u.refreshEvery)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.post(func() {
					if ctx.Err() == nil {
						m.autoRefresh()
					}
				})
			}
		}
	}()
}

// autoRefresh reads the shown tab again when the Usage page is the one shown and no read of the
// tab is running.
func (m *Model) autoRefresh() {
	if !m.started || m.page != PageUsage || m.usage.busy() {
		return
	}
	switch m.usage.tab {
	case usageRequests:
		m.loadRequests()
	case usageSessions:
		m.loadUsageSessions()
	default:
		m.loadOverview()
	}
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
	// The cache keeps the plain answer of each period only: one for another filter, split or range
	// is never kept, so it is read again.
	if entry, ok := m.cache.overview.get(u.period, now); ok && m.plainOverview() {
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
	from, until := m.bounds(now)
	keep := r.plain()
	calls := agents.CallsQuery{SinceMs: from, UntilMs: until, Offset: r.offset, Limit: requestsPage}
	stats := agents.StatsQuery{SinceMs: from, UntilMs: until, GroupBy: "agent", UTCOffsetSeconds: utcOffset(now)}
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
	from, until := m.bounds(now)
	stats := agents.StatsQuery{SinceMs: from, UntilMs: until, GroupBy: "session", UTCOffsetSeconds: utcOffset(now)}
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
