package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const (
	miProducerID      = "dev.lithe.test.model-producer"
	miOtherProducerID = "dev.lithe.test.other-producer"
	miConsumerID      = "dev.lithe.test.model-consumer"
	miCtrlAddrFile    = "mi-ctrl.addr"
)

const miProducerManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.model-producer",
  "displayName": "Model Producer",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildProviders": 0, "buildSystems": 0, "buildModelInputs": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.build"],
  "activationEvents": ["onBuildSystem:source"],
  "languages": [],
  "buildSystems": [{
    "id": "source",
    "displayName": "Source Producer",
    "detection": {"markers": ["producer.marker"]},
    "invocation": {"executables": [{"kind": "command", "command": "fixture-tool"}]},
    "provider": {
      "launch": {"kind": "packaged", "path": "provider-producer"},
      "arguments": ["-test.run=^TestModelInputProviderRunner$"],
      "executesProjectCode": false,
      "mayUseNetwork": false
    },
    "options": [
      {"id": "offline", "displayName": "Offline", "kind": "boolean", "arguments": ["--offline"]}
    ],
    "model": {"source": "provider"},
    "modelSharing": {"options": ["offline"]}
  }]
}`

const miOtherProducerManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.other-producer",
  "displayName": "Other Producer",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildProviders": 0, "buildSystems": 0, "buildModelInputs": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.build"],
  "activationEvents": ["onBuildSystem:other"],
  "languages": [],
  "buildSystems": [{
    "id": "other",
    "displayName": "Other Source",
    "detection": {"markers": ["other.marker"]},
    "invocation": {"executables": [{"kind": "command", "command": "fixture-tool"}]},
    "provider": {
      "launch": {"kind": "packaged", "path": "provider-other"},
      "arguments": ["-test.run=^TestModelInputProviderRunner$"],
      "executesProjectCode": false,
      "mayUseNetwork": false
    },
    "model": {"source": "provider"},
    "modelSharing": {}
  }]
}`

const miConsumerManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.model-consumer",
  "displayName": "Model Consumer",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildProviders": 1, "buildSystems": 1, "buildModelInputs": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.build"],
  "activationEvents": ["onBuildSystem:consumer"],
  "languages": [],
  "buildSystems": [{
    "id": "consumer",
    "displayName": "Consumer",
    "detection": {"markers": ["consumer.marker"]},
    "invocation": {"executables": [{"kind": "command", "command": "fixture-tool"}]},
    "provider": {
      "launch": {"kind": "packaged", "path": "provider-consumer"},
      "arguments": ["-test.run=^TestModelInputProviderRunner$"],
      "executesProjectCode": false,
      "mayUseNetwork": false
    },
    "model": {"source": "provider"},
    "tasks": [{
      "id": "build",
      "displayName": "Build",
      "group": "build",
      "scopes": ["workspace"],
      "source": "provider",
      "arguments": []
    }],
    "dependencies": {"source": "provider", "scopes": ["workspace", "project"]},
    "configuration": {"source": "provider"},
    "test": {
      "source": "provider",
      "scopes": ["workspace"],
      "filters": ["suite", "case"],
      "arguments": [],
      "discovery": true,
      "results": {"decoder": "provider"}
    },
    "run": [
      {
        "id": "app",
        "name": "App",
        "source": "provider",
        "fromTargets": {"tags": ["app"]}
      },
      {
        "id": "entry",
        "name": "Entry",
        "source": "provider",
        "entrypoints": true,
        "execution": "application"
      }
    ],
    "modelInputs": [
      {"pluginID": "dev.lithe.test.model-producer", "buildSystemID": "source"}
    ]
  }]
}`

type miCtrlEvent struct {
	Role   string          `json:"role"`
	Method string          `json:"method"`
	ID     json.RawMessage `json:"id,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

type miCtrlReply struct {
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	Code   int    `json:"code,omitempty"`
}

type miCall struct {
	event miCtrlEvent
	reply chan miCtrlReply
}

type miControlServer struct {
	t        *testing.T
	listener net.Listener
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	calls    chan miCall
	cancels  chan miCtrlEvent
	closed   bool
	stopCh   chan struct{}
	done     chan struct{}

	handlerMu sync.RWMutex
	handler   func(miCtrlEvent) (miCtrlReply, bool)
}

func newMIControlServer(t *testing.T, workspace string) *miControlServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, miCtrlAddrFile), []byte(listener.Addr().String()), 0o600); err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}
	s := &miControlServer{
		t:        t,
		listener: listener,
		conns:    make(map[net.Conn]struct{}),
		calls:    make(chan miCall, 64),
		cancels:  make(chan miCtrlEvent, 32),
		stopCh:   make(chan struct{}),
		done:     make(chan struct{}),
	}
	go s.acceptLoop()
	t.Cleanup(s.close)
	return s
}

func (s *miControlServer) setHandler(fn func(miCtrlEvent) (miCtrlReply, bool)) {
	s.handlerMu.Lock()
	s.handler = fn
	s.handlerMu.Unlock()
}

func (s *miControlServer) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.stopCh)
	_ = s.listener.Close()
	for conn := range s.conns {
		_ = conn.Close()
	}
	s.mu.Unlock()
	<-s.done
}

func (s *miControlServer) acceptLoop() {
	defer close(s.done)
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
				_ = conn.Close()
			}()
			s.handleConn(conn)
		}()
	}
}

func (s *miControlServer) handleConn(conn net.Conn) {
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	if !scanner.Scan() {
		return
	}
	var event miCtrlEvent
	if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
		return
	}
	if event.Method == "$/cancelRequest" {
		select {
		case s.cancels <- event:
		default:
		}
		return
	}
	s.handlerMu.RLock()
	handler := s.handler
	s.handlerMu.RUnlock()
	if handler != nil {
		if resp, handled := handler(event); handled {
			s.writeReply(conn, resp)
			return
		}
	}
	call := miCall{event: event, reply: make(chan miCtrlReply, 1)}
	select {
	case s.calls <- call:
	case <-s.stopCh:
		return
	}
	select {
	case resp := <-call.reply:
		s.writeReply(conn, resp)
	case <-s.stopCh:
	}
}

func (s *miControlServer) writeReply(conn net.Conn, resp miCtrlReply) {
	encoded, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_, _ = conn.Write(append(encoded, '\n'))
}

func (s *miControlServer) nextCall(timeout time.Duration) miCall {
	s.t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case call := <-s.calls:
		return call
	case <-timer.C:
		s.t.Fatalf("timed out after %s waiting for provider RPC", timeout)
		return miCall{}
	}
}

