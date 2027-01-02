package agentchat

import (
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// accessSettings are settings whose permission modes say what they allow.
func accessSettings(mode string) []agents.ConfigOption {
	return append(sessionSettings("model-a", "medium"), agents.ConfigOption{
		ID: "mode", Name: "Mode", Category: "mode", CurrentValue: mode, Options: []agents.ConfigValue{
			{Value: "default", Name: "Default", Description: "Ask before edits and commands.", Access: agents.AccessAsk},
			{Value: "accept-edits", Name: "Accept edits", Description: "Edit files without asking.", Access: agents.AccessEdit},
			{Value: "auto", Name: "Auto", Description: "Approve edits and safe commands.", Access: agents.AccessAuto},
			{Value: "skip", Name: "Skip permissions", Description: "Never ask.", Access: agents.AccessFull},
		},
	})
}

// startableAgent is the agent of the sample conversation, able to start new ones.
func startableAgent() agents.CatalogAgent {
	agent := sampleAgentConversation().agent
	agent.Modes = []string{"native"}
	return agent
}

// otherAgent is a second agent the sample conversation can switch to.
func otherAgent() agents.CatalogAgent {
	agent := startableAgent()
	agent.PluginID, agent.AgentID, agent.DisplayName = "dev.lithe.test.other", "other", "Other Agent"
	return agent
}

func sentMode(t *testing.T, kernel *agentstest.Core, at int) string {
	t.Helper()
	var option struct {
		Option, Value string
	}
	if sent := kernel.Sent("agents.setConfigOption"); len(sent) <= at || json.Unmarshal(sent[at], &option) != nil || option.Option != "mode" {
		t.Fatalf("sent %s, want a mode at %d", sent, at)
	}
	return option.Value
}

// The model pill opens the permission modes under the models, as icons; a pick shows at once and
// leaves the picker open, so another can follow.
func TestAgentPickerSwitchesThePermissionMode(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("auto")})
	h, kernel := showAgentConversationWith(t, conversation)
	h.clickNamed("Model A · Medium · Auto")
	h.settle()
	h.shownText("Approve edits and safe commands.")
	for i, pick := range []struct{ name, value, description string }{
		{"Skip permissions", "skip", "Never ask."}, {"Accept edits", "accept-edits", "Edit files without asking."},
	} {
		h.clickNamed(pick.name)
		h.settleUntil("the mode sent", func() bool { return kernel.Count("agents.setConfigOption") == i+1 })
		if got := sentMode(t, kernel, i); got != pick.value {
			t.Fatalf("sent %q, want %q", got, pick.value)
		}
		h.settle()
		h.shownText(pick.description)
		if !conversation.settingsOpen {
			t.Fatal("the pick closed the picker")
		}
	}
}

// The prompt card has a button for the permission modes only when the picker has no icons for
// them; one value without its access, such as the user's own profile, still has the plain shield.
func TestAgentPermissionButtonIsForModesThePickerCannotShow(t *testing.T) {
	for unsaid, button := range map[int]bool{0: false, 1: false, 2: true} {
		conversation := sampleAgentConversation()
		settings := accessSettings("auto")
		for i := range unsaid {
			settings[len(settings)-1].Options[i].Access = ""
		}
		agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: settings})
		h, _ := showAgentConversationWith(t, conversation)
		if _, got := h.findPageHit("Mode"); got != button {
			t.Errorf("%d modes without access: button %v, want %v", unsaid, got, button)
		}
	}
}

// Another agent takes over the draft of a conversation nothing was said in, in its place; one with
// a history stays beside the new one.
func TestAgentPickerGoesOnWithAnotherAgent(t *testing.T) {
	for _, spoken := range []bool{false, true} {
		conversation := sampleAgentConversation()
		if spoken {
			agentstest.Prompt(conversation.transcript, "Why does the total lose a cent?")
		}
		agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("auto")})
		conversation.prompt = "Fix the cart"
		h, kernel := showAgentConversationWith(t, conversation)
		kernel.Answer("agents.start", `{"session":"agent-9"}`)
		h.window.tool = foundTool
		h.window.startPermissions = agents.StartAuto
		v := &h.app.agentsView
		v.catalog = []agents.CatalogAgent{startableAgent(), otherAgent()}
		h.redraw()
		h.clickNamed("Model A · Medium · Auto")
		h.settle()
		h.clickNamed(i18n.SharedFormat(h.window.lang, "desktop.agents.newSession", map[string]string{"agent": "Other Agent"}))
		h.settleUntil("the other agent's conversation", func() bool { return v.conversation("agent-9") != nil && len(v.starts) == 0 })

		var request agents.StartRequest
		if sent := kernel.Sent("agents.start"); json.Unmarshal(sent[0], &request) != nil || request.AgentID != "other" || request.Permissions != agents.StartAuto {
			t.Fatalf("started with %s", sent)
		}
		next := v.conversation("agent-9")
		if spoken {
			if len(v.conversations) != 2 || conversation.prompt != "Fix the cart" || next.prompt != "" {
				t.Fatalf("the conversation did not stay as it was: %d left, drafts %q and %q", len(v.conversations), conversation.prompt, next.prompt)
			}
			continue
		}
		if len(v.conversations) != 1 || next.prompt != "Fix the cart" || h.app.SidebarConversation() != next {
			t.Fatalf("the draft did not move: %d conversations, draft %q", len(v.conversations), next.prompt)
		}
	}
}

// New conversations open in editor tabs or in the tool window, as the user set it.
func TestNewAgentConversationsOpenWhereTheUserWantsThem(t *testing.T) {
	for _, inEditor := range []bool{true, false} {
		conversation := sampleAgentConversation()
		h, kernel := showAgentConversationWith(t, conversation)
		kernel.Answer("agents.start", `{"session":"agent-9"}`)
		h.window.tool, h.window.startsInEditor = foundTool, inEditor
		v := &h.app.agentsView
		v.catalog = []agents.CatalogAgent{startableAgent()}
		h.redraw()
		h.clickNamed(i18n.SharedFormat(h.window.lang, "desktop.agents.newSession", map[string]string{"agent": conversation.agent.DisplayName}))
		h.settleUntil("the new conversation", func() bool { return v.conversation("agent-9") != nil })
		if next := v.conversation("agent-9"); (next.tab != 0) != inEditor {
			t.Fatalf("in editor %v: the conversation is in tab %d", inEditor, next.tab)
		}
	}
}
