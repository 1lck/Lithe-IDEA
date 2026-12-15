package agents

import "context"

// The operations of agentProviders.apply. A plugin lists the ones its agent supports in
// ProvidersAgent.Operations; Core refuses any other.
const (
	ProviderOpAdd        = "addProvider"
	ProviderOpUpdate     = "updateProvider"
	ProviderOpRemove     = "removeProvider"
	ProviderOpSetEnabled = "setProviderEnabled"
	ProviderOpSetModel   = "setModel"
	ProviderOpSetCurrent = "setProvider"
	ProviderOpSetProfile = "setProfile"
	// ProviderOpSetEffort and ProviderOpSetSpeed set the reasoning effort and the speed the CLI
	// uses; a plugin lists them only when its agent has them. ProviderOpSetModelMenu is the change
	// Core makes to have the CLI's own model menu follow the shown models: a host never sends it,
	// and its being listed says the agent's menu follows the switches of ShowModels.
	ProviderOpSetEffort         = "setEffort"
	ProviderOpSetSpeed          = "setSpeed"
	ProviderOpSetModelMenu      = "setModelMenu"
	ProviderOpSetProviderModels = "setProviderModels"
	ProviderOpSetSetting        = "setSetting"
)

// Who keeps an agent's list of providers.
const (
	ListKeptByCLI   = "cli"
	ListKeptByLithe = "lithe"
)

// The layers a configured value comes from. A layer a host does not know is shown as no source,
// never refused.
const (
	LayerUser        = "user"
	LayerProfile     = "profile"
	LayerDefault     = "default"
	LayerEnvironment = "environment"
)

// ProvidersView is agentProviders.read's answer: one entry per agent that declares providers, in
// catalog order.
type ProvidersView struct {
	Agents []ProvidersAgent `json:"agents"`
}

// ProvidersAgent is what an agent's plugin reported of the model, the providers, the profiles and
// the account its CLI uses. Without MayConfigure the user has not granted agents.configuration
// and only the fields up to Operations are filled in; ReadError is the code of a read that failed,
// in place of everything after Files. No field holds a secret: a key, a header or a query
// parameter is named, never given.
type ProvidersAgent struct {
	Agent        string   `json:"agent"`
	PluginID     string   `json:"pluginID"`
	AgentID      string   `json:"agentID"`
	DisplayName  string   `json:"displayName"`
	MayConfigure bool     `json:"mayConfigure"`
	Operations   []string `json:"operations"`
	// ListKeptBy says who keeps the list of providers: ListKeptByCLI when the CLI's configuration
	// holds them all, ListKeptByLithe when it holds one custom endpoint in effect and Lithe keeps
	// the list.
	ListKeptBy string `json:"listKeptBy,omitempty"`
	// EditsHeaders says the plugin saves a provider's request headers, so a change may carry them.
	// Probes are the requests the plugin makes to a provider when the user asks: ProbeFetchModels,
	// ProbeTestConnection. Both are the manifest's, there without MayConfigure too.
	EditsHeaders bool     `json:"editsHeaders,omitempty"`
	Probes       []string `json:"probes,omitempty"`
	// Files are the declared configuration files Core resolved.
	Files      []ProviderFile   `json:"files,omitempty"`
	CLIVersion string           `json:"cliVersion,omitempty"`
	Model      *CurrentModel    `json:"model,omitempty"`
	Provider   *CurrentProvider `json:"provider,omitempty"`
	Providers  []ModelProvider  `json:"providers,omitempty"`
	// Presets are the providers the plugin knows its CLI can reach, offered when the user adds
	// one; empty when the plugin lists none, and then the host has none of its own.
	Presets          []ProviderPreset  `json:"presets,omitempty"`
	Settings         []AgentSetting    `json:"settings,omitempty"`
	Profiles         []ProviderProfile `json:"profiles,omitempty"`
	Profile          *CurrentProfile   `json:"profile,omitempty"`
	Account          *ProviderAccount  `json:"account,omitempty"`
	EnvironmentNames []string          `json:"environmentNames,omitempty"`
	Targets          *ProviderTargets  `json:"targets,omitempty"`
	// Models are the models the agent's plugin lists, each with whether Lithe's pickers show it;
	// empty when the plugin lists none, and then the host has no list of its own to offer.
	// Efforts and Speeds are the reasoning efforts and speeds the CLI offers, Effort and Speed the
	// ones in use, ModelMenu the models in the CLI's own menu when the plugin reports one.
	// ActiveGlobalModels are the models of Lithe's global provider list activated for this agent,
	// as "<providerId>/<modelId>" in activation order; only these join the agent's model list.
	Models             []ListedModel `json:"models,omitempty"`
	ActiveGlobalModels []string      `json:"activeGlobalModels,omitempty"`
	// GlobalEntries maps renamed global IDs to the IDs retained by this agent.
	GlobalEntries     map[string]string `json:"globalEntries,omitempty"`
	HideBuiltinModels bool              `json:"hideBuiltinModels,omitempty"`
	Efforts           []ModelOption     `json:"efforts,omitempty"`
	Speeds            []ModelOption     `json:"speeds,omitempty"`
	Effort            *CurrentOption    `json:"effort,omitempty"`
	Speed             *CurrentOption    `json:"speed,omitempty"`
	ModelMenu         []string          `json:"modelMenu,omitempty"`
	// Backup is set when Lithe changed any file of the agent's configuration, through the providers
	// or the library, and Core keeps them as they were; it is the one agentLibrary.read gives the
	// same agent.
	Backup    *ConfigBackup `json:"backup,omitempty"`
	ReadError string        `json:"readError,omitempty"`
}

