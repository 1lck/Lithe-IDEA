package agentchat

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

// This file is the History tab's state (agents_history_view.go draws it): the recorded sessions
// of the agents the user lets Lithe read, listed page by page through Core in the scope and
// filters the user chose, or the sessions a search found; the refresh that reads the changed
// session files first; and a preview of each row's last message, read on demand.
// Titles, previews and directories stay in this window's memory and are never logged; the tab
// logs only its actions and, when one fails, Core's error code.

const (
	// agentHistoryPage is how many sessions one page of the list asks Core for.
	agentHistoryPage = 100
	// agentSearchLimit is the most search hits one search asks for; each distinct session among
	// them is one row.
	agentSearchLimit = 100
	// agentScopeDirectories is the most directories a scope names; Core takes up to 64.
	agentScopeDirectories = 64
	// agentPreviewBatch is how many previews one background read takes.
	agentPreviewBatch = 24
	// agentPreviewQueue bounds the previews waiting to be read; rows that scrolled away drop out.
	agentPreviewQueue = 2 * agentPreviewBatch
	// agentPreviewCache bounds the previews kept, the oldest dropped first.
	agentPreviewCache = 600
	// agentPreviewChars is the most characters a preview keeps; a row shows two lines.
	agentPreviewChars = 400
	// agentPreviewMaxBytes is the largest message a preview reads; a longer one shows none.
	agentPreviewMaxBytes = 1 << 20
)

// agentHistoryScope is which directories the History tab lists sessions of.
type agentHistoryScope int

const (
	// agentScopeWorkspace lists the sessions run in the open folder or below it.
	agentScopeWorkspace agentHistoryScope = iota
	// agentScopeProject lists the sessions of the folder's repository and all its worktrees.
	agentScopeProject
	// agentScopeAll lists the sessions of every directory.
	agentScopeAll
)

// agentHistoryPopup is the popover of the History tab that is open.
type agentHistoryPopup int

const (
	agentPopupNone agentHistoryPopup = iota
	agentPopupFilter
)

// agentHistory is the History tab: the recorded sessions of the agents the user lets Lithe
// read, or the sessions a search found, grouped by directory.
type agentHistory struct {
	archived bool
	mutating bool
	removal  *agentHistoryRemoval
	query    string
	// searched is the query the shown rows answer, empty when they list sessions.
	searched string
	scope    agentHistoryScope
	// hidden are the agent keys the filter leaves out.
	hidden map[string]bool

	loading bool
	loaded  bool
	// more is set while the next page is on its way; moreFailed stops loading pages on scroll
	// until the user asks again.
	more       bool
	moreFailed bool
	// wantsList and wantsMore are set by a paint that declares the tab before its list was read,
	// or with the row after the loaded sessions in view; the paint's end starts the read
	// (endAgentHistoryFrame).
	wantsList bool
	wantsMore bool
	// generation discards the answer of a load a newer one replaced.
	generation uint64
	sessions   []agents.RecordedSession
	// total is how many sessions the list's filters keep; groupCounts counts them by directory.
	total       uint64
	groupCounts map[string]uint64
	// hits is the best hit of each session a search found, by agentSessionKey.
	hits    map[string]agents.SearchHit
	failure string

	refreshing  bool
	refreshedAt time.Time
	syncs       []agentSyncResult

	collapsed map[string]bool
	// unfolded are the sessions, by agentSessionKey, whose subagents show under them; subagents
	// is what was read of those, and wantsSubagents the ones to read (agents_history_subagents.go).
	unfolded       map[string]bool
	subagents      map[string]*agentHistorySubagents
	wantsSubagents []agents.RecordedSession
	// menu is the agentSessionKey of the row whose menu is open.
	menu  string
	popup agentHistoryPopup

	rows []agentHistoryRow
	// list scrolls the rows in the History tab.
	list     ui.ListState
	previews agentPreviews
	// record is the recorded session shown in place of the list, nil when the list shows.
	record *agentRecord
}

// agentSyncResult is whether a refresh could read one agent's session files.
type agentSyncResult struct {
	agent string
	// failure is why the agent could not be read, empty when it was.
	failure string
}

