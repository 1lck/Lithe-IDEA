package agents

import "encoding/json"

// ConfiguredPlugin is one enabled plugin as agents.configure takes it: its installed manifest
// and the permissions the user granted it.
type ConfiguredPlugin struct {
	Manifest           json.RawMessage `json:"manifest"`
	GrantedPermissions []string        `json:"grantedPermissions"`
}

// Configured is Core's answer to agents.configure.
type Configured struct {
	Agents   []CatalogAgent `json:"agents"`
	Rejected []Rejected     `json:"rejected"`
}

// Rejected is a plugin Core could not load agents from.
type Rejected struct {
	PluginID string `json:"pluginID"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// AgentIcon is the icon a manifest gives an agent: a host icon ID, or package image resources
// (Path, DarkPath) relative to the plugin directory, painted tinted (template) or with its own
// colors (original).
type AgentIcon struct {
	Host     string `json:"host,omitempty"`
	Path     string `json:"path,omitempty"`
	DarkPath string `json:"darkPath,omitempty"`
	Mode     string `json:"mode,omitempty"`
}

// CatalogAgent is one configured agent.
type CatalogAgent struct {
	PluginID      string     `json:"pluginID"`
	AgentID       string     `json:"agentID"`
	DisplayName   string     `json:"displayName"`
	Tool          string     `json:"tool"`
	Icon          *AgentIcon `json:"icon,omitempty"`
	Modes         []string   `json:"modes"`
	Forms         []string   `json:"forms"`
	ReadsSessions bool       `json:"readsSessions"`
	// ChecksLatestVersion says the agent's plugin declares latestVersion, so agents.cliVersions
	// can tell the newest CLI version.
	ChecksLatestVersion bool     `json:"checksLatestVersion"`
	MayRun              bool     `json:"mayRun"`
	MayReadSessions     bool     `json:"mayReadSessions"`
	TerminalArguments   []string `json:"terminalArguments,omitempty"`
	Update              *Update  `json:"update,omitempty"`
	// Install is what the host offers for a CLI it does not find; nil when the plugin offers
	// nothing, so the host can only say the CLI is missing.
	Install *Install `json:"install,omitempty"`
	// SessionRootVariables names the environment variables the agent's session directories
	// read; agentSessions.configure passes their values.
	SessionRootVariables []string `json:"sessionRootVariables,omitempty"`
	// Usage is which usage features the agent's plugin implements; nil when it declares none.
	Usage *UsageFeatures `json:"usage,omitempty"`
}

// UsageFeatures are the usage features an agent's plugin implements: asking the agent's service
// for its rate limits now, exchange rates for the currency costs show in, prices the user sets for
// its models, and alerts on its rate-limit windows. A command for one it leaves out refuses with
// agentUsage.notDeclared.
type UsageFeatures struct {
	RateLimits      bool `json:"rateLimits"`
	ExchangeRates   bool `json:"exchangeRates"`
	CustomPrices    bool `json:"customPrices"`
	RateLimitAlerts bool `json:"rateLimitAlerts"`
}

// Update is how the agent's CLI updates itself: the host runs the tool with these arguments in
// a terminal after the user confirms.
type Update struct {
	Arguments []string `json:"arguments"`
}

// Install is how a missing CLI gets installed: the IDs of the plugin's command installers, in
// declaration order, that provide the agent's tool, and the page that explains installing it.
// Each installer goes through plugins.commandInstallers.requirements and .plan; the page opens in
// the browser.
type Install struct {
	Installers []string `json:"installers"`
	URL        string   `json:"url,omitempty"`
}

// Key is the agent's record key, "<pluginID>/<agentID>".
func (a CatalogAgent) Key() string { return a.PluginID + "/" + a.AgentID }

// HasMode reports whether the agent runs in the given mode ("native" or "acp").
func (a CatalogAgent) HasMode(mode string) bool { return contains(a.Modes, mode) }

// HasForm reports whether the agent offers the given form ("conversation" or "terminal").
func (a CatalogAgent) HasForm(form string) bool { return contains(a.Forms, form) }

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// LiveSession is one session Core runs.
type LiveSession struct {
	Session            string           `json:"session"`
	PluginID           string           `json:"pluginID"`
	AgentID            string           `json:"agentID"`
	ActiveTurn         uint64           `json:"activeTurn,omitempty"`
	AgentSessionID     string           `json:"agentSessionID,omitempty"`
	PendingPermissions []string         `json:"pendingPermissions"`
	Interaction        InteractionState `json:"interaction"`
	ComposerItems      []ComposerItem   `json:"composerItems"`
}

// StartRequest is agents.start's payload.
type StartRequest struct {
	Projection   bool   `json:"projection,omitempty"`
	PreviousView string `json:"previousView,omitempty"`
	PluginID     string `json:"pluginID"`
	AgentID      string `json:"agentID"`
	// Cwd is the absolute directory the CLI starts in.
	Cwd string `json:"cwd"`
	// ToolPath is the CLI the host resolved for the agent's tool.
	ToolPath string `json:"toolPath"`
	RootURI  string `json:"rootURI,omitempty"`
	// Resume is the agent's own session ID to continue.
	Resume           string `json:"resume,omitempty"`
	WorkspaceTrusted bool   `json:"workspaceTrusted"`
	// Environment is the CLI's whole environment.
	Environment map[string]string `json:"environment"`
}

// EventBatch is agents.waitEvents' answer.
type EventBatch struct {
	Inline map[string]struct {
		Revision, Ticket uint64
		At, Dropped      int
		Text             string
		Room             bool
	} `json:"inline,omitempty"`
	Projections map[string]ProjectionBatch `json:"-"`
	Events      []SessionEvent             `json:"events"`
	// Recoveries survive replay eviction until the owning window restores and
	// acknowledges them. Their sequence may precede Next or the current cursor.
	Recoveries []SessionEvent `json:"recoveries,omitempty"`
	// Next is the sequence to pass as after to the next wait.
	Next   uint64 `json:"next"`
	Missed bool   `json:"missed"`
}

// SessionEvent is one event of one session.
type SessionEvent struct {
	Sequence uint64 `json:"sequence"`
	Session  string `json:"session"`
	Event    Event  `json:"event"`
	// Undecoded is why the event's body could not be decoded, nil when it was. Event then holds
	// only the kind, when that could be read.
	Undecoded error `json:"-"`
}

// UnmarshalJSON decodes the event's sequence and session, then its body on its own. A body this
// build cannot decode is kept as Undecoded instead of failing the batch it came in: a failed
// batch is read again from the same cursor on every wait, so one such event would stop the
// events of every conversation of the window for good. The sequence still moves the reader past
// the event.
func (s *SessionEvent) UnmarshalJSON(data []byte) error {
	var envelope struct {
		Sequence uint64          `json:"sequence"`
		Session  string          `json:"session"`
		Event    json.RawMessage `json:"event"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return err
	}
	*s = SessionEvent{Sequence: envelope.Sequence, Session: envelope.Session}
	if len(envelope.Event) == 0 {
		return nil
	}
	if err := json.Unmarshal(envelope.Event, &s.Event); err != nil {
		var named struct {
			Kind string `json:"kind"`
		}
		// The kind names the event in the log; a body that is not an object has none.
		_ = json.Unmarshal(envelope.Event, &named)
		s.Event, s.Undecoded = Event{Kind: named.Kind}, err
	}
	return nil
}

