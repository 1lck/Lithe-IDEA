package workbench

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/ui"
)

// See .agents/notes/implemented/architecture/2026-12-12-plugin-view-agent-draft.md.
// A grant never names an existing session. The host owns both participants, the
// document identity, the expiry and the exact turn whose answer may be returned.
const (
	relayMaxSteps = 6
	relayLimit    = 15 * time.Minute
	relayStart    = "agentRelayStart"
	relayReply    = "agentRelayReply"
	relayStop     = "agentRelayStop"
)

// A tool can still be starting or accepting input when the user clicks Stop.
// Retain the original operation deadline and also honor the narrower grant.
func scopedAgentCall(parent, grant context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(grant, cancel)
	if grant.Err() != nil {
		cancel()
	}
	return ctx, func() { stop(); cancel() }
}

var errRelayIncomplete = errors.New("agent relay did not complete the authorized turn")

type relayStage uint8

const (
	relayAwaitView relayStage = iota
	relayInitialCheck
	relayChecking
	relayLaunch
	relayOpening
	relayReady
	relayAnswer
	relayDeliver
	relayCompleted
	relayRejected
)

type relayProvider struct {
	agent     agents.CatalogAgent
	manifest  []byte
	directory string
}

func (a *App) relayCandidate(agent agents.CatalogAgent) relayProvider {
	selected := relayProvider{agent: agent}
	for _, info := range a.agentsView.plugins {
		if info.PluginID == agent.PluginID {
			selected.manifest = info.Manifest
			selected.directory = info.Package
			break
		}
	}
	return selected
}

func (a *App) stillAvailable(selected relayProvider) bool {
	for _, agent := range a.agentsView.catalog {
		if agent.Key() != selected.agent.Key() {
			continue
		}
		current := a.relayCandidate(agent)
		return agent.MayRun && agent.HasMode("native") && agent.HasForm("conversation") && agent.Tool == selected.agent.Tool &&
			current.directory == selected.directory && bytes.Equal(current.manifest, selected.manifest)
	}
	return false
}

type agentRelayRun struct {
	app       *App
	project   *project
	view      *pluginViewState
	instance  string
	document  *document
	path      string
	providers [2]relayProvider
	sessions  [2]*agentConversation
	// A fresh request is accepted only as the immediate response to the
	// exact event below. Painting a button cannot authorize another send.
	usedNodes              [relayMaxSteps]string
	awaiting               string
	node                   string
	step                   pluginview.AgentRelay
	phase                  relayStage
	turn, ended            uint64
	completed, dispatching bool
	answer                 string
	ctx                    context.Context
	cancel                 context.CancelFunc
	disarm                 func() bool
}

func relayButton(nodes []pluginview.Node) (string, pluginview.AgentRelay) {
	for i := range nodes {
		n := &nodes[i]
		if n.AgentRelay != nil {
			return n.ID, *n.AgentRelay
		}
		if len(n.Children) > 0 {
			if id, value := relayButton(n.Children); id != "" {
				return id, value
			}
		}
	}
	return "", pluginview.AgentRelay{}
}

func (p *project) hasAgentRelay() bool {
	for _, view := range p.pluginViews {
		if view.relay != nil {
			return true
		}
	}
	return false
}

func relayDocumentOK(d *document) bool {
	return d != nil && !d.virtual && !d.conflicted && !d.dirty() && !d.view.ReadOnly() && !d.saving && !d.view.IsComposing() && !d.checkFailed
}

// A workspace grant has no document. Never widen an invalid or stale
// document grant to cover the workspace.
func (v *pluginViewState) allowsRelay(step pluginview.AgentRelay) bool {
	if !v.relayCapable.Load() {
		return false
	}
	switch step.Scope {
	case "workspace":
		return v.workspaceRelayCapable.Load() && step.DocumentID == "" && step.Version == 0
	case "":
		return step.DocumentID != ""
	default:
		return false
	}
}

