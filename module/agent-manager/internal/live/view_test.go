package live

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// page is one page of a record; each takes the next bytes.
func (v *view) shows(before bool, messages ...agents.RecordedMessage) bool {
	next := v.ticket + 1
	return v.page(next, pageRange{next, next + 1, before}, messages, false, false)
}

func (v *view) applies(events ...agents.Event) {
	for i := range events {
		v.apply(&events[i])
	}
}

func rowTexts(rows []row) (texts []string) {
	for _, r := range rows {
		texts = append(texts, r.Text)
	}
	return texts
}

func dispatched(turn uint64, text string) agents.Event {
	return agents.Event{Kind: "promptDispatched", Turn: turn, Content: &agents.QueuedInput{Text: text}}
}

// transcript is what a window that follows a view shows.
func transcript(t *testing.T, v *view, updates ...agents.ViewUpdate) *agents.Transcript {
	t.Helper()
	shown := agents.NewTranscript("", "p", "a")
	for _, update := range append(updates, v.read(0)) {
		if !shown.Install(update) {
			t.Fatalf("the update to %d was refused", update.Revision)
		}
	}
	return shown
}

func TestRecordedAndLiveRowsShareAView(t *testing.T) {
	var shared struct {
		Earlier, Later []agents.RecordedMessage
		Events         []agents.Event
		Texts, Files   []string
		Output         string
	}
	sharedFixture(t, "session-projection-v1.json", &shared)
	live := newView("", "")
	live.applies(shared.Events...)
	serial := live.rows[0].Serial
	live.shows(true, shared.Later...)
	live.shows(true, shared.Earlier...)

	read := newView("", "")
	read.shows(true, shared.Later...)
	read.shows(true, shared.Earlier...)
	before := read.read(0)
	read.applies(shared.Events...)
	after := read.read(before.Revision)
	if after.Reset || len(after.Edits) != 2 || after.Header == nil || after.Files != nil {
		t.Fatalf("the update is %+v", after)
	}
	shown := agents.NewTranscript("", "p", "a")
	if !shown.Install(before) || !shown.Install(after) || shown.Install(after) {
		t.Fatal("the updates did not apply once each")
	}
	for _, view := range []*view{live, read} {
		if !slices.Equal(rowTexts(view.rows), shared.Texts) || !slices.Equal(view.files.Session, shared.Files) || view.rows[1].Output != shared.Output {
			t.Fatalf("rows = %+v, files = %+v", view.rows, view.files)
		}
	}
	for i, entry := range shown.Entries {
		if entry.Text != shared.Texts[i] || entry.Serial != read.rows[i].Serial {
			t.Fatalf("the window shows %+v", shown.Entries)
		}
	}
	if live.rows[3].Serial != serial {
		t.Fatal("the live row became another")
	}
	live.clearRecorded()
	if len(live.rows) != 1 || live.rows[0].Serial != serial || !live.read(1).Reset {
		t.Fatalf("rows = %+v", live.rows)
	}
}

func TestAReaderThatIsBehindStartsOver(t *testing.T) {
	v := newView("", "")
	v.applies(agents.Event{Kind: "message", MessageID: "m", Text: strings.Repeat("x", maxText-4)})
	old := v.read(0)
	v.applies(agents.Event{Kind: "message", MessageID: "m", Text: "é中", Delta: true})
	if text := v.rows[0].Text; len(text) != maxText-2 || !strings.HasSuffix(text, "é") {
		t.Fatalf("the text ends in %q", text[len(text)-4:])
	}
	if len(old.Rows[0].Text) != maxText-4 {
		t.Fatal("what a reader has changed")
	}
	for range maxRows + 1 {
		v.applies(agents.Event{Kind: "notice", Text: "test"})
	}
	update := v.read(old.Revision)
	if !update.Reset || update.Dropped == 0 || len(update.Rows) != len(v.rows) || len(v.rows) > maxRows || len(v.edits) > maxEdits {
		t.Fatalf("reset %v, dropped %d, %d rows, %d edits", update.Reset, update.Dropped, len(update.Rows), len(v.edits))
	}
	// A reader that is one behind follows, also where rows leave.
	shown := transcript(t, v)
	for range maxRows {
		v.applies(agents.Event{Kind: "notice", Text: "more"})
		if !shown.Install(v.read(shown.Revision)) {
			t.Fatal("an update was refused")
		}
	}
	if len(shown.Entries) != len(v.rows) || shown.Entries[0].Serial != v.rows[0].Serial || shown.Entries[len(v.rows)-1].Serial != v.rows[len(v.rows)-1].Serial {
		t.Fatalf("the window has %d rows, the view %d", len(shown.Entries), len(v.rows))
	}
}

