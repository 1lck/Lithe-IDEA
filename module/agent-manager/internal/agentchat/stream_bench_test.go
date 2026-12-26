package agentchat

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

func startAgentSession(t testing.TB, session *agentstest.Session) *harness {
	t.Helper()
	h := newHarness(t, windowOptions{core: session})
	p := h.open(t.TempDir())
	h.window.tool = func(context.Context, string, string, string) (Tool, error) { return Tool{Path: "/usr/bin/true"}, nil }
	h.app.SetCatalog([]agents.CatalogAgent{agentstest.Agent()}, true)
	h.app.StartNew(p, false)
	// The reader acknowledges the first frame from a worker. It can close
	// shown after the last UI wake, without requesting another paint.
	shown := session.Shown()
	deadline := time.NewTimer(settleTimeout)
	defer deadline.Stop()
	for {
		select {
		case <-shown:
			return h
		case <-h.driver.Wakes():
			h.pump()
		case <-deadline.C:
			t.Fatal("timed out waiting for the session to show")
		}
	}
}

// perfAgentView is a session of turns completed turns, each a prompt, a thought, two tool calls
// and a reply, and a turn in progress whose reply is being written.
func perfAgentView(turns int) *agents.Transcript {
	t := agents.NewTranscript("agent-1", agentstest.Agent().PluginID, agentstest.Agent().AgentID)
	reply := strings.Repeat("The total is summed per line item and rounded once at the end. ", 6)
	for turn := uint64(1); turn <= uint64(turns)+1; turn++ {
		agentstest.Prompt(t, fmt.Sprintf("Fix the cart total, part %d", turn))
		agentstest.Accept(t, turn)
		for _, event := range []agents.Event{
			{Kind: "message", Turn: turn, Role: "thought", MessageID: fmt.Sprintf("think-%d", turn), Text: "Look at the sum"},
			{Kind: "toolCall", Turn: turn, ToolCallID: fmt.Sprintf("read-%d", turn), ToolKind: "read", Status: "completed", Title: "Read cart.go"},
			{Kind: "toolCall", Turn: turn, ToolCallID: fmt.Sprintf("test-%d", turn), ToolKind: "execute", Status: "completed", Title: "go test"},
			{Kind: "message", Turn: turn, Role: "assistant", MessageID: fmt.Sprintf("reply-%d", turn), Text: reply},
		} {
			agentstest.Event(t, event)
		}
		if turn <= uint64(turns) {
			agentstest.Event(t, agents.Event{Kind: "turnEnded", Turn: turn, Reason: "completed"})
		}
	}
	return t
}

const (
	perfAgentStreamPiece = "and the tests cover it. "
	// perfAgentStreamPieces is how many pieces a reply takes before it starts over, so a run of
	// any length measures replies of the same lengths.
	perfAgentStreamPieces = 170
)

// perfAgentStream is a window on a session whose reply is being written.
type perfAgentStream struct {
	*harness
	session  *agentstest.Session
	base     string
	pieces   int
	deadline *time.Timer
}

func newPerfAgentStream(t testing.TB, turns int) *perfAgentStream {
	t.Helper()
	view := perfAgentView(turns)
	session := agentstest.NewSession(view)
	s := &perfAgentStream{harness: startAgentSession(t, session), session: session, base: view.Entries[len(view.Entries)-1].Text}
	s.deadline = time.NewTimer(10 * time.Minute)
	t.Cleanup(func() { s.deadline.Stop() })
	if err := s.driver.Paint(); err != nil {
		s.t.Fatal(err)
	}
	return s
}

// piece has the window apply text at the end of the reply and paint one frame.
func (s *perfAgentStream) piece(text string) {
	s.apply(s.session.Append(text))
	s.pieces++
}

// restart takes the pieces away again.
func (s *perfAgentStream) restart() {
	s.apply(s.session.SetText(s.base))
	s.pieces = 0
}

// apply lets the window take what the session answered, until it reads on, and paints once.
func (s *perfAgentStream) apply(applied <-chan struct{}) {
	for reading := true; reading; {
		select {
		case <-s.driver.Wakes():
			s.window.drain()
		case <-applied:
			reading = false
		case <-s.deadline.C:
			s.t.Fatal("a piece did not reach the reply")
		}
	}
	if err := s.driver.Paint(); err != nil {
		s.t.Fatal(err)
	}
}

// BenchmarkWorkbenchAgentStream is one piece of a reply arriving and its frame, in a conversation
// that follows its end: what repeats many times a second while an agent answers. The scale is
// the number of earlier turns the conversation holds.
func BenchmarkWorkbenchAgentStream(b *testing.B) {
	for _, scale := range []struct {
		count int
		name  string
	}{{10, "10turns"}, {400, "400turns"}} {
		b.Run("delta/"+scale.name, func(b *testing.B) {
			stream := newPerfAgentStream(b, scale.count)
			b.ReportAllocs()
			for b.Loop() {
				stream.piece(perfAgentStreamPiece)
				if stream.pieces == perfAgentStreamPieces {
					b.StopTimer()
					stream.restart()
					b.StartTimer()
				}
			}
		})
	}
}

// TestWorkbenchAgentStreamVerification verifies that each piece BenchmarkWorkbenchAgentStream
// measures is on screen in the frame it paints, also after the reply started over.
func TestWorkbenchAgentStreamVerification(t *testing.T) {
	stream := newPerfAgentStream(t, 10)
	for round := range 2 {
		for i := range 3 {
			mark := fmt.Sprintf("piece-%d-%d ", round, i)
			stream.piece(mark)
			if !stream.shows(strings.TrimSpace(mark)) {
				t.Fatalf("the frame after %q does not show it", mark)
			}
		}
		stream.restart()
		if stream.shows("piece-") {
			t.Fatal("the reply kept pieces after it started over")
		}
	}
}
