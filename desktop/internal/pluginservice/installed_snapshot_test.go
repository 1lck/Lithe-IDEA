package pluginservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

type snapshotKernel struct {
	*fakeKernel
	selections int
	relayCalls int
	onSelect   func()
}

func (k *snapshotKernel) SelectInstalledPluginVersions(ctx context.Context, facts []core.InstalledPluginFact, includeDisabled bool) (core.InstalledPluginSelection, error) {
	k.selections++
	selection, err := k.fakeKernel.SelectInstalledPluginVersions(ctx, facts, includeDisabled)
	if k.onSelect != nil {
		k.onSelect()
	}
	return selection, err
}

func (k *snapshotKernel) ConfigureFunctionRelay(ctx context.Context, plugins []core.RelayPlugin, contexts []core.RelayContext) error {
	k.relayCalls++
	return k.fakeKernel.ConfigureFunctionRelay(ctx, plugins, contexts)
}

func snapshotEntry(t *testing.T, id, version, manifest string) pluginmanager.Entry {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return pluginmanager.Entry{Installed: pluginpkg.Installed{ID: id, Version: version, Path: directory}, Enabled: true}
}

// fixtureDeclaration reads a contract fixture manifest that Core validates, renamed to id along
// with the tool window and command IDs the plugin ID owns, for a test to adjust before
// encodeManifest.
func fixtureDeclaration(t *testing.T, rel, id string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(contractfixture.Path("fixtures/" + rel))
	if err != nil {
		t.Fatal(err)
	}
	var named struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &named); err != nil || named.ID == "" {
		t.Fatalf("fixture %s has no id: %v", rel, err)
	}
	var declaration map[string]any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(data), named.ID, id)), &declaration); err != nil {
		t.Fatal(err)
	}
	return declaration
}

