package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type runInTerminalReply struct {
	success bool
	message string
	body    struct {
		ProcessID      *int64 `json:"processId"`
		ShellProcessID *int64 `json:"shellProcessId"`
	}
}

type runInTerminalAdapter struct {
	listener net.Listener
	mu       sync.Mutex
	conns    []net.Conn
	writeMu  sync.Mutex
	seq      int
	wg       sync.WaitGroup

	supportsRunInTerminal bool
	sawInit               chan struct{}
	initOnce              sync.Once
	replies               chan runInTerminalReply
	ready                 chan struct{}
	readyOnce             sync.Once
	conn                  net.Conn
}

func newRunInTerminalAdapter(t *testing.T) *runInTerminalAdapter {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := &runInTerminalAdapter{
		listener: listener,
		sawInit:  make(chan struct{}),
		ready:    make(chan struct{}),
		replies:  make(chan runInTerminalReply, 8),
	}
	t.Cleanup(func() {
		_ = listener.Close()
		a.mu.Lock()
		for _, conn := range a.conns {
			_ = conn.Close()
		}
		a.mu.Unlock()
		a.wg.Wait()
	})
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			a.mu.Lock()
			a.conns = append(a.conns, conn)
			a.conn = conn
			a.mu.Unlock()
			a.wg.Add(1)
			go func() {
				defer a.wg.Done()
				defer conn.Close()
				a.serve(conn)
			}()
		}
	}()
	return a
}

func (a *runInTerminalAdapter) port() int { return a.listener.Addr().(*net.TCPAddr).Port }

func (a *runInTerminalAdapter) writeFrame(conn net.Conn, msg map[string]any) error {
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	a.seq++
	msg["seq"] = a.seq
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(conn, "Content-Length: %d\r\n\r\n%s", len(body), body)
	return err
}

func (a *runInTerminalAdapter) sendRequest(t *testing.T, arguments map[string]any) {
	t.Helper()
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()
	if conn == nil {
		t.Fatal("adapter connection is not open")
	}
	if err := a.writeFrame(conn, map[string]any{
		"type":      "request",
		"command":   "runInTerminal",
		"arguments": arguments,
	}); err != nil {
		t.Fatalf("send runInTerminal request: %v", err)
	}
}

func (a *runInTerminalAdapter) awaitReply(t *testing.T, h *harness) runInTerminalReply {
	t.Helper()
	var reply runInTerminalReply
	awaitStateWithin(t, h, 15*time.Second, "runInTerminal DAP response", func() bool {
		select {
		case reply = <-a.replies:
			return true
		default:
			return false
		}
	})
	return reply
}

func (a *runInTerminalAdapter) serve(conn net.Conn) {
	reader := bufio.NewReader(conn)
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if key, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(key, "Content-Length") {
				length, err = strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					return
				}
			}
		}
		if length < 0 || length > 1<<20 {
			return
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			return
		}
		var msg struct {
			Seq     int             `json:"seq"`
			Type    string          `json:"type"`
			Command string          `json:"command"`
			Success bool            `json:"success"`
			Message string          `json:"message"`
			Args    json.RawMessage `json:"arguments"`
			Body    json.RawMessage `json:"body"`
		}
		if err := json.Unmarshal(body, &msg); err != nil {
			return
		}
		if msg.Type == "response" && msg.Command == "runInTerminal" {
			var reply runInTerminalReply
			reply.success = msg.Success
			reply.message = msg.Message
			_ = json.Unmarshal(msg.Body, &reply.body)
			a.replies <- reply
			continue
		}
		if msg.Type != "request" {
			continue
		}
		respond := func(body any) {
			_ = a.writeFrame(conn, map[string]any{
				"type":        "response",
				"request_seq": msg.Seq,
				"success":     true,
				"command":     msg.Command,
				"body":        body,
			})
		}
		switch msg.Command {
		case "initialize":
			var args struct {
				SupportsRunInTerminalRequest bool `json:"supportsRunInTerminalRequest"`
			}
			_ = json.Unmarshal(msg.Args, &args)
			a.mu.Lock()
			a.supportsRunInTerminal = args.SupportsRunInTerminalRequest
			a.mu.Unlock()
			a.initOnce.Do(func() { close(a.sawInit) })
			respond(map[string]any{"supportsConfigurationDoneRequest": true})
			_ = a.writeFrame(conn, map[string]any{"type": "event", "event": "initialized", "body": map[string]any{}})
		case "launch":
			respond(map[string]any{})
			_ = a.writeFrame(conn, map[string]any{"type": "event", "event": "stopped", "body": map[string]any{"reason": "entry", "threadId": 1}})
			a.readyOnce.Do(func() { close(a.ready) })
		case "stackTrace":
			respond(map[string]any{"stackFrames": []any{}})
		case "threads":
			respond(map[string]any{"threads": []any{map[string]any{"id": 1, "name": "main"}}})
		case "disconnect":
			respond(map[string]any{})
			return
		default:
			respond(map[string]any{})
		}
	}
}

