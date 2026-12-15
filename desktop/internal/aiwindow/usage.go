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
	// periodCustom is the stretch the user picked with the date and time fields.
	periodCustom
	// periodHours is the last hours, as many as the user chose: usageModel.hours.
	periodHours
)

// cached says the cache keeps an answer of the period: the periods that count from the calendar and
// have no number or days of the user's own.
func (p usagePeriod) cached() bool { return p < periodCustom }

// The hours the "last hours" period reaches back: at least one, and no more than a month.
const (
	minHours     = 1
	maxHours     = 720
	defaultHours = 6
)

// periodCount is how many periods there are, for the cache that keeps an answer of each. The
// custom period and the last hours are never kept: their span is the user's to change.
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
	// custom is the range of periodCustom, hours how far back periodHours reaches.
	custom dateRange
	hours  int
	// focus narrows the shown period to one bar of a chart, until it is clicked again or the period
	// changes; nil shows the whole period.
	focus *usageFocus
	// excludeCache counts the tokens without the cache's, in every figure of the page that sums them.
	excludeCache bool
	// filter, metric, line and split are how the Overview narrows, plots and divides what it sums;
	// they outlive a change of period. The Requests tab narrows its table and its totals by the
	// same filter.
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
	// requestColWidths and breakdownColWidths hold user-resized widths keyed by stable column IDs.
	requestColWidths   map[string]float32
	breakdownColWidths map[string]float32
	options            filterOptions
	export             exportModel
	overview           overviewModel
	requests           requestsModel
	sessions           usageSessionsModel
	// heat is the activity calendar under the Overview's chart.
	heat heatModel
	// quota is how the allowance cards are arranged and breakdown how the list of groups is shown;
	// both outlive the window (usage_layout.go).
	quota     quotaOptions
	breakdown breakdownMode
	// allowance is what the allowance cards do besides showing it: asking for it now, the alerts
	// on its windows and the history of them.
	allowance allowanceModel
}

// overviewModel is the Overview tab: the state of its read and its answer.
type overviewModel struct {
	loadState
	overviewContent
	// version changes with the content, so the chart draws its labels afresh.
	version uint32
	// ranksSeq counts the reads of the folders and sessions ranked under the chart, which follow the
	// overview's own read.
	ranksSeq int
}

// stale marks the answer as one for another query, and drops the rankings that follow it.
func (o *overviewModel) stale() {
	o.loadState.stale()
	o.ranksSeq++
}

// forget drops the answer and the rankings that follow it.
func (o *overviewModel) forget() {
	o.loadState.forget()
	o.ranksSeq++
}

// requestsModel is the Requests tab: the page shown, the totals of the same filters, the session
// it is narrowed to, and the request whose details are open. The page of the Usage filters, the
// range and the focus applies to it as to the Overview.
type requestsModel struct {
	loadState
	requestsContent
	session *sessionFilter
	// curve is how full the context of that session was, request by request; empty without one.
	curve  contextCurve
	offset int
	detail *agents.CallRow
	// version changes with the content, so the strip draws its labels afresh.
	version uint32
}

// requestsContent is the page of requests shown and the totals of the filters it was read with,
// as Core sums them, and the requests of each hour or day for the strip over the table.
type requestsContent struct {
	since, until   int64
	coveredUntilMs int64
	fromSnapshot   bool
	list           agents.CallList
	totalSummary   agents.Summary
	totals         tokenSums
	calls          uint64
	failed         uint64
	cost           float64
	priced         bool
	unpriced       uint64
	// hit is Core's cache hit rate of the requests that report their cache counts, nil when none do.
	hit    *float64
	slots  []slot
	hourly bool
}

// plainRequests says the tab shows the first page of every request of the period: the one page
// the cache keeps.
func (m *Model) plainRequests() bool {
	u := &m.usage
	return u.filter.none() && u.focus == nil && u.requests.session == nil && u.requests.offset == 0
}

// sessionFilter keeps the requests of one session.
type sessionFilter struct {
	agent, id, title string
}

