package transcript

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"alma-herdr/core"
)

var (
	reHashlineHead     = regexp.MustCompile(`^\[([^\]\n]+?)#[0-9A-Za-z]+\]`)
	reOmpPatchOpen     = regexp.MustCompile(`(?:^|\n)@@:open[ \t]+([^\r\n]+)`)
	reBlobRef          = regexp.MustCompile(`^blob:sha256:([a-f0-9]{64})$`)
	reSystemNoticeWrap = regexp.MustCompile(`(?s)^<system-notice>\s*(.*?)\s*</system-notice>$`)
	reAsyncSingleHead  = regexp.MustCompile(`^Background job (\S+)(?: \(([^\n]+)\))? has completed\.`)
)

var blobImageExt = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/gif":  "gif",
	"image/webp": "webp",
}

// PiParser implements Parser for pi agent session JSONL files.
type PiParser struct{}

// NewPiParser returns the pi agent Parser.
func NewPiParser() *PiParser { return &PiParser{} }

func (p *PiParser) Agent() core.AgentKind { return core.AgentPi }

func (p *PiParser) ParseLines(buf []byte, state *ParseState) []core.ChatItem {
	return parsePiFamilyLines(buf, state)
}

func (p *PiParser) ReadSettings(tail, head []byte, _ string) core.AgentSettings {
	return readPiFamilySettings(tail, head)
}

func (p *PiParser) PendingQueue(_ []byte) []core.QueuedMessage { return nil }

// FindTranscript locates a pi session JSONL file by ID or absolute path under
// `~/.pi/agent/sessions`.
func (p *PiParser) FindTranscript(sessionID, cwd string, opts DiscoverOptions) string {
	return findPiFamilyTranscript(sessionID, cwd, piSessionRoots(opts))
}

// Discover lists pi session files under `~/.pi/agent/sessions`.
func (p *PiParser) Discover(opts DiscoverOptions) ([]DiscoveredSession, error) {
	return discoverPiFamily(core.AgentPi, opts, piSessionRoots(opts), func(cwd string) string {
		return PiSessionDirName(cwd)
	})
}

func piSessionRoots(opts DiscoverOptions) []string {
	home := resolveHome(opts.HomeDir)
	var dirs []string
	if opts.HomeDir == "" {
		if env := os.Getenv("PI_CODING_AGENT_DIR"); env != "" {
			dirs = append(dirs, filepath.Join(env, "sessions"))
		}
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".pi", "agent", "sessions"))
	}
	for _, extra := range opts.ExtraDirs {
		if extra != "" {
			dirs = append(dirs, filepath.Join(extra, "sessions"))
		}
	}
	return uniqStrings(dirs)
}

// ---- shared pi / omp JSONL parser ---------------------------------------

func piMessageID(lineID string, m map[string]any) string {
	if ts, ok := floatField(m, "timestamp"); ok && ts > 0 && ts == math.Trunc(ts) && ts <= (1<<53)-1 {
		return "pi:" + strconv.FormatInt(int64(ts), 10)
	}
	return lineID
}

