package transcript

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"alma-herdr/core"
)

var (
	reCodexContext  = regexp.MustCompile(`^\s*<([a-z][a-z0-9_]*)>`)
	reGuardianFence = regexp.MustCompile("(?s)^```(?:json)?\\s*\\n(.*?)\\n?```$")
	reDataURL       = regexp.MustCompile(`(?s)^data:(image/[a-z+.-]+);base64,(.*)$`)
)

// CodexParser implements Parser for OpenAI Codex CLI rollout JSONL files.
type CodexParser struct{}

// NewCodexParser returns the Codex CLI Parser.
func NewCodexParser() *CodexParser { return &CodexParser{} }

func (c *CodexParser) Agent() core.AgentKind { return core.AgentCodex }

// ParseLines parses Codex CLI rollout JSONL lines (`response_item`, `event_msg`,
// `compacted`) into normalized core.ChatItems.
func (c *CodexParser) ParseLines(buf []byte, state *ParseState) []core.ChatItem {
	acc := newParseAccum(state)

	eachLine(buf, func(line []byte, _ int) {
		if !bytes.Contains(line, []byte(`"response_item"`)) &&
			!bytes.Contains(line, []byte(`"turn_aborted"`)) &&
			!bytes.Contains(line, []byte(`"task_complete"`)) &&
			!bytes.Contains(line, []byte(`"compacted"`)) &&
			!bytes.Contains(line, []byte(`"CommandExecution"`)) {
			return
		}
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return
		}
		pl := asMap(e["payload"])
		if pl == nil {
			return
		}
		when := parseTime(strField(e, "timestamp"))
		lineItemID := func() string {
			if id := strField(pl, "id"); id != "" {
				return id
			}
			sum := sha1.Sum(line)
			return "codex-" + hex.EncodeToString(sum[:])[:16]
		}

		etype := strField(e, "type")
		if etype == "compacted" {
			acc.push(core.ChatItem{
				ID:   lineItemID(),
				Kind: core.ItemNotice,
				Time: when,
				Text: "Context compacted",
			})
			return
		}
		if etype == "event_msg" {
			switch strField(pl, "type") {
			case "turn_aborted":
				acc.push(core.ChatItem{
					ID:   lineItemID(),
					Kind: core.ItemNotice,
					Time: when,
					Text: "Interrupted",
				})
			case "task_complete":
				if msg := codexTurnError(pl["error"]); msg != "" {
					acc.push(core.ChatItem{
						ID:   lineItemID(),
						Kind: core.ItemNotice,
						Time: when,
						Text: "Codex stopped: " + truncateText(msg, 600),
					})
				}
			case "item_completed":
				if item := asMap(pl["item"]); strField(item, "type") == "CommandExecution" {
					c.handleCommandExecution(acc, item, when)
				}
			}
			return
		}
		if etype != "response_item" {
			return
		}

		switch ptype := strField(pl, "type"); ptype {
		case "message":
			role := strField(pl, "role")
			if role != "user" && role != "assistant" {
				return
			}
			blocks := asSlice(pl["content"])
			text := codexJoinText(blocks)
			switch role {
			case "user":
				if strings.HasPrefix(strings.TrimLeft(text, " \t\r\n"), "# AGENTS.md instructions") || isCodexContext(text) {
					return
				}
				images := codexImages(blocks)
				if item, ok := userItem(lineItemID(), when, text, images); ok {
					acc.push(item)
				}
			case "assistant":
				cleaned := trimSpace(stripCodexCitations(text))
				if cleaned != "" && !isGuardianAssessment(cleaned) {
					acc.push(core.ChatItem{
						ID:   lineItemID(),
						Kind: core.ItemAssistant,
						Time: when,
						Text: cleaned,
					})
				}
			}
		case "reasoning":
			var parts []string
			for _, raw := range asSlice(pl["summary"]) {
				if s := strField(asMap(raw), "text"); s != "" {
					parts = append(parts, s)
				}
			}
			if text := trimSpace(strings.Join(parts, "\n\n")); text != "" {
				acc.push(core.ChatItem{
					ID:   lineItemID(),
					Kind: core.ItemThinking,
					Time: when,
					Text: truncateText(text, 8000),
				})
			}
		case "function_call", "custom_tool_call", "local_shell_call":
			name, input := normalizeCodexTool(pl)
			itemID := lineItemID()
			callID := firstNonEmpty(strField(pl, "call_id"), itemID)
			trimmed := TrimInput(input)
			tc := &core.ToolCall{
				ID:        callID,
				Name:      name,
				Summary:   ToolSummary(name, trimmed),
				Input:     trimmed,
				Done:      ptype == "local_shell_call" && strField(pl, "status") == "completed",
				StartedAt: when,
			}
			enrichToolCall(tc)
			acc.pushTool(core.ChatItem{
				ID:   itemID,
				Kind: core.ItemTool,
				Time: when,
				Tool: tc,
			})
		case "function_call_output", "custom_tool_call_output":
			item := acc.findTool(strField(pl, "call_id"))
			if item == nil || item.Tool == nil {
				return
			}
			text, images, failed := parseCodexOutput(pl["output"])
			setToolResult(item.Tool, StripANSI(text), images, failed, when)
		}
	})

	return acc.finish()
}

