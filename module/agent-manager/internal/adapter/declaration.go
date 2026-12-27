package adapter

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	maxAgents, maxSources, maxRoots, maxIncludes, maxFiles = 8, 4, 4, 16, 8

	maxName                      = 64
	maxArguments, maxArgument    = 64, 4 << 10
	minTimeout, maxTimeout       = 1_000, 120_000
	maxFunction, maxTool         = 128, 192
	maxExtension, maxHookMatcher = 32, 256
	maxPageURL                   = 2048

	// sessionPlaceholder is the session to continue in the arguments of a terminal.
	sessionPlaceholder = "${sessionID}"
	invalidDeclaration = "plugin.manifest.invalid"
)

var (
	idPattern        = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)
	toolPattern      = regexp.MustCompile(`^([a-z0-9]+([.-][a-z0-9]+)*:)?[a-z][a-z0-9-]{0,63}$`)
	functionPattern  = regexp.MustCompile(`^[a-z][A-Za-z0-9]*(\.[a-z][A-Za-z0-9]*)*$`)
	rootPattern      = regexp.MustCompile(`^\$\{(?:userHome|env:([A-Z_][A-Z0-9_]{0,63}))\}((?:/[^$\\\x00]*)?)$`)
	extensionPattern = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+)*$`)
	cliEventPattern  = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)
)

// What a declaration chooses from.
var (
	imageTypes   = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
	serverFields = []string{"environment", "headers", "enabled", "disabledTools", "startupTimeout", "callTimeout"}
	operations   = []string{
		agents.ProviderOpAdd, agents.ProviderOpUpdate, "removeProvider", "setProviderEnabled", agents.ProviderOpSetModel,
		agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed, agents.ProviderOpSetModelMenu, agents.ProviderOpSetProviderModels,
		agents.ProviderOpSetCurrent, agents.ProviderOpSetProfile, agents.ProviderOpSetSetting,
	}
	probes = []string{"fetchModels", "testConnection"}

	// Transports are how a CLI can connect to an MCP server.
	Transports = []string{"stdio", "http", "sse"}
	// PortableEvents are the hook events every CLI may have, with the matchers that narrow them. Their
	// names have a "-", which no name of a CLI has.
	PortableEvents = []agents.PortableHookEvent{
		{Event: "turn-end", Matchers: []string{}},
		{Event: "after-tool", Matchers: []string{"shell", "edit"}},
		{Event: "before-tool", Matchers: []string{"shell", "edit"}},
		{Event: "prompt-submit", Matchers: []string{}},
		{Event: "session-start", Matchers: []string{"startup", "resume", "clear", "compact", "fork"}},
	}
	// DocumentFields are the fields a document of a category can have beside its name, description and
	// body.
	DocumentFields = map[string][]string{
		agents.CategorySubagents: {agents.FieldModel, agents.FieldEffort, agents.FieldTools, agents.FieldSkills, agents.FieldMCPServers},
		agents.CategoryCommands:  {agents.FieldArgumentHint, agents.FieldModel},
		agents.CategoryRules:     {agents.FieldPaths},
	}
)

// Plugin is what an agent plugin declares as the data of its extension; protocol/README.md describes
// it.
type Plugin struct {
	ID          string        `json:"-"`
	Version     string        `json:"version"`
	Permissions []string      `json:"permissions"`
	CLI         *ManagedCLI   `json:"cli"`
	Agents      []Declaration `json:"-"`
}

// ManagedCLI says that the plugin runs the CLIs of its agents itself.
type ManagedCLI struct {
	Version int  `json:"version"`
	Update  bool `json:"update"`
}

// Declaration is one agent of a plugin.
type Declaration struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"displayName"`
	Icon        *Icon     `json:"icon"`
	Tool        string    `json:"tool"`
	Native      *Native   `json:"native"`
	ACP         *Command  `json:"acp"`
	Terminal    *Terminal `json:"terminal"`
	// Update is how the tool updates itself.
	Update        *Command       `json:"update"`
	LatestVersion *Lookup        `json:"latestVersion"`
	Install       *Page          `json:"install"`
	Sources       []Source       `json:"sessionSources"`
	Configuration *Configuration `json:"configuration"`
	Usage         Usage          `json:"usage"`
}

