package transcript

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"alma-herdr/core"
)

// ToolDetailKind classifies how a tool call's expanded details should render.
type ToolDetailKind string

const (
	DetailFields    ToolDetailKind = "fields"
	DetailCode      ToolDetailKind = "code"
	DetailDiff      ToolDetailKind = "diff"
	DetailMultiDiff ToolDetailKind = "multi_diff"
	DetailTodos     ToolDetailKind = "todos"
	DetailAsk       ToolDetailKind = "ask"
)

// ToolDetail is the structured, UI-ready breakdown of a tool call's inputs.
// It extracts file paths, commands, URLs, diffs, todos, questions, or readable
// key-value fields so the UI never displays raw JSON blobs.
type ToolDetail struct {
	Kind      ToolDetailKind   `json:"kind"`
	Gist      string           `json:"gist,omitempty"`
	FilePath  string           `json:"file_path,omitempty"`
	Command   string           `json:"command,omitempty"`
	URL       string           `json:"url,omitempty"`
	Language  string           `json:"language,omitempty"`
	Code      string           `json:"code,omitempty"`
	Diffs     []DiffHunk       `json:"diffs,omitempty"`
	Todos     []core.TodoItem  `json:"todos,omitempty"`
	Questions []AskQuestion    `json:"questions,omitempty"`
	Fields    []core.ToolField `json:"fields,omitempty"`
}

// ToolSummary builds the concise one-line summary for a tool call.
func ToolSummary(name string, input map[string]any) string {
	str := func(k string) string { return strField(input, k) }
	s := ""
	switch name {
	case "Bash":
		s = firstNonEmpty(str("description"), str("command"))
	case "Read", "Edit", "Write", "MultiEdit", "NotebookEdit":
		s = firstNonEmpty(str("file_path"), str("notebook_path"), str("path"))
	case "apply_patch":
		if patch := str("patch"); patch != "" {
			if hunks := ParseCodexPatch(patch); len(hunks) > 0 {
				seen := map[string]bool{}
				var names []string
				for _, h := range hunks {
					if h.FilePath != "" && !seen[h.FilePath] {
						seen[h.FilePath] = true
						names = append(names, h.FilePath)
					}
				}
				if len(names) == 1 {
					s = names[0]
				} else if len(names) > 1 {
					s = fmt.Sprintf("%s +%d files", names[0], len(names)-1)
				}
			}
		}
	case "Grep", "Glob":
		s = firstNonEmpty(str("pattern"), str("query"))
	case "WebFetch":
		s = str("url")
	case "WebSearch":
		s = str("query")
	case "Agent", "Task":
		s = str("description")
	case "Skill":
		s = str("skill")
	case "TodoWrite", "todo_write", "todowrite", "update_plan", "update_steps":
		s = planSummary(coalesceAny(input["todos"], input["plan"], input["steps"]))
	case "AskUserQuestion", "ask_user_question":
		if qs := ParseAskQuestions(input); len(qs) > 0 {
			s = qs[0].Question
		}
	case "TaskStop", "TaskOutput", "KillShell", "BashOutput":
		s = firstNonEmpty(str("task_id"), str("shell_id"), str("bash_id"))
		if idx := strings.LastIndex(s, "/"); idx >= 0 {
			s = s[idx+1:]
		}
	case "SendMessage":
		s = firstNonEmpty(str("summary"), str("message"))
	case "invoke_subagent":
		s = firstNonEmpty(str("Role"), str("Prompt"))
	case "schedule":
		s = str("Prompt")
	default:
		for _, k := range []string{"description", "title", "command", "query", "url", "path", "file_path", "pattern", "name", "prompt", "message", "question", "action", "i"} {
			if s = str(k); s != "" {
				break
			}
		}
		if s == "" {
			s = scriptArg(str("input"))
		}
	}
	return truncateText(collapseWhitespace(s), 160)
}

// ToolGist returns the clean mono gist string displayed on a single tool row.
func ToolGist(t *core.ToolCall) string {
	if t == nil {
		return ""
	}
	if u := strField(t.Input, "url"); u != "" && strings.Contains(strings.ToLower(t.Name), "fetch") {
		return u
	}
	if t.Summary != "" {
		return t.Summary
	}
	return ToolSummary(t.Name, t.Input)
}