func (a *App) offerPluginRelay(p *project, v *pluginViewState, node string, proposal pluginview.AgentRelay) {
	owner := pluginHandoff{key: pluginViewKey(&v.window), instance: v.session.Instance(), trustRevision: p.trust.revision}
	if proposal.Step != 1 || !v.allowsRelay(proposal) || owner.view(a, p) != v || v.session.Busy() || v.session.Err() != nil {
		return
	}
	if p.hasAgentRelay() {
		a.operationRejected(pluginViewOperation, "relay_busy")
		a.notify(i18n.Shared(a.language(), "desktop.agents.relay.busy"))
		return
	}
	lang := a.language()
	var d *document
	var proposalPath string
	scope := i18n.SharedFormat(lang, "desktop.agents.relay.workspaceScope", map[string]string{"project": p.root})
	if proposal.Scope != "workspace" {
		d = p.publicDocument(proposal.DocumentID)
		if !relayDocumentOK(d) || d.view.Revision() != proposal.Version {
			a.operationRejected(pluginViewOperation, "relay_document_changed")
			a.notifyError(i18n.Shared(lang, "desktop.agents.relay.changed"))
			return
		}
		summary := summarize(p, d)
		if summary.Path == nil {
			return
		}
		proposalPath = d.path
		scope = i18n.SharedFormat(lang, "desktop.agents.relay.scope", map[string]string{"file": *summary.Path})
	}
	dialog := &pluginPrompt{
		title:   i18n.SharedFormat(lang, "desktop.agents.relay.title", map[string]string{"plugin": v.window.PluginID}),
		subject: scope,
		text:    proposal.Text, mono: true, pair: true,
		actions: []string{i18n.Shared(lang, "desktop.files.cancel"), i18n.Shared(lang, "desktop.agents.relay.start")},
	}
	var options []relayProvider
	var targets [2]string
	dialog.fixed = v.hasPair()
	if dialog.fixed {
		targets = a.viewPair(p, v).targets
		for _, target := range targets {
			selected, ok := a.participant(p, v, target)
			if !ok {
				a.rejectPluginDraft()
				return
			}
			options = append(options, selected)
			dialog.destinations = append(dialog.destinations, providerLabel(lang, selected.agent))
		}
	} else {
		for _, agent := range a.agentsView.catalog {
			if !a.canStartConversation(agent) {
				continue
			}
			options = append(options, a.relayCandidate(agent))
			dialog.destinations = append(dialog.destinations, providerLabel(lang, agent))
		}
	}
	if len(options) == 0 {
		a.rejectPluginDraft()
		return
	}
	if len(options) > 1 {
		dialog.peer = 1
	}
	dialog.onAnswer = func(choice *int) {
		if choice == nil || *choice != 1 {
			return
		}
		id, now := relayButton(v.session.View())
		if owner.view(a, p) != v || p.hasAgentRelay() || !v.allowsRelay(proposal) || v.session.Busy() || v.session.Err() != nil || id != node || now != proposal ||
			dialog.destination < 0 || dialog.peer < 0 || dialog.destination >= len(options) || dialog.peer >= len(options) {
			a.rejectPluginDraft()
			return
		}
		if v.hasPair() != dialog.fixed || (dialog.fixed && (a.viewPair(p, v).targets != targets || dialog.destination != 0 || dialog.peer != 1)) {
			a.rejectPluginDraft()
			return
		}
		if d != nil && (p.publicDocument(proposal.DocumentID) != d || d.path != proposalPath || !relayDocumentOK(d) || d.view.Revision() != proposal.Version) {
			a.operationRejected(pluginViewOperation, "relay_document_changed")
			a.notifyError(i18n.Shared(lang, "desktop.agents.relay.changed"))
			return
		}
		chosen := [2]relayProvider{options[dialog.destination], options[dialog.peer]}
		for _, participant := range chosen {
			if !a.stillAvailable(participant) || !a.canStartConversation(participant.agent) {
				a.rejectPluginDraft()
				return
			}
		}
		a.performed("agents.relay.authorize", surfaceButton)
		ctx, cancel := context.WithTimeout(p.ctx, relayLimit)
		run := &agentRelayRun{app: a, project: p, view: v, instance: owner.instance, document: d, path: proposalPath, providers: chosen, node: node, step: proposal, ctx: ctx, cancel: cancel}
		v.relay = run
		a.agentsView.activeRelay = run
		run.disarm = context.AfterFunc(ctx, func() {
			if ctx.Err() == context.DeadlineExceeded {
				a.post(func(*App) { run.finish(true, "deadline") })
			}
		})
		run.request(relayStart, nil)
	}
	a.prompts.queue = append(a.prompts.queue, dialog)
}

