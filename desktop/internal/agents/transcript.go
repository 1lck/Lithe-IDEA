package agents

import "unicode/utf8"

// EntryKind says what a transcript entry shows.
type EntryKind int

const (
	// EntryUser is a prompt the user sent.
	EntryUser EntryKind = iota
	// EntryAssistant is the agent's reply text.
	EntryAssistant
	// EntryThought is the agent's reasoning text.
	EntryThought
	// EntryTool is a tool call and its latest state.
	EntryTool
	// EntryNotice is a notice the backend reported, or a turn that did not complete.
	EntryNotice
)

// Maximum text retained in the immediate, unconfirmed prompt preview.
const MaxEntryBytes = 256 << 10

// Entry is one row of a transcript.
type Entry struct {
	// Recorded marks rows read from disk, including after the CLI is resumed.
	Recorded  bool
	Retryable bool
	Kind      EntryKind
	Turn      uint64
	// Serial numbers the entries of a transcript in the order they were added, from 1. It
	// stays with the entry when older ones are dropped, so a view can keep per-entry state.
	Serial uint64
	// ID is the message or tool call ID the backend gave, empty for user prompts and notices.
	ID   string
	Text string
	// Attachments are the paths of the files and folders a user prompt carries, in the user's
	// order.
	Attachments []string
	References  []ComposerReference `json:"references,omitempty"`
	// Supplement is confirmed input added during this turn, not the prompt that opened it.
	Supplement bool
	// Tool calls.
	Status   string
	ToolKind string
	Title    string
	// Command is the command line an execute call runs, when the backend sent it apart from
	// Title, which then says what the command is for.
	Command   string
	Locations []ToolLocation
	Output    string
	// Diff is the latest change the tool call reported for one file, clipped to the entry
	// bounds; nil when the backend sent none.
	Diff *ToolDiff
	// Notices: info, warning or error, and the backend's code or, for a turn that did not
	// complete, its reason (cancelled, maxTokens, maxTurns, refused or failed).
	Level string
	Code  string
	// AtMs is when a recorded message was written, zero for live entries and when the record
	// does not say.
	AtMs int64
}

// Permission is a permission request waiting for the user.
type Permission struct {
	Turn       uint64
	Permission string
	Title      string
	ToolCallID string
	Options    []PermissionOption
}

// Usage is the latest usage the session reported.
type Usage struct {
	Model         string
	Tokens        Tokens
	ContextUsed   uint64
	ContextWindow uint64
	CostUSD       *float64
}

// Exit is how the session ended.
type Exit struct {
	StderrTail string
	Reason     string
	ExitCode   *int
}

// Transcript is the presentation copy of one bounded Core view. Pending input
// and the user's draft have separate lifetimes from confirmed rows.
type Transcript struct {
	Opening uint64
	Header
	Session       string
	Entries       []Entry
	Revision      uint64
	Files         ProjectedFiles
	Room, More    bool
	Dropped       int
	Missed        bool
	minimumTicket uint64
	pendingAfter  uint64
	pendingPrompt *Entry
}

// NewTranscript is an empty transcript of a session.
func NewTranscript(session, pluginID, agentID string) *Transcript {
	return &Transcript{Session: session, Header: Header{PluginID: pluginID, AgentID: agentID}, Room: true}
}

// Setting is the session's first setting of category, nil when the backend reports none.
func (t *Transcript) Setting(category string) *ConfigOption {
	for i := range t.ConfigOptions {
		if t.ConfigOptions[i].Category == category {
			return &t.ConfigOptions[i]
		}
	}
	return nil
}

// ToolCall is the entry of the tool call the backend named id in turn, nil when the transcript holds
// none, such as one dropped to keep the bounds.
func (t *Transcript) ToolCall(turn uint64, id string) *Entry {
	for i := range t.Entries {
		if t.Entries[i].Kind == EntryTool && t.Entries[i].Turn == turn && t.Entries[i].ID == id && id != "" {
			return &t.Entries[i]
		}
	}
	return nil
}

// Live reports whether the session has not ended.
func (t *Transcript) Live() bool { return t.Exit == nil }

// Clip keeps at most limit bytes of text, cut on a character boundary.
func Clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
