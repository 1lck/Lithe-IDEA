package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
)

// resumableSessionID is the backend session ID that can be resumed for conversation, empty when
// the conversation has none.
func (conversation *agentConversation) resumableSessionID() string {
	if conversation == nil {
		return ""
	}
	if conversation.history != nil && conversation.history.sessionID != "" {
		return conversation.history.sessionID
	}
	if conversation.transcript != nil && conversation.transcript.AgentSessionID != "" {
		return conversation.transcript.AgentSessionID
	}
	return conversation.resumeID
}

// isDormantHistory reports whether conversation is a recorded history session opened for reading
// and continuation that does not yet own a live CLI process.
func (conversation *agentConversation) isDormantHistory() bool {
	return conversation != nil && conversation.transcript != nil && !conversation.transcript.Live() &&
		conversation.history != nil && conversation.history.viewer
}

// canContinueDormant reports whether a stopped or recorded conversation can seamlessly resume
// when the user sends a follow-up prompt.
func (a *App) canContinueDormant(conversation *agentConversation) bool {
	if conversation == nil || conversation.transcript == nil || conversation.transcript.Live() {
		return false
	}
	sessionID := conversation.resumableSessionID()
	if sessionID == "" {
		return false
	}
	pluginID, agentID := conversation.transcript.PluginID, conversation.transcript.AgentID
	if pluginID == "" {
		pluginID, agentID = conversation.agent.PluginID, conversation.agent.AgentID
	}
	return a.canResume(pluginID, agentID)
}

// findSessionConversation returns the open live or dormant conversation for (pluginID, agentID,
// sessionID), preferring a live one over a dormant one.
func (a *App) findSessionConversation(pluginID, agentID, sessionID string) *agentConversation {
	if sessionID == "" {
		return nil
	}
	var dormant *agentConversation
	for _, conversation := range a.agentsView.conversations {
		pID, aID := conversation.transcript.PluginID, conversation.transcript.AgentID
		if pID == "" {
			pID, aID = conversation.agent.PluginID, conversation.agent.AgentID
		}
		if pID != pluginID || aID != agentID || conversation.resumableSessionID() != sessionID {
			continue
		}
		if conversation.transcript.Live() {
			return conversation
		}
		if dormant == nil {
			dormant = conversation
		}
	}
	return dormant
}

// continueConversation wakes a stopped or recorded conversation in place by starting a resumed
// CLI session and delivering its drafted prompt and attachments without leaving its editor tab
// or sidebar slot.
func (a *App) continueConversation(p *project, conversation *agentConversation, surface actionSurface) {
	if conversation == nil || conversation.continuing || conversation.pasting != 0 || len(conversation.composer.pendingFiles) != 0 || !a.canContinueDormant(conversation) {
		return
	}
	text := strings.TrimSpace(conversation.prompt)
	attachments := slices.Clone(conversation.attachments)
	if text == "" && len(attachments) == 0 {
		return
	}
	pluginID, agentID := conversation.transcript.PluginID, conversation.transcript.AgentID
	if pluginID == "" {
		pluginID, agentID = conversation.agent.PluginID, conversation.agent.AgentID
	}
	sessionID := conversation.resumableSessionID()
	if conversation.history != nil && conversation.history.cwd != "" && (p == nil || !sameProjectRoot(conversation.history.cwd, p.root)) {
		a.performed("agents.history.continue", surface)
		a.queueResumeAttachments(pluginID, agentID, sessionID, attachments)
		a.queueResumeReferences(pluginID, agentID, sessionID, conversation.references)
		a.resumeSession(p, aiwindow.Resume{
			PluginID: pluginID, AgentID: agentID, SessionID: sessionID,
			Cwd: conversation.history.cwd, Prompt: text, InEditor: conversation.tab != 0,
			References: slices.Clone(conversation.references), Attachments: attachments,
		})
		return
	}
	if a.refuseAgent(p, "agents_start", func() { a.continueConversation(p, conversation, surface) }) {
		return
	}
	agent, found := a.catalogAgent(pluginID, agentID)
	if !found || !a.canStartSession(agent, sessionID) {
		a.operationRejected("agents_start", "agent_unavailable")
		return
	}
	if record := conversation.history; record != nil && record.loading {
		conversation.resumeAfterPage = surface
		return
	}
	a.performed("agents.history.continue", surface)
	conversation.continuing = true
	if conversation.history != nil {
		conversation.history.continuing = true
	}
	a.resumeInPlace(p, conversation, agent, sessionID, func(a *App, err error) {
		conversation.continuing = false
		if conversation.history != nil {
			conversation.history.continuing = false
		}
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				a.agentStartFailed(agent, err)
			}
			return
		}
		// The session is read here from now on: its viewers that hold no draft close.
		a.closeResumeViewers(agentResumeKey(pluginID, agentID, sessionID), text, attachments)
		if conversation.canSendPrompt() {
			a.sendPrompt(p, conversation, surface)
		} else if strings.TrimSpace(conversation.prompt) != "" || len(conversation.attachments) > 0 {
			conversation.sendWhenReady = true
		}
	})
}

