package agents

import "context"

// ResumeCommand is how the user continues a recorded session in the agent's own terminal
// interface: Executable with Arguments in Cwd, and CommandLine, the same quoted for Shell, to
// copy. CommandLine is empty when a part cannot be quoted safely; Cwd is empty when the record
// names no directory. Lithe starts nothing.
type ResumeCommand struct {
	PluginID    string   `json:"pluginID"`
	AgentID     string   `json:"agentID"`
	SessionID   string   `json:"sessionID"`
	Executable  string   `json:"executable"`
	Arguments   []string `json:"arguments"`
	Cwd         string   `json:"cwd,omitempty"`
	Shell       string   `json:"shell"`
	CommandLine string   `json:"commandLine,omitempty"`
}

// ResumeCommand asks Lithe how to continue the session of agent in a terminal with the CLI the
// host resolved at toolPath, quoted for the host platform's shell. Lithe refuses an agent whose
// plugin declares no resume arguments, or that the user did not allow to run.
func (c *Client) ResumeCommand(ctx context.Context, agent, sessionID, toolPath string) (ResumeCommand, error) {
	var out ResumeCommand
	payload := map[string]any{"agent": agent, "sessionID": sessionID, "toolPath": toolPath}
	err := c.core.Execute(ctx, "agentSessions.resume", payload, &out)
	return out, err
}

// ExportLabels are the words an exported session shows, in the interface language: Lithe writes
// only Markdown syntax and the session's own text. Each is required, 1–256 bytes.
type ExportLabels struct {
	Untitled       string `json:"untitled"`
	Agent          string `json:"agent"`
	Session        string `json:"session"`
	Directory      string `json:"directory"`
	Started        string `json:"started"`
	LastActive     string `json:"lastActive"`
	TimeZone       string `json:"timeZone"`
	User           string `json:"user"`
	Assistant      string `json:"assistant"`
	Tool           string `json:"tool"`
	Failed         string `json:"failed"`
	EarlierOmitted string `json:"earlierOmitted"`
	LaterOmitted   string `json:"laterOmitted"`
}

// ExportQuery is agentSessions.export's payload. MaxBytes bounds the text, 4 KiB to 4 MiB, 0 for
// Lithe's 1 MiB; Keep is "start" or "end", the side whole messages are kept from, empty for the
// start; UTCOffsetSeconds sets the times.
type ExportQuery struct {
	Agent            string       `json:"agent"`
	SessionID        string       `json:"sessionID"`
	Labels           ExportLabels `json:"labels"`
	MaxBytes         int          `json:"maxBytes,omitempty"`
	Keep             string       `json:"keep,omitempty"`
	UTCOffsetSeconds int          `json:"utcOffsetSeconds"`
}

// Exported is a session as Markdown. Changed says the file changed while Lithe read it, with no
// Markdown; Messages counts the messages kept, and Truncated says some were left out.
type Exported struct {
	Changed   bool   `json:"changed"`
	Markdown  string `json:"markdown"`
	Messages  uint64 `json:"messages"`
	Truncated bool   `json:"truncated"`
}

// Export reads a recorded session as Markdown, for the user to save.
func (c *Client) Export(ctx context.Context, query ExportQuery) (Exported, error) {
	var out Exported
	err := c.core.Execute(ctx, "agentSessions.export", query, &out)
	return out, err
}

// Subagent is one thread of a recorded session other than its main one, as the agent's plugin
// reports it: what kind it is and its title when the plugin names them, when it started, what all
// its calls used (nil when it made none), and its calls oldest first. CallsTruncated says some of
// its calls are not listed.
type Subagent struct {
	ThreadID       string    `json:"threadID"`
	ParentThreadID string    `json:"parentThreadID,omitempty"`
	Kind           string    `json:"kind,omitempty"`
	Title          string    `json:"title,omitempty"`
	StartedAtMs    int64     `json:"startedAtMs,omitempty"`
	UpdatedAtMs    int64     `json:"updatedAtMs,omitempty"`
	Usage          *Summary  `json:"usage,omitempty"`
	CallsTruncated bool      `json:"callsTruncated"`
	Calls          []CallRow `json:"calls"`
}

// Subagents is agentSessions.subagents' answer: the session's subagents, earliest first, at most
// 256; Truncated says more exist.
type Subagents struct {
	Subagents []Subagent `json:"subagents"`
	Truncated bool       `json:"subagentsTruncated"`
}

// Subagents reads the subagents of a recorded session with what each used. A plugin that reports
// no threads gives none, not an error.
func (c *Client) Subagents(ctx context.Context, agent, sessionID string) (Subagents, error) {
	var out Subagents
	err := c.core.Execute(ctx, "agentSessions.subagents", map[string]any{"agent": agent, "sessionID": sessionID}, &out)
	return out, err
}

// NestedSubagent is a subagent and how many subagents it runs under.
type NestedSubagent struct {
	Subagent
	Level int
}

// NestSubagents puts each subagent after the one that started it, with its level. Core lists
// them by their start; one whose parent is not listed counts as the session's own.
func NestSubagents(list []Subagent) []NestedSubagent {
	children := make(map[string][]int, len(list))
	known := make(map[string]bool, len(list))
	for _, subagent := range list {
		known[subagent.ThreadID] = true
	}
	for i, subagent := range list {
		parent := subagent.ParentThreadID
		if parent == subagent.ThreadID || !known[parent] {
			parent = ""
		}
		children[parent] = append(children[parent], i)
	}
	rows := make([]NestedSubagent, 0, len(list))
	placed := make([]bool, len(list))
	var place func(parent string, level int)
	place = func(parent string, level int) {
		for _, i := range children[parent] {
			if placed[i] {
				continue
			}
			placed[i] = true
			rows = append(rows, NestedSubagent{Subagent: list[i], Level: level})
			if list[i].ThreadID != "" {
				place(list[i].ThreadID, level+1)
			}
		}
	}
	place("", 0)
	// Subagents that name each other as parents hang under none.
	for i := range list {
		if !placed[i] {
			rows = append(rows, NestedSubagent{Subagent: list[i]})
		}
	}
	return rows
}