func startRunInTerminalSession(t *testing.T, adapter *runInTerminalAdapter) (*harness, *project, *treeRecordingLog, string) {
	t.Helper()
	h := debugPluginHarness(t, "dev.lithe.test.debug-hosted", debugHostedManifest, false)
	root, _ := fixtureWorkspace(t)
	h.app.debugHostedPort = func(context.Context, *project, debugAdapter) (int, error) { return adapter.port(), nil }
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	p := openHostedPanel(t, h, root)
	h.clickNamed(h.app.text.Debug.Start)
	awaitStateWithin(t, h, 20*time.Second, "paused runInTerminal test session", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("debug start failed: %s", p.debug.failure)
		}
		select {
		case <-adapter.ready:
			return p.debug.state == "paused"
		default:
			return false
		}
	})
	adapter.mu.Lock()
	supported := adapter.supportsRunInTerminal
	adapter.mu.Unlock()
	if !supported {
		t.Fatal("adapter did not receive supportsRunInTerminalRequest=true in initialize")
	}
	return h, p, logger, root
}

// TestDebugRunInTerminalTargetHelper is invoked as a subprocess inside the
// integrated terminal by TestDebugRunInTerminalDirectLaunch.
func TestDebugRunInTerminalTargetHelper(t *testing.T) {
	outPath := os.Getenv("LITHE_RIT_OUT")
	if outPath == "" {
		t.Skip("helper process only")
	}
	cwd, err := os.Getwd()
	if err != nil {
		os.Exit(2)
	}
	_, unsetPresent := os.LookupEnv("LITHE_RIT_UNSET")
	_, cliColorPresent := os.LookupEnv("CLICOLOR")
	payload := map[string]any{
		"pid":             os.Getpid(),
		"cwd":             cwd,
		"added":           os.Getenv("LITHE_RIT_ADDED"),
		"unsetPresent":    unsetPresent,
		"clicolorPresent": cliColorPresent,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		os.Exit(3)
	}
	if err := os.WriteFile(outPath, data, 0o600); err != nil {
		os.Exit(4)
	}
	fmt.Println("LITHE_RIT_OUTPUT_OK")
	os.Exit(0)
}