// Event is any event a session reports; Kind says which fields are set. Backends report
// session, message, toolCall, plan, permissionRequested, usage, rateLimits, turnEnded, notice
// and configOptions; Core adds started, turnStarted, permissionDecided, outputLineDropped and
// exited.
type Event struct {
	Kind string `json:"kind"`
	InteractionState
	Input    string       `json:"input,omitempty"`
	Content  *QueuedInput `json:"content,omitempty"`
	Accepted bool         `json:"accepted,omitempty"`
	Request  string       `json:"request,omitempty"`
	Method   string       `json:"method,omitempty"`

	AgentSessionID string `json:"agentSessionID,omitempty"`
	Model          string `json:"model,omitempty"`
	Effort         string `json:"effort,omitempty"`
	AgentVersion   string `json:"agentVersion,omitempty"`

	Turn      uint64 `json:"turn,omitempty"`
	Role      string `json:"role,omitempty"`
	MessageID string `json:"messageID,omitempty"`
	Text      string `json:"text,omitempty"`
	Delta     bool   `json:"delta,omitempty"`

	ToolCallID string `json:"toolCallID,omitempty"`
	Status     string `json:"status,omitempty"`
	ToolKind   string `json:"toolKind,omitempty"`
	Title      string `json:"title,omitempty"`
	// Command is the command line an execute call runs; Title then says what it is for.
	Command   string         `json:"command,omitempty"`
	Locations []ToolLocation `json:"locations,omitempty"`
	Diff      *ToolDiff      `json:"diff,omitempty"`
	Output    string         `json:"output,omitempty"`

	Entries []PlanEntry `json:"entries,omitempty"`

	Permission string             `json:"permission,omitempty"`
	Options    []PermissionOption `json:"options,omitempty"`
	Option     string             `json:"option,omitempty"`

	Tokens        Tokens   `json:"tokens"`
	ContextUsed   uint64   `json:"contextUsed,omitempty"`
	ContextWindow uint64   `json:"contextWindow,omitempty"`
	CostUSD       *float64 `json:"costUsd,omitempty"`

	Windows []RateWindow `json:"windows,omitempty"`
	Plan    string       `json:"plan,omitempty"`

	Reason     string `json:"reason,omitempty"`
	Message    string `json:"message,omitempty"`
	ExitCode   *int   `json:"exitCode,omitempty"`
	StderrTail string `json:"stderrTail,omitempty"`

	Level string `json:"level,omitempty"`
	Code  string `json:"code,omitempty"`

	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
	Items         []ComposerItem `json:"items,omitempty"`

	PluginID string `json:"pluginID,omitempty"`
	AgentID  string `json:"agentID,omitempty"`
	Mode     string `json:"mode,omitempty"`
	Resume   string `json:"resume,omitempty"`
}

