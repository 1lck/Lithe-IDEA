package workbench

import (
	"flag"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
)

// debugRunTypesManifest is the run types fixture whose kind declares debug.
func debugRunTypesManifest(debug string) string {
	return strings.Replace(runTypesManifest, `"${userArguments}"]
    }],`, `"${userArguments}"],
      "debug": `+debug+`
    }],`, 1)
}

// launchingRunTypesManifest is the fixture whose own adapter, the copied test binary, launches
// the program.
func launchingRunTypesManifest() string {
	program := debugFixtureProgramName()
	manifest := debugRunTypesManifest(`{"adapter": "launcher", "configuration": {
        "program": "${field:target}", "mode": "${field:mode}", "verbose": "${field:verbose}", "args": ["${userArguments}"]}}`)
	manifest = strings.Replace(manifest, `"requires": {`, `"requires": {"debugAdapters": 0, `, 1)
	manifest = strings.Replace(manifest, `"permissions": [`, `"permissions": ["debug.launch", `, 1)
	manifest = strings.Replace(manifest, `"activationEvents": [`, `"activationEvents": ["onDebug:launcher", `, 1)
	return strings.Replace(manifest, `"buildSystems": [{`, `"debugAdapters": [{
    "id": "launcher", "displayName": "Launching DAP", "adapterID": "launcher-dap", "requests": ["launch"],
    "configurations": {"launch": {"arguments": {"stopOnEntry": true, "env": {"FIXTURE_COLOR": "never"}}}},
    "launch": {"process": {"launch": {"kind": "packaged", "path": "`+program+`"}, "arguments": ["-test.run=^TestDebugAdapterRunner$"]}, "transport": "stdio"}
  }],
  "buildSystems": [{`, 1)
}

// attachedRunTypesManifest is the fixture whose build tool starts the program for the registered
// adapter of the type fixture-attach.
func attachedRunTypesManifest() string {
	return debugRunTypesManifest(`{"configurationType": "fixture-attach", "arguments": [
        "-test.run=^TestRunTypeDebuggee$", "--", "${debugPort}", "${field:mode}", "${field:verbose}", "${field:target}", "${userArguments}"]}`)
}

// TestRunTypeDebuggee is the program the fixture build tool starts for a debugger: it prints its
// arguments after the port and serves the port until the host stops it.
func TestRunTypeDebuggee(t *testing.T) {
	if _, err := os.Stat(runTypeMarker); err != nil || len(flag.Args()) == 0 {
		t.Skip("not a run type debuggee")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", flag.Arg(0)))
	if err != nil {
		os.Exit(2)
	}
	os.Stdout.WriteString("debuggee ran: " + strings.Join(flag.Args()[1:], " ") + "\n")
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			_ = connection.Close()
		}
	}()
	// test-stability: allow(go-real-sleep) reason: this is the debugged process itself, which serves until the host stops it; the bound only ends one a broken test never stopped.
	time.Sleep(fixtureServiceLifetime)
	os.Exit(0)
}

// debugRunTypesHarness opens the run types workspace with manifest in place of the fixture's,
// the adapter plugins given by ID and a saved configuration "Debug Alpha" of the kind.
func debugRunTypesHarness(t *testing.T, manifest string, adapters map[string]string) (*harness, *project, string, chan core.DebugLaunchConfiguration) {
	t.Helper()
	options, root := runTypesOptions(t, "dark", "zh-Hans", "print", true)
	install := func(id, manifest string) {
		installed := filepath.Join(options.PluginRoot, id, "1.0.0")
		if err := os.MkdirAll(installed, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		copyTestBinary(t, filepath.Join(installed, debugFixtureProgramName()))
		if err := pluginstate.New(options.Store).SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}
	install(runTypesPluginID, manifest)
	for id, manifest := range adapters {
		if runtime.GOOS == "windows" {
			manifest = strings.ReplaceAll(manifest, `"path": "adapter"`, `"path": "adapter.exe"`)
		}
		install(id, manifest)
	}
	// debug.marker lets the fixture adapter serve DAP in this workspace (TestDebugAdapterRunner).
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, options)
	gate := &captureDebugLaunch{Kernel: h.app.kernel, configurations: make(chan core.DebugLaunchConfiguration, 2)}
	h.app.kernel = gate
	h.open(root)
	p := awaitRunTypes(t, h, true)
	fillDeclaredRun(t, h, p, newDeclaredRunDraft(t, h, p), "Debug Alpha", false)
	applyDialog(t, h, p, runConfigDialogOK)
	if len(p.runConfigs.list) != 1 {
		t.Fatalf("configurations = %+v", p.runConfigs.list)
	}
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		console := ""
		if runs := p.build.runs; len(runs) > 0 {
			console = runs[len(runs)-1].output.all()
		}
		t.Logf("notice %q, run status %q, debug failure %q, run console:\n%s", lastNotice(h), p.build.status, p.debug.failure, console)
	})
	return h, p, p.runConfigs.list[0].ID, gate.configurations
}

