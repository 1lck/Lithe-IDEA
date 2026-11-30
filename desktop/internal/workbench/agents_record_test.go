package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

// recordCore answers agentSessions.read the way Core does for a session file made of lines of
// the given lengths, each holding one message "line N": a range that ends inside a line stops
// at the line before it, and one inside a single line answers its own start.
type recordCore struct {
	mu       sync.Mutex
	lines    []uint64
	changed  bool
	sessions []agents.RecordedSession
	reads    []agents.ByteRange
	// text is the message text of line i; nil answers "line i".
	text func(int) string
}

func (f *recordCore) size() uint64 {
	var size uint64
	for _, length := range f.lines {
		size += length
	}
	return size
}

func (f *recordCore) Execute(_ context.Context, command string, params, result any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var answer any
	switch command {
	case "agentSessions.list":
		answer = map[string]any{"sessions": f.sessions}
	case "agentSessions.page":
		query := params.(map[string]any)
		cursor, size := query["cursor"].(uint64), query["size"].(uint64)
		before := query["direction"] == "before"
		low, high := cursor, min(cursor+(256<<10), size)
		if before {
			low, high = cursor-min(cursor, 256<<10), cursor
		}
		page := agents.RecordPage{Start: cursor, End: cursor, Changed: f.changed}
		var at uint64
		for i, length := range f.lines {
			end := at + length
			if at >= low && end <= high {
				if len(page.Messages) == 0 {
					page.Start = at
				}
				page.End = end
				text := "line " + strconv.Itoa(i)
				if f.text != nil {
					text = f.text(i)
				}
				page.Messages = append(page.Messages, agents.RecordedMessage{Role: "assistant", Text: text})
			}
			at = end
		}
		if f.changed {
			page.Messages = nil
		}
		f.reads = append(f.reads, agents.ByteRange{Start: page.Start, End: page.End})
		answer = page
	case "agentSessions.read":
		span := params.(map[string]any)["range"].(agents.ByteRange)
		f.reads = append(f.reads, span)
		if span.Start >= span.End || span.End > f.size() || span.End-span.Start > 16<<20 {
			return fmt.Errorf("range outside what the cache read")
		}
		if f.changed {
			answer = agents.ReadResult{Changed: true, Messages: []agents.RecordedMessage{}}
			break
		}
		read := agents.ReadResult{End: span.Start, Messages: []agents.RecordedMessage{}}
		var at uint64
		for i, length := range f.lines {
			lineEnd := at + length
			if at >= span.Start && lineEnd <= span.End {
				text := "line " + strconv.Itoa(i)
				if f.text != nil {
					text = f.text(i)
				}
				read.Messages = append(read.Messages, agents.RecordedMessage{Role: "assistant", Text: text})
				read.End = lineEnd
			}
			at = lineEnd
		}
		answer = read
	default:
		answer = map[string]any{}
	}
	data, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, result)
}

func messageTexts(messages []agents.RecordedMessage) []string {
	texts := make([]string, len(messages))
	for i, message := range messages {
		texts[i] = message.Text
	}
	return texts
}

// showAgentHistory opens the History tab of an English window listing sessions, with Core
// answering reads from fake.
func showAgentHistory(t *testing.T, fake *recordCore) *harness {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en-US"},
		AgentKernel: agents.NewClient(fake),
	})
	h.open(t.TempDir())
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{{PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample",
		Forms: []string{"conversation"}, MayRun: true, ReadsSessions: true, MayReadSessions: true}}
	v.configured = true
	v.tab = agentsTabHistory
	v.history.loaded = true
	v.history.sessions = fake.sessions
	v.history.total = uint64(len(fake.sessions))
	v.history.rebuildRows()
	h.click(center(h.button(itemAgents)))
	h.settle()
	return h
}

// Reaching a page's edge loads the next page without a button.
func TestAgentHistoryViewPagesThroughASession(t *testing.T) {
	fake := &recordCore{lines: []uint64{200 << 10, 200 << 10, 200 << 10}}
	fake.sessions = []agents.RecordedSession{{
		Agent: "dev.lithe.test.agent/sample", SessionID: "s1", Path: "/s1.jsonl", ReadBytes: fake.size(),
		PluginID: "dev.lithe.test.agent", AgentID: "sample", Title: "Fix the cart total",
	}}
	h := showAgentHistory(t, fake)
	h.click(center(h.shownText("Fix the cart total")))
	h.settleUntil("all visible pages", func() bool { return h.shows("line 2") })
	if h.shows("Load More") {
		t.Fatal("history requires a manual page button")
	}
	h.click(center(h.hitLabeled("Back to History")))
	h.settle()
	if h.app.agentsView.history.record != nil || !h.shows("Fix the cart total") {
		t.Fatal("the way back did not return to the session list")
	}
}

