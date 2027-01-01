package sessions

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

const (
	// MaxSessions is how many sessions a page of Sessions lists, and how many IDs a filter names.
	MaxSessions = 500
	// MaxSearchHits is how many hits a search returns.
	MaxSearchHits = 200
	// MaxFolders is how many directories a filter names.
	MaxFolders = 64
	// maxGroups is how many directories Counts counts apart.
	maxGroups = 500
)

// visibleHistory leaves out the sessions a gateway recorded for another agent, as "gateway:<agent>:
// <session>", while that agent's own record is among the agents asked for, and the second of two
// gateways with the same session. The records stay in the cache, so they are back when the agent's
// own are gone. id names the session column and agents the parameter with the list of agents.
func visibleHistory(id, agents string) string {
	return strings.NewReplacer("$id", id, "$agents", agents).Replace(`($id NOT GLOB 'gateway:?*:?*' OR NOT EXISTS (
			SELECT 1 FROM sessions n JOIN files origin ON origin.id = n.file_id
			WHERE n.session_id = substr($id, 9 + instr(substr($id, 9), ':'))
				AND $id = 'gateway:' || substr(origin.agent, instr(origin.agent, '/') + 1) || ':' || n.session_id
				AND ` + listed("origin.agent", "$agents") + `
		) AND NOT EXISTS (
			SELECT 1 FROM sessions peer JOIN files other ON other.id = peer.file_id
			WHERE peer.session_id = $id AND other.agent < f.agent AND ` + listed("other.agent", "$agents") + `
		))`)
}

// listed keeps the rows whose column is in the JSON list, and every row when the list is empty.
func listed(column, list string) string {
	return "(json_array_length(" + list + ") = 0 OR " + column + " IN (SELECT value FROM json_each(" + list + ")))"
}

// CallFilter selects calls. Zero fields do not filter. Since is inclusive and Until exclusive.
type CallFilter struct {
	Agents           []string
	SessionID        string
	SessionIDs       []string
	SinceMs, UntilMs *int64
}

func (f CallFilter) bounds() (since, until int64) {
	since, until = math.MinInt64, math.MaxInt64
	if f.SinceMs != nil {
		since = *f.SinceMs
	}
	if f.UntilMs != nil {
		until = *f.UntilMs
	}
	return since, until
}

// CallEntry is a call with the file it was read from.
type CallEntry struct {
	Agent, Path string
	// ReadBytes is how much of Path the cache has read, and Generation which reading of it the
	// ranges of the call belong to.
	ReadBytes  uint64
	Generation int64
	// CWD is the directory of the session, "" when no file tells it.
	CWD  string
	Call CallRecord
}

var callsQuery = `SELECT w.agent, f.path, f.cursor_offset, f.generation,
		COALESCE((SELECT s.cwd FROM sessions s WHERE s.file_id = r.file_id AND s.session_id = r.session_id),
			(SELECT s.cwd FROM sessions s CROSS JOIN files sf ON sf.id = s.file_id
				WHERE s.session_id = r.session_id AND sf.agent = w.agent AND s.cwd IS NOT NULL ORDER BY sf.path LIMIT 1), ''),
		r.call_key, r.session_id, COALESCE(r.thread_id, ''), r.started_at_ms, COALESCE(r.requested_model, ''), COALESCE(r.model, ''),
		COALESCE(r.context_window, ''), COALESCE(r.effort, ''), COALESCE(r.provider, ''),
		r.input_tokens, r.output_tokens, r.cache_read_tokens, r.cache_write_5m_tokens, r.cache_write_1h_tokens, r.reasoning_tokens,
		r.first_token_ms, r.duration_ms, r.compaction, COALESCE(r.request_id, ''), COALESCE(r.error_category, ''),
		COALESCE(r.account, ''), COALESCE(r.purpose, ''), r.cancelled, r.tool_uses, r.range_start, r.range_end, r.prompt_start, r.prompt_end
	FROM selected_calls w
	JOIN calls r ON r.file_id = w.file_id AND r.call_key = w.call_key
	JOIN files f ON f.id = w.file_id
	WHERE ` + listed("w.agent", "?1") + `
		AND (?2 = '' OR r.session_id = ?2)
		AND ` + listed("r.session_id", "?5") + `
		AND w.started_at_ms >= ?3 AND w.started_at_ms < ?4
		AND ` + visibleHistory("r.session_id", "?6") + `
	ORDER BY w.started_at_ms, w.agent, w.call_key`

