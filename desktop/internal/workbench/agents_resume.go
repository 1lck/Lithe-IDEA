package workbench

import (
	"context"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// resumeSessionRecord routes a historical conversation to its recorded project, just as the
// management window does. A record without a directory uses the project already shown.
func (a *App) resumeSessionRecord(p *project, session agents.RecordedSession) {
	a.resumeSessionWith(p, session, "")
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

// continueRecord resumes the session the viewer shows to send the message typed under it: the
// viewer is a conversation to read and to go on with, and the agent's CLI starts only when there
// is something to send. The message stays in the field until the conversation takes it
// (takeResumePrompt closes the viewer then), so a start that fails loses nothing.
func (a *App) continueRecord(p *project, record *agentRecord) {
	text := strings.TrimSpace(record.conversation.prompt)
	if text == "" || record.continuing {
		return
	}
	if record.warming {
		// The session is already being resumed for the field: the message waits for that
		// conversation rather than starting a second one.
		a.performed("agents.history.continue", surfaceShortcut)
		record.continuing = true
		a.queueResumePrompt(aiwindow.Resume{PluginID: record.pluginID, AgentID: record.agentID, SessionID: record.sessionID, Cwd: record.cwd, Prompt: text})
		return
	}
	if a.resumedConversation(record.pluginID, record.agentID, record.sessionID) == nil && !a.canResume(record.pluginID, record.agentID) {
		return
	}
	a.performed("agents.history.continue", surfaceShortcut)
	session := agents.RecordedSession{PluginID: record.pluginID, AgentID: record.agentID, SessionID: record.sessionID, Cwd: record.cwd}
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
		if !a.canStartConversation(agent) {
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
// and closes the viewer it was typed under, in whichever tab of the window that is. The message
// is sent now if the conversation takes a prompt, else as soon as it does (sendReadyPrompts); a
// draft the conversation already has stays, after the message, for the user to send, and so does
// the message when the draft is only attachments, which the user did not ask to send with it.
func (a *App) takeResumePrompt(p *project, conversation *agentConversation, sessionID string) {
	v := &a.agentsView
	key := agentResumeKey(conversation.agent.PluginID, conversation.agent.AgentID, sessionID)
	text, ok := v.resumePrompts[key]
	if !ok {
		return
	}
	delete(v.resumePrompts, key)
	if v.warmKey == key {
		v.warmKey = ""
	}
	a.closeResumeViewers(key, text)
	if conversation.prompt == "" && len(conversation.attachments) == 0 {
		conversation.prompt, conversation.sendWhenReady = text, true
	} else if conversation.prompt == "" {
		conversation.prompt = text
	} else {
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
	delete(a.agentsView.resumePrompts, agentResumeKey(pluginID, agentID, sessionID))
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

// closeResumeViewers closes the viewers of the session key whose message text a conversation
// took: the one waiting on it, and one in another tab that still holds the text. A viewer whose
// field changed since keeps what was typed there.
func (a *App) closeResumeViewers(key, text string) {
	for _, tab := range a.windowWorkbenches() {
		record := tab.agentsView.history.record
		if record == nil || agentResumeKey(record.pluginID, record.agentID, record.sessionID) != key {
			continue
		}
		if record.continuing || strings.TrimSpace(record.conversation.prompt) == text {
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
		if conversation.sendWhenReady && conversation.canSendPrompt() {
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
	if record == nil || record.read {
		// Reading again starts the record over, in front of the live turns kept.
		conversation.transcript.DropRecorded()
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
	a.agentsView.history.record = nil
	a.agentsView.tab = agentsTabHistory
	a.agentsView.railTab = agentRailHistory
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
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		result := readResumeHistory(ctx, kernel, service, agent, id)
		return func(a *App) {
			if conversation.history != record || serial != record.serial || result == nil {
				return
			}
			a.applyResumeHistory(conversation, result)
		}
	})
}
