package agents

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
)

// LibraryConfig is agentLibrary.configure's payload: a directory of the platform's application
// data that Core owns for the library, the user's home, and the values of the catalog's
// sessionRootVariables, which configuration paths may name too.
type LibraryConfig struct {
	Directory   string            `json:"directory"`
	UserHome    string            `json:"userHome"`
	Environment map[string]string `json:"environment,omitempty"`
}

// Library is what the user keeps once and turns on for each agent. A save replaces the whole
// library, and a list or field it leaves out is removed, so the host saves what it read with its own
// edits: the fields it does not edit are kept as Core answered them and given back unchanged.
// Subagents, Commands, Rules and Environment may be absent, which is empty.
type Library struct {
	MCPServers   []LibraryServer     `json:"mcpServers"`
	Hooks        []LibraryHook       `json:"hooks"`
	Instructions LibraryInstructions `json:"instructions"`
	Subagents    []LibraryDocument   `json:"subagents,omitempty"`
	Commands     []LibraryDocument   `json:"commands,omitempty"`
	Rules        []LibraryDocument   `json:"rules,omitempty"`
	Environment  []LibraryVariable   `json:"environment,omitempty"`
	rest         kept
}

// LibraryServer is an MCP server of the library. Transport is stdio (Command, Args and Environment)
// or http or sse (URL and Headers). The values of the variables are secrets a read never gives: it
// answers each as its name and whether the library holds a value, and a save that names a variable
// without a value keeps the value the library holds for that name. RenamedFrom, only in a save, is
// the name the server had in the library the save was read at, so a renamed server keeps its
// values. Enabled is nil for a server switched on. PausedAgents, only while the server is off, are
// the agents the host took it out of when it switched it off, because they cannot keep a server
// switched off. Note, the icon and PausedAgents are the library's own and never reach an agent. The
// fields the host does not edit, such as the icon, are kept as Core answered them.
type LibraryServer struct {
	Name                  string           `json:"name"`
	Transport             string           `json:"transport"`
	Command               string           `json:"command,omitempty"`
	Args                  []string         `json:"args,omitempty"`
	URL                   string           `json:"url,omitempty"`
	Environment           []ServerVariable `json:"environment,omitempty"`
	Headers               []ServerVariable `json:"headers,omitempty"`
	Note                  string           `json:"note,omitempty"`
	Enabled               *bool            `json:"enabled,omitempty"`
	PausedAgents          []string         `json:"pausedAgents,omitempty"`
	DisabledTools         []string         `json:"disabledTools,omitempty"`
	StartupTimeoutSeconds uint32           `json:"startupTimeoutSeconds,omitempty"`
	CallTimeoutSeconds    uint32           `json:"callTimeoutSeconds,omitempty"`
	RenamedFrom           string           `json:"renamedFrom,omitempty"`
	rest                  kept
}

// ServerVariable is an environment variable or a header of a server. A read gives ValueSet, whether
// a value is held, and never the value; a save gives Value to set one, or nothing to keep the value
// held for the name.
type ServerVariable struct {
	Name     string  `json:"name"`
	Value    *string `json:"value,omitempty"`
	ValueSet bool    `json:"valueSet,omitempty"`
}

// Off says the server is switched off.
func (s LibraryServer) Off() bool {
	return s.Enabled != nil && !*s.Enabled
}

// Variables are the server's environment variables for stdio, its headers otherwise.
func (s LibraryServer) Variables() []ServerVariable {
	if s.Transport == "stdio" {
		return s.Environment
	}
	return s.Headers
}

// ValuesMissing says a variable of the server has no value, so no agent takes it until one is
// given.
func (s LibraryServer) ValuesMissing() bool {
	for _, variable := range s.Variables() {
		if !variable.ValueSet && variable.Value == nil {
			return true
		}
	}
	return false
}

