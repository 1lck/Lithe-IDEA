package agentstest

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Prompt, Accept and Event build the rows and header values of a transcript a window draws.
// The merging, retention and streaming of the real views are tested in package live.

// Prompt adds a prompt the user sent, with the paths attached to it.
func Prompt(t *agents.Transcript, text string, paths ...string) {
	t.Entries = append(t.Entries, agents.Entry{Serial: uint64(len(t.Entries) + 1), Kind: agents.EntryUser, Text: text, Attachments: paths})
}

// Accept starts turn with the last prompt.
func Accept(t *agents.Transcript, turn uint64) {
	t.Opening = t.Entries[len(t.Entries)-1].Serial
	last := &t.Entries[len(t.Entries)-1]
	last.Turn = turn
	last.Retryable = len(last.Text) < agents.MaxEntryBytes
	t.ActiveTurn = turn
	t.CanPrompt = false
}

// Event applies what an agent reported.
func Event(t *agents.Transcript, e agents.Event) {
	row := agents.Entry{Serial: uint64(len(t.Entries) + 1), Turn: e.Turn, Text: e.Text}
	switch e.Kind {
	case "message":
		row.Kind = agents.EntryAssistant
		if e.Role == "thought" {
			row.Kind = agents.EntryThought
		}
		row.ID = e.MessageID
	case "toolCall":
		row.Kind = agents.EntryTool
		row.ID = e.ToolCallID
		row.ToolKind = e.ToolKind
		row.Status = e.Status
		row.Title = e.Title
		row.Command = e.Command
		row.Output = e.Output
		row.Locations = e.Locations
		row.Diff = e.Diff
		if old := t.ToolCall(e.Turn, e.ToolCallID); old != nil && e.ToolCallID != "" {
			row.Serial = old.Serial
			*old = row
			return
		}
		var paths []string
		if e.Diff != nil {
			paths = append(paths, e.Diff.Path)
		}
		if e.ToolKind == "edit" || e.ToolKind == "move" || e.ToolKind == "delete" {
			for _, l := range e.Locations {
				paths = append(paths, l.Path)
			}
		}
		for _, path := range paths {
			if path == "" {
				continue
			}
			if !slices.Contains(t.Files.Session, path) {
				t.Files.Session = append(t.Files.Session, path)
			}
			if t.Files.Turns == nil {
				t.Files.Turns = map[uint64][]string{}
			}
			if !slices.Contains(t.Files.Turns[e.Turn], path) {
				t.Files.Turns[e.Turn] = append(t.Files.Turns[e.Turn], path)
			}
			span := row.Serial
			for i := len(t.Entries) - 1; i >= 0 && t.Entries[i].Turn == row.Turn && t.Entries[i].Kind != agents.EntryUser; i-- {
				span = t.Entries[i].Serial
			}
			if t.Files.Spans == nil {
				t.Files.Spans = map[uint64][]string{}
			}
			if !slices.Contains(t.Files.Spans[span], path) {
				t.Files.Spans[span] = append(t.Files.Spans[span], path)
			}
		}
	case "permissionDecided":
		t.Pending = slices.DeleteFunc(t.Pending, func(p agents.Permission) bool { return p.Permission == e.Permission })
		return
	case "notice":
		row.Kind = agents.EntryNotice
		row.Level = e.Level
		row.Code = e.Code
	case "promptDispatched", "inputResolved":
		if e.Content == nil || (e.Kind == "inputResolved" && !e.Accepted) {
			return
		}
		row.Kind = agents.EntryUser
		row.ID = e.Content.ID
		row.Text = e.Content.Text
		row.References = e.Content.References
		row.Supplement = e.Kind == "inputResolved"
	case "promptRetracted":
		t.Entries = slices.DeleteFunc(t.Entries, func(r agents.Entry) bool { return r.ID == e.Input })
		return
	case "interactionState":
		t.Interaction = &e.InteractionState
		t.ActiveTurn = e.ActiveTurn
		t.CanPrompt = e.CanPrompt
		return
	case "turnStarted":
		t.ActiveTurn = e.Turn
		t.CanPrompt = false
		return
	case "turnEnded":
		t.ActiveTurn = 0
		t.CanPrompt = true
		return
	case "exited":
		t.Exit = &agents.Exit{Reason: e.Reason}
		t.CanPrompt = false
		return
	case "session":
		t.AgentSessionID = e.AgentSessionID
		t.Model = e.Model
		return
	case "configOptions":
		t.ConfigOptions = e.ConfigOptions
		return
	case "composerItems":
		t.ComposerItems = e.Items
		return
	case "rateLimits":
		t.RateLimits = e.Windows
		t.RatePlan = e.Plan
		return
	case "usage":
		t.Usage = &agents.Usage{Model: e.Model, Tokens: e.Tokens, ContextUsed: e.ContextUsed, ContextWindow: e.ContextWindow, CostUSD: e.CostUSD}
		return
	case "plan":
		t.Plan = e.Entries
		return
	case "permissionRequested":
		t.Pending = append(t.Pending, agents.Permission{Turn: e.Turn, Permission: e.Permission, ToolCallID: e.ToolCallID, Title: e.Title, Options: e.Options})
		return
	default:
		return
	}
	t.Entries = append(t.Entries, row)
}