// enrichToolCall populates Summary, FilePath, Command, Diff, and clean Fields
// directly on core.ToolCall so UI components never render raw JSON.
func enrichToolCall(t *core.ToolCall) {
	if t == nil {
		return
	}
	if t.Summary == "" {
		t.Summary = ToolSummary(t.Name, t.Input)
	}
	detail := ExtractToolDetail(t)
	if detail.FilePath != "" {
		t.FilePath = detail.FilePath
	}
	if detail.Command != "" {
		t.Command = detail.Command
	}
	if len(detail.Diffs) > 0 {
		first := detail.Diffs[0]
		t.Diff = &core.ToolDiff{
			Path:      firstNonEmpty(first.FilePath, t.FilePath),
			OldString: first.OldString,
			NewString: first.NewString,
		}
		if t.Name == "apply_patch" {
			t.Diff.Unified = strField(t.Input, "patch")
		}
	} else {
		t.Diff = nil
	}
	if len(detail.Fields) > 0 {
		t.Fields = detail.Fields
	} else {
		t.Fields = extractToolFields(t.Input, detail.Gist)
	}
}

// ExtractToolDetail converts a ToolCall's inputs into structured UI details
// (code block, diff hunks, todo list, questions, or readable key-value fields),
// never returning raw JSON.
func ExtractToolDetail(t *core.ToolCall) ToolDetail {
	if t == nil {
		return ToolDetail{Kind: DetailFields}
	}
	in := t.Input
	gist := ToolGist(t)
	filePath := firstNonEmpty(strField(in, "file_path"), strField(in, "notebook_path"), strField(in, "path"))
	urlVal := strField(in, "url")
	cmdVal := strField(in, "command")

	d := ToolDetail{
		Kind:     DetailFields,
		Gist:     gist,
		FilePath: filePath,
		Command:  cmdVal,
		URL:      urlVal,
	}

	switch t.Name {
	case "Bash":
		if cmdVal != "" {
			d.Kind = DetailCode
			d.Language = "bash"
			d.Code = cmdVal
			return d
		}
	case "Edit":
		oldS := strField(in, "old_string")
		newS := strField(in, "new_string")
		d.Kind = DetailDiff
		if oldS != "" || newS != "" {
			d.Diffs = []DiffHunk{{FilePath: filePath, OldString: oldS, NewString: newS}}
		}
		return d
	case "MultiEdit":
		d.Kind = DetailMultiDiff
		for _, raw := range asSlice(in["edits"]) {
			m := asMap(raw)
			if m == nil {
				continue
			}
			fp := firstNonEmpty(strField(m, "file_path"), filePath)
			d.Diffs = append(d.Diffs, DiffHunk{
				FilePath:  fp,
				OldString: strField(m, "old_string"),
				NewString: strField(m, "new_string"),
			})
		}
		if len(d.Diffs) > 0 && d.FilePath == "" {
			d.FilePath = d.Diffs[0].FilePath
		}
		return d
	case "apply_patch":
		if patch := strField(in, "patch"); patch != "" {
			hunks := ParseCodexPatch(patch)
			if len(hunks) > 0 {
				d.Diffs = hunks
				if d.FilePath == "" {
					d.FilePath = hunks[0].FilePath
				}
				if len(hunks) == 1 {
					d.Kind = DetailDiff
				} else {
					d.Kind = DetailMultiDiff
				}
				return d
			}
			d.Kind = DetailCode
			d.Language = "diff"
			d.Code = patch
			return d
		}
	case "Write":
		if content := strField(in, "content"); content != "" {
			lang := strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), ".")
			if lang == "" {
				lang = "text"
			}
			d.Kind = DetailCode
			d.Language = lang
			d.Code = content
			return d
		}
	case "TodoWrite", "todo_write", "todowrite", "update_plan", "update_steps":
		if todos, ok := ExtractTodosFromTool(t); ok {
			d.Kind = DetailTodos
			d.Todos = todos
			return d
		}
	case "AskUserQuestion", "ask_user_question":
		if qs := ParseAskQuestions(in); len(qs) > 0 {
			d.Kind = DetailAsk
			d.Questions = qs
			return d
		}
	case "eval":
		if code := strField(in, "code"); code != "" {
			lang := strings.ToLower(strField(in, "language"))
			switch lang {
			case "py":
				lang = "python"
			case "js":
				lang = "javascript"
			case "":
				lang = "text"
			}
			d.Kind = DetailCode
			d.Language = lang
			d.Code = code
			return d
		}
	}

	d.Fields = extractToolFields(in, gist)
	return d
}

func isMonoFieldKey(k string) bool {
	switch strings.ToLower(k) {
	case "file_path", "path", "notebook_path", "command", "cmd", "url", "pattern", "glob", "cwd", "workdir", "task_id", "shell_id":
		return true
	default:
		return false
	}
}

func extractToolFields(in map[string]any, shownGist string) []core.ToolField {
	if len(in) == 0 {
		return nil
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var fields []core.ToolField
	for _, k := range keys {
		v := in[k]
		if v == nil {
			continue
		}
		val := formatCleanValue(v)
		if val == "" || val == shownGist {
			continue
		}
		fields = append(fields, core.ToolField{
			Key:   k,
			Value: truncateInline(val, 2000),
			Mono:  isMonoFieldKey(k),
		})
	}
	return fields
}

func formatCleanValue(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case []any:
		var parts []string
		for _, el := range x {
			if s := formatCleanValue(el); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			if s := formatCleanValue(x[k]); s != "" {
				parts = append(parts, k+": "+s)
			}
		}
		return strings.Join(parts, "; ")
	default:
		return ""
	}
}

