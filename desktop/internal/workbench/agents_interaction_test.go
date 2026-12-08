package workbench

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestAgentInteractionSharedFixturePreservesDraftAndQueue(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("agents/turn-interaction-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		InitialPrompt string `json:"initialPrompt"`
		Phases        []struct {
			Events      []agents.Event `json:"events"`
			Interaction agents.Event   `json:"interaction"`
		} `json:"phases"`
		ExpectedPrompts []string `json:"expectedPrompts"`
		ExpectedDraft   string   `json:"expectedDraft"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	conversation := sampleAgentConversation()
	fixturePrompt(conversation.transcript, fixture.InitialPrompt)
	fixtureAccepted(conversation.transcript, 1)
	state := &agentsState{conversations: []*agentConversation{conversation}}
	var sequence uint64
	for _, phase := range fixture.Phases {
		var events []agents.SessionEvent
		for _, event := range append(phase.Events, phase.Interaction) {
			sequence++
			events = append(events, agents.SessionEvent{Sequence: sequence, Session: conversation.transcript.Session, Event: event})
		}
		batch := agents.EventBatch{Next: sequence, Events: events}
		fixtureBatch(state, batch, time.Time{})
		fixtureBatch(state, batch, time.Time{})
		if !reflect.DeepEqual(conversation.transcript.Interaction, &phase.Interaction.InteractionState) {
			t.Fatalf("interaction projection differs from Core: %#v", conversation.transcript.Interaction)
		}
	}
	var prompts []string
	for _, entry := range conversation.transcript.Entries {
		if entry.Kind == agents.EntryUser {
			prompts = append(prompts, entry.Text)
		}
	}
	if !reflect.DeepEqual(prompts, fixture.ExpectedPrompts) || conversation.prompt != fixture.ExpectedDraft {
		t.Fatalf("prompts = %q, draft = %q", prompts, conversation.prompt)
	}
	if len(conversation.transcript.Interaction.Queue) != 1 || !conversation.transcript.Interaction.Paused {
		t.Fatal("stopping must preserve the remaining queued prompt")
	}
}

func TestAgentInteractionSendsSteeringAndQueueWithoutStartingAnotherTurn(t *testing.T) {
	conversation := sampleAgentConversation()
	fixtureEvent(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{ActiveTurn: 4, CanSteer: true, CanQueue: true, CanStop: true}})
	conversation.prompt = "also check rounding"
	h, kernel := showAgentConversationWith(t, conversation)
	h.click(center(h.pageHit("Send now").Bounds))
	h.settleChain()
	sent := kernel.sent("agents.prompt")
	var payload map[string]any
	if len(sent) != 1 || json.Unmarshal(sent[0], &payload) != nil || payload["mode"] != "steer" || payload["expectedTurn"] != float64(4) {
		t.Fatalf("steer request = %s", sent)
	}
	if conversation.prompt != "" || len(conversation.transcript.Entries) != 0 {
		t.Fatal("steering must wait for CLI confirmation before appearing in the transcript")
	}
	conversation.prompt = "then check refunds"
	h.redraw()
	h.click(center(h.pageHit("Queue next").Bounds))
	h.settleChain()
	sent = kernel.sent("agents.prompt")
	if len(sent) != 2 || json.Unmarshal(sent[1], &payload) != nil || payload["mode"] != "queue" {
		t.Fatalf("queue request = %s", sent)
	}
	// Sending another input must not disable stopping the current turn.
	conversation.busy = true
	h.app.cancelTurn(h.app.project, conversation)
	h.settleChain()
	if kernel.count("agents.cancel") != 1 {
		t.Fatal("stop was blocked by an input in flight")
	}
}

func TestApplyAgentBatchRestoresRejectedInputOnceAndKeepsNewDraft(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.prompt = "new draft"
	conversation.attachments = []string{"/work/new.txt"}
	conversation.questionDraft("q1", "one").Text = "keep this answer"
	v := &agentsState{conversations: []*agentConversation{conversation}}
	batch := agents.EventBatch{Next: 2, Events: []agents.SessionEvent{
		{Sequence: 1, Session: "agent-1", Event: agents.Event{Kind: "inputResolved", Content: &agents.QueuedInput{Text: "refused input", Attachments: []agents.InputAttachment{{Path: "/work/old.txt"}}}}},
		{Sequence: 2, Session: "agent-1", Event: agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{CanPrompt: true}}},
	}}
	fixtureBatch(v, batch, time.Time{})
	fixtureBatch(v, batch, time.Time{})
	if conversation.prompt != "refused input\n\nnew draft" || len(conversation.attachments) != 2 {
		t.Fatalf("restored draft = %q, %v", conversation.prompt, conversation.attachments)
	}
	if len(conversation.questionDrafts) != 0 {
		t.Fatal("expired question draft was retained")
	}
}

func TestAgentInteractionQuestionAndQueueActionsPreserveAnswerDraft(t *testing.T) {
	conversation := sampleAgentConversation()
	request := agents.QuestionRequest{Turn: 1, Request: "q1", Questions: []agents.Question{{ID: "one", Title: "Scope", Text: "Which scope?", AllowText: true, Options: []agents.QuestionOption{{ID: "a", Label: "Current file"}, {ID: "b", Label: "Workspace"}}}}}
	fixtureEvent(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{ActiveTurn: 1, CanStop: true, Questions: []agents.QuestionRequest{request}, Queue: []agents.QueuedInput{{ID: "input-1", Text: "next task"}}, Paused: true}})
	h, kernel := showAgentConversationWith(t, conversation)
	h.click(center(h.pageHit("Workspace").Bounds))
	conversation.questionDraft("q1", "one").Text = "include tests"
	h.click(center(h.pageHit("Submit answer").Bounds))
	h.settleChain()
	var answer struct {
		Request string                  `json:"request"`
		Answers []agents.QuestionAnswer `json:"answers"`
	}
	sent := kernel.sent("agents.respondQuestion")
	if len(sent) != 1 || json.Unmarshal(sent[0], &answer) != nil || answer.Request != "q1" || len(answer.Answers) != 1 || len(answer.Answers[0].Options) != 1 || answer.Answers[0].Options[0] != "b" || answer.Answers[0].Text != "include tests" {
		t.Fatalf("question answer = %s", sent)
	}
	if conversation.questionDraft("q1", "one").Text != "include tests" {
		t.Fatal("the draft disappeared before delivery confirmation")
	}
	h.click(center(h.pageHit("Resume queue").Bounds))
	h.settleChain()
	h.click(center(h.pageHit("Remove").Bounds))
	h.settleChain()
	if kernel.count("agents.updateQueue") != 2 {
		t.Fatalf("queue updates = %s", kernel.sent("agents.updateQueue"))
	}
}

func TestApplyAgentBatchRecoversEvictedInputAfterTheCursorOnce(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.seen = 20
	conversation.prompt = "new draft"
	v := &agentsState{cursor: 20, conversations: []*agentConversation{conversation}}
	var batch agents.EventBatch
	if err := json.Unmarshal([]byte(`{"events":[],"next":20,"missed":true,"recoveries":[{"sequence":10,"session":"agent-1","event":{"kind":"inputResolved","input":"input-1","accepted":false,"content":{"id":"input-1","text":"rejected input","attachments":[]}}}]}`), &batch); err != nil {
		t.Fatal(err)
	}
	fixtureBatch(v, batch, time.Time{})
	fixtureBatch(v, batch, time.Time{})
	if conversation.prompt != "rejected input\n\nnew draft" {
		t.Fatalf("recovered draft = %q", conversation.prompt)
	}
	if !conversation.transcript.Missed || conversation.seen != 20 || v.cursor != 20 || !reflect.DeepEqual(v.recoveryAcks, []uint64{10}) {
		t.Fatal("recovery must not rewind the output cursor")
	}
}

func TestAgentInteractionExitedSessionKeepsRecoveredDraftAccessible(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.prompt = "new draft"
	v := &agentsState{conversations: []*agentConversation{conversation}}
	fixtureBatch(v, agents.EventBatch{Next: 2, Events: []agents.SessionEvent{
		{Sequence: 1, Session: "agent-1", Event: agents.Event{Kind: "inputResolved", Content: &agents.QueuedInput{Text: "Only update test files", Attachments: []agents.InputAttachment{{Path: "/work/tests.txt"}}}}},
		{Sequence: 2, Session: "agent-1", Event: agents.Event{Kind: "exited", Reason: "exited"}},
	}}, time.Time{})
	h, kernel := showAgentConversationWith(t, conversation)
	h.await("recovered attachment link", func() bool { _, ok := h.findPageHit("@tests.txt"); return ok })
	h.clickNamed("Copy draft")
	h.settleChain()
	if got, want := h.driver.Clipboard(), "Only update test files\n\nnew draft @tests.txt \n\n/work/tests.txt"; got != want {
		t.Fatalf("recovered draft on clipboard = %q, want %q", got, want)
	}
	if _, ok := h.findPageHit("@tests.txt"); !ok {
		t.Fatal("the recovered attachment is hidden")
	}
	if conversation.canSendPrompt() || kernel.count("agents.prompt") != 0 {
		t.Fatal("an ended session must not send the recovered draft")
	}
}