func TestDebugRunInTerminalDirectLaunch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY helper verification runs on Unix; Windows path resolution is unit-tested")
	}
	t.Setenv("LITHE_RIT_UNSET", "should-be-removed")
	adapter := newRunInTerminalAdapter(t)
	h, p, _, root := startRunInTerminalSession(t, adapter)
	subDir := filepath.Join(root, "sub")
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(root, "helper-result.json")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	initialCount := len(p.terms.list)

	adapter.sendRequest(t, map[string]any{
		"kind":  "integrated",
		"title": "Debug Helper",
		"cwd":   "sub",
		"args":  []string{exe, "-test.run=^TestDebugRunInTerminalTargetHelper$"},
		"env": map[string]any{
			"LITHE_RIT_ADDED": "yes",
			"LITHE_RIT_OUT":   outPath,
			"LITHE_RIT_UNSET": nil,
			"CLICOLOR":        nil,
		},
		"argsCanBeInterpretedByShell": false,
	})

	reply := adapter.awaitReply(t, h)
	if !reply.success {
		t.Fatalf("runInTerminal failed: %q", reply.message)
	}
	if reply.body.ProcessID == nil || *reply.body.ProcessID <= 0 {
		t.Fatalf("processId = %v, want > 0", reply.body.ProcessID)
	}
	if reply.body.ShellProcessID != nil {
		t.Fatalf("shellProcessId = %v, want nil for direct launch", reply.body.ShellProcessID)
	}

	var helper struct {
		PID             int    `json:"pid"`
		Cwd             string `json:"cwd"`
		Added           string `json:"added"`
		UnsetPresent    bool   `json:"unsetPresent"`
		CLIColorPresent bool   `json:"clicolorPresent"`
	}
	awaitStateWithin(t, h, 15*time.Second, "helper output file", func() bool {
		data, err := os.ReadFile(outPath)
		if err != nil {
			return false
		}
		return json.Unmarshal(data, &helper) == nil
	})
	if int64(helper.PID) != *reply.body.ProcessID {
		t.Fatalf("helper pid = %d, response processId = %d", helper.PID, *reply.body.ProcessID)
	}
	wantSub, err := filepath.EvalSymlinks(subDir)
	if err != nil {
		wantSub = subDir
	}
	gotSub, err := filepath.EvalSymlinks(helper.Cwd)
	if err != nil {
		gotSub = helper.Cwd
	}
	if gotSub != wantSub {
		t.Fatalf("helper cwd = %q, want %q", gotSub, wantSub)
	}
	if helper.Added != "yes" || helper.UnsetPresent || helper.CLIColorPresent {
		t.Fatalf("helper env mismatch: %+v", helper)
	}
	if len(p.terms.list) != initialCount+1 {
		t.Fatalf("terminal count = %d, want %d", len(p.terms.list), initialCount+1)
	}
	termTab := p.terms.list[len(p.terms.list)-1]
	if h.app.terminalTitle(termTab) != "Debug Helper" {
		t.Fatalf("terminal title = %q, want Debug Helper", h.app.terminalTitle(termTab))
	}
	if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		t.Fatal("Terminal tool window was not opened")
	}
	awaitStateWithin(t, h, 10*time.Second, "helper output in terminal view", func() bool {
		return strings.Contains(termTab.view.RetainedText(1<<20), "LITHE_RIT_OUTPUT_OK")
	})
	awaitStateWithin(t, h, 10*time.Second, "helper process exited in terminal view", func() bool {
		return strings.Contains(termTab.view.RetainedText(1<<20), h.app.text.Terminal.SessionEnded)
	})
	if strings.Contains(termTab.view.RetainedText(1<<20), h.app.text.Terminal.RestartHint) || termTab.view.Ended() {
		t.Fatalf("managed debug terminal unexpectedly offered restart: %q", termTab.view.RetainedText(1<<20))
	}
	// Managed debug terminals must not restart on Enter once exited.
	if err := os.Remove(outPath); err != nil {
		t.Fatal(err)
	}
	h.app.focusTerminal(termTab.id)
	h.settle()
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !strings.Contains(termTab.view.RetainedText(1<<20), "LITHE_RIT_OUTPUT_OK") {
		t.Fatal("terminal output cleared unexpectedly")
	}
	if _, err := os.Stat(outPath); err == nil {
		t.Fatal("helper unexpectedly restarted on Enter")
	}
}

