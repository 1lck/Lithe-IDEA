package workbench

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

var errCLIModelsUnavailable = errors.New("updated agent CLI exited before reporting models")

// publishCLIRecoveries uses the projected notice because compact events keep
// only its kind. The serial binds the action to the original failure row.
func (a *App) publishCLIRecoveries(p *project, projections map[string]agents.ProjectionBatch) {
	if a.aiWindow == nil || p == nil {
		return
	}
	for session, projection := range projections {
		conversation := a.agentsView.conversation(session)
		if conversation == nil || conversation.agent.Update == nil || !conversation.agent.MayRun {
			continue
		}
		serial := projection.CLIUpdateNotice()
		t := conversation.transcript
		if serial <= conversation.cliUpdateNotice || conversation.cliPath == "" || t.AgentVersion == "" || t.Model == "" {
			continue
		}
		if !slices.ContainsFunc(t.Entries, func(entry agents.Entry) bool {
			return entry.Serial == serial && entry.Code == agents.CLIUpdateRequired
		}) {
			continue
		}
		conversation.cliUpdateNotice = serial
		a.aiWindow.ReportCLIRecovery(agents.CLIRecovery{
			Agent: conversation.agent.Key(), Workspace: p.root, Path: conversation.cliPath,
			Version: t.AgentVersion, Model: t.Model,
		})
	}
}

func (a *App) conversationCLIRecovery(p *project, conversation *agentConversation, entry agents.Entry) (agents.CLIRecovery, bool) {
	if a.aiWindow == nil || p == nil || entry.Code != agents.CLIUpdateRequired || entry.Serial != conversation.cliUpdateNotice {
		return agents.CLIRecovery{}, false
	}
	recovery, ok := a.aiWindow.CLIRecovery(conversation.agent.Key())
	t := conversation.transcript
	return recovery, ok && recovery.Workspace == p.root && recovery.Path == conversation.cliPath &&
		recovery.Version == t.AgentVersion && recovery.Model == t.Model
}

func (a *App) openCLIRecovery(recovery agents.CLIRecovery) {
	a.post(func(a *App) {
		if a.application == nil {
			return
		}
		if err := a.aiWindow.OpenCLIRecovery(a.application, recovery); err != nil {
			a.operationFailed("ai_window_open", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.manageFailed", map[string]string{"error": err.Error()}))
		}
	})
}

// checkUpdatedCLI starts the ordinary agent handshake with the new executable.
// The model settings come from that process, and no prompt or history is sent.
func (a *App) checkUpdatedCLI(ctx context.Context, run aiwindow.UpdateRun, version string) error {
	ctx, cancel := context.WithTimeout(ctx, agentCallTimeout)
	defer cancel()
	root := run.Recovery.Workspace
	if !a.trustEveryWorkspace {
		trust, err := toolchain.ReadWorkspaceTrust(ctx, a.kernel, a.globalToolchainRoot(), root)
		if err != nil {
			return err
		}
		if trust.State != core.WorkspaceTrusted {
			return errors.New("agent CLI model check requires a trusted workspace")
		}
	}
	kernel := a.agentKernel
	agent := agents.CatalogAgent{PluginID: run.Agent.PluginID, AgentID: run.Agent.AgentID, Tool: run.Agent.Tool}
	session, cursor, _, err := a.startAgentSession(ctx, kernel, a.plugins, agent, root, "", "", loginenv.Environ())
	if err != nil {
		return err
	}
	defer a.closeUnclaimedAgentSession(kernel, session)
	return waitUpdatedCLIModels(ctx, kernel, session, version, cursor)
}

func waitUpdatedCLIModels(ctx context.Context, kernel *agents.Client, session, version string, cursor uint64) error {
	transcript := agents.NewTranscript(session, "", "")
	for ctx.Err() == nil {
		batch, err := kernel.WaitProjected(ctx, cursor, time.Second.Milliseconds(), agentEventLimit, nil, map[string]uint64{session: transcript.Revision})
		if err != nil {
			return err
		}
		cursor = batch.Next
		projection, err := kernel.ReadProjection(ctx, session, transcript.Revision)
		if err != nil {
			return err
		}
		transcript.Install(projection)
		if !transcript.Live() {
			return errCLIModelsUnavailable
		}
		if setting := transcript.Setting("model"); transcript.AgentVersion == version && setting != nil && len(setting.Options) > 0 {
			return nil
		}
	}
	return ctx.Err()
}
