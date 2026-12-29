package agentchat

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// The fields of a conversation refuse typing while the request they wrote is on its way, and
// take it again once that failed.

// gate holds a request until the test releases it.
type gate struct {
	started, release       chan struct{}
	startOnce, releaseOnce sync.Once
	calls                  atomic.Int32
}

func newGate(t testing.TB) *gate {
	g := &gate{started: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(g.Release)
	return g
}

func (g *gate) wait(ctx context.Context) error {
	g.calls.Add(1)
	g.startOnce.Do(func() { close(g.started) })
	select {
	case <-g.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *gate) AwaitStarted(t testing.TB, what string) {
	t.Helper()
	timer := time.NewTimer(settleTimeout)
	defer timer.Stop()
	select {
	case <-g.started:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s to start", what)
	}
}

func (g *gate) Release() { g.releaseOnce.Do(func() { close(g.release) }) }

// gatedCore holds command at its gate, when it has one, and then fails it with failure.
type gatedCore struct {
	*agentstest.Core
	command string
	failure error
	gate    atomic.Pointer[gate]
}

func (k *gatedCore) Execute(ctx context.Context, command string, args, result any) error {
	if g := k.gate.Load(); g != nil && command == k.command {
		if err := g.wait(ctx); err != nil {
			return err
		}
		return k.failure
	}
	return k.Core.Execute(ctx, command, args, result)
}

// paint paints a frame without waiting for the work in progress.
func (h *harness) paint() {
	h.t.Helper()
	h.window.Invalidate()
	h.pump()
}

// refusesEdits fails unless the field named label takes no typing and keeps want: disabled, or
// read only with the focus it can still have. focused is the field's ID when it had the focus
// before it stopped taking input.
func refusesEdits(t testing.TB, h *harness, label string, focused gfx.ID, readOnly bool, current func() string, want string) {
	t.Helper()
	hit := h.pageHit(label)
	if hit.Role != gfx.RoleTextField || hit.ReadOnly != readOnly || hit.Disabled == readOnly {
		t.Fatalf("%q is a %v, read only %v, disabled %v", label, hit.Role, hit.ReadOnly, hit.Disabled)
	}
	try := func(when string) {
		t.Helper()
		if holds := h.driver.Snapshot().Focused == hit.ID; holds != readOnly {
			t.Fatalf("%q has the focus %s = %v, want %v", label, when, holds, readOnly)
		}
		if err := h.driver.Type("typed"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q took typing %s: %v", label, when, err)
		}
		for _, key := range []gfx.Key{gfx.KeyBackspace, gfx.KeyDelete} {
			if err := h.driver.Key(key, 0); err != nil {
				t.Fatal(err)
			}
		}
		if got := current(); got != want {
			t.Fatalf("%q = %q %s, want %q", label, got, when, want)
		}
	}
	if !focused.IsZero() {
		if hit.ID != focused {
			t.Fatalf("%q is another control than the one that had the focus", label)
		}
		try("after it stopped taking input")
	}
	h.sendClick(center(hit.Bounds))
	try("after a click")
}

func TestAgentQuestionDisabledAnswerRejectsInputWhileBusy(t *testing.T) {
	agentKernel := &gatedCore{
		Core:    &agentstest.Core{Answers: map[string]string{"agents.prompt": `{"turn":1}`}},
		command: "agents.respondQuestion", failure: errors.New("question blocked"),
	}
	h := newHarness(t, windowOptions{core: agentKernel})
	h.open(t.TempDir())
	gate := newGate(t)
	agentKernel.gate.Store(gate)

	conversation := sampleAgentConversation()
	request := agents.QuestionRequest{
		Turn:    1,
		Request: "q1",
		Questions: []agents.Question{{
			ID:        "one",
			Title:     "Scope",
			Text:      "Which scope?",
			AllowText: true,
			Options:   []agents.QuestionOption{{ID: "a", Label: "Current file"}},
		}},
	}
	agentstest.Event(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 1,
			CanStop:    true,
			Questions:  []agents.QuestionRequest{request},
		},
	})
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{conversation.agent}
	v.configured = true
	v.conversations = []*Conversation{conversation}
	h.window.setToolOpen(true)
	h.settle()

	draft := conversation.questionDraft("q1", "one")
	answerText := func() string { return draft.Text }
	scopeHit := h.pageHit("Scope")
	if scopeHit.Disabled {
		t.Fatal("agent question answer field is disabled while idle")
	}
	h.sendClick(center(scopeHit.Bounds))
	if err := h.driver.Type("include tests"); err != nil {
		t.Fatalf("typing agent answer while idle: %v", err)
	}
	h.settle()
	if got := answerText(); got != "include tests" {
		t.Fatalf("question draft before busy = %q, want %q", got, "include tests")
	}
	scopeFocusID := h.driver.Snapshot().Focused
	if scopeFocusID != h.pageHit("Scope").ID {
		t.Fatalf("focused ID = %v, want agent question field %v", scopeFocusID, h.pageHit("Scope").ID)
	}

	// Verify focused -> disabled transition when Core marks the question Answering.
	agentstest.Event(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 1,
			CanStop:    true,
			Questions:  []agents.QuestionRequest{request},
			Answering:  []string{"q1"},
		},
	})
	h.paint()
	refusesEdits(t, h, "Scope", scopeFocusID, false, answerText, "include tests")

	submitLabel := i18n.Shared(h.window.lang, "desktop.agents.dock.questionSubmit")
	cancelLabel := i18n.Shared(h.window.lang, "desktop.agents.dock.questionSkip")
	if !h.pageHit(submitLabel).Disabled || !h.pageHit(cancelLabel).Disabled {
		t.Fatalf("question buttons disabled = submit:%v cancel:%v, want both true", h.pageHit(submitLabel).Disabled, h.pageHit(cancelLabel).Disabled)
	}

	agentstest.Event(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 1,
			CanStop:    true,
			Questions:  []agents.QuestionRequest{request},
		},
	})
	h.paint()
	h.sendClick(center(h.pageHit("Scope").Bounds))
	if err := h.driver.Type(" now"); err != nil {
		t.Fatalf("typing agent answer after Answering cleared: %v", err)
	}
	h.settle()
	if got := answerText(); got != "include tests now" {
		t.Fatalf("question draft after Answering cleared = %q, want %q", got, "include tests now")
	}

	// Verify conversation.questionAnswering != "" disables the answer field when submitted.
	h.sendClick(center(h.pageHit(submitLabel).Bounds))
	gate.AwaitStarted(t, "agents.respondQuestion")
	h.paint()
	if conversation.questionAnswering != "q1" {
		t.Fatalf("questionAnswering = %q, want %q", conversation.questionAnswering, "q1")
	}
	refusesEdits(t, h, "Scope", gfx.ID{}, false, answerText, "include tests now")
	if !h.pageHit(submitLabel).Disabled || !h.pageHit(cancelLabel).Disabled {
		t.Fatalf("question buttons while questionAnswering = submit:%v cancel:%v, want both true", h.pageHit(submitLabel).Disabled, h.pageHit(cancelLabel).Disabled)
	}
	h.sendClick(center(h.pageHit(submitLabel).Bounds))
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("agents.respondQuestion calls while busy = %d, want 1", got)
	}

	agentKernel.gate.Store(nil)
	gate.Release()
	h.settle()
	if conversation.questionAnswering != "" {
		t.Fatalf("questionAnswering stayed %q after error", conversation.questionAnswering)
	}
	scopeHit = h.pageHit("Scope")
	if scopeHit.Disabled {
		t.Fatal("agent question answer remained disabled after submit finished")
	}
	h.sendClick(center(scopeHit.Bounds))
	if err := h.driver.Type(" retry"); err != nil {
		t.Fatalf("typing agent answer after recovery: %v", err)
	}
	h.settle()
	if got := answerText(); got != "include tests now retry" {
		t.Fatalf("question draft after recovery = %q, want %q", got, "include tests now retry")
	}
}

