package transcript

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"alma-herdr/core"
)

const agyAskTool = "ask_user_question"

var (
	reAgyCallStep    = regexp.MustCompile(`^agy:(\d+):(\d+)$`)
	reAgyRequest     = regexp.MustCompile(`(?s)<USER_REQUEST>\r?\n?(.*?)\r?\n?</USER_REQUEST>`)
	reAgyRequestTop  = regexp.MustCompile(`^\s*<USER_REQUEST>\r?\n?`)
	reAgyMeta        = regexp.MustCompile(`<ADDITIONAL_METADATA>(?s:.*?)(?:</ADDITIONAL_METADATA>|$)|<USER_SETTINGS_CHANGE>(?s:.*?)(?:</USER_SETTINGS_CHANGE>|$)`)
	reAgyResultHead  = regexp.MustCompile(`^(?:(?:Created|Completed) At: [^\n]*\n)+\n?`)
	reAgyFirstStep   = regexp.MustCompile(`^\s*\{\s*"step_index"\s*:\s*(\d+)`)
	reAgyTruncMarker = regexp.MustCompile(`<truncated \d+ bytes>`)
	reAgyMCP         = regexp.MustCompile(`(?s)^mcp_([^_]+)_(.+)$`)
	reAgyNameLevel   = regexp.MustCompile(`^(.+?)\s*\(([A-Za-z]+)\)$`)
	reAgyIDLevel     = regexp.MustCompile(`^(.+)-([a-z]+)$`)
	reAgySlug        = regexp.MustCompile(`[^a-z0-9]+`)
	reAgySelection   = regexp.MustCompile("The user changed setting `Model Selection` from [\\s\\S]*? to ([^\\n<.]+?)\\.(?: |\\n|<|$)")
)

var agyEffortLevels = map[string]bool{
	"low": true, "medium": true, "high": true, "xhigh": true, "max": true,
}

// AgyParser implements Parser for Antigravity CLI transcript.jsonl /
// transcript_full.jsonl files.
type AgyParser struct{}

// NewAgyParser returns the Antigravity CLI Parser.
func NewAgyParser() *AgyParser { return &AgyParser{} }

func (a *AgyParser) Agent() core.AgentKind { return core.AgentAgy }

// AgyFullPath returns the sibling transcript_full.jsonl path for a compact
// transcript.jsonl file.
func AgyFullPath(transcriptPath string) string {
	if transcriptPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(transcriptPath), "transcript_full.jsonl")
}

