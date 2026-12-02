package agents

// A recorded session's pages fold into a Transcript the way a live session's events do, so the
// window shows a recorded turn with the same rows as a live one: each user message starts a
// turn, and a tool call and its result, separate messages with the same toolCallID, fold into
// one tool call whose later details replace the earlier ones.

// recordTurnBase numbers recorded turns far above any turn Core gives a live session, so a
// resumed conversation shows its record before its live turns without the two meeting. Earlier
// pages take the turns below it, never down to recordTurnFloor.
const (
	recordTurnBase  uint64 = 1 << 62
	recordTurnFloor uint64 = 1 << 61
)

// RecordedTurn reports whether turn is a turn of recorded messages.
func RecordedTurn(turn uint64) bool { return turn >= recordTurnFloor }

// HasRoomForRecord reports whether the transcript can take another page of a record without
// dropping entries to keep its bounds.
func (t *Transcript) HasRoomForRecord() bool {
	return len(t.Entries) < MaxEntries*3/4 && t.bytes < MaxTotalBytes*3/4
}

// AppendRecorded folds a page of recorded messages after the transcript's entries.
func (t *Transcript) AppendRecorded(messages []RecordedMessage) {
	t.startRecord()
	for _, message := range messages {
		t.applyRecorded(message, &t.recordHigh)
	}
}

// PrependRecorded folds a page of recorded messages, the one before the record's earliest page,
// in front of the transcript's entries. A tool call whose result the transcript holds already
// takes the place of that result, and a message the transcript holds already is shown once.
func (t *Transcript) PrependRecorded(messages []RecordedMessage) {
	t.startRecord()
	users := uint64(0)
	for _, message := range messages {
		if message.Role == "user" {
			users++
		}
	}
	// The page's last turn continues into the transcript's first entries, which have the
	// record's lowest turn.
	turn := t.recordLow - users
	if turn < recordTurnFloor {
		return
	}
	page := &Transcript{index: map[string]int{}, serial: t.serial}
	for _, message := range messages {
		page.applyRecorded(message, &turn)
	}
	t.recordLow -= users
	t.serial = page.serial
	replaced := map[int]bool{}
	for i := range page.Entries {
		entry := &page.Entries[i]
		if entry.ID == "" {
			continue
		}
		switch entry.Kind {
		case EntryAssistant, EntryThought:
			if at, ok := t.index["m:"+entry.ID]; ok {
				replaced[at] = true
			}
		case EntryTool:
			if at, ok := t.index["t:"+entry.ID]; ok {
				mergeToolCall(entry, t.Entries[at])
				replaced[at] = true
			}
		}
	}
	entries := page.Entries
	for at, entry := range t.Entries {
		if !replaced[at] {
			entries = append(entries, entry)
		}
	}
	t.Entries = entries
	t.bytes = 0
	for _, entry := range t.Entries {
		t.bytes += entrySize(entry)
	}
	t.reindex()
	t.trim()
}

func (t *Transcript) startRecord() {
	if t.index == nil {
		t.index = map[string]int{}
	}
	if t.recordHigh == 0 {
		t.recordLow, t.recordHigh = recordTurnBase, recordTurnBase
	}
}

// applyRecorded folds one recorded message; a user message starts the turn after *turn.
func (t *Transcript) applyRecorded(message RecordedMessage, turn *uint64) {
	switch message.Role {
	case "user":
		*turn++
		t.push(Entry{Kind: EntryUser, Turn: *turn, Text: Clip(message.Text, MaxEntryBytes), AtMs: message.AtMs})
	case "assistant", "thought":
		kind := EntryAssistant
		if message.Role == "thought" {
			kind = EntryThought
		}
		if _, ok := t.index["m:"+message.ID]; ok && message.ID != "" {
			return
		}
		t.push(Entry{Kind: kind, Turn: *turn, ID: message.ID, Text: Clip(message.Text, MaxEntryBytes), AtMs: message.AtMs})
		if message.ID != "" {
			t.index["m:"+message.ID] = len(t.Entries) - 1
		}
	case "tool":
		call := Entry{
			Kind: EntryTool, Turn: *turn, ID: message.ToolCallID, Status: message.Status, ToolKind: message.ToolKind,
			Title:   Clip(firstNonEmpty(message.Title, message.ToolName), 1024),
			Command: Clip(message.Command, MaxOutputBytes), Locations: message.Locations,
			Output: tail(message.Text, MaxOutputBytes), AtMs: message.AtMs,
		}
		if at, ok := t.index["t:"+call.ID]; ok && call.ID != "" {
			entry := &t.Entries[at]
			before := entrySize(*entry)
			later := call
			call = *entry
			mergeToolCall(&call, later)
			*entry = call
			t.bytes += entrySize(*entry) - before
			t.trim()
			return
		}
		if call.Status == "" {
			// A record without the call's state says it ran.
			call.Status = "completed"
		}
		t.push(call)
		if call.ID != "" {
			t.index["t:"+call.ID] = len(t.Entries) - 1
		}
	}
}

// mergeToolCall folds the later message of a tool call into the earlier one: its details
// replace the earlier ones it has.
func mergeToolCall(earlier *Entry, later Entry) {
	earlier.Status = firstNonEmpty(later.Status, earlier.Status)
	earlier.ToolKind = firstNonEmpty(later.ToolKind, earlier.ToolKind)
	earlier.Title = firstNonEmpty(later.Title, earlier.Title)
	earlier.Command = firstNonEmpty(later.Command, earlier.Command)
	if len(later.Locations) > 0 {
		earlier.Locations = later.Locations
	}
	if later.Output != "" {
		earlier.Output = later.Output
	}
	if earlier.AtMs == 0 {
		earlier.AtMs = later.AtMs
	}
}

// DropRecorded removes the recorded messages from the transcript, keeping its live entries.
func (t *Transcript) DropRecorded() {
	kept := t.Entries[:0:0]
	for _, entry := range t.Entries {
		if !RecordedTurn(entry.Turn) {
			kept = append(kept, entry)
		}
	}
	t.Entries = kept
	t.bytes = 0
	for _, entry := range t.Entries {
		t.bytes += entrySize(entry)
	}
	t.recordLow, t.recordHigh = 0, 0
	if t.index == nil {
		t.index = map[string]int{}
	}
	t.reindex()
}
