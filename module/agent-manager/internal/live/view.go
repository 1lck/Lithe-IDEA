package live

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ring"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The bounds of a view. The oldest quarter of the rows goes when there are too many.
const (
	maxRows      = 2000
	maxViewBytes = 4 << 20
	maxText      = agents.MaxEntryBytes
	maxOutput    = 16 << 10
	maxTitle     = 1 << 10
	// maxEdits and maxViewBytes bound the edits a reader can catch up with; beyond, it starts over.
	maxEdits = 512
)

// Turns read from a record count up and down from recordBase, those of a session from 1.
const (
	recordBase  = 1 << 62
	recordFloor = 1 << 61
)

// view is the conversation of a session, or of a record that is read, as the windows show it. What a
// reader was given never changes: rows are copied, and the lists in them, in the header and in the
// files are replaced as a whole.
type view struct {
	// owner is the agent that has to be readable for recorded messages to show, "" for none.
	owner, cwd string

	rows []row
	// index finds the row that a later event or message is about.
	index  map[rowKey]int
	serial uint64
	// opening is the row of the last prompt that opened a turn, -1 without one.
	opening int
	bytes   int
	// trimmed is how many rows went for want of room, lost how many lines of the CLI were too long.
	trimmed, lost int

	// low and high are the first and last turn of the recorded messages, 0 before the first page.
	low, high uint64
	// recorded says that the view has shown recorded messages.
	recorded bool
	// ticket is of the last page or clear, shown of the page the view has last, and restarted what that
	// answered.
	ticket    uint64
	shown     *pageRange
	restarted bool

	revision uint64
	// edits lead from the revision oldest to this one, size is about what they hold.
	edits         ring.Buffer[edit]
	oldest        uint64
	lastRead      uint64
	size          int
	header        agents.Header
	headerChanged uint64
	files         agents.ProjectedFiles
	filesChanged  uint64
}

type pageRange struct {
	start, end uint64
	before     bool
}

type row struct {
	agents.Entry
	// mirror identifies a recorded tool message without a call ID.
	mirror string
	// growing holds Text while pieces are added to it.
	growing *strings.Builder
}

type rowKey struct {
	recorded, mirror bool
	kind             agents.EntryKind
	id               string
}

type edit struct {
	revision uint64
	agents.RowEdit
	size int
}

func newView(owner, cwd string) *view {
	return &view{owner: owner, cwd: cwd, index: map[rowKey]int{}, opening: -1, header: agents.Header{CanPrompt: true}}
}

// tail is the end of a text, from the start of a character.
func tail(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	text = text[len(text)-limit:]
	for i := range min(len(text), utf8.UTFMax) {
		if utf8.RuneStart(text[i]) {
			return text[i:]
		}
	}
	return text
}

func changesFiles(toolKind string) bool {
	return toolKind == "edit" || toolKind == "delete" || toolKind == "move"
}

// pathBytes is about what a path costs in its row and in the lists of changed files.
func (v *view) pathBytes(path string) int { return 4*(len(path)+32) + 3*len(v.cwd) }

func (v *view) sizeOf(r *row) int {
	size := 64 + len(r.ID) + len(r.mirror) + len(r.Text) + len(r.Title) + len(r.Command) + len(r.Output)
	for _, location := range r.Locations {
		size += v.pathBytes(location.Path)
	}
	if r.Diff != nil {
		size += v.pathBytes(r.Diff.Path) + len(r.Diff.NewText)
		if r.Diff.OldText != nil {
			size += len(*r.Diff.OldText)
		}
	}
	for _, path := range r.Attachments {
		size += len(path) + 16
	}
	for _, reference := range r.References {
		size += len(reference.ID) + len(reference.Name) + 32
	}
	return size
}

