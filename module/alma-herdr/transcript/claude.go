package transcript

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"alma-herdr/core"
)

// ClaudeSubagent describes a subagent transcript written beside a Claude Code
// session file under <session>/subagents/<name>.meta.json + .jsonl.
type ClaudeSubagent struct {
	ToolUseID   string `json:"tool_use_id"`
	File        string `json:"file"`
	AgentType   string `json:"agent_type,omitempty"`
	Description string `json:"description,omitempty"`
	Finished    bool   `json:"finished,omitempty"`
}

var reClaudeToolUseID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// ClaudeParser implements Parser for Claude Code session JSONL files.
type ClaudeParser struct{}

// NewClaudeParser returns the Claude Code Parser.
func NewClaudeParser() *ClaudeParser { return &ClaudeParser{} }

func (c *ClaudeParser) Agent() core.AgentKind { return core.AgentClaude }

// ParseLines parses Claude Code JSONL records into normalized core.ChatItems.
func (c *ClaudeParser) ParseLines(buf []byte, state *ParseState) []core.ChatItem {
	acc := newParseAccum(state)
	sidechainOK := state != nil && state.Sidechain

	eachLine(buf, func(line []byte, _ int) {
		queued := bytes.Contains(line, []byte(`"queued_command"`))
		recap := bytes.Contains(line, []byte(`"away_summary"`))
		command := bytes.Contains(line, []byte(`"local_command"`))
		info := bytes.Contains(line, []byte(`"informational"`))
		if !queued && !recap && !command && !info && !bytes.Contains(line, []byte(`"message"`)) {
			return
		}
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return
		}
		side := boolField(e, "isSidechain")
		meta := boolField(e, "isMeta")
		typ := strField(e, "type")
		uuid := strField(e, "uuid")
		when := parseTime(strField(e, "timestamp"))

		if queued && typ == "attachment" && !side {
			if item, ok := parseClaudeQueued(uuid, when, asMap(e["attachment"])); ok {
				acc.push(item)
			}
			return
		}
		if recap && typ == "system" && strField(e, "subtype") == "away_summary" && !side {
			if s := strField(e, "content"); s != "" {
				text := trimSpace(reRecapHint.ReplaceAllString(s, ""))
				if text != "" {
					acc.push(core.ChatItem{
						ID:   uuid,
						Kind: core.ItemRecap,
						Time: when,
						Text: truncateText(text, 4000),
					})
				}
			}
			return
		}
		if command && typ == "system" && strField(e, "subtype") == "local_command" && !side && !meta {
			if s := strField(e, "content"); s != "" {
				acc.push(userItems(uuid, when, s, nil)...)
			}
			return
		}
		if info && typ == "system" && strField(e, "subtype") == "informational" && !side && !meta {
			level := strField(e, "level")
			if level == "warning" || level == "error" {
				text := trimSpace(StripANSI(strField(e, "content")))
				if text != "" {
					acc.push(core.ChatItem{
						ID:   uuid,
						Kind: core.ItemNotice,
						Time: when,
						Text: truncateText(text, 2000),
					})
				}
			}
			return
		}
		if (side && !sidechainOK) || meta || (typ != "user" && typ != "assistant") {
			return
		}
		if boolField(e, "isCompactSummary") {
			acc.push(core.ChatItem{
				ID:   uuid,
				Kind: core.ItemNotice,
				Time: when,
				Text: "Context compacted",
			})
			return
		}
		if boolField(e, "isVisibleInTranscriptOnly") {
			return
		}
		msg := asMap(e["message"])
		if msg == nil {
			return
		}
		blocks := blocksOf(msg["content"])
		if len(blocks) == 0 {
			return
		}

		var userTexts []string
		var userImages []core.ChatImage
		for i, raw := range blocks {
			b := asMap(raw)
			if b == nil {
				continue
			}
			id := blockID(uuid, i)
			btype := strField(b, "type")
			switch {
			case typ == "assistant" && btype == "text":
				if text := trimSpace(strField(b, "text")); text != "" {
					acc.push(core.ChatItem{
						ID:   id,
						Kind: core.ItemAssistant,
						Time: when,
						Text: text,
					})
				}
			case typ == "assistant" && btype == "thinking":
				if text := trimSpace(strField(b, "thinking")); text != "" {
					acc.push(core.ChatItem{
						ID:   id,
						Kind: core.ItemThinking,
						Time: when,
						Text: truncateText(text, 8000),
					})
				}
			case typ == "assistant" && btype == "tool_use":
				name := strField(b, "name")
				callID := firstNonEmpty(strField(b, "id"), id)
				input := TrimInput(asMap(b["input"]))
				tc := &core.ToolCall{
					ID:        callID,
					Name:      name,
					Summary:   ToolSummary(name, input),
					Input:     input,
					Done:      false,
					StartedAt: when,
				}
				enrichToolCall(tc)
				acc.pushTool(core.ChatItem{
					ID:   id,
					Kind: core.ItemTool,
					Time: when,
					Tool: tc,
				})
			case btype == "tool_result":
				item := acc.findTool(strField(b, "tool_use_id"))
				if item == nil || item.Tool == nil {
					continue
				}
				if item.Tool.Name == "Agent" || item.Tool.Name == "Task" {
					tr := asMap(e["toolUseResult"])
					if boolField(tr, "isAsync") || strField(tr, "status") == "async_launched" {
						item.Tool.Done = false
						continue
					}
				}
				text, images := claudeResultContent(b["content"])
				setToolResult(item.Tool, text, images, boolField(b, "is_error"), when)
			case typ == "user" && btype == "text":
				userTexts = append(userTexts, strField(b, "text"))
			case typ == "user" && btype == "image":
				if img, ok := claudeInlineImage(b); ok {
					userImages = append(userImages, img)
				}
			}
		}

		if len(userTexts) > 0 || len(userImages) > 0 {
			raw := strings.Join(userTexts, "\n")
			acc.push(userItems(uuid, when, raw, userImages)...)
		}
	})

	return acc.finish()
}