// KeptByLithe says Lithe keeps the agent's list of providers: a provider then carries its model,
// and an added one needs its endpoint.
func (a ProvidersAgent) KeptByLithe() bool { return a.ListKeptBy == ListKeptByLithe }

// Supports says the agent's plugin declares the operation op.
func (a ProvidersAgent) Supports(op string) bool {
	for _, declared := range a.Operations {
		if declared == op {
			return true
		}
	}
	return false
}

// CanProbe says the agent's plugin declares the probe probe.
func (a ProvidersAgent) CanProbe(probe string) bool {
	for _, declared := range a.Probes {
		if declared == probe {
			return true
		}
	}
	return false
}

// ListedModel is a model the agent's plugin lists. Efforts and Speeds are the IDs of the efforts and
// speeds the model takes, DefaultEffort and DefaultSpeed the ones it starts with; a model that lists
// none of a kind takes none. ContextWindow is in tokens, zero when the plugin did not say. Shown is
// whether Lithe's pickers show the model: a hidden one is only hidden there, the agent can still use
// it.
type ListedModel struct {
	ID            string   `json:"id"`
	Name          string   `json:"name,omitempty"`
	Provider      string   `json:"provider,omitempty"`
	Efforts       []string `json:"efforts,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	Speeds        []string `json:"speeds,omitempty"`
	DefaultSpeed  string   `json:"defaultSpeed,omitempty"`
	ContextWindow int64    `json:"contextWindow,omitempty"`
	Description   string   `json:"description,omitempty"`
	Shown         bool     `json:"shown"`
}

// ModelOption is a reasoning effort or a speed the CLI offers; Name is the plugin's label, the ID
// when it left it out.
type ModelOption struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// CurrentOption is the effort or the speed in use, and where it comes from. A source of the default
// layer follows the model.
type CurrentOption struct {
	ID     string       `json:"id"`
	Source *ValueSource `json:"source,omitempty"`
}

// ProviderFile is a declared configuration file: its ID, its path and whether it exists.
type ProviderFile struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

// ValueSource says where a configured value comes from: Layer is user, profile, default or
// environment; Path is the file it is in, Variable the environment variable of the environment
// layer, Profile the profile of the profile layer.
type ValueSource struct {
	Layer    string `json:"layer"`
	File     string `json:"file,omitempty"`
	Path     string `json:"path,omitempty"`
	Variable string `json:"variable,omitempty"`
	Profile  string `json:"profile,omitempty"`
}

// CurrentModel is the model the CLI uses.
type CurrentModel struct {
	ID     string       `json:"id"`
	Source *ValueSource `json:"source,omitempty"`
}

// CurrentProvider is the provider the CLI uses; Core fills Name from the providers when the
// plugin left it out.
type CurrentProvider struct {
	ID     string       `json:"id"`
	Name   string       `json:"name,omitempty"`
	Source *ValueSource `json:"source,omitempty"`
}

// CurrentProfile is the profile the CLI uses.
type CurrentProfile struct {
	Name   string       `json:"name"`
	Source *ValueSource `json:"source,omitempty"`
}

// The origins of a provider: in the CLI's configuration, or only in the list Lithe keeps, saved
// and not in effect.
const (
	OriginConfiguration = "configuration"
	OriginLithe         = "lithe"
)

// ModelProvider is a provider configured in the CLI or kept by Lithe. KeyVariable is the
// environment variable its key is read from; KeySet says a key is set, never what it is;
// HeaderNames and QueryParameterNames are names only. Headers is there when the plugin reports,
// for each request header, whether the configuration holds a value for it; HeaderNames then
// lists the same names. Enabled is nil when the CLI has no on/off
// switch; a BuiltIn provider is shown and never changed. Saved says it is in the list Lithe keeps,
// Origin where it is (OriginLithe: only in that list), Model the model kept with it.
type ModelProvider struct {
	ID                  string           `json:"id"`
	Name                string           `json:"name"`
	BaseURL             string           `json:"baseUrl,omitempty"`
	Protocol            string           `json:"protocol,omitempty"`
	KeyVariable         string           `json:"keyVariable,omitempty"`
	KeySet              bool             `json:"keySet"`
	HeaderNames         []string         `json:"headerNames,omitempty"`
	Headers             []ProviderHeader `json:"headers,omitempty"`
	QueryParameterNames []string         `json:"queryParameterNames,omitempty"`
	Enabled             *bool            `json:"enabled,omitempty"`
	BuiltIn             bool             `json:"builtIn"`
	Saved               bool             `json:"saved"`
	Origin              string           `json:"origin,omitempty"`
	Model               string           `json:"model,omitempty"`
	Source              *ValueSource     `json:"source,omitempty"`
}

// ProviderHeader is a request header of a provider, never its value: ValueSet says the
// configuration holds one, Variable names the environment variable the CLI reads it from.
type ProviderHeader struct {
	Name     string `json:"name"`
	ValueSet bool   `json:"valueSet,omitempty"`
	Variable string `json:"variable,omitempty"`
}

// The kinds of a provider preset: the models' own maker, a service that resells the models of
// many makers, a server on the user's machine. A kind a host does not know is shown as none.
const (
	PresetVendor = "vendor"
	PresetRelay  = "relay"
	PresetLocal  = "local"
)

// ProviderPreset is a provider the plugin knows its CLI can reach, for the user to add. A preset
// without BaseURL is reached at the user's own address. KeyOptional marks a provider that takes
// no key or an optional one; HeaderNames are optional request headers whose values the user
// types; KeysURL is the page where the user makes a key, opened only on the user's click.
type ProviderPreset struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	BaseURL     string   `json:"baseUrl,omitempty"`
	Protocol    string   `json:"protocol,omitempty"`
	Wire        string   `json:"wire,omitempty"`
	Model       string   `json:"model,omitempty"`
	KeyVariable string   `json:"keyVariable,omitempty"`
	KeyOptional bool     `json:"keyOptional,omitempty"`
	HeaderNames []string `json:"headerNames,omitempty"`
	KeysURL     string   `json:"keysUrl,omitempty"`
}

// AgentSettingKind identifies the control kind of a plugin-declared agent-specific setting.
const (
	AgentSettingToggle = "toggle"
	AgentSettingSelect = "select"
	AgentSettingText   = "text"
)

// AgentSetting is one agent-specific setting declared by an agent's plugin in litheAgentProviders.
// Never carries secrets.
type AgentSetting struct {
	ID          string        `json:"id"`
	Label       string        `json:"label"`
	Description string        `json:"description,omitempty"`
	Kind        string        `json:"kind"`
	Value       string        `json:"value,omitempty"`
	Options     []ModelOption `json:"options,omitempty"`
	Source      *ValueSource  `json:"source,omitempty"`
	Editable    *bool         `json:"editable,omitempty"`
}

// IsEditable reports whether the setting accepts edits (default true when omitted).
func (s AgentSetting) IsEditable() bool {
	return s.Editable == nil || *s.Editable
}

// ProviderProfile is a profile of the CLI: a named model and provider.
type ProviderProfile struct {
	Name     string       `json:"name"`
	Model    string       `json:"model,omitempty"`
	Provider string       `json:"provider,omitempty"`
	Source   *ValueSource `json:"source,omitempty"`
}

// ProviderAccount is who is signed in, as one label the plugin chose.
type ProviderAccount struct {
	Label string `json:"label"`
}

// ProviderTargets names the declared file each kind of change goes to; a kind without one cannot
// be changed.
type ProviderTargets struct {
	Providers string `json:"providers,omitempty"`
	Model     string `json:"model,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Profile   string `json:"profile,omitempty"`
	// ModelMenu is the file the CLI's own model menu is in, for an agent whose plugin lists
	// setModelMenu.
	ModelMenu string `json:"modelMenu,omitempty"`
	Settings  string `json:"settings,omitempty"`
}

