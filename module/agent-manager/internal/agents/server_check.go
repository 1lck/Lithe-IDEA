package agents

import "context"

// The results of agentLibrary.checkServer: how far a check of a library MCP server got.
const (
	ServerCheckOK              = "ok"
	ServerCheckStartFailed     = "startFailed"
	ServerCheckExited          = "exited"
	ServerCheckUnreachable     = "unreachable"
	ServerCheckTimedOut        = "timedOut"
	ServerCheckHandshakeFailed = "handshakeFailed"
	ServerCheckProtocolError   = "protocolError"
	ServerCheckUnsupported     = "unsupported"
)

// ServerTool is a tool a checked server listed: its name, the first paragraph of its description
// on one line, and whether the library's disabledTools leaves it out.
type ServerTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

// ServerInfo is what a server named itself in its answer to initialize.
type ServerInfo struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

// ServerStderr is the end of what a stdio server wrote to its standard error, with the values the
// check passed it replaced; Truncated says something was left out.
type ServerStderr struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// ServerCheck is what agentLibrary.checkServer found: Result is one of the ServerCheck results,
// Step where a failure stopped, Reason why a start failed or a server was not checked, and the
// codes and the answer to initialize when there were any. UnlistedDisabledTools is nil unless the
// server answered and listed every tool: then it holds the names disabledTools keeps that the
// server no longer lists.
type ServerCheck struct {
	Server                string        `json:"server"`
	Transport             string        `json:"transport"`
	Result                string        `json:"result"`
	Step                  string        `json:"step,omitempty"`
	Reason                string        `json:"reason,omitempty"`
	ExitCode              *int64        `json:"exitCode,omitempty"`
	HTTPStatus            *int          `json:"httpStatus,omitempty"`
	RPCCode               *int64        `json:"rpcCode,omitempty"`
	DurationMs            uint64        `json:"durationMs"`
	ProtocolVersion       string        `json:"protocolVersion,omitempty"`
	ServerInfo            *ServerInfo   `json:"serverInfo,omitempty"`
	ToolCount             int           `json:"toolCount"`
	Tools                 []ServerTool  `json:"tools"`
	ToolsTruncated        bool          `json:"toolsTruncated,omitempty"`
	UnlistedDisabledTools []string      `json:"unlistedDisabledTools,omitempty"`
	CleanupFailed         bool          `json:"cleanupFailed,omitempty"`
	Stderr                *ServerStderr `json:"stderr,omitempty"`
}

// CheckServer asks Core to check the library's server of name the way an agent connects to it:
// start or reach it, initialize, then list its tools. environment holds the variables a stdio
// server gets beneath its own, such as the login shell's PATH; with stderr the answer carries
// the end of what a stdio server wrote to its standard error. Core runs it only for a user
// request.
func (c *Client) CheckServer(ctx context.Context, name string, environment map[string]string, stderr bool) (ServerCheck, error) {
	payload := map[string]any{"server": name}
	if len(environment) > 0 {
		payload["environment"] = environment
	}
	if stderr {
		payload["stderr"] = true
	}
	var out ServerCheck
	err := c.core.Execute(ctx, "agentLibrary.checkServer", payload, &out)
	return out, err
}

// MaxAgentTools is how many agent tools one agentLibrary.serverProcesses request carries at most.
const MaxAgentTools = 256

// AgentTool is where the host found an agent's CLI, which Core uses to tell which agent started a
// server's process.
type AgentTool struct {
	PluginID string `json:"pluginID"`
	AgentID  string `json:"agentID"`
	Path     string `json:"path"`
}

// ProcessParent is the process that started a server's process, with its program's file name when
// it is known.
type ProcessParent struct {
	ProcessID uint32 `json:"processID"`
	Name      string `json:"name,omitempty"`
}

// ProcessAgent is the agent whose CLI started a server's process; Session is the running session's
// when Lithe started that CLI.
type ProcessAgent struct {
	PluginID string `json:"pluginID"`
	AgentID  string `json:"agentID"`
	Session  string `json:"session,omitempty"`
}

// ServerProcess is a process of this machine that runs library stdio servers: the topmost of its
// tree, named by its ID and StartKey, with how many processes it started.
type ServerProcess struct {
	ProcessID   uint32         `json:"processID"`
	StartKey    string         `json:"startKey"`
	StartedAtMs int64          `json:"startedAtMs,omitempty"`
	Servers     []string       `json:"servers"`
	Descendants int            `json:"descendants"`
	Parent      *ProcessParent `json:"parent,omitempty"`
	Agent       *ProcessAgent  `json:"agent,omitempty"`
}

// ServerProcesses is the list agentLibrary.serverProcesses answers; Truncated says more processes
// run than it holds.
type ServerProcesses struct {
	Processes []ServerProcess `json:"processes"`
	Truncated bool            `json:"truncated,omitempty"`
}

// ServerProcesses asks Core for the processes of this machine that run the library's stdio servers.
// tools are where the host found the agents' CLIs, so Core can name the agent that started each.
// Core runs it only for a user request.
func (c *Client) ServerProcesses(ctx context.Context, tools []AgentTool) (ServerProcesses, error) {
	payload := map[string]any{}
	if len(tools) > 0 {
		payload["agentTools"] = tools
	}
	var out ServerProcesses
	err := c.core.Execute(ctx, "agentLibrary.serverProcesses", payload, &out)
	return out, err
}

// EndServerProcess asks Core to end the server process the list named, with every process it
// started, and returns how many were running when ending began. Core runs it only for a user
// request.
func (c *Client) EndServerProcess(ctx context.Context, processID uint32, startKey string) (int, error) {
	var out struct {
		Ended int `json:"ended"`
	}
	err := c.core.Execute(ctx, "agentLibrary.endServerProcess", map[string]any{"processID": processID, "startKey": startKey}, &out)
	return out.Ended, err
}
