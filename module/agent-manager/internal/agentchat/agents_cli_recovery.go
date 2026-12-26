package agentchat

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

var errCLIModelsUnavailable = errors.New("updated agent CLI exited before reporting models")

// publishCLIRecoveries uses the projected notice because compact events keep
// only its kind. The serial binds the action to the original failure row.
func (a *Chat) publishCLIRecoveries(p *Project, projections map[string]agents.ProjectionBatch) {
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
			Agent: conversation.agent.Key(), Workspace: p.Root, Path: conversation.cliPath,
			Version: t.AgentVersion, Model: t.Model,
		})
	}
}

func (a *Chat) conversationCLIRecovery(p *Project, conversation *Conversation, entry agents.Entry) (agents.CLIRecovery, bool) {
	if a.aiWindow == nil || p == nil || entry.Code != agents.CLIUpdateRequired || entry.Serial != conversation.cliUpdateNotice {
		return agents.CLIRecovery{}, false
	}
	recovery, ok := a.aiWindow.CLIRecovery(conversation.agent.Key())
	t := conversation.transcript
	return recovery, ok && recovery.Workspace == p.Root && recovery.Path == conversation.cliPath &&
		recovery.Version == t.AgentVersion && recovery.Model == t.Model
}

// CheckCLI starts the ordinary agent handshake with an updated executable that says it is version,
// in the workspace root. The model settings come from that process, and no prompt or history is
// sent. It runs away from the window thread.
func (a *Chat) CheckCLI(ctx context.Context, agent agents.CatalogAgent, root, version string) error {
	ctx, cancel := context.WithTimeout(ctx, agentCallTimeout)
	defer cancel()
	kernel := a.agentKernel
	session, cursor, _, err := a.startAgentSession(ctx, kernel, a.host.Backends(), agent, root, "", "", loginenv.Environ())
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
