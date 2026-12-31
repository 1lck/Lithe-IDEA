package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// fixtureEntrypointVariable tells the copied test binary it is the entrypoint a provider run
// started (TestFixtureEntrypointRunner).
const fixtureEntrypointVariable = "LITHE_FIXTURE_ENTRYPOINT"

// TestFixtureEntrypointRunner is the program the entrypoint fixture's prepared run starts: it
// prints the arguments it got and exits.
func TestFixtureEntrypointRunner(t *testing.T) {
	if os.Getenv(fixtureEntrypointVariable) == "" {
		t.Skip("not a fixture entrypoint run")
	}
	fmt.Println("entrypoint ran")
	os.Exit(0)
}

// providerEntrypointsManifest is the provider fixture with an entrypoint run (buildProviders 1).
var providerEntrypointsManifest = strings.Replace(strings.Replace(providerTestsManifest,
	`"requires": {"buildProviders": 0,`, `"requires": {"buildProviders": 1,`, 1),
	`"model": {"source": "provider"},`,
	`"model": {"source": "provider"},
    "run": [{"id": "main", "source": "provider", "name": "Main Class", "entrypoints": true}],`, 1)

// entrypointHarness installs the entrypoint provider fixture and puts the fixture build tool
// and the copied test binary, as fixture-service, on PATH.
func entrypointHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithOptions(t, entrypointOptions(t, "dark", "zh-Hans"))
}

// entrypointOptions are entrypointHarness's options in theme and language.
func entrypointOptions(t *testing.T, theme, language string) Options {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"`+theme+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(dir)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.provider-tests", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(providerEntrypointsManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(installed, "provider"))
	if err := pluginstate.New(preferences).SetEnabled("dev.lithe.test.provider-tests", true); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	tool, program := filepath.Join(bin, "fixture-tool"), filepath.Join(bin, "fixture-service")
	if runtime.GOOS == "windows" {
		tool, program = tool+".exe", program+".exe"
		t.Setenv("PATHEXT", ".EXE")
	}
	if err := writeFakeExecutable(tool); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, program)
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	return Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{language},
		// The provider is a copy of this large instrumented test binary: under load its start
		// can exceed Core's 10s default. The bound stays finite.
		PluginInitializeTimeout: 60 * time.Second,
	}
}