func (r *row) key() (rowKey, bool) {
	switch {
	case !r.Recorded && r.Turn >= recordFloor:
		// A live row of an earlier session: this session's IDs may be the same.
		return rowKey{}, false
	case r.mirror != "":
		return rowKey{recorded: true, mirror: true, id: r.mirror}, true
	}
	return rowKey{recorded: r.Recorded, kind: r.Kind, id: r.ID}, r.ID != "" && r.Kind <= agents.EntryTool
}

func (r *row) setPrompt(text string) {
	r.Text = agents.Clip(text, maxText)
	r.Retryable = r.Kind == agents.EntryUser && !r.Supplement && r.Turn != 0 && len(text) <= maxText && (text != "" || len(r.Attachments) > 0)
}

// toolState is what an event or a recorded message says about a tool call; empty is nothing.
type toolState struct {
	status, kind, title, command, output string
	locations                            []agents.ToolLocation
	diff                                 *agents.ToolDiff
	atMs                                 int64
}

func (v *view) updateTool(r *row, to toolState) {
	for _, field := range []struct {
		of *string
		to string
	}{
		{&r.Status, to.status}, {&r.ToolKind, to.kind}, {&r.Title, agents.Clip(to.title, maxTitle)},
		{&r.Command, agents.Clip(to.command, maxOutput)}, {&r.Output, tail(to.output, maxOutput)},
	} {
		if field.to != "" {
			*field.of = field.to
		}
	}
	if to.diff != nil {
		diff := agents.ToolDiff{Path: agents.Clip(to.diff.Path, maxTitle), NewText: agents.Clip(to.diff.NewText, maxText)}
		if to.diff.OldText != nil {
			old := agents.Clip(*to.diff.OldText, maxText)
			diff.OldText = &old
		}
		r.Diff = &diff
	}
	if len(to.locations) > 0 {
		r.Locations = nil
		left := 4 * maxText
		for _, location := range to.locations {
			if left -= v.pathBytes(location.Path); left < 0 {
				break
			}
			r.Locations = append(r.Locations, location)
		}
	}
	if r.AtMs == 0 {
		r.AtMs = to.atMs
	}
}

func (v *view) append(r row) int {
	v.serial++
	r.Serial = v.serial
	at := len(v.rows)
	v.note(&r, at)
	v.rows = append(v.rows, r)
	return at
}

func (v *view) note(r *row, at int) {
	if r.Kind == agents.EntryUser && !r.Supplement {
		v.opening = at
	}
	if key, ok := r.key(); ok {
		v.index[key] = at
	}
	v.bytes += v.sizeOf(r)
}

func (v *view) reindex() {
	clear(v.index)
	v.opening, v.bytes = -1, 0
	for at := range v.rows {
		v.note(&v.rows[at], at)
	}
}

func (v *view) full() bool { return len(v.rows) > maxRows || v.bytes > maxViewBytes }

func (v *view) room() bool { return len(v.rows) < maxRows*3/4 && v.bytes < maxViewBytes*3/4 }

// trim makes room and says how many rows went.
func (v *view) trim() (cut int) {
	for len(v.rows) > 1 && v.full() {
		count := max(len(v.rows)/4, 1)
		v.rows = slices.Clone(v.rows[count:])
		v.reindex()
		cut += count
	}
	v.trimmed += cut
	return cut
}

// path is a path an agent named, from the directory of the conversation.
func (v *view) path(raw string) string {
	switch {
	case v.cwd == "":
		return raw
	case filepath.IsAbs(raw):
		return filepath.Clean(raw)
	}
	return filepath.Join(v.cwd, raw)
}

