package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestFindScriptConfigurationAndPluginRunScriptPath(t *testing.T) {
	makeCfg := func(id, name, script string) core.RunConfiguration {
		raw, err := json.Marshal(map[string]any{
			"pluginID":      "example.python",
			"buildSystemID": "python",
			"type":          "python",
			"values": map[string]any{
				"targetKind": "script",
				"script":     script,
			},
		})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return core.RunConfiguration{
			ID:         id,
			Name:       name,
			Provider:   core.RunTypeProvider,
			Execution:  "application",
			Extensions: map[string]json.RawMessage{"build": raw},
		}
	}

	list := []core.RunConfiguration{
		makeCfg("user:script-1", "main", "pkg/a/main.py"),
		makeCfg("user:script-2", "sample", "pkg/b/sample.py"),
	}

	got := findScriptConfiguration(list, "./pkg/b/sample.py")
	if got == nil || got.ID != "user:script-2" {
		t.Fatalf("expected sample config, got %+v", got)
	}
	if miss := findScriptConfiguration(list, "other/script.py"); miss != nil {
		t.Fatalf("expected nil for unmatched script, got %+v", miss)
	}

	scriptEvent := pluginservice.RunEvent{
		Type: pluginservice.RunStarted,
		Rerun: &pluginservice.RunRerun{
			PluginID: "example.python",
			Function: "example.rerun",
			Data:     json.RawMessage(`{"kind":"script","name":"pkg/b/sample.py","path":"pkg/b/sample.py"}`),
		},
	}
	if p := pluginRunScriptPath(scriptEvent); p != "pkg/b/sample.py" {
		t.Fatalf("unexpected script path: %q", p)
	}

	testEvent := scriptEvent
	testEvent.TestRunID = "test-1"
	if p := pluginRunScriptPath(testEvent); p != "" {
		t.Fatalf("expected empty path for test run, got %q", p)
	}
}

func TestPluginScriptRunRefreshesAndSelectsMatchingRunConfiguration(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	pluginDir := filepath.Join(root, ".lithe", "run", "plugin")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	docPath := filepath.Join(pluginDir, "example.script.local.toml")
	initialDoc := `schemaVersion = 1

[plugin]
id = "example.script"
name = "Example Script"
author = "example"
repository = "https://github.com/example/example-script"
version = "1.0.0"
versionRequirement = ">=1.0.0"

[[configurations]]
id = "user:script-main"
name = "main"
provider = "build.run-type"
execution = "application"
args = []
cwd = "."
disabled = false

[configurations.extensions.build]
pluginID = "example.script"
buildSystemID = "script"
type = "script"

[configurations.extensions.build.values]
targetKind = "script"
script = "pkg/main.py"
`
	if err := os.WriteFile(docPath, []byte(initialDoc), 0o644); err != nil {
		t.Fatalf("write initial doc: %v", err)
	}

	h.open(root)
	h.settleChain()
	a, p := h.app, h.app.project
	if cfg := p.titleConfiguration(); cfg == nil || cfg.ID != "user:script-main" {
		t.Fatalf("initial title configuration = %+v, want user:script-main", cfg)
	}

	// Simulate a plugin adding a second script configuration on disk before emitting RunStarted.
	updatedDoc := initialDoc + `
[[configurations]]
id = "user:script-sample"
name = "sample"
provider = "build.run-type"
execution = "application"
args = ["--flag"]
cwd = "."
disabled = false

[configurations.extensions.build]
pluginID = "example.script"
buildSystemID = "script"
type = "script"

[configurations.extensions.build.values]
targetKind = "script"
script = "pkg/sample.py"
`
	if err := os.WriteFile(docPath, []byte(updatedDoc), 0o644); err != nil {
		t.Fatalf("write updated doc: %v", err)
	}

	// Switch to Current File first to verify script run exits Current File mode and selects sample.
	a.post(func(a *App) {
		a.chooseTitleConfiguration(p, "")
	})
	h.settleChain()
	if !p.runConfigs.currentFile {
		t.Fatal("expected currentFile to be true before script run")
	}

	a.post(func(a *App) {
		a.applyRunEvent(pluginservice.RunEvent{
			Type:      pluginservice.RunStarted,
			PluginID:  "example.script",
			Workspace: root,
			Label:     "pkg/sample.py",
			RunID:     "run-sample",
			Rerun: &pluginservice.RunRerun{
				PluginID:  "example.script",
				Function:  "example.rerun",
				Workspace: root,
				Data:      json.RawMessage(`{"kind":"script","name":"pkg/sample.py","path":"pkg/sample.py"}`),
			},
		})
	})
	h.settleChain()

	if p.runConfigs.currentFile {
		t.Fatal("expected script run to switch out of Current File mode")
	}
	if cfg := p.titleConfiguration(); cfg == nil || cfg.ID != "user:script-sample" {
		t.Fatalf("title configuration after script run = %+v, want user:script-sample", cfg)
	}
	if label := a.titleRunLabel(); label != "sample" {
		t.Fatalf("titleRunLabel = %q, want %q", label, "sample")
	}

	// A test run must not steal the selected configuration.
	a.post(func(a *App) {
		a.applyRunEvent(pluginservice.RunEvent{
			Type:      pluginservice.RunStarted,
			PluginID:  "example.script",
			Workspace: root,
			Label:     "pkg/main.py",
			RunID:     "run-test",
			TestRunID: "test-1",
			Rerun: &pluginservice.RunRerun{
				PluginID:  "example.script",
				Function:  "example.rerun",
				Workspace: root,
				Data:      json.RawMessage(`{"kind":"script","name":"pkg/main.py","path":"pkg/main.py"}`),
			},
		})
	})
	h.settleChain()
	if cfg := p.titleConfiguration(); cfg == nil || cfg.ID != "user:script-sample" {
		t.Fatalf("test run changed selected configuration to %+v", cfg)
	}

	// An unmatched script path must leave the current selection intact.
	a.post(func(a *App) {
		a.applyRunEvent(pluginservice.RunEvent{
			Type:      pluginservice.RunStarted,
			PluginID:  "example.script",
			Workspace: root,
			Label:     "pkg/untracked.py",
			RunID:     "run-untracked",
			Rerun: &pluginservice.RunRerun{
				PluginID:  "example.script",
				Function:  "example.rerun",
				Workspace: root,
				Data:      json.RawMessage(`{"kind":"script","name":"pkg/untracked.py","path":"pkg/untracked.py"}`),
			},
		})
	})
	h.settleChain()
	if cfg := p.titleConfiguration(); cfg == nil || cfg.ID != "user:script-sample" {
		t.Fatalf("unmatched script changed selected configuration to %+v", cfg)
	}
}
