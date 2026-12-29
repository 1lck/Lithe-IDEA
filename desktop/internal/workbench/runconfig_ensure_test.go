package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func loadWorkspaceLaunchManifest(t *testing.T) (json.RawMessage, string) {
	t.Helper()
	raw, err := os.ReadFile(contractfixture.Path("fixtures/run-configuration-types/workspace-launch.plugin.json"))
	if err != nil {
		t.Fatalf("read workspace-launch fixture: %v", err)
	}
	var meta struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil || meta.ID == "" {
		t.Fatalf("decode manifest id: %v", err)
	}
	return json.RawMessage(raw), meta.ID
}

func runEnsureOffUI(t *testing.T, h *harness, req pluginservice.RunEnsureRequest) (pluginservice.RunEnsureResult, error) {
	t.Helper()
	type outcome struct {
		res pluginservice.RunEnsureResult
		err error
	}
	done := make(chan outcome, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		res, err := h.app.ensurePluginRunConfiguration(ctx, req)
		done <- outcome{res: res, err: err}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case out := <-done:
			h.settleChain()
			return out.res, out.err
		default:
			h.pumpFrame()
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for ensurePluginRunConfiguration")
			}
		}
	}
}

func TestEnsurePluginRunConfigurationCreatesSelectsReusesAndPreservesPreferredVariant(t *testing.T) {
	manifest, pluginID := loadWorkspaceLaunchManifest(t)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	h.settleChain()
	a, p := h.app, h.app.project

	// Switch to Current File first so we verify select:true exits Current File mode.
	a.post(func(a *App) { a.chooseTitleConfiguration(p, "") })
	h.settleChain()
	if !p.runConfigs.currentFile {
		t.Fatal("expected currentFile to be true before ensure")
	}

	first, err := runEnsureOffUI(t, h, pluginservice.RunEnsureRequest{
		PluginID:      pluginID,
		Manifest:      manifest,
		WorkspaceRoot: root,
		Type:          "application",
		Name:          "Alpha",
		Values: map[string]json.RawMessage{
			"entry":  json.RawMessage(`"demo.Alpha"`),
			"module": json.RawMessage(`"core"`),
		},
		MatchFields: []string{"entry"},
		Select:      true,
		Start:       "none",
	})
	if err != nil {
		t.Fatalf("first ensure: %v", err)
	}
	if !first.Created || first.ConfigurationID == "" {
		t.Fatalf("first ensure = %+v, want created configuration", first)
	}
	if p.runConfigs.currentFile {
		t.Fatal("expected select:true to exit Current File mode")
	}
	if cfg := p.titleConfiguration(); cfg == nil || cfg.ID != first.ConfigurationID {
		t.Fatalf("titleConfiguration = %+v, want %s", cfg, first.ConfigurationID)
	}
	if label := a.titleRunLabel(); label != "Alpha" {
		t.Fatalf("titleRunLabel = %q, want %q", label, "Alpha")
	}

	// Edit the saved configuration (custom name & args) on disk via Core, then re-ensure.
	saved, err := h.app.kernel.SaveRunConfiguration(context.Background(), core.RunConfigurationSave{
		Root:            root,
		Provider:        core.RunTypeProvider,
		RunType:         &core.RunTypeKey{PluginID: pluginID, BuildSystemID: "@plugin", Type: "application"},
		ConfigurationID: first.ConfigurationID,
		Values: map[string]json.RawMessage{
			"name":             json.RawMessage(`"Alpha (Dev)"`),
			"workingDirectory": json.RawMessage(`"."`),
			"field:entry":      json.RawMessage(`"demo.Alpha"`),
			"field:module":     json.RawMessage(`"custom-mod"`),
			"programArguments": json.RawMessage(`"--env dev"`),
		},
		RunTypePlugins: &core.RunTypePlugins{Plugins: []core.RunTypePlugin{{Manifest: manifest}}},
	})
	if err != nil || saved.Status != "saved" {
		t.Fatalf("save edited config: status=%q err=%v errors=%+v", saved.Status, err, saved.Errors)
	}
	if err := applyRunConfigChanges(context.Background(), root, saved.Changes); err != nil {
		t.Fatalf("apply edited config: %v", err)
	}

	reused, err := runEnsureOffUI(t, h, pluginservice.RunEnsureRequest{
		PluginID:      pluginID,
		Manifest:      manifest,
		WorkspaceRoot: root,
		Type:          "application",
		Name:          "Alpha",
		Values: map[string]json.RawMessage{
			"entry":  json.RawMessage(`"demo.Alpha"`),
			"module": json.RawMessage(`"core"`),
		},
		MatchFields: []string{"entry"},
		Select:      true,
		Start:       "none",
	})
	if err != nil {
		t.Fatalf("reused ensure: %v", err)
	}
	if reused.Created || reused.ConfigurationID != first.ConfigurationID {
		t.Fatalf("reused ensure = %+v, want reused %s", reused, first.ConfigurationID)
	}
	cfg := p.titleConfiguration()
	if cfg == nil || cfg.Name != "Alpha (Dev)" || len(cfg.Args) != 2 || cfg.Args[0] != "--env" || cfg.Args[1] != "dev" {
		t.Fatalf("reused config did not preserve user edits: %+v", cfg)
	}

	// Create a second variant targeting the same entry ("Alpha (Prod)"), select it, and
	// verify ensure keeps the selected variant rather than snapping back to Alpha (Dev).
	secondSave, err := h.app.kernel.SaveRunConfiguration(context.Background(), core.RunConfigurationSave{
		Root:     root,
		Provider: core.RunTypeProvider,
		RunType:  &core.RunTypeKey{PluginID: pluginID, BuildSystemID: "@plugin", Type: "application"},
		Values: map[string]json.RawMessage{
			"name":             json.RawMessage(`"Alpha (Prod)"`),
			"workingDirectory": json.RawMessage(`"."`),
			"field:entry":      json.RawMessage(`"demo.Alpha"`),
			"field:module":     json.RawMessage(`"prod-mod"`),
		},
		RunTypePlugins: &core.RunTypePlugins{Plugins: []core.RunTypePlugin{{Manifest: manifest}}},
	})
	if err != nil || secondSave.Status != "saved" {
		t.Fatalf("save second variant: status=%q err=%v", secondSave.Status, err)
	}
	if err := applyRunConfigChanges(context.Background(), root, secondSave.Changes); err != nil {
		t.Fatalf("apply second variant: %v", err)
	}
	a.post(func(a *App) {
		p.runConfigs.reveal = secondSave.ID
		a.refreshRunConfigurations(p)
	})
	h.settleChain()
	if cfg := p.titleConfiguration(); cfg == nil || cfg.ID != secondSave.ID {
		t.Fatalf("expected second variant %s selected, got %+v", secondSave.ID, cfg)
	}

	kept, err := runEnsureOffUI(t, h, pluginservice.RunEnsureRequest{
		PluginID:      pluginID,
		Manifest:      manifest,
		WorkspaceRoot: root,
		Type:          "application",
		Name:          "Alpha",
		Values: map[string]json.RawMessage{
			"entry": json.RawMessage(`"demo.Alpha"`),
		},
		MatchFields: []string{"entry"},
		Select:      true,
		Start:       "none",
	})
	if err != nil {
		t.Fatalf("kept variant ensure: %v", err)
	}
	if kept.Created || kept.ConfigurationID != secondSave.ID {
		t.Fatalf("kept variant = %+v, want %s", kept, secondSave.ID)
	}
	if cfg := p.titleConfiguration(); cfg == nil || cfg.ID != secondSave.ID {
		t.Fatalf("titleConfiguration snapped away from preferred variant: %+v", cfg)
	}
}

