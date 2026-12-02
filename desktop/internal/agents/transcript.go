package agents

import (
	"slices"
	"unicode/utf8"
)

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

// Bounds of one transcript. A long session keeps its latest entries; the oldest quarter is
// dropped at once so dropping is rare.
const (
	MaxEntries     = 2000
	MaxEntryBytes  = 256 << 10
	MaxOutputBytes = 16 << 10
	MaxTotalBytes  = 4 << 20
)

// Entry is one row of a transcript.
type Entry struct {
	Kind EntryKind
	Turn uint64
	// Serial numbers the entries of a transcript in the order they were added, from 1. It
	// stays with the entry when older ones are dropped, so a view can keep per-entry state.
	Serial uint64
	// ID is the message or tool call ID the backend gave, empty for user prompts and notices.
	ID   string
	Text string
	// Attachments are the paths of the files and folders a user prompt carries, in the user's
	// order.
	Attachments []string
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
	Reason   string
	ExitCode *int
}

// Transcript is one live session as the window shows it, folded from the session's events. It
// lives in memory only and is never logged.
type Transcript struct {
	Session        string
	PluginID       string
	AgentID        string
	AgentSessionID string
	Model          string
	Effort         string
	AgentVersion   string

	Entries []Entry
	// ActiveTurn is the turn in progress, zero when none.
	ActiveTurn  uint64
	Interaction *InteractionState
	Pending     []Permission
	Plan        []PlanEntry
	Usage       *Usage
	RateLimits  []RateWindow
	RatePlan    string
	// ConfigOptions are the settings the user may change, as the backend last reported them.
	ConfigOptions []ConfigOption
	Exit          *Exit
	// Dropped counts entries dropped to keep the bounds, and output lines Core dropped.
	Dropped int
	// Missed reports that Core's event buffer lost events of this session.
	Missed bool

	index  map[string]int
	bytes  int
	serial uint64
	// recordLow and recordHigh are the first and last turns given to recorded messages
	// (recorded.go), zero before any.
	recordLow, recordHigh uint64
}