func parseClaudeQueued(uuid string, when time.Time, att map[string]any) (core.ChatItem, bool) {
	if att == nil || strField(att, "type") != "queued_command" {
		return core.ChatItem{}, false
	}
	if origin := asMap(att["origin"]); origin != nil && strField(origin, "kind") != "human" {
		return core.ChatItem{}, false
	}
	if mode := strField(att, "commandMode"); mode != "" && mode != "prompt" {
		return core.ChatItem{}, false
	}
	var texts []string
	var images []core.ChatImage
	for _, raw := range blocksOf(att["prompt"]) {
		b := asMap(raw)
		if b == nil {
			continue
		}
		switch strField(b, "type") {
		case "text":
			texts = append(texts, strField(b, "text"))
		case "image":
			if img, ok := claudeInlineImage(b); ok {
				images = append(images, img)
			}
		}
	}
	text := strings.Join(texts, "\n")
	if isMachineMessage(text) {
		return core.ChatItem{}, false
	}
	item, ok := userItem(uuid, when, text, images)
	if !ok {
		return core.ChatItem{}, false
	}
	if item.Kind == core.ItemUser {
		item.Queued = true
	}
	return item, true
}

func claudeResultContent(raw any) (string, []core.ChatImage) {
	if s, ok := raw.(string); ok {
		return s, nil
	}
	blocks := asSlice(raw)
	if len(blocks) == 0 {
		return "", nil
	}
	var texts []string
	var images []core.ChatImage
	for _, item := range blocks {
		b := asMap(item)
		if b == nil {
			continue
		}
		switch strField(b, "type") {
		case "text":
			texts = append(texts, strField(b, "text"))
		case "image":
			if img, ok := claudeInlineImage(b); ok {
				images = append(images, img)
			}
		}
	}
	return strings.Join(texts, "\n"), images
}

func claudeInlineImage(b map[string]any) (core.ChatImage, bool) {
	src := asMap(b["source"])
	if src == nil || strField(src, "type") != "base64" {
		return core.ChatImage{}, false
	}
	data := strField(src, "data")
	mt := strField(src, "media_type")
	if data == "" || mt == "" {
		return core.ChatImage{}, false
	}
	return core.ChatImage{
		URL:      "data:" + mt + ";base64," + data,
		MimeType: mt,
	}, true
}