// Icon is the pictures of an agent, on a light and on a dark background.
type Icon struct {
	SVG     string `json:"svg"`
	DarkSVG string `json:"darkSvg"`
}

// Native is how the CLI of an agent is started for a conversation.
type Native struct {
	Function            string `json:"function"`
	TimeoutMilliseconds int64  `json:"timeoutMilliseconds"`
	// ImageTypes are the media types of the images the agent takes as images.
	ImageTypes []string `json:"imageTypes"`
}

// Command is the arguments of the agent's tool.
type Command struct {
	Arguments []string `json:"arguments"`
}

// Terminal is the arguments of the tool in a terminal; those to go on with a session have its ID as
// ${sessionID}, and are nil for a CLI that cannot.
type Terminal struct {
	Arguments       []string `json:"arguments"`
	ResumeArguments []string `json:"resumeArguments"`
}

// Lookup is a function of the plugin.
type Lookup struct {
	Function string `json:"function"`
}

// Page is a page about installing the CLI.
type Page struct {
	URL string `json:"url"`
}

// Usage is the functions that answer them, "" for one the plugin does not have, and what the user may
// set.
type Usage struct {
	RateLimits      string `json:"rateLimits"`
	ExchangeRates   string `json:"exchangeRates"`
	CustomPrices    bool   `json:"customPrices"`
	RateLimitAlerts bool   `json:"rateLimitAlerts"`
}

// Source is a directory of session files and the functions of the plugin that read them.
type Source struct {
	ID string `json:"id"`
	// ParserVersion may be written as 2.0.
	ParserVersion float64  `json:"parserVersion"`
	Roots         []string `json:"roots"`
	Include       []string `json:"include"`
	Format        string   `json:"format"`
	// Convert turns files that are not JSON lines into ones that are, a page at a time when Paged.
	Convert string `json:"convert"`
	Paged   bool   `json:"paged"`
	Scan    string `json:"scan"`
	Read    string `json:"read"`
}

// Configuration is where the files are that an agent is configured by, and the functions of the plugin
// that read and change them. The names of the functions are "" for one the plugin does not have.
type Configuration struct {
	// Instructions is a file, Skills a directory.
	Instructions *Roots              `json:"instructions"`
	Skills       *Roots              `json:"skills"`
	Files        []ConfigurationFile `json:"files"`
	Read         string              `json:"read"`
	Edit         string              `json:"edit"`
	// MCPServers without transports takes all of them.
	MCPServers *agents.ServerSupport `json:"mcpServers"`
	Hooks      *agents.HookSupport   `json:"hooks"`
	Subagents  *Documents            `json:"subagents"`
	Commands   *Documents            `json:"commands"`
	Rules      *Documents            `json:"rules"`
	Providers  *Providers            `json:"providers"`
}

// Roots are the places a file or a directory can be at, see Place.Resolve.
type Roots struct {
	Roots []string `json:"roots"`
}

// ConfigurationFile is a file in the format of the CLI.
type ConfigurationFile struct {
	ID    string   `json:"id"`
	Roots []string `json:"roots"`
}

// Documents is the directory that has a file for each document of one category.
type Documents struct {
	Roots     []string `json:"roots"`
	Extension string   `json:"extension"`
	Fields    []string `json:"fields"`
}

// Providers is how the plugin reads and changes the model and the providers of its CLI.
type Providers struct {
	Read       string   `json:"read"`
	Edit       string   `json:"edit"`
	Operations []string `json:"operations"`
	// ListKeptBy is agents.ListKeptByCLI unless the plugin says otherwise.
	ListKeptBy string `json:"listKeptBy"`
	// Lithe does not use these yet.
	EditsHeaders bool     `json:"editsHeaders"`
	Probe        string   `json:"probe"`
	Probes       []string `json:"probes"`
}