// agentHistoryRowKind is what a row of the History tab's list is.
type agentHistoryRowKind int

const (
	agentRowGroup agentHistoryRowKind = iota
	agentRowSession
	agentRowMore
	agentRowSubagent
	agentRowSubagentNote
)

// agentHistoryRow is one row of the list: a directory's heading, a session (index into
// sessions), one of its subagents or a note in their place, or the row that loads the next page.
type agentHistoryRow struct {
	kind    agentHistoryRowKind
	cwd     string
	session int
	// subagent is the index of a subagent's row among those of its session.
	subagent int
	// count is how many loaded sessions a heading's directory has.
	count int
}

// agentSessionKey names a session among every agent's sessions.
func agentSessionKey(agent, sessionID string) string {
	return agent + "\x00" + sessionID
}

// searching reports whether the rows are search results.
func (h *agentHistory) searching() bool { return h.searched != "" }

// filtersActive is how many of the filter's choices differ from the default, for the badge on
// its button: the scope and the agents sit in the filter.
func (h *agentHistory) filtersActive() int {
	n := 0
	if h.scope != agentScopeWorkspace {
		n++
	}
	if len(h.hidden) > 0 {
		n++
	}
	return n
}

// rebuildRows lays the sessions out under their directories, in the order each directory first
// appears, leaving out the rows of collapsed directories; a list with more pages ends in the row
// that loads the next one.
func (h *agentHistory) rebuildRows() {
	h.wantsSubagents = nil
	var order []string
	members := map[string][]int{}
	for i, session := range h.sessions {
		if _, seen := members[session.Cwd]; !seen {
			order = append(order, session.Cwd)
		}
		members[session.Cwd] = append(members[session.Cwd], i)
	}
	rows := make([]agentHistoryRow, 0, len(order)+len(h.sessions)+1)
	for _, cwd := range order {
		rows = append(rows, agentHistoryRow{kind: agentRowGroup, cwd: cwd, count: len(members[cwd])})
		if h.collapsed[cwd] {
			continue
		}
		for _, index := range members[cwd] {
			rows = append(rows, agentHistoryRow{kind: agentRowSession, cwd: cwd, session: index})
			rows = append(rows, h.subagentRowsOf(index)...)
		}
	}
	if h.hasMore() {
		rows = append(rows, agentHistoryRow{kind: agentRowMore})
	}
	h.rows = rows
}

// isEndSpace reports whether a row of the list is the blank space after its last row; the list
// treats it as a heading, so it is never chosen, focused or typed to.
func (h *agentHistory) isEndSpace(row int) bool { return row >= len(h.rows) }

// hasMore reports whether the list has pages not loaded yet.
func (h *agentHistory) hasMore() bool {
	return !h.searching() && uint64(len(h.sessions)) < h.total
}

// groupCount is how many sessions a directory's heading counts: Core's count over the whole
// list, or the loaded rows when Core gave none (search results, or a group past Core's bound).
func (h *agentHistory) groupCount(row agentHistoryRow) uint64 {
	if count, ok := h.groupCounts[row.cwd]; ok && !h.searching() {
		return count
	}
	return uint64(row.count)
}

// toggleGroup collapses or expands a directory's rows.
func (h *agentHistory) toggleGroup(cwd string) {
	if h.collapsed == nil {
		h.collapsed = map[string]bool{}
	}
	if h.collapsed[cwd] {
		delete(h.collapsed, cwd)
	} else {
		h.collapsed[cwd] = true
	}
	h.rebuildRows()
}

// agentHistoryRequest is what one load asks Core for, taken on the window thread.
type agentHistoryRequest struct {
	archived string
	keys     []string
	query    string
	scope    agentHistoryScope
	// root is the open folder; repository is its repository's top level, empty outside Git.
	root       string
	repository string
	offset     int
}

// agentHistoryAnswer is what one load found, handed to the window thread.
type agentHistoryAnswer struct {
	sessions    []agents.RecordedSession
	total       uint64
	groupCounts map[string]uint64
	hits        map[string]agents.SearchHit
	err         error
}