func (s *miControlServer) nextCancel(timeout time.Duration) miCtrlEvent {
	s.t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case event := <-s.cancels:
		return event
	case <-timer.C:
		s.t.Fatalf("timed out after %s waiting for $/cancelRequest", timeout)
		return miCtrlEvent{}
	}
}

// TestModelInputProviderRunner is executed as a subprocess by synthetic build plugins.
func TestModelInputProviderRunner(t *testing.T) {
	addrBytes, err := os.ReadFile(miCtrlAddrFile)
	if err != nil {
		t.Skip("not the model-input provider fixture workspace")
	}
	addr := strings.TrimSpace(string(addrBytes))
	base := filepath.Base(os.Args[0])
	role := "unknown"
	switch {
	case strings.HasPrefix(base, "provider-producer"):
		role = "producer"
	case strings.HasPrefix(base, "provider-consumer"):
		role = "consumer"
	case strings.HasPrefix(base, "provider-other"):
		role = "other"
	}

	callCtrl := func(event miCtrlEvent) miCtrlReply {
		conn, dialErr := net.DialTimeout("tcp", addr, 10*time.Second)
		if dialErr != nil {
			os.Exit(21)
		}
		defer conn.Close()
		payload, marshalErr := json.Marshal(event)
		if marshalErr != nil {
			os.Exit(22)
		}
		if _, writeErr := conn.Write(append(payload, '\n')); writeErr != nil {
			os.Exit(23)
		}
		if event.Method == "$/cancelRequest" {
			return miCtrlReply{}
		}
		reader := bufio.NewReader(conn)
		line, readErr := reader.ReadBytes('\n')
		if readErr != nil {
			os.Exit(24)
		}
		var reply miCtrlReply
		if unmarshalErr := json.Unmarshal(line, &reply); unmarshalErr != nil {
			os.Exit(25)
		}
		return reply
	}

	reader := bufio.NewReader(os.Stdin)
	var writeMu sync.Mutex
	writeFrame := func(value any) {
		body, marshalErr := json.Marshal(value)
		if marshalErr != nil {
			os.Exit(26)
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, writeErr := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); writeErr != nil {
			os.Exit(27)
		}
	}
	for {
		length := -1
		for {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				os.Exit(0)
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if key, val, ok := strings.Cut(line, ":"); ok && strings.EqualFold(key, "Content-Length") {
				length, readErr = strconv.Atoi(strings.TrimSpace(val))
				if readErr != nil {
					os.Exit(28)
				}
			}
		}
		if length < 0 || length > 4<<20 {
			os.Exit(29)
		}
		body := make([]byte, length)
		if _, readErr := io.ReadFull(reader, body); readErr != nil {
			os.Exit(30)
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if unmarshalErr := json.Unmarshal(body, &req); unmarshalErr != nil {
			os.Exit(31)
		}
		if len(req.ID) == 0 {
			if req.Method == "$/cancelRequest" {
				go callCtrl(miCtrlEvent{Role: role, Method: req.Method, Params: req.Params})
			}
			continue
		}
		if req.Method == "shutdown" {
			writeFrame(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": nil})
			continue
		}
		event := miCtrlEvent{Role: role, Method: req.Method, ID: slices.Clone(req.ID), Params: slices.Clone(req.Params)}
		go func() {
			reply := callCtrl(event)
			if reply.Error != "" {
				code := reply.Code
				if code == 0 {
					code = -32000
				}
				writeFrame(map[string]any{"jsonrpc": "2.0", "id": event.ID, "error": map[string]any{"code": code, "message": reply.Error}})
				return
			}
			writeFrame(map[string]any{"jsonrpc": "2.0", "id": event.ID, "result": reply.Result})
		}()
	}
}

// Application runs have no stdin pipe. Signal readiness to the existing fixture
// server and wait for Stop or server teardown instead of exiting on stdin EOF.
func TestModelInputHoldProcess(t *testing.T) {
	if _, err := os.Stat("mi-hold.marker"); err != nil {
		t.Skip("not the model-input hold process")
	}
	addr, err := os.ReadFile(miCtrlAddrFile)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", string(addr), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(miCtrlEvent{Role: "run", Method: "process-ready"}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Fatal(err)
	}
}

func setupModelInputsHarness(t *testing.T, enableProducer, enableOther bool, markers ...string) (*harness, *project, *miControlServer) {
	t.Helper()
	installStubFixtureTool(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(dir)
	pluginRoot := t.TempDir()
	installPlugin := func(id, manifest, binName string, enabled bool) {
		pkgDir := filepath.Join(pluginRoot, id, "1.0.0")
		if err := os.MkdirAll(pkgDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkgDir, "plugin.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		copyTestBinary(t, filepath.Join(pkgDir, binName))
		if err := pluginstate.New(preferences).SetEnabled(id, enabled); err != nil {
			t.Fatal(err)
		}
	}
	if enableProducer {
		installPlugin(miProducerID, miProducerManifest, "provider-producer", true)
	}
	if enableOther {
		installPlugin(miOtherProducerID, miOtherProducerManifest, "provider-other", true)
	}
	installPlugin(miConsumerID, miConsumerManifest, "provider-consumer", true)

	workspace := t.TempDir()
	for _, marker := range markers {
		if err := os.WriteFile(filepath.Join(workspace, marker), []byte("marker\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctrl := newMIControlServer(t, workspace)
	h := newHarnessWithOptions(t, Options{
		Kernel:                  &testKernel{Client: core.NewClient()},
		PluginKernel:            &testKernel{Client: core.NewClient()},
		PluginRoot:              pluginRoot,
		Store:                   preferences,
		Languages:               []string{"en-US"},
		PluginInitializeTimeout: 60 * time.Second,
	})
	runOnApp(t, h, func(a *App) {
		a.openProjectWithTrust(workspace, false)
	})
	p := h.app.project
	if p == nil {
		t.Fatal("openProjectWithTrust opened no project")
	}
	awaitStateWithin(t, h, 30*time.Second, "build detection", func() bool {
		return p.build.loaded
	})
	// Flip trust directly without triggering loadTitleRunConfigs so each test controls
	// exact producer/consumer load ordering deterministically.
	runOnApp(t, h, func(_ *App) {
		p.trust.codeAllowed.Store(true)
		for i := range p.build.instances {
			p.build.instances[i].modelUntrusted = false
			p.build.instances[i].modelStopped = false
			p.build.instances[i].modelError = ""
		}
	})
	return h, p, ctrl
}

// postOnApp runs fn on the window thread without waiting for unrelated blocked background tasks.
func postOnApp(t *testing.T, h *harness, fn func(*App)) {
	t.Helper()
	var done bool
	h.app.post(func(a *App) {
		fn(a)
		done = true
	})
	awaitStateWithin(t, h, 30*time.Second, "window-thread action", func() bool { return done })
}

func defaultInitializeReply(version int) miCtrlReply {
	return miCtrlReply{
		Result: map[string]any{
			"capabilities": map[string]any{
				"experimental": map[string]any{
					"litheBuild": map[string]any{"version": version},
				},
			},
		},
	}
}

func miModelResult(projectName string, targets ...map[string]any) map[string]any {
	if targets == nil {
		targets = []map[string]any{}
	}
	return map[string]any{
		"format":   "litheBuildModel",
		"version":  0,
		"projects": []any{map[string]any{"path": ".", "name": projectName}},
		"targets":  targets,
	}
}

func miInstanceIndex(p *project, pluginID string) int {
	for i := range p.build.instances {
		if p.build.instances[i].PluginID == pluginID {
			return i
		}
	}
	return -1
}

func decodeForwardedModelInputs(params json.RawMessage) (core.BuildModelInputsSnapshot, error) {
	var payload struct {
		ModelInputs json.RawMessage `json:"modelInputs"`
	}
	if err := json.Unmarshal(params, &payload); err != nil {
		return core.BuildModelInputsSnapshot{}, fmt.Errorf("unmarshal provider params: %w", err)
	}
	if len(payload.ModelInputs) == 0 {
		return core.BuildModelInputsSnapshot{}, fmt.Errorf("provider params lacked modelInputs: %s", params)
	}
	snap, err := core.DecodeBuildModelInputsSnapshot(payload.ModelInputs)
	if err != nil {
		return core.BuildModelInputsSnapshot{}, fmt.Errorf("decode modelInputs: %w", err)
	}
	return snap, nil
}

func TestModelInputsEndToEndForwardedToConsumer(t *testing.T) {
	var (
		mu         sync.Mutex
		observed   = make(map[string]core.BuildModelInputsSnapshot)
		decodeErrs []string
	)
	record := func(method string, params json.RawMessage) {
		snap, err := decodeForwardedModelInputs(params)
		mu.Lock()
		if err != nil {
			decodeErrs = append(decodeErrs, method+": "+err.Error())
		} else {
			observed[method] = snap
		}
		mu.Unlock()
	}
	h, p, ctrl := setupModelInputsHarness(t, true, false, "producer.marker", "consumer.marker")
	ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
		switch ev.Method {
		case "initialize":
			return defaultInitializeReply(1), true
		case "lithe/build/model":
			if ev.Role == "producer" {
				return miCtrlReply{Result: miModelResult("source-root", map[string]any{"project": ".", "path": ".", "name": "lib", "tags": []string{"lib"}})}, true
			}
			record(ev.Method, ev.Params)
			return miCtrlReply{Result: miModelResult("consumer-root", map[string]any{"project": ".", "path": ".", "name": "app", "tags": []string{"app"}})}, true
		case "lithe/build/dependencies":
			record(ev.Method, ev.Params)
			return miCtrlReply{Result: map[string]any{"format": "litheDependencies", "version": 0, "dependencies": []any{}}}, true
		case "lithe/build/discoverTests":
			record(ev.Method, ev.Params)
			return miCtrlReply{Result: map[string]any{"format": "litheTestDiscovery", "version": 0, "tests": []any{}}}, true
		case "lithe/build/test":
			record(ev.Method, ev.Params)
			return miCtrlReply{Result: map[string]any{"exitCode": 0, "output": "", "testResults": map[string]any{"format": "litheTestResults", "version": 0, "tests": []any{}}}}, true
		case "lithe/build/execute":
			record(ev.Method, ev.Params)
			return miCtrlReply{Result: map[string]any{"exitCode": 0, "output": "ok\n"}}, true
		case "lithe/build/runEntrypoints":
			record(ev.Method, ev.Params)
			return miCtrlReply{Result: map[string]any{"format": "litheRunEntrypoints", "version": 0, "entrypoints": []any{}}}, true
		case "lithe/build/configuration":
			record(ev.Method, ev.Params)
			return miCtrlReply{Result: map[string]any{"format": core.BuildConfigurationFormat, "version": core.BuildConfigurationVersion, "sources": []any{}}}, true
		default:
			return miCtrlReply{}, false
		}
	})

	producerIdx := miInstanceIndex(p, miProducerID)
	consumerIdx := miInstanceIndex(p, miConsumerID)
	if producerIdx < 0 || consumerIdx < 0 {
		t.Fatalf("missing instances: %+v", p.build.instances)
	}
	runOnApp(t, h, func(a *App) {
		p.build.instances[producerIdx].Options = map[string]json.RawMessage{
			"offline":  json.RawMessage("true"),
			"unshared": json.RawMessage(`"secret"`),
		}
		a.loadBuildModelWith(p, producerIdx, false)
	})
	awaitStateWithin(t, h, 30*time.Second, "producer model ready", func() bool {
		return p.build.instances[producerIdx].modelLoaded
	})

	runOnApp(t, h, func(a *App) {
		p.build.selected = consumerIdx
		a.loadBuildModelWith(p, consumerIdx, false)
	})
	awaitStateWithin(t, h, 30*time.Second, "consumer model ready", func() bool {
		return p.build.instances[consumerIdx].modelLoaded
	})

	// Trigger dependencies, test discovery, test run, task, and native config read.
	runOnApp(t, h, func(a *App) {
		_ = a.dependenciesOf(p, &p.build.instances[consumerIdx], "")
	})
	awaitStateWithin(t, h, 30*time.Second, "consumer dependencies", func() bool {
		mu.Lock()
		_, ok := observed["lithe/build/dependencies"]
		mu.Unlock()
		return ok
	})

	runOnApp(t, h, func(a *App) {
		a.discoverBuildTests(p, &p.build.instances[consumerIdx], false)
	})
	awaitStateWithin(t, h, 30*time.Second, "consumer test discovery", func() bool {
		mu.Lock()
		_, ok := observed["lithe/build/discoverTests"]
		mu.Unlock()
		return ok
	})

	runOnApp(t, h, func(a *App) {
		a.startTests(p, testSelection{instanceID: p.build.instances[consumerIdx].ID})
	})
	awaitStateWithin(t, h, 30*time.Second, "consumer test run", func() bool {
		mu.Lock()
		_, ok := observed["lithe/build/test"]
		mu.Unlock()
		return ok
	})

	runOnApp(t, h, func(a *App) {
		_, _ = a.runBuildTask(p, "", "", "build", nil)
	})
	awaitStateWithin(t, h, 30*time.Second, "consumer build task", func() bool {
		mu.Lock()
		_, ok := observed["lithe/build/execute"]
		mu.Unlock()
		return ok
	})

	host := buildNativeConfigHost{app: h.app}
	var cfgDone bool
	var cfgErr error
	var consumerInstID string
	runOnApp(t, h, func(_ *App) { consumerInstID = p.build.instances[consumerIdx].ID })
	h.app.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
		_, err := host.ReadBuildNativeConfiguration(ctx, consumerInstID, true, true)
		return func(*App) { cfgErr, cfgDone = err, true }
	})
	awaitStateWithin(t, h, 30*time.Second, "consumer native config", func() bool { return cfgDone })
	if cfgErr != nil {
		t.Fatalf("ReadBuildNativeConfiguration: %v", cfgErr)
	}

	if err := os.WriteFile(filepath.Join(p.root, "Main.src"), []byte("main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var entryDone bool
	var entryErr error
	var entryCandidate entrypointCandidate
	runOnApp(t, h, func(_ *App) {
		inst := p.build.instances[consumerIdx]
		entryCandidate = entrypointCandidate{
			index:        consumerIdx,
			instance:     inst,
			inputCapture: p.captureBuildModelInputs(inst),
		}
	})
	h.app.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
		_, err := h.app.findEntrypoint(ctx, p, h.app.kernel, []entrypointCandidate{entryCandidate}, "Main.src", titleActionRun)
		return func(*App) { entryErr, entryDone = err, true }
	})
	awaitStateWithin(t, h, 30*time.Second, "consumer run entrypoints", func() bool {
		return entryDone
	})
	if entryErr != nil {
		t.Fatalf("findEntrypoint: %v", entryErr)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(decodeErrs) > 0 {
		t.Fatalf("modelInputs decode errors: %v", decodeErrs)
	}
	for _, method := range []string{
		"lithe/build/model",
		"lithe/build/dependencies",
		"lithe/build/discoverTests",
		"lithe/build/test",
		"lithe/build/execute",
		"lithe/build/configuration",
		"lithe/build/runEntrypoints",
	} {
		snap, ok := observed[method]
		if !ok {
			t.Fatalf("method %s did not receive modelInputs", method)
		}
		if len(snap.Inputs) != 1 || snap.Inputs[0].State != core.BuildModelInputSlotAvailable || len(snap.Inputs[0].Instances) != 1 {
			t.Fatalf("%s modelInputs = %+v, want 1 available ready instance", method, snap)
		}
		inst := snap.Inputs[0].Instances[0]
		if inst.State != core.BuildModelInputStateReady || inst.Model == nil || len(inst.Model.Projects) != 1 {
			t.Fatalf("%s producer instance = %+v", method, inst)
		}
		if string(inst.Options["offline"]) != "true" {
			t.Fatalf("%s missing shared offline option: %+v", method, inst.Options)
		}
		if _, leaked := inst.Options["unshared"]; leaked {
			t.Fatalf("%s leaked unshared option: %+v", method, inst.Options)
		}
	}
}

func TestModelInputsStateMatrixAndNoAutoActivate(t *testing.T) {
	t.Run("unloaded producer reports stale without auto-activating", func(t *testing.T) {
		var producerCalls int
		var mu sync.Mutex
		var snap core.BuildModelInputsSnapshot
		var snapErr error
		var gotSnap bool
		h, p, ctrl := setupModelInputsHarness(t, true, false, "producer.marker", "consumer.marker")
		ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
			if ev.Role == "producer" {
				mu.Lock()
				producerCalls++
				mu.Unlock()
			}
			if ev.Method == "initialize" {
				return defaultInitializeReply(0), true
			}
			if ev.Role == "consumer" && ev.Method == "lithe/build/model" {
				decoded, err := decodeForwardedModelInputs(ev.Params)
				mu.Lock()
				snap, snapErr = decoded, err
				gotSnap = true
				mu.Unlock()
				return miCtrlReply{Result: miModelResult("consumer")}, true
			}
			return miCtrlReply{}, false
		})
		consumerIdx := miInstanceIndex(p, miConsumerID)
		runOnApp(t, h, func(a *App) {
			a.loadBuildModelWith(p, consumerIdx, false)
		})
		awaitStateWithin(t, h, 30*time.Second, "consumer model loaded", func() bool {
			return p.build.instances[consumerIdx].modelLoaded
		})
		mu.Lock()
		defer mu.Unlock()
		if snapErr != nil {
			t.Fatal(snapErr)
		}
		if producerCalls != 0 {
			t.Fatalf("unloaded producer was activated (%d calls)", producerCalls)
		}
		if !gotSnap || snap.Inputs[0].State != core.BuildModelInputSlotAvailable || snap.Inputs[0].Instances[0].State != core.BuildModelInputStateStale {
			t.Fatalf("unloaded producer snapshot = %+v, want available + stale", snap)
		}
	})

	t.Run("zero-instance producer is available with empty instances", func(t *testing.T) {
		var snap core.BuildModelInputsSnapshot
		var snapErr error
		var mu sync.Mutex
		h, p, ctrl := setupModelInputsHarness(t, true, false, "consumer.marker")
		ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
			if ev.Method == "initialize" {
				return defaultInitializeReply(0), true
			}
			if ev.Role == "consumer" && ev.Method == "lithe/build/model" {
				decoded, err := decodeForwardedModelInputs(ev.Params)
				mu.Lock()
				snap, snapErr = decoded, err
				mu.Unlock()
				return miCtrlReply{Result: miModelResult("consumer")}, true
			}
			return miCtrlReply{}, false
		})
		consumerIdx := miInstanceIndex(p, miConsumerID)
		runOnApp(t, h, func(a *App) {
			a.loadBuildModelWith(p, consumerIdx, false)
		})
		awaitStateWithin(t, h, 30*time.Second, "consumer model loaded", func() bool {
			return p.build.instances[consumerIdx].modelLoaded
		})
		mu.Lock()
		defer mu.Unlock()
		if snapErr != nil {
			t.Fatal(snapErr)
		}
		if snap.Inputs[0].State != core.BuildModelInputSlotAvailable || len(snap.Inputs[0].Instances) != 0 {
			t.Fatalf("zero-instance snapshot = %+v", snap)
		}
	})

	t.Run("missing producer is unavailable with empty instances", func(t *testing.T) {
		var snap core.BuildModelInputsSnapshot
		var snapErr error
		var mu sync.Mutex
		h, p, ctrl := setupModelInputsHarness(t, false, false, "consumer.marker")
		ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
			if ev.Method == "initialize" {
				return defaultInitializeReply(0), true
			}
			if ev.Role == "consumer" && ev.Method == "lithe/build/model" {
				decoded, err := decodeForwardedModelInputs(ev.Params)
				mu.Lock()
				snap, snapErr = decoded, err
				mu.Unlock()
				return miCtrlReply{Result: miModelResult("consumer")}, true
			}
			return miCtrlReply{}, false
		})
		consumerIdx := miInstanceIndex(p, miConsumerID)
		runOnApp(t, h, func(a *App) {
			a.loadBuildModelWith(p, consumerIdx, false)
		})
		awaitStateWithin(t, h, 30*time.Second, "consumer model loaded", func() bool {
			return p.build.instances[consumerIdx].modelLoaded
		})
		mu.Lock()
		defer mu.Unlock()
		if snapErr != nil {
			t.Fatal(snapErr)
		}
		if snap.Inputs[0].State != core.BuildModelInputSlotUnavailable || len(snap.Inputs[0].Instances) != 0 {
			t.Fatalf("missing-producer snapshot = %+v", snap)
		}
	})
}