// agentStartFailed says why agent did not start.
func (a *App) agentStartFailed(agent agents.CatalogAgent, err error) {
	a.operationFailed("agents_start", err)
	if agentToolMissing(err) {
		a.notifyAgentToolMissing(agent)
		return
	}
	a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.startFailed", map[string]string{"agent": agent.DisplayName, "reason": a.agentFailure(err)}))
}

// resumeInPlace starts agent's CLI on sessionID and puts the conversation on it, keeping its rows,
// its place and its draft. done runs on the window thread once the conversation is on the new CLI
// or the start failed; it does not run when the user closed the conversation meanwhile.
func (a *App) resumeInPlace(p *project, conversation *agentConversation, agent agents.CatalogAgent, sessionID string, done func(a *App, err error)) {
	key := agentResumeKey(agent.PluginID, agent.AgentID, sessionID)
	a.agentsView.beginStart(key, true)
	kernel, service, root := a.agentKernel, a.plugins, p.root
	base := append(loginenv.Environ(), a.terminalEnvironment(termview.Program{})...)
	oldID, record := conversation.transcript.Session, conversation.history
	var reader *agents.RecordView
	cwd := agentFileDir(p, conversation)
	if record != nil && record.viewer {
		reader = &record.view
	}
	a.background(p, agentStartTimeout, func(ctx context.Context) func(*App) {
		previous := oldID
		var session, path string
		var probe uint64
		var err error
		if reader != nil {
			previous, err = reader.Open(ctx, kernel, agent.Key(), cwd)
		}
		var update agents.ProjectionBatch
		var transfer func() bool
		if err == nil {
			session, probe, path, err = a.startAgentSession(ctx, kernel, service, agent, root, sessionID, previous, base)
			if err == nil {
				transfer = context.AfterFunc(p.ctx, func() { a.closeUnclaimedAgentSession(kernel, session) })
				update, err = kernel.ReadProjection(ctx, session, 0)
				if err != nil && transfer() {
					a.closeUnclaimedAgentSession(kernel, session)
					transfer = nil
				}
			}
		}
		return func(a *App) {
			if transfer != nil && !transfer() {
				return
			}
			a.agentsView.endStart(key)
			if err != nil {
				done(a, err)
				return
			}
			v := &a.agentsView
			if !slices.Contains(v.conversations, conversation) {
				// The user closed this conversation while the CLI was starting: end the orphaned
				// Core session cleanly off the window thread.
				a.background(nil, agentCallTimeout, func(context.Context) func(*App) { a.closeUnclaimedAgentSession(kernel, session); return nil })
				return
			}
			conversation.agent = agent
			if conversation.rest != nil {
				// The user goes on typing in the same card while the CLI starts, so only the
				// view that ended with the last one goes.
				a.releaseAgentView(conversation.transcript.Session)
			} else {
				a.releaseConversationView(conversation)
			}
			next := agents.NewTranscript(session, agent.PluginID, agent.AgentID)
			next.Install(update)
			conversation.cliPath, conversation.cliUpdateNotice = path, 0
			conversation.installResumedTranscript(next)
			conversation.recovered = 0
			conversation.questionDrafts = nil
			conversation.alertedRequests = nil
			conversation.transcript.AgentSessionID = sessionID
			conversation.seen = probe
			conversation.resumed = true
			conversation.resumeID = sessionID
			if conversation.history != nil {
				conversation.history.viewer = false
			}
			switch {
			case !v.cursorSet || !v.pumping:
				v.cursor, v.cursorSet = probe, true
			case !v.rewinding || probe < v.rewind:
				v.rewind, v.rewinding = probe, true
			}
			a.pumpAgentEvents(p)
			done(a, nil)
		}
	})
}

