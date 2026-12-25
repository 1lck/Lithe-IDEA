package transcript

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"alma-herdr/core"
)

// StepGroup represents either a folded contiguous run of thinking + tool steps
// or a single standalone ChatItem (user, assistant, notice, recap, teammate,
// subagent, ask_user_question, or pure thinking).
type StepGroup struct {
	core.StepGroup
	IsSteps      bool   `json:"is_steps"`
	DurationText string `json:"duration_text,omitempty"`
	ThoughtCount int    `json:"thought_count,omitempty"`
	ToolCount    int    `json:"tool_count,omitempty"`
}

var (
	stepCategoryOrder = []string{"command", "edit", "read", "search", "web", "agent", "other"}
	reStepMCP         = regexp.MustCompile(`^mcp__([^_]+(?:_[^_]+)*)__(.+)$`)
)

func normalizeStepTool(name string) string {
	s := strings.TrimSpace(name)
	switch {
	case strings.HasPrefix(s, "default_api:"):
		return s[len("default_api:"):]
	case strings.HasPrefix(s, "functions."):
		return s[len("functions."):]
	case strings.HasPrefix(s, "mcp_tools_"):
		return s[len("mcp_tools_"):]
	}
	return s
}

func prettyStepToolName(name string) string {
	s := normalizeStepTool(name)
	if strings.HasPrefix(s, "mcp__") {
		if m := reStepMCP.FindStringSubmatch(s); m != nil {
			s = m[2]
		}
	}
	s = strings.NewReplacer("_", " ", "-", " ").Replace(strings.TrimSpace(s))
	return capitalizeFirst(s)
}

func stepCategory(name string) string {
	switch strings.ToLower(normalizeStepTool(name)) {
	case "bash", "bashoutput", "shell", "exec_command", "local_shell", "run_command", "terminal":
		return "command"
	case "edit", "multiedit", "write", "notebookedit", "apply_patch", "edit_file", "write_file", "write_to_file", "replace_file_content", "multi_replace_file_content":
		return "edit"
	case "read", "view", "read_file", "view_file", "view_file_outline", "view_code_item", "list_dir":
		return "read"
	case "grep", "glob", "ls", "find", "search", "grep_search", "find_by_name", "search_files", "ripgrep":
		return "search"
	case "webfetch", "websearch", "web_search", "search_web", "read_url_content", "fetch_url":
		return "web"
	case "task", "agent", "invoke_subagent", "subagent":
		return "agent"
	default:
		return "other"
	}
}

func stepPhrase(cat string, n int) string {
	switch cat {
	case "command":
		if n == 1 {
			return "ran 1 command"
		}
		return fmt.Sprintf("ran %d commands", n)
	case "edit":
		if n == 1 {
			return "edited 1 file"
		}
		return fmt.Sprintf("edited %d files", n)
	case "read":
		if n == 1 {
			return "read 1 file"
		}
		return fmt.Sprintf("read %d files", n)
	case "search":
		if n == 1 {
			return "searched once"
		}
		return fmt.Sprintf("searched %d times", n)
	case "web":
		if n == 1 {
			return "looked up 1 page"
		}
		return fmt.Sprintf("looked up %d pages", n)
	case "agent":
		if n == 1 {
			return "ran 1 subagent"
		}
		return fmt.Sprintf("ran %d subagents", n)
	default:
		if n == 1 {
			return "1 other step"
		}
		return fmt.Sprintf("%d other steps", n)
	}
}

func firstStringInMap(key string, v any) string {
	switch x := v.(type) {
	case []any:
		for _, el := range x {
			if s := firstStringInMap(key, el); s != "" {
				return s
			}
		}
	case map[string]any:
		if s, ok := x[key].(string); ok && s != "" {
			return s
		}
		for _, el := range x {
			if s := firstStringInMap(key, el); s != "" {
				return s
			}
		}
	}
	return ""
}

// SummarizeSteps returns a deterministic human-readable summary of a run of
// tool calls (e.g. "Read 2 files, searched once", "Ran 2 commands, edited 1 file").
// Repeated edits to the same file path are deduplicated, and unclassified tools
// surface their concise summary or prettified tool name.
func SummarizeSteps(tools []*core.ToolCall) string {
	counts := map[string]int{}
	editedFiles := map[string]bool{}
	var others []*core.ToolCall

	for _, t := range tools {
		if t == nil {
			continue
		}
		cat := stepCategory(t.Name)
		if cat == "edit" {
			if t.Name == "apply_patch" {
				if hunks := ParseCodexPatch(strField(t.Input, "patch")); len(hunks) > 0 {
					added := 0
					for _, h := range hunks {
						if h.FilePath != "" && !editedFiles[h.FilePath] {
							editedFiles[h.FilePath] = true
							added++
						}
					}
					if added > 0 {
						counts[cat] += added
					}
					continue
				}
			}
			fp := firstNonEmpty(t.FilePath, firstStringInMap("file_path", t.Input), firstStringInMap("path", t.Input))
			if fp != "" {
				if editedFiles[fp] {
					continue
				}
				editedFiles[fp] = true
			}
		}
		if cat == "other" {
			others = append(others, t)
		}
		counts[cat]++
	}

	var parts []string
	for _, cat := range stepCategoryOrder {
		n := counts[cat]
		if n == 0 {
			continue
		}
		if cat == "other" {
			if lbl := otherStepsLabel(others); lbl != "" {
				parts = append(parts, lbl)
				continue
			}
		}
		parts = append(parts, stepPhrase(cat, n))
	}
	return capitalizeFirst(strings.Join(parts, ", "))
}

