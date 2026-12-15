package aiwindow

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

const (
	// sessionsListed is how many of the latest sessions the Sessions page reads at first; a
	// folder that holds more reads its own pages when it opens.
	sessionsListed = 100
	// folderPage is how many sessions an open folder reads at a time, and so how many more its
	// button shows.
	folderPage = 100
	// foldersPage is how many folders the list shows at first, and how many more its button shows.
	foldersPage = 100
	// sessionsSearched is the most hits a search reads.
	sessionsSearched = 200
	// otherAgentsShown is the most sessions of other agents a search lists.
	otherAgentsShown = 20
	// searchDelay is how long the search waits after the last key before it reads.
	searchDelay = 200 * time.Millisecond
	// searchMinRunes is the fewest letters a search reads for: one letter finds nearly every session.
	searchMinRunes = 2
)

// sessionsModel is the state of the Sessions page: the agent shown, the latest sessions with the
// folders they ran in, the folders open, the session whose details are open, and the search.
type sessionsModel struct {
	loadState
	// agent is the key of the agent shown, "" for all.
	agent string
	list  agents.SessionList
	// folders are the folders of the agent's sessions, latest first. projects are the ones Core
	// gives no category and others the roots, temporary and hidden folders, which the list keeps
	// apart under one folded row; setFolders keeps the three together.
	folders, projects, others []folderRow
	// folderLimit is how many of the projects the list shows, foldersPage while it is 0, and
	// otherLimit the same for the other folders.
	folderLimit, otherLimit int
	// othersOpen says the user unfolded the other folders. It stays as the user left it when the
	// agent shown changes.
	othersOpen bool
	// open are the open folders by directory, with the pages they read.
	open map[string]*folderState
	// detail is the session whose details are open, command the command that continues it in a
	// terminal, and export the export of a session to a file.
	detail  *sessionRef
	command sessionCommand
	export  sessionExport
	// subagents are the subagents of the open session, read when its panel opens.
	subagents sessionSubagents
	// menu is the directory of the folder whose menu is open, when menuOpen.
	menu     string
	menuOpen bool

	// counts are the agents' session counts by key, "" for all.
	counts    map[string]uint64
	countsSeq int

	// usage is the tokens and cost of each session over all time, with what each of its models
	// used, loaded on demand for the sessions shown on the page. usageRequested tracks which
	// sessions already have a read in flight or completed for the current reload so opening a
	// folder does not duplicate or cancel the initial list's usage read.
	usage          map[sessionRef]sessionUsage
	usageRequested map[sessionRef]bool
	usageSeq       int

	// query is the search field's text; typed is the text the delay last started for, and
	// searched the text the shown results are for, "" when no search is shown.
	query, typed, searched string
	delay                  int
	search                 loadState
	found                  []agents.RecordedSession
	// hits are where the search found its words in each found session, which the session's
	// details open the conversation at.
	hits map[sessionRef]agents.SearchHit
	// elsewhere are the sessions of the other agents that hold the words, which a search of one
	// agent lists after its own results.
	elsewhere []foundSession
	// extrasSeq counts the searches, so what the other agents' search reads for an older one is
	// dropped.
	extrasSeq int
}

// sessionUsage is what one session used: all of it, and by model, the one that made the most
// requests first.
type sessionUsage struct {
	total  agents.Summary
	models []agents.Summary
}

// foundSession is a session a search of other agents found, and where the search found its words.
type foundSession struct {
	session agents.RecordedSession
	hit     agents.SearchHit
}

// folderRow is one folder of the list: its directory, how many sessions ran in it, the latest
// of them and its title, and the category Core gives a folder that is not a project's.
type folderRow struct {
	cwd         string
	count       uint64
	updatedAtMs int64
	latest      string
	category    string
}

// folderState is an open folder and the pages of its sessions it read.
type folderState struct {
	loadState
	sessions []agents.RecordedSession
	total    uint64
}

