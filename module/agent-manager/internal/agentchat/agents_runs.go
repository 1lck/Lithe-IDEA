package agentchat

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// A run is a conversation another plugin asked for: one prompt, whose reply the plugin waits for.
// It is an ordinary conversation among the others, with the agent's own tools, settings and
// permission requests, so the user can watch it, answer it, stop it and go on with it. A run has no
// time limit: it ends with its turn, its session, its conversation or its project.

// RunPhase is how far a run is.
type RunPhase string

const (
	RunStarting RunPhase = "starting"
	RunWorking  RunPhase = "running"
	// RunWaiting means that the agent waits for the user's permission or answer.
	RunWaiting   RunPhase = "waiting"
	RunCompleted RunPhase = "completed"
	RunStopped   RunPhase = "stopped"
	RunFailed    RunPhase = "failed"
)

// Ended reports whether the run is over.
func (phase RunPhase) Ended() bool {
	return phase == RunCompleted || phase == RunStopped || phase == RunFailed
}

// RunState is what the plugin that asked for a run learns about it.
type RunState struct {
	Phase RunPhase
	// Text is the agent's closing reply of a completed run, and Reason says why one failed.
	Text, Reason string
}

// RunRequest asks for a run.
type RunRequest struct {
	// Agent is the key of the agent in the catalog, empty for the first that can run.
	Agent string
	// Title names the conversation until the agent names it.
	Title, Prompt string
	// Unattended has the agent work without asking for permission, when its plugin can start it so.
	Unattended bool
	// Changed is told every new state, on the window thread.
	Changed func(RunState)
}

var (
	ErrRunRemote    = errors.New("agents run only in workspaces on this computer")
	ErrRunUntrusted = errors.New("the workspace is not trusted")
	ErrRunNoAgent   = errors.New("no such agent can run")
)

// Run is a run in progress or ended. It belongs to the window thread.
type Run struct {
	state        RunState
	changed      func(RunState)
	conversation *Conversation
	// prompt waits until the CLI takes it. turn is the turn it started, and reason how that ended;
	// the run ends once the transcript holds everything up to then.
	prompt  string
	turn    uint64
	reason  string
	message string
	// stopping is set once the run was asked to stop.
	stopping bool
}

// RunnableAgents are the agents a run can use.
func (a *Chat) RunnableAgents() []agents.CatalogAgent {
	var runnable []agents.CatalogAgent
	for _, agent := range a.agentsView.catalog {
		if a.agentKernel != nil && agent.MayRun && agent.HasMode("native") && agent.HasForm("conversation") {
			runnable = append(runnable, agent)
		}
	}
	return runnable
}

// StartRun starts a run in p. The conversation joins the others without taking the place of the one
// the window shows.
func (a *Chat) StartRun(p *Project, request RunRequest) (*Run, error) {
	switch {
	case p.Remote:
		return nil, ErrRunRemote
	case p.SafeMode():
		return nil, ErrRunUntrusted
	}
	runnable := a.RunnableAgents()
	at := slices.IndexFunc(runnable, func(agent agents.CatalogAgent) bool {
		return request.Agent == "" || agent.Key() == request.Agent
	})
	if at < 0 {
		return nil, ErrRunNoAgent
	}
	agent, v := runnable[at], &a.agentsView
	run := &Run{state: RunState{Phase: RunStarting}, changed: request.Changed, prompt: request.Prompt}
	v.runs = append(v.runs, run)
	// The user asked for it in the other plugin.
	a.performed("agents.start", SurfaceButton)
	kernel, service, root := a.agentKernel, a.host.Backends(), p.Root
	base := append(loginenv.Environ(), a.host.TerminalEnvironment()...)
	a.background(p, agentStartTimeout, func(ctx context.Context) func(*Chat) {
		session, probe, path, err := a.startAgentSession(ctx, kernel, service, agent, root, "", "", request.Unattended, base)
		var transfer func() bool
		if err == nil {
			transfer = context.AfterFunc(p.Context, func() { a.closeUnclaimedAgentSession(kernel, session) })
		}
		return func(a *Chat) {
			if transfer != nil && !transfer() {
				return
			}
			if err != nil {
				a.operationFailed("agents_start", err)
				a.endRun(run, RunFailed, a.agentFailure(err))
				return
			}
			if run.state.Phase.Ended() {
				a.background(nil, agentCallTimeout, func(context.Context) func(*Chat) { a.closeUnclaimedAgentSession(kernel, session); return nil })
				return
			}
			conversation := &Conversation{
				agent: agent, transcript: agents.NewTranscript(session, agent.PluginID, agent.AgentID),
				seen: probe, usedAt: a.now(), cliPath: path, recordTicket: 1, firstLine: agentFirstLine(request.Title), run: run, unattended: request.Unattended,
			}
			run.conversation = conversation
			v := &a.agentsView
			v.conversations = append(v.conversations, conversation)
			a.trimConversations(p, conversation)
			v.readFrom(probe)
			a.pumpAgentEvents(p)
			a.setRunState(run, RunState{Phase: RunWorking})
		}
	})
	return run, nil
}

// StopRun ends a run: at once before its prompt is sent, and with its turn afterwards.
func (a *Chat) StopRun(p *Project, run *Run) {
	if run.state.Phase.Ended() {
		return
	}
	run.stopping = true
	if run.conversation == nil {
		a.endRun(run, RunStopped, "")
		return
	}
	if run.prompt != "" {
		// Nothing was said in it yet. Closing it ends the run.
		a.closeConversation(p, run.conversation)
		return
	}
	a.advanceRun(p, run)
}