// NewTranscript is an empty transcript of a session.
func NewTranscript(session, pluginID, agentID string) *Transcript {
	return &Transcript{Session: session, PluginID: pluginID, AgentID: agentID, index: map[string]int{}}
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

// ToolCall is the entry of the tool call the backend named id, nil when the transcript holds
// none, such as one dropped to keep the bounds.
func (t *Transcript) ToolCall(id string) *Entry {
	if at, ok := t.index["t:"+id]; ok && id != "" {
		return &t.Entries[at]
	}
	return nil
}

// Live reports whether the session has not ended.
func (t *Transcript) Live() bool { return t.Exit == nil }

// AddPrompt records a prompt the user is sending. It shows at once, before the turn's replies,
// which can arrive before Core's answer to the prompt; its turn is zero until PromptAccepted.
func (t *Transcript) AddPrompt(text string, attachments ...string) {
	t.push(Entry{Kind: EntryUser, Text: Clip(text, MaxEntryBytes), Attachments: attachments})
}

// PromptAccepted gives the oldest prompt still waiting for a turn the turn Core assigned it.
func (t *Transcript) PromptAccepted(turn uint64) {
	if at := t.waitingPrompt(); at >= 0 {
		t.Entries[at].Turn = turn
	}
	if t.Interaction == nil && turn > t.ActiveTurn {
		t.ActiveTurn = turn
	}
}

// PromptRefused takes back the oldest prompt still waiting for a turn, which Core refused, and
// answers its text and attachments so the window can put them back in the prompt field.
func (t *Transcript) PromptRefused() (string, []string) {
	at := t.waitingPrompt()
	if at < 0 {
		return "", nil
	}
	text, attachments := t.Entries[at].Text, t.Entries[at].Attachments
	t.bytes -= entrySize(t.Entries[at])
	t.Entries = append(t.Entries[:at], t.Entries[at+1:]...)
	t.reindex()
	return text, attachments
}

func (t *Transcript) waitingPrompt() int {
	for at, entry := range t.Entries {
		if entry.Kind == EntryUser && entry.Turn == 0 {
			return at
		}
	}
	return -1
}

// Apply folds one event into the transcript.
func (t *Transcript) Apply(event Event) {
	switch event.Kind {
	case "interactionState":
		state := event.InteractionState
		t.Interaction = &state
		t.ActiveTurn = state.ActiveTurn
	case "promptDispatched":
		if input := event.Content; input != nil {
			paths := make([]string, len(input.Attachments))
			for i, attachment := range input.Attachments {
				paths[i] = attachment.Path
			}
			t.push(Entry{Kind: EntryUser, Turn: event.Turn, ID: input.ID, Text: Clip(input.Text, MaxEntryBytes), Attachments: paths})
		}
	case "inputResolved":
		if event.Accepted && event.Content != nil {
			input := event.Content
			paths := make([]string, len(input.Attachments))
			for i, attachment := range input.Attachments {
				paths[i] = attachment.Path
			}
			t.push(Entry{Kind: EntryUser, Turn: event.Turn, ID: input.ID, Text: Clip(input.Text, MaxEntryBytes), Attachments: paths, Supplement: true})
		}
	case "promptRetracted":
		for i, entry := range t.Entries {
			if entry.Kind == EntryUser && entry.ID == event.Input {
				t.bytes -= entrySize(entry)
				t.Entries = slices.Delete(t.Entries, i, i+1)
				t.reindex()
				break
			}
		}
	case "started":
		if event.PluginID != "" {
			t.PluginID, t.AgentID = event.PluginID, event.AgentID
		}
	case "session":
		t.AgentSessionID = event.AgentSessionID
		t.Model = firstNonEmpty(event.Model, t.Model)
		t.Effort = firstNonEmpty(event.Effort, t.Effort)
		t.AgentVersion = firstNonEmpty(event.AgentVersion, t.AgentVersion)
	case "turnStarted":
		t.ActiveTurn = event.Turn
	case "message":
		kind := EntryAssistant
		if event.Role == "thought" {
			kind = EntryThought
		}
		t.message(kind, event)
	case "toolCall":
		t.toolCall(event)
	case "plan":
		t.Plan = append(t.Plan[:0], event.Entries...)
	case "permissionRequested":
		t.removePending(event.Permission)
		t.Pending = append(t.Pending, Permission{
			Turn: event.Turn, Permission: event.Permission, Title: event.Title,
			ToolCallID: event.ToolCallID, Options: event.Options,
		})
	case "permissionDecided":
		t.removePending(event.Permission)
	case "usage":
		t.Usage = &Usage{
			Model: firstNonEmpty(event.Model, t.Model), Tokens: event.Tokens,
			ContextUsed: event.ContextUsed, ContextWindow: event.ContextWindow, CostUSD: event.CostUSD,
		}
	case "rateLimits":
		t.RateLimits = append(t.RateLimits[:0], event.Windows...)
		t.RatePlan = event.Plan
	case "turnEnded":
		if event.Turn == t.ActiveTurn {
			t.ActiveTurn = 0
		}
		t.dropPendingOf(event.Turn)
		if event.Reason != "" && event.Reason != "completed" {
			t.push(Entry{Kind: EntryNotice, Turn: event.Turn, Level: "warning", Code: Clip(event.Reason, 64), Text: Clip(event.Message, MaxEntryBytes)})
		}
	case "configOptions":
		t.ConfigOptions = slices.Clone(event.ConfigOptions)
	case "notice":
		t.push(Entry{Kind: EntryNotice, Turn: t.ActiveTurn, Level: event.Level, Code: Clip(event.Code, 128), Text: Clip(event.Text, MaxEntryBytes)})
	case "outputLineDropped":
		t.Dropped++
	case "exited":
		t.Exit = &Exit{Reason: event.Reason, ExitCode: event.ExitCode}
		t.ActiveTurn = 0
		t.Pending = nil
		t.ConfigOptions = nil
		t.Interaction = nil
	}
}

func (t *Transcript) message(kind EntryKind, event Event) {
	key := "m:" + event.MessageID
	if at, ok := t.index[key]; ok && event.MessageID != "" {
		entry := &t.Entries[at]
		before := len(entry.Text)
		if event.Delta {
			entry.Text = Clip(entry.Text+event.Text, MaxEntryBytes)
		} else {
			entry.Text = Clip(event.Text, MaxEntryBytes)
		}
		t.bytes += len(entry.Text) - before
		t.trim()
		return
	}
	t.push(Entry{Kind: kind, Turn: event.Turn, ID: event.MessageID, Text: Clip(event.Text, MaxEntryBytes)})
	if event.MessageID != "" {
		t.index[key] = len(t.Entries) - 1
	}
}

func (t *Transcript) toolCall(event Event) {
	key := "t:" + event.ToolCallID
	if at, ok := t.index[key]; ok {
		entry := &t.Entries[at]
		before := entrySize(*entry)
		entry.Status = event.Status
		entry.ToolKind = firstNonEmpty(event.ToolKind, entry.ToolKind)
		entry.Title = firstNonEmpty(Clip(event.Title, 1024), entry.Title)
		entry.Command = firstNonEmpty(Clip(event.Command, MaxOutputBytes), entry.Command)
		if len(event.Locations) > 0 {
			entry.Locations = event.Locations
		}
		if event.Output != "" {
			entry.Output = tail(event.Output, MaxOutputBytes)
		}
		if event.Diff != nil {
			entry.Diff = clipToolDiff(event.Diff)
		}
		t.bytes += entrySize(*entry) - before
		t.trim()
		return
	}
	t.push(Entry{
		Kind: EntryTool, Turn: event.Turn, ID: event.ToolCallID, Status: event.Status,
		ToolKind: event.ToolKind, Title: Clip(event.Title, 1024), Command: Clip(event.Command, MaxOutputBytes),
		Locations: event.Locations, Output: tail(event.Output, MaxOutputBytes), Diff: clipToolDiff(event.Diff),
	})
	t.index[key] = len(t.Entries) - 1
}

func (t *Transcript) removePending(permission string) {
	kept := t.Pending[:0]
	for _, pending := range t.Pending {
		if pending.Permission != permission {
			kept = append(kept, pending)
		}
	}
	t.Pending = kept
}

func (t *Transcript) dropPendingOf(turn uint64) {
	kept := t.Pending[:0]
	for _, pending := range t.Pending {
		if pending.Turn != turn {
			kept = append(kept, pending)
		}
	}
	t.Pending = kept
}

func (t *Transcript) push(entry Entry) {
	t.serial++
	entry.Serial = t.serial
	t.Entries = append(t.Entries, entry)
	t.bytes += entrySize(entry)
	t.trim()
}

// trim drops the oldest quarter of the entries while the transcript is over a bound.
func (t *Transcript) trim() {
	for len(t.Entries) > 1 && (len(t.Entries) > MaxEntries || t.bytes > MaxTotalBytes) {
		drop := max(len(t.Entries)/4, 1)
		for _, entry := range t.Entries[:drop] {
			t.bytes -= entrySize(entry)
		}
		t.Entries = append(t.Entries[:0:0], t.Entries[drop:]...)
		t.Dropped += drop
		t.reindex()
	}
}

func (t *Transcript) reindex() {
	clear(t.index)
	for at, entry := range t.Entries {
		switch entry.Kind {
		case EntryAssistant, EntryThought:
			if entry.ID != "" {
				t.index["m:"+entry.ID] = at
			}
		case EntryTool:
			t.index["t:"+entry.ID] = at
		}
	}
}

func entrySize(entry Entry) int {
	size := len(entry.Text) + len(entry.Title) + len(entry.Command) + len(entry.Output) + 64
	for _, path := range entry.Attachments {
		size += len(path) + 16
	}
	if diff := entry.Diff; diff != nil {
		size += len(diff.Path) + len(diff.NewText) + 64
		if diff.OldText != nil {
			size += len(*diff.OldText)
		}
	}
	return size
}

// clipToolDiff copies diff within the entry bounds, so the transcript never shares the event's
// text and a huge edit cannot outgrow MaxEntryBytes per side. A nil diff stays nil.
func clipToolDiff(diff *ToolDiff) *ToolDiff {
	if diff == nil {
		return nil
	}
	clipped := &ToolDiff{Path: Clip(diff.Path, 1024), NewText: Clip(diff.NewText, MaxEntryBytes)}
	if diff.OldText != nil {
		old := Clip(*diff.OldText, MaxEntryBytes)
		clipped.OldText = &old
	}
	return clipped
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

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

// tail keeps at most the last limit bytes of text, cut on a character boundary.
func tail(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	start := len(text) - limit
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return text[start:]
}
