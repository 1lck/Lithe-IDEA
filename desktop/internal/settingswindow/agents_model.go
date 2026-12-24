package settingswindow

// Agent background alert modes configured under Settings › AI › Agents.
const (
	// AgentAlertsPanelOnly shows waiting status only inside the Agent rail and conversation switcher.
	AgentAlertsPanelOnly = "panel"
	// AgentAlertsIndicators also shows quiet status dots on Agent editor tabs and the sidebar stripe button.
	AgentAlertsIndicators = "indicators"
	// AgentAlertsToast also shows a deduplicated notification with a direct jump action when a non-visible
	// conversation requests permission or asks a question.
	AgentAlertsToast = "toast"
)

// AgentIdleNever keeps the agent CLI of an unused conversation running; the other choices Core
// knows are how many minutes a conversation stays unused before its CLI is closed.
const AgentIdleNever = "off"

// agentIdleChoices are the choices in the order the page lists them.
var agentIdleChoices = []string{"5", "15", "30", "60", AgentIdleNever}

// AI provider API key storage modes configured under Settings › AI › Agents.
const (
	// ProviderKeyStorageFile keeps global AI provider API keys in an owner-only file in Lithe's
	// application data directory (the default).
	ProviderKeyStorageFile = "file"
	// ProviderKeyStorageKeychain keeps global AI provider API keys in the operating system keychain.
	ProviderKeyStorageKeychain = "keychain"
)

// NormalizeProviderKeyStorage maps empty or unknown persisted values to the default local file mode.
func NormalizeProviderKeyStorage(mode string) string {
	switch mode {
	case ProviderKeyStorageKeychain:
		return ProviderKeyStorageKeychain
	default:
		return ProviderKeyStorageFile
	}
}

// AgentSessionsState is what the Agents page shows: the plugins whose agents can read the
// local session files their CLIs write, whether the user lets Lithe read them, and how
// background conversations signal when they need attention. The settings window reads it on
// its own thread; the workbench keeps it current.
type AgentSessionsState struct {
	// Loaded is false until the workbench configured the agents once.
	Loaded  bool
	Plugins []AgentSessionPlugin
	// MCPSearch is the user's choice to let the MCP clients of an IDE connection search and
	// read the sessions of the allowed plugins' agents.
	MCPSearch bool
	// AlertsMode controls how background Agent sessions notify the user when waiting for
	// permission approval or an answer (AgentAlertsPanelOnly, AgentAlertsIndicators, AgentAlertsToast).
	AlertsMode string
	// IdleMinutes is how long a conversation stays unused before its agent CLI is closed, or
	// AgentIdleNever.
	IdleMinutes string
	// VersionCheck says the AI management window asks the agents' plugins for the newest
	// version of each CLI when its Agents page opens. It is on until the user turns it off.
	VersionCheck bool
	// ProviderKeyStorage selects where Lithe saves global AI provider API keys
	// (ProviderKeyStorageFile or ProviderKeyStorageKeychain).
	ProviderKeyStorage string
	// Error is the last failure of saving a choice or forgetting a plugin's records.
	Error string
}

// AgentSessionPlugin is one plugin that asks to read its agents' sessions.
type AgentSessionPlugin struct {
	PluginID string
	// Name is the plugin's display name, its ID when it has none.
	Name string
	// Agents are the display names of the plugin's agents, as Core configured them.
	Agents []string
	// Roots are the session directories the plugin's agents declare, as written in the
	// manifest: ${userHome} and ${env:NAME} stand for the home directory and a variable.
	Roots []string
	// Allowed is the user's choice; Lithe reads none of the plugin's session files without it.
	Allowed bool
}

// AgentSessionsLoader is the workbench side of the Agents page. Its methods are called on the
// settings window's thread and must not block on the window.
type AgentSessionsLoader interface {
	State() AgentSessionsState
	// SetAllowed saves the choice for a plugin and configures the agents again; taking it back
	// also drops the records Lithe cached from that plugin's session files.
	SetAllowed(pluginID string, allowed bool)
	// SetMCPSearch saves whether MCP clients may search local sessions; an open IDE connection
	// reconnects to offer or withdraw the session tools.
	SetMCPSearch(allowed bool)
	// SetAlertsMode saves how background Agent conversations notify the user when waiting
	// for permission approval or an answer.
	SetAlertsMode(mode string)
	// SetIdleMinutes saves how long a conversation stays unused before its agent CLI is closed.
	SetIdleMinutes(minutes string)
	// SetVersionCheck saves whether the AI management window checks the newest CLI versions
	// when its Agents page opens; the page then shows what Core kept of an earlier check.
	SetVersionCheck(on bool)
	// SetProviderKeyStorage switches global AI provider API key storage between Lithe's owner-only
	// file and the system keychain, migrating existing keys before removing the old copies.
	SetProviderKeyStorage(mode string)
}