func (r *agentRelayRun) slot() int { return (r.step.Step - 1) % 2 }

func (r *agentRelayRun) valid() bool {
	if r == nil || r.view.relay != r || r.ctx.Err() != nil || r.app.project != r.project || r.project.remote != nil || r.project.safeMode() ||
		!r.view.allowsRelay(r.step) || !r.view.session.Opened() || r.view.session.Instance() != r.instance ||
		r.project.pluginViews[pluginViewKey(&r.view.window)] != r.view {
		return false
	}
	return r.app.stillAvailable(r.providers[0]) && r.app.stillAvailable(r.providers[1])
}

func (r *agentRelayRun) controls() {
	lang := r.app.language()
	status := i18n.SharedFormat(lang, "desktop.agents.relay.active", map[string]string{"round": strconv.Itoa((r.step.Step + 1) / 2), "agent": r.providers[r.slot()].agent.DisplayName})
	ui.Part("relay")
	ui.Row().FillWidth().Pad(7).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(status).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
		if ui.Button(i18n.Shared(lang, "desktop.agents.relay.stop")).Small().Outline().Shrink(0).Clicked() {
			ui.After(func() { r.finish(true, "stopped") })
		}
	})
}

func (r *agentRelayRun) request(name string, value any) {
	r.phase, r.awaiting = relayAwaitView, name
	r.view.session.Send(pluginview.Event{Grant: r.ctx, Name: name, Node: r.node, Value: value})
}

// applied is called by the view session after Core validates the complete response.
// A refresh, an old button ID or a second delivery must never act as a continuation.
func (r *agentRelayRun) applied(event pluginview.Event, err error) {
	// A view response is taken while drawing. Request a new wake, never
	// run session operations from within a paint or require another click.
	defer r.app.invalidator.Invalidate()
	if err != nil {
		r.phase = relayRejected
		return
	}
	if r.phase != relayAwaitView || event.Name != r.awaiting || event.Node != r.node {
		return
	}
	id, next := relayButton(r.view.session.View())
	if id == "" {
		r.phase = relayCompleted
		return
	}
	if r.awaiting == relayStart {
		if id != r.node || next != r.step {
			r.phase = relayRejected
			return
		}
	} else if !r.acceptsNext(id, next) {
		r.phase = relayRejected
		return
	}
	r.usedNodes[next.Step-1] = id
	r.node, r.step = id, next
	r.phase = relayInitialCheck
	r.turn, r.ended = 0, 0
	r.completed = false
	r.answer = ""
}

func (r *agentRelayRun) acceptsNext(node string, next pluginview.AgentRelay) bool {
	return node != "" && node != r.node && !slices.Contains(r.usedNodes[:], node) && next.Run == r.step.Run && next.Step == r.step.Step+1 && next.Step <= relayMaxSteps &&
		next.Scope == r.step.Scope && next.DocumentID == r.step.DocumentID && next.Version >= r.step.Version && (next.Scope != "workspace" || next.Version == 0) && next.Text != ""
}

func (r *agentRelayRun) attach(c *agentConversation) {
	c.relay = r
	r.sessions[r.slot()] = c
	r.phase = relayReady
}

func (r *agentRelayRun) sent(c *agentConversation, turn uint64, err error) {
	if r.view.relay != r || r.phase != relayAnswer || r.sessions[r.slot()] != c {
		return
	}
	if err != nil || turn == 0 {
		r.phase = relayRejected
		return
	}
	r.turn = turn
}

