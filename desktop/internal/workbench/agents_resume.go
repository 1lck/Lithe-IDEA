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

// readResumeHistory captures the tail before the CLI resumes writing. History stays separate
// from live turns, whose numbering starts again and whose pending prompts must be real sends.
// Only the UI callback localizes failures and publishes the presentation state.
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
		result.page, result.err = kernel.Page(ctx, result.session.Agent, result.session.Path, result.session.ReadBytes, result.session.ReadBytes, true)
	}
	return result
}

func (a *App) applyResumeHistory(record *agentRecord, result *agentResumeHistory) {
	generation := record.generation
	*record = *newAgentRecord(result.session)
	record.generation = generation
	record.tail, record.before, record.towardStart = true, true, true
	record.low, record.next, record.done = record.size, record.size, true
	a.applyRecordPages(record, result.page, true, result.err)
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

// retryRecordMetadata retries the lookup as well as the tail read when the first lookup failed.
func (a *App) retryRecordMetadata(p *project, record *agentRecord) {
	if record.loading || a.agentKernel == nil || p == nil {
		return
	}
	for _, conversation := range a.agentsView.conversations {
		if conversation.history == record && len(conversation.transcript.Entries) > 0 {
			a.refreshRecordHistory(p)
			return
		}
	}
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
	record.loading, record.failure = true, ""
	record.generation++
	generation := record.generation
	kernel, service, id := a.agentKernel, a.plugins, record.sessionID
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		result := readResumeHistory(ctx, kernel, service, agent, id)
		return func(a *App) {
			if !a.recordOpen(record) || generation != record.generation || result == nil {
				return
			}
			a.applyResumeHistory(record, result)
		}
	})
}
