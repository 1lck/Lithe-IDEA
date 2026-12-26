package agentchat

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/aiwindow"
)

func TestAgentCLIRecoveryRequiresTheProjectedCompatibilityNotice(t *testing.T) {
	agent := agents.CatalogAgent{
		PluginID: "dev.lithe.test.agent", AgentID: "sample", MayRun: true,
		Update: &agents.Update{Arguments: []string{"update"}},
	}
	transcript := agents.NewTranscript("sample-session", agent.PluginID, agent.AgentID)
	transcript.AgentVersion = "1.4.0"
	transcript.Model = "sample-model"
	conversation := &Conversation{agent: agent, transcript: transcript, cliPath: "/example/bin/sample"}
	app := &Chat{aiWindow: aiwindow.NewController(aiwindow.WindowOptions{})}
	app.agentsView.conversations = []*Conversation{conversation}
	project := &Project{Root: "/example/project"}
	for i, code := range []string{"failed", agents.CLIUpdateRequired} {
		sequence := uint64(i + 1)
		batch := fixtureProjections(&app.agentsView, agents.EventBatch{Next: sequence, Events: []agents.SessionEvent{
			{Sequence: sequence, Session: transcript.Session, Event: agents.Event{Kind: "notice", Code: code, Text: "Model unavailable", Level: "warning"}},
		}})
		applyAgentBatch(&app.agentsView, batch, time.Time{})
		app.publishCLIRecoveries(project, batch.Projections)
		entry := transcript.Entries[len(transcript.Entries)-1]
		recovery, ok := app.conversationCLIRecovery(project, conversation, entry)
		if i == 0 && ok {
			t.Fatal("a generic failure opened recovery")
		}
		if i == 1 && (!ok || recovery.Workspace != project.Root || recovery.Model != transcript.Model || recovery.Path != conversation.cliPath) {
			t.Fatalf("update action was not tied to the diagnosed CLI: %+v, %v", recovery, ok)
		}
	}
	transcript.Model = "other-model"
	if _, ok := app.conversationCLIRecovery(project, conversation, transcript.Entries[len(transcript.Entries)-1]); ok {
		t.Fatal("the old notice offered an update after changing models")
	}
}

type recoveryCheckCore struct {
	reads int
}

func (c *recoveryCheckCore) Execute(_ context.Context, method string, _ any, out any) error {
	switch method {
	case "agents.waitEvents":
		c.reads++
		return json.Unmarshal([]byte(`{"next":1}`), out)
	case "agents.projection":
		switch c.reads {
		case 1:
			return json.Unmarshal([]byte(`{"revision":1,"reset":true,"header":{"agentVersion":"1.4.0","configOptions":[{"category":"model","options":[{"value":"older"}]}]}}`), out)
		case 2:
			return json.Unmarshal([]byte(`{"revision":2,"header":{"agentVersion":"1.5.0"}}`), out)
		default:
			return json.Unmarshal([]byte(`{"revision":3,"header":{"agentVersion":"1.5.0","configOptions":[{"category":"model","options":[{"value":"sample-model"}]}]}}`), out)
		}
	}
	return nil
}

func TestAgentCLIRecoveryWaitsForModelsFromTheUpdatedCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	core := &recoveryCheckCore{}
	if err := waitUpdatedCLIModels(ctx, agents.NewClient(core), "sample", "1.5.0", 0); err != nil {
		t.Fatal(err)
	}
	if core.reads != 3 {
		t.Fatalf("checked %d updates, want to wait for the new CLI and its model list", core.reads)
	}
}
