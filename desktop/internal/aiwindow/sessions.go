package aiwindow

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

const (
	// sessionsListed is how many of the latest sessions the Sessions page reads at first; a
	// folder that holds more reads its own pages when it opens.
	sessionsListed = 200
	// folderPage is how many sessions an open folder reads at a time.
	folderPage = 50
	// sessionsSearched is the most hits a search reads.
	sessionsSearched = 200
	// searchDelay is how long the search waits after the last key before it reads.
	searchDelay = 250 * time.Millisecond
)

// sessionsModel is the state of the Sessions page: the agent shown, the latest sessions with the
// folders they ran in, the folders open, the session whose details are open, and the search.
type sessionsModel struct {
	loadState
	// agent is the key of the agent shown, "" for all.
	agent string
	list  agents.SessionList
	// folders are the folders of the agent's sessions, latest first.
	folders []folderRow
	// open are the open folders by directory, with the pages they read.
	open map[string]*folderState
	// detail is the session whose details are open.
	detail *sessionRef

	// counts are the agents' session counts by key, "" for all.
	counts    map[string]uint64
	countsSeq int

	// usage is the tokens and cost of each session over all time, from one sum by session of
	// the shown agent. A session that made no request has none, and so does every session until
	// the sum comes; the rows and details show their figures when it is there.
	usage    map[sessionRef]agents.Summary
	usageSeq int

	// query is the search field's text; typed is the text the delay last started for, and
	// searched the text the shown results are for, "" when no search is shown.
	query, typed, searched string
	delay                  int
	search                 loadState
	found                  []agents.RecordedSession
}

// folderRow is one folder of the list: its directory, how many sessions ran in it, the latest
// of them and its title.
type folderRow struct {
	cwd         string
	count       uint64
	updatedAtMs int64
	latest      string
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
		s.finish(err)
		if err != nil {
			return
		}
		s.list = list
		s.folders = folders(list)
		for cwd, folder := range s.open {
			if folder.answered {
				m.loadFolder(cwd, false)
			}
		}
	})
	m.loadCounts()
	m.loadSessionUsage()
	if s.searched != "" {
		m.searchSessions(s.searched)
	}
}

// loadSessionUsage reads the shown agent's sums by session over all time, for the figures of a
// session's row and details. A failed read leaves the figures out and the list as it is: they are
// an addition to it, and the failure goes to the host's log by its code.
func (m *Model) loadSessionUsage() {
	s := &m.sessions
	query := agents.StatsQuery{Agents: s.sessionAgents(), GroupBy: "session", UTCOffsetSeconds: utcOffset(m.now())}
	source := m.opts.Source
	load(m, &s.usageSeq, "agentSessions.stats", func(ctx context.Context) (agents.Stats, error) {
		return source.Stats(ctx, query)
	}, func(stats agents.Stats, err error) {
		if err != nil {
			return
		}
		usage := make(map[sessionRef]agents.Summary, len(stats.Summaries))
		for _, summary := range stats.Summaries {
			usage[sessionRef{summary.Key.Agent, summary.Key.SessionID}] = summary
		}
		s.usage = usage
	})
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
	s.open, s.detail = nil, nil
	s.list, s.folders = agents.SessionList{}, nil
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

// typedQuery starts the delay of a search when the field's text changed since the last paint;
// the search runs once the user has stopped typing for searchDelay.
func (m *Model) typedQuery() {
	s := &m.sessions
	if s.query == s.typed {
		return
	}
	s.typed = s.query
	s.delay++
	mine, query := s.delay, strings.TrimSpace(s.query)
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

// searchSessions shows the sessions whose messages hold every word of query, "" for none.
func (m *Model) searchSessions(query string) {
	s := &m.sessions
	s.searched = query
	if query == "" {
		s.search.seq++
		s.search = loadState{seq: s.search.seq}
		s.found = nil
		return
	}
	search := agents.SearchQuery{Text: query, Agents: s.sessionAgents(), Limit: sessionsSearched}
	source := m.opts.Source
	s.search.begin()
	load(m, &s.search.seq, "agentSessions.search", func(ctx context.Context) ([]agents.FoundSession, error) {
		return source.SearchSessions(ctx, search)
	}, func(found []agents.FoundSession, err error) {
		s.search.finish(err)
		if err != nil {
			return
		}
		s.found = s.found[:0]
		for _, one := range found {
			s.found = append(s.found, one.Session)
		}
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
		return
	}
	s.detail = &ref
}

// sessionRequests shows the Usage page's requests of one session over all time, since the
// session may be older than the period the page sums.
func (m *Model) sessionRequests(session agents.RecordedSession) {
	u := &m.usage
	if u.period != periodAll {
		u.period = periodAll
		u.overview.stale()
		u.sessions.stale()
		u.sessions.shown = usageSessionsShown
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

// folders are the folders of a list, latest first: the groups Core counted and the folders of
// sessions the list read that the groups leave out, as they do when Core cut them short. A
// folder's title is the title of its latest session the list read.
func folders(list agents.SessionList) []folderRow {
	rows := make([]folderRow, 0, len(list.Groups))
	seen := make(map[string]int, len(list.Groups))
	for _, group := range list.Groups {
		seen[group.Cwd] = len(rows)
		rows = append(rows, folderRow{cwd: group.Cwd, count: group.Count, updatedAtMs: group.UpdatedAtMs})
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
// their first hit.
func foundFolders(found []agents.RecordedSession) []folderRow {
	var rows []folderRow
	seen := map[string]int{}
	for _, session := range found {
		at, ok := seen[session.Cwd]
		if !ok {
			at = len(rows)
			seen[session.Cwd] = at
			rows = append(rows, folderRow{cwd: session.Cwd, updatedAtMs: session.UpdatedAtMs, latest: session.Title})
		}
		rows[at].count++
	}
	return rows
}