// historyRequest is the request for the tab's current choices, from offset on.
func (a *Chat) historyRequest(p *Project, h *agentHistory, offset int) agentHistoryRequest {
	var keys []string
	for _, key := range a.agentsView.readableAgents() {
		if !h.hidden[key] {
			keys = append(keys, key)
		}
	}
	archive := "hide"
	if h.archived {
		archive = "only"
	}
	request := agentHistoryRequest{
		archived: archive,
		keys:     keys, query: strings.TrimSpace(h.query), scope: h.scope, root: p.Root, offset: offset,
	}
	request.repository = p.Repository()
	return request
}

// A detached panel must never accept a late page, even after the same tab reopens History.
func (a *Chat) historyViewCurrent(h *agentHistory, generation uint64) bool {
	if h.generation != generation {
		return false
	}
	if h == &a.agentsView.history {
		return true
	}
	return slices.ContainsFunc(a.agentsView.conversations, func(c *Conversation) bool {
		return c.tab != 0 && c.historyOpen && c.historyPanel == h
	})
}

func (a *Chat) reloadAgentHistoryViews(p *Project) {
	v := &a.agentsView
	if v.tab == agentsTabHistory || v.history.loaded || v.history.loading {
		a.loadAgentHistoryView(p, &v.history)
	}
	for _, c := range v.conversations {
		if c.tab != 0 && c.historyOpen && c.historyPanel != nil {
			a.loadAgentHistoryView(p, c.historyPanel)
		}
	}
}

// loadAgentHistoryView lists the sessions, or the hits of the search field's query, from the start.
func (a *Chat) loadAgentHistoryView(p *Project, h *agentHistory) {
	v := &a.agentsView
	if p == nil || a.agentKernel == nil || p.Remote || len(v.readableAgents()) == 0 {
		return
	}
	request := a.historyRequest(p, h, 0)
	h.invalidateReads()
	generation := h.generation
	h.loading, h.more, h.moreFailed, h.failure, h.menu = true, false, false, "", ""
	if len(request.keys) == 0 {
		// The filter leaves out every agent; Core would read an empty list as every agent.
		a.applyAgentHistory(h, request, agentHistoryAnswer{})
		return
	}
	kernel, worktrees := a.agentKernel, a.host.Worktrees
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*Chat) {
		answer := runAgentHistory(ctx, kernel, worktrees, request)
		return func(a *Chat) {
			if !a.historyViewCurrent(h, generation) {
				return
			}
			a.applyAgentHistory(h, request, answer)
		}
	})
}

// applyAgentHistory shows what a load from the start found.
func (a *Chat) applyAgentHistory(h *agentHistory, request agentHistoryRequest, answer agentHistoryAnswer) {
	h.loading, h.loaded = false, true
	h.searched = request.query
	h.sessions, h.total, h.groupCounts, h.hits = answer.sessions, answer.total, answer.groupCounts, answer.hits
	h.list = ui.ListState{}
	if answer.err != nil {
		a.backgroundFailed("agents_history", answer.err)
		h.failure = a.agentFailure(answer.err)
	}
	h.sortSearch()
	h.rebuildRows()
}

// sortSearch puts search results in order of their newest match, newest first.
func (h *agentHistory) sortSearch() {
	if !h.searching() {
		return
	}
	slices.SortStableFunc(h.sessions, func(left, right agents.RecordedSession) int {
		l := h.hits[agentSessionKey(left.Agent, left.SessionID)].AtMs
		r := h.hits[agentSessionKey(right.Agent, right.SessionID)].AtMs
		switch {
		case l > r:
			return -1
		case l < r:
			return 1
		}
		return 0
	})
}

// resetAgentHistoryFilter puts every choice of the filter back to its default and lists the
// sessions again.
func (a *Chat) resetAgentHistoryFilter(p *Project, h *agentHistory) {
	h.hidden, h.scope = nil, agentScopeWorkspace
	a.loadAgentHistoryView(p, h)
}