// sessionAgents are the agent keys the shown agent filters to, nil for all.
func (s *sessionsModel) sessionAgents() []string {
	if s.agent == "" {
		return nil
	}
	return []string{s.agent}
}

// reloadSessions reads the shown agent's latest sessions, the open folders and the counts
// again, and the search when one is shown.
func (m *Model) reloadSessions() {
	s := &m.sessions
	keys := s.sessionAgents()
	source := m.opts.Source
	s.begin()
	load(m, &s.seq, "agentSessions.list", func(ctx context.Context) (agents.SessionList, error) {
		return source.ListPage(ctx, agents.ListQuery{Agents: keys, Order: "updated", Limit: sessionsListed, Titles: true})
	}, func(list agents.SessionList, err error) {
		first := !s.answered
		s.finish(err)
		if err != nil {
			return
		}
		s.list = list
		s.usageRequested = nil
		s.setFolders(folders(list))
		m.loadSessionUsageFor(list.Sessions, true)
		if first {
			m.openLatestFolder()
		}
		for cwd, folder := range s.open {
			if folder.answered {
				m.loadFolder(cwd, false)
			}
		}
	})
	m.loadCounts()
	if s.searched != "" {
		m.searchSessions(s.searched)
	}
}

// loadSessionUsageFor reads sums by session and model only for the listed sessions not yet
// requested in the current reload, avoiding an unbounded all-history stats query. When replace is
// true, a successful read replaces s.usage; a failed read leaves any previous sums intact.
func (m *Model) loadSessionUsageFor(sessions []agents.RecordedSession, replace bool) {
	s := &m.sessions
	if s.usageRequested == nil {
		s.usageRequested = make(map[sessionRef]bool, len(sessions))
	}
	seen := make(map[string]struct{}, len(sessions))
	var ids []string
	var refs []sessionRef
	for _, session := range sessions {
		if session.SessionID == "" {
			continue
		}
		ref := sessionRef{session.Agent, session.SessionID}
		if s.usageRequested[ref] {
			continue
		}
		refs = append(refs, ref)
		if _, dup := seen[session.SessionID]; dup {
			continue
		}
		seen[session.SessionID] = struct{}{}
		ids = append(ids, session.SessionID)
		if len(ids) == maxListPage {
			break
		}
	}
	if len(ids) == 0 {
		return
	}
	for _, ref := range refs {
		s.usageRequested[ref] = true
	}
	query := agents.StatsQuery{
		Agents: s.sessionAgents(), SessionIDs: ids,
		GroupBy: "session", SplitBy: "model", UTCOffsetSeconds: utcOffset(m.now()),
	}
	source := m.opts.Source
	agentFilter := s.agent
	load(m, &s.usageSeq, "agentSessions.stats", func(ctx context.Context) (agents.Stats, error) {
		return source.Stats(ctx, query)
	}, func(stats agents.Stats, err error) {
		if err != nil || s.agent != agentFilter {
			return
		}
		fetched := sessionUsages(stats.Summaries)
		if replace || s.usage == nil {
			s.usage = fetched
			return
		}
		for ref, one := range fetched {
			s.usage[ref] = one
		}
	})
}

// sessionUsages are the sums of a session-and-model answer by session: each session's models,
// the one that made the most requests first, and the sum of them all.
func sessionUsages(summaries []agents.Summary) map[sessionRef]sessionUsage {
	usage := make(map[sessionRef]sessionUsage, len(summaries))
	for _, summary := range summaries {
		ref := sessionRef{summary.Key.Agent, summary.Key.SessionID}
		one := usage[ref]
		addSummary(&one.total, summary)
		one.models = append(one.models, summary)
		usage[ref] = one
	}
	for ref, one := range usage {
		sort.SliceStable(one.models, func(i, j int) bool {
			a, b := one.models[i], one.models[j]
			if a.Calls != b.Calls {
				return a.Calls > b.Calls
			}
			return modelOf(a) < modelOf(b)
		})
		usage[ref] = one
	}
	return usage
}

