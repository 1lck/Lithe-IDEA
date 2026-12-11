package pluginbackend

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// loggedFact is one fact the runner handed to its sink.
type loggedFact struct {
	level  core.LogLevel
	event  string
	fields map[string]any
}

// factRecorder collects the facts a runner forwards; the runner calls it on the goroutine
// that serves or stops the session, which is the test's own here.
type factRecorder struct{ facts []loggedFact }

func (r *factRecorder) record(level core.LogLevel, event string, fields map[string]any) {
	r.facts = append(r.facts, loggedFact{level: level, event: event, fields: fields})
}

// TestServeForwardsEveryLogFactOnce checks that Serve hands each catalog fact Core attached
// to a runtime event to the sink exactly once, whatever the event's type, the exit included;
// that an event without a fact, or whose fact Core could not prepare, forwards nothing; and
// that numbers reach the sink as written rather than rounded through float64.
func TestServeForwardsEveryLogFactOnce(t *testing.T) {
	kernel := &fakeKernel{events: [][]core.BackendEvent{{
		{Type: "log", Event: "lsp.stderr.received", Level: "DEBUG", Fields: json.RawMessage(`{"text":"warming up","bytes":9007199254740993}`)},
		{Type: "log", Message: "a line Core kept only for the v1 log"},
		{Type: "stateChanged", State: "running", Event: "lsp.session.updated", Level: "INFO"},
		{Type: "log", Level: "WARN", Fields: json.RawMessage(`{"text":"no id"}`)},
		{Type: "log", Event: "lsp.message.logged", Level: "INFO", Fields: json.RawMessage(`not json`)},
	}, {
		{Type: "stateChanged", State: "stopped", Event: "lsp.session.failed", Level: "ERROR", Fields: json.RawMessage(`{"stage":"exit"}`)},
	}}}
	facts := &factRecorder{}
	runner := New(kernel, echoServices(t))
	runner.SetLogFacts(facts.record)
	if err := runner.Serve(context.Background(), Session{ID: "session-1"}, nil); err != nil {
		t.Fatalf("serve: %v", err)
	}

	want := []loggedFact{
		{level: core.LevelDebug, event: "lsp.stderr.received", fields: map[string]any{"text": "warming up", "bytes": json.Number("9007199254740993")}},
		{level: core.LevelInfo, event: "lsp.session.updated", fields: map[string]any{}},
		{level: core.LevelError, event: "lsp.session.failed", fields: map[string]any{"stage": "exit"}},
	}
	if len(facts.facts) != len(want) {
		t.Fatalf("forwarded %d facts, want %d: %+v", len(facts.facts), len(want), facts.facts)
	}
	for i, got := range facts.facts {
		if got.level != want[i].level || got.event != want[i].event || !sameFields(got.fields, want[i].fields) {
			t.Fatalf("fact %d = %+v, want %+v", i, got, want[i])
		}
	}
}

// TestStopForwardsTheLastFactsItWaitsThrough checks that StopAndDispose waits on
// lsp.stopServer until Core reports disposable, never probes DestroyPluginBackend
// or WaitBackendEvents beforehand, and forwards all catalog facts returned in the
// destroy receipt once.
func TestStopForwardsTheLastFactsItWaitsThrough(t *testing.T) {
	kernel := &stoppingKernel{
		t: t,
		tail: []core.BackendEvent{
			{Type: "log", Event: "lsp.stderr.received", Level: "DEBUG", Fields: json.RawMessage(`{"text":"goodbye"}`)},
			{Type: "stateChanged", State: "stopped", Event: "lsp.session.updated", Level: "INFO", Fields: json.RawMessage(`{"state":"stopped"}`)},
		},
	}
	facts := &factRecorder{}
	runner := New(kernel, nil)
	runner.SetLogFacts(facts.record)
	if err := runner.Stop(context.Background(), Session{ID: "session-1"}); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if kernel.stopStep != 2 || kernel.destroyCalls != 1 || kernel.waitCalls != 0 {
		t.Fatalf("stopStep=%d destroyCalls=%d waitCalls=%d, want 2/1/0", kernel.stopStep, kernel.destroyCalls, kernel.waitCalls)
	}
	if len(facts.facts) != 2 || facts.facts[0].event != "lsp.stderr.received" || facts.facts[1].event != "lsp.session.updated" || facts.facts[1].fields["state"] != "stopped" {
		t.Fatalf("Stop forwarded %+v, want both tail facts once in order", facts.facts)
	}
}

// TestRunnerWithoutLogSinkDropsFacts checks that a runner nobody gave a sink still serves
// its session.
func TestRunnerWithoutLogSinkDropsFacts(t *testing.T) {
	kernel := &fakeKernel{events: [][]core.BackendEvent{{
		{Type: "stateChanged", State: "stopped", Event: "lsp.session.failed", Level: "ERROR", Fields: json.RawMessage(`{"stage":"exit"}`)},
	}}}
	if err := New(kernel, echoServices(t)).Serve(context.Background(), Session{ID: "session-1"}, nil); err != nil {
		t.Fatalf("serve: %v", err)
	}
}

// stoppingKernel models Core's stop/destroy receipt sequence: the first stop
// reports non-disposable "stopping", the second reports disposable "stopped",
// and destroy returns the drained tail events without calling WaitBackendEvents.
type stoppingKernel struct {
	fakeKernel
	t         *testing.T
	waitCalls int
	stopStep  int
	tail      []core.BackendEvent
}

func (k *stoppingKernel) WaitBackendEvents(ctx context.Context, session string, timeout int) ([]core.BackendEvent, error) {
	k.waitCalls++
	return k.fakeKernel.WaitBackendEvents(ctx, session, timeout)
}

func (k *stoppingKernel) StopPluginBackend(_ context.Context, _ string, _ int) (core.PluginBackendStopReceipt, error) {
	if k.destroyed {
		k.t.Error("DestroyPluginBackend ran before StopPluginBackend reported disposable")
	}
	k.stopStep++
	if k.stopStep == 1 {
		return core.PluginBackendStopReceipt{State: "stopping", Disposable: false}, nil
	}
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *stoppingKernel) DestroyPluginBackend(_ context.Context, _ string) (core.PluginBackendDestroyReceipt, error) {
	k.destroyed = true
	k.destroyCalls++
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped", Events: k.tail}, nil
}

func sameFields(got, want map[string]any) bool {
	if len(got) != len(want) {
		return false
	}
	for key, value := range want {
		if got[key] != value {
			return false
		}
	}
	return true
}
