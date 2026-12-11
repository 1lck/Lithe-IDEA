package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
)

type workbenchSpanLog struct {
	logwindow.Source
	mu      sync.Mutex
	events  []core.LogEvent
	emitted chan struct{}
}

func newWorkbenchSpanLog() *workbenchSpanLog {
	return &workbenchSpanLog{emitted: make(chan struct{}, 32)}
}

func (l *workbenchSpanLog) Emit(level core.LogLevel, event, op string, fields map[string]any) {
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

func (l *workbenchSpanLog) reset() []core.LogEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	previous := l.events
	l.events = nil
	return previous
}

func (l *workbenchSpanLog) runSpanEvents() []core.LogEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	var matched []core.LogEvent
	for _, event := range l.events {
		if strings.HasPrefix(event.Event, eventRunProcessExecution+".") {
			matched = append(matched, event)
		}
	}
	return matched
}

func (l *workbenchSpanLog) allEvents() []core.LogEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]core.LogEvent(nil), l.events...)
}

func (l *workbenchSpanLog) awaitTerminalSpan(t *testing.T) []core.LogEvent {
	t.Helper()
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		events := l.runSpanEvents()
		for _, event := range events {
			if event.Event == eventRunProcessExecution+".finished" || event.Event == eventRunProcessExecution+".failed" {
				return events
			}
		}
		select {
		case <-l.emitted:
		case <-timer.C:
			t.Fatalf("timed out waiting for terminal %s span event; got %+v", eventRunProcessExecution, l.runSpanEvents())
		}
	}
}