// modelOf is the model a session-and-model sum is of, "" for the requests that name none.
func modelOf(summary agents.Summary) string {
	if summary.Split == nil {
		return ""
	}
	return summary.Split.Model
}

// loadCounts reads how many sessions each agent of the catalog recorded, and all of them.
func (m *Model) loadCounts() {
	s := &m.sessions
	var keys []string
	for _, agent := range m.agents() {
		keys = append(keys, agent.Key)
	}
	source := m.opts.Source
	load(m, &s.countsSeq, "agentSessions.list", func(ctx context.Context) (map[string]uint64, error) {
		counts := make(map[string]uint64, len(keys)+1)
		all, err := source.ListPage(ctx, agents.ListQuery{Limit: 1})
		if err != nil {
			return nil, err
		}
		counts[""] = all.Total
		for _, key := range keys {
			one, err := source.ListPage(ctx, agents.ListQuery{Agents: []string{key}, Limit: 1})
			if err != nil {
				return nil, err
			}
			counts[key] = one.Total
		}
		return counts, nil
	}, func(counts map[string]uint64, err error) {
		if err == nil {
			s.counts = counts
		}
	})
}

// showAgent shows the sessions of the agent of key, "" for all.
func (m *Model) showAgent(key string) {
	s := &m.sessions
	if s.agent == key {
		return
	}
	s.agent = key
	s.open, s.detail, s.menuOpen = nil, nil, false
	s.list, s.folderLimit, s.otherLimit = agents.SessionList{}, 0, 0
	s.setFolders(nil)
	s.answered = false
	m.reloadSessions()
}

// toggleFolder opens or folds the folder of cwd; an open folder reads its first page.
func (m *Model) toggleFolder(cwd string) {
	s := &m.sessions
	if _, open := s.open[cwd]; open {
		delete(s.open, cwd)
		return
	}
	if s.open == nil {
		s.open = map[string]*folderState{}
	}
	s.open[cwd] = &folderState{}
	m.loadFolder(cwd, false)
}

// openLatestFolder opens the project of the latest session, the one the user most likely came
// for, when the list first shows: the others stay folded so a long list stays short. The folder of
// sessions that ran in no directory is not one, since it has no pages to read, and neither is a
// root, temporary or hidden folder, where an agent ran for a moment or a tool ran it. A folder
// opened before the list came, as a session shown from the Usage page opens its own, stays the
// only one.
func (m *Model) openLatestFolder() {
	if len(m.sessions.open) > 0 {
		return
	}
	for _, folder := range m.sessions.projects {
		if folder.cwd != "" {
			m.toggleFolder(folder.cwd)
			return
		}
	}
}

// setFolders keeps the folders of the list, and splits them into the projects and the other
// folders, each latest first.
func (s *sessionsModel) setFolders(rows []folderRow) {
	s.folders, s.projects, s.others = rows, nil, nil
	for _, row := range rows {
		if row.category == "" {
			s.projects = append(s.projects, row)
		} else {
			s.others = append(s.others, row)
		}
	}
}

// folderCategory is the category the list gives the folder of cwd: "" for a project, and for a
// folder the list does not hold, as one only a search found may be.
func (s *sessionsModel) folderCategory(cwd string) string {
	for _, row := range s.others {
		if row.cwd == cwd {
			return row.category
		}
	}
	return ""
}

// shownFolders are the projects the list shows now: its first folderLimit.
func (s *sessionsModel) shownFolders() []folderRow {
	return firstFolders(s.projects, s.folderLimit)
}

// shownOthers are the other folders the list shows while they are unfolded: its first
// otherLimit.
func (s *sessionsModel) shownOthers() []folderRow {
	return firstFolders(s.others, s.otherLimit)
}

// firstFolders are the first limit rows, foldersPage of them while limit is 0.
func firstFolders(rows []folderRow, limit int) []folderRow {
	if limit == 0 {
		limit = foldersPage
	}
	return rows[:min(limit, len(rows))]
}