// entrypointWorkspace is the fixture workspace: src/Main.java holds the entrypoint the
// provider finds, src/Util.java none.
func entrypointWorkspace(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "EntrypointDemo")
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"fixture.marker", "entrypoints.marker"} {
		if err := os.WriteFile(filepath.Join(root, marker), []byte("fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sources := map[string]string{
		"Main.java": "package example;\n\npublic final class Main {\n    public static void main(String[] args) {\n        System.out.println(\"entrypoint ran\");\n    }\n}\n",
		"Util.java": "package example;\n\nfinal class Util {\n}\n",
	}
	for name, text := range sources {
		if err := os.WriteFile(filepath.Join(root, "src", name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// The innermost instance can fail before talking to its provider. Keep the
// outer instance eligible and stop immediately after its first model match.
func TestCurrentFileContinuesAfterNestedEntrypointFailure(t *testing.T) {
	h := entrypointHarness(t)
	h.open(entrypointWorkspace(t))
	p := h.app.project
	awaitStateWithin(t, h, time.Minute, "the outer provider model", func() bool {
		return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded
	})
	outer := p.build.instances[0]
	inner := outer
	inner.Root = "src"
	const file = "src/Main.java"
	candidates, err := h.app.entrypointCandidates(p, []buildInstance{outer, inner, outer}, file, titleActionRun)
	if err != nil || len(candidates) != 3 || candidates[0].index != 1 || candidates[1].index != 0 || candidates[2].index != 2 {
		t.Fatalf("unexpected candidate order or error: %v, %v", candidates, err)
	}
	var queries []string
	kernel := entrypointDiscoveryKernel{Kernel: h.app.kernel, discover: func(_ context.Context, request core.BuildPlanRequest) error {
		queries = append(queries, request.Root)
		if request.Root == "src" {
			return errors.New("nested provider failed")
		}
		return nil
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	found, err := h.app.findEntrypoint(ctx, p, kernel, candidates, file, titleActionRun)
	if err != nil || found == nil || found.entry.Entrypoint != "example.Main" || found.project.Path != outer.Model.Projects[0].Path {
		t.Fatalf("entrypoint = %+v, error = %v", found, err)
	}
	if !slices.Equal(queries, []string{"src", outer.Root}) {
		t.Fatalf("provider queries = %v", queries)
	}
}

// Run on Current File asks the build provider for the open file's entrypoint, saves it as a
// local run configuration named after it, selects it in the title bar and starts it without a
// target, with the entrypoint as launchOptions.entrypoint. A file without an entrypoint says
// so, and running the entrypoint again reuses the saved configuration.
func TestRunOnCurrentFileStartsTheEntrypointAndSavesItsConfiguration(t *testing.T) {
	h := entrypointHarness(t)
	root := entrypointWorkspace(t)
	h.open(root)
	p := h.app.project
	h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
	awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
		return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
	})
	if runs := p.build.instances[0].System.EntrypointRuns; len(runs) != 1 || runs[0].ID != "main" {
		t.Fatalf("entrypoint runs = %+v, want the declared main run", runs)
	}
	if len(p.runConfigs.list) != 0 {
		t.Fatalf("configurations = %+v, want none before a run: an entrypoint run lists nothing by itself", p.runConfigs.list)
	}

	notRunnable := i18n.Shared(h.app.language(), "desktop.title.currentFileNotRunnable")
	openSource(t, h, p, filepath.Join(root, "src", "Util.java"))
	h.app.post(func(a *App) {
		a.chooseTitleConfiguration(p, "")
		a.titleRun(p)
	})
	awaitStateWithin(t, h, time.Minute, "the answer for a file without an entrypoint", func() bool {
		return slices.Contains(noticeTexts(h.app), notRunnable)
	})
	if len(p.runConfigs.list) != 0 || p.build.active() {
		t.Fatalf("a file without an entrypoint saved %+v or started a run", p.runConfigs.list)
	}

	openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
	h.app.post(func(a *App) { a.titleRun(p) })
	first := awaitProcessRun(t, h, p, "Main", nil)
	if !strings.Contains(first.output.all(), "entrypoint ran") {
		t.Fatalf("console:\n%s", first.output.all())
	}
	if len(p.runConfigs.list) != 1 || p.runConfigs.currentFile || p.runConfigs.selected != p.runConfigs.list[0].ID {
		t.Fatalf("configurations = %+v selected %q current file %v, want the saved Main chosen", p.runConfigs.list, p.runConfigs.selected, p.runConfigs.currentFile)
	}
	saved := p.runConfigs.list[0]
	reference, ok := saved.BuildReference()
	if !ok || reference.Run != "main" || reference.TargetID != "" || saved.Name != "Main" {
		t.Fatalf("saved configuration = %+v reference %+v", saved, reference)
	}
	data, err := os.ReadFile(filepath.Join(root, "prepare-run.json"))
	if err != nil {
		t.Fatal(err)
	}
	var prepared struct {
		Target        json.RawMessage `json:"target"`
		LaunchOptions struct {
			Entrypoint string `json:"entrypoint"`
		} `json:"launchOptions"`
	}
	if err := json.Unmarshal(data, &prepared); err != nil {
		t.Fatal(err)
	}
	if prepared.LaunchOptions.Entrypoint != "example.Main" || (len(prepared.Target) != 0 && string(prepared.Target) != "null") {
		t.Fatalf("prepareRun params = %s, want the entrypoint and no target", data)
	}

	// Current File again finds the same entrypoint and reuses its configuration.
	h.app.post(func(a *App) {
		a.chooseTitleConfiguration(p, "")
		a.titleRun(p)
	})
	awaitProcessRun(t, h, p, "Main", first)
	if len(p.runConfigs.list) != 1 || p.runConfigs.list[0].ID != saved.ID {
		t.Fatalf("configurations = %+v, want the one saved Main", p.runConfigs.list)
	}
}

// openSource opens file in the editor and waits until it is the selected document, which Run
// on Current File reads.
func openSource(t *testing.T, h *harness, p *project, file string) {
	t.Helper()
	h.app.post(func(a *App) { a.openFileAtPosition(p, file, 0, 0) })
	awaitStateWithin(t, h, 10*time.Second, "the open "+filepath.Base(file), func() bool {
		doc := p.selectedDocument(p.docs.group)
		return doc != nil && doc.path == file
	})
}

func TestCurrentFileUsesAnEditorRunActionWithoutABuildEntrypoint(t *testing.T) {
	h := debugHarness(t)
	root := t.TempDir()
	writeFixture(t, root, map[string]string{"source.txt": "entry\n"})
	h.open(root)
	p := h.app.project
	openSource(t, h, p, filepath.Join(root, "source.txt"))
	d := p.selectedDocument(p.docs.group)
	if d.view.Revision() != 0 {
		t.Fatalf("test needs the initial revision, got %d", d.view.Revision())
	}
	h.app.post(func(a *App) {
		p.build.loaded = true
		d.actions = []pluginservice.EditorAction{{
			Title: "Run editor entry", Icon: "run",
			Range: pluginservice.EditorActionRange{StartLine: 1, StartColumn: 1},
		}}
		a.chooseTitleConfiguration(p, "")
		a.titleRun(p)
	})
	h.settle()
	want := i18n.SharedFormat(h.app.language(), "desktop.editorActions.starting", map[string]string{"label": "Run editor entry"})
	if !slices.Contains(noticeTexts(h.app), want) {
		t.Fatalf("Run did not invoke the editor entry: notices = %v", noticeTexts(h.app))
	}
}

type entrypointCreateSpyKernel struct {
	Kernel
	creates  atomic.Int32
	selects  atomic.Int32
	onSelect func(context.Context, core.RunContextSelectionRequest) (string, bool, error)
}

func (k *entrypointCreateSpyKernel) SelectRunContextConfiguration(ctx context.Context, request core.RunContextSelectionRequest) (string, bool, error) {
	k.selects.Add(1)
	if k.onSelect != nil {
		return k.onSelect(ctx, request)
	}
	return k.Kernel.SelectRunContextConfiguration(ctx, request)
}

func (k *entrypointCreateSpyKernel) CreateRunEntrypointConfiguration(ctx context.Context, request core.RunEntrypointConfigurationRequest) (string, []core.RunConfigChange, error) {
	k.creates.Add(1)
	return k.Kernel.CreateRunEntrypointConfiguration(ctx, request)
}

func TestRunOnCurrentFileReusesExistingContextConfiguration(t *testing.T) {
	h := entrypointHarness(t)
	spy := &entrypointCreateSpyKernel{Kernel: h.app.kernel}
	h.app.kernel = spy
	root := entrypointWorkspace(t)
	h.open(root)
	p := h.app.project
	h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
	awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
		return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
	})
	openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
	h.app.post(func(a *App) {
		a.chooseTitleConfiguration(p, "")
		a.titleRun(p)
	})
	first := awaitProcessRun(t, h, p, "Main", nil)
	if spy.creates.Load() != 1 || spy.selects.Load() != 1 {
		t.Fatalf("first run creates = %d selects = %d, want 1 and 1", spy.creates.Load(), spy.selects.Load())
	}
	localPath := filepath.Join(root, ".lithe", "run", "plugin", "dev.lithe.test.provider-tests.local.toml")
	raw, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatal(err)
	}
	renamed := strings.Replace(string(raw), `name = "Main"`, `name = "Custom Main"`, 1)
	if renamed == string(raw) {
		t.Fatalf("expected saved local config to contain name = \"Main\":\n%s", raw)
	}
	if err := os.WriteFile(localPath, []byte(renamed), 0o600); err != nil {
		t.Fatal(err)
	}
	savedID := p.runConfigs.list[0].ID
	h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
	awaitStateWithin(t, h, time.Minute, "the renamed configuration", func() bool {
		cfg := p.runConfigs.configuration(savedID)
		return p.runConfigsSettled() && cfg != nil && cfg.Name == "Custom Main"
	})

	h.app.post(func(a *App) {
		a.chooseTitleConfiguration(p, "")
		a.titleRun(p)
	})
	awaitProcessRun(t, h, p, "Custom Main", first)
	if spy.creates.Load() != 1 || spy.selects.Load() != 2 {
		t.Fatalf("second run creates = %d selects = %d, want 1 and 2 (reuse without rewrite)", spy.creates.Load(), spy.selects.Load())
	}
	after, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != renamed {
		t.Fatalf("second run rewrote local config:\ngot:\n%s\nwant:\n%s", after, renamed)
	}
}

func TestRunOnCurrentFileReusesTeamLayerConfiguration(t *testing.T) {
	h := entrypointHarness(t)
	root := entrypointWorkspace(t)
	h.open(root)
	p := h.app.project
	h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
	awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
		return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
	})
	// Generate a valid plugin TOML document via Core's local writer, then relocate it to the
	// shared project (team) layer so no local configuration exists before Current File runs.
	ctx := t.Context()
	plugins := h.app.runConfigPlugins(ctx)
	instance := p.build.instances[0]
	teamID, changes, err := h.app.kernel.CreateRunEntrypointConfiguration(ctx, core.RunEntrypointConfigurationRequest{
		Root: root, Name: "Team Main",
		Build: core.RunProviderReference{
			PluginID: instance.PluginID, BuildSystemID: instance.BuildSystemID, Root: instance.Root,
			Run: "main", ProjectID: instance.Model.Projects[0].ID, Execution: "application", UserArguments: []string{},
		},
		Entrypoint: "example.Main",
		Plugins:    plugins,
	})
	if err != nil || len(changes) != 1 || changes[0].Content == nil {
		t.Fatalf("CreateRunEntrypointConfiguration() = %q, %+v, %v", teamID, changes, err)
	}
	teamPath := filepath.Join(root, ".lithe", "run", "plugin", "dev.lithe.test.provider-tests.toml")
	if err := os.MkdirAll(filepath.Dir(teamPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(teamPath, []byte(*changes[0].Content), 0o600); err != nil {
		t.Fatal(err)
	}
	spy := &entrypointCreateSpyKernel{Kernel: h.app.kernel}
	h.app.kernel = spy
	localPath := filepath.Join(root, ".lithe", "run", "plugin", "dev.lithe.test.provider-tests.local.toml")
	h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
	awaitStateWithin(t, h, time.Minute, "the team layer configuration", func() bool {
		cfg := p.runConfigs.configuration(teamID)
		return p.runConfigsSettled() && cfg != nil && cfg.Name == "Team Main" && cfg.Source == "project"
	})

	openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
	h.app.post(func(a *App) {
		a.chooseTitleConfiguration(p, "")
		a.titleRun(p)
	})
	awaitProcessRun(t, h, p, "Team Main", nil)
	if spy.creates.Load() != 0 {
		t.Fatalf("creates = %d, want 0 when team layer already defines matching entrypoint", spy.creates.Load())
	}
	if _, err := os.Stat(localPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no local config to be created, stat err = %v", err)
	}
}

func TestEntrypointContextSelectionPriorityAndBoundaries(t *testing.T) {
	client := core.NewClient()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	makeCfg := func(id, source, root, entrypoint string, disabled bool, avail *core.RunAvailability) core.RunConfiguration {
		ref, err := json.Marshal(core.RunProviderReference{
			PluginID: "dev.lithe.test.provider", BuildSystemID: "fixture", Root: root,
			Run: "main", ProjectID: "app", Execution: "application", UserArguments: []string{},
		})
		if err != nil {
			t.Fatal(err)
		}
		buildRun, err := json.Marshal(map[string]string{"entrypoint": entrypoint})
		if err != nil {
			t.Fatal(err)
		}
		return core.RunConfiguration{
			ID: id, Provider: "build.provider", Source: source, Disabled: disabled, Availability: avail,
			Extensions: map[string]json.RawMessage{"build": ref, "build-run": buildRun},
		}
	}
	found := entrypointFound{
		instance: buildInstance{
			BuildInstance: core.BuildInstance{BuildSystemID: "fixture", Root: "Services/App"},
			PluginID:      "dev.lithe.test.provider",
		},
		entry:   core.BuildRunEntrypoint{Run: "main", Entrypoint: "example.Main"},
		project: core.BuildProject{ID: "app"},
	}

	t.Run("preferred second match wins", func(t *testing.T) {
		req, err := entrypointContextSelectionRequest(found, []core.RunConfiguration{
			makeCfg("user:first", "local", "Services/App", "example.Main", false, nil),
			makeCfg("user:second", "local", "Services/App", "example.Main", false, nil),
		}, "user:second", false)
		if err != nil {
			t.Fatal(err)
		}
		id, matched, err := client.SelectRunContextConfiguration(ctx, req)
		if err != nil || !matched || id != "user:second" {
			t.Fatalf("got (%q, %v, %v), want (\"user:second\", true, nil)", id, matched, err)
		}
	})

	t.Run("edited generated entry beats unedited generated", func(t *testing.T) {
		req, err := entrypointContextSelectionRequest(found, []core.RunConfiguration{
			makeCfg("generated:one", "generated", "Services/App", "example.Main", false, nil),
			makeCfg("generated:edited", "project", "Services/App", "example.Main", false, nil),
		}, "", false)
		if err != nil {
			t.Fatal(err)
		}
		id, matched, err := client.SelectRunContextConfiguration(ctx, req)
		if err != nil || !matched || id != "generated:edited" {
			t.Fatalf("got (%q, %v, %v), want (\"generated:edited\", true, nil)", id, matched, err)
		}
	})

	t.Run("disabled and unavailable entries are skipped", func(t *testing.T) {
		req, err := entrypointContextSelectionRequest(found, []core.RunConfiguration{
			makeCfg("user:disabled", "local", "Services/App", "example.Main", true, nil),
			makeCfg("user:unavailable", "local", "Services/App", "example.Main", false, &core.RunAvailability{Status: "unavailable", Code: "missing"}),
			makeCfg("user:active", "local", "Services/App", "example.Main", false, nil),
		}, "user:disabled", false)
		if err != nil {
			t.Fatal(err)
		}
		id, matched, err := client.SelectRunContextConfiguration(ctx, req)
		if err != nil || !matched || id != "user:active" {
			t.Fatalf("got (%q, %v, %v), want (\"user:active\", true, nil)", id, matched, err)
		}
	})

	t.Run("path case policy applies to source path only", func(t *testing.T) {
		winFound := found
		winFound.instance.Root = `Services\App`
		reqCI, err := entrypointContextSelectionRequest(winFound, []core.RunConfiguration{
			makeCfg("wrong-symbol", "local", "services/app", "example.main", false, nil),
			makeCfg("match-path", "local", "services/app", "example.Main", false, nil),
		}, "", true)
		if err != nil {
			t.Fatal(err)
		}
		if id, matched, err := client.SelectRunContextConfiguration(ctx, reqCI); err != nil || !matched || id != "match-path" {
			t.Fatalf("case-insensitive got (%q, %v, %v), want (\"match-path\", true, nil)", id, matched, err)
		}
		reqCS, err := entrypointContextSelectionRequest(found, []core.RunConfiguration{
			makeCfg("wrong-case", "local", "services/app", "example.Main", false, nil),
		}, "", false)
		if err != nil {
			t.Fatal(err)
		}
		if id, matched, err := client.SelectRunContextConfiguration(ctx, reqCS); err != nil || matched || id != "" {
			t.Fatalf("case-sensitive got (%q, %v, %v), want (\"\", false, nil)", id, matched, err)
		}
	})

	t.Run("malformed build-run extension reports error and skips symbol", func(t *testing.T) {
		bad := makeCfg("user:bad", "local", "Services/App", "example.Main", false, nil)
		bad.Extensions["build-run"] = json.RawMessage(`{invalid`)
		good := makeCfg("user:good", "local", "Services/App", "example.Main", false, nil)
		req, err := entrypointContextSelectionRequest(found, []core.RunConfiguration{bad, good}, "", false)
		if err == nil {
			t.Fatal("expected decode error for malformed build-run extension")
		}
		if id, matched, err := client.SelectRunContextConfiguration(ctx, req); err != nil || !matched || id != "user:good" {
			t.Fatalf("got (%q, %v, %v), want (\"user:good\", true, nil)", id, matched, err)
		}
	})

	t.Run("empty source falls back to generated prefix and filters target or identity mismatches", func(t *testing.T) {
		withTarget := makeCfg("user:target", "local", "Services/App", "example.Main", false, nil)
		targetRef, err := json.Marshal(core.RunProviderReference{
			PluginID: "dev.lithe.test.provider", BuildSystemID: "fixture", Root: "Services/App",
			Run: "main", ProjectID: "app", TargetID: "jar", Execution: "application", UserArguments: []string{},
		})
		if err != nil {
			t.Fatal(err)
		}
		withTarget.Extensions["build"] = targetRef
		otherPlugin := makeCfg("user:other-plugin", "local", "Services/App", "example.Main", false, nil)
		otherRef, err := json.Marshal(core.RunProviderReference{
			PluginID: "dev.lithe.test.other", BuildSystemID: "fixture", Root: "Services/App",
			Run: "main", ProjectID: "app", Execution: "application", UserArguments: []string{},
		})
		if err != nil {
			t.Fatal(err)
		}
		otherPlugin.Extensions["build"] = otherRef
		fallbackGen := makeCfg("generated:fallback", "", "Services/App", "example.Main", false, nil)
		edited := makeCfg("user:edited", "local", "Services/App", "example.Main", false, nil)

		req, err := entrypointContextSelectionRequest(found, []core.RunConfiguration{withTarget, otherPlugin, fallbackGen, edited}, "", false)
		if err != nil {
			t.Fatal(err)
		}
		if len(req.Candidates) != 2 || !req.Candidates[0].Generated || req.Candidates[1].Generated {
			t.Fatalf("candidates = %+v, want [generated:fallback(gen=true), user:edited(gen=false)]", req.Candidates)
		}
		if id, matched, err := client.SelectRunContextConfiguration(ctx, req); err != nil || !matched || id != "user:edited" {
			t.Fatalf("got (%q, %v, %v), want (\"user:edited\", true, nil)", id, matched, err)
		}
	})
}

func seedTeamEntrypointConfiguration(t *testing.T, h *harness, p *project, root, name string) string {
	t.Helper()
	ctx := t.Context()
	plugins := h.app.runConfigPlugins(ctx)
	instance := p.build.instances[0]
	teamID, changes, err := h.app.kernel.CreateRunEntrypointConfiguration(ctx, core.RunEntrypointConfigurationRequest{
		Root: root, Name: name,
		Build: core.RunProviderReference{
			PluginID: instance.PluginID, BuildSystemID: instance.BuildSystemID, Root: instance.Root,
			Run: "main", ProjectID: instance.Model.Projects[0].ID, Execution: "application", UserArguments: []string{},
		},
		Entrypoint: "example.Main",
		Plugins:    plugins,
	})
	if err != nil || len(changes) != 1 || changes[0].Content == nil {
		t.Fatalf("CreateRunEntrypointConfiguration() = %q, %+v, %v", teamID, changes, err)
	}
	teamPath := filepath.Join(root, ".lithe", "run", "plugin", "dev.lithe.test.provider-tests.toml")
	if err := os.MkdirAll(filepath.Dir(teamPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(teamPath, []byte(*changes[0].Content), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
	awaitStateWithin(t, h, time.Minute, "the team layer configuration", func() bool {
		cfg := p.runConfigs.configuration(teamID)
		return p.runConfigsSettled() && cfg != nil && cfg.Name == name && cfg.Source == "project"
	})
	return teamID
}

func TestRunOnCurrentFileRejectsStaleContextSelectionAndErrorsWithoutDuplicating(t *testing.T) {
	t.Run("stale selection after document switch is dropped", func(t *testing.T) {
		h := entrypointHarness(t)
		root := entrypointWorkspace(t)
		h.open(root)
		p := h.app.project
		h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
		awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
			return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
		})
		// Seed a real matching configuration so this test would fail if the docChanged guard were removed.
		teamID := seedTeamEntrypointConfiguration(t, h, p, root, "Team Main")
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		spy := &entrypointCreateSpyKernel{
			Kernel: h.app.kernel,
			onSelect: func(ctx context.Context, req core.RunContextSelectionRequest) (string, bool, error) {
				started <- struct{}{}
				select {
				case <-release:
					return teamID, true, nil
				case <-ctx.Done():
					return "", false, ctx.Err()
				}
			},
		}
		h.app.kernel = spy
		runsBefore := len(p.build.runs)
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		h.app.post(func(a *App) {
			a.chooseTitleConfiguration(p, "")
			a.titleRun(p)
		})
		awaitValueWithin(t, h, 15*time.Second, started, "context selection start")
		openSource(t, h, p, filepath.Join(root, "src", "Util.java"))
		close(release)
		awaitStateWithin(t, h, 15*time.Second, "stale selection completion", func() bool {
			return !p.runConfigs.findingEntrypoint
		})
		if !p.runConfigs.currentFile || p.build.active() || len(p.build.runs) != runsBefore || spy.creates.Load() != 0 {
			t.Fatalf("stale selection mutated state: currentFile=%v active=%v runs=%d(want %d) creates=%d",
				p.runConfigs.currentFile, p.build.active(), len(p.build.runs), runsBefore, spy.creates.Load())
		}
	})

	t.Run("stale reused selection after config generation change is dropped", func(t *testing.T) {
		h := entrypointHarness(t)
		root := entrypointWorkspace(t)
		h.open(root)
		p := h.app.project
		h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
		awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
			return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
		})
		teamID := seedTeamEntrypointConfiguration(t, h, p, root, "Team Main")
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		spy := &entrypointCreateSpyKernel{
			Kernel: h.app.kernel,
			onSelect: func(ctx context.Context, req core.RunContextSelectionRequest) (string, bool, error) {
				started <- struct{}{}
				select {
				case <-release:
					return teamID, true, nil
				case <-ctx.Done():
					return "", false, ctx.Err()
				}
			},
		}
		h.app.kernel = spy
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		h.app.post(func(a *App) {
			a.chooseTitleConfiguration(p, "")
			a.titleRun(p)
		})
		awaitValueWithin(t, h, 15*time.Second, started, "context selection start")
		h.app.post(func(a *App) { p.runConfigs.generation++ })
		close(release)
		awaitStateWithin(t, h, 15*time.Second, "stale generation completion", func() bool {
			return !p.runConfigs.findingEntrypoint
		})
		if !p.runConfigs.currentFile || p.build.active() || spy.creates.Load() != 0 {
			t.Fatalf("stale generation mutated state: currentFile=%v active=%v creates=%d",
				p.runConfigs.currentFile, p.build.active(), spy.creates.Load())
		}
	})

	t.Run("selection error fails without calling create", func(t *testing.T) {
		h := entrypointHarness(t)
		boom := errors.New("fixture context selection failed")
		spy := &entrypointCreateSpyKernel{
			Kernel: h.app.kernel,
			onSelect: func(context.Context, core.RunContextSelectionRequest) (string, bool, error) {
				return "", false, boom
			},
		}
		h.app.kernel = spy
		root := entrypointWorkspace(t)
		h.open(root)
		p := h.app.project
		h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
		awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
			return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
		})
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		h.app.post(func(a *App) {
			a.chooseTitleConfiguration(p, "")
			a.titleRun(p)
		})
		awaitStateWithin(t, h, 15*time.Second, "selection error notice", func() bool {
			return slices.Contains(noticeTexts(h.app), boom.Error()) && !p.runConfigs.findingEntrypoint
		})
		if spy.creates.Load() != 0 || p.build.active() {
			t.Fatalf("selection error fell back to create=%d active=%v", spy.creates.Load(), p.build.active())
		}
	})

	t.Run("context menu current file waits for in-flight config refresh", func(t *testing.T) {
		h := entrypointHarness(t)
		spy := &entrypointCreateSpyKernel{Kernel: h.app.kernel}
		h.app.kernel = spy
		root := entrypointWorkspace(t)
		h.open(root)
		p := h.app.project
		h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
		awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
			return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
		})
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		pendingState := make(chan [2]titleAction, 1)
		h.app.post(func(a *App) {
			p.runConfigs.currentFile = false
			p.runConfigs.loading = true
			p.runConfigs.generation++
			a.performCurrentFileAction(p, titleActionRun)
			pendingState <- [2]titleAction{p.runConfigs.pendingCurrentFile, p.runConfigs.pending}
			a.finishRunConfigurations(p, p.runConfigs.generation, core.RunConfigResolution{}, nil)
		})
		got := awaitValueWithin(t, h, 10*time.Second, pendingState, "queued current file action")
		if got[0] != titleActionRun || got[1] != titleActionNone {
			t.Fatalf("expected pendingCurrentFile=run pending=none, got %v / %v", got[0], got[1])
		}
		awaitProcessRun(t, h, p, "Main", nil)
		if spy.selects.Load() != 1 || spy.creates.Load() != 1 {
			t.Fatalf("after refresh selects=%d creates=%d, want 1 and 1", spy.selects.Load(), spy.creates.Load())
		}
	})
}