// Read reads the declaration of a plugin. A refusal is a *Failure.
func Read(id string, data []byte) (*Plugin, error) {
	plugin := Plugin{ID: id}
	declared := struct {
		*Plugin
		Agents []jsontext.Value `json:"agents"`
	}{Plugin: &plugin}
	if err := json.Unmarshal(data, &declared); err != nil {
		return nil, refuse(id, err.Error())
	}
	if plugin.CLI != nil && plugin.CLI.Version != 1 {
		return nil, refuse(id, "cli.version")
	}
	for at, data := range declared.Agents {
		field := "agents[" + strconv.Itoa(at) + "]"
		var agent Declaration
		if err := json.Unmarshal(data, &agent, json.RejectUnknownMembers(true)); err != nil {
			return nil, refuse(id, field+": "+err.Error())
		}
		if plugin.CLI != nil {
			if broken := agent.runByPlugin(); broken != "" {
				return nil, refuse(id, field+"."+broken)
			}
		}
		if broken := agent.broken(); broken != "" {
			return nil, refuse(id, field+"."+broken)
		}
		if of := agent.Configuration; of != nil && of.Providers != nil {
			of.Providers.ListKeptBy = cmp.Or(of.Providers.ListKeptBy, agents.ListKeptByCLI)
		}
		plugin.Agents = append(plugin.Agents, agent)
	}
	switch {
	case len(plugin.Agents) > maxAgents, repeats(plugin.Agents, func(a Declaration) string { return a.ID }),
		plugin.CLI != nil && repeats(plugin.Agents, func(a Declaration) string { return a.Tool }):
		return nil, refuse(id, "agents")
	}
	return &plugin, nil
}

func refuse(id, broken string) error {
	return &Failure{Code: invalidDeclaration, Message: "The declaration of " + id + " is not valid: " + broken}
}

// LeaseFunction is the function of a plugin that runs its CLI itself. The process Lithe starts then only
// lasts as long as the session, so what the plugin says about its arguments is not used.
const LeaseFunction = "agentAdapter.lease"

// runByPlugin makes an agent one whose CLI the plugin runs. It has nothing for Lithe to run.
func (d *Declaration) runByPlugin() string {
	switch {
	case d.Native == nil:
		return "native"
	case d.Terminal != nil:
		return "terminal"
	case d.Update != nil:
		return "update"
	case d.Install != nil:
		return "install"
	case d.LatestVersion != nil:
		return "latestVersion"
	}
	d.Native = &Native{Function: LeaseFunction}
	return ""
}

// broken is the first field that breaks a rule of the contract, "" for none.
func (d *Declaration) broken() string {
	switch {
	case !idPattern.MatchString(d.ID):
		return "id"
	case !validText(d.DisplayName, maxName):
		return "displayName"
	case len(d.Tool) > maxTool || !toolPattern.MatchString(d.Tool):
		return "tool"
	case d.Native == nil && d.ACP == nil && d.Terminal == nil:
		return "native"
	case d.Native != nil && !validFunction(d.Native.Function):
		return "native.function"
	case d.Native != nil && d.Native.TimeoutMilliseconds != 0 && (d.Native.TimeoutMilliseconds < minTimeout || d.Native.TimeoutMilliseconds > maxTimeout):
		return "native.timeoutMilliseconds"
	case d.Native != nil && !chosen(d.Native.ImageTypes, imageTypes):
		return "native.imageTypes"
	case d.ACP != nil && !validArguments(d.ACP.Arguments):
		return "acp.arguments"
	case d.Terminal != nil && !validArguments(d.Terminal.Arguments):
		return "terminal.arguments"
	case d.Terminal != nil && d.Terminal.ResumeArguments != nil && !validResume(d.Terminal.ResumeArguments):
		return "terminal.resumeArguments"
	case d.Update != nil && (len(d.Update.Arguments) == 0 || !validArguments(d.Update.Arguments)):
		return "update.arguments"
	case d.LatestVersion != nil && !validFunction(d.LatestVersion.Function):
		return "latestVersion.function"
	case d.Install != nil && !ValidPageURL(d.Install.URL):
		return "install.url"
	case len(d.Sources) > maxSources || repeats(d.Sources, func(s Source) string { return s.ID }):
		return "sessionSources"
	case !optionalFunction(d.Usage.RateLimits):
		return "usage.rateLimits"
	case !optionalFunction(d.Usage.ExchangeRates):
		return "usage.exchangeRates"
	}
	for at := range d.Sources {
		if broken := d.Sources[at].broken(); broken != "" {
			return "sessionSources[" + strconv.Itoa(at) + "]." + broken
		}
	}
	if d.Configuration != nil {
		if broken := d.Configuration.broken(); broken != "" {
			return "configuration." + broken
		}
	}
	return ""
}