// LibraryHook is a hook of the library with an ID the host chose: lowercase letters, digits and
// "-", 1 to 64 bytes. Event is a portable event (it holds a "-", see PortableHookEvent) with one of
// its matchers or none, or an event as one CLI names it with that CLI's matcher. Name and
// Description are the user's own words, which only the library keeps. The fields the host does not
// edit are kept as Core answered them.
type LibraryHook struct {
	ID             string `json:"id"`
	Name           string `json:"name,omitempty"`
	Description    string `json:"description,omitempty"`
	Event          string `json:"event"`
	Matcher        string `json:"matcher,omitempty"`
	Command        string `json:"command"`
	TimeoutSeconds uint32 `json:"timeoutSeconds,omitempty"`
	rest           kept
}

// PortableHookEvent is an event Core knows in every CLI, such as turn-end, with the matchers that
// narrow it, as agentLibrary.read lists them for the host to offer.
type PortableHookEvent struct {
	Event    string   `json:"event"`
	Matchers []string `json:"matchers"`
}

// PortableHook is the portable event and matcher an agent's hook is, by its plugin's declaration.
type PortableHook struct {
	Event   string `json:"event"`
	Matcher string `json:"matcher,omitempty"`
}

// HookSupport is what an agent's plugin declares its CLI calls the portable events it runs: by
// portable event, the CLI's event and, by portable matcher, the CLI's matcher.
type HookSupport struct {
	Events map[string]HookEventName `json:"events"`
}

// HookEventName is one portable event as a CLI names it.
type HookEventName struct {
	Event    string            `json:"event"`
	Matchers map[string]string `json:"matchers,omitempty"`
}

// ItemDetail is what agentLibrary.read says of a library item for one agent beyond its state:
// Reason, the code a put would be refused with.
type ItemDetail struct {
	Reason            string   `json:"reason,omitempty"`
	UnsupportedFields []string `json:"unsupportedFields,omitempty"`
}

// LibraryStateDetails are the details of the library's items by agent, keyed like LibraryStates,
// with an entry only where there is something to say.
type LibraryStateDetails struct {
	MCPServers  map[string]map[string]ItemDetail `json:"mcpServers"`
	Hooks       map[string]map[string]ItemDetail `json:"hooks"`
	Subagents   map[string]map[string]ItemDetail `json:"subagents,omitempty"`
	Commands    map[string]map[string]ItemDetail `json:"commands,omitempty"`
	Rules       map[string]map[string]ItemDetail `json:"rules,omitempty"`
	Environment map[string]map[string]ItemDetail `json:"environment,omitempty"`
}

// FoundHook is one hook agents run that the library does not hold, once however many agents run
// it, in the library's terms: a copy that is a portable event is grouped under it, so the same hook
// in two CLIs that name its event differently is one group. Copies are where each agent holds it;
// Importable says the library can take it in, and Reason why not.
type FoundHook struct {
	Event          string      `json:"event"`
	Matcher        string      `json:"matcher,omitempty"`
	Command        string      `json:"command"`
	TimeoutSeconds uint32      `json:"timeoutSeconds,omitempty"`
	Copies         []FoundCopy `json:"copies"`
	Importable     bool        `json:"importable"`
	Reason         string      `json:"reason,omitempty"`
}

// FoundCopy is one agent's copy of a found item: the agent key and the copy's place in its
// entry's list of the category.
type FoundCopy struct {
	Agent string `json:"agent"`
	Index int    `json:"index"`
}

// FoundServer is one MCP server agents hold that the library does not, by name, however many
// agents hold it. Copies are where each agent holds it, Variants how many of them differ, and
// InLibrary whether the library holds a server of the name, which every copy then differs from.
// Importable says Core can take the group in, from the agent ImportFrom, or Reason why not;
// ValuesMissing says the copy an import takes lacks the value of a variable.
type FoundServer struct {
	Name          string            `json:"name"`
	Copies        []FoundServerCopy `json:"copies"`
	Variants      int               `json:"variants"`
	InLibrary     bool              `json:"inLibrary"`
	Importable    bool              `json:"importable"`
	ImportFrom    string            `json:"importFrom,omitempty"`
	ValuesMissing bool              `json:"valuesMissing,omitempty"`
	Reason        string            `json:"reason,omitempty"`
}

