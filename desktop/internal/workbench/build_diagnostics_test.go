package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

const buildDiagCommandPluginID = "dev.lithe.test.build-diag-command"
const buildDiagProviderPluginID = "dev.lithe.test.provider-tests"

const buildDiagCommandManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.build-diag-command",
  "displayName": "Build Diag Command Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildSystems": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["process.build"],
  "activationEvents": ["onBuildSystem:fixture"],
  "languages": [],
  "buildSystems": [{
    "id": "fixture",
    "displayName": "Fixture",
    "detection": {"markers": ["build-diag.marker"]},
    "invocation": {"executables": [{"kind": "command", "command": "fixture-diag-build"}]},
    "tasks": [{
      "id": "build",
      "displayName": "Build",
      "group": "build",
      "scopes": ["workspace"],
      "arguments": ["-test.run=^TestBuildDiagnosticsCommandRunner$"]
    }],
    "diagnostics": {
      "decoder": "lineMatcher",
      "patterns": [{
        "regex": "^([^\\s:][^:]*):(\\d+):(?:(\\d+):)? (error|warning): (.+)$",
        "file": 1,
        "line": 2,
        "column": 3,
        "severity": 4,
        "message": 5
      }]
    }
  }]
}`

const buildDiagNoDeclManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.build-diag-command",
  "displayName": "Build Diag Undeclared Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildSystems": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["process.build"],
  "activationEvents": ["onBuildSystem:fixture"],
  "languages": [],
  "buildSystems": [{
    "id": "fixture",
    "displayName": "Fixture",
    "detection": {"markers": ["build-diag.marker"]},
    "invocation": {"executables": [{"kind": "command", "command": "fixture-diag-build"}]},
    "tasks": [{
      "id": "build",
      "displayName": "Build",
      "group": "build",
      "scopes": ["workspace"],
      "arguments": ["-test.run=^TestBuildDiagnosticsCommandRunner$"]
    }]
  }]
}`

const buildDiagProviderManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.provider-tests",
  "displayName": "Build Diag Provider Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildProviders": 0, "buildSystems": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.build"],
  "activationEvents": ["onBuildSystem:fixture-provider-diag"],
  "languages": [],
  "buildSystems": [{
    "id": "fixture-provider-diag",
    "displayName": "Provider Diag",
    "detection": {"markers": ["provider-diag.marker"]},
    "invocation": {"executables": [{"kind": "command", "command": "fixture-diag-build"}]},
    "provider": {
      "launch": {"kind": "packaged", "path": "provider"},
      "arguments": ["-test.run=^TestBuildDiagnosticsProviderRunner$"],
      "executesProjectCode": false,
      "mayUseNetwork": false
    },
    "model": {"source": "provider"},
    "tasks": [{
      "id": "build",
      "displayName": "Build",
      "source": "provider",
      "group": "build",
      "scopes": ["workspace"],
      "arguments": []
    }],
    "diagnostics": {"decoder": "litheDiagnostics"}
  }]
}`

const buildDiagMarker = "build-diag.marker"

// TestBuildDiagnosticsCommandRunner acts as the synthetic command build tool for this file.
func TestBuildDiagnosticsCommandRunner(t *testing.T) {
	modeBytes, err := os.ReadFile(buildDiagMarker)
	if err != nil {
		t.Skip("not the build diagnostics command fixture workspace")
	}
	switch strings.TrimSpace(string(modeBytes)) {
	case "fail-mixed":
		fmt.Fprint(os.Stdout, "src/warn.txt:3: warning: unused value\n")
		fmt.Fprint(os.Stderr, "\x1b[31msrc/app.txt:2:5: error: syntax broken\x1b[0m\n")
		os.Exit(1)
	case "clean":
		fmt.Fprint(os.Stdout, "Build succeeded\n")
		os.Exit(0)
	case "block":
		if err := os.WriteFile("command-started.marker", []byte("ready"), 0o600); err != nil {
			os.Exit(2)
		}
		fmt.Fprint(os.Stdout, "src/app.txt:1:1: error: should not apply\n")
		timer := time.NewTimer(pluginOperationWait)
		<-timer.C
		os.Exit(7)
	default:
		os.Exit(0)
	}
}

// TestBuildDiagnosticsProviderRunner acts as the synthetic build provider process for this file.
func TestBuildDiagnosticsProviderRunner(t *testing.T) {
	if _, err := os.Stat("provider-diag.marker"); err != nil {
		t.Skip("not the build diagnostics provider fixture workspace")
	}
	reader := bufio.NewReader(os.Stdin)
	write := func(value any) {
		body, err := json.Marshal(value)
		if err != nil {
			os.Exit(2)
		}
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			os.Exit(3)
		}
	}
	reply := func(id json.RawMessage, result any) {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	notify := func(method string, params any) {
		write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				os.Exit(0)
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if key, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(key, "Content-Length") {
				length, err = strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					os.Exit(4)
				}
			}
		}
		if length < 0 || length > 1<<20 {
			os.Exit(5)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			os.Exit(6)
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			os.Exit(7)
		}
		if len(req.ID) == 0 {
			continue
		}
		switch req.Method {
		case "initialize":
			reply(req.ID, map[string]any{"capabilities": map[string]any{"experimental": map[string]any{"litheBuild": map[string]any{"version": 0}}}})
		case "lithe/build/execute":
			modeBytes, err := os.ReadFile("provider-diag.marker")
			if err != nil {
				os.Exit(8)
			}
			mode := strings.TrimSpace(string(modeBytes))
			switch mode {
			case "progress":
				notify("lithe/build/progress", map[string]any{
					"operationID": req.ID,
					"output":      "{\"lithe\":\"diagnostic\",\"path\":\"src/app.txt\",\"line\":1,\"column\":3,\"severity\":\"error\",\"message\":\"provider progress failure\"}\n",
				})
				reply(req.ID, map[string]any{"exitCode": 1, "output": ""})
			case "final-output":
				reply(req.ID, map[string]any{
					"exitCode": 1,
					"output":   "{\"lithe\":\"diagnostic\",\"path\":\"src/warn.txt\",\"line\":2,\"severity\":\"warning\",\"message\":\"provider final warning\"}\n",
				})
			case "progress-and-final":
				notify("lithe/build/progress", map[string]any{
					"operationID": req.ID,
					"output":      "compiling...\n",
				})
				reply(req.ID, map[string]any{
					"exitCode": 1,
					"output":   "compiling...\n{\"lithe\":\"diagnostic\",\"path\":\"src/warn.txt\",\"line\":2,\"column\":2,\"severity\":\"warning\",\"message\":\"provider combined final warning\"}\n",
				})
			default:
				reply(req.ID, map[string]any{"exitCode": 0, "output": ""})
			}
		case "shutdown":
			reply(req.ID, nil)
		default:
			reply(req.ID, map[string]any{"value": map[string]any{}})
		}
	}
}

func installBuildDiagTool(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	name := "fixture-diag-build"
	if filepath.Separator == '\\' {
		name += ".exe"
	}
	copyTestBinary(t, filepath.Join(bin, name))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func writeBuildDiagFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func buildDiagCommandInstance(manifest string) buildInstance {
	return buildInstance{
		BuildInstance: core.BuildInstance{ID: "fixture:.", PluginID: buildDiagCommandPluginID, BuildSystemID: "fixture", Root: ".", ModelSource: "none"},
		PluginID:      buildDiagCommandPluginID,
		Version:       "1.0.0",
		Manifest:      json.RawMessage(manifest),
		System: pluginservice.BuildSystemDeclaration{
			ID:          "fixture",
			DisplayName: "Fixture",
			Tasks: []pluginservice.BuildTaskDeclaration{{
				ID: "build", DisplayName: "Build", Group: "build", Scopes: []string{"workspace"}, Source: "command",
			}},
		},
	}
}

func runTaskAndAwait(t *testing.T, h *harness, p *project) *buildOperation {
	t.Helper()
	var op *buildOperation
	var err error
	h.app.post(func(a *App) {
		op, err = a.runBuildTask(p, "", "", "build", nil)
	})
	awaitStateWithin(t, h, 10*time.Second, "build task to start", func() bool {
		return op != nil || err != nil
	})
	if err != nil {
		t.Fatalf("runBuildTask failed: %v", err)
	}
	awaitStateWithin(t, h, 20*time.Second, "build task to finish", func() bool {
		return p.build.operation == nil && !op.session.running
	})
	return op
}

func TestBuildDiagnosticsCommandTaskPublishesAndClears(t *testing.T) {
	installBuildDiagTool(t)
	h, _, p := buildCommandHarness(t)
	recorder := newBuildOptionLogRecorder()
	h.app.logSink = recorder
	t.Cleanup(func() { h.app.logSink = nil })

	appFile := filepath.Join(p.root, "src", "app.txt")
	warnFile := filepath.Join(p.root, "src", "warn.txt")
	writeBuildDiagFile(t, appFile, "line1\nline2 broken\n")
	writeBuildDiagFile(t, warnFile, "a\nb\nwarn\n")
	writeBuildDiagFile(t, filepath.Join(p.root, buildDiagMarker), "fail-mixed")

	instance := buildDiagCommandInstance(buildDiagCommandManifest)
	h.app.post(func(a *App) {
		p.build.instances = []buildInstance{instance}
		p.build.selected = 0
		p.build.loaded = true
	})
	h.settle()

	runTaskAndAwait(t, h, p)

	set := h.app.buildDiagnostics[instance.ID]
	if set == nil {
		t.Fatalf("expected build diagnostics for %q; logs=%+v", instance.ID, recorder.matching("app.background.operation_failed", "build_diagnostics_decode"))
	}
	all := set.All()
	if len(all) != 2 {
		t.Fatalf("diagnostics = %+v, want 2", all)
	}
	if all[0].FileKey != filepath.Clean(appFile) || all[0].Line != 1 || all[0].Column != 4 || all[0].Severity != plugindiag.SeverityError || all[0].Source != "Fixture" {
		t.Fatalf("first diagnostic = %+v, want app.txt 1:4 error from Fixture", all[0])
	}
	if all[1].FileKey != filepath.Clean(warnFile) || all[1].Line != 2 || all[1].Column != 0 || all[1].Severity != plugindiag.SeverityWarning || all[1].Source != "Fixture" {
		t.Fatalf("second diagnostic = %+v, want warn.txt 2:0 warning from Fixture", all[1])
	}
	if got := h.app.pluginProblemCount(); got != 2 {
		t.Fatalf("pluginProblemCount = %d, want 2", got)
	}
	if markers := h.app.documentMarkers(filepath.Clean(appFile)); len(markers) != 1 || markers[0].Line != 1 || markers[0].Start != 4 {
		t.Fatalf("documentMarkers = %+v, want error marker at 1:4", markers)
	}

	openProblemsPanel(t, h)
	if h.app.problems.projectCount != 2 {
		t.Fatalf("problems projectCount = %d, want 2", h.app.problems.projectCount)
	}
	h.clickNamed(problemsTab(h, true, 2))
	awaitProblems(t, h)
	if len(h.app.problems.result.Rows) != 4 {
		t.Fatalf("problems rows = %v, want 2 file nodes + 2 diagnostics", problemsRowKeys(&h.app.problems))
	}

	// Clean rebuild clears the instance's build diagnostics and Problems rows.
	writeBuildDiagFile(t, filepath.Join(p.root, buildDiagMarker), "clean")
	runTaskAndAwait(t, h, p)
	awaitProblems(t, h)
	if h.app.buildDiagnostics[instance.ID] != nil {
		t.Fatalf("build diagnostics survived clean rebuild: %+v", h.app.buildDiagnostics[instance.ID].All())
	}
	if got := h.app.pluginProblemCount(); got != 0 {
		t.Fatalf("pluginProblemCount after clean rebuild = %d, want 0", got)
	}
	if markers := h.app.documentMarkers(filepath.Clean(appFile)); len(markers) != 0 {
		t.Fatalf("documentMarkers survived clean rebuild: %+v", markers)
	}
	if got := recorder.matching("app.background.operation_failed", "build_diagnostics_decode"); len(got) != 0 {
		t.Fatalf("unexpected decode failure logs: %+v", got)
	}
}

func TestBuildDiagnosticsProviderTaskAndLifecycleIsolation(t *testing.T) {
	h := providerTestsHarnessWith(t, buildDiagProviderManifest)
	root := t.TempDir()
	appFile := filepath.Join(root, "src", "app.txt")
	warnFile := filepath.Join(root, "src", "warn.txt")
	writeBuildDiagFile(t, appFile, "line1\n")
	writeBuildDiagFile(t, warnFile, "line1\nline2\n")
	writeBuildDiagFile(t, filepath.Join(root, "provider-diag.marker"), "progress")
	h.open(root)
	p := h.app.project
	h.app.post(func(a *App) { a.loadBuildSystems(p) })
	awaitStateWithin(t, h, 10*time.Second, "provider build instance detection", func() bool {
		return p.build.loaded && len(p.build.instances) == 1
	})
	instance := p.build.instances[0]

	// 1. Provider progress.Output publishes diagnostics.
	op := runTaskAndAwait(t, h, p)
	set := h.app.buildDiagnostics[instance.ID]
	if set == nil || len(set.All()) != 1 || set.All()[0].Message != "provider progress failure" {
		t.Fatalf("progress diagnostics = %v (status=%q), want provider progress failure", set, op.status)
	}

	// 2. Stopping/clearing the same plugin's LSP server preserves build diagnostics.
	h.app.post(func(a *App) {
		lspSet := a.pluginDiagnosticSet(buildDiagProviderPluginID)
		if err := lspSet.Replace(filepath.Clean(appFile), []plugindiag.Diagnostic{{
			FileKey: filepath.Clean(appFile), DisplayPath: "src/app.txt", Line: 0, Column: 0,
			Severity: plugindiag.SeverityWarning, Message: "lsp warning", Source: "lsp",
		}}); err != nil {
			a.backgroundFailed("plugin_diagnostics", err)
		}
		a.markProblemsChanged()
	})
	h.settle()
	if got := h.app.pluginProblemCount(); got != 2 {
		t.Fatalf("combined problem count = %d, want 2 (build + lsp)", got)
	}
	h.app.post(func(a *App) { a.clearPluginDiagnostics(buildDiagProviderPluginID) })
	h.settle()
	if got := h.app.pluginProblemCount(); got != 1 {
		t.Fatalf("problem count after clearPluginDiagnostics = %d, want 1 (build kept)", got)
	}

	// 3. Final output fallback (!sawProgress) decodes and replaces previous build diagnostics.
	writeBuildDiagFile(t, filepath.Join(root, "provider-diag.marker"), "final-output")
	runTaskAndAwait(t, h, p)
	set = h.app.buildDiagnostics[instance.ID]
	if set == nil || len(set.All()) != 1 || set.All()[0].Message != "provider final warning" {
		t.Fatalf("final-output diagnostics = %v, want provider final warning", set)
	}

	// 3b. When both progress and result.output arrive, decode from result.output
	// without duplicating result.output into the task console.
	writeBuildDiagFile(t, filepath.Join(root, "provider-diag.marker"), "progress-and-final")
	combinedOp := runTaskAndAwait(t, h, p)
	set = h.app.buildDiagnostics[instance.ID]
	if set == nil || len(set.All()) != 1 || set.All()[0].Message != "provider combined final warning" || set.All()[0].Column != 1 {
		t.Fatalf("progress-and-final diagnostics = %v, want provider combined final warning at col 1", set)
	}
	if console := combinedOp.session.output.all(); !strings.Contains(console, "compiling...") || strings.Contains(console, "provider combined final warning") {
		t.Fatalf("progress-and-final console = %q, want progress text without duplicated final output", console)
	}

	// 4. Detection removing the instance prunes its build diagnostics.
	h.app.post(func(a *App) {
		a.finishBuildDetectionWith(p, p.build.generation, nil, nil, nil, nil, nil, "", nil, nil, nil)
	})
	h.settle()
	if h.app.buildDiagnostics[instance.ID] != nil {
		t.Fatalf("build diagnostics survived removal by detection")
	}

	// 4b. Marker refresh removes diagnostics when an instance disappears or changes owner,
	// and drops in-flight diagnostics from the previous owner.
	stale := problemSet(t, plugindiag.Diagnostic{
		FileKey: filepath.Clean(appFile), DisplayPath: "src/app.txt",
		Line: 0, Column: 0, Severity: plugindiag.SeverityError, Message: "stale owner",
	})
	h.app.post(func(a *App) {
		p.build.instances = []buildInstance{instance}
		a.buildDiagnostics = map[string]*plugindiag.Set{instance.ID: stale}
		a.finishBuildMarkerRefresh(p, p.build.generation, p.build.markerRefreshSeq, nil, nil, false, buildDetectionSnapshot{}, nil)
	})
	h.settle()
	if h.app.buildDiagnostics[instance.ID] != nil {
		t.Fatalf("build diagnostics survived removal by marker refresh")
	}
	replaced := instance
	replaced.Version = "2.0.0"
	inFlight := &buildOperation{stopped: make(chan struct{})}
	h.app.post(func(a *App) {
		p.build.instances = []buildInstance{instance}
		p.build.operation = inFlight
		startGen := p.build.generation
		a.buildDiagnostics = map[string]*plugindiag.Set{instance.ID: stale}
		a.finishBuildMarkerRefresh(p, startGen, p.build.markerRefreshSeq, nil, nil, false, buildDetectionSnapshot{
			instances: []buildInstance{replaced},
		}, nil)
		a.applyBuildDiagnostics(p, inFlight, startGen, instance, []core.BuildDiagnostic{{
			Path: "src/app.txt", Line: 1, Severity: "error", Message: "from old owner",
		}})
		p.build.operation = nil
	})
	h.settle()
	if h.app.buildDiagnostics[instance.ID] != nil {
		t.Fatalf("build diagnostics survived owner replacement or stale in-flight apply: %+v", h.app.buildDiagnostics[instance.ID].All())
	}

	// 5. invalidateBuild and clearAllPluginDiagnostics clear build diagnostics.
	h.app.post(func(a *App) {
		p.build.instances = []buildInstance{instance}
		a.buildDiagnostics = map[string]*plugindiag.Set{
			instance.ID: problemSet(t, plugindiag.Diagnostic{
				FileKey: filepath.Clean(appFile), DisplayPath: "src/app.txt",
				Line: 0, Column: 0, Severity: plugindiag.SeverityError, Message: "stale",
			}),
		}
		a.invalidateBuild(p)
	})
	h.settle()
	if len(h.app.buildDiagnostics) != 0 {
		t.Fatalf("invalidateBuild left build diagnostics: %+v", h.app.buildDiagnostics)
	}
	h.app.post(func(a *App) {
		a.buildDiagnostics = map[string]*plugindiag.Set{
			instance.ID: problemSet(t, plugindiag.Diagnostic{
				FileKey: filepath.Clean(appFile), DisplayPath: "src/app.txt",
				Line: 0, Column: 0, Severity: plugindiag.SeverityError, Message: "stale",
			}),
		}
		a.clearAllPluginDiagnostics()
	})
	h.settle()
	if len(h.app.buildDiagnostics) != 0 {
		t.Fatalf("clearAllPluginDiagnostics left build diagnostics: %+v", h.app.buildDiagnostics)
	}
}

func TestBuildDiagnosticsCancellationPreservesPrevious(t *testing.T) {
	installBuildDiagTool(t)
	h, _, p := buildCommandHarness(t)
	recorder := newBuildOptionLogRecorder()
	h.app.logSink = recorder
	t.Cleanup(func() { h.app.logSink = nil })

	appFile := filepath.Join(p.root, "src", "app.txt")
	writeBuildDiagFile(t, appFile, "line1\n")
	writeBuildDiagFile(t, filepath.Join(p.root, buildDiagMarker), "block")

	instance := buildDiagCommandInstance(buildDiagCommandManifest)
	seeded := problemSet(t, plugindiag.Diagnostic{
		FileKey: filepath.Clean(appFile), DisplayPath: "src/app.txt",
		Line: 0, Column: 0, Severity: plugindiag.SeverityError, Message: "kept",
	})
	h.app.post(func(a *App) {
		p.build.instances = []buildInstance{instance}
		p.build.selected = 0
		p.build.loaded = true
		a.buildDiagnostics = map[string]*plugindiag.Set{instance.ID: seeded}
	})
	h.settle()

	var op *buildOperation
	var startErr error
	h.app.post(func(a *App) {
		op, startErr = a.runBuildTask(p, "", "", "build", nil)
	})
	awaitStateWithin(t, h, 10*time.Second, "blocking command task to start", func() bool {
		return op != nil || startErr != nil
	})
	if startErr != nil || op == nil {
		t.Fatalf("runBuildTask failed: op=%v err=%v", op, startErr)
	}
	started := filepath.Join(p.root, "command-started.marker")
	awaitStateWithin(t, h, 10*time.Second, "blocking command task to start", func() bool {
		_, err := os.Stat(started)
		return err == nil
	})
	h.app.post(func(a *App) { a.stopOperation(p, op) })
	awaitStateWithin(t, h, 15*time.Second, "cancelled command task to stop", func() bool {
		return p.build.operation == nil && !op.session.running
	})

	if h.app.buildDiagnostics[instance.ID] != seeded || len(seeded.All()) != 1 || seeded.All()[0].Message != "kept" {
		t.Fatalf("cancelled build overwrote previous diagnostics: %+v", h.app.buildDiagnostics[instance.ID])
	}
	if got := recorder.matching("app.background.operation_failed", "build_diagnostics_decode"); len(got) != 0 {
		t.Fatalf("cancelled build logged decode error: %+v", got)
	}
}

func TestBuildDiagnosticsUnavailableIsSilent(t *testing.T) {
	installBuildDiagTool(t)
	h, _, p := buildCommandHarness(t)
	recorder := newBuildOptionLogRecorder()
	h.app.logSink = recorder
	t.Cleanup(func() { h.app.logSink = nil })

	writeBuildDiagFile(t, filepath.Join(p.root, buildDiagMarker), "fail-mixed")
	instance := buildDiagCommandInstance(buildDiagNoDeclManifest)
	h.app.post(func(a *App) {
		p.build.instances = []buildInstance{instance}
		p.build.selected = 0
		p.build.loaded = true
	})
	h.settle()

	runTaskAndAwait(t, h, p)
	if len(h.app.buildDiagnostics) != 0 {
		t.Fatalf("unexpected diagnostics for undeclared system: %+v", h.app.buildDiagnostics)
	}
	if got := recorder.matching("app.background.operation_failed", "build_diagnostics_decode"); len(got) != 0 {
		t.Fatalf("undeclared diagnostics logged failure: %+v", got)
	}
}

type failingBuildDiagnosticsKernel struct {
	Kernel
	err error
}

func (k failingBuildDiagnosticsKernel) DecodeBuildDiagnostics(context.Context, json.RawMessage, string, core.BuildDecodeDiagnosticsRequest) ([]core.BuildDiagnostic, error) {
	return nil, k.err
}

func TestBuildDiagnosticsDecodeFailureLogsAndKeepsPrevious(t *testing.T) {
	installBuildDiagTool(t)
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "decode error", err: errors.New("boom")},
		{name: "deadline exceeded", err: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, p := buildCommandHarness(t)
			recorder := newBuildOptionLogRecorder()
			h.app.logSink = recorder
			t.Cleanup(func() { h.app.logSink = nil })
			h.app.kernel = failingBuildDiagnosticsKernel{Kernel: h.app.kernel, err: tc.err}

			appFile := filepath.Join(p.root, "src", "app.txt")
			writeBuildDiagFile(t, appFile, "line1\n")
			writeBuildDiagFile(t, filepath.Join(p.root, buildDiagMarker), "clean")

			instance := buildDiagCommandInstance(buildDiagCommandManifest)
			seeded := problemSet(t, plugindiag.Diagnostic{
				FileKey: filepath.Clean(appFile), DisplayPath: "src/app.txt",
				Line: 0, Column: 0, Severity: plugindiag.SeverityError, Message: "kept",
			})
			h.app.post(func(a *App) {
				p.build.instances = []buildInstance{instance}
				p.build.selected = 0
				p.build.loaded = true
				a.buildDiagnostics = map[string]*plugindiag.Set{instance.ID: seeded}
			})
			h.settle()

			runTaskAndAwait(t, h, p)
			if h.app.buildDiagnostics[instance.ID] != seeded {
				t.Fatalf("decode failure replaced previous diagnostics")
			}
			logs := recorder.matching("app.background.operation_failed", "build_diagnostics_decode")
			if len(logs) != 1 || logs[0].level != core.LevelWarn {
				t.Fatalf("decode failure logs = %+v, want 1 warn event", logs)
			}
		})
	}
	t.Run("context already deadline exceeded", func(t *testing.T) {
		h, _, p := buildCommandHarness(t)
		recorder := newBuildOptionLogRecorder()
		h.app.logSink = recorder
		t.Cleanup(func() { h.app.logSink = nil })

		instance := buildDiagCommandInstance(buildDiagCommandManifest)
		expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		op := &buildOperation{stopped: make(chan struct{})}
		if got, ok := h.app.decodeBuildDiagnostics(expired, context.Background(), p, op, h.app.kernel, instance, ""); ok || got != nil {
			t.Fatalf("decodeBuildDiagnostics on expired ctx = (%v, %v), want (nil, false)", got, ok)
		}
		logs := recorder.matching("app.background.operation_failed", "build_diagnostics_decode")
		if len(logs) != 1 || logs[0].level != core.LevelWarn {
			t.Fatalf("expired ctx decode logs = %+v, want 1 warn event", logs)
		}
	})
}

func TestBuildDiagnosticOutputStreamsAndBounds(t *testing.T) {
	var out buildDiagnosticOutput
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 50 {
			out.append(buildprocess.Stdout, "stdout-line-complete\n")
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			out.append(buildprocess.Stderr, "stderr-line-complete\n")
		}
	}()
	wg.Wait()
	combined := out.text()
	for _, line := range strings.Split(strings.TrimSpace(combined), "\n") {
		if line != "stdout-line-complete" && line != "stderr-line-complete" {
			t.Fatalf("interleaved line %q", line)
		}
	}

	var bounded buildDiagnosticOutput
	chunk := strings.Repeat("界", 1024) + "\n"
	for range (buildDiagnosticOutputBytes / len(chunk)) + 20 {
		bounded.append(buildprocess.Stdout, chunk)
	}
	bounded.append(buildprocess.Stderr, "after-limit\n")
	got := bounded.text()
	if len(got) > buildDiagnosticOutputBytes {
		t.Fatalf("bounded length = %d, want <= %d", len(got), buildDiagnosticOutputBytes)
	}
	if !utf8.ValidString(got) {
		t.Fatal("bounded output broke UTF-8 boundary")
	}
	if !strings.HasSuffix(got, "\n") {
		t.Fatalf("bounded output cut mid-line: %q", got[max(0, len(got)-32):])
	}

	// No-newline stdout + stderr reserves separator byte and respects cap.
	var noNewline buildDiagnosticOutput
	noNewline.append(buildprocess.Stdout, strings.Repeat("a", buildDiagnosticOutputBytes-2))
	noNewline.append(buildprocess.Stderr, "b")
	noNewline.append(buildprocess.Stderr, "overflow")
	joined := noNewline.text()
	if len(joined) > buildDiagnosticOutputBytes {
		t.Fatalf("no-newline joined length = %d, want <= %d", len(joined), buildDiagnosticOutputBytes)
	}
	if !strings.HasSuffix(joined, "\nb") {
		t.Fatalf("expected newline separator before stderr, got tail %q", joined[len(joined)-8:])
	}

	// Single line exceeding cap truncates on a UTF-8 rune boundary.
	var singleLine buildDiagnosticOutput
	singleLine.append(buildprocess.Stdout, strings.Repeat("界", buildDiagnosticOutputBytes/2))
	singleText := singleLine.text()
	if len(singleText) > buildDiagnosticOutputBytes {
		t.Fatalf("single-line length = %d, want <= %d", len(singleText), buildDiagnosticOutputBytes)
	}
	if !utf8.ValidString(singleText) {
		t.Fatal("single-line truncation broke UTF-8 boundary")
	}

	// buildDiagnosticsSet filters invalid paths/lines/messages and normalizes optional columns and severities.
	root := t.TempDir()
	set, err := buildDiagnosticsSet(root, "Fixture", []core.BuildDiagnostic{
		{Path: "../escape.txt", Line: 1, Severity: "error", Message: "bad"},
		{Path: "/abs.txt", Line: 1, Severity: "error", Message: "bad"},
		{Path: ".", Line: 1, Severity: "error", Message: "bad"},
		{Path: "", Line: 1, Severity: "error", Message: "bad"},
		{Path: "src/zero.txt", Line: 0, Severity: "error", Message: "bad"},
		{Path: "src/empty.txt", Line: 1, Severity: "error", Message: "   "},
		{Path: "src/info.txt", Line: 2, Severity: "mystery", Message: "info msg"},
		{Path: "src/hint.txt", Line: 3, Severity: "hint", Message: "hint msg"},
	})
	if err != nil {
		t.Fatalf("buildDiagnosticsSet error = %v", err)
	}
	items := set.All()
	if len(items) != 2 {
		t.Fatalf("buildDiagnosticsSet items = %+v, want 2", items)
	}
	if items[0].DisplayPath != "src/hint.txt" || items[0].Line != 2 || items[0].Column != 0 || items[0].Severity != plugindiag.SeverityHint {
		t.Fatalf("hint item = %+v", items[0])
	}
	if items[1].DisplayPath != "src/info.txt" || items[1].Line != 1 || items[1].Column != 0 || items[1].Severity != plugindiag.SeverityInformation {
		t.Fatalf("info item = %+v", items[1])
	}
}