// usageSessionsModel is the Sessions tab: the sessions of the requests the page shows, over the
// period and under its filters, with what each used, latest first, and what the session list
// records of them.
type usageSessionsModel struct {
	loadState
	usageSessionsContent
	shown int
}

// usageSessionsContent is the Sessions tab's answer.
type usageSessionsContent struct {
	rows     []agents.Summary
	total    int
	sessions map[sessionRef]agents.RecordedSession
	priced   bool
}

// sessionRef names a session of an agent.
type sessionRef struct{ agent, id string }

func (u *usageModel) init() {
	u.period = period7d
	u.hours = defaultHours
	u.custom.toMin = lastMinute
	u.sessions.shown = usageSessionsShown
}

// tokens is a sum of tokens as the page counts it: with the cache's, or without when the user asked.
func (u *usageModel) tokens(t tokenSums) uint64 {
	if u.excludeCache {
		return t.uncached()
	}
	return t.total()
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
		m.ensureHeat()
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
		m.loadHeat()
	}
}

// showUsageTab switches the Usage page to tab.
func (m *Model) showUsageTab(tab usageTab) {
	m.usage.tab = tab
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
		m.loadHeat()
	}
}

// applyPeriod makes period the shown one. The answers on the tabs are for the old period, so a
// read that is still running is dropped, and each tab shows the answer the cache kept for the
// new period, or none: the numbers of another period are never shown under this one's name.
func (m *Model) applyPeriod(period usagePeriod) {
	u := &m.usage
	u.period = period
	u.focus = nil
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
		u.overview.overviewContent = m.withBasis(entry.content)
		u.overview.version++
		u.overview.settle(entry.at)
	} else if clear {
		u.overview.overviewContent = overviewContent{}
		u.overview.reset()
	}
	if entry, ok := m.cache.sessions.get(u.period, now); ok && m.plainSessions() {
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
	if m.plainRequests() {
		if entry, ok := m.cache.requests.get(m.usage.period, m.now()); ok {
			r.requestsContent = entry.content
			r.curve = contextCurve{}
			r.version++
			r.settle(entry.at)
			return
		}
	}
	if clear {
		r.requestsContent = requestsContent{}
		r.reset()
	}
}

// requestsAnswer is what the Requests tab reads in one go: the page, and one snapshot of the
// same filters over the same stretch, for the totals and the strip over the table.
type requestsAnswer struct {
	list  agents.CallList
	stats agents.Stats
	// session is the latest requests of the session the tab is narrowed to, whatever the period
	// and the filters, which the context curve is drawn from.
	session agents.CallList
}

// loadRequests reads the shown page of the requests the Usage filters keep over the page's stretch,
// and what Core sums for the same requests.
func (m *Model) loadRequests() {
	u := &m.usage
	r := &u.requests
	now := m.now()
	period := u.period
	from, until := m.bounds(now)
	offset := usageOffset(until, now)
	hourly := m.hourly(now)
	keep := m.plainRequests()
	filter, split, session := u.filter, u.split, r.session
	incremental := keep && r.fromSnapshot && until == 0 && r.coveredUntilMs > 0 && sameDay(r.at, now) &&
		r.since == from && r.until == until && r.hourly == hourly
	base := r.requestsContent
	querySince := from
	if incremental {
		querySince = r.coveredUntilMs + 1
	}
	// The page the table shows carries the start of each request's prompt; Core reads it through the
	// agent's plugin and keeps no copy, and the cache below keeps it only in memory.
	calls := agents.CallsQuery{SinceMs: querySince, UntilMs: until, Offset: r.offset, Limit: requestsPage, Previews: true}
	filter.applyCalls(&calls)
	var whole *agents.CallsQuery
	if session != nil {
		calls.Agents, calls.SessionID = []string{session.agent}, session.id
		whole = &agents.CallsQuery{Agents: calls.Agents, SessionID: session.id, Limit: agents.MaxCallsPage}
	}
	stats := overviewQuery(querySince, until, now, hourly, filter, split, session)
	source := m.opts.Source
	r.begin()
	load(m, &r.seq, "agentSessions.calls", func(ctx context.Context) (requestsAnswer, error) {
		var answer requestsAnswer
		var err error
		if answer.list, err = source.Calls(ctx, calls); err != nil {
			return answer, err
		}
		if answer.stats, err = source.Stats(ctx, stats); err != nil || whole == nil {
			return answer, err
		}
		answer.session, err = source.Calls(ctx, *whole)
		return answer, err
	}, func(answer requestsAnswer, err error) {
		r.finish(err)
		r.at = now
		if err != nil {
			return
		}
		if incremental {
			merged, _ := mergeRequestsDelta(base, answer.list, answer.stats, from, until, hourly, split, now, offset, u.excludeCache)
			r.requestsContent = merged
			r.version++
			m.cache.requests.put(period, now, r.requestsContent)
			return
		}
		content := buildOverview(answer.stats, from, until, hourly, split, now, offset, u.excludeCache)
		r.list = answer.list
		r.curve = buildContextCurve(answer.session)
		r.setStats(content)
		r.coveredUntilMs = callsWatermark(answer.list, answer.stats)
		r.version++
		if keep {
			m.cache.requests.put(period, now, r.requestsContent)
		}
	})
}

