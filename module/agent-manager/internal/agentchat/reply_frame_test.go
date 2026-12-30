package agentchat

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func TestAgentFirstLineBounded(t *testing.T) {
	for _, input := range []string{
		"", " \n\t\n", "\n  \t  \n \t hello\u3000  世界\r\nnext", "\r\n☺️ \t hi",
		strings.Repeat("🙂", 80) + "   \nmore", strings.Repeat("字", 81),
		strings.Repeat("a", 78) + "  界 ", strings.Repeat("a", 79) + "  界 ",
		strings.Repeat("a", 78) + "  界b", strings.Repeat("\tλ  ", 50),
	} {
		var want string
		for line := range strings.SplitSeq(input, "\n") {
			if want = strings.Join(strings.Fields(line), " "); want != "" {
				break
			}
		}
		if got := agentFirstLine(input); got != clipRunes(want, agentTitleLength) {
			t.Fatalf("first line of %q = %q, want %q", input, got, clipRunes(want, agentTitleLength))
		}
	}
	log := strings.Repeat("worker  文件\t", 8192)
	var label string
	if got := testing.AllocsPerRun(10, func() { label = agentFirstLine(log) }); got > 1 {
		t.Fatalf("formatting one navigator label allocated %v times", got)
	}
	if label != clipRunes(strings.Join(strings.Fields(log), " "), agentTitleLength) {
		t.Fatalf("unexpected log label %q", label)
	}
}

// BenchmarkAgentReplyFrame measures the UI handoff of one typed row edit
// and its paint, with pasted build logs in the earlier user prompts.
func BenchmarkAgentReplyFrame(b *testing.B) {
	c := sampleAgentConversation()
	const turns = 300
	log := strings.Repeat("  build\tpackage  文件", 200)
	var entries []agents.Entry
	for turn := uint64(1); turn <= turns; turn++ {
		entries = append(entries,
			agents.Entry{Kind: agents.EntryUser, Serial: 2*turn - 1, Turn: turn, Text: fmt.Sprintf("Run %d%s", turn, log)},
			agents.Entry{Kind: agents.EntryAssistant, Serial: 2 * turn, Turn: turn, Text: "Checking the build"},
		)
	}
	if !c.transcript.Install(agents.ViewUpdate{Revision: 1, Reset: true, Rows: entries, Header: &agents.Header{ActiveTurn: turns}}) {
		b.Fatal("initial view missing")
	}
	h := showAgentConversation(b, c)
	id := c.transcript.Session
	last := len(entries) - 1
	reply := entries[last]
	batch := agents.EventBatch{Views: make(map[string]agents.ViewUpdate)}
	paint := func(text string) {
		before := c.transcript.Revision
		reply.Text = text
		batch.Views[id] = agents.ViewUpdate{Base: before, Revision: before + 1, Edits: []agents.RowEdit{{At: last, Row: &reply}}}
		applyAgentBatch(&h.app.agentsView, batch, time.Time{})
		if err := h.driver.Paint(); err != nil {
			b.Fatal(err)
		}
	}
	paint("Checking the build now")
	if !h.shows("now") || len(c.prompts) != turns {
		b.Fatal("the updated reply and its navigator must be present")
	}
	texts := [2]string{"Checking the build", "Checking the build now"}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		paint(texts[i%2])
	}
}
