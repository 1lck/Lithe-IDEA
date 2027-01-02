package workbench

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func startWorkspaceActionClient(t *testing.T) (*project, func(string, any) json.RawMessage) {
	t.Helper()
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, _ := workspaceActionProject(t, h)
	return p, connectWorkspaceActionClient(t, h, p)
}

// Drive the same public actions as an authorized workspace plugin, and
// retain the original reference across project close and reopen.
func connectWorkspaceActionClient(t *testing.T, h *harness, p *project) func(string, any) json.RawMessage {
	t.Helper()
	conn := &workspaceAccess{workspaceKey: p.root, ref: p.pluginContext}
	return func(method string, args any) json.RawMessage {
		t.Helper()
		result := workspaceActionCall(t, h, conn, method, args)
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
}

func TestWorkspaceActionRejectsStaleGeneration(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, conn := workspaceActionProject(t, h)
	conn.ref.Generation++
	if code := workspaceActionFailureCode(workspaceActionCall(t, h, conn, "operations/list", nil)); code != "WORKSPACE_CLOSED" {
		t.Fatalf("stale context returned %q for %q", code, p.root)
	}
}

func TestWorkspaceActionCancelledWindowAction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app := &App{project: &project{root: "project"}}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		// Hold the window queue until the dispatch deadline passes in virtual time.
		result := app.onWorkspaceProject(ctx, &workspaceAccess{workspaceKey: "project"}, func(*project) any {
			t.Fatal("the window executed a cancelled action")
			return nil
		})
		if code := workspaceActionFailureCode(result); code != "TIMEOUT" {
			t.Fatalf("cancelled dispatch returned %q", code)
		}
		app.drain()
	})
}