func parsePiFamilyLines(buf []byte, state *ParseState) []core.ChatItem {
	acc := newParseAccum(state)
	transcriptPath := ""
	if state != nil {
		transcriptPath = state.Path
	}

	eachLine(buf, func(line []byte, _ int) {
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return
		}
		uuid := strField(e, "id")
		when := parseTime(strField(e, "timestamp"))
		etype := strField(e, "type")

		switch etype {
		case "compaction":
			acc.push(core.ChatItem{
				ID:   uuid,
				Kind: core.ItemNotice,
				Time: when,
				Text: "Context compacted",
			})
			return
		case "custom_message":
			if boolField(e, "display") {
				texts, images := piExtractBlocks(blocksOf(e["content"]), transcriptPath)
				items := piCustomItems(uuid, when, strField(e, "customType"), strings.Join(texts, "\n"), images, asMap(e["details"]))
				acc.push(items...)
			}
			return
		case "message":
			// handled below
		default:
			return
		}

		m := asMap(e["message"])
		if m == nil {
			return
		}
		blocks := blocksOf(m["content"])

		switch strField(m, "role") {
		case "user":
			texts, images := piExtractBlocks(blocks, transcriptPath)
			acc.push(userItems(uuid, when, strings.Join(texts, "\n"), images)...)
		case "assistant":
			base := piMessageID(uuid, m)
			for i, raw := range blocks {
				b := asMap(raw)
				if b == nil {
					continue
				}
				id := blockID(base, i)
				switch strField(b, "type") {
				case "text":
					if text := trimSpace(strField(b, "text")); text != "" {
						acc.push(core.ChatItem{
							ID:   id,
							Kind: core.ItemAssistant,
							Time: when,
							Text: text,
						})
					}
				case "thinking":
					if boolField(b, "redacted") {
						continue
					}
					if text := trimSpace(strField(b, "thinking")); text != "" {
						acc.push(core.ChatItem{
							ID:   id,
							Kind: core.ItemThinking,
							Time: when,
							Text: truncateText(text, 8000),
						})
					}
				case "toolCall":
					name, input := normalizePiTool(strField(b, "name"), b["arguments"])
					callID := firstNonEmpty(strField(b, "id"), id)
					trimmed := TrimInput(input)
					tc := &core.ToolCall{
						ID:        callID,
						Name:      name,
						Summary:   ToolSummary(name, trimmed),
						Input:     trimmed,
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
				}
			}
			stopReason := strField(m, "stopReason")
			if stopReason == "error" {
				if msg := trimSpace(strField(m, "errorMessage")); msg != "" {
					acc.push(core.ChatItem{
						ID:   base + ":error",
						Kind: core.ItemNotice,
						Time: when,
						Text: truncateText(msg, 2000),
					})
				}
			} else if stopReason == "aborted" {
				acc.push(core.ChatItem{
					ID:   base + ":aborted",
					Kind: core.ItemNotice,
					Time: when,
					Text: "Interrupted",
				})
			}
		case "toolResult":
			item := acc.findTool(strField(m, "toolCallId"))
			if item == nil || item.Tool == nil {
				return
			}
			texts, images := piExtractBlocks(blocks, transcriptPath)
			text := strings.Join(texts, "\n")
			details := asMap(m["details"])
			isErr := boolField(m, "isError")

			if nextIn, upgraded := piResultInput(item.Tool.Name, item.Tool.Input, details); nextIn != nil {
				if upgraded != "" {
					item.Tool.Name = upgraded
				}
				item.Tool.Input = TrimInput(nextIn)
				item.Tool.Summary = ToolSummary(item.Tool.Name, item.Tool.Input)
				enrichToolCall(item.Tool)
			}
			resText := piResultText(item.Tool.Name, text, details, item.Tool.Input, isErr)
			setToolResult(item.Tool, resText, images, isErr, when)
		case "bashExecution":
			cmd := strField(m, "command")
			output := StripANSI(strField(m, "output"))
			isErr := boolField(m, "cancelled")
			if ec, ok := floatField(m, "exitCode"); ok && ec != 0 {
				isErr = true
			}
			in := map[string]any{"command": cmd}
			tc := &core.ToolCall{
				ID:        uuid,
				Name:      "Bash",
				Summary:   ToolSummary("Bash", in),
				Input:     in,
				StartedAt: when,
			}
			enrichToolCall(tc)
			setToolResult(tc, output, nil, isErr, when)
			acc.pushTool(core.ChatItem{
				ID:   uuid,
				Kind: core.ItemTool,
				Time: when,
				Tool: tc,
			})
		case "custom":
			if boolField(m, "display") {
				texts, images := piExtractBlocks(blocks, transcriptPath)
				items := piCustomItems(uuid, when, strField(m, "customType"), strings.Join(texts, "\n"), images, asMap(m["details"]))
				acc.push(items...)
			}
		case "compactionSummary":
			acc.push(core.ChatItem{
				ID:   uuid,
				Kind: core.ItemNotice,
				Time: when,
				Text: "Context compacted",
			})
		}
	})

	return acc.finish()
}

