package agents

import "context"

// LibraryConfig is agentLibrary.configure's payload: a directory of the platform's application
// data that Core owns for the library, the user's home, and the values of the catalog's
// sessionRootVariables, which configuration paths may name too.
type LibraryConfig struct {
	Directory   string            `json:"directory"`
	UserHome    string            `json:"userHome"`
	Environment map[string]string `json:"environment,omitempty"`
}

// Library is what the user keeps once and turns on for each agent. Core refuses fields it does
// not know, so the host saves exactly what it read with its own edits.
type Library struct {
	MCPServers   []LibraryServer     `json:"mcpServers"`
	Hooks        []LibraryHook       `json:"hooks"`
	Instructions LibraryInstructions `json:"instructions"`
}

// LibraryServer is an MCP server of the library. Transport is stdio (Command and Args) or http or
// sse (URL). A server with environment variables or headers is never kept: their values are
// secrets Lithe does not store.
type LibraryServer struct {
	Name      string   `json:"name"`
	Transport string   `json:"transport"`
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
}

// LibraryHook is a hook of the library with an ID the host chose: lowercase letters, digits and
// "-", 1 to 64 bytes.
type LibraryHook struct {
	ID             string `json:"id"`
	Event          string `json:"event"`
	Matcher        string `json:"matcher,omitempty"`
	Command        string `json:"command"`
	TimeoutSeconds uint32 `json:"timeoutSeconds,omitempty"`
}

// LibraryInstructions are the shared instruction sets, the active one, and by agent key
// (<pluginID>/<agentID>) whether the agent's instruction file follows the library and the text
// only that agent gets after the shared set.
type LibraryInstructions struct {
	Sets   []InstructionSet             `json:"sets"`
	Active string                       `json:"active,omitempty"`
	Agents map[string]AgentInstructions `json:"agents"`
}

// InstructionSet is one named instruction text.
type InstructionSet struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// AgentInstructions is one agent's part of the instructions.
type AgentInstructions struct {
	Enabled bool   `json:"enabled"`
	Extra   string `json:"extra,omitempty"`
}

// The states of a library item for one agent.
const (
	// ItemOn says the agent's files hold the identical item.
	ItemOn = "on"
	// ItemOff says the agent can take the item and does not have it.
	ItemOff = "off"
	// ItemConflict says the agent has an item of the same name that differs.
	ItemConflict = "conflict"
	// ItemUnsupported says the agent keeps no such category, or not this hook event.
	ItemUnsupported = "unsupported"
)

// LibraryView is agentLibrary.read's answer: the library at Revision, its skills, each item's
// state by agent key, and each agent that declares configuration with what its files hold.
type LibraryView struct {
	Revision string         `json:"revision"`
	Library  Library        `json:"library"`
	Skills   []LibrarySkill `json:"skills"`
	States   LibraryStates  `json:"states"`
	Agents   []LibraryAgent `json:"agents"`
	// Matches are the items a filtered read kept, in the order it asked for; nil for a read
	// without filters.
	Matches *LibraryMatches `json:"matches,omitempty"`
}