// InteractionState is Core's projection of the actions available now. The desktop only
// presents it; queue order, stopping and answer eligibility belong to Core.
type InteractionState struct {
	ActiveTurn uint64            `json:"activeTurn"`
	CanPrompt  bool              `json:"canPrompt"`
	CanSteer   bool              `json:"canSteer"`
	CanQueue   bool              `json:"canQueue"`
	CanStop    bool              `json:"canStop"`
	Stopping   bool              `json:"stopping"`
	Paused     bool              `json:"paused"`
	Queue      []QueuedInput     `json:"queue"`
	Questions  []QuestionRequest `json:"questions"`
	Steering   *QueuedInput      `json:"steering"`
	Answering  []string          `json:"answering"`
}

// QueuedInput is user content Core keeps until dispatch or removal.
type QueuedInput struct {
	ID          string              `json:"id"`
	Text        string              `json:"text"`
	Attachments []InputAttachment   `json:"attachments"`
	References  []ComposerReference `json:"references,omitempty"`
}

type InputAttachment struct {
	Path string `json:"path"`
}

type QuestionRequest struct {
	Turn      uint64     `json:"turn"`
	Request   string     `json:"request"`
	Questions []Question `json:"questions"`
}

type Question struct {
	ID        string           `json:"id"`
	Title     string           `json:"title"`
	Text      string           `json:"text"`
	Options   []QuestionOption `json:"options"`
	Multiple  bool             `json:"multiple"`
	AllowText bool             `json:"allowText"`
}

type QuestionOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type QuestionAnswer struct {
	Question string   `json:"question"`
	Options  []string `json:"options,omitempty"`
	Text     string   `json:"text"`
}

// ConfigOption is a setting of a session the user may change, as its backend last reported it.
// Category is model, thoughtLevel (the reasoning effort, its values from least to most), mode,
// or empty for any other; CurrentValue is one of Options' values.
type ConfigOption struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Description  string        `json:"description,omitempty"`
	Category     string        `json:"category,omitempty"`
	CurrentValue string        `json:"currentValue"`
	Options      []ConfigValue `json:"options"`
}

// ConfigValue is one value a setting offers.
type ConfigValue struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Current is the index of the setting's current value among its values, -1 when it lists none
// such.
func (o ConfigOption) Current() int {
	for i, value := range o.Options {
		if value.Value == o.CurrentValue {
			return i
		}
	}
	return -1
}

// ToolLocation is a file a tool call touches.
type ToolLocation struct {
	Path string `json:"path"`
	Line uint64 `json:"line,omitempty"`
}

// ToolDiff is the change a tool call makes to one file.
type ToolDiff struct {
	Path    string  `json:"path"`
	OldText *string `json:"oldText,omitempty"`
	NewText string  `json:"newText"`
}

// PlanEntry is one step of the agent's plan.
type PlanEntry struct {
	Content string `json:"content"`
	Status  string `json:"status"`
}

// PermissionOption is one answer the backend offers to a permission request.
type PermissionOption struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	OptionKind string `json:"optionKind"`
}

