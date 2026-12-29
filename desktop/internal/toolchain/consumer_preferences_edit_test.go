package toolchain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func consumerDiscoveryManifest(id, name string, invocation map[string]any) json.RawMessage {
	raw, err := json.Marshal(map[string]any{
		"id": id,
		"buildSystems": []any{
			map[string]any{
				"id":          "engine",
				"displayName": name,
				"invocation":  invocation,
			},
		},
	})
	if err != nil {
		panic(err)
	}
	return raw
}

func TestDiscoverConsumersCoversExecutablesAndRuntimeDependencies(t *testing.T) {
	tools := []Tool{
		{ID: "dev.lithe.test.a:sdk", PluginID: "dev.lithe.test.a"},
		{ID: "dev.lithe.test.b:vm", PluginID: "dev.lithe.test.b"},
		{ID: "dev.lithe.test.c:cli", PluginID: "dev.lithe.test.c"},
	}
	manifests := []json.RawMessage{
		consumerDiscoveryManifest("dev.lithe.test.a", "Alpha Engine", map[string]any{
			"executables": []any{
				map[string]any{"kind": "toolchain", "toolchainID": "dev.lithe.test.a:sdk"},
				map[string]any{"kind": "command", "command": "alpha"},
			},
		}),
		consumerDiscoveryManifest("dev.lithe.test.b", "Beta Engine", map[string]any{
			"runtimeDependencies": []any{
				map[string]any{"id": "dev.lithe.test.b:vm"},
				map[string]any{
					"id": "wrapper",
					"executables": []any{
						map[string]any{"kind": "toolchain", "toolchainID": "dev.lithe.test.c:cli"},
					},
				},
			},
		}),
	}
	got := DiscoverConsumers(manifests, tools)
	if len(got) != 2 {
		t.Fatalf("DiscoverConsumers count = %d, want 2: %+v", len(got), got)
	}
	if got[0].ID != "dev.lithe.test.a/engine" || !slices.Equal(got[0].ToolIDs, []string{"dev.lithe.test.a:sdk"}) {
		t.Fatalf("first consumer = %+v", got[0])
	}
	wantBetaTools := []string{"dev.lithe.test.b:vm", "dev.lithe.test.c:cli"}
	if got[1].ID != "dev.lithe.test.b/engine" || !slices.Equal(got[1].ToolIDs, wantBetaTools) {
		t.Fatalf("second consumer = %+v, want tools %v", got[1], wantBetaTools)
	}
}

func TestConsumerPreferencesReadOnlyLoadAndNoOpSkipFiles(t *testing.T) {
	root := t.TempDir()
	client := core.NewClient()
	toolID := "dev.lithe.test.edit:sdk"
	consumerID := "dev.lithe.test.edit/engine"
	tools := []Tool{{ID: toolID, PluginID: "dev.lithe.test.edit"}}
	manifests := []json.RawMessage{
		consumerDiscoveryManifest("dev.lithe.test.edit", "Synthetic Engine", map[string]any{
			"executables": []any{map[string]any{"kind": "toolchain", "toolchainID": toolID}},
		}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	snap, err := LoadConsumerPreferences(ctx, client, root, manifests, tools)
	if err != nil {
		t.Fatalf("LoadConsumerPreferences failed: %v", err)
	}
	localYAML := filepath.Join(root, ".lithe", "run", "local.yaml")
	if _, err := os.Stat(localYAML); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only load created %s: err=%v", localYAML, err)
	}
	if len(snap.Entries) != 1 || snap.Entries[0].ConsumerID != consumerID || snap.Entries[0].StoredKind != "" {
		t.Fatalf("entries = %+v, want single unset entry for %s", snap.Entries, consumerID)
	}

	changed, changes, err := PlanConsumerPreferencesUpdate(ctx, client, snap, []ConsumerPreferenceEdit{{
		ConsumerID: consumerID,
		ToolID:     toolID,
		Value:      nil,
	}})
	if err != nil {
		t.Fatalf("no-op reset failed: %v", err)
	}
	if changed || len(changes) != 0 {
		t.Fatalf("no-op reset returned changed=%v changes=%+v, want false/empty", changed, changes)
	}
	if _, err := os.Stat(localYAML); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no-op reset created %s: err=%v", localYAML, err)
	}
}