func TestEnsurePluginRunConfigurationRefusesUntrustedStartAndForeignTypes(t *testing.T) {
	manifest, pluginID := loadWorkspaceLaunchManifest(t)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	h.settleChain()

	// Foreign plugin ID cannot ensure another plugin's declared type.
	_, err := runEnsureOffUI(t, h, pluginservice.RunEnsureRequest{
		PluginID:      "dev.lithe.test.foreign",
		Manifest:      manifest,
		WorkspaceRoot: root,
		Type:          "application",
		Values:        map[string]json.RawMessage{"entry": json.RawMessage(`"demo.Start"`)},
		Select:        true,
		Start:         "none",
	})
	var hostErr *pluginservice.HostError
	if !errors.As(err, &hostErr) || hostErr.Code != pluginservice.CodeNotFound {
		t.Fatalf("foreign type error = %v, want HostError(%s)", err, pluginservice.CodeNotFound)
	}

	// Untrusted workspace must refuse start:"run" before creating any file.
	h.app.post(func(a *App) { a.openProjectWithTrust(root, false) })
	h.settleChain()
	if !h.app.project.safeMode() {
		t.Fatal("expected project to be in safe mode")
	}
	_, err = runEnsureOffUI(t, h, pluginservice.RunEnsureRequest{
		PluginID:      pluginID,
		Manifest:      manifest,
		WorkspaceRoot: root,
		Type:          "application",
		Values:        map[string]json.RawMessage{"entry": json.RawMessage(`"demo.Start"`)},
		Select:        true,
		Start:         "run",
	})
	if !errors.As(err, &hostErr) || hostErr.Code != pluginservice.CodePreconditionFailed {
		t.Fatalf("untrusted start error = %v, want HostError(%s)", err, pluginservice.CodePreconditionFailed)
	}
	if _, statErr := os.Stat(filepath.Join(root, ".lithe", "run", "plugin", pluginID+".local.toml")); !os.IsNotExist(statErr) {
		t.Fatalf("untrusted start must not write plugin run configuration, stat err = %v", statErr)
	}
}