// Tokens counts the tokens of a call or a turn.
type Tokens struct {
	Input        uint64 `json:"input,omitempty"`
	Output       uint64 `json:"output,omitempty"`
	CacheRead    uint64 `json:"cacheRead,omitempty"`
	CacheWrite5m uint64 `json:"cacheWrite5m,omitempty"`
	CacheWrite1h uint64 `json:"cacheWrite1h,omitempty"`
	Reasoning    uint64 `json:"reasoning,omitempty"`
}

// Total is every token counted once.
func (t Tokens) Total() uint64 {
	return t.Input + t.Output + t.CacheRead + t.CacheWrite5m + t.CacheWrite1h + t.Reasoning
}

// RateWindow is the share of one rate-limit window the account has used.
type RateWindow struct {
	ID            string  `json:"id"`
	Label         string  `json:"label,omitempty"`
	UsedPercent   float64 `json:"usedPercent"`
	WindowMinutes uint64  `json:"windowMinutes,omitempty"`
	ResetsAtMs    int64   `json:"resetsAtMs,omitempty"`
	// Alert is the user's alert on the window, nil without one.
	Alert *RateAlert `json:"alert,omitempty"`
}

// RateAlert is an alert on a rate-limit window: its thresholds in percent, ascending, and the
// highest of them the window's share has reached, 0 for none.
type RateAlert struct {
	Thresholds []uint8 `json:"thresholds"`
	Reached    uint8   `json:"reached,omitempty"`
}

// RateHistory is the readings Core kept of one rate-limit window, oldest first.
type RateHistory struct {
	Window        string      `json:"window"`
	Label         string      `json:"label,omitempty"`
	WindowMinutes uint64      `json:"windowMinutes,omitempty"`
	Points        []RatePoint `json:"points"`
}

// RatePoint is one reading of a rate-limit window: when, the share used and when the window resets.
// Within one cycle readings are at least five minutes apart.
type RatePoint struct {
	AtMs        int64   `json:"atMs"`
	UsedPercent float64 `json:"usedPercent"`
	ResetsAtMs  int64   `json:"resetsAtMs,omitempty"`
}

// RecordsConfig is agentSessions.configure's payload.
type RecordsConfig struct {
	// CacheDirectory is an absolute directory under the platform's Caches directory.
	CacheDirectory string `json:"cacheDirectory"`
	UserHome       string `json:"userHome"`
	// Environment holds the values of the catalog's sessionRootVariables.
	Environment map[string]string `json:"environment"`
	PricesFile  string            `json:"pricesFile,omitempty"`
	// DataDirectory is an absolute directory of the platform's application data, never the cache
	// directory, where Core keeps what the user sets for usage (prices, currency, alerts) and the
	// rate-limit history and session archive marks. Core creates it on the first write.
	DataDirectory string `json:"dataDirectory,omitempty"`
}

// RecordsConfigured is agentSessions.configure's answer.
type RecordsConfigured struct {
	PricedModels int    `json:"pricedModels,omitempty"`
	PricesError  string `json:"pricesError,omitempty"`
}

// SyncReport is agentSessions.sync's answer: the counts, and the sources Core listed only in part.
type SyncReport struct {
	FilesListed    int   `json:"filesListed"`
	FilesUnchanged int   `json:"filesUnchanged"`
	FilesRead      int   `json:"filesRead"`
	FilesRestarted int   `json:"filesRestarted"`
	FilesRemoved   int   `json:"filesRemoved"`
	FilesFailed    int   `json:"filesFailed"`
	BytesRead      int64 `json:"bytesRead"`
	SkippedLines   int   `json:"skippedLines"`
	Sessions       int   `json:"sessions"`
	Calls          int   `json:"calls"`
	Spans          int   `json:"spans"`
	// TruncatedSources names the session sources whose file listing stopped at Core's limit.
	TruncatedSources  []string `json:"truncatedSources"`
	UnreadableEntries int      `json:"unreadableEntries"`
}

// ByteRange is a range of bytes of a session file.
type ByteRange struct {
	Start uint64 `json:"start"`
	End   uint64 `json:"end"`
}

