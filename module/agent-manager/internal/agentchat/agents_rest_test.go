package agentchat

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// restFixture is a window showing one conversation whose agent answered and went quiet, a Core
// that closes idle sessions and starts "agent-2" on the same session, and a clock the test moves.
type restFixture struct {
	*harness
	core         *agentstest.Core
	conversation *Conversation
	clock        time.Time
	sequence     uint64
}

func restOptions(model, mode string) []agents.ConfigOption {
	return []agents.ConfigOption{
		{ID: "model", Name: "Model", Category: "model", CurrentValue: model, Options: []agents.ConfigValue{{Value: "small", Name: "Small model"}, {Value: "large", Name: "Large model"}}},
		{ID: "mode", Name: "Permissions", Category: "mode", CurrentValue: mode, Options: []agents.ConfigValue{{Value: "ask", Name: "Ask first"}, {Value: "auto", Name: "Never ask"}}},
	}
}

// answeredConversation is a conversation whose agent answered once and reported its settings.
func answeredConversation() *Conversation {
	conversation := sampleAgentConversation()
	conversation.agent.Modes = []string{"native"}
	transcript := conversation.transcript
	transcript.AgentSessionID, transcript.ConfigOptions = "recorded-1", restOptions("large", "ask")
	transcript.Usage = &agents.Usage{ContextUsed: 1000, ContextWindow: 200000}
	transcript.Plan = []agents.PlanEntry{{Content: "Earlier step", Status: "completed"}}
	agentstest.Prompt(transcript, "Earlier question")
	agentstest.Accept(transcript, 1)
	agentstest.Event(transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1", Text: "Earlier answer"})
	agentstest.Event(transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
	transcript.CanPrompt = true
	return conversation
}

func newRestFixture(t *testing.T) *restFixture {
	t.Helper()
	conversation := answeredConversation()
	h, fake := showAgentConversationWith(t, conversation)
	return restFixtureOn(h, fake, conversation)
}

// restFixtureOn lets the conversation h shows rest and wake through fake.
func restFixtureOn(h *harness, fake *agentstest.Core, conversation *Conversation) *restFixture {
	fake.AnswerAll(map[string]string{
		"agents.close":      `{"closed":true}`,
		"agents.start":      `{"session":"agent-2"}`,
		"agents.prompt":     `{"turn":1}`,
		"agents.projection": `{"session":"agent-2","reset":true,"revision":1,"room":true,"opening":1,"rows":[{"serial":1,"kind":0,"turn":4611686018427387904,"text":"Earlier question","retryable":true},{"serial":2,"kind":1,"turn":4611686018427387904,"text":"Earlier answer"}],"header":{"canPrompt":true}}`,
	})
	h.window.tool = foundTool
	// The test hands over the events itself.
	h.app.agentsView.pumping = true
	f := &restFixture{harness: h, core: fake, conversation: conversation, clock: time.Unix(1_800_000_000, 0)}
	h.app.now = func() time.Time { return f.clock }
	conversation.usedAt = f.clock
	return f
}

// tend runs the check that follows each read of the event queue.
func (f *restFixture) tend() {
	f.app.tendAgentRests(f.app.project())
	f.app.SendReady()
}

// deliver applies events of the conversation's session as a read of the event queue does.
func (f *restFixture) deliver(events ...agents.Event) {
	f.t.Helper()
	batch := agents.EventBatch{}
	for _, event := range events {
		f.sequence++
		batch.Events = append(batch.Events, agents.SessionEvent{Sequence: f.sequence, Session: f.conversation.transcript.Session, Event: event})
	}
	batch.Next = f.sequence
	fixtureBatch(&f.app.agentsView, batch, f.clock)
	f.tend()
}

// rest lets the conversation go unused for the default time until its CLI has exited.
func (f *restFixture) rest() {
	f.t.Helper()
	f.clock = f.clock.Add(16 * time.Minute)
	f.tend()
	f.settleUntil("Core's answer", func() bool { return f.conversation.rest != nil && f.conversation.rest.phase == agentRestLeaving })
	f.deliver(agents.Event{Kind: "exited", Reason: "idle"})
	if f.conversation.transcript.Live() || f.conversation.rest.phase != agentResting {
		f.t.Fatalf("live = %v, phase = %v after the CLI exited", f.conversation.transcript.Live(), f.conversation.rest.phase)
	}
	f.redraw()
}

// awake waits until the resumed CLI runs.
func (f *restFixture) awake() {
	f.t.Helper()
	f.settleUntil("the resumed CLI", func() bool { return f.conversation.transcript.Session == "agent-2" })
}

func (f *restFixture) settingsSent() []string {
	f.t.Helper()
	var sent []string
	for _, raw := range f.core.Sent("agents.setConfigOption") {
		var request struct{ Session, Option, Value string }
		if err := json.Unmarshal(raw, &request); err != nil {
			f.t.Fatal(err)
		}
		sent = append(sent, request.Session+" "+request.Option+"="+request.Value)
	}
	return sent
}

func (f *restFixture) prompts() []string {
	f.t.Helper()
	var sent []string
	for _, raw := range f.core.Sent("agents.prompt") {
		var request struct{ Session, Text string }
		if err := json.Unmarshal(raw, &request); err != nil {
			f.t.Fatal(err)
		}
		sent = append(sent, request.Session+" "+request.Text)
	}
	return sent
}

// An unused conversation's CLI closes and the conversation looks as before: its rows, settings
// and prompt field stay, and nothing says that it ended.
func TestAgentRestClosesTheCLIAndKeepsTheConversation(t *testing.T) {
	f := newRestFixture(t)
	f.conversation.prompt = "Unsent draft"
	f.tend()
	f.clock = f.clock.Add(14 * time.Minute)
	f.tend()
	if f.core.Count("agents.close") != 0 {
		t.Fatal("a conversation used 14 minutes ago was closed")
	}
	f.clock = f.clock.Add(-14 * time.Minute)
	f.rest()
	var request struct {
		Session          string
		IdleMilliseconds int64
	}
	if sent := f.core.Sent("agents.close"); len(sent) != 1 || json.Unmarshal(sent[0], &request) != nil ||
		request.Session != "agent-1" || request.IdleMilliseconds != (15*time.Minute).Milliseconds() {
		t.Fatalf("close requests = %s", sent)
	}
	for _, shown := range []string{"Earlier question", "Earlier answer", "Large model", "Unsent draft"} {
		if !f.shows(shown) {
			t.Errorf("the resting conversation does not show %q", shown)
		}
	}
	if f.shows(i18n.Shared(f.app.language(), "desktop.agents.ended")) {
		t.Error("the resting conversation says it ended")
	}
	if f.app.agentsView.liveConversations() {
		t.Error("the event queue is still read for a resting conversation")
	}
	f.clock = f.clock.Add(time.Hour)
	f.tend()
	if got := f.core.Count("agents.close"); got != 1 || f.core.Count("agents.start") != 0 {
		t.Fatalf("a resting conversation was asked for again: closes %d, starts %d", got, f.core.Count("agents.start"))
	}
}

// Typing starts the CLI again in the background; the settings go back before the message is
// sent, one report at a time, and the message is sent once.
func TestAgentRestWakesOnTypingAndRestoresSettingsBeforeSending(t *testing.T) {
	f := newRestFixture(t)
	f.rest()
	f.clickNamed(i18n.Shared(f.app.language(), "desktop.agents.promptLabel"))
	if f.core.Count("agents.start") != 0 {
		t.Fatal("focusing the field started the CLI")
	}
	f.typeText("Go on")
	f.awake()
	var start agents.StartRequest
	if sent := f.core.Sent("agents.start"); len(sent) != 1 || json.Unmarshal(sent[0], &start) != nil || start.Resume != "recorded-1" || start.PreviousView != "agent-1" {
		t.Fatalf("start requests = %s", sent)
	}
	if f.conversation.prompt != "Go on" || !f.shows("Large model") {
		t.Fatalf("while the CLI starts the draft is %q and the model shown = %v", f.conversation.prompt, f.shows("Large model"))
	}
	if resumed := f.conversation.transcript; resumed.Usage == nil || len(resumed.Plan) != 1 || !agentSidebarDiffSettled(f.conversation) {
		t.Fatalf("usage = %v, plan = %v, settled = %v before the resumed CLI reports any", resumed.Usage, resumed.Plan, agentSidebarDiffSettled(f.conversation))
	}
	f.app.sendPrompt(f.app.project(), f.conversation, SurfaceShortcut)
	if !f.conversation.continuing || len(f.prompts()) != 0 {
		t.Fatalf("the message went out before the settings were back: %v", f.prompts())
	}
	// The resumed CLI starts with its own model and asks for nothing.
	f.deliver(agents.Event{Kind: "configOptions", ConfigOptions: restOptions("small", "auto")})
	f.settleUntil("the model", func() bool { return len(f.settingsSent()) == 1 })
	f.deliver(agents.Event{Kind: "configOptions", ConfigOptions: restOptions("large", "auto")})
	f.settleUntil("the mode", func() bool { return len(f.settingsSent()) == 2 })
	if len(f.prompts()) != 0 {
		t.Fatalf("the message went out before the permission mode was back: %v", f.prompts())
	}
	f.deliver(agents.Event{Kind: "configOptions", ConfigOptions: restOptions("large", "ask")})
	f.settleUntil("the message", func() bool { return len(f.prompts()) == 1 && !f.conversation.busy })
	if got, want := f.settingsSent(), []string{"agent-2 model=large", "agent-2 mode=ask"}; !slices.Equal(got, want) {
		t.Fatalf("settings = %v, want %v", got, want)
	}
	if got := f.prompts(); got[0] != "agent-2 Go on" || f.conversation.prompt != "" || f.conversation.rest != nil || f.conversation.continuing {
		t.Fatalf("prompts = %v, draft = %q, rest = %+v", got, f.conversation.prompt, f.conversation.rest)
	}
	if f.core.Count("agents.start") != 1 {
		t.Fatalf("starts = %d, want one", f.core.Count("agents.start"))
	}
}

// A setting that does not come back holds the message, since it may be the one that says what
// the agent does without asking.
// A conversation that runs unattended is started the same way again, and no other one is.
func TestAgentRestKeepsAConversationUnattended(t *testing.T) {
	for _, unattended := range []bool{false, true} {
		f := newRestFixture(t)
		f.conversation.unattended = unattended
		f.rest()
		f.app.wakeForInput(f.app.project(), f.conversation)
		f.awake()
		var request agents.StartRequest
		if sent := f.core.Sent("agents.start"); len(sent) != 1 || json.Unmarshal(sent[0], &request) != nil || request.Resume != "recorded-1" || request.Unattended != unattended {
			t.Errorf("unattended %v: started with %s", unattended, sent)
		}
	}
}

func TestAgentRestHoldsTheMessageWhenASettingIsLost(t *testing.T) {
	f := newRestFixture(t)
	f.rest()
	f.conversation.prompt = "Go on"
	f.app.sendPrompt(f.app.project(), f.conversation, SurfaceShortcut)
	f.awake()
	only := restOptions("large", "auto")
	only[1].Options = only[1].Options[1:]
	f.deliver(agents.Event{Kind: "configOptions", ConfigOptions: only})
	want := i18n.SharedFormat(f.app.language(), "desktop.agents.rest.settingsLost", map[string]string{"agent": "Sample", "settings": "Permissions"})
	if !slices.ContainsFunc(f.window.notices, func(notice Notice) bool { return notice.Title == want }) {
		t.Fatalf("the lost setting was not told: %+v", f.window.notices)
	}
	if len(f.prompts()) != 0 || f.conversation.prompt != "Go on" || f.conversation.rest != nil || !f.conversation.canSendPrompt() {
		t.Fatalf("prompts = %v, draft = %q, can send = %v", f.prompts(), f.conversation.prompt, f.conversation.canSendPrompt())
	}
}

// An agent that never reports its settings does not hold the conversation for good.
func TestAgentRestGivesUpOnSettingsAfterATime(t *testing.T) {
	f := newRestFixture(t)
	f.rest()
	f.conversation.prompt = "Go on"
	f.app.sendPrompt(f.app.project(), f.conversation, SurfaceShortcut)
	f.awake()
	f.tend()
	if f.conversation.rest == nil {
		t.Fatal("the restore ended before the agent had time to report")
	}
	f.clock = f.clock.Add(agentRestoreTimeout)
	f.tend()
	if f.conversation.rest != nil || len(f.prompts()) != 0 || f.conversation.prompt != "Go on" {
		t.Fatalf("rest = %+v, prompts = %v, draft = %q", f.conversation.rest, f.prompts(), f.conversation.prompt)
	}
}

// An agent without settings has none to wait for, but its message still waits until the CLI takes
// one.
func TestAgentRestWaitsUntilTheCLITakesAPrompt(t *testing.T) {
	f := newRestFixture(t)
	f.conversation.transcript.ConfigOptions = nil
	f.core.Answer("agents.projection", `{"session":"agent-2","reset":true,"revision":1,"room":true,"rows":[],"header":{"canPrompt":false}}`)
	f.rest()
	f.conversation.prompt = "Go on"
	f.app.sendPrompt(f.app.project(), f.conversation, SurfaceShortcut)
	f.awake()
	f.tend()
	if len(f.prompts()) != 0 || !f.conversation.continuing {
		t.Fatalf("prompts = %v, waiting shown = %v before the CLI takes one", f.prompts(), f.conversation.continuing)
	}
	f.deliver(agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{CanPrompt: true}})
	f.settleUntil("the message", func() bool { return len(f.prompts()) == 1 && !f.conversation.busy })
	if f.conversation.rest != nil || f.conversation.continuing || f.conversation.prompt != "" {
		t.Fatalf("rest = %+v, waiting = %v, draft = %q", f.conversation.rest, f.conversation.continuing, f.conversation.prompt)
	}
}

// Regenerate stays available: with another model picked first, the CLI gets the model and then the
// prompt again.
func TestAgentRestRegeneratesWithThePickedModel(t *testing.T) {
	f := newRestFixture(t)
	f.rest()
	f.app.setAgentOption(f.app.project(), f.conversation, "model", "small")
	f.awake()
	f.conversation.prompt = "Unsent draft"
	f.redraw()
	f.clickNamed(i18n.Shared(f.app.language(), "desktop.agents.stream2.regenerateAction"))
	if !f.conversation.continuing || f.conversation.canRegenerate(f.conversation.lastPrompt()) || f.conversation.canSendPrompt() {
		t.Fatalf("waiting = %v while the prompt waits for the CLI", f.conversation.continuing)
	}
	f.deliver(agents.Event{Kind: "configOptions", ConfigOptions: restOptions("large", "ask")})
	f.settleUntil("the model", func() bool { return len(f.settingsSent()) == 1 })
	if len(f.prompts()) != 0 {
		t.Fatalf("the prompt went out before the model was set: %v", f.prompts())
	}
	f.deliver(agents.Event{Kind: "configOptions", ConfigOptions: restOptions("small", "ask")})
	f.settleUntil("the prompt again", func() bool { return len(f.prompts()) == 1 && !f.conversation.busy })
	if got := f.prompts(); got[0] != "agent-2 Earlier question" || f.conversation.prompt != "Unsent draft" || f.conversation.continuing {
		t.Fatalf("prompts = %v, draft = %q, waiting = %v", got, f.conversation.prompt, f.conversation.continuing)
	}
}

// A setting picked while the conversation rests wakes it and is what the CLI gets.
func TestAgentRestTakesASettingPickedMeanwhile(t *testing.T) {
	f := newRestFixture(t)
	f.rest()
	f.app.setAgentOption(f.app.project(), f.conversation, "model", "small")
	f.redraw()
	if !f.shows("Small model") {
		t.Fatal("the pick does not show")
	}
	f.awake()
	f.deliver(agents.Event{Kind: "configOptions", ConfigOptions: restOptions("large", "ask")})
	f.settleUntil("the pick", func() bool { return len(f.settingsSent()) == 1 })
	f.deliver(agents.Event{Kind: "configOptions", ConfigOptions: restOptions("small", "ask")})
	if got := f.settingsSent(); !slices.Equal(got, []string{"agent-2 model=small"}) || f.conversation.rest != nil {
		t.Fatalf("settings = %v, rest = %+v", got, f.conversation.rest)
	}
}

// Core keeps a session whose agent left a command running. It is asked again later, and a
// message typed while Core decides goes to the running CLI.
func TestAgentRestKeepsTheCLIWhenCoreDoes(t *testing.T) {
	f := newRestFixture(t)
	f.core.Answer("agents.close", `{"closed":false,"reason":"commandsRunning"}`)
	f.clock = f.clock.Add(16 * time.Minute)
	f.tend()
	f.conversation.prompt = "Go on"
	f.app.sendPrompt(f.app.project(), f.conversation, SurfaceShortcut)
	f.settleUntil("the message", func() bool { return len(f.prompts()) == 1 && !f.conversation.busy })
	if got := f.prompts(); got[0] != "agent-1 Go on" || f.core.Count("agents.start") != 0 || len(f.settingsSent()) != 0 {
		t.Fatalf("prompts = %v, starts = %d, settings = %v", got, f.core.Count("agents.start"), f.settingsSent())
	}
	f.deliver(agents.Event{Kind: "turnStarted", Turn: 2}, agents.Event{Kind: "turnEnded", Turn: 2, Reason: "completed"})
	f.clock = f.clock.Add(14 * time.Minute)
	f.tend()
	if f.core.Count("agents.close") != 1 {
		t.Fatal("Core was asked again too early")
	}
}

// Work, a waiting request and a queued message keep the CLI without asking Core, and so does the
// choice never to close it.
func TestAgentRestLeavesConversationsInUseAlone(t *testing.T) {
	f := newRestFixture(t)
	later := f.clock.Add(time.Hour)
	t0 := f.conversation.transcript
	for name, set := range map[string]func() func(){
		"a turn":       func() func() { t0.ActiveTurn = 2; return func() { t0.ActiveTurn = 0 } },
		"a permission": func() func() { t0.Pending = []agents.Permission{{}}; return func() { t0.Pending = nil } },
		"a question": func() func() {
			t0.Interaction = &agents.InteractionState{Questions: []agents.QuestionRequest{{}}}
			return func() { t0.Interaction = nil }
		},
		"a request on its way": func() func() { f.conversation.busy = true; return func() { f.conversation.busy = false } },
		"no recorded session":  func() func() { t0.AgentSessionID = ""; return func() { t0.AgentSessionID = "recorded-1" } },
	} {
		undo := set()
		if f.app.mayRestConversation(f.conversation, later, 15*time.Minute) {
			t.Errorf("%s does not keep the CLI", name)
		}
		undo()
	}
	if !f.app.mayRestConversation(f.conversation, later, 15*time.Minute) {
		t.Fatal("the unused conversation may not rest")
	}
	f.window.idle = 0
	f.clock = later
	f.tend()
	if f.core.Count("agents.close") != 0 {
		t.Fatal("the choice never to close was not followed")
	}
}

// A CLI that does not start again leaves the draft. Typing does not try over and over; sending
// tries again and says why it failed.
func TestAgentRestStartFailure(t *testing.T) {
	f := newRestFixture(t)
	f.rest()
	f.core.Fail("agents.start", errors.New("no such file"))
	f.clickNamed(i18n.Shared(f.app.language(), "desktop.agents.promptLabel"))
	before := len(f.window.notices)
	f.typeText("Go")
	f.settleUntil("the failed start", func() bool { return f.conversation.rest.failed })
	f.typeText(" on")
	f.settle()
	if got := f.core.Count("agents.start"); got != 1 || len(f.window.notices) != before {
		t.Fatalf("typing started the CLI %d times and told %d failures", got, len(f.window.notices)-before)
	}
	f.app.sendPrompt(f.app.project(), f.conversation, SurfaceShortcut)
	f.settleUntil("the failure", func() bool { return len(f.window.notices) == before+1 })
	if f.core.Count("agents.start") != 2 || f.conversation.prompt != "Go on" || f.conversation.continuing || !f.conversation.canSendPrompt() {
		t.Fatalf("starts = %d, draft = %q, continuing = %v", f.core.Count("agents.start"), f.conversation.prompt, f.conversation.continuing)
	}
}

// A message sent while the CLI starts belongs to that start: when it fails, the user is told once
// and nothing starts again by itself.
func TestAgentRestSendDuringAFailingStart(t *testing.T) {
	f := newRestFixture(t)
	f.rest()
	f.core.Fail("agents.start", errors.New("no such file"))
	release := make(chan struct{})
	f.window.tool = func(ctx context.Context, root, pluginID, tool string) (Tool, error) {
		<-release
		return foundTool(ctx, root, pluginID, tool)
	}
	f.app.wakeForInput(f.app.project(), f.conversation)
	f.conversation.prompt = "Go on"
	before := len(f.window.notices)
	f.app.sendPrompt(f.app.project(), f.conversation, SurfaceShortcut)
	close(release)
	f.settleUntil("the failure", func() bool { return len(f.window.notices) > before })
	f.tend()
	f.settle()
	if got := f.core.Count("agents.start"); got != 1 || len(f.window.notices) != before+1 || f.conversation.prompt != "Go on" || !f.conversation.canSendPrompt() {
		t.Fatalf("starts = %d, notices = %d, draft = %q", got, len(f.window.notices)-before, f.conversation.prompt)
	}
}

// History opens the resting conversation instead of starting a second one on its session, and a
// conversation that rests is not dropped to make room.
func TestAgentRestingConversationStaysTheSessionsOwn(t *testing.T) {
	f := newRestFixture(t)
	f.rest()
	agent := f.conversation.agent
	f.app.resumeRecorded(f.app.project(), agent.PluginID, agent.AgentID, "recorded-1", false)
	if len(f.app.agentsView.conversations) != 1 || f.core.Count("agents.start") != 0 {
		t.Fatalf("conversations = %d, starts = %d", len(f.app.agentsView.conversations), f.core.Count("agents.start"))
	}
	for range maxAgentConversations {
		f.app.agentsView.conversations = append(f.app.agentsView.conversations, liveConversation("other"))
	}
	f.app.trimConversations(f.app.project(), nil)
	if !slices.Contains(f.app.agentsView.conversations, f.conversation) {
		t.Fatal("the resting conversation was dropped")
	}
	// Closing it asks nothing of Core, which has already ended its session.
	closes := f.core.Count("agents.close")
	f.app.closeConversation(f.app.project(), f.conversation)
	f.settle()
	if f.core.Count("agents.close") != closes {
		t.Fatal("closing a resting conversation closed its session again")
	}
}
