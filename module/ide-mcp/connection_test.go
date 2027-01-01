package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeHost struct {
	mu    sync.Mutex
	calls []object
}

func (f *fakeHost) methods() (map[string]bool, error) {
	available := map[string]bool{}
	for _, t := range inventory() {
		available[t.method] = true
	}
	return available, nil
}
func (f *fakeHost) call(ctx context.Context, method string, args object) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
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
	t.Cleanup(c.close)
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
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"lithe_definition","arguments":{"path":"a.c","line":1,"column":2}}}`,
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
		if init.ID != 1 || !strings.Contains(init.Result.Instructions, "lithe_check_changes") || len(list.Result.Tools) != 17 || reply.ID != 3 || reply.Result.IsError {
			t.Fatal("unexpected initialization, tool exposure, or result")
		}
		if (format == "structured") != (reply.Result.StructuredContent != nil) {
			t.Fatal("wrong content format")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.calls) != 2 || h.calls[0]["kind"] != "definition" || h.calls[0]["context"] != c.workspace.reference {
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
		{"lithe_check_changes", object{"path": "../outside"}, "INVALID_ARGUMENTS"},
		{"lithe_definition", object{"path": "a.c", "line": json.Number("0"), "column": json.Number("1")}, "INVALID_ARGUMENTS"},
		{"lithe_check_changes", object{"path": "a.c", "waitMilliseconds": json.Number("5001")}, "INVALID_ARGUMENTS"},
		{"lithe_operation_output", object{"operationID": "a", "cursor": "x", "tailLines": json.Number("5")}, "INVALID_ARGUMENTS"},
		{"lithe_diagnostics", object{"context": object{}}, "INVALID_ARGUMENTS"},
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
