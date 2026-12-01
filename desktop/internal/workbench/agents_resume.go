package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// resumeSessionRecord routes a historical conversation to its recorded project, just as the
// management window does. A record without a directory uses the project already shown.
func (a *App) resumeSessionRecord(p *project, session agents.RecordedSession) {
	if session.Cwd != "" && (p == nil || !sameProjectRoot(session.Cwd, p.root)) {
		a.resumeFromAIWindow(aiwindow.Resume{PluginID: session.PluginID, AgentID: session.AgentID, SessionID: session.SessionID, Cwd: session.Cwd})
		return
	}
	a.resumeRecorded(p, session.PluginID, session.AgentID, session.SessionID)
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
