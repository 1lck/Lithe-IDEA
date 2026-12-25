package toolchain

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func consumerTestManifest(t *testing.T) (json.RawMessage, string, string) {
	t.Helper()
	return readManifest(t, "runtime.plugin.json"), "dev.example.runtime:vm", "dev.example.runtime/engine"
}

func TestResolveConsumerPreferencesFollowsConsumerAndInheritance(t *testing.T) {
	root, home, vmDefault := t.TempDir(), t.TempDir(), t.TempDir()
	vmConsumer, vmWorkspace, vmDir, vmRun := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	defaultExe := filepath.Join(vmDefault, "jre", "bin", "vm")
	consumerExe := filepath.Join(vmConsumer, "jre", "bin", "vm")
	workspaceExe := filepath.Join(vmWorkspace, "jre", "bin", "vm")
	dirExe := filepath.Join(vmDir, "jre", "bin", "vm")
	runExe := filepath.Join(vmRun, "jre", "bin", "vm")
	for _, exe := range []string{defaultExe, consumerExe, workspaceExe, dirExe, runExe} {
		writeExecutable(t, exe)
	}
	vmDefault = canonical(t, vmDefault)
	vmConsumer = canonical(t, vmConsumer)
	vmWorkspace = canonical(t, vmWorkspace)
	vmDir = canonical(t, vmDir)
	vmRun = canonical(t, vmRun)
	defaultExe = canonical(t, defaultExe)
	consumerExe = canonical(t, consumerExe)
	workspaceExe = canonical(t, workspaceExe)
	dirExe = canonical(t, dirExe)
	runExe = canonical(t, runExe)

	manifest, toolID, consumerID := consumerTestManifest(t)
	outputs := map[string]string{
		defaultExe:   "vm 7.1\n",
		consumerExe:  "vm 8.0\n",
		workspaceExe: "vm 9.0\n",
		dirExe:       "vm 10.0\n",
		runExe:       "vm 11.0\n",
	}
	doc, err := json.Marshal(map[string]any{
		"version": 1,
		"workspace": map[string]any{
			"tools": map[string]any{toolID: map[string]any{"home": vmWorkspace}},
			"consumers": map[string]any{
				consumerID:                 map[string]any{toolID: map[string]any{"inherit": "workspace"}},
				"dev.example.runtime/tool": map[string]any{toolID: map[string]any{"inherit": "tool"}},
			},
		},
		"directories": map[string]any{
			"nested": map[string]any{
				"tools": map[string]any{toolID: map[string]any{"home": vmDir}},
				"consumers": map[string]any{
					consumerID: map[string]any{toolID: map[string]any{"home": vmConsumer}},
				},
			},
			"nested/child": map[string]any{
				"consumers": map[string]any{
					consumerID:                 map[string]any{toolID: map[string]any{"inherit": "consumer"}},
					"dev.example.runtime/tool": map[string]any{toolID: map[string]any{"inherit": "consumer"}},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Directory consumer override wins over directory general tool and workspace default.
	opts := fixtureOptions(home, vmDefault, outputs)
	opts.Consumer = consumerID
	opts.ConsumerPreferences = doc
	sel, err := Resolve(ctx, core.NewClient(), root, "nested/other", toolID, "", nil, []json.RawMessage{manifest}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.FromSlash(sel.Executable) != consumerExe || sel.Version != "8.0" || sel.Layer != "pinned" {
		t.Fatalf("directory consumer = %+v, want %q v8.0 pinned", sel, consumerExe)
	}

	// Symbolic inherit:consumer -> workspace inherit:workspace follows workspace tool, skipping nested dir override.
	sel, err = Resolve(ctx, core.NewClient(), root, "nested/child", toolID, "", nil, []json.RawMessage{manifest}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.FromSlash(sel.Executable) != workspaceExe || sel.Version != "9.0" || sel.Layer != "pinned" {
		t.Fatalf("inherit workspace = %+v, want %q v9.0 pinned", sel, workspaceExe)
	}

	// Symbolic inherit:consumer -> workspace inherit:tool follows the general tool at nested/child (vmDir).
	optsTool := fixtureOptions(home, vmDefault, outputs)
	optsTool.Consumer = "dev.example.runtime/tool"
	optsTool.ConsumerPreferences = doc
	sel, err = Resolve(ctx, core.NewClient(), root, "nested/child", toolID, "", nil, []json.RawMessage{manifest}, optsTool)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.FromSlash(sel.Executable) != dirExe || sel.Version != "10.0" {
		t.Fatalf("inherit tool = %+v, want dir sdk v10.0", sel)
	}

	// Explicit Run Fixed overrides consumer preference.
	sel, err = Resolve(ctx, core.NewClient(), root, "nested/other", toolID, "", &Fixed{Home: vmRun}, []json.RawMessage{manifest}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.FromSlash(sel.Executable) != runExe || sel.Version != "11.0" || sel.Layer != "pinned" {
		t.Fatalf("run fixed = %+v, want %q v11.0 pinned", sel, runExe)
	}
}

func TestResolveConsumerPreferencesRejectsSourceConflictAfterDiscovery(t *testing.T) {
	root, home, vmDefault, vmConsumer := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	defaultExe := canonical(t, func() string { p := filepath.Join(vmDefault, "jre", "bin", "vm"); writeExecutable(t, p); return p }())
	consumerExe := canonical(t, func() string { p := filepath.Join(vmConsumer, "jre", "bin", "vm"); writeExecutable(t, p); return p }())
	vmConsumer = canonical(t, vmConsumer)
	manifest, toolID, consumerID := consumerTestManifest(t)
	doc, err := json.Marshal(map[string]any{
		"version": 1,
		"workspace": map[string]any{
			"consumers": map[string]any{
				consumerID: map[string]any{toolID: map[string]any{"home": vmConsumer}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	verified := false
	opts := fixtureOptions(home, vmDefault, map[string]string{defaultExe: "vm 7.1\n", consumerExe: "vm 8.0\n"})
	opts.Consumer = consumerID
	opts.ConsumerPreferences = doc
	opts.VerifyConsumerPreferences = func(context.Context) error {
		verified = true
		return ErrConsumerPreferencesConflict
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err = Resolve(ctx, core.NewClient(), root, ".", toolID, "", nil, []json.RawMessage{manifest}, opts)
	if !verified {
		t.Fatal("VerifyConsumerPreferences was not invoked after discovery")
	}
	if !errors.Is(err, ErrConsumerPreferencesConflict) {
		t.Fatalf("err = %v, want ErrConsumerPreferencesConflict", err)
	}
}

func TestResolveConsumerPreferencesIgnoredInGlobalMode(t *testing.T) {
	home, vmDefault := t.TempDir(), t.TempDir()
	defaultExe := canonical(t, func() string { p := filepath.Join(vmDefault, "jre", "bin", "vm"); writeExecutable(t, p); return p }())
	manifest, toolID, consumerID := consumerTestManifest(t)
	verified := false
	opts := fixtureOptions(home, vmDefault, map[string]string{defaultExe: "vm 7.1\n"})
	opts.Global = true
	opts.Platform = PlatformName(runtime.GOOS)
	opts.Consumer = consumerID
	opts.ConsumerPreferences = json.RawMessage(`{"version":99}`)
	opts.VerifyConsumerPreferences = func(context.Context) error {
		verified = true
		return ErrConsumerPreferencesConflict
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sel, err := Resolve(ctx, core.NewClient(), "", ".", toolID, "", nil, []json.RawMessage{manifest}, opts)
	if err != nil {
		t.Fatalf("global resolve failed: %v", err)
	}
	if verified {
		t.Fatal("VerifyConsumerPreferences must not run in global mode")
	}
	if filepath.FromSlash(sel.Executable) != defaultExe {
		t.Fatalf("global executable = %q, want %q", sel.Executable, defaultExe)
	}
}