// ParseLines parses Antigravity CLI transcript JSONL steps (`USER_INPUT`,
// `PLANNER_RESPONSE`, `GENERIC`, `ERROR_MESSAGE`, `CHECKPOINT`), dropping
// rewound branches via a reverse-floor pass and resolving truncated steps from
// sibling `transcript_full.jsonl` when present.
func (a *AgyParser) ParseLines(buf []byte, state *ParseState) []core.ChatItem {
	type rawStepLine struct {
		raw  []byte
		step float64
	}
	var lines []rawStepLine
	eachLine(buf, func(line []byte, _ int) {
		lines = append(lines, rawStepLine{raw: line, step: agyStepOf(line)})
	})

	// Reverse-floor pass: drop steps superseded by a later /rewind.
	floor := math.Inf(1)
	keep := make([]bool, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		s := lines[i].step
		keep[i] = s >= 0 && s < floor
		if s >= 0 && s < floor {
			floor = s
		}
	}

	var fullIndex map[string]map[string]any
	var fullByStep map[string]map[string]any
	fullLoaded := false
	resolveFull := func(e map[string]any) map[string]any {
		if state == nil || state.Path == "" {
			return e
		}
		if !fullLoaded {
			fullLoaded = true
			fullIndex, fullByStep = loadAgyFullIndex(AgyFullPath(state.Path))
		}
		if len(fullIndex) == 0 && len(fullByStep) == 0 {
			return e
		}
		si, _ := floatField(e, "step_index")
		typ := strField(e, "type")
		at := strField(e, "created_at")
		if hit, ok := fullIndex[agyStepKey(si, typ, at)]; ok {
			return hit
		}
		if hit, ok := fullByStep[agyStepTypeKey(si, typ)]; ok {
			return hit
		}
		return e
	}

	// Restore any open tool calls from the latest previous PLANNER_RESPONSE.
	var waiting []*core.ChatItem
	acc := newParseAccum(state)
	if state != nil && len(state.Tools) > 0 {
		lastStep := -1
		type openEntry struct {
			item *core.ChatItem
			step int
			idx  int
		}
		var open []openEntry
		for _, it := range state.Tools {
			if it.Tool == nil || it.Tool.Done {
				continue
			}
			m := reAgyCallStep.FindStringSubmatch(it.Tool.ID)
			if m == nil {
				continue
			}
			st, _ := strconv.Atoi(m[1])
			idx, _ := strconv.Atoi(m[2])
			open = append(open, openEntry{item: it, step: st, idx: idx})
			if st > lastStep {
				lastStep = st
			}
		}
		sort.SliceStable(open, func(i, j int) bool { return open[i].idx < open[j].idx })
		for _, o := range open {
			if o.step == lastStep {
				waiting = append(waiting, o.item)
			}
		}
	}

	for i, l := range lines {
		if !keep[i] {
			continue
		}
		var e map[string]any
		if json.Unmarshal(l.raw, &e) != nil || e == nil {
			continue
		}
		si, ok := floatField(e, "step_index")
		if !ok {
			continue
		}
		if agyStepTruncated(e) {
			e = resolveFull(e)
			si, _ = floatField(e, "step_index")
		}

		id := "agy:" + strconv.FormatInt(int64(si), 10)
		when := parseTime(strField(e, "created_at"))

		switch strField(e, "type") {
		case "USER_INPUT":
			if text := AgyUserText(strField(e, "content")); text != "" {
				acc.push(core.ChatItem{
					ID:   id,
					Kind: core.ItemUser,
					Time: when,
					Text: text,
				})
			}
		case "PLANNER_RESPONSE":
			waiting = nil
			if thinking := trimSpace(strField(e, "thinking")); thinking != "" {
				acc.push(core.ChatItem{
					ID:   id + ":thinking",
					Kind: core.ItemThinking,
					Time: when,
					Text: truncateText(thinking, 8000),
				})
			}
			if text := trimSpace(strField(e, "content")); text != "" {
				acc.push(core.ChatItem{
					ID:   id,
					Kind: core.ItemAssistant,
					Time: when,
					Text: text,
				})
			}
			for ci, rawCall := range asSlice(e["tool_calls"]) {
				c := asMap(rawCall)
				if c == nil {
					continue
				}
				rawArgs := asMap(c["args"])
				name, input := normalizeAgyTool(strField(c, "name"), rawArgs)
				callID := id + ":" + strconv.Itoa(ci)
				summary := agyActionSummary(rawArgs)
				if summary == "" {
					summary = ToolSummary(name, input)
				}
				trimmed := TrimInput(input)
				tc := &core.ToolCall{
					ID:        callID,
					Name:      name,
					Summary:   summary,
					Input:     trimmed,
					Done:      false,
					StartedAt: when,
				}
				enrichToolCall(tc)
				pushed := acc.pushTool(core.ChatItem{
					ID:   callID,
					Kind: core.ItemTool,
					Time: when,
					Tool: tc,
				})
				waiting = append(waiting, pushed)
			}
		case "GENERIC":
			if len(waiting) == 0 {
				continue
			}
			item := waiting[0]
			waiting = waiting[1:]
			if item == nil || item.Tool == nil {
				continue
			}
			// Re-emit if the tool call came from an earlier incremental read.
			if acc.local[item.Tool.ID] == nil && !acc.emitted[item.ID] {
				acc.emitted[item.ID] = true
				acc.out = append(acc.out, item)
			}
			rawRes := firstNonEmpty(strField(e, "content"), strField(e, "error"))
			res := stripAgyResultHead(rawRes)
			isErr := strField(e, "status") == "ERROR"
			if item.Tool.Name == agyAskTool && !isErr {
				res = FormatAgyAnswers(res, item.Tool.Input)
			}
			setToolResult(item.Tool, res, nil, isErr, when)
		case "ERROR_MESSAGE":
			if msg := trimSpace(strField(e, "error")); msg != "" {
				acc.push(core.ChatItem{
					ID:   id,
					Kind: core.ItemNotice,
					Time: when,
					Text: truncateText(msg, 2000),
				})
			}
		case "CHECKPOINT":
			acc.push(core.ChatItem{
				ID:   id,
				Kind: core.ItemNotice,
				Time: when,
				Text: "Context compacted",
			})
		}
	}

	return acc.finish()
}