// Debug on a configuration of a declared kind whose plugin has an adapter for it starts that
// adapter with the configuration's values, not the build tool. The run and the session are one:
// stopping either ends both.
func TestDebugLaunchesADeclaredRunThroughItsAdapter(t *testing.T) {
	h, p, id, configurations := debugRunTypesHarness(t, launchingRunTypesManifest(), nil)
	if !p.debuggableRun(p.runConfigs.configuration(id)) {
		t.Fatal("the kind declares debug, but its configuration offers none")
	}
	debug := func() *debugSession {
		t.Helper()
		h.app.post(func(a *App) {
			a.chooseTitleConfiguration(p, id)
			a.titleDebug(p)
		})
		launched := awaitValueWithin(t, h, time.Minute, configurations, "the launch through the adapter")
		arguments := launched.Arguments
		if launched.Request != "launch" || arguments["program"] != "alpha" || arguments["mode"] != "fast" || arguments["verbose"] != true ||
			arguments["stopOnEntry"] != true || arguments["cwd"] == "" {
			t.Fatalf("launch = %+v", launched)
		}
		if given, ok := arguments["args"].([]any); !ok || !slices.Equal(given, []any{"one", "two"}) {
			t.Fatalf("program arguments = %v", arguments["args"])
		}
		if environment, ok := arguments["env"].(map[string]any); !ok || environment["FIXTURE_COLOR"] != "never" {
			t.Fatalf("environment = %v", arguments["env"])
		}
		session := p.debug.activeSession()
		op := p.build.runOf(configurationRunKey(id))
		if session == nil || session.adapter.PluginID != runTypesPluginID || op == nil || op.debugSession != session {
			t.Fatalf("session %+v of run %+v", session, op)
		}
		return session
	}
	ended := func() bool { return !p.build.active() && p.debug.activeSession() == nil }

	debug()
	h.app.post(func(a *App) { a.stopDebugByUser(p) })
	awaitStateWithin(t, h, time.Minute, "the run to end with its session", ended)
	if strings.Contains(p.build.runs[len(p.build.runs)-1].output.all(), "run-type ran") {
		t.Fatal("debug ran the build tool too")
	}

	debug()
	h.app.post(func(a *App) { a.stopOperation(p, p.build.runOf(configurationRunKey(id))) })
	awaitStateWithin(t, h, time.Minute, "the session to end with its run", ended)
	h.app.wait()
}

// Debug on a kind that names a public debug type starts the build tool with the port the host
// chose and attaches the registered adapter, which another plugin installs.
func TestDebugAttachesToADeclaredRun(t *testing.T) {
	const adapter = "dev.lithe.test.registry-attach"
	h, p, id, configurations := debugRunTypesHarness(t, attachedRunTypesManifest(), map[string]string{adapter: registryAttachManifest(adapter)})
	h.app.post(func(a *App) {
		a.chooseTitleConfiguration(p, id)
		a.titleDebug(p)
	})
	attached := awaitValueWithin(t, h, time.Minute, configurations, "the attach to the program")
	op := p.build.runOf(configurationRunKey(id))
	if op == nil || op.debug == nil || attached.Request != "attach" || !sameDebugPort(attached.Arguments["port"], op.debug.launch.Target.Port) {
		t.Fatalf("attach = %+v to run %+v", attached, op)
	}
	if console := op.session.output.all(); !strings.Contains(console, "debuggee ran: fast -v alpha one two") {
		t.Fatalf("console:\n%s", console)
	}
	h.app.post(func(a *App) { a.stopDebugByUser(p) })
	awaitStateWithin(t, h, time.Minute, "the stopped program", func() bool { return !p.build.active() && p.debug.activeSession() == nil })
	h.app.wait()
}

// A kind without debug keeps running only: nothing offers Debug, and a debug launch prepared for
// another adapter or type is refused.
func TestDebugFitsOnlyTheDeclaredKind(t *testing.T) {
	launching := connectionDebug{adapter: debugAdapter{PluginID: "dev.lithe.test.a", Declaration: pluginservice.DebugAdapterDeclaration{ID: "one"}}}
	attaching := connectionDebug{launch: core.RunLaunchDebug{ConfigurationType: "type", Target: core.RunDebugConnection{Port: 5005}}}
	for _, c := range []struct {
		debug connectionDebug
		kind  core.RunTypeDebug
		want  bool
	}{
		{launching, core.RunTypeDebug{Adapter: "dev.lithe.test.a/one"}, true},
		{launching, core.RunTypeDebug{Adapter: "dev.lithe.test.b/one"}, false},
		{launching, core.RunTypeDebug{ConfigurationType: "type"}, false},
		{launching, core.RunTypeDebug{}, false},
		{attaching, core.RunTypeDebug{ConfigurationType: "type"}, true},
		{attaching, core.RunTypeDebug{ConfigurationType: "other"}, false},
		{attaching, core.RunTypeDebug{Adapter: "dev.lithe.test.a/one"}, false},
	} {
		if got := c.debug.fits(c.kind); got != c.want {
			t.Errorf("%+v fits %+v = %t", c.debug, c.kind, got)
		}
	}
}
