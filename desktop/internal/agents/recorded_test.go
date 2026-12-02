package agents

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Use the linked Rust projection while reading a synthetic page. Native I/O is unnecessary.
func testRecord(t *testing.T) (*Transcript, func([]RecordedMessage, bool)) {
	t.Helper()
	ctx := context.Background()
	client := NewClient(core.NewClient())
	id, err := client.OpenRecordView(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.ReleaseView(ctx, id); err != nil {
			t.Error(err)
		}
	})
	view := NewTranscript("", "p", "a")
	var ticket uint64
	return view, func(messages []RecordedMessage, before bool) {
		ticket++
		page, err := client.InstallRecordPage(ctx, id, ticket, RecordPage{Start: 10 - ticket, End: 11 - ticket, Messages: messages}, before, false, view.Revision)
		if err != nil {
			t.Fatal(err)
		}
		if !view.Install(*page.Projection) {
			t.Fatal("current page rejected")
		}
	}
}

func TestAppendRecordedFoldsTurnsLikeALiveSession(t *testing.T) {
	transcript, read := testRecord(t)
	read([]RecordedMessage{
		{Role: "user", Text: "fix the test", AtMs: 1000},
		{Role: "thought", ID: "r1", Text: "look first"},
		{Role: "tool", ToolCallID: "c1", Status: "inProgress", ToolKind: "execute", Title: "Run the tests", Command: "go test ./...", ToolName: "Bash"},
		{Role: "tool", ToolCallID: "c1", Status: "failed", Text: "FAIL", AtMs: 2000},
		{Role: "assistant", ID: "m1", Text: "It failed."},
		{Role: "assistant", ID: "m1", Text: "It failed."},
		{Role: "user", Text: "again"},
		{Role: "tool", ToolName: "Read", Text: "legacy output"},
	}, false)
	entries := transcript.Entries
	if len(entries) != 6 {
		t.Fatalf("entries = %+v", entries)
	}
	call := entries[2]
	if call.Kind != EntryTool || call.Status != "failed" || call.ToolKind != "execute" || call.Title != "Run the tests" ||
		call.Command != "go test ./..." || call.Output != "FAIL" || call.AtMs != 2000 {
		t.Fatalf("call = %+v", call)
	}
	first, second := entries[0].Turn, entries[4].Turn
	if !RecordedTurn(first) || second != first+1 || entries[3].Turn != first {
		t.Fatalf("turns = %d %d %d", first, entries[3].Turn, second)
	}
	if legacy := entries[5]; legacy.Status != "completed" || legacy.Title != "Read" || legacy.Output != "legacy output" {
		t.Fatalf("legacy = %+v", legacy)
	}
	if transcript.ToolCall(first, "c1") == nil {
		t.Fatal("the call is not indexed")
	}
}

func TestPrependRecordedJoinsACallToItsResultAcrossPages(t *testing.T) {
	transcript, read := testRecord(t)
	transcript.ShowPending("live prompt", nil)
	read([]RecordedMessage{
		{Role: "tool", ToolCallID: "c1", Status: "completed", Text: "ok"},
		{Role: "assistant", ID: "m1", Text: "Done."},
	}, true)
	read([]RecordedMessage{
		{Role: "user", Text: "earlier"},
		{Role: "assistant", ID: "m0", Text: "Starting."},
		{Role: "tool", ToolCallID: "c1", Status: "inProgress", ToolKind: "read", Title: "main.go", Locations: []ToolLocation{{Path: "/w/main.go"}}},
	}, true)
	entries := transcript.Entries
	if len(entries) != 5 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].Kind != EntryUser || entries[0].Text != "earlier" || entries[4].Text != "live prompt" || entries[4].Turn != 0 {
		t.Fatalf("order = %+v", entries)
	}
	call := entries[2]
	if call.Status != "completed" || call.Title != "main.go" || call.Output != "ok" || len(call.Locations) != 1 {
		t.Fatalf("call = %+v", call)
	}
	turn := entries[0].Turn
	for _, entry := range entries[1:4] {
		if entry.Turn != turn {
			t.Fatalf("the earlier page's turn does not continue: %+v", entries)
		}
	}
	if transcript.ToolCall(turn, "c1") != &transcript.Entries[2] {
		t.Fatal("the call is not reindexed")
	}
	seen := map[uint64]bool{}
	for _, entry := range entries {
		if seen[entry.Serial] {
			t.Fatalf("serial %d repeats", entry.Serial)
		}
		seen[entry.Serial] = true
	}
}