// ListQuery is agentSessions.list's payload.
type ListQuery struct {
	Archived   string   `json:"archived,omitempty"` // hide, only, or include (default)
	Agents     []string `json:"agents,omitempty"`
	Cwd        string   `json:"cwd,omitempty"`
	SessionID  string   `json:"sessionID,omitempty"`
	SessionIDs []string `json:"sessionIDs,omitempty"`
	// CwdUnder keeps only sessions whose directory is one of these or lies under one of them.
	CwdUnder      []string `json:"cwdUnder,omitempty"`
	ActiveSinceMs int64    `json:"activeSinceMs,omitempty"`
	// Order is "updated" (latest activity first, the default) or "started" (latest start first).
	Order  string `json:"order,omitempty"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit,omitempty"`
	Titles bool   `json:"titles"`
	// Counts asks for the whole filtered list's total and per-directory groups.
	Counts bool `json:"counts,omitempty"`
}

// SessionList is one page of agentSessions.list with the counts Counts asks for.
type SessionList struct {
	Sessions []RecordedSession `json:"sessions"`
	// Total is how many sessions the filters keep, whatever the page.
	Total           uint64         `json:"total"`
	Groups          []SessionGroup `json:"groups,omitempty"`
	GroupsTruncated bool           `json:"groupsTruncated,omitempty"`
}

// SessionGroup counts the filtered sessions of one directory; Cwd is empty for sessions that
// record none. Category is set when the directory is not a project folder (FolderRoot,
// FolderTemporary or FolderHidden).
type SessionGroup struct {
	Cwd         string `json:"cwd,omitempty"`
	Count       uint64 `json:"count"`
	UpdatedAtMs int64  `json:"updatedAtMs,omitempty"`
	Category    string `json:"category,omitempty"`
}

// The categories Core gives a directory that is not a project folder, by its path alone: the
// root of a disk or share, a temporary folder and everything below it, and a folder whose first
// part below a home starts with a dot, as worktrees under ~/.codex/worktrees do. The session
// list's groups and the cwd keys of usage statistics carry the same one.
const (
	FolderRoot      = "root"
	FolderTemporary = "temporary"
	FolderHidden    = "hidden"
)

// RecordedSession is one recorded session.
type RecordedSession struct {
	Archived  bool   `json:"archived,omitempty"`
	Agent     string `json:"agent"`
	SessionID string `json:"sessionID"`
	Path      string `json:"path"`
	// ReadBytes is how many bytes of Path the cache has read, where a read of the whole record
	// ends.
	ReadBytes uint64 `json:"readBytes"`
	// Generation names the cache's reading of Path; Page takes it back, and answers Changed
	// once the file was replaced and read again.
	Generation      int64  `json:"generation,omitempty"`
	FileCount       int    `json:"fileCount"`
	ParentSessionID string `json:"parentSessionID,omitempty"`
	Cwd             string `json:"cwd,omitempty"`
	StartedAtMs     int64  `json:"startedAtMs,omitempty"`
	UpdatedAtMs     int64  `json:"updatedAtMs,omitempty"`
	AgentVersion    string `json:"agentVersion,omitempty"`
	PluginID        string `json:"pluginID"`
	AgentID         string `json:"agentID"`
	Title           string `json:"title,omitempty"`
	// MessageCount is how many searchable messages the session's own file holds; subagent files
	// are not counted.
	MessageCount uint64 `json:"messageCount,omitempty"`
	// SubagentCount is how many distinct subagent threads the session's calls name.
	SubagentCount uint64 `json:"subagentCount,omitempty"`
	// Model is the latest main-thread model the session called.
	Model string `json:"model,omitempty"`
	// LastMessageRange is where the last message lies in Path; Read reads it for a preview.
	LastMessageRange *ByteRange `json:"lastMessageRange,omitempty"`
}

// SearchQuery is agentSessions.search's payload.
type SearchQuery struct {
	Archived  string   `json:"archived,omitempty"` // applied before the hit limit
	Text      string   `json:"text"`
	Agents    []string `json:"agents,omitempty"`
	SessionID string   `json:"sessionID,omitempty"`
	Limit     int      `json:"limit,omitempty"`
	// Snippets asks Core for a piece of each hit's message with the searched words marked, which it
	// reads through the agent's plugin.
	Snippets bool `json:"snippets,omitempty"`
}

