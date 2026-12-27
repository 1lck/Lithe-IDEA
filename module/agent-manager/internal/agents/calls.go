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
	// Models, Providers and Purposes keep the calls of those names, the empty name standing for the
	// calls that name none; Cwds keeps the calls that ran in one of those directories, compared as the
	// whole path; Search keeps the calls that contain every word of it in their model, provider,
	// purpose, agent, session or directory. Every filter given must hold.
	Models    []string `json:"models,omitempty"`
	Providers []string `json:"providers,omitempty"`
	Purposes  []string `json:"purposes,omitempty"`
	Cwds      []string `json:"cwds,omitempty"`
	Search    string   `json:"search,omitempty"`
	Offset    int      `json:"offset"`
	Limit     int      `json:"limit"`
	// Previews asks Lithe for the start of each call's prompt, which it reads through the agent's
	// plugin: only for the page the table shows, never for an export.
	Previews bool `json:"previews,omitempty"`
}

// CallList is one page of agentSessions.calls, most recent first; Total counts every call the
// filters keep, whatever the page.
type CallList struct {
	Calls []CallRow `json:"calls"`
	Total uint64    `json:"total"`
}

// CallRow is one recorded model request with what Lithe derives from it. Cost is absent without a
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
	// ReadBytes and Generation are those of Path, which may be a subagent file of the session: how
	// much of it the cache has read, and the cache's reading of it, which Page takes back to show
	// the call in its session.
	ReadBytes  uint64 `json:"readBytes,omitempty"`
	Generation int64  `json:"generation,omitempty"`
	// PromptPreview is the start of the prompt that opened the call's turn, on one line, when the
	// query asked for previews and Lithe could read it; Lithe keeps no copy of it.
	PromptPreview string `json:"promptPreview,omitempty"`
	// Context is how full the call's context was, absent when the call reports no input.
	Context *CallContext `json:"context,omitempty"`
}

// CallContext is how full a call's context was. Tokens is the prompt it sent: its input, cache
// reads and cache writes. Window is the model's context window from the models the agent's plugin
// last listed in this run of Lithe, and Share is Tokens over Window; both are absent when Lithe has
// no window for the model.
type CallContext struct {
	Tokens uint64   `json:"tokens"`
	Window *uint64  `json:"window,omitempty"`
	Share  *float64 `json:"share,omitempty"`
}

// Failed says the request failed.
func (r CallRow) Failed() bool { return r.Call.ErrorCategory != "" }

// Cancelled says the request stopped before it finished; it is not a failed one.
func (r CallRow) Cancelled() bool { return r.Call.Cancelled }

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