// setStats takes the totals and the bars of an overview snapshot of the requests the tab shows.
func (r *requestsContent) setStats(o overviewContent) {
	r.since, r.until, r.coveredUntilMs = o.since, o.until, o.coveredUntilMs
	r.totalSummary = o.total
	r.totals, r.calls, r.failed, r.cost, r.priced, r.unpriced = o.totals, o.calls, o.failed, o.cost, o.priced, o.unpriced
	r.hit = o.total.CacheHitRate
	r.slots, r.hourly = o.slots, o.hourly
}

// showRequests shows the requests, from the first page, of one session when there is one, and of the
// failed ones when failedOnly: the outcome of the Usage filters, which the tab shares. A request
// list that is not asked for the failures drops a filter to them.
func (m *Model) showRequests(failedOnly bool, session *sessionFilter) {
	u := &m.usage
	r := &u.requests
	filter := u.filter
	switch {
	case failedOnly:
		filter.outcome = outcomeFailed
	case filter.outcome == outcomeFailed:
		filter.outcome = outcomeAny
	}
	r.session = session
	r.offset, r.detail = 0, nil
	// Another session's curve is never shown under this one: the read below draws this one's.
	r.curve = contextCurve{}
	u.tab = usageRequests
	if filter.outcome != u.filter.outcome {
		u.filter = filter
		m.queryChanged()
		return
	}
	r.stale()
	m.restoreRequests(false)
	m.ensureUsage()
}

// viewCall asks the main window to show the session of a request, opened at the prompt that began
// the request's turn when the plugin reports where it is, otherwise at the request itself. The
// conversation reads the request's file as Core's cache last read it, which may be a subagent's.
func (m *Model) viewCall(row agents.CallRow) {
	if m.showCall(row) {
		m.record("aiWindow.usage.viewCall")
	}
}

// showCall asks the main window to show the session of a request at the request, as viewCall
// does, and says whether it asked.
func (m *Model) showCall(row agents.CallRow) bool {
	if m.opts.View == nil || !callLocatable(row) {
		return false
	}
	call := row.Call
	at := call.Range
	if call.PromptRange != nil {
		at = *call.PromptRange
	}
	session := agents.RecordedSession{
		Agent: row.Agent, SessionID: call.SessionID, Path: row.Path, ReadBytes: row.ReadBytes, Generation: row.Generation,
		Cwd: row.Cwd, PluginID: row.PluginID, AgentID: row.AgentID,
	}
	hit := agents.SearchHit{
		Agent: row.Agent, Path: row.Path, SessionID: call.SessionID, AtMs: call.StartedAtMs, Range: at,
		PluginID: row.PluginID, AgentID: row.AgentID, ReadBytes: row.ReadBytes, Generation: row.Generation,
	}
	m.opts.View(View{Session: session, Hit: &hit})
	return true
}