func piExtractBlocks(blocks []any, transcriptPath string) ([]string, []core.ChatImage) {
	var texts []string
	var images []core.ChatImage
	for _, raw := range blocks {
		b := asMap(raw)
		if b == nil {
			continue
		}
		switch strField(b, "type") {
		case "text":
			texts = append(texts, strField(b, "text"))
		case "image":
			if img, ok := piResolveImage(b, transcriptPath); ok {
				images = append(images, img)
			}
		}
	}
	return texts, images
}

func piResolveImage(b map[string]any, transcriptPath string) (core.ChatImage, bool) {
	data := strField(b, "data")
	mt := strField(b, "mimeType")
	if data == "" || mt == "" {
		return core.ChatImage{}, false
	}
	if strings.HasPrefix(data, "blob:sha256:") {
		m := reBlobRef.FindStringSubmatch(data)
		if m == nil {
			return core.ChatImage{}, false
		}
		raw := readPiBlob(transcriptPath, m[1], mt)
		if len(raw) == 0 {
			return core.ChatImage{}, false
		}
		return core.ChatImage{
			URL:      "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(raw),
			MimeType: mt,
		}, true
	}
	return core.ChatImage{
		URL:      "data:" + mt + ";base64," + data,
		MimeType: mt,
	}, true
}

