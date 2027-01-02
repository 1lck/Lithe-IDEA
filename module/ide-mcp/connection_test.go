package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

type fakeHost struct {
	mu          sync.Mutex
	calls       []object
	calledNames []string
	withRetain  bool
	nextErr     error
	onCall      func(context.Context, string, object) (json.RawMessage, error)
}

func (f *fakeHost) methods() (map[string]bool, error) {
	available := map[string]bool{}
	for _, t := range inventory() {
		if t.method != "" {
			available[t.method] = true
		}
	}
	if f.withRetain {
		available["workspace/retain"] = true
	}
	return available, nil
}
func (f *fakeHost) call(ctx context.Context, method string, args object) (json.RawMessage, error) {
	f.mu.Lock()
	f.calledNames = append(f.calledNames, method)
	if method != "workspace/retain" && method != "subscriptions/dispose" {
		f.calls = append(f.calls, args)
	}
	hook := f.onCall
	if hook == nil && f.nextErr != nil {
		err := f.nextErr
		f.nextErr = nil
		f.mu.Unlock()
		return nil, err
	}
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx, method, args)
	}
	if method == "workspace/retain" {
		return json.Marshal(object{"subscriptionID": "lease-1"})
	}
	if method == "subscriptions/dispose" {
		return json.Marshal(object{})
	}
	return json.Marshal(object{"method": method, "sample": "one-copy-only"})
}
func openTest(t *testing.T) (*connection, *fakeHost, *bridge) {
	t.Helper()
	dir := t.TempDir()
	host := new(fakeHost)
	c, err := openConnection(dir, workspace{reference{"test", 7}, "project", dir}, host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.close(); err != nil {
			t.Error(err)
		}
	})
	b, err := newBridge(c.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.client.CloseIdleConnections)
	return c, host, b
}