func agyStepOf(line []byte) float64 {
	head := line
	if len(head) > 64 {
		head = head[:64]
	}
	if m := reAgyFirstStep.FindSubmatch(head); m != nil {
		if n, err := strconv.ParseFloat(string(m[1]), 64); err == nil {
			return n
		}
	}
	if !bytes.Contains(line, []byte(`"step_index"`)) {
		return -1
	}
	var e map[string]any
	if json.Unmarshal(line, &e) != nil {
		return -1
	}
	if n, ok := floatField(e, "step_index"); ok {
		return n
	}
	return -1
}

func agyStepKey(step float64, typ, at string) string {
	return strconv.FormatInt(int64(step), 10) + "|" + typ + "|" + at
}

func agyStepTypeKey(step float64, typ string) string {
	return strconv.FormatInt(int64(step), 10) + "|" + typ
}

func agyStepTruncated(e map[string]any) bool {
	if tf := asSlice(e["truncated_fields"]); len(tf) > 0 {
		return true
	}
	if tf := asMap(e["truncated_fields"]); len(tf) > 0 {
		return true
	}
	for _, k := range []string{"content", "thinking", "error"} {
		if s := strField(e, k); strings.Contains(s, "<truncated ") && reAgyTruncMarker.MatchString(s) {
			return true
		}
	}
	for _, rawCall := range asSlice(e["tool_calls"]) {
		args := asMap(asMap(rawCall)["args"])
		for _, v := range args {
			if s, ok := v.(string); ok && strings.Contains(s, "<truncated ") && reAgyTruncMarker.MatchString(s) {
				return true
			}
		}
	}
	return false
}

func loadAgyFullIndex(fullPath string) (map[string]map[string]any, map[string]map[string]any) {
	b, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, nil
	}
	exact := map[string]map[string]any{}
	byStep := map[string]map[string]any{}
	eachLine(b, func(line []byte, _ int) {
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return
		}
		si, ok := floatField(e, "step_index")
		if !ok {
			return
		}
		typ := strField(e, "type")
		at := strField(e, "created_at")
		exact[agyStepKey(si, typ, at)] = e
		byStep[agyStepTypeKey(si, typ)] = e
	})
	return exact, byStep
}

// AgyUserText extracts the user prompt inside <USER_REQUEST>, stripping
// Antigravity metadata and settings-change tags.
func AgyUserText(raw string) string {
	if m := reAgyRequest.FindStringSubmatch(raw); m != nil {
		return trimSpace(m[1])
	}
	t := reAgyRequestTop.ReplaceAllLiteralString(raw, "")
	t = reAgyMeta.ReplaceAllLiteralString(t, "")
	t = strings.ReplaceAll(t, "</USER_REQUEST>", "")
	return trimSpace(t)
}

func stripAgyResultHead(raw string) string {
	if loc := reAgyResultHead.FindStringIndex(raw); loc != nil {
		raw = raw[loc[1]:]
	}
	return trimSpace(raw)
}

func decodeAgyArg(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	var parsed any
	if json.Unmarshal([]byte(s), &parsed) == nil {
		return parsed
	}
	if strings.HasPrefix(s, `"`) {
		return strings.TrimSuffix(s[1:], `"`)
	}
	return s
}

func agyActionSummary(rawArgs map[string]any) string {
	if rawArgs == nil {
		return ""
	}
	if s, ok := decodeAgyArg(rawArgs["toolAction"]).(string); ok && trimSpace(s) != "" {
		return truncateText(trimSpace(s), 160)
	}
	return ""
}

