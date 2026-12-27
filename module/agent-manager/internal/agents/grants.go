package agents

// The API-45 permissions. Installing a plugin approves every permission its manifest asks
// for.
const (
	PermissionRun          = "agents.run"
	PermissionNative       = "agents.native"
	PermissionReadSessions = "agents.sessions.read"
	PermissionReadUsage    = "agents.usage.read"
	// PermissionConfiguration lets Core change the agent's MCP servers, hooks, skills and
	// instructions when the user turns a library item on or off for it.
	PermissionConfiguration = "agents.configuration"
)