type entrypointPendingSpyKernel struct {
	*entrypointCreateSpyKernel
	decides       atomic.Int32
	onDetect      func(context.Context, string, []json.RawMessage, core.BuildDetectOptions) (core.BuildDetection, error)
	onDecodeModel func(context.Context, json.RawMessage, string, core.BuildDecodeModelRequest) (core.BuildModel, error)
}

func (k *entrypointPendingSpyKernel) DetectBuildSystemsWithOptions(ctx context.Context, workspaceRoot string, manifests []json.RawMessage, options core.BuildDetectOptions) (core.BuildDetection, error) {
	if k.onDetect != nil {
		return k.onDetect(ctx, workspaceRoot, manifests, options)
	}
	return k.Kernel.DetectBuildSystemsWithOptions(ctx, workspaceRoot, manifests, options)
}

func (k *entrypointPendingSpyKernel) DecideTitleAction(ctx context.Context, facts core.TitleActionFacts) (string, error) {
	k.decides.Add(1)
	return k.Kernel.DecideTitleAction(ctx, facts)
}

func (k *entrypointPendingSpyKernel) DecodeBuildModel(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildDecodeModelRequest) (core.BuildModel, error) {
	if k.onDecodeModel != nil {
		return k.onDecodeModel(ctx, manifest, buildSystemID, request)
	}
	return k.Kernel.DecodeBuildModel(ctx, manifest, buildSystemID, request)
}