// EachCall visits the calls filter selects by the time they started. A call several files record is
// visited once, as the first of them by path has it.
func (s *Store) EachCall(ctx context.Context, filter CallFilter, visit func(CallEntry) error) error {
	return s.eachCall(ctx, s.db, filter, filter.Agents, visit)
}

// eachCall lets a caller read the calls of some agents while scope, the agents the user asked for,
// decides which copy of a gateway's session counts.
func (s *Store) eachCall(ctx context.Context, db querier, filter CallFilter, scope []string, visit func(CallEntry) error) error {
	const failed = "Could not query agent calls"
	if err := checkSessionIDs(filter.SessionIDs); err != nil {
		return err
	}
	since, until := filter.bounds()
	rows, err := db.QueryContext(ctx, callsQuery, jsonList(filter.Agents), filter.SessionID, since, until, jsonList(filter.SessionIDs), jsonList(scope))
	if err != nil {
		return dbError(failed, err)
	}
	defer rows.Close()
	for rows.Next() {
		var entry CallEntry
		call := &entry.Call
		var promptStart, promptEnd *uint64
		if err := rows.Scan(&entry.Agent, &entry.Path, &entry.ReadBytes, &entry.Generation, &entry.CWD,
			&call.Key, &call.SessionID, &call.ThreadID, &call.StartedAtMs, &call.RequestedModel, &call.Model,
			&call.ContextWindow, &call.Effort, &call.Provider,
			&call.Tokens.Input, &call.Tokens.Output, &call.Tokens.CacheRead, &call.Tokens.CacheWrite5m, &call.Tokens.CacheWrite1h, &call.Tokens.Reasoning,
			&call.FirstTokenMs, &call.DurationMs, &call.Compaction, &call.RequestID, &call.ErrorCategory,
			&call.Account, &call.Purpose, &call.Cancelled, &call.ToolUses, &call.Range.Start, &call.Range.End, &promptStart, &promptEnd); err != nil {
			return dbError(failed, err)
		}
		call.PromptRange = rangeOf(promptStart, promptEnd)
		if !s.applyModelAlias(call) {
			s.routeThroughGateway(call)
			s.applyModelAlias(call)
		}
		if err := visit(entry); err != nil {
			return err
		}
	}
	return dbError(failed, rows.Err())
}

// routeThroughGateway names the provider and the model behind a gateway, which writes them as
// "provider/model". A model without a provider keeps the gateway.
func (s *Store) routeThroughGateway(call *CallRecord) {
	if !s.isGateway(call.Provider) {
		return
	}
	model := call.Model
	if model == "" {
		model = call.RequestedModel
	}
	provider, rest, _ := strings.Cut(model, "/")
	if provider == "" || rest == "" {
		return
	}
	for _, name := range []*string{&call.Model, &call.RequestedModel} {
		if rest, ok := strings.CutPrefix(*name, provider+"/"); ok && rest != "" {
			*name = rest
		}
	}
	call.Provider = provider
}

// applyModelAlias rewrites a custom or requested model name to its mapped standard model ID while
// preserving the original requested model name in RequestedModel.
func (s *Store) applyModelAlias(call *CallRecord) bool {
	raw := call.Model
	if raw == "" {
		raw = call.RequestedModel
	}
	if raw == "" {
		return false
	}
	target, ok := s.aliasOf(raw)
	if !ok && call.RequestedModel != "" && call.RequestedModel != raw {
		target, ok = s.aliasOf(call.RequestedModel)
		if ok {
			raw = call.RequestedModel
		}
	}
	if !ok || target == "" {
		return false
	}
	if call.RequestedModel == "" {
		call.RequestedModel = raw
	}
	call.Model = target
	return true
}