func TestModelInputsRevokesInFlightAndDiscardsStaleReplyIgnoringCancel(t *testing.T) {
	h, p, ctrl := setupModelInputsHarness(t, true, false, "producer.marker", "consumer.marker")
	ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
		if ev.Method == "initialize" {
			return defaultInitializeReply(0), true
		}
		return miCtrlReply{}, false
	})
	consumerIdx := miInstanceIndex(p, miConsumerID)
	postOnApp(t, h, func(a *App) {
		a.loadBuildModelWith(p, consumerIdx, false)
	})
	call := ctrl.nextCall(30 * time.Second)
	if call.event.Role != "consumer" || call.event.Method != "lithe/build/model" {
		t.Fatalf("unexpected call: %+v", call.event)
	}

	// Revoke consumer by notifying its declared producer slot changed.
	var loadingAfterRevoke, staleAfterRevoke bool
	postOnApp(t, h, func(a *App) {
		a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{PluginID: miProducerID, BuildSystemID: "source"})
		loadingAfterRevoke = p.build.instances[consumerIdx].modelLoading
		staleAfterRevoke = p.build.instances[consumerIdx].modelStale
	})
	_ = ctrl.nextCancel(10 * time.Second)
	if loadingAfterRevoke || !staleAfterRevoke {
		t.Fatalf("consumer after revoke: loading=%v stale=%v, want loading=false stale=true", loadingAfterRevoke, staleAfterRevoke)
	}

	// Provider ignores $/cancelRequest and sends a stale model reply anyway.
	call.reply <- miCtrlReply{Result: miModelResult("stale-consumer")}
	h.settle()
	inst := p.build.instances[consumerIdx]
	if inst.modelLoaded || inst.modelError != "" || !inst.modelStale {
		t.Fatalf("stale reply leaked into consumer state: loaded=%v err=%q stale=%v", inst.modelLoaded, inst.modelError, inst.modelStale)
	}
}