func planSummary(v any) string {
	list := asSlice(v)
	if len(list) == 0 {
		return ""
	}
	done := 0
	for _, raw := range list {
		m := asMap(raw)
		if m == nil {
			continue
		}
		text := firstNonEmpty(strField(m, "content"), strField(m, "step"), strField(m, "title"))
		status := strField(m, "status")
		if status == "in_progress" && strings.TrimSpace(text) != "" {
			return text
		}
		if status == "completed" || status == "done" {
			done++
		}
	}
	return strconv.Itoa(done) + "/" + strconv.Itoa(len(list))
}

func scriptArg(code string) string {
	if code == "" {
		return ""
	}
	m := reScriptArg.FindStringSubmatchIndex(code)
	if m == nil {
		return ""
	}
	if m[2] >= 0 {
		raw := code[m[2]:m[3]]
		var unq string
		if json.Unmarshal([]byte(`"`+raw+`"`), &unq) == nil {
			return unq
		}
		return raw
	}
	if m[4] >= 0 {
		return code[m[4]:m[5]]
	}
	if m[6] >= 0 {
		return code[m[6]:m[7]]
	}
	return ""
}

func coalesceAny(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

// TrimInput clamps oversized tool input strings (4000), arrays (50), and
// nested depth (3) so transcripts stay bounded in memory.
func TrimInput(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if v == nil {
			continue
		}
		out[k] = trimValue(v, 0)
	}
	return out
}

func trimValue(v any, depth int) any {
	switch x := v.(type) {
	case string:
		return truncateText(x, 4000)
	case []any:
		if depth > 3 {
			return "…"
		}
		if len(x) > 50 {
			x = x[:50]
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = trimValue(e, depth+1)
		}
		return out
	case map[string]any:
		if depth > 3 {
			return "…"
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = trimValue(e, depth+1)
		}
		return out
	default:
		return v
	}
}

// ExtractTodosFromTool extracts a todo list from a known todo/plan tool call.
func ExtractTodosFromTool(t *core.ToolCall) ([]core.TodoItem, bool) {
	return core.ExtractTodosFromTool(t)
}

// ExtractTodos returns the latest todo list found in items.
func ExtractTodos(items []core.ChatItem) ([]core.TodoItem, bool) {
	return core.ExtractTodosFromItems(items)
}

// userItems normalizes raw user text into user, notice (command / task / interrupted),
// or teammate ChatItems.
func userItems(id string, when time.Time, raw string, images []core.ChatImage) []core.ChatItem {
	text := trimSpace(stripReminders(raw))
	if mates := teammateItems(id, when, text); len(mates) > 0 {
		return mates
	}
	if cmds, ok := commandItems(id, when, text); ok {
		return cmds
	}
	if m := rePiSkill.FindStringSubmatch(text); m != nil {
		out := []core.ChatItem{{
			ID:      id + ":skill",
			Kind:    core.ItemNotice,
			Time:    when,
			Text:    "/skill:" + m[1],
			Command: "input",
		}}
		if it, ok := singleUserItem(id, when, trimSpace(m[2]), images); ok {
			out = append(out, it)
		}
		return out
	}
	if it, ok := singleUserItem(id, when, text, images); ok {
		return []core.ChatItem{it}
	}
	return nil
}

func userItem(id string, when time.Time, raw string, images []core.ChatImage) (core.ChatItem, bool) {
	items := userItems(id, when, raw, images)
	if len(items) == 0 {
		return core.ChatItem{}, false
	}
	return items[0], true
}

func teammateItems(id string, when time.Time, text string) []core.ChatItem {
	if !reTeammateStart.MatchString(text) {
		return nil
	}
	var out []core.ChatItem
	for _, m := range reTeammate.FindAllStringSubmatch(text, -1) {
		attrs := map[string]string{}
		for _, a := range reAttr.FindAllStringSubmatch(m[1], -1) {
			attrs[a[1]] = a[2]
		}
		body := trimSpace(m[2])
		summary := trimSpace(attrs["summary"])
		from := trimSpace(attrs["teammate_id"])
		if strings.HasPrefix(body, "{") {
			var obj map[string]any
			if json.Unmarshal([]byte(body), &obj) == nil && obj != nil {
				b := firstNonEmpty(
					trimSpace(strField(obj, "result")),
					trimSpace(strField(obj, "message")),
					trimSpace(strField(obj, "content")),
					trimSpace(strField(obj, "text")),
					trimSpace(strField(obj, "summary")),
					trimSpace(strField(obj, "reason")),
				)
				if b == "" {
					b = strings.ReplaceAll(trimSpace(strField(obj, "type")), "_", " ")
				}
				body = b
				if summary == "" {
					summary = trimSpace(strField(obj, "summary"))
				}
				if from == "" {
					from = trimSpace(strField(obj, "from"))
				}
			}
		}
		if summary == body {
			summary = ""
		}
		iid := blockID(id, len(out))
		out = append(out, core.ChatItem{
			ID:      iid,
			Kind:    core.ItemTeammate,
			Time:    when,
			From:    from,
			Summary: summary,
			Text:    truncateText(body, 8000),
		})
	}
	return out
}

