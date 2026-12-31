package pluginservice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"net"
	"os"
	ossignal "os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// runFixturePlugin is the contract's tool-reference fixture: it requires the
// tool "interpreter" and holds the run.start permission.
const runFixturePlugin = "dev.lithe.fixture.tool-reference-launch"

// runKernel answers the run and link decoding with the real Core, so a start is
// validated by the rules every host shares.
type runKernel struct {
	fakeKernel
	client *core.Client
}

func (k *runKernel) DecodeRunStart(ctx context.Context, manifest json.RawMessage, root, temporary string, params json.RawMessage) (core.RunStart, error) {
	return k.client.DecodeRunStart(ctx, manifest, root, temporary, params)
}

func (k *runKernel) DecodeDebugBackendConfiguration(ctx context.Context, manifest json.RawMessage, params json.RawMessage) (core.DebugBackendStart, error) {
	return k.client.DecodeDebugBackendConfiguration(ctx, manifest, params)
}

func (k *runKernel) DecodeOutputLinkResolution(ctx context.Context, reply json.RawMessage) (*core.OutputLocation, error) {
	return k.client.DecodeOutputLinkResolution(ctx, reply)
}

// TestRunHelperProcess is the program a run starts: the test binary itself. It
// does nothing unless the run asks for a mode, so a normal test run skips it.
func TestRunHelperProcess(t *testing.T) {
	switch os.Getenv("LITHE_RUN_HELPER") {
	case "":
		return
	case "print":
		fmt.Println("hello from the run")
		fmt.Fprintln(os.Stderr, "warning line")
		os.Exit(3)
	case "ok":
		os.Exit(0)
	case "sleep":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "print-and-sleep":
		fmt.Println("started-with-output")
		fmt.Fprintln(os.Stderr, "started-stderr-output")
		if ready := os.Getenv("LITHE_RUN_READY_FILE"); ready != "" {
			if err := os.WriteFile(ready, []byte("ready"), 0o600); err != nil {
				os.Exit(2)
			}
		}
		waitCtx, stopWait := ossignal.NotifyContext(context.Background(), os.Interrupt)
		timer := time.NewTimer(time.Minute)
		select {
		case <-waitCtx.Done():
		case <-timer.C:
		}
		timer.Stop()
		stopWait()
		os.Exit(0)
	case "files":
		// Prints each file named in LITHE_RUN_FILES as hex, one line per file.
		for _, path := range strings.Split(os.Getenv("LITHE_RUN_FILES"), string(os.PathListSeparator)) {
			data, err := os.ReadFile(path)
			if err != nil {
				os.Exit(2)
			}
			fmt.Printf("file %x\n", data)
		}
		os.Exit(0)
	case "listen", "listen-once":
		listener, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("LITHE_RUN_PORT"))
		if err != nil {
			os.Exit(2)
		}
		defer listener.Close()
		if os.Getenv("LITHE_RUN_HELPER") == "listen-once" {
			if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
				t.Fatal(err)
			}
			connection, err := listener.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			if err := connection.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			var handshake [1]byte
			if _, err := connection.Read(handshake[:]); err != nil || handshake[0] != 'D' {
				t.Fatalf("first debugger connection did not handshake: %v", err)
			}
			return
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	}
}

type runHarness struct {
	service *Service
	root    string
	mu      sync.Mutex
	events  []RunEvent
}

func newRunHarness(t *testing.T) *runHarness {
	t.Helper()
	return newRunHarnessWithKernel(t, &runKernel{client: core.NewClient()})
}

func newRunHarnessWithKernel(t *testing.T, kernel Kernel) *runHarness {
	t.Helper()
	preferences := store.At(t.TempDir())
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, runFixturePlugin, "0.1.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/run/tool-reference-launch.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled(runFixturePlugin, true); err != nil {
		t.Fatal(err)
	}
	service, err := Open(kernel, preferences, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	h := &runHarness{service: service, root: t.TempDir()}
	service.Runs.SetObserver(func(event RunEvent) {
		h.mu.Lock()
		h.events = append(h.events, event)
		h.mu.Unlock()
	})
	service.Runs.Tools = func(_ context.Context, _, _, tool string) (RunExecutable, error) {
		if tool != "interpreter" {
			return RunExecutable{}, fmt.Errorf("no tool %s", tool)
		}
		return RunExecutable{Path: os.Args[0]}, nil
	}
	service.Contexts.Open(h.root)
	t.Cleanup(func() {
		service.Runs.StopAll()
		service.Contexts.CloseAll()
	})
	return h
}