// showMoreFolders shows the next foldersPage projects of the list.
func (m *Model) showMoreFolders() {
	s := &m.sessions
	s.folderLimit = len(s.shownFolders()) + foldersPage
}

// showMoreOthers shows the next foldersPage other folders of the list.
func (m *Model) showMoreOthers() {
	s := &m.sessions
	s.otherLimit = len(s.shownOthers()) + foldersPage
}

// toggleOthers unfolds or folds the other folders. Their folders stay as they were: one the user
// opened shows its sessions again when they unfold.
func (m *Model) toggleOthers() {
	m.sessions.othersOpen = !m.sessions.othersOpen
}

// loadFolder reads the first page of an open folder's sessions or, with more, the page after
// the ones it holds. A folder without a directory shows the sessions the list read, since the
// list has no filter for it.
func (m *Model) loadFolder(cwd string, more bool) {
	s := &m.sessions
	folder := s.open[cwd]
	if folder == nil || cwd == "" {
		return
	}
	offset := 0
	if more {
		offset = len(folder.sessions)
	}
	query := agents.ListQuery{Agents: s.sessionAgents(), Cwd: cwd, Order: "updated", Offset: offset, Limit: folderPage, Titles: true}
	source := m.opts.Source
	folder.begin()
	load(m, &folder.seq, "agentSessions.list", func(ctx context.Context) (agents.SessionList, error) {
		return source.ListPage(ctx, query)
	}, func(list agents.SessionList, err error) {
		folder.finish(err)
		if err != nil {
			return
		}
		if more {
			folder.sessions = append(folder.sessions, list.Sessions...)
		} else {
			folder.sessions = list.Sessions
		}
		folder.total = list.Total
		m.loadSessionUsageFor(list.Sessions, false)
	})
}

// folderSessions are the sessions an open folder shows: the pages it read or, before they come,
// the list's sessions that ran in it.
func (s *sessionsModel) folderSessions(cwd string) []agents.RecordedSession {
	if folder := s.open[cwd]; folder != nil && folder.answered {
		return folder.sessions
	}
	var sessions []agents.RecordedSession
	for _, session := range s.list.Sessions {
		if session.Cwd == cwd {
			sessions = append(sessions, session)
		}
	}
	return sessions
}

// searchText is the words of the search field, white space folded to single spaces: "" when they
// are fewer than searchMinRunes letters, which search nothing.
func searchText(field string) string {
	text := strings.Join(strings.Fields(field), " ")
	if utf8.RuneCountInString(text) < searchMinRunes {
		return ""
	}
	return text
}

// typedQuery starts the delay of a search when the field's text changed since the last paint;
// the search runs once the user has stopped typing for searchDelay.
func (m *Model) typedQuery() {
	s := &m.sessions
	if s.query == s.typed {
		return
	}
	s.typed = s.query
	s.delay++
	mine, query := s.delay, searchText(s.query)
	if query == "" {
		m.searchSessions("")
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
			if s.delay == mine {
				m.searchSessions(query)
			}
		})
	})
}

// searchNow searches for the field's words at once, as Enter asks, unless the results shown or
// still coming are for them already.
func (m *Model) searchNow() {
	s := &m.sessions
	s.typed = s.query
	s.delay++
	query := searchText(s.query)
	if query == s.searched && s.search.err == "" {
		return
	}
	m.searchSessions(query)
}