// ProviderChange is one change of agentProviders.apply, by Op: Provider for addProvider and
// updateProvider, ID for removeProvider, setProviderEnabled and setProvider, Enabled for
// setProviderEnabled, Model for setModel and Name for setProfile. Effort and Speed are the
// reasoning effort and speed of setEffort and setSpeed, and the ones a setModel sets with the
// model, for an agent that lists both of those operations.
//
// Key is a key the user typed for addProvider or updateProvider. Core keeps it in the system's
// secret store and writes it where the CLI reads it; it is never read back. ClearKey, for
// updateProvider only, removes the key; without Key or ClearKey the key stays as it is, and the
// two are never given together.
//
// Headers, for addProvider and updateProvider of an agent whose plugin saves headers, is the
// provider's whole list of request headers after the change: nil keeps them all, an empty list
// removes them all. Like the key, a header's value is never read back.
//
// Value, for setSetting, is the setting's new text. It is a pointer so that an emptied text setting
// still sends "value":"" — Core takes the field as required for that change and refuses a change
// without it — while the changes that set no text leave it out.
type ProviderChange struct {
	Op       string         `json:"op"`
	Provider *ProviderInput `json:"provider,omitempty"`
	Key      string         `json:"key,omitempty"`
	ClearKey bool           `json:"clearKey,omitempty"`
	Headers  *[]HeaderInput `json:"headers,omitempty"`
	ID       string         `json:"id,omitempty"`
	Enabled  *bool          `json:"enabled,omitempty"`
	Model    string         `json:"model,omitempty"`
	// ProviderID on setModel asks Core to stage both changes together.
	ProviderID string  `json:"providerId,omitempty"`
	Name       string  `json:"name,omitempty"`
	Effort     string  `json:"effort,omitempty"`
	Speed      string  `json:"speed,omitempty"`
	Value      *string `json:"value,omitempty"`
}