func TestConsumerPreferencesPlanPreservesSiblingsAndDetectsConflicts(t *testing.T) {
	root := t.TempDir()
	client := core.NewClient()
	toolID := "dev.lithe.test.edit:sdk"
	consumerA := "dev.lithe.test.edit/engine"
	consumerB := "dev.lithe.test.edit/other"
	tools := []Tool{{ID: toolID, PluginID: "dev.lithe.test.edit"}}
	manifests := []json.RawMessage{
		consumerDiscoveryManifest("dev.lithe.test.edit", "Synthetic Engine", map[string]any{
			"executables": []any{map[string]any{"kind": "toolchain", "toolchainID": toolID}},
		}),
	}

	localYAML := filepath.Join(root, ".lithe", "run", "local.yaml")
	if err := os.MkdirAll(filepath.Dir(localYAML), 0o755); err != nil {
		t.Fatal(err)
	}
	initial, err := json.Marshal(map[string]any{
		"version": 2,
		"configurations": []any{
			map[string]any{
				"id":          "keep-me",
				"name":        "Keep Config",
				"kind":        "command",
				"executable":  "echo",
				"arguments":   []string{"ok"},
				"workingDir":  ".",
				"environment": map[string]any{},
			},
		},
		"toolchain": map[string]any{
			"preferences": map[string]any{
				"version": 1,
				"workspace": map[string]any{
					"tools": map[string]any{
						toolID: map[string]any{"home": "/fixture/ws-default"},
					},
					"consumers": map[string]any{
						consumerB: map[string]any{
							toolID: map[string]any{"home": "/fixture/sibling"},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localYAML, initial, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snap, err := LoadConsumerPreferences(ctx, client, root, manifests, tools)
	if err != nil {
		t.Fatalf("LoadConsumerPreferences failed: %v", err)
	}
	if len(snap.Entries) != 2 {
		t.Fatalf("entries = %+v, want declared consumer plus dormant sibling", snap.Entries)
	}
	wsBaseline, ok := snap.WorkspaceTools[toolID]
	if !ok || wsBaseline.Source.Kind != "workspace" || wsBaseline.Fixed == nil || wsBaseline.Fixed.Home != "/fixture/ws-default" {
		t.Fatalf("WorkspaceTools[%s] = %+v (ok=%v), want workspace fixed /fixture/ws-default", toolID, wsBaseline, ok)
	}

	// Verify MatchesChangeBase rejects unexpected paths, mismatched SHA, and local.json when local.yaml exists.
	sum := sha256.Sum256(initial)
	goodSHA := hex.EncodeToString(sum[:])
	badSHA := "0000000000000000000000000000000000000000000000000000000000000000"
	if !snap.MatchesChangeBase(core.RunConfigChange{Path: runLocalYAMLPath, BaseSHA256: &goodSHA}) {
		t.Fatal("expected matching local.yaml SHA to pass")
	}
	if snap.MatchesChangeBase(core.RunConfigChange{Path: runLocalYAMLPath, BaseSHA256: &badSHA}) {
		t.Fatal("expected mismatched local.yaml SHA to fail")
	}
	if snap.MatchesChangeBase(core.RunConfigChange{Path: runLocalYAMLPath, BaseSHA256: nil}) {
		t.Fatal("expected nil SHA for existing local.yaml to fail")
	}
	if snap.MatchesChangeBase(core.RunConfigChange{Path: runLocalJSONPath, BaseSHA256: nil}) {
		t.Fatal("expected local.json change to fail when local.yaml exists")
	}
	if snap.MatchesChangeBase(core.RunConfigChange{Path: ".lithe/run/shared.yaml", BaseSHA256: nil}) {
		t.Fatal("expected unrelated path to fail")
	}

	// Plan an edit for consumerA and verify consumerB and configurations stay intact.
	changed, changes, err := PlanConsumerPreferencesUpdate(ctx, client, snap, []ConsumerPreferenceEdit{{
		ConsumerID: consumerA,
		ToolID:     toolID,
		Value:      &core.ToolchainConsumerPreferenceValue{Fixed: &core.ToolchainFixed{Home: "/fixture/engine"}},
	}})
	if err != nil {
		t.Fatalf("PlanConsumerPreferencesUpdate failed: %v", err)
	}
	if !changed || len(changes) != 1 || changes[0].Path != runLocalYAMLPath || changes[0].Content == nil {
		t.Fatalf("changed=%v changes=%+v, want single %s update with content", changed, changes, runLocalYAMLPath)
	}
	contents := *changes[0].Content
	for _, want := range []string{"keep-me", "/fixture/sibling", "/fixture/engine"} {
		if !bytes.Contains([]byte(contents), []byte(want)) {
			t.Fatalf("planned local.yaml missing %q:\n%s", want, contents)
		}
	}

	// External disk mutation before planning fails closed with ErrConsumerPreferencesConflict.
	mutated := append(bytes.Clone(initial), '\n')
	if err := os.WriteFile(localYAML, mutated, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PlanConsumerPreferencesUpdate(ctx, client, snap, []ConsumerPreferenceEdit{{
		ConsumerID: consumerA,
		ToolID:     toolID,
		Value:      &core.ToolchainConsumerPreferenceValue{Inherit: "workspace"},
	}}); !errors.Is(err, ErrConsumerPreferencesConflict) {
		t.Fatalf("stale snapshot err = %v, want ErrConsumerPreferencesConflict", err)
	}
	// Even a no-op edit fails closed when disk bytes changed externally.
	if _, _, err := PlanConsumerPreferencesUpdate(ctx, client, snap, nil); !errors.Is(err, ErrConsumerPreferencesConflict) {
		t.Fatalf("stale no-op err = %v, want ErrConsumerPreferencesConflict", err)
	}
}

func TestConsumerPreferencesPlanFromLegacyLocalJSON(t *testing.T) {
	root := t.TempDir()
	client := core.NewClient()
	toolID := "dev.lithe.test.edit:sdk"
	consumerID := "dev.lithe.test.edit/engine"
	tools := []Tool{{ID: toolID, PluginID: "dev.lithe.test.edit"}}
	manifests := []json.RawMessage{
		consumerDiscoveryManifest("dev.lithe.test.edit", "Synthetic Engine", map[string]any{
			"executables": []any{map[string]any{"kind": "toolchain", "toolchainID": toolID}},
		}),
	}
	localJSON := filepath.Join(root, ".lithe", "run", "local.json")
	if err := os.MkdirAll(filepath.Dir(localJSON), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"version":        2,
		"configurations": []any{},
		"toolchain": map[string]any{
			"preferences": map[string]any{
				"version": 1,
				"workspace": map[string]any{
					"consumers": map[string]any{
						consumerID: map[string]any{
							toolID: map[string]any{"home": "/fixture/legacy"},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localJSON, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snap, err := LoadConsumerPreferences(ctx, client, root, manifests, tools)
	if err != nil {
		t.Fatalf("LoadConsumerPreferences from local.json failed: %v", err)
	}
	if len(snap.Entries) != 1 || snap.Entries[0].StoredKind != "home" || snap.Entries[0].StoredValue != "/fixture/legacy" {
		t.Fatalf("entries = %+v, want legacy home /fixture/legacy", snap.Entries)
	}
	changed, changes, err := PlanConsumerPreferencesUpdate(ctx, client, snap, []ConsumerPreferenceEdit{{
		ConsumerID: consumerID,
		ToolID:     toolID,
		Value:      &core.ToolchainConsumerPreferenceValue{Inherit: "workspace"},
	}})
	if err != nil {
		t.Fatalf("PlanConsumerPreferencesUpdate from local.json failed: %v", err)
	}
	if !changed || len(changes) == 0 {
		t.Fatalf("changed=%v changes=%+v, want non-empty change list", changed, changes)
	}
}
