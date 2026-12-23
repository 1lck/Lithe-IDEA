package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func runInspectTestInstance(root, targetID, targetName string) buildInstance {
	return buildInstance{
		BuildInstance: core.BuildInstance{
			ID:            "engine@" + root,
			PluginID:      "dev.lithe.test.runinspect",
			BuildSystemID: "engine",
			Root:          root,
			ModelSource:   "provider",
		},
		PluginID: "dev.lithe.test.runinspect",
		System: pluginservice.BuildSystemDeclaration{
			Runs: []pluginservice.BuildRunDeclaration{
				{ID: "application", Name: "Run", Tags: []string{"app"}},
			},
		},
		Model: core.BuildModel{
			Projects: []core.BuildProject{{ID: "server", Path: "server", Name: "server"}},
			Targets: []core.BuildTarget{
				{ID: targetID, ProjectID: "server", Name: targetName, Tags: []string{"app"}},
			},
		},
		modelLoaded: true,
	}
}

type inspectSpyKernel struct {
	*testKernel
	mu           sync.Mutex
	inspects     int
	generates    int
	resolves     int
	inspectErr   error
	onInspect    func(ctx context.Context, call int)
	firstStarted chan struct{}
}

func (k *inspectSpyKernel) InspectRunConfigurations(ctx context.Context, request core.RunConfigInspectRequest) (core.RunConfigInspection, error) {
	k.mu.Lock()
	k.inspects++
	call := k.inspects
	err := k.inspectErr
	hook := k.onInspect
	if call == 1 && k.firstStarted != nil {
		select {
		case <-k.firstStarted:
		default:
			close(k.firstStarted)
		}
	}
	k.mu.Unlock()
	if hook != nil {
		hook(ctx, call)
	}
	if err != nil {
		return core.RunConfigInspection{}, err
	}
	return k.testKernel.InspectRunConfigurations(ctx, request)
}

func (k *inspectSpyKernel) GenerateRunConfigurations(ctx context.Context, root string, providerRuns json.RawMessage) (core.RunConfigGeneration, error) {
	k.mu.Lock()
	k.generates++
	k.mu.Unlock()
	return k.testKernel.GenerateRunConfigurations(ctx, root, providerRuns)
}

func (k *inspectSpyKernel) ResolveRunConfigurations(ctx context.Context, root string, plugins []core.RunInstalledPlugin) (core.RunConfigResolution, error) {
	k.mu.Lock()
	k.resolves++
	k.mu.Unlock()
	return k.testKernel.ResolveRunConfigurations(ctx, root, plugins)
}

func (k *inspectSpyKernel) resetCounts() {
	k.mu.Lock()
	k.inspects, k.generates, k.resolves = 0, 0, 0
	k.mu.Unlock()
}

func (k *inspectSpyKernel) counts() (inspects, generates, resolves int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.inspects, k.generates, k.resolves
}

