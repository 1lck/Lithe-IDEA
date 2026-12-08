// Package aiwindow is the AI management window: what the agents' recorded requests used, the
// recorded sessions, and the library of instructions, MCP servers, skills and hooks the user
// keeps once and turns on for each agent. It is one native window like the settings and the
// log windows; everything it shows comes from Core through Source, and it writes an agent's
// files only when the user turns an item on or off, saves an edit or imports a skill.
package aiwindow

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/vivaui/viva/gfx"
)

// Source is what the window reads and changes. *agents.Client is one; tests give their own.
type Source interface {
	Stats(ctx context.Context, query agents.StatsQuery) (agents.Stats, error)
	Calls(ctx context.Context, query agents.CallsQuery) (agents.CallList, error)
	ListPage(ctx context.Context, query agents.ListQuery) (agents.SessionList, error)
	SearchSessions(ctx context.Context, query agents.SearchQuery) ([]agents.FoundSession, error)
	// ResumeCommand asks how to continue a recorded session in the agent's own terminal interface
	// with the CLI at toolPath; Export reads a recorded session as Markdown. Neither starts or writes
	// anything.
	ResumeCommand(ctx context.Context, agent, sessionID, toolPath string) (agents.ResumeCommand, error)
	Export(ctx context.Context, query agents.ExportQuery) (agents.Exported, error)
	// Subagents reads the threads of a recorded session other than its main one, with what each
	// used and its calls.
	Subagents(ctx context.Context, agent, sessionID string) (agents.Subagents, error)
	ReadLibrary(ctx context.Context, query agents.LibraryQuery) (agents.LibraryView, error)
	// SaveLibrary replaces the library; Core then writes the instruction block of every agent that
	// follows it and answers what it did to each file.
	SaveLibrary(ctx context.Context, revision string, library agents.Library) (agents.LibrarySaved, error)
	ApplyLibrary(ctx context.Context, agent string, change agents.LibraryChange) (bool, error)
	// ImportInstructions moves the user's own text in the agent's instruction file into the library.
	ImportInstructions(ctx context.Context, agent string, source agents.InstructionsImport) (agents.InstructionsImported, error)
	// ImportItem copies the agent's item name of category, an MCP server with the values of its
	// variables, into the library at revision, and answers the library's revision after it.
	ImportItem(ctx context.Context, agent, category, name, revision string) (agents.ItemImported, error)
	// ParseServers reads the MCP servers a text the user pasted describes, values included, and
	// saves nothing.
	ParseServers(ctx context.Context, text string) (agents.ParsedServers, error)
	ImportSkill(ctx context.Context, source agents.SkillImport) (agents.SkillImported, error)
	RemoveSkill(ctx context.Context, name string) (uint64, error)
	CreateSkill(ctx context.Context, name, description, body string) (agents.SkillCreated, error)
	ReadSkill(ctx context.Context, name string) (agents.SkillText, error)
	WriteSkill(ctx context.Context, name, revision, text string) (agents.SkillWritten, error)
	CheckSkillSources(ctx context.Context, names []string) ([]agents.SkillSourceCheck, error)
	ReinstallSkill(ctx context.Context, name string, discardEdits bool) (agents.SkillReinstalled, error)
	CheckServer(ctx context.Context, name string, environment map[string]string, stderr bool) (agents.ServerCheck, error)
	ServerProcesses(ctx context.Context, tools []agents.AgentTool) (agents.ServerProcesses, error)
	EndServerProcess(ctx context.Context, processID uint32, startKey string) (int, error)
	ReadProviders(ctx context.Context) (agents.ProvidersView, error)
	ApplyProviders(ctx context.Context, agent string, change agents.ProviderChange) (agents.ProvidersApplied, error)
	// FetchProviderModels and TestProviderConnection have the agent's plugin reach a provider over
	// the network, to list the models it serves or to test the endpoint, the key and the model.
	// Each is one request the user started; a failed connection is the answer's result.
	FetchProviderModels(ctx context.Context, agent string, probe agents.ProviderProbe) (agents.ProbeAnswer, error)
	TestProviderConnection(ctx context.Context, agent string, probe agents.ProviderProbe) (agents.ProbeAnswer, error)
	// RestoreConfiguration puts back every file Core backed up before Lithe changed the agent's,
	// of the library and of the providers; discardLaterChanges lets it replace changes made since.
	// The answer says whether the agent stopped following the library's instructions.
	RestoreConfiguration(ctx context.Context, agent string, options agents.RestoreOptions) (agents.ConfigRestored, error)
	// ShowModels shows the listed models show names and hides the ones hide names in Lithe's
	// pickers; Core keeps the switches and answers whether any changed.
	ShowModels(ctx context.Context, agent string, show, hide []string) (bool, error)
	// CLIVersions compares each queried agent's installed CLI version with the newest one its plugin
	// reported; check says whether Core asks the plugins (agents.CheckCached, CheckIfStale or
	// CheckNow). Only a context carrying the origin of a user action may send CheckNow.
	CLIVersions(ctx context.Context, check string, queries []agents.CLIVersionQuery) (agents.CLIVersions, error)
	// ListPlans reads the plans the user saved, and PlansInUse which of them the agents are as
	// now; PreviewPlan answers what applying one would change. They write nothing.
	ListPlans(ctx context.Context) (agents.Plans, error)
	PlansInUse(ctx context.Context) (agents.PlansInUse, error)
	PreviewPlan(ctx context.Context, plan string) (agents.PlanPreview, error)
	// CapturePlan, RenamePlan, DeletePlan and ApplyPlan change the plans or the agents; Core takes
	// them only from a context carrying the origin of the user's action, and the first three only
	// while the plans are still at revision.
	CapturePlan(ctx context.Context, revision, name, plan string) (agents.PlanCaptured, error)
	RenamePlan(ctx context.Context, revision, plan, name string) (agents.Plans, error)
	DeletePlan(ctx context.Context, revision, plan string) (agents.Plans, error)
	ApplyPlan(ctx context.Context, plan, token string) (agents.PlanApplyResult, error)
	// RefreshRateLimits asks an agent's plugin for its allowance now and SetRateAlert sets the alert
	// thresholds of one of its windows; Core takes both only from a context carrying the origin of
	// the user's action. RateLimitHistory reads the readings Core kept of the agent's windows.
	RefreshRateLimits(ctx context.Context, pluginID, agentID string) (agents.RateSnapshot, error)
	SetRateAlert(ctx context.Context, pluginID, agentID, window string, thresholds []uint8) error
	RateLimitHistory(ctx context.Context, pluginID, agentID string, sinceMs, untilMs int64) ([]agents.RateHistory, error)
	// ReadUsage reads what the user set for usage: the currency, the exchange rates and the prices.
	// SetPrice and SetCurrency change them, and RefreshExchangeRates asks an agent's plugin for
	// rates; Core takes all three only for the user's action.
	ReadUsage(ctx context.Context) (agents.UsageSettings, error)
	SetPrice(ctx context.Context, pluginID, agentID, model string, price *agents.Price) error
	SetCurrency(ctx context.Context, currency string) error
	RefreshExchangeRates(ctx context.Context, pluginID, agentID string, currencies []string) ([]agents.ExchangeRate, error)
}