// listFiles lists the files the tool calls changed: all, by turn, and by the span of rows between two
// prompts, which its first row names.
func (v *view) listFiles() {
	type of struct {
		number uint64
		path   string
	}
	files := agents.ProjectedFiles{Turns: map[uint64][]string{}, Spans: map[uint64][]string{}}
	seen, turnSeen, spanSeen := map[string]bool{}, map[of]bool{}, map[of]bool{}
	var span, previous uint64
	for at := range v.rows {
		r := &v.rows[at]
		if r.Kind == agents.EntryUser {
			previous = 0
			continue
		}
		if r.Turn == 0 || r.Turn != previous {
			span, previous = r.Serial, r.Turn
		}
		add := func(raw string) {
			if raw == "" {
				return
			}
			path := v.path(raw)
			if !seen[path] {
				seen[path] = true
				files.Session = append(files.Session, path)
			}
			if in := (of{r.Turn, path}); !turnSeen[in] {
				turnSeen[in] = true
				files.Turns[r.Turn] = append(files.Turns[r.Turn], path)
			}
			if in := (of{span, path}); !spanSeen[in] {
				spanSeen[in] = true
				files.Spans[span] = append(files.Spans[span], path)
			}
		}
		if r.Diff != nil {
			add(r.Diff.Path)
		}
		if changesFiles(r.ToolKind) {
			for _, location := range r.Locations {
				add(location.Path)
			}
		}
	}
	v.files, v.filesChanged = files, v.revision
}

// change is a change of the rows by one event.
type change struct {
	agents.RowEdit
	size int
	made bool
}

// put is the change to the row at. size is what it adds to the memory in use.
func (v *view) put(at, size int) change {
	return change{agents.RowEdit{At: at, Row: new(v.rows[at].Entry)}, size + 256, true}
}

// A burst of deltas to the same row needs only its latest text. An edit
// that has reached a reader is immutable, and a cut changes the row indices.
func (v *view) putDelta(at, size int) change {
	if n := v.edits.Len(); n > 0 {
		last := v.edits.At(n - 1)
		if last.revision > v.lastRead && last.Cut == 0 && last.At == at {
			v.edits.PopBack()
			v.size -= last.size
			last.Row.Text = v.rows[at].Text
			return change{last.RowEdit, last.size + size, true}
		}
	}
	return v.put(at, size)
}

func (v *view) add(r row) change {
	at := v.append(r)
	return v.put(at, v.sizeOf(&r))
}

// apply brings the view up to date with an event of its session.
func (v *view) apply(e *agents.Event) {
	v.revision++
	made, files := v.changeRows(e)
	made.Cut = v.trim()
	if files || made.Cut > 0 {
		v.listFiles()
	}
	if made.made || made.Cut > 0 {
		if v.edits.Len() == maxEdits {
			v.dropEdit()
		}
		v.edits.Push(edit{v.revision, made.RowEdit, made.size})
		v.size += made.size
	}
	for v.size > maxViewBytes {
		v.dropEdit()
	}
	if v.changeHeader(e) {
		v.headerChanged = v.revision
	}
}

func (v *view) dropEdit() {
	old := v.edits.PopFront()
	v.oldest = old.revision
	v.size -= old.size
}