// FoundServerCopy is one agent's copy of a found server: its place among the agent's servers, the
// number of its distinct copy in the group, and, when the library holds a server of the name,
// whether it differs from it.
type FoundServerCopy struct {
	Agent              string `json:"agent"`
	Index              int    `json:"index"`
	Variant            int    `json:"variant"`
	DiffersFromLibrary bool   `json:"differsFromLibrary,omitempty"`
}

// LibraryFound is what agents hold outside the library, as agentLibrary.read groups it.
type LibraryFound struct {
	MCPServers  []FoundServer   `json:"mcpServers"`
	Hooks       []FoundHook     `json:"hooks"`
	Subagents   []FoundDocument `json:"subagents,omitempty"`
	Commands    []FoundDocument `json:"commands,omitempty"`
	Rules       []FoundDocument `json:"rules,omitempty"`
	Environment []FoundVariable `json:"environment,omitempty"`
}

// Edit is the server as the host edited it: edit's fields, with the switch, the paused agents and
// every field the host does not edit kept from s. A server that changes its name is saved with
// RenamedFrom, so Core keeps the values of its variables.
func (s LibraryServer) Edit(edit LibraryServer) LibraryServer {
	edit.rest = s.rest.copy()
	edit.Enabled, edit.PausedAgents = s.Enabled, s.PausedAgents
	if edit.Name != s.Name {
		edit.RenamedFrom = s.Name
	}
	return edit
}

// Edit is the hook as the host edited it: edit's event, matcher, command and timeout, with every
// other field h holds kept.
func (h LibraryHook) Edit(edit LibraryHook) LibraryHook {
	edit.rest = h.rest.copy()
	return edit
}

// kept are the keys of a library object the host does not edit, as Core answered them.
type kept map[string]json.RawMessage

func (k kept) copy() kept {
	if len(k) == 0 {
		return nil
	}
	out := make(kept, len(k))
	for key, value := range k {
		out[key] = value
	}
	return out
}

// decodeKeeping decodes data into fields, a pointer to a struct, and answers the keys of data that
// no field of the struct names.
func decodeKeeping(data []byte, fields any) (kept, error) {
	if err := json.Unmarshal(data, fields); err != nil {
		return nil, err
	}
	var all kept
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	t := reflect.TypeOf(fields).Elem()
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		delete(all, name)
	}
	if len(all) == 0 {
		return nil, nil
	}
	return all, nil
}

// encodeKeeping encodes fields with the kept keys that the fields do not write.
func encodeKeeping(fields any, rest kept) ([]byte, error) {
	data, err := json.Marshal(fields)
	if err != nil || len(rest) == 0 {
		return data, err
	}
	var all kept
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	for key, value := range rest {
		if _, ok := all[key]; !ok {
			all[key] = value
		}
	}
	return json.Marshal(all)
}

type libraryFields Library

func (l *Library) UnmarshalJSON(data []byte) error {
	var fields libraryFields
	rest, err := decodeKeeping(data, &fields)
	if err == nil {
		*l = Library(fields)
		l.rest = rest
	}
	return err
}

func (l Library) MarshalJSON() ([]byte, error) {
	return encodeKeeping(libraryFields(l), l.rest)
}

type serverFields LibraryServer

func (s *LibraryServer) UnmarshalJSON(data []byte) error {
	var fields serverFields
	rest, err := decodeKeeping(data, &fields)
	if err == nil {
		*s = LibraryServer(fields)
		s.rest = rest
	}
	return err
}

