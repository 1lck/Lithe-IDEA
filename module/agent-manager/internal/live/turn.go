package live

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The bounds of the queue.
const (
	maxQueued      = 8
	maxQueuedBytes = 4 << 20
)

// turns is what a session does and waits for. It is a value: its lists are replaced, not changed, so a
// report that is refused halfway leaves nothing behind.
type turns struct {
	// last is the turn started last, active the one in progress, 0 for none.
	last, active uint64
	agentSession string
	pending      []agents.Permission
	settings     []agents.ConfigOption
	// items is nil until the CLI said what it offers.
	items []agents.ComposerItem

	// steers and asks say that the plugin takes an input during a turn and asks questions.
	steers, asks bool
	queue        []*input
	// paused keeps the queue from going on, stopping waits for the turn to end, closed is once the
	// session ends.
	paused, stopping, closed bool
	// steering is the input given to steeringTurn until the plugin says what became of it.
	steering     *input
	steeringTurn uint64
	questions    []agents.QuestionRequest
	// answering are the questions whose answers the plugin has not confirmed.
	answering []string
	inputs    int
}

// input is what the user sent. It never changes.
type input struct {
	agents.QueuedInput
	attached []attachment
	size     int
}

func (t *turns) queuedBytes() int {
	size := 0
	for _, waiting := range t.queue {
		size += waiting.size
	}
	return size
}

// interaction is what the user can do now.
func (t *turns) interaction() agents.InteractionState {
	open, working := !t.closed, t.active != 0
	state := agents.InteractionState{
		ActiveTurn: t.active, CanPrompt: open && !working && len(t.queue) == 0,
		CanSteer: open && working && t.steers && !t.stopping && t.steering == nil,
		CanQueue: open && len(t.queue) < maxQueued && t.queuedBytes() < maxQueuedBytes,
		CanStop:  open && working && !t.stopping, Stopping: t.stopping, Paused: t.paused,
		Queue: []agents.QueuedInput{}, Questions: t.questions, Answering: t.answering,
	}
	for _, waiting := range t.queue {
		state.Queue = append(state.Queue, waiting.QueuedInput)
	}
	if t.steering != nil {
		state.Steering = &t.steering.QueuedInput
	}
	return state
}

func precondition(message string) *adapter.Failure {
	return problem(adapter.HostPrecondition, message)
}

func (t *turns) question(request string) int {
	return slices.IndexFunc(t.questions, func(asked agents.QuestionRequest) bool { return asked.Request == request })
}

// report takes over what a plugin says about the session.
func (t *turns) report(e *reported) *adapter.Failure {
	switch e.Kind {
	case "message", "toolCall", "plan", "permissionRequested", "turnEnded", "questionRequested", "questionClosed", "questionAnswered":
		if e.Turn == 0 || e.Turn != t.active {
			return precondition("does not belong to the turn in progress")
		}
	}
	switch e.Kind {
	case "session":
		t.agentSession = e.AgentSessionID
	case "interactionCapabilities":
		t.steers, t.asks = e.steering, e.questions
	case "composerItems":
		t.items = e.Items
	case "configOptions":
		t.settings = e.ConfigOptions
	case "usage":
		if e.Turn > t.last {
			return precondition("names a turn Lithe has not started")
		}
	case "permissionRequested":
		if slices.ContainsFunc(t.pending, func(waiting agents.Permission) bool { return waiting.Permission == e.Permission }) {
			return malformed("repeats a permission ID that is still waiting")
		}
		if len(t.pending) == maxPending {
			return problem(adapter.HostLimit, "exceeds the permission requests a session may wait on")
		}
		t.pending = append(slices.Clone(t.pending), agents.Permission{Turn: e.Turn, Permission: e.Permission, Options: e.Options})
	case "questionRequested":
		switch {
		case !t.asks:
			return precondition("asks a question without the capability")
		case t.stopping:
		case t.question(e.question.Request) >= 0:
			return malformed("repeats a question that is still waiting")
		case len(t.questions) == maxQuestions:
			return problem(adapter.HostLimit, "exceeds the questions a session may wait on")
		default:
			t.questions = append(slices.Clone(t.questions), *e.question)
		}
	case "questionAnswered":
		if !slices.Contains(t.answering, e.Request) {
			return precondition("names an answer not being delivered")
		}
		t.answered(e.Request)
		if e.Accepted {
			t.closeQuestion(e.Request)
		}
	case "questionClosed":
		if t.question(e.Request) < 0 && !t.stopping {
			return precondition("names a question no longer pending")
		}
		t.answered(e.Request)
		t.closeQuestion(e.Request)
	case "inputResolved":
		if t.steering == nil || t.steering.ID != e.Input || t.steeringTurn != e.Turn {
			return precondition("names an input no longer pending")
		}
		t.steering = nil
	case "turnEnded":
		t.active, t.stopping = 0, false
		t.questions, t.answering = nil, nil
		t.paused = t.paused || e.Reason != "completed"
		t.pending = without(t.pending, func(waiting agents.Permission) bool { return waiting.Turn == e.Turn })
	}
	return nil
}

func (t *turns) answered(request string) {
	t.answering = without(t.answering, func(other string) bool { return other == request })
}

func (t *turns) closeQuestion(request string) {
	t.questions = without(t.questions, func(asked agents.QuestionRequest) bool { return asked.Request == request })
}