func (s *Source) broken() string {
	switch {
	case !idPattern.MatchString(s.ID):
		return "id"
	case s.ParserVersion != 0 && (s.ParserVersion < 1 || s.ParserVersion > math.MaxUint32 || s.ParserVersion != math.Trunc(s.ParserVersion)):
		return "parserVersion"
	case !validRoots(s.Roots, false):
		return "roots"
	case len(s.Include) == 0 || len(s.Include) > maxIncludes || slices.ContainsFunc(s.Include, func(pattern string) bool {
		return pattern == "" || pattern[0] == '/' || strings.ContainsAny(pattern, "\\\x00") || slices.Contains(strings.Split(pattern, "/"), "..")
	}):
		return "include"
	case s.Format != "jsonLines":
		return "format"
	case !optionalFunction(s.Convert):
		return "convert"
	case s.Paged && s.Convert == "":
		return "paged"
	case !validFunction(s.Scan):
		return "scan"
	case !validFunction(s.Read):
		return "read"
	}
	return ""
}

// documents is the directory of a category, nil for one the agent does not have.
func (c *Configuration) documents(category string) *Documents {
	switch category {
	case agents.CategorySubagents:
		return c.Subagents
	case agents.CategoryCommands:
		return c.Commands
	}
	return c.Rules
}

func (c *Configuration) broken() string {
	noDocuments := c.Subagents == nil && c.Commands == nil && c.Rules == nil
	switch {
	case c.Instructions != nil && !validRoots(c.Instructions.Roots, true):
		return "instructions.roots"
	case c.Skills != nil && !validRoots(c.Skills.Roots, true):
		return "skills.roots"
	case c.Instructions == nil && c.Skills == nil && len(c.Files) == 0 && noDocuments, len(c.Files) > maxFiles,
		repeats(c.Files, func(f ConfigurationFile) string { return f.ID }),
		slices.ContainsFunc(c.Files, func(f ConfigurationFile) bool { return !idPattern.MatchString(f.ID) || !validRoots(f.Roots, true) }):
		return "files"
	// What the plugin reads are the files and the documents, and it can only change what it reads.
	case !optionalFunction(c.Read), c.Read == "" && len(c.Files) > 0 && c.Providers == nil, c.Read != "" && len(c.Files) == 0 && noDocuments:
		return "read"
	case !optionalFunction(c.Edit), c.Edit != "" && c.Read == "":
		return "edit"
	case c.MCPServers != nil && (c.Read == "" || c.MCPServers.Transports != nil && len(c.MCPServers.Transports) == 0 ||
		!chosen(c.MCPServers.Transports, Transports) || !chosen(c.MCPServers.Fields, serverFields)):
		return "mcpServers"
	case c.Hooks != nil && (c.Read == "" || !validHooks(c.Hooks)):
		return "hooks"
	}
	for _, category := range agents.DocumentCategories {
		if d := c.documents(category); d != nil && (c.Read == "" || !validRoots(d.Roots, true) || len(d.Extension) > maxExtension ||
			!extensionPattern.MatchString(d.Extension) || !chosen(d.Fields, DocumentFields[category])) {
			return category
		}
	}
	if c.Providers != nil {
		if broken := c.Providers.broken(); broken != "" || len(c.Files) == 0 {
			return "providers." + cmp.Or(broken, "read")
		}
	}
	return ""
}

