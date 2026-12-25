package ui

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/transcript"
)

// chatBlock is what the chat draws as one: a message, or a run of thinking and
// tool calls that folds to one line.
type chatBlock struct {
	items    []core.ChatItem
	thoughts []time.Duration // how long each item was thought about; 0 when that is not known
	span     time.Duration   // how long a run took; 0 likewise
	turn     int             // the turn it is part of
	end      *turnEnd        // of the turn, at its last reply
	pictures []string        // paths of the pictures that a message mentions
	text     string          // of a message from the user, without those attached to it
}

func (b chatBlock) key() string { return b.items[0].ID }

// steps reports whether the block is a run that folds.
func (b chatBlock) steps() bool { return len(b.items) > 1 || isStep(b.items[0]) }

// turnEnd is what a finished turn came to.
type turnEnd struct {
	text   string        // its replies, in order
	worked time.Duration // from the message that started it to its last item
	at     time.Time     // of the last reply
	files  []changedFile
}

type changedFile struct {
	path     string
	add, del int
	diffs    []transcript.DiffHunk
}

// ownLine is a tool call that is no step of a run: a subagent, two of which at
// work read as two, and a question to the user.
func ownLine(t *core.ToolCall) bool { return isSubagent(t) || isQuestion(t) }

func isSubagent(t *core.ToolCall) bool { return t.Name == "Agent" || t.Name == "Task" }

func isQuestion(t *core.ToolCall) bool {
	return t.Name == "AskUserQuestion" || t.Name == "ask_user_question"
}

func isStep(it core.ChatItem) bool {
	return it.Kind == core.ItemTool && it.Tool != nil && !ownLine(it.Tool)
}

func inRun(it core.ChatItem) bool { return isStep(it) || it.Kind == core.ItemThinking }

// chatBlocks groups items. working says that the last turn still goes on.
func chatBlocks(items []core.ChatItem, working bool) []chatBlock {
	stale := staleNotices(items)
	var blocks []chatBlock
	turn := 0
	for i := 0; i < len(items); {
		it := items[i]
		if it.Kind == core.ItemUser && !it.Queued {
			turn++
		}
		if !inRun(it) {
			if !stale[it.ID] {
				b := chatBlock{items: items[i : i+1], turn: turn}
				switch it.Kind {
				case core.ItemUser:
					b.pictures, b.text = sentPictures(it)
				case core.ItemAssistant:
					b.pictures = transcript.ImagePathsIn(it.Text)
				}
				blocks = append(blocks, b)
			}
			i++
			continue
		}
		j := i + 1
		for j < len(items) && inRun(items[j]) {
			j++
		}
		thoughts := make([]time.Duration, j-i)
		for k := range thoughts {
			if items[i+k].Kind == core.ItemThinking {
				thoughts[k] = thoughtTime(items, i+k)
			}
		}
		blocks = append(blocks, chatBlock{items: items[i:j], thoughts: thoughts, turn: turn, span: runSpan(items, i, j)})
		i = j
	}
	endTurns(blocks, working)
	return blocks
}

// endTurns puts the end of each finished turn on its last reply.
func endTurns(blocks []chatBlock, working bool) {
	var start, last time.Time
	var texts []string
	var files []changedFile
	reply := -1
	finish := func() {
		if reply >= 0 {
			end := &turnEnd{text: strings.Join(texts, "\n\n"), at: blocks[reply].items[0].Time, files: files}
			if !start.IsZero() && last.After(start) {
				end.worked = last.Sub(start)
			}
			blocks[reply].end = end
		}
		texts, files, reply = nil, nil, -1
	}
	for i := range blocks {
		for _, it := range blocks[i].items {
			if it.Kind == core.ItemUser && !it.Queued {
				finish()
				start, last = it.Time, time.Time{}
				continue
			}
			if !it.Time.IsZero() {
				last = it.Time
			}
			switch {
			case it.Kind == core.ItemTool && it.Tool != nil:
				files = addChanges(files, it.Tool)
			case it.Kind == core.ItemAssistant && strings.TrimSpace(it.Text) != "":
				texts, reply = append(texts, it.Text), i
			}
		}
	}
	if !working {
		finish()
	}
}