// The projected history and the native submit callback can arrive in either
// order. Require both the accepted turn and its own successful end event.
func (r *agentRelayRun) observe(c *agentConversation, event agents.SessionEvent) {
	if event.Undecoded != nil || event.Event.Kind == "recovery" {
		r.phase = relayRejected
		return
	}
	if r.phase != relayAnswer || r.sessions[r.slot()] != c || event.Event.Kind != "turnEnded" {
		return
	}
	if event.Event.Turn == 0 || r.ended != 0 {
		r.phase = relayRejected
		return
	}
	r.ended = event.Event.Turn
	r.completed = event.Event.Reason == "completed"
}

// Only the last assistant entry following the exact submitted input is eligible.
// No tool text, reasoning, permissions, unrelated user input or history is returned.
func relayFinal(t *agents.Transcript, turn uint64, prompt string) (string, bool) {
	if t == nil || !t.Live() || turn == 0 || t.Missed || t.ActiveTurn != 0 || !t.ReadyForPrompt() {
		return "", false
	}
	found := false
	answer := ""
	for _, entry := range t.Entries {
		if entry.Turn != turn {
			continue
		}
		switch entry.Kind {
		case agents.EntryUser:
			if found || entry.Text != prompt || entry.Supplement || entry.Recorded || len(entry.Attachments) > 0 || len(entry.References) > 0 {
				return "", false
			}
			found = true
		case agents.EntryAssistant:
			if !found || entry.Recorded {
				return "", false
			}
			answer = entry.Text
		case agents.EntryNotice:
			if entry.Level == "error" {
				return "", false
			}
		}
	}
	return answer, found && strings.TrimSpace(answer) != "" && len(answer) <= agents.MaxEntryBytes
}

func (r *agentRelayRun) advance() {
	if r.view.relay != r {
		return
	}
	if r.ctx.Err() == context.DeadlineExceeded {
		r.finish(true, "deadline")
		return
	}
	if !r.valid() || r.view.session.Err() != nil {
		r.finish(true, "unavailable")
		return
	}
	if r.phase == relayCompleted {
		r.finish(false, "")
		return
	}
	if r.phase == relayRejected {
		r.finish(true, "failed")
		return
	}
	a, p, v := r.app, r.project, r.view
	d := r.document
	if d != nil && (p.publicDocument(r.step.DocumentID) != d || !relayDocumentOK(d) || d.path != r.path) {
		r.finish(true, "changed")
		return
	}
	if r.phase == relayAwaitView {
		return
	}
	// Responses are allowed to update the view, never silently replace an in-flight request.
	if id, step := relayButton(v.session.View()); id != r.node || step != r.step {
		r.finish(true, "unavailable")
		return
	}
	for _, c := range r.sessions {
		if c != nil && (c.relay != r || !slices.Contains(a.agentsView.conversations, c) || !c.transcript.Live() || c.transcript.Missed) {
			r.finish(true, "failed")
			return
		}
	}
	if r.phase == relayInitialCheck && d != nil {
		// A watcher can arrive after the final model delta. Queue a fresh check
		// without using close/save waiters, which could save a user's pending edit.
		r.phase = relayChecking
		d.checkPending = true
		a.scheduleDocumentChecks(p)
		return
	}
	if d != nil && (d.checkPending || d.checking) {
		return
	}
	if d != nil && d.view.Revision() != r.step.Version && (r.slot() != 0 || r.phase != relayAnswer && r.phase != relayDeliver) {
		r.finish(true, "changed")
		return
	}
	if r.phase == relayChecking || r.phase == relayInitialCheck {
		r.phase = relayLaunch
	}
	c := r.sessions[r.slot()]
	switch r.phase {
	case relayLaunch:
		if c == nil {
			participant := r.providers[r.slot()].agent
			if !a.canStartConversation(participant) {
				r.finish(true, "unavailable")
				return
			}
			r.phase = relayOpening
			origin := pluginHandoff{key: pluginViewKey(&v.window), instance: r.instance, trustRevision: p.trust.revision,
				thread: "relay:" + r.step.Run + ":" + strconv.Itoa(r.slot()), node: r.node}
			a.beginAgentConversation(p, participant, "", true, &pluginAgentDraft{origin: origin, relay: r})
			return
		}
		c.historyOpen, c.historyPanel = false, nil
		a.openAgentTab(p, c)
		r.phase = relayReady
		fallthrough
	case relayReady:
		t := c.transcript
		if !t.CanPrompt || !t.ReadyForPrompt() || c.busy {
			return
		}
		if c.prompt != "" || len(c.attachments) > 0 || len(c.references) > 0 || c.pasting != 0 || len(c.composer.pendingFiles) > 0 || len(c.composer.mentions) > 0 || t.ActiveTurn != 0 {
			r.finish(true, "stopped")
			return
		}
		r.phase, r.dispatching = relayAnswer, true
		a.submitInput(p, c, "agents.prompt", surfaceButton, r.step.Text, nil, false, "send")
		r.dispatching = false
	case relayAnswer:
		if r.turn == 0 || r.ended == 0 {
			return
		}
		if r.turn != r.ended || !r.completed {
			r.finish(true, "failed")
			return
		}
		t := c.transcript
		if !t.ReadyForPrompt() || t.ActiveTurn != 0 || t.More {
			return
		}
		answer, ok := relayFinal(t, r.turn, r.step.Text)
		if !ok {
			r.finish(true, "failed")
			return
		}
		r.answer = answer
		r.phase = relayDeliver
		if d != nil {
			d.checkPending = true
			a.scheduleDocumentChecks(p)
			return
		}
		fallthrough
	case relayDeliver:
		r.request(relayReply, r.answer)
		r.answer = ""
	}
}

