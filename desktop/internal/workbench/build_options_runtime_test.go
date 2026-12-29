package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// treeOptionsRuntimeManifest runs the fixture's build tool, a wrapper in the project, on a runtime the
// toolchain resolver selects.
var treeOptionsRuntimeManifest = strings.Replace(treeOptionsStaticManifest,
	`"executables": [{"kind": "command", "command": "fixture-build"}],`,
	`"executables": [{"kind": "projectFile", "path": "fixturew"}],
      "runtimeDependencies": [{"id": "fixture-runtime", "executables": [{"kind": "toolchain", "toolchainID": "fixture-runtime"}]}],`, 1)

// A build system's options dialog shows the build tool and the runtime it runs on, where each came from,
// and a way to the Toolchains page, where the project's one runtime is chosen. An option saved before the
// plugin stopped declaring it is listed with its value, and Clear removes this machine's value.
func TestBuildOptionsShowTheRuntimeAndDroppedOptions(t *testing.T) {
	h, p := openTreeOptionsProjectWith(t, &testKernel{Client: core.NewClient()}, treeOptionsRuntimeManifest)
	language := h.app.language()
	wrapper := filepath.Join(p.root, "fixturew")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	const runtimeExecutable = "/opt/fixture-runtime/bin/run"
	h.app.toolchainResolve = func(_ context.Context, _, _, tool, _ string) (core.ToolchainSelection, error) {
		if tool != "fixture-runtime" {
			t.Errorf("resolved toolchain %q, want fixture-runtime", tool)
		}
		return core.ToolchainSelection{Executable: runtimeExecutable, Version: "21.0.2", Layer: "project"}, nil
	}

	// The plugin no longer declares legacyHome; its value is still saved on this machine.
	local := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/opt/fixture-17"}}}}}`)
	if err := buildprefs.WriteLocal(context.Background(), h.app.buildPrefsStore(), p.root, local); err != nil {
		t.Fatal(err)
	}
	h.app.requestBuildReload(p)
	awaitStateWithin(t, h, 10*time.Second, "detection to report the dropped option", func() bool {
		instance := p.selectedBuildInstance()
		return !p.build.loading && instance != nil && slices.Contains(instance.DroppedOptions, "legacyHome")
	})
	h.settle()

	h.clickNamed(h.instanceOptions(p))
	awaitStateWithin(t, h, 10*time.Second, "the runtime section and the dropped option", func() bool {
		e := &p.build.options
		return e.open && !e.loading && e.runtimesLoaded && len(e.dropped) == 1
	})
	h.settle()
	runtimes := p.build.options.runtimes
	if len(runtimes) != 2 {
		t.Fatalf("runtime rows = %+v, want the tool and its runtime", runtimes)
	}
	if tool := runtimes[0]; tool.name != "Fixture Build" || tool.executable != wrapper || tool.source.Kind != "projectFile" {
		t.Fatalf("tool row = %+v, want the project's wrapper", tool)
	}
	if run := runtimes[1]; run.name != "fixture-runtime" || run.executable != runtimeExecutable || run.source.Kind != "toolchain" {
		t.Fatalf("runtime row = %+v, want the toolchain's selection", run)
	}
	h.scrollBuildOptionsToBottom()
	for _, label := range []string{
		i18n.Shared(language, "desktop.build.runtimeHeading"),
		runtimeExecutable,
		buildExecutionSourceLabel(language, runtimes[1].source),
		i18n.Shared(language, "desktop.build.sourceProjectFile"),
		// The notice wraps; its first words are on its first line.
		strings.Join(strings.Fields(i18n.Shared(language, "desktop.build.droppedOptions"))[:4], " "),
		"legacyHome = /opt/fixture-17",
	} {
		if !h.shows(label) {
			t.Fatalf("the dialog does not show %q", label)
		}
	}
	if !strings.Contains(buildExecutionSourceLabel(language, runtimes[1].source), "21.0.2") {
		t.Fatalf("the runtime's source %q does not name its version", buildExecutionSourceLabel(language, runtimes[1].source))
	}
	if h.hitLabeled(i18n.Shared(language, "desktop.build.openToolchains")).Width == 0 {
		t.Fatal("the dialog has no way to the Toolchains page")
	}

	h.clickShared("desktop.build.clearDropped")
	awaitStateWithin(t, h, 10*time.Second, "the dropped value to be removed", func() bool {
		e := &p.build.options
		return e.open && !e.saving && len(e.dropped) == 0
	})
	docs, err := buildprefs.Read(context.Background(), h.app.buildPrefsStore(), p.root)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(docs.Local), "legacyHome") {
		t.Fatalf("local options %s still hold the dropped option", docs.Local)
	}
	awaitStateWithin(t, h, 10*time.Second, "detection without the dropped option", func() bool {
		instance := p.selectedBuildInstance()
		return !p.build.loading && instance != nil && len(instance.DroppedOptions) == 0
	})
	h.settle()

	// The Toolchains page opens in a window of its own, which a window made without an application cannot
	// open; the button reports nothing and keeps the dialog.
	h.clickShared("desktop.build.openToolchains")
	h.settle()
	if h.app.notice != "" || !p.build.options.open {
		t.Fatalf("after Toolchain Settings… notice = %q, dialog open %v", h.app.notice, p.build.options.open)
	}
}