var messageTimesQuery = `WITH chosen AS (
		SELECT s.file_id, s.session_id, ROW_NUMBER() OVER (PARTITION BY f.agent, s.session_id ORDER BY s.described DESC, f.path) AS copy_rank
		FROM sessions s JOIN files f ON f.id = s.file_id
		WHERE ` + listed("f.agent", "?1") + `
			AND ` + visibleHistory("s.session_id", "?1") + `
			AND (?2 = '' OR s.session_id = ?2)
			AND ` + listed("s.session_id", "?5") + `
	)
	SELECT sp.at_ms FROM chosen c JOIN spans sp ON sp.file_id = c.file_id AND sp.session_id = c.session_id
	WHERE c.copy_rank = 1 AND sp.at_ms >= ?3 AND sp.at_ms < ?4`

// EachMessageTime visits the time of each message, in no order. Only the file a session is listed
// from counts, so neither a copy of the session nor a subagent's file adds to its messages.
func (s *Store) EachMessageTime(ctx context.Context, filter CallFilter, visit func(atMs int64)) error {
	const failed = "Could not count agent messages"
	if err := checkSessionIDs(filter.SessionIDs); err != nil {
		return err
	}
	since, until := filter.bounds()
	rows, err := s.db.QueryContext(ctx, messageTimesQuery, jsonList(filter.Agents), filter.SessionID, since, until, jsonList(filter.SessionIDs))
	if err != nil {
		return dbError(failed, err)
	}
	defer rows.Close()
	for rows.Next() {
		var at int64
		if err := rows.Scan(&at); err != nil {
			return dbError(failed, err)
		}
		visit(at)
	}
	return dbError(failed, rows.Err())
}

// ArchiveView is which of the sessions the user archived a query selects.
type ArchiveView int

const (
	ArchiveAll ArchiveView = iota
	// ArchiveHide leaves out archived sessions, and ArchiveOnly selects no others.
	ArchiveHide
	ArchiveOnly
)

// ArchivedKey names an archived session in a filter.
func ArchivedKey(agent, sessionID string) string { return agent + "\x1f" + sessionID }

// SessionFilter selects sessions. Zero fields do not filter.
type SessionFilter struct {
	Agents []string
	CWD    string
	// Under keeps the sessions that ran in one of these directories or below it.
	Under []string
	// ActiveSinceMs keeps the sessions last active at or after it.
	ActiveSinceMs *int64
	SessionID     string
	SessionIDs    []string
	// Archived are keys of ArchivedKey, and Archive says what they do.
	Archived []string
	Archive  ArchiveView
	// ByStart lists the last started session first instead of the last active one.
	ByStart       bool
	Offset, Limit int
}