func TestRefreshRunConfigurationsSkipsRedundantGenerationWhenSnapshotUnchanged(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app", "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	kernel := &inspectSpyKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.open(root)
	p := h.app.project
	awaitRunConfigsAfter(t, h, p, 0)
	kernel.resetCounts()

	since := p.runConfigs.generation
	h.app.post(func(a *App) {
		setDetected(p, []buildInstance{runInspectTestInstance("app", "main", "Main")})
		a.refreshRunConfigurations(p)
	})
	awaitRunConfigsAfter(t, h, p, since)

	inspects, generates, resolves := kernel.counts()
	if inspects != 1 || generates != 1 || resolves != 1 {
		t.Fatalf("after first refresh: inspects=%d generates=%d resolves=%d, want 1, 1, 1", inspects, generates, resolves)
	}
	if len(p.runConfigs.list) != 1 || p.runConfigs.failure != "" {
		t.Fatalf("after first refresh: list=%+v failure=%q", p.runConfigs.list, p.runConfigs.failure)
	}

	// Modify a saved local option so we also prove runConfig.resolve still picks up edits
	// when runConfig.generate is skipped for an unchanged provider snapshot.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	changes, err := kernel.UpdateRunConfigurationOptions(ctx, core.RunOptionsEdit{
		Root: root, Scope: "local", ConfigurationID: p.runConfigs.list[0].ID,
		Arguments: "--flag", Environment: map[string]string{"MODE": "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := applyRunConfigChanges(ctx, root, changes); err != nil {
		t.Fatal(err)
	}

	since = p.runConfigs.generation
	h.app.post(func(a *App) {
		a.refreshRunConfigurations(p)
	})
	awaitRunConfigsAfter(t, h, p, since)

	inspects, generates, resolves = kernel.counts()
	if inspects != 2 || generates != 1 || resolves != 2 {
		t.Fatalf("after unchanged refresh: inspects=%d generates=%d resolves=%d, want 2, 1, 2", inspects, generates, resolves)
	}
	if len(p.runConfigs.list) != 1 || p.runConfigs.list[0].Env["MODE"] != "test" {
		t.Fatalf("after unchanged refresh: list=%+v, want saved env MODE=test", p.runConfigs.list)
	}
}

func TestRefreshRunConfigurationsGeneratesWhenSavedConfigExistsBeforeGeneration(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app", "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	kernel := &inspectSpyKernel{testKernel: &testKernel{Client: core.NewClient()}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	form, err := kernel.RunEditorForm(ctx, core.RunEditorFormRequest{Root: root, Provider: "process.shell"})
	if err != nil {
		t.Fatal(err)
	}
	values := form.Values
	values["source"] = json.RawMessage(`"text"`)
	values["name"] = json.RawMessage(`"Saved Script"`)
	values["text"] = json.RawMessage(`"echo ok"`)
	values["storeAsProjectFile"] = json.RawMessage(`true`)
	saved, err := kernel.SaveRunConfiguration(ctx, core.RunConfigurationSave{Root: root, Provider: "process.shell", Values: values})
	if err != nil || saved.Status != "saved" {
		t.Fatalf("save process config = %+v, %v", saved, err)
	}
	if err := applyRunConfigChanges(ctx, root, saved.Changes); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, kernel)
	h.open(root)
	p := h.app.project
	awaitRunConfigsAfter(t, h, p, 0)
	kernel.resetCounts()

	since := p.runConfigs.generation
	h.app.post(func(a *App) {
		setDetected(p, []buildInstance{runInspectTestInstance("app", "main", "Main")})
		a.refreshRunConfigurations(p)
	})
	awaitRunConfigsAfter(t, h, p, since)

	inspects, generates, resolves := kernel.counts()
	if inspects != 1 || generates != 1 || resolves != 1 {
		t.Fatalf("saved-only refresh: inspects=%d generates=%d resolves=%d, want 1, 1, 1", inspects, generates, resolves)
	}
	if len(p.runConfigs.list) != 2 || p.runConfigs.failure != "" {
		t.Fatalf("saved-only list=%+v failure=%q, want saved + generated", p.runConfigs.list, p.runConfigs.failure)
	}
}

