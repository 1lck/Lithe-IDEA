package core

import "context"

// DebugRunInTerminalKind selects the terminal surface a DAP runInTerminal
// reverse request asks for.
type DebugRunInTerminalKind string

const (
	DebugRunInTerminalIntegrated DebugRunInTerminalKind = "integrated"
	DebugRunInTerminalExternal   DebugRunInTerminalKind = "external"
)

// DebugRunInTerminalEnvVar is one deterministic environment mutation requested
// for a debuggee launched in a terminal. A nil Value removes the variable from
// the inherited environment.
type DebugRunInTerminalEnvVar struct {
	Name  string  `json:"name"`
	Value *string `json:"value"`
}

// DebugRunInTerminalRequest is the normalized payload of Core's
// `runInTerminalRequested` event.
type DebugRunInTerminalRequest struct {
	Kind                        DebugRunInTerminalKind     `json:"kind"`
	Title                       string                     `json:"title,omitempty"`
	Cwd                         string                     `json:"cwd"`
	RemoteDirectory             *string                    `json:"remoteDirectory,omitempty"`
	Args                        []string                   `json:"args"`
	Environment                 []DebugRunInTerminalEnvVar `json:"environment"`
	ArgsCanBeInterpretedByShell bool                       `json:"argsCanBeInterpretedByShell"`
}

// DebugRunInTerminalResponse completes one pending `runInTerminalRequested`
// event through Core's `debug.runInTerminalResponse` command.
type DebugRunInTerminalResponse struct {
	SessionID      string `json:"sessionId"`
	RequestID      string `json:"requestId"`
	Success        bool   `json:"success"`
	ProcessID      *int64 `json:"processId,omitempty"`
	ShellProcessID *int64 `json:"shellProcessId,omitempty"`
	Message        string `json:"message,omitempty"`
}

// DebugRunInTerminalResponse answers one runInTerminalRequested event so Core
// emits the matching DAP response to the adapter.
func (c *Client) DebugRunInTerminalResponse(ctx context.Context, response DebugRunInTerminalResponse) (DebugUpdate, error) {
	var update DebugUpdate
	if err := c.Execute(ctx, "debug.runInTerminalResponse", response, &update); err != nil {
		return DebugUpdate{}, err
	}
	return update, nil
}