// ShowRun shows the conversation of a run, when the window still has it.
func (a *Chat) ShowRun(p *Project, run *Run) bool {
	if run.conversation == nil || !slices.Contains(a.agentsView.conversations, run.conversation) {
		return false
	}
	a.focusAgentConversation(p, run.conversation)
	return true
}

// noteRunTurns takes from a read's events how the turns of runs ended.
func (v *agentsState) noteRunTurns(batch *agents.EventBatch) {
	for i := range batch.Events {
		event := &batch.Events[i].Event
		if event.Kind != "turnEnded" {
			continue
		}
		if conversation := v.conversation(batch.Events[i].Session); conversation != nil {
			if run := conversation.run; run != nil && run.prompt == "" && run.reason == "" && (run.turn == 0 || run.turn == event.Turn) {
				run.turn, run.reason, run.message = event.Turn, event.Reason, event.Message
			}
		}
	}
	if !batch.Missed {
		return
	}
	for _, run := range v.runs {
		// The event is lost, and with it how the turn ended.
		if run.conversation != nil && run.turn != 0 && run.reason == "" && run.conversation.transcript.ActiveTurn != run.turn {
			run.reason = "completed"
		}
	}
}

// advanceRuns takes every run as far as it goes. It follows each result applied to the window.
func (a *Chat) advanceRuns(p *Project) {
	for _, run := range slices.Clone(a.agentsView.runs) {
		if run.conversation != nil {
			a.advanceRun(p, run)
		}
	}
}

func (a *Chat) advanceRun(p *Project, run *Run) {
	conversation := run.conversation
	t := conversation.transcript
	if t.ActiveTurn != 0 && run.prompt == "" && run.turn == 0 {
		run.turn = t.ActiveTurn
	}
	switch {
	case run.state.Phase.Ended():
	case run.reason != "" && !t.More && !conversation.busy && conversation.answering == "":
		switch run.reason {
		case "cancelled":
			a.endRun(run, RunStopped, "")
		case "completed":
			run.state.Text = closingReply(t, run.turn)
			a.endRun(run, RunCompleted, "")
		default:
			reason := agentNoticeText(a.language(), run.reason)
			if run.message != "" {
				reason = run.message
			}
			a.endRun(run, RunFailed, reason)
		}
		a.restRun(p, conversation)
	case !t.Live():
		a.endRun(run, RunFailed, i18n.Shared(a.language(), "desktop.agents.reason.sessionEnded"))
	case run.prompt != "":
		if t.CanPrompt && t.ReadyForPrompt() && !conversation.busy {
			prompt := run.prompt
			run.prompt = ""
			a.submitPrompt(p, conversation, "agents.prompt", SurfaceButton, prompt, nil, false)
			if !conversation.busy {
				a.endRun(run, RunFailed, agentNoticeText(a.language(), "failed"))
			}
		}
	case run.stopping:
		a.cancelTurn(p, conversation)
	case conversationAttention(conversation) == agentAttentionNeedsUser:
		a.setRunState(run, RunState{Phase: RunWaiting})
	default:
		a.setRunState(run, RunState{Phase: RunWorking})
	}
}

// restRun ends the CLI of a run that is over, so the next runs find room among the sessions an agent
// may have. The conversation goes on once the user writes in it, if its agent can resume it.
func (a *Chat) restRun(p *Project, conversation *Conversation) {
	switch {
	case !conversation.transcript.Live() || conversation.rest != nil:
	case !a.canResume(conversation.agent.PluginID, conversation.agent.AgentID):
		a.closeRunSession(p, conversation)
	case a.mayRestConversation(conversation, a.now(), 0):
		a.restConversation(p, conversation, 0)
	}
}

// closeRunSession ends the CLI of a run whose conversation nobody can go on with later. What was said
// stays in the window.
func (a *Chat) closeRunSession(p *Project, conversation *Conversation) {
	a.agentCall(p, "agents_close", func(ctx context.Context, kernel *agents.Client, session string) error {
		return kernel.Close(ctx, session)
	}, conversation)
}

func (a *Chat) setRunState(run *Run, state RunState) {
	if run.state == state {
		return
	}
	run.state = state
	if run.changed != nil {
		run.changed(state)
	}
}

// endRun ends a run that is not over yet.
func (a *Chat) endRun(run *Run, phase RunPhase, reason string) {
	if run == nil || run.state.Phase.Ended() {
		return
	}
	v := &a.agentsView
	v.runs = slices.DeleteFunc(v.runs, func(each *Run) bool { return each == run })
	run.prompt = ""
	a.setRunState(run, RunState{Phase: phase, Text: run.state.Text, Reason: reason})
}

// closingReply is what the agent said at the end of turn: its text after the last tool call, or its
// last text when it ended with a call.
func closingReply(t *agents.Transcript, turn uint64) string {
	var reply, last []string
	for i := range t.Entries {
		entry := &t.Entries[i]
		if entry.Turn != turn || entry.Recorded {
			continue
		}
		switch entry.Kind {
		case agents.EntryAssistant:
			if text := strings.TrimSpace(entry.Text); text != "" {
				reply = append(reply, text)
				last = reply
			}
		case agents.EntryTool:
			reply = nil
		}
	}
	return strings.Join(last, "\n\n")
}