func (h *runHarness) params(t *testing.T, mode string, extra map[string]any) string {
	t.Helper()
	workspace, ok := h.service.Contexts.ByPath(h.root)
	if !ok {
		t.Fatal("the workspace context is not open")
	}
	params := map[string]any{
		"context": workspace.ContextRef,
		"label":   "Run " + mode,
		"process": map[string]any{
			"executable":       map[string]any{"kind": "tool", "tool": "interpreter"},
			"arguments":        []string{"-test.run=^TestRunHelperProcess$"},
			"workingDirectory": ".",
			"environment":      map[string]string{"LITHE_RUN_HELPER": mode, "LITHE_RUN_PORT": fmt.Sprint(extra["port"])},
		},
	}
	for key, value := range extra {
		if key == "outputEncoding" {
			params["process"].(map[string]any)[key] = value
		} else if key != "port" {
			params[key] = value
		}
	}
	data, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (h *runHarness) await(t *testing.T, description string, done func(events []RunEvent) bool) []RunEvent {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		events := append([]RunEvent(nil), h.events...)
		h.mu.Unlock()
		if done(events) {
			return events
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
	return nil
}

func startedRunID(t *testing.T, result json.RawMessage, refusal *pluginhost.Failure) string {
	t.Helper()
	if refusal != nil {
		t.Fatalf("run/start refused: %+v", refusal)
	}
	var reply struct {
		RunID string `json:"runID"`
	}
	if err := json.Unmarshal(result, &reply); err != nil || reply.RunID == "" {
		t.Fatalf("run/start = %s (%v)", result, err)
	}
	return reply.RunID
}

func exitedEvent(events []RunEvent) *RunEvent {
	for index := range events {
		if events[index].Type == RunExited {
			return &events[index]
		}
	}
	return nil
}

func TestRunStartPreservesSeparateRunAndDebugParameters(t *testing.T) {
	h := newRunHarness(t)
	params := h.params(t, "print", map[string]any{
		"rerun": map[string]any{
			"function":      "script.launch",
			"data":          map[string]any{"mode": "normal"},
			"alternateData": map[string]any{"mode": "debug"},
		},
	})
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", params)
	startedRunID(t, result, refusal)
	events := h.await(t, "the run to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })
	r := events[0].Rerun
	if r == nil || r.Debug || string(r.Data) != `{"mode":"normal"}` || string(r.AlternateData) != `{"mode":"debug"}` {
		t.Fatalf("launch choices = %+v", r)
	}
}

func TestRunStartReportsOutputAndTheExitCode(t *testing.T) {
	h := newRunHarness(t)
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", h.params(t, "print", map[string]any{"outputEncoding": "cp936"}))
	id := startedRunID(t, result, refusal)
	events := h.await(t, "the run to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })
	if events[0].Type != RunStarted || events[0].RunID != id || events[0].Label != "Run print" || events[0].OutputEncoding != "gbk" {
		t.Fatalf("the first event = %+v, want the started run", events[0])
	}
	var output strings.Builder
	for _, event := range events {
		if event.Type == RunOutput {
			output.WriteString(event.Text)
		}
	}
	if !strings.Contains(output.String(), "hello from the run") || !strings.Contains(output.String(), "warning line") {
		t.Fatalf("output = %q, want both streams", output.String())
	}
	exited := exitedEvent(events)
	if exited.ExitCode == nil || *exited.ExitCode != 3 {
		t.Fatalf("exit = %+v, want code 3", exited)
	}
	if active := h.service.Runs.Active(); len(active) != 0 {
		t.Fatalf("active runs after exit = %v", active)
	}
}

// TestRunStartWritesTemporaryFilesAsGiven checks that the process finds each
// temporary file with exactly the plugin's contents: text as UTF-8, and base64
// bytes unchanged, including bytes that are not UTF-8.
func TestRunStartWritesTemporaryFilesAsGiven(t *testing.T) {
	h := newRunHarness(t)
	bytes := []byte{0x2d, 0x63, 0x70, 0x20, 0x95, 0x5c, 0x5c, 0x00, 0xff, 0x0a}
	params := h.params(t, "files", map[string]any{
		"temporaryFiles": []map[string]string{
			{"name": "text", "contents": "-cp \"é\"\n"},
			{"name": "bytes", "base64": base64.StdEncoding.EncodeToString(bytes)},
			{"name": "empty", "base64": ""},
		},
	})
	var decoded map[string]any
	if err := json.Unmarshal([]byte(params), &decoded); err != nil {
		t.Fatal(err)
	}
	process := decoded["process"].(map[string]any)
	process["environment"].(map[string]any)["LITHE_RUN_FILES"] = strings.Join([]string{
		"${temporaryFile:text}", "${temporaryFile:bytes}", "${temporaryFile:empty}",
	}, string(os.PathListSeparator))
	data, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", string(data))
	startedRunID(t, result, refusal)
	events := h.await(t, "the run to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })
	var output strings.Builder
	for _, event := range events {
		if event.Type == RunOutput {
			output.WriteString(event.Text)
		}
	}
	want := fmt.Sprintf("file %x\nfile %x\nfile \n", []byte("-cp \"é\"\n"), bytes)
	if got := strings.ReplaceAll(output.String(), "\r\n", "\n"); !strings.Contains(got, want) {
		t.Fatalf("output = %q, want %q", got, want)
	}
	if exited := exitedEvent(events); exited.ExitCode == nil || *exited.ExitCode != 0 {
		t.Fatalf("exit = %+v, want code 0", exited)
	}
}

func TestRunStopEndsTheRunAndOnlyForItsOwner(t *testing.T) {
	h := newRunHarness(t)
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", h.params(t, "sleep", nil))
	id := startedRunID(t, result, refusal)
	body := `{"runID":"` + id + `"}`

	// Another plugin cannot stop the run: the answer is the same null, and the run goes on.
	if _, refusal := respond(t, h.service, "other.plugin", "run/stop", body); refusal != nil {
		t.Fatalf("a foreign stop was refused instead of ignored: %+v", refusal)
	}
	if active := h.service.Runs.Active(); len(active) != 1 {
		t.Fatalf("a foreign plugin stopped the run: %v", active)
	}

	if _, refusal := respond(t, h.service, runFixturePlugin, "run/stop", body); refusal != nil {
		t.Fatalf("run/stop: %+v", refusal)
	}
	h.await(t, "the stopped run to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })
	if active := h.service.Runs.Active(); len(active) != 0 {
		t.Fatalf("active runs after stop = %v", active)
	}
	// Stopping a run that ended is still null.
	if _, refusal := respond(t, h.service, runFixturePlugin, "run/stop", body); refusal != nil {
		t.Fatalf("stopping an ended run: %+v", refusal)
	}
	// Exactly one of runID and sessionID is named.
	if _, refusal := respond(t, h.service, runFixturePlugin, "run/stop", `{}`); refusal == nil || refusal.Code != CodeInvalidParams {
		t.Fatalf("an empty stop = %+v, want invalidParams", refusal)
	}
}

type controlledStopProcess struct {
	stopping chan struct{}
	kills    atomic.Int32
}

func (p *controlledStopProcess) Wait() error { return nil }
func (p *controlledStopProcess) Stop()       { close(p.stopping) }
func (p *controlledStopProcess) Kill()       { p.kills.Add(1) }

func TestRunAutomaticStopsPreserveGraceAndUserCanForce(t *testing.T) {
	process := &controlledStopProcess{stopping: make(chan struct{})}
	done := make(chan struct{})
	run := &hostRun{id: "owned", workspace: WorkspaceContext{Path: t.TempDir()}, process: process, cancel: func() {}, done: done}
	runs := &Runs{runs: map[string]*hostRun{run.id: run}}
	stopped := make(chan struct{})
	go func() { runs.StopWorkspace(run.workspace.Path); close(stopped) }()
	defer func() {
		close(done)
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Error("the first automatic stop did not finish")
		}
	}()
	select {
	case <-process.stopping:
	case <-time.After(5 * time.Second):
		t.Fatal("the automatic stop did not start")
	}
	// Closing a project and releasing its debug session can both request cleanup.
	// Repetition by owners must preserve grace; an explicit second user Stop kills.
	runs.StopWorkspace(run.workspace.Path)
	if got := process.kills.Load(); got != 0 {
		t.Fatalf("automatic cleanup forced %d kills before grace ended", got)
	}
	runs.Stop(run.id)
	if got := process.kills.Load(); got != 1 {
		t.Fatalf("a user Stop did not force the stopping process: %d kills", got)
	}
}

func TestRunStartRefusals(t *testing.T) {
	h := newRunHarness(t)

	_, refusal := respond(t, h.service, runFixturePlugin, "run/start", `{"context":{"contextID":"gone","generation":1}}`)
	if refusal == nil || refusal.Code != "plugin.host.contextExpired" {
		t.Fatalf("a closed context = %+v", refusal)
	}

	// Core's own code and field travel in details.
	bad := h.params(t, "print", map[string]any{"label": "bad\nlabel"})
	_, refusal = respond(t, h.service, runFixturePlugin, "run/start", bad)
	if refusal == nil || refusal.Code != CodeInvalidParams {
		t.Fatalf("a label with a line break = %+v", refusal)
	}
	var details struct{ Code, Field string }
	if err := json.Unmarshal(refusal.Details, &details); err != nil || details.Code != "plugin.run.invalidStart" || details.Field != "label" {
		t.Fatalf("details = %s (%v), want Core's code and field", refusal.Details, err)
	}

	h.service.Runs.Tools = func(context.Context, string, string, string) (RunExecutable, error) {
		return RunExecutable{}, fmt.Errorf("no interpreter installed")
	}
	_, refusal = respond(t, h.service, runFixturePlugin, "run/start", h.params(t, "print", nil))
	if refusal == nil || refusal.Code != "plugin.host.toolUnresolved" {
		t.Fatalf("an unresolved tool = %+v", refusal)
	}
	if got := string(refusal.Details); got != `{"reason":"notFound","tool":"interpreter"}` {
		t.Fatalf("details of an unresolved tool = %s", got)
	}
	if active := h.service.Runs.Active(); len(active) != 0 {
		t.Fatalf("a refused start left runs behind: %v", active)
	}
}

func TestRunStartRefusesALaunchDebugTargetItCannotServe(t *testing.T) {
	h := newRunHarness(t)
	params := h.params(t, "print", map[string]any{"debug": map[string]any{"configurationType": "script", "target": map[string]any{"kind": "launch"}}})
	if _, refusal := respond(t, h.service, runFixturePlugin, "run/start", params); refusal == nil || refusal.Code != "plugin.host.unavailable" {
		t.Fatalf("a launch debug target without a launcher = %+v, want unavailable", refusal)
	}
}

// A launch debug target hands the run's process to the adapter: the host starts no
// process, the run stands for the debug session, stopping the run stops the session,
// and the run ends with the debuggee's exit code when the session ends.
func TestRunStartLaunchesTheProcessUnderTheDebugger(t *testing.T) {
	h := newRunHarness(t)
	launched := make(chan RunDebugLaunchRequest, 1)
	stopped := make(chan string, 1)
	ended := make(chan *int, 1)
	h.service.Runs.LaunchDebug = func(_ context.Context, request RunDebugLaunchRequest) (RunDebugSession, error) {
		launched <- request
		return RunDebugSession{ID: "debug-session-7", Ended: ended}, nil
	}
	// Stopping the session ends it, as the window's release does, with the debuggee's code.
	h.service.Runs.StopDebugSession = func(id string) {
		stopped <- id
		code := 3
		ended <- &code
	}
	params := h.params(t, "print", map[string]any{"debug": map[string]any{"configurationType": "script", "target": map[string]any{"kind": "launch"}}})
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", params)
	runID := startedRunID(t, result, refusal)
	request := <-launched
	if request.PluginID != runFixturePlugin || request.ConfigurationType != "script" || request.Executable == "" ||
		!filepath.IsAbs(request.WorkingDirectory) || len(request.Arguments) != 1 || request.Environment["LITHE_RUN_HELPER"] != "print" {
		t.Fatalf("launch request = %+v", request)
	}
	body, err := json.Marshal(map[string]string{"runID": runID})
	if err != nil {
		t.Fatal(err)
	}
	if _, refusal := respond(t, h.service, runFixturePlugin, "run/stop", string(body)); refusal != nil {
		t.Fatalf("run/stop = %+v", refusal)
	}
	select {
	case id := <-stopped:
		if id != "debug-session-7" {
			t.Fatalf("stopped session %q", id)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("stopping the run did not stop the debug session")
	}
	events := h.await(t, "the run to end with the session", func(events []RunEvent) bool { return exitedEvent(events) != nil })
	exited := exitedEvent(events)
	if exited.RunID != runID || exited.ExitCode == nil || *exited.ExitCode != 3 {
		t.Fatalf("exit = %+v", exited)
	}
	for _, event := range events {
		if event.Type == RunOutput {
			t.Fatalf("a launch run printed process output itself: %q", event.Text)
		}
	}
}

func TestRunStartAttachesTheDebuggerOnceThePortOpens(t *testing.T) {
	h := newRunHarness(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	attached := make(chan RunDebugRequest, 1)
	h.service.Runs.Debug = func(_ context.Context, request RunDebugRequest) (string, error) {
		attached <- request
		return "debug-session-1", nil
	}
	params := h.params(t, "listen", map[string]any{
		"port":  port,
		"debug": map[string]any{"configurationType": "script", "target": map[string]any{"kind": "connection", "port": port}},
	})
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", params)
	startedRunID(t, result, refusal)
	select {
	case request := <-attached:
		if request.Port != port || request.Host != "127.0.0.1" || request.ConfigurationType != "script" || request.PluginID != runFixturePlugin {
			t.Fatalf("attach request = %+v", request)
		}
		if request.StopRun == nil {
			t.Fatal("the debug session cannot release its owned run")
		}
		request.StopRun()
		h.await(t, "the attached run to stop with its session", func(events []RunEvent) bool { return exitedEvent(events) != nil })
	case <-time.After(20 * time.Second):
		t.Fatal("the debugger was never attached")
	}
}

func TestRunDebuggeeFirstConnectionBelongsToTheAdapter(t *testing.T) {
	h := newRunHarness(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	h.service.Runs.Debug = func(ctx context.Context, request RunDebugRequest) (string, error) {
		dialer := net.Dialer{Timeout: time.Second}
		connection, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(request.Host, fmt.Sprint(request.Port)))
		if err != nil {
			return "", err
		}
		defer connection.Close()
		if err := connection.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
			return "", err
		}
		_, err = connection.Write([]byte{'D'})
		return "debug-session", err
	}
	params := h.params(t, "listen-once", map[string]any{
		"port":  port,
		"debug": map[string]any{"configurationType": "script", "target": map[string]any{"kind": "connection", "port": port}},
	})
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", params)
	startedRunID(t, result, refusal)
	events := h.await(t, "the fake debug handshake to finish", func(events []RunEvent) bool { return exitedEvent(events) != nil })
	exited := exitedEvent(events)
	if exited.ExitCode == nil || *exited.ExitCode != 0 {
		t.Fatalf("run never received the expected first debugger connection: %+v", events)
	}
}

func TestRunDebugStopsTheRunWhenTheAdapterCannotAttach(t *testing.T) {
	h := newRunHarness(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	h.service.Runs.Debug = func(context.Context, RunDebugRequest) (string, error) {
		return "", fmt.Errorf("no adapter")
	}
	params := h.params(t, "listen", map[string]any{
		"port":  port,
		"debug": map[string]any{"configurationType": "script", "target": map[string]any{"kind": "connection", "port": port}},
	})
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", params)
	startedRunID(t, result, refusal)
	events := h.await(t, "the run to be stopped", func(events []RunEvent) bool { return exitedEvent(events) != nil })
	var output strings.Builder
	for _, event := range events {
		output.WriteString(event.Text)
	}
	if !strings.Contains(output.String(), "no adapter") {
		t.Fatalf("the failure was not shown in the run's output: %q", output.String())
	}
}

func TestWaitForPortGivesUpWhenTheProcessEnds(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	ended := make(chan struct{})
	close(ended)
	err = WaitForDebugPort(context.Background(), port, ended, time.Minute)
	if err == nil || !strings.Contains(err.Error(), "ended") {
		t.Fatalf("err = %v, want the process-ended failure", err)
	}
	if err := WaitForDebugPort(context.Background(), port, make(chan struct{}), 150*time.Millisecond); err == nil || !strings.Contains(err.Error(), "did not open") {
		t.Fatalf("err = %v, want the timeout", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := WaitForDebugPort(ctx, port, make(chan struct{}), time.Minute); err == nil {
		t.Fatal("a cancelled wait succeeded")
	}
}

type recordedSpanLog struct {
	mu      sync.Mutex
	events  []core.LogEvent
	emitted chan struct{}
}

func newRecordedSpanLog() *recordedSpanLog {
	return &recordedSpanLog{emitted: make(chan struct{}, 16)}
}

func (l *recordedSpanLog) Emit(level core.LogLevel, event, op string, fields map[string]any) {
	l.mu.Lock()
	l.events = append(l.events, core.LogEvent{
		Ts:     time.Now().UTC().Format(time.RFC3339Nano),
		Level:  level,
		Event:  event,
		Op:     op,
		Fields: fields,
	})
	l.mu.Unlock()
	select {
	case l.emitted <- struct{}{}:
	default:
	}
}

func (l *recordedSpanLog) snapshot() []core.LogEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]core.LogEvent(nil), l.events...)
}

func (l *recordedSpanLog) awaitTerminal(t *testing.T) []core.LogEvent {
	t.Helper()
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		events := l.snapshot()
		for _, event := range events {
			if event.Event == core.EventRunProcessExecution+".finished" || event.Event == core.EventRunProcessExecution+".failed" {
				return events
			}
		}
		select {
		case <-l.emitted:
		case <-timer.C:
			t.Fatalf("timed out waiting for terminal %s span event; got %+v", core.EventRunProcessExecution, l.snapshot())
		}
	}
}

func validateSpanCatalogEvents(t *testing.T, events []core.LogEvent) {
	t.Helper()
	encoded, err := core.NewClient().EncodeLogBatch(context.Background(), core.LogBatch{
		ValidateCatalog: true,
		Events:          events,
	})
	if err != nil {
		t.Fatalf("EncodeLogBatch: %v", err)
	}
	if len(encoded.Results) != len(events) {
		t.Fatalf("encoded %d results, want %d", len(encoded.Results), len(events))
	}
	for index, result := range encoded.Results {
		if result.Error != nil {
			t.Fatalf("catalog rejected event %d (%s): %+v", index, events[index].Event, result.Error)
		}
	}
}

func TestRunStartLogsExecutionSpanForNonZeroExit(t *testing.T) {
	h := newRunHarness(t)
	logs := newRecordedSpanLog()
	h.service.Runs.Logs = logs

	ctx := core.WithOrigin(callerContext(runFixturePlugin), core.Origin{Operation: "op-plugin-nonzero"})
	result, refusal := h.service.HostServices.Respond(ctx, pluginhost.MethodPrefix+"run/start", json.RawMessage(h.params(t, "print", nil)))
	startedRunID(t, result, refusal)
	h.await(t, "non-zero run to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })

	events := logs.awaitTerminal(t)
	validateSpanCatalogEvents(t, events)
	if len(events) != 2 {
		t.Fatalf("got %d log events, want 2: %+v", len(events), events)
	}
	started, failed := events[0], events[1]
	if started.Event != core.EventRunProcessExecution+".started" || started.Level != core.LevelDebug || started.Op != "op-plugin-nonzero" {
		t.Fatalf("started = %+v", started)
	}
	if started.Fields["executable"] != core.LogPathField(os.Args[0]) {
		t.Fatalf("started executable = %v, want %q", started.Fields["executable"], core.LogPathField(os.Args[0]))
	}
	if failed.Event != core.EventRunProcessExecution+".failed" || failed.Level != core.LevelError || failed.Op != "op-plugin-nonzero" {
		t.Fatalf("failed = %+v", failed)
	}
	if failed.Fields["outcome"] != core.RunOutcomeNonZeroExit || failed.Fields["exit_code"] != 3 {
		t.Fatalf("failed outcome/exit_code = %+v", failed.Fields)
	}
	if failed.Fields["error"] == "" || failed.Fields["error_code"] != "unknown" || failed.Fields["error_domain"] != "go" {
		t.Fatalf("failed error fields = %+v", failed.Fields)
	}
}

func TestRunStartLogsExecutionSpanForCleanExit(t *testing.T) {
	h := newRunHarness(t)
	logs := newRecordedSpanLog()
	h.service.Runs.Logs = logs

	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", h.params(t, "ok", nil))
	startedRunID(t, result, refusal)
	h.await(t, "clean run to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })

	events := logs.awaitTerminal(t)
	validateSpanCatalogEvents(t, events)
	if len(events) != 2 {
		t.Fatalf("got %d log events, want 2: %+v", len(events), events)
	}
	if events[0].Event != core.EventRunProcessExecution+".started" || events[0].Level != core.LevelDebug {
		t.Fatalf("started = %+v", events[0])
	}
	finished := events[1]
	if finished.Event != core.EventRunProcessExecution+".finished" || finished.Level != core.LevelInfo {
		t.Fatalf("finished = %+v", finished)
	}
	if finished.Fields["outcome"] != core.RunOutcomeExited || finished.Fields["exit_code"] != 0 {
		t.Fatalf("finished fields = %+v", finished.Fields)
	}
}

func TestRunStopLogsCancelledExecutionSpanWithoutFailure(t *testing.T) {
	h := newRunHarness(t)
	logs := newRecordedSpanLog()
	h.service.Runs.Logs = logs

	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", h.params(t, "sleep", nil))
	id := startedRunID(t, result, refusal)
	if _, refusal := respond(t, h.service, runFixturePlugin, "run/stop", `{"runID":"`+id+`"}`); refusal != nil {
		t.Fatalf("run/stop: %+v", refusal)
	}
	h.await(t, "cancelled run to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })

	events := logs.awaitTerminal(t)
	validateSpanCatalogEvents(t, events)
	if len(events) != 2 {
		t.Fatalf("got %d log events, want 2: %+v", len(events), events)
	}
	finished := events[1]
	if finished.Event != core.EventRunProcessExecution+".finished" || finished.Level != core.LevelInfo {
		t.Fatalf("finished = %+v", finished)
	}
	if finished.Fields["outcome"] != core.RunOutcomeCancelled {
		t.Fatalf("finished outcome = %+v, want %q", finished.Fields, core.RunOutcomeCancelled)
	}
	if _, hasExitCode := finished.Fields["exit_code"]; hasExitCode {
		t.Fatalf("cancelled span unexpectedly recorded exit_code: %+v", finished.Fields)
	}
	for _, event := range events {
		if event.Event == core.EventRunProcessExecution+".failed" {
			t.Fatalf("cancelled run recorded unexpected failure event: %+v", event)
		}
	}
}

func TestRunStartLogsStartFailedExecutionSpan(t *testing.T) {
	h := newRunHarness(t)
	logs := newRecordedSpanLog()
	h.service.Runs.Logs = logs
	missing := filepath.Join(t.TempDir(), "missing-binary")
	h.service.Runs.Tools = func(_ context.Context, _, _, _ string) (RunExecutable, error) {
		return RunExecutable{Path: missing}, nil
	}

	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", h.params(t, "ok", nil))
	if refusal == nil {
		t.Fatalf("expected run/start refusal for missing executable, got %s", result)
	}

	events := logs.awaitTerminal(t)
	validateSpanCatalogEvents(t, events)
	if len(events) != 2 {
		t.Fatalf("got %d log events, want 2: %+v", len(events), events)
	}
	failed := events[1]
	if failed.Event != core.EventRunProcessExecution+".failed" || failed.Level != core.LevelError {
		t.Fatalf("failed = %+v", failed)
	}
	if failed.Fields["executable"] != core.LogPathField(missing) {
		t.Fatalf("executable = %v, want %q", failed.Fields["executable"], core.LogPathField(missing))
	}
	if failed.Fields["outcome"] != core.RunOutcomeStartFailed {
		t.Fatalf("outcome = %+v, want %q", failed.Fields, core.RunOutcomeStartFailed)
	}
	if _, hasExitCode := failed.Fields["exit_code"]; hasExitCode {
		t.Fatalf("start failure unexpectedly recorded exit_code: %+v", failed.Fields)
	}
}

func TestRunDebugNegativeExitCodeRecordsFailedOutcomeWithoutNegativeExitCode(t *testing.T) {
	h := newRunHarness(t)
	logs := newRecordedSpanLog()
	h.service.Runs.Logs = logs
	ended := make(chan *int, 1)
	h.service.Runs.LaunchDebug = func(_ context.Context, _ RunDebugLaunchRequest) (RunDebugSession, error) {
		neg := -1
		ended <- &neg
		return RunDebugSession{ID: "debug-session-neg", Ended: ended}, nil
	}
	params := h.params(t, "ok", map[string]any{
		"debug": map[string]any{"configurationType": "script", "target": map[string]any{"kind": "launch"}},
	})
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", params)
	startedRunID(t, result, refusal)
	h.await(t, "debug run with negative exit code to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })

	events := logs.awaitTerminal(t)
	validateSpanCatalogEvents(t, events)
	if len(events) != 2 {
		t.Fatalf("got %d log events, want 2: %+v", len(events), events)
	}
	failed := events[1]
	if failed.Event != core.EventRunProcessExecution+".failed" || failed.Level != core.LevelError {
		t.Fatalf("failed = %+v", failed)
	}
	if failed.Fields["outcome"] != core.RunOutcomeFailed {
		t.Fatalf("outcome = %+v, want %q", failed.Fields, core.RunOutcomeFailed)
	}
	if _, hasExitCode := failed.Fields["exit_code"]; hasExitCode {
		t.Fatalf("negative exit code unexpectedly recorded exit_code: %+v", failed.Fields)
	}
}

func readRunLedgerRecords(t *testing.T, path string) []processledger.Record {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("read ledger %s: %v", path, err)
	}
	var records []processledger.Record
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatalf("decode ledger %s: %v", path, err)
	}
	return records
}

func TestRunExitRemovesOnlyItsExactLedgerRecord(t *testing.T) {
	h := newRunHarness(t)
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", h.params(t, "sleep", nil))
	id := startedRunID(t, result, refusal)

	ledgerPath := filepath.Join(h.service.preferences.Dir(), processledger.LedgerFile)
	records := readRunLedgerRecords(t, ledgerPath)
	if len(records) != 1 || records[0].PID <= 0 || records[0].Kind != processledger.KindRun {
		t.Fatalf("recorded entries after start = %+v", records)
	}

	other := processledger.Record{
		PID:          records[0].PID,
		Started:      "other-start-time",
		Command:      records[0].Command,
		Kind:         processledger.KindRun,
		OwnerPID:     records[0].OwnerPID,
		OwnerStarted: "other-owner-start",
		OwnerCommand: records[0].OwnerCommand,
	}
	encoded, err := json.Marshal(append(records, other))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ledgerPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, refusal := respond(t, h.service, runFixturePlugin, "run/stop", `{"runID":"`+id+`"}`); refusal != nil {
		t.Fatalf("run/stop: %+v", refusal)
	}
	h.await(t, "the stopped run to exit", func(events []RunEvent) bool { return exitedEvent(events) != nil })

	remaining := readRunLedgerRecords(t, ledgerPath)
	if len(remaining) != 1 || remaining[0] != other {
		t.Fatalf("remaining ledger records = %+v; want only %+v", remaining, other)
	}
}

func TestRunStartDuringShutdownStopsProcessAndClearsLedgerRecord(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mode      string
		waitReady bool
	}{
		{name: "silent", mode: "sleep"},
		{name: "with output", mode: "print-and-sleep", waitReady: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRunHarness(t)
			ledgerPath := filepath.Join(h.service.preferences.Dir(), processledger.LedgerFile)
			readyPath := ""
			env := map[string]string{"PATH": os.Getenv("PATH")}
			if tc.waitReady {
				readyPath = filepath.Join(t.TempDir(), "ready")
				env["LITHE_RUN_READY_FILE"] = readyPath
			}
			// Hold admission only after the initial shutdown check. Taking
			// the mutex before dispatch would block that check forever.
			resolving, proceed := make(chan struct{}), make(chan struct{})
			deadline := time.NewTimer(9 * time.Second)
			defer deadline.Stop()
			h.service.Runs.Tools = func(_ context.Context, _, _, tool string) (RunExecutable, error) {
				if tool != "interpreter" {
					return RunExecutable{}, fmt.Errorf("no tool %s", tool)
				}
				close(resolving)
				select {
				case <-proceed:
				case <-time.After(9 * time.Second):
					return RunExecutable{}, context.DeadlineExceeded
				}
				return RunExecutable{Path: os.Args[0], Environment: env}, nil
			}

			type startReply struct {
				result  json.RawMessage
				refusal *pluginhost.Failure
			}
			replyCh := make(chan startReply, 1)
			params := h.params(t, tc.mode, nil)

			go func() {
				result, refusal := h.service.HostServices.Respond(callerContext(runFixturePlugin), pluginhost.MethodPrefix+"run/start", json.RawMessage(params))
				replyCh <- startReply{result: result, refusal: refusal}
			}()

			select {
			case <-resolving:
			case early := <-replyCh:
				t.Fatalf("start refused before tool lookup: %+v", early.refusal)
			case <-deadline.C:
				t.Fatal("run/start did not reach tool lookup")
			}
			h.service.Runs.mu.Lock()
			locked := true
			defer func() {
				if locked {
					h.service.Runs.mu.Unlock()
				}
			}()

			close(proceed)
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				_, ledgerErr := os.Stat(ledgerPath)
				ready := ledgerErr == nil
				if ready && readyPath != "" {
					_, readyErr := os.Stat(readyPath)
					ready = readyErr == nil
				}
				if ready {
					break
				}
				select {
				case reply := <-replyCh:
					t.Fatalf("run/start returned unexpectedly before reaching lock: (%s, %+v)", reply.result, reply.refusal)
				case <-ticker.C:
				case <-deadline.C:
					t.Fatalf("timed out waiting for run/start readiness in %s", ledgerPath)
				}
			}

			h.service.Runs.closed = true
			h.service.Runs.mu.Unlock()
			locked = false

			var reply startReply
			select {
			case reply = <-replyCh:
			case <-deadline.C:
				t.Fatal("timed out waiting for run/start during shutdown")
			}
			if reply.refusal == nil || reply.refusal.Code != "plugin.host.unavailable" {
				t.Fatalf("run/start reply = (%s, %+v), want plugin.host.unavailable", reply.result, reply.refusal)
			}
			if active := h.service.Runs.Active(); len(active) != 0 {
				t.Fatalf("active runs after shutdown start = %v", active)
			}
			if remaining := readRunLedgerRecords(t, ledgerPath); len(remaining) != 0 {
				t.Fatalf("ledger still contains stopped shutdown run: %+v", remaining)
			}
			h.mu.Lock()
			events := append([]RunEvent(nil), h.events...)
			h.mu.Unlock()
			if len(events) != 0 {
				t.Fatalf("events emitted for shutdown-rejected run = %+v, want none", events)
			}
		})
	}
}

func TestRunReportsLedgerTrackAndCleanupFailures(t *testing.T) {
	t.Run("track failure", func(t *testing.T) {
		h := newRunHarness(t)
		ledgerPath := filepath.Join(h.service.preferences.Dir(), processledger.LedgerFile)
		if err := os.Mkdir(ledgerPath, 0o700); err != nil {
			t.Fatal(err)
		}
		var (
			mu       sync.Mutex
			reported []string
		)
		h.service.LedgerFailed = func(ctx context.Context, err error) {
			mu.Lock()
			reported = append(reported, core.OriginOf(ctx).Operation+":"+err.Error())
			mu.Unlock()
		}

		ctx := core.WithOrigin(callerContext(runFixturePlugin), core.Origin{Operation: "op-track-fail"})
		// Keep the child alive while run/start records it in the ledger; a short-lived command
		// can exit before process identity lookup and legitimately skip ledger persistence.
		result, refusal := h.service.HostServices.Respond(ctx, pluginhost.MethodPrefix+"run/start", json.RawMessage(h.params(t, "sleep", nil)))
		id := startedRunID(t, result, refusal)
		if _, refusal := respond(t, h.service, runFixturePlugin, "run/stop", `{"runID":"`+id+`"}`); refusal != nil {
			t.Fatalf("run/stop: %+v", refusal)
		}
		h.await(t, "run to exit after ledger track failure", func(events []RunEvent) bool { return exitedEvent(events) != nil })

		mu.Lock()
		got := append([]string(nil), reported...)
		mu.Unlock()
		if len(got) != 1 || !strings.HasPrefix(got[0], "op-track-fail:") {
			t.Fatalf("reported ledger failures = %v, want 1 op-track-fail entry", got)
		}
	})

	t.Run("cleanup failure", func(t *testing.T) {
		h := newRunHarness(t)
		ledgerPath := filepath.Join(h.service.preferences.Dir(), processledger.LedgerFile)
		var (
			mu       sync.Mutex
			reported []string
		)
		h.service.LedgerFailed = func(ctx context.Context, err error) {
			mu.Lock()
			reported = append(reported, core.OriginOf(ctx).Operation+":"+err.Error())
			mu.Unlock()
		}

		ctx := core.WithOrigin(callerContext(runFixturePlugin), core.Origin{Operation: "op-untrack-fail"})
		result, refusal := h.service.HostServices.Respond(ctx, pluginhost.MethodPrefix+"run/start", json.RawMessage(h.params(t, "sleep", nil)))
		id := startedRunID(t, result, refusal)

		if err := os.Remove(ledgerPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(ledgerPath, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ledgerPath, "blocker"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, refusal := respond(t, h.service, runFixturePlugin, "run/stop", `{"runID":"`+id+`"}`); refusal != nil {
			t.Fatalf("run/stop: %+v", refusal)
		}
		h.await(t, "run to exit after ledger cleanup failure", func(events []RunEvent) bool { return exitedEvent(events) != nil })

		mu.Lock()
		got := append([]string(nil), reported...)
		mu.Unlock()
		if len(got) != 1 || !strings.HasPrefix(got[0], "op-untrack-fail:") {
			t.Fatalf("reported ledger failures = %v, want 1 op-untrack-fail entry", got)
		}
	})

	t.Run("temporary directory cleanup failure", func(t *testing.T) {
		h := newRunHarness(t)
		var (
			mu          sync.Mutex
			reported    []string
			removedDirs []string
		)
		injected := errors.New("remove failed")
		h.service.RunCleanupFailed = func(ctx context.Context, err error) {
			mu.Lock()
			reported = append(reported, core.OriginOf(ctx).Operation+":"+err.Error())
			mu.Unlock()
		}
		h.service.Runs.removeTemporary = func(dir string) error {
			mu.Lock()
			removedDirs = append(removedDirs, dir)
			mu.Unlock()
			_ = os.RemoveAll(dir)
			return injected
		}

		ctx := core.WithOrigin(callerContext(runFixturePlugin), core.Origin{Operation: "op-tmp-cleanup-fail"})
		params := h.params(t, "files", map[string]any{
			"temporaryFiles": []map[string]string{{"name": "config", "contents": "x"}},
		})
		result, refusal := h.service.HostServices.Respond(ctx, pluginhost.MethodPrefix+"run/start", json.RawMessage(params))
		startedRunID(t, result, refusal)
		h.await(t, "run to exit after temporary cleanup failure", func(events []RunEvent) bool { return exitedEvent(events) != nil })

		mu.Lock()
		got := append([]string(nil), reported...)
		dirs := append([]string(nil), removedDirs...)
		mu.Unlock()
		if len(dirs) != 1 || dirs[0] == "" {
			t.Fatalf("removed temporary dirs = %v, want 1 non-empty directory", dirs)
		}
		if len(got) != 1 || got[0] != "op-tmp-cleanup-fail:"+injected.Error() {
			t.Fatalf("reported cleanup failures = %v, want [op-tmp-cleanup-fail:%s]", got, injected)
		}
	})
}

func TestOpenPreservesStartupLeftoversError(t *testing.T) {
	preferences := store.At(t.TempDir())
	if err := os.MkdirAll(preferences.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(preferences.Dir(), processledger.LedgerFile), 0o700); err != nil {
		t.Fatal(err)
	}
	service, err := Open(&fakeKernel{}, preferences, t.TempDir())
	if err != nil {
		t.Fatalf("Open failed when ledger was unreadable: %v", err)
	}
	if leftovers := service.StartupLeftovers(); len(leftovers) != 0 {
		t.Fatalf("StartupLeftovers = %+v, want empty on error", leftovers)
	}
	if service.StartupLeftoversError() == nil {
		t.Fatal("StartupLeftoversError = nil, want directory read error")
	}
}
