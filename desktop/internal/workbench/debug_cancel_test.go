package workbench

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type heldDAPRequest struct {
	seq       int64
	command   string
	arguments json.RawMessage
}

type cancelTestAdapter struct {
	listener net.Listener
	mu       sync.Mutex
	conns    []net.Conn
	writeMu  sync.Mutex
	seq      int

	holdCommand  map[string]bool
	holdFrameRef map[int64]bool
	heldList     []heldDAPRequest
	cancelList   []int64
	wg           sync.WaitGroup
	replyFn      map[int64]func(map[string]any)
}

func newCancelTestAdapter(t *testing.T, holdCommands ...string) *cancelTestAdapter {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hold := make(map[string]bool, len(holdCommands))
	for _, cmd := range holdCommands {
		hold[cmd] = true
	}
	a := &cancelTestAdapter{
		listener:     listener,
		holdCommand:  hold,
		holdFrameRef: make(map[int64]bool),
		replyFn:      make(map[int64]func(map[string]any)),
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

func (a *cancelTestAdapter) port() int { return a.listener.Addr().(*net.TCPAddr).Port }

func (a *cancelTestAdapter) releaseHeld(t *testing.T, req heldDAPRequest, body map[string]any) {
	t.Helper()
	a.mu.Lock()
	fn := a.replyFn[req.seq]
	delete(a.replyFn, req.seq)
	a.mu.Unlock()
	if fn == nil {
		t.Fatalf("no held reply registered for seq %d (%s)", req.seq, req.command)
	}
	fn(body)
}

func (a *cancelTestAdapter) awaitHeld(t *testing.T, h *harness, command string) heldDAPRequest {
	t.Helper()
	var found heldDAPRequest
	awaitStateWithin(t, h, 10*time.Second, fmt.Sprintf("adapter receives held %q request", command), func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for i, req := range a.heldList {
			if req.command == command {
				found = req
				a.heldList = append(a.heldList[:i], a.heldList[i+1:]...)
				return true
			}
		}
		return false
	})
	return found
}

func (a *cancelTestAdapter) awaitCancel(t *testing.T, h *harness, wantSeq int64) {
	t.Helper()
	awaitStateWithin(t, h, 10*time.Second, fmt.Sprintf("DAP cancel requestId=%d", wantSeq), func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, got := range a.cancelList {
			if got == wantSeq {
				return true
			}
		}
		return false
	})
}