// codexTurnError reads why a turn failed: `{"message": ...}`, or plain text.
func codexTurnError(v any) string {
	if s, ok := v.(string); ok {
		return trimSpace(s)
	}
	return trimSpace(strField(asMap(v), "message"))
}

func (c *CodexParser) handleCommandExecution(acc *parseAccum, item map[string]any, when time.Time) {
	_, shellIn := normalizeCodexTool(map[string]any{
		"type":   "local_shell_call",
		"action": map[string]any{"command": item["command"]},
	})
	cmd := strField(shellIn, "command")
	cwd := codexFileURLPath(strField(item, "cwd"))
	key := strField(item, "id")
	if key == "" {
		sum := sha1.Sum([]byte(cmd))
		key = "codex-exec-" + hex.EncodeToString(sum[:])[:16]
	}
	in := map[string]any{"command": cmd}
	if cwd != "" {
		in["cwd"] = cwd
	}
	output := StripANSI(strField(item, "aggregated_output"))
	status := strField(item, "status")
	exitCode, hasExit := floatField(item, "exit_code")
	failed := status == "failed" || status == "declined" || (hasExit && exitCode != 0)
	trimmed := TrimInput(in)
	tc := &core.ToolCall{
		ID:        key,
		Name:      "Bash",
		Summary:   ToolSummary("Bash", trimmed),
		Input:     trimmed,
		StartedAt: when,
	}
	enrichToolCall(tc)
	setToolResult(tc, output, nil, failed, when)
	acc.pushTool(core.ChatItem{
		ID:   key,
		Kind: core.ItemTool,
		Time: when,
		Tool: tc,
	})
}

func normalizeCodexTool(p map[string]any) (string, map[string]any) {
	shell := func(cmd any, cwd any) (string, map[string]any) {
		var argv []string
		switch x := cmd.(type) {
		case []any:
			for _, el := range x {
				argv = append(argv, anyToString(el))
			}
		case string:
			argv = []string{x}
		}
		var command string
		if len(argv) >= 3 && reShell.MatchString(argv[0]) && strings.HasPrefix(argv[1], "-") {
			command = strings.Join(argv[2:], " ")
		} else {
			command = strings.Join(argv, " ")
		}
		out := map[string]any{"command": command}
		if s, ok := cwd.(string); ok && s != "" {
			out["cwd"] = s
		}
		return "Bash", out
	}

	switch strField(p, "type") {
	case "local_shell_call":
		action := asMap(p["action"])
		return shell(action["command"], action["workdir"])
	case "custom_tool_call":
		name := firstNonEmpty(strField(p, "name"), "tool")
		inStr := strField(p, "input")
		if name == "apply_patch" {
			return name, map[string]any{"patch": inStr}
		}
		return name, map[string]any{"input": inStr}
	}

	args := map[string]any{}
	if rawArgs := strField(p, "arguments"); rawArgs != "" {
		var parsed map[string]any
		if json.Unmarshal([]byte(rawArgs), &parsed) == nil && parsed != nil {
			args = parsed
		} else {
			args["arguments"] = rawArgs
		}
	}
	name := firstNonEmpty(strField(p, "name"), "tool")
	switch name {
	case "shell", "container.exec":
		return shell(args["command"], args["workdir"])
	case "exec_command":
		cmd := args["cmd"]
		if cmd == nil {
			cmd = args["command"]
		}
		return shell(cmd, args["workdir"])
	}
	return name, args
}

func codexJoinText(blocks []any) string {
	var parts []string
	for _, raw := range blocks {
		b := asMap(raw)
		t := strField(b, "type")
		if t == "input_text" || t == "output_text" {
			parts = append(parts, strField(b, "text"))
		}
	}
	return strings.Join(parts, "\n")
}

func codexImages(blocks []any) []core.ChatImage {
	var out []core.ChatImage
	for _, raw := range blocks {
		b := asMap(raw)
		if strField(b, "type") != "input_image" {
			continue
		}
		u := strField(b, "image_url")
		if m := reDataURL.FindStringSubmatch(u); m != nil {
			out = append(out, core.ChatImage{URL: u, MimeType: m[1]})
		} else if u != "" {
			out = append(out, core.ChatImage{URL: u})
		}
	}
	return out
}