func (v *view) changeRows(e *agents.Event) (made change, files bool) {
	switch e.Kind {
	case "message":
		kind := agents.EntryAssistant
		if e.Role == "thought" {
			kind = agents.EntryThought
		}
		at, ok := v.index[rowKey{kind: kind, id: e.MessageID}]
		if !ok {
			return v.add(row{Entry: agents.Entry{Kind: kind, Turn: e.Turn, ID: e.MessageID, Text: agents.Clip(e.Text, maxText)}}), false
		}
		r := &v.rows[at]
		before := len(r.Text)
		// Keep the initial row or a replacement separate from the following
		// deltas. Only an existing builder continues a previous delta.
		continuing := e.Delta && r.growing != nil
		if e.Delta {
			if r.growing == nil {
				r.growing = new(strings.Builder)
				r.growing.WriteString(r.Text)
			}
			r.growing.WriteString(agents.Clip(e.Text, maxText-before))
			r.Text = r.growing.String()
		} else {
			r.Text, r.growing = agents.Clip(e.Text, maxText), nil
		}
		v.bytes += len(r.Text) - before
		if continuing {
			return v.putDelta(at, len(r.Text)-before), false
		}
		return v.put(at, len(e.Text)), false
	case "toolCall":
		at, ok := v.index[rowKey{kind: agents.EntryTool, id: e.ToolCallID}]
		if !ok {
			at = v.append(row{Entry: agents.Entry{Kind: agents.EntryTool, Turn: e.Turn, ID: e.ToolCallID}})
		}
		r := &v.rows[at]
		before := v.sizeOf(r)
		v.updateTool(r, toolState{status: e.Status, kind: e.ToolKind, title: e.Title, command: e.Command, output: e.Output, locations: e.Locations, diff: e.Diff})
		after := v.sizeOf(r)
		v.bytes += after - before
		return v.put(at, after), len(e.Locations) > 0 || e.ToolKind != "" || e.Diff != nil
	case "promptDispatched", "inputResolved":
		if e.Content == nil || e.Kind == "inputResolved" && !e.Accepted {
			break
		}
		r := row{Entry: agents.Entry{Kind: agents.EntryUser, Turn: e.Turn, ID: e.Content.ID, Supplement: e.Kind == "inputResolved", References: e.Content.References}}
		for _, attached := range e.Content.Attachments {
			r.Attachments = append(r.Attachments, attached.Path)
		}
		r.setPrompt(e.Content.Text)
		return v.add(r), false
	case "notice":
		return v.add(row{Entry: agents.Entry{
			Kind: agents.EntryNotice, Turn: v.header.ActiveTurn, Level: e.Level, Code: agents.Clip(e.Code, 128), Text: agents.Clip(e.Text, maxText),
		}}), false
	case "turnEnded":
		if e.Reason != "completed" {
			return v.add(row{Entry: agents.Entry{Kind: agents.EntryNotice, Turn: e.Turn, Level: "warning", Code: e.Reason, Text: agents.Clip(e.Message, maxText)}}), false
		}
	case "outputLineDropped":
		v.lost++
	}
	return change{}, false
}

func (v *view) changeHeader(e *agents.Event) bool {
	h := &v.header
	switch e.Kind {
	case "started":
		h.PluginID, h.AgentID = e.PluginID, e.AgentID
		if e.Resume != "" {
			h.AgentSessionID = e.Resume
		}
	case "session":
		for _, field := range []struct {
			of *string
			to string
		}{{&h.AgentSessionID, e.AgentSessionID}, {&h.Model, e.Model}, {&h.Effort, e.Effort}, {&h.AgentVersion, e.AgentVersion}} {
			if field.to != "" {
				*field.of = field.to
			}
		}
	case "interactionState":
		state := e.InteractionState
		h.Interaction, h.ActiveTurn, h.CanPrompt = &state, state.ActiveTurn, state.CanPrompt
	case "turnStarted":
		h.ActiveTurn, h.CanPrompt = e.Turn, false
	case "turnEnded":
		if h.ActiveTurn == e.Turn {
			h.ActiveTurn, h.CanPrompt = 0, h.Interaction == nil
		}
		h.Pending = without(h.Pending, func(p agents.Permission) bool { return p.Turn == e.Turn })
	case "permissionRequested", "permissionDecided":
		h.Pending = without(h.Pending, func(p agents.Permission) bool { return p.Permission == e.Permission })
		if e.Kind == "permissionRequested" {
			h.Pending = append(h.Pending, agents.Permission{Turn: e.Turn, Permission: e.Permission, Title: e.Title, ToolCallID: e.ToolCallID, Options: e.Options})
		}
	case "plan":
		h.Plan = e.Entries
	case "configOptions":
		h.ConfigOptions = e.ConfigOptions
	case "composerItems":
		h.ComposerItems = e.Items
	case "usage":
		h.Usage = &agents.Usage{Model: cmp.Or(e.Model, h.Model), Tokens: e.Tokens, ContextUsed: e.ContextUsed, ContextWindow: e.ContextWindow, CostUSD: e.CostUSD}
	case "rateLimits":
		h.RateLimits, h.RatePlan = e.Windows, e.Plan
	case "exited":
		h.Exit = &agents.Exit{Reason: e.Reason, ExitCode: e.ExitCode, StderrTail: e.StderrTail}
		h.ActiveTurn, h.CanPrompt = 0, false
		h.Pending, h.ConfigOptions, h.ComposerItems, h.Interaction = nil, nil, nil, nil
	default:
		return false
	}
	return true
}