func TestModelInputsOptionToggleAToBToAAdvancesRevision(t *testing.T) {
	h, p, _ := setupModelInputsHarness(t, true, false, "producer.marker", "consumer.marker")
	producerIdx := miInstanceIndex(p, miProducerID)
	consumerIdx := miInstanceIndex(p, miConsumerID)
	slot := core.BuildModelInputSlot{PluginID: miProducerID, BuildSystemID: "source"}
	revs := make([]uint64, 0, 3)
	for _, value := range []string{"false", "true", "false"} {
		runOnApp(t, h, func(a *App) {
			p.build.instances[producerIdx].Options = map[string]json.RawMessage{"offline": json.RawMessage(value)}
			a.notifyModelInputProducerChanged(p, slot)
			revs = append(revs, p.buildModelInputRevision(p.build.instances[consumerIdx]))
		})
	}
	if !(revs[0] < revs[1] && revs[1] < revs[2]) {
		t.Fatalf("revisions did not strictly advance on A->B->A toggle: %v", revs)
	}
}

func TestModelInputsUnrelatedProducerChangeDoesNotRevokeConsumer(t *testing.T) {
	h, p, ctrl := setupModelInputsHarness(t, true, true, "producer.marker", "other.marker", "consumer.marker")
	ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
		if ev.Method == "initialize" {
			return defaultInitializeReply(0), true
		}
		return miCtrlReply{}, false
	})
	consumerIdx := miInstanceIndex(p, miConsumerID)
	postOnApp(t, h, func(a *App) {
		a.loadBuildModelWith(p, consumerIdx, false)
	})
	call := ctrl.nextCall(30 * time.Second)
	var stillLoading bool
	postOnApp(t, h, func(a *App) {
		a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{PluginID: miOtherProducerID, BuildSystemID: "other"})
		stillLoading = p.build.instances[consumerIdx].modelLoading
	})
	if !stillLoading {
		t.Fatal("unrelated producer change revoked in-flight consumer load")
	}
	call.reply <- miCtrlReply{Result: miModelResult("consumer-ok")}
	awaitStateWithin(t, h, 30*time.Second, "consumer model loaded", func() bool {
		return p.build.instances[consumerIdx].modelLoaded
	})
}