func hasRunNamed(p *project, name string) bool {
	for _, entry := range p.build.runs {
		if entry.label == name {
			return true
		}
	}
	return false
}

func TestCurrentFileActionQueuesPendingCurrentFileDuringDetectionAndModelLoad(t *testing.T) {
	t.Run("waits for build detection without launching selected config", func(t *testing.T) {
		h := entrypointHarness(t)
		detectStarted := make(chan struct{}, 1)
		detectRelease := make(chan struct{})
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(detectRelease) }) }
		t.Cleanup(release)
		var gateNext atomic.Bool
		createSpy := &entrypointCreateSpyKernel{Kernel: h.app.kernel}
		spy := &entrypointPendingSpyKernel{
			entrypointCreateSpyKernel: createSpy,
			onDetect: func(ctx context.Context, workspaceRoot string, manifests []json.RawMessage, options core.BuildDetectOptions) (core.BuildDetection, error) {
				if gateNext.CompareAndSwap(true, false) {
					select {
					case detectStarted <- struct{}{}:
					default:
					}
					select {
					case <-detectRelease:
					case <-ctx.Done():
						return core.BuildDetection{}, ctx.Err()
					}
				}
				return createSpy.Kernel.DetectBuildSystemsWithOptions(ctx, workspaceRoot, manifests, options)
			},
		}
		h.app.kernel = spy
		root := entrypointWorkspace(t)
		writeBeforeLaunchDocument(t, root, "configurations.yaml", beforeLaunchEcho("user:other", "other-ran"))
		h.open(root)
		p := h.app.project
		awaitStateWithin(t, h, 15*time.Second, "decoy config loaded before gated reload", func() bool {
			return !p.runConfigs.loading && p.runConfigs.configuration("user:other") != nil && p.build.loaded
		})
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		gateNext.Store(true)
		h.app.post(func(a *App) { a.reloadBuildSystems(p) })
		awaitValueWithin(t, h, 15*time.Second, detectStarted, "gated build detection start")
		pendingState := make(chan [2]titleAction, 1)
		h.app.post(func(a *App) {
			p.runConfigs.currentFile = false
			p.runConfigs.selected = "user:other"
			a.performCurrentFileAction(p, titleActionRun)
			pendingState <- [2]titleAction{p.runConfigs.pendingCurrentFile, p.runConfigs.pending}
		})
		got := awaitValueWithin(t, h, 10*time.Second, pendingState, "queued current file action during detection")
		if got[0] != titleActionRun || got[1] != titleActionNone {
			t.Fatalf("expected pendingCurrentFile=run pending=none, got %v / %v", got[0], got[1])
		}
		release()
		awaitProcessRun(t, h, p, "Main", nil)
		if spy.decides.Load() != 0 || createSpy.selects.Load() != 1 || createSpy.creates.Load() != 1 || hasRunNamed(p, "other") {
			t.Fatalf("decides=%d selects=%d creates=%d otherRan=%v", spy.decides.Load(), createSpy.selects.Load(), createSpy.creates.Load(), hasRunNamed(p, "other"))
		}
	})

	startModelLoadGate := func(t *testing.T, modelErr error) (*harness, *project, *entrypointPendingSpyKernel, string, func()) {
		t.Helper()
		h := entrypointHarness(t)
		modelStarted := make(chan struct{}, 1)
		modelRelease := make(chan struct{})
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(modelRelease) }) }
		t.Cleanup(release)
		createSpy := &entrypointCreateSpyKernel{Kernel: h.app.kernel}
		spy := &entrypointPendingSpyKernel{
			entrypointCreateSpyKernel: createSpy,
			onDecodeModel: func(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildDecodeModelRequest) (core.BuildModel, error) {
				select {
				case modelStarted <- struct{}{}:
				default:
				}
				select {
				case <-modelRelease:
					if modelErr != nil {
						return core.BuildModel{}, modelErr
					}
					return createSpy.Kernel.DecodeBuildModel(ctx, manifest, buildSystemID, request)
				case <-ctx.Done():
					return core.BuildModel{}, ctx.Err()
				}
			},
		}
		h.app.kernel = spy
		root := entrypointWorkspace(t)
		writeBeforeLaunchDocument(t, root, "configurations.yaml", beforeLaunchEcho("user:other", "other-ran"))
		h.open(root)
		p := h.app.project
		h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
		awaitValueWithin(t, h, time.Minute, modelStarted, "provider model decode start")
		awaitStateWithin(t, h, 15*time.Second, "model loading with settled detection", func() bool {
			return p.build.loaded && !p.build.loading && !p.runConfigs.loading &&
				len(p.build.instances) == 1 && p.build.instances[0].modelLoading &&
				p.runConfigs.configuration("user:other") != nil
		})
		return h, p, spy, root, release
	}

	t.Run("waits for model load without launching selected config", func(t *testing.T) {
		h, p, spy, root, release := startModelLoadGate(t, nil)
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		pendingState := make(chan [2]titleAction, 1)
		h.app.post(func(a *App) {
			p.runConfigs.currentFile = false
			p.runConfigs.selected = "user:other"
			a.performCurrentFileAction(p, titleActionRun)
			pendingState <- [2]titleAction{p.runConfigs.pendingCurrentFile, p.runConfigs.pending}
		})
		got := awaitValueWithin(t, h, 10*time.Second, pendingState, "queued current file action during model load")
		if got[0] != titleActionRun || got[1] != titleActionNone {
			t.Fatalf("expected pendingCurrentFile=run pending=none, got %v / %v", got[0], got[1])
		}
		release()
		awaitProcessRun(t, h, p, "Main", nil)
		if spy.decides.Load() != 0 || spy.selects.Load() != 1 || spy.creates.Load() != 1 || hasRunNamed(p, "other") {
			t.Fatalf("decides=%d selects=%d creates=%d otherRan=%v", spy.decides.Load(), spy.selects.Load(), spy.creates.Load(), hasRunNamed(p, "other"))
		}
	})

	t.Run("model load failure clears pendingCurrentFile", func(t *testing.T) {
		h, p, spy, root, release := startModelLoadGate(t, errors.New("fixture model failed"))
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		pendingState := make(chan [2]titleAction, 1)
		h.app.post(func(a *App) {
			p.runConfigs.currentFile = false
			p.runConfigs.selected = "user:other"
			a.performCurrentFileAction(p, titleActionRun)
			pendingState <- [2]titleAction{p.runConfigs.pendingCurrentFile, p.runConfigs.pending}
		})
		got := awaitValueWithin(t, h, 10*time.Second, pendingState, "queued current file action during failing model load")
		if got[0] != titleActionRun || got[1] != titleActionNone {
			t.Fatalf("expected pendingCurrentFile=run pending=none, got %v / %v", got[0], got[1])
		}
		release()
		awaitStateWithin(t, h, 15*time.Second, "model load failure settles pendingCurrentFile", func() bool {
			return !p.build.instances[0].modelLoading && p.build.instances[0].modelError != "" &&
				p.runConfigs.pendingCurrentFile == titleActionNone && p.runConfigs.pending == titleActionNone
		})
		notRunnable := i18n.Shared(h.app.language(), "desktop.title.currentFileNotRunnable")
		awaitStateWithin(t, h, 15*time.Second, "model load failure fallback notice", func() bool {
			return !p.runConfigs.findingEntrypoint && slices.Contains(noticeTexts(h.app), notRunnable)
		})
		if spy.decides.Load() != 0 || p.build.active() || hasRunNamed(p, "other") {
			t.Fatalf("decides=%d active=%v otherRan=%v", spy.decides.Load(), p.build.active(), hasRunNamed(p, "other"))
		}
	})

	t.Run("safe mode during in-flight config refresh clears pendingCurrentFile without trust prompt", func(t *testing.T) {
		h := entrypointHarness(t)
		root := entrypointWorkspace(t)
		h.open(root)
		p := h.app.project
		h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
		awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
			return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
		})
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		pendingState := make(chan [2]titleAction, 1)
		h.app.post(func(a *App) {
			p.runConfigs.currentFile = false
			p.runConfigs.loading = true
			p.runConfigs.generation++
			a.performCurrentFileAction(p, titleActionRun)
			pendingState <- [2]titleAction{p.runConfigs.pendingCurrentFile, p.runConfigs.pending}
			p.trust.codeAllowed.Store(false)
			a.finishRunConfigurations(p, p.runConfigs.generation, core.RunConfigResolution{}, nil)
		})
		got := awaitValueWithin(t, h, 10*time.Second, pendingState, "queued current file action during config refresh")
		if got[0] != titleActionRun || got[1] != titleActionNone {
			t.Fatalf("expected pendingCurrentFile=run pending=none, got %v / %v", got[0], got[1])
		}
		h.settle()
		if p.runConfigs.pendingCurrentFile != titleActionNone || p.runConfigs.pending != titleActionNone || p.trust.asking || len(h.app.prompts.queue) != 0 || p.build.active() {
			t.Fatalf("pendingCurrentFile=%v pending=%v asking=%v prompts=%d active=%v",
				p.runConfigs.pendingCurrentFile, p.runConfigs.pending, p.trust.asking, len(h.app.prompts.queue), p.build.active())
		}
	})

	t.Run("safe mode during model load clears pendingCurrentFile without trust prompt", func(t *testing.T) {
		h, p, spy, root, release := startModelLoadGate(t, errors.New("fixture model failed"))
		openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
		pendingState := make(chan [2]titleAction, 1)
		h.app.post(func(a *App) {
			p.runConfigs.currentFile = false
			p.runConfigs.selected = "user:other"
			a.performCurrentFileAction(p, titleActionRun)
			pendingState <- [2]titleAction{p.runConfigs.pendingCurrentFile, p.runConfigs.pending}
			p.trust.codeAllowed.Store(false)
		})
		got := awaitValueWithin(t, h, 10*time.Second, pendingState, "queued current file action before trust revoked")
		if got[0] != titleActionRun || got[1] != titleActionNone {
			t.Fatalf("expected pendingCurrentFile=run pending=none, got %v / %v", got[0], got[1])
		}
		release()
		awaitStateWithin(t, h, 15*time.Second, "untrusted model load settles pendingCurrentFile", func() bool {
			return !p.build.instances[0].modelLoading && p.build.instances[0].modelUntrusted &&
				p.runConfigs.pendingCurrentFile == titleActionNone && p.runConfigs.pending == titleActionNone
		})
		if p.trust.asking || len(h.app.prompts.queue) != 0 || spy.decides.Load() != 0 || p.build.active() || hasRunNamed(p, "other") {
			t.Fatalf("asking=%v prompts=%d decides=%d active=%v otherRan=%v",
				p.trust.asking, len(h.app.prompts.queue), spy.decides.Load(), p.build.active(), hasRunNamed(p, "other"))
		}
	})
}

