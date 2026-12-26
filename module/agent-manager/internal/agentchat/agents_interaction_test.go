package agentchat

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/gfx"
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
	agentstest.Prompt(conversation.transcript, fixture.InitialPrompt)
	agentstest.Accept(conversation.transcript, 1)
	state := &agentsState{conversations: []*Conversation{conversation}}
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

// During a turn the button beside Stop queues the draft, and a queued input's Send now adds it to
// the turn in progress, bound to that turn; neither starts another turn or blocks stopping.
func TestAgentInteractionSendsSteeringAndQueueWithoutStartingAnotherTurn(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{
		ActiveTurn: 4, CanSteer: true, CanQueue: true, CanStop: true, Queue: []agents.QueuedInput{{ID: "input-1", Text: "also check rounding"}},
	}})
	conversation.prompt = "then check refunds"
	h, kernel := showAgentConversationWith(t, conversation)
	if _, ok := h.findPageHit("Queue next"); ok {
		t.Fatal("the composer still shows the old queue pill")
	}
	h.clickNamed("Add to queue")
	h.settleChain()
	sent := kernel.Sent("agents.prompt")
	var payload map[string]any
	if len(sent) != 1 || json.Unmarshal(sent[0], &payload) != nil || payload["mode"] != "queue" {
		t.Fatalf("queue request = %s", sent)
	}
	if len(conversation.transcript.Entries) != 0 {
		t.Fatal("a queued input must not start another turn")
	}

	h.clickNamed("Send now")
	h.settleChain()
	var update struct {
		Session      string `json:"session"`
		Steer        string `json:"steer"`
		ExpectedTurn uint64 `json:"expectedTurn"`
		Resume       bool   `json:"resume"`
	}
	sent = kernel.Sent("agents.updateQueue")
	if len(sent) != 1 || json.Unmarshal(sent[0], &update) != nil || update.Steer != "input-1" || update.ExpectedTurn != 4 || update.Resume {
		t.Fatalf("send now = %s, want input-1 added to turn 4", sent)
	}
	if len(conversation.transcript.Entries) != 0 {
		t.Fatal("steering must wait for CLI confirmation before appearing in the transcript")
	}
	// Sending another input must not disable stopping the current turn.
	conversation.busy = true
	h.app.cancelTurn(h.app.project(), conversation)
	h.settleChain()
	if kernel.Count("agents.cancel") != 1 {
		t.Fatal("stop was blocked by an input in flight")
	}
}

// A queue paused between turns sends a queued input now by moving it to the front and resuming;
// an agent that takes no input during a turn keeps Send now off while the turn runs.
func TestAgentQueueSendNowBetweenTurnsMovesAndResumes(t *testing.T) {
	conversation := sampleAgentConversation()
	queue := []agents.QueuedInput{{ID: "input-1", Text: "first task"}, {ID: "input-2", Text: "second task"}}
	agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{
		CanPrompt: true, CanQueue: true, Queue: queue, Paused: true,
	}})
	h, kernel := showAgentConversationWith(t, conversation)
	h.click(queuedRowControl(t, h, "second task", "Send now"))
	h.settleChain()
	var update struct {
		Move *struct {
			Input string `json:"input"`
			To    int    `json:"to"`
		} `json:"move"`
		Steer  string `json:"steer"`
		Resume bool   `json:"resume"`
	}
	sent := kernel.Sent("agents.updateQueue")
	if len(sent) != 1 || json.Unmarshal(sent[0], &update) != nil || update.Move == nil || update.Move.Input != "input-2" || update.Move.To != 0 || !update.Resume || update.Steer != "" {
		t.Fatalf("send now between turns = %s, want input-2 moved first and the queue resumed", sent)
	}

	if update, _, ok := agentQueueSendNow(h.window.lang, &agents.InteractionState{ActiveTurn: 2, CanQueue: true, Queue: queue}, "input-1"); ok || update != (agents.QueueUpdate{}) {
		t.Fatalf("send now without steering during a turn = %+v, want it off", update)
	}
}

// queuedRowControl is the middle of the control named label on the queued row that shows text.
func queuedRowControl(t *testing.T, h *harness, text, label string) gfx.Point {
	t.Helper()
	row := center(h.shownText(text))
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel && hit.Bounds.Y <= row.Y && row.Y <= hit.Bounds.Bottom() {
			return center(hit.Bounds)
		}
	}
	t.Fatalf("the queued row %q has no %q", text, label)
	return gfx.Point{}
}

// Edit takes a queued input out of the queue and puts its words back in the prompt field after
// what the user is typing; the trash button removes one without touching the draft.
func TestAgentQueueEditRestoresTheInputAndRemoveDropsIt(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{
		ActiveTurn: 2, CanQueue: true, CanStop: true, Queue: []agents.QueuedInput{{ID: "input-1", Text: "rename the helper"}, {ID: "input-2", Text: "add a test"}},
	}})
	conversation.prompt = "draft"
	h, kernel := showAgentConversationWith(t, conversation)
	h.click(queuedRowControl(t, h, "rename the helper", "Edit"))
	h.settleChain()
	var update struct {
		Remove string `json:"remove"`
	}
	sent := kernel.Sent("agents.updateQueue")
	if len(sent) != 1 || json.Unmarshal(sent[0], &update) != nil || update.Remove != "input-1" {
		t.Fatalf("edit = %s, want input-1 taken out", sent)
	}
	if conversation.prompt != "rename the helper\n\ndraft" {
		t.Fatalf("prompt after edit = %q, want the queued words before the draft", conversation.prompt)
	}

	h.click(queuedRowControl(t, h, "rename the helper", "Remove"))
	h.settleChain()
	sent = kernel.Sent("agents.updateQueue")
	if len(sent) != 2 || json.Unmarshal(sent[1], &update) != nil || update.Remove != "input-1" {
		t.Fatalf("remove = %s", sent)
	}
	if conversation.prompt != "rename the helper\n\ndraft" {
		t.Fatal("remove changed the draft")
	}
}