func encodeManifest(t *testing.T, declaration map[string]any) string {
	t.Helper()
	data, err := json.Marshal(declaration)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// snapshotDeclaration is one valid manifest that every snapshot consumer reads something from:
// the tool-reference-launch fixture's script language, server, debug adapter and output link,
// joined with the Go Modules build system, the Subversion provider and one text tool window with
// its command. title names the window and the command.
func snapshotDeclaration(t *testing.T, id, title string) map[string]any {
	t.Helper()
	declaration := fixtureDeclaration(t, "run/tool-reference-launch.plugin.json", id)
	build := fixtureDeclaration(t, "build-systems/build-command-stdout.plugin.json", id)
	vcs := fixtureDeclaration(t, "vcs/vcs-provider.plugin.json", id)
	declaration["buildSystems"] = build["buildSystems"]
	declaration["vcsProviders"] = vcs["vcsProviders"]
	window, command := id+".window", id+".open"
	declaration["ui"] = map[string]any{
		"toolWindows": []any{map[string]any{"id": window, "title": title, "placement": "right", "text": "Snapshot"}},
		"commands":    []any{map[string]any{"id": command, "title": title, "toolWindowID": window, "placements": []any{"commandPalette"}}},
	}
	requires := declaration["requires"].(map[string]any)
	for _, capability := range []string{"buildSystems", "vcsProviders", "ui"} {
		requires[capability] = 0
	}
	declaration["requiresTools"] = append(declaration["requiresTools"].([]any), vcs["requiresTools"].([]any)...)
	declaration["permissions"] = append(declaration["permissions"].([]any), "process.build", "process.vcs", "ui.contribute")
	declaration["activationEvents"] = append(declaration["activationEvents"].([]any),
		"onBuildSystem:go", "onVcsRoot:svn", "onView:"+window, "onCommand:"+command)
	return declaration
}

func snapshotManifest(t *testing.T, id string) string {
	t.Helper()
	return encodeManifest(t, snapshotDeclaration(t, id, "Before"))
}

func TestInstalledToolWindowKeepsPackageIconDeclaration(t *testing.T) {
	declaration := snapshotDeclaration(t, "dev.lithe.test.snapshot", "Before")
	window := declaration["ui"].(map[string]any)["toolWindows"].([]any)[0].(map[string]any)
	window["icon"] = map[string]any{"path": "icons/light.svg", "darkPath": "icons/dark.svg", "mode": "original"}
	entry := snapshotEntry(t, "dev.lithe.test.snapshot", "1.0.0", encodeManifest(t, declaration))
	service := &Service{kernel: &fakeKernel{}}
	windows, err := service.ToolWindows(context.Background(), []pluginmanager.Entry{entry})
	want := pluginicons.Declaration{Path: "icons/light.svg", DarkPath: "icons/dark.svg", Mode: "original"}
	if err != nil || len(windows) != 1 {
		t.Fatalf("tool windows = %+v, %v", windows, err)
	}
	if windows[0].Icon != want || windows[0].IconHost != "" || windows[0].Package != entry.Installed.Path {
		t.Fatalf("package icon declaration = %+v, want %+v in its installed package", windows[0], want)
	}
}

// The windows a plugin draws itself reach the host as Core lists them, with the command that opens one.
func TestInstalledWindowsDrawnByTheirPlugin(t *testing.T) {
	const id = "dev.lithe.test.snapshot"
	declaration := snapshotDeclaration(t, id, "Before")
	contributed := declaration["ui"].(map[string]any)
	delete(contributed["toolWindows"].([]any)[0].(map[string]any), "text")
	contributed["toolWindows"].([]any)[0].(map[string]any)["processView"] = map[string]any{"function": "palette.open", "protocol": 3}
	contributed["windows"] = []any{map[string]any{
		"id": id + ".manager", "title": "Manager", "processView": map[string]any{"function": "manager.open", "protocol": 3},
		"minimumSize": map[string]any{"width": 640, "height": 420},
	}}
	contributed["commands"] = append(contributed["commands"].([]any),
		map[string]any{"id": id + ".manage", "title": "Manage", "windowID": id + ".manager", "order": 1, "placements": []any{"commandPalette"}})
	declaration["activationEvents"] = append(declaration["activationEvents"].([]any), "onView:"+id+".manager", "onCommand:"+id+".manage")
	entry := snapshotEntry(t, id, "1.0.0", encodeManifest(t, declaration))
	service := &Service{kernel: &fakeKernel{}}
	snapshot, err := service.ReadInstalled(context.Background(), []pluginmanager.Entry{entry})
	if err != nil {
		t.Fatal(err)
	}
	tools, err := snapshot.ToolWindows()
	if err != nil || len(tools) != 1 || tools[0].ProcessView == nil || *tools[0].ProcessView != (core.PluginProcessView{Function: "palette.open", Protocol: 3}) {
		t.Fatalf("tool windows = %+v, %v", tools, err)
	}
	windows := snapshot.ApplicationWindows()
	want := ApplicationWindow{
		PluginID: id, PluginName: tools[0].PluginName, Package: entry.Installed.Path, ID: id + ".manager", Title: "Manager",
		ProcessView: core.PluginProcessView{Function: "manager.open", Protocol: 3}, MinimumSize: core.ContributedWindowSize{Width: 640, Height: 420},
	}
	if len(windows) != 1 || windows[0] != want {
		t.Fatalf("windows = %+v, want %+v", windows, want)
	}
	commands, err := snapshot.ToolCommands()
	if err != nil || len(commands) != 2 || commands[0].WindowID != "" || commands[1].WindowID != want.ID || commands[1].ToolWindowID != "" {
		t.Fatalf("commands = %+v, %v", commands, err)
	}
}

func TestInstalledSnapshotKeepsOneManifestAcrossConsumers(t *testing.T) {
	ctx := context.Background()
	kernel := &snapshotKernel{fakeKernel: &fakeKernel{}}
	service := &Service{kernel: kernel}
	manifest := snapshotManifest(t, "dev.lithe.test.snapshot")
	entry := snapshotEntry(t, "dev.lithe.test.snapshot", "1.0.0", manifest)
	snapshot, err := service.ReadInstalled(ctx, []pluginmanager.Entry{entry})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(entry.Installed.Path, pluginpkg.ManifestFile)
	if err := os.WriteFile(path, []byte(encodeManifest(t, snapshotDeclaration(t, "dev.lithe.test.snapshot", "After"))), 0o600); err != nil {
		t.Fatal(err)
	}
	languages, err := service.LoadLanguagesFromSnapshot(ctx, snapshot)
	if err != nil || len(languages) != 1 || languages[0].ID != "script" {
		t.Fatalf("languages = %+v, %v", languages, err)
	}
	windows, err := snapshot.ToolWindows()
	if err != nil || len(windows) != 1 || windows[0].Title != "Before" {
		t.Fatalf("windows = %+v, %v", windows, err)
	}
	commands, err := snapshot.ToolCommands()
	if err != nil || len(commands) != 1 || commands[0].Title != "Before" {
		t.Fatalf("commands = %+v, %v", commands, err)
	}
	builds, err := snapshot.BuildPlugins()
	if err != nil || len(builds) != 1 || builds[0].Systems["go"].DisplayName != "Go Modules" {
		t.Fatalf("builds = %+v, %v", builds, err)
	}
	vcs, err := snapshot.VcsPlugins()
	if err != nil || len(vcs) != 1 || vcs[0].Providers[0].ID != "svn" {
		t.Fatalf("VCS = %+v, %v", vcs, err)
	}
	debug, err := snapshot.DebugPlugins()
	if err != nil || len(debug) != 1 || debug[0].Adapters[0].ID != "script" {
		t.Fatalf("debug = %+v, %v", debug, err)
	}
	links, err := snapshot.OutputLinkSources()
	if err != nil || len(links) != 1 || links[0].PluginID != entry.Installed.ID {
		t.Fatalf("links = %+v, %v", links, err)
	}
	sources, err := snapshot.SearchLanguageSources()
	if err != nil || len(sources) != 1 || sources[0].LanguageID != "script" {
		t.Fatalf("search languages = %+v, %v", sources, err)
	}
	tools := snapshot.ToolchainPlugins()
	if len(tools) != 1 || !bytes.Equal(tools[0].Manifest, []byte(manifest)) {
		t.Fatalf("toolchains = %+v", tools)
	}
	generators := snapshot.GeneratorPlugins()
	if len(generators) != 1 || !bytes.Equal(generators[0].Manifest, []byte(manifest)) {
		t.Fatalf("generators = %+v", generators)
	}
	if kernel.selections != 1 {
		t.Fatalf("selections = %d, want one for every consumer", kernel.selections)
	}

	// A second operation takes fresh bytes; retaining the first snapshot never
	// turns the service into a cache across installation or enablement changes.
	next, err := service.ReadInstalled(ctx, []pluginmanager.Entry{entry})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	windows, err = next.ToolWindows()
	if err != nil || len(windows) != 1 || windows[0].Title != "After" || kernel.selections != 2 {
		t.Fatalf("fresh snapshot = %+v, %v, selections=%d", windows, err, kernel.selections)
	}
}

func TestInstalledSnapshotPreservesPartialResultsAndReadErrors(t *testing.T) {
	ctx := context.Background()
	service := &Service{kernel: &snapshotKernel{fakeKernel: &fakeKernel{}}}
	healthy := snapshotEntry(t, "dev.lithe.test.healthy", "1.0.0", snapshotManifest(t, "dev.lithe.test.healthy"))
	missing := snapshotEntry(t, "dev.lithe.test.missing", "1.0.0", snapshotManifest(t, "dev.lithe.test.missing"))
	if err := os.Remove(filepath.Join(missing.Installed.Path, pluginpkg.ManifestFile)); err != nil {
		t.Fatal(err)
	}
	badVersion := snapshotEntry(t, "dev.lithe.test.bad-version", "invalid", snapshotManifest(t, "dev.lithe.test.bad-version"))
	snapshot, err := service.ReadInstalled(ctx, []pluginmanager.Entry{missing, healthy, badVersion})
	if !errors.Is(err, os.ErrNotExist) || !errors.Is(err, ErrPackageRead) || !strings.Contains(err.Error(), badVersion.Installed.ID) {
		t.Fatalf("missing joined read/selection diagnostics: %v", err)
	}
	if strings.Count(err.Error(), missing.Installed.ID) != 1 {
		t.Fatalf("read error repeated: %v", err)
	}
	windows, err := snapshot.ToolWindows()
	if err != nil || len(windows) != 1 || windows[0].PluginID != healthy.Installed.ID {
		t.Fatalf("healthy contribution = %+v, %v", windows, err)
	}
	brokenJSON := snapshotEntry(t, "dev.lithe.test.broken-json", "1.0.0", `{`)
	snapshot, err = service.ReadInstalled(ctx, []pluginmanager.Entry{brokenJSON, healthy})
	if err != nil {
		t.Fatal(err)
	}
	windows, err = snapshot.ToolWindows()
	if err == nil || len(windows) != 1 || windows[0].PluginID != healthy.Installed.ID || !strings.Contains(err.Error(), brokenJSON.Installed.ID) {
		t.Fatalf("partial parse result = %+v, %v", windows, err)
	}
}

func TestInstalledSnapshotUsesCoreVersionAndEnablementSelection(t *testing.T) {
	ctx := context.Background()
	kernel := &snapshotKernel{fakeKernel: &fakeKernel{}}
	service := &Service{kernel: kernel}
	old := snapshotEntry(t, "dev.lithe.test.versioned", "1.0.0", snapshotManifest(t, "dev.lithe.test.versioned"))
	latest := snapshotEntry(t, old.Installed.ID, "2.0.0", snapshotManifest(t, old.Installed.ID))
	entries := []pluginmanager.Entry{old, latest}
	snapshot, err := service.ReadInstalled(ctx, entries)
	if err != nil || len(snapshot.ToolchainPlugins()) != 1 || snapshot.ToolchainPlugins()[0].Version != "2.0.0" {
		t.Fatalf("version selection = %+v, %v", snapshot.ToolchainPlugins(), err)
	}
	entries[0].Enabled, entries[1].Enabled = false, false
	snapshot, err = service.ReadInstalled(ctx, entries)
	if err != nil || len(snapshot.ToolchainPlugins()) != 0 {
		t.Fatalf("disabled plugins remain active: %+v, %v", snapshot.ToolchainPlugins(), err)
	}
	inventory, err := service.readInstalled(ctx, entries, true)
	if err != nil {
		t.Fatal(err)
	}
	generators := inventory.GeneratorPlugins()
	if len(generators) != 1 || generators[0].Enabled || generators[0].Version != "2.0.0" {
		t.Fatalf("generator inventory lost disabled newest version: %+v", generators)
	}
	if kernel.selections != 3 {
		t.Fatalf("selections = %d, want one per operation", kernel.selections)
	}
}

func TestInstalledSnapshotCancelsBeforeManifestIO(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	kernel := &snapshotKernel{fakeKernel: &fakeKernel{}, onSelect: cancel}
	service := &Service{kernel: kernel}
	entry := pluginmanager.Entry{Installed: pluginpkg.Installed{ID: "dev.lithe.test.cancelled", Version: "1.0.0", Path: t.TempDir()}, Enabled: true}
	snapshot, err := service.ReadInstalled(ctx, []pluginmanager.Entry{entry})
	if !errors.Is(err, context.Canceled) || errors.Is(err, os.ErrNotExist) || len(snapshot.ToolchainPlugins()) != 0 {
		t.Fatalf("cancelled read = %+v, %v", snapshot, err)
	}
	emptyCtx, cancelEmpty := context.WithCancel(context.Background())
	defer cancelEmpty()
	emptyKernel := &snapshotKernel{fakeKernel: &fakeKernel{}, onSelect: cancelEmpty}
	emptySnapshot, err := (&Service{kernel: emptyKernel}).ReadInstalled(emptyCtx, nil)
	if !errors.Is(err, context.Canceled) || len(emptySnapshot.ToolchainPlugins()) != 0 {
		t.Fatalf("cancelled empty read = %+v, %v", emptySnapshot, err)
	}
}

func TestSyncFunctionRelayGuardsCancellationAndNilKernel(t *testing.T) {
	kernel := &snapshotKernel{fakeKernel: &fakeKernel{}}
	contexts := newWorkspaceContexts(t.TempDir())
	service := &Service{kernel: kernel, Contexts: contexts}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := service.SyncFunctionRelay(ctx, nil); !errors.Is(err, context.Canceled) || kernel.relayCalls != 0 {
		t.Fatalf("cancelled SyncFunctionRelay = %v, relayCalls = %d", err, kernel.relayCalls)
	}
	if err := (&Service{Contexts: contexts}).SyncFunctionRelay(context.Background(), nil); !errors.Is(err, ErrAssembly) {
		t.Fatalf("nil kernel SyncFunctionRelay = %v, want ErrAssembly", err)
	}
}

func TestInstalledSnapshotKeepsTheManifestSizeLimit(t *testing.T) {
	entry := snapshotEntry(t, "dev.lithe.test.large", "1.0.0", `{}`)
	file, err := os.OpenFile(filepath.Join(entry.Installed.Path, pluginpkg.ManifestFile), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = file.Truncate(MaxManifestBytes + 1)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("prepare oversized manifest: %v, %v", err, closeErr)
	}
	service := &Service{kernel: &snapshotKernel{fakeKernel: &fakeKernel{}}}
	snapshot, err := service.ReadInstalled(context.Background(), []pluginmanager.Entry{entry})
	if !errors.Is(err, ErrPackageRead) || len(snapshot.ToolchainPlugins()) != 0 {
		t.Fatalf("oversized manifest = %+v, %v", snapshot, err)
	}
}

func TestInstalledSnapshotIsolatesCorruptManifestsRejectedByCoreJSONParser(t *testing.T) {
	ctx := context.Background()
	service := &Service{kernel: &snapshotKernel{fakeKernel: &fakeKernel{}}}

	healthyDecl := snapshotDeclaration(t, "dev.lithe.test.healthy", "HealthyTitle")
	healthyDecl["displayName"] = "HEALTHY_ESCAPE_TOKEN"
	healthyRaw := strings.ReplaceAll(encodeManifest(t, healthyDecl), "HEALTHY_ESCAPE_TOKEN", `Healthy \\uD800 \uD83D\uDE00`)
	healthy := snapshotEntry(t, "dev.lithe.test.healthy", "1.0.0", healthyRaw)

	loneHigh := snapshotEntry(t, "dev.lithe.test.lone-high", "1.0.0", `{"id":"dev.lithe.test.lone-high","displayName":"Bad \uD800"}`)
	loneLow := snapshotEntry(t, "dev.lithe.test.lone-low", "1.0.0", `{"id":"dev.lithe.test.lone-low","displayName":"Bad \uDC00"}`)
	badUTF8 := snapshotEntry(t, "dev.lithe.test.bad-utf8", "1.0.0", "{\"id\":\"dev.lithe.test.bad-utf8\",\"displayName\":\"\xff\"}")
	deepJSON := snapshotEntry(t, "dev.lithe.test.deep", "1.0.0",
		`{"id":"dev.lithe.test.deep","extra":`+strings.Repeat("[", 200)+strings.Repeat("]", 200)+`}`)

	entries := []pluginmanager.Entry{loneHigh, healthy, loneLow, badUTF8, deepJSON}
	snapshot, err := service.ReadInstalled(ctx, entries)
	if err != nil {
		t.Fatalf("ReadInstalled unexpected error = %v", err)
	}

	windows, winErr := snapshot.ToolWindows()
	if !errors.Is(winErr, ErrPackageRead) {
		t.Fatalf("ToolWindows err = %v, want ErrPackageRead", winErr)
	}
	if len(windows) != 1 || windows[0].PluginID != healthy.Installed.ID {
		t.Fatalf("ToolWindows = %+v, err = %v, want healthy plugin intact", windows, winErr)
	}
	for _, corruptID := range []string{loneHigh.Installed.ID, loneLow.Installed.ID, badUTF8.Installed.ID, deepJSON.Installed.ID} {
		if !strings.Contains(winErr.Error(), corruptID) {
			t.Fatalf("ToolWindows err = %v, missing %s", winErr, corruptID)
		}
	}

	commands, cmdErr := snapshot.ToolCommands()
	if !errors.Is(cmdErr, ErrPackageRead) || len(commands) != 1 || commands[0].PluginID != healthy.Installed.ID {
		t.Fatalf("ToolCommands = %+v, %v", commands, cmdErr)
	}

	languages, langErr := service.LoadLanguagesFromSnapshot(ctx, snapshot)
	if !errors.Is(langErr, ErrPackageRead) || len(languages) != 1 || languages[0].ID != "script" {
		t.Fatalf("LoadLanguagesFromSnapshot = %+v, %v", languages, langErr)
	}

	summaries, sumErr := service.InstalledSummaries(ctx, entries)
	if !errors.Is(sumErr, ErrPackageRead) || len(summaries) != len(entries) {
		t.Fatalf("InstalledSummaries = %+v, %v", summaries, sumErr)
	}
	foundHealthySummary := false
	for _, row := range summaries {
		if row.Entry.Installed.ID == healthy.Installed.ID {
			foundHealthySummary = true
			if len(row.Summary.Capabilities) == 0 {
				t.Fatalf("healthy summary lost capabilities: %+v", row.Summary)
			}
		}
	}
	if !foundHealthySummary {
		t.Fatalf("InstalledSummaries missing healthy plugin: %+v", summaries)
	}
}

func TestInstalledSummariesKeepsPackageRowsWithoutCore(t *testing.T) {
	entries := []pluginmanager.Entry{
		{Installed: pluginpkg.Installed{ID: "dev.lithe.test.z"}},
		{Installed: pluginpkg.Installed{ID: "dev.lithe.test.a"}},
	}
	for _, tc := range []struct {
		name    string
		service *Service
	}{
		{"nil receiver", nil},
		{"missing kernel", &Service{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := tc.service.InstalledSummaries(t.Context(), entries)
			if !errors.Is(err, ErrAssembly) {
				t.Fatalf("InstalledSummaries error = %v, want ErrAssembly", err)
			}
			if len(rows) != 2 || rows[0].Summary.PluginID != entries[1].Installed.ID || rows[1].Summary.PluginID != entries[0].Installed.ID {
				t.Fatalf("want fallback rows sorted by ID, got %+v", rows)
			}
		})
	}
}

type localizedSnapshotKernel struct {
	*fakeKernel
}

func (k *localizedSnapshotKernel) InstalledContributionsLocalized(ctx context.Context, plugins []core.InstalledPluginManifest, language string) (core.InstalledContributions, error) {
	return core.NewClient().InstalledContributionsLocalized(ctx, plugins, language)
}

func TestInstalledSummariesAndBuildPresentationLocalizeLabels(t *testing.T) {
	const pluginID = "dev.lithe.test.l10n-summary"
	manifest := `{
  "schemaVersion": 0,
  "id": "` + pluginID + `",
  "displayName": "Summary L10n",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": { "ui": 0, "agents": 0, "backend": 0, "buildSystems": 0, "buildProviders": 0 },
  "requiresTools": ["sample-agent"],
  "vendor": { "id": "dev.lithe", "displayName": "Lithe", "signatureRequirement": "publisherPackage" },
  "permissions": ["ui.contribute", "agents.run", "backend.launch", "process.build", "languageServer.launch"],
  "activationEvents": ["onView:` + pluginID + `.panel", "onCommand:` + pluginID + `.open", "onBuildSystem:simple"],
  "ui": {
    "toolWindows": [{ "id": "` + pluginID + `.panel", "title": "Sample Panel", "placement": "right", "text": "hello" }],
    "commands": [{ "id": "` + pluginID + `.open", "title": "Open Panel", "toolWindowID": "` + pluginID + `.panel", "placements": ["commandPalette"] }]
  },
  "agents": [{ "id": "alpha", "displayName": "Alpha Agent", "tool": "sample-agent", "terminal": { "arguments": [] } }],
  "buildSystems": [{
    "id": "simple",
    "displayName": "Simple Build",
    "detection": { "markers": ["simple.cfg"] },
    "invocation": { "executables": [{ "kind": "command", "command": "simple" }] },
    "provider": { "launch": { "kind": "systemCommand", "commands": ["simple-provider"] }, "executesProjectCode": false, "mayUseNetwork": false },
    "model": { "source": "provider" },
    "tasks": [
      { "id": "check", "displayName": "Check", "group": "verification", "scopes": ["workspace"], "source": "provider", "arguments": [] },
      { "id": "lint", "displayName": "Lint", "group": "verification", "scopes": ["workspace"], "source": "provider", "arguments": [] }
    ],
    "run": [{ "id": "serve", "source": "provider", "name": "Serve App", "fromTargets": { "tags": ["application"] }, "arguments": [], "execution": "service" }]
  }],
  "backend": { "launch": { "kind": "packaged", "path": "bin/backend" } }
}`
	entry := snapshotEntry(t, pluginID, "1.0.0", manifest)
	l10nDir := filepath.Join(entry.Installed.Path, "l10n")
	if err := os.MkdirAll(l10nDir, 0o700); err != nil {
		t.Fatal(err)
	}
	zh := `{
  "ui": {
    "toolWindows": { "` + pluginID + `.panel": { "title": "示例面板" } },
    "commands": { "` + pluginID + `.open": { "title": "打开面板" } }
  },
  "agents": { "alpha": { "displayName": "阿尔法智能体" } },
  "buildSystems": {
    "simple": {
      "displayName": "简易构建",
      "run": { "serve": { "name": "启动服务" } },
      "tasks": { "check": { "displayName": "检查" } }
    }
  }
}`
	if err := os.WriteFile(filepath.Join(l10nDir, "zh-Hans.json"), []byte(zh), 0o600); err != nil {
		t.Fatal(err)
	}

	service := &Service{kernel: &localizedSnapshotKernel{fakeKernel: &fakeKernel{}}}
	service.SetRuntimeLanguage("zh-Hans")
	ctx := t.Context()

	summaries, err := service.InstalledSummaries(ctx, []pluginmanager.Entry{entry})
	if err != nil {
		t.Fatalf("InstalledSummaries error = %v", err)
	}
	capTitle := func(kind, id string) string {
		for _, c := range summaries[0].Summary.Capabilities {
			if c.Kind == kind && c.ID == id {
				return c.Title
			}
		}
		return ""
	}
	if capTitle("agent", "alpha") != "阿尔法智能体" || capTitle("buildSystem", "simple") != "简易构建" ||
		capTitle("toolWindow", pluginID+".panel") != "示例面板" || capTitle("command", pluginID+".open") != "打开面板" {
		t.Fatalf("localized summary capabilities = %+v", summaries[0].Summary.Capabilities)
	}

	// LocalizeBuildPresentation updates displayName, run name, and task displayName for build-only plugins.
	snapshot, err := service.ReadInstalled(ctx, []pluginmanager.Entry{entry})
	if err != nil {
		t.Fatal(err)
	}
	plugins, err := snapshot.BuildPlugins()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := core.NewClient().LocalizeBuildOptions(ctx, "zh-Hans", []core.BuildOptionPlugin{{
		Manifest:      json.RawMessage(manifest),
		Localizations: map[string]string{"l10n/zh-Hans.json": zh},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.LocalizeBuildPresentation(ctx, plugins, texts); err != nil {
		t.Fatal(err)
	}
	bs := plugins[0].Systems["simple"]
	if bs.DisplayName != "简易构建" || bs.Runs[0].Name != "启动服务" || bs.Tasks[0].DisplayName != "检查" || bs.Tasks[1].DisplayName != "Lint" {
		t.Fatalf("localized BuildSystemDeclaration = %+v", bs)
	}

	// Rejected localization reports the error and falls back to manifest titles.
	if err := os.WriteFile(filepath.Join(l10nDir, "zh-Hans.json"), []byte(`{"agents":{"alpha":{"displayName":""}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fallback, err := service.InstalledSummaries(ctx, []pluginmanager.Entry{entry})
	if err == nil || !strings.Contains(err.Error(), "plugin.ui.invalidLocalization") {
		t.Fatalf("expected plugin.ui.invalidLocalization error, got %v", err)
	}
	foundAgent := false
	for _, c := range fallback[0].Summary.Capabilities {
		if c.Kind == "agent" && c.ID == "alpha" {
			foundAgent = true
			if c.Title != "Alpha Agent" {
				t.Fatalf("fallback agent title = %q, want Alpha Agent", c.Title)
			}
		}
	}
	if !foundAgent {
		t.Fatalf("fallback summary missing agent capability: %+v", fallback[0].Summary.Capabilities)
	}
}