// arguments are the parameters ?1 to ?8 of selectedSessions.
func (f SessionFilter) arguments() ([]any, error) {
	if len(f.Under) > MaxFolders {
		return nil, failure(coreapi.CodeInvalidRequest, "Too many directories in one session filter", "")
	}
	if err := checkSessionIDs(f.SessionIDs); err != nil {
		return nil, err
	}
	// A root becomes "", which every absolute path continues after its separator.
	under := make([]string, len(f.Under))
	for at, directory := range f.Under {
		under[at] = strings.TrimRight(directory, `/\`)
	}
	return []any{jsonList(f.Agents), f.CWD, f.ActiveSinceMs, f.SessionID, jsonList(under), jsonList(f.Archived), int(f.Archive), jsonList(f.SessionIDs)}, nil
}

func checkSessionIDs(ids []string) error {
	if len(ids) > MaxSessions {
		return failure(coreapi.CodeInvalidRequest, "Too many session IDs in one filter", "")
	}
	return nil
}

// selectedSessions has one row per session a filter selects: the first file by path that describes
// it, or else that mentions it.
var selectedSessions = `WITH ranked AS (
		SELECT f.agent, f.path, f.cursor_offset, f.generation, s.*,
			ROW_NUMBER() OVER (PARTITION BY f.agent, s.session_id ORDER BY s.described DESC, f.path) AS copy_rank,
			COUNT(*) OVER whole AS file_count,
			MIN(s.started_at_ms) OVER whole AS first_started_ms,
			MAX(s.updated_at_ms) OVER whole AS last_updated_ms
		FROM sessions s JOIN files f ON f.id = s.file_id
		WHERE ` + listed("f.agent", "?1") + `
			AND ` + visibleHistory("s.session_id", "?1") + `
			AND (?4 = '' OR s.session_id = ?4)
			AND ` + listed("s.session_id", "?8") + `
		WINDOW whole AS (PARTITION BY f.agent, s.session_id)
	), selected AS (
		SELECT *, COALESCE(last_updated_ms, first_started_ms) AS active_ms FROM ranked
		WHERE copy_rank = 1
			AND (?2 = '' OR cwd = ?2)
			AND (?3 IS NULL OR COALESCE(last_updated_ms, first_started_ms) >= ?3)
			AND (json_array_length(?5) = 0 OR EXISTS (SELECT 1 FROM json_each(?5) d
				WHERE cwd = d.value OR substr(cwd, 1, length(d.value) + 1) IN (d.value || '/', d.value || char(92))))
			AND (?7 = 0 OR (agent || char(31) || session_id IN (SELECT value FROM json_each(?6))) = (?7 = 2))
	) `

// SessionEntry is a session, merged from every file that records it.
type SessionEntry struct {
	Agent, SessionID string
	// Path is the first file by path of those that describe the session, or else mention it. What
	// is not merged comes from it.
	Path            string
	FileCount       int
	ParentSessionID string
	CWD             string
	// StartedAtMs is the earliest start and UpdatedAtMs the latest change any file records.
	StartedAtMs, UpdatedAtMs *int64
	AgentVersion             string
	TitleRange               *ByteRange
	// ReadBytes is how much of Path the cache has read. Generation stays the same while the file
	// only grows, and ranges of another generation mean nothing.
	ReadBytes  uint64
	Generation int64
	// MessageCount counts the prompts and replies in Path, and SubagentCount the threads besides
	// the main one that made calls, in any file.
	MessageCount, SubagentCount int
	// Model is that of the last call of the main thread, or else of a subagent.
	Model            string
	LastMessageRange *ByteRange
}

// Sessions lists a page of sessions.
func (s *Store) Sessions(ctx context.Context, filter SessionFilter) ([]SessionEntry, error) {
	const failed = "Could not list agent sessions"
	arguments, err := filter.arguments()
	if err != nil {
		return nil, err
	}
	var files []int64
	entries, err := collect(ctx, s.db, func(rows *sql.Rows, entry *SessionEntry) error {
		var file int64
		var titleStart, titleEnd *uint64
		err := rows.Scan(&entry.Agent, &entry.SessionID, &entry.Path, &entry.FileCount, &entry.ParentSessionID, &entry.CWD, &entry.StartedAtMs, &entry.UpdatedAtMs,
			&entry.AgentVersion, &titleStart, &titleEnd, &entry.ReadBytes, &entry.Generation, &file)
		entry.TitleRange = rangeOf(titleStart, titleEnd)
		files = append(files, file)
		return err
	}, selectedSessions+`SELECT agent, session_id, path, file_count, COALESCE(parent_session_id, ''), COALESCE(cwd, ''), first_started_ms, last_updated_ms,
			COALESCE(agent_version, ''), title_start, title_end, cursor_offset, generation, file_id
		FROM selected ORDER BY CASE WHEN ?9 THEN first_started_ms ELSE active_ms END DESC NULLS LAST, agent, session_id LIMIT ?10 OFFSET ?11`,
		append(arguments, filter.ByStart, min(filter.Limit, MaxSessions), filter.Offset)...)
	if err != nil {
		return nil, dbError(failed, err)
	}
	return entries, dbError(failed, s.describeActivity(ctx, files, entries))
}

// describeActivity adds the messages, the subagents and the model.
func (s *Store) describeActivity(ctx context.Context, files []int64, entries []SessionEntry) error {
	const itsCalls = ` FROM sessions s JOIN files f ON f.id = s.file_id JOIN calls c ON c.file_id = s.file_id AND c.session_id = s.session_id
		WHERE s.session_id = ?1 AND f.agent = ?2`
	var prepared [3]*sql.Stmt
	for at, query := range []string{
		// The count is taken before the limit keeps the last.
		"SELECT range_start, range_end, COUNT(*) OVER () FROM spans WHERE file_id = ?1 AND session_id = ?2 ORDER BY range_start DESC LIMIT 1",
		"SELECT COUNT(DISTINCT c.thread_id)" + itsCalls,
		"SELECT COALESCE(c.model, c.requested_model)" + itsCalls + ` AND COALESCE(c.model, c.requested_model) IS NOT NULL
			ORDER BY c.thread_id IS NOT NULL, c.started_at_ms DESC, c.call_key DESC LIMIT 1`,
	} {
		statement, err := s.db.PrepareContext(ctx, query)
		if err != nil {
			return err
		}
		defer statement.Close()
		prepared[at] = statement
	}
	for at := range entries {
		entry := &entries[at]
		var last ByteRange
		switch err := prepared[0].QueryRowContext(ctx, files[at], entry.SessionID).Scan(&last.Start, &last.End, &entry.MessageCount); {
		case err == nil:
			entry.LastMessageRange = &last
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := prepared[1].QueryRowContext(ctx, entry.SessionID, entry.Agent).Scan(&entry.SubagentCount); err != nil {
			return err
		}
		if err := prepared[2].QueryRowContext(ctx, entry.SessionID, entry.Agent).Scan(&entry.Model); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}

// SessionCounts are the sessions a filter selects, whatever its page.
type SessionCounts struct {
	Total int
	// Groups are the sessions of each directory, the last active first. Truncated says that some
	// directories are left out.
	Groups    []SessionGroup
	Truncated bool
}

// SessionGroup is the sessions of a directory, "" for those whose directory is not known.
type SessionGroup struct {
	CWD         string
	Count       int
	UpdatedAtMs *int64
}

// Counts counts the sessions filter selects.
func (s *Store) Counts(ctx context.Context, filter SessionFilter) (SessionCounts, error) {
	const failed = "Could not count agent sessions"
	var counts SessionCounts
	arguments, err := filter.arguments()
	if err != nil {
		return counts, err
	}
	if err := s.db.QueryRowContext(ctx, selectedSessions+"SELECT COUNT(*) FROM selected", arguments...).Scan(&counts.Total); err != nil {
		return counts, dbError(failed, err)
	}
	counts.Groups, err = collect(ctx, s.db, func(rows *sql.Rows, group *SessionGroup) error {
		return rows.Scan(&group.CWD, &group.Count, &group.UpdatedAtMs)
	}, selectedSessions+"SELECT COALESCE(cwd, ''), COUNT(*), MAX(active_ms) AS active FROM selected GROUP BY cwd ORDER BY active DESC NULLS LAST, cwd LIMIT ?9",
		append(arguments, maxGroups+1)...)
	if len(counts.Groups) > maxGroups {
		counts.Groups, counts.Truncated = counts.Groups[:maxGroups], true
	}
	return counts, dbError(failed, err)
}

// SearchQuery finds the messages that contain every word of Text. A word also finds longer ones
// that start with it. Zero fields do not filter.
type SearchQuery struct {
	Text      string
	Agents    []string
	SessionID string
	Archived  []string
	Archive   ArchiveView
	Limit     int
}

// SearchHit is where a search found the words. ReadRange reads the text.
type SearchHit struct {
	Agent, Path, SessionID string
	AtMs                   *int64
	Range                  ByteRange
	ReadBytes              uint64
	Generation             int64
}

var searchQuery = `SELECT f.agent, f.path, s.session_id, s.at_ms, s.range_start, s.range_end, f.cursor_offset, f.generation
	FROM span_terms JOIN spans s ON s.id = span_terms.rowid JOIN files f ON f.id = s.file_id
	WHERE span_terms MATCH ?1
		AND ` + listed("f.agent", "?2") + `
		AND (?3 = '' OR s.session_id = ?3)
		AND (?6 = 0 OR (f.agent || char(31) || s.session_id IN (SELECT value FROM json_each(?5))) = (?6 = 2))
		AND ` + visibleHistory("s.session_id", "?2") + `
	ORDER BY s.at_ms DESC NULLS LAST, f.path, s.range_start LIMIT ?4`

// Search finds messages, the newest first. A query without letters or digits finds nothing.
func (s *Store) Search(ctx context.Context, query SearchQuery) ([]SearchHit, error) {
	expression := matchExpression(query.Text)
	if expression == "" {
		return nil, nil
	}
	hits, err := collect(ctx, s.db, func(rows *sql.Rows, hit *SearchHit) error {
		return rows.Scan(&hit.Agent, &hit.Path, &hit.SessionID, &hit.AtMs, &hit.Range.Start, &hit.Range.End, &hit.ReadBytes, &hit.Generation)
	}, searchQuery, expression, jsonList(query.Agents), query.SessionID, min(query.Limit, MaxSearchHits), jsonList(query.Archived), int(query.Archive))
	return hits, dbError("Could not search agent sessions", err)
}

// ThreadEntry is a thread of a session, merged from the files that describe it: the first present
// value of each field by path, the earliest start and the latest change.
type ThreadEntry struct {
	ThreadID, ParentThreadID, Kind string
	StartedAtMs, UpdatedAtMs       *int64
	// TitlePath and TitleRange hold what the thread was asked to do.
	TitlePath  string
	TitleRange *ByteRange
}

// Threads are the threads the files of agent describe for a session, by ID. Threads only calls name
// are not among them.
func (s *Store) Threads(ctx context.Context, agent, sessionID string) ([]ThreadEntry, error) {
	if err := checkCallerID("agent", agent); err != nil {
		return nil, err
	}
	described, err := collect(ctx, s.db, func(rows *sql.Rows, thread *ThreadEntry) error {
		var start, end *uint64
		err := rows.Scan(&thread.ThreadID, &thread.ParentThreadID, &thread.Kind, &thread.StartedAtMs, &thread.UpdatedAtMs, &start, &end, &thread.TitlePath)
		if thread.TitleRange = rangeOf(start, end); thread.TitleRange == nil {
			thread.TitlePath = ""
		}
		return err
	}, `SELECT t.thread_id, COALESCE(t.parent_thread_id, ''), COALESCE(t.kind, ''), t.started_at_ms, t.updated_at_ms, t.title_start, t.title_end, f.path
		FROM threads t JOIN files f ON f.id = t.file_id
		WHERE f.agent = ?1 AND t.session_id = ?2 ORDER BY t.thread_id, f.path`, agent, sessionID)
	if err != nil {
		return nil, dbError(readCache, err)
	}
	var merged []ThreadEntry
	for _, thread := range described {
		if len(merged) == 0 || merged[len(merged)-1].ThreadID != thread.ThreadID {
			merged = append(merged, thread)
			continue
		}
		last := &merged[len(merged)-1]
		if last.ParentThreadID == "" {
			last.ParentThreadID = thread.ParentThreadID
		}
		if last.Kind == "" {
			last.Kind = thread.Kind
		}
		if last.StartedAtMs == nil || thread.StartedAtMs != nil && *thread.StartedAtMs < *last.StartedAtMs {
			last.StartedAtMs = thread.StartedAtMs
		}
		if last.UpdatedAtMs == nil || thread.UpdatedAtMs != nil && *thread.UpdatedAtMs > *last.UpdatedAtMs {
			last.UpdatedAtMs = thread.UpdatedAtMs
		}
		if last.TitleRange == nil {
			last.TitlePath, last.TitleRange = thread.TitlePath, thread.TitleRange
		}
	}
	return merged, nil
}
