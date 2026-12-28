package pluginservice

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

func TestRunnerChildRequiresLiveSessionAndWorkspaceGeneration(t *testing.T) {
	r := newRuns(nil)
	owner := pluginhost.Caller{PluginID: "org.example.suite", SessionID: "session"}
	workspace := ContextRef{ContextID: "workspace", Generation: 4}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	unbind := r.bindTestRunner(ctx, "test-1", owner, workspace)
	defer unbind()
	next := workspace
	next.Generation++
	other := owner
	other.SessionID = "second-session"
	for _, input := range []struct {
		id      string
		caller  pluginhost.Caller
		context ContextRef
	}{
		{"test-1", owner, next}, {"test-1", other, workspace}, {"test-2", owner, workspace},
		{"test-1", pluginhost.Caller{PluginID: "org.example.other", SessionID: owner.SessionID}, workspace},
	} {
		if r.testRunnerContext(input.id, input.caller, input.context) != nil {
			t.Errorf("accepted unrelated child %+v", input)
		}
	}
	first := r.testRunnerContext("test-1", owner, workspace)
	if first == nil || first.Err() != nil {
		t.Fatal("runner is not live")
	}
	finish := r.bindTestRunner(ctx, "test-2", owner, workspace)
	second := r.testRunnerContext("test-2", owner, workspace)
	if second == nil {
		t.Fatal("other runner was not registered")
	}
	finish()
	if second.Err() == nil || r.testRunnerContext("test-2", owner, workspace) != nil || first.Err() != nil {
		t.Fatal("runner completion did not release exactly its own processes")
	}
	cancel()
	if first.Err() == nil || r.testRunnerContext("test-1", owner, workspace) != nil {
		t.Fatal("cancelled runner admitted a child")
	}
}

// Exercise a real process and the same decoder used by run/start.
func TestRunnerChildStopsWithItsTestInvocation(t *testing.T) {
	h := newRunHarness(t)
	active, ok := h.service.Contexts.ByPath(h.root)
	if !ok {
		t.Fatal("no workspace")
	}
	owner, ok := pluginhost.CallerFrom(callerContext(runFixturePlugin))
	if !ok {
		t.Fatal("no caller")
	}
	params := h.params(t, "sleep", map[string]any{"testRunID": "test-12"})
	start := func() {
		t.Helper()
		if _, err := respond(t, h.service, runFixturePlugin, "run/start", params); err == nil || err.Code != CodePreconditionFailed {
			t.Fatalf("inactive runner accepted: %v", err)
		}
		if ids := h.service.Runs.Active(); len(ids) != 0 {
			t.Fatalf("started orphan processes: %v", ids)
		}
	}
	start()
	finish := h.service.Runs.bindTestRunner(t.Context(), "test-12", owner, active.ContextRef)
	result, refusal := respond(t, h.service, runFixturePlugin, "run/start", params)
	id := startedRunID(t, result, refusal)
	finish()
	events := h.await(t, "test child to exit", func(e []RunEvent) bool { return exitedEvent(e) != nil })
	if events[0].TestRunID != "test-12" || exitedEvent(events).RunID != id {
		t.Fatalf("wrong test process %v", events)
	}
	start()
}
