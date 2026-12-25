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

// StepGroup represents a contiguous run of thinking and tool items collapsed
// into one quiet summary row in the chat stream.
type StepGroup struct {
	Items    []ChatItem    `json:"items"`
	Summary  string        `json:"summary"`
	Duration time.Duration `json:"duration,omitempty"`
	HasError bool          `json:"has_error,omitempty"`
	Running  bool          `json:"running,omitempty"`
}

// IsStepItem reports whether item belongs in a collapsible StepsGroup.
func IsStepItem(item ChatItem) bool {
	return item.Kind == ItemThinking || item.Kind == ItemTool
}

// SummarizeSteps produces a calm Herdr-style phrase for a contiguous slice of
// thinking/tool items (e.g. "Read 2 files, searched once", "Ran 3 commands").
func SummarizeSteps(items []ChatItem) string {
	var reads, edits, searches, commands, fetches, agents, others, thoughts int
	for _, it := range items {
		if it.Kind == ItemThinking {
			thoughts++
			continue
		}
		if it.Kind != ItemTool || it.Tool == nil {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(it.Tool.Name))
		switch {
		case name == "read" || name == "read_file" || name == "view_file" || strings.HasPrefix(name, "read_"):
			reads++
		case name == "edit" || name == "write" || name == "write_file" || name == "edit_file" ||
			name == "apply_patch" || name == "multiedit" || name == "notebookedit" ||
			strings.Contains(name, "write") || strings.Contains(name, "edit") || strings.Contains(name, "patch"):
			edits++
		case name == "grep" || name == "glob" || name == "search" || name == "find" ||
			name == "ripgrep" || name == "list_dir" || name == "websearch" ||
			strings.Contains(name, "search") || strings.Contains(name, "grep") || strings.Contains(name, "glob") || strings.Contains(name, "find"):
			searches++
		case name == "bash" || name == "exec_command" || name == "run_command" || name == "shell" || name == "terminal":
			commands++
		case name == "webfetch" || name == "fetch" || strings.Contains(name, "fetch"):
			fetches++
		case name == "agent" || name == "task" || name == "subagent" || strings.Contains(name, "agent"):
			agents++
		default:
			others++
		}
	}

	plural := func(n int, singular, pl string) string {
		if n == 1 {
			return "1 " + singular
		}
		return fmt.Sprintf("%d %s", n, pl)
	}

	var parts []string
	if reads > 0 {
		parts = append(parts, "read "+plural(reads, "file", "files"))
	}
	if edits > 0 {
		parts = append(parts, "edited "+plural(edits, "file", "files"))
	}
	if searches > 0 {
		if searches == 1 {
			parts = append(parts, "searched once")
		} else {
			parts = append(parts, fmt.Sprintf("searched %d times", searches))
		}
	}
	if commands > 0 {
		parts = append(parts, "ran "+plural(commands, "command", "commands"))
	}
	if fetches > 0 {
		parts = append(parts, "fetched "+plural(fetches, "page", "pages"))
	}
	if agents > 0 {
		parts = append(parts, "ran "+plural(agents, "agent", "agents"))
	}
	if others > 0 {
		parts = append(parts, "used "+plural(others, "tool", "tools"))
	}
	if len(parts) == 0 {
		if thoughts > 0 {
			return "Thought"
		}
		return "Worked"
	}
	joined := strings.Join(parts, ", ")
	return strings.ToUpper(joined[:1]) + joined[1:]
}

// BuildStepGroup computes summary, span duration, error, and running flags for a step slice.
func BuildStepGroup(items []ChatItem) StepGroup {
	g := StepGroup{
		Items:   items,
		Summary: SummarizeSteps(items),
	}
	var first, last time.Time
	for _, it := range items {
		t := it.Time
		if it.Tool != nil {
			if !it.Tool.StartedAt.IsZero() && (t.IsZero() || it.Tool.StartedAt.Before(t)) {
				t = it.Tool.StartedAt
			}
			if it.Tool.IsError {
				g.HasError = true
			}
			if !it.Tool.Done {
				g.Running = true
			}
			if !it.Tool.FinishedAt.IsZero() && it.Tool.FinishedAt.After(last) {
				last = it.Tool.FinishedAt
			}
		}
		if !t.IsZero() {
			if first.IsZero() || t.Before(first) {
				first = t
			}
			if t.After(last) {
				last = t
			}
		}
	}
	if !first.IsZero() && !last.IsZero() && last.After(first) {
		g.Duration = last.Sub(first)
	}
	return g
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