// A runtime's source names the toolchain's version and the layer it was selected from, or the variable,
// PATH, setting or wrapper it was found by.
func TestBuildExecutionSourceLabel(t *testing.T) {
	language := i18n.English
	for _, test := range []struct {
		source buildExecutionSource
		want   string
	}{
		{buildExecutionSource{Kind: "toolchain", Version: "17.0.9"}, "17.0.9"},
		{buildExecutionSource{Kind: "environment", Variable: "FIXTURE_HOME"}, i18n.SharedFormat(language, "desktop.build.sourceEnvironment", map[string]string{"variable": "FIXTURE_HOME"})},
		{buildExecutionSource{Kind: "command"}, i18n.Shared(language, "desktop.build.sourcePath")},
		{buildExecutionSource{Kind: "setting"}, i18n.Shared(language, "desktop.build.sourceSetting")},
		{buildExecutionSource{}, ""},
	} {
		if got := buildExecutionSourceLabel(language, test.source); got != test.want {
			t.Errorf("source %+v = %q, want %q", test.source, got, test.want)
		}
	}
}

func TestBuildOptionsRefreshRuntimesAfterToolchainSave(t *testing.T) {
	openDialogWithRuntime := func(t *testing.T, initial core.ToolchainSelection) (*harness, *project, *atomic.Pointer[core.ToolchainSelection]) {
		t.Helper()
		h, p := openTreeOptionsProjectWith(t, &testKernel{Client: core.NewClient()}, treeOptionsRuntimeManifest)
		if err := os.WriteFile(filepath.Join(p.root, "fixturew"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		var current atomic.Pointer[core.ToolchainSelection]
		current.Store(&initial)
		h.app.toolchainResolve = func(_ context.Context, _, _, tool, _ string) (core.ToolchainSelection, error) {
			if tool != "fixture-runtime" {
				return core.ToolchainSelection{}, nil
			}
			return *current.Load(), nil
		}
		h.clickNamed(h.instanceOptions(p))
		awaitStateWithin(t, h, 10*time.Second, "the runtime section to load", func() bool {
			e := &p.build.options
			return e.open && !e.loading && e.runtimesLoaded && len(e.runtimes) == 2
		})
		h.settle()
		return h, p, &current
	}

	t.Run("project-pin-save-refreshes-open-dialog", func(t *testing.T) {
		h, p, current := openDialogWithRuntime(t, core.ToolchainSelection{
			Executable: "/opt/fixture-runtime-21/bin/run",
			Version:    "21.0.2",
			Layer:      "global",
		})
		h.app.toolchainRoot.Store(&p.root)
		p.build.options.ignored.text += "\ncustom-unsaved"

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		snap, err := (settingsToolchains{app: h.app}).Load(ctx)
		if err != nil {
			t.Fatalf("Load project toolchains: %v", err)
		}
		updated := core.ToolchainSelection{
			Executable: "/opt/fixture-runtime-8/bin/run",
			Version:    "8.0.412",
			Layer:      "pinned",
		}
		current.Store(&updated)
		if _, err := (settingsToolchains{app: h.app}).Save(ctx, snap, []toolchain.Edit{{
			Tool: "fixture-runtime",
			Pin:  &core.ToolchainPin{Home: "/opt/fixture-runtime-8", Version: "8.0.412", Provider: "host:system"},
		}}); err != nil {
			t.Fatalf("Save project pin: %v", err)
		}

		awaitStateWithin(t, h, 10*time.Second, "open dialog runtimes to refresh after project pin save", func() bool {
			e := &p.build.options
			return len(e.runtimes) == 2 && e.runtimes[1].executable == updated.Executable
		})
		if !p.build.options.open {
			t.Fatal("dialog closed unexpectedly on runtime refresh")
		}
		if !strings.Contains(p.build.options.ignored.text, "custom-unsaved") {
			t.Fatalf("unsaved ignored paths edit was lost: %q", p.build.options.ignored.text)
		}
		if label := buildExecutionSourceLabel(h.app.language(), p.build.options.runtimes[1].source); !strings.Contains(label, "8.0.412") {
			t.Fatalf("refreshed source label = %q, want version 8.0.412", label)
		}
	})

	t.Run("global-catalog-save-refreshes-open-dialog", func(t *testing.T) {
		home := t.TempDir()
		h, p, current := openDialogWithRuntime(t, core.ToolchainSelection{
			Executable: "/opt/fixture-runtime-21/bin/run",
			Version:    "21.0.2",
			Layer:      "automatic",
		})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		snap, err := (settingsToolchains{app: h.app}).LoadScope(ctx, "global")
		if err != nil {
			t.Fatalf("LoadScope(global): %v", err)
		}
		updated := core.ToolchainSelection{
			Executable: filepath.Join(home, "bin", "run"),
			Version:    "8.0.412",
			Layer:      "global",
		}
		current.Store(&updated)
		if _, err := (settingsToolchains{app: h.app}).Save(ctx, snap, []toolchain.Edit{{
			Tool: "fixture-runtime",
			Pin:  &core.ToolchainPin{Home: home, Version: "8.0.412", Provider: "host:default"},
		}}); err != nil {
			t.Fatalf("Save global catalog: %v", err)
		}

		awaitStateWithin(t, h, 10*time.Second, "open dialog runtimes to refresh after global catalog save", func() bool {
			e := &p.build.options
			return len(e.runtimes) == 2 && e.runtimes[1].executable == updated.Executable
		})
		if label := buildExecutionSourceLabel(h.app.language(), p.build.options.runtimes[1].source); !strings.Contains(label, "8.0.412") {
			t.Fatalf("refreshed source label = %q, want version 8.0.412", label)
		}
	})

	t.Run("stale-runtime-generation-does-not-overwrite-newer-refresh", func(t *testing.T) {
		h, p := openTreeOptionsProjectWith(t, &testKernel{Client: core.NewClient()}, treeOptionsRuntimeManifest)
		if err := os.WriteFile(filepath.Join(p.root, "fixturew"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		firstEntered := make(chan struct{})
		releaseFirst := make(chan struct{})
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(releaseFirst) }) }
		defer release()
		var calls atomic.Int32
		h.app.toolchainResolve = func(_ context.Context, _, _, tool, _ string) (core.ToolchainSelection, error) {
			if tool != "fixture-runtime" {
				return core.ToolchainSelection{}, nil
			}
			if calls.Add(1) == 1 {
				close(firstEntered)
				<-releaseFirst
				return core.ToolchainSelection{Executable: "/opt/stale/bin/run", Version: "21.0.2", Layer: "global"}, nil
			}
			return core.ToolchainSelection{Executable: "/opt/fresh/bin/run", Version: "8.0.412", Layer: "pinned"}, nil
		}

		// Open without h.clickNamed's implicit settle(), which would wait for the gated first call.
		h.app.openBuildOptions(p, p.selectedBuildInstance())
		select {
		case <-firstEntered:
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for initial runtime resolution to start")
		}
		h.app.refreshOpenBuildOptionsRuntimes(p.root)
		awaitStateWithin(t, h, 10*time.Second, "fresh runtime resolution to complete", func() bool {
			e := &p.build.options
			return len(e.runtimes) == 2 && e.runtimes[1].executable == "/opt/fresh/bin/run"
		})
		release()
		awaitStateWithin(t, h, 10*time.Second, "stale runtime resolution to finish without overwriting", func() bool {
			return calls.Load() >= 2
		})
		h.settle()
		if got := p.build.options.runtimes[1].executable; got != "/opt/fresh/bin/run" {
			t.Fatalf("stale runtime overwrote newer result: got %q, want /opt/fresh/bin/run", got)
		}
	})

	t.Run("other-project-save-does-not-refresh-unrelated-dialog", func(t *testing.T) {
		h, p, _ := openDialogWithRuntime(t, core.ToolchainSelection{
			Executable: "/opt/fixture-runtime-21/bin/run",
			Version:    "21.0.2",
			Layer:      "global",
		})
		before := p.build.options.runtimesGeneration
		h.app.refreshOpenBuildOptionsRuntimes(t.TempDir())
		if got := p.build.options.runtimesGeneration; got != before {
			t.Fatalf("unrelated project refresh bumped runtimesGeneration: %d -> %d", before, got)
		}
	})
}

type recordingBuildProjectOptionsKernel struct {
	*testKernel
	calls atomic.Int32
}

func (k *recordingBuildProjectOptionsKernel) ValidateBuildProjectOptions(ctx context.Context, document json.RawMessage) (json.RawMessage, error) {
	k.calls.Add(1)
	return k.testKernel.ValidateBuildProjectOptions(ctx, document)
}

type malformedLocalStorageKernel struct {
	*testKernel
	local json.RawMessage
}

func (k *malformedLocalStorageKernel) ResolveStoredBuildOptions(_ context.Context, _, _ json.RawMessage) (core.BuildStoredOptions, error) {
	return core.BuildStoredOptions{Local: k.local}, nil
}

type gatingBuildRuntimeKernel struct {
	*testKernel
	settingsGate atomic.Pointer[blockingGate]
	planCalls    atomic.Int32
}

func (k *gatingBuildRuntimeKernel) ReadPluginSettingsState(ctx context.Context, manifest json.RawMessage, scope, source *string, localization *core.PluginSettingsLocalizationRequest) (core.PluginSettingsState, error) {
	if gate := k.settingsGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.PluginSettingsState{}, err
		}
	}
	return k.testKernel.ReadPluginSettingsState(ctx, manifest, scope, source, localization)
}