func (s LibraryServer) MarshalJSON() ([]byte, error) {
	return encodeKeeping(serverFields(s), s.rest)
}

type hookFields LibraryHook

func (h *LibraryHook) UnmarshalJSON(data []byte) error {
	var fields hookFields
	rest, err := decodeKeeping(data, &fields)
	if err == nil {
		*h = LibraryHook(fields)
		h.rest = rest
	}
	return err
}

func (h LibraryHook) MarshalJSON() ([]byte, error) {
	return encodeKeeping(hookFields(h), h.rest)
}

// LibraryInstructions are the shared instruction sets and, by agent key (<pluginID>/<agentID>),
// whether the agent's instruction file follows the library and the text only that agent gets after
// the sets. Core refuses a library that still names an active set: every set has its own switch.
type LibraryInstructions struct {
	Sets   []InstructionSet             `json:"sets"`
	Agents map[string]AgentInstructions `json:"agents"`
}

// InstructionSet is one named instruction text with its own switch. A set that is On gives its
// text to the agents in Agents, or to every agent that follows the library when Agents is empty.
// Agents are agent keys (<pluginID>/<agentID>); one that names no agent of the catalog now is kept.
type InstructionSet struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Text   string   `json:"text"`
	On     bool     `json:"on,omitempty"`
	Agents []string `json:"agents,omitempty"`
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

// LibraryView is agentLibrary.read's answer: the library at Revision, the portable hook events,
// its skills, each item's state by agent key and what Core says of it, what agents hold outside the
// library, and each agent that declares configuration with what its files hold.
type LibraryView struct {
	// Directory is where Core keeps the library: library.json, its skills and the backups of its
	// changes, the directory the host configured it with.
	Directory          string              `json:"directory"`
	Revision           string              `json:"revision"`
	Library            Library             `json:"library"`
	PortableHookEvents []PortableHookEvent `json:"portableHookEvents"`
	Skills             []LibrarySkill      `json:"skills"`
	States             LibraryStates       `json:"states"`
	StateDetails       LibraryStateDetails `json:"stateDetails"`
	Found              LibraryFound        `json:"found"`
	Agents             []LibraryAgent      `json:"agents"`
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

// LibraryMatches are the keys of the items a filtered read kept: servers by name, hooks by ID, and
// skills and documents by name.
type LibraryMatches struct {
	MCPServers  []string `json:"mcpServers"`
	Hooks       []string `json:"hooks"`
	Skills      []string `json:"skills"`
	Subagents   []string `json:"subagents,omitempty"`
	Commands    []string `json:"commands,omitempty"`
	Rules       []string `json:"rules,omitempty"`
	Environment []string `json:"environment,omitempty"`
}

// LibrarySkill is one skill directory of the library and its state by agent key.
type LibrarySkill struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Agents      map[string]string `json:"agents"`
	// Source is the folder the skill was copied in from; nil for a skill made in the library or
	// copied from an agent.
	Source *SkillSource `json:"source,omitempty"`
}

// LibraryStates are the states of the library's servers, by name, hooks, by ID, and documents, by
// name, each by agent key.
type LibraryStates struct {
	MCPServers  map[string]map[string]string `json:"mcpServers"`
	Hooks       map[string]map[string]string `json:"hooks"`
	Subagents   map[string]map[string]string `json:"subagents,omitempty"`
	Commands    map[string]map[string]string `json:"commands,omitempty"`
	Rules       map[string]map[string]string `json:"rules,omitempty"`
	Environment map[string]map[string]string `json:"environment,omitempty"`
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
	HookSupport    *HookSupport             `json:"hookSupport,omitempty"`
	ServerSupport  *ServerSupport           `json:"mcpServerSupport,omitempty"`
	Backup         *ConfigBackup            `json:"backup,omitempty"`
	Instructions   *AgentInstructionsFile   `json:"instructions,omitempty"`
	Skills         *AgentSkills             `json:"skills,omitempty"`
	MCPServers     []AgentServer            `json:"mcpServers,omitempty"`
	Hooks          []AgentHook              `json:"hooks,omitempty"`
	HookEvents     []string                 `json:"hookEvents,omitempty"`
	ProvidedSkills []ProvidedSkill          `json:"providedSkills,omitempty"`
	Targets        *AgentConfigurationFiles `json:"targets,omitempty"`
	ReadError      string                   `json:"readError,omitempty"`
	// Subagents, Commands and Rules are the agent's directories of the document categories its
	// plugin declares and that resolve.
	Subagents *AgentDocuments `json:"subagents,omitempty"`
	Commands  *AgentDocuments `json:"commands,omitempty"`
	Rules     *AgentDocuments `json:"rules,omitempty"`
	// Environment is the environment variables the plugin's read reported, in the file Targets
	// names for them.
	Environment []AgentVariable `json:"environment,omitempty"`
}