// Alt+Down moves the queued input the keys are on one place later, which Core gets as the place
// it takes once out of the queue; the header folds the rows away.
func TestAgentQueueReordersFromTheKeyboardAndFolds(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{
		ActiveTurn: 2, CanQueue: true, CanStop: true, Queue: []agents.QueuedInput{{ID: "input-1", Text: "first task"}, {ID: "input-2", Text: "second task"}, {ID: "input-3", Text: "third task"}},
	}})
	h, kernel := showAgentConversationWith(t, conversation)
	first := h.shownText("first task")
	h.click(gfx.Point{X: first.X + 2, Y: first.Y + first.Height/2})
	h.settleChain()
	if err := h.driver.Key(gfx.KeyDown, gfx.ModifierAlt); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	var update struct {
		Move *struct {
			Input string `json:"input"`
			To    int    `json:"to"`
		} `json:"move"`
	}
	sent := kernel.Sent("agents.updateQueue")
	if len(sent) != 1 || json.Unmarshal(sent[0], &update) != nil || update.Move == nil || update.Move.Input != "input-1" || update.Move.To != 1 {
		t.Fatalf("Alt+Down = %s, want input-1 moved to 1", sent)
	}

	h.clickNamed("Collapse")
	h.settle()
	if h.shows("second task") {
		t.Fatal("a folded queue still shows its rows")
	}
	h.clickNamed("Expand")
	h.settle()
	if !h.shows("second task") {
		t.Fatal("an unfolded queue does not show its rows")
	}
}

func TestApplyAgentBatchRestoresRejectedInputOnceAndKeepsNewDraft(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.prompt = "new draft"
	conversation.attachments = []string{"/work/new.txt"}
	conversation.questionDraft("q1", "one").Text = "keep this answer"
	v := &agentsState{conversations: []*Conversation{conversation}}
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
	agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{ActiveTurn: 1, CanStop: true, Questions: []agents.QuestionRequest{request}, Queue: []agents.QueuedInput{{ID: "input-1", Text: "next task"}}, Paused: true}})
	h, kernel := showAgentConversationWith(t, conversation)
	h.click(center(h.pageHit("Workspace").Bounds))
	conversation.questionDraft("q1", "one").Text = "include tests"
	h.click(center(h.pageHit("✓ Submit answer").Bounds))
	h.settleChain()
	var answer struct {
		Request string                  `json:"request"`
		Answers []agents.QuestionAnswer `json:"answers"`
	}
	sent := kernel.Sent("agents.respondQuestion")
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
	if kernel.Count("agents.updateQueue") != 2 {
		t.Fatalf("queue updates = %s", kernel.Sent("agents.updateQueue"))
	}
}

func TestApplyAgentBatchRecoversEvictedInputAfterTheCursorOnce(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.seen = 20
	conversation.prompt = "new draft"
	v := &agentsState{cursor: 20, conversations: []*Conversation{conversation}}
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
	v := &agentsState{conversations: []*Conversation{conversation}}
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
	if conversation.canSendPrompt() || kernel.Count("agents.prompt") != 0 {
		t.Fatal("an ended session must not send the recovered draft")
	}
}

// Multiple AllowText questions, duplicate external option/question IDs, and tilde-prefixed IDs
// must each have isolated, unique Viva identities so neither release nor dev builds panic.
func TestAgentQuestionsAllowMultipleTextAnswersAndDuplicateOptionIDs(t *testing.T) {
	conversation := sampleAgentConversation()
	request := agents.QuestionRequest{
		Turn:    1,
		Request: "~req-1",
		Questions: []agents.Question{
			{ID: "~q1", Title: "", AllowText: true},
			{
				ID:        "q2",
				Title:     "Target scope",
				AllowText: true,
				Options: []agents.QuestionOption{
					{ID: "same", Label: "First option"},
					{ID: "same", Label: "Second option"},
				},
			},
			{
				ID:        "q2",
				AllowText: true,
			},
		},
	}
	agentstest.Event(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 1,
			CanStop:    true,
			Questions:  []agents.QuestionRequest{request},
		},
	})
	h, _ := showAgentConversationWith(t, conversation)
	if !h.shows("First option") || !h.shows("Second option") {
		t.Fatal("multi-question form with duplicate option IDs did not render both options")
	}
	// Count distinct TextArea hits rendered across all three AllowText questions.
	textAreas := 0
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleTextField && (hit.Label == "" || hit.Label == "Target scope") && !hit.IsLabel {
			textAreas++
		}
	}
	if textAreas < 2 {
		t.Fatalf("expected multiple AllowText areas with distinct keys, got %d", textAreas)
	}
}