func TestModelInputsAlreadyLaunchedRunSurvivesProducerChange(t *testing.T) {
	h, p, ctrl := setupModelInputsHarness(t, true, false, "producer.marker", "consumer.marker", "mi-hold.marker")
	cmdDir := t.TempDir()
	cmdName := "mi-hold-cmd"
	if runtime.GOOS == "windows" {
		cmdName += ".exe"
	}
	copyTestBinary(t, filepath.Join(cmdDir, cmdName))
	t.Setenv("PATH", cmdDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	var (
		mu         sync.Mutex
		prepareErr error
		prepareOK  bool
	)
	ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
		switch ev.Method {
		case "initialize":
			return defaultInitializeReply(0), true
		case "lithe/build/model":
			return miCtrlReply{Result: miModelResult("consumer", map[string]any{"project": ".", "path": ".", "name": "app", "tags": []string{"app"}})}, true
		case "lithe/build/prepareRun":
			_, err := decodeForwardedModelInputs(ev.Params)
			mu.Lock()
			prepareErr = err
			prepareOK = true
			mu.Unlock()
			return miCtrlReply{Result: map[string]any{
				"format":           "litheRunLaunch",
				"version":          0,
				"executable":       map[string]any{"kind": "command", "value": cmdName},
				"arguments":        []string{"-test.run=^TestModelInputHoldProcess$"},
				"workingDirectory": ".",
				"environment":      map[string]string{},
			}}, true
		default:
			return miCtrlReply{}, false
		}
	})
	consumerIdx := miInstanceIndex(p, miConsumerID)
	runOnApp(t, h, func(a *App) {
		p.build.selected = consumerIdx
		a.loadBuildModelWith(p, consumerIdx, false)
	})
	awaitStateWithin(t, h, 30*time.Second, "consumer model loaded", func() bool {
		return p.build.instances[consumerIdx].modelLoaded
	})

	var op *buildOperation
	postOnApp(t, h, func(a *App) {
		targetID := p.build.instances[consumerIdx].Model.Targets[0].ID
		a.runBuildTarget(p, targetID, "app")
		op = p.build.latest()
	})
	t.Cleanup(func() {
		if op != nil {
			postOnApp(t, h, func(a *App) {
				if p.build.owns(op) {
					a.stopOperation(p, op)
				}
			})
		}
	})
	awaitStateWithin(t, h, 30*time.Second, "run process launched", func() bool {
		return op != nil && op.process != nil && op.launchState.Load() == 1
	})
	// Leave the call unanswered so only the test's explicit stop ends the run.
	if call := ctrl.nextCall(30 * time.Second); call.event.Method != "process-ready" {
		t.Fatalf("expected the application to signal readiness, got %q", call.event.Method)
	}
	mu.Lock()
	if !prepareOK || prepareErr != nil {
		mu.Unlock()
		t.Fatalf("lithe/build/prepareRun modelInputs check: ok=%v err=%v", prepareOK, prepareErr)
	}
	mu.Unlock()

	// Mutating the declared producer after launch must not stop the already-launched app.
	var opCancelled, opOwned bool
	postOnApp(t, h, func(a *App) {
		a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{PluginID: miProducerID, BuildSystemID: "source"})
		opCancelled = op.cancelled
		opOwned = p.build.owns(op)
	})
	if opCancelled || !opOwned {
		t.Fatalf("producer change terminated already-launched run: cancelled=%v owned=%v", opCancelled, opOwned)
	}
	postOnApp(t, h, func(a *App) {
		a.stopOperation(p, op)
	})
	awaitStateWithin(t, h, 30*time.Second, "run process stopped", func() bool {
		return !p.build.owns(op)
	})
}