func TestAViewStaysWithinItsBytes(t *testing.T) {
	body := strings.Repeat("é", maxText)
	v := newView("", "")
	for turn := range uint64(10) {
		v.applies(agents.Event{Kind: "message", Turn: turn + 1, MessageID: strconv.FormatUint(turn, 10), Text: body})
	}
	last := v.rows[len(v.rows)-1].Serial
	old := []agents.RecordedMessage{{Role: "assistant", ID: "old", Text: "before"}}
	for id := range 8 {
		old = append(old, agents.RecordedMessage{Role: "assistant", ID: strconv.Itoa(id), Text: body})
	}
	v.shows(true, old...)
	if v.trimmed == 0 || v.bytes > maxViewBytes || v.rows[len(v.rows)-1].Serial != last {
		t.Fatalf("%d rows went, %d bytes are left", v.trimmed, v.bytes)
	}
	path := strings.Repeat("a", 32<<10)
	var locations []agents.ToolLocation
	for i := range maxLocations {
		locations = append(locations, agents.ToolLocation{Path: path + strconv.Itoa(i)})
	}
	for n := range 22 {
		v.applies(agents.Event{Kind: "toolCall", ToolKind: "edit", Turn: 1, ToolCallID: strconv.Itoa(n), Locations: locations})
		v.applies(agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "d" + strconv.Itoa(n), Diff: &agents.ToolDiff{Path: "a", OldText: &body, NewText: body}})
	}
	sum := 0
	for at := range v.rows {
		sum += v.sizeOf(&v.rows[at])
	}
	if v.bytes > maxViewBytes || v.bytes != sum {
		t.Fatalf("%d bytes are counted, %d are there", v.bytes, sum)
	}
	kept := v.rows[len(v.rows)-2].Locations
	if len(kept) == 0 || len(kept) >= len(locations) || kept[len(kept)-1] != locations[len(kept)-1] {
		t.Fatalf("%d locations are kept", len(kept))
	}
	if diff := v.rows[len(v.rows)-1].Diff; len(diff.NewText) != maxText || len(*diff.OldText) != maxText {
		t.Fatal("the diff is not cut to what a text may have")
	}
}

func TestChangedFiles(t *testing.T) {
	work := t.TempDir()
	v := newView("", work)
	call := func(id, kind, path string) agents.Event {
		return agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: id, ToolKind: kind, Locations: []agents.ToolLocation{{Path: path}}}
	}
	files := func(want ...string) {
		t.Helper()
		for i := range want {
			want[i] = filepath.Join(work, want[i])
		}
		if got := v.files; !slices.Equal(got.Session, want) || !slices.Equal(got.Turns[1], want) || !slices.Equal(got.Spans[v.rows[0].Serial], want) {
			t.Fatalf("files = %+v, want %q", got, want)
		}
	}
	v.applies(call("read", "read", "ignored"), call("one", "edit", "a"), call("two", "move", filepath.Join(work, "b")), call("three", "delete", "sub/../a"))
	files("a", "b")
	v.applies(call("one", "edit", "c"))
	files("c", "b", "a")
	v.applies(agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "one", Status: "completed", Diff: &agents.ToolDiff{Path: "d"}})
	files("d", "c", "b", "a")
}