func TestRunCurrentFileLocalizesToolchainUnavailableError(t *testing.T) {
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeDark}); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     prefs,
		Languages: []string{"zh-Hans"},
	})
	root := t.TempDir()
	file := filepath.Join(root, "Main.txt")
	writeFixture(t, root, map[string]string{"Main.txt": "entry\n"})
	h.open(root)
	p := h.app.project
	openSource(t, h, p, file)
	d := p.selectedDocument(p.docs.group)

	err := fmt.Errorf("start provider: %w", &toolchain.UnavailableError{Tool: "fixture-tool", Code: "definitionUnavailable"})
	want := i18n.SharedFormat(h.app.language(), "desktop.toolchains.launchDefinitionUnavailable", map[string]string{"tool": "fixture-tool"})
	h.app.post(func(a *App) {
		a.runCurrentFileEditorAction(p, d, titleActionDebug, err, nil)
	})
	h.settle()
	notices := noticeTexts(h.app)
	if !slices.Contains(notices, want) {
		t.Fatalf("notices = %v, want %q", notices, want)
	}
	for _, notice := range notices {
		if strings.Contains(notice, "definitionUnavailable") || strings.Contains(notice, "is unavailable:") {
			t.Fatalf("notification leaked raw toolchain error: %q", notice)
		}
	}
}

