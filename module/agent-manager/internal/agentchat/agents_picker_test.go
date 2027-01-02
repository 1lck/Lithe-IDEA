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

// seedOtherAgentModels populates the provider catalog cache for otherAgent so the unified picker
// lists its models without spawning a CLI.
func seedOtherAgentModels(h *harness) {
	v := &h.app.agentsView
	if v.providerModels == nil {
		v.providerModels = map[string]agents.ProvidersAgent{}
	}
	v.providersLoaded = true
	v.providerModels[otherAgent().Key()] = agents.ProvidersAgent{
		Agent:       otherAgent().Key(),
		PluginID:    otherAgent().PluginID,
		AgentID:     otherAgent().AgentID,
		DisplayName: otherAgent().DisplayName,
		Model:       &agents.CurrentModel{ID: "other-pro"},
		Models: []agents.ListedModel{
			{ID: "other-pro", Name: "Other Pro", Description: "Deep reasoning", Efforts: []string{"low", "high"}, DefaultEffort: "high", Shown: true},
			{ID: "other-mini", Name: "Other Mini", Description: "Fast answers", Efforts: []string{"low"}, DefaultEffort: "low", Shown: true},
		},
		Efforts: []agents.ModelOption{
			{ID: "low", Name: "Low"},
			{ID: "high", Name: "High"},
		},
		Speeds: []agents.ModelOption{
			{ID: "standard", Name: "Standard"},
			{ID: "fast", Name: "Fast"},
		},
		Effort: &agents.CurrentOption{ID: "high"},
		Speed:  &agents.CurrentOption{ID: "standard"},
	}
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

// In T3 Code style, permissions live in the picker footer's Permissions menu; picking a mode
// sends it and closes the permissions submenu while leaving the model picker open.
func TestAgentPickerSwitchesThePermissionMode(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("auto")})
	h, kernel := showAgentConversationWith(t, conversation)
	h.window.startPermissions = agents.StartAuto
	h.redraw()

	// Matching default permission mode: composer permissions chip stays hidden.
	if _, found := h.findPageHit("Permissions: Auto"); found {
		t.Fatal("composer permissions chip should be hidden while matching default")
	}

	h.clickNamed("Model A · Medium")
	h.settle()
	h.clickNamed("Permissions: Auto")
	h.settle()
	h.shownText("Approve edits and safe commands.")

	h.clickNamed("Skip permissions")
	h.settleUntil("the mode sent", func() bool { return kernel.Count("agents.setConfigOption") == 1 })
	if got := sentMode(t, kernel, 0); got != "skip" {
		t.Fatalf("sent %q, want skip", got)
	}
	h.settle()
	if !conversation.settingsOpen {
		t.Fatal("picking permissions closed the outer model picker")
	}
	if conversation.permissionsOpen {
		t.Fatal("picking permissions left the permissions submenu open")
	}
}

// When the user overrides the permission mode away from the default, the compact Permissions
// chip appears beside the model trigger on the composer bar (just like T3 Code).
func TestAgentComposerPermissionsChipShowsOnlyWhenOverridden(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("auto")})
	h, _ := showAgentConversationWith(t, conversation)
	h.window.startPermissions = agents.StartAuto
	h.redraw()
	if _, got := h.findPageHit("Permissions: Auto"); got {
		t.Fatal("chip shown when matching default")
	}

	agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("skip")})
	h.redraw()
	if _, got := h.findPageHit("Permissions: Skip permissions"); !got {
		t.Fatal("chip missing after overriding default permission mode")
	}
}