// String names the change without its key, so that a key never reaches a log through %v.
func (c ProviderChange) String() string {
	if c.Provider != nil {
		return c.Op + " " + c.Provider.ID
	}
	return c.Op + " " + c.ID
}

// GoString is String, for %#v.
func (c ProviderChange) GoString() string { return c.String() }

// HeaderInput is a request header as a change or a probe gives it: with Value the header takes
// it, without it keeps the value the provider has for that name, ASCII case ignored.
type HeaderInput struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

// String names the header without its value, so that a value never reaches a log through %v.
func (h HeaderInput) String() string { return h.Name }

// GoString is String, for %#v.
func (h HeaderInput) GoString() string { return h.Name }

// ProviderInput is a provider as a change gives it; the plugin keeps the query parameters, and
// the headers when the change gives none, as they are. KeyVariable is the environment variable the CLI reads a key from, a
// name and never a value. Model is the model kept with the provider, only for an agent whose list
// Lithe keeps.
type ProviderInput struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	BaseURL     string `json:"baseUrl,omitempty"`
	Protocol    string `json:"protocol,omitempty"`
	KeyVariable string `json:"keyVariable,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
	Model       string `json:"model,omitempty"`
}

// ConfigBackup says Lithe changed an agent's files and Core keeps them as they were before: the
// configuration files the providers and the library's MCP servers and hooks change, and the
// instruction file the library writes. RestoreConfiguration puts them all back. SavedAtMs is when
// Core saved the oldest of them, in Unix milliseconds; ModifiedSince says a backed-up file changed
// again after Lithe wrote it. The host never sees what the backup holds: Core keeps it in its
// platform data directory.
type ConfigBackup struct {
	CanSkipUnresolved bool  `json:"canSkipUnresolved,omitempty"`
	SavedAtMs         int64 `json:"savedAtMs"`
	ModifiedSince     bool  `json:"modifiedSince"`
}

// ReadProviders reads the model, providers, profiles and account of every agent that declares
// providers. It writes nothing.
func (c *Client) ReadProviders(ctx context.Context) (ProvidersView, error) {
	var out ProvidersView
	err := c.core.Execute(ctx, "agentProviders.read", map[string]any{}, &out)
	return out, err
}

// ProvidersApplied is agentProviders.apply's answer: whether the agent's file changed and, for a
// change of the model, the effort and the speed Core changed along with it.
type ProvidersApplied struct {
	Changed  bool               `json:"changed"`
	Replaced *ProvidersReplaced `json:"replaced,omitempty"`
}

// ProvidersReplaced are the values a change of the model changed too: the effort or the speed in
// use, which the new model does not take, became the new model's default. A kind Core left alone
// is nil.
type ProvidersReplaced struct {
	Effort *OptionReplaced `json:"effort,omitempty"`
	Speed  *OptionReplaced `json:"speed,omitempty"`
}

// OptionReplaced is one value Core replaced, by ID: the one in use and the new model's default.
type OptionReplaced struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ApplyProviders makes one change the user chose to one agent's providers, model or profile. Core
// backs up the configuration as it was before Lithe first changes it. A change of the model sends
// the model alone: Core gives it the new model's default effort and speed where the ones in use are
// not among those the new model takes, and says so in the answer.
func (c *Client) ApplyProviders(ctx context.Context, agent string, change ProviderChange) (ProvidersApplied, error) {
	var out ProvidersApplied
	err := c.core.Execute(ctx, "agentProviders.apply", map[string]any{"agent": agent, "change": change}, &out)
	return out, err
}

// The probes of a provider: the requests an agent's plugin makes to it over the network when the
// user asks.
const (
	ProbeFetchModels    = "fetchModels"
	ProbeTestConnection = "testConnection"
)

// The categories of a probe's result the host has a message of its own for. A category a host
// does not know is shown by its name.
const (
	ProbeOK               = "ok"
	ProbeUnauthorized     = "unauthorized"
	ProbeNotFound         = "notFound"
	ProbeRateLimited      = "rateLimited"
	ProbeRequestRejected  = "requestRejected"
	ProbeServerError      = "serverError"
	ProbeRedirected       = "redirected"
	ProbeInvalidResponse  = "invalidResponse"
	ProbeResponseTooLarge = "responseTooLarge"
	ProbeTimeout          = "timeout"
	ProbeDNSFailed        = "dnsFailed"
	ProbeConnectFailed    = "connectFailed"
	ProbeTLSFailed        = "tlsFailed"
	ProbeNoKey            = "noKey"
	ProbeUnsupported      = "unsupported"
)

// ProviderProbe is the provider a probe reaches. Provider names one the agent has by its ID, with
// the fields the user changed, or one the user is adding by its fields; Core fills a field left
// out from the provider the agent has. Key is a key the user typed and Headers the headers of
// this request, as a change gives them: without them the plugin uses the provider's own. Neither
// is saved, and neither is read back.
type ProviderProbe struct {
	Provider ProbeProvider
	Key      string
	Headers  *[]HeaderInput
}

// String names the probe's provider without its key or headers.
func (p ProviderProbe) String() string { return p.Provider.ID }

// GoString is String, for %#v.
func (p ProviderProbe) GoString() string { return p.String() }

// ProbeProvider is the provider of a probe; Model is the model a connection test asks for.
type ProbeProvider struct {
	ID          string `json:"id,omitempty"`
	BaseURL     string `json:"baseUrl,omitempty"`
	Protocol    string `json:"protocol,omitempty"`
	KeyVariable string `json:"keyVariable,omitempty"`
	Model       string `json:"model,omitempty"`
}

// ProbeResult is how a probe went. A failed connection is a result, not an error. It carries no
// text of the provider's: Status is the HTTP status when there was an answer, Code the
// provider's own error code, DurationMs the time from the request to the answer or the failure,
// zero when nothing was sent, and Model the model a connection test asked for.
type ProbeResult struct {
	Category   string `json:"category"`
	Status     int    `json:"status,omitempty"`
	Code       string `json:"code,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Model      string `json:"model,omitempty"`
}

