package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

func TestSettingsConsumerPreferencesRoundTripAndConflicts(t *testing.T) {
	manifest := consumerPrefsManifest()
	sdkDefault := filepath.Join(t.TempDir(), "sdk-default")
	sdkOverride := filepath.Join(t.TempDir(), "sdk-override")
	writeSyntheticSDK(t, sdkDefault)
	overrideHome, overrideExe := writeSyntheticSDK(t, sdkOverride)
	t.Setenv("LITHE_TEST_CONSUMER_SDK_HOME", sdkDefault)

	instance := buildInstance{
		BuildInstance: core.BuildInstance{ID: "engine-root", Root: ".", BuildSystemID: consumerPrefsBuildSystemID},
		PluginID:      consumerPrefsPluginID,
		Manifest:      manifest,
	}
	consumerID := consumerPrefsPluginID + "/" + consumerPrefsBuildSystemID

	t.Run("read-only load creates no file; save writes local.yaml, refreshes open build options, and drives resolution", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		p.build.options.open = true
		p.build.options.instance = "engine-root"
		p.build.instances = []buildInstance{instance}
		p.build.options.runtimesGeneration = 1

		loader := settingsToolchains{app: h.app}
		snap, err := loader.LoadConsumerPreferences(ctx)
		if err != nil {
			t.Fatalf("LoadConsumerPreferences failed: %v", err)
		}
		localYAML := filepath.Join(p.root, ".lithe", "run", "local.yaml")
		if _, err := os.Stat(localYAML); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read-only load created %s: err=%v", localYAML, err)
		}
		if len(snap.Entries) != 1 || snap.Entries[0].ConsumerID != consumerID {
			t.Fatalf("entries = %+v, want %s", snap.Entries, consumerID)
		}

		updated, err := loader.SaveConsumerPreferences(ctx, snap, []toolchain.ConsumerPreferenceEdit{{
			ConsumerID: consumerID,
			ToolID:     consumerPrefsToolID,
			Value:      &core.ToolchainConsumerPreferenceValue{Fixed: &core.ToolchainFixed{Home: overrideHome}},
		}})
		if err != nil {
			t.Fatalf("SaveConsumerPreferences failed: %v", err)
		}
		h.app.drain()
		if len(updated.Entries) != 1 || updated.Entries[0].StoredKind != "home" || updated.Entries[0].StoredValue != overrideHome {
			t.Fatalf("updated entries = %+v, want home %q", updated.Entries, overrideHome)
		}
		if _, err := os.Stat(localYAML); err != nil {
			t.Fatalf("expected %s to exist after save: %v", localYAML, err)
		}
		if p.build.options.runtimesGeneration < 2 {
			t.Fatalf("runtimesGeneration = %d, want >= 2 after save", p.build.options.runtimesGeneration)
		}

		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutableWithTools failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(overrideExe) {
			t.Fatalf("resolved executable = %q, want saved override %q", exec.Executable, overrideExe)
		}

		// Reset clears the override back to unset.
		cleared, err := loader.SaveConsumerPreferences(ctx, updated, []toolchain.ConsumerPreferenceEdit{{
			ConsumerID: consumerID,
			ToolID:     consumerPrefsToolID,
			Value:      nil,
		}})
		if err != nil {
			t.Fatalf("reset SaveConsumerPreferences failed: %v", err)
		}
		if len(cleared.Entries) != 1 || cleared.Entries[0].StoredKind != "" {
			t.Fatalf("cleared entries = %+v, want empty stored kind", cleared.Entries)
		}
	})

	t.Run("preserves existing configurations and fails closed on external edit or project switch", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		localPath := writeLocalRunJSON(t, p.root, "local.yaml", map[string]any{
			"version": 2,
			"configurations": []any{
				map[string]any{
					"id":          "keep-config",
					"name":        "Keep",
					"kind":        "command",
					"executable":  "echo",
					"arguments":   []string{"hello"},
					"workingDir":  ".",
					"environment": map[string]any{},
				},
			},
			"toolchain": map[string]any{"preferences": map[string]any{"version": 1}},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		loader := settingsToolchains{app: h.app}
		snap, err := loader.LoadConsumerPreferences(ctx)
		if err != nil {
			t.Fatalf("LoadConsumerPreferences failed: %v", err)
		}

		saved, err := loader.SaveConsumerPreferences(ctx, snap, []toolchain.ConsumerPreferenceEdit{{
			ConsumerID: consumerID,
			ToolID:     consumerPrefsToolID,
			Value:      &core.ToolchainConsumerPreferenceValue{Fixed: &core.ToolchainFixed{Home: overrideHome}},
		}})
		if err != nil {
			t.Fatalf("SaveConsumerPreferences failed: %v", err)
		}
		raw, err := os.ReadFile(localPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(raw, []byte("keep-config")) {
			t.Fatalf("save dropped existing run configuration:\n%s", raw)
		}

		// External edit between load and save preserves disk bytes and returns conflict.
		externalBytes := []byte("version: 2\nconfigurations:\n  - id: external\n    name: External\n    kind: command\n    executable: echo\n    arguments: []\n    workingDir: .\n    environment: {}\n")
		if err := os.WriteFile(localPath, externalBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loader.SaveConsumerPreferences(ctx, saved, []toolchain.ConsumerPreferenceEdit{{
			ConsumerID: consumerID,
			ToolID:     consumerPrefsToolID,
			Value:      nil,
		}}); !errors.Is(err, toolchain.ErrConsumerPreferencesConflict) {
			t.Fatalf("external edit err = %v, want ErrConsumerPreferencesConflict", err)
		}
		after, err := os.ReadFile(localPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after, externalBytes) {
			t.Fatalf("conflicting save modified disk bytes:\ngot:\n%s\nwant:\n%s", after, externalBytes)
		}

		// Switching open project before save fails closed with ErrConsumerPreferencesConflict.
		otherRoot := t.TempDir()
		h.app.toolchainRoot.Store(&otherRoot)
		if _, err := loader.SaveConsumerPreferences(ctx, saved, []toolchain.ConsumerPreferenceEdit{{
			ConsumerID: consumerID,
			ToolID:     consumerPrefsToolID,
			Value:      &core.ToolchainConsumerPreferenceValue{Inherit: "workspace"},
		}}); !errors.Is(err, toolchain.ErrConsumerPreferencesConflict) {
			t.Fatalf("project switch err = %v, want ErrConsumerPreferencesConflict", err)
		}
	})
}

func TestConsumerToolPreferencesWriteLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	preferences, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, preferences.Dir())
	if err := preferences.Save(settingsFile, settings{Theme: themeDark}); err != nil {
		t.Fatal(err)
	}
	manifest := consumerPrefsManifest()
	sdkOverride := filepath.Join(t.TempDir(), "sdk-override")
	overrideHome, _ := writeSyntheticSDK(t, sdkOverride)

	client := core.NewClient()
	h := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: client}, Store: preferences, Languages: []string{"en"}})
	installConsumerPrefsPlugin(t, h, client, manifest)
	root := t.TempDir()
	h.open(root)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	loader := settingsToolchains{app: h.app}
	snap, err := loader.LoadConsumerPreferences(ctx)
	if err != nil {
		t.Fatalf("LoadConsumerPreferences failed: %v", err)
	}
	consumerID := consumerPrefsPluginID + "/" + consumerPrefsBuildSystemID
	if _, err := loader.SaveConsumerPreferences(ctx, snap, []toolchain.ConsumerPreferenceEdit{{
		ConsumerID: consumerID,
		ToolID:     consumerPrefsToolID,
		Value:      &core.ToolchainConsumerPreferenceValue{Fixed: &core.ToolchainFixed{Home: overrideHome}},
	}}); err != nil {
		t.Fatalf("SaveConsumerPreferences failed: %v", err)
	}
	h.settle()
	raw, err := json.Marshal(snap.StoredDocument())
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 {
		t.Fatal("expected stored document bytes")
	}
	if _, err := os.Stat(filepath.Join(root, ".lithe", "run", "local.yaml")); err != nil {
		t.Fatalf("expected workspace local.yaml to be written: %v", err)
	}
}
