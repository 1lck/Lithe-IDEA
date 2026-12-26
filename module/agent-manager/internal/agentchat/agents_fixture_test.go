package agentchat

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// fixtureBatch applies a batch as the window does once Core answered it: the notifications, with
// the rows Core made of them.
func fixtureBatch(v *agentsState, batch agents.EventBatch, now time.Time) {
	applyAgentBatch(v, fixtureProjections(v, batch), now)
}

// fixtureProjections is batch with the rows Core would answer for its events.
func fixtureProjections(v *agentsState, batch agents.EventBatch) agents.EventBatch {
	batch.Projections = map[string]agents.ProjectionBatch{}
	for _, c := range v.conversations {
		view := *c.transcript
		view.Entries = slices.Clone(view.Entries)
		changed := false
		for _, e := range batch.Events {
			if e.Undecoded == nil && e.Session == view.Session && e.Sequence > c.seen {
				agentstest.Event(&view, e.Event)
				changed = true
			}
		}
		if !changed {
			continue
		}
		raw, err := json.Marshal(map[string]any{"Pages": []any{map[string]any{"reset": true, "revision": batch.Next, "rows": view.Entries, "header": view, "files": view.Files, "room": true, "opening": view.Opening}}})
		if err != nil {
			panic(err)
		}
		var update agents.ProjectionBatch
		if err = json.Unmarshal(raw, &update); err != nil {
			panic(err)
		}
		batch.Projections[view.Session] = update
	}
	return batch
}