func (p *Providers) broken() string {
	adds, updates := slices.Contains(p.Operations, agents.ProviderOpAdd), slices.Contains(p.Operations, agents.ProviderOpUpdate)
	switch {
	case !validFunction(p.Read):
		return "read"
	case !optionalFunction(p.Edit), p.Edit == "" && len(p.Operations) > 0:
		return "edit"
	case p.Edit != "" && len(p.Operations) == 0, !chosen(p.Operations, operations),
		// Lithe adds a provider before it gives it its models.
		slices.Contains(p.Operations, agents.ProviderOpSetProviderModels) && !adds:
		return "operations"
	case !optionalFunction(p.Probe), p.Probe == "" && len(p.Probes) > 0:
		return "probe"
	case p.Probe != "" && len(p.Probes) == 0, !chosen(p.Probes, probes):
		return "probes"
	case p.ListKeptBy != "" && p.ListKeptBy != agents.ListKeptByCLI && p.ListKeptBy != agents.ListKeptByLithe:
		return "listKeptBy"
	// Lithe keeps no value of a header, so it could not give them back to a CLI.
	case p.EditsHeaders && (!adds && !updates || p.ListKeptBy == agents.ListKeptByLithe):
		return "editsHeaders"
	}
	return ""
}

// validHooks says the hooks of the CLI can be read back: no two events or matchers have one name.
func validHooks(hooks *agents.HookSupport) bool {
	events := map[string]bool{}
	for name, event := range hooks.Events {
		at := slices.IndexFunc(PortableEvents, func(known agents.PortableHookEvent) bool { return known.Event == name })
		if at < 0 || events[event.Event] || !cliEventPattern.MatchString(event.Event) {
			return false
		}
		events[event.Event] = true
		matchers := map[string]bool{}
		for name, matcher := range event.Matchers {
			if !slices.Contains(PortableEvents[at].Matchers, name) || matchers[matcher] || !validText(matcher, maxHookMatcher) {
				return false
			}
			matchers[matcher] = true
		}
	}
	return len(events) > 0
}

// validText says text is one line without spaces around it.
func validText(text string, limit int) bool {
	return text != "" && strings.TrimSpace(text) == text && utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, unicode.IsControl)
}

func validFunction(id string) bool { return len(id) <= maxFunction && functionPattern.MatchString(id) }

func optionalFunction(id string) bool { return id == "" || validFunction(id) }

func validArguments(arguments []string) bool {
	return len(arguments) <= maxArguments && !slices.ContainsFunc(arguments, func(argument string) bool {
		return len(argument) > maxArgument || strings.ContainsRune(argument, 0)
	})
}

// validResume says the arguments have the session and nothing else to put in.
func validResume(arguments []string) bool {
	return validArguments(arguments) &&
		slices.ContainsFunc(arguments, func(argument string) bool { return strings.Contains(argument, sessionPlaceholder) }) &&
		!slices.ContainsFunc(arguments, func(argument string) bool {
			return strings.Contains(strings.ReplaceAll(argument, sessionPlaceholder, ""), "${")
		})
}

// splitRoot is the variable of a root, "" for the home directory, and the names below it.
func splitRoot(root string) (variable string, below []string, ok bool) {
	parts := rootPattern.FindStringSubmatch(root)
	if parts == nil {
		return "", nil, false
	}
	below = slices.DeleteFunc(strings.Split(parts[2], "/"), func(name string) bool { return name == "" })
	return parts[1], below, !slices.Contains(below, ".") && !slices.Contains(below, "..")
}