func TestModelInputsInvalidateBuildRevokesAndAdvancesRevision(t *testing.T) {
	h, p, ctrl := setupModelInputsHarness(t, true, false, "producer.marker", "consumer.marker")
	ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
		if ev.Method == "initialize" {
			return defaultInitializeReply(0), true
		}
		return miCtrlReply{}, false
	})
	consumerIdx := miInstanceIndex(p, miConsumerID)
	var beforeRev uint64
	var consumerCopy buildInstance
	postOnApp(t, h, func(a *App) {
		consumerCopy = p.build.instances[consumerIdx]
		beforeRev = p.buildModelInputRevision(consumerCopy)
		a.loadBuildModelWith(p, consumerIdx, false)
	})
	call := ctrl.nextCall(30 * time.Second)
	var afterRev uint64
	postOnApp(t, h, func(a *App) {
		a.invalidateBuild(p)
		afterRev = p.buildModelInputRevision(consumerCopy)
	})
	if afterRev <= beforeRev {
		t.Fatalf("invalidateBuild did not advance revision: before=%d after=%d", beforeRev, afterRev)
	}
	// Release blocked call cleanly so provider exits promptly.
	call.reply <- miCtrlReply{Error: "cancelled", Code: -32800}
	h.settle()
}

func TestModelInputsUnnegotiatedLitheBuildRejected(t *testing.T) {
	h, p, ctrl := setupModelInputsHarness(t, true, false, "producer.marker", "consumer.marker")
	ctrl.setHandler(func(ev miCtrlEvent) (miCtrlReply, bool) {
		if ev.Method == "initialize" {
			return miCtrlReply{Result: map[string]any{"capabilities": map[string]any{"experimental": map[string]any{}}}}, true
		}
		return miCtrlReply{}, false
	})
	consumerIdx := miInstanceIndex(p, miConsumerID)
	runOnApp(t, h, func(a *App) {
		a.loadBuildModelWith(p, consumerIdx, false)
	})
	awaitStateWithin(t, h, 30*time.Second, "unnegotiated litheBuild rejected", func() bool {
		return !p.build.instances[consumerIdx].modelLoading
	})
	inst := p.build.instances[consumerIdx]
	if inst.modelLoaded || inst.modelError == "" {
		t.Fatalf("expected unnegotiated litheBuild session to fail, got loaded=%v err=%q", inst.modelLoaded, inst.modelError)
	}
}

func openEmptyProjectForModelInputTest(t *testing.T, h *harness) *project {
	t.Helper()
	workspace := t.TempDir()
	runOnApp(t, h, func(a *App) {
		a.openProjectWithTrust(workspace, false)
	})
	p := h.app.project
	if p == nil {
		t.Fatal("openProjectWithTrust opened no project")
	}
	awaitStateWithin(t, h, 30*time.Second, "empty project build loaded", func() bool {
		return p.build.loaded
	})
	return p
}

func TestModelInputsStaticProducerWatchRefreshStaysReady(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := openEmptyProjectForModelInputTest(t, h)
	runOnApp(t, h, func(a *App) {
		p.build.instances = []buildInstance{{
			BuildInstance: core.BuildInstance{
				ID:            "static-producer",
				PluginID:      miProducerID,
				BuildSystemID: "source",
				Root:          ".",
				ModelSource:   "static",
				Markers:       []string{"producer.marker"},
			},
			PluginID:    miProducerID,
			System:      pluginservice.BuildSystemDeclaration{ModelSharing: true},
			modelLoaded: true,
		}}
		p.build.syncWatchPaths = map[string]struct{}{"producer.marker": {}}
		a.reloadAffectedBuildModels(p, []string{"producer.marker"}, nil, nil, nil, false)
	})
	inst := p.build.instances[0]
	if inst.modelStale {
		t.Fatal("static modelSharing producer became stale after watch refresh with pendingOptions == nil")
	}
	if got := producerInstanceInputState(inst); got != core.BuildModelInputStateReady {
		t.Fatalf("producerInstanceInputState = %q, want %q", got, core.BuildModelInputStateReady)
	}
}

