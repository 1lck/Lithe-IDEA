package workbench

import (
	"context"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agentstest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// The conversations are tested in agentchat, over a window made for it. The tests here are of
// what the workbench does for them: they start one as the user does, over agentstest.Session.

// startAgentSession opens a window on an empty project and starts a conversation in its Agent tool
// window, which shows session.
func startAgentSession(t testing.TB, session *agentstest.Session) *harness {
	t.Helper()
	h := newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, Store: newTestDarkStore(t), Languages: []string{"en-US"},
		AgentKernel: agents.NewClient(session),
	})
	h.open(t.TempDir())
	h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	h.app.chat.SetCatalog([]agents.CatalogAgent{agentstest.Agent()}, true)
	h.app.chat.StartNew(h.app.project.chatProject(), false)
	if session.View.Exit != nil {
		// The window stops reading a session that ended, so no work is left once it shows.
		h.settleChain()
		return h
	}
	shown := session.Shown()
	h.await("the session to show", func() bool {
		select {
		case <-shown:
			return true
		default:
			return false
		}
	})
	return h
}

// agentTabs are the conversations in the tab strip of the group files open in.
func (h *harness) agentTabs() []*agentchat.Conversation {
	tabs, _ := h.app.groupTabs(h.app.project.docs.group)
	var list []*agentchat.Conversation
	for _, tab := range tabs {
		if tab.agent != nil {
			list = append(list, tab.agent)
		}
	}
	return list
}

// A conversation moves from the Agent tool window into an editor tab, which the tab strip lists
// and the group shows, and closing that tab moves it back.
func TestAgentConversationOpensInAnEditorTabAndBack(t *testing.T) {
	view := agentstest.EndedView()
	agentstest.Prompt(view, "Why does the total lose a cent?")
	h := startAgentSession(t, agentstest.NewSession(view))
	conversation := h.app.chat.SidebarConversation()
	if conversation == nil || len(h.agentTabs()) != 0 {
		t.Fatalf("a new conversation shows in the tool window = %v and in %d tabs", conversation != nil, len(h.agentTabs()))
	}
	if header := h.app.text.Tools.Agents; !h.shows("Why does the total lose a cent?") {
		t.Fatalf("the %s tool window does not show the prompt", header)
	}

	h.clickNamed(i18n.Shared(h.app.language(), "desktop.agents.openInEditor"))
	if !slices.Equal(h.agentTabs(), []*agentchat.Conversation{conversation}) || h.app.selectedAgentTab(h.app.project.docs.group) != conversation {
		t.Fatal("no editor tab shows the conversation")
	}
	if h.app.chat.SidebarConversation() != nil {
		t.Fatal("the tool window still shows the conversation of the tab")
	}

	tabs, _ := h.app.groupTabs(h.app.project.docs.group)
	at := slices.IndexFunc(tabs, func(tab shownTab) bool { return tab.agent == conversation })
	h.app.closeTab(tabs[at])
	h.settle()
	if len(h.agentTabs()) != 0 || h.app.chat.SidebarConversation() != conversation {
		t.Fatal("closing the tab did not move the conversation back")
	}
}
