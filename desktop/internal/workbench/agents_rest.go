package workbench

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// Every conversation runs its own agent CLI, which holds tens of megabytes together with the
// servers it starts. A conversation nobody has used for a while therefore rests: Core ends the
// CLI when nothing is lost by it (agents.close with idleMilliseconds) and the conversation keeps
// its place, its draft and the look it had. It wakes in place as soon as the user types, picks a
// setting or sends, by starting the CLI again on the same session, and its settings go back to
// the values they had before anything is sent.
//
// The checks ride on the event reads that run while any CLI does (applyAgentEvents) and on the
// results applied to the window (sendReadyPrompts), so resting conversations cost no timer.

// agentRestoreTimeout is how long a resumed CLI has to report its settings before the
// conversation gives up putting them back.
const agentRestoreTimeout = 15 * time.Second

type agentRestPhase int

const (
	// agentRestAsking: Core is asked whether the session may end.
	agentRestAsking agentRestPhase = iota
	// agentRestLeaving: Core ends the session and the CLI is exiting.
	agentRestLeaving
	// agentResting: no CLI runs.
	agentResting
	// agentRestWaking: a CLI is starting on the session.
	agentRestWaking
	// agentRestRestoring: the CLI runs and its settings are being put back.
	agentRestRestoring
)

// agentRest is a conversation's rest, from asking Core until the settings are back.
type agentRest struct {
	phase   agentRestPhase
	restore *agents.SettingsRestore
	// options and items are the settings and composer items the CLI reported last. The
	// conversation shows them while no running CLI reports its own.
	options []agents.ConfigOption
	items   []agents.ComposerItem
	// wake asks for the CLI to start again. failed says a start nobody waited for did not
	// succeed: only a send tries again, not every key.
	wake, failed bool
	// op is the user action the CLI comes back for: Core starts a CLI and changes its settings
	// only for the user, and the results that take the rest further run outside of any action.
	op operation
	// resend is the row of the prompt the user asked to send again meanwhile, zero for none.
	resend uint64
	// reported is set when the CLI reported its settings since the last step of the restore,
	// which ends at deadline.
	reported bool
	deadline time.Time
}

// keepsOptions reports whether t shows the settings kept from before the rest rather than ones a
// CLI reported.
func (rest *agentRest) keepsOptions(t *agents.Transcript) bool {
	return len(t.ConfigOptions) == 0 || (len(rest.options) > 0 && &t.ConfigOptions[0] == &rest.options[0])
}

// keepRestedHeader shows what the last CLI reported wherever the transcript has nothing newer.
// It follows every installed projection: a CLI that ended reports no settings, and a resumed one
// reports its use, limits and plan only once it works again.
func (conversation *agentConversation) keepRestedHeader() {
	t := conversation.transcript
	if rest := conversation.rest; rest != nil {
		if len(t.ConfigOptions) == 0 {
			t.ConfigOptions = rest.options
		}
		if t.ComposerItems == nil {
			t.ComposerItems = rest.items
		}
	}
	if rested := conversation.rested; rested != nil {
		if t.Model == "" {
			t.Model = rested.Model
		}
		if t.Usage == nil {
			t.Usage = rested.Usage
		}
		if t.RateLimits == nil {
			t.RateLimits, t.RatePlan = rested.RateLimits, rested.RatePlan
		}
		if t.Plan == nil {
			t.Plan = rested.Plan
		}
	}
}

// agentIdleAfter is how long a conversation stays unused before it rests, zero for never.
func (a *App) agentIdleAfter() time.Duration {
	return agentIdleDuration(a.workbenchPreferences().AgentIdleMinutes.Value)
}

func agentIdleDuration(minutes string) time.Duration {
	if minutes == settingswindow.AgentIdleNever {
		return 0
	}
	count, err := strconv.Atoi(minutes)
	if err != nil {
		// Core resolves the preference to one of its choices; without an answer nothing rests.
		return 0
	}
	return time.Duration(count) * time.Minute
}

// tendAgentRests lets unused conversations rest and gives up a restore that takes too long. It
// runs after each read of the event queue.
func (a *App) tendAgentRests(p *project) {
	now, idle := a.now(), a.agentIdleAfter()
	for _, conversation := range a.agentsView.conversations {
		switch rest := conversation.rest; {
		case rest != nil:
			if rest.phase == agentRestRestoring && !now.Before(rest.deadline) {
				a.endAgentRest(p, conversation)
			}
		case idle > 0 && a.mayRestConversation(conversation, now, idle):
			a.restConversation(p, conversation, idle)
		}
	}
}