func TestModelInputsReconcilePreservesModelCancelAndStale(t *testing.T) {
	cancelFn := func() {}
	baseOld := func(id, source, fp string, pending bool) buildInstance {
		inst := buildInstance{
			BuildInstance: core.BuildInstance{
				ID:                id,
				PluginID:          miConsumerID,
				BuildSystemID:     "consumer",
				Root:              ".",
				ModelSource:       source,
				OptionFingerprint: fp,
			},
			PluginID:     miConsumerID,
			modelLoaded:  true,
			modelLoading: true,
			modelCancel:  cancelFn,
			modelStale:   true,
		}
		if pending {
			inst.pendingOptions = &core.BuildInstanceOptionState{OptionFingerprint: "pending"}
		}
		return inst
	}
	prev := []buildInstance{
		baseOld("pending", "provider", "fp1", true),
		baseOld("static", "static", "fp1", false),
		baseOld("provider", "provider", "fp1", false),
	}
	next := []buildInstance{
		{BuildInstance: core.BuildInstance{ID: "pending", PluginID: miConsumerID, BuildSystemID: "consumer", Root: ".", ModelSource: "provider", OptionFingerprint: "fp2"}, PluginID: miConsumerID},
		{BuildInstance: core.BuildInstance{ID: "static", PluginID: miConsumerID, BuildSystemID: "consumer", Root: ".", ModelSource: "static", OptionFingerprint: "fp1"}, PluginID: miConsumerID},
		{BuildInstance: core.BuildInstance{ID: "provider", PluginID: miConsumerID, BuildSystemID: "consumer", Root: ".", ModelSource: "provider", OptionFingerprint: "fp1"}, PluginID: miConsumerID},
	}
	merged, _, _ := reconcileBuildMarkerInstances(prev, next)
	for _, inst := range merged {
		if inst.modelCancel == nil {
			t.Fatalf("reconcileBuildMarkerInstances dropped modelCancel for %s", inst.ID)
		}
		if !inst.modelStale {
			t.Fatalf("reconcileBuildMarkerInstances dropped modelStale for %s", inst.ID)
		}
	}
}

func TestModelInputsReloadPluginBuildModelsNotifiesSharingSlot(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := openEmptyProjectForModelInputTest(t, h)
	slot := core.BuildModelInputSlot{PluginID: miProducerID, BuildSystemID: "source"}
	var boundCtx context.Context
	var release func()
	var beforeRev, afterRev uint64
	runOnApp(t, h, func(a *App) {
		p.build.selected = 1
		p.build.instances = []buildInstance{
			{
				BuildInstance: core.BuildInstance{ID: "prod", PluginID: miProducerID, BuildSystemID: "source", Root: ".", ModelSource: "provider"},
				PluginID:      miProducerID,
				System:        pluginservice.BuildSystemDeclaration{ModelSharing: true},
				modelLoaded:   true,
			},
			{
				BuildInstance: core.BuildInstance{ID: "cons", PluginID: miConsumerID, BuildSystemID: "consumer", Root: ".", ModelSource: "provider"},
				PluginID:      miConsumerID,
				System:        pluginservice.BuildSystemDeclaration{ModelInputs: []core.BuildModelInputSlot{slot}},
				modelLoading:  true,
			},
		}
		capture := p.captureBuildModelInputs(p.build.instances[1])
		var err error
		boundCtx, release, _, err = bindBuildModelInputs(context.Background(), capture)
		if err != nil {
			t.Errorf("bindBuildModelInputs: %v", err)
			return
		}
		beforeRev = p.buildModelInputRevision(p.build.instances[1])
		a.reloadPluginBuildModels(p, miProducerID)
		afterRev = p.buildModelInputRevision(p.build.instances[1])
	})
	if release != nil {
		defer release()
	}
	if boundCtx == nil || boundCtx.Err() == nil {
		t.Fatal("reloadPluginBuildModels did not cancel consumer lease bound to sharing producer")
	}
	if afterRev <= beforeRev {
		t.Fatalf("reloadPluginBuildModels did not advance revision: before=%d after=%d", beforeRev, afterRev)
	}
	if p.build.instances[0].modelLoaded {
		t.Fatal("expected producer model to be unloaded")
	}
}

func TestModelInputsRevokeRunningTestAndPendingTitleAction(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := openEmptyProjectForModelInputTest(t, h)
	slot := core.BuildModelInputSlot{PluginID: miProducerID, BuildSystemID: "source"}
	var cancelCalled, releaseCalled bool
	runOnApp(t, h, func(a *App) {
		p.build.instances = []buildInstance{{
			BuildInstance: core.BuildInstance{ID: "cons", PluginID: miConsumerID, BuildSystemID: "consumer", Root: ".", ModelSource: "provider"},
			PluginID:      miConsumerID,
			System:        pluginservice.BuildSystemDeclaration{ModelInputs: []core.BuildModelInputSlot{slot}},
			modelLoading:  true,
		}}
		p.tests.running = true
		p.tests.stopping = true
		p.tests.instanceID = "cons"
		p.tests.modelInputSlots = []core.BuildModelInputSlot{slot}
		p.tests.operation = &testOperation{}
		p.tests.cancel = func() { cancelCalled = true }
		p.tests.release = func() { releaseCalled = true }
		p.tests.output = newOutputBuffer(10, 1024)
		p.tests.output.open = styledLine{text: "partial"}
		p.runConfigs.pending = titleActionRun
		p.runConfigs.pendingCurrentFile = titleActionDebug
		a.notifyModelInputProducerChanged(p, slot)
	})
	if !cancelCalled || !releaseCalled {
		t.Fatalf("expected cancel=%v and release=%v to both be called", cancelCalled, releaseCalled)
	}
	if p.tests.running || p.tests.stopping || p.tests.operation != nil {
		t.Fatalf("test state not cleared: running=%v stopping=%v op=%v", p.tests.running, p.tests.stopping, p.tests.operation)
	}
	if len(p.tests.output.lines) != 1 || p.tests.output.lines[0].text != "partial" {
		t.Fatalf("expected open test output line to be flushed by seal on revocation, got %+v", p.tests.output.lines)
	}
	if p.tests.verdict.Outcome != "cancelled" || p.tests.status != h.app.text.Tests.Cancelled {
		t.Fatalf("unexpected test verdict/status: verdict=%+v status=%q", p.tests.verdict, p.tests.status)
	}
	if p.runConfigs.pending != titleActionNone || p.runConfigs.pendingCurrentFile != titleActionNone {
		t.Fatalf("pending title actions not cleared: pending=%v pendingCurrentFile=%v", p.runConfigs.pending, p.runConfigs.pendingCurrentFile)
	}
}