// addChanges adds the lines t changed to files; a call that failed changed none.
func addChanges(files []changedFile, t *core.ToolCall) []changedFile {
	if t.IsError {
		return files
	}
	diffs := toolDiffs(t)
	if t.Name == "Write" {
		content, _ := t.Input["content"].(string)
		diffs = []transcript.DiffHunk{{FilePath: t.FilePath, NewString: content}}
	}
	for _, d := range diffs {
		if d.FilePath == "" {
			continue
		}
		at := -1
		for i := range files {
			if files[i].path == d.FilePath {
				at = i
			}
		}
		if at < 0 {
			at = len(files)
			files = append(files, changedFile{path: d.FilePath})
		}
		f := &files[at]
		f.diffs = append(f.diffs, d)
		for _, l := range computeLineDiff(d.OldString, d.NewString) {
			switch l.op {
			case '+':
				f.add++
			case '-':
				f.del++
			}
		}
	}
	return files
}

// toolDiffs is what a call changed, from what it was given or, failing that,
// from what was made of it.
func toolDiffs(t *core.ToolCall) []transcript.DiffHunk {
	if diffs := transcript.ExtractToolDetail(t).Diffs; len(diffs) > 0 {
		return diffs
	}
	if d := t.Diff; d != nil && (d.OldString != "" || d.NewString != "") {
		return []transcript.DiffHunk{{FilePath: d.Path, OldString: d.OldString, NewString: d.NewString}}
	}
	return nil
}

// runSpan is how long the run items[from:to] took: from the item before it, a
// message or the agent's words, to the agent's next words or its last call.
func runSpan(items []core.ChatItem, from, to int) time.Duration {
	var start time.Time
	for k := from - 1; k >= 0; k-- {
		if items[k].Kind != core.ItemRecap {
			start = items[k].Time
			break
		}
	}
	end := items[to-1].Time
	if t := items[to-1].Tool; t != nil && t.FinishedAt.After(end) {
		end = t.FinishedAt
	}
	for k := to; k < len(items); k++ {
		if items[k].Kind == core.ItemRecap {
			continue
		}
		if items[k].Kind == core.ItemAssistant && !items[k].Time.IsZero() {
			end = items[k].Time
		}
		break
	}
	if start.IsZero() || end.IsZero() {
		return 0
	}
	if d := end.Sub(start).Round(time.Second); d >= time.Second && d <= 12*time.Hour {
		return d
	}
	return 0
}

// thoughtTime is how long the thinking items[i] took, from the item before it.
func thoughtTime(items []core.ChatItem, i int) time.Duration {
	if i <= 0 || items[i-1].Time.IsZero() || items[i].Time.IsZero() {
		return 0
	}
	d := items[i].Time.Sub(items[i-1].Time)
	if d <= 0 || d >= time.Hour {
		return 0
	}
	return max(time.Second, d.Round(time.Second))
}

func thoughtFor(d time.Duration) string {
	switch {
	case d >= time.Minute:
		return i18n.T("herdr.chat.thoughtForDuration", "Thought for {{duration}}", "duration", core.FormatStepDuration(d))
	case d > 0:
		return i18n.T("herdr.chat.thoughtFor", "Thought for {{seconds}}s", "seconds", strconv.Itoa(int(d/time.Second)))
	}
	return i18n.T("herdr.chat.thought", "Thought")
}

var mcpTool = regexp.MustCompile(`^mcp__([^_]+(?:_[^_]+)*)__(.+)$`)

func bareToolName(name string) string {
	name = strings.TrimSpace(name)
	for _, prefix := range []string{"default_api:", "functions.", "mcp_tools_"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			return rest
		}
	}
	return name
}

// toolTitle is a tool's name as words.
func toolTitle(name string) string {
	s := bareToolName(name)
	if m := mcpTool.FindStringSubmatch(s); m != nil {
		s = m[2]
	}
	return upperFirst(strings.NewReplacer("_", " ", "-", " ").Replace(strings.TrimSpace(s)))
}

func upperFirst(s string) string {
	first, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return strings.ToUpper(string(first)) + s[n:]
}

