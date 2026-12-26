package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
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
	plugin, err := readAdapter(peer)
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
}

func TestPackageToolWindowIconCompiles(t *testing.T) {
	raw, err := os.ReadFile("plugin.json.in")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		ID string `json:"id"`
		UI struct {
			ToolWindows []struct {
				Icon struct {
					Path     string `json:"path"`
					DarkPath string `json:"darkPath"`
					Mode     string `json:"mode"`
				} `json:"icon"`
			} `json:"toolWindows"`
		} `json:"ui"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.UI.ToolWindows) == 0 || manifest.UI.ToolWindows[0].Icon.Path == "" {
		t.Fatalf("plugin.json.in toolWindow icon missing: %+v", manifest.UI.ToolWindows)
	}
	decl := pluginicons.Declaration{
		Path:     manifest.UI.ToolWindows[0].Icon.Path,
		DarkPath: manifest.UI.ToolWindows[0].Icon.DarkPath,
		Mode:     manifest.UI.ToolWindows[0].Icon.Mode,
	}
	var cache pluginicons.Cache
	if err := cache.Read(manifest.ID, ".", decl); err != nil {
		t.Fatalf("compile tool window icon %+v: %v", decl, err)
	}
	icon, ok := cache.Lookup(manifest.ID, decl)
	if !ok {
		t.Fatal("compiled tool window icon not found in cache")
	}
	glyph := icon.For(false)
	if len(glyph.Commands) == 0 || glyph.Stroke <= 0 {
		t.Fatalf("compiled template icon = %+v, want stroked commands", glyph)
	}
}