// resumeHarness is a window whose Core refuses to start the one session its agent recorded with
// failure, after gating the start.
func resumeHarness(t testing.TB, options windowOptions, failure error) (*harness, *gatedCore, agents.CatalogAgent) {
	t.Helper()
	kernel := &gatedCore{Core: &agentstest.Core{Answers: agentstest.ResumeAnswers()}, command: "agents.start", failure: failure}
	options.core = kernel
	h := newHarness(t, options)
	h.open(t.TempDir())
	agent := sampleAgentConversation().agent
	agent.Modes, agent.ReadsSessions, agent.MayReadSessions = []string{"native"}, true, true
	h.window.tool = foundTool
	h.app.agentsView.pumping = true
	h.app.agentsView.catalog = []agents.CatalogAgent{agent}
	h.app.agentsView.configured = true
	return h, kernel, agent
}

func openRecordViewer(h *harness, agent agents.CatalogAgent) *agentRecord {
	record := h.app.recordViewer(&agentRecord{
		agent:     agent.Key(),
		pluginID:  agent.PluginID,
		agentID:   agent.AgentID,
		sessionID: "recorded-1",
		title:     "Earlier work",
		cwd:       h.app.project().Root,
	})
	h.app.agentsView.history.record = record
	h.app.agentsView.tab = agentsTabHistory
	return record
}