func (k *gatingBuildRuntimeKernel) PlanBuildInvocation(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildInvocationRequest) (core.BuildInvocation, error) {
	k.planCalls.Add(1)
	return k.testKernel.PlanBuildInvocation(ctx, manifest, buildSystemID, request)
}

func TestBuildOptionsDroppedOptionsValidateTeamAndLocalThroughCore(t *testing.T) {
	timedCtx := func(t *testing.T) context.Context {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)
		return ctx
	}
	writeTeamOptions := func(t *testing.T, root, content string) {
		t.Helper()
		teamPath := filepath.Join(root, filepath.FromSlash(buildprefs.TeamFile))
		if err := os.MkdirAll(filepath.Dir(teamPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(teamPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("valid-team-version-1.0-and-clear-local-keeps-team", func(t *testing.T) {
		kernel := &recordingBuildProjectOptionsKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h, p := openTreeOptionsProjectWith(t, kernel, treeOptionsRuntimeManifest)
		if err := os.WriteFile(filepath.Join(p.root, "fixturew"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTeamOptions(t, p.root, `{"version":1.0,"systems":{"fixture-profiles":{"options":{"legacyHome":"/team/fixture"}}}}`)
		local := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/local/fixture"}}}}}`)
		if err := buildprefs.WriteLocal(timedCtx(t), h.app.buildPrefsStore(), p.root, local); err != nil {
			t.Fatal(err)
		}
		h.app.requestBuildReload(p)
		awaitStateWithin(t, h, 10*time.Second, "detection reports dropped option from both layers", func() bool {
			instance := p.selectedBuildInstance()
			return !p.build.loading && instance != nil && slices.Contains(instance.DroppedOptions, "legacyHome")
		})
		h.settle()

		h.clickNamed(h.instanceOptions(p))
		awaitStateWithin(t, h, 10*time.Second, "dialog loads validated team and local dropped option", func() bool {
			e := &p.build.options
			return e.open && !e.loading && e.runtimesLoaded && len(e.dropped) == 1
		})
		if got := kernel.calls.Load(); got < 1 {
			t.Fatalf("ValidateBuildProjectOptions calls = %d, want >= 1", got)
		}
		entry := p.build.options.dropped[0]
		if !entry.hasLocal || entry.local != "/local/fixture" || !entry.hasTeam || entry.team != "/team/fixture" {
			t.Fatalf("dropped entry = %+v, want local=/local/fixture and team=/team/fixture", entry)
		}

		callsBeforeClear := kernel.calls.Load()
		h.settle()
		h.scrollBuildOptionsToBottom()
		h.clickShared("desktop.build.clearDropped")
		awaitStateWithin(t, h, 10*time.Second, "clearing local preserves team dropped option", func() bool {
			e := &p.build.options
			return e.open && !e.saving && len(e.dropped) == 1 && !e.dropped[0].hasLocal && e.dropped[0].hasTeam
		})
		if got := kernel.calls.Load(); got <= callsBeforeClear {
			t.Fatalf("ValidateBuildProjectOptions was not called on reload after clear: before=%d after=%d", callsBeforeClear, got)
		}
		if got := p.build.options.dropped[0]; got.team != "/team/fixture" {
			t.Fatalf("preserved team value = %q, want /team/fixture", got.team)
		}
	})

	t.Run("invalid-team-document-rejected", func(t *testing.T) {
		cases := []struct {
			name string
			team string
		}{
			{
				name: "unsupported-version",
				team: `{"version":2,"systems":{"fixture-profiles":{"options":{"legacyHome":"/opt/bad"}}}}`,
			},
			{
				name: "numeric-option",
				team: `{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":42}}}}`,
			},
			{
				name: "unknown-field",
				team: `{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/opt/bad"}}},"extra":true}`,
			},
			{
				name: "escaping-root",
				team: `{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/opt/bad"},"instances":{"../outside":{}}}}}`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h, p, prefs, kernel, log, _ := openBuildOptionLoggingHarness(t, treeOptionsToolbarManifest)
				if err := buildprefs.WriteLocal(timedCtx(t), prefs, p.root, json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/local/fixture"}}}}}`)); err != nil {
					t.Fatal(err)
				}
				runPosted(t, h, func(a *App) { a.reloadBuildSystems(p) })
				awaitStateWithin(t, h, 10*time.Second, "initial detection reports dropped option", func() bool {
					instance := p.selectedBuildInstance()
					return !p.build.loading && instance != nil && slices.Contains(instance.DroppedOptions, "legacyHome")
				})
				h.settle()

				writeTeamOptions(t, p.root, tc.team)
				instance := *p.selectedBuildInstance()
				got, err := readDroppedBuildOptions(timedCtx(t), kernel, prefs, p.root, instance, []string{"legacyHome"})
				var rejection *core.MarketplaceRejection
				if !errors.As(err, &rejection) || rejection.Code != "plugin.build.invalidOptionsDocument" {
					t.Fatalf("readDroppedBuildOptions(%s) err = %v, want plugin.build.invalidOptionsDocument", tc.name, err)
				}
				if got != nil {
					t.Fatalf("readDroppedBuildOptions(%s) returned %+v, want nil", tc.name, got)
				}

				runPosted(t, h, func(a *App) {
					a.performed("build.options.open", surfaceButton)
					a.openBuildOptions(p, p.selectedBuildInstance())
				})
				awaitStateWithin(t, h, 10*time.Second, "dialog settles with rejected team document", func() bool {
					e := &p.build.options
					return e.open && !e.loading && e.runtimesLoaded
				})
				h.settle()
				if len(p.build.options.dropped) != 0 {
					t.Fatalf("dialog showed dropped options %+v for invalid team doc %s", p.build.options.dropped, tc.name)
				}
				openOp := log.lastPerformedOp("build.options.open")
				if openOp == "" {
					t.Fatalf("missing app.action.performed op for build.options.open (%s)", tc.name)
				}
				assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_options_dropped", "", openOp, 1)
			})
		}
	})

	t.Run("invalid-local-document-rejected", func(t *testing.T) {
		cases := []struct {
			name  string
			local json.RawMessage
		}{
			{
				name:  "invalid-outer-version",
				local: json.RawMessage(`{"version":2,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/opt/bad"}}}}}`),
			},
			{
				name:  "invalid-inner-numeric-option",
				local: json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":42}}}}}`),
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h, p, prefs, kernel, log, _ := openBuildOptionLoggingHarness(t, treeOptionsToolbarManifest)
				writeTeamOptions(t, p.root, `{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/team/fixture"}}}}`)
				runPosted(t, h, func(a *App) { a.reloadBuildSystems(p) })
				awaitStateWithin(t, h, 10*time.Second, "initial detection reports dropped option from team", func() bool {
					instance := p.selectedBuildInstance()
					return !p.build.loading && instance != nil && slices.Contains(instance.DroppedOptions, "legacyHome")
				})
				h.settle()

				if err := buildprefs.WriteLocal(timedCtx(t), prefs, p.root, tc.local); err != nil {
					t.Fatal(err)
				}
				instance := *p.selectedBuildInstance()
				got, err := readDroppedBuildOptions(timedCtx(t), kernel, prefs, p.root, instance, []string{"legacyHome"})
				var rejection *core.MarketplaceRejection
				if !errors.As(err, &rejection) || rejection.Code != "plugin.build.invalidOptionsDocument" {
					t.Fatalf("readDroppedBuildOptions(%s) err = %v, want plugin.build.invalidOptionsDocument", tc.name, err)
				}
				if got != nil {
					t.Fatalf("readDroppedBuildOptions(%s) returned %+v, want nil", tc.name, got)
				}

				runPosted(t, h, func(a *App) {
					a.performed("build.options.open", surfaceButton)
					a.openBuildOptions(p, p.selectedBuildInstance())
				})
				awaitStateWithin(t, h, 10*time.Second, "dialog settles with rejected local document", func() bool {
					e := &p.build.options
					return e.open && !e.loading && e.runtimesLoaded
				})
				h.settle()
				if len(p.build.options.dropped) != 0 {
					t.Fatalf("dialog showed dropped options %+v for invalid local doc %s", p.build.options.dropped, tc.name)
				}
				openOp := log.lastPerformedOp("build.options.open")
				if openOp == "" {
					t.Fatalf("missing app.action.performed op for build.options.open (%s)", tc.name)
				}
				assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_options_dropped", "", openOp, 1)
			})
		}
	})

	t.Run("malformed-local-document-from-core", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			local json.RawMessage
		}{
			{name: "empty", local: json.RawMessage(`{}`)},
			{name: "null", local: json.RawMessage(`{"document":null}`)},
			{name: "non-object", local: json.RawMessage(`{"document":[]}`)},
			{name: "invalid-json", local: json.RawMessage(`{"document":{bad}}`)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				kernel := &malformedLocalStorageKernel{
					testKernel: &testKernel{Client: core.NewClient()},
					local:      tc.local,
				}
				got, err := readDroppedBuildOptions(timedCtx(t), kernel, nil, t.TempDir(), buildInstance{BuildSystemID: "fixture-profiles", Root: "."}, []string{"legacyHome"})
				if err == nil || got != nil {
					t.Fatalf("readDroppedBuildOptions(%s) = (%+v, %v), want (nil, error)", tc.name, got, err)
				}
			})
		}
	})

	t.Run("nil-kernel-rejected", func(t *testing.T) {
		got, err := readDroppedBuildOptions(timedCtx(t), nil, nil, t.TempDir(), buildInstance{BuildSystemID: "fixture-profiles", Root: "."}, []string{"legacyHome"})
		if err == nil || got != nil {
			t.Fatalf("readDroppedBuildOptions(nil kernel) = (%+v, %v), want (nil, error)", got, err)
		}
	})
}