func TestRealLoopbackAndStdio(t *testing.T) {
	c, h, b := openTest(t)
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"lithe_build_inspect","arguments":{}}}`,
	}
	for _, format := range []string{"structured", "text"} {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		var out bytes.Buffer
		err := serveStdio(ctx, b, format, strings.NewReader(strings.Join(requests, "\n")), &out)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(out.String(), "one-copy-only"); n != 1 {
			t.Fatalf("response copies: %d", n)
		}
		dec := json.NewDecoder(&out)
		var init, list, reply struct {
			ID     int
			Result struct {
				Instructions      string
				Tools             []struct{ Name string }
				Content           []struct{ Text string }
				StructuredContent json.RawMessage
				IsError           bool
			}
		}
		for _, r := range []any{&init, &list, &reply} {
			if err := dec.Decode(r); err != nil {
				t.Fatal(err)
			}
		}
		if init.ID != 1 || !strings.Contains(init.Result.Instructions, "connected project") || len(list.Result.Tools) != 17 || reply.ID != 3 || reply.Result.IsError {
			t.Fatal("unexpected initialization, tool exposure, or result")
		}
		if (format == "structured") != (reply.Result.StructuredContent != nil) {
			t.Fatal("wrong content format")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.calls) != 2 || h.calls[0]["context"] != c.workspace.reference {
		t.Fatalf("bad host projection %+v", h.calls)
	}
}

func TestIndependentGrantsAndValidation(t *testing.T) {
	c, h, _ := openTest(t)
	for _, tc := range []struct {
		name string
		args object
		want string
	}{
		{"lithe_run_start", object{}, "PERMISSION_DENIED"},
		{"lithe_build_configure", object{}, "PERMISSION_DENIED"},
		{"lithe_operation_output", object{}, "INVALID_ARGUMENTS"},
		{"lithe_operation_output", object{"operationID": "   "}, "INVALID_ARGUMENTS"},
		{"lithe_build_inspect", object{"context": object{}}, "INVALID_ARGUMENTS"},
		{"lithe_build_inspect", object{"section": "projects"}, "INVALID_ARGUMENTS"},
		{"lithe_build_inspect", object{"projectID": "app"}, "INVALID_ARGUMENTS"},
		{"lithe_build_inspect", object{"limit": json.Number("101")}, "INVALID_ARGUMENTS"},
		{"lithe_operation_output", object{"operationID": "a", "cursor": "p", "level": "error"}, "INVALID_ARGUMENTS"},
		{"lithe_operation_output", object{"operationID": "a", "tailLines": json.Number("0")}, "INVALID_ARGUMENTS"},
		{"lithe_diagnostics", object{"path": "../secret.java"}, "INVALID_ARGUMENTS"},
		{"lithe_diagnostics", object{"operationID": "   "}, "INVALID_ARGUMENTS"},
		{"lithe_check_changes", object{}, "INVALID_ARGUMENTS"},
		{"lithe_check_changes", object{"path": "/abs.java"}, "INVALID_ARGUMENTS"},
		{"lithe_definition", object{"path": "src/a.go", "line": json.Number("0"), "column": json.Number("1")}, "INVALID_ARGUMENTS"},
		{"lithe_symbols", object{"query": "   "}, "INVALID_ARGUMENTS"},
		{"lithe_sessions_read", object{}, "NOT_SUPPORTED"},
	} {
		got := c.invoke(t.Context(), call{tc.name, tc.args})
		data, _ := json.Marshal(got)
		if !strings.Contains(string(data), tc.want) {
			t.Fatalf("%s: %s", tc.name, data)
		}
	}
	if len(h.calls) != 0 {
		t.Fatal("rejected request reached host")
	}
	configureCall := call{"lithe_build_configure", object{"instanceID": "a", "optionID": "x", "value": nil}}
	runCall := call{"lithe_run_start", object{"configurationID": "x"}}
	c.allow(grants{Configure: true})
	c.invoke(t.Context(), configureCall)
	c.invoke(t.Context(), runCall)
	c.allow(grants{Execute: true})
	c.invoke(t.Context(), configureCall)
	c.invoke(t.Context(), runCall)
	if len(h.calls) != 2 || h.calls[0]["optionID"] != "x" || h.calls[1]["configurationID"] != "x" {
		t.Fatalf("grants leaked %+v", h.calls)
	}
}

func TestDescriptorLifetime(t *testing.T) {
	c, h, b := openTest(t)
	if strings.Contains(c.clientConfiguration("test", false), c.key) {
		t.Fatal("token in configuration")
	}
	if _, err := openConnection(c.workspace.Root, c.workspace, h); err == nil {
		t.Fatal("a second backend stole the connection")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	for _, origin := range []string{"", "https://example.invalid"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
			req.Header.Set("Authorization", "Bearer "+c.key)
		}
		r, err := b.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatal("expected refusal")
		}
	}
	c.close()
	if _, err := os.Stat(c.path); !os.IsNotExist(err) {
		t.Fatal("descriptor survived close")
	}
	next, err := openConnection(c.workspace.Root, c.workspace, h)
	if err != nil {
		t.Fatal(err)
	}
	defer next.close()
	if !filepath.IsAbs(next.path) || next.key == c.key || b.send(ctx, call{Name: "tools/list"}) != nil {
		t.Fatal("old connection still usable")
	}
}

// Verify every original tool against all four combinations. The host fixture
// only records requests and never launches project code.
func TestProjectWorkflowGrants(t *testing.T) {
	c, h, _ := openTest(t)
	for _, g := range []grants{{}, {Configure: true}, {Execute: true}, {Configure: true, Execute: true}} {
		c.allow(g)
		for _, test := range []struct {
			name, method string
			args         object
			allowed      bool
		}{
			{"lithe_project_inspect", "", object{}, true},
			{"lithe_build_inspect", "build/inspect", object{}, true},
			{"lithe_build_reload", "build/reload", object{"instanceID": "b"}, g.Execute},
			{"lithe_build_configure", "build/setOption", object{"instanceID": "b", "optionID": "x", "value": nil}, g.Configure},
			{"lithe_build_execute", "build/execute", object{"instanceID": "b", "taskID": "build"}, g.Execute},
			{"lithe_run_list", "run/listConfigurations", object{}, true},
			{"lithe_run_start", "run/startConfiguration", object{"configurationID": "run"}, g.Execute},
			{"lithe_run_restart", "run/restartOperation", object{"operationID": "id"}, g.Execute},
			{"lithe_operations_list", "operations/list", object{}, true},
			{"lithe_operation_output", "operations/readOutput", object{"operationID": "id"}, true},
			{"lithe_operation_stop", "operations/stop", object{"operationID": "id"}, g.Execute},
			{"lithe_diagnostics", "diagnostics/read", object{"operationID": "id", "path": "src/App.java"}, true},
			{"lithe_check_changes", "diagnostics/checkDocument", object{"path": "src/App.java"}, true},
			{"lithe_definition", "symbols/query", object{"path": "src/App.java", "line": json.Number("1"), "column": json.Number("1")}, true},
			{"lithe_references", "symbols/query", object{"path": "src/App.java", "line": json.Number("1"), "column": json.Number("1")}, true},
			{"lithe_symbols", "symbols/query", object{"query": "Main"}, true},
			{"lithe_outline", "symbols/query", object{"path": "src/App.java"}, true},
		} {
			before := len(h.calls)
			data, err := json.Marshal(c.invoke(t.Context(), call{test.name, test.args}))
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Method      string
				Error       struct{ Code string }
				Permissions grants
				Tools       []string
			}
			if err := json.Unmarshal(data, &result); err != nil {
				t.Fatal(err)
			}
			if !test.allowed {
				if result.Error.Code != "PERMISSION_DENIED" || len(h.calls) != before {
					t.Fatalf("%s bypassed %+v", test.name, g)
				}
				continue
			}
			if result.Error.Code != "" || result.Method != test.method {
				t.Fatalf("%s: %s", test.name, data)
			}
			if test.method == "" {
				if result.Permissions != g || len(result.Tools) != 17 || len(h.calls) != before {
					t.Fatal("wrong project metadata")
				}
			} else if len(h.calls) != before+1 || h.calls[before]["context"] != c.workspace.reference {
				t.Fatalf("missing or wrong context for %s", test.method)
			}
		}
	}
}

type codedError struct{ code string }

func (e codedError) Error() string { return e.code }
func (e codedError) Code() string  { return e.code }

func TestBuildExecuteModelTaskAndValidation(t *testing.T) {
	c, h, _ := openTest(t)
	c.allow(grants{Execute: true})

	for _, tool := range inventory() {
		if tool.name == "lithe_build_execute" {
			if len(tool.required) != 1 || tool.required[0] != "instanceID" {
				t.Fatalf("lithe_build_execute required = %v, want [instanceID]", tool.required)
			}
		}
	}
	for _, bad := range []object{
		{"instanceID": "b"},
		{"instanceID": "b", "taskID": "build", "modelTaskID": "compile"},
		{"instanceID": "b", "modelTaskID": "compile", "targetID": "app"},
	} {
		data, _ := json.Marshal(c.invoke(t.Context(), call{"lithe_build_execute", bad}))
		if !strings.Contains(string(data), "INVALID_ARGUMENTS") {
			t.Fatalf("args %v returned %s, want INVALID_ARGUMENTS", bad, data)
		}
	}
	if len(h.calls) != 0 {
		t.Fatalf("invalid build/execute calls reached host: %+v", h.calls)
	}
	data, _ := json.Marshal(c.invoke(t.Context(), call{"lithe_build_execute", object{"instanceID": "b", "modelTaskID": "compile"}}))
	if strings.Contains(string(data), `"error"`) || len(h.calls) != 1 || h.calls[0]["modelTaskID"] != "compile" {
		t.Fatalf("modelTaskID-only call failed: %s, calls=%+v", data, h.calls)
	}
}

func TestHostFailureCodeMapping(t *testing.T) {
	c, h, _ := openTest(t)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{codedError{"plugin.host.contextExpired"}, "WORKSPACE_CLOSED"},
		{codedError{lithe.CodeSessionClosed}, "WORKSPACE_CLOSED"},
		{codedError{"plugin.host.permissionDenied"}, "PERMISSION_DENIED"},
		{errors.New("boom"), "OPERATION_FAILED"},
	} {
		h.mu.Lock()
		h.nextErr = tc.err
		h.mu.Unlock()
		data, _ := json.Marshal(c.invoke(t.Context(), call{"lithe_build_inspect", object{}}))
		if !strings.Contains(string(data), `"`+tc.want+`"`) {
			t.Fatalf("%v mapped to %s, want %s", tc.err, data, tc.want)
		}
	}
}

func TestStdioStructuredErrorsAndExtensions(t *testing.T) {
	withMsg := response(json.RawMessage(`{"error":{"code":"LAUNCH_FAILED","message":"executable missing"}}`), "structured")
	content := withMsg["content"].([]object)
	if withMsg["isError"] != true || len(content) != 1 || content[0]["text"] != "LAUNCH_FAILED: executable missing" {
		t.Fatalf("structured error with message = %+v", withMsg)
	}
	codeOnly := response(json.RawMessage(`{"error":{"code":"PERMISSION_DENIED"}}`), "structured")
	content = codeOnly["content"].([]object)
	if codeOnly["isError"] != true || len(content) != 1 || content[0]["text"] != "PERMISSION_DENIED" {
		t.Fatalf("structured error without message = %+v", codeOnly)
	}

	_, _, b := openTest(t)
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lithe_project_inspect","arguments":{},"task":{"ttl":5000}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"lithe_project_inspect","arguments":[]}}`,
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var out bytes.Buffer
	if err := serveStdio(ctx, b, "structured", strings.NewReader(strings.Join(requests, "\n")), &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var okReply, badReply struct {
		ID     int
		Result object
		Error  *struct{ Code int }
	}
	if err := dec.Decode(&okReply); err != nil {
		t.Fatal(err)
	}
	if err := dec.Decode(&badReply); err != nil {
		t.Fatal(err)
	}
	if okReply.ID != 1 || okReply.Error != nil || okReply.Result["isError"] != false {
		t.Fatalf("2025-11-25 extension field rejected: %+v", okReply)
	}
	if badReply.ID != 2 || badReply.Error == nil || badReply.Error.Code != -32602 {
		t.Fatalf("non-object arguments accepted: %+v", badReply)
	}
}