// Agent is an agent of the catalog as the window shows it: its key (<pluginID>/<agentID>), the
// name and icons its plugin declares, what its plugin declares about it and what the user granted,
// and whether the main window can resume its sessions.
type Agent struct {
	Key, PluginID, AgentID, Name string
	// Icon is the icon on a light page, DarkIcon on a dark one; an empty icon falls back to the
	// generic agent icon.
	Icon, DarkIcon gfx.Icon
	MayResume      bool
	// Tool is the command-line tool the plugin names for the agent, empty when it names none.
	Tool string
	// Forms are the forms the agent runs in, such as "conversation" and "terminal", as its plugin
	// declares them.
	Forms []string
	// MayRun says the user granted the plugin to run the agent, MayReadSessions to read its
	// recorded sessions.
	MayRun, MayReadSessions bool
	// ReadsSessions says the plugin declares it can read the agent's recorded sessions, which
	// the user may not have allowed yet: the Sessions page asks for the consent of such an agent.
	ReadsSessions bool
	// Updatable says the plugin declares how the agent's tool updates itself, with UpdateArguments,
	// which the window runs once the user confirms. It says nothing of whether a newer version
	// exists.
	Updatable       bool
	UpdateArguments []string
	// ChecksLatestVersion says the plugin declares how to look up the newest version of the CLI, so
	// the window can ask Core for it.
	ChecksLatestVersion bool
	// Install is what the plugin offers for a CLI the host does not find; nil when it offers nothing.
	Install *Install
	// Usage is which usage features the plugin implements, such as asking for the allowance now or
	// alerts on its windows.
	Usage agents.UsageFeatures
}

// Install is how a missing CLI gets installed: the IDs of the plugin's command installers that
// provide the agent's tool, in the order the plugin declares them, and the page that explains
// installing it.
type Install struct {
	Installers []string
	// URL is an https page the window opens in the browser; empty when the plugin declares none.
	URL string
}

// Resume asks the main window to resume a recorded session.
type Resume struct {
	PluginID, AgentID, SessionID, Cwd string
	// Prompt is the message to send once the session resumed, empty to only resume it.
	Prompt string
	// Composer selections and attached files follow the draft across project tabs.
	References  []agents.ComposerReference
	Attachments []string
	// InEditor shows the resumed conversation in an editor tab rather than in the Agent tool
	// window.
	InEditor bool
}

// Page is a page of the window's sidebar.
type Page uint8

const (
	// PageSessions lists the recorded sessions by directory.
	PageSessions Page = iota
	// PageLibrary edits the library and turns its items on for each agent.
	PageLibrary
	// PageUsage shows what the recorded requests used.
	PageUsage
	// PageAgents lists the agents of the catalog with what the host knows of each.
	PageAgents
	// PageProviders lists the model providers the recorded requests went to, with their models.
	PageProviders
	// PageLast opens the window on the page the last one was left on, and leaves an open
	// window on the page it shows. It is what an entry point that names no page asks for.
	PageLast
)
