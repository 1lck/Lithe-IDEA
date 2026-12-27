// Package sessions keeps what Lithe derives from the session files agent CLIs write on this
// machine: model calls, token counts and a search index.
//
// It knows no agent. The plugin of an agent declares where its session files are and turns whole
// lines of them into the records of this file. The cache can be deleted at any time and is rebuilt
// from the session files, which Lithe never writes. It holds no conversation text: titles, tasks
// and prompts are byte ranges of the session file, read again when they are shown, and the search
// index keeps the words of a text without their order.
package sessions

import "encoding/json"

// ByteRange is the half-open range [Start, End) of a session file a record came from.
type ByteRange struct {
	Start uint64 `json:"start"`
	End   uint64 `json:"end"`
}

// Tokens are the token counts of a call. A count the agent does not record is nil, which is not
// zero: figures leave it out.
type Tokens struct {
	// Input leaves out cache reads and cache writes, so the cache hit rate has one definition.
	Input *uint64 `json:"input,omitempty"`
	// Output includes Reasoning.
	Output    *uint64 `json:"output,omitempty"`
	CacheRead *uint64 `json:"cacheRead,omitempty"`
	// CacheWrite5m also counts the writes of a provider with a single cache lifetime.
	CacheWrite5m *uint64 `json:"cacheWrite5m,omitempty"`
	CacheWrite1h *uint64 `json:"cacheWrite1h,omitempty"`
	Reasoning    *uint64 `json:"reasoning,omitempty"`
}

// CacheWrite is what was written to the cache for either lifetime, and whether that was recorded.
func (t Tokens) CacheWrite() (uint64, bool) {
	return count(t.CacheWrite5m) + count(t.CacheWrite1h), t.CacheWrite5m != nil || t.CacheWrite1h != nil
}

// ReportsCache tells the calls of providers without cache data, which stay out of the hit rate.
func (t Tokens) ReportsCache() bool {
	return t.CacheRead != nil || t.CacheWrite5m != nil || t.CacheWrite1h != nil
}

// CallRecord is one model request, as its session file records it. Times are in milliseconds, since
// the Unix epoch for a point in time.
type CallRecord struct {
	// Key identifies the request within its agent. A request recorded twice, also in a session
	// file copied into another, has the same key and is counted once.
	Key         string `json:"key"`
	SessionID   string `json:"sessionID"`
	ThreadID    string `json:"threadID,omitempty"`
	StartedAtMs int64  `json:"startedAtMs"`
	// RequestedModel may be an alias; Model is the one that answered, without a context window.
	RequestedModel string `json:"requestedModel,omitempty"`
	Model          string `json:"model,omitempty"`
	ContextWindow  string `json:"contextWindow,omitempty"`
	Effort         string `json:"effort,omitempty"`
	// Provider is a models.dev provider ID, only when the session file names it.
	Provider     string  `json:"provider,omitempty"`
	Tokens       Tokens  `json:"tokens"`
	FirstTokenMs *uint64 `json:"firstTokenMs,omitempty"`
	DurationMs   *uint64 `json:"durationMs,omitempty"`
	// Compaction marks a request that compacted the context instead of answering the user.
	Compaction bool   `json:"compaction"`
	RequestID  string `json:"requestID,omitempty"`
	// ErrorCategory is a short name of the failure, never its message.
	ErrorCategory string `json:"errorCategory,omitempty"`
	// Account and Purpose are labels of the agent, grouped by and never interpreted.
	Account string `json:"account,omitempty"`
	Purpose string `json:"purpose,omitempty"`
	// Cancelled is no failure and has no ErrorCategory.
	Cancelled bool      `json:"cancelled,omitempty"`
	ToolUses  *uint64   `json:"toolUses,omitempty"`
	Range     ByteRange `json:"range"`
	// PromptRange holds what the user typed to start the turn, before the end of Range. Every
	// request of the turn may name the same.
	PromptRange *ByteRange `json:"promptRange,omitempty"`
}

// ModelName is the model a call counts under: the one that answered, or else the requested one.
func (c *CallRecord) ModelName() string {
	if c.Model != "" {
		return c.Model
	}
	return c.RequestedModel
}

// SessionMeta is what a file says about a session. The cache keeps the latest present value of
// each field.
type SessionMeta struct {
	SessionID string `json:"sessionID"`
	// ParentSessionID is the session this one was resumed or forked from.
	ParentSessionID string     `json:"parentSessionID,omitempty"`
	CWD             string     `json:"cwd,omitempty"`
	StartedAtMs     *int64     `json:"startedAtMs,omitempty"`
	UpdatedAtMs     *int64     `json:"updatedAtMs,omitempty"`
	AgentVersion    string     `json:"agentVersion,omitempty"`
	TitleRange      *ByteRange `json:"titleRange,omitempty"`
}

// ThreadMeta is what a file says about a thread of a session other than its main one, such as a
// subagent. The cache keeps the latest present value of each field.
type ThreadMeta struct {
	SessionID string `json:"sessionID"`
	ThreadID  string `json:"threadID"`
	// ParentThreadID is "" for a thread the main one started.
	ParentThreadID string `json:"parentThreadID,omitempty"`
	// Kind is the CLI's name for the kind of agent, never conversation text.
	Kind        string `json:"kind,omitempty"`
	StartedAtMs *int64 `json:"startedAtMs,omitempty"`
	UpdatedAtMs *int64 `json:"updatedAtMs,omitempty"`
	// TitleRange holds what the thread was asked to do.
	TitleRange *ByteRange `json:"titleRange,omitempty"`
}

// IndexSpan is text to make searchable. Only its words are kept.
type IndexSpan struct {
	SessionID string    `json:"sessionID"`
	AtMs      *int64    `json:"atMs,omitempty"`
	Range     ByteRange `json:"range"`
	Text      string    `json:"text"`
}

// ScanChunk is one or more complete lines of a session file.
type ScanChunk struct {
	Path string
	// Offset is where Bytes start in the file. The ranges a parser returns are offsets of the file.
	Offset uint64
	Bytes  []byte
	// State is the State of the previous chunk of the file, nil at its start.
	State json.RawMessage
}

// ScanOutput is what a parser derived from a chunk.
type ScanOutput struct {
	Sessions []SessionMeta `json:"sessions"`
	Calls    []CallRecord  `json:"calls"`
	Spans    []IndexSpan   `json:"spans"`
	Threads  []ThreadMeta  `json:"threads"`
	// State is what the parser needs for the next chunk of the file. It is stored, so it holds no
	// conversation text.
	State json.RawMessage `json:"state,omitempty"`
}