func normalizeAgyTool(name string, rawArgs map[string]any) (string, map[string]any) {
	a := map[string]any{}
	var summary string
	for k, v := range rawArgs {
		if k == "toolAction" {
			continue
		}
		if k == "toolSummary" {
			if s, ok := decodeAgyArg(v).(string); ok {
				summary = s
			}
			continue
		}
		a[k] = decodeAgyArg(v)
	}
	av := func(k string) any { return a[k] }
	str := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := a[k].(string); ok && s != "" {
				return s
			}
		}
		return ""
	}

	switch name {
	case "run_command":
		out := map[string]any{"command": str("CommandLine", "command")}
		if summary != "" {
			out["description"] = summary
		}
		if cwd := str("Cwd"); cwd != "" {
			out["cwd"] = cwd
		}
		return "Bash", out
	case "view_file", "read_file":
		out := map[string]any{"file_path": str("Path", "AbsolutePath", "TargetFile", "path")}
		if start, ok1 := floatField(a, "StartLine"); ok1 {
			out["offset"] = start
			if end, ok2 := floatField(a, "EndLine"); ok2 && end >= start {
				out["limit"] = end - start + 1
			}
		}
		return "Read", out
	case "write_to_file", "write_file":
		return "Write", map[string]any{
			"file_path": str("Path", "TargetFile"),
			"content":   str("Content", "CodeContent"),
		}
	case "replace_file_content", "edit_file":
		file := str("Path", "TargetFile")
		if list := asSlice(av("Edits")); len(list) > 0 {
			edits := make([]any, 0, len(list))
			for _, raw := range list {
				m := asMap(raw)
				edits = append(edits, map[string]any{
					"old_string": strField(m, "Target"),
					"new_string": strField(m, "Replacement"),
				})
			}
			return "MultiEdit", map[string]any{"file_path": file, "edits": edits}
		}
		return "Edit", map[string]any{
			"file_path":  file,
			"old_string": str("Target", "TargetContent"),
			"new_string": str("Replacement", "ReplacementContent"),
		}
	case "multi_replace_file_content":
		chunks := asSlice(av("ReplacementChunks"))
		edits := make([]any, 0, len(chunks))
		for _, raw := range chunks {
			m := asMap(raw)
			edits = append(edits, map[string]any{
				"old_string": strField(m, "TargetContent"),
				"new_string": strField(m, "ReplacementContent"),
			})
		}
		return "MultiEdit", map[string]any{"file_path": str("TargetFile"), "edits": edits}
	case "manage_task":
		switch str("Action") {
		case "kill", "kill_all":
			return "TaskStop", map[string]any{"task_id": str("TaskId")}
		case "status":
			return "TaskOutput", map[string]any{"task_id": str("TaskId")}
		}
		return "manage_task", map[string]any{"action": str("Action"), "task_id": str("TaskId")}
	case "send_message":
		return "SendMessage", map[string]any{"to": str("Recipient"), "message": str("Message")}
	case "call_mcp_tool":
		server := str("ServerName")
		tool := str("ToolName")
		if server != "" && tool != "" {
			args := asMap(av("Arguments"))
			if args == nil {
				args = map[string]any{}
			}
			return "mcp__" + server + "__" + tool, args
		}
		return name, a
	case "search_web":
		return "WebSearch", map[string]any{"query": str("query", "Query")}
	case "read_url_content":
		return "WebFetch", map[string]any{"url": str("Url", "url")}
	case "grep_search":
		return "Grep", map[string]any{
			"pattern": str("Query", "query"),
			"path":    str("SearchPath", "SearchDirectory"),
		}
	case "find_by_name":
		return "Glob", map[string]any{
			"pattern": str("Pattern"),
			"path":    str("SearchDirectory"),
		}
	case "ask_question":
		qs := ParseAskQuestions(a)
		return agyAskTool, map[string]any{"questions": askQuestionsToInput(qs)}
	}
	if m := reAgyMCP.FindStringSubmatch(name); m != nil && !strings.HasPrefix(name, "mcp__") {
		return "mcp__" + m[1] + "__" + m[2], a
	}
	if name == "" {
		name = "tool"
	}
	return name, a
}

// AgyModelOf splits an Antigravity display label ("Gemini 4 Neon (High)") into
// (model, effort).
func AgyModelOf(label string) (model, effort string) {
	name := trimSpace(label)
	if m := reAgyNameLevel.FindStringSubmatch(name); m != nil {
		lvl := strings.ToLower(m[2])
		if agyEffortLevels[lvl] {
			return trimSpace(m[1]), lvl
		}
	}
	return name, ""
}

// AgyModelIDOf splits an Antigravity model ID ("gemini-4-neon-high") into
// (model, effort).
func AgyModelIDOf(id string) (model, effort string) {
	t := trimSpace(id)
	if m := reAgyIDLevel.FindStringSubmatch(t); m != nil && agyEffortLevels[m[2]] {
		return m[1], m[2]
	}
	return t, ""
}

func agySlug(label string) string {
	return strings.Trim(reAgySlug.ReplaceAllString(strings.ToLower(label), "-"), "-")
}