func commandItems(id string, when time.Time, text string) ([]core.ChatItem, bool) {
	name := reCommandName.FindStringSubmatch(text)
	printed := reCommandOut.FindStringSubmatch(text)
	if name == nil && printed == nil {
		return nil, false
	}
	var out []core.ChatItem
	if name != nil {
		cmd := trimSpace(name[1])
		if cmd != "" && !strings.HasPrefix(cmd, "/") {
			cmd = "/" + cmd
		}
		if args := reCommandArgs.FindStringSubmatch(text); args != nil && trimSpace(args[1]) != "" {
			cmd += " " + trimSpace(args[1])
		}
		if cmd != "" {
			out = append(out, core.ChatItem{
				ID:      id,
				Kind:    core.ItemNotice,
				Time:    when,
				Text:    cmd,
				Command: "input",
			})
		}
	}
	if printed != nil {
		body := StripANSI(printed[1])
		body = strings.ReplaceAll(body, "\r\n", "\n")
		body = strings.ReplaceAll(body, "\r", "\n")
		body = trimLineEnds(body)
		body = strings.TrimRight(strings.TrimLeft(body, "\n"), " \t\n")
		if trimSpace(body) != "" {
			oid := id
			if len(out) > 0 {
				oid = id + ":out"
			}
			out = append(out, core.ChatItem{
				ID:      oid,
				Kind:    core.ItemNotice,
				Time:    when,
				Text:    truncateText(body, 8000),
				Command: "output",
			})
		}
	}
	return out, true
}

func singleUserItem(id string, when time.Time, text string, images []core.ChatImage) (core.ChatItem, bool) {
	if m := reTaskSummary.FindStringSubmatch(text); m != nil {
		return core.ChatItem{
			ID:   id,
			Kind: core.ItemNotice,
			Time: when,
			Text: trimSpace(unescapeXML(m[1])),
		}, true
	}
	if m := reAnyTag.FindStringSubmatch(text); m != nil && strings.Contains(text, "</"+m[1]+">") {
		return core.ChatItem{}, false
	}
	if strings.HasPrefix(text, "[Request interrupted") {
		return core.ChatItem{
			ID:   id,
			Kind: core.ItemNotice,
			Time: when,
			Text: "Interrupted",
		}, true
	}
	if text == "" && len(images) == 0 {
		return core.ChatItem{}, false
	}
	return core.ChatItem{
		ID:     id,
		Kind:   core.ItemUser,
		Time:   when,
		Text:   text,
		Images: images,
	}, true
}

// setToolResult populates result fields on a ToolCall consistently across parsers.
func setToolResult(tool *core.ToolCall, text string, images []core.ChatImage, isError bool, finishedAt time.Time) {
	if tool == nil {
		return
	}
	if text != "" {
		tool.Result = truncateText(text, 6000)
		tool.HasResult = true
	}
	if len(images) > 0 {
		tool.ResultImages = images
	}
	tool.IsError = isError
	tool.Done = true
	if !finishedAt.IsZero() {
		tool.FinishedAt = finishedAt
	}
}

func cloneChatItem(it *core.ChatItem) core.ChatItem {
	c := *it
	if len(it.Images) > 0 {
		c.Images = append([]core.ChatImage(nil), it.Images...)
	}
	if it.Tool != nil {
		tc := *it.Tool
		if it.Tool.Input != nil {
			tc.Input = make(map[string]any, len(it.Tool.Input))
			for k, v := range it.Tool.Input {
				tc.Input[k] = v
			}
		}
		if len(it.Tool.Fields) > 0 {
			tc.Fields = append([]core.ToolField(nil), it.Tool.Fields...)
		}
		if it.Tool.Diff != nil {
			d := *it.Tool.Diff
			tc.Diff = &d
		}
		if len(it.Tool.ResultImages) > 0 {
			tc.ResultImages = append([]core.ChatImage(nil), it.Tool.ResultImages...)
		}
		c.Tool = &tc
	}
	return c
}
