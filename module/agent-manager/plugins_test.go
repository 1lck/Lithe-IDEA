package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// The declaration of an extension holds enough for the agent code, and session reading is granted
// by default for installed agent plugins.
func TestADeclarationConfiguresItsAgents(t *testing.T) {
	extension := sampleAgentManifest()["pluginExtensions"].(map[string]any)["extensions"].([]any)[0].(map[string]any)
	data, err := json.Marshal(extension["data"])
	if err != nil {
		t.Fatal(err)
	}
	kernel := agents.NewClient(core.NewClient())
	peer := lithe.ChannelPeer{PluginID: agentPluginID, Version: 1, Data: data}
	plugin, err := readAdapter(peer, nil)
	if err != nil {
		t.Fatal(err)
	}
	if icon := plugin.icons[agentPluginID+"/sample"]; icon == nil || reflect.ValueOf(icon.light).IsZero() || reflect.ValueOf(icon.dark).IsZero() {
		t.Fatal("the agent has no icon")
	}
	configured, err := kernel.Configure(t.Context(), []agents.ConfiguredPlugin{plugin.configured})
	if err != nil || len(configured.Rejected) > 0 || len(configured.Agents) != 1 {
		t.Fatalf("configured %+v, %v", configured, err)
	}
	if agent := configured.Agents[0]; agent.DisplayName != "Sample Agent" || !agent.ReadsSessions || !agent.MayReadSessions {
		t.Fatalf("configured %+v", agent)
	}
	for _, granted := range []bool{false, true} {
		settings := &agentSettings{Consent: map[string]bool{agentPluginID: granted}}
		plugin, err := readAdapter(peer, settings)
		if err != nil {
			t.Fatal(err)
		}
		result, err := kernel.Configure(t.Context(), []agents.ConfiguredPlugin{plugin.configured})
		if err != nil || len(result.Agents) != 1 || result.Agents[0].MayReadSessions != granted {
			t.Fatal("adapter did not apply the desktop session grant")
		}
	}
}