// ReadSettings extracts model, effort, and contextTokens from Antigravity
// PLANNER_RESPONSE and USER_INPUT Model Selection steps.
func (a *AgyParser) ReadSettings(tail, _ []byte, _ string) core.AgentSettings {
	var out core.AgentSettings
	var modelID, label string
	contextKnown := false

	eachLineReverse(tail, func(line []byte) bool {
		if label != "" && contextKnown {
			return false
		}
		reply := !contextKnown && bytes.Contains(line, []byte("PLANNER_RESPONSE"))
		change := label == "" && bytes.Contains(line, []byte("Model Selection"))
		if !reply && !change {
			return true
		}
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return true
		}
		typ := strField(e, "type")
		if reply && typ == "PLANNER_RESPONSE" {
			if modelID == "" {
				modelID = strField(e, "model")
			}
			tokens := tokenInt(e["input_tokens"]) + tokenInt(e["cache_read_tokens"])
			if tokens > 0 {
				out.ContextTokens = tokens
				contextKnown = true
			}
		} else if change && typ == "USER_INPUT" {
			if m := reAgySelection.FindStringSubmatch(strField(e, "content")); m != nil && m[1] != "None" {
				label = trimSpace(m[1])
			}
		}
		return true
	})

	switch {
	case label != "" && (modelID == "" || agySlug(label) == modelID || strings.HasSuffix(modelID, "-"+agySlug(label))):
		out.Model, out.Effort = AgyModelOf(label)
	case modelID != "":
		out.Model, out.Effort = AgyModelIDOf(modelID)
	}
	return out
}

func (a *AgyParser) PendingQueue(_ []byte) []core.QueuedMessage { return nil }

func agyDataDirs(opts DiscoverOptions) []string {
	home := resolveHome(opts.HomeDir)
	useEnv := opts.HomeDir == ""
	var dirs []string
	if opts.AgyDataDir != "" {
		dirs = append(dirs, opts.AgyDataDir)
	}
	if useEnv {
		if v := os.Getenv("ANTIGRAVITY_APP_DATA_DIR"); v != "" {
			dirs = append(dirs, v)
		}
		if v := os.Getenv("JETSKI_APP_DATA_DIR"); v != "" {
			dirs = append(dirs, v)
		}
	}
	geminiDir := ""
	if useEnv {
		geminiDir = os.Getenv("ANTIGRAVITY_GEMINI_DIR")
	}
	if geminiDir == "" && home != "" {
		geminiDir = filepath.Join(home, ".gemini")
	}
	if geminiDir != "" {
		dirs = append(dirs, filepath.Join(geminiDir, "antigravity-cli"))
		if entries, err := os.ReadDir(geminiDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				d := filepath.Join(geminiDir, e.Name())
				if pathExists(filepath.Join(d, "brain")) {
					dirs = append(dirs, d)
				}
			}
		}
	}
	dirs = append(dirs, opts.ExtraDirs...)
	return uniqStrings(dirs)
}

// FindTranscript locates `~/.gemini/antigravity-cli/brain/<sessionID>/.system_generated/logs/transcript.jsonl`.
func (a *AgyParser) FindTranscript(sessionID, _ string, opts DiscoverOptions) string {
	if !reValidSessionID.MatchString(sessionID) {
		return ""
	}
	for _, root := range agyDataDirs(opts) {
		p := filepath.Join(root, "brain", sessionID, ".system_generated", "logs", "transcript.jsonl")
		if pathExists(p) {
			return p
		}
	}
	return ""
}

// Discover lists Antigravity CLI conversations under `<agyDataDir>/brain/<id>/.system_generated/logs/transcript.jsonl`.
func (a *AgyParser) Discover(opts DiscoverOptions) ([]DiscoveredSession, error) {
	var files []scanFile
	cwds := map[string]string{}
	for _, root := range agyDataDirs(opts) {
		brainDir := filepath.Join(root, "brain")
		entries, err := os.ReadDir(brainDir)
		if err != nil {
			continue
		}
		for id, cwd := range agyWorkspaces(root) {
			cwds[id] = cwd
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(brainDir, e.Name(), ".system_generated", "logs", "transcript.jsonl")
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				files = append(files, scanFile{path: p, id: e.Name(), mod: fi.ModTime(), size: fi.Size()})
			}
		}
	}
	return finishScan(files, opts, func(f scanFile, ds *DiscoveredSession) bool {
		head, _ := readHeadBytes(f.path, 16*1024)
		ds.Agent = core.AgentAgy
		ds.Cwd = cwds[f.id]
		ds.StartedAt = firstTimestamp(head, "created_at")
		// agy notes the folder of what a person types into it. A log without one is
		// of a subagent or an `agy -p` call of another program: there can be
		// hundreds, and none can be resumed.
		if len(cwds) > 0 {
			return ds.Cwd != ""
		}
		first, _, _ := bytes.Cut(head, []byte("\n"))
		return !bytes.Contains(first, []byte(`"SYSTEM_MESSAGE"`))
	}), nil
}