// searchSessions shows the sessions whose messages hold every word of query, "" for none, and a
// search of one agent also looks for the words in the other agents' sessions.
func (m *Model) searchSessions(query string) {
	s := &m.sessions
	s.searched = query
	s.extrasSeq++
	if query == "" {
		s.search.seq++
		s.search = loadState{seq: s.search.seq}
		s.found, s.hits, s.elsewhere = nil, nil, nil
		return
	}
	search := agents.SearchQuery{Text: query, Agents: s.sessionAgents(), Limit: sessionsSearched, Snippets: true}
	source := m.opts.Source
	mine := s.extrasSeq
	s.search.begin()
	load(m, &s.search.seq, "agentSessions.search", func(ctx context.Context) ([]agents.FoundSession, error) {
		return source.SearchSessions(ctx, search)
	}, func(found []agents.FoundSession, err error) {
		s.search.finish(err)
		if err != nil {
			return
		}
		s.found = s.found[:0]
		s.hits = make(map[sessionRef]agents.SearchHit, len(found))
		s.elsewhere = nil
		for _, one := range found {
			s.found = append(s.found, one.Session)
			s.hits[sessionRef{one.Session.Agent, one.Session.SessionID}] = one.Hit
		}
		m.loadSessionUsageFor(s.found, false)
		m.searchElsewhere(query, mine)
	})
}

// searchIsCurrent says the search that started as number mine is the one shown, so what it
// still reads belongs on the page.
func (s *sessionsModel) searchIsCurrent(query string, mine int) bool {
	return s.searched == query && s.extrasSeq == mine
}

// searchElsewhere looks for the words in the sessions of the agents other than the one shown,
// when one is. The agents the user has not allowed Lithe to read are left out: Core reads none of
// their sessions. The answer is an addition to the results: a failure is logged by its code and
// leaves the area empty.
func (m *Model) searchElsewhere(query string, mine int) {
	s := &m.sessions
	if s.agent == "" {
		return
	}
	var others []string
	for _, agent := range m.agents() {
		if agent.Key != s.agent && agent.MayReadSessions {
			others = append(others, agent.Key)
		}
	}
	if len(others) == 0 {
		return
	}
	source, parent := m.opts.Source, m.ctx
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		found, err := source.SearchSessions(ctx, agents.SearchQuery{Text: query, Agents: others, Limit: otherAgentsShown, Snippets: true})
		cancel()
		if parent.Err() != nil {
			return
		}
		rows := make([]foundSession, 0, len(found))
		for _, one := range found[:min(len(found), otherAgentsShown)] {
			rows = append(rows, foundSession{session: one.Session, hit: one.Hit})
		}
		m.post(func() {
			if !s.searchIsCurrent(query, mine) {
				return
			}
			if err != nil {
				m.failed("agentSessions.search", err)
				return
			}
			s.elsewhere = rows
		})
	})
}

// clearSearch empties the search field and shows the folders again.
func (m *Model) clearSearch() {
	s := &m.sessions
	s.query, s.typed = "", ""
	s.delay++
	m.searchSessions("")
}

// toggleDetail opens or closes the details of a session.
func (m *Model) toggleDetail(session agents.RecordedSession) {
	s := &m.sessions
	ref := sessionRef{session.Agent, session.SessionID}
	if s.detail != nil && *s.detail == ref {
		s.detail = nil
		s.command = sessionCommand{seq: s.command.seq + 1}
		s.subagents = sessionSubagents{loadState: loadState{seq: s.subagents.seq + 1}}
		return
	}
	s.detail = &ref
	m.loadResumeCommand(session)
	m.loadSubagents(session)
}

// sessionRequests shows the Usage page's requests of one session over all time, since the
// session may be older than the period the page sums.
func (m *Model) sessionRequests(session agents.RecordedSession) {
	u := &m.usage
	if u.period != periodAll {
		m.applyPeriod(periodAll)
	}
	m.page = PageUsage
	m.showRequests(false, &sessionFilter{agent: session.Agent, id: session.SessionID, title: session.Title})
}

// resume asks the main window to resume session.
func (m *Model) resume(session agents.RecordedSession) {
	if m.opts.Resume == nil {
		return
	}
	m.opts.Resume(Resume{PluginID: session.PluginID, AgentID: session.AgentID, SessionID: session.SessionID, Cwd: session.Cwd})
	m.record("aiWindow.sessions.resume")
}

