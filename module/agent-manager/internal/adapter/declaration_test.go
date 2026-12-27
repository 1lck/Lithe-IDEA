package adapter_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter/adaptertest"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

type object = map[string]any

// example is the agent of the contract that declares everything.
func example(t *testing.T) object {
	t.Helper()
	data, err := os.ReadFile(contractfixture.Path("fixtures/agents/agents.plugin.json"))
	var manifest struct{ Agents []object }
	if err = errors.Join(err, json.Unmarshal(data, &manifest)); err != nil {
		t.Fatal(err)
	}
	return manifest.Agents[0]
}

// at is the object at a path of names and the first items of lists.
func at(t *testing.T, value any, path []string) object {
	t.Helper()
	for {
		if list, ok := value.([]any); ok {
			value = list[0]
			continue
		}
		if len(path) == 0 {
			return value.(object)
		}
		value, path = value.(object)[path[0]], path[1:]
	}
}

func read(t *testing.T, data object) (*adapter.Plugin, error) {
	t.Helper()
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return adapter.Read("org.example", encoded)
}

func TestWhatThePluginDeclaresIsShown(t *testing.T) {
	everything := []string{agents.PermissionRun, agents.PermissionNative, agents.PermissionReadSessions, agents.PermissionConfiguration}
	plugins := adapter.New(nil)
	plugins.Configure([]*adapter.Plugin{
		adaptertest.Declare(t, "org.example", everything, object{"id": "plain"}, example(t)),
		adaptertest.Declare(t, "org.another", nil, example(t)),
	})
	want := agents.CatalogAgent{
		PluginID: "org.example", AgentID: "example", DisplayName: "Example Agent", Tool: "example-agent",
		Modes: []string{"native"}, Forms: []string{"conversation", "terminal"}, ReadsSessions: true, ChecksLatestVersion: true,
		MayRun: true, MayReadSessions: true, TerminalArguments: []string{}, Update: &agents.Update{Arguments: []string{"update"}},
		Install: &agents.Install{URL: "https://example.com/agent/install"}, SessionRootVariables: []string{"EXAMPLE_HOME"},
		Usage: &agents.UsageFeatures{RateLimits: true, ExchangeRates: true, CustomPrices: true, RateLimitAlerts: true},
	}
	catalog := plugins.Agents().Catalog()
	if len(catalog) != 3 || !reflect.DeepEqual(catalog[1], want) {
		t.Fatalf("catalog = %+v", catalog)
	}
	// A plugin that does not ask for a permission has its agents shown, and nothing is done with them.
	if other := catalog[0]; other.PluginID != "org.another" || other.MayRun || other.MayReadSessions || plugins.Agents().Find("org.another/example").MayConfigure {
		t.Fatalf("other = %+v", other)
	}
	if known := plugins.Agents().Find("org.example/example"); !known.MayConfigure || known.PluginVersion != "1.0.0" ||
		known.Declared.Configuration.Providers.ListKeptBy != agents.ListKeptByCLI {
		t.Fatalf("known = %+v", known)
	}
	if plain := catalog[2]; plain.AgentID != "plain" || plain.Install != nil || plain.Usage != nil || plain.Update != nil || !reflect.DeepEqual(plain.Forms, []string{"terminal"}) {
		t.Fatalf("plain = %+v", plain)
	}
}

