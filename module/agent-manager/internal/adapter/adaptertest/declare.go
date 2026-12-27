package adaptertest

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
)

// Declare is a plugin with agents as its extension declares them. What an agent must have and the test
// does not say is filled in: a name, a tool and a form.
func Declare(t testing.TB, id string, permissions []string, agents ...map[string]any) *adapter.Plugin {
	t.Helper()
	filled := make([]map[string]any, len(agents))
	for i, agent := range agents {
		filled[i] = map[string]any{"displayName": agent["id"], "tool": "sample"}
		if agent["native"] == nil {
			filled[i]["terminal"] = map[string]any{}
		}
		maps.Copy(filled[i], agent)
	}
	data, err := json.Marshal(map[string]any{"version": "1.0.0", "permissions": permissions, "agents": filled})
	if err != nil {
		t.Fatal(err)
	}
	plugin, err := adapter.Read(id, data)
	if err != nil {
		t.Fatal(err)
	}
	return plugin
}
