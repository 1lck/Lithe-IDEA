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
	ReadLibrary(ctx context.Context) (agents.LibraryView, error)
	SaveLibrary(ctx context.Context, revision string, library agents.Library) (string, error)
	ApplyLibrary(ctx context.Context, agent string, change agents.LibraryChange) (bool, error)
	ImportSkill(ctx context.Context, source agents.SkillImport) (agents.SkillImported, error)
	RemoveSkill(ctx context.Context, name string) (uint64, error)
}

// Agent is an agent of the catalog as the window shows it: its key (<pluginID>/<agentID>), the
// name and icons its plugin declares, and whether the main window can resume its sessions.
type Agent struct {
	Key, PluginID, AgentID, Name string
	// Icon is the icon on a light page, DarkIcon on a dark one; an empty icon falls back to the
	// generic agent icon.
	Icon, DarkIcon gfx.Icon
	MayResume      bool
}

// Resume asks the main window to resume a recorded session.
type Resume struct {
	PluginID, AgentID, SessionID, Cwd string
	// Prompt is the message to send once the session resumed, empty to only resume it.
	Prompt string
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
	// PageLast opens the window on the page the last one was left on, and leaves an open
	// window on the page it shows. It is what an entry point that names no page asks for.
	PageLast
)
