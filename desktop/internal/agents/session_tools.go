package agents

import "context"

// ResumeCommand is how the user continues a recorded session in the agent's own terminal
// interface: Executable with Arguments in Cwd, and CommandLine, the same quoted for Shell, to
// copy. CommandLine is empty when a part cannot be quoted safely; Cwd is empty when the record
// names no directory. Core starts nothing.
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

// ResumeCommand asks Core how to continue the session of agent in a terminal with the CLI the
// host resolved at toolPath, quoted for the host platform's shell. Core refuses an agent whose
// plugin declares no resume arguments, or that the user did not allow to run.
func (c *Client) ResumeCommand(ctx context.Context, agent, sessionID, toolPath string) (ResumeCommand, error) {
	var out ResumeCommand
	payload := map[string]any{"agent": agent, "sessionID": sessionID, "toolPath": toolPath}
	err := c.core.Execute(ctx, "agentSessions.resume", payload, &out)
	return out, err
}

// ExportLabels are the words an exported session shows, in the interface language: Core writes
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
// Core's 1 MiB; Keep is "start" or "end", the side whole messages are kept from, empty for the
// start; UTCOffsetSeconds sets the times.
type ExportQuery struct {
	Agent            string       `json:"agent"`
	SessionID        string       `json:"sessionID"`
	Labels           ExportLabels `json:"labels"`
	MaxBytes         int          `json:"maxBytes,omitempty"`
	Keep             string       `json:"keep,omitempty"`
	UTCOffsetSeconds int          `json:"utcOffsetSeconds"`
}

// Exported is a session as Markdown. Changed says the file changed while Core read it, with no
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
