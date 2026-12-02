package agents

import "context"

// MaxCallsPage is the most calls one agentSessions.calls page holds.
const MaxCallsPage = 500

// CallsQuery is agentSessions.calls' payload. Model keeps the calls whose answering model, or
// requested model when none answered, is this one; Failed keeps only failed calls when true and
// only successful ones when false.
type CallsQuery struct {
	Agents    []string `json:"agents,omitempty"`
	SessionID string   `json:"sessionID,omitempty"`
	SinceMs   int64    `json:"sinceMs,omitempty"`
	UntilMs   int64    `json:"untilMs,omitempty"`
	Model     string   `json:"model,omitempty"`
	Failed    *bool    `json:"failed,omitempty"`
	// Models and Providers keep the calls of those names, the empty name standing for the calls
	// that name none; Search keeps the calls that contain every word of it in their model,
	// provider, agent, session or directory. Every filter given must hold.
	Models    []string `json:"models,omitempty"`
	Providers []string `json:"providers,omitempty"`
	Search    string   `json:"search,omitempty"`
	Offset    int      `json:"offset"`
	Limit     int      `json:"limit"`
}

// CallList is one page of agentSessions.calls, most recent first; Total counts every call the
// filters keep, whatever the page.
type CallList struct {
	Calls []CallRow `json:"calls"`
	Total uint64    `json:"total"`
}

// CallRow is one recorded model request with what Core derives from it. Cost is absent without a
// price for the model, CacheHitRate when the call reports no cache count, and Speed when the call
// failed or its timing says nothing reliable.
type CallRow struct {
	Agent        string     `json:"agent"`
	PluginID     string     `json:"pluginID"`
	AgentID      string     `json:"agentID"`
	Path         string     `json:"path"`
	Cwd          string     `json:"cwd,omitempty"`
	Call         CallRecord `json:"call"`
	Cost         *CallCost  `json:"cost,omitempty"`
	CacheHitRate *float64   `json:"cacheHitRate,omitempty"`
	Speed        *CallSpeed `json:"speed,omitempty"`
}

// CallRecord is a request as the agent's session file records it. Counts and timings the file
// does not give are nil, so a view can tell "none recorded" from zero.
type CallRecord struct {
	Key            string     `json:"key"`
	SessionID      string     `json:"sessionID"`
	ThreadID       string     `json:"threadID,omitempty"`
	StartedAtMs    int64      `json:"startedAtMs"`
	RequestedModel string     `json:"requestedModel,omitempty"`
	Model          string     `json:"model,omitempty"`
	ContextWindow  string     `json:"contextWindow,omitempty"`
	Effort         string     `json:"effort,omitempty"`
	Provider       string     `json:"provider,omitempty"`
	Tokens         CallTokens `json:"tokens"`
	FirstTokenMs   *uint64    `json:"firstTokenMs,omitempty"`
	DurationMs     *uint64    `json:"durationMs,omitempty"`
	Compaction     bool       `json:"compaction,omitempty"`
	RequestID      string     `json:"requestID,omitempty"`
	// ErrorCategory is a short category of the failure, such as rateLimited; never the message.
	ErrorCategory string `json:"errorCategory,omitempty"`
}

// CallTokens are a request's token counts; nil is a count the session file does not give.
type CallTokens struct {
	Input        *uint64 `json:"input,omitempty"`
	Output       *uint64 `json:"output,omitempty"`
	CacheRead    *uint64 `json:"cacheRead,omitempty"`
	CacheWrite5m *uint64 `json:"cacheWrite5m,omitempty"`
	CacheWrite1h *uint64 `json:"cacheWrite1h,omitempty"`
	Reasoning    *uint64 `json:"reasoning,omitempty"`
}

// CacheWrite is the tokens written to the cache for either lifetime, and whether any was recorded.
func (t CallTokens) CacheWrite() (uint64, bool) {
	if t.CacheWrite5m == nil && t.CacheWrite1h == nil {
		return 0, false
	}
	return value(t.CacheWrite5m) + value(t.CacheWrite1h), true
}

func value(count *uint64) uint64 {
	if count == nil {
		return 0
	}
	return *count
}

// CallCost is what a request would cost at API prices; Approximate says a count was priced at a
// substitute, such as cache reads at the input price when the table has no cache price.
type CallCost struct {
	USD         float64 `json:"usd"`
	Approximate bool    `json:"approximate,omitempty"`
}

// CallSpeed is a request's output speed. Kind is measured (first token to last) or atLeast (the
// whole call, the wait for the first token included, so the real speed is at least this).
type CallSpeed struct {
	Kind            string  `json:"kind"`
	TokensPerSecond float64 `json:"tokensPerSecond"`
}

// Failed says the request failed.
func (r CallRow) Failed() bool { return r.Call.ErrorCategory != "" }

// Calls lists one page of the recorded requests of the agents the user lets Lithe read, most
// recent first.
func (c *Client) Calls(ctx context.Context, query CallsQuery) (CallList, error) {
	var out CallList
	err := c.core.Execute(ctx, "agentSessions.calls", query, &out)
	if out.Calls == nil {
		out.Calls = []CallRow{}
	}
	return out, err
}