// mayRestConversation reports whether the window has no use for the conversation's CLI: nothing
// goes on in it, the user has not touched it for idle, and its agent can resume it. Core checks
// the rest, the CLI's own activity and the commands it left running among it.
func (a *App) mayRestConversation(conversation *agentConversation, now time.Time, idle time.Duration) bool {
	t := conversation.transcript
	if !t.Live() || t.ActiveTurn != 0 || t.More || !t.ReadyForPrompt() || len(t.Pending) > 0 || t.AgentSessionID == "" ||
		conversation.busy || conversation.continuing || conversation.stopping || conversation.queueBusy || conversation.sendWhenReady ||
		conversation.answering != "" || conversation.questionAnswering != "" || conversation.pasting != 0 ||
		conversation.settingsOpen || len(conversation.picks) > 0 {
		return false
	}
	if state := t.Interaction; state != nil && (len(state.Queue) > 0 || len(state.Questions) > 0 || state.Steering != nil) {
		return false
	}
	if conversation.usedAt.IsZero() {
		conversation.usedAt = now
	}
	if now.Sub(conversation.usedAt) < idle || now.Before(conversation.restAfter) {
		return false
	}
	// A session a viewer warmed closes with its viewer.
	key := agentResumeKey(conversation.agent.PluginID, conversation.agent.AgentID, t.AgentSessionID)
	return a.agentsView.warmKey != key && a.canResume(conversation.agent.PluginID, conversation.agent.AgentID)
}

// restConversation asks Core to end the conversation's idle CLI. It is not the user's action.
func (a *App) restConversation(p *project, conversation *agentConversation, idle time.Duration) {
	t := conversation.transcript
	rest := &agentRest{restore: agents.NewSettingsRestore(t.ConfigOptions), options: t.ConfigOptions, items: t.ComposerItems}
	conversation.rest = rest
	kernel, session := a.agentKernel, t.Session
	a.within(operation{}, func(a *App) {
		a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
			answer, err := kernel.CloseIdle(ctx, session, idle)
			if err != nil && !agentSessionGone(err) {
				a.backgroundFailedIn(ctx, "agents_close", err)
			}
			return func(a *App) {
				if conversation.rest != rest {
					return
				}
				if err == nil && answer.Closed {
					rest.phase = agentRestLeaving
					header := conversation.transcript.Header
					conversation.rested = &agents.Header{Model: header.Model, Usage: header.Usage, RateLimits: header.RateLimits, RatePlan: header.RatePlan, Plan: header.Plan}
					return
				}
				retry := idle
				if answer.RetryAfterMilliseconds > 0 {
					retry = time.Duration(answer.RetryAfterMilliseconds) * time.Millisecond
				}
				conversation.restAfter = a.now().Add(retry)
				// The CLI still runs, so what the user did meanwhile goes to it as usual; a
				// message is sent with the results just applied (sendReadyPrompts).
				conversation.rest, conversation.continuing = nil, false
				for _, option := range rest.options {
					if value, ok := rest.restore.Value(option.ID); ok {
						a.setAgentOption(p, conversation, option.ID, value)
					}
				}
				a.regenerate(p, conversation, rest.resend)
			}
		})
	})
}

// agentSessionGone reports whether Core no longer runs the session a request named.
func agentSessionGone(err error) bool {
	var failure *core.Error
	return errors.As(err, &failure) && failure.Details == "agents.unknownSession"
}

// wakeForInput starts a resting conversation's CLI once the user works in it, so it is usually
// ready by the time the message is.
func (a *App) wakeForInput(p *project, conversation *agentConversation) {
	conversation.usedAt = a.now()
	if conversation.rest != nil && !conversation.rest.failed {
		a.wakeForUser(p, conversation, surfaceButton)
	}
}

// wakeForUser starts a resting conversation's CLI for an action of the user from surface.
func (a *App) wakeForUser(p *project, conversation *agentConversation, surface actionSurface) {
	rest := conversation.rest
	rest.wake = true
	if rest.op == (operation{}) {
		a.within(a.op, func(a *App) {
			a.performed("agents.wake", surface)
			rest.op = a.op
		})
	}
	a.advanceAgentRest(p, conversation)
}

// sendAfterRest sends the draft of a resting conversation once its CLI runs with its settings.
func (a *App) sendAfterRest(p *project, conversation *agentConversation, surface actionSurface) {
	conversation.sendWhenReady, conversation.continuing = true, true
	a.wakeForUser(p, conversation, surface)
}

// regenerateAfterRest sends the prompt at serial again once the conversation's CLI runs with its
// settings.
func (a *App) regenerateAfterRest(p *project, conversation *agentConversation, serial uint64) {
	conversation.rest.resend, conversation.continuing = serial, true
	a.wakeForUser(p, conversation, surfaceButton)
}

// advanceAgentRest takes a conversation's rest as far as it goes without another answer.
func (a *App) advanceAgentRest(p *project, conversation *agentConversation) {
	rest := conversation.rest
	if rest == nil || p == nil {
		return
	}
	if rest.phase == agentRestLeaving && !conversation.transcript.Live() {
		rest.phase = agentResting
	}
	switch rest.phase {
	case agentResting:
		if rest.wake && (conversation.history == nil || !conversation.history.loading) {
			a.within(rest.op, func(a *App) { a.wakeConversation(p, conversation) })
		}
	case agentRestRestoring:
		if !conversation.transcript.Live() {
			// The resumed CLI ended by itself: the conversation shows how, and keeps the draft.
			conversation.rest, conversation.sendWhenReady, conversation.continuing = nil, false, false
			conversation.transcript.ConfigOptions = nil
			return
		}
		if rest.restore.Empty() || (rest.reported && !rest.keepsOptions(conversation.transcript)) {
			a.within(rest.op, func(a *App) { a.restoreAgentSetting(p, conversation) })
		}
	}
}