// SearchHit is where a search found its words.
type SearchHit struct {
	Agent     string    `json:"agent"`
	Path      string    `json:"path"`
	SessionID string    `json:"sessionID"`
	AtMs      int64     `json:"atMs,omitempty"`
	Range     ByteRange `json:"range"`
	PluginID  string    `json:"pluginID"`
	AgentID   string    `json:"agentID"`
	// ReadBytes and Generation are those of Path, which may be a subagent file of the session:
	// how much of it the cache has read, and the cache's reading of it, which Page takes back.
	ReadBytes  uint64 `json:"readBytes,omitempty"`
	Generation int64  `json:"generation,omitempty"`
	// Snippet is a piece of the hit's first message that holds a searched word, on one line, with
	// "…" where the message goes on; SnippetMatches are where the words are in it, as [start, end)
	// UTF-8 byte offsets in order. Both are empty when the query asked for none or Core could not
	// read the hit.
	Snippet        string   `json:"snippet,omitempty"`
	SnippetMatches [][2]int `json:"snippetMatches,omitempty"`
}

// ReadResult is agentSessions.read's answer. Changed reports that the file no longer holds the
// range as recorded. End is where the next page starts: the range's end, or the start of the line
// the range cut; it equals the range's start when the range lies inside one line.
type ReadResult struct {
	Changed  bool              `json:"changed"`
	Messages []RecordedMessage `json:"messages"`
	End      uint64            `json:"end"`
}

// RecordPage is a bounded whole-line window of a recorded session. Start and End are
// cursors for Page; Size stays at the snapshot's ReadBytes while a conversation continues.
type RecordPage struct {
	Projection *ProjectionBatch  `json:"-"`
	Restarted  bool              `json:"restarted,omitempty"`
	Changed    bool              `json:"changed"`
	TooLong    bool              `json:"tooLong"`
	Start      uint64            `json:"start"`
	End        uint64            `json:"end"`
	Messages   []RecordedMessage `json:"messages"`
}

// RecordedMessage is one message of a recorded session.
// A tool message Page reads carries the live toolCall's details: a call and its result are
// separate messages with the same ToolCallID, and Text holds the result's output.
type RecordedMessage struct {
	ID         string `json:"id,omitempty"`
	Role       string `json:"role"`
	Text       string `json:"text"`
	AtMs       int64  `json:"atMs,omitempty"`
	ToolName   string `json:"toolName,omitempty"`
	ToolCallID string `json:"toolCallID,omitempty"`
	Status     string `json:"status,omitempty"`
	ToolKind   string `json:"toolKind,omitempty"`
	Title      string `json:"title,omitempty"`
	// Command is the command line an execute call runs; Title then says what it is for.
	Command   string         `json:"command,omitempty"`
	Locations []ToolLocation `json:"locations,omitempty"`
}

// UsageCalendar describes the local days covered by an overview.
type UsageCalendar struct {
	TodayMs       int64            `json:"todayMs"`
	InitialOffset int              `json:"initialOffset"`
	Offsets       []CalendarOffset `json:"offsets,omitempty"`
	// Speeds asks the snapshot to rank the models of the same calls by median output speed too, in
	// Stats.Speeds, so no second read is needed for them.
	Speeds bool `json:"speeds,omitempty"`
}

// CalendarOffset begins a new UTC offset at an absolute time.
type CalendarOffset struct {
	AtMs    int64 `json:"atMs"`
	Seconds int   `json:"seconds"`
}

// StatsQuery is agentSessions.stats' payload. GroupBy is hour, day, agent, model, provider,
// modelProvider, purpose, session, cwd or all (every call as one group, for the figures that do not
// add up across groups). SplitBy, when set, splits each group further by agent, model, provider,
// modelProvider or purpose and names the second key in Summary.Split.
//
// Models, Providers and Purposes keep the calls of those names; the empty name stands for the calls
// that name none. A purpose is what the agent's plugin says a call was for, such as the main
// conversation, a compaction or a subagent, in the plugin's own words. Failed keeps only failed calls when true and only successful ones when false. Search
// keeps the calls whose model, provider, purpose, agent, session or directory contains every word
// of it.
// Cwds keeps the calls that ran in one of those directories, compared as the whole path. Detail adds
// each group's median output speed and average first-token time. HourAnchorMs aligns the hours of
// GroupBy "hour". Sessions asks for the figures per session of the same calls, in Stats.Sessions.
type StatsQuery struct {
	Overview         *UsageCalendar `json:"overview,omitempty"`
	Agents           []string       `json:"agents,omitempty"`
	SessionID        string         `json:"sessionID,omitempty"`
	SessionIDs       []string       `json:"sessionIDs,omitempty"`
	SinceMs          int64          `json:"sinceMs,omitempty"`
	UntilMs          int64          `json:"untilMs,omitempty"`
	GroupBy          string         `json:"groupBy"`
	SplitBy          string         `json:"splitBy,omitempty"`
	OrderBy          string         `json:"orderBy,omitempty"`
	Offset           int            `json:"offset,omitempty"`
	Limit            int            `json:"limit,omitempty"`
	UTCOffsetSeconds int            `json:"utcOffsetSeconds"`
	HourAnchorMs     int64          `json:"hourAnchorMs,omitempty"`
	Models           []string       `json:"models,omitempty"`
	Providers        []string       `json:"providers,omitempty"`
	Purposes         []string       `json:"purposes,omitempty"`
	Cwds             []string       `json:"cwds,omitempty"`
	Failed           *bool          `json:"failed,omitempty"`
	Search           string         `json:"search,omitempty"`
	Detail           bool           `json:"detail,omitempty"`
	Sessions         *SessionsQuery `json:"sessions,omitempty"`
	// Messages asks a read by hour or day for how many messages the sessions hold in each. The
	// agent, session and time filters apply to them; the filters of calls do not, as a message is
	// not a call.
	Messages bool `json:"messages,omitempty"`
}