func TestDebugRunInTerminalShellLaunch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell test runs on Unix; Windows shell selection is unit-tested")
	}
	adapter := newRunInTerminalAdapter(t)
	h, _, _, root := startRunInTerminalSession(t, adapter)
	outPath := filepath.Join(root, "shell-out.txt")

	adapter.sendRequest(t, map[string]any{
		"kind": "integrated",
		"cwd":  root,
		"args": []string{fmt.Sprintf("printf '%%s' \"$LITHE_SHELL_CHECK\" > '%s'", outPath)},
		"env": map[string]any{
			"LITHE_SHELL_CHECK": "expanded-ok",
		},
		"argsCanBeInterpretedByShell": true,
	})

	reply := adapter.awaitReply(t, h)
	if !reply.success {
		t.Fatalf("shell runInTerminal failed: %q", reply.message)
	}
	if reply.body.ShellProcessID == nil || *reply.body.ShellProcessID <= 0 {
		t.Fatalf("shellProcessId = %v, want > 0", reply.body.ShellProcessID)
	}
	if reply.body.ProcessID != nil {
		t.Fatalf("processId = %v, want nil for shell launch", reply.body.ProcessID)
	}
	awaitStateWithin(t, h, 10*time.Second, "shell redirected output", func() bool {
		data, err := os.ReadFile(outPath)
		return err == nil && string(data) == "expanded-ok"
	})
}

func TestDebugRunInTerminalRefusesExternalAndLogsFailure(t *testing.T) {
	adapter := newRunInTerminalAdapter(t)
	h, p, logger, root := startRunInTerminalSession(t, adapter)
	initialCount := len(p.terms.list)

	adapter.sendRequest(t, map[string]any{
		"kind": "external",
		"cwd":  root,
		"args": []string{"/bin/echo", "nope"},
	})
	reply := adapter.awaitReply(t, h)
	want := i18n.Shared(h.app.language(), "desktop.debug.runInTerminalExternalUnsupported")
	if reply.success || reply.message != want {
		t.Fatalf("external reply = %+v, want success=false message=%q", reply, want)
	}
	if len(p.terms.list) != initialCount {
		t.Fatalf("external request opened a terminal tab (%d -> %d)", initialCount, len(p.terms.list))
	}
	if !hasBackgroundOpLog(logger, "debug_run_in_terminal") {
		t.Fatal("expected backgroundFailed(debug_run_in_terminal) for external request")
	}
}

func TestDebugRunInTerminalSpawnFailureRepliesAndLogs(t *testing.T) {
	adapter := newRunInTerminalAdapter(t)
	h, _, logger, root := startRunInTerminalSession(t, adapter)
	missing := filepath.Join(root, "does-not-exist-executable")

	adapter.sendRequest(t, map[string]any{
		"kind": "integrated",
		"cwd":  root,
		"args": []string{missing},
	})
	reply := adapter.awaitReply(t, h)
	want := i18n.Shared(h.app.language(), "desktop.debug.runInTerminalStartFailed")
	if reply.success || reply.message != want {
		t.Fatalf("spawn failure reply = %+v, want success=false message=%q", reply, want)
	}
	awaitStateWithin(t, h, 5*time.Second, "terminal.session.start_failed log", func() bool {
		logger.mu.Lock()
		defer logger.mu.Unlock()
		for _, rec := range logger.events {
			if rec.Event == "terminal.session.start_failed" {
				return true
			}
		}
		return false
	})
}

type captureRunInTerminalKernel struct {
	Kernel
	replies chan core.DebugRunInTerminalResponse
}

func (k *captureRunInTerminalKernel) DebugRunInTerminalResponse(_ context.Context, response core.DebugRunInTerminalResponse) (core.DebugUpdate, error) {
	k.replies <- response
	return core.DebugUpdate{SessionID: response.SessionID, State: "running"}, nil
}