// ReadSettings walks Claude Code transcript lines from newest to oldest to
// determine model, effort, cwd, gitBranch, permissionMode, and contextTokens.
func (c *ClaudeParser) ReadSettings(tail, _ []byte, _ string) core.AgentSettings {
	var out core.AgentSettings
	contextKnown := false
	permissionKnown := false

	eachLineReverse(tail, func(line []byte) bool {
		// The title is written again as the conversation goes on: the newest holds.
		if out.Title == "" && (bytes.Contains(line, []byte(`"ai-title"`)) || bytes.Contains(line, []byte(`"agent-name"`)) || bytes.Contains(line, []byte(`"custom-title"`))) {
			var e map[string]any
			if json.Unmarshal(line, &e) == nil {
				out.Title = claudeTitle(e)
			}
		}
		if out.Model != "" && out.Effort != "" && out.Cwd != "" && out.Title != "" && permissionKnown && contextKnown {
			return false
		}
		needModelOrEffort := out.Model == "" || out.Effort == ""
		wanted := (needModelOrEffort && bytes.Contains(line, []byte("<local-command-stdout>"))) ||
			((needModelOrEffort || !contextKnown) && bytes.Contains(line, []byte(`"type":"assistant"`))) ||
			(!contextKnown && bytes.Contains(line, []byte(`"compact_boundary"`))) ||
			(out.Cwd == "" && bytes.Contains(line, []byte(`"cwd"`))) ||
			(!permissionKnown && bytes.Contains(line, []byte(`"permissionMode"`)))
		if !wanted {
			return true
		}
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil || boolField(e, "isSidechain") {
			return true
		}
		if out.Cwd == "" {
			if cwd := strField(e, "cwd"); cwd != "" {
				out.Cwd = cwd
				out.GitBranch = strField(e, "gitBranch")
			}
		}
		typ := strField(e, "type")
		if !permissionKnown && (typ == "permission-mode" || typ == "user") {
			if pm := strField(e, "permissionMode"); pm != "" {
				out.PermissionMode = pm
				permissionKnown = true
			}
		}
		if typ == "system" && strField(e, "subtype") == "compact_boundary" {
			contextKnown = true
		}
		if typ == "assistant" {
			msg := asMap(e["message"])
			model := strField(msg, "model")
			realModel := model != "" && !strings.HasPrefix(model, "<")
			if out.Model == "" && realModel {
				out.Model = model
			}
			if out.Effort == "" {
				if ef := strField(e, "effort"); ef != "" {
					out.Effort = strings.ToLower(ef)
				}
			}
			if !contextKnown && realModel {
				if u := asMap(msg["usage"]); u != nil {
					tokens := tokenInt(u["input_tokens"]) +
						tokenInt(u["cache_read_input_tokens"]) +
						tokenInt(u["cache_creation_input_tokens"])
					if tokens > 0 {
						out.ContextTokens = tokens
						contextKnown = true
					}
				}
			}
			return true
		}

		var text string
		switch typ {
		case "user":
			if msg := asMap(e["message"]); msg != nil {
				text = strField(msg, "content")
			}
		case "system":
			text = strField(e, "content")
		}
		if text == "" {
			return true
		}
		if out.Model == "" {
			if m := reSetModel.FindStringSubmatch(text); m != nil {
				out.Model = firstNonEmpty(m[1], m[2])
			}
		}
		if out.Effort == "" {
			if m := reSetEffort.FindStringSubmatch(text); m != nil {
				out.Effort = strings.ToLower(m[1])
			}
		}
		return true
	})

	return out
}

func claudeTitle(e map[string]any) string {
	switch strField(e, "type") {
	case "custom-title":
		return trimSpace(strField(e, "customTitle"))
	case "agent-name":
		return trimSpace(strField(e, "agentName"))
	case "ai-title":
		return trimSpace(strField(e, "aiTitle"))
	}
	return ""
}

// PendingQueue replays Claude Code's queue-operation lines (`enqueue`,
// `dequeue`, `remove`) to return currently waiting human messages.
func (c *ClaudeParser) PendingQueue(buf []byte) []core.QueuedMessage {
	type entry struct {
		ts      string
		content string
		human   bool
	}
	var queue []entry
	eachLine(buf, func(line []byte, _ int) {
		if !bytes.Contains(line, []byte(`"queue-operation"`)) {
			return
		}
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || strField(e, "type") != "queue-operation" {
			return
		}
		content := strField(e, "content")
		switch strField(e, "operation") {
		case "enqueue":
			human := false
			if !isMachineMessage(content) {
				if it, ok := userItem("", time.Time{}, content, nil); ok && it.Kind == core.ItemUser {
					human = true
				}
			}
			queue = append(queue, entry{
				ts:      strField(e, "timestamp"),
				content: content,
				human:   human,
			})
		case "dequeue":
			idx := 0
			for i, q := range queue {
				if q.human {
					idx = i
					break
				}
			}
			if idx < len(queue) {
				queue = append(queue[:idx], queue[idx+1:]...)
			}
		case "remove":
			for i, q := range queue {
				if q.content == content {
					queue = append(queue[:i], queue[i+1:]...)
					break
				}
			}
		}
	})

	out := make([]core.QueuedMessage, 0, len(queue))
	for _, q := range queue {
		if !q.human {
			continue
		}
		sum := sha1.Sum([]byte(q.ts + "\x00" + q.content))
		out = append(out, core.QueuedMessage{
			ID:   hex.EncodeToString(sum[:])[:16],
			Text: trimSpace(stripReminders(q.content)),
		})
	}
	return out
}