// MessageCount is how many messages of the sessions fall in one hour or day, keyed like the
// summaries of that grouping. A message is a searchable span the agent's plugin dated, counted once
// even when a copied or subagent file holds it too.
type MessageCount struct {
	Key      GroupKey `json:"key"`
	Messages uint64   `json:"messages"`
}

// SessionsQuery asks a stats read for its figures per session; Top is how many of the costliest
// sessions to list, 0 for none.
type SessionsQuery struct {
	Top int `json:"top"`
}

// SessionFigures are the figures per session of the calls a stats read kept: how many sessions they
// belong to, and the quantiles over those sessions of each session's calls, tokens with and without
// the cache's, cost and duration (from its first call's start to its last call's end). A session
// counts only its calls in the range. A figure no session has is nil; CostUSD covers only the
// sessions with a priced call.
type SessionFigures struct {
	Count          uint64          `json:"count"`
	Calls          *Quantiles      `json:"calls,omitempty"`
	Tokens         *Quantiles      `json:"tokens,omitempty"`
	UncachedTokens *Quantiles      `json:"uncachedTokens,omitempty"`
	CostUSD        *Quantiles      `json:"costUSD,omitempty"`
	DurationMs     *Quantiles      `json:"durationMs,omitempty"`
	Costliest      []SessionTotals `json:"costliest"`
}

// Quantiles are the nearest-rank quantiles of one figure over Sessions sessions: each is a value a
// real session has.
type Quantiles struct {
	Sessions uint64  `json:"sessions"`
	Mean     float64 `json:"mean"`
	P50      float64 `json:"p50"`
	P90      float64 `json:"p90"`
	P99      float64 `json:"p99"`
	Max      float64 `json:"max"`
}

// SessionTotals is one session's calls in the range, added up.
type SessionTotals struct {
	Agent          string     `json:"agent"`
	SessionID      string     `json:"sessionID"`
	Cwd            string     `json:"cwd,omitempty"`
	Calls          uint64     `json:"calls"`
	Tokens         Tokens     `json:"tokens"`
	Cost           *CostTotal `json:"cost,omitempty"`
	FirstStartedAt int64      `json:"firstStartedAtMs"`
	LastEndedAt    int64      `json:"lastEndedAtMs"`
}

// Stats is agentSessions.stats' answer. Speeds ranks the models of the same calls by median
// output speed, fastest first.
type Stats struct {
	Groups         []Summary       `json:"groups,omitempty"`
	Series         []Summary       `json:"series,omitempty"`
	Summaries      []Summary       `json:"summaries"`
	TotalSummaries int             `json:"totalSummaries,omitempty"`
	Speeds         []SpeedRank     `json:"speeds,omitempty"`
	Sessions       *SessionFigures `json:"sessions,omitempty"`
	Messages       []MessageCount  `json:"messages,omitempty"`
	RateLimits     []RateSnapshot  `json:"rateLimits"`
}

// SpeedRank is one model's median output speed over the calls a stats query kept. LowerBound
// says a call whose first-token time is unknown is among them, so the median may be low.
type SpeedRank struct {
	Model                 string  `json:"model"`
	Calls                 uint64  `json:"calls"`
	MedianTokensPerSecond float64 `json:"medianTokensPerSecond"`
	LowerBound            bool    `json:"lowerBound,omitempty"`
}