func TestDebugRunInTerminalStopClearsLaunchingTerminalAndRemoteRefuses(t *testing.T) {
	adapter := newRunInTerminalAdapter(t)
	h, p, logger, root := startRunInTerminalSession(t, adapter)
	session := p.debug.activeSession()

	// Create a terminal tab registered as launching on session and verify Stop closes it.
	var termID int
	h.app.post(func(a *App) {
		tView := a.newTerminalWith(p, terminalOptions{
			shell:        "/bin/sh",
			args:         []string{"-c", "sleep 30"},
			dir:          root,
			title:        "Pending Debug",
			activate:     true,
			localOnly:    true,
			runImmediate: false,
			exited:       func(*int) {},
			started:      func(int, error) {},
		})
		if tView == nil {
			return
		}
		termID = tView.id
		session.launchingTerminals = map[int]struct{}{termID: {}}
		a.stopDebugByUser(p)
	})
	awaitStateWithin(t, h, 15*time.Second, "session stop closes launching terminal", func() bool {
		if p.debug.activeSession() != nil || termID == 0 || p.terms.find(termID) != nil || len(session.launchingTerminals) != 0 {
			return false
		}
		if session.cleanupDone == nil {
			return false
		}
		select {
		case <-session.cleanupDone:
			return true
		default:
			return false
		}
	})

	// Verify remote workspace refusal path cleanly rejects without opening a terminal.
	capture := &captureRunInTerminalKernel{
		replies: make(chan core.DebugRunInTerminalResponse, 1),
	}
	var baseKernel Kernel
	restored := false
	restore := func() {
		if restored {
			return
		}
		restored = true
		h.app.post(func(a *App) {
			p.remote = nil
			p.debug.sessions = nil
			if baseKernel != nil {
				a.kernel = baseKernel
			}
		})
		_ = h.driver.Pump()
	}
	t.Cleanup(restore)

	initialCount := len(p.terms.list)
	remoteCtx, remoteCancel := context.WithCancel(t.Context())
	defer remoteCancel()
	startupDone := make(chan struct{})
	close(startupDone)
	exitObserved := make(chan struct{})
	close(exitObserved)
	h.app.post(func(a *App) {
		baseKernel = a.kernel
		capture.Kernel = baseKernel
		a.kernel = capture
		remoteSession := &debugSession{
			id:           "remote-check",
			project:      p,
			ctx:          remoteCtx,
			cancel:       remoteCancel,
			startupDone:  startupDone,
			exitObserved: exitObserved,
			generation:   p.debug.generation,
		}
		p.debug.sessions = append(p.debug.sessions, remoteSession)
		p.remote = &remoteProject{
			binding: core.NewRemoteWorkspace(root, "/srv/repo", nil),
			name:    "remote-test",
		}
		a.handleRunInTerminal(p, remoteSession, core.DebugEvent{
			Type:      "runInTerminalRequested",
			RequestID: "req-remote",
			RunInTerminal: &core.DebugRunInTerminalRequest{
				Kind: core.DebugRunInTerminalIntegrated,
				Cwd:  root,
				Args: []string{"/bin/echo", "nope"},
			},
		})
	})
	var reply core.DebugRunInTerminalResponse
	awaitStateWithin(t, h, 10*time.Second, "remote workspace refusal reply", func() bool {
		select {
		case reply = <-capture.replies:
			return true
		default:
			return false
		}
	})
	want := i18n.Shared(h.app.language(), "desktop.debug.runInTerminalUnavailable")
	if reply.Success || reply.RequestID != "req-remote" || reply.Message != want {
		t.Fatalf("remote reply = %+v, want success=false requestId=req-remote message=%q", reply, want)
	}
	if !hasBackgroundOpLog(logger, "debug_run_in_terminal") {
		t.Fatal("expected backgroundFailed(debug_run_in_terminal) for remote workspace")
	}
	if len(p.terms.list) != initialCount {
		t.Fatalf("remote handleRunInTerminal opened a terminal tab (%d -> %d)", initialCount, len(p.terms.list))
	}
	restore()
	h.settle()
}