// The states of an agent's instruction file compared with the instructions the library gives the
// agent. Core writes only its own block in the file and leaves every other line to the user.
const (
	// InstructionsAbsent says nothing is at the path.
	InstructionsAbsent = "absent"
	// InstructionsNoBlock says the file holds no block while the agent's instructions are not
	// empty, or it holds a stray marker line.
	InstructionsNoBlock = "noBlock"
	// InstructionsCurrent says the file holds one block with the agent's instructions.
	InstructionsCurrent = "current"
	// InstructionsStale says the block holds what Lithe wrote, or the agent's instructions, but
	// the library changed since or the file holds a second block or a stray.
	InstructionsStale = "stale"
	// InstructionsEdited says the block holds text Lithe did not write.
	InstructionsEdited = "edited"
	// InstructionsTooLarge says the file is larger than Core reads.
	InstructionsTooLarge = "tooLarge"
	// InstructionsUnreadable says Core cannot read the file, or it is not UTF-8.
	InstructionsUnreadable = "unreadable"
)

// AgentInstructionsFile is the agent's instruction file and what it holds compared with the
// library, by one of the Instructions states. OwnLines counts the lines of the user's own text
// outside Lithe's block, given whenever the file could be read; the host can move that text into
// the library.
type AgentInstructionsFile struct {
	Path     string `json:"path"`
	State    string `json:"state"`
	OwnLines uint64 `json:"ownLines,omitempty"`
}

// The results of bringing an agent's instruction block up to date.
const (
	// SyncWritten says the file changed.
	SyncWritten = "written"
	// SyncUnchanged says the file already held the block.
	SyncUnchanged = "unchanged"
	// SyncSkipped says Core left the file alone on purpose; Reason says why.
	SyncSkipped = "skipped"
	// SyncFailed says the write failed; Reason is the refusal code.
	SyncFailed = "failed"
)

// InstructionSync is what Core did to one agent's instruction block after a save or an import:
// Result is a Sync result and Reason, for a skipped or failed one, a code such as
// agentLibrary.otherInstructions or agentLibrary.unreadable. An agent that does not follow the
// library is not listed.
type InstructionSync struct {
	Agent  string `json:"agent"`
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
}