// wakeConversation starts the CLI of a resting conversation again on its session. A start the
// user waits for, with a message to send, says why it fails; one that only typing asked for is
// quiet, and the send tries again. The user waits while the conversation shows as continuing.
func (a *App) wakeConversation(p *project, conversation *agentConversation) {
	rest := conversation.rest
	rest.wake = false
	quit := func() (waiting bool, resend uint64) {
		waiting, resend = conversation.continuing, rest.resend
		rest.wake, rest.failed, rest.resend, rest.op = false, true, 0, operation{}
		conversation.sendWhenReady, conversation.continuing = false, false
		return waiting, resend
	}
	if p.remote != nil || p.safeMode() || a.agentKernel == nil {
		if waiting, resend := quit(); waiting {
			a.refuseAgent(p, "agents_start", func() {
				if resend != 0 {
					a.regenerate(p, conversation, resend)
				} else {
					a.sendPrompt(p, conversation, surfaceButton)
				}
			})
		}
		return
	}
	sessionID := conversation.resumableSessionID()
	agent, ok := a.catalogAgent(conversation.agent.PluginID, conversation.agent.AgentID)
	if !ok || !a.canStartSession(agent, sessionID) {
		if waiting, _ := quit(); waiting {
			a.operationRejected("agents_start", "agent_unavailable")
		}
		return
	}
	rest.phase = agentRestWaking
	a.resumeInPlace(p, conversation, agent, sessionID, func(a *App, err error) {
		if err != nil {
			rest.phase = agentResting
			waiting, _ := quit()
			switch {
			case errors.Is(err, context.Canceled):
			case waiting:
				a.agentStartFailed(agent, err)
			default:
				a.backgroundFailed("agents_start", err)
			}
			return
		}
		rest.phase, rest.failed, rest.deadline = agentRestRestoring, false, a.now().Add(agentRestoreTimeout)
		rest.reported = len(conversation.transcript.ConfigOptions) > 0
		conversation.usedAt = a.now()
		conversation.keepRestedHeader()
	})
}

// restoreAgentSetting puts the next setting back after a report of the CLI, and ends the rest
// once none is left and the CLI takes a prompt.
func (a *App) restoreAgentSetting(p *project, conversation *agentConversation) {
	rest := conversation.rest
	setting, value, ok := rest.restore.Next(conversation.transcript.ConfigOptions)
	if !ok {
		if conversation.transcript.CanPrompt {
			a.endAgentRest(p, conversation)
		}
		return
	}
	rest.reported = false
	kernel, session := a.agentKernel, conversation.transcript.Session
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		err := kernel.SetConfigOption(ctx, session, setting, value)
		return func(a *App) {
			if err == nil || conversation.rest != rest || errors.Is(err, context.Canceled) {
				return
			}
			a.operationFailed("agents_setting", err)
			// Without a report to wait for, the next setting has its turn at once.
			rest.reported = true
		}
	})
}

// endAgentRest hands the conversation back to its CLI. A setting that did not come back may be
// the one that says what the agent does without asking, so a waiting message is then not sent:
// the user is told and sends it once the settings are right.
func (a *App) endAgentRest(p *project, conversation *agentConversation) {
	rest, t := conversation.rest, conversation.transcript
	if rest.keepsOptions(t) {
		t.ConfigOptions = nil
	}
	conversation.rest, conversation.continuing, conversation.usedAt = nil, false, a.now()
	if lost := rest.restore.Lost(t.ConfigOptions); len(lost) > 0 {
		conversation.sendWhenReady = false
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.rest.settingsLost", map[string]string{
			"agent": conversation.agent.DisplayName, "settings": strings.Join(lost, i18n.Shared(a.language(), "desktop.agents.activity.separator")),
		}))
		return
	}
	a.regenerate(p, conversation, rest.resend)
}

// catalogAgent is the configured agent with these IDs.
func (a *App) catalogAgent(pluginID, agentID string) (agents.CatalogAgent, bool) {
	for _, agent := range a.agentsView.catalog {
		if agent.PluginID == pluginID && agent.AgentID == agentID {
			return agent, true
		}
	}
	return agents.CatalogAgent{}, false
}

// restsInPlace reports whether the conversation shows as if its CLI still ran: it rests, and its
// agent can still be started.
func (a *App) restsInPlace(conversation *agentConversation) bool {
	if conversation.rest == nil {
		return false
	}
	agent, ok := a.catalogAgent(conversation.agent.PluginID, conversation.agent.AgentID)
	return ok && agent.MayRun && agent.HasMode("native") && agent.HasForm("conversation")
}
