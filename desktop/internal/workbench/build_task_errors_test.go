package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
)

type cancelRecordingBackendKernel struct {
	pluginbackend.Kernel
	mu        sync.Mutex
	cancelErr error
	cancelled chan string
}

func (k *cancelRecordingBackendKernel) InvokePluginFunction(_ context.Context, _, operation, _, _ string, _ json.RawMessage) (string, error) {
	return operation, nil
}

func (k *cancelRecordingBackendKernel) CancelPluginOperation(_ context.Context, _, operation string) error {
	k.mu.Lock()
	err := k.cancelErr
	cancelled := k.cancelled
	k.mu.Unlock()
	if cancelled != nil {
		select {
		case cancelled <- operation:
		default:
		}
	}
	return err
}

func waitBackgroundWithin(t *testing.T, a *App, timeout time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		a.wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		t.Fatalf("background tasks did not finish within %s", timeout)
	}
}

func newTestCancelProvider(t *testing.T, cancelErr error) (*buildprovider.Client, *buildprovider.Operation, *cancelRecordingBackendKernel) {
	t.Helper()
	kernel := &cancelRecordingBackendKernel{
		cancelErr: cancelErr,
		cancelled: make(chan string, 4),
	}
	client := buildprovider.Attach(
		pluginbackend.New(kernel, nil),
		pluginbackend.Session{ID: "test-build-cancel-session", PluginID: "dev.lithe.test.build-cancel"},
		true,
	)
	t.Cleanup(func() {
		if err := client.Close(context.Background()); err != nil {
			t.Errorf("client.Close: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := client.ExecuteFunction(ctx, "build.run", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("ExecuteFunction failed: %v", err)
	}
	return client, request, kernel
}

func TestFinishBuildTaskLogsDecodeErrors(t *testing.T) {
	for _, tc := range []struct {
		name      string
		result    json.RawMessage
		wantState string
		wantLogs  int
	}{
		{name: "nil result", result: nil, wantState: "completed", wantLogs: 0},
		{name: "empty result", result: json.RawMessage{}, wantState: "completed", wantLogs: 0},
		{name: "valid result", result: json.RawMessage(`{"exitCode":0}`), wantState: "completed", wantLogs: 0},
		{name: "invalid JSON", result: json.RawMessage(`{bad`), wantState: "completed", wantLogs: 1},
		{name: "wrong exitCode type", result: json.RawMessage(`{"exitCode":"bad"}`), wantState: "completed", wantLogs: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, p := buildCommandHarness(t)
			recorder := newBuildOptionLogRecorder()
			h.app.logSink = recorder
			t.Cleanup(func() { h.app.logSink = nil })

			var op *buildOperation
			h.app.post(func(a *App) {
				op = a.beginBuildOperation(p, "build", "Build", "", nil)
				a.finishBuildTask(p, op, tc.result)
			})
			h.settle()

			if op.ide.State != tc.wantState {
				t.Fatalf("op.ide.State = %q, want %q", op.ide.State, tc.wantState)
			}
			logs := recorder.matching("app.background.operation_failed", "build_task_result_decode")
			if len(logs) != tc.wantLogs {
				t.Fatalf("build_task_result_decode logs = %+v, want %d", logs, tc.wantLogs)
			}
			if tc.wantLogs > 0 && logs[0].level != core.LevelWarn {
				t.Fatalf("log level = %v, want %v", logs[0].level, core.LevelWarn)
			}
		})
	}
}

func TestBuildProviderCancelLogging(t *testing.T) {
	for _, tc := range []struct {
		name      string
		entry     string
		err       error
		wantLogs  int
		wantCode  any
		wantError string
	}{
		{name: "attachRequest timeout logs warn", entry: "attachRequest", err: context.DeadlineExceeded, wantLogs: 1, wantCode: "unknown", wantError: context.DeadlineExceeded.Error()},
		{name: "attachRequest transport error logs warn", entry: "attachRequest", err: errors.New("transport down"), wantLogs: 1, wantCode: "unknown", wantError: "transport down"},
		{name: "attachRequest active invalid_request logs warn", entry: "attachRequest", err: &core.Error{Command: "lsp.cancelOperation", Code: core.CodeInvalidRequest, Message: "still pending"}, wantLogs: 1, wantCode: string(core.CodeInvalidRequest)},
		{name: "attachRequest canceled is silent", entry: "attachRequest", err: context.Canceled, wantLogs: 0},
		{name: "attachRequest ErrNoSession is silent", entry: "attachRequest", err: pluginbackend.ErrNoSession, wantLogs: 0},
		{name: "stopOperation timeout logs warn", entry: "stopOperation", err: context.DeadlineExceeded, wantLogs: 1, wantCode: "unknown", wantError: context.DeadlineExceeded.Error()},
		{name: "stopOperation transport error logs warn", entry: "stopOperation", err: errors.New("transport down"), wantLogs: 1, wantCode: "unknown", wantError: "transport down"},
		{name: "stopOperation canceled is silent", entry: "stopOperation", err: context.Canceled, wantLogs: 0},
		{name: "stopOperation ErrClosed is silent", entry: "stopOperation", err: buildprovider.ErrClosed, wantLogs: 0},
		{name: "stopOperation connection_closed is silent", entry: "stopOperation", err: &core.Error{Command: "lsp.cancelOperation", Code: core.CodeConnectionClosed, Message: "closed"}, wantLogs: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, p := buildCommandHarness(t)
			recorder := newBuildOptionLogRecorder()
			h.app.logSink = recorder
			t.Cleanup(func() { h.app.logSink = nil })

			client, request, kernel := newTestCancelProvider(t, tc.err)
			var wantOp string
			h.app.post(func(a *App) {
				a.performed("build.task.stop", surfaceButton)
				wantOp = a.op.id
				op := a.beginBuildOperation(p, "build", "Build", "", nil)
				if tc.entry == "attachRequest" {
					op.stop()
					a.attachRequest(p, op, client, request, true)
				} else {
					a.attachRequest(p, op, client, request, true)
					a.stopOperation(p, op)
				}
			})
			h.settle()
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-kernel.cancelled:
			case <-timer.C:
				t.Fatalf("%s did not call client.Cancel", tc.entry)
			}
			waitBackgroundWithin(t, h.app, 5*time.Second)

			logs := recorder.matching("app.background.operation_failed", "build_provider_cancel")
			if len(logs) != tc.wantLogs {
				t.Fatalf("build_provider_cancel logs = %+v, want %d", logs, tc.wantLogs)
			}
			if tc.wantLogs > 0 {
				if logs[0].level != core.LevelWarn {
					t.Fatalf("log level = %v, want %v", logs[0].level, core.LevelWarn)
				}
				if logs[0].op != wantOp || wantOp == "" {
					t.Fatalf("log op = %q, want %q", logs[0].op, wantOp)
				}
				if logs[0].fields["error_code"] != tc.wantCode {
					t.Fatalf("error_code = %#v, want %#v", logs[0].fields["error_code"], tc.wantCode)
				}
				if tc.wantError != "" && logs[0].fields["error"] != tc.wantError {
					t.Fatalf("error = %#v, want %#v", logs[0].fields["error"], tc.wantError)
				}
			}
		})
	}
}