func TestADeclarationThatBreaksARuleIsRefused(t *testing.T) {
	long := strings.Repeat("a", 65)
	for _, c := range []struct {
		// path leads to the object in which key is set to value.
		path, key string
		value     any
		broken    string
	}{
		{"", "id", "Example", "id"},
		{"", "id", "example-", "id"},
		{"", "displayName", " Example", "displayName"},
		{"", "displayName", long, "displayName"},
		{"", "tool", "org.example:", "tool"},
		{"", "unknown", true, "unknown"},
		{"native", "function", "Launch", "native.function"},
		{"native", "timeoutMilliseconds", 999, "native.timeoutMilliseconds"},
		{"native", "imageTypes", []string{"image/png", "image/png"}, "native.imageTypes"},
		{"terminal", "arguments", []string{"a\x00"}, "terminal.arguments"},
		{"terminal", "resumeArguments", []string{"--resume"}, "terminal.resumeArguments"},
		{"terminal", "resumeArguments", []string{"${sessionID}", "${other}"}, "terminal.resumeArguments"},
		{"update", "arguments", []string{}, "update.arguments"},
		{"latestVersion", "function", "", "latestVersion.function"},
		{"install", "url", "http://example.com", "install.url"},
		{"usage", "rateLimits", "a..b", "usage.rateLimits"},
		{"sessionSources", "id", "", "sessionSources[0].id"},
		{"sessionSources", "parserVersion", 1.5, "sessionSources[0].parserVersion"},
		{"sessionSources", "roots", []string{"/sessions"}, "sessionSources[0].roots"},
		{"sessionSources", "roots", []string{"${userHome}/../other"}, "sessionSources[0].roots"},
		{"sessionSources", "roots", []string{"${env:lower}/sessions"}, "sessionSources[0].roots"},
		{"sessionSources", "include", []string{"../*.jsonl"}, "sessionSources[0].include"},
		{"sessionSources", "format", "xml", "sessionSources[0].format"},
		{"sessionSources", "paged", true, "sessionSources[0].paged"},
		{"sessionSources", "scan", "", "sessionSources[0].scan"},
		{"configuration skills", "roots", []string{"${userHome}"}, "configuration.skills.roots"},
		{"configuration files", "id", "Main", "configuration.files"},
		{"configuration", "read", "", "configuration.edit"},
		{"configuration", "files", []any{}, "configuration.providers.read"},
		{"configuration mcpServers", "transports", []string{}, "configuration.mcpServers"},
		{"configuration mcpServers", "fields", []string{"other"}, "configuration.mcpServers"},
		{"configuration hooks", "events", object{}, "configuration.hooks"},
		{"configuration hooks events", "other", object{"event": "Other"}, "configuration.hooks"},
		{"configuration hooks events", "prompt-submit", object{"event": "TurnEnded"}, "configuration.hooks"},
		{"configuration hooks events turn-end", "matchers", object{"shell": "x"}, "configuration.hooks"},
		{"configuration hooks events before-tool", "matchers", object{"shell": "x", "edit": "x"}, "configuration.hooks"},
		{"configuration rules", "extension", ".md", "configuration.rules"},
		{"configuration commands", "fields", []string{"tools"}, "configuration.commands"},
		{"configuration providers", "edit", "", "configuration.providers.edit"},
		{"configuration providers", "operations", []string{"setProviderModels"}, "configuration.providers.operations"},
		{"configuration providers", "probes", []string{}, "configuration.providers.probes"},
		{"configuration providers", "listKeptBy", "nobody", "configuration.providers.listKeptBy"},
		{"configuration providers", "listKeptBy", "lithe", "configuration.providers.editsHeaders"},
	} {
		agent := example(t)
		at(t, agent, strings.Fields(c.path))[c.key] = c.value
		_, err := read(t, object{"version": "1.0.0", "agents": []object{agent}})
		var refused *adapter.Failure
		if !errors.As(err, &refused) || refused.Code != "plugin.manifest.invalid" || !strings.Contains(refused.Message, c.broken) || !strings.Contains(refused.Message, "agents[0]") {
			t.Errorf("%s %s = %v: got %v, want a refusal of %s", c.path, c.key, c.value, err, c.broken)
		}
	}
	for _, list := range [][]object{{example(t), example(t)}, make([]object, 9)} {
		for i := range list {
			if list[i] == nil {
				list[i] = example(t)
				list[i]["id"] = "agent-" + string(rune('a'+i))
			}
		}
		if _, err := read(t, object{"version": "1.0.0", "agents": list}); err == nil {
			t.Errorf("accepted %d agents", len(list))
		}
	}
}

func TestAPluginThatRunsItsCLI(t *testing.T) {
	agent := func(id string) object {
		return object{"id": id, "displayName": id, "tool": id, "native": object{}}
	}
	plugin, err := read(t, object{"version": "1.0.0", "cli": object{"version": 1, "update": true}, "agents": []object{agent("one"), agent("two")}})
	if err != nil || !plugin.CLI.Update || plugin.Agents[1].Native.Function != adapter.LeaseFunction {
		t.Fatalf("plugin = %+v, %v", plugin, err)
	}
	for name, change := range map[string]func(object){
		"without native": func(a object) { delete(a, "native") },
		"terminal":       func(a object) { a["terminal"] = object{} },
		"shared tool":    func(a object) { a["tool"] = "one" },
	} {
		two := agent("two")
		change(two)
		if _, err := read(t, object{"cli": object{"version": 1}, "agents": []object{agent("one"), two}}); err == nil {
			t.Errorf("accepted: %s", name)
		}
	}
	if _, err := read(t, object{"cli": object{"version": 2}, "agents": []object{agent("one")}}); err == nil {
		t.Error("accepted version 2")
	}
}