// LibrarySaved is agentLibrary.save's answer: the new revision and what became of the instruction
// block of each agent that follows the library. The library is saved whatever happens to a file.
type LibrarySaved struct {
	Revision     string            `json:"revision"`
	Instructions []InstructionSync `json:"instructions"`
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
// configuration, which the plugin can edit) or agent (installed by the CLI itself, by Provider).
// Environment variables and headers come as Environment and Headers, whether the plugin reported a
// value for each and never the value, or, from a plugin that reports no values, as names alone.
type AgentServer struct {
	Name             string           `json:"name"`
	Transport        string           `json:"transport"`
	Command          string           `json:"command,omitempty"`
	Args             []string         `json:"args,omitempty"`
	URL              string           `json:"url,omitempty"`
	Environment      []ServerVariable `json:"environment,omitempty"`
	Headers          []ServerVariable `json:"headers,omitempty"`
	EnvironmentNames []string         `json:"environmentNames,omitempty"`
	HeaderNames      []string         `json:"headerNames,omitempty"`
	Origin           string           `json:"origin"`
	Provider         string           `json:"provider,omitempty"`
	InLibrary        bool             `json:"inLibrary"`
}

// VariableNames are the names of the server's environment variables and of its headers, however
// its plugin reported them.
func (s AgentServer) VariableNames() (environment, headers []string) {
	environment, headers = s.EnvironmentNames, s.HeaderNames
	for _, variable := range s.Environment {
		environment = append(environment, variable.Name)
	}
	for _, variable := range s.Headers {
		headers = append(headers, variable.Name)
	}
	return environment, headers
}

// ServerSupport is what an agent's MCP servers can hold, as its plugin declares it: the transports
// its CLI connects with and the fields it keeps beyond name, transport, command, arguments and URL
// (environment, headers, enabled, disabledTools, startupTimeout, callTimeout).
type ServerSupport struct {
	Transports []string `json:"transports"`
	Fields     []string `json:"fields"`
}

// Keeps says the agent keeps the server field, as ServerSupport names it.
func (s *ServerSupport) Keeps(field string) bool {
	return s != nil && slices.Contains(s.Fields, field)
}

// AgentHook is a hook the agent's configuration holds, in its CLI's terms; Portable is the portable
// event and matcher it is, when its plugin declares them.
type AgentHook struct {
	Event          string        `json:"event"`
	Matcher        string        `json:"matcher,omitempty"`
	Command        string        `json:"command"`
	TimeoutSeconds uint32        `json:"timeoutSeconds,omitempty"`
	Origin         string        `json:"origin"`
	Provider       string        `json:"provider,omitempty"`
	InLibrary      bool          `json:"inLibrary"`
	Portable       *PortableHook `json:"portable,omitempty"`
}

// ProvidedSkill is a skill the CLI installed itself, which Lithe only shows.
type ProvidedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Provider    string `json:"provider,omitempty"`
}

// AgentConfigurationFiles says whether the agent declares a file Lithe may change for MCP
// servers, for hooks and for environment variables.
type AgentConfigurationFiles struct {
	MCPServers  bool `json:"mcpServers"`
	Hooks       bool `json:"hooks"`
	Environment bool `json:"environment"`
}

// The origins of an agent's item.
const (
	OriginUser  = "user"
	OriginAgent = "agent"
)

