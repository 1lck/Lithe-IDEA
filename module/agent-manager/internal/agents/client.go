// Package agents is the desktop side of API-45 (Agent, matrix id agent-native-sessions). Core
// runs every agent CLI and relays its lines to the plugin backend that translates them; package
// records keeps what the CLIs recorded. This package names the agents.*, agentSessions.* and
// agentUsage.* commands of both, decodes their bounded transcript updates and works out the
// permissions each plugin is granted.
//
// Nothing here draws, logs conversation text or knows any particular agent: CLI names, protocols
// and session directories come from plugin manifests and backends. Every call may block and runs
// off the window thread.
package agents

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Executor runs commands. *core.Client does in Core, and *records.Records answers those about records
// and usage itself.
type Executor interface {
	Execute(ctx context.Context, command string, payload, result any) error
}

// ErrNotActivating reports an agent of a stopped backend whose manifest does not list
// onAgent:<agentID>, so using the agent must not start the backend.
var ErrNotActivating = errors.New("the plugin's backend is stopped and does not activate on this agent")

// Client sends the agents commands over a Core client.
type Client struct {
	core Executor
	// RateLimits takes over the rate limits a running agent reported. Set it before any call.
	RateLimits func(plugin, agent string, windows []RateWindow, plan string)

	reporting sync.Mutex
	// reported are the sessions that reported some since their projection was last read.
	reported map[string]bool
}

// NewClient is the agents client of one Core client.
func NewClient(core Executor) *Client { return &Client{core: core, reported: map[string]bool{}} }

// MaxWait is the longest wait Core accepts for agents.waitEvents.
const MaxWait = 30 * time.Second

// Configure replaces the agents Core knows with the ones these plugins declare. The host calls it
// whenever a plugin is installed, updated, enabled, disabled or removed, or a grant changes;
// Core ends live sessions whose agent is gone or may no longer run.
func (c *Client) Configure(ctx context.Context, plugins []ConfiguredPlugin) (Configured, error) {
	if plugins == nil {
		plugins = []ConfiguredPlugin{}
	}
	var out Configured
	err := c.core.Execute(ctx, "agents.configure", map[string]any{"plugins": plugins}, &out)
	return out, err
}

// Catalog lists the configured agents.
func (c *Client) Catalog(ctx context.Context) ([]CatalogAgent, error) {
	var out struct {
		Agents []CatalogAgent `json:"agents"`
	}
	err := c.core.Execute(ctx, "agents.catalog", nil, &out)
	return out.Agents, err
}

// Sessions lists the live sessions.
func (c *Client) Sessions(ctx context.Context) ([]LiveSession, error) {
	var out struct {
		Sessions []LiveSession `json:"sessions"`
	}
	err := c.core.Execute(ctx, "agents.sessions", nil, &out)
	return out.Sessions, err
}

// Start starts a native session. ctx must carry the user's operation: Core starts sessions only
// for origin.source=user.
func (c *Client) Start(ctx context.Context, request StartRequest) (string, error) {
	if request.Environment == nil {
		request.Environment = map[string]string{}
	}
	var out struct {
		Session string `json:"session"`
	}
	err := c.core.Execute(ctx, "agents.start", request, &out)
	return out.Session, err
}

// Prompt sends one turn of the user's text and attachments and answers the turn Core assigned.
// attachments are absolute paths of the files and folders the user picked, pasted or dropped, in
// the user's order, at any size: Core passes an image of a type the agent declares as an image
// and anything else as a link to the file, as ACP does, and refuses the prompt when a path is not
// there.
func (c *Client) Prompt(ctx context.Context, session, text string, attachments []string, references ...ComposerReference) (uint64, error) {
	return c.Input(ctx, session, text, attachments, "send", 0, references...)
}

// Input sends, supplements the expected active turn, or queues the next user prompt.
func (c *Client) Input(ctx context.Context, session, text string, attachments []string, mode string, expectedTurn uint64, references ...ComposerReference) (uint64, error) {
	return c.input(ctx, session, text, attachments, mode, expectedTurn, 0, references)
}