func TestDecodeBuildTaskResult(t *testing.T) {
	t.Run("nil and empty", func(t *testing.T) {
		for _, raw := range []json.RawMessage{nil, {}} {
			out, code, outErr, exitErr := decodeBuildTaskResult(raw)
			if out != "" || code != nil || outErr != nil || exitErr != nil {
				t.Fatalf("raw=%q got (%q, %v, %v, %v)", raw, out, code, outErr, exitErr)
			}
		}
	})
	t.Run("syntax error and non-object JSON report once via outputErr", func(t *testing.T) {
		for _, raw := range []json.RawMessage{
			json.RawMessage(`{bad`),
			json.RawMessage(`   `),
			json.RawMessage(`123`),
			json.RawMessage(`[]`),
			json.RawMessage(`"str"`),
			json.RawMessage(`true`),
		} {
			_, code, outErr, exitErr := decodeBuildTaskResult(raw)
			if code != nil || outErr == nil || exitErr != nil {
				t.Fatalf("raw=%q got (code=%v, outErr=%v, exitErr=%v), want outErr only", raw, code, outErr, exitErr)
			}
		}
	})
	t.Run("bad output type preserves exitCode", func(t *testing.T) {
		_, code, outErr, exitErr := decodeBuildTaskResult(json.RawMessage(`{"output":123,"exitCode":2}`))
		if outErr == nil || exitErr != nil || code == nil || *code != 2 {
			t.Fatalf("got (code=%v, outErr=%v, exitErr=%v), want code=2 and outErr only", code, outErr, exitErr)
		}
	})
	t.Run("bad exitCode type preserves output", func(t *testing.T) {
		out, code, outErr, exitErr := decodeBuildTaskResult(json.RawMessage(`{"output":"ok","exitCode":"bad"}`))
		if out != "ok" || code != nil || outErr != nil || exitErr == nil {
			t.Fatalf("got (out=%q, code=%v, outErr=%v, exitErr=%v), want out=ok and exitErr only", out, code, outErr, exitErr)
		}
	})
}