// Core retains row serials across a restart but remaps the previous CLI's turn numbers.
// Move the window's fold and timing state with those rows before the new CLI reuses turn one.
func (conversation *agentConversation) installResumedTranscript(next *agents.Transcript) {
	if conversation.transcript.Session != "" {
		turns := make(map[uint64]uint64, len(next.Entries))
		for _, row := range next.Entries {
			turns[row.Serial] = row.Turn
		}
		for _, row := range conversation.transcript.Entries {
			turn := turns[row.Serial]
			if turn == 0 || turn == row.Turn {
				continue
			}
			if value, ok := conversation.turnTimes[row.Turn]; ok {
				conversation.turnTimes[turn] = value
				delete(conversation.turnTimes, row.Turn)
			}
			if conversation.folded[row.Turn] {
				conversation.folded[turn] = true
				delete(conversation.folded, row.Turn)
			}
		}
	}
	conversation.clearRecordTicket = 0
	conversation.projectionRetryAt = time.Time{}
	conversation.transcript = next
	conversation.prunedCount = -1
	conversation.timed = 0
	conversation.expandedDiff = nil
	conversation.diffCollapsed = nil
	conversation.diffUnified = nil
}

// resumeSessionRecord routes a historical conversation to its recorded project, just as the
// management window does. A record without a directory uses the project already shown.
func (a *App) resumeSessionRecord(p *project, session agents.RecordedSession) {
	a.resumeSession(p, aiwindow.Resume{
		PluginID: session.PluginID, AgentID: session.AgentID, SessionID: session.SessionID,
		Cwd: session.Cwd,
	})
}

// resumeSessionWith resumes session as resumeSessionRecord does, and sends prompt as the
// conversation's next turn once it takes one, unless prompt is empty.
func (a *App) resumeSessionWith(p *project, session agents.RecordedSession, prompt string) {
	a.resumeSession(p, aiwindow.Resume{PluginID: session.PluginID, AgentID: session.AgentID, SessionID: session.SessionID, Cwd: session.Cwd, Prompt: prompt})
}

// resumeSession resumes the session resume names in its own project's tab, or in p when the
// record has no directory, and sends resume's prompt as the conversation's next turn unless it is
// empty.
func (a *App) resumeSession(p *project, resume aiwindow.Resume) {
	if resume.References == nil {
		resume.References = slices.Clone(a.agentsView.resumeReferences[agentResumeKey(resume.PluginID, resume.AgentID, resume.SessionID)])
	}
	if resume.Attachments == nil {
		resume.Attachments = slices.Clone(a.agentsView.resumeAttachments[agentResumeKey(resume.PluginID, resume.AgentID, resume.SessionID)])
	}
	if resume.Cwd != "" && (p == nil || !sameProjectRoot(resume.Cwd, p.root)) {
		a.resumeFromAIWindow(resume)
		return
	}
	a.queueResumePrompt(resume)
	a.resumeRecorded(p, resume.PluginID, resume.AgentID, resume.SessionID, resume.InEditor)
}

// openRecordInEditor goes on with the session the History tab's viewer shows in an editor tab:
// the conversation resumes the session there with its record before its live turns, as Continue
// does, and its tab opens. What was typed under the viewer stays there, not sent.
func (a *App) openRecordInEditor(p *project, record *agentRecord) {
	if record.continuing || !a.canResume(record.pluginID, record.agentID) {
		return
	}
	a.performed("agents.history.openInEditor", surfaceButton)
	a.resumeSession(p, aiwindow.Resume{PluginID: record.pluginID, AgentID: record.agentID, SessionID: record.sessionID, Cwd: record.cwd, InEditor: true})
}

