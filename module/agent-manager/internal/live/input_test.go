package live

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func sharedFixture(t *testing.T, name string, to any) {
	t.Helper()
	data, err := os.ReadFile(contractfixture.CoreFixture("agents/" + name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, to); err != nil {
		t.Fatal(err)
	}
}

// The windows test how they show the same session.
func TestTheSharedInteraction(t *testing.T) {
	f := newFixture(t)
	var shared struct {
		Phases []struct {
			Actions []struct {
				Command string
				Payload object
				Report  []object
			}
			Events      []agents.Event
			Interaction agents.InteractionState
		}
		ExpectedPrompts []string
	}
	sharedFixture(t, "turn-interaction-v1.json", &shared)
	id := f.start()
	// The fixture counts every prompt; here only one that waits has a name.
	names := map[string]string{"input-2": "input-1", "input-3": "input-2", "input-4": "input-3"}
	var after uint64
	for _, phase := range shared.Phases {
		for _, action := range phase.Actions {
			if action.Command == "" {
				for _, event := range action.Report {
					if name, ok := event["input"].(string); ok {
						event["input"] = names[name]
					}
				}
				f.reports(id, action.Report...)
				continue
			}
			action.Payload["session"] = id
			f.ok(f.Execute(t.Context(), action.Command, action.Payload, nil))
		}
		want := phase.Interaction
		for i := range want.Queue {
			want.Queue[i].ID = names[want.Queue[i].ID]
		}
		got := f.state(id)
		got.Questions, got.Answering = append([]agents.QuestionRequest{}, got.Questions...), append([]string{}, got.Answering...)
		for i := range got.Queue {
			got.Queue[i].Attachments = append([]agents.InputAttachment{}, got.Queue[i].Attachments...)
		}
		f.equal(got, want)

		batch, err := f.client.WaitEvents(t.Context(), after, 0, 0, nil, nil)
		f.ok(err)
		after = batch.Next
		said := func(event agents.Event) string {
			text := event.Kind + " " + strconv.FormatUint(event.Turn, 10) + event.Reason + event.Request + strconv.FormatBool(event.Accepted)
			if event.Content != nil {
				text += event.Content.Text
			}
			return text
		}
		acted := []string{"turnStarted", "turnEnded", "inputResolved", "questionAnswered"}
		var happened, expected []string
		for _, entry := range batch.Events {
			if slices.Contains(acted, entry.Event.Kind) {
				happened = append(happened, said(entry.Event))
			}
		}
		for _, event := range phase.Events {
			if slices.Contains(acted, event.Kind) {
				expected = append(expected, said(event))
			}
		}
		f.equal(happened, expected)
	}
	f.equal(f.texts(id), shared.ExpectedPrompts)
}

func TestTheQueue(t *testing.T) {
	f := newFixture(t)
	id := f.start()
	f.prompt(id, "first", "send", 0)
	for _, text := range []string{"a", "b", "c"} {
		f.prompt(id, text, "queue", 0)
	}
	order := func() (texts string) {
		for _, waiting := range f.state(id).Queue {
			texts += waiting.Text
		}
		return texts
	}
	named := func(text string) string {
		queue := f.state(id).Queue
		return queue[slices.IndexFunc(queue, func(waiting agents.QueuedInput) bool { return waiting.Text == text })].ID
	}
	update := func(change agents.QueueUpdate) error { return f.client.UpdateQueue(t.Context(), id, change) }
	a, b, c := named("a"), named("b"), named("c")
	f.ok(update(agents.QueueUpdate{Move: c}))
	f.ok(update(agents.QueueUpdate{Move: a, To: 99}))
	if order() != "cba" {
		t.Fatal(order())
	}
	f.refused(update(agents.QueueUpdate{Move: "input-404"}), "agents.inputNotQueued")
	f.refused(update(agents.QueueUpdate{Remove: a, Move: b}), "agents.invalidQueueUpdate")
	f.refused(update(agents.QueueUpdate{Steer: b, ExpectedTurn: 1, Resume: true}), "agents.invalidQueueUpdate")
	f.refused(update(agents.QueueUpdate{Steer: b, ExpectedTurn: 1}), "agents.steeringUnavailable")
	f.reports(id, can(true, false))
	f.refused(update(agents.QueueUpdate{Steer: b, ExpectedTurn: 2}), "agents.turnChanged")
	f.ok(update(agents.QueueUpdate{Steer: b, ExpectedTurn: 1}))
	read[prompted](f, "didPrompt")
	if sent := read[prompted](f, "didPrompt"); sent.Mode != "steer" || sent.Turn != 1 || sent.Input != b || sent.Text != "b" {
		t.Fatalf("sent %+v", sent)
	}
	if state := f.state(id); state.Steering == nil || state.Steering.ID != b || state.CanSteer || order() != "ca" {
		t.Fatalf("state = %+v", state)
	}
	f.refused(update(agents.QueueUpdate{Steer: a, ExpectedTurn: 1}), "agents.steeringUnavailable")
	// The end of a turn sends the next input.
	f.reports(id, object{"kind": "inputResolved", "turn": 1, "input": b, "accepted": true}, ended(1, "completed"))
	if sent := read[prompted](f, "didPrompt"); sent.Turn != 2 || sent.Text != "c" || sent.Mode != "" {
		t.Fatalf("sent %+v", sent)
	}
	// Stopping keeps the queue, also when the turn completes all the same.
	_, err := f.client.Cancel(t.Context(), id)
	f.ok(err)
	_, err = f.client.Cancel(t.Context(), id)
	f.ok(err)
	f.equal(read[object](f, "didCancel"), object{"session": id, "turn": 2})
	f.refused(update(agents.QueueUpdate{Resume: true}), "agents.turnStopping")
	f.reports(id, ended(2, "completed"))
	if state := f.state(id); !state.Paused || state.Stopping || order() != "a" || f.plugin.Told(told+"didPrompt")+f.plugin.Told(told+"didCancel") != 0 {
		t.Fatalf("state = %+v", state)
	}
	_, err = f.client.Cancel(t.Context(), id)
	f.refused(err, "agents.noTurnInProgress")
	f.ok(update(agents.QueueUpdate{Remove: a}))
	f.prompt(id, "d", "queue", 0)
	f.ok(update(agents.QueueUpdate{Resume: true}))
	if sent := read[prompted](f, "didPrompt"); sent.Turn != 3 || sent.Text != "d" {
		t.Fatalf("sent %+v", sent)
	}
	for range maxQueued {
		f.prompt(id, "more", "queue", 0)
	}
	_, err = f.client.Input(t.Context(), id, "one too many", nil, "queue", 0)
	f.refused(err, "agents.queueFull")
	f.equal(f.texts(id), list{"first", "b", "c", "d"})
}

// What the user gave a turn in progress comes back when the agent does not take it, until a window has it.
func TestSteeringIsGivenBack(t *testing.T) {
	for name, act := range map[string]struct {
		code string
		do   func(f *fixture, id, input string)
	}{
		"refused": {"internal_error", func(f *fixture, id, input string) {
			f.reports(id, object{"kind": "inputResolved", "turn": 1, "input": input, "accepted": false, "code": "internal_error", "message": "private"})
		}},
		"unanswered": {"", func(f *fixture, id, _ string) { f.reports(id, ended(1, "failed")) }},
		"stopped": {"cancelled", func(f *fixture, id, _ string) {
			_, err := f.client.Cancel(f.Context(), id)
			f.ok(err)
			f.reports(id, ended(1, "completed"))
		}},
		"closed": {"cancelled", func(f *fixture, id, _ string) { f.ok(f.client.Close(f.Context(), id)) }},
		"exited": {"", func(f *fixture, id, _ string) {
			f.say(id, "exit 1")
			f.exited(id)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			id := f.start()
			f.prompt(id, "first", "send", 0)
			_, err := f.client.Input(t.Context(), id, "keep this", nil, "steer", 1)
			f.refused(err, "agents.steeringUnavailable")
			f.reports(id, can(true, false))
			_, err = f.client.Input(t.Context(), id, "keep this", nil, "steer", 2)
			f.refused(err, "agents.turnChanged")
			f.prompt(id, "keep this", "steer", 1)
			input := f.state(id).Steering.ID
			if got := f.report(id, object{"kind": "inputResolved", "turn": 1, "input": input, "accepted": false, "code": "private"}); got != adapter.HostInvalid {
				t.Fatal(got)
			}
			act.do(f, id, input)

			batch, err := f.client.WaitEvents(t.Context(), 0, 0, 512, nil, nil)
			f.ok(err)
			if len(batch.Recoveries) != 1 {
				t.Fatalf("recoveries = %+v", batch.Recoveries)
			}
			restored := batch.Recoveries[0]
			if e := restored.Event; e.Accepted || e.Content.Text != "keep this" || e.Code != act.code || e.Message != "" || restored.Session != id {
				t.Fatalf("restored %+v", restored)
			}
			if recorded := slices.Contains(f.failed(), "agent_input internal_error"); recorded != (name == "refused") {
				t.Fatalf("failures = %q", f.failed())
			}
			// Another window's look at the latest event does not get it.
			_, err = f.client.Latest(t.Context())
			f.ok(err)
			f.mu.Lock()
			for range maxEvents {
				f.push("other", agents.Event{Kind: "notice"})
			}
			f.mu.Unlock()
			again, err := f.client.WaitEvents(t.Context(), 1, 0, 512, nil, []string{id})
			f.ok(err)
			if !again.Missed || len(again.Events) != 0 {
				t.Fatalf("batch = %+v", again)
			}
			f.equal(again.Recoveries, batch.Recoveries)
			done, err := f.client.WaitEvents(t.Context(), again.Next, 0, 512, []uint64{restored.Sequence}, []string{id})
			f.ok(err)
			if len(done.Recoveries) != 0 || f.refusedBytes != 0 {
				t.Fatalf("recoveries = %+v", done.Recoveries)
			}
		})
	}
}

func TestSteeringWaitsForTheWindowsToRestore(t *testing.T) {
	f := newFixture(t)
	id := f.start()
	f.prompt(id, "first", "send", 0)
	f.reports(id, can(true, false))
	for range maxRefused {
		f.prompt(id, "x", "steer", 1)
		f.reports(id, object{"kind": "inputResolved", "turn": 1, "input": f.state(id).Steering.ID, "accepted": false})
	}
	_, err := f.client.Input(t.Context(), id, "x", nil, "steer", 1)
	f.refused(err, "agents.interactionBusy")
	batch, err := f.client.WaitEvents(t.Context(), 0, 0, 512, nil, nil)
	f.ok(err)
	_, err = f.client.WaitEvents(t.Context(), 0, 0, 512, []uint64{batch.Recoveries[0].Sequence}, nil)
	f.ok(err)
	f.prompt(id, "x", "steer", 1)
}

func TestQuestions(t *testing.T) {
	f := newFixture(t)
	id := f.start()
	f.prompt(id, "first", "send", 0)
	asked := object{"kind": "questionRequested", "turn": 1, "request": "q1", "questions": list{
		object{"id": "one", "title": "Choice", "text": "Choose", "options": list{object{"id": "a", "label": "A"}, object{"id": "b", "label": "B"}}},
		object{"id": "two", "title": "Details", "text": "Why?", "allowText": true},
	}}
	if got := f.report(id, asked); got != adapter.HostPrecondition {
		t.Fatal(got)
	}
	f.reports(id, can(false, true), asked)
	answer := func(first, second agents.QuestionAnswer) error {
		first.Question, second.Question = "one", "two"
		return f.client.RespondQuestion(t.Context(), id, "q1", []agents.QuestionAnswer{first, second}, false)
	}
	reason := agents.QuestionAnswer{Text: "reason"}
	for _, wrong := range [][2]agents.QuestionAnswer{
		{{Options: []string{"a", "b"}}, reason}, {{Options: []string{"c"}}, reason}, {{Text: "a"}, reason}, {{Options: []string{"a"}}, {Text: " "}},
	} {
		f.refused(answer(wrong[0], wrong[1]), "agents.invalidQuestionAnswer")
	}
	right := agents.QuestionAnswer{Options: []string{"a"}}
	f.ok(answer(right, reason))
	f.equal(read[object](f, "didAnswerQuestion"), object{"session": id, "turn": 1, "request": "q1", "cancelled": false, "answers": list{
		object{"question": "one", "options": list{"a"}, "text": ""}, object{"question": "two", "options": list{}, "text": "reason"},
	}})
	f.refused(answer(right, reason), "agents.questionNotPending")
	// The question stays until the plugin delivered the answer.
	answered := object{"kind": "questionAnswered", "turn": 1, "request": "q1", "accepted": false}
	f.reports(id, answered)
	if state := f.state(id); len(state.Questions) != 1 || len(state.Answering) != 0 {
		t.Fatalf("state = %+v", state)
	}
	if got := f.report(id, answered); got != adapter.HostPrecondition {
		t.Fatal(got)
	}
	f.ok(f.client.RespondQuestion(t.Context(), id, "q1", nil, true))
	answered["accepted"] = true
	f.reports(id, answered)
	if state := f.state(id); len(state.Questions) != 0 || len(state.Answering) != 0 {
		t.Fatalf("state = %+v", state)
	}
	// One that comes while the turn is being stopped is not shown, but still checked.
	_, err := f.client.Cancel(t.Context(), id)
	f.ok(err)
	late := object{"kind": "questionRequested", "turn": 2, "request": "late", "questions": asked["questions"]}
	if got := f.report(id, late, ended(1, "cancelled")); got != adapter.HostPrecondition {
		t.Fatal(got)
	}
	late["turn"] = 1
	f.reports(id, late)
	if len(f.state(id).Questions) != 0 {
		t.Fatal("a question was asked while the turn is being stopped")
	}
	f.refused(f.client.RespondQuestion(t.Context(), id, "late", nil, true), "agents.questionNotPending")
	f.reports(id, object{"kind": "questionClosed", "turn": 1, "request": "late"}, ended(1, "cancelled"))
}

func TestWaitingForEvents(t *testing.T) {
	f := newFixture(t)
	latest, err := f.client.Latest(t.Context())
	f.ok(err)
	id := f.start()
	batch, err := f.client.WaitEvents(t.Context(), latest, deadline, 1, nil, []string{id})
	f.ok(err)
	if len(batch.Events) != 1 || batch.Events[0].Event.Kind != "started" || batch.Next != latest+1 || batch.Missed {
		t.Fatalf("batch = %+v", batch)
	}
	// Another session's events only move the reader on.
	other, err := f.client.WaitEvents(t.Context(), latest, 0, 0, nil, []string{"agent-9"})
	f.ok(err)
	if len(other.Events) != 0 || other.Next <= batch.Next {
		t.Fatalf("batch = %+v", other)
	}
	woken := make(chan agents.EventBatch, 1)
	go func() {
		batch, _ := f.client.WaitEvents(context.Background(), other.Next, deadline, 0, nil, []string{id})
		woken <- batch
	}()
	f.reports(id, object{"kind": "notice", "level": "info", "text": "Hello"})
	if batch := <-woken; len(batch.Events) != 1 || batch.Events[0].Event.Kind != "notice" || batch.Events[0].Event.Text != "" {
		t.Fatalf("batch = %+v", batch)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.client.WaitEvents(ctx, 1<<40, deadline, 0, nil, nil); err == nil {
		t.Fatal("a cancelled wait answered")
	}
	// Long inputs are kept for a while only.
	f.mu.Lock()
	for range 20 {
		f.push(id, agents.Event{Kind: "inputResolved", Accepted: true, Content: &agents.QueuedInput{Text: strings.Repeat("x", 1<<20)}})
	}
	kept := len(f.events)
	f.mu.Unlock()
	if batch, err := f.client.WaitEvents(t.Context(), latest, 0, 0, nil, nil); err != nil || !batch.Missed || kept > 16 {
		t.Fatalf("%d events are kept, missed %v, %v", kept, batch.Missed, err)
	}
}

func TestReferencesStayWithAnInput(t *testing.T) {
	f := newFixture(t)
	id := f.start()
	check := agents.ComposerReference{Kind: "skill", ID: "s", Name: "check"}
	input := func(mode string, expected uint64, references ...agents.ComposerReference) error {
		_, err := f.client.Input(t.Context(), id, "$check", nil, mode, expected, references...)
		return err
	}
	f.refused(input("send", 0, slices.Repeat([]agents.ComposerReference{check}, 65)...), "agents.tooManyReferences")
	f.refused(input("send", 0, agents.ComposerReference{Kind: "skill", ID: "s", Name: "a b"}), "agents.invalidReferences")
	f.ok(input("send", 0, check, check, agents.ComposerReference{Kind: "mcp", ID: "m", Name: "gone"}))
	f.ok(input("queue", 0, check))
	f.reports(id, ended(1, "completed"), can(true, false))
	f.ok(input("steer", 2, check))
	for range 3 {
		f.equal(read[prompted](f, "didPrompt").References, list{object{"kind": "skill", "id": "s", "name": "check"}})
	}
	f.equal(f.state(id).Steering.References, list{check})
	f.equal(f.view(id).Rows[0].References, list{check})
}

func TestIdleSessions(t *testing.T) {
	f := newFixture(t)
	idle := func(id string, idle time.Duration) agents.IdleClose {
		t.Helper()
		answer, err := f.client.CloseIdle(t.Context(), id, idle)
		f.ok(err)
		return answer
	}
	kept := func(id, reason string) {
		t.Helper()
		if answer := idle(id, 0); answer.Closed || answer.Reason != reason {
			t.Fatalf("got %+v, want it kept for %s", answer, reason)
		}
	}
	id := f.start()
	kept(id, "notResumable")
	f.reports(id, object{"kind": "session", "agentSessionID": "s1"})
	kept(id, "notResumable")
	f.prompt(id, "first", "send", 0)
	kept(id, "working")
	f.reports(id, object{"kind": "permissionRequested", "turn": 1, "permission": "p", "title": "Run it?", "options": list{
		object{"id": "yes", "label": "Yes", "optionKind": "allowOnce"},
	}})
	kept(id, "waitingForUser")
	f.prompt(id, "next", "queue", 0)
	_, err := f.client.Cancel(t.Context(), id)
	f.ok(err)
	f.reports(id, object{"kind": "toolCall", "turn": 1, "toolCallID": "t", "status": "completed", "toolKind": "execute"}, ended(1, "cancelled"))
	kept(id, "working")
	f.ok(f.client.UpdateQueue(t.Context(), id, agents.QueueUpdate{Remove: f.state(id).Queue[0].ID}))
	if answer := idle(id, time.Hour); answer.Reason != "recentlyActive" || answer.RetryAfterMilliseconds <= 0 || answer.RetryAfterMilliseconds > 3_600_001 {
		t.Fatalf("answer = %+v", answer)
	}
	// A command the agent started goes on.
	f.say(id, "start")
	f.output(2)
	kept(id, "commandsRunning")

	request := f.request()
	request.Resume = "s2"
	resumed, err := f.client.Start(t.Context(), request)
	f.ok(err)
	f.reports(resumed, object{"kind": "session", "agentSessionID": "s2"})
	if answer := idle(resumed, 0); !answer.Closed {
		t.Fatalf("answer = %+v", answer)
	}
	if exit := f.exited(resumed); exit.Reason != endIdle {
		t.Fatalf("exit = %+v", exit)
	}
}
