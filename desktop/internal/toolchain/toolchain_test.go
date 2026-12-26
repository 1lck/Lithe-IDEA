package toolchain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func readManifest(t *testing.T, name string) json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeExecutable(t *testing.T, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func canonical(t *testing.T, name string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func fixtureOptions(home, vmHome string, outputs map[string]string) Options {
	return Options{
		Platform: PlatformName(runtime.GOOS),
		Home:     home,
		Environment: map[string]string{
			"FICTIONAL_VM_HOME": vmHome,
		},
		Probe: func(_ context.Context, executable string, _ []string) (string, int, error) {
			output, ok := outputs[filepath.Clean(executable)]
			if !ok {
				return "", 1, nil
			}
			return output, 0, nil
		},
		Lookup: func(string) (string, error) { return "", errors.New("no command") },
	}
}

// An environment installation is an automatic choice even when no discovery
// scan found it. The page must describe the same selection the runtime uses.
func TestAutomaticHomeIncludesTheResolvedEnvironment(t *testing.T) {
	root, home, vmHome := t.TempDir(), t.TempDir(), t.TempDir()
	vm := filepath.Join(vmHome, "jre", "bin", "vm")
	writeExecutable(t, vm)
	vm = canonical(t, vm)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{readManifest(t, "runtime.plugin.json")},
		fixtureOptions(home, vmHome, map[string]string{vm: "vm 7.1\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tools) != 1 || snapshot.Tools[0].Effective == nil {
		t.Fatalf("no effective runtime: %+v", snapshot.Tools)
	}
	if snapshot.Tools[0].Effective.Home == nil {
		t.Fatal("the resolved installation has no home")
	}
	if got, want := snapshot.Tools[0].AutomaticHome, *snapshot.Tools[0].Effective.Home; got != want {
		t.Fatalf("automatic home = %q, runtime home = %q", got, want)
	}
}

// A home reached only through the PATH or a declared variable is one the runtime
// runs, so it must be an installation a picker can offer even when no discovery
// scan covers it (#2032: a JDK on the Windows PATH, where the plugin declares no scan).
func TestShellHomesAreInstallationsWithoutADiscoveryScan(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	pathHome, variableHome := t.TempDir(), t.TempDir()
	onPath := filepath.Join(pathHome, "jre", "bin", "vm")
	writeExecutable(t, onPath)
	onPath = canonical(t, onPath)
	byVariable := filepath.Join(variableHome, "jre", "bin", "vm")
	writeExecutable(t, byVariable)
	byVariable = canonical(t, byVariable)
	options := fixtureOptions(home, variableHome, map[string]string{onPath: "vm 8.0\n", byVariable: "vm 7.1\n"})
	options.Lookup = func(command string) (string, error) {
		if command != "fictional-vm" {
			return "", errors.New("no command")
		}
		return onPath, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{readManifest(t, "runtime.plugin.json")}, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tools) != 1 {
		t.Fatalf("tools = %+v", snapshot.Tools)
	}
	tool := snapshot.Tools[0]
	got := map[string]string{}
	for _, installation := range tool.Installations {
		got[filepath.Clean(installation.Home)] = installation.Version + " " + installation.Provider
	}
	want := map[string]string{
		filepath.Dir(filepath.Dir(filepath.Dir(onPath))):     "8.0 host:shell",
		filepath.Dir(filepath.Dir(filepath.Dir(byVariable))): "7.1 host:shell",
	}
	if len(got) != len(want) {
		t.Fatalf("installations = %+v, want %v", tool.Installations, want)
	}
	for home, entry := range want {
		if got[home] != entry {
			t.Fatalf("installation %s = %q, want %q (all: %+v)", home, got[home], entry, tool.Installations)
		}
	}
	commands := 0
	for _, shell := range tool.Shell {
		if shell.Command == "fictional-vm" {
			commands++
		}
	}
	if commands != 1 {
		t.Fatalf("shell rows = %+v, want one for the PATH command", tool.Shell)
	}
}

func TestLoadDiscoversTwoSemanticallyDifferentTools(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	compilerHome := filepath.Join(home, "tools", "compiler-1.0")
	compiler := filepath.Join(compilerHome, "bin", "cc")
	writeExecutable(t, compiler)
	compiler = canonical(t, compiler)
	vmHome := filepath.Join(home, "runtimes", "vm-7")
	vm := filepath.Join(vmHome, "jre", "bin", "vm")
	writeExecutable(t, vm)
	vm = canonical(t, vm)

	ctx, cancel := context.WithTimeout(context.Background(), 20e9)
	defer cancel()
	manifest := readManifest(t, "compiler.plugin.json")
	runtimeManifest := readManifest(t, "runtime.plugin.json")
	snapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{manifest, runtimeManifest},
		fixtureOptions(home, vmHome, map[string]string{
			compiler: "Compiler 3.2.1\n",
			vm:       "vm 7.1\n",
		}))
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tools) != 2 {
		t.Fatalf("tools = %d, want 2: %+v", len(snapshot.Tools), snapshot.Tools)
	}
	byID := map[string]Tool{}
	for _, tool := range snapshot.Tools {
		byID[tool.ID] = tool
	}
	compilerTool, ok := byID["dev.example.toolsmith:compiler"]
	if !ok {
		t.Fatalf("compiler tool missing: %+v", snapshot.Tools)
	}
	if compilerTool.Effective == nil || compilerTool.Effective.Version != "3.2.1" {
		t.Fatalf("compiler effective = %+v", compilerTool.Effective)
	}
	if filepath.Base(compilerTool.Effective.Executable) != "cc" || compilerTool.Effective.Layer != "automatic" {
		t.Fatalf("compiler selection = %+v", compilerTool.Effective)
	}
	if filepath.Clean(compilerTool.Effective.Environment["FICTIONAL_CC_HOME"]) != filepath.Dir(filepath.Dir(compiler)) {
		t.Fatalf("compiler environment = %+v", compilerTool.Effective.Environment)
	}
	if len(compilerTool.Effective.PathPrepend) != 1 {
		t.Fatalf("compiler path prepend = %+v", compilerTool.Effective.PathPrepend)
	}
	if len(compilerTool.Installations) != 1 {
		t.Fatalf("compiler installations = %+v", compilerTool.Installations)
	}
	vmTool, ok := byID["dev.example.runtime:vm"]
	if !ok {
		t.Fatalf("vm tool missing: %+v", snapshot.Tools)
	}
	if vmTool.Effective == nil || vmTool.Effective.Version != "7.1" {
		for _, trace := range vmTool.Trace {
			if trace.Reason != nil {
				t.Logf("vm trace reason = %s", trace.Reason.Code)
			}
		}
		t.Fatalf("vm effective = %+v", vmTool.Effective)
	}
	if filepath.Base(vmTool.Effective.Executable) != "vm" {
		t.Fatalf("vm executable = %q", vmTool.Effective.Executable)
	}
	if filepath.Clean(vmTool.Effective.Environment["FICTIONAL_VM_HOME"]) != canonical(t, vmHome) {
		t.Fatalf("vm environment = %+v", vmTool.Effective.Environment)
	}
	if _, err := os.Stat(filepath.Join(root, ".lithe")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("loading created workspace state: %v", err)
	}
}

func TestSavedPinAppliesToTheProjectAndSubdirectories(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	compilerHome := filepath.Join(home, "tools", "compiler-1.0")
	compiler := filepath.Join(compilerHome, "bin", "cc")
	writeExecutable(t, compiler)
	compiler = canonical(t, compiler)
	if err := os.MkdirAll(filepath.Join(root, ".lithe", "toolchains"), 0o755); err != nil {
		t.Fatal(err)
	}
	document, err := json.Marshal(map[string]any{
		"version":    1,
		"toolchains": map[string]any{"legacy": map[string]string{"home": "/fixture/legacy"}},
		"pins": map[string]any{".": map[string]core.ToolchainPin{
			"dev.example.toolsmith:compiler": {Home: compilerHome, Version: "3.2.1", Provider: "host:system"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".lithe", "toolchains", "local.json"), document, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := readManifest(t, "compiler.plugin.json")
	ctx, cancel := context.WithTimeout(context.Background(), 20e9)
	defer cancel()
	for _, directory := range []string{".", "nested/child"} {
		snapshot, err := Load(ctx, core.NewClient(), root, directory, []json.RawMessage{manifest},
			fixtureOptions(home, "", map[string]string{compiler: "Compiler 3.2.1\n"}))
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Tools) != 1 || snapshot.Tools[0].Effective == nil {
			t.Fatalf("%s: tools = %+v", directory, snapshot.Tools)
		}
		if snapshot.Tools[0].Effective.Layer != "pinned" {
			for _, trace := range snapshot.Tools[0].Trace {
				if trace.Reason != nil {
					t.Logf("%s trace reason = %s", directory, trace.Reason.Code)
				}
			}
			t.Fatalf("%s selected layer %q, want pinned", directory, snapshot.Tools[0].Effective.Layer)
		}
		if snapshot.Tools[0].Pin == nil || snapshot.Tools[0].PinSource != "." {
			t.Fatalf("%s pin = %+v source %q", directory, snapshot.Tools[0].Pin, snapshot.Tools[0].PinSource)
		}
	}
}

func TestConflictingShortIDsHaveNoOwner(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeExecutable(t, filepath.Join(home, "tools", "compiler-1.0", "bin", "cc"))
	ctx, cancel := context.WithTimeout(context.Background(), 20e9)
	defer cancel()
	snapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{
		readManifest(t, "conflict.plugin.json"),
		readManifest(t, "conflict-b.plugin.json"),
	}, fixtureOptions(home, "", nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Conflicts) != 1 || snapshot.Conflicts[0].Tool != "compiler" {
		t.Fatalf("conflicts = %+v", snapshot.Conflicts)
	}
	if len(snapshot.Tools) != 0 {
		t.Fatalf("a contested tool was registered: %+v", snapshot.Tools)
	}
}

func TestIdenticalShortIDDefinitionsAggregateIntoOneSharedTool(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	compilerHome := filepath.Join(home, "tools", "compiler-1.0")
	execPath := filepath.Join(compilerHome, "bin", "cc")
	writeExecutable(t, execPath)
	canonicalExec := canonical(t, execPath)
	manifestA := json.RawMessage(`{
		"schemaVersion":0,"id":"dev.lithe.test.first","displayName":"First AI","version":"1.0.0","pluginAPIVersion":0,
		"requires":{"toolDefinitions":1},
		"vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
		"permissions":[],
		"toolDefinitions":[{
			"id":"pkgmgr","displayName":"Package Manager","category":"package",
			"executableLayouts":[{"path":"bin/cc"}],
			"executables":[{"id":"shell","kind":"command","command":"fictional-cc"},{"id":"detected","kind":"toolchain","scope":"installed"}],
			"version":{"arguments":["--version"],"pattern":"Compiler (\\d+(?:\\.\\d+)*)"},
			"commands":["fictional-cc"],
			"launch":["${executable}","${arguments}"]
		}]
	}`)
	manifestB := json.RawMessage(`{
		"schemaVersion":0,"id":"dev.lithe.test.second","displayName":"Second AI","version":"1.0.0","pluginAPIVersion":0,
		"requires":{"toolDefinitions":1},
		"vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
		"permissions":[],
		"toolDefinitions":[{
			"id":"pkgmgr","displayName":"Package Manager","category":"package",
			"executableLayouts":[{"path":"bin/cc"}],
			"executables":[{"id":"shell","kind":"command","command":"fictional-cc"},{"id":"detected","kind":"toolchain","scope":"installed"}],
			"version":{"arguments":["--version"],"pattern":"Compiler (\\d+(?:\\.\\d+)*)"},
			"commands":["fictional-cc"],
			"launch":["${executable}","${arguments}"]
		}]
	}`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	opts := fixtureOptions(home, "", map[string]string{canonicalExec: "Compiler 3.2.1\n"})
	opts.Lookup = func(command string) (string, error) {
		if command == "fictional-cc" {
			return canonicalExec, nil
		}
		return "", errors.New("not found")
	}
	snapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{manifestB, manifestA}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Conflicts) != 0 {
		t.Fatalf("unexpected conflicts = %+v", snapshot.Conflicts)
	}
	if len(snapshot.Tools) != 1 {
		t.Fatalf("tools = %+v, want 1 aggregated tool", snapshot.Tools)
	}
	tool := snapshot.Tools[0]
	if tool.ID != "pkgmgr" || tool.Category != "package" {
		t.Fatalf("tool = %+v", tool)
	}
	if len(tool.PluginIDs) != 2 || tool.PluginIDs[0] != "dev.lithe.test.first" || tool.PluginIDs[1] != "dev.lithe.test.second" {
		t.Fatalf("PluginIDs = %+v", tool.PluginIDs)
	}
	if len(tool.PluginNames) != 2 || tool.PluginNames[0] != "First AI" || tool.PluginNames[1] != "Second AI" {
		t.Fatalf("PluginNames = %+v", tool.PluginNames)
	}
	if tool.Effective == nil || tool.Effective.Version != "3.2.1" {
		t.Fatalf("Effective = %+v", tool.Effective)
	}
}

func TestSharedToolSecondaryManagedRuntimeOwnerAndDiscoveryAlias(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	manifestA := json.RawMessage(`{
		"schemaVersion":0,"id":"dev.example.alpha","displayName":"Alpha","version":"1.0.0","pluginAPIVersion":0,
		"requires":{"toolDefinitions":1},
		"vendor":{"id":"dev.example","displayName":"Example","signatureRequirement":"publisherPackage"},
		"permissions":[],
		"toolDefinitions":[{
			"id":"pkgmgr","displayName":"Package Manager","category":"package",
			"executableLayouts":[{"path":"bin/cc"}],
			"executables":[{"id":"shell","kind":"command","command":"pkgmgr"},{"id":"detected","kind":"toolchain","scope":"installed"}],
			"version":{"arguments":["--version"],"pattern":"PkgMgr (\\d+(?:\\.\\d+)*)"},
			"commands":["pkgmgr"],
			"launch":["${executable}","${arguments}"]
		}]
	}`)
	manifestB := json.RawMessage(`{
		"schemaVersion":0,"id":"dev.example.beta","displayName":"Beta","version":"1.0.0","pluginAPIVersion":0,
		"requires":{"toolDefinitions":1},
		"vendor":{"id":"dev.example","displayName":"Example","signatureRequirement":"publisherPackage"},
		"permissions":[],
		"toolDefinitions":[{
			"id":"pkgmgr","displayName":"Package Manager","category":"package",
			"executableLayouts":[{"path":"bin/cc"}],
			"executables":[{"id":"shell","kind":"command","command":"pkgmgr"},{"id":"detected","kind":"toolchain","scope":"installed"}],
			"version":{"arguments":["--version"],"pattern":"PkgMgr (\\d+(?:\\.\\d+)*)"},
			"commands":["pkgmgr"],
			"launch":["${executable}","${arguments}"]
		}]
	}`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	opts := fixtureOptions(home, "", nil)
	opts.ManagedTools = map[string]string{"pkgmgr": "dev.example.beta"}
	opts.DiscoveryTools = []string{"dev.example.beta:pkgmgr"}
	opts.ManagedDependencies = []ManagedDependency{{PluginID: "dev.example.gamma", ID: "helper"}}
	snapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{manifestB, manifestA}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tools) != 1 {
		t.Fatalf("tools = %+v, want 1 filtered shared tool", snapshot.Tools)
	}
	tool := snapshot.Tools[0]
	if tool.PluginID != "dev.example.alpha" {
		t.Fatalf("PluginID = %q, want dev.example.alpha", tool.PluginID)
	}
	if len(tool.PluginIDs) != 2 || tool.PluginIDs[0] != "dev.example.alpha" || tool.PluginIDs[1] != "dev.example.beta" {
		t.Fatalf("PluginIDs = %+v", tool.PluginIDs)
	}
	if !tool.ManagedRuntime || tool.ManagedRuntimePluginID != "dev.example.beta" {
		t.Fatalf("ManagedRuntime=%v ManagedRuntimePluginID=%q, want true dev.example.beta", tool.ManagedRuntime, tool.ManagedRuntimePluginID)
	}
	if !tool.MatchesID("pkgmgr") || !tool.MatchesID("dev.example.alpha:pkgmgr") || !tool.MatchesID("dev.example.beta:pkgmgr") {
		t.Fatalf("MatchesID failed for shared aliases on %+v", tool.PluginIDs)
	}
	if tool.MatchesID("dev.example.other:pkgmgr") {
		t.Fatal("MatchesID accepted unrelated plugin qualifier")
	}

	opts.DiscoveryTools = nil
	fullSnapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{manifestB, manifestA}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(fullSnapshot.Tools) != 2 || !fullSnapshot.Tools[1].ManagedOnly || fullSnapshot.Tools[1].ManagedRuntimePluginID != "dev.example.gamma" {
		t.Fatalf("ManagedOnly tool = %+v, want ManagedRuntimePluginID=dev.example.gamma", fullSnapshot.Tools)
	}
}

func TestEmptyScannedDirectoryDoesNotReportUnsafePath(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	// Create the scanned directory `.local` without any executable inside it.
	if err := os.MkdirAll(filepath.Join(home, ".local"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := json.RawMessage(`{
		"schemaVersion":0,"id":"dev.lithe.test.empty-scan","displayName":"Empty Scan","version":"1.0.0","pluginAPIVersion":0,
		"requires":{"toolDefinitions":0},
		"vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
		"permissions":[],
		"toolDefinitions":[{
			"id":"dev.lithe.test.empty-scan:cli","displayName":"CLI",
			"executableLayouts":[{"path":"bin/cli"}],
			"executables":[{"id":"shell","kind":"command","command":"fictional-cli"},{"id":"detected","kind":"toolchain","scope":"installed"}],
			"version":{"arguments":["--version"],"pattern":"CLI (\\d+(?:\\.\\d+)*)"},
			"discovery":[{"root":{"kind":"home"},"pattern":".local"}],
			"commands":["fictional-cli"],
			"launch":["${executable}","${arguments}"]
		}]
	}`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	opts := Options{
		GlobalRoot:  t.TempDir(),
		Platform:    PlatformName(runtime.GOOS),
		Home:        home,
		Environment: map[string]string{},
		Lookup:      func(string) (string, error) { return "", errors.New("not found") },
		Probe:       func(context.Context, string, []string) (string, int, error) { return "", 1, nil },
	}
	snapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{manifest}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tools) != 1 {
		t.Fatalf("tools = %+v", snapshot.Tools)
	}
	if snapshot.Tools[0].Reason != "notFound" || snapshot.Tools[0].AutomaticReason != "notFound" {
		t.Fatalf("reasons = (%q, %q), want notFound", snapshot.Tools[0].Reason, snapshot.Tools[0].AutomaticReason)
	}
	if len(snapshot.Tools[0].Skipped) != 0 {
		t.Fatalf("empty scan left skipped entries: %+v", snapshot.Tools[0].Skipped)
	}
}

func TestSavePinPreservesUnrelatedEntriesAndDetectsConflicts(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	compilerHome := filepath.Join(home, "tools", "compiler-1.0")
	writeExecutable(t, filepath.Join(compilerHome, "bin", "cc"))
	document := []byte(`{"version":1,"toolchains":{"legacy":{"home":"/fixture/legacy"}},"pins":{"other":{"dev.example.runtime:vm":{"home":"/fixture/vm","version":"7.1","provider":"host:system"}}}}`)
	if err := os.MkdirAll(filepath.Join(root, ".lithe", "toolchains"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".lithe", "toolchains", "local.json")
	if err := os.WriteFile(path, document, 0o640); err != nil {
		t.Fatal(err)
	}
	originalInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20e9)
	defer cancel()
	pin := &core.ToolchainPin{Home: compilerHome, Version: "3.2.1", Provider: "host:system"}
	saved, baseline, err := SavePin(ctx, core.NewClient(), root, ".", "dev.example.toolsmith:compiler", pin, document)
	if err != nil {
		t.Fatal(err)
	}
	if saved == nil || baseline == nil {
		t.Fatal("save returned no document")
	}
	var parsed savedPinFixture
	if err := json.Unmarshal(saved, &parsed); err != nil {
		t.Fatal(err)
	}
	if _, ok := parsed.Toolchains["legacy"]; !ok {
		t.Fatalf("legacy entries were dropped: %+v", parsed.Toolchains)
	}
	if parsed.Pins["other"]["dev.example.runtime:vm"].Home != "/fixture/vm" {
		t.Fatalf("unrelated pin was changed: %+v", parsed.Pins)
	}
	if parsed.Pins["."]["dev.example.toolsmith:compiler"].Home != compilerHome {
		t.Fatalf("saved pin missing: %+v", parsed.Pins)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != originalInfo.Mode().Perm() {
		t.Fatalf("mode = %o, want original native mode %o", info.Mode().Perm(), originalInfo.Mode().Perm())
	}
	ignore, err := os.ReadFile(filepath.Join(root, ".lithe", ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !containsLine(string(ignore), "/.gitignore") || !containsLine(string(ignore), "/toolchains/local.json") {
		t.Fatalf("ignore file = %q", ignore)
	}
	// A stale baseline must not overwrite the file another editor changed.
	if _, _, err := SavePin(ctx, core.NewClient(), root, ".", "dev.example.toolsmith:compiler", pin, document); !errors.Is(err, ErrPinConflict) {
		t.Fatalf("stale baseline error = %v, want conflict", err)
	}
	current, _ := os.ReadFile(path)
	if string(current) != string(saved) {
		t.Fatal("a conflicting save changed the document")
	}
	updated, _, err := SavePin(ctx, core.NewClient(), root, ".", "dev.example.toolsmith:compiler", nil, saved)
	if err != nil {
		t.Fatal(err)
	}
	parsed = savedPinFixture{}
	if err := json.Unmarshal(updated, &parsed); err != nil {
		t.Fatal(err)
	}
	if _, ok := parsed.Pins["."]; ok {
		t.Fatalf("removed pin left an empty directory: %+v", parsed.Pins)
	}
	if _, ok := parsed.Pins["other"]["dev.example.runtime:vm"]; !ok {
		t.Fatalf("removing one pin changed another: %+v", parsed.Pins)
	}
}

func containsLine(text, line string) bool {
	for _, candidate := range splitLines(text) {
		if candidate == line {
			return true
		}
	}
	return false
}

func splitLines(text string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			lines = append(lines, text[start:i])
			start = i + 1
		}
	}
	if start < len(text) {
		lines = append(lines, text[start:])
	}
	return lines
}

// blockingPinKernel pauses the first Core validation so a test can cancel the
// save at the exact point between validation and the native writes.
type blockingPinKernel struct {
	*core.Client
	entered chan struct{}
	release chan struct{}
	block   atomic.Bool
}

func (k *blockingPinKernel) EditToolchainPinSources(ctx context.Context, request core.ToolchainPinSourcesRequest) (core.ToolchainPinSourcesEdit, error) {
	if k.block.CompareAndSwap(true, false) {
		close(k.entered)
		select {
		case <-k.release:
		case <-time.After(5 * time.Second):
		}
	}
	if ctx.Err() != nil {
		// Core's cancellation is cooperative: a validation that finished before
		// observing cancellation returns its normal result, and the host must
		// refuse to write after the caller cancelled.
		return core.ToolchainPinSourcesEdit{}, nil
	}
	return k.Client.EditToolchainPinSources(ctx, request)
}

func readExactly(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSavePinCancelledAfterValidationWritesNothing(t *testing.T) {
	root := t.TempDir()
	document := []byte(`{"version":1,"toolchains":{"legacy":{"home":"/fixture/legacy"}}}`)
	local := filepath.Join(root, ".lithe", "toolchains", "local.json")
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, document, 0o640); err != nil {
		t.Fatal(err)
	}
	ignore := filepath.Join(root, ".lithe", ".gitignore")
	if err := os.WriteFile(ignore, []byte("existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	kernel := &blockingPinKernel{
		Client:  core.NewClient(),
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	kernel.block.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := SavePin(ctx, kernel, root, ".", "dev.example.toolsmith:compiler",
			&core.ToolchainPin{Home: "/fixture/compiler", Version: "1.0", Provider: "host:system"}, document)
		done <- err
	}()
	select {
	case <-kernel.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the save never reached Core validation")
	}
	cancel()
	close(kernel.release)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("SavePin error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SavePin did not return after cancellation")
	}
	if got := readExactly(t, local); string(got) != string(document) {
		t.Fatalf("cancelled save changed the toolchain document: %q", got)
	}
	if got := readExactly(t, ignore); string(got) != "existing\n" {
		t.Fatalf("cancelled save changed the ignore file: %q", got)
	}
	entries, err := os.ReadDir(filepath.Dir(local))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "local.json" {
		t.Fatalf("cancelled save left temporary files: %+v", entries)
	}
}

func TestSavePinIgnoreFailureLeavesDocumentUntouched(t *testing.T) {
	root := t.TempDir()
	document := []byte(`{"version":1,"toolchains":{}}`)
	local := filepath.Join(root, ".lithe", "toolchains", "local.json")
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, document, 0o600); err != nil {
		t.Fatal(err)
	}
	// A directory where .gitignore should be makes the prerequisite write fail.
	if err := os.MkdirAll(filepath.Join(root, ".lithe", ".gitignore"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, err := SavePin(ctx, core.NewClient(), root, ".", "dev.example.toolsmith:compiler",
		&core.ToolchainPin{Home: "/fixture/compiler", Version: "1.0", Provider: "host:system"}, document)
	if err == nil {
		t.Fatal("a failed ignore write was reported as success")
	}
	if got := readExactly(t, local); string(got) != string(document) {
		t.Fatalf("ignore failure changed the toolchain document: %q", got)
	}
}

func TestSavePinRejectsUnknownTopLevelFieldsBeforeWriting(t *testing.T) {
	root := t.TempDir()
	document := []byte(`{"version":1,"toolchains":{},"unknown":true}`)
	local := filepath.Join(root, ".lithe", "toolchains", "local.json")
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, document, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, err := SavePin(ctx, core.NewClient(), root, ".", "dev.example.toolsmith:compiler",
		&core.ToolchainPin{Home: "/fixture/compiler", Version: "1.0", Provider: "host:system"}, document)
	if err == nil {
		t.Fatal("a document with an unknown top-level field was accepted")
	}
	if got := readExactly(t, local); string(got) != string(document) {
		t.Fatalf("rejected document was rewritten: %q", got)
	}
	if _, statErr := os.Stat(filepath.Join(root, ".lithe", ".gitignore")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("a rejected save created the ignore file: %v", statErr)
	}
}

func TestSavePinsAppliesEveryDraftEditInOneTransaction(t *testing.T) {
	root := t.TempDir()
	document := []byte(`{"version":1,"toolchains":{"legacy":{"home":"/fixture/legacy"}},"pins":{".":{"dev.example:old":{"home":"/fixture/old","version":"1.0","provider":"host:system"}}}}`)
	local := filepath.Join(root, ".lithe", "toolchains", "local.json")
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, document, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	saved, _, err := SavePins(ctx, core.NewClient(), root, ".", []Edit{
		{Tool: "dev.example:old"},
		{Tool: "dev.example:new", Pin: &core.ToolchainPin{Home: "/fixture/new", Version: "2.0", Provider: "host:system"}},
	}, document)
	if err != nil {
		t.Fatal(err)
	}
	var parsed savedPinFixture
	if err := json.Unmarshal(saved, &parsed); err != nil {
		t.Fatal(err)
	}
	if _, ok := parsed.Pins["."]["dev.example:old"]; ok {
		t.Fatalf("removed pin survived: %+v", parsed.Pins)
	}
	if parsed.Pins["."]["dev.example:new"].Home != "/fixture/new" {
		t.Fatalf("new pin missing: %+v", parsed.Pins)
	}
	if _, ok := parsed.Toolchains["legacy"]; !ok {
		t.Fatalf("legacy entry was dropped: %+v", parsed.Toolchains)
	}
}

// externalEditKernel models another editor publishing after the initial read.
type externalEditKernel struct {
	*core.Client
	path    string
	content []byte
}

func (k externalEditKernel) EditToolchainPinSources(ctx context.Context, request core.ToolchainPinSourcesRequest) (core.ToolchainPinSourcesEdit, error) {
	edited, err := k.Client.EditToolchainPinSources(ctx, request)
	if err != nil {
		return core.ToolchainPinSourcesEdit{}, err
	}
	if err := os.WriteFile(k.path, k.content, 0o600); err != nil {
		return core.ToolchainPinSourcesEdit{}, err
	}
	return edited, nil
}

func TestSavePinsRejectsExternalEditDuringCoreEditing(t *testing.T) {
	root := t.TempDir()
	path := documentPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	baseline := []byte(`{"version":1,"toolchains":{}}`)
	changed := []byte(`{"version":1,"toolchains":{"other":{"home":"/fixture/other"}}}`)
	if err := os.WriteFile(path, baseline, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := SavePins(ctx, externalEditKernel{core.NewClient(), path, changed}, root, ".", []Edit{{Tool: "java", Pin: nil}}, baseline)
	if !errors.Is(err, ErrPinConflict) {
		t.Fatalf("save error = %v, want conflict", err)
	}
	if got := readExactly(t, path); string(got) != string(changed) {
		t.Fatalf("external edit overwritten: %s", got)
	}
}

// savedPinFixture decodes only the fields these preservation assertions inspect.
type savedPinFixture struct {
	Toolchains map[string]json.RawMessage              `json:"toolchains"`
	Pins       map[string]map[string]core.ToolchainPin `json:"pins"`
}

func documentPath(root string) string {
	return filepath.Join(root, ".lithe", "toolchains", "local.json")
}

func TestExecutableLayoutHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "sdk")
	exe := filepath.Join(home, "bin", "tool")
	layouts := []core.ToolchainExecutableLayout{{Path: "bin/tool", Platforms: []string{PlatformName(runtime.GOOS)}}}
	got, ok := executableLayoutHome(t.Context(), core.NewClient(), exe, layouts, PlatformName(runtime.GOOS), runtime.GOOS == "linux", nil)
	if !ok || got != home {
		t.Fatalf("executableLayoutHome(%q) = %q, %v; want %q, true", exe, got, ok, home)
	}
	if _, ok := executableLayoutHome(t.Context(), core.NewClient(), filepath.Join(home, "other", "tool"), layouts, PlatformName(runtime.GOOS), true, nil); ok {
		t.Fatal("unexpected layout match for non-matching path")
	}
	if runtime.GOOS != "windows" {
		if _, ok := executableLayoutHome(t.Context(), core.NewClient(), "/bin/tool", layouts, PlatformName(runtime.GOOS), true, nil); ok {
			t.Fatal("unexpected layout match with empty home prefix")
		}
	}
}

func TestExecutableLayoutHomePreservesFilesystemRoots(t *testing.T) {
	tests := []struct {
		name       string
		executable string
		layout     string
		home       string
	}{
		{name: "drive root native executable", executable: `D:\bin\tool.exe`, layout: "bin/tool.exe", home: `D:\`},
		{name: "drive root batch shim", executable: `D:\tool.cmd`, layout: "tool.cmd", home: `D:\`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			home, ok := executableLayoutHome(t.Context(), core.NewClient(), test.executable, []core.ToolchainExecutableLayout{{Path: test.layout, Platforms: []string{"windows"}}}, "windows", false, nil)
			if !ok || home != test.home {
				t.Fatalf("home = %q, %v; want %q", home, ok, test.home)
			}
		})
	}
}

func TestExecutableLayoutHomeEdgeInputs(t *testing.T) {
	if home, ok, err := core.NewClient().ToolchainExecutableLayoutHome(t.Context(), "/sdk/bin/tool", nil, "linux", true); err != nil || ok || home != "" {
		t.Fatalf("no layouts returned home=%q, ok=%v, err=%v", home, ok, err)
	}
	layouts := []core.ToolchainExecutableLayout{{Path: "bin/tool.exe", Platforms: []string{"windows"}}}
	ctx := core.WithRemoteWorkspace(t.Context(), core.NewRemoteWorkspace("/cache/remote/abc", "/srv/repo", nil))
	home, ok := executableLayoutHome(ctx, core.NewClient(), `\\server\share\bin\tool.exe`, layouts, "windows", false, nil)
	if !ok || home != `\\server\share\` {
		t.Fatalf("UNC root = %q, %v; want %q, true", home, ok, `\\server\share\`)
	}
	if _, ok := executableLayoutHome(t.Context(), core.NewClient(), `C:\sdk\..\sdk\bin\tool.exe`, layouts, "windows", false, nil); ok {
		t.Fatal("a path that walks through .. must not name an installation root")
	}
}

// failingLayoutKernel is a Core client whose installation-root reading always fails, as an older
// pinned Core that has no toolchains.executableLayoutHome command does.
type failingLayoutKernel struct {
	*core.Client
	err error
}

func (k failingLayoutKernel) ToolchainExecutableLayoutHome(context.Context, string, []core.ToolchainExecutableLayout, string, bool) (string, bool, error) {
	return "", false, k.err
}

func TestExecutableLayoutHomeFailureRecordsAndDegrades(t *testing.T) {
	layouts := []core.ToolchainExecutableLayout{{Path: "bin/tool", Platforms: []string{PlatformName(runtime.GOOS)}}}
	var reported []error
	home, ok := executableLayoutHome(t.Context(), failingLayoutKernel{core.NewClient(), errors.New("unsupported core command")},
		filepath.Join(t.TempDir(), "sdk", "bin", "tool"), layouts, PlatformName(runtime.GOOS), runtime.GOOS == "linux",
		func(err error) { reported = append(reported, err) })
	if ok || home != "" {
		t.Fatalf("failed reading = %q, %v; want no installation root", home, ok)
	}
	if len(reported) != 1 {
		t.Fatalf("reported failures = %d, want 1", len(reported))
	}
}

func TestFixedUnixExecutableInputResolvesInstallationHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("covered by TestFixedExecutableInputResolvesInstallationHome on Windows")
	}
	home := filepath.Join(t.TempDir(), "Fictional Tool")
	executable := filepath.Join(home, "bin", "fictional-tool")
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("#!/bin/sh\necho 11.12.1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	platform := PlatformName(runtime.GOOS)
	manifest := json.RawMessage(fmt.Sprintf(`{
  "schemaVersion":0,"id":"dev.lithe.test.fixed-unix-tool","displayName":"Fixed Unix Tool",
  "version":"1.0.0","pluginAPIVersion":0,"requires":{"toolDefinitions":0},
  "vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
  "permissions":[],"toolDefinitions":[{
    "id":"fictional-tool","displayName":"Fictional Tool",
    "executableLayouts":[{"path":"bin/fictional-tool","platforms":[%q]}],
    "executables":[
      {"id":"shell","kind":"command","command":"fictional-tool"},
      {"id":"detected","kind":"toolchain","scope":"installed"}
    ],
    "version":{"arguments":["--version"],"pattern":"(\\d+(?:\\.\\d+)*)"},
    "commands":["fictional-tool"],
    "launch":["${executable}","${arguments}"]
  }]
}`, platform))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	selection, err := Resolve(ctx, core.NewClient(), t.TempDir(), ".", "fictional-tool", "", &Fixed{Home: executable}, []json.RawMessage{manifest}, Options{
		Platform:   platform,
		Home:       t.TempDir(),
		GlobalRoot: filepath.Join(t.TempDir(), "Lithe data"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if selection.Home == nil || canonical(t, home) != filepath.Clean(*selection.Home) {
		t.Fatalf("home = %v, want %s", selection.Home, canonical(t, home))
	}
	if selection.Version != "11.12.1" {
		t.Fatalf("version = %q, want 11.12.1", selection.Version)
	}
}