// ProbedModel is a model a provider serves, as the provider names it in a request. Core keeps
// none: they are not the agent's listed models.
type ProbedModel struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	ContextWindow int64  `json:"contextWindow,omitempty"`
}

// ProbeAnswer is the answer of a probe: its result and, for a list of models that went well, the
// models.
type ProbeAnswer struct {
	Agent  string        `json:"agent"`
	Result ProbeResult   `json:"result"`
	Models []ProbedModel `json:"models,omitempty"`
}

// FetchProviderModels asks the agent's plugin to list the models a provider serves. Only a
// context carrying the origin of a user action may ask: Core never probes on its own.
func (c *Client) FetchProviderModels(ctx context.Context, agent string, probe ProviderProbe) (ProbeAnswer, error) {
	return c.probeProvider(ctx, "agentProviders.fetchModels", agent, probe)
}

// TestProviderConnection asks the agent's plugin to send a provider the smallest request of its
// protocol, which tests the endpoint, the key and the model. Only a context carrying the origin
// of a user action may ask.
func (c *Client) TestProviderConnection(ctx context.Context, agent string, probe ProviderProbe) (ProbeAnswer, error) {
	return c.probeProvider(ctx, "agentProviders.testConnection", agent, probe)
}

func (c *Client) probeProvider(ctx context.Context, command, agent string, probe ProviderProbe) (ProbeAnswer, error) {
	params := map[string]any{"agent": agent, "provider": probe.Provider}
	if probe.Key != "" {
		params["key"] = probe.Key
	}
	if probe.Headers != nil {
		params["headers"] = *probe.Headers
	}
	var out ProbeAnswer
	err := c.core.Execute(ctx, command, params, &out)
	return out, err
}