type stepKind int

const (
	stepCommand stepKind = iota
	stepEdit
	stepRead
	stepSearch
	stepWeb
	stepAgent
	stepOther
	stepKinds
)

func kindOf(tool string) stepKind {
	switch strings.ToLower(bareToolName(tool)) {
	case "bash", "bashoutput", "shell", "exec_command", "local_shell", "run_command", "terminal":
		return stepCommand
	case "edit", "multiedit", "write", "notebookedit", "apply_patch", "edit_file", "write_file", "write_to_file", "replace_file_content", "multi_replace_file_content":
		return stepEdit
	case "read", "view", "read_file", "view_file", "view_file_outline", "view_code_item", "list_dir":
		return stepRead
	case "grep", "glob", "ls", "find", "search", "grep_search", "find_by_name", "search_files", "ripgrep":
		return stepSearch
	case "webfetch", "websearch", "web_search", "search_web", "read_url_content", "fetch_url":
		return stepWeb
	case "task", "agent", "invoke_subagent", "subagent":
		return stepAgent
	}
	return stepOther
}

func (k stepKind) phrase(n int) string {
	switch k {
	case stepCommand:
		return i18n.N("herdr.steps.command", n, "ran {{count}} command", "ran {{count}} commands")
	case stepEdit:
		return i18n.N("herdr.steps.edit", n, "edited {{count}} file", "edited {{count}} files")
	case stepRead:
		return i18n.N("herdr.steps.read", n, "read {{count}} file", "read {{count}} files")
	case stepSearch:
		return i18n.N("herdr.steps.search", n, "searched once", "searched {{count}} times")
	case stepWeb:
		return i18n.N("herdr.steps.web", n, "looked up {{count}} page", "looked up {{count}} pages")
	case stepAgent:
		return i18n.N("herdr.steps.agent", n, "ran {{count}} subagent", "ran {{count}} subagents")
	}
	return i18n.N("herdr.steps.other", n, "{{count}} other step", "{{count}} other steps")
}

// stepsSummary says what tools did: "Ran 4 commands, edited 2 files". A file
// edited twice counts once, and a tool of no known kind goes by its own words.
func stepsSummary(tools []*core.ToolCall) string {
	var counts [stepKinds]int
	edited := map[string]bool{}
	var others []*core.ToolCall
	for _, t := range tools {
		k := kindOf(t.Name)
		paths := []string{t.FilePath}
		if k == stepEdit {
			if t.Name == "apply_patch" {
				if diffs := toolDiffs(t); len(diffs) > 0 {
					paths = nil
					for _, d := range diffs {
						paths = append(paths, d.FilePath)
					}
				}
			}
			for _, path := range paths {
				if path == "" || !edited[path] {
					counts[k]++
				}
				edited[path] = true
			}
			continue
		}
		if k == stepOther {
			others = append(others, t)
		}
		counts[k]++
	}
	var parts []string
	for k, n := range counts {
		if n == 0 {
			continue
		}
		phrase := ""
		if stepKind(k) == stepOther {
			phrase = othersPhrase(others)
		}
		if phrase == "" {
			phrase = stepKind(k).phrase(n)
		}
		parts = append(parts, phrase)
	}
	return upperFirst(strings.Join(parts, i18n.T("herdr.steps.separator", ", ")))
}

// othersPhrase names the tools of no known kind, when one name covers them.
func othersPhrase(others []*core.ToolCall) string {
	first := toolTitle(others[0].Name)
	if len(others) == 1 {
		if s := []rune(cleanSingleLine(others[0].Summary)); len(s) > 56 {
			return string(s[:56]) + "…"
		} else if len(s) > 0 {
			return string(s)
		}
		return first
	}
	for _, t := range others[1:] {
		if toolTitle(t.Name) != first {
			return ""
		}
	}
	return first + " ×" + strconv.Itoa(len(others))
}

// noticeEvent is a line Claude Code writes about work it set going: `Background
// command "make test" completed (exit code 0)`.
type noticeEvent struct {
	subject noticeSubject
	name    string
	state   noticeState
	exit    string // the code of a command that failed
	rest    string
}