// loadMoreAgentHistory lists the next page of sessions after the loaded ones.
func (a *Chat) loadMoreAgentHistory(p *Project, h *agentHistory) {
	if p == nil || a.agentKernel == nil || h.loading || h.more || !h.hasMore() {
		return
	}
	request := a.historyRequest(p, h, len(h.sessions))
	request.query = ""
	if len(request.keys) == 0 {
		return
	}
	h.more, h.moreFailed = true, false
	generation := h.generation
	kernel, worktrees := a.agentKernel, a.host.Worktrees
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*Chat) {
		answer := runAgentHistory(ctx, kernel, worktrees, request)
		return func(a *Chat) {
			if !a.historyViewCurrent(h, generation) {
				return
			}
			h.more = false
			if answer.err != nil {
				h.moreFailed = true
				a.backgroundFailed("agents_history", answer.err)
				return
			}
			h.sessions = appendNewSessions(h.sessions, answer.sessions)
			h.total, h.groupCounts = answer.total, answer.groupCounts
			if len(answer.sessions) == 0 {
				// The list shrank while it was read; stop asking for pages that are not there.
				h.total = uint64(len(h.sessions))
			}
			h.rebuildRows()
		}
	})
}

// appendNewSessions appends the sessions of a further page that the loaded ones lack: a session
// that moved up the list since the earlier page was read would otherwise show twice.
func appendNewSessions(loaded, page []agents.RecordedSession) []agents.RecordedSession {
	seen := make(map[string]bool, len(loaded))
	for _, session := range loaded {
		seen[agentSessionKey(session.Agent, session.SessionID)] = true
	}
	for _, session := range page {
		if key := agentSessionKey(session.Agent, session.SessionID); !seen[key] {
			seen[key] = true
			loaded = append(loaded, session)
		}
	}
	return loaded
}

// listWorktrees answers the directories of the worktrees of the workspace's repository
// (Host.Worktrees).
type listWorktrees func(ctx context.Context) ([]string, error)

// runAgentHistory answers a request off the window thread: a page of the list, or the sessions
// of a search's hits in the scope the request keeps.
func runAgentHistory(ctx context.Context, kernel *agents.Client, worktrees listWorktrees, request agentHistoryRequest) agentHistoryAnswer {
	directories := agentScopeDirectoryList(ctx, worktrees, request)
	if request.query == "" {
		page, err := kernel.ListPage(ctx, agents.ListQuery{
			Agents: request.keys, CwdUnder: directories, Archived: request.archived,
			Order: "updated", Offset: request.offset, Limit: agentHistoryPage, Titles: true,
		})
		if err != nil {
			return agentHistoryAnswer{err: err}
		}
		counts := make(map[string]uint64, len(page.Groups))
		if !page.GroupsTruncated {
			for _, group := range page.Groups {
				counts[group.Cwd] = group.Count
			}
		}
		return agentHistoryAnswer{sessions: page.Sessions, total: page.Total, groupCounts: counts}
	}
	found, err := kernel.SearchSessions(ctx, agents.SearchQuery{Text: request.query, Agents: request.keys, Limit: agentSearchLimit, Archived: request.archived})
	if err != nil {
		return agentHistoryAnswer{err: err}
	}
	best := make(map[string]agents.SearchHit, len(found))
	var sessions []agents.RecordedSession
	for _, one := range found {
		session := one.Session
		best[agentSessionKey(one.Hit.Agent, one.Hit.SessionID)] = one.Hit
		if directories != nil && !underAny(session.Cwd, directories) {
			continue
		}
		sessions = append(sessions, session)
	}
	return agentHistoryAnswer{sessions: sessions, total: uint64(len(sessions)), hits: best}
}

// agentScopeDirectoryList is the directories a scope lists the sessions of, nil for every
// directory: the open folder, or its repository's top level and every worktree of it (the open
// folder alone when it is not in a repository, with the top level when the worktrees cannot be
// read).
func agentScopeDirectoryList(ctx context.Context, worktrees listWorktrees, request agentHistoryRequest) []string {
	switch request.scope {
	case agentScopeAll:
		return nil
	case agentScopeProject:
		if request.repository == "" {
			return []string{request.root}
		}
		directories := []string{request.repository, request.root}
		if found, err := worktrees(ctx); err == nil {
			directories = append(directories, found...)
		}
		return scopeDirectories(directories)
	}
	return []string{request.root}
}

