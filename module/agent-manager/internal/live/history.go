package live

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

var recordedKinds = map[string]agents.EntryKind{"user": agents.EntryUser, "assistant": agents.EntryAssistant, "thought": agents.EntryThought, "tool": agents.EntryTool}

func recordedTool(m *agents.RecordedMessage) toolState {
	return toolState{status: m.Status, kind: m.ToolKind, title: m.Title, command: m.Command, output: m.Text, locations: m.Locations, atMs: m.AtMs}
}

func (v *view) recordedRow(m *agents.RecordedMessage, kind agents.EntryKind, turn uint64) row {
	r := row{Entry: agents.Entry{Recorded: true, Kind: kind, Turn: turn, AtMs: m.AtMs}}
	if kind != agents.EntryTool {
		r.ID = m.ID
		r.setPrompt(m.Text)
		return r
	}
	if r.ID = m.ToolCallID; r.ID == "" {
		r.mirror = m.ID
	}
	v.updateTool(&r, recordedTool(m))
	if r.Title == "" {
		r.Title = agents.Clip(m.ToolName, maxTitle)
	}
	return r
}

// fits says whether a view that shows only records has room for a page.
func (v *view) fits(messages []agents.RecordedMessage) bool {
	alone := newView("", v.cwd)
	alone.fold(messages, false)
	return !alone.full()
}

// page shows a page of a record. A page the view has already only counts its ticket. In a view that
// shows only records (viewer), the page takes the place of the others when it has no room beside them;
// the answer says that.
func (v *view) page(ticket uint64, of pageRange, messages []agents.RecordedMessage, viewer, replace bool) (restarted bool) {
	if ticket <= v.ticket {
		return v.restarted
	}
	v.ticket = ticket
	if !replace && v.shown != nil && *v.shown == of {
		return v.restarted
	}
	v.restarted = viewer && !v.room()
	if v.restarted || replace {
		v.dropRecorded()
	}
	v.fold(messages, of.before)
	if viewer && !v.restarted && v.full() {
		v.restarted = true
		v.dropRecorded()
		v.fold(messages, of.before)
	}
	if v.restarted {
		v.trimmed, v.lost = 0, 0
	}
	v.shown = &of
	v.restart()
	return v.restarted
}

// fold puts the messages before or after the recorded rows. A live row wins over a message of the
// same ID; messages of the same ID share a row.
func (v *view) fold(messages []agents.RecordedMessage, before bool) {
	v.recorded = v.recorded || len(messages) > 0
	if v.high == 0 {
		v.low, v.high = recordBase, recordBase
	}
	user := func(id string) rowKey { return rowKey{recorded: true, id: id} }
	turns, seen := uint64(0), map[string]bool{}
	for _, m := range messages {
		if _, shown := v.index[user(m.ID)]; m.Role == "user" && (m.ID == "" || !shown && !seen[m.ID]) {
			seen[m.ID] = true
			turns++
		}
	}
	next := v.high
	if before {
		v.low -= turns
		next = v.low
	} else {
		v.high += turns
	}
	turn := next

	page := newView("", v.cwd)
	page.serial = v.serial
	for i := range messages {
		m := &messages[i]
		kind, ok := recordedKinds[m.Role]
		if !ok {
			continue
		}
		if kind == agents.EntryUser {
			if at, ok := page.index[user(m.ID)]; ok && m.ID != "" {
				turn = page.rows[at].Turn
			} else if at, ok := v.index[user(m.ID)]; ok && m.ID != "" {
				turn = v.rows[at].Turn
			} else {
				next++
				turn = next
			}
		}
		r := v.recordedRow(m, kind, turn)
		key, keyed := r.key()
		if at, ok := page.index[key]; keyed && ok {
			if kind == agents.EntryTool {
				page.updateTool(&page.rows[at], recordedTool(m))
			}
			continue
		}
		at, ok := v.index[key]
		if !keyed || !ok {
			page.append(r)
			continue
		}
		later := &v.rows[at]
		switch {
		case !later.Recorded:
		case !before && kind == agents.EntryTool:
			v.updateTool(later, recordedTool(m))
		case before:
			// The row moves to the earlier page, where its call or message starts.
			if kind == agents.EntryTool {
				v.updateTool(&r, toolState{
					status: later.Status, kind: later.ToolKind, title: later.Title, command: later.Command, output: later.Output,
					locations: later.Locations, diff: later.Diff, atMs: later.AtMs,
				})
			}
			serial := later.Serial
			later.Serial = 0
			page.rows[page.append(r)].Serial = serial
		}
	}
	v.serial = page.serial
	for at := range page.rows {
		if r := &page.rows[at]; r.Kind == agents.EntryTool && r.Status == "" {
			r.Status = "completed"
		}
	}
	v.rows = slices.DeleteFunc(v.rows, func(r row) bool { return r.Serial == 0 })
	at := 0
	if !before {
		if at = slices.IndexFunc(v.rows, func(r row) bool { return !r.Recorded }); at < 0 {
			at = len(v.rows)
		}
	}
	v.rows = slices.Insert(v.rows, at, page.rows...)
	v.reindex()
}

func (v *view) dropRecorded() {
	v.recorded, v.shown = false, nil
	v.rows = slices.DeleteFunc(v.rows, func(r row) bool { return r.Recorded })
	v.low, v.high = 0, 0
	for _, r := range v.rows {
		if r.Turn >= recordFloor {
			v.low, v.high = recordBase, max(v.high, r.Turn)
		}
	}
	v.reindex()
}

// clearRecorded takes the recorded messages out of the view.
func (v *view) clearRecorded() {
	v.dropRecorded()
	v.restart()
}