// continueRecord resumes the session the viewer shows to send the message and attachments typed
// under it: the viewer is a conversation to read and to go on with, and the agent's CLI starts
// only when there is something to send. The message stays in the field until the conversation
// takes it (takeResumePrompt closes the viewer then), so a start that fails loses nothing.
func (a *App) continueRecord(p *project, record *agentRecord) {
	text := strings.TrimSpace(record.conversation.prompt)
	attachments := slices.Clone(record.conversation.attachments)
	if (text == "" && len(attachments) == 0) || record.continuing || record.conversation.pasting != 0 || len(record.conversation.composer.pendingFiles) != 0 {
		return
	}
	a.queueResumeReferences(record.pluginID, record.agentID, record.sessionID, record.conversation.references)
	if record.warming {
		// The session is already being resumed for the field: the message waits for that
		// conversation rather than starting a second one.
		a.performed("agents.history.continue", surfaceShortcut)
		record.continuing = true
		a.queueResumeAttachments(record.pluginID, record.agentID, record.sessionID, attachments)
		a.queueResumePrompt(aiwindow.Resume{PluginID: record.pluginID, AgentID: record.agentID, SessionID: record.sessionID, Cwd: record.cwd, Prompt: text})
		return
	}
	if a.resumedConversation(record.pluginID, record.agentID, record.sessionID) == nil && !a.canResume(record.pluginID, record.agentID) {
		return
	}
	a.performed("agents.history.continue", surfaceShortcut)
	session := agents.RecordedSession{PluginID: record.pluginID, AgentID: record.agentID, SessionID: record.sessionID, Cwd: record.cwd}
	a.queueResumeAttachments(record.pluginID, record.agentID, record.sessionID, attachments)
	if record.cwd != "" && (p == nil || !sameProjectRoot(record.cwd, p.root)) {
		// The session goes on in its own project's tab, which the window turns to. The viewer
		// stays editable here with the message: a folder that is gone, a project left untrusted
		// or an agent that does not start leaves it to send again.
		a.resumeSessionWith(p, session, text)
		return
	}
	record.continuing = true
	a.resumeSessionWith(p, session, text)
}

// queueResumeAttachments remembers the attachments attached under a recorded session viewer so
// the resumed conversation takes them along with the prompt text.
func (a *App) queueResumeAttachments(pluginID, agentID, sessionID string, attachments []string) {
	v := &a.agentsView
	key := agentResumeKey(pluginID, agentID, sessionID)
	if len(attachments) == 0 {
		delete(v.resumeAttachments, key)
		return
	}
	if v.resumeAttachments == nil {
		v.resumeAttachments = map[string][]string{}
	}
	v.resumeAttachments[key] = slices.Clone(attachments)
}

func (a *App) queueResumeReferences(pluginID, agentID, sessionID string, references []agents.ComposerReference) {
	v := &a.agentsView
	key := agentResumeKey(pluginID, agentID, sessionID)
	if len(references) == 0 {
		delete(v.resumeReferences, key)
		return
	}
	if v.resumeReferences == nil {
		v.resumeReferences = map[string][]agents.ComposerReference{}
	}
	v.resumeReferences[key] = slices.Clone(references)
}

// warmRecord resumes the session the viewer shows in the background once its field takes focus,
// so the session's settings (model, approval mode and the rest, which only a running CLI reports)
// show under the field and can be changed before the first message is sent. The window keeps
// showing the viewer. Nothing starts for a session of another project, which goes on in that
// project's tab, nor in a project not trusted yet: focusing a field asks nothing, and the send
// asks as before. A session nothing is sent to is closed with its viewer (closeAbandonedWarmup).
func (a *App) warmRecord(p *project, record *agentRecord) {
	v := &a.agentsView
	if record.warmed || record.warming || record.continuing || p == nil || p.remote != nil || p.safeMode() || a.agentKernel == nil {
		return
	}
	if record.cwd != "" && !sameProjectRoot(record.cwd, p.root) {
		return
	}
	if v.warmPending || a.resumedConversation(record.pluginID, record.agentID, record.sessionID) != nil {
		return
	}
	for _, agent := range v.catalog {
		if agent.PluginID != record.pluginID || agent.AgentID != record.agentID {
			continue
		}
		if !a.canStartSession(agent, record.sessionID) {
			return
		}
		// A session warmed for an earlier viewer that nothing was sent to closes first.
		a.closeWarmConversation(p)
		record.warmed, record.warming = true, true
		v.warmKey, v.warmPending = agentResumeKey(record.pluginID, record.agentID, record.sessionID), true
		a.startConversation(p, agent, record.sessionID)
		return
	}
}