func TestBuildOptionsResolveRuntimesUsesCapturedKernel(t *testing.T) {
	capturedKernel := &gatingBuildRuntimeKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h, p := openTreeOptionsProjectWith(t, capturedKernel, treeOptionsRuntimeManifest)
	if err := os.WriteFile(filepath.Join(p.root, "fixturew"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.app.toolchainResolve = func(_ context.Context, _, _, tool, _ string) (core.ToolchainSelection, error) {
		if tool != "fixture-runtime" {
			return core.ToolchainSelection{}, nil
		}
		return core.ToolchainSelection{Executable: "/opt/fixture-runtime/bin/run", Version: "21.0.2", Layer: "global"}, nil
	}
	h.clickNamed(h.instanceOptions(p))
	awaitStateWithin(t, h, 10*time.Second, "initial dialog runtimes loaded", func() bool {
		e := &p.build.options
		return e.open && !e.loading && e.runtimesLoaded && len(e.runtimes) == 2
	})
	h.settle()

	replacementKernel := &gatingBuildRuntimeKernel{testKernel: &testKernel{Client: core.NewClient()}}
	beforePlanCalls := capturedKernel.planCalls.Load()
	gate := newBlockingGate(t)
	capturedKernel.settingsGate.Store(gate)
	defer func() {
		capturedKernel.settingsGate.Store(nil)
		gate.Release()
	}()

	var gen int
	runPosted(t, h, func(a *App) {
		e := &p.build.options
		e.runtimesGeneration++
		gen = e.runtimesGeneration
		e.runtimesLoaded = false
		a.readBuildInstanceRuntimes(p, *p.selectedBuildInstance(), e.session, gen)
	})
	gate.AwaitStarted(t, "ReadPluginSettingsState")
	runPosted(t, h, func(a *App) {
		a.kernel = replacementKernel
	})
	gate.Release()
	awaitStateWithin(t, h, 10*time.Second, "runtime refresh finishes with captured kernel", func() bool {
		e := &p.build.options
		return e.runtimesLoaded && e.runtimesGeneration == gen && len(e.runtimes) == 2
	})
	capturedKernel.settingsGate.Store(nil)
	runPosted(t, h, func(a *App) {
		a.kernel = capturedKernel
	})
	if got := capturedKernel.planCalls.Load(); got != beforePlanCalls+1 {
		t.Fatalf("capturedKernel PlanBuildInvocation calls = %d, want %d", got, beforePlanCalls+1)
	}
	if got := replacementKernel.planCalls.Load(); got != 0 {
		t.Fatalf("replacementKernel PlanBuildInvocation calls = %d, want 0", got)
	}

	t.Run("nil-kernel-rejected", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		got, err := h.app.resolveBuildRuntimes(ctx, p, nil, *p.selectedBuildInstance(), "Fixture Build", h.app.text.Build)
		if err == nil || got != nil {
			t.Fatalf("resolveBuildRuntimes(nil kernel) = (%+v, %v), want (nil, error)", got, err)
		}
	})
}