type (
	noticeSubject int
	noticeState   int
)

const (
	noticeCommand noticeSubject = iota
	noticeAgent
	noticeMonitor
	noticeTask
)

const (
	noticeOther noticeState = iota
	noticeDone
	noticeFailed
	noticeWaiting
	noticeStopped
)

var (
	noticeLine     = regexp.MustCompile(`(?i)^\s*(background command|background task|command|subagent|agent|monitor|task|workflow)\s+"([^"\n]+)"\s+([^\n]+?)\s*$`)
	exitCode       = regexp.MustCompile(`(?i)exit code (-?\d+)`)
	noticeFails    = regexp.MustCompile(`(?i)\b(fail|error|crash)`)
	noticeWaits    = regexp.MustCompile(`(?i)\bwaiting\b`)
	noticeStops    = regexp.MustCompile(`(?i)\b(stopped|killed|cancel+ed|interrupted|timed out)\b`)
	noticeFinishes = regexp.MustCompile(`(?i)^(has )?(finished|completed|succeeded|done)\b`)
)

func parseNotice(text string) (noticeEvent, bool) {
	m := noticeLine.FindStringSubmatch(text)
	if m == nil {
		return noticeEvent{}, false
	}
	ev := noticeEvent{subject: noticeTask, name: strings.TrimSpace(m[2]), rest: strings.TrimSuffix(m[3], ".")}
	switch strings.ToLower(m[1]) {
	case "background command", "command":
		ev.subject = noticeCommand
	case "agent", "subagent":
		ev.subject = noticeAgent
	case "monitor":
		ev.subject = noticeMonitor
	}
	code := exitCode.FindStringSubmatch(ev.rest)
	switch {
	case code != nil && code[1] == "0":
		ev.state = noticeDone
	case code != nil:
		ev.state, ev.exit = noticeFailed, code[1]
	case noticeFails.MatchString(ev.rest):
		ev.state = noticeFailed
	case noticeWaits.MatchString(ev.rest):
		ev.state = noticeWaiting
	case noticeStops.MatchString(ev.rest):
		ev.state = noticeStopped
	case noticeFinishes.MatchString(ev.rest):
		ev.state = noticeDone
	}
	return ev, true
}

func (ev noticeEvent) subjectLabel() string {
	switch ev.subject {
	case noticeCommand:
		return i18n.T("herdr.chat.event.command", "Background command")
	case noticeAgent:
		return i18n.T("herdr.chat.event.agent", "Agent")
	case noticeMonitor:
		return i18n.T("herdr.chat.event.monitor", "Monitor")
	}
	return i18n.T("herdr.chat.event.task", "Task")
}

func (ev noticeEvent) stateLabel() string {
	switch {
	case ev.exit != "":
		return i18n.T("herdr.chat.event.exit", "exited with code {{code}}", "code", ev.exit)
	case ev.state == noticeDone && ev.subject == noticeCommand:
		return i18n.T("herdr.chat.event.completed", "completed")
	case ev.state == noticeDone:
		return i18n.T("herdr.chat.event.finished", "finished")
	case ev.state == noticeFailed:
		return i18n.T("herdr.chat.event.failed", "failed")
	case ev.state == noticeWaiting:
		return i18n.T("herdr.chat.event.waiting", "waiting on its background work")
	case ev.state == noticeStopped:
		return i18n.T("herdr.chat.event.stopped", "stopped")
	}
	return ev.rest
}

// staleNotices are the notices that a job is waiting which a later one of the
// same job makes stale: Claude Code writes one each time it looks in on it.
func staleNotices(items []core.ChatItem) map[string]bool {
	type job struct {
		subject noticeSubject
		name    string
	}
	seen, stale := map[job]bool{}, map[string]bool{}
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind != core.ItemNotice {
			continue
		}
		ev, ok := parseNotice(items[i].Text)
		if !ok {
			continue
		}
		j := job{ev.subject, ev.name}
		if seen[j] && ev.state == noticeWaiting {
			stale[items[i].ID] = true
		}
		seen[j] = true
	}
	return stale
}