func TestRefreshRunConfigurationsRegeneratesOnStaleProviderModel(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app", "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	kernel := &inspectSpyKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.open(root)
	p := h.app.project
	awaitRunConfigsAfter(t, h, p, 0)
	kernel.resetCounts()

	since := p.runConfigs.generation
	h.app.post(func(a *App) {
		setDetected(p, []buildInstance{runInspectTestInstance("app", "main", "Main")})
		a.refreshRunConfigurations(p)
	})
	awaitRunConfigsAfter(t, h, p, since)

	since = p.runConfigs.generation
	h.app.post(func(a *App) {
		setDetected(p, []buildInstance{runInspectTestInstance("app", "worker", "Worker")})
		a.refreshRunConfigurations(p)
	})
	awaitRunConfigsAfter(t, h, p, since)

	inspects, generates, resolves := kernel.counts()
	if inspects != 2 || generates != 2 || resolves != 2 {
		t.Fatalf("after changed target: inspects=%d generates=%d resolves=%d, want 2, 2, 2", inspects, generates, resolves)
	}
	if len(p.runConfigs.list) != 1 || p.runConfigs.list[0].Name != "Run Worker" {
		t.Fatalf("after changed target: list=%+v, want Run Worker", p.runConfigs.list)
	}

	// Clearing all instances yields snapshot "[]", which Core flags as stale and regenerates empty.
	since = p.runConfigs.generation
	h.app.post(func(a *App) {
		setDetected(p, nil)
		a.refreshRunConfigurations(p)
	})
	awaitRunConfigsAfter(t, h, p, since)

	inspects, generates, resolves = kernel.counts()
	if inspects != 3 || generates != 3 || resolves != 3 {
		t.Fatalf("after empty snapshot: inspects=%d generates=%d resolves=%d, want 3, 3, 3", inspects, generates, resolves)
	}
	if len(p.runConfigs.list) != 0 || p.runConfigs.failure != "" {
		t.Fatalf("after empty snapshot: list=%+v failure=%q, want empty", p.runConfigs.list, p.runConfigs.failure)
	}
}

func TestRefreshRunConfigurationsLogsInspectFailureAndSkipsGenerate(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantLog  bool
		wantCode string
	}{
		{"core failure", &core.Error{Command: "runConfig.inspect", Code: core.CodeInvalidRequest, Message: "bad snapshot"}, true, string(core.CodeInvalidRequest)},
		{"timeout", context.DeadlineExceeded, true, ""},
		{"cancelled", context.Canceled, false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "app", "server"), 0o755); err != nil {
				t.Fatal(err)
			}
			kernel := &inspectSpyKernel{testKernel: &testKernel{Client: core.NewClient()}}
			recorder := newBuildOptionLogRecorder()
			h := newHarnessWithOptions(t, Options{Kernel: kernel, Logs: recorder, Store: newBuildReloadStore(t)})
			h.open(root)
			p := h.app.project
			awaitRunConfigsAfter(t, h, p, 0)

			kernel.mu.Lock()
			kernel.inspectErr = tc.err
			kernel.mu.Unlock()
			kernel.resetCounts()

			since := p.runConfigs.generation
			h.app.post(func(a *App) {
				setDetected(p, []buildInstance{runInspectTestInstance("app", "main", "Main")})
				a.refreshRunConfigurations(p)
			})
			awaitRunConfigsAfter(t, h, p, since)

			inspects, generates, resolves := kernel.counts()
			if inspects != 1 || generates != 0 || resolves != 0 {
				t.Fatalf("counts = (inspect=%d generate=%d resolve=%d), want (1, 0, 0)", inspects, generates, resolves)
			}
			if p.runConfigs.loading || p.runConfigs.failure == "" {
				t.Fatalf("state = (loading=%v failure=%q), want stopped with failure", p.runConfigs.loading, p.runConfigs.failure)
			}
			got := recorder.matching("app.background.operation_failed", "run_configuration_refresh")
			if tc.wantLog {
				if len(got) != 1 || got[0].level != core.LevelWarn {
					t.Fatalf("logged events = %+v, want 1 WARN", got)
				}
				if tc.wantCode != "" && got[0].fields["error_code"] != tc.wantCode {
					t.Fatalf("logged error_code = %v, want %q (fields=%+v)", got[0].fields["error_code"], tc.wantCode, got[0].fields)
				}
			}
			if !tc.wantLog && len(got) != 0 {
				t.Fatalf("logged events = %+v, want 0 for context.Canceled", got)
			}
		})
	}
}