// LibraryQuery filters and orders agentLibrary.read's matches. Query keeps the items whose name or
// description (a hook's event, matcher and command too) contains it, ignoring case; Agent and
// Presence, which come together, keep the items the agent has on (present) or not (missing); Sort
// orders them by name or by agentCount, most agents first, and the zero value keeps the library's
// order. The library itself is always answered whole.
type LibraryQuery struct {
	Query    string `json:"query,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Presence string `json:"presence,omitempty"`
	Sort     string `json:"sort,omitempty"`
}

// The presences and sorts of a LibraryQuery.
const (
	PresencePresent = "present"
	PresenceMissing = "missing"
	SortByName      = "name"
	SortByAgents    = "agentCount"
)

// Filtered says the query asks Core for matches.
func (q LibraryQuery) Filtered() bool {
	return q.Query != "" || q.Agent != "" || q.Sort != ""
}

// LibraryMatches are the keys of the items a filtered read kept: servers by name, hooks by ID and
// skills by name.
type LibraryMatches struct {
	MCPServers []string `json:"mcpServers"`
	Hooks      []string `json:"hooks"`
	Skills     []string `json:"skills"`
}

// LibrarySkill is one skill directory of the library and its state by agent key.
type LibrarySkill struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Agents      map[string]string `json:"agents"`
}

// LibraryStates are the states of the library's servers, by name, and hooks, by ID, each by
// agent key.
type LibraryStates struct {
	MCPServers map[string]map[string]string `json:"mcpServers"`
	Hooks      map[string]map[string]string `json:"hooks"`
}

// LibraryAgent is one agent that declares configuration. Without MayConfigure the user has not
// granted agents.configuration and nothing else is filled in. ReadError is the code of a read of
// the agent's MCP servers and hooks that failed. Backup is set while Core keeps the files Lithe
// changed as they were, whichever of the library and the providers changed them; it is the same
// backup agentProviders.read gives an agent that declares providers.
type LibraryAgent struct {
	Agent          string                   `json:"agent"`
	PluginID       string                   `json:"pluginID"`
	AgentID        string                   `json:"agentID"`
	DisplayName    string                   `json:"displayName"`
	Icon           *AgentIcon               `json:"icon,omitempty"`
	MayConfigure   bool                     `json:"mayConfigure"`
	Editable       bool                     `json:"editable"`
	Backup         *ConfigBackup            `json:"backup,omitempty"`
	Instructions   *AgentInstructionsFile   `json:"instructions,omitempty"`
	Skills         *AgentSkills             `json:"skills,omitempty"`
	MCPServers     []AgentServer            `json:"mcpServers,omitempty"`
	Hooks          []AgentHook              `json:"hooks,omitempty"`
	HookEvents     []string                 `json:"hookEvents,omitempty"`
	ProvidedSkills []ProvidedSkill          `json:"providedSkills,omitempty"`
	Targets        *AgentConfigurationFiles `json:"targets,omitempty"`
	ReadError      string                   `json:"readError,omitempty"`
}

// AgentInstructionsFile is the agent's instruction file and what it holds compared with the
// library: current, written (Lithe wrote it and the library changed since), other (text Lithe did
// not write), empty, absent, tooLarge or unreadable.
type AgentInstructionsFile struct {
	Path  string `json:"path"`
	State string `json:"state"`
}

// AgentSkills is the agent's skills directory. Kind of each item is library (a link into the
// library), link (a link elsewhere) or own (a directory of the agent's).
type AgentSkills struct {
	Path  string       `json:"path"`
	Items []AgentSkill `json:"items,omitempty"`
	Error string       `json:"error,omitempty"`
}

// AgentSkill is one skill in an agent's skills directory.
type AgentSkill struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
}

// AgentServer is an MCP server the agent's configuration holds. Origin is user (the user's own
// configuration, which the plugin can edit) or agent (installed by the CLI itself, by Provider);
// environment variables and headers come as names, never values.
type AgentServer struct {
	Name             string   `json:"name"`
	Transport        string   `json:"transport"`
	Command          string   `json:"command,omitempty"`
	Args             []string `json:"args,omitempty"`
	URL              string   `json:"url,omitempty"`
	EnvironmentNames []string `json:"environmentNames,omitempty"`
	HeaderNames      []string `json:"headerNames,omitempty"`
	Origin           string   `json:"origin"`
	Provider         string   `json:"provider,omitempty"`
	InLibrary        bool     `json:"inLibrary"`
}

// AgentHook is a hook the agent's configuration holds.
type AgentHook struct {
	Event          string `json:"event"`
	Matcher        string `json:"matcher,omitempty"`
	Command        string `json:"command"`
	TimeoutSeconds uint32 `json:"timeoutSeconds,omitempty"`
	Origin         string `json:"origin"`
	Provider       string `json:"provider,omitempty"`
	InLibrary      bool   `json:"inLibrary"`
}

// ProvidedSkill is a skill the CLI installed itself, which Lithe only shows.
type ProvidedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Provider    string `json:"provider,omitempty"`
}

// AgentConfigurationFiles says whether the agent declares a file Lithe may change for MCP
// servers and for hooks.
type AgentConfigurationFiles struct {
	MCPServers bool `json:"mcpServers"`
	Hooks      bool `json:"hooks"`
}

// The origins of an agent's item.
const (
	OriginUser  = "user"
	OriginAgent = "agent"
)

// LibraryChange is one change to one agent's configuration. Category is mcpServers or hooks
// (Op put or remove), skills (link or unlink) or instructions (write). Name names the server or
// skill, ID the library hook to put, Hook the agent's hook to remove; Replace writes instructions
// over text Lithe did not write.
type LibraryChange struct {
	Category string    `json:"category"`
	Op       string    `json:"op"`
	Name     string    `json:"name,omitempty"`
	ID       string    `json:"id,omitempty"`
	Hook     *HookSpec `json:"hook,omitempty"`
	Replace  bool      `json:"replace,omitempty"`
}

// HookSpec names a hook by what it runs, as an agent's configuration holds it.
type HookSpec struct {
	Event          string `json:"event"`
	Matcher        string `json:"matcher,omitempty"`
	Command        string `json:"command"`
	TimeoutSeconds uint32 `json:"timeoutSeconds,omitempty"`
}

// SkillImport is agentLibrary.importSkill's payload: an agent's skill by Agent and Name, or a
// directory the user chose.
type SkillImport struct {
	Agent     string `json:"agent,omitempty"`
	Name      string `json:"name,omitempty"`
	Directory string `json:"directory,omitempty"`
}

// SkillImported is what an import copied into the library.
type SkillImported struct {
	Name    string `json:"name"`
	Files   uint64 `json:"files"`
	Skipped uint64 `json:"skipped"`
}

// ConfigureLibrary opens the library in the platform's application data.
func (c *Client) ConfigureLibrary(ctx context.Context, config LibraryConfig) error {
	return c.core.Execute(ctx, "agentLibrary.configure", config, nil)
}

// ReadLibrary reads the library and what each configurable agent's files hold, and, for a query
// that filters, the items it keeps in its order. It writes nothing.
func (c *Client) ReadLibrary(ctx context.Context, query LibraryQuery) (LibraryView, error) {
	var out LibraryView
	err := c.core.Execute(ctx, "agentLibrary.read", query, &out)
	return out, err
}

// SaveLibrary replaces the library with the user's edits if it is still at revision, and returns
// the new revision. Core refuses with agentLibrary.revisionChanged when it changed since the read.
func (c *Client) SaveLibrary(ctx context.Context, revision string, library Library) (string, error) {
	var out struct {
		Revision string `json:"revision"`
	}
	err := c.core.Execute(ctx, "agentLibrary.save", map[string]any{"revision": revision, "library": library}, &out)
	return out.Revision, err
}

// ApplyLibrary makes one change the user chose to one agent's configuration and reports whether
// the agent's files changed.
func (c *Client) ApplyLibrary(ctx context.Context, agent string, change LibraryChange) (bool, error) {
	var out struct {
		Changed bool `json:"changed"`
	}
	err := c.core.Execute(ctx, "agentLibrary.apply", map[string]any{"agent": agent, "change": change}, &out)
	return out.Changed, err
}

// ImportSkill copies a skill into the library.
func (c *Client) ImportSkill(ctx context.Context, source SkillImport) (SkillImported, error) {
	var out SkillImported
	err := c.core.Execute(ctx, "agentLibrary.importSkill", source, &out)
	return out, err
}

// RemoveSkill removes a library skill and its links from agents; it reports how many links went.
func (c *Client) RemoveSkill(ctx context.Context, name string) (uint64, error) {
	var out struct {
		Unlinked uint64 `json:"unlinked"`
	}
	err := c.core.Execute(ctx, "agentLibrary.removeSkill", map[string]any{"name": name}, &out)
	return out.Unlinked, err
}