// without is a new list of the items that are not gone.
func without[T any](items []T, gone func(T) bool) []T {
	return slices.DeleteFunc(slices.Clone(items), gone)
}

// read is what changed since the revision after.
func (v *view) read(after uint64) agents.ViewUpdate {
	v.lastRead = v.revision
	update := agents.ViewUpdate{Base: after, Revision: v.revision, Ticket: v.ticket, Room: v.room(), Dropped: v.trimmed + v.lost}
	if v.opening >= 0 {
		update.Opening = v.rows[v.opening].Serial
	}
	if after == 0 || after < v.oldest || after > v.revision {
		update.Reset, update.Header, update.Files = true, new(v.header), new(v.files)
		update.Rows = make([]agents.Entry, len(v.rows))
		for at := range v.rows {
			update.Rows[at] = v.rows[at].Entry
		}
		return update
	}
	// A window usually needs only the last few edits. Revisions can skip
	// numbers when an event changes only the header.
	first := v.edits.Len()
	for first > 0 && v.edits.At(first-1).revision > after {
		first--
	}
	if first < v.edits.Len() {
		update.Edits = make([]agents.RowEdit, v.edits.Len()-first)
		for i := range update.Edits {
			update.Edits[i] = v.edits.At(first + i).RowEdit
		}
	}
	if v.headerChanged > after {
		update.Header = new(v.header)
	}
	if v.filesChanged > after {
		update.Files = new(v.files)
	}
	return update
}

// restart has every reader read the view from the start.
func (v *view) restart() {
	v.trim()
	v.revision++
	v.edits, v.size, v.oldest = ring.Buffer[edit]{}, 0, v.revision
	v.headerChanged = v.revision
	v.listFiles()
}

// canRetry says whether the last prompt is this one and can be sent again.
func (v *view) canRetry(serial uint64, text string, paths []string) bool {
	if !v.header.CanPrompt || v.opening < 0 {
		return false
	}
	r := &v.rows[v.opening]
	return r.Serial == serial && r.Retryable && r.Text == text && slices.Equal(r.Attachments, paths)
}

// resume takes over the rows of the view of the session this one goes on with. Its turns count as
// recorded ones, for this session starts counting anew.
func (v *view) resume(from *view, history bool) {
	for _, r := range from.rows {
		if r.Recorded && !history {
			continue
		}
		r.growing = nil
		r.Retryable = r.Retryable && !r.Recorded
		v.recorded = v.recorded || r.Recorded
		v.rows = append(v.rows, r)
	}
	v.serial, v.low, v.high = from.serial, recordBase, max(from.high, recordBase)
	if from.low != 0 {
		v.low = from.low
	}
	turns := map[uint64]uint64{}
	for at := range v.rows {
		turn := &v.rows[at].Turn
		if *turn == 0 || *turn >= recordFloor {
			continue
		}
		if turns[*turn] == 0 {
			v.high++
			turns[*turn] = v.high
		}
		*turn = turns[*turn]
	}
	v.trimmed, v.lost, v.ticket = from.trimmed, from.lost, from.ticket
	if history {
		v.shown = from.shown
	}
	v.reindex()
	v.trim()
	if v.opening >= 0 && !v.rows[v.opening].Retryable {
		v.opening = -1
	}
	v.listFiles()
}
