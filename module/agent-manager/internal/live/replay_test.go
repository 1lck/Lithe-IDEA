package live

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func TestReplayAcrossEviction(t *testing.T) {
	r := New(nil, nil, &adapter.Channels{}, nil)
	client := agents.NewClient(r)
	for range maxEvents - 2 {
		r.push("other", agents.Event{Kind: "notice"})
	}
	r.push("chat", agents.Event{Kind: "turnStarted", Turn: 7})
	r.push("chat", agents.Event{Kind: "message", Text: "only in the projection"})
	r.push("other", agents.Event{Kind: "notice"})
	r.push("chat", agents.Event{Kind: "questionAnswered", Request: "q", Accepted: true})
	r.push("chat", agents.Event{Kind: "turnEnded", Turn: 7, Reason: "completed"})
	read := func(after uint64, limit int) agents.EventBatch {
		t.Helper()
		batch, err := client.WaitEvents(t.Context(), after, 0, limit, nil, []string{"chat"})
		if err != nil {
			t.Fatal(err)
		}
		return batch
	}
	if oldest := read(0, 1); !oldest.Missed || oldest.Next != 4 || len(oldest.Events) != 0 {
		t.Fatalf("unexpected oldest event after wrap: %+v", oldest)
	}
	first := read(maxEvents-2, 3)
	if first.Missed || first.Next != maxEvents+1 || len(first.Events) != 2 || first.Events[0].Event.Turn != 7 ||
		first.Events[1].Sequence != maxEvents || first.Events[1].Event.Kind != "message" || first.Events[1].Event.Text != "" {
		t.Fatalf("bad first page: %+v", first)
	}
	next := read(first.Next, 3)
	if next.Next != maxEvents+3 || len(next.Events) != 2 || next.Events[0].Event.Request != "q" ||
		!next.Events[0].Event.Accepted || next.Events[1].Event.Reason != "completed" {
		t.Fatalf("bad next page: %+v", next)
	}
	// A single entry may force out the entire replay, including itself.
	r.push("chat", agents.Event{Kind: "inputResolved", Accepted: true, Content: &agents.QueuedInput{Text: strings.Repeat("x", maxEventBytes+1)}})
	r.push("chat", agents.Event{Kind: "notice"})
	if tail := read(next.Next, 2); !tail.Missed || len(tail.Events) != 1 || tail.Events[0].Sequence != next.Next+2 {
		t.Fatalf("bad tail after byte eviction: %+v", tail)
	}
}

func TestReplayNotificationReusesStorage(t *testing.T) {
	r := New(nil, nil, &adapter.Channels{}, nil)
	for range maxEvents {
		r.push("chat", agents.Event{Kind: "message"})
	}
	// With no waiting window, retaining another notification needs no new storage.
	if got := testing.AllocsPerRun(16, func() {
		r.push("chat", agents.Event{Kind: "message"})
	}); got != 0 {
		t.Fatalf("a notification without a waiting reader allocated %v times", got)
	}
}

func TestReplayReplyEditsAcrossReaders(t *testing.T) {
	v := newView("", "")
	v.applies(agents.Event{Kind: "turnStarted", Turn: 1}, agents.Event{Kind: "message", Turn: 1, MessageID: "m"})
	start := v.read(0)
	add := func(id, text string) {
		v.applies(agents.Event{Kind: "message", Turn: 1, MessageID: id, Delta: true, Text: text})
	}
	add("m", "a")
	add("m", "b")
	first := v.read(start.Revision)
	add("m", "c")
	v.applies(agents.Event{Kind: "usage"})
	add("m", "d")
	add("n", "e")
	add("m", "f")
	second := v.read(first.Revision)
	if len(first.Edits) != 1 || first.Edits[0].Row.Text != "ab" || len(second.Edits) != 3 || second.Header == nil {
		t.Fatalf("unexpected updates: %+v, %+v", first, second)
	}
	for _, path := range [][]agents.ViewUpdate{{start, first, second}, {start, v.read(start.Revision)}} {
		shown := agents.NewTranscript("chat", "", "")
		for _, update := range path {
			if !shown.Install(update) {
				t.Fatalf("update refused: %+v", update)
			}
		}
		if len(shown.Entries) != 2 || shown.Entries[0].Text != "abcdf" || shown.Entries[1].Text != "e" {
			t.Fatalf("unexpected rows: %+v", shown.Entries)
		}
	}
}

// BenchmarkAgentReplayBurst follows a reply through a full replay buffer,
// a window's event read and the incremental projection it installs for that batch.
func BenchmarkAgentReplayBurst(b *testing.B) {
	r := New(nil, nil, &adapter.Channels{}, nil)
	r.views["chat"] = newView("", "")
	client := agents.NewClient(r)
	for range maxEvents {
		r.push("chat", agents.Event{Kind: "notice"})
	}
	shown := agents.NewTranscript("chat", "", "")
	if !shown.Install(r.views["chat"].read(0)) {
		b.Fatal("initial view missing")
	}
	const pieces = 32
	event := agents.Event{Kind: "message", Turn: 1, MessageID: "reply", Text: "hello"}
	read := func() {
		after := r.sequence
		for i := range pieces {
			event.Delta = i != 0
			r.push("chat", event)
		}
		batch, err := client.WaitEvents(b.Context(), after, 0, pieces, nil, []string{"chat"})
		if err != nil || len(batch.Events) != pieces || batch.Missed {
			b.Fatalf("read %d events: %v", len(batch.Events), err)
		}
		update, err := client.ReadView(b.Context(), "chat", shown.Revision)
		if err != nil || update.Reset || !shown.Install(update) {
			b.Fatalf("incremental update failed: %v", err)
		}
	}
	read()
	if got := shown.Entries[len(shown.Entries)-1].Text; got != strings.Repeat(event.Text, pieces) {
		b.Fatalf("unexpected reply %q", got)
	}
	b.ReportAllocs()
	for b.Loop() {
		read()
	}
}
