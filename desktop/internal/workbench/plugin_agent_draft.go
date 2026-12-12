package workbench

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
)

// Note: .agents/notes/implemented/architecture/2026-12-12-plugin-view-agent-draft.md

// A handoff keeps no view or session pointer: closing the surface must release
// its resources. The same tool window reopened has a different instance ID.
type pluginHandoff struct {
	key, instance, thread, node string
	// Re-trusting a folder must not revive a confirmation from before revocation.
	trustRevision uint64
	// The initial heading is a local cue for the user confirming the destination.
	// It never participates in routing or returns to the plugin.
	heading string
	// turn is assigned only after Core accepts a send from the editable field.
	turn   uint64
	shared bool
}

// pluginAgentDraft lives only during destination selection and startup.
type pluginAgentDraft struct {
	origin pluginHandoff
	// Set only for a fresh session opened under a separate, explicit paired grant.
	relay *agentRelayRun
	body  string
}

func (o *pluginHandoff) view(a *App, p *project) *pluginViewState {
	if o == nil || p == nil || a.project != p || p.remote != nil || p.safeMode() || o.instance == "" || o.trustRevision != p.trust.revision {
		return nil
	}
	v := p.pluginViews[o.key]
	if v == nil || !v.session.Opened() || v.session.Instance() != o.instance {
		return nil
	}
	return v
}

func (o *pluginHandoff) conversation(a *App) *agentConversation {
	for _, c := range a.agentsView.conversations {
		prev := c.handoff
		if prev != nil && prev.key == o.key && prev.instance == o.instance && prev.thread == o.thread && prev.trustRevision == o.trustRevision &&
			c.transcript != nil && c.transcript.Live() {
			return c
		}
	}
	return nil
}

func (a *App) rejectPluginDraft() {
	a.operationRejected(pluginViewOperation, "agent_unavailable")
	a.notifyError(i18n.Shared(a.language(), "desktop.agents.handoff.unavailable"))
}

// offerPluginDraft shows the exact text and originating plugin in a native sheet.
// Neither opening the view nor returning a patch can reach this click handler.
func (a *App) offerPluginDraft(p *project, v *pluginViewState, node string, proposal pluginview.AgentDraft) {
	draft := &pluginAgentDraft{origin: pluginHandoff{
		key: pluginViewKey(&v.window), instance: v.session.Instance(), thread: proposal.Thread, node: node,
		trustRevision: p.trust.revision, heading: agentFirstLine(proposal.Text),
	}, body: proposal.Text}
	if draft.origin.view(a, p) != v {
		return
	}
	if v.starting[proposal.Thread] {
		a.operationRejected(pluginViewOperation, "draft_busy")
		a.notify(i18n.Shared(a.language(), "desktop.agents.handoff.blocked"))
		return
	}
	lang := a.language()
	prompt := &pluginPrompt{
		title: i18n.SharedFormat(lang, "desktop.agents.handoff.choose", map[string]string{"plugin": v.window.PluginID}),
		text:  draft.body, mono: true,
		actions: []string{i18n.Shared(lang, "desktop.files.cancel"), i18n.Shared(lang, "desktop.agents.handoff.prepare")},
	}
	existing := draft.origin.conversation(a)
	var choices []agents.CatalogAgent
	if existing != nil {
		prompt.destinations = []string{i18n.SharedFormat(lang, "desktop.agents.handoff.active", map[string]string{"agent": existing.agent.DisplayName})}
	} else {
		for _, candidate := range a.agentsView.catalog {
			if a.canStartConversation(candidate) {
				choices = append(choices, candidate)
				prompt.destinations = append(prompt.destinations, candidate.DisplayName)
			}
		}
		if len(choices) == 0 {
			a.rejectPluginDraft()
			return
		}
	}
	prompt.onAnswer = func(choice *int) {
		if choice == nil || *choice != 1 {
			return
		}
		if draft.origin.view(a, p) != v || draft.origin.conversation(a) != existing || v.starting[proposal.Thread] {
			a.rejectPluginDraft()
			return
		}
		if existing != nil {
			a.selectConversation(existing)
			a.openAgentTab(p, existing)
			if existing.handoff.node == node {
				// A second click focuses the original, including any edits.
				return
			}
			if !existing.transcript.CanPrompt || !existing.transcript.ReadyForPrompt() ||
				existing.busy || existing.continuing || existing.pasting != 0 || existing.prompt != "" ||
				len(existing.attachments) > 0 || len(existing.references) > 0 || len(existing.composer.pendingFiles) > 0 {
				a.operationRejected(pluginViewOperation, "draft_busy")
				a.notify(i18n.Shared(a.language(), "desktop.agents.handoff.blocked"))
				return
			}
			existing.handoff, existing.prompt = &draft.origin, draft.body
			return
		}
		if prompt.destination < 0 || prompt.destination >= len(choices) {
			a.rejectPluginDraft()
			return
		}
		selected := choices[prompt.destination]
		for _, agent := range a.agentsView.catalog {
			if agent.Key() == selected.Key() && a.canStartConversation(agent) {
				a.beginAgentConversation(p, agent, "", true, draft)
				return
			}
		}
		a.rejectPluginDraft()
	}
	a.prompts.queue = append(a.prompts.queue, prompt)
}

// Only the final assistant row has a footer. A turn is scoped to a single
// native conversation. It cannot be matched by a plugin-provided session ID.
func (o *pluginHandoff) canShare(a *App, p *project, c *agentConversation, turn uint64, text string) bool {
	return o != nil && o == c.handoff && o.turn != 0 && o.turn == turn && !o.shared &&
		text != "" && c.transcript.ActiveTurn != turn && o.view(a, p) != nil && slices.Contains(a.agentsView.conversations, c)
}

func (a *App) confirmPluginReply(p *project, c *agentConversation, o *pluginHandoff, turn uint64, reply string) {
	if !o.canShare(a, p, c, turn, reply) {
		return
	}
	lang := a.language()
	if len(reply) > agents.MaxEntryBytes {
		a.operationRejected(pluginViewOperation, "reply_too_long")
		a.notify(i18n.Shared(lang, "desktop.agents.handoff.tooLong"))
		return
	}
	source := o.view(a, p)
	prompt := &pluginPrompt{
		title:   i18n.SharedFormat(lang, "desktop.agents.handoff.recipient", map[string]string{"plugin": source.window.PluginID}),
		subject: o.heading,
		text:    reply, mono: true,
		actions: []string{i18n.Shared(lang, "desktop.files.cancel"), i18n.Shared(lang, "desktop.agents.handoff.allow")},
		onAnswer: func(choice *int) {
			if choice == nil || *choice != 1 {
				return
			}
			if !o.canShare(a, p, c, turn, reply) || o.view(a, p) != source {
				a.rejectPluginDraft()
				return
			}
			a.performed("agents.handoff.share", surfaceButton)
			if source.replyGrant == nil {
				source.replyGrant, source.revokeReplies = context.WithCancel(p.ctx)
			}
			o.shared = true
			source.session.Send(pluginview.Event{Name: "agentReply", Node: o.node, Value: reply, Grant: source.replyGrant})
		},
	}
	a.prompts.queue = append(a.prompts.queue, prompt)
}