func parseCodexOutput(raw any) (string, []core.ChatImage, bool) {
	if blocks := asSlice(raw); blocks != nil {
		return codexJoinText(blocks), codexImages(blocks), false
	}
	s, ok := raw.(string)
	if !ok {
		return "", nil, false
	}
	if strings.HasPrefix(s, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(s), &obj) == nil && obj != nil {
			if out, ok := obj["output"].(string); ok {
				meta := asMap(obj["metadata"])
				code, _ := floatField(meta, "exit_code")
				return out, nil, code != 0
			}
		}
	}
	return s, nil, exitCodeFailed(s)
}

func codexFileURLPath(s string) string {
	if !strings.HasPrefix(s, "file://") {
		return s
	}
	d, err := url.PathUnescape(s[len("file://"):])
	if err != nil || !utf8.ValidString(d) {
		return ""
	}
	return d
}

func isCodexContext(text string) bool {
	if m := reCodexContext.FindStringSubmatch(text); m != nil && strings.Contains(text, "</"+m[1]+">") {
		return true
	}
	trimmed := strings.TrimLeft(text, " \t\r\n")
	return strings.HasPrefix(trimmed, "The following is the Codex agent history") ||
		strings.Contains(text, ">>> RETAINED USER INSTRUCTIONS START")
}

func isGuardianAssessment(text string) bool {
	t := trimSpace(text)
	if m := reGuardianFence.FindStringSubmatch(t); m != nil {
		t = trimSpace(m[1])
	}
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") || !strings.Contains(t, `"risk_level"`) {
		return false
	}
	var obj map[string]any
	if json.Unmarshal([]byte(t), &obj) != nil || obj == nil {
		return false
	}
	_, hasRisk := obj["risk_level"]
	_, hasOutcome := obj["outcome"]
	_, hasAuth := obj["user_authorization"]
	_, hasRationale := obj["rationale"]
	return hasRisk && (hasOutcome || hasAuth || hasRationale)
}

// ReadSettings extracts model, effort, cwd, gitBranch, and contextTokens from
// Codex rollout tail (`turn_context`, `thread_settings_applied`, `token_count`)
// and head (`session_meta`).
func (c *CodexParser) ReadSettings(tail, head []byte, _ string) core.AgentSettings {
	var out core.AgentSettings
	turnKnown := false
	permissionKnown := false
	contextKnown := false
	turnEndKnown := false

	eachLineReverse(tail, func(line []byte) bool {
		if turnKnown && permissionKnown && contextKnown && turnEndKnown {
			return false
		}
		wanted := (!(turnKnown && permissionKnown) && bytes.Contains(line, []byte(`"turn_context"`))) ||
			(!turnKnown && bytes.Contains(line, []byte(`"thread_settings_applied"`))) ||
			(!turnEndKnown && (bytes.Contains(line, []byte(`"task_started"`)) || bytes.Contains(line, []byte(`"task_complete"`)) || bytes.Contains(line, []byte(`"turn_aborted"`)))) ||
			(!contextKnown && (bytes.Contains(line, []byte(`"token_count"`)) || bytes.Contains(line, []byte(`"compacted"`))))
		if !wanted {
			return true
		}
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return true
		}
		pl := asMap(e["payload"])
		if pl == nil {
			return true
		}
		typ := strField(e, "type")
		switch {
		case typ == "turn_context":
			if !turnKnown {
				out.Model = strField(pl, "model")
				out.Effort = strings.ToLower(strField(pl, "effort"))
				out.Cwd = strField(pl, "cwd")
				turnKnown = true
			}
			// The settings event that follows it does not tell the policies.
			if !permissionKnown {
				out.PermissionMode = codexPermission(pl)
				permissionKnown = true
			}
		case typ == "event_msg" && strField(pl, "type") == "task_started" && !turnEndKnown:
			out.TurnOpenedAt = parseTime(strField(e, "timestamp"))
			turnEndKnown = true
		case typ == "event_msg" && (strField(pl, "type") == "task_complete" || strField(pl, "type") == "turn_aborted"):
			turnEndKnown = true
		case typ == "event_msg" && strField(pl, "type") == "thread_settings_applied" && !turnKnown:
			ts := asMap(pl["thread_settings"])
			if m := strField(ts, "model"); m != "" {
				out.Model = m
				out.Effort = strings.ToLower(strField(ts, "reasoning_effort"))
				out.Cwd = strField(ts, "cwd")
				turnKnown = true
			}
		case typ == "compacted":
			contextKnown = true
		case typ == "event_msg" && strField(pl, "type") == "token_count" && !contextKnown:
			info := asMap(pl["info"])
			usage := asMap(info["last_token_usage"])
			if tok := tokenInt(usage["input_tokens"]); tok > 0 {
				out.ContextTokens = tok
				contextKnown = true
			}
		}
		return true
	})

	// Read first line for session_meta (cwd + git branch).
	if len(head) > 0 {
		firstLine := head
		if nl := bytes.IndexByte(head, '\n'); nl >= 0 {
			firstLine = head[:nl]
		}
		var meta map[string]any
		if json.Unmarshal(bytes.TrimSuffix(firstLine, []byte{'\r'}), &meta) == nil && strField(meta, "type") == "session_meta" {
			mp := asMap(meta["payload"])
			metaCwd := strField(mp, "cwd")
			if out.Cwd == "" {
				out.Cwd = metaCwd
			}
			if metaCwd != "" && (out.Cwd == "" || out.Cwd == metaCwd) {
				out.GitBranch = strField(asMap(mp["git"]), "branch")
			}
		}
	}
	return out
}