// View is a request to show a recorded session's conversation in the main window.
type View struct {
	Session agents.RecordedSession
	// Hit is where a search found its words in the session, which the conversation opens at; nil
	// opens it from its end.
	Hit *agents.SearchHit
}

// view asks the main window to show session's conversation, at hit when the request names one.
func (m *Model) view(session agents.RecordedSession, hit *agents.SearchHit) {
	if m.opts.View == nil {
		return
	}
	m.opts.View(View{Session: session, Hit: hit})
	if hit != nil {
		m.record("aiWindow.sessions.viewHit")
		return
	}
	m.record("aiWindow.sessions.view")
}

// revealSession shows a session's file or folder in the system's file manager, away from the
// window's thread as Reveal asks; a failure goes to the log by its code.
func (m *Model) revealSession(path string) {
	reveal := m.opts.Reveal
	if reveal == nil || path == "" {
		return
	}
	m.record("aiWindow.sessions.reveal")
	m.spawn(func() {
		if err := reveal(path); err != nil {
			m.post(func() { m.failed("aiWindow.reveal", err) })
		}
	})
}

// openSessionSettings opens the settings page where the user allows reading an agent's sessions.
func (m *Model) openSessionSettings() {
	if m.opts.OpenSessionSettings == nil {
		return
	}
	m.opts.OpenSessionSettings()
	m.record("aiWindow.sessions.openSettings")
}

// consentAgents are the agents of the catalog whose plugins declare they can read sessions that the
// user has not allowed to yet, within the agent shown. They are why a list may lack sessions.
func (m *Model) consentAgents() []Agent {
	var waiting []Agent
	for _, agent := range m.agents() {
		if agent.ReadsSessions && !agent.MayReadSessions && (m.sessions.agent == "" || m.sessions.agent == agent.Key) {
			waiting = append(waiting, agent)
		}
	}
	return waiting
}

// readable says the agents shown include one whose sessions the user allowed to read.
func (m *Model) readable() bool {
	for _, agent := range m.agents() {
		if agent.MayReadSessions && (m.sessions.agent == "" || m.sessions.agent == agent.Key) {
			return true
		}
	}
	return false
}

// folders are the folders of a list, latest first: the groups Core counted and the folders of
// sessions the list read that the groups leave out, as they do when Core cut them short. A
// folder's title is the title of its latest session the list read.
func folders(list agents.SessionList) []folderRow {
	rows := make([]folderRow, 0, len(list.Groups))
	seen := make(map[string]int, len(list.Groups))
	for _, group := range list.Groups {
		seen[group.Cwd] = len(rows)
		rows = append(rows, folderRow{cwd: group.Cwd, count: group.Count, updatedAtMs: group.UpdatedAtMs, category: group.Category})
	}
	counted := len(rows)
	titled := make(map[string]bool, len(rows))
	for _, session := range list.Sessions {
		at, ok := seen[session.Cwd]
		if !ok {
			at = len(rows)
			seen[session.Cwd] = at
			rows = append(rows, folderRow{cwd: session.Cwd, updatedAtMs: session.UpdatedAtMs})
		}
		if at >= counted {
			rows[at].count++
		}
		if !titled[session.Cwd] {
			titled[session.Cwd] = true
			rows[at].latest = session.Title
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].updatedAtMs > rows[j].updatedAtMs })
	return rows
}

// foundFolders groups the sessions a search found by the folder they ran in, in the order of
// their first hit. category tells a folder that is not a project's, so its row is tagged as in the
// list.
func foundFolders(found []agents.RecordedSession, category func(cwd string) string) []folderRow {
	var rows []folderRow
	seen := map[string]int{}
	for _, session := range found {
		at, ok := seen[session.Cwd]
		if !ok {
			at = len(rows)
			seen[session.Cwd] = at
			rows = append(rows, folderRow{cwd: session.Cwd, updatedAtMs: session.UpdatedAtMs, latest: session.Title, category: category(session.Cwd)})
		}
		rows[at].count++
	}
	return rows
}
