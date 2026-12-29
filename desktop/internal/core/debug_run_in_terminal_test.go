package core

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestDebugRunInTerminalFollowsSharedFixture(t *testing.T) {
	var fixture struct {
		AdapterRequest  map[string]any            `json:"adapterRequest"`
		ExpectedRequest DebugRunInTerminalRequest `json:"expectedRequest"`
		SuccessResponse struct {
			ProcessID      *int64 `json:"processId"`
			ShellProcessID *int64 `json:"shellProcessId"`
		} `json:"successResponse"`
		ExpectedSuccessBody map[string]any `json:"expectedSuccessBody"`
		FailureMessage      string         `json:"failureMessage"`
	}
	if err := json.Unmarshal(readDebugFixture(t, "run-in-terminal-v1.json"), &fixture); err != nil {
		t.Fatal(err)
	}

	ctx := debugContext(t)
	client := NewClient()
	const sessionID = "run-in-terminal-fixture"
	created, err := client.CreateDebugSession(ctx, DebugCreateSessionRequest{
		SessionID:                    sessionID,
		AdapterID:                    "test-run-in-terminal",
		RootPath:                     t.TempDir(),
		SupportsRunInTerminalRequest: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = client.DestroyDebugSession(ctx, sessionID) })

	if len(created.OutboundFrames) != 1 {
		t.Fatalf("create outbound frames = %d, want 1", len(created.OutboundFrames))
	}
	initMsg := decodeDAPFrameForTest(t, created.OutboundFrames[0])
	initArgs, _ := initMsg["arguments"].(map[string]any)
	if got, _ := initArgs["supportsRunInTerminalRequest"].(bool); !got {
		t.Fatalf("initialize supportsRunInTerminalRequest = %v, want true", initArgs["supportsRunInTerminalRequest"])
	}

	// Complete initialize so the session is ready for reverse requests.
	initReply := encodeDAPFrameForTest(t, map[string]any{
		"seq":         1,
		"type":        "response",
		"request_seq": initMsg["seq"],
		"success":     true,
		"command":     "initialize",
		"body":        map[string]any{},
	})
	if _, err := client.ReceiveDebug(ctx, sessionID, initReply); err != nil {
		t.Fatal(err)
	}

	received, err := client.ReceiveDebug(ctx, sessionID, encodeDAPFrameForTest(t, fixture.AdapterRequest))
	if err != nil {
		t.Fatal(err)
	}
	var reqEvent *DebugEvent
	for i := range received.Events {
		if received.Events[i].Type == "runInTerminalRequested" {
			reqEvent = &received.Events[i]
			break
		}
	}
	if reqEvent == nil || reqEvent.RunInTerminal == nil {
		t.Fatalf("missing runInTerminalRequested event: %+v", received.Events)
	}
	if reqEvent.StartDebugging != nil {
		t.Fatalf("runInTerminalRequested unexpectedly populated StartDebugging: %+v", reqEvent.StartDebugging)
	}
	if reqEvent.RequestID == "" {
		t.Fatal("runInTerminalRequested missing requestId")
	}
	if !reflect.DeepEqual(*reqEvent.RunInTerminal, fixture.ExpectedRequest) {
		t.Fatalf("decoded request = %+v, want %+v", *reqEvent.RunInTerminal, fixture.ExpectedRequest)
	}

	// Invalid process IDs are rejected by Core before removing the pending request.
	for _, badPID := range []int64{0, -1, int64(math.MaxInt32) + 1} {
		pid := badPID
		_, err := client.DebugRunInTerminalResponse(ctx, DebugRunInTerminalResponse{
			SessionID: sessionID,
			RequestID: reqEvent.RequestID,
			Success:   true,
			ProcessID: &pid,
		})
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("bad pid %d error = %v, want %s", badPID, err, CodeInvalidRequest)
		}
	}

	// The reply still reaches the pending request when the window loses
	// its workspace attachment before the terminal returns its PID.
	detached := WithRemoteWorkspace(ctx, NewRemoteWorkspace("/cache/remote/repo", "/srv/repo", nil))
	replied, err := client.DebugRunInTerminalResponse(detached, DebugRunInTerminalResponse{
		SessionID:      sessionID,
		RequestID:      reqEvent.RequestID,
		Success:        true,
		ProcessID:      fixture.SuccessResponse.ProcessID,
		ShellProcessID: fixture.SuccessResponse.ShellProcessID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(replied.OutboundFrames) != 1 {
		t.Fatalf("reply outbound frames = %d, want 1", len(replied.OutboundFrames))
	}
	dapReply := decodeDAPFrameForTest(t, replied.OutboundFrames[0])
	if dapReply["type"] != "response" || dapReply["command"] != "runInTerminal" || dapReply["success"] != true {
		t.Fatalf("unexpected DAP reply: %+v", dapReply)
	}
	if int64(dapReply["request_seq"].(float64)) != int64(fixture.AdapterRequest["seq"].(float64)) {
		t.Fatalf("request_seq = %v, want %v", dapReply["request_seq"], fixture.AdapterRequest["seq"])
	}
	if !reflect.DeepEqual(dapReply["body"], fixture.ExpectedSuccessBody) {
		t.Fatalf("reply body = %+v, want %+v", dapReply["body"], fixture.ExpectedSuccessBody)
	}

	// Duplicate completions are safely ignored by Core.
	dup, err := client.DebugRunInTerminalResponse(ctx, DebugRunInTerminalResponse{
		SessionID: sessionID,
		RequestID: reqEvent.RequestID,
		Success:   true,
		ProcessID: fixture.SuccessResponse.ProcessID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dup.OutboundFrames) != 0 {
		t.Fatalf("duplicate reply emitted %d frames, want 0", len(dup.OutboundFrames))
	}

	// Verify failure response carries failureMessage and shellProcessId works.
	shellReq := map[string]any{
		"seq":     45,
		"type":    "request",
		"command": "runInTerminal",
		"arguments": map[string]any{
			"kind": "integrated",
			"cwd":  "/workspace",
			"args": []string{"echo hi"},
		},
	}
	received2, err := client.ReceiveDebug(ctx, sessionID, encodeDAPFrameForTest(t, shellReq))
	if err != nil {
		t.Fatal(err)
	}
	var reqID2 string
	for _, ev := range received2.Events {
		if ev.Type == "runInTerminalRequested" {
			reqID2 = ev.RequestID
		}
	}
	if reqID2 == "" {
		t.Fatalf("missing second runInTerminalRequested event: %+v", received2.Events)
	}
	failed, err := client.DebugRunInTerminalResponse(ctx, DebugRunInTerminalResponse{
		SessionID: sessionID,
		RequestID: reqID2,
		Success:   false,
		Message:   fixture.FailureMessage,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(failed.OutboundFrames) != 1 {
		t.Fatalf("failure outbound frames = %d, want 1", len(failed.OutboundFrames))
	}
	dapFail := decodeDAPFrameForTest(t, failed.OutboundFrames[0])
	if dapFail["success"] != false || dapFail["message"] != fixture.FailureMessage {
		t.Fatalf("unexpected failure reply: %+v", dapFail)
	}

	shellReq2 := map[string]any{
		"seq":     46,
		"type":    "request",
		"command": "runInTerminal",
		"arguments": map[string]any{
			"kind":                        "integrated",
			"cwd":                         "/workspace",
			"args":                        []string{"echo hi"},
			"argsCanBeInterpretedByShell": true,
		},
	}
	received3, err := client.ReceiveDebug(ctx, sessionID, encodeDAPFrameForTest(t, shellReq2))
	if err != nil {
		t.Fatal(err)
	}
	var reqID3 string
	for _, ev := range received3.Events {
		if ev.Type == "runInTerminalRequested" {
			reqID3 = ev.RequestID
		}
	}
	shellPID := int64(5151)
	replied3, err := client.DebugRunInTerminalResponse(ctx, DebugRunInTerminalResponse{
		SessionID:      sessionID,
		RequestID:      reqID3,
		Success:        true,
		ShellProcessID: &shellPID,
	})
	if err != nil {
		t.Fatal(err)
	}
	dapShell := decodeDAPFrameForTest(t, replied3.OutboundFrames[0])
	if !reflect.DeepEqual(dapShell["body"], map[string]any{"shellProcessId": float64(5151)}) {
		t.Fatalf("shell reply body = %+v, want shellProcessId=5151", dapShell["body"])
	}
}

func TestDebugEventUnmarshalDispatchesRequestFieldByType(t *testing.T) {
	var child DebugEvent
	if err := json.Unmarshal([]byte(`{"sequence":1,"type":"startDebuggingRequested","requestId":"r1","request":{"request":"launch","configuration":{"port":9}}}`), &child); err != nil {
		t.Fatal(err)
	}
	if child.StartDebugging == nil || child.StartDebugging.Request != "launch" || child.RunInTerminal != nil {
		t.Fatalf("startDebuggingRequested decoded = %+v", child)
	}
	if got := child.StartDebugging.Configuration["port"]; got != float64(9) {
		t.Fatalf("configuration port = %v, want 9", got)
	}

	var term DebugEvent
	if err := json.Unmarshal([]byte(`{"sequence":2,"type":"runInTerminalRequested","requestId":"r2","request":{"kind":"integrated","cwd":"/tmp","args":["/bin/echo","ok"],"environment":[],"argsCanBeInterpretedByShell":false}}`), &term); err != nil {
		t.Fatal(err)
	}
	if term.RunInTerminal == nil || term.RunInTerminal.Kind != DebugRunInTerminalIntegrated || term.StartDebugging != nil {
		t.Fatalf("runInTerminalRequested decoded = %+v", term)
	}

	// Null request clears both pointers.
	if err := json.Unmarshal([]byte(`{"sequence":3,"type":"runInTerminalRequested","request":null}`), &term); err != nil {
		t.Fatal(err)
	}
	if term.RunInTerminal != nil || term.StartDebugging != nil {
		t.Fatalf("null request left pointers set: %+v", term)
	}
}
