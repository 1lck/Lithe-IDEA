package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const processViewPlugin = "dev.lithe.fixture.view-panel"

// processViewKernel is a kernel whose backend answers the calls that open a process view, which
// have a bound of their own.
type processViewKernel struct {
	*viewHostTestKernel
	open func(call viewInvocation, events chan core.BackendEvent)
}

func (k *processViewKernel) InvokePluginFunctionInContext(_ context.Context, sessionID, operation, _, function string, params, workspaceContext json.RawMessage, timeout int) (string, error) {
	if want := int(processViewTimeout / time.Millisecond); timeout != want {
		return "", fmt.Errorf("timeout = %d ms, want %d", timeout, want)
	}
	k.mu.Lock()
	events := k.sessions[sessionID]
	k.mu.Unlock()
	k.open(viewInvocation{session: sessionID, operation: operation, function: function, params: params, workspace: workspaceContext}, events)
	return operation, nil
}

// processViewOpen is what an open call tells the backend.
type processViewOpen struct {
	Event    string             `json:"event"`
	Instance string             `json:"instance"`
	Surface  ProcessViewSurface `json:"surface"`
	Language string             `json:"language"`
	Endpoint string             `json:"endpoint"`
}

func processViewService(t *testing.T, open func(call viewInvocation, events chan core.BackendEvent)) *Service {
	t.Helper()
	kernel := &processViewKernel{viewHostTestKernel: newViewHostTestKernel(), open: open}
	pluginRoot := t.TempDir()
	installViewHostPlugin(t, pluginRoot, processViewPlugin, "1.0.0", loadViewPanelManifestWithoutTools(t))
	service, err := Open(kernel, store.At(t.TempDir()), pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(processViewPlugin, true); err != nil {
		t.Fatal(err)
	}
	return service
}

func completed(call viewInvocation, events chan core.BackendEvent) {
	events <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation, Result: json.RawMessage(`{"value":null}`)}
}

// The backend is told what to show and where to connect, and the connection it opens is the one
// the host gets. The socket is private and gone once it is taken.
func TestOpenProcessViewHandsOverTheBackendsConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var told processViewOpen
	var call viewInvocation
	var private os.FileMode
	service := processViewService(t, func(received viewInvocation, events chan core.BackendEvent) {
		call = received
		if err := json.Unmarshal(received.params, &told); err != nil {
			t.Error(err)
		}
		if info, err := os.Stat(filepath.Dir(told.Endpoint)); err != nil {
			t.Error(err)
		} else {
			private = info.Mode().Perm()
		}
		conn, err := net.Dial("unix", told.Endpoint)
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() { _ = conn.Close() })
		if _, err := conn.Write([]byte("hello")); err != nil {
			t.Error(err)
		}
		completed(received, events)
	})
	workspace := service.Contexts.Open(t.TempDir())
	conn, err := service.OpenProcessView(ctx, ProcessViewRequest{
		PluginID: processViewPlugin, Function: "explorer.draw", Surface: ProcessViewSurface{ToolWindowID: "palette"},
		Workspace: workspace.Path, Language: "zh-Hans",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	greeting := make([]byte, 5)
	if _, err := conn.Read(greeting); err != nil || string(greeting) != "hello" {
		t.Fatalf("read %q, %v", greeting, err)
	}
	if told.Event != "open" || told.Instance == "" || told.Surface != (ProcessViewSurface{ToolWindowID: "palette"}) || told.Language != "zh-Hans" {
		t.Fatalf("told the backend %+v", told)
	}
	var reference ContextRef
	if err := json.Unmarshal(call.workspace, &reference); err != nil || reference.ContextID != workspace.ContextID || call.function != "explorer.draw" {
		t.Fatalf("called %s with %s, %v", call.function, call.workspace, err)
	}
	// Windows has no such bits: the user's own temporary directory is private there.
	if filepath.Separator == '/' && private != 0o700 {
		t.Fatalf("the socket's directory is open to others: %o", private)
	}
	if _, err := os.Stat(filepath.Dir(told.Endpoint)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the socket is left behind: %v", err)
	}
}

// A window of the application names no workspace, not even when one is open.
func TestOpenProcessViewOfTheApplicationHasNoWorkspace(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var call viewInvocation
	service := processViewService(t, func(received viewInvocation, events chan core.BackendEvent) {
		call = received
		completed(received, events)
	})
	service.Contexts.Open(t.TempDir())
	_, err := service.OpenProcessView(ctx, ProcessViewRequest{
		PluginID: processViewPlugin, Function: "explorer.draw", Surface: ProcessViewSurface{WindowID: "manager"}, Language: "en",
	})
	if !errors.Is(err, ErrProcessViewNotConnected) {
		t.Fatalf("a function that did not connect: %v", err)
	}
	if len(call.workspace) != 0 {
		t.Fatalf("a window of the application got the workspace %s", call.workspace)
	}
}

// A function that fails opens nothing, even when it connected first.
func TestOpenProcessViewReportsAFailedFunction(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	closed := make(chan error, 1)
	service := processViewService(t, func(call viewInvocation, events chan core.BackendEvent) {
		var told processViewOpen
		if err := json.Unmarshal(call.params, &told); err != nil {
			t.Error(err)
		}
		conn, err := net.Dial("unix", told.Endpoint)
		if err != nil {
			t.Error(err)
			return
		}
		go func() {
			_, err := conn.Read(make([]byte, 1))
			closed <- errors.Join(err, conn.Close())
		}()
		events <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation, Error: json.RawMessage(`{"code":"boom","message":"No palette is installed."}`)}
	})
	conn, err := service.OpenProcessView(ctx, ProcessViewRequest{PluginID: processViewPlugin, Function: "explorer.draw", Language: "en"})
	var failure *FunctionError
	if !errors.As(err, &failure) || failure.Message != "No palette is installed." || conn != nil {
		t.Fatalf("opened %v, %v", conn, err)
	}
	select {
	case err := <-closed:
		if err == nil {
			t.Fatal("the backend read something")
		}
	case <-ctx.Done():
		t.Fatal("the backend's connection stayed open")
	}
}

// An open view keeps its backend from being stopped for idleness; closing it ends that, once.
func TestAnOpenProcessViewHoldsTheBackend(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	service := processViewService(t, func(call viewInvocation, events chan core.BackendEvent) {
		var told processViewOpen
		if err := json.Unmarshal(call.params, &told); err != nil {
			t.Error(err)
		}
		conn, err := net.Dial("unix", told.Endpoint)
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() { _ = conn.Close() })
		completed(call, events)
	})
	conn, err := service.OpenProcessView(ctx, ProcessViewRequest{PluginID: processViewPlugin, Function: "explorer.draw", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	session := service.Host.Running(processViewPlugin)
	if session == nil {
		t.Fatal("no backend runs")
	}
	// The policy counts the backend as idle since long ago: only the view keeps it.
	service.Host.SetIdlePolicy(time.Nanosecond, nil)
	session.checkIdle()
	if service.Host.Running(processViewPlugin) != session {
		t.Fatal("the backend of an open window was stopped")
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	session.mu.Lock()
	open := session.openViews
	session.mu.Unlock()
	if open != 0 {
		t.Fatalf("%d views are open after the last one closed", open)
	}
	select {
	case <-session.done:
	case <-ctx.Done():
		t.Fatal("the backend kept running with no window open")
	}
}