// Clicking another agent icon in the left rail browses that agent's models inside the SAME open
// picker (never spawning a new conversation or window). Picking one of its models on an
// untouched conversation switches this same conversation in-place, preserving draft text.
func TestAgentPickerBrowsesAndSwitchesInPlaceOnOnePage(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("auto")})
	conversation.prompt = "Fix the cart"
	h, kernel := showAgentConversationWith(t, conversation)
	h.window.tool = foundTool
	h.window.startPermissions = agents.StartAuto
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{startableAgent(), otherAgent()}
	seedOtherAgentModels(h)
	h.redraw()

	h.clickNamed("Model A · Medium")
	h.settle()

	// Rail tooltip is the agent's name alone, never "New Other Agent conversation".
	if _, bad := h.findPageHit(i18n.SharedFormat(h.window.lang, "desktop.agents.newSession", map[string]string{"agent": "Other Agent"})); bad {
		t.Fatal("rail icon still advertises creating a new conversation")
	}

	// Clicking Other Agent switches the model tab in-place without closing or starting a session.
	h.clickNamed("Other Agent")
	h.settle()
	if !conversation.settingsOpen {
		t.Fatal("clicking another agent in rail closed the picker")
	}
	if kernel.Count("agents.start") != 0 {
		t.Fatalf("browsing another agent started %d sessions, want 0", kernel.Count("agents.start"))
	}
	if len(v.conversations) != 1 {
		t.Fatalf("conversations = %d, want 1", len(v.conversations))
	}
	h.shownText("Other Pro")
	h.shownText("Other Mini")

	// Picking Other Pro switches THIS SAME conversation in-place, preserving draft text and
	// keeping the picker open so effort/speed can be adjusted right away.
	h.clickNamed("Other Pro")
	h.settle()
	if len(v.conversations) != 1 {
		t.Fatalf("conversations = %d, want 1 (in-place switch)", len(v.conversations))
	}
	if conversation.agent.Key() != otherAgent().Key() {
		t.Fatalf("agent = %q, want %q", conversation.agent.Key(), otherAgent().Key())
	}
	if conversation.prompt != "Fix the cart" {
		t.Fatalf("draft = %q, want preserved", conversation.prompt)
	}
	if !conversation.settingsOpen {
		t.Fatal("picking a model closed the docked picker")
	}
	if got := conversation.draftPickValue("model", "model"); got != "other-pro" {
		t.Fatalf("draft model = %q, want other-pro", got)
	}
}

// On a conversation that already has messages, other agents in the left rail are locked (matching
// T3 Code's lockedProvider) instead of spawning a surprise new window.
func TestAgentPickerLocksOtherAgentsAfterConversationStarts(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Prompt(conversation.transcript, "Why does the total lose a cent?")
	agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("auto")})
	h, kernel := showAgentConversationWith(t, conversation)
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{startableAgent(), otherAgent()}
	seedOtherAgentModels(h)
	h.redraw()

	h.clickNamed("Model A · Medium")
	h.settle()
	lockedLabel := i18n.SharedFormat(h.window.lang, "desktop.agents.picker.lockedProvider", map[string]string{"agent": "Other Agent"})
	if _, found := h.findPageHit(lockedLabel); !found {
		t.Fatalf("expected locked provider tooltip %q on started conversation", lockedLabel)
	}
	if kernel.Count("agents.start") != 0 || len(v.conversations) != 1 {
		t.Fatalf("unexpected starts=%d conversations=%d", kernel.Count("agents.start"), len(v.conversations))
	}
}

// Starring a model adds it to Favorites and persists through Host.SaveFavoriteModels.
func TestAgentPickerFavoritesPersistAndFilter(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("auto")})
	h, _ := showAgentConversationWith(t, conversation)
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{startableAgent(), otherAgent()}
	seedOtherAgentModels(h)
	h.redraw()

	h.clickNamed("Model A · Medium")
	h.settle()
	h.clickNamed("Other Agent")
	h.settle()
	h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.picker.addFavorite") + " · Other Pro")
	h.settle()

	if len(h.window.favoriteModels) != 1 || h.window.favoriteModels[0] != pickerModelKey(otherAgent().Key(), "other-pro") {
		t.Fatalf("saved favorites = %v, want Other Pro", h.window.favoriteModels)
	}
	h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.picker.favorites"))
	h.settle()
	h.shownText("Other Pro")
}

// New unified draft conversations open in editor tabs or in the tool window, as the user set it,
// without spawning a CLI until the user sends a prompt.
func TestNewAgentConversationsOpenWhereTheUserWantsThem(t *testing.T) {
	for _, inEditor := range []bool{true, false} {
		conversation := sampleAgentConversation()
		agentstest.Prompt(conversation.transcript, "already started")
		h, kernel := showAgentConversationWith(t, conversation)
		h.window.tool, h.window.startsInEditor = foundTool, inEditor
		v := &h.app.agentsView
		v.catalog = []agents.CatalogAgent{startableAgent()}
		h.redraw()
		h.clickNamed(i18n.SharedFormat(h.window.lang, "desktop.agents.newSession", map[string]string{"agent": conversation.agent.DisplayName}))
		h.settleUntil("the new draft conversation", func() bool { return len(v.conversations) == 2 })
		next := v.conversations[1]
		if !next.draft {
			t.Fatal("new conversation should start as a unified draft")
		}
		if (next.tab != 0) != inEditor {
			t.Fatalf("in editor %v: the conversation is in tab %d", inEditor, next.tab)
		}
		if kernel.Count("agents.start") != 0 {
			t.Fatalf("creating a draft started %d CLIs prematurely", kernel.Count("agents.start"))
		}
	}
}
