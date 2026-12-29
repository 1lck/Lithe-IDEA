package core

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func encodeDAPFrameForTest(t *testing.T, msg map[string]any) []byte {
	t.Helper()
	body, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body))
}

func decodeDAPFrameForTest(t *testing.T, frame string) map[string]any {
	t.Helper()
	decoded, err := base64.StdEncoding.DecodeString(frame)
	if err != nil {
		t.Fatalf("frame is not valid base64 %q: %v", frame, err)
	}
	_, body, ok := strings.Cut(string(decoded), "\r\n\r\n")
	if !ok {
		t.Fatalf("frame missing DAP header separator: %q", string(decoded))
	}
	var msg map[string]any
	if err := json.Unmarshal([]byte(body), &msg); err != nil {
		t.Fatalf("invalid DAP JSON %q: %v", body, err)
	}
	return msg
}

func startPausedDebugSessionForCancel(t *testing.T, client *Client, sessionID string, supportsCancel bool) {
	t.Helper()
	ctx := debugContext(t)
	if _, err := client.CreateDebugSession(ctx, DebugCreateSessionRequest{
		SessionID: sessionID,
		AdapterID: "test-cancel-adapter",
		RootPath:  t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = client.DestroyDebugSession(ctx, sessionID)
	})
	initReply := encodeDAPFrameForTest(t, map[string]any{
		"seq":         1,
		"type":        "response",
		"request_seq": 1,
		"success":     true,
		"command":     "initialize",
		"body": map[string]any{
			"supportsCancelRequest": supportsCancel,
		},
	})
	stopped := encodeDAPFrameForTest(t, map[string]any{
		"seq":   2,
		"type":  "event",
		"event": "stopped",
		"body": map[string]any{
			"reason":   "breakpoint",
			"threadId": 1,
		},
	})
	if _, err := client.ReceiveDebug(ctx, sessionID, append(initReply, stopped...)); err != nil {
		t.Fatal(err)
	}
}