// Summary is the usage of one group of calls. Split is the second key of a query that split its
// groups; Speed and FirstToken are there for a query that asked for detail, when a call of the group
// has them.
type Summary struct {
	Key             GroupKey  `json:"key"`
	Split           *GroupKey `json:"split,omitempty"`
	Calls           uint64    `json:"calls"`
	FailedCalls     uint64    `json:"failedCalls"`
	CompactionCalls uint64    `json:"compactionCalls"`
	// CancelledCalls stopped before they finished; they are not among the failed ones. ToolUses is
	// the tool calls the responses asked for, over the calls whose agent records it.
	CancelledCalls uint64     `json:"cancelledCalls"`
	ToolUses       uint64     `json:"toolUses"`
	Tokens         Tokens     `json:"tokens"`
	CacheHitRate   *float64   `json:"cacheHitRate,omitempty"`
	Cost           *CostTotal `json:"cost,omitempty"`
	FirstStartedAt int64      `json:"firstStartedAtMs"`
	LastStartedAt  int64      `json:"lastStartedAtMs"`
	// Speed is the median output speed of the group's calls that have one, over those with enough
	// output to rank.
	Speed *SpeedSummary `json:"speed,omitempty"`
	// FirstToken is the average wait for the first token of the group's successful calls that
	// report it.
	FirstToken *FirstTokenSummary `json:"firstToken,omitempty"`
}

// SpeedSummary is the median output speed of a group, over Calls calls. LowerBound says a call whose
// first-token time is unknown is among them, so the median may be low.
type SpeedSummary struct {
	Calls                 uint64  `json:"calls"`
	MedianTokensPerSecond float64 `json:"medianTokensPerSecond"`
	LowerBound            bool    `json:"lowerBound,omitempty"`
}

// FirstTokenSummary is the average wait for the first output token of a group, over Calls calls.
type FirstTokenSummary struct {
	Calls     uint64  `json:"calls"`
	AverageMs float64 `json:"averageMs"`
}

// GroupKey names the group a summary covers; Kind is hour, day, agent, model, provider,
// modelProvider, session, cwd or all. A model or provider a call does not name is the empty string.
type GroupKey struct {
	Kind      string `json:"kind"`
	Date      string `json:"date,omitempty"`
	StartMs   int64  `json:"startMs,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Model     string `json:"model,omitempty"`
	Provider  string `json:"provider,omitempty"`
	SessionID string `json:"sessionID,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	// Purpose is the purpose of a purpose key, empty for the calls that name none.
	Purpose string `json:"purpose,omitempty"`
	// Category is the folder category of a cwd key whose directory is not a project folder, as the
	// session list's groups give it.
	Category string `json:"category,omitempty"`
}

// CostTotal is the API-price equivalent of a group's priced calls.
type CostTotal struct {
	USD              float64 `json:"usd"`
	Basis            string  `json:"basis"`
	PricedCalls      uint64  `json:"pricedCalls"`
	UnpricedCalls    uint64  `json:"unpricedCalls"`
	ApproximateCalls uint64  `json:"approximateCalls"`
}

// RateSnapshot is an agent's latest rate-limit state.
type RateSnapshot struct {
	AtMs     int64        `json:"atMs"`
	Windows  []RateWindow `json:"windows"`
	Plan     string       `json:"plan,omitempty"`
	PluginID string       `json:"pluginID"`
	AgentID  string       `json:"agentID"`
}

// UnmarshalJSON decodes one Core session event. Event is one flat struct for every kind, and
// "steering" and "questions" mean different things by kind: an interactionState event carries
// the pending steering input and the open question requests, an interactionCapabilities event
// carries two booleans, and a questionRequested event carries the questions of one request.
// Only interactionState fills Steering and Questions; decoding the others into those fields
// would fail the whole waitEvents batch, and the same batch is read again on every retry.
// Note: .agents/notes/implemented/bug-fix/2026-12-02-agent-event-fields-decoded-by-kind.md
func (e *Event) UnmarshalJSON(data []byte) error {
	type fields Event
	decoded := struct {
		*fields
		Steering  json.RawMessage `json:"steering"`
		Questions json.RawMessage `json:"questions"`
	}{fields: (*fields)(e)}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if e.Kind != "interactionState" {
		return nil
	}
	if len(decoded.Steering) > 0 {
		if err := json.Unmarshal(decoded.Steering, &e.Steering); err != nil {
			return err
		}
	}
	if len(decoded.Questions) > 0 {
		return json.Unmarshal(decoded.Questions, &e.Questions)
	}
	return nil
}