func TestEmbeddedTranslationsIncludeConfigureHelp(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		m := labels(lang)
		for _, key := range []string{"help", "configureHelp", "executeHelp"} {
			if strings.TrimSpace(m[key]) == "" {
				t.Fatalf("%s missing %s translation", lang, key)
			}
		}
	}
}

func TestGrantTogglePreservesReadOnlyAndCancelsMutatingWithPermissionDenied(t *testing.T) {
	c, h, _ := openTest(t)
	c.allow(grants{Execute: true})

	readStarted := make(chan struct{})
	releaseRead := make(chan struct{})
	execStarted := make(chan struct{})
	h.mu.Lock()
	h.onCall = func(ctx context.Context, method string, _ object) (json.RawMessage, error) {
		switch method {
		case "build/inspect":
			close(readStarted)
			select {
			case <-releaseRead:
				return json.Marshal(object{"ok": true})
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		case "run/startConfiguration":
			close(execStarted)
			<-ctx.Done()
			return nil, ctx.Err()
		default:
			return json.Marshal(object{"method": method})
		}
	}
	h.mu.Unlock()

	readRes := make(chan any, 1)
	execRes := make(chan any, 1)
	go func() { readRes <- c.invoke(t.Context(), call{"lithe_build_inspect", object{}}) }()
	go func() { execRes <- c.invoke(t.Context(), call{"lithe_run_start", object{"configurationID": "app"}}) }()

	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for _, ch := range []chan struct{}{readStarted, execStarted} {
		select {
		case <-ch:
		case <-deadline.C:
			t.Fatal("in-flight calls did not reach host in time")
		}
	}

	c.allow(grants{})

	select {
	case got := <-execRes:
		data, _ := json.Marshal(got)
		if !strings.Contains(string(data), `"PERMISSION_DENIED"`) {
			t.Fatalf("grant toggle on mutating call returned %s, want PERMISSION_DENIED", data)
		}
	case <-deadline.C:
		t.Fatal("mutating call did not cancel after grant toggle")
	}

	close(releaseRead)
	select {
	case got := <-readRes:
		data, _ := json.Marshal(got)
		if !strings.Contains(string(data), `"ok":true`) {
			t.Fatalf("read-only call disrupted by grant toggle: %s", data)
		}
	case <-deadline.C:
		t.Fatal("read-only call did not finish after release")
	}

	// Workspace close/revocation cancels both read-only and mutating calls with WORKSPACE_CLOSED.
	c.allow(grants{Execute: true})
	readStarted2 := make(chan struct{})
	execStarted2 := make(chan struct{})
	h.mu.Lock()
	h.onCall = func(ctx context.Context, method string, _ object) (json.RawMessage, error) {
		switch method {
		case "build/inspect":
			close(readStarted2)
		case "run/startConfiguration":
			close(execStarted2)
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	h.mu.Unlock()

	readRes2 := make(chan any, 1)
	execRes2 := make(chan any, 1)
	go func() { readRes2 <- c.invoke(t.Context(), call{"lithe_build_inspect", object{}}) }()
	go func() { execRes2 <- c.invoke(t.Context(), call{"lithe_run_start", object{"configurationID": "app"}}) }()

	for _, ch := range []chan struct{}{readStarted2, execStarted2} {
		select {
		case <-ch:
		case <-deadline.C:
			t.Fatal("second wave in-flight calls did not reach host in time")
		}
	}

	c.close()

	for name, ch := range map[string]chan any{"read": readRes2, "execute": execRes2} {
		select {
		case got := <-ch:
			data, _ := json.Marshal(got)
			if !strings.Contains(string(data), `"WORKSPACE_CLOSED"`) {
				t.Fatalf("workspace close on %s call returned %s, want WORKSPACE_CLOSED", name, data)
			}
		case <-deadline.C:
			t.Fatalf("%s call did not cancel after workspace close", name)
		}
	}
}

func TestWorkspaceRetainLeaseAcquiredAndDisposed(t *testing.T) {
	dir := t.TempDir()
	host := &fakeHost{withRetain: true}
	c, err := openConnection(dir, workspace{reference{"retain", 4}, "project", dir}, host)
	if err != nil {
		t.Fatal(err)
	}
	host.mu.Lock()
	retained := len(host.calledNames) == 1 && host.calledNames[0] == "workspace/retain"
	host.mu.Unlock()
	if !retained || c.lease != "lease-1" {
		t.Fatalf("workspace/retain not acquired: calls=%v lease=%q", host.calledNames, c.lease)
	}
	c.close()
	c.close()
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.calledNames) != 2 || host.calledNames[1] != "subscriptions/dispose" {
		t.Fatalf("workspace lease not disposed once on close: %v", host.calledNames)
	}
}

func TestLeaseDisposalRetriesBeforeReopening(t *testing.T) {
	dir := t.TempDir()
	ws := workspace{reference{"retry", 7}, "project", dir}
	h := &fakeHost{withRetain: true}
	c, err := openConnection(dir, ws, h)
	if err != nil {
		t.Fatal(err)
	}
	h.nextErr = errors.New("temporary disposal failure")
	if err := c.close(); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if strings.Join(h.calledNames, ",") != "workspace/retain,subscriptions/dispose,subscriptions/dispose" {
		t.Fatalf("lease not retried: %v", h.calledNames)
	}
}

func TestEnableRepairsUnacknowledgedLease(t *testing.T) {
	dir := t.TempDir()
	ws := workspace{reference{"retry", 2}, "project", dir}
	m := module{state: dir}
	h := &fakeHost{withRetain: true}
	if err := m.enable(ws, h); err != nil {
		t.Fatal(err)
	}
	path := m.active.path
	h.onCall = func(context.Context, string, object) (json.RawMessage, error) {
		return nil, errors.New("temporarily offline")
	}
	if err := m.disable(); err == nil || m.active != nil || m.pendingLease != "lease-1" {
		t.Fatalf("disable: %v, pending %q", err, m.pendingLease)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("live descriptor: %v", err)
	}
	if err := m.enable(ws, h); err == nil || m.active != nil {
		t.Fatalf("unexpected enable: %v", err)
	}
	h.onCall = nil
	if err := m.enable(ws, h); err != nil {
		t.Fatal(err)
	}
	defer m.disable()
	if m.pendingLease != "" || h.calledNames[len(h.calledNames)-2] != "subscriptions/dispose" {
		t.Fatal(h.calledNames)
	}
}