func TestDebugCancelOperationTimeoutSendsDAPCancelAndDropsLateResponse(t *testing.T) {
	client := NewClient()
	ctx := debugContext(t)
	sessionID := "cancel-timeout-supported"
	startPausedDebugSessionForCancel(t, client, sessionID, true)

	pending, err := client.InspectDebug(ctx, DebugInspectRequest{
		SessionID:   sessionID,
		OperationID: "threads-timeout-1",
		Kind:        "threads",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pending.OutboundFrames) != 1 {
		t.Fatalf("outbound frames = %d, want 1", len(pending.OutboundFrames))
	}
	originalSeq := int64(decodeDAPFrameForTest(t, pending.OutboundFrames[0])["seq"].(float64))

	cancelled, err := client.CancelDebugOperation(ctx, sessionID, "threads-timeout-1", DebugCancellationTimedOut)
	if err != nil {
		t.Fatal(err)
	}
	var sawFailed bool
	for _, ev := range cancelled.Events {
		if ev.Type == "operationFailed" && ev.OperationID == "threads-timeout-1" && ev.Command == "threads" && ev.Code == "timedOut" && ev.Message != "" {
			sawFailed = true
		}
	}
	if !sawFailed {
		t.Fatalf("missing timedOut operationFailed event: %+v", cancelled.Events)
	}
	if len(cancelled.OutboundFrames) != 1 {
		t.Fatalf("cancel outbound frames = %d, want 1", len(cancelled.OutboundFrames))
	}
	cancelMsg := decodeDAPFrameForTest(t, cancelled.OutboundFrames[0])
	if cancelMsg["command"] != "cancel" {
		t.Fatalf("command = %v, want cancel", cancelMsg["command"])
	}
	args, _ := cancelMsg["arguments"].(map[string]any)
	if got := int64(args["requestId"].(float64)); got != originalSeq {
		t.Fatalf("cancel requestId = %d, want %d", got, originalSeq)
	}
	cancelSeq := int64(cancelMsg["seq"].(float64))

	lateReply := append(
		encodeDAPFrameForTest(t, map[string]any{
			"seq":         10,
			"type":        "response",
			"request_seq": originalSeq,
			"success":     true,
			"command":     "threads",
			"body":        map[string]any{"threads": []any{map[string]any{"id": 1, "name": "main"}}},
		}),
		encodeDAPFrameForTest(t, map[string]any{
			"seq":         11,
			"type":        "response",
			"request_seq": cancelSeq,
			"success":     true,
			"command":     "cancel",
			"body":        map[string]any{},
		})...,
	)
	late, err := client.ReceiveDebug(ctx, sessionID, lateReply)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range late.Events {
		if ev.Type == "operationCompleted" {
			t.Fatalf("late response produced operationCompleted: %+v", late.Events)
		}
	}

	// Cancelling the same operation again is an idempotent no-op.
	again, err := client.CancelDebugOperation(ctx, sessionID, "threads-timeout-1", DebugCancellationTimedOut)
	if err != nil {
		t.Fatalf("second cancel failed: %v", err)
	}
	if len(again.Events) != 0 || len(again.OutboundFrames) != 0 {
		t.Fatalf("expected idempotent empty cancel update, got %+v", again)
	}
}

func TestDebugCancelOperationCancelledWithoutCapabilityOmitsCancelFrame(t *testing.T) {
	client := NewClient()
	ctx := debugContext(t)
	sessionID := "cancel-unsupported"
	startPausedDebugSessionForCancel(t, client, sessionID, false)

	pending, err := client.InspectDebug(ctx, DebugInspectRequest{
		SessionID:   sessionID,
		OperationID: "threads-cancel-1",
		Kind:        "threads",
	})
	if err != nil {
		t.Fatal(err)
	}
	originalSeq := int64(decodeDAPFrameForTest(t, pending.OutboundFrames[0])["seq"].(float64))

	cancelled, err := client.CancelDebugOperation(ctx, sessionID, "threads-cancel-1", DebugCancellationCancelled)
	if err != nil {
		t.Fatal(err)
	}
	if len(cancelled.OutboundFrames) != 0 {
		t.Fatalf("unexpected outbound frames when adapter lacks supportsCancelRequest: %+v", cancelled.OutboundFrames)
	}
	var sawCancelled bool
	for _, ev := range cancelled.Events {
		if ev.Type == "operationFailed" && ev.OperationID == "threads-cancel-1" && ev.Code == "cancelled" {
			sawCancelled = true
		}
	}
	if !sawCancelled {
		t.Fatalf("missing cancelled operationFailed event: %+v", cancelled.Events)
	}

	late, err := client.ReceiveDebug(ctx, sessionID, encodeDAPFrameForTest(t, map[string]any{
		"seq":         10,
		"type":        "response",
		"request_seq": originalSeq,
		"success":     true,
		"command":     "threads",
		"body":        map[string]any{"threads": []any{}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range late.Events {
		if ev.Type == "operationCompleted" {
			t.Fatalf("late response produced operationCompleted: %+v", late.Events)
		}
	}
}

func TestDebugCancelOperationLaunchTimeoutFailsSession(t *testing.T) {
	client := NewClient()
	ctx := debugContext(t)
	sessionID := "cancel-launch-timeout"
	if _, err := client.CreateDebugSession(ctx, DebugCreateSessionRequest{
		SessionID: sessionID,
		AdapterID: "test-cancel-adapter",
		RootPath:  t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = client.DestroyDebugSession(ctx, sessionID)
	})
	if _, err := client.ReceiveDebug(ctx, sessionID, encodeDAPFrameForTest(t, map[string]any{
		"seq":         1,
		"type":        "response",
		"request_seq": 1,
		"success":     true,
		"command":     "initialize",
		"body":        map[string]any{},
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := client.LaunchDebug(ctx, sessionID, "launch-timeout-1", DebugLaunchConfiguration{
		Name:    "test",
		Request: "launch",
	}); err != nil {
		t.Fatal(err)
	}
	cancelled, err := client.CancelDebugOperation(ctx, sessionID, "launch-timeout-1", DebugCancellationTimedOut)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.State != "failed" {
		t.Fatalf("state after launch timeout = %q, want failed", cancelled.State)
	}
	var sawFailed bool
	for _, ev := range cancelled.Events {
		if ev.Type == "operationFailed" && ev.OperationID == "launch-timeout-1" && ev.Code == "timedOut" {
			sawFailed = true
		}
	}
	if !sawFailed {
		t.Fatalf("missing launch timedOut event: %+v", cancelled.Events)
	}
}

func TestDebugCancelOperationIdempotentAndValidation(t *testing.T) {
	client := NewClient()
	ctx := debugContext(t)
	sessionID := "cancel-validation"
	startPausedDebugSessionForCancel(t, client, sessionID, false)

	unknownOp, err := client.CancelDebugOperation(ctx, sessionID, "never-started", DebugCancellationCancelled)
	if err != nil {
		t.Fatalf("unknown operationId on live session returned error: %v", err)
	}
	if len(unknownOp.Events) != 0 || len(unknownOp.OutboundFrames) != 0 {
		t.Fatalf("expected empty update for unknown operationId, got %+v", unknownOp)
	}

	if _, err := client.CancelDebugOperation(ctx, sessionID, "", DebugCancellationCancelled); err == nil {
		t.Fatal("expected error for empty operationId")
	}
	if _, err := client.CancelDebugOperation(ctx, "missing-session", "op-1", DebugCancellationCancelled); err == nil {
		t.Fatal("expected error for unknown sessionId")
	}
	if _, err := client.CancelDebugOperation(ctx, sessionID, "op-1", DebugCancellationReason("bogus")); err == nil {
		t.Fatal("expected error for invalid cancellation reason")
	}
}