// settleWarmup ends the background start of the session key: its viewers stop waiting on it,
// and one that failed is not one to close later.
func (a *App) settleWarmup(key string, err error) {
	v := &a.agentsView
	v.warmPending = false
	if err != nil && v.warmKey == key {
		v.warmKey = ""
	}
	for _, tab := range a.windowWorkbenches() {
		if record := tab.agentsView.history.record; record != nil && agentResumeKey(record.pluginID, record.agentID, record.sessionID) == key {
			record.warming = false
		}
	}
}

// keepWarmup keeps the conversation a viewer warmed once something is sent to it: it is the
// user's conversation then, not one to close with the viewer.
func (a *App) keepWarmup(conversation *agentConversation) {
	v := &a.agentsView
	if v.warmKey == "" || conversation == nil {
		return
	}
	agent := conversation.agent
	if v.warmKey == agentResumeKey(agent.PluginID, agent.AgentID, conversation.resumeID) ||
		v.warmKey == agentResumeKey(agent.PluginID, agent.AgentID, conversation.transcript.AgentSessionID) {
		v.warmKey = ""
	}
}

// closeAbandonedWarmup closes the session a viewer warmed once the window no longer shows that
// viewer and nothing was sent to it.
func (a *App) closeAbandonedWarmup(p *project) {
	v := &a.agentsView
	if v.warmKey == "" || v.warmPending {
		return
	}
	if record := v.history.record; record != nil && agentResumeKey(record.pluginID, record.agentID, record.sessionID) == v.warmKey {
		return
	}
	a.closeWarmConversation(p)
}

// closeWarmConversation closes the conversation warmKey names, if it still runs.
func (a *App) closeWarmConversation(p *project) {
	v := &a.agentsView
	key := v.warmKey
	if key == "" {
		return
	}
	v.warmKey = ""
	for _, conversation := range v.conversations {
		agent := conversation.agent
		if conversation.transcript.Live() && (key == agentResumeKey(agent.PluginID, agent.AgentID, conversation.resumeID) ||
			key == agentResumeKey(agent.PluginID, agent.AgentID, conversation.transcript.AgentSessionID)) {
			a.closeConversation(p, conversation)
			return
		}
	}
}

// agentResumeKey names a recorded session in resumePrompts.
func agentResumeKey(pluginID, agentID, sessionID string) string {
	return pluginID + "\x00" + agentID + "\x00" + sessionID
}

// queueResumePrompt keeps resume's message for the conversation that resumes its session; a resume
// without one drops a message left from an earlier start that did not go on.
func (a *App) queueResumePrompt(resume aiwindow.Resume) {
	v := &a.agentsView
	key := agentResumeKey(resume.PluginID, resume.AgentID, resume.SessionID)
	if resume.References != nil {
		a.queueResumeReferences(resume.PluginID, resume.AgentID, resume.SessionID, resume.References)
	}
	if resume.Attachments != nil {
		a.queueResumeAttachments(resume.PluginID, resume.AgentID, resume.SessionID, resume.Attachments)
	}
	if resume.Prompt == "" {
		delete(v.resumePrompts, key)
		return
	}
	if v.resumePrompts == nil {
		v.resumePrompts = map[string]string{}
	}
	v.resumePrompts[key] = resume.Prompt
}