// A search result's row previews the hit and opens its session there, and View from the Start
// reads it from the top.
func TestAgentHistoryHitOpensAtTheHit(t *testing.T) {
	fake := &recordCore{lines: []uint64{10, 10, 10}}
	fake.sessions = []agents.RecordedSession{{
		Agent: "dev.lithe.test.agent/sample", SessionID: "s1", Path: "/s1.jsonl", ReadBytes: fake.size(),
		PluginID: "dev.lithe.test.agent", AgentID: "sample", Title: "Fix the cart total",
	}}
	h := showAgentHistory(t, fake)
	history := &h.app.agentsView.history
	history.query, history.searched = "line", "line"
	history.hits = map[string]agents.SearchHit{agentSessionKey("dev.lithe.test.agent/sample", "s1"): {
		Agent: "dev.lithe.test.agent/sample", Path: "/s1.jsonl", SessionID: "s1", Range: agents.ByteRange{Start: 20, End: 30},
		PluginID: "dev.lithe.test.agent", AgentID: "sample",
	}}
	history.rebuildRows()
	h.redraw()
	h.settleUntil("the hit's preview", func() bool { return h.shows("line 2") })
	if h.shows("line 0") {
		t.Fatal("the row previewed another message than the hit")
	}

	h.click(center(h.shownText("Fix the cart total")))
	h.settleUntil("the hit's page", func() bool { return history.record != nil && h.shows("line 2") })
	if h.shows("line 0") || !h.shows("Fix the cart total") {
		t.Fatal("the hit did not open its session at the hit, under the session's title")
	}
	h.click(center(h.hitLabeled("View from the Start")))
	h.settleUntil("the session from its start", func() bool { return h.shows("line 0") })
}

// More than six short pages stay browsable in both directions without repeatedly loading
// both edges when the resident messages fit in one viewport.
func TestAgentHistoryEvictedPagesCanBeReadBackWithoutARequestLoop(t *testing.T) {
	fake := &recordCore{}
	for range 9 {
		fake.lines = append(fake.lines, 200<<10)
	}
	fake.sessions = []agents.RecordedSession{{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s1", Path: "/s1.jsonl", Title: "Long conversation", ReadBytes: fake.size()}}
	h := showAgentHistory(t, fake)
	h.click(center(h.shownText("Long conversation")))
	h.settleUntil("the last page", func() bool { return h.shows("line 8") })
	record := h.app.agentsView.history.record
	if len(record.chunks) != agentRecordKeptPages || record.low == 0 {
		t.Fatalf("resident window = %d pages from %d, want a bounded tail", len(record.chunks), record.low)
	}
	fake.mu.Lock()
	reads := len(fake.reads)
	fake.mu.Unlock()
	for range 12 {
		h.redraw()
		h.settle()
	}
	fake.mu.Lock()
	got := len(fake.reads)
	fake.mu.Unlock()
	if got != reads {
		t.Fatalf("idle viewport made %d extra reads", got-reads)
	}
	r := record.box.Rect()
	if err := h.driver.Scroll(gfx.ScrollEvent{X: r.X + 20, Y: r.Y + 20, DeltaY: -20000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("the evicted first page", func() bool { return h.shows("line 0") })
}

// A visible message keeps its pixel position when earlier pages are inserted.
func TestAgentHistoryPrependingKeepsTheVisibleMessage(t *testing.T) {
	fake := &recordCore{lines: []uint64{200 << 10, 200 << 10, 200 << 10, 200 << 10}}
	fake.text = func(i int) string {
		return fmt.Sprintf("Answer %d\n\n%s", i, strings.Repeat("A paragraph in the recorded answer.\n\n", 30))
	}
	h := showAgentHistory(t, fake)
	session := agents.RecordedSession{Agent: "dev.lithe.test.agent/sample", Path: "/s1.jsonl", ReadBytes: fake.size()}
	record := newAgentRecord(session)
	record.low, record.next, record.done = record.size, record.size, true
	h.app.agentsView.history.record = record
	h.app.loadRecordPages(h.app.project, record, true)
	h.settleUntil("the tail answer", func() bool { return h.shows("Answer 3") })
	y := h.shownText("Answer 3").Y
	if record.box.ScrollState().Max() == 0 {
		t.Fatal("the anchor scenario must overflow its viewport")
	}
	h.app.loadRecordPages(h.app.project, record, true)
	h.settleUntil("earlier page and stable anchor", func() bool {
		return !record.loading && len(record.chunks) == 2 && !record.anchor.pending && record.anchor.frames == 0
	})
	if delta := h.shownText("Answer 3").Y - y; delta < -1 || delta > 1 {
		t.Fatalf("prepending moved the visible answer by %.1f pixels; viewport=%+v offset=%.1f anchor=%+v keys=%v", delta, record.box.Rect(), record.box.ScrollState().Offset, record.anchor, record.keys)
	}
}

func TestAgentHistoryChangedFileOffersAnIndependentRefresh(t *testing.T) {
	fake := &recordCore{lines: []uint64{10}, changed: true}
	fake.sessions = []agents.RecordedSession{{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s1", Path: "/s1.jsonl", Title: "Changed conversation", ReadBytes: fake.size()}}
	h := showAgentHistory(t, fake)
	h.click(center(h.shownText("Changed conversation")))
	h.settleUntil("the changed-file message", func() bool { return h.shows("Refresh History") })
	if h.app.agentsView.history.record == nil || !h.app.agentsView.history.record.changed {
		t.Fatal("the changed record did not stop paging")
	}
	h.click(center(h.hitLabeled("Refresh History")))
	h.settleUntil("the refreshed session list", func() bool {
		return h.app.agentsView.history.record == nil && !h.app.agentsView.history.refreshing && h.shows("Changed conversation")
	})
	fake.mu.Lock()
	fake.changed = false
	fake.mu.Unlock()
	h.click(center(h.shownText("Changed conversation")))
	h.settleUntil("the reopened record", func() bool { return h.shows("line 0") })
	// The action is also available in an editor conversation with its tool window closed.
	h.app.reduceChrome(core.ToggleChrome(itemAgents))
	h.app.refreshRecordHistory(h.app.project)
	h.settleUntil("history opened from outside the tool window", func() bool {
		return h.app.chrome.isOpen(catalogIndex[itemAgents]) && h.shows("Changed conversation")
	})
}