// Revoke before doing any work: close, tab removal, a late launch, a second
// cancel and the deadline can all refer to the same run.
func (r *agentRelayRun) finish(revoke bool, reason string) {
	if r.view.relay != r {
		return
	}
	r.view.relay = nil
	if r.app.agentsView.activeRelay == r {
		r.app.agentsView.activeRelay = nil
	}
	r.disarm()
	r.cancel()
	a, p := r.app, r.project
	if revoke && r.view.session.Opened() && r.view.session.Instance() == r.instance {
		r.view.session.Send(pluginview.Event{Name: relayStop, Node: r.step.Run})
	}
	current := a.selectedAgentTab(p.docs.group)
	owned := a.project == p && current != nil && current.relay == r
	for _, c := range r.sessions {
		if c == nil || c.relay != r {
			continue
		}
		c.relay = nil
		if a.project != p || !slices.Contains(a.agentsView.conversations, c) {
			continue
		}
		// Preserve an unsent user draft, or a failed session with its diagnostics.
		// The two dedicated CLIs still stop, independently of later project disposal.
		keep := reason == "failed" || c.prompt != "" || len(c.attachments) != 0 || len(c.references) != 0 || c.pasting != 0 || len(c.composer.pendingFiles) != 0
		if !keep {
			a.forgetConversation(p, c)
		}
		if c.transcript.Live() {
			kernel, session := a.agentKernel, c.transcript.Session
			a.background(nil, agentCallTimeout, func(ctx context.Context) func(*App) {
				if err := kernel.Close(ctx, session); err != nil {
					a.backgroundFailedIn(ctx, "agents_close", err)
				}
				return nil
			})
		}
	}
	if owned && r.document != nil && reason != "failed" && a.project == p && p.docs.find(r.document.id) == r.document {
		a.selectDocument(p, r.document.id)
	}
	lang := a.language()
	switch reason {
	case "deadline":
		a.operationFailed("agent_relay", context.DeadlineExceeded)
		a.notify(i18n.Shared(lang, "desktop.agents.relay.deadline"))
	case "stopped":
		a.notify(i18n.Shared(lang, "desktop.agents.relay.stopped"))
	case "failed":
		a.operationFailed("agent_relay", errRelayIncomplete)
		a.notifyError(i18n.Shared(lang, "desktop.agents.relay.failed"))
	case "changed":
		a.operationRejected(pluginViewOperation, "relay_document_changed")
		a.notifyError(i18n.Shared(lang, "desktop.agents.relay.changed"))
	case "unavailable":
		a.operationRejected(pluginViewOperation, "relay_unavailable")
		a.notifyError(i18n.Shared(lang, "desktop.agents.relay.unavailable"))
	}
	a.invalidator.Invalidate()
}