// Retry forwards the stable identity of the prompt that the user selected.
func (c *Client) Retry(ctx context.Context, session, text string, attachments []string, serial uint64, references ...ComposerReference) (uint64, error) {
	return c.input(ctx, session, text, attachments, "send", 0, serial, references)
}

func (c *Client) input(ctx context.Context, session, text string, attachments []string, mode string, expectedTurn, retry uint64, references []ComposerReference) (uint64, error) {
	payload := map[string]any{"session": session, "text": text}
	if len(references) > 0 {
		payload["references"] = references
	}
	if retry != 0 {
		payload["retrySerial"] = retry
	}
	if mode != "send" {
		payload["mode"] = mode
	}
	if expectedTurn != 0 {
		payload["expectedTurn"] = expectedTurn
	}
	if len(attachments) > 0 {
		attached := make([]map[string]string, len(attachments))
		for at, path := range attachments {
			attached[at] = map[string]string{"path": path}
		}
		payload["attachments"] = attached
	}
	return c.turn(ctx, "agents.prompt", payload)
}

// QueueUpdate is one change the user makes to a session's queue. Core takes at most one of
// Remove, Move and Steer; Resume goes with Remove or Move, and ExpectedTurn only with Steer.
type QueueUpdate struct {
	// Remove takes the queued input with this ID out of the queue.
	Remove string
	// Move puts the queued input with this ID at To, counted after it is taken out.
	Move string
	To   int
	// Steer sends the queued input with this ID into ExpectedTurn, the turn running now.
	Steer        string
	ExpectedTurn uint64
	// Resume restarts the queue the user stopped.
	Resume bool
}

// UpdateQueue asks Core for one change to the queue; Core checks it against the queue it holds.
func (c *Client) UpdateQueue(ctx context.Context, session string, update QueueUpdate) error {
	payload := map[string]any{"session": session, "resume": update.Resume}
	if update.Remove != "" {
		payload["remove"] = update.Remove
	}
	if update.Move != "" {
		payload["move"] = map[string]any{"input": update.Move, "to": update.To}
	}
	if update.Steer != "" {
		payload["steer"] = update.Steer
		if update.ExpectedTurn != 0 {
			payload["expectedTurn"] = update.ExpectedTurn
		}
	}
	return c.core.Execute(ctx, "agents.updateQueue", payload, nil)
}

// RespondQuestion answers the exact request Core still considers pending.
func (c *Client) RespondQuestion(ctx context.Context, session, request string, answers []QuestionAnswer, cancelled bool) error {
	if answers == nil {
		answers = []QuestionAnswer{}
	}
	return c.core.Execute(ctx, "agents.respondQuestion", map[string]any{"session": session, "request": request, "answers": answers, "cancelled": cancelled}, nil)
}

// Cancel asks the backend to stop the turn in progress.
func (c *Client) Cancel(ctx context.Context, session string) (uint64, error) {
	return c.turn(ctx, "agents.cancel", map[string]any{"session": session})
}

// RespondPermission answers a pending permission request with one of the options the backend
// listed.
func (c *Client) RespondPermission(ctx context.Context, session, permission, option string) (uint64, error) {
	return c.turn(ctx, "agents.respondPermission", map[string]any{
		"session": session, "permission": permission, "option": option,
	})
}

// SetConfigOption picks value for one of the settings the backend last reported. ctx must carry
// the user's operation: Core takes a pick only for origin.source=user. The backend applies it
// and reports the settings again.
func (c *Client) SetConfigOption(ctx context.Context, session, option, value string) error {
	return c.core.Execute(ctx, "agents.setConfigOption", map[string]any{
		"session": session, "option": option, "value": value,
	}, nil)
}

func (c *Client) turn(ctx context.Context, command string, payload any) (uint64, error) {
	var out struct {
		Turn uint64 `json:"turn"`
	}
	err := c.core.Execute(ctx, command, payload, &out)
	return out.Turn, err
}

// Close ends a session: Core closes the CLI's input and ends it after three seconds.
func (c *Client) Close(ctx context.Context, session string) error {
	return c.core.Execute(ctx, "agents.close", map[string]any{"session": session}, nil)
}