func TestPagesOfARecordJoin(t *testing.T) {
	user := func(id string) agents.RecordedMessage { return agents.RecordedMessage{Role: "user", ID: id, Text: id} }
	v := newView("", "")
	v.shows(true, user("same"), agents.RecordedMessage{Role: "assistant", Text: "reply"})
	serial := v.rows[0].Serial
	v.shows(true, user("earlier"), user("same"))
	if len(v.rows) != 3 || v.rows[1].Serial != serial || v.rows[1].Turn != v.rows[2].Turn || v.rows[0].Turn == v.rows[1].Turn {
		t.Fatalf("rows = %+v", v.rows)
	}

	// A call and its result fold into one row, within a page and across pages.
	calls := newView("", "")
	calls.shows(true,
		agents.RecordedMessage{Role: "tool", ToolCallID: "c1", Status: "completed", Text: "ok", AtMs: 2000},
		agents.RecordedMessage{Role: "assistant", ID: "m1", Text: "Done."},
	)
	calls.shows(true, user("fix"),
		agents.RecordedMessage{Role: "tool", ToolCallID: "c1", Status: "inProgress", ToolKind: "read", Title: "main.go", ToolName: "Read"},
		agents.RecordedMessage{Role: "tool", ToolName: "Bash", Text: "from an older plugin"},
	)
	if got := rowTexts(calls.rows); !slices.Equal(got, []string{"fix", "", "", "Done."}) {
		t.Fatalf("rows = %+v", calls.rows)
	}
	joined, legacy := calls.rows[1], calls.rows[2]
	if joined.Status != "completed" || joined.Title != "main.go" || joined.Output != "ok" || joined.ToolKind != "read" || joined.Turn != calls.rows[3].Turn {
		t.Fatalf("the call is %+v", joined)
	}
	if legacy.Status != "completed" || legacy.Title != "Bash" || legacy.Output != "from an older plugin" {
		t.Fatalf("the call without an ID is %+v", legacy)
	}

	// Messages of one ID are apart by role, recorded or live, and a call from a message about it.
	mixed := newView("", "")
	for _, said := range [][3]string{{"thought", "think", ""}, {"assistant", "answer", ""}, {"thought", "!", "more"}, {"assistant", ".", "more"}} {
		mixed.applies(agents.Event{Kind: "message", Turn: 1, Role: said[0], MessageID: "same", Text: said[1], Delta: said[2] != ""})
	}
	page := []agents.RecordedMessage{
		{Role: "thought", ID: "same", Text: "old thought"}, {Role: "assistant", ID: "same", Text: "old reply"},
		{Role: "tool", ID: "same", ToolName: "Read", Text: "mirror"}, {Role: "tool", ToolCallID: "same", Text: "call"},
	}
	mixed.shows(true, page...)
	mixed.shows(true, page...)
	if got := rowTexts(mixed.rows); !slices.Equal(got, []string{"old thought", "old reply", "", "", "think!", "answer."}) || mixed.rows[2].Output != "mirror" || mixed.rows[3].Output != "call" {
		t.Fatalf("rows = %+v", mixed.rows)
	}
	revision := mixed.revision
	if mixed.page(mixed.ticket, pageRange{9, 10, true}, page, false, false); mixed.revision != revision {
		t.Fatal("a page of an old ticket was shown")
	}
}

func TestAReaderOfARecordMakesRoom(t *testing.T) {
	page := func(start int) (messages []agents.RecordedMessage) {
		for n := range 1100 {
			messages = append(messages, agents.RecordedMessage{Role: "user", Text: strconv.Itoa(start + n)})
		}
		return messages
	}
	v := newView("", "")
	if v.page(1, pageRange{1100, 2200, true}, page(1100), true, false) || !v.page(2, pageRange{0, 1100, true}, page(0), true, false) {
		t.Fatal("the view did not start over with the page that has no room")
	}
	if len(v.rows) != 1100 || v.rows[0].Text != "0" || v.trimmed != 0 {
		t.Fatalf("%d rows from %s", len(v.rows), v.rows[0].Text)
	}
	if v.fits(append(page(0), page(0)...)) || !v.fits(page(0)) {
		t.Fatal("a page is measured wrongly")
	}
}

