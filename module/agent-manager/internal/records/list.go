package records

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

const (
	defaultListed = 100
	defaultHits   = 50
	maxDirectory  = 4096
	maxTitles     = 2048

	// batchBytes and batchLines are what one call of a plugin reads, for its answer to stay below the
	// limit of a call.
	batchBytes = 64 << 10
	batchLines = 128
)

// budget is the most bytes to read for one excerpt, for all and in one call of a plugin.
type budget struct{ each, all, batch uint64 }

var (
	textBudget = budget{256 << 10, 4 << 20, batchBytes}
	// The answer to a title is short, however long its line is.
	titleBudget = budget{sessions.MaxReadBytes, 64 << 20, 1 << 20}
)

func invalidPayload(field string) error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agents.invalidPayload", "Invalid agent command payload: "+field)
}

func validSessionIDs(ids []string) bool {
	return len(ids) <= sessions.MaxSessions && !slices.ContainsFunc(ids, func(id string) bool { return !validSessionID(id) })
}

// archiveFilter is what a query for archived sessions, "only", "hide" or "" for all, does in the cache.
func (r *Records) archiveFilter(view string, keys []string) (sessions.ArchiveView, []string) {
	var archive sessions.ArchiveView
	switch view {
	case "hide":
		archive = sessions.ArchiveHide
	case "only":
		archive = sessions.ArchiveOnly
	default:
		return sessions.ArchiveAll, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	marked := []string{}
	for _, key := range keys {
		for id := range r.kept.archived[key] {
			marked = append(marked, sessions.ArchivedKey(key, id))
		}
	}
	return archive, marked
}

// list is a page of the sessions, the last active or started first.
func (r *Records) list(ctx context.Context, query agents.ListQuery) (agents.SessionList, error) {
	answer := agents.SessionList{Sessions: []agents.RecordedSession{}}
	if len(query.CwdUnder) > sessions.MaxFolders || slices.ContainsFunc(query.CwdUnder, func(directory string) bool {
		return directory == "" || len(directory) > maxDirectory || strings.ContainsFunc(directory, unicode.IsControl)
	}) {
		return answer, invalidPayload("cwdUnder")
	}
	if !validSessionIDs(query.SessionIDs) {
		return answer, invalidPayload("sessionIDs")
	}
	keys := r.covered(query.Agents)
	if len(keys) == 0 {
		return answer, nil
	}
	at, err := r.at()
	if err != nil {
		return answer, err
	}
	filter := sessions.SessionFilter{
		Agents: keys, CWD: query.Cwd, Under: query.CwdUnder, ActiveSinceMs: optional(query.ActiveSinceMs), SessionID: query.SessionID, SessionIDs: query.SessionIDs,
		ByStart: query.Order == "started", Offset: max(query.Offset, 0), Limit: min(cmp.Or(max(query.Limit, 0), defaultListed), sessions.MaxSessions),
	}
	filter.Archive, filter.Archived = r.archiveFilter(query.Archived, keys)
	entries, err := at.store.Sessions(ctx, filter)
	if err != nil {
		return answer, err
	}
	if query.Counts {
		counts, err := at.store.Counts(ctx, filter)
		if err != nil {
			return answer, err
		}
		answer.Total, answer.GroupsTruncated = uint64(counts.Total), counts.Truncated
		for _, group := range counts.Groups {
			answer.Groups = append(answer.Groups, agents.SessionGroup{
				Cwd: group.CWD, Count: uint64(group.Count), UpdatedAtMs: value(group.UpdatedAtMs), Category: string(sessions.CategoryOf(group.CWD, at.home)),
			})
		}
	}
	titles := make([]string, len(entries))
	if query.Titles {
		if titles, err = r.sessionTitles(ctx, at, entries); err != nil {
			return answer, err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, entry := range entries {
		plugin, agent, _ := splitKey(entry.Agent)
		_, archived := r.kept.archived[entry.Agent][entry.SessionID]
		answer.Sessions = append(answer.Sessions, agents.RecordedSession{
			Archived: archived, Agent: entry.Agent, SessionID: entry.SessionID, Path: entry.Path, ReadBytes: entry.ReadBytes, Generation: entry.Generation,
			FileCount: entry.FileCount, ParentSessionID: entry.ParentSessionID, Cwd: entry.CWD, StartedAtMs: value(entry.StartedAtMs), UpdatedAtMs: value(entry.UpdatedAtMs),
			AgentVersion: entry.AgentVersion, PluginID: plugin, AgentID: agent, Title: titles[i], MessageCount: uint64(entry.MessageCount),
			SubagentCount: uint64(entry.SubagentCount), Model: entry.Model, LastMessageRange: entry.LastMessageRange,
		})
	}
	return answer, nil
}

// sessionTitles has the plugins read the titles of entries. A title nobody can read is "".
func (r *Records) sessionTitles(ctx context.Context, at *place, entries []sessions.SessionEntry) ([]string, error) {
	titles := make([]string, len(entries))
	var missing []int
	var wanted []excerpt
	for i, entry := range entries {
		if entry.TitleRange == nil {
			continue
		}
		title, ok := r.titles.get(titleOf(entry))
		if titles[i] = title; !ok {
			missing = append(missing, i)
			wanted = append(wanted, excerpt{entry.Agent, entry.Path, *entry.TitleRange})
		}
	}
	err := r.readExcerpts(ctx, at, wanted, titleBudget, func(known *agent, from *rooted, batch []int, items []readItem) error {
		read, err := r.titlesOf(ctx, known, from, items)
		for i, title := range read {
			entry := missing[batch[i]]
			titles[entry] = title
			r.titles.keep(titleOf(entries[entry]), title)
		}
		return err
	})
	return titles, err
}

// titleKey names a title for as long as the cache does not read the file again.
type titleKey struct {
	agent, path string
	generation  int64
	at          sessions.ByteRange
}

func titleOf(entry sessions.SessionEntry) titleKey {
	return titleKey{entry.Agent, entry.Path, entry.Generation, *entry.TitleRange}
}

// titleCache has the titles read last, for another list of the same sessions not to call plugins.
type titleCache struct {
	mu    sync.Mutex
	known map[titleKey]string
	// order has the keys, the oldest first.
	order []titleKey
}

func (c *titleCache) get(key titleKey) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	title, ok := c.known[key]
	return title, ok
}

func (c *titleCache) keep(key titleKey, title string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.known == nil {
		c.known = map[titleKey]string{}
	}
	if _, ok := c.known[key]; !ok {
		if len(c.order) == maxTitles {
			delete(c.known, c.order[0])
			c.order = slices.Delete(c.order, 0, 1)
		}
		c.order = append(c.order, key)
	}
	c.known[key] = title
}

// forget drops the titles of an agent, or with "" all.
func (c *titleCache) forget(agent string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.order = slices.DeleteFunc(c.order, func(key titleKey) bool {
		if agent != "" && key.agent != agent {
			return false
		}
		delete(c.known, key)
		return true
	})
}

// excerpt is a range of a session file to show the text of.
type excerpt struct {
	agent, path string
	at          sessions.ByteRange
}

// readExcerpts gets the bytes of excerpts and hands them to read in batches of one agent and source,
// with their indexes. It leaves out what is past the limit and what no longer is in its file. A batch that fails is reported and leaves the others.
func (r *Records) readExcerpts(ctx context.Context, at *place, excerpts []excerpt, limit budget, read func(known *agent, from *rooted, batch []int, items []readItem) error) error {
	type file struct{ agent, path string }
	files := map[file][]int{}
	var order []file
	total := uint64(0)
	for i, wanted := range excerpts {
		size := wanted.at.End - wanted.at.Start
		if size > limit.each || total+size > limit.all {
			continue
		}
		total += size
		of := file{wanted.agent, wanted.path}
		if files[of] == nil {
			order = append(order, of)
		}
		files[of] = append(files[of], i)
	}
	type route struct {
		known   *agent
		sources []rooted
	}
	type batch struct {
		indexes []int
		items   []readItem
		size    uint64
	}
	routes := map[string]*route{}
	batches := map[*rooted][]*batch{}
	owners := map[*rooted]*agent{}
	var sources []*rooted
	for _, of := range order {
		to, seen := routes[of.agent]
		if !seen {
			if known, err := r.readable(of.agent); err == nil {
				to = &route{known, at.sources(known)}
			}
			routes[of.agent] = to
		}
		if to == nil {
			continue
		}
		from := at.sourceOf(to.sources, of.path)
		if from == nil {
			continue
		}
		ranges := make([]sessions.ByteRange, len(files[of]))
		for i, index := range files[of] {
			ranges[i] = excerpts[index].at
		}
		contents, err := at.store.ReadRanges(ctx, of.agent, of.path, ranges)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.reportFailure("agent_session_text", err)
		if owners[from] == nil {
			owners[from] = to.known
			sources = append(sources, from)
		}
		for i, content := range contents {
			if content == nil {
				continue
			}
			last := batches[from]
			if len(last) == 0 || last[len(last)-1].size+uint64(len(content)) > limit.batch {
				last = append(last, &batch{})
				batches[from] = last
			}
			to := last[len(last)-1]
			to.size += uint64(len(content))
			to.indexes = append(to.indexes, files[of][i])
			to.items = append(to.items, readItem{of.path, textLines(content)})
		}
	}
	for _, from := range sources {
		for _, batch := range batches[from] {
			err := read(owners[from], from, batch.indexes, batch.items)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.reportFailure("agent_session_text", err)
		}
	}
	return nil
}

// excerptMessages are the messages in each of excerpts, nil for one that cannot be read.
func (r *Records) excerptMessages(ctx context.Context, at *place, excerpts []excerpt) ([][]agents.RecordedMessage, error) {
	messages := make([][]agents.RecordedMessage, len(excerpts))
	err := r.readExcerpts(ctx, at, excerpts, textBudget, func(known *agent, from *rooted, batch []int, items []readItem) error {
		answers, failed := r.readLines(ctx, known, from, "messages", items, false)
		for i, answer := range answers {
			read, err := decodeMessages(answer, false)
			messages[batch[i]] = read
			failed = cmp.Or(failed, err)
		}
		return failed
	})
	return messages, err
}

type searchAnswer struct {
	Hits []agents.SearchHit `json:"hits"`
}

// search finds the words of a query in the sessions.
func (r *Records) search(ctx context.Context, query agents.SearchQuery) (searchAnswer, error) {
	answer := searchAnswer{[]agents.SearchHit{}}
	keys := r.covered(query.Agents)
	if len(keys) == 0 {
		return answer, nil
	}
	at, err := r.at()
	if err != nil {
		return answer, err
	}
	wanted := sessions.SearchQuery{
		Text: query.Text, Agents: keys, SessionID: query.SessionID, Limit: min(cmp.Or(max(query.Limit, 0), defaultHits), sessions.MaxSearchHits),
	}
	wanted.Archive, wanted.Archived = r.archiveFilter(query.Archived, keys)
	hits, err := at.store.Search(ctx, wanted)
	if err != nil {
		return answer, err
	}
	var excerpts []excerpt
	for _, hit := range hits {
		plugin, agent, _ := splitKey(hit.Agent)
		answer.Hits = append(answer.Hits, agents.SearchHit{
			Agent: hit.Agent, Path: hit.Path, SessionID: hit.SessionID, AtMs: value(hit.AtMs), Range: hit.Range,
			PluginID: plugin, AgentID: agent, ReadBytes: hit.ReadBytes, Generation: hit.Generation,
		})
		excerpts = append(excerpts, excerpt{hit.Agent, hit.Path, hit.Range})
	}
	if !query.Snippets {
		return answer, nil
	}
	messages, err := r.excerptMessages(ctx, at, excerpts)
	for i, read := range messages {
		if snippet := sessions.SnippetOf(textsOf(read, ""), query.Text); snippet != nil {
			answer.Hits[i].Snippet, answer.Hits[i].SnippetMatches = snippet.Text, snippet.Matches
		}
	}
	return answer, err
}

// textsOf are the texts of the messages of a role, or with "" of all.
func textsOf(messages []agents.RecordedMessage, role string) []string {
	var texts []string
	for _, message := range messages {
		if role == "" || message.Role == role {
			texts = append(texts, message.Text)
		}
	}
	return texts
}

// session is the session of an agent.
func (at *place) session(ctx context.Context, key, id string) (sessions.SessionEntry, error) {
	found, err := at.store.Sessions(ctx, sessions.SessionFilter{Agents: []string{key}, SessionID: id, Limit: 1})
	if err != nil {
		return sessions.SessionEntry{}, err
	}
	if len(found) == 0 || id == "" {
		return sessions.SessionEntry{}, agents.Refuse(coreapi.CodeEntryNotFound, "agentSessions.unknownSession", "The session records hold no session with this ID.")
	}
	return found[0], nil
}