func validateWorkbenchSpanCatalogEvents(t *testing.T, events []core.LogEvent) {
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

func TestRunProcessSpanBuiltInLifecycleAndOpCorrelation(t *testing.T) {
	root := t.TempDir()
	nonExec := filepath.Join(root, "not-exec")
	if err := os.WriteFile(nonExec, []byte("plain text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	startFailEntry := map[string]any{
		"id":         "user:startfail",
		"name":       "startfail",
		"provider":   runProviderExecutable,
		"confidence": "declared",
		"extensions": map[string]any{
			"process": map[string]any{"program": "./not-exec"},
		},
	}
	writeBeforeLaunchDocument(t, root, "local.yaml",
		beforeLaunchEcho("user:ok", "hello-span"),
		beforeLaunchScript("user:nonzero", map[string]string{"unix": "exit 3\n", "windows": "@exit /b 3\r\n"}),
		beforeLaunchScript("user:wait", map[string]string{"unix": "echo waiting\nsleep 30\n", "windows": "@echo waiting\r\n@ping -n 30 127.0.0.1 >nul\r\n"}),
		startFailEntry,
	)

	h, p := openBeforeLaunchProject(t, root)
	h.settleChain()
	loadedTitleConfigs := false
	h.app.post(func(a *App) {
		a.loadTitleRunConfigs(p)
		loadedTitleConfigs = true
	})
	awaitStateWithin(t, h, 10*time.Second, "the settled run configurations", func() bool {
		return loadedTitleConfigs && p.runConfigsSettled() && p.runConfigs.configuration("user:ok") != nil
	})
	h.settleChain()
	logs := newWorkbenchSpanLog()
	h.app.post(func(a *App) {
		a.chooseTitleConfiguration(p, "user:ok")
		a.logSink = logs
	})
	h.settleChain()
	logs.reset()

	// 1. Clean exit triggered from titleRun shares op with app.action.performed.
	h.app.post(func(a *App) { a.titleRun(p) })
	okEntry := awaitProcessRun(t, h, p, "ok", nil)
	spanEvents := logs.awaitTerminalSpan(t)
	allEvents := logs.allEvents()
	validateWorkbenchSpanCatalogEvents(t, allEvents)
	if len(spanEvents) != 2 {
		t.Fatalf("clean run events = %+v, want 2", spanEvents)
	}
	var performedOp string
	for _, event := range allEvents {
		if event.Event == "app.action.performed" {
			performedOp = event.Op
		}
	}
	if performedOp == "" || spanEvents[0].Op != performedOp || spanEvents[1].Op != performedOp {
		t.Fatalf("op mismatch: performed=%q started=%q finished=%q all=%+v", performedOp, spanEvents[0].Op, spanEvents[1].Op, allEvents)
	}
	if spanEvents[0].Event != eventRunProcessExecution+".started" || spanEvents[0].Level != core.LevelDebug {
		t.Fatalf("clean started = %+v", spanEvents[0])
	}
	if spanEvents[1].Event != eventRunProcessExecution+".finished" || spanEvents[1].Level != core.LevelInfo {
		t.Fatalf("clean finished = %+v", spanEvents[1])
	}
	if spanEvents[1].Fields["outcome"] != runOutcomeExited || spanEvents[1].Fields["exit_code"] != 0 {
		t.Fatalf("clean finished fields = %+v", spanEvents[1].Fields)
	}
	h.app.post(func(a *App) { p.closeRunSession(okEntry.id) })

	// 2. Non-zero exit logs .failed with outcome="non_zero_exit" and exit_code=3.
	logs.reset()
	h.app.post(func(a *App) { a.runConfiguration(p, "user:nonzero") })
	failedEntry := awaitEndedRun(t, h, p, "nonzero", nil)
	if failedEntry.outcome != runFailed {
		t.Fatalf("nonzero outcome = %v, want failed", failedEntry.outcome)
	}
	spanEvents = logs.awaitTerminalSpan(t)
	validateWorkbenchSpanCatalogEvents(t, spanEvents)
	if len(spanEvents) != 2 || spanEvents[1].Event != eventRunProcessExecution+".failed" || spanEvents[1].Level != core.LevelError {
		t.Fatalf("nonzero span events = %+v", spanEvents)
	}
	if spanEvents[1].Fields["outcome"] != runOutcomeNonZeroExit || spanEvents[1].Fields["exit_code"] != 3 {
		t.Fatalf("nonzero fields = %+v", spanEvents[1].Fields)
	}
	h.app.post(func(a *App) { p.closeRunSession(failedEntry.id) })

	// 3. User stopOperation logs .finished with outcome="cancelled" and zero .failed events.
	logs.reset()
	h.app.post(func(a *App) { a.runConfiguration(p, "user:wait") })
	var waitOp *buildOperation
	awaitStateWithin(t, h, 10*time.Second, "the waiting run output", func() bool {
		op := p.build.runOf(configurationRunKey("user:wait"))
		if op != nil && op.session != nil && strings.Contains(op.session.output.all(), "waiting") {
			waitOp = op
			return true
		}
		return false
	})
	h.app.post(func(a *App) { a.stopOperation(p, waitOp) })
	stoppedEntry := awaitEndedRun(t, h, p, "wait", nil)
	spanEvents = logs.awaitTerminalSpan(t)
	validateWorkbenchSpanCatalogEvents(t, spanEvents)
	if len(spanEvents) != 2 || spanEvents[1].Event != eventRunProcessExecution+".finished" || spanEvents[1].Level != core.LevelInfo {
		t.Fatalf("cancelled span events = %+v", spanEvents)
	}
	if spanEvents[1].Fields["outcome"] != runOutcomeCancelled {
		t.Fatalf("cancelled fields = %+v", spanEvents[1].Fields)
	}
	for _, event := range spanEvents {
		if event.Event == eventRunProcessExecution+".failed" {
			t.Fatalf("cancelled run recorded unexpected failed event: %+v", event)
		}
	}
	h.app.post(func(a *App) { p.closeRunSession(stoppedEntry.id) })

	// 4. Start failure (non-executable binary) logs .failed with outcome="start_failed" and no exit_code.
	if runtime.GOOS != "windows" {
		logs.reset()
		h.app.post(func(a *App) { a.runConfiguration(p, "user:startfail") })
		badEntry := awaitEndedRun(t, h, p, "startfail", nil)
		spanEvents = logs.awaitTerminalSpan(t)
		validateWorkbenchSpanCatalogEvents(t, spanEvents)
		if len(spanEvents) != 2 || spanEvents[1].Event != eventRunProcessExecution+".failed" || spanEvents[1].Level != core.LevelError {
			t.Fatalf("startfail span events = %+v", spanEvents)
		}
		if spanEvents[1].Fields["outcome"] != runOutcomeStartFailed {
			t.Fatalf("startfail fields = %+v", spanEvents[1].Fields)
		}
		if _, hasExitCode := spanEvents[1].Fields["exit_code"]; hasExitCode {
			t.Fatalf("startfail unexpectedly set exit_code: %+v", spanEvents[1].Fields)
		}
		h.app.post(func(a *App) { p.closeRunSession(badEntry.id) })
	}
}

func TestRunProcessSpanRemoteExitAndDeadlinePrecedence(t *testing.T) {
	// Verify remote exit preserves ExitCode() while generic remote Core errors are redacted.
	exitErr := remoteSpanError(remoteRunExit(7))
	var exitCoder interface{ ExitCode() int }
	if !errors.As(exitErr, &exitCoder) || exitCoder.ExitCode() != 7 {
		t.Fatalf("remoteSpanError(remoteRunExit(7)) = %v, want ExitCode 7", exitErr)
	}
	redacted := remoteSpanError(&core.Error{Command: "remote.runProcess", Code: core.CodePermissionDenied, Message: "/home/secret/path"})
	if strings.Contains(redacted.Error(), "/home/secret/path") {
		t.Fatalf("remoteSpanError leaked remote path: %q", redacted.Error())
	}

	// DeadlineExceeded on ctx takes precedence over negative signal exit code from killed child.
	logs := newWorkbenchSpanLog()
	deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer deadlineCancel()
	span := startRunProcessSpan(core.WithOrigin(deadlineCtx, core.Origin{Operation: "op-timeout"}), logs, "/usr/bin/tool")
	span.finishExit(deadlineCtx, nil, remoteRunExit(-1), nil)
	timeoutEvents := logs.runSpanEvents()
	validateWorkbenchSpanCatalogEvents(t, timeoutEvents)
	if len(timeoutEvents) != 2 || timeoutEvents[1].Fields["outcome"] != runOutcomeTimedOut {
		t.Fatalf("timeout span events = %+v, want %q", timeoutEvents, runOutcomeTimedOut)
	}
	if _, hasExitCode := timeoutEvents[1].Fields["exit_code"]; hasExitCode {
		t.Fatalf("timed_out span unexpectedly set exit_code: %+v", timeoutEvents[1].Fields)
	}

	// End-to-end remote workspace run records clean, non-zero, and cancelled spans.
	h, k, p, _ := openRemoteRunProject(t)
	remoteLogs := newWorkbenchSpanLog()
	h.app.post(func(a *App) { a.logSink = remoteLogs })
	h.settle()

	h.startRemoteRun(p, remoteTestRunConfiguration.ID)
	clean := h.awaitRemoteRun(p, remoteTestRunConfiguration.Name, nil)
	events := remoteLogs.awaitTerminalSpan(t)
	validateWorkbenchSpanCatalogEvents(t, events)
	if len(events) != 2 || events[1].Fields["outcome"] != runOutcomeExited || events[1].Fields["exit_code"] != 0 {
		t.Fatalf("remote clean events = %+v", events)
	}

	three := 3
	remoteLogs.reset()
	k.setRuns(func(r *remoteHostRuns) { r.exit = core.RemoteProcessExit{ExitCode: &three} })
	h.startRemoteRun(p, remoteTestRunConfiguration.ID)
	failed := h.awaitRemoteRun(p, remoteTestRunConfiguration.Name, clean)
	events = remoteLogs.awaitTerminalSpan(t)
	validateWorkbenchSpanCatalogEvents(t, events)
	if len(events) != 2 || events[1].Event != eventRunProcessExecution+".failed" || events[1].Fields["outcome"] != runOutcomeNonZeroExit || events[1].Fields["exit_code"] != 3 {
		t.Fatalf("remote non-zero events = %+v", events)
	}
	_ = failed
}
