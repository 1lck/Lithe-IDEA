package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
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

func TestPackageZhHansUILocalizationValidatesAndApplies(t *testing.T) {
	raw, err := os.ReadFile("plugin.json.in")
	if err != nil {
		t.Fatal(err)
	}
	manifest := json.RawMessage(bytesReplaceBackend(raw))
	zh, err := os.ReadFile("l10n/zh-Hans.json")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := core.NewClient().InstalledContributionsLocalized(t.Context(), []core.InstalledPluginManifest{{
		PluginID:      "dev.lithe.agent-manager",
		Manifest:      manifest,
		Localizations: map[string]string{"l10n/zh-Hans.json": string(zh)},
	}}, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Rejected) > 0 {
		t.Fatalf("manifest rejected: %+v", catalog.Rejected)
	}
	if len(catalog.Localizations) != 1 || catalog.Localizations[0].Applied == nil || *catalog.Localizations[0].Applied != "l10n/zh-Hans.json" || len(catalog.Localizations[0].Rejected) > 0 {
		t.Fatalf("unexpected localization report: %+v", catalog.Localizations)
	}
	if len(catalog.ToolWindows) != 1 || catalog.ToolWindows[0].Title != "Agents（Lithe Agent Manager）" {
		t.Fatalf("toolWindows = %+v", catalog.ToolWindows)
	}
	if len(catalog.Windows) != 1 || catalog.Windows[0].Title != "AI 管理" {
		t.Fatalf("windows = %+v", catalog.Windows)
	}
	if len(catalog.CommitActions) != 1 || catalog.CommitActions[0].Title != "生成提交信息（Lithe Agent Manager）" {
		t.Fatalf("commitActions = %+v", catalog.CommitActions)
	}
	foundManage := false
	for _, cmd := range catalog.ToolCommands {
		if cmd.ID == "dev.lithe.agent-manager.open" && cmd.Title == "AI 管理（Lithe Agent Manager）" {
			foundManage = true
		}
	}
	if !foundManage {
		t.Fatalf("localized AI management command missing: %+v", catalog.ToolCommands)
	}
}

func bytesReplaceBackend(raw []byte) []byte {
	return bytes.ReplaceAll(raw, []byte("@BACKEND@"), []byte("bin/agent-manager"))
}
