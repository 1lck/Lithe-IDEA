package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
)

const (
	execFixturePluginID      = "dev.lithe.test.exec-provider"
	execFixtureCommandName   = "lithe-exec-fixture-cmd"
	execFixtureToolchainID   = "fixture-script-tool"
	execFixtureMarkerFile    = "exec-fixture.marker"
	execFixtureFailMarker    = "fail.marker"
	execFixtureBlockMarker   = "block.marker"
	execFixtureProjectMarker = "project.sc"
)

func execFixtureManifest(executableJSON string) string {
	return `{
  "schemaVersion": 0,
  "id": "` + execFixturePluginID + `",
  "displayName": "Execution Provider Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"languages": 0, "executionProviders": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["process.run", "process.test"],
  "activationEvents": ["onRun:script", "onTest:script"],
  "languages": [{"id": "script", "displayName": "Script", "fileExtensions": ["sc"]}],
  "executionProviders": [{
    "languageID": "script",
    "run": {
      "executable": ` + executableJSON + `,
      "arguments": ["-test.run=^TestDeclarativeExecHelper$", "--", "run", "${file}", "${userArguments}"]
    },
    "test": {
      "frameworkID": "script-test",
      "workspaceLabel": "All Script Tests",
      "projectMarkers": ["` + execFixtureProjectMarker + `"],
      "testFilePatterns": ["*_test.sc"],
      "executable": ` + executableJSON + `,
      "workspaceArguments": ["-test.run=^TestDeclarativeExecHelper$", "--", "test-workspace"],
      "fileArguments": ["-test.run=^TestDeclarativeExecHelper$", "--", "test-file", "${file}"],
      "testCaseArguments": ["-test.run=^TestDeclarativeExecHelper$", "--", "test-case", {"value": "${file}", "when": "fileSelected"}, "${testName}"]
    }
  }]
}`
}

// TestDeclarativeExecHelper is the subprocess invoked by the synthetic
// executionProviders fixture plugin across macOS, Linux, and Windows.
func TestDeclarativeExecHelper(t *testing.T) {
	if _, err := os.Stat(execFixtureMarkerFile); err != nil {
		t.Skip("not the declarative execution fixture workspace")
	}
	if _, err := os.Stat(execFixtureBlockMarker); err == nil {
		fmt.Println("exec-fixture:blocking")
		// Wait to be terminated by Stop(); the parent waits on observable run state.
		// test-stability: allow(go-real-sleep) reason: subprocess fixture blocks solely until terminated by Stop().
		time.Sleep(10 * time.Minute)
		return
	}
	args := os.Args
	for i, arg := range args {
		if arg == "--" {
			args = args[i+1:]
			break
		}
	}
	wd, _ := os.Getwd()
	fmt.Printf("exec-fixture:args=%s\n", strings.Join(args, ","))
	fmt.Printf("exec-fixture:wd=%s\n", filepath.Base(wd))
	if env := os.Getenv("LITHE_EXEC_ENV"); env != "" {
		fmt.Printf("exec-fixture:env=%s\n", env)
	}
	if _, err := os.Stat(execFixtureFailMarker); err == nil {
		fmt.Println("exec-fixture:failing")
		os.Exit(7)
	}
}

func installExecFixtureBinary(t *testing.T) string {
	t.Helper()
	binDir := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := execFixtureCommandName
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	target := filepath.Join(binDir, name)
	if err := os.Symlink(executable, target); err != nil {
		data, readErr := os.ReadFile(executable)
		if readErr != nil {
			t.Fatalf("symlink fixture binary: %v; read: %v", err, readErr)
		}
		if writeErr := os.WriteFile(target, data, 0o755); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	return target
}

func execFixtureHarness(t *testing.T, executableJSON string) (*harness, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark","language":"en"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(dir)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, execFixturePluginID, "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := execFixtureManifest(executableJSON)
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled(execFixturePluginID, true); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"en"},
	})
	h.app.reloadPluginLanguages()
	h.settle()
	return h, manifest
}