func TestFilterBuildCancelError(t *testing.T) {
	openClient, openReq, _ := newTestCancelProvider(t, nil)

	closedClient, closedReq, _ := newTestCancelProvider(t, nil)
	if err := closedClient.Close(context.Background()); err != nil {
		t.Fatalf("closedClient.Close: %v", err)
	}

	doneClient, doneReq, _ := newTestCancelProvider(t, nil)
	doneClient.Observe(core.BackendEvent{
		Type:        "requestCompleted",
		OperationID: doneReq.ID,
		Result:      json.RawMessage(`{"value":null}`),
	})
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-doneReq.Done():
	case <-timer.C:
		t.Fatal("doneReq did not reach terminal state")
	}

	invalidReqErr := &core.Error{Command: "lsp.cancelOperation", Code: core.CodeInvalidRequest, Message: "unknown op"}
	for _, tc := range []struct {
		name      string
		client    *buildprovider.Client
		request   *buildprovider.Operation
		err       error
		wantKept  bool
		wantError error
	}{
		{name: "joined canceled and deadline keeps deadline", client: openClient, request: openReq, err: errors.Join(context.Canceled, context.DeadlineExceeded), wantKept: true, wantError: context.DeadlineExceeded},
		{name: "core cancelled dropped", client: openClient, request: openReq, err: &core.Error{Command: "lsp.cancelOperation", Code: core.CodeCancelled, Message: "cancelled"}, wantKept: false},
		{name: "core timed_out kept", client: openClient, request: openReq, err: &core.Error{Command: "lsp.cancelOperation", Code: core.CodeTimedOut, Message: "timed out"}, wantKept: true, wantError: context.DeadlineExceeded},
		{name: "invalid_request kept while active", client: openClient, request: openReq, err: invalidReqErr, wantKept: true},
		{name: "invalid_request dropped when client closed", client: closedClient, request: closedReq, err: invalidReqErr, wantKept: false},
		{name: "invalid_request dropped when request done", client: doneClient, request: doneReq, err: invalidReqErr, wantKept: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := filterBuildCancelError(tc.err, tc.client, tc.request)
			if tc.wantKept && got == nil {
				t.Fatalf("filterBuildCancelError(%v) = nil, want non-nil", tc.err)
			}
			if !tc.wantKept && got != nil {
				t.Fatalf("filterBuildCancelError(%v) = %v, want nil", tc.err, got)
			}
			if tc.wantError != nil && !errors.Is(got, tc.wantError) {
				t.Fatalf("filterBuildCancelError(%v) = %v, want errors.Is(_, %v)", tc.err, got, tc.wantError)
			}
		})
	}
}
