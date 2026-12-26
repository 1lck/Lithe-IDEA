package agents

import (
	"slices"
)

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

// GrantedPermissions is the permission set agents.configure takes for one plugin: what its
// manifest asks for.
func GrantedPermissions(manifestPermissions []string) []string {
	out := make([]string, 0, len(manifestPermissions))
	for _, permission := range manifestPermissions {
		if !slices.Contains(out, permission) {
			out = append(out, permission)
		}
	}
	return out
}