// codexPermission names the permission tier of a turn_context from its approval
// and sandbox policies.
func codexPermission(turn map[string]any) string {
	sandbox := strField(asMap(turn["sandbox_policy"]), "type")
	if sandbox == "" {
		sandbox = strField(turn, "sandbox_policy")
	}
	switch {
	case sandbox == "danger-full-access" && strField(turn, "approval_policy") == "never":
		return core.PermissionBypass
	case sandbox == "read-only":
		return core.PermissionAsk
	case sandbox == "workspace-write":
		return core.PermissionAuto
	}
	return sandbox
}

func (c *CodexParser) PendingQueue(_ []byte) []core.QueuedMessage { return nil }

func codexHomes(opts DiscoverOptions) []string {
	home := resolveHome(opts.HomeDir)
	codexHome := opts.CodexHome
	if codexHome == "" && opts.HomeDir == "" {
		codexHome = os.Getenv("CODEX_HOME")
	}
	var dirs []string
	if codexHome != "" {
		dirs = append(dirs, codexHome)
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".codex"))
	}
	dirs = append(dirs, opts.ExtraDirs...)
	return uniqStrings(dirs)
}

func codexMatchesSessionID(filename, sessionID string) bool {
	if !strings.HasPrefix(filename, "rollout-") || !strings.HasSuffix(filename, ".jsonl") {
		return false
	}
	return strings.HasSuffix(filename, "-"+sessionID+".jsonl") ||
		strings.Contains(filename, "-"+sessionID+"_") ||
		strings.HasSuffix(filename, "_"+sessionID+".jsonl")
}

// FindTranscript locates the newest Codex rollout file matching sessionID.
func (c *CodexParser) FindTranscript(sessionID, _ string, opts DiscoverOptions) string {
	if !reValidSessionID.MatchString(sessionID) {
		return ""
	}
	var best string
	var bestMod int64
	for _, h := range codexHomes(opts) {
		root := filepath.Join(h, "sessions")
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if !codexMatchesSessionID(d.Name(), sessionID) {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			mt := fi.ModTime().UnixNano()
			if best == "" || mt > bestMod || (mt == bestMod && p > best) {
				best, bestMod = p, mt
			}
			return nil
		})
	}
	return best
}

// Discover walks Codex session folders (`~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl`).
func (c *CodexParser) Discover(opts DiscoverOptions) ([]DiscoveredSession, error) {
	var files []scanFile
	for _, h := range codexHomes(opts) {
		_ = filepath.WalkDir(filepath.Join(h, "sessions"), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") {
				return nil
			}
			if fi, err := d.Info(); err == nil {
				files = append(files, scanFile{path: p, mod: fi.ModTime(), size: fi.Size()})
			}
			return nil
		})
	}
	return finishScan(files, opts, func(f scanFile, ds *DiscoveredSession) bool {
		// The first line carries the whole system prompt, so it can be long.
		head, _ := readHeadBytes(f.path, headLineMax)
		ds.Agent = core.AgentCodex
		var own bool
		ds.SessionID, ds.Cwd, own = parseCodexSessionMeta(head, filepath.Base(f.path))
		if !own {
			return false
		}
		ds.StartedAt = firstTimestamp(head, "timestamp")
		return true
	}), nil
}

// parseCodexSessionMeta reads a rollout's first line. own is false for a thread
// Codex started by itself, for a subagent or to review an approval: it belongs
// to the conversation that caused it.
func parseCodexSessionMeta(head []byte, fallbackName string) (id, cwd string, own bool) {
	own = true
	first := head
	if nl := bytes.IndexByte(head, '\n'); nl >= 0 {
		first = head[:nl]
	}
	var e map[string]any
	if json.Unmarshal(bytes.TrimSuffix(first, []byte{'\r'}), &e) == nil && strField(e, "type") == "session_meta" {
		pl := asMap(e["payload"])
		id = strField(pl, "id")
		cwd = strField(pl, "cwd")
		_, sub := asMap(pl["source"])["subagent"]
		own = !sub
	}
	if id == "" {
		id = strings.TrimSuffix(strings.TrimPrefix(fallbackName, "rollout-"), ".jsonl")
	}
	return id, cwd, own
}