// LibraryChange is one change to one agent's configuration. Category is mcpServers, hooks or a
// document category (Op put or remove), skills (link or unlink) or instructions (write;
// ImportInstructions makes the import). Name names the server, skill or document. ID names the library hook to put, or to remove as
// its put wrote it, which Core translates for the agent; Hook names a hook to remove as the agent's
// entry holds it, in its CLI's terms. Replace writes instructions over a block Lithe did not write.
type LibraryChange struct {
	Category string    `json:"category"`
	Op       string    `json:"op"`
	Name     string    `json:"name,omitempty"`
	ID       string    `json:"id,omitempty"`
	Hook     *HookSpec `json:"hook,omitempty"`
	Replace  bool      `json:"replace,omitempty"`
	Revision string    `json:"revision,omitempty"`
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

// SaveLibrary replaces the library with the user's edits if it is still at revision. Core refuses
// with agentLibrary.revisionChanged when it changed since the read. Once saved, Core brings the
// instruction block of every agent that follows the library up to date and answers what it did to
// each file, so the host writes no file itself.
func (c *Client) SaveLibrary(ctx context.Context, revision string, library Library) (LibrarySaved, error) {
	var out LibrarySaved
	err := c.core.Execute(ctx, "agentLibrary.save", map[string]any{"revision": revision, "library": library}, &out)
	return out, err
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

// ItemImported is what an import of an agent's item did: Changed says the library took it, and
// Revision is the library's revision after it, which the next change of the library names.
type ItemImported struct {
	Changed  bool   `json:"changed"`
	Revision string `json:"revision"`
}

// ImportItem copies the agent's item name of category (an MCP server, with the values of its
// variables, or a document of the user's own file) into the library at revision, the revision the
// host last read; the agent's files stay as they are. Core refuses with
// agentLibrary.revisionChanged when the library moved on, and agentLibrary.serverExists (a
// server) or agentLibrary.itemExists (a document) when it holds an item of the name.
func (c *Client) ImportItem(ctx context.Context, agent, category, name, revision string) (ItemImported, error) {
	var out ItemImported
	change := LibraryChange{Category: category, Op: "import", Name: name, Revision: revision}
	err := c.core.Execute(ctx, "agentLibrary.apply", map[string]any{"agent": agent, "change": change}, &out)
	return out, err
}

// ParsedServers is agentLibrary.parseServers' answer: the MCP servers a pasted text describes, in
// the shape a save takes with the values of their variables and without a name when the text gives
// none, and what Core could not read.
type ParsedServers struct {
	Servers  []LibraryServer `json:"servers"`
	Problems []ParseProblem  `json:"problems"`
}

// ParseProblem is what Core could not read of a pasted text: Reason is one of syntax, end,
// noServers, noCommandOrUrl, invalidName, duplicateName, invalidField and tooMany. Path is the JSON
// pointer of the entry, Field the field as the library names it (such as "args[2]"), and Line and
// Column, from 1, where a syntax problem is.
type ParseProblem struct {
	Reason string `json:"reason"`
	Path   string `json:"path,omitempty"`
	Field  string `json:"field,omitempty"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
}

// ParseServers reads the MCP servers a text the user pasted describes, such as an agent's
// configuration or one server's JSON, and saves nothing. The answer carries the values of the
// servers' variables, which go nowhere but into a save. Core refuses a text above 256 KiB with
// agentLibrary.textTooLarge.
func (c *Client) ParseServers(ctx context.Context, text string) (ParsedServers, error) {
	var out ParsedServers
	err := c.core.Execute(ctx, "agentLibrary.parseServers", map[string]any{"text": text}, &out)
	return out, err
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

// InstructionsImport moves the user's own text out of an agent's instruction file into the
// library, at Revision, the library revision the host last read. With Name the text becomes a new
// set ID, on and for this agent alone; without it the text goes at the end of the set ID, which
// the library holds. Replace lets the import go over a block Lithe did not write, whose text is
// then kept only in the backup.
type InstructionsImport struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Revision string `json:"revision"`
	Replace  bool   `json:"replace,omitempty"`
}

// InstructionsImported is what an import did: Changed says the library took the text, Revision is
// the library's revision after it, and Instructions what became of the block of this agent and of
// every other agent that follows the library.
type InstructionsImported struct {
	Changed      bool              `json:"changed"`
	Revision     string            `json:"revision"`
	Instructions []InstructionSync `json:"instructions"`
}

// instructionsImportChange is the change of an import: the instructions category with Op import.
type instructionsImportChange struct {
	Category string `json:"category"`
	Op       string `json:"op"`
	InstructionsImport
}

// ImportInstructions moves the user's own text in the agent's instruction file into the library.
// Core refuses with agentLibrary.otherInstructions when the block was edited outside Lithe, which
// only an import with Replace goes over.
func (c *Client) ImportInstructions(ctx context.Context, agent string, source InstructionsImport) (InstructionsImported, error) {
	var out InstructionsImported
	change := instructionsImportChange{Category: "instructions", Op: "import", InstructionsImport: source}
	err := c.core.Execute(ctx, "agentLibrary.apply", map[string]any{"agent": agent, "change": change}, &out)
	return out, err
}
