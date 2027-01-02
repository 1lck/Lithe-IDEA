package agentchat

import (
	"encoding/json"
	"testing"
	"time"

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

// New unified draft conversations open on the surface where the user clicked New:
// clicking + in the sidebar always adds a sidebar tab, and clicking + in an editor tab always
// adds an editor tab, without spawning a CLI until the user sends a prompt.
func TestNewAgentConversationsOpenWhereTheUserWantsThem(t *testing.T) {
	for _, startsInEditor := range []bool{true, false} {
		conversation := sampleAgentConversation()
		agentstest.Prompt(conversation.transcript, "already started")
		h, kernel := showAgentConversationWith(t, conversation)
		h.window.tool, h.window.startsInEditor = foundTool, startsInEditor
		v := &h.app.agentsView
		v.catalog = []agents.CatalogAgent{startableAgent()}
		h.redraw()
		h.clickNamed(i18n.SharedFormat(h.window.lang, "desktop.agents.newSession", map[string]string{"agent": conversation.agent.DisplayName}))
		h.settleUntil("the new sidebar draft conversation", func() bool { return len(v.conversations) == 2 })
		next := v.conversations[1]
		if !next.draft || next.tab != 0 {
			t.Fatalf("startsInEditor=%v: sidebar + opened draft=%v tab=%d, want sidebar draft", startsInEditor, next.draft, next.tab)
		}
		if kernel.Count("agents.start") != 0 {
			t.Fatalf("creating a draft started %d CLIs prematurely", kernel.Count("agents.start"))
		}

		// Editor tab + opens a new draft in an editor tab regardless of StartsInEditor.
		h.app.openAgentTab(h.app.project(), conversation)
		h.redraw()
		h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.new"))
		h.settleUntil("the new editor draft conversation", func() bool { return len(v.conversations) == 3 })
		editorNext := v.conversations[2]
		if !editorNext.draft || editorNext.tab == 0 {
			t.Fatalf("startsInEditor=%v: editor + opened draft=%v tab=%d, want editor draft", startsInEditor, editorNext.draft, editorNext.tab)
		}
		if kernel.Count("agents.start") != 0 {
			t.Fatalf("creating an editor draft started %d CLIs prematurely", kernel.Count("agents.start"))
		}
	}
}

func waitSessionShown(t *testing.T, h *harness, session *agentstest.Session) {
	t.Helper()
	shown := session.Shown()
	deadline := time.NewTimer(settleTimeout)
	defer deadline.Stop()
	for {
		select {
		case <-shown:
			h.pump()
			return
		case <-h.driver.Wakes():
			h.pump()
		case <-deadline.C:
			t.Fatal("timed out waiting for live session configOptions")
		}
	}
}

// Dynamic-model agents (whose agentProviders.read lists no static models) automatically start
// their CLI in-place when the user opens the model picker on a draft, keep the picker open,
// stream their live configOptions straight into the list, and cache them for subsequent drafts.
func TestAgentPickerLoadsLiveModelsForDynamicAgentOnOpen(t *testing.T) {
	liveView := agents.NewTranscript("live-dynamic-1", startableAgent().PluginID, startableAgent().AgentID)
	liveView.CanPrompt = true
	liveView.ConfigOptions = []agents.ConfigOption{
		{
			ID: "model", Name: "Model", Category: "model", CurrentValue: "live-alpha",
			Options: []agents.ConfigValue{
				{Value: "live-alpha", Name: "Live Alpha", Description: "Dynamic model A"},
				{Value: "live-beta", Name: "Live Beta", Description: "Dynamic model B"},
			},
		},
		{
			ID: "thoughtLevel", Name: "Effort", Category: "thoughtLevel", CurrentValue: "high",
			Options: []agents.ConfigValue{
				{Value: "low", Name: "Low"},
				{Value: "high", Name: "High"},
			},
		},
	}
	session := agentstest.NewSession(liveView)
	h := newHarness(t, windowOptions{core: session, width: 1200, height: 900})
	h.open(t.TempDir())
	h.window.tool = foundTool
	h.window.startPermissions = agents.StartAuto
	h.app.SetCatalog([]agents.CatalogAgent{startableAgent()}, true)
	h.window.setToolOpen(true)
	h.settleUntil("initial draft created", func() bool { return len(h.app.agentsView.conversations) == 1 })

	conversation := h.app.agentsView.conversations[0]
	if !conversation.draft {
		t.Fatal("initial conversation should start as a draft")
	}
	if session.Count("agents.start") != 0 {
		t.Fatalf("opening panel started %d CLIs before picker opened, want 0", session.Count("agents.start"))
	}

	// Clicking the model pill opens the picker and automatically starts the dynamic agent
	// in-place to fetch its live model catalog.
	h.sendClick(center(h.pageHit("Sample").Bounds))
	waitSessionShown(t, h, session)
	h.window.Invalidate()
	h.pump()

	if !conversation.settingsOpen {
		t.Fatal("picker closed while loading live models")
	}
	if len(h.app.agentsView.conversations) != 1 {
		t.Fatalf("conversations = %d, want 1 (in-place load)", len(h.app.agentsView.conversations))
	}
	h.shownText("Live Alpha")
	h.shownText("Live Beta")
	h.shownText("High")

	// A subsequent draft reuses the cached liveOptions without starting another CLI.
	startsBefore := session.Count("agents.start")
	second := h.app.newDraftConversation(h.app.project(), true)
	if second == nil {
		t.Fatal("expected second draft")
	}
	if !h.app.agentHasModels(second, startableAgent().Key()) {
		t.Fatal("second draft did not inherit cached live models")
	}
	if session.Count("agents.start") != startsBefore {
		t.Fatalf("second draft started %d extra CLIs, want 0", session.Count("agents.start")-startsBefore)
	}
}

// Clicking another dynamic-model agent (with no static catalog in agentProviders.read) in the
// left rail switches the untouched conversation in-place on the same page, keeps the picker
// open, and loads that agent's real models from its live session configOptions.
func TestAgentPickerRailClickLoadsLiveModelsForDynamicAgentInPlace(t *testing.T) {
	other := otherAgent()
	otherView := agents.NewTranscript("live-other-1", other.PluginID, other.AgentID)
	otherView.CanPrompt = true
	otherView.ConfigOptions = []agents.ConfigOption{
		{
			ID: "model", Name: "Model", Category: "model", CurrentValue: "other-live-1",
			Options: []agents.ConfigValue{
				{Value: "other-live-1", Name: "Other Live One"},
				{Value: "other-live-2", Name: "Other Live Two"},
			},
		},
	}
	session := agentstest.NewSession(otherView)
	h := newHarness(t, windowOptions{core: session, width: 1200, height: 900})
	h.open(t.TempDir())
	h.window.tool = foundTool
	h.window.startPermissions = agents.StartAuto

	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "configOptions", ConfigOptions: accessSettings("auto")})
	conversation.prompt = "Keep my draft"
	v := &h.app.agentsView
	v.catalog, v.configured = []agents.CatalogAgent{startableAgent(), other}, true
	v.providersLoaded = true
	v.conversations = []*Conversation{conversation}
	h.window.setToolOpen(true)
	h.redraw()

	h.clickNamed("Model A · Medium")
	h.settle()
	h.sendClick(center(h.pageHit("Other Agent").Bounds))
	waitSessionShown(t, h, session)
	h.window.Invalidate()
	h.pump()

	if !conversation.settingsOpen {
		t.Fatal("picker closed while loading other agent's live models")
	}
	if len(v.conversations) != 1 {
		t.Fatalf("conversations = %d, want 1 (same page)", len(v.conversations))
	}
	if conversation.prompt != "Keep my draft" {
		t.Fatalf("prompt = %q, want preserved", conversation.prompt)
	}
	h.shownText("Other Live One")
	h.shownText("Other Live Two")
}