func claudeProjectRoots(opts DiscoverOptions) []string {
	home := resolveHome(opts.HomeDir)
	envDir := opts.ClaudeConfigDir
	if envDir == "" && opts.HomeDir == "" {
		envDir = os.Getenv("CLAUDE_CONFIG_DIR")
	}
	var dirs []string
	if envDir != "" {
		dirs = append(dirs, filepath.Join(envDir, "projects"))
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".claude", "projects"))
	}
	for _, extra := range opts.ExtraDirs {
		if extra != "" {
			dirs = append(dirs, filepath.Join(extra, "projects"))
		}
	}
	return uniqStrings(dirs)
}

// FindTranscript locates a Claude Code session JSONL file by ID and optional cwd.
func (c *ClaudeParser) FindTranscript(sessionID, cwd string, opts DiscoverOptions) string {
	if !reValidSessionID.MatchString(sessionID) {
		return ""
	}
	roots := claudeProjectRoots(opts)
	if cwd != "" {
		enc := ClaudeProjectDir(cwd)
		for _, root := range roots {
			if p := filepath.Join(root, enc, sessionID+".jsonl"); pathExists(p) {
				return p
			}
		}
	}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if p := filepath.Join(root, e.Name(), sessionID+".jsonl"); pathExists(p) {
				return p
			}
		}
	}
	return ""
}

// Discover scans Claude Code project directories for *.jsonl transcripts.
func (c *ClaudeParser) Discover(opts DiscoverOptions) ([]DiscoveredSession, error) {
	var files []scanFile
	scanDir := func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			id, ok := strings.CutSuffix(e.Name(), ".jsonl")
			if e.IsDir() || !ok {
				continue
			}
			if fi, err := e.Info(); err == nil {
				files = append(files, scanFile{path: filepath.Join(dir, e.Name()), id: id, mod: fi.ModTime(), size: fi.Size()})
			}
		}
	}

	for _, root := range claudeProjectRoots(opts) {
		if opts.Cwd != "" {
			scanDir(filepath.Join(root, ClaudeProjectDir(opts.Cwd)))
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				scanDir(filepath.Join(root, e.Name()))
			}
		}
	}
	return finishScan(files, opts, func(f scanFile, ds *DiscoveredSession) bool {
		head, _ := readHeadBytes(f.path, 64*1024)
		ds.Agent = core.AgentClaude
		ds.Cwd = extractClaudeCwd(head)
		ds.StartedAt = firstTimestamp(head, "timestamp")
		return true
	}), nil
}

func extractClaudeCwd(buf []byte) string {
	cwd := ""
	eachLine(buf, func(line []byte, _ int) {
		if cwd != "" || !bytes.Contains(line, []byte(`"cwd"`)) {
			return
		}
		var e map[string]any
		if json.Unmarshal(line, &e) == nil {
			cwd = strField(e, "cwd")
		}
	})
	return cwd
}

// FindClaudeSubagent locates the subagent transcript associated with a Claude
// Agent/Task tool call ID.
func FindClaudeSubagent(sessionFile, toolUseID string) *ClaudeSubagent {
	if !reClaudeToolUseID.MatchString(toolUseID) {
		return nil
	}
	for _, sub := range ListClaudeSubagents(sessionFile) {
		if sub.ToolUseID == toolUseID {
			cp := sub
			return &cp
		}
	}
	return nil
}

// ListClaudeSubagents returns all subagent transcripts recorded alongside sessionFile.
func ListClaudeSubagents(sessionFile string) []ClaudeSubagent {
	dir := filepath.Join(strings.TrimSuffix(sessionFile, ".jsonl"), "subagents")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []ClaudeSubagent
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".meta.json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var meta map[string]any
		if json.Unmarshal(b, &meta) != nil || meta == nil {
			continue
		}
		file := filepath.Join(dir, strings.TrimSuffix(name, ".meta.json")+".jsonl")
		if !pathExists(file) {
			continue
		}
		out = append(out, ClaudeSubagent{
			ToolUseID:   strField(meta, "toolUseId"),
			File:        file,
			AgentType:   strField(meta, "agentType"),
			Description: strField(meta, "description"),
			Finished:    boolField(meta, "finished"),
		})
	}
	return out
}
