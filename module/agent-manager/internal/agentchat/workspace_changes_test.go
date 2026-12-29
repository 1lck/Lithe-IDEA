package agentchat

import (
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

type workspaceChangesHost struct {
	Host
	opened int
}

func (h *workspaceChangesHost) ShowWorkspaceChanges() { h.opened++ }

func TestSidebarShowsWorkspaceChangesSeparatelyFromFileEdits(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, conversation)
	host := &workspaceChangesHost{Host: h.app.host}
	h.app.host = host
	path := filepath.Join(h.app.project().Root, "edited.go")
	before := "old\n"
	agentTurnWith(conversation, agents.Event{
		Kind: "toolCall", Turn: 1, ToolCallID: "edit", Status: "completed",
		Diff: &agents.ToolDiff{Path: path, OldText: &before, NewText: "new\n"},
	})
	agentstest.Event(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
	awaitAgentDiff(h, conversation, "edit")
	h.click(center(sidebarDiffHit(t, h, conversation, "edited.go")))
	if host.opened != 0 {
		t.Fatal("expanding a file opened the entire workspace")
	}
	label := i18n.Shared(h.window.lang, "desktop.git.showChanges")
	h.click(center(sidebarDiffHit(t, h, conversation, label)))
	if host.opened != 1 {
		t.Fatalf("workspace changes opened %d times", host.opened)
	}
}