func readPiBlob(transcriptPath, hash, mimeType string) []byte {
	if transcriptPath == "" {
		return nil
	}
	ext := blobImageExt[mimeType]
	var dirs []string
	cur := filepath.Dir(transcriptPath)
	for range 5 {
		if filepath.Base(cur) == "sessions" {
			dirs = append(dirs, filepath.Join(filepath.Dir(cur), "blobs"))
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	dirs = append(dirs, filepath.Join(filepath.Dir(transcriptPath), "blobs"))
	names := []string{hash}
	if ext != "" {
		names = append(names, hash+"."+ext)
	}
	for _, dir := range dirs {
		for _, name := range names {
			p := filepath.Join(dir, name)
			st, err := os.Stat(p)
			if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 20*mb {
				continue
			}
			if raw, err := os.ReadFile(p); err == nil && len(raw) > 0 {
				return raw
			}
		}
	}
	return nil
}

func normalizePiTool(name string, rawArgs any) (string, map[string]any) {
	a := asMap(rawArgs)
	if a == nil {
		a = map[string]any{}
	}
	makeEdit := func(m map[string]any) map[string]any {
		return map[string]any{
			"old_string": firstNonEmpty(strField(m, "oldText"), strField(m, "old_string")),
			"new_string": firstNonEmpty(strField(m, "newText"), strField(m, "new_string")),
		}
	}

	switch name {
	case "bash":
		out := map[string]any{"command": strField(a, "command")}
		if v, ok := a["timeout"]; ok && v != nil {
			out["timeout"] = v
		}
		if intent := strField(a, "i"); intent != "" {
			out["description"] = intent
		}
		return "Bash", out
	case "read":
		if p := strField(a, "path"); reHTTPURL.MatchString(p) {
			return "WebFetch", map[string]any{"url": p}
		}
		out := map[string]any{"file_path": strField(a, "path")}
		if v, ok := a["offset"]; ok && v != nil {
			out["offset"] = v
		}
		if v, ok := a["limit"]; ok && v != nil {
			out["limit"] = v
		}
		return "Read", out
	case "write":
		return "Write", map[string]any{
			"file_path": strField(a, "path"),
			"content":   strField(a, "content"),
		}
	case "edit":
		if script := strField(a, "input"); script != "" && strField(a, "path") == "" && len(asSlice(a["edits"])) == 0 {
			file := ""
			if m := reHashlineHead.FindStringSubmatch(script); m != nil {
				file = m[1]
			} else if m := reOmpPatchOpen.FindStringSubmatch(script); m != nil {
				file = trimSpace(m[1])
			}
			out := map[string]any{"old_string": "", "new_string": ""}
			if file != "" {
				out["file_path"] = file
			}
			return "Edit", out
		}
		var edits []any
		if list := asSlice(a["edits"]); len(list) > 0 {
			for _, raw := range list {
				if m := asMap(raw); m != nil {
					edits = append(edits, makeEdit(m))
				}
			}
		} else {
			edits = []any{makeEdit(a)}
		}
		if len(edits) == 1 {
			e := edits[0].(map[string]any)
			return "Edit", map[string]any{
				"file_path":  strField(a, "path"),
				"old_string": e["old_string"],
				"new_string": e["new_string"],
			}
		}
		return "MultiEdit", map[string]any{
			"file_path": strField(a, "path"),
			"edits":     edits,
		}
	case "grep":
		out := map[string]any{"pattern": strField(a, "pattern")}
		if p := strField(a, "path"); p != "" {
			out["path"] = p
		}
		if g := strField(a, "glob"); g != "" {
			out["glob"] = g
		}
		return "Grep", out
	case "find":
		out := map[string]any{"pattern": firstNonEmpty(strField(a, "pattern"), strField(a, "query"))}
		if p := strField(a, "path"); p != "" {
			out["path"] = p
		}
		return "Glob", out
	case "glob":
		pat := firstNonEmpty(strField(a, "pattern"), strField(a, "path"))
		out := map[string]any{"pattern": pat}
		if strField(a, "pattern") != "" && strField(a, "path") != "" {
			out["path"] = strField(a, "path")
		}
		return "Glob", out
	case "todo":
		var todos []any
		for _, raw := range asSlice(a["items"]) {
			if s, ok := raw.(string); ok && trimSpace(s) != "" {
				todos = append(todos, map[string]any{"content": s, "status": "pending"})
			}
		}
		for _, rawPh := range asSlice(a["list"]) {
			for _, raw := range asSlice(asMap(rawPh)["items"]) {
				if s, ok := raw.(string); ok && trimSpace(s) != "" {
					todos = append(todos, map[string]any{"content": s, "status": "pending"})
				}
			}
		}
		return "TodoWrite", map[string]any{"todos": todos}
	case "web_search":
		return "WebSearch", map[string]any{"query": strField(a, "query")}
	case "ask":
		if s, ok := rawArgs.(string); ok {
			return agyAskTool, map[string]any{"questions": askQuestionsToInput(ParsePiAskHTML(s))}
		}
		return agyAskTool, map[string]any{"questions": askQuestionsToInput(ParseAskQuestions(a))}
	}
	return name, a
}

// piResultInput reconstructs omp edit diffs, multi-file perFileResults, phased
// todos, and ask questions from toolResult.details.
func piResultInput(name string, in map[string]any, details map[string]any) (map[string]any, string) {
	if details == nil {
		return nil, ""
	}
	if name == "Edit" && strField(in, "old_string") == "" && strField(in, "new_string") == "" {
		if oldText, ok1 := details["oldText"].(string); ok1 {
			if newText, ok2 := details["newText"].(string); ok2 {
				fp := firstNonEmpty(strField(details, "path"), strField(in, "file_path"))
				return map[string]any{
					"file_path":  fp,
					"old_string": oldText,
					"new_string": newText,
				}, ""
			}
		}
		if perFile := asSlice(details["perFileResults"]); len(perFile) > 0 {
			var entries []DiffHunk
			fallbackPath := strField(in, "file_path")
			for _, raw := range perFile {
				pf := asMap(raw)
				if pf == nil {
					continue
				}
				fp := firstNonEmpty(strField(pf, "path"), fallbackPath)
				if o, ok1 := pf["oldText"].(string); ok1 {
					if n, ok2 := pf["newText"].(string); ok2 {
						entries = append(entries, DiffHunk{FilePath: fp, OldString: o, NewString: n})
						continue
					}
				}
				if diff := strField(pf, "diff"); diff != "" {
					for _, h := range ParseOmpDiff(diff) {
						h.FilePath = fp
						entries = append(entries, h)
					}
				}
			}
			if len(entries) == 1 {
				return map[string]any{
					"file_path":  firstNonEmpty(entries[0].FilePath, fallbackPath),
					"old_string": entries[0].OldString,
					"new_string": entries[0].NewString,
				}, ""
			}
			if len(entries) > 1 {
				edits := make([]any, 0, len(entries))
				for _, e := range entries {
					edits = append(edits, map[string]any{
						"file_path":  e.FilePath,
						"old_string": e.OldString,
						"new_string": e.NewString,
					})
				}
				return map[string]any{
					"file_path": firstNonEmpty(entries[0].FilePath, fallbackPath),
					"edits":     edits,
				}, "MultiEdit"
			}
		}
		if diff := strField(details, "diff"); diff != "" {
			hunks := ParseOmpDiff(diff)
			fp := firstNonEmpty(strField(details, "path"), strField(in, "file_path"))
			if len(hunks) == 1 {
				return map[string]any{
					"file_path":  fp,
					"old_string": hunks[0].OldString,
					"new_string": hunks[0].NewString,
				}, ""
			}
			if len(hunks) > 1 {
				edits := make([]any, 0, len(hunks))
				for _, h := range hunks {
					edits = append(edits, map[string]any{
						"old_string": h.OldString,
						"new_string": h.NewString,
					})
				}
				return map[string]any{
					"file_path": fp,
					"edits":     edits,
				}, "MultiEdit"
			}
		}
	}

	if name == "TodoWrite" {
		if phases := asSlice(details["phases"]); len(phases) > 0 {
			var todos []any
			for _, rawPh := range phases {
				for _, rawTask := range asSlice(asMap(rawPh)["tasks"]) {
					tm := asMap(rawTask)
					content := strField(tm, "content")
					if content == "" {
						continue
					}
					status := "pending"
					if st := strField(tm, "status"); st == "completed" || st == "in_progress" {
						status = st
					}
					todos = append(todos, map[string]any{"content": content, "status": status})
				}
			}
			return map[string]any{"todos": todos}, ""
		}
	}
	return nil, ""
}

func piResultText(name, text string, details map[string]any, input map[string]any, isErr bool) string {
	if name == "Read" && details != nil && details["rowPrefixes"] != nil {
		if shown := strField(asMap(details["displayContent"]), "text"); shown != "" {
			return shown
		}
	}
	if name == agyAskTool && !isErr {
		return FormatPiAskAnswers(text, details, input)
	}
	return text
}

func piCustomItems(uuid string, when time.Time, customType, rawText string, images []core.ChatImage, details map[string]any) []core.ChatItem {
	if customType == "async-result" {
		if notices := parsePiAsyncResult(uuid, when, rawText, details); len(notices) > 0 {
			return notices
		}
	}
	cleaned := trimSpace(rawText)
	if m := reSystemNoticeWrap.FindStringSubmatch(cleaned); m != nil {
		cleaned = trimSpace(m[1])
	}
	if cleaned == "" && len(images) == 0 {
		return nil
	}
	return []core.ChatItem{{
		ID:     uuid,
		Kind:   core.ItemNotice,
		Time:   when,
		Text:   truncateText(cleaned, 4000),
		Images: images,
	}}
}

func parsePiAsyncResult(uuid string, when time.Time, rawText string, details map[string]any) []core.ChatItem {
	unwrapped := trimSpace(rawText)
	if m := reSystemNoticeWrap.FindStringSubmatch(unwrapped); m != nil {
		unwrapped = trimSpace(m[1])
	}

	var jobs []map[string]any
	if details != nil {
		for _, raw := range asSlice(details["jobs"]) {
			if m := asMap(raw); m != nil {
				jobs = append(jobs, m)
			}
		}
		if len(jobs) == 0 && strField(details, "jobId") != "" {
			jobs = []map[string]any{details}
		}
	}
	if len(jobs) == 0 {
		if m := reAsyncSingleHead.FindStringSubmatch(unwrapped); m != nil {
			jobs = []map[string]any{{"jobId": m[1], "type": "bash", "status": "completed"}}
		}
	}
	if len(jobs) == 0 {
		return nil
	}

	out := make([]core.ChatItem, 0, len(jobs))
	for i, j := range jobs {
		jobID := firstNonEmpty(strField(j, "jobId"), "job")
		subj := "Background command"
		if strField(j, "type") == "task" {
			subj = "Background task"
		}
		status := strField(j, "status")
		exitCode, hasExit := floatField(j, "exitCode")
		var msg string
		switch {
		case status == "failed" || (hasExit && exitCode != 0):
			if hasExit {
				msg = fmt.Sprintf(`%s "%s" failed (exit code %d)`, subj, jobID, int(exitCode))
			} else {
				msg = fmt.Sprintf(`%s "%s" failed`, subj, jobID)
			}
		default:
			msg = fmt.Sprintf(`%s "%s" completed`, subj, jobID)
		}
		out = append(out, core.ChatItem{
			ID:   blockID(uuid, i),
			Kind: core.ItemNotice,
			Time: when,
			Text: msg,
		})
	}
	return out
}

func readPiFamilySettings(tail, head []byte) core.AgentSettings {
	var out core.AgentSettings
	eachLineReverse(tail, func(line []byte) bool {
		if !bytes.Contains(line, []byte(`"title_change"`)) {
			return true
		}
		var e map[string]any
		if json.Unmarshal(line, &e) == nil && strField(e, "type") == "title_change" {
			out.Title = trimSpace(strField(e, "title"))
		}
		return out.Title == ""
	})
	// The folder is in the file's first lines only. Taking it from there lets the
	// pass over the end stop as soon as it knows the rest.
	out.Cwd = piFamilyCwd(head)
	effortKnown := false
	contextKnown := false

	applyLevel := func(lvl string) {
		if effortKnown || lvl == "" {
			return
		}
		if strings.EqualFold(lvl, "off") {
			out.Effort = ""
		} else {
			out.Effort = strings.ToLower(lvl)
		}
		effortKnown = true
	}

	eachLineReverse(tail, func(line []byte) bool {
		if out.Model != "" && effortKnown && contextKnown && out.Cwd != "" {
			return false
		}
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return true
		}
		switch strField(e, "type") {
		case "session":
			if out.Cwd == "" {
				out.Cwd = strField(e, "cwd")
			}
		case "model_change":
			if out.Model == "" {
				out.Model = firstNonEmpty(strField(e, "modelId"), strField(e, "model"))
			}
		case "thinking_level_change":
			applyLevel(strField(e, "thinkingLevel"))
		case "compaction":
			contextKnown = true
		case "message":
			m := asMap(e["message"])
			if m == nil || strField(m, "role") != "assistant" {
				return true
			}
			if out.Model == "" {
				out.Model = strField(m, "model")
			}
			applyLevel(strField(m, "thinkingLevel"))
			stop := strField(m, "stopReason")
			if !contextKnown && stop != "error" && stop != "aborted" {
				if u := asMap(m["usage"]); u != nil {
					if explicit := tokenInt(u["contextTokens"]); explicit > 0 {
						out.ContextTokens = explicit
						contextKnown = true
					} else {
						inp := tokenInt(u["input"])
						cr := tokenInt(u["cacheRead"])
						cw := tokenInt(u["cacheWrite"])
						outTok := tokenInt(u["output"])
						tokens := inp + cr + cw
						// Skip synthetic 1-token cacheRead placeholders on split tool-call records.
						if tokens > 0 && !(inp == 0 && outTok == 0 && cw == 0 && cr <= 1) {
							out.ContextTokens = tokens
							contextKnown = true
						}
					}
				}
			}
		}
		return true
	})

	if out.Cwd != "" && effortKnown && out.Model != "" {
		return out
	}

	var headModel, headEffort string
	hasHeadEffort := false
	eachLine(head, func(line []byte, _ int) {
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return
		}
		switch strField(e, "type") {
		case "session":
			if out.Cwd == "" {
				out.Cwd = strField(e, "cwd")
			}
		case "model_change":
			if m := firstNonEmpty(strField(e, "modelId"), strField(e, "model")); m != "" {
				headModel = m
			}
		case "thinking_level_change":
			if lvl := strField(e, "thinkingLevel"); lvl != "" {
				hasHeadEffort = true
				if strings.EqualFold(lvl, "off") {
					headEffort = ""
				} else {
					headEffort = strings.ToLower(lvl)
				}
			}
		}
	})
	if !effortKnown && hasHeadEffort {
		out.Effort = headEffort
	}
	if out.Model == "" && headModel != "" {
		out.Model = headModel
	}
	return out
}

