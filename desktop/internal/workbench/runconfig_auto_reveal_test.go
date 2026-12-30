package workbench

import (
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// A plugin chooses the saved configuration via ensureConfiguration. Neither
// a test process nor a one-mode rerun can infer another choice from opaque data.
func TestPluginScriptRunRefreshesAndSelectsMatchingRunConfiguration(t *testing.T) {
	manifest, pluginID := loadWorkspaceLaunchManifest(t)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	h.settleChain()
	a, p := h.app, h.app.project
	ensure := func(name, entry string, selectIt bool) pluginservice.RunEnsureResult {
		t.Helper()
		raw, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		result, err := runEnsureOffUI(t, h, pluginservice.RunEnsureRequest{
			PluginID: pluginID, Manifest: manifest, WorkspaceRoot: root,
			Type: "application", Name: name, Values: map[string]json.RawMessage{"entry": raw},
			MatchFields: []string{"entry"}, Select: selectIt, Start: "none",
		})
		if err != nil || result.ConfigurationID == "" {
			t.Fatalf("ensure %s: %+v, %v", name, result, err)
		}
		return result
	}
	main := ensure("Main", "pkg/main", true)
	sample := ensure("Sample", "pkg/sample", false)
	if !main.Created || !sample.Created || sample.ConfigurationID == main.ConfigurationID {
		t.Fatalf("expected distinct configurations: %+v, %+v", main, sample)
	}
	check := func(id, label string) {
		t.Helper()
		if cfg := p.titleConfiguration(); cfg == nil || cfg.ID != id || a.titleRunLabel() != label {
			t.Fatalf("title selection = %+v (%q), want %q (%q)", cfg, a.titleRunLabel(), id, label)
		}
	}
	check(main.ConfigurationID, "Main")
	a.chooseTitleConfiguration(p, "")
	if !p.runConfigs.currentFile {
		t.Fatal("expected Current File before selecting the saved entry")
	}
	reused := ensure("Renamed", "pkg/sample", true)
	if reused.Created || reused.ConfigurationID != sample.ConfigurationID {
		t.Fatalf("did not reuse Sample: %+v", reused)
	}
	check(sample.ConfigurationID, "Sample")

	launch := pluginservice.RunRerun{PluginID: pluginID, Function: "example.rerun", Workspace: root, Data: json.RawMessage(`{"target":"another"}`)}
	run := func(id, testID string, rerun pluginservice.RunRerun) {
		t.Helper()
		a.applyRunEvent(pluginservice.RunEvent{Type: pluginservice.RunStarted, PluginID: pluginID, Workspace: root, Label: "Other", RunID: id, TestRunID: testID, Rerun: &rerun})
		a.applyRunEvent(pluginservice.RunEvent{Type: pluginservice.RunExited, RunID: id, Workspace: root, PluginID: pluginID, TestRunID: testID})
	}
	run("one", "", launch)
	check(sample.ConfigurationID, "Sample")
	launch.AlternateData = json.RawMessage(`{"target":"another","debug":true}`)
	run("two", "test-1", launch)
	check(sample.ConfigurationID, "Sample")
	if len(p.runConfigs.recent) != 0 {
		t.Fatal("test process created a temporary launch")
	}
	run("three", "", launch)
	if p.runConfigs.temporary == nil || a.titleRunLabel() != "Other" {
		t.Fatal("independent paired launch was not offered")
	}
}