// validRoots says roots can be resolved, when named to something below the directory of the variable.
func validRoots(roots []string, named bool) bool {
	return len(roots) > 0 && len(roots) <= maxRoots && !slices.ContainsFunc(roots, func(root string) bool {
		_, below, ok := splitRoot(root)
		return !ok || named && len(below) == 0
	})
}

// chosen says values are some of known, each once.
func chosen(values, known []string) bool {
	return !repeats(values, func(value string) string { return value }) &&
		!slices.ContainsFunc(values, func(value string) bool { return !slices.Contains(known, value) })
}

func repeats[T any](items []T, name func(T) string) bool {
	seen := map[string]bool{}
	for _, item := range items {
		if seen[name(item)] {
			return true
		}
		seen[name(item)] = true
	}
	return false
}

// ValidPageURL says the user can be sent to page: https, with a host and without credentials.
func ValidPageURL(page string) bool {
	rest, secure := strings.CutPrefix(page, "https://")
	if !secure || len(page) > maxPageURL || strings.ContainsFunc(page, func(r rune) bool { return r == '#' || unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return false
	}
	authority := rest
	if end := strings.IndexAny(rest, "/?"); end >= 0 {
		authority = rest[:end]
	}
	host, _, _ := strings.Cut(authority, ":")
	if v6, bracketed := strings.CutPrefix(authority, "["); bracketed {
		host, _, _ = strings.Cut(v6, "]")
	}
	return host != "" && !strings.Contains(authority, "@")
}

// catalogAgent is the agent as the windows show it.
func (p *Plugin) catalogAgent(d *Declaration) agents.CatalogAgent {
	agent := agents.CatalogAgent{
		PluginID: p.ID, AgentID: d.ID, DisplayName: d.DisplayName, Tool: d.Tool,
		ReadsSessions: len(d.Sources) > 0, ChecksLatestVersion: d.LatestVersion != nil,
		MayRun:               p.may(agents.PermissionRun) && (d.Native == nil || p.may(agents.PermissionNative)),
		MayReadSessions:      p.may(agents.PermissionReadSessions),
		SessionRootVariables: d.variables(),
	}
	if d.Native != nil {
		agent.Modes = append(agent.Modes, "native")
	}
	if d.ACP != nil {
		agent.Modes = append(agent.Modes, "acp")
	}
	if len(agent.Modes) > 0 {
		agent.Forms = append(agent.Forms, "conversation")
	}
	if d.Terminal != nil {
		agent.Forms, agent.TerminalArguments = append(agent.Forms, "terminal"), d.Terminal.Arguments
	}
	if d.Update != nil {
		agent.Update = &agents.Update{Arguments: d.Update.Arguments}
	}
	if d.Install != nil {
		agent.Install = &agents.Install{URL: d.Install.URL}
	}
	if d.Usage != (Usage{}) {
		agent.Usage = &agents.UsageFeatures{
			RateLimits: d.Usage.RateLimits != "", ExchangeRates: d.Usage.ExchangeRates != "",
			CustomPrices: d.Usage.CustomPrices, RateLimitAlerts: d.Usage.RateLimitAlerts,
		}
	}
	return agent
}

func (p *Plugin) may(permission string) bool { return slices.Contains(p.Permissions, permission) }

// variables are the names of the environment variables that the roots of an agent start with, sorted.
func (d *Declaration) variables() []string {
	var roots []string
	for _, source := range d.Sources {
		roots = append(roots, source.Roots...)
	}
	if c := d.Configuration; c != nil {
		for _, place := range []*Roots{c.Instructions, c.Skills} {
			if place != nil {
				roots = append(roots, place.Roots...)
			}
		}
		for _, file := range c.Files {
			roots = append(roots, file.Roots...)
		}
		for _, category := range agents.DocumentCategories {
			if documents := c.documents(category); documents != nil {
				roots = append(roots, documents.Roots...)
			}
		}
	}
	var names []string
	for _, root := range roots {
		if name, _, _ := splitRoot(root); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