func TestRefreshRunConfigurationsSkipsInspectWhenSnapshotNil(t *testing.T) {
	root := t.TempDir()
	kernel := &inspectSpyKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.open(root)
	p := h.app.project
	awaitRunConfigsAfter(t, h, p, 0)
	kernel.resetCounts()

	// Failed detection (such as remote workspaces) and unloaded instances yield snapshot == nil.
	unloaded := runInspectTestInstance("app", "main", "Main")
	unloaded.modelLoaded = false
	for _, tc := range []struct {
		name      string
		instances []buildInstance
		failed    string
	}{
		{"failed detection", nil, "remote build tools unavailable"},
		{"unloaded model", []buildInstance{unloaded}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kernel.resetCounts()
			since := p.runConfigs.generation
			h.app.post(func(a *App) {
				p.build.loaded, p.build.failed, p.build.instances = true, tc.failed, tc.instances
				a.refreshRunConfigurations(p)
			})
			awaitRunConfigsAfter(t, h, p, since)

			inspects, generates, resolves := kernel.counts()
			if inspects != 0 || generates != 0 || resolves != 1 {
				t.Fatalf("snapshot=nil counts = (inspect=%d generate=%d resolve=%d), want (0, 0, 1)", inspects, generates, resolves)
			}
			if p.runConfigs.failure != "" {
				t.Fatalf("failure = %q, want empty", p.runConfigs.failure)
			}
		})
	}
}

func TestRefreshRunConfigurationsCancelsSupersededInspectBeforeGenerate(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app", "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var closeRelease sync.Once
	release := func() { closeRelease.Do(func() { close(releaseFirst) }) }
	defer release()
	firstDone := make(chan error, 1)
	kernel := &inspectSpyKernel{
		testKernel:   &testKernel{Client: core.NewClient()},
		firstStarted: firstStarted,
	}
	kernel.onInspect = func(ctx context.Context, call int) {
		if call != 1 {
			return
		}
		select {
		case <-releaseFirst:
		case <-ctx.Done():
		}
		firstDone <- ctx.Err()
	}

	recorder := newBuildOptionLogRecorder()
	h := newHarnessWithOptions(t, Options{Kernel: kernel, Logs: recorder, Store: newBuildReloadStore(t)})
	h.open(root)
	p := h.app.project
	awaitRunConfigsAfter(t, h, p, 0)
	kernel.resetCounts()

	// Start refresh 1 and pump the headless driver until it enters InspectRunConfigurations.
	since := p.runConfigs.generation
	h.app.post(func(a *App) {
		setDetected(p, []buildInstance{runInspectTestInstance("app", "old", "Old")})
		a.refreshRunConfigurations(p)
	})
	awaitStateWithin(t, h, 5*time.Second, "first InspectRunConfigurations to start", func() bool {
		select {
		case <-firstStarted:
			return true
		default:
			return false
		}
	})

	// Trigger refresh 2 while refresh 1 is still blocked in inspect; refresh 1 must be cancelled
	// before calling GenerateRunConfigurations, and refresh 2's snapshot must win.
	h.app.post(func(a *App) {
		setDetected(p, []buildInstance{runInspectTestInstance("app", "new", "New")})
		a.refreshRunConfigurations(p)
	})
	awaitRunConfigsAfter(t, h, p, since+1)

	release()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	select {
	case err := <-firstDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("first inspect ctx.Err() = %v, want context.Canceled", err)
		}
	case <-deadline.C:
		t.Fatal("timed out waiting for cancelled first inspect to return")
	}

	inspects, generates, resolves := kernel.counts()
	if inspects != 2 || generates != 1 || resolves != 1 {
		t.Fatalf("counts = (inspect=%d generate=%d resolve=%d), want (2, 1, 1)", inspects, generates, resolves)
	}
	if len(p.runConfigs.list) != 1 || p.runConfigs.list[0].Name != "Run New" {
		t.Fatalf("final list = %+v, want Run New", p.runConfigs.list)
	}
	if got := recorder.matching("app.background.operation_failed", "run_configuration_refresh"); len(got) != 0 {
		t.Fatalf("superseded cancellation logged failures = %+v, want 0", got)
	}
}