func TestDebugRunInTerminalHelpers(t *testing.T) {
	// Direct launch keeps zero-arg slice non-nil so localshell never adds -l.
	prog, args, raw, usesShell := runInTerminalCommand("darwin", core.DebugRunInTerminalRequest{
		Args: []string{"/usr/bin/env"},
	}, nil, "")
	if prog != "/usr/bin/env" || args == nil || len(args) != 0 || raw != "" || usesShell {
		t.Fatalf("direct zero-arg = (%q, %#v, %q, %v)", prog, args, raw, usesShell)
	}

	// Unix shell-interpreted command uses /bin/sh -c.
	prog, args, raw, usesShell = runInTerminalCommand("linux", core.DebugRunInTerminalRequest{
		Args:                        []string{"echo", "hello"},
		ArgsCanBeInterpretedByShell: true,
	}, nil, "")
	if prog != "/bin/sh" || !reflect.DeepEqual(args, []string{"-c", "echo hello"}) || raw != "" || !usesShell {
		t.Fatalf("unix shell = (%q, %#v, %q, %v)", prog, args, raw, usesShell)
	}

	// Windows prefers pwsh.exe, then powershell.exe, then COMSPEC/cmd.exe with raw command line.
	prog, args, raw, usesShell = runInTerminalCommand("windows", core.DebugRunInTerminalRequest{
		Args:                        []string{"Write-Host", "ok"},
		ArgsCanBeInterpretedByShell: true,
	}, func(name string) (string, error) {
		if name == "pwsh.exe" {
			return `C:\pwsh\pwsh.exe`, nil
		}
		return "", errors.New("missing")
	}, `C:\Windows\System32\cmd.exe`)
	if prog != `C:\pwsh\pwsh.exe` || !reflect.DeepEqual(args, []string{"-NoLogo", "-NoProfile", "-Command", "Write-Host ok"}) || raw != "" || !usesShell {
		t.Fatalf("windows pwsh = (%q, %#v, %q, %v)", prog, args, raw, usesShell)
	}
	prog, args, raw, usesShell = runInTerminalCommand("windows", core.DebugRunInTerminalRequest{
		Args:                        []string{`"C:\Program Files\App\app.exe"`, `"a b"`},
		ArgsCanBeInterpretedByShell: true,
	}, func(string) (string, error) {
		return "", errors.New("missing")
	}, `C:\My Tools\cmd.exe`)
	wantRaw := `"C:\My Tools\cmd.exe" /d /c ""C:\Program Files\App\app.exe" "a b""`
	if prog != `C:\My Tools\cmd.exe` || args == nil || len(args) != 0 || raw != wantRaw || !usesShell {
		t.Fatalf("windows comspec = (%q, %#v, %q, %v), want raw %q", prog, args, raw, usesShell, wantRaw)
	}
	prog, args, raw, usesShell = runInTerminalCommand("windows", core.DebugRunInTerminalRequest{
		Args:                        []string{"echo", "ok"},
		ArgsCanBeInterpretedByShell: true,
	}, nil, "")
	if prog != "cmd.exe" || args == nil || len(args) != 0 || raw != `cmd.exe /d /c "echo ok"` || !usesShell {
		t.Fatalf("windows cmd default = (%q, %#v, %q, %v)", prog, args, raw, usesShell)
	}

	// filterUnsetEnv honors exact match on Unix and case-insensitivity on Windows.
	base := []string{"CLICOLOR=1", "Path=/bin", "KEEP=ok"}
	if got := filterUnsetEnv(base, []string{"clicolor", "PATH"}, false); !reflect.DeepEqual(got, base) {
		t.Fatalf("unix filterUnsetEnv = %#v, want %#v", got, base)
	}
	if got := filterUnsetEnv(base, []string{"clicolor", "PATH"}, true); !reflect.DeepEqual(got, []string{"KEEP=ok"}) {
		t.Fatalf("windows filterUnsetEnv = %#v, want [KEEP=ok]", got)
	}

	// resolveRunInTerminalDir handles empty, relative, and absolute cwd.
	if got := resolveRunInTerminalDir("/repo", ""); got != "/repo" {
		t.Fatalf("empty cwd = %q", got)
	}
	if got := resolveRunInTerminalDir("/repo", "sub/dir"); got != filepath.Join("/repo", "sub/dir") {
		t.Fatalf("relative cwd = %q", got)
	}
	abs := filepath.Join(t.TempDir(), "abs")
	if got := resolveRunInTerminalDir("/repo", abs); got != abs {
		t.Fatalf("abs cwd = %q, want %q", got, abs)
	}
}
