package core

import (
	"fmt"
	"strings"
	"time"
)

// ChatItemKind discriminates entries in a session's transcript stream.
type ChatItemKind string

const (
	ItemUser      ChatItemKind = "user"
	ItemAssistant ChatItemKind = "assistant"
	ItemThinking  ChatItemKind = "thinking"
	ItemTool      ChatItemKind = "tool"
	ItemNotice    ChatItemKind = "notice"
	ItemRecap     ChatItemKind = "recap"
	ItemTeammate  ChatItemKind = "teammate"
)

// ChatImage is an image attachment or tool result image reference.
type ChatImage struct {
	URL      string `json:"url"`
	MimeType string `json:"mime_type,omitempty"`
	Alt      string `json:"alt,omitempty"`
}

// ToolDiff holds a structured file edit diff so the UI renders line-numbered
// red/green diffs rather than raw JSON blobs.
type ToolDiff struct {
	Path      string `json:"path,omitempty"`
	OldString string `json:"old_string,omitempty"`
	NewString string `json:"new_string,omitempty"`
	Unified   string `json:"unified,omitempty"`
}

// ToolField is one human-readable key-value row inside an expanded tool call.
type ToolField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Mono  bool   `json:"mono,omitempty"`
}

// ToolCall represents a single agent tool invocation and its paired result.
type ToolCall struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Summary      string         `json:"summary,omitempty"`
	Input        map[string]any `json:"input,omitempty"`
	Fields       []ToolField    `json:"fields,omitempty"`
	Diff         *ToolDiff      `json:"diff,omitempty"`
	Command      string         `json:"command,omitempty"`
	FilePath     string         `json:"file_path,omitempty"`
	Result       string         `json:"result,omitempty"`
	HasResult    bool           `json:"has_result,omitempty"`
	ResultImages []ChatImage    `json:"result_images,omitempty"`
	IsError      bool           `json:"is_error,omitempty"`
	Done         bool           `json:"done,omitempty"`
	StartedAt    time.Time      `json:"started_at,omitempty"`
	FinishedAt   time.Time      `json:"finished_at,omitempty"`
}

// ChatItem is one normalized entry in a session's chat stream across all 5 agents.
type ChatItem struct {
	ID         string       `json:"id"`
	Kind       ChatItemKind `json:"kind"`
	Text       string       `json:"text,omitempty"`
	From       string       `json:"from,omitempty"`
	Summary    string       `json:"summary,omitempty"`
	Images     []ChatImage  `json:"images,omitempty"`
	Tool       *ToolCall    `json:"tool,omitempty"`
	Queued     bool         `json:"queued,omitempty"`
	Command    string       `json:"command,omitempty"`     // "input" | "output" for local slash commands
	OnTerminal bool         `json:"on_terminal,omitempty"` // optimistic echo before transcript flush
	Streaming  bool         `json:"streaming,omitempty"`   // in-progress streamed response
	Time       time.Time    `json:"time,omitempty"`
}

// ChatPage is a slice of a session's transcript items with paging indices.
type ChatPage struct {
	Items    []ChatItem `json:"items"`
	Start    int        `json:"start"`
	End      int        `json:"end"`
	Total    int        `json:"total,omitempty"`
	HasOlder bool       `json:"has_older,omitempty"`
}

// ChatTurn is a message of the user with what the agent replied to it, both cut
// where they are long.
type ChatTurn struct {
	ID    string // of the message, or of the first reply when the message is not known
	Title string // the message; empty when it is not known
	Body  string
	// Length is that of the whole turn, in bytes.
	Length int
}

// QueuedMessage is a user prompt queued behind an in-flight turn.
type QueuedMessage struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// TodoItem is one task in an agent's live todo/plan list.
type TodoItem struct {
	Content    string `json:"content"`
	Status     string `json:"status"` // "pending" | "in_progress" | "completed"
	ActiveForm string `json:"active_form,omitempty"`
}

// AgentSettings captures active session configuration parsed from transcripts or PTY state.
type AgentSettings struct {
	Model          string            `json:"model,omitempty"`
	Effort         string            `json:"effort,omitempty"`
	Cwd            string            `json:"cwd,omitempty"`
	GitBranch      string            `json:"git_branch,omitempty"`
	PermissionMode string            `json:"permission_mode,omitempty"`
	ContextTokens  int               `json:"context_tokens,omitempty"`
	ContextWindow  int               `json:"context_window,omitempty"`
	Aliases        map[string]string `json:"aliases,omitempty"`
	Configured     []string          `json:"configured,omitempty"`
	DefaultModel   string            `json:"default_model,omitempty"`
	Title          string            `json:"title,omitempty"` // the CLI's own name for the conversation

	// TurnOpenedAt is when a turn began whose end the transcript does not have.
	// Codex alone logs both. A CLI that was killed leaves its turn open for good.
	TurnOpenedAt time.Time `json:"turn_opened_at,omitzero"`
}

// FormatStepDuration formats elapsed step time in tabular form ("4m 00s", "12s").
func FormatStepDuration(d time.Duration) string {
	if d < time.Second {
		return ""
	}
	secs := int(d.Round(time.Second).Seconds())
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	mins := secs / 60
	rem := secs % 60
	if mins < 60 {
		return fmt.Sprintf("%dm %02ds", mins, rem)
	}
	hours := mins / 60
	mins = mins % 60
	return fmt.Sprintf("%dh %02dm", hours, mins)
}

// ExtractTodosFromTool extracts normalized todos from TodoWrite/update_plan/update_steps tools.
func ExtractTodosFromTool(t *ToolCall) ([]TodoItem, bool) {
	if t == nil || t.IsError || t.Input == nil {
		return nil, false
	}
	var raw any
	var primaryKey string
	switch strings.ToLower(t.Name) {
	case "todowrite", "todo_write":
		raw, primaryKey = t.Input["todos"], "content"
	case "update_plan":
		raw, primaryKey = t.Input["plan"], "step"
	case "update_steps":
		raw, primaryKey = t.Input["steps"], "title"
	default:
		return nil, false
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]TodoItem, 0, len(list))
	for _, entry := range list {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		getStr := func(k string) string {
			v, _ := m[k].(string)
			return strings.TrimSpace(v)
		}
		content := getStr(primaryKey)
		if content == "" {
			content = getStr("content")
		}
		if content == "" {
			content = getStr("step")
		}
		if content == "" {
			content = getStr("title")
		}
		if content == "" {
			continue
		}
		status := normalizeTodoStatus(getStr("status"))
		activeForm := getStr("activeForm")
		if activeForm == "" {
			activeForm = getStr("active_form")
		}
		out = append(out, TodoItem{
			Content:    content,
			Status:     status,
			ActiveForm: activeForm,
		})
	}
	if len(out) == 0 && !t.Done {
		return nil, false
	}
	return out, true
}

// ExtractTodosFromItems finds the most recent todo list update in items.
func ExtractTodosFromItems(items []ChatItem) ([]TodoItem, bool) {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == ItemTool && items[i].Tool != nil {
			if todos, ok := ExtractTodosFromTool(items[i].Tool); ok {
				return todos, true
			}
		}
	}
	return nil, false
}

func normalizeTodoStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "done":
		return "completed"
	case "in_progress", "in-progress":
		return "in_progress"
	default:
		return "pending"
	}
}