// takeResumePrompt hands the message waiting for sessionID to the conversation that resumed it
// and closes the viewer it was typed under, in whichever tab of the window that is, with the
// session's other viewers that hold no draft (closeResumeViewers). The message
// is sent now if the conversation takes a prompt, else as soon as it does (sendReadyPrompts); a
// draft the conversation already has stays, after the message, for the user to send, and so does
// the message when the draft is only attachments, which the user did not ask to send with it.
func (a *App) takeResumePrompt(p *project, conversation *agentConversation, sessionID string) {
	v := &a.agentsView
	key := agentResumeKey(conversation.agent.PluginID, conversation.agent.AgentID, sessionID)
	text, hasText := v.resumePrompts[key]
	attachments, hasAttachments := v.resumeAttachments[key]
	references := v.resumeReferences[key]
	if !hasText && !hasAttachments {
		return
	}
	delete(v.resumePrompts, key)
	delete(v.resumeAttachments, key)
	delete(v.resumeReferences, key)
	if v.warmKey == key {
		v.warmKey = ""
	}
	a.closeResumeViewers(key, text, attachments)
	emptyDraft := conversation.prompt == "" && len(conversation.attachments) == 0
	if len(attachments) > 0 {
		conversation.attach(attachments...)
	}
	conversation.references = append(references, conversation.references...)
	if emptyDraft {
		conversation.prompt, conversation.sendWhenReady = text, true
	} else if conversation.prompt == "" {
		conversation.prompt = text
	} else if text != "" {
		conversation.prompt = text + "\n\n" + conversation.prompt
	}
	conversation.list.ScrollToEnd()
	if conversation.sendWhenReady && p != nil && conversation.canSendPrompt() {
		conversation.sendWhenReady = false
		a.sendPrompt(p, conversation, surfaceButton)
	}
}

// dropResumePrompt gives the message waiting for a session that did not start back to the viewer
// it was typed under, which still holds it.
func (a *App) dropResumePrompt(pluginID, agentID, sessionID string) {
	key := agentResumeKey(pluginID, agentID, sessionID)
	delete(a.agentsView.resumePrompts, key)
	delete(a.agentsView.resumeAttachments, key)
	delete(a.agentsView.resumeReferences, key)
	a.releaseResumeViewer(pluginID, agentID, sessionID)
}

// releaseResumeViewer lets the viewer of a session that did not start yet be edited again, in
// whichever tab of the window it is.
func (a *App) releaseResumeViewer(pluginID, agentID, sessionID string) {
	key := agentResumeKey(pluginID, agentID, sessionID)
	for _, tab := range a.windowWorkbenches() {
		if record := tab.agentsView.history.record; record != nil && agentResumeKey(record.pluginID, record.agentID, record.sessionID) == key {
			record.continuing = false
		}
	}
}

// closeResumeViewers hands the viewers of the session key over to the conversation that goes on
// with it, in whichever tab of the window they are. The viewer whose message the conversation
// took closes, and so does one with nothing typed or attached under it: the session is read in
// the conversation from here on. A viewer that holds a draft of its own stays open with the
// draft, and what it sends goes to that conversation (resumeRecorded finds it running). The
// viewer the message came from in another project's tab is not marked as waiting, since the
// start there may not go on; it is known by holding exactly what was sent.
func (a *App) closeResumeViewers(key, text string, attachments []string) {
	for _, tab := range a.windowWorkbenches() {
		record := tab.agentsView.history.record
		if record == nil || agentResumeKey(record.pluginID, record.agentID, record.sessionID) != key {
			continue
		}
		draft, attached := strings.TrimSpace(record.conversation.prompt), record.conversation.attachments
		empty := draft == "" && len(attached) == 0
		sent := draft == text && slices.Equal(attached, attachments)
		if record.continuing || empty || sent {
			tab.closeRecord()
		}
	}
}

// windowWorkbenches are the workbenches of the window's tabs, a alone when it has no tab strip.
func (a *App) windowWorkbenches() []*App {
	if a.sessions == nil || len(a.sessions.list) == 0 {
		return []*App{a}
	}
	return a.sessions.list
}

// sendReadyPrompts sends the message each resumed conversation was started for once it takes a
// prompt. A turn ends, a request returns and a pasted picture is saved in results applied on the
// window thread, and drain calls this after them: a repaint without input does not run the
// frame's After callbacks, so the send cannot wait for one.
func (a *App) sendReadyPrompts() {
	p := a.project
	if p == nil {
		return
	}
	for _, conversation := range a.agentsView.conversations {
		if surface := conversation.resumeAfterPage; surface != "" && (conversation.history == nil || !conversation.history.loading) {
			conversation.resumeAfterPage = ""
			a.continueConversation(p, conversation, surface)
		}
		a.advanceAgentRest(p, conversation)
		if conversation.rest == nil && conversation.sendWhenReady && conversation.canSendPrompt() {
			conversation.sendWhenReady = false
			a.sendPrompt(p, conversation, surfaceButton)
		}
	}
}