// ShowModelsChange describes a per-agent model-visibility update sent to agentProviders.showModels.
// Show/Hide operate on the agent's built-in listed models; HideBuiltin toggles visibility of all
// built-in models for this agent in Lithe's pickers. Global provider models are activated with
// ActivateGlobalModels instead.
type ShowModelsChange struct {
	Show        []string
	Hide        []string
	HideBuiltin *bool
}

// ShowModels shows the listed models show names and hides the ones hide names in Lithe's pickers,
// and reports whether any was not so already. Core keeps the switches, and has the CLI's own menu
// follow them when the agent's plugin can. Core refuses a model the plugin does not list, an ID in
// both lists and a call with neither.
func (c *Client) ShowModels(ctx context.Context, agent string, show, hide []string) (bool, error) {
	return c.ChangeModelVisibility(ctx, agent, ShowModelsChange{Show: show, Hide: hide})
}

// ChangeModelVisibility updates an agent's built-in model visibility switches in Core's
// models.json, independently from other agents.
func (c *Client) ChangeModelVisibility(ctx context.Context, agent string, change ShowModelsChange) (bool, error) {
	params := map[string]any{"agent": agent}
	if len(change.Show) > 0 {
		params["show"] = change.Show
	}
	if len(change.Hide) > 0 {
		params["hide"] = change.Hide
	}
	if change.HideBuiltin != nil {
		params["hideBuiltin"] = *change.HideBuiltin
	}
	var out struct {
		Changed bool `json:"changed"`
	}
	err := c.core.Execute(ctx, "agentProviders.showModels", params, &out)
	return out.Changed, err
}

// ConfigRestored is agentProviders.restore's answer. Unfollowed says the restore put the
// instruction file back and so turned off the agent's following of the library: the agent
// followed it until then, and a later save does not write the block into the restored file again.
type ConfigRestored struct {
	Restored         bool     `json:"restored"`
	RestoredCount    int      `json:"restoredCount"`
	SkippedBackupIDs []string `json:"skippedBackupIds"`
	Unfollowed       bool     `json:"unfollowed"`
}

// RestoreOptions keeps consent to overwrite newer changes separate from support for reporting skips.
type RestoreOptions struct {
	DiscardLaterChanges bool `json:"discardLaterChanges,omitempty"`
	SkipUnresolved      bool `json:"skipUnresolved,omitempty"`
}

// RestoreConfiguration puts back every file Core backed up before Lithe changed the agent's:
// those of the providers and those of the library, for an agent with or without providers. When
// a file changed again since, Core refuses unless discardLaterChanges, and then keeps the current
// content in another backup before it restores. The library's skill links stay as they are. The
// answer says whether the agent stopped following the library's instructions.
func (c *Client) RestoreConfiguration(ctx context.Context, agent string, options RestoreOptions) (ConfigRestored, error) {
	params := struct {
		Agent string `json:"agent"`
		RestoreOptions
	}{agent, options}
	var out ConfigRestored
	err := c.core.Execute(ctx, "agentProviders.restore", params, &out)
	return out, err
}