// IdleClose is Core's answer to CloseIdle. A session that goes on says why in Reason, and
// RetryAfterMilliseconds is when to ask again, when Core knows.
type IdleClose struct {
	Closed                 bool   `json:"closed"`
	Reason                 string `json:"reason"`
	RetryAfterMilliseconds int64  `json:"retryAfterMilliseconds"`
}

// CloseIdle ends a session nobody has used for idle, when the agent can go on with it later and
// nothing it does or started is cut short. Core decides that; the answer says whether it did.
func (c *Client) CloseIdle(ctx context.Context, session string, idle time.Duration) (IdleClose, error) {
	var answer IdleClose
	err := c.core.Execute(ctx, "agents.close", map[string]any{"session": session, "idleMilliseconds": idle.Milliseconds()}, &answer)
	return answer, err
}

// WaitEvents waits up to timeout for events after after. Replay is bounded by
// count and bytes; current interaction snapshots and unacknowledged recoveries
// remain available separately. Acknowledge only recoveries already restored.
func (c *Client) WaitEvents(ctx context.Context, after uint64, timeout time.Duration, limit int, acknowledge ...uint64) (EventBatch, error) {
	timeout = min(max(timeout, 0), MaxWait)
	payload := map[string]any{"after": after, "timeoutMilliseconds": timeout.Milliseconds()}
	if limit > 0 {
		payload["limit"] = limit
	}
	if len(acknowledge) > 0 {
		payload["acknowledge"] = acknowledge
	}
	var out EventBatch
	err := c.core.Execute(ctx, "agents.waitEvents", payload, &out)
	return out, err
}

// latestProbe is an after past any sequence Core will reach. Waiting after it without a timeout
// answers no events and, as next, the latest sequence; it stays far below the largest u64 so
// Core's own after+1 cannot overflow.
const latestProbe = 1 << 53

// Latest is the sequence of the latest event Core queued. A window that starts its first
// session waits after it, so it never reads the events of sessions other windows ran before.
func (c *Client) Latest(ctx context.Context) (uint64, error) {
	batch, err := c.WaitEvents(ctx, latestProbe, 0, 1)
	return batch.Next, err
}

// ConfigureRecords opens the session record cache.
func (c *Client) ConfigureRecords(ctx context.Context, config RecordsConfig) (RecordsConfigured, error) {
	if config.Environment == nil {
		config.Environment = map[string]string{}
	}
	var out RecordsConfigured
	err := c.core.Execute(ctx, "agentSessions.configure", config, &out)
	return out, err
}

// Sync reads one agent's changed session files through its plugin.
func (c *Client) Sync(ctx context.Context, pluginID, agentID string) (SyncReport, error) {
	var out SyncReport
	err := c.core.Execute(ctx, "agentSessions.sync", map[string]any{"pluginID": pluginID, "agentID": agentID}, &out)
	return out, err
}

// Forget drops one agent's cached records and answers how many files they came from.
func (c *Client) Forget(ctx context.Context, pluginID, agentID string) (int, error) {
	var out struct {
		Files int `json:"files"`
	}
	err := c.core.Execute(ctx, "agentSessions.forget", map[string]any{"pluginID": pluginID, "agentID": agentID}, &out)
	return out.Files, err
}

// List lists recorded sessions, newest first.
func (c *Client) List(ctx context.Context, query ListQuery) ([]RecordedSession, error) {
	var out struct {
		Sessions []RecordedSession `json:"sessions"`
	}
	err := c.core.Execute(ctx, "agentSessions.list", query, &out)
	return out.Sessions, err
}

// ListPage lists a page of recorded sessions with the whole list's total and per-directory groups.
func (c *Client) ListPage(ctx context.Context, query ListQuery) (SessionList, error) {
	query.Counts = true
	var out SessionList
	err := c.core.Execute(ctx, "agentSessions.list", query, &out)
	return out, err
}