type agentResumeHistory struct {
	session agents.RecordedSession
	page    agents.RecordPage
	err     error
}

// readResumeHistory reads the record's last page before the CLI resumes writing to it. Its turns
// fold in front of the live ones (agents/recorded.go). Only the UI callback localizes failures
// and shows them.
func readResumeHistory(ctx context.Context, kernel *agents.Client, service *pluginservice.Service, agent agents.CatalogAgent, resume string) *agentResumeHistory {
	if resume == "" || !agent.ReadsSessions || !agent.MayReadSessions {
		return nil
	}
	result := &agentResumeHistory{session: agents.RecordedSession{Agent: agent.Key(), PluginID: agent.PluginID, AgentID: agent.AgentID, SessionID: resume}}
	if service != nil {
		if result.err = service.EnsureAgentBackend(ctx, agent.PluginID, agent.AgentID); result.err != nil {
			return result
		}
	}
	if _, result.err = kernel.Sync(ctx, agent.PluginID, agent.AgentID); result.err != nil {
		return result
	}
	sessions, err := kernel.List(ctx, agents.ListQuery{Agents: []string{agent.Key()}, SessionID: resume, Limit: 1, Titles: true})
	if err == nil && len(sessions) == 0 {
		err = &core.Error{Details: "agents.unknownSession"}
	}
	if err != nil {
		result.err = err
		return result
	}
	result.session = sessions[0]
	if result.session.ReadBytes > 0 {
		session := result.session
		result.page, result.err = kernel.Page(ctx, session.Agent, session.Path, session.ReadBytes, session.Generation, session.ReadBytes, true)
	}
	return result
}

// applyResumeHistory folds the record's last page in front of conversation's live turns.
func (a *App) applyResumeHistory(conversation *agentConversation, result *agentResumeHistory) {
	record := conversation.history
	serial := 0
	if record != nil {
		serial = int(record.serial)
	}
	record = newAgentRecord(result.session)
	record.serial = uint64(serial)
	record.conversation = conversation
	record.start, record.low, record.next = record.size, record.size, record.size
	record.before = true
	conversation.history = record
	if conversation.title == "" {
		conversation.title = record.title
	}
	a.applyRecordPage(record, result.page, true, result.err)
}

// refreshRecordHistory opens a fresh, independent reader. A running conversation keeps its
// pre-resume snapshot so the CLI's newly appended turns cannot appear twice in that chat.
func (a *App) refreshRecordHistory(p *project) {
	a.closeRecord()
	a.agentsView.tab = agentsTabHistory
	a.openToolWindow(itemAgents)
	a.refreshAgentHistory(p)
}

// retryRecordMetadata retries the lookup as well as the last page's read of a resumed
// conversation whose first lookup failed.
func (a *App) retryRecordMetadata(p *project, record *agentRecord) {
	if record.loading || a.agentKernel == nil || p == nil {
		return
	}
	conversation := record.conversation
	var agent agents.CatalogAgent
	for _, entry := range a.agentsView.catalog {
		if entry.Key() == record.agent {
			agent = entry
			break
		}
	}
	if !agent.MayReadSessions {
		return
	}
	record.loading, record.failure, record.before = true, "", true
	record.serial++
	serial := record.serial
	kernel, service, id := a.agentKernel, a.plugins, record.sessionID
	conversation.recordTicket++
	ticket, view, revision := conversation.recordTicket, conversation.transcript.Session, conversation.transcript.Revision
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		result := readResumeHistory(ctx, kernel, service, agent, id)
		if result != nil && result.err == nil {
			result.page, result.err = kernel.InstallRecordPage(ctx, view, ticket, result.page, true, true, revision)
		}
		return func(a *App) {
			if conversation.history != record || serial != record.serial || result == nil {
				return
			}
			a.applyResumeHistory(conversation, result)
		}
	})
}