func openDormantConversation(h *harness, agent agents.CatalogAgent) *Conversation {
	conversation := sampleAgentConversation()
	conversation.agent = agent
	conversation.transcript.AgentSessionID = "recorded-1"
	conversation.transcript.Exit = &agents.Exit{Reason: "exited"}
	h.app.agentsView.conversations = []*Conversation{conversation}
	h.app.agentsView.tab = agentsTabChat
	return conversation
}

// TestAgentRecordComposerReadOnlyRejectsInputWhileContinuing verifies that the History session
// viewer's prompt TextArea stays read-only and rejects edits across both warm-and-continue and
// direct-continue start transitions, blocks duplicate starts, and recovers when agents.start fails.
func TestAgentRecordComposerReadOnlyRejectsInputWhileContinuing(t *testing.T) {
	h, agentKernel, agent := resumeHarness(t, windowOptions{}, errors.New("record resume blocked"))
	record := openRecordViewer(h, agent)
	h.window.setToolOpen(true)
	h.settle()

	lang := h.window.lang
	promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
	sendLabel := i18n.Shared(lang, "desktop.agents.send")
	attachLabel := i18n.Shared(lang, "desktop.agents.attach")
	openInEditorLabel := i18n.Shared(lang, "desktop.agents.openInEditor")
	continuingText := i18n.Shared(lang, "desktop.agents.record.continuing")

	promptHit := h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit while idle = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}

	// Path 1: focusing the record prompt triggers background warmRecord; submitting while warming
	// marks record.continuing=true and makes the focused TextArea ReadOnly without starting a second session.
	warmGate := newGate(t)
	agentKernel.gate.Store(warmGate)
	h.sendClick(center(promptHit.Bounds))
	warmGate.AwaitStarted(t, "agents.start warm")
	h.paint()
	if !record.warming || record.continuing {
		t.Fatalf("record state while warming = warming:%v continuing:%v, want warming=true continuing=false", record.warming, record.continuing)
	}
	if err := h.driver.Type("Continue work"); err != nil {
		t.Fatalf("typing into record prompt while warming: %v", err)
	}
	h.paint()
	if got := record.conversation.prompt; got != "Continue work" {
		t.Fatalf("record prompt before continuing = %q, want %q", got, "Continue work")
	}
	priorFocusID := h.driver.Snapshot().Focused
	if priorFocusID != h.pageHit(promptLabel).ID {
		t.Fatalf("focused ID = %v, want record prompt %v", priorFocusID, h.pageHit(promptLabel).ID)
	}
	if h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button disabled before continue with non-empty prompt", sendLabel)
	}

	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("submitting record prompt via Primary+Enter while warming: %v", err)
	}
	h.paint()
	if !record.continuing {
		t.Fatal("record did not enter continuing state while warming")
	}
	refusesEdits(t, h, promptLabel, priorFocusID, true, func() string { return record.conversation.prompt }, "Continue work")
	if !h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while continuing, want true", sendLabel)
	}
	if !h.pageHit(openInEditorLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while continuing, want true", openInEditorLabel)
	}
	if _, ok := h.findPageHit(attachLabel); ok {
		t.Fatalf("%q button remained visible while continuing", attachLabel)
	}
	if !h.shows(continuingText) {
		t.Fatalf("missing continuing status text %q", continuingText)
	}
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("re-entering Primary+Enter while continuing: %v", err)
	}
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	if got := warmGate.calls.Load(); got != 1 {
		t.Fatalf("agents.start calls while warm+continuing = %d, want 1", got)
	}

	agentKernel.gate.Store(nil)
	warmGate.Release()
	h.settleUntil("record warm+continue failure recovery", func() bool {
		return !record.continuing && !record.warming && len(h.app.agentsView.starts) == 0
	})
	h.paint()
	if got := record.conversation.prompt; got != "Continue work" {
		t.Fatalf("record prompt lost after start failure: got %q, want %q", got, "Continue work")
	}
	promptHit = h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit after warm+continue failure = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}
	if h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button stayed disabled after failure recovery", sendLabel)
	}
	h.sendClick(center(promptHit.Bounds))
	n := len([]rune(record.conversation.prompt))
	if err := h.driver.SelectText(n, n); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type(" retry"); err != nil {
		t.Fatalf("typing into record prompt after warm+continue failure: %v", err)
	}
	h.paint()
	if got := record.conversation.prompt; got != "Continue work retry" {
		t.Fatalf("record prompt after recovery edit = %q, want %q", got, "Continue work retry")
	}

	// Path 2: once warmed, clicking Send starts agents.start directly via continueRecord ->
	// resumeSessionWith (which flips to the Chat tab), and navigating back to History shows the
	// viewer's prompt locked ReadOnly until the start finishes.
	historyLabel := i18n.Shared(lang, "desktop.agents.history")
	h.app.agentsView.history.refreshedAt = h.app.now()
	directGate := newGate(t)
	agentKernel.gate.Store(directGate)
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	directGate.AwaitStarted(t, "agents.start direct continue")
	h.paint()
	if h.app.agentsView.tab != agentsTabChat {
		t.Fatalf("tab during direct continue = %v, want agentsTabChat", h.app.agentsView.tab)
	}
	h.sendClick(center(h.pageHit(historyLabel).Bounds))
	h.paint()
	if h.app.agentsView.tab != agentsTabHistory {
		t.Fatalf("tab after clicking History during direct continue = %v, want agentsTabHistory", h.app.agentsView.tab)
	}
	if !record.continuing || record.warming {
		t.Fatalf("record state during direct continue = continuing:%v warming:%v, want continuing=true warming=false", record.continuing, record.warming)
	}
	refusesEdits(t, h, promptLabel, gfx.ID{}, true, func() string { return record.conversation.prompt }, "Continue work retry")
	if !h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button hit disabled = false during direct continue, want true", sendLabel)
	}
	if !h.pageHit(openInEditorLabel).Disabled {
		t.Fatalf("%q button hit disabled = false during direct continue, want true", openInEditorLabel)
	}
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("Primary+Enter during direct continue: %v", err)
	}
	if got := directGate.calls.Load(); got != 1 {
		t.Fatalf("agents.start calls during direct continue = %d, want 1", got)
	}

	agentKernel.gate.Store(nil)
	directGate.Release()
	h.settleUntil("record direct continue failure recovery", func() bool {
		return !record.continuing && len(h.app.agentsView.starts) == 0
	})
	h.paint()
	promptHit = h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit after direct continue failure = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}
	h.sendClick(center(promptHit.Bounds))
	n = len([]rune(record.conversation.prompt))
	if err := h.driver.SelectText(n, n); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type(" done"); err != nil {
		t.Fatalf("typing into record prompt after direct continue failure: %v", err)
	}
	h.paint()
	if got := record.conversation.prompt; got != "Continue work retry done" {
		t.Fatalf("record prompt after direct continue recovery = %q, want %q", got, "Continue work retry done")
	}
}

