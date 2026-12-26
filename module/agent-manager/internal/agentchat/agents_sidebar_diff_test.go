package agentchat

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/gfx"
)

func TestAgentSidebarDiffUsesLatestEditAndScrolls(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, conversation)
	title := i18n.Shared(h.window.lang, "desktop.agents.sidebarDiff.title")
	if h.shows(title) {
		t.Fatal("empty conversation shows the diff section")
	}
	path := filepath.Join(h.app.project().Root, "sidebar.go")
	first := "intermediate\n"
	var out strings.Builder
	for i := 0; i < 140; i++ {
		fmt.Fprintf(&out, "diff line %03d\n", i)
	}
	if err := os.WriteFile(path, []byte(out.String()), 0600); err != nil {
		t.Fatal(err)
	}
	agentTurnWith(conversation,
		agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "last", Status: "completed", Diff: &agents.ToolDiff{Path: path, OldText: &first, NewText: out.String()}},
	)
	if err := h.driver.Resize(1000, 420); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	if h.shows(title) {
		t.Fatal("a completed tool revealed the summary before the turn ended")
	}
	agentstest.Event(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
	d := awaitAgentDiff(h, conversation, "last")
	if d.file.Additions != 140 || !h.shows(title) || !h.shows("+140") || h.shows("diff line 000") {
		t.Fatal("expected the latest edit, collapsed with its own counts")
	}
	at := center(sidebarDiffHit(t, h, conversation, "sidebar.go"))
	h.click(at)
	h.redraw()
	prompt := h.hitLabeled("Prompt")
	if prompt.Height <= 0 || prompt.Bottom() >= conversation.frameBox.Rect().Bottom()-24 {
		t.Fatalf("expanded sidebar diff obscures the prompt: %+v", prompt)
	}
	at.Y = conversation.frameBox.Rect().Bottom() - 16
	if !h.shows("@@ -1,1 +1,140 @@") || !h.shows("diff line 000") || h.shows("diff line 139") {
		t.Fatal("expanded unified diff should render only the first visible rows")
	}
	if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: 10000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	if !h.shows("diff line 139") || h.shows("diff line 000") {
		t.Fatal("wheel did not scroll to the last diff line")
	}
	if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: -10000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	h.click(center(sidebarDiffHit(t, h, conversation, "sidebar.go")))
	if h.shows("diff line 000") {
		t.Fatal("collapsing file left the comparison visible")
	}
	h.click(center(sidebarDiffHit(t, h, conversation, i18n.Shared(h.window.lang, "desktop.agents.diff.openFile"))))

	h.settleUntil("sidebar file opened", func() bool { return h.window.file(path) })
	agentstest.Prompt(conversation.transcript, "One more change")
	agentstest.Accept(conversation.transcript, 2)
	h.redraw()
	if h.shows(title) {
		t.Fatal("summary still visible during the next turn")
	}
}

// sidebarDiffHit returns the hit bounds of a control inside the conversation's sidebar diff
// section, below the prompt card, so a same-named row in the Project tree is never chosen.
func sidebarDiffHit(t *testing.T, h *harness, conversation *Conversation, label string) gfx.Rect {
	t.Helper()
	frame := conversation.frameBox.Rect()
	prompt := h.hitLabeled("Prompt")
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel &&
			hit.Bounds.X >= frame.X && hit.Bounds.X < frame.Right() &&
			hit.Bounds.Y >= prompt.Bottom() && hit.Bounds.Y < frame.Bottom() {
			return hit.Bounds
		}
	}
	t.Fatalf("no sidebar diff control named %q inside %+v below prompt %+v", label, frame, prompt)
	return gfx.Rect{}
}
