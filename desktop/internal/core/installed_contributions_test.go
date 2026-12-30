package core

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// The binding sends every case of Core's shared contribution catalog fixture and must decode
// Core's answer field for field: a field Core emits that the binding does not declare fails the
// strict decode of the expected response.
func TestInstalledContributionsFollowTheSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/installed-contributions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Plugins []InstalledPluginManifest `json:"plugins"`
			} `json:"request"`
			Response json.RawMessage `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the fixture has no cases")
	}
	client := NewClient()
	for _, item := range fixture.Cases {
		decoder := json.NewDecoder(bytes.NewReader(item.Response))
		decoder.DisallowUnknownFields()
		var want InstalledContributions
		if err := decoder.Decode(&want); err != nil {
			t.Fatalf("%s: the binding does not declare Core's answer: %v", item.Name, err)
		}
		got, err := client.InstalledContributionsOf(testContext(t), item.Request.Plugins)
		if err != nil {
			t.Fatalf("%s: %v", item.Name, err)
		}
		// Encoding compacts the raw features and defaults, which the fixture indents.
		gotJSON, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		wantJSON, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(gotJSON, wantJSON) {
			t.Fatalf("%s:\ngot  %s\nwant %s", item.Name, gotJSON, wantJSON)
		}
	}
}

// No installed plugin still sends an empty list, which Core answers with empty lists.
func TestInstalledContributionsOfNothing(t *testing.T) {
	got, err := NewClient().InstalledContributionsOf(testContext(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Plugins) != 0 || len(got.Summaries) != 0 || len(got.Rejected) != 0 {
		t.Fatalf("contributions = %+v", got)
	}
}

// A rejection names the plugin, the code and the field Core reported.
func TestManifestRejectionNamesThePlugin(t *testing.T) {
	var rejection ManifestRejection
	rejection.Error.Code, rejection.Error.Message, rejection.Error.Field = "invalid_manifest", "unknown field", "ui"
	if got := rejection.Err("dev.lithe.test").Error(); got != "plugin dev.lithe.test manifest rejected: invalid_manifest at ui: unknown field" {
		t.Fatalf("error = %q", got)
	}
}

func TestInstalledContributionsLocalizedAgentsAndBuildSystems(t *testing.T) {
	const pluginID = "dev.lithe.test.fulll10n"
	manifest := json.RawMessage(`{
  "schemaVersion": 0,
  "id": "` + pluginID + `",
  "displayName": "Full L10n",
  "version": "0.1.0",
  "pluginAPIVersion": 0,
  "requires": { "ui": 0, "agents": 0, "backend": 0, "buildSystems": 0, "buildProviders": 0 },
  "requiresTools": ["sample-agent"],
  "vendor": { "id": "dev.lithe", "displayName": "Lithe", "signatureRequirement": "publisherPackage" },
  "permissions": ["ui.contribute", "agents.run", "backend.launch", "process.build", "languageServer.launch"],
  "activationEvents": [
    "onView:` + pluginID + `.panel",
    "onCommand:` + pluginID + `.open",
    "onBuildSystem:sample"
  ],
  "ui": {
    "toolWindows": [{
      "id": "` + pluginID + `.panel",
      "title": "Sample Panel",
      "placement": "right",
      "text": "hello"
    }],
    "commands": [{
      "id": "` + pluginID + `.open",
      "title": "Open Panel",
      "toolWindowID": "` + pluginID + `.panel",
      "placements": ["commandPalette"]
    }]
  },
  "agents": [{
    "id": "alpha",
    "displayName": "Alpha Agent",
    "tool": "sample-agent",
    "terminal": { "arguments": [] }
  }],
  "buildSystems": [{
    "id": "sample",
    "displayName": "Sample Build",
    "detection": { "markers": ["sample.build"] },
    "invocation": { "executables": [{ "kind": "command", "command": "sample" }] },
    "provider": {
      "launch": { "kind": "systemCommand", "commands": ["sample-provider"] },
      "executesProjectCode": false,
      "mayUseNetwork": false
    },
    "model": { "source": "provider" },
    "tasks": [
      { "id": "build", "displayName": "Build", "group": "build", "scopes": ["workspace"], "source": "provider", "arguments": [] },
      { "id": "verify", "displayName": "Verify", "group": "verification", "scopes": ["workspace"], "source": "provider", "arguments": [] }
    ],
    "run": [{
      "id": "serve",
      "source": "provider",
      "name": "Serve App",
      "fromTargets": { "tags": ["application"] },
      "arguments": [],
      "execution": "service"
    }]
  }],
  "backend": { "launch": { "kind": "packaged", "path": "bin/backend" } }
}`)

	client, ctx := NewClient(), testContext(t)
	baseline, err := client.InstalledContributionsOf(ctx, []InstalledPluginManifest{{PluginID: pluginID, Manifest: manifest}})
	if err != nil {
		t.Fatal(err)
	}
	if len(baseline.AgentPlugins) != 1 || len(baseline.AgentPlugins[0].AgentDisplayNames) != 0 {
		t.Fatalf("baseline agentDisplayNames = %+v, want omitted", baseline.AgentPlugins)
	}

	validZhHans := `{
  "ui": {
    "toolWindows": { "` + pluginID + `.panel": { "title": "示例面板" } },
    "commands": { "` + pluginID + `.open": { "title": "打开面板" } }
  },
  "agents": { "alpha": { "displayName": "阿尔法智能体" } },
  "buildSystems": {
    "sample": {
      "displayName": "示例构建",
      "run": { "serve": { "name": "启动服务" } },
      "tasks": { "build": { "displayName": "编译" } }
    }
  }
}`
	brokenRegional := `{"buildSystems":{"sample":{"tasks":{"missing":{"displayName":"无效"}}}}}`
	localized, err := client.InstalledContributionsLocalized(ctx, []InstalledPluginManifest{{
		PluginID: pluginID,
		Manifest: manifest,
		Localizations: map[string]string{
			"l10n/zh-Hans-CN.json": brokenRegional,
			"l10n/zh-Hans.json":    validZhHans,
		},
	}}, "zh-Hans-CN")
	if err != nil {
		t.Fatal(err)
	}
	if len(localized.Localizations) != 1 || localized.Localizations[0].Applied == nil || *localized.Localizations[0].Applied != "l10n/zh-Hans.json" {
		t.Fatalf("localizations = %+v, want zh-Hans applied", localized.Localizations)
	}
	if len(localized.Localizations[0].Rejected) != 1 || localized.Localizations[0].Rejected[0].Error.Code != "plugin.build.invalidLocalization" {
		t.Fatalf("rejected = %+v, want plugin.build.invalidLocalization", localized.Localizations[0].Rejected)
	}
	if localized.ToolWindows[0].Title != "示例面板" || localized.ToolCommands[0].Title != "打开面板" {
		t.Fatalf("ui titles = (%q, %q)", localized.ToolWindows[0].Title, localized.ToolCommands[0].Title)
	}
	if got := localized.AgentPlugins[0].AgentDisplayNames["alpha"]; got != "阿尔法智能体" {
		t.Fatalf("agentDisplayNames[alpha] = %q, want 阿尔法智能体", got)
	}
	bs := localized.Plugins[0].BuildSystems[0]
	if bs.DisplayName != "示例构建" || bs.Runs[0].Name != "启动服务" || bs.Tasks[0].DisplayName != "编译" || bs.Tasks[1].DisplayName != "Verify" {
		t.Fatalf("buildSystem = %+v", bs)
	}
	capTitle := func(kind, id string) string {
		for _, c := range localized.Summaries[0].Capabilities {
			if c.Kind == kind && c.ID == id {
				return c.Title
			}
		}
		return ""
	}
	if capTitle("agent", "alpha") != "阿尔法智能体" || capTitle("buildSystem", "sample") != "示例构建" ||
		capTitle("toolWindow", pluginID+".panel") != "示例面板" || capTitle("command", pluginID+".open") != "打开面板" {
		t.Fatalf("summaries capabilities = %+v", localized.Summaries[0].Capabilities)
	}

	// An invalid agents section rejects the whole file and falls back to manifest text.
	badAgent := `{"ui":{"toolWindows":{"` + pluginID + `.panel":{"title":"拒绝"}}},"agents":{"alpha":{"displayName":""}}}`
	refused, err := client.InstalledContributionsLocalized(ctx, []InstalledPluginManifest{{
		PluginID:      pluginID,
		Manifest:      manifest,
		Localizations: map[string]string{"l10n/zh.json": badAgent},
	}}, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if refused.Localizations[0].Applied != nil || len(refused.Localizations[0].Rejected) != 1 ||
		refused.Localizations[0].Rejected[0].Error.Code != "plugin.ui.invalidLocalization" {
		t.Fatalf("refused = %+v, want plugin.ui.invalidLocalization", refused.Localizations)
	}
	if refused.ToolWindows[0].Title != "Sample Panel" || refused.Plugins[0].BuildSystems[0].DisplayName != "Sample Build" ||
		len(refused.AgentPlugins[0].AgentDisplayNames) != 0 {
		t.Fatalf("fallback failed: tool=%q build=%q agents=%+v",
			refused.ToolWindows[0].Title, refused.Plugins[0].BuildSystems[0].DisplayName, refused.AgentPlugins[0].AgentDisplayNames)
	}
}