func prepareExecWorkspace(t *testing.T, withProjectMarker bool) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, execFixtureMarkerFile), []byte("ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.sc"), []byte("print(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if withProjectMarker {
		if err := os.WriteFile(filepath.Join(root, execFixtureProjectMarker), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "beta_test.sc"), []byte("test beta\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "alpha_test.sc"), []byte("test alpha\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func runSessionByID(p *project, id string) *runEntry {
	for _, entry := range p.build.runs {
		if entry.id == id {
			return entry
		}
	}
	return nil
}

func TestDeclarativeRunCurrentFileCommandRerunAndStop(t *testing.T) {
	binPath := installExecFixtureBinary(t)
	t.Setenv("PATH", filepath.Dir(binPath)+string(os.PathListSeparator)+os.Getenv("PATH"))
	h, _ := execFixtureHarness(t, `{"command":"`+execFixtureCommandName+`"}`)
	root := prepareExecWorkspace(t, false)
	h.open(root)
	awaitStateWithin(t, h, 8*time.Second, "build detection loads executionProviders", func() bool {
		return h.app.project != nil && h.app.project.build.loaded && len(h.app.project.build.executionProviders) == 1
	})
	p := h.app.project
	h.app.post(func(a *App) { a.openFile(p, filepath.Join(root, "main.sc")) })
	awaitStateWithin(t, h, 5*time.Second, "main.sc opened with languageID", func() bool {
		d := p.selectedDocument(p.docs.group)
		return d != nil && d.languageID == "script"
	})

	h.app.post(func(a *App) { a.performCurrentFileAction(p, titleActionRun) })
	awaitStateWithin(t, h, 10*time.Second, "declarative run completes with output", func() bool {
		entry := runSessionByID(p, "build-1")
		return entry != nil && !entry.running && entry.outcome == runSucceeded
	})
	first := runSessionByID(p, "build-1")
	out := first.output.all()
	if !strings.Contains(out, "exec-fixture:args=run,main.sc") || !strings.Contains(out, "exec-fixture:wd="+filepath.Base(root)) {
		t.Fatalf("unexpected declarative run output: %q", out)
	}

	// Rerun replays the exact file even when invoked from the session restart callback.
	// addRunSession replaces the finished session with the same label in place, so track by session ID.
	restart := first.restart
	if restart == nil {
		t.Fatal("expected restart callback on declarative run session")
	}
	h.app.post(func(a *App) { restart(a, p) })
	awaitStateWithin(t, h, 10*time.Second, "declarative rerun completes", func() bool {
		entry := runSessionByID(p, "build-2")
		return entry != nil && !entry.running && entry.outcome == runSucceeded
	})
	if rerunOut := runSessionByID(p, "build-2").output.all(); !strings.Contains(rerunOut, "exec-fixture:args=run,main.sc") {
		t.Fatalf("unexpected declarative rerun output: %q", rerunOut)
	}

	// Stop terminates a blocking declarative run cleanly.
	if err := os.WriteFile(filepath.Join(root, execFixtureBlockMarker), []byte("block\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.performCurrentFileAction(p, titleActionRun) })
	awaitStateWithin(t, h, 10*time.Second, "blocking declarative run starts", func() bool {
		entry := runSessionByID(p, "build-3")
		return entry != nil && entry.running && entry.operation != nil &&
			strings.Contains(entry.output.all(), "exec-fixture:blocking")
	})
	blocking := runSessionByID(p, "build-3")
	h.app.post(func(a *App) { a.stopOperation(p, blocking.operation) })
	awaitStateWithin(t, h, 10*time.Second, "blocking declarative run stops", func() bool {
		entry := runSessionByID(p, "build-3")
		return entry != nil && !entry.running && entry.outcome == runStopped
	})
}

func TestDeclarativeRunCurrentFileToolchainDirtySaveAndFailClosed(t *testing.T) {
	binPath := installExecFixtureBinary(t)
	h, _ := execFixtureHarness(t, `{"toolchain":"`+execFixtureToolchainID+`"}`)
	root := prepareExecWorkspace(t, false)
	var seenTool string
	var toolErr error
	h.app.toolchainResolve = func(_ context.Context, _, _, tool, _ string) (core.ToolchainSelection, error) {
		seenTool = tool
		if toolErr != nil {
			return core.ToolchainSelection{}, toolErr
		}
		return core.ToolchainSelection{
			Executable:  binPath,
			Environment: map[string]string{"LITHE_EXEC_ENV": "from-toolchain"},
		}, nil
	}
	h.open(root)
	awaitStateWithin(t, h, 8*time.Second, "executionProviders loaded", func() bool {
		return h.app.project != nil && h.app.project.build.loaded && len(h.app.project.build.executionProviders) == 1
	})
	p := h.app.project
	mainPath := filepath.Join(root, "main.sc")
	h.app.post(func(a *App) { a.openFile(p, mainPath) })
	awaitStateWithin(t, h, 5*time.Second, "main.sc opened", func() bool {
		d := p.selectedDocument(p.docs.group)
		return d != nil && d.languageID == "script"
	})

	// Dirty document is saved before declarative execution begins.
	var insertErr error
	h.app.post(func(a *App) {
		d := p.selectedDocument(p.docs.group)
		input := d.view.TextInput(app.TextInputContext{ID: d.hit})
		if _, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: "print(2)\n"}); err != nil {
			insertErr = err
			return
		}
		a.performCurrentFileAction(p, titleActionRun)
	})
	h.settle()
	if insertErr != nil {
		t.Fatalf("insert dirty text: %v", insertErr)
	}
	awaitStateWithin(t, h, 10*time.Second, "toolchain declarative run succeeds", func() bool {
		entry := runSessionByID(p, "build-1")
		return entry != nil && !entry.running && entry.outcome == runSucceeded
	})
	if seenTool != execFixtureToolchainID {
		t.Fatalf("resolved tool = %q, want %q", seenTool, execFixtureToolchainID)
	}
	if saved, err := os.ReadFile(mainPath); err != nil || !strings.Contains(string(saved), "print(2)") {
		t.Fatalf("dirty file was not saved before run: %q, err=%v", saved, err)
	}
	if out := runSessionByID(p, "build-1").output.all(); !strings.Contains(out, "exec-fixture:env=from-toolchain") {
		t.Fatalf("toolchain env missing from output: %q", out)
	}

	// Unresolved toolchain fails closed and never executes the toolchain ID as a bare command.
	toolErr = errors.New("fixture toolchain missing")
	h.app.post(func(a *App) { a.performCurrentFileAction(p, titleActionRun) })
	awaitStateWithin(t, h, 10*time.Second, "unresolved toolchain fails run", func() bool {
		entry := runSessionByID(p, "build-2")
		return entry != nil && !entry.running && entry.outcome == runFailed
	})
	if summary := runSessionByID(p, "build-2").summary; !strings.Contains(summary, "fixture toolchain missing") {
		t.Fatalf("failure summary = %q, want toolchain error", summary)
	}
}

func TestDeclarativeTestsDiscoveryExecutionAndInvalidation(t *testing.T) {
	binPath := installExecFixtureBinary(t)
	t.Setenv("PATH", filepath.Dir(binPath)+string(os.PathListSeparator)+os.Getenv("PATH"))

	// Without project marker, discovery returns empty and Tests panel shows NoSystems.
	t.Run("missing-project-marker", func(t *testing.T) {
		h, _ := execFixtureHarness(t, `{"command":"`+execFixtureCommandName+`"}`)
		root := prepareExecWorkspace(t, false)
		h.open(root)
		h.app.reduceChrome(core.ToggleChrome(itemTests))
		awaitStateWithin(t, h, 8*time.Second, "declarative discovery completes empty", func() bool {
			return h.app.project != nil && h.app.project.build.loaded && h.app.project.tests.declarativeLoaded
		})
		if got := len(h.app.project.tests.declarativeItems); got != 0 {
			t.Fatalf("len(declarativeItems) = %d, want 0", got)
		}
		if h.app.project.hasDeclarativeWorkspaceTest() {
			t.Fatal("expected no declarative workspace test without project marker")
		}
	})

	// With project marker, discovery lists workspace + sorted files and executes scopes cleanly.
	t.Run("workspace-file-failure-stop-and-invalidation", func(t *testing.T) {
		h, _ := execFixtureHarness(t, `{"command":"`+execFixtureCommandName+`"}`)
		root := prepareExecWorkspace(t, true)
		h.open(root)
		h.app.reduceChrome(core.ToggleChrome(itemTests))
		awaitStateWithin(t, h, 8*time.Second, "declarative discovery lists workspace and sorted files", func() bool {
			return h.app.project != nil && h.app.project.tests.declarativeLoaded && len(h.app.project.tests.declarativeItems) == 3
		})
		p := h.app.project
		gotLabels := []string{
			p.tests.declarativeItems[0].Item.Label,
			p.tests.declarativeItems[1].Item.Label,
			p.tests.declarativeItems[2].Item.Label,
		}
		if gotLabels[0] != "All Script Tests" || gotLabels[1] != "alpha_test.sc" || gotLabels[2] != "beta_test.sc" {
			t.Fatalf("discovered labels = %v", gotLabels)
		}

		// Workspace test run passes and displays raw output without 0/0 counts.
		h.app.post(func(a *App) { a.runTests(p) })
		awaitStateWithin(t, h, 10*time.Second, "declarative workspace test passes", func() bool {
			return !p.tests.running && p.tests.hasResults && p.tests.verdict.Outcome == "passed"
		})
		if out := p.tests.output.all(); !strings.Contains(out, "exec-fixture:args=test-workspace") {
			t.Fatalf("workspace test output = %q", out)
		}
		if _, found := h.findPageHit(h.app.text.Tests.ShowPassed); found {
			t.Fatal("unexpected tree filter toggle shown for unstructured declarative test run")
		}

		// File scope test run sets RunAll visible; Rerun replays the file scope.
		fileItem := p.tests.declarativeItems[1]
		h.app.post(func(a *App) { a.startDeclarativeTest(p, fileItem) })
		awaitStateWithin(t, h, 10*time.Second, "declarative file test passes", func() bool {
			return !p.tests.running && p.tests.hasResults && p.tests.verdict.Outcome == "passed" &&
				strings.Contains(p.tests.output.all(), "exec-fixture:args=test-file,alpha_test.sc")
		})
		if p.tests.last == nil || p.tests.last.declarative == nil || p.tests.last.declarative.scope.Kind != "file" {
			t.Fatalf("last selection = %+v, want file scope", p.tests.last)
		}
		h.app.post(func(a *App) { a.rerunTests(p) })
		awaitStateWithin(t, h, 10*time.Second, "declarative file rerun replays file scope", func() bool {
			return !p.tests.running && p.tests.hasResults && strings.Contains(p.tests.output.all(), "exec-fixture:args=test-file,alpha_test.sc")
		})

		// Non-zero exit produces exitedWithError verdict with console output retained.
		failPath := filepath.Join(root, execFixtureFailMarker)
		if err := os.WriteFile(failPath, []byte("fail\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.post(func(a *App) { a.runTests(p) })
		awaitStateWithin(t, h, 10*time.Second, "failing declarative test yields exitedWithError", func() bool {
			return !p.tests.running && p.tests.hasResults && p.tests.verdict.Outcome == "exitedWithError"
		})
		if out := p.tests.output.all(); !strings.Contains(out, "exec-fixture:failing") {
			t.Fatalf("failing test output = %q", out)
		}
		if err := os.Remove(failPath); err != nil {
			t.Fatal(err)
		}

		// Stop on blocking declarative test produces cancelled verdict.
		blockPath := filepath.Join(root, execFixtureBlockMarker)
		if err := os.WriteFile(blockPath, []byte("block\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.post(func(a *App) { a.runTests(p) })
		awaitStateWithin(t, h, 10*time.Second, "blocking declarative test starts", func() bool {
			return p.tests.running && p.tests.operation != nil && strings.Contains(p.tests.output.all(), "exec-fixture:blocking")
		})
		h.app.post(func(a *App) { a.stopTests(p) })
		awaitStateWithin(t, h, 10*time.Second, "blocking declarative test stops cancelled", func() bool {
			return !p.tests.running && p.tests.verdict.Outcome == "cancelled"
		})

		// invalidateBuild clears executionProviders and discovered declarative tests.
		h.app.post(func(a *App) { a.invalidateBuild(p) })
		h.settle()
		if len(p.build.executionProviders) != 0 || len(p.tests.declarativeItems) != 0 || p.tests.declarativeLoaded || p.tests.last != nil {
			t.Fatalf("invalidateBuild left stale declarative state: providers=%d items=%d loaded=%v last=%v",
				len(p.build.executionProviders), len(p.tests.declarativeItems), p.tests.declarativeLoaded, p.tests.last)
		}
	})
}

func TestDeclarativeExecutionSafeModeAndRemoteRefusal(t *testing.T) {
	root := prepareExecWorkspace(t, false)
	h, _ := execFixtureHarness(t, `{"command":"`+execFixtureCommandName+`"}`)
	h.open(root)
	awaitStateWithin(t, h, 8*time.Second, "project opens", func() bool {
		return h.app.project != nil && h.app.project.build.loaded
	})
	p := h.app.project
	h.app.post(func(a *App) { a.openFile(p, filepath.Join(root, "main.sc")) })
	awaitStateWithin(t, h, 5*time.Second, "main.sc opened", func() bool {
		d := p.selectedDocument(p.docs.group)
		return d != nil && d.languageID == "script"
	})

	// Safe mode asks to trust instead of launching.
	p.trust.codeAllowed.Store(false)
	started := false
	h.app.post(func(a *App) {
		started = a.startDeclarativeFileRun(p, p.selectedDocument(p.docs.group))
	})
	h.settle()
	if !started {
		t.Fatal("expected startDeclarativeFileRun to handle safe-mode prompt")
	}
	if len(p.build.runs) != 0 {
		t.Fatalf("safe mode started a run unexpectedly: %d", len(p.build.runs))
	}

	// Remote workspace refuses without launching.
	p.trust.codeAllowed.Store(true)
	p.remote = &remoteProject{binding: core.NewRemoteWorkspace(root, "/srv/app", nil)}
	started = false
	h.app.post(func(a *App) {
		started = a.startDeclarativeFileRun(p, p.selectedDocument(p.docs.group))
	})
	h.settle()
	if !started || len(p.build.runs) != 0 {
		t.Fatalf("remote refusal: started=%v runs=%d", started, len(p.build.runs))
	}
}

func TestDeclarativeWorkspacePathBoundary(t *testing.T) {
	root := t.TempDir()
	if rel, ok := isWithinDeclarativeWorkspace(root, filepath.Join(root, "..notes.sc")); !ok || rel != "..notes.sc" {
		t.Fatalf("..notes.sc inside root rejected: rel=%q ok=%v", rel, ok)
	}
	if _, ok := isWithinDeclarativeWorkspace(root, filepath.Join(root, "..", "escape.sc")); ok {
		t.Fatal("escape path outside root was accepted")
	}
	if _, ok := isWithinDeclarativeWorkspace(root, root); ok {
		t.Fatal("workspace root itself was accepted as a file path")
	}
	if _, err := resolveDeclarativeWorkingDirectory(root, "../outside"); !errors.Is(err, errDeclarativeOutsideWorkspace) {
		t.Fatalf("expected outside workspace error, got %v", err)
	}
	if wd, err := resolveDeclarativeWorkingDirectory(root, "..dir"); err != nil || wd != filepath.Join(root, "..dir") {
		t.Fatalf("..dir working directory = %q, err=%v", wd, err)
	}
}

type blockingListKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
}

func (k *blockingListKernel) ListDirectories(ctx context.Context, root string, relativePaths []string) ([]core.DirectoryListing, error) {
	select {
	case <-k.entered:
	default:
		close(k.entered)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-k.release:
		return k.testKernel.ListDirectories(ctx, root, relativePaths)
	}
}

func TestDeclarativeStaleProviderRefusalAndCancelledDiscovery(t *testing.T) {
	binPath := installExecFixtureBinary(t)
	t.Setenv("PATH", filepath.Dir(binPath)+string(os.PathListSeparator)+os.Getenv("PATH"))
	h, manifest := execFixtureHarness(t, `{"command":"`+execFixtureCommandName+`"}`)
	root := prepareExecWorkspace(t, true)
	h.open(root)
	awaitStateWithin(t, h, 8*time.Second, "executionProviders loaded", func() bool {
		return h.app.project != nil && h.app.project.build.loaded && len(h.app.project.build.executionProviders) == 1
	})
	p := h.app.project
	h.app.post(func(a *App) { a.openFile(p, filepath.Join(root, "main.sc")) })
	awaitStateWithin(t, h, 5*time.Second, "main.sc opened", func() bool {
		d := p.selectedDocument(p.docs.group)
		return d != nil && d.languageID == "script"
	})

	// Complete one run, then simulate disabling the plugin; restart must refuse instead of using the stale manifest.
	h.app.post(func(a *App) { a.performCurrentFileAction(p, titleActionRun) })
	awaitStateWithin(t, h, 10*time.Second, "initial declarative run completes", func() bool {
		entry := runSessionByID(p, "build-1")
		return entry != nil && !entry.running && entry.outcome == runSucceeded
	})
	restart := runSessionByID(p, "build-1").restart
	if restart == nil {
		t.Fatal("expected restart callback")
	}
	beforeSessions := p.build.sessions
	h.app.post(func(a *App) {
		p.build.executionProviders = nil
		p.tests.last = &testSelection{
			declarative: &declarativeTestSelection{
				pluginID:   execFixturePluginID,
				languageID: "script",
				manifest:   []byte(manifest),
				scope:      core.DeclarativeTestScope{Kind: "workspace"},
			},
		}
		p.resetDeclarativeTests()
		restart(a, p)
	})
	h.settle()
	if p.build.sessions != beforeSessions {
		t.Fatalf("stale restart callback started a new session: before=%d after=%d", beforeSessions, p.build.sessions)
	}
	if p.tests.last != nil {
		t.Fatalf("resetDeclarativeTests kept stale declarative last selection: %+v", p.tests.last)
	}
	// Direct startTests with a stale declarative selection must refuse without starting.
	h.app.post(func(a *App) {
		a.startTests(p, testSelection{
			declarative: &declarativeTestSelection{
				pluginID:   execFixturePluginID,
				languageID: "script",
				manifest:   []byte(manifest),
				scope:      core.DeclarativeTestScope{Kind: "workspace"},
			},
		})
	})
	h.settle()
	if p.tests.running || p.tests.last != nil {
		t.Fatalf("stale startTests launched unexpectedly: running=%v last=%+v", p.tests.running, p.tests.last)
	}

	// In-flight discovery cancelled by resetDeclarativeTests must not publish stale items.
	gate := &blockingListKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	var originalKernel Kernel
	h.app.post(func(a *App) {
		originalKernel = a.kernel
		p.build.executionProviders = []pluginservice.ExecutionProvider{{
			PluginID:       execFixturePluginID,
			LanguageID:     "script",
			Manifest:       []byte(manifest),
			HasTest:        true,
			FrameworkID:    "script-test",
			WorkspaceLabel: "All Script Tests",
		}}
		a.kernel = gate
		a.discoverDeclarativeTests(p)
	})
	defer func() {
		close(gate.release)
		h.app.post(func(a *App) { a.kernel = originalKernel })
	}()
	awaitStateWithin(t, h, 5*time.Second, "in-flight discovery enters ListDirectories", func() bool {
		select {
		case <-gate.entered:
			return true
		default:
			return false
		}
	})
	h.app.post(func(a *App) { p.resetDeclarativeTests() })
	// Pump first so resetDeclarativeTests executes and cancels ctx before settle waits on running tasks.
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("Pump resetDeclarativeTests: %v", err)
	}
	h.settle()
	if p.tests.declarativeLoading || p.tests.declarativeLoaded || len(p.tests.declarativeItems) != 0 {
		t.Fatalf("cancelled discovery left stale state: loading=%v loaded=%v items=%d",
			p.tests.declarativeLoading, p.tests.declarativeLoaded, len(p.tests.declarativeItems))
	}
}

func TestTestsBodyDoesNotDuplicateVerdictWhenEmpty(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	h.settle()
	p := h.app.project

	for _, outcome := range []string{"noTestsFound", "noTestsMatched", "passed", "exitedWithError"} {
		t.Run(outcome, func(t *testing.T) {
			var want string
			h.app.post(func(a *App) {
				a.openToolWindow(itemTests)
				s := &p.tests
				s.last = &testSelection{declarative: &declarativeTestSelection{scope: core.DeclarativeTestScope{Kind: "workspace"}}}
				s.running = false
				s.failed = ""
				s.hasResults = true
				s.groups = nil
				s.results = core.BuildTestResults{}
				s.verdict = core.BuildTestVerdict{Outcome: outcome, Success: outcome == "passed"}
				s.status = a.testVerdictStatus(s.verdict, core.BuildTestSummary{})
				s.output = newOutputBuffer(testOutputMaxLines, testOutputBytes)
				want = s.status
			})
			h.settle()
			count := 0
			for _, label := range h.driver.Snapshot().Labels {
				if label.Value == want {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("verdict label %q rendered %d times, want 1", want, count)
			}
		})
	}
}
