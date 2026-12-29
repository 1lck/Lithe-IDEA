package agentchat

import (
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// fixtureBatch applies a batch as the window does: the notifications, with the rows of the views they
// changed.
func fixtureBatch(v *agentsState, batch agents.EventBatch, now time.Time) {
	applyAgentBatch(v, fixtureViews(v, batch), now)
}

// fixtureViews is batch with what the views would answer after its events.
func fixtureViews(v *agentsState, batch agents.EventBatch) agents.EventBatch {
	batch.Views = map[string]agents.ViewUpdate{}
	for _, c := range v.conversations {
		view := *c.transcript
		view.Entries = slices.Clone(view.Entries)
		changed := false
		for _, e := range batch.Events {
			if e.Session == view.Session && e.Sequence > c.seen {
				agentstest.Event(&view, e.Event)
				changed = true
			}
		}
		if !changed {
			continue
		}
		batch.Views[view.Session] = agents.ViewUpdate{
			Reset: true, Revision: batch.Next, Rows: view.Entries, Header: &view.Header, Files: &view.Files, Room: true, Opening: view.Opening,
		}
	}
	return batch
}