// scopeDirectories drops empty and repeated directories, and any that lie under another one
// (they add nothing), keeping at most agentScopeDirectories.
func scopeDirectories(directories []string) []string {
	var kept []string
	for _, directory := range directories {
		directory = filepath.Clean(directory)
		if directory == "." || slices.Contains(kept, directory) {
			continue
		}
		kept = append(kept, directory)
	}
	var out []string
	for _, directory := range kept {
		others := slices.DeleteFunc(slices.Clone(kept), func(other string) bool { return other == directory })
		if !underAny(directory, others) {
			out = append(out, directory)
		}
	}
	if len(out) > agentScopeDirectories {
		out = out[:agentScopeDirectories]
	}
	return out
}

// underAny reports whether cwd is one of directories or lies under one of them, as Core's
// cwdUnder matches it: by whole path components.
func underAny(cwd string, directories []string) bool {
	if cwd == "" {
		return false
	}
	for _, directory := range directories {
		directory = strings.TrimRight(directory, `/\`)
		if directory == "" {
			// The file system's root holds every directory.
			return true
		}
		if cwd == directory || strings.HasPrefix(cwd, directory) && strings.ContainsRune(`/\`, rune(cwd[len(directory)])) {
			return true
		}
	}
	return false
}

// refreshAgentHistory reads the changed session files of every agent the user lets Lithe read
// (starting an agent's backend only when Core reports new or changed files that require it),
// then lists the sessions again.
func (a *Chat) refreshAgentHistory(p *Project) {
	v := &a.agentsView
	h := &v.history
	catalog := v.readableCatalog()
	if p == nil || a.agentKernel == nil || p.Remote || len(catalog) == 0 || h.refreshing {
		return
	}
	h.refreshing, h.failure = true, ""
	v.recordSync.last = a.now()
	kernel, service := a.agentKernel, a.host.Backends()
	a.background(p, agentSyncTimeout, func(ctx context.Context) func(*Chat) {
		changed, failures := syncSessionSources(ctx, kernel, service, catalog)
		return func(a *Chat) {
			if changed && a.aiWindow != nil {
				a.aiWindow.RecordsSynced(false, true, nil)
			}
			h := &a.agentsView.history
			h.refreshing, h.refreshedAt = false, time.Now()
			h.syncs = h.syncs[:0]
			for i, agent := range catalog {
				result := agentSyncResult{agent: agent.DisplayName}
				if failures[i] != nil {
					result.failure = a.agentFailure(failures[i])
				}
				h.syncs = append(h.syncs, result)
			}
			if failure := errors.Join(failures...); failure != nil {
				a.backgroundFailed("agents_history_sync", failure)
			}
			a.reloadAgentHistoryViews(p)
		}
	})
}

// refreshFailed reports whether the last refresh could not read some agent.
func (h *agentHistory) refreshFailed() bool {
	return slices.ContainsFunc(h.syncs, func(result agentSyncResult) bool { return result.failure != "" })
}

func (h *agentHistory) invalidateReads() {
	h.generation++
	h.loading, h.more, h.moreFailed = false, false, false
	h.wantsList, h.wantsMore = false, false
	h.previews.loading, h.previews.queue = false, nil
}

// forgetUnreadable drops what the tab holds of agents the user no longer lets Lithe read,
// prunes revoked agents from the hidden filter (clearing it when no readable agent remains
// visible), and asks for a new list.
func (h *agentHistory) forgetUnreadable(readable []string) {
	h.invalidateReads()
	h.menu, h.popup = "", agentPopupNone
	h.groupCounts, h.collapsed, h.total = nil, nil, 0
	if h.removal != nil && !slices.Contains(readable, h.removal.session.Agent) {
		h.removal = nil
	}
	h.forgetSubagents(readable)
	h.sessions = slices.DeleteFunc(h.sessions, func(session agents.RecordedSession) bool {
		return !slices.Contains(readable, session.Agent)
	})
	for key, hit := range h.hits {
		if !slices.Contains(readable, hit.Agent) {
			delete(h.hits, key)
		}
	}
	for key, hidden := range h.hidden {
		if !hidden || !slices.Contains(readable, key) {
			delete(h.hidden, key)
		}
	}
	if len(h.hidden) == 0 || !slices.ContainsFunc(readable, func(key string) bool { return !h.hidden[key] }) {
		h.hidden = nil
	}
	h.previews.forget(func(key agentPreviewKey) bool { return !slices.Contains(readable, key.agent) })
	h.rebuildRows()
	h.loaded = false
}

// agentPreviewKey names the span of a session file a preview is read from: the session's last
// message, or a search hit.
type agentPreviewKey struct {
	agent, path string
	start, end  uint64
}

// agentPreview is a row's preview: who spoke ("user", "assistant", "thought", "tool") and the
// start of what they said, on one line. A failed or empty read keeps an empty preview, so it is
// not read again until the span changes.
type agentPreview struct {
	role     string
	toolName string
	text     string
}

// agentPreviews holds the previews read so far and those waiting to be read. They live in this
// window's memory only; Core keeps no message text for them.
type agentPreviews struct {
	done    map[agentPreviewKey]agentPreview
	order   []agentPreviewKey
	queue   []agentPreviewKey
	loading bool
}

// lookup is a preview read so far.
func (previews *agentPreviews) lookup(key agentPreviewKey) (agentPreview, bool) {
	preview, ok := previews.done[key]
	return preview, ok
}

// want queues a preview that has not been read, keeping the latest wanted (the rows on screen).
func (previews *agentPreviews) want(key agentPreviewKey) {
	if _, ok := previews.done[key]; ok || slices.Contains(previews.queue, key) {
		return
	}
	previews.queue = append(previews.queue, key)
	if extra := len(previews.queue) - agentPreviewQueue; extra > 0 {
		previews.queue = slices.Delete(previews.queue, 0, extra)
	}
}

// take removes the next batch to read, the latest wanted first.
func (previews *agentPreviews) take() []agentPreviewKey {
	n := min(len(previews.queue), agentPreviewBatch)
	batch := slices.Clone(previews.queue[len(previews.queue)-n:])
	previews.queue = previews.queue[:len(previews.queue)-n]
	slices.Reverse(batch)
	return batch
}

// store keeps a preview, dropping the oldest beyond agentPreviewCache.
func (previews *agentPreviews) store(key agentPreviewKey, preview agentPreview) {
	if previews.done == nil {
		previews.done = map[agentPreviewKey]agentPreview{}
	}
	if _, ok := previews.done[key]; !ok {
		previews.order = append(previews.order, key)
	}
	previews.done[key] = preview
	for len(previews.order) > agentPreviewCache {
		delete(previews.done, previews.order[0])
		previews.order = previews.order[1:]
	}
}

// forget drops the previews, read or waiting, that drop reports.
func (previews *agentPreviews) forget(drop func(agentPreviewKey) bool) {
	for key := range previews.done {
		if drop(key) {
			delete(previews.done, key)
		}
	}
	previews.order = slices.DeleteFunc(previews.order, drop)
	previews.queue = slices.DeleteFunc(previews.queue, drop)
}

// previewKeyOf is the span a session row previews: the hit a search found in it, or its last
// message. It reports false when the session records no message.
func (h *agentHistory) previewKeyOf(session agents.RecordedSession) (agentPreviewKey, bool) {
	if hit, ok := h.hits[agentSessionKey(session.Agent, session.SessionID)]; ok && h.searching() {
		return agentPreviewKey{agent: hit.Agent, path: hit.Path, start: hit.Range.Start, end: hit.Range.End}, true
	}
	if span := session.LastMessageRange; span != nil && span.End > span.Start {
		return agentPreviewKey{agent: session.Agent, path: session.Path, start: span.Start, end: span.End}, true
	}
	return agentPreviewKey{}, false
}

// endAgentHistoryFrame starts the reads the History tab's paint asked for: the list, its next
// page, and the previews of the rows it declared. The paint only notes them, as an After runs
// only after a paint that delivers an event, and a row that scrolls into view or a list that
// first shows comes with none.
func (a *Chat) endAgentHistoryFrame() {
	a.endAgentHistoryViewFrame(&a.agentsView.history)
	for _, c := range a.agentsView.conversations {
		if c.historyPanel == nil {
			continue
		}
		// Docking and navigation can also leave History outside the header button.
		if !c.historyOpen || c.tab == 0 {
			c.historyPanel = nil
			c.historyOpen = false
			continue
		}
		a.endAgentHistoryViewFrame(c.historyPanel)
	}
}

func (a *Chat) endAgentHistoryViewFrame(h *agentHistory) {
	wantsList, wantsMore := h.wantsList, h.wantsMore
	h.wantsList, h.wantsMore = false, false
	p := a.project()
	if p == nil {
		return
	}
	if wantsList && !h.loaded && !h.loading && !a.agentsView.history.refreshing {
		a.loadAgentHistoryView(p, h)
	}
	if wantsMore && h.loaded && !h.more && !h.moreFailed {
		a.loadMoreAgentHistory(p, h)
	}
	a.loadHistorySubagents(p, h)
	a.loadAgentPreviews(p, h)
}

// loadAgentPreviews reads the next batch of previews through Core, off the window thread.
func (a *Chat) loadAgentPreviews(p *Project, h *agentHistory) {
	previews := &h.previews
	kernel, service := a.agentKernel, a.host.Backends()
	if p == nil || kernel == nil || previews.loading || len(previews.queue) == 0 {
		return
	}
	generation := h.generation
	batch := previews.take()
	previews.loading = true
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*Chat) {
		read := make([]agentPreview, len(batch))
		var failure error
		ensured := map[string]error{}
		for i, key := range batch {
			if key.end-key.start > agentPreviewMaxBytes {
				continue
			}
			result, err := kernel.Read(ctx, key.agent, key.path, agents.ByteRange{Start: key.start, End: key.end})
			if BackendUnavailable(err) && service != nil {
				ensureErr, tried := ensured[key.agent]
				if !tried {
					ensureErr = ensureAgentBackendByKey(ctx, service, key.agent)
					ensured[key.agent] = ensureErr
				}
				if ensureErr == nil {
					result, err = kernel.Read(ctx, key.agent, key.path, agents.ByteRange{Start: key.start, End: key.end})
				} else {
					err = ensureErr
				}
			}
			if err != nil {
				failure = err
				continue
			}
			if !result.Changed {
				read[i] = previewOf(result.Messages)
			}
		}
		return func(a *Chat) {
			if !a.historyViewCurrent(h, generation) {
				return
			}
			previews.loading = false
			readable := a.agentsView.readableAgents()
			for i, key := range batch {
				if slices.Contains(readable, key.agent) {
					previews.store(key, read[i])
				}
			}
			if failure != nil {
				a.backgroundFailed("agents_preview", failure)
			}
			a.loadAgentPreviews(p, h)
		}
	})
}

// previewOf is the preview of the last message with words among messages.
func previewOf(messages []agents.RecordedMessage) agentPreview {
	for i := len(messages) - 1; i >= 0; i-- {
		if text := previewText(messages[i].Text); text != "" {
			return agentPreview{role: messages[i].Role, toolName: messages[i].ToolName, text: text}
		}
	}
	return agentPreview{}
}

// previewText is text on one line: every run of white space one space, cut to agentPreviewChars
// characters. Markdown stays as it is.
func previewText(text string) string {
	var b strings.Builder
	space, count := false, 0
	for _, r := range text {
		if r == utf8.RuneError || unicode.IsControl(r) && !unicode.IsSpace(r) {
			continue
		}
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if count == agentPreviewChars {
			break
		}
		if space {
			b.WriteByte(' ')
			count++
			space = false
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}