// callLocatable says a request names where it is in its session: its session, its file and its
// lines. Any generation is one, zero included: Core draws it at random.
func callLocatable(row agents.CallRow) bool {
	call := row.Call
	return call.SessionID != "" && row.Path != "" && call.Range.End > call.Range.Start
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

// plainSessions says the Sessions tab shows every session of a period that the cache keeps: no
// filter, no search and no stretch a bar narrowed the page to. The cache holds that one answer for a
// period and never one for a filter.
func (m *Model) plainSessions() bool {
	u := &m.usage
	return u.period.cached() && u.focus == nil && u.filter.none()
}

// loadUsageSessions reads the first page of sums by session of the requests the page shows, over
// the period or the stretch a bar narrowed it to, under the filters of the page, and resolves
// titles only for the sessions on that page.
func (m *Model) loadUsageSessions() { m.loadUsageSessionsPage(false) }

// loadMoreUsageSessions appends the next page of sums by session when Core reported more rows.
func (m *Model) loadMoreUsageSessions() {
	s := &m.usage.sessions
	if s.loading {
		return
	}
	if s.shown < len(s.rows) {
		s.shown += usageSessionsShown
		return
	}
	if len(s.rows) >= s.total {
		return
	}
	m.loadUsageSessionsPage(true)
}

func (m *Model) loadUsageSessionsPage(more bool) {
	s := &m.usage.sessions
	now := m.now()
	period := m.usage.period
	plain := m.plainSessions()
	from, until := m.bounds(now)
	offset := 0
	if more {
		offset = len(s.rows)
	}
	stats := agents.StatsQuery{
		SinceMs: from, UntilMs: until, GroupBy: "session",
		OrderBy: "lastStartedAt", Offset: offset, Limit: usageSessionsShown,
		UTCOffsetSeconds: utcOffset(now),
	}
	m.usage.filter.applyStats(&stats)
	source := m.opts.Source
	s.begin()
	load(m, &s.seq, "agentSessions.stats", func(ctx context.Context) (usageSessionsAnswer, error) {
		var answer usageSessionsAnswer
		var err error
		if answer.stats, err = source.Stats(ctx, stats); err != nil {
			return answer, err
		}
		if ids := uniqueSummarySessionIDs(answer.stats.Summaries); len(ids) > 0 {
			answer.list, err = source.ListPage(ctx, agents.ListQuery{
				SessionIDs: ids,
				Titles:     true,
				Limit:      len(ids),
			})
		}
		return answer, err
	}, func(answer usageSessionsAnswer, err error) {
		s.finish(err)
		s.at = now
		if err != nil {
			return
		}
		rows := append([]agents.Summary(nil), answer.stats.Summaries...)
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].LastStartedAt > rows[j].LastStartedAt })
		_, _, _, _, pagePriced := sumUp(rows)
		if more {
			s.rows = append(s.rows, rows...)
			if s.sessions == nil {
				s.sessions = make(map[sessionRef]agents.RecordedSession, len(answer.list.Sessions))
			}
			for _, session := range answer.list.Sessions {
				s.sessions[sessionRef{session.Agent, session.SessionID}] = session
			}
			s.total = max(answer.stats.TotalSummaries, len(s.rows))
			s.shown = len(s.rows)
			s.priced = s.priced || pagePriced
			return
		}
		s.rows = rows
		s.total = max(answer.stats.TotalSummaries, len(rows))
		s.shown = max(usageSessionsShown, len(rows))
		s.sessions = make(map[sessionRef]agents.RecordedSession, len(answer.list.Sessions))
		for _, session := range answer.list.Sessions {
			s.sessions[sessionRef{session.Agent, session.SessionID}] = session
		}
		s.priced = pagePriced
		if plain {
			m.cache.sessions.put(period, now, s.usageSessionsContent)
		}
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
