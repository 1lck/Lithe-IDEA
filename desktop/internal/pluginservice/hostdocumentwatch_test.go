package pluginservice

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type watchWindow struct {
	*fakeWorkbench
	mu      sync.Mutex
	changed []func(*DocumentSummary)
	stopped chan struct{}
	err     error
}

func (w *watchWindow) WatchDocument(_ context.Context, _, _ string, changed func(*DocumentSummary)) (func(), error) {
	if w.err != nil {
		return nil, w.err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.changed = append(w.changed, changed)
	return sync.OnceFunc(func() { w.stopped <- struct{}{} }), nil
}

// watchKernel hands each notification on, which holds the sender until the test takes it.
type watchKernel struct {
	fakeKernel
	sent chan string
}

func (k *watchKernel) SendPluginHostNotification(ctx context.Context, _, _ string, params json.RawMessage) (bool, error) {
	select {
	case k.sent <- string(params):
		return true, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func take[T any](t *testing.T, from <-chan T, what string) T {
	t.Helper()
	select {
	case value := <-from:
		return value
	case <-time.After(10 * time.Second):
		t.Fatalf("no %s", what)
		panic("unreachable")
	}
}

// A backend is told the latest state of the document it follows, never a backlog, and that the
// document closed. The watch ends with its disposal and its session.
func TestDocumentWatchReportsTheLatestStateUntilItEnds(t *testing.T) {
	window := &watchWindow{fakeWorkbench: &fakeWorkbench{}, stopped: make(chan struct{}, maxDocumentWatches+1)}
	kernel := &watchKernel{sent: make(chan string)}
	s, workspace := openEditorServiceWith(t, kernel, window)
	const plugin = "dev.lithe.test.watch"
	session := runningActionSession(s, plugin, "session-"+plugin)
	params := `{` + contextJSONOf(workspace) + `,"documentID":"d1"}`
	watch := func() (string, *pluginhost.Failure) {
		result, refusal := respond(t, s, plugin, "documents/watch", params)
		var answer struct{ SubscriptionID string }
		_ = json.Unmarshal(result, &answer)
		return answer.SubscriptionID, refusal
	}
	window.err = &HostError{Code: CodeNotFound, Message: "The document is not open."}
	if _, refusal := watch(); refusal == nil || refusal.Code != CodeNotFound || s.resources.hasSession(session.Session.ID) {
		t.Fatalf("a watch of no document: %+v", refusal)
	}
	window.err = nil

	id, refusal := watch()
	if refusal != nil || id == "" {
		t.Fatalf("watch: %q, %+v", id, refusal)
	}
	// The first notification waits for the test; what comes meanwhile leaves only the newest.
	for version := 1; version <= 9; version++ {
		window.changed[0](&DocumentSummary{DocumentID: "d1", Version: version})
	}
	last := ""
	for !strings.Contains(last, `"version":9`) {
		next := take(t, kernel.sent, "change")
		if next == last || !strings.Contains(next, `"subscriptionID":"`+id+`"`) {
			t.Fatalf("notification = %s", next)
		}
		last = next
	}
	window.changed[0](nil)
	if got := take(t, kernel.sent, "end"); !strings.Contains(got, `"event":{"closed":true}`) {
		t.Fatalf("notification = %s", got)
	}
	take(t, window.stopped, "stop after the document closed")

	id, _ = watch()
	if _, refusal := respond(t, s, plugin, "subscriptions/dispose", `{"subscriptionID":"`+id+`"}`); refusal != nil {
		t.Fatalf("dispose: %+v", refusal)
	}
	take(t, window.stopped, "stop after the disposal")

	for i := range maxDocumentWatches {
		if _, refusal := watch(); refusal != nil {
			t.Fatalf("watch %d: %+v", i, refusal)
		}
	}
	if _, refusal := watch(); refusal == nil || refusal.Code != CodeLimitExceeded {
		t.Fatalf("the watch past the limit: %+v", refusal)
	}
	s.resources.releaseSession(session.Session.ID)
	for range maxDocumentWatches {
		take(t, window.stopped, "stop after the session")
	}
}