func otherStepsLabel(others []*core.ToolCall) string {
	if len(others) == 0 {
		return ""
	}
	if len(others) == 1 {
		if s := strings.TrimSpace(others[0].Summary); s != "" {
			return truncateInline(collapseWhitespace(s), 56)
		}
		return prettyStepToolName(others[0].Name)
	}
	first := prettyStepToolName(others[0].Name)
	if first == "" {
		return ""
	}
	for _, t := range others[1:] {
		if prettyStepToolName(t.Name) != first {
			return ""
		}
	}
	return first + " ×" + strconv.Itoa(len(others))
}

func isStandaloneTool(t *core.ToolCall) bool {
	if t == nil {
		return false
	}
	switch t.Name {
	case "Agent", "Task", "AskUserQuestion", "ask_user_question":
		return true
	default:
		return false
	}
}

func isStepItem(it core.ChatItem) bool {
	return it.Kind == core.ItemTool && it.Tool != nil && !isStandaloneTool(it.Tool)
}

func isActivityItem(it core.ChatItem) bool {
	return isStepItem(it) || it.Kind == core.ItemThinking
}

// GroupItems folds contiguous runs of thinking and step tool calls between
// messages into deterministic StepGroups with summaries and duration spans.
func GroupItems(items []core.ChatItem) []StepGroup {
	if len(items) == 0 {
		return nil
	}
	var rawGroups [][]core.ChatItem
	for _, it := range items {
		if n := len(rawGroups); isActivityItem(it) && n > 0 && isActivityItem(rawGroups[n-1][0]) {
			rawGroups[n-1] = append(rawGroups[n-1], it)
		} else {
			rawGroups = append(rawGroups, []core.ChatItem{it})
		}
	}

	out := make([]StepGroup, 0, len(rawGroups))
	for i, grp := range rawGroups {
		var tools []*core.ToolCall
		thoughtCount := 0
		hasError := false
		running := false
		for j := range grp {
			switch grp[j].Kind {
			case core.ItemTool:
				if grp[j].Tool != nil {
					tools = append(tools, grp[j].Tool)
					if grp[j].Tool.IsError {
						hasError = true
					}
					if !grp[j].Tool.Done {
						running = true
					}
				}
			case core.ItemThinking:
				thoughtCount++
			}
		}

		isSteps := len(tools) > 0
		var nextTime time.Time
		if i+1 < len(rawGroups) && len(rawGroups[i+1]) > 0 {
			nextTime = rawGroups[i+1][0].Time
		}
		dur := StepGroupDuration(grp, nextTime)

		summary := ""
		if isSteps {
			summary = SummarizeSteps(tools)
		}
		out = append(out, StepGroup{
			StepGroup: core.StepGroup{
				Items:    grp,
				Summary:  summary,
				Duration: dur,
				HasError: hasError,
				Running:  running,
			},
			IsSteps:      isSteps,
			DurationText: FormatDuration(dur),
			ThoughtCount: thoughtCount,
			ToolCount:    len(tools),
		})
	}
	return out
}

// StepGroupDuration computes the elapsed span of a step group from its first
// timestamped item to either the next item's timestamp (when available) or the
// last timestamped item/tool finish in the group.
func StepGroupDuration(items []core.ChatItem, nextTime time.Time) time.Duration {
	var first, last time.Time
	for _, it := range items {
		t := it.Time
		if it.Tool != nil {
			if !it.Tool.StartedAt.IsZero() && (t.IsZero() || it.Tool.StartedAt.Before(t)) {
				t = it.Tool.StartedAt
			}
			if !it.Tool.FinishedAt.IsZero() && it.Tool.FinishedAt.After(last) {
				last = it.Tool.FinishedAt
			}
		}
		if t.IsZero() {
			continue
		}
		if first.IsZero() || t.Before(first) {
			first = t
		}
		if last.IsZero() || t.After(last) {
			last = t
		}
	}
	if first.IsZero() {
		return 0
	}
	end := last
	if !nextTime.IsZero() && nextTime.After(end) {
		end = nextTime
	}
	if end.Before(first) {
		return 0
	}
	return end.Sub(first)
}

// FormatDuration formats a step-group duration in Alma's compact tabular style
// ("12s", "4m 00s", "1h 02m"). Returns "" for durations under 1 second.
func FormatDuration(d time.Duration) string {
	return core.FormatStepDuration(d)
}