func piFamilyCwd(head []byte) string {
	for range 8 {
		line, rest, _ := bytes.Cut(head, []byte{'\n'})
		if bytes.Contains(line, []byte(`"session"`)) {
			var e map[string]any
			if json.Unmarshal(line, &e) == nil && strField(e, "type") == "session" {
				return strField(e, "cwd")
			}
		}
		head = rest
	}
	return ""
}

func findPiFamilyTranscript(sessionID, cwd string, roots []string) string {
	if filepath.IsAbs(sessionID) && strings.HasSuffix(sessionID, ".jsonl") && pathExists(sessionID) {
		return sessionID
	}
	if !reValidSessionID.MatchString(sessionID) {
		return ""
	}
	suffix := "_" + sessionID + ".jsonl"
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			sub := filepath.Join(root, e.Name())
			files, err := os.ReadDir(sub)
			if err != nil {
				continue
			}
			for _, f := range files {
				if !f.IsDir() && strings.HasSuffix(f.Name(), suffix) {
					return filepath.Join(sub, f.Name())
				}
			}
		}
	}
	return ""
}

func discoverPiFamily(agent core.AgentKind, opts DiscoverOptions, roots []string, dirForCwd func(string) string) ([]DiscoveredSession, error) {
	var files []scanFile
	scanSub := func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			if fi, err := e.Info(); err == nil {
				files = append(files, scanFile{path: filepath.Join(dir, e.Name()), mod: fi.ModTime(), size: fi.Size()})
			}
		}
	}

	for _, root := range roots {
		if opts.Cwd != "" && dirForCwd != nil {
			target := filepath.Join(root, dirForCwd(opts.Cwd))
			if pathExists(target) {
				scanSub(target)
				continue
			}
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				scanSub(filepath.Join(root, e.Name()))
			}
		}
	}
	return finishScan(files, opts, func(f scanFile, ds *DiscoveredSession) bool {
		name := filepath.Base(f.path)
		ds.Agent = agent
		id, started, ok := ParsePiSessionFilename(name)
		if !ok {
			id = strings.TrimSuffix(name, ".jsonl")
		}
		ds.SessionID, ds.StartedAt = id, started
		head, _ := readHeadBytes(f.path, 16*1024)
		ds.Cwd, ds.Title = extractPiSessionHeader(head)
		return true
	}), nil
}

func extractPiSessionHeader(head []byte) (cwd, title string) {
	eachLine(head, func(line []byte, _ int) {
		if cwd != "" && title != "" {
			return
		}
		var e map[string]any
		if json.Unmarshal(line, &e) != nil || e == nil {
			return
		}
		switch strField(e, "type") {
		case "session":
			if cwd == "" {
				cwd = strField(e, "cwd")
			}
		case "title":
			if title == "" {
				title = trimSpace(strField(e, "title"))
			}
		}
	})
	return cwd, title
}