func (a *cancelTestAdapter) serve(conn net.Conn) {
	reader := bufio.NewReader(conn)
	write := func(msg map[string]any) {
		a.writeMu.Lock()
		defer a.writeMu.Unlock()
		a.seq++
		msg["seq"] = a.seq
		body, err := json.Marshal(msg)
		if err != nil {
			panic(err)
		}
		_, _ = fmt.Fprintf(conn, "Content-Length: %d\r\n\r\n%s", len(body), body)
	}
	event := func(name string, body any) {
		write(map[string]any{"type": "event", "event": name, "body": body})
	}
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
		raw := make([]byte, length)
		if _, err := io.ReadFull(reader, raw); err != nil {
			return
		}
		var req struct {
			Seq       int64           `json:"seq"`
			Type      string          `json:"type"`
			Command   string          `json:"command"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(raw, &req); err != nil || req.Type != "request" {
			continue
		}
		respond := func(body any) {
			write(map[string]any{"type": "response", "request_seq": req.Seq, "success": true, "command": req.Command, "body": body})
		}
		a.mu.Lock()
		shouldHold := a.holdCommand[req.Command]
		if !shouldHold && req.Command == "scopes" {
			var args struct {
				FrameID int64 `json:"frameId"`
			}
			if json.Unmarshal(req.Arguments, &args) == nil && a.holdFrameRef[args.FrameID] {
				shouldHold = true
			}
		}
		if shouldHold {
			captured := req
			a.replyFn[captured.Seq] = func(body map[string]any) {
				write(map[string]any{"type": "response", "request_seq": captured.Seq, "success": true, "command": captured.Command, "body": body})
			}
			a.heldList = append(a.heldList, heldDAPRequest{seq: captured.Seq, command: captured.Command, arguments: captured.Arguments})
			a.mu.Unlock()
			continue
		}
		a.mu.Unlock()

		switch req.Command {
		case "initialize":
			respond(map[string]any{
				"supportsConfigurationDoneRequest": true,
				"supportsCancelRequest":            true,
				"supportsExceptionInfoRequest":     true,
				"supportsDisassembleRequest":       true,
				"supportsSetVariable":              true,
			})
		case "launch":
			respond(map[string]any{})
			event("initialized", map[string]any{})
		case "configurationDone":
			respond(map[string]any{})
			event("stopped", map[string]any{"reason": "entry", "threadId": 1, "allThreadsContinued": true})
		case "threads":
			respond(map[string]any{"threads": []any{map[string]any{"id": 1, "name": "main"}}})
		case "stackTrace":
			respond(map[string]any{
				"stackFrames": []any{
					map[string]any{"id": 1, "name": "main", "line": 1, "column": 1, "instructionPointerReference": "0x1000"},
					map[string]any{"id": 2, "name": "helper", "line": 2, "column": 1, "instructionPointerReference": "0x2000"},
				},
				"totalFrames": 2,
			})
		case "scopes":
			var args struct {
				FrameID int64 `json:"frameId"`
			}
			_ = json.Unmarshal(req.Arguments, &args)
			respond(map[string]any{
				"scopes": []any{
					map[string]any{"name": fmt.Sprintf("Locals-%d", args.FrameID), "variablesReference": 10 + args.FrameID, "expensive": false},
				},
			})
		case "variables":
			var args struct {
				VariablesReference int64 `json:"variablesReference"`
			}
			_ = json.Unmarshal(req.Arguments, &args)
			respond(map[string]any{
				"variables": []any{
					map[string]any{"name": "frameRef", "value": strconv.FormatInt(args.VariablesReference, 10), "variablesReference": 0},
				},
			})
		case "cancel":
			var args struct {
				RequestID int64 `json:"requestId"`
			}
			_ = json.Unmarshal(req.Arguments, &args)
			a.mu.Lock()
			a.cancelList = append(a.cancelList, args.RequestID)
			a.mu.Unlock()
			respond(map[string]any{})
		case "disconnect":
			respond(map[string]any{})
			return
		default:
			respond(map[string]any{})
		}
	}
}

type fakeOpTimer struct {
	mu      sync.Mutex
	fire    func()
	stopped bool
	stops   int
}

func (t *fakeOpTimer) stop() {
	t.mu.Lock()
	t.stopped = true
	t.stops++
	t.mu.Unlock()
}

func (t *fakeOpTimer) trigger() {
	t.mu.Lock()
	fn := t.fire
	t.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (t *fakeOpTimer) stopCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stops
}

type fakeOpWatch struct {
	mu     sync.Mutex
	timers map[string]*fakeOpTimer
}

func newFakeOpWatch() *fakeOpWatch {
	return &fakeOpWatch{
		timers: make(map[string]*fakeOpTimer),
	}
}

func (w *fakeOpWatch) watch(operationID string, _ time.Duration, onTimeout func()) func() {
	timer := &fakeOpTimer{fire: onTimeout}
	w.mu.Lock()
	w.timers[operationID] = timer
	w.mu.Unlock()
	return timer.stop
}

func (w *fakeOpWatch) snapshot() map[string]bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	seen := make(map[string]bool, len(w.timers))
	for id := range w.timers {
		seen[id] = true
	}
	return seen
}

func (w *fakeOpWatch) hasOp(substr string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k := range w.timers {
		if strings.Contains(k, substr) {
			return true
		}
	}
	return false
}

func (w *fakeOpWatch) awaitOp(t *testing.T, h *harness, substr string) (string, *fakeOpTimer) {
	return w.awaitNewOp(t, h, nil, substr)
}

func (w *fakeOpWatch) awaitNewOp(t *testing.T, h *harness, seen map[string]bool, substr string) (string, *fakeOpTimer) {
	t.Helper()
	var id string
	var timer *fakeOpTimer
	awaitStateWithin(t, h, 10*time.Second, fmt.Sprintf("debug operation timer containing %q", substr), func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		for k, tm := range w.timers {
			if seen[k] {
				continue
			}
			if strings.Contains(k, substr) {
				id, timer = k, tm
				return true
			}
		}
		return false
	})
	return id, timer
}

func (w *fakeOpWatch) allStopCounts() (total, stopped int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, timer := range w.timers {
		total++
		if timer.stops > 0 {
			stopped++
		}
	}
	return total, stopped
}

func startCancelHostedSession(t *testing.T, adapter *cancelTestAdapter, watch *fakeOpWatch) (*harness, *project, *treeRecordingLog) {
	return startCancelHostedSessionWithKernel(t, adapter, watch, nil)
}

func startCancelHostedSessionWithKernel(t *testing.T, adapter *cancelTestAdapter, watch *fakeOpWatch, wrap func(Kernel) Kernel) (*harness, *project, *treeRecordingLog) {
	t.Helper()
	h := debugPluginHarness(t, "dev.lithe.test.debug-hosted", debugHostedManifest, false)
	if wrap != nil {
		h.app.kernel = wrap(h.app.kernel)
	}
	root, _ := fixtureWorkspace(t)
	h.app.debugHostedPort = func(context.Context, *project, debugAdapter) (int, error) { return adapter.port(), nil }
	if watch != nil {
		h.app.debugOperationWatch = watch.watch
	}
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	p := openHostedPanel(t, h, root)
	h.clickNamed(h.app.text.Debug.Start)
	awaitStateWithin(t, h, 20*time.Second, "paused cancel test session", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("debug start failed: %s", p.debug.failure)
		}
		return p.debug.state == "paused" && len(p.debug.frames) == 2
	})
	t.Cleanup(func() {
		releaseLaunchedDebug(h, p)
	})
	return h, p, logger
}

func hasBackgroundOpLog(logger *treeRecordingLog, operation string) bool {
	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, ev := range logger.events {
		if ev.Event == backgroundFailedEvent && ev.Level == core.LevelWarn && ev.Fields["operation"] == operation {
			return true
		}
	}
	return false
}

func TestDebugCancelOperationTimeoutCancelsAndIgnoresLateReply(t *testing.T) {
	adapter := newCancelTestAdapter(t, "exceptionInfo", "disassemble", "evaluate")
	watch := newFakeOpWatch()
	h, p, logger := startCancelHostedSession(t, adapter, watch)

	// 1. Timeout on exceptionInfo: sends DAP cancel, resets exceptionLoading, ignores late reply.
	h.app.post(func(a *App) { a.requestExceptionInfo(p) })
	excReq := adapter.awaitHeld(t, h, "exceptionInfo")
	_, excTimer := watch.awaitOp(t, h, "exceptionInfo")
	excTimer.trigger()

	adapter.awaitCancel(t, h, excReq.seq)
	awaitStateWithin(t, h, 10*time.Second, "exceptionInfo timeout resets loading", func() bool {
		return !p.debug.exceptionLoading && p.debug.vars.failure != ""
	})
	if hasBackgroundOpLog(logger, "debug_operation_timeout") {
		t.Fatal("unexpected duplicate host backgroundFailed(debug_operation_timeout); Core already logs debug.operation.failed")
	}
	adapter.releaseHeld(t, excReq, map[string]any{"exceptionId": "LateError", "description": "should be ignored", "breakMode": "always"})
	h.settle()
	if p.debug.exception != nil {
		t.Fatalf("late exceptionInfo reply overwrote state: %+v", p.debug.exception)
	}

	// 2. Timeout on evaluate: watch entry receives timeout failure, late reply does not overwrite it.
	p.debug.watch.input = "slowExpr"
	h.app.post(func(a *App) { a.addDebugWatch(p, surfaceShortcut) })
	evalReq := adapter.awaitHeld(t, h, "evaluate")
	_, evalTimer := watch.awaitOp(t, h, "evaluate")
	evalTimer.trigger()

	adapter.awaitCancel(t, h, evalReq.seq)
	awaitStateWithin(t, h, 10*time.Second, "watch timeout failure", func() bool {
		return len(p.debug.watch.entries) == 1 && p.debug.watch.entries[0].failure != ""
	})
	adapter.releaseHeld(t, evalReq, map[string]any{"result": "lateValue", "type": "string"})
	h.settle()
	if p.debug.watch.entries[0].value != "" {
		t.Fatalf("late evaluate reply overwrote timed-out watch: %+v", p.debug.watch.entries[0])
	}

	// 3. Timeout on disassemble: treated as retryable transport failure, not end-of-code.
	h.app.post(func(a *App) {
		a.planDisassembly(p, "after", "0x1000", 8, 0)
	})
	disReq := adapter.awaitHeld(t, h, "disassemble")
	_, disTimer := watch.awaitOp(t, h, "disassemble")
	disTimer.trigger()

	adapter.awaitCancel(t, h, disReq.seq)
	awaitStateWithin(t, h, 10*time.Second, "disassemble timeout failure", func() bool {
		return !p.debug.disassembly.loading && p.debug.disassembly.failure != ""
	})
	if p.debug.disassembly.afterDone {
		t.Fatal("disassemble timeout was incorrectly treated as end-of-code (afterDone=true)")
	}
	if p.debug.disassembly.failedEdge != "after" {
		t.Fatalf("disassemble failedEdge = %q, want %q", p.debug.disassembly.failedEdge, "after")
	}
	adapter.releaseHeld(t, disReq, map[string]any{
		"instructions": []any{map[string]any{"address": "0x1000", "instruction": "nop"}},
	})
	h.settle()
	if len(p.debug.disassembly.rows) != 0 {
		t.Fatalf("late disassemble reply populated rows: %+v", p.debug.disassembly.rows)
	}
}

func TestDebugCancelOperationFrameSwitchCancelsInFlight(t *testing.T) {
	adapter := newCancelTestAdapter(t, "evaluate")
	watch := newFakeOpWatch()
	h, p, _ := startCancelHostedSession(t, adapter, watch)

	h.app.post(func(a *App) {
		a.evaluateDebugExpression(p, "frame0Expr", "watch", func(string, string, string) {})
	})
	evalReq := adapter.awaitHeld(t, h, "evaluate")
	_, evalTimer := watch.awaitOp(t, h, "evaluate")

	h.app.post(func(a *App) { a.selectDebugFrame(p, 1) })
	adapter.awaitCancel(t, h, evalReq.seq)
	awaitStateWithin(t, h, 10*time.Second, "frame 1 scopes loaded", func() bool {
		return p.debug.vars.frame == 1 && !p.debug.vars.loading && len(p.debug.vars.scopes) == 1 && p.debug.vars.scopes[0].name == "Locals-2"
	})
	if got := evalTimer.stopCount(); got == 0 {
		t.Fatal("frame switch did not stop timer for cancelled frame-0 evaluate operation")
	}
	if p.debug.failure != "" || p.debug.vars.failure != "" {
		t.Fatalf("frame-switch cancel leaked failure: session=%q vars=%q", p.debug.failure, p.debug.vars.failure)
	}
	adapter.releaseHeld(t, evalReq, map[string]any{"result": "stale", "type": "string"})
	h.settle()
	if p.debug.failure != "" || p.debug.vars.failure != "" {
		t.Fatalf("late reply after frame-switch cancel leaked failure: session=%q vars=%q", p.debug.failure, p.debug.vars.failure)
	}
}

func TestDebugCancelOperationThreadsTimeoutIsolatesFailureAndCompletionStopsTimer(t *testing.T) {
	adapter := newCancelTestAdapter(t)
	watch := newFakeOpWatch()
	h, p, logger := startCancelHostedSession(t, adapter, watch)

	// Normal startup operations must stop their timers on completion.
	awaitStateWithin(t, h, 10*time.Second, "initial stack/threads/scopes timers stopped", func() bool {
		total, stopped := watch.allStopCounts()
		return total >= 3 && stopped == total
	})

	// Now hold threads and trigger a timeout; session status must remain paused.
	adapter.mu.Lock()
	adapter.holdCommand["threads"] = true
	adapter.mu.Unlock()

	seen := watch.snapshot()
	session := p.debug.activeSession()
	h.app.post(func(a *App) { a.inspectDebugThreads(p, session) })
	threadsReq := adapter.awaitHeld(t, h, "threads")
	_, threadsTimer := watch.awaitNewOp(t, h, seen, "threads")
	threadsTimer.trigger()

	adapter.awaitCancel(t, h, threadsReq.seq)
	awaitStateWithin(t, h, 10*time.Second, "threads timeout sets threadsFailure", func() bool {
		return p.debug.threadsFailure != ""
	})
	if p.debug.state != "paused" || p.debug.failure != "" {
		t.Fatalf("threads timeout corrupted session state: state=%q failure=%q", p.debug.state, p.debug.failure)
	}
	if hasBackgroundOpLog(logger, "debug_operation_timeout") {
		t.Fatal("unexpected duplicate host backgroundFailed(debug_operation_timeout); Core already logs debug.operation.failed")
	}
}

func TestDebugCancelOperationStopCancelsAllTimers(t *testing.T) {
	adapter := newCancelTestAdapter(t, "evaluate")
	watch := newFakeOpWatch()
	h, p, _ := startCancelHostedSession(t, adapter, watch)

	h.app.post(func(a *App) {
		a.evaluateDebugExpression(p, "hangUntilStop", "watch", func(string, string, string) {})
	})
	adapter.awaitHeld(t, h, "evaluate")
	_, evalTimer := watch.awaitOp(t, h, "evaluate")

	h.app.post(func(a *App) { a.stopDebugByUser(p) })
	awaitStateWithin(t, h, 10*time.Second, "session stopped", func() bool {
		return p.debug.activeSession() == nil
	})
	if got := evalTimer.stopCount(); got == 0 {
		t.Fatal("stopDebugByUser did not stop active operation timers")
	}
}

type failingCancelDebugKernel struct {
	Kernel
	err      atomic.Pointer[error]
	onCancel atomic.Pointer[func()]
}

func (k *failingCancelDebugKernel) CancelDebugOperation(ctx context.Context, sessionID, operationID string, reason core.DebugCancellationReason) (core.DebugUpdate, error) {
	if fn := k.onCancel.Load(); fn != nil && *fn != nil {
		(*fn)()
	}
	if err := k.err.Load(); err != nil && *err != nil {
		return core.DebugUpdate{}, *err
	}
	return k.Kernel.CancelDebugOperation(ctx, sessionID, operationID, reason)
}

func TestDebugCancelOperationCoreErrorLogsAndUnsticksHandler(t *testing.T) {
	adapter := newCancelTestAdapter(t, "exceptionInfo")
	watch := newFakeOpWatch()
	var kernel *failingCancelDebugKernel
	h, p, logger := startCancelHostedSessionWithKernel(t, adapter, watch, func(base Kernel) Kernel {
		kernel = &failingCancelDebugKernel{Kernel: base}
		return kernel
	})
	cancelErr := errors.New("synthetic cancel failure")
	kernel.err.Store(&cancelErr)

	// 1. Handler-backed operation (exceptionInfo): logs backgroundFailed and resets exceptionLoading.
	h.app.post(func(a *App) { a.requestExceptionInfo(p) })
	adapter.awaitHeld(t, h, "exceptionInfo")
	_, excTimer := watch.awaitOp(t, h, "exceptionInfo")
	excTimer.trigger()

	awaitStateWithin(t, h, 10*time.Second, "cancel error unsticks exceptionInfo handler", func() bool {
		return !p.debug.exceptionLoading && strings.Contains(p.debug.vars.failure, "synthetic cancel failure")
	})
	if !hasBackgroundOpLog(logger, "debug_cancel_operation") {
		t.Fatal("expected backgroundFailed(debug_cancel_operation) log when CancelDebugOperation fails")
	}

	// 2. Default-handler operation (scopes): resets vars.loading when CancelDebugOperation fails.
	adapter.mu.Lock()
	adapter.holdFrameRef[2] = true
	adapter.mu.Unlock()
	seen := watch.snapshot()
	h.app.post(func(a *App) { a.selectDebugFrame(p, 1) })
	adapter.awaitHeld(t, h, "scopes")
	_, scopesTimer := watch.awaitNewOp(t, h, seen, "scopes")
	scopesTimer.trigger()

	awaitStateWithin(t, h, 10*time.Second, "cancel error resets vars.loading for scopes", func() bool {
		return !p.debug.vars.loading && strings.Contains(p.debug.vars.failure, "synthetic cancel failure")
	})
}

func TestDebugCancelOperationLogExemptExcludesDeadlineExceeded(t *testing.T) {
	adapter := newCancelTestAdapter(t, "exceptionInfo")
	watch := newFakeOpWatch()
	var kernel *failingCancelDebugKernel
	h, p, logger := startCancelHostedSessionWithKernel(t, adapter, watch, func(base Kernel) Kernel {
		kernel = &failingCancelDebugKernel{Kernel: base}
		return kernel
	})

	if isDebugSessionGoneError(context.DeadlineExceeded) {
		t.Fatal("DeadlineExceeded must never be classified as session gone")
	}
	if !isDebugSessionGoneError(&core.Error{Code: core.CodeInvalidRequest, Message: "Debug session was not found."}) {
		t.Fatal("expected Core session_not_found error to match isDebugSessionGoneError")
	}
	if isDebugSessionGoneError(&core.Error{Code: core.CodeInvalidRequest, Message: "Other invalid request"}) {
		t.Fatal("unrelated invalid_request must not be classified as session gone")
	}
	if isClosedDebugWriteError(errors.New("unexpected disk failure")) {
		t.Fatal("unexpected write error must not be classified as closed stream")
	}
	if isClosedDebugWriteError(context.DeadlineExceeded) {
		t.Fatal("DeadlineExceeded must never be classified as closed stream")
	}
	if isClosedDebugWriteError(&debugWriteTimedOut{cause: os.ErrClosed}) {
		t.Fatal("debugWriteTimedOut wrapping os.ErrClosed must never be classified as closed stream")
	}
	if !isClosedDebugWriteError(net.ErrClosed) {
		t.Fatal("net.ErrClosed must be classified as closed stream")
	}

	// Simulate DeadlineExceeded returning after session.stopped turned true: it must still log.
	session := p.debug.activeSession()
	deadlineErr := context.DeadlineExceeded
	kernel.err.Store(&deadlineErr)
	markStopped := func() { session.stopped.Store(true) }
	kernel.onCancel.Store(&markStopped)

	h.app.post(func(a *App) { a.requestExceptionInfo(p) })
	adapter.awaitHeld(t, h, "exceptionInfo")
	_, excTimer := watch.awaitOp(t, h, "exceptionInfo")
	excTimer.trigger()

	awaitStateWithin(t, h, 10*time.Second, "DeadlineExceeded while stopped still logs backgroundFailed", func() bool {
		return hasBackgroundOpLog(logger, "debug_cancel_operation")
	})
}

type observeLaunchDebugKernel struct {
	Kernel
	mu            sync.Mutex
	launchQueued  bool
	receivedBytes bytes.Buffer
	launchReplied bool
}

func (k *observeLaunchDebugKernel) LaunchDebug(ctx context.Context, sessionID, operationID string, configuration core.DebugLaunchConfiguration) (core.DebugUpdate, error) {
	update, err := k.Kernel.LaunchDebug(ctx, sessionID, operationID, configuration)
	if err == nil {
		k.mu.Lock()
		k.launchQueued = true
		k.mu.Unlock()
	}
	return update, err
}

func (k *observeLaunchDebugKernel) ReceiveDebug(ctx context.Context, sessionID string, chunk []byte) (core.DebugUpdate, error) {
	update, err := k.Kernel.ReceiveDebug(ctx, sessionID, chunk)
	k.mu.Lock()
	k.receivedBytes.Write(chunk)
	data := k.receivedBytes.Bytes()
	if idx := bytes.Index(data, []byte(`"command":"launch"`)); idx >= 0 && bytes.Contains(data[idx:], []byte(`"type":"response"}`)) {
		k.launchReplied = true
	}
	k.mu.Unlock()
	return update, err
}

func TestDebugCancelOperationLaunchTimeoutFailsSessionAndIgnoresLateReply(t *testing.T) {
	adapter := newCancelTestAdapter(t, "initialize", "launch")
	watch := newFakeOpWatch()
	h := debugPluginHarness(t, "dev.lithe.test.debug-hosted", debugHostedManifest, false)
	observer := &observeLaunchDebugKernel{Kernel: h.app.kernel}
	h.app.kernel = observer
	root, _ := fixtureWorkspace(t)
	h.app.debugHostedPort = func(context.Context, *project, debugAdapter) (int, error) { return adapter.port(), nil }
	h.app.debugOperationWatch = watch.watch
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	p := openHostedPanel(t, h, root)
	t.Cleanup(func() {
		releaseLaunchedDebug(h, p)
	})
	h.clickNamed(h.app.text.Debug.Start)
	initReq := adapter.awaitHeld(t, h, "initialize")
	awaitStateWithin(t, h, 10*time.Second, "launch queued while initializing", func() bool {
		observer.mu.Lock()
		defer observer.mu.Unlock()
		return observer.launchQueued
	})
	if watch.hasOp("launch") {
		t.Fatal("launch operation timer started before initialize completed")
	}

	adapter.releaseHeld(t, initReq, map[string]any{
		"supportsConfigurationDoneRequest": true,
		"supportsCancelRequest":            true,
		"supportsExceptionInfoRequest":     true,
		"supportsDisassembleRequest":       true,
		"supportsSetVariable":              true,
	})
	launchReq := adapter.awaitHeld(t, h, "launch")
	_, launchTimer := watch.awaitOp(t, h, "launch")
	launchTimer.trigger()

	adapter.awaitCancel(t, h, launchReq.seq)
	awaitStateWithin(t, h, 10*time.Second, "launch timeout transitions session to failed", func() bool {
		return p.debug.state == "failed" && p.debug.failure != "" && p.debug.status == h.app.text.Debug.Failed
	})
	if hasBackgroundOpLog(logger, "debug_operation_timeout") {
		t.Fatal("unexpected duplicate host backgroundFailed(debug_operation_timeout); Core already logs debug.operation.failed")
	}
	failedMessage := p.debug.failure
	adapter.releaseHeld(t, launchReq, map[string]any{})
	awaitStateWithin(t, h, 10*time.Second, "Core processes late launch reply", func() bool {
		observer.mu.Lock()
		defer observer.mu.Unlock()
		return observer.launchReplied
	})
	h.settle()
	if p.debug.state != "failed" || p.debug.failure != failedMessage || p.debug.status != h.app.text.Debug.Failed {
		t.Fatalf("late launch reply corrupted failed session: state=%q failure=%q (want %q) status=%q", p.debug.state, p.debug.failure, failedMessage, p.debug.status)
	}
}

func TestDebugCancelOperationClearedFrameOpTimeoutDoesNotOverwriteSessionState(t *testing.T) {
	adapter := newCancelTestAdapter(t, "exceptionInfo")
	watch := newFakeOpWatch()
	var kernel *failingCancelDebugKernel
	h, p, logger := startCancelHostedSessionWithKernel(t, adapter, watch, func(base Kernel) Kernel {
		kernel = &failingCancelDebugKernel{Kernel: base}
		return kernel
	})
	cancelErr := errors.New("synthetic cleared-frame cancel failure")
	kernel.err.Store(&cancelErr)

	h.app.post(func(a *App) { a.requestExceptionInfo(p) })
	adapter.awaitHeld(t, h, "exceptionInfo")
	_, excTimer := watch.awaitOp(t, h, "exceptionInfo")
	h.app.post(func(a *App) { p.debug.vars.reset() })
	h.settle()
	excTimer.trigger()

	awaitStateWithin(t, h, 10*time.Second, "cleared frame-op cancel error logs backgroundFailed", func() bool {
		return hasBackgroundOpLog(logger, "debug_cancel_operation")
	})
	h.settle()
	if p.debug.state != "paused" || p.debug.failure != "" || p.debug.status == h.app.text.Debug.Failed {
		t.Fatalf("cleared frame-op cancel error corrupted session state: state=%q failure=%q status=%q", p.debug.state, p.debug.failure, p.debug.status)
	}
}