// Search finds recorded spans that contain every word of the query.
func (c *Client) Search(ctx context.Context, query SearchQuery) ([]SearchHit, error) {
	var out struct {
		Hits []SearchHit `json:"hits"`
	}
	err := c.core.Execute(ctx, "agentSessions.search", query, &out)
	return out.Hits, err
}

// FoundSession is a session a search found its words in, with the first hit in it.
type FoundSession struct {
	Session RecordedSession
	Hit     SearchHit
}

// SearchSessions finds the sessions whose messages contain every word of the query, one per
// session in the order of their first hit. A session the list no longer has, because its file
// went away after the search read it, comes back with what the hit names.
func (c *Client) SearchSessions(ctx context.Context, query SearchQuery) ([]FoundSession, error) {
	hits, err := c.Search(ctx, query)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var found []FoundSession
	for _, hit := range hits {
		key := hit.Agent + "\x00" + hit.SessionID
		if seen[key] {
			continue
		}
		seen[key] = true
		listed, err := c.List(ctx, ListQuery{Agents: []string{hit.Agent}, SessionID: hit.SessionID, Limit: 1, Titles: true, Archived: query.Archived})
		if err != nil {
			return nil, err
		}
		if len(listed) == 0 && query.Archived != "" {
			// The session disappeared or changed archive state after the search.
			continue
		}
		session := RecordedSession{
			Agent: hit.Agent, SessionID: hit.SessionID, Path: hit.Path, PluginID: hit.PluginID,
			AgentID: hit.AgentID, UpdatedAtMs: hit.AtMs,
		}
		if len(listed) > 0 {
			session = listed[0]
		}
		found = append(found, FoundSession{Session: session, Hit: hit})
	}
	return found, nil
}

// Read reads one recorded range of a session file as messages.
func (c *Client) Read(ctx context.Context, agent, path string, span ByteRange) (ReadResult, error) {
	var out ReadResult
	err := c.core.Execute(ctx, "agentSessions.read", map[string]any{"agent": agent, "path": path, "range": span}, &out)
	return out, err
}

// Page reads the window before or after cursor. It aligns lines, grows long-line
// reads and bounds the plugin's answer; the window never interprets source bytes.
func (c *Client) Page(ctx context.Context, agent, path string, size uint64, generation int64, cursor uint64, before bool) (RecordPage, error) {
	return c.readPage(ctx, agent, path, size, generation, cursor, before, nil)
}

func (c *Client) readPage(ctx context.Context, agent, path string, size uint64, generation int64, cursor uint64, before bool, target map[string]any) (RecordPage, error) {
	direction := "after"
	if before {
		direction = "before"
	}
	req := map[string]any{"agent": agent, "path": path, "size": size, "generation": generation, "cursor": cursor, "direction": direction}
	if target != nil {
		req["projection"] = target
	}
	var page RecordPage
	err := c.core.Execute(ctx, "agentSessions.page", req, &page)
	return page, err
}

// Stats sums the recorded usage of the agents the user lets Lithe read, with the latest rate
// limits.
func (c *Client) Stats(ctx context.Context, query StatsQuery) (Stats, error) {
	var out Stats
	err := c.core.Execute(ctx, "agentSessions.stats", query, &out)
	return out, err
}

// CLIVersions answers, for each queried agent, the newest CLI version its plugin reported next to
// the installed one the host found, and lists in updates the agents that are behind and may run.
// check says whether Core asks plugins: CheckCached asks none, CheckIfStale asks the agents whose
// last answer is missing or old, and CheckNow asks every one and is accepted only from a request
// of a user action (a context carrying coreapi.WithOrigin). Core refuses the whole request when one
// query is malformed (agents.invalidVersionQuery) or names an agent no plugin declares
// (agents.unknownAgent); a check that fails is the agent's CheckFailed, not an error.
func (c *Client) CLIVersions(ctx context.Context, check string, queries []CLIVersionQuery) (CLIVersions, error) {
	params := map[string]any{"agents": queries}
	if check != "" {
		params["check"] = check
	}
	var out CLIVersions
	err := c.core.Execute(ctx, "agents.cliVersions", params, &out)
	return out, err
}