func TestCurrentFileActionWorkspaceBoundary(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	workspaceParent := t.TempDir()
	root := filepath.Join(workspaceParent, "ws")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dotdotFile := filepath.Join(root, "..notes.sc")
	escapeFile := filepath.Join(workspaceParent, "escape.sc")
	for _, file := range []string{dotdotFile, escapeFile} {
		if err := os.WriteFile(file, []byte("ok\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h.open(root)
	h.settle()
	p := h.app.project

	t.Run("accepts file starting with double dots inside workspace root", func(t *testing.T) {
		openSource(t, h, p, dotdotFile)
		pending := make(chan titleAction, 1)
		h.app.post(func(a *App) {
			p.build.loaded = false
			p.build.loading = true
			p.runConfigs.currentFile = false
			p.runConfigs.pendingCurrentFile = titleActionNone
			a.performCurrentFileAction(p, titleActionRun)
			pending <- p.runConfigs.pendingCurrentFile
		})
		if got := awaitValueWithin(t, h, 5*time.Second, pending, "pendingCurrentFile for ..notes.sc"); got != titleActionRun {
			t.Fatalf("pendingCurrentFile = %v, want %v for ..notes.sc inside workspace root", got, titleActionRun)
		}
	})

	for _, tc := range []struct {
		name string
		path string
	}{
		{"rejects sibling path outside workspace root", escapeFile},
		{"rejects workspace root directory itself", root},
	} {
		t.Run(tc.name, func(t *testing.T) {
			openSource(t, h, p, dotdotFile)
			pending := make(chan titleAction, 1)
			h.app.post(func(a *App) {
				doc := p.selectedDocument(p.docs.group)
				prevPath := doc.path
				doc.path = tc.path
				defer func() { doc.path = prevPath }()
				p.build.loaded = false
				p.build.loading = true
				p.runConfigs.currentFile = false
				p.runConfigs.pendingCurrentFile = titleActionNone
				a.performCurrentFileAction(p, titleActionRun)
				pending <- p.runConfigs.pendingCurrentFile
			})
			if got := awaitValueWithin(t, h, 5*time.Second, pending, "pendingCurrentFile for "+tc.name); got != titleActionNone {
				t.Fatalf("pendingCurrentFile = %v, want %v for %s", got, titleActionNone, tc.path)
			}
		})
	}
}

func TestCurrentFileActionDoesNotFollowTabSwitchDuringRefresh(t *testing.T) {
	h := entrypointHarness(t)
	root := entrypointWorkspace(t)
	h.open(root)
	p := h.app.project
	h.app.post(func(a *App) { a.loadTitleRunConfigs(p) })
	awaitStateWithin(t, h, time.Minute, "the provider model", func() bool {
		return len(p.build.instances) == 1 && p.build.instances[0].modelLoaded && p.runConfigsSettled()
	})
	openSource(t, h, p, filepath.Join(root, "src", "Util.java"))
	other := p.selectedDocument(p.docs.group).id
	openSource(t, h, p, filepath.Join(root, "src", "Main.java"))
	main := p.selectedDocument(p.docs.group).id
	for _, action := range []titleAction{titleActionRun, titleActionDebug} {
		result := make(chan bool, 1)
		h.app.post(func(a *App) {
			a.selectDocument(p, main)
			// Make the fixture provider a candidate for both Run and Debug.
			p.build.instances[0].System.EntrypointRuns[0].DebugConfigurationType = "fixture"
			s := &p.runConfigs
			s.currentFile = false
			s.loading = true
			s.generation++
			a.performCurrentFileAction(p, action)
			queued := s.pendingCurrentFile == action
			a.selectDocument(p, other)
			a.finishRunConfigurations(p, s.generation, core.RunConfigResolution{}, nil)
			result <- queued && p.selectedDocument(p.docs.group).id == other && s.pendingCurrentFile == titleActionNone && !s.findingEntrypoint && !p.build.active()
		})
		if !awaitValueWithin(t, h, 10*time.Second, result, "settle the file action after switching tabs") {
			t.Fatalf("action %v did not cancel after switching files", action)
		}
	}
}