func TestModelInputsSavedFileWhileProducerLoadingNotifiesSharingSlot(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := openEmptyProjectForModelInputTest(t, h)
	slot := core.BuildModelInputSlot{PluginID: miProducerID, BuildSystemID: "source"}
	var boundCtx context.Context
	var release func()
	var beforeRev, afterRev uint64
	var consumerCanceled bool
	var bindErr error
	runOnApp(t, h, func(a *App) {
		p.build.instances = []buildInstance{
			{
				BuildInstance: core.BuildInstance{
					ID:            "prod",
					PluginID:      miProducerID,
					BuildSystemID: "source",
					Root:          ".",
					ModelSource:   "provider",
					Markers:       []string{"producer.marker"},
				},
				PluginID:     miProducerID,
				System:       pluginservice.BuildSystemDeclaration{ModelSharing: true},
				modelLoading: true,
			},
			{
				BuildInstance: core.BuildInstance{
					ID:            "cons",
					PluginID:      miConsumerID,
					BuildSystemID: "consumer",
					Root:          ".",
					ModelSource:   "provider",
				},
				PluginID:     miConsumerID,
				System:       pluginservice.BuildSystemDeclaration{ModelInputs: []core.BuildModelInputSlot{slot}},
				modelLoading: true,
				modelCancel:  func() { consumerCanceled = true },
			},
		}
		capture := p.captureBuildModelInputs(p.build.instances[1])
		boundCtx, release, _, bindErr = bindBuildModelInputs(context.Background(), capture)
		if bindErr != nil {
			return
		}
		beforeRev = p.buildModelInputRevision(p.build.instances[1])
		a.reloadBuildForSavedFile(p, filepath.Join(p.root, "producer.marker"))
		afterRev = p.buildModelInputRevision(p.build.instances[1])
	})
	if release != nil {
		defer release()
	}
	if bindErr != nil {
		t.Fatalf("bindBuildModelInputs: %v", bindErr)
	}
	if !p.build.instances[0].modelReloadPending {
		t.Fatal("expected producer modelReloadPending=true after marker save while loading")
	}
	if boundCtx == nil || boundCtx.Err() == nil {
		t.Fatal("expected reloadBuildForSavedFile to cancel consumer lease bound to loading sharing producer")
	}
	if afterRev <= beforeRev {
		t.Fatalf("expected reloadBuildForSavedFile to advance consumer input revision: before=%d after=%d", beforeRev, afterRev)
	}
	if !consumerCanceled || p.build.instances[1].modelLoading || !p.build.instances[1].modelStale {
		t.Fatalf("expected consumer load revoked: canceled=%v loading=%v stale=%v",
			consumerCanceled, p.build.instances[1].modelLoading, p.build.instances[1].modelStale)
	}
}

type miCommandModelSpyKernel struct {
	*testKernel
	gotModelInputs json.RawMessage
	planErr        error
	stopAfterPlan  error
}

func (k *miCommandModelSpyKernel) PlanBuildModel(ctx context.Context, manifest json.RawMessage, buildSystemID string, req core.BuildPlanRequest) (core.BuildPlan, error) {
	k.gotModelInputs = slices.Clone(req.ModelInputs)
	plan, err := k.testKernel.PlanBuildModel(ctx, manifest, buildSystemID, req)
	k.planErr = err
	if err != nil {
		return core.BuildPlan{}, err
	}
	if k.stopAfterPlan != nil {
		return core.BuildPlan{}, k.stopAfterPlan
	}
	return plan, nil
}

func TestModelInputsCommandModelForwardsSnapshot(t *testing.T) {
	cmdManifest := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.command-consumer",
		"displayName": "Command Consumer",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildProviders": 0, "buildSystems": 0, "buildModelInputs": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["languageServer.launch", "process.build"],
		"activationEvents": ["onBuildSystem:cmdcons"],
		"languages": [],
		"buildSystems": [{
			"id": "cmdcons",
			"displayName": "Command Consumer",
			"detection": {"markers": ["cmdcons.marker"]},
			"invocation": {"executables": [{"kind": "command", "command": "fixture-tool"}]},
			"provider": {"launch": {"kind": "packaged", "path": "provider"}, "arguments": [], "executesProjectCode": false, "mayUseNetwork": false},
			"model": {"source": "command", "arguments": [], "output": "stdout", "decoder": "litheBuildModel", "executesProjectCode": false, "mayUseNetwork": false},
			"tasks": [{"id": "build", "displayName": "Build", "group": "build", "scopes": ["workspace"], "source": "provider", "arguments": []}],
			"modelInputs": [{"pluginID": "dev.lithe.test.model-producer", "buildSystemID": "source"}]
		}]
	}`
	installStubFixtureTool(t)
	cmdExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	stopErr := fmt.Errorf("stop after core plan accepted")
	spy := &miCommandModelSpyKernel{testKernel: &testKernel{Client: core.NewClient()}, stopAfterPlan: stopErr}
	storeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(storeDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       spy,
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   t.TempDir(),
		Store:        store.At(storeDir),
		Languages:    []string{"en-US"},
	})
	workspace := t.TempDir()
	p := &project{root: workspace, ctx: context.Background()}
	p.trust.codeAllowed.Store(true)
	p.build.modelInputProducers = map[string]buildModelInputProducer{
		miProducerID: {
			pluginID:       miProducerID,
			version:        "1.0.0",
			manifest:       json.RawMessage(miProducerManifest),
			sharingSystems: map[string]bool{"source": true},
		},
	}
	consumerInst := buildInstance{
		BuildInstance:    core.BuildInstance{ID: "cmdcons", PluginID: "dev.lithe.test.command-consumer", BuildSystemID: "cmdcons", Root: ".", ModelSource: "command"},
		PluginID:         "dev.lithe.test.command-consumer",
		Version:          "1.0.0",
		Manifest:         json.RawMessage(cmdManifest),
		PackageDirectory: t.TempDir(),
		System: pluginservice.BuildSystemDeclaration{
			ModelInputs: []core.BuildModelInputSlot{{PluginID: miProducerID, BuildSystemID: "source"}},
		},
	}
	p.build.instances = []buildInstance{consumerInst}
	capture := p.captureBuildModelInputs(consumerInst)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = h.app.commandModelWithInputs(ctx, p, consumerInst, spy, nil, h.app.text.Build, capture, buildExecution{Executable: cmdExe})
	if len(spy.gotModelInputs) == 0 {
		t.Fatalf("commandModelWithInputs did not forward modelInputs to PlanBuildModel (err=%v)", err)
	}
	if spy.planErr != nil {
		t.Fatalf("Core rejected PlanBuildModel for command model with modelInputs: %v", spy.planErr)
	}
	if _, decErr := core.DecodeBuildModelInputsSnapshot(spy.gotModelInputs); decErr != nil {
		t.Fatalf("invalid forwarded modelInputs snapshot: %v", decErr)
	}
}