// TestAgentDormantConversationReadOnlyRejectsInputWhileContinuing verifies that the dormant
// conversation prompt TextArea in agentDormantPromptCard becomes ReadOnly and preserves focus
// while rejecting edits during resume, blocks duplicate starts, and recovers on failure.
func TestAgentDormantConversationReadOnlyRejectsInputWhileContinuing(t *testing.T) {
	h, agentKernel, agent := resumeHarness(t, windowOptions{}, errors.New("dormant resume blocked"))
	conversation := openDormantConversation(h, agent)
	h.window.setToolOpen(true)
	h.settle()

	if conversation.transcript.Live() || !h.app.canContinueDormant(conversation) {
		t.Fatalf("conversation dormant precondition failed: live=%v canContinue=%v", conversation.transcript.Live(), h.app.canContinueDormant(conversation))
	}

	lang := h.window.lang
	promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
	sendLabel := i18n.Shared(lang, "desktop.agents.send")
	attachLabel := i18n.Shared(lang, "desktop.agents.attach")
	continuingText := i18n.Shared(lang, "desktop.agents.record.continuing")

	promptHit := h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit while idle = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}
	h.sendClick(center(promptHit.Bounds))
	if err := h.driver.Type("Follow up"); err != nil {
		t.Fatalf("typing into dormant prompt while idle: %v", err)
	}
	h.settle()
	if got := conversation.prompt; got != "Follow up" {
		t.Fatalf("dormant prompt before continuing = %q, want %q", got, "Follow up")
	}
	priorFocusID := h.driver.Snapshot().Focused
	if priorFocusID != h.pageHit(promptLabel).ID {
		t.Fatalf("focused ID = %v, want dormant prompt %v", priorFocusID, h.pageHit(promptLabel).ID)
	}
	if h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button disabled before continue with non-empty prompt", sendLabel)
	}

	startGate := newGate(t)
	agentKernel.gate.Store(startGate)
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("submitting dormant prompt via Primary+Enter: %v", err)
	}
	startGate.AwaitStarted(t, "agents.start dormant")
	h.paint()
	if !conversation.continuing {
		t.Fatal("dormant conversation did not enter continuing state")
	}
	refusesEdits(t, h, promptLabel, priorFocusID, true, func() string { return conversation.prompt }, "Follow up")
	if !h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while continuing, want true", sendLabel)
	}
	if _, ok := h.findPageHit(attachLabel); ok {
		t.Fatalf("%q button remained visible while continuing", attachLabel)
	}
	if !h.shows(continuingText) {
		t.Fatalf("missing continuing status text %q", continuingText)
	}
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("re-entering Primary+Enter while continuing: %v", err)
	}
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	if got := startGate.calls.Load(); got != 1 {
		t.Fatalf("agents.start calls while continuing = %d, want 1", got)
	}

	agentKernel.gate.Store(nil)
	startGate.Release()
	h.settleUntil("dormant resume failure recovery", func() bool {
		return !conversation.continuing && len(h.app.agentsView.starts) == 0
	})
	h.paint()
	if got := conversation.prompt; got != "Follow up" {
		t.Fatalf("dormant prompt lost after start failure: got %q, want %q", got, "Follow up")
	}
	promptHit = h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit after failure = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}
	if h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button stayed disabled after failure recovery", sendLabel)
	}
	h.sendClick(center(promptHit.Bounds))
	n := len([]rune(conversation.prompt))
	if err := h.driver.SelectText(n, n); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type(" again"); err != nil {
		t.Fatalf("typing into dormant prompt after failure recovery: %v", err)
	}
	h.settle()
	if got := conversation.prompt; got != "Follow up again" {
		t.Fatalf("dormant prompt after recovery edit = %q, want %q", got, "Follow up again")
	}
}