func TestGoingOnWithAView(t *testing.T) {
	first := newView("", "")
	first.shows(true, agents.RecordedMessage{Role: "user", ID: "r", Text: "recorded"})
	first.applies(dispatched(1, "previous"), agents.Event{Kind: "outputLineDropped"})
	next, revoked := newView("", ""), newView("", "")
	revoked.resume(first, false)
	if !slices.Equal(rowTexts(revoked.rows), []string{"previous"}) || revoked.read(0).Dropped != 1 {
		t.Fatalf("rows = %+v", revoked.rows)
	}
	// It stays when the records are withdrawn, and in the session after that.
	revoked.clearRecorded()
	third := newView("", "")
	third.resume(revoked, false)
	if len(third.rows) != 1 || third.rows[0].Serial != first.rows[1].Serial {
		t.Fatalf("rows = %+v", third.rows)
	}
	next.resume(first, true)
	recorded, previous := next.rows[0], next.rows[1]
	if next.read(0).Opening != previous.Serial || !next.canRetry(previous.Serial, "previous", nil) || next.canRetry(recorded.Serial, "recorded", nil) ||
		recorded.Turn == previous.Turn || previous.Turn < recordFloor || recorded.Retryable {
		t.Fatalf("rows = %+v", next.rows)
	}
	next.applies(dispatched(1, "continued"))
	if next.canRetry(previous.Serial, "previous", nil) || len(next.rows) != 3 || next.rows[2].Turn != 1 || next.rows[2].Serial <= previous.Serial {
		t.Fatalf("rows = %+v", next.rows)
	}
}

func TestOnlyAWholePromptCanBeSentAgain(t *testing.T) {
	v := newView("", "")
	kept := strings.Repeat("a", maxText-1)
	v.applies(dispatched(1, kept+"界"))
	if v.rows[0].Text != kept || v.canRetry(v.rows[0].Serial, kept, nil) {
		t.Fatal("a prompt that was cut can be sent again")
	}
	v.applies(dispatched(2, kept+"a"))
	if !v.canRetry(v.rows[1].Serial, kept+"a", nil) || v.canRetry(v.rows[1].Serial, kept+"a", []string{"/a"}) {
		t.Fatal("the last prompt cannot be sent again")
	}
	v.applies(agents.Event{Kind: "turnStarted", Turn: 2})
	if v.canRetry(v.rows[1].Serial, kept+"a", nil) {
		t.Fatal("a prompt can be sent again while the agent works")
	}
}

// Access to the records is taken away from the views that have them, and only from those.
func TestRecordsAreShownWhileTheyMayBeRead(t *testing.T) {
	f := newFixture(t)
	id, err := f.client.OpenRecordView(t.Context(), sample, "/work")
	f.ok(err)
	page := agents.RecordPage{Start: 0, End: 10, Messages: []agents.RecordedMessage{{Role: "user", Text: "private"}}}
	page, err = f.client.InstallRecordPage(t.Context(), id, 1, page, true, false, 0)
	f.ok(err)
	if page.Messages != nil || len(page.View.Rows) != 1 || page.View.Ticket != 1 || page.View.Header.Exit == nil {
		t.Fatalf("page = %+v", page)
	}
	running := f.start()
	f.prompt(running, "live", "send", 0)
	_, err = f.client.ProjectRecord(t.Context(), running, 1, agents.RecordPage{Start: 0, End: 10, Messages: []agents.RecordedMessage{{Role: "user", Text: "private"}}}, true, false)
	f.ok(err)
	f.equal(f.texts(running), list{"private", "live"})

	f.configure(true, false)
	if len(f.view(id).Rows) != 0 {
		t.Fatal("the record is still shown")
	}
	f.equal(f.texts(running), list{"live"})
	_, err = f.client.ProjectRecord(t.Context(), id, 2, agents.RecordPage{Start: 0, End: 10}, true, false)
	f.refused(err, "agentSessions.readNotGranted")
	f.configure(true, true)
	_, err = f.client.ProjectRecord(t.Context(), id, 2, agents.RecordPage{}, true, false)
	f.refused(err, "agentSessions.invalidPage")
	f.ok(f.client.ClearRecord(t.Context(), id, 3))
	if view := f.view(id); view.Ticket != 3 {
		t.Fatalf("view = %+v", view)
	}
	f.ok(f.client.ReleaseView(t.Context(), id))
	_, err = f.client.ReadView(t.Context(), id, 0)
	f.refused(err, "agents.unknownSession")
}
