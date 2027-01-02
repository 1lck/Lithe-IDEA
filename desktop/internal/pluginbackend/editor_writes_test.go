package pluginbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

const editorPlugin = "dev.lithe.test.editor"

func editorRequest(id, method, document string) core.BackendEvent {
	return core.BackendEvent{
		Type:   EventHostRequest,
		Method: pluginhost.MethodPrefix + "editor/" + method,
		Result: json.RawMessage(`{"hostRequestID":"` + id + `","service":"editor","params":{"documentID":"` + document + `"}}`),
	}
}

// Hold the wire replies after the handlers return. A refusal can still have
// a successful wire reply, and the backend can cancel a request at this point.
type editorKernel struct {
	*fakeKernel
	batches             chan []core.BackendEvent
	replies             map[string]chan error
	served              chan error
	pendingAtCompletion bool
	insertText          func(context.Context, json.RawMessage) *pluginhost.Failure
}

func (k *editorKernel) WaitBackendEvents(ctx context.Context, _ string, _ int) ([]core.BackendEvent, error) {
	select {
	case events := <-k.batches:
		return events, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (k *editorKernel) RespondPluginHostRequest(ctx context.Context, _, id string, _ json.RawMessage, _ *core.PluginHostFailure) error {
	select {
	case err := <-k.replies[id]:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func serveEditorWrites(t *testing.T, ctx context.Context, ids ...string) (*Runner, *editorKernel) {
	t.Helper()
	kernel := &editorKernel{
		fakeKernel: &fakeKernel{},
		batches:    make(chan []core.BackendEvent, 1),
		replies:    map[string]chan error{},
		served:     make(chan error, 1),
	}
	kernel.authorizeFn = func(context.Context, string, string, []string) (core.PluginHostAPIAuthorization, error) {
		return core.PluginHostAPIAuthorization{Allowed: true}, nil
	}
	for _, id := range ids {
		kernel.replies[id] = make(chan error, 1)
	}
	services := pluginhost.NewServices()
	for _, method := range []string{"applyEdits", "replaceSelections", "insertText", "getSelections"} {
		if err := services.Register(pluginhost.MethodPrefix+"editor/"+method, func(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
			if method == "insertText" && kernel.insertText != nil {
				if failure := kernel.insertText(ctx, params); failure != nil {
					return nil, failure
				}
			}
			if method == "replaceSelections" {
				return nil, &pluginhost.Failure{Code: "plugin.host.busy", Message: "Editor busy."}
			}
			return json.RawMessage(`{"applied":true}`), nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	runner := New(kernel, services)
	session := Session{ID: "session", PluginID: editorPlugin}
	go func() {
		kernel.served <- runner.Serve(ctx, session, func(event core.BackendEvent) {
			if event.Type == "requestCompleted" {
				kernel.pendingAtCompletion = runner.PendingEditorWrites(editorPlugin, "d1")
			}
		})
	}()
	return runner, kernel
}

func waitEditorWrites(ctx context.Context, runner *Runner, document string) <-chan error {
	done := make(chan error, 1)
	go func() { done <- runner.WaitEditorWrites(ctx, editorPlugin, document) }()
	synctest.Wait()
	return done
}

func TestRunnerEditorWritesSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		runner, kernel := serveEditorWrites(t, ctx, "first", "second", "later", "other", "read")
		kernel.batches <- []core.BackendEvent{
			{Type: "requestCompleted", OperationID: "view-call"},
			editorRequest("first", "applyEdits", "d01"),
			editorRequest("second", "replaceSelections", "d+1"),
			editorRequest("other", "applyEdits", "d2"),
			editorRequest("read", "getSelections", "d3"),
		}
		synctest.Wait()
		if !kernel.pendingAtCompletion || !runner.PendingEditorWrites(editorPlugin, "d2") ||
			runner.PendingEditorWrites(editorPlugin, "d3") || runner.PendingEditorWrites("dev.lithe.test.other", "d1") {
			t.Fatal("completion did not see exactly the pending writes of this plugin")
		}
		saved := waitEditorWrites(ctx, runner, "d1")
		kernel.batches <- []core.BackendEvent{editorRequest("later", "insertText", "d1")}
		synctest.Wait()
		kernel.replies["second"] <- nil
		synctest.Wait()
		select {
		case err := <-saved:
			t.Fatalf("wait returned before the first reply: %v", err)
		default:
		}
		kernel.replies["first"] <- nil
		synctest.Wait()
		select {
		case err := <-saved:
			if err == nil || err.Error() != "plugin.host.busy" {
				t.Fatalf("wait lost a refused edit: %v", err)
			}
		default:
			t.Fatal("wait included a later write or another document")
		}
		later := waitEditorWrites(ctx, runner, "d1")
		kernel.replies["later"] <- nil
		if err := <-later; err != nil {
			t.Fatalf("later edit: %v", err)
		}
		if runner.PendingEditorWrites(editorPlugin, "d1") || !runner.PendingEditorWrites(editorPlugin, "d2") {
			t.Fatal("wrong document cleared")
		}
		other := waitEditorWrites(ctx, runner, "d2")
		wireErr := errors.New("wire reply failed")
		kernel.replies["other"] <- wireErr
		if err := <-other; !errors.Is(err, wireErr) {
			t.Fatalf("wire failure: %v", err)
		}
	})
}

func TestRunnerEditorWritesCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		runner, kernel := serveEditorWrites(t, ctx, "edit")
		kernel.batches <- []core.BackendEvent{editorRequest("edit", "insertText", "d1")}
		synctest.Wait()
		waitCtx, stop := context.WithCancel(ctx)
		cancelled := waitEditorWrites(waitCtx, runner, "d1")
		stop()
		if err := <-cancelled; !errors.Is(err, context.Canceled) || !runner.PendingEditorWrites(editorPlugin, "d1") {
			t.Fatalf("cancelling a wait affected the write: %v", err)
		}
		saved := waitEditorWrites(ctx, runner, "d1")
		kernel.batches <- []core.BackendEvent{{Type: EventHostRequestCancelled, Result: json.RawMessage(`{"hostRequestID":"edit"}`)}}
		synctest.Wait()
		select {
		case err := <-saved:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled edit: %v", err)
			}
		default:
			t.Fatal("request cancellation did not release the save")
		}
		if runner.PendingEditorWrites(editorPlugin, "d1") {
			t.Fatal("cancelled edit still pending")
		}
		kernel.batches <- []core.BackendEvent{{Type: "stateChanged", State: "stopped"}}
		if err := <-kernel.served; err != nil {
			t.Fatalf("serve: %v", err)
		}
	})
}

func TestRunnerEditorWritesAbortedBatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	kernel := &fakeKernel{events: [][]core.BackendEvent{{
		{Type: EventHostRequestCancelled, Result: json.RawMessage(`{}`)},
		editorRequest("edit", "applyEdits", "d1"),
		{Type: "stateChanged", State: "stopped"},
	}}}
	runner := New(kernel, nil)
	if err := runner.Serve(ctx, Session{ID: "session", PluginID: editorPlugin}, nil); err == nil {
		t.Fatal("accepted a cancellation without an identifier")
	}
	if runner.PendingEditorWrites(editorPlugin, "d1") {
		t.Fatal("abandoned edit still pending")
	}
}

func TestRunnerEditorWritesRememberEarlyRefusalOnlyUntilRelease(t *testing.T) {
	runner := New(&fakeKernel{}, nil)
	save := runner.BeginEditorSave(editorPlugin, "d1")
	other := runner.BeginEditorSave(editorPlugin, "d2")
	defer other.End()
	write := runner.editorWrites.register(editorPlugin, []core.BackendEvent{editorRequest("edit", "insertText", "d01")})[0]
	runner.editorWrites.finish(write, context.Canceled)
	if err := save.Wait(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost refusal before the view returned: %v", err)
	}
	next := runner.editorWrites.register(editorPlugin, []core.BackendEvent{editorRequest("next", "insertText", "d1")})[0]
	confirmed := save.Confirm(context.WithValue(t.Context(), editorWriteKey{}, next))
	runner.editorWrites.finish(next, nil)
	if confirmed || !save.Pending() {
		t.Fatal("a successful edit cannot resolve an unknown wire outcome")
	}
	save.End()
	retry := runner.BeginEditorSave(editorPlugin, "d1")
	defer retry.End()
	if err := retry.Wait(t.Context()); err != nil {
		t.Fatalf("previous refusal blocked another save: %v", err)
	}
	if err := other.Wait(t.Context()); err != nil {
		t.Fatalf("another document's refusal blocked this save: %v", err)
	}
}

func editorInsert(id, document string, version int, text string) core.BackendEvent {
	return core.BackendEvent{
		Type:   EventHostRequest,
		Method: pluginhost.MethodPrefix + "editor/insertText",
		Result: json.RawMessage(fmt.Sprintf(`{"hostRequestID":%q,"service":"editor","params":{
			"documentID":%q,"expectedVersion":%d,"at":{"line":1,"column":1},"text":%q}}`, id, document, version, text)),
	}
}

func TestRunnerEditorWritesLaterSuccessCannotConfirmRefusal(t *testing.T) {
	checkEditorResubmission(t, false, "beta")
}

func TestRunnerEditorWritesConcurrentSuccessCannotConfirmRefusal(t *testing.T) {
	for _, second := range []string{"beta", "alpha"} {
		t.Run(second, func(t *testing.T) {
			checkEditorResubmission(t, true, second)
		})
	}
}

func checkEditorResubmission(t *testing.T, concurrent bool, second string) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		runner, kernel := serveEditorWrites(t, ctx, "A", "B", "retry")
		view := runner.BeginEditorSave(editorPlugin, "d1")
		defer view.End()
		apply := make(chan struct{})
		version, content := 2, ""
		kernel.insertText = func(ctx context.Context, params json.RawMessage) *pluginhost.Failure {
			var edit struct {
				ExpectedVersion int    `json:"expectedVersion"`
				Text            string `json:"text"`
			}
			if err := json.Unmarshal(params, &edit); err != nil {
				return &pluginhost.Failure{Code: "plugin.host.invalidParams"}
			}
			if edit.ExpectedVersion != version {
				return &pluginhost.Failure{Code: "plugin.host.versionConflict"}
			}
			select {
			case <-apply:
				content = edit.Text + content
				version++
				view.Confirm(ctx)
				return nil
			case <-ctx.Done():
				return &pluginhost.Failure{Code: "plugin.host.cancelled"}
			}
		}
		// Hold B until A's refusal has been delivered. In the concurrent
		// case even identical input was registered too early to be a retry.
		a := editorInsert("A", "d01", 1, "alpha")
		b := editorInsert("B", "d1", 2, second)
		if !concurrent {
			kernel.batches <- []core.BackendEvent{a}
		} else {
			kernel.batches <- []core.BackendEvent{a, b}
		}
		kernel.replies["A"] <- nil
		synctest.Wait()
		if !concurrent {
			if err := view.Wait(ctx); err == nil || err.Error() != "plugin.host.versionConflict" {
				t.Fatalf("expected version conflict, got %v", err)
			}
			kernel.batches <- []core.BackendEvent{b}
		}
		close(apply)
		kernel.replies["B"] <- nil
		synctest.Wait()
		if content != second || runner.PendingEditorWrites(editorPlugin, "d1") || !view.Pending() || view.Wait(ctx) == nil {
			t.Fatalf("B must change the document without confirming A, got %q", content)
		}
		kernel.batches <- []core.BackendEvent{editorInsert("retry", "d+1", 3, "alpha")}
		kernel.replies["retry"] <- nil
		synctest.Wait()
		if content != "alpha"+second || view.Pending() || view.Wait(ctx) != nil || view.Rejection() != 0 {
			t.Fatalf("resubmitted A did not release save, got %q", content)
		}
	})
}

func TestRunnerEditorWritesIdenticalRefusalsNeedSeparateRetries(t *testing.T) {
	runner := New(&fakeKernel{}, nil)
	view := runner.BeginEditorSave(editorPlugin, "d1")
	defer view.End()
	w := &runner.editorWrites
	// Neither request can be a retry of the other. Both were registered
	// before the plugin received the first refusal.
	batch := w.register(editorPlugin, []core.BackendEvent{
		editorInsert("first", "d1", 1, "x"),
		editorInsert("second", "d01", 1, "x"),
	})
	for _, write := range batch {
		err := errors.New("conflict")
		w.mu.Lock()
		w.rejectLocked(write, err)
		w.mu.Unlock()
		w.finish(write, err)
	}
	// Failure of an actual retry must not add a third outstanding edit.
	refuseEditorInsert(runner, "x")
	for i := 1; i <= 2; i++ {
		ev := editorInsert(fmt.Sprint(i), "d+1", i+1, "x")
		write := w.register(editorPlugin, []core.BackendEvent{ev})[0]
		confirmed := view.Confirm(context.WithValue(t.Context(), editorWriteKey{}, write))
		w.finish(write, nil)
		if want := i == 2; confirmed != want || view.Pending() == want || (view.Wait(t.Context()) == nil) != want {
			t.Fatalf("after %d retries: confirmed=%v pending=%v", i, confirmed, view.Pending())
		}
	}
}

func TestRunnerEditorWritesRetriesFinishOutOfOrder(t *testing.T) {
	runner := New(&fakeKernel{}, nil)
	view := runner.BeginEditorSave(editorPlugin, "d1")
	defer view.End()
	w := &runner.editorWrites
	register := func(id string, version int) *editorWrite {
		return w.register(editorPlugin, []core.BackendEvent{editorInsert(id, "d1", version, "x")})[0]
	}
	refuse := func(write *editorWrite) {
		err := errors.New("conflict")
		w.mu.Lock()
		w.rejectLocked(write, err)
		w.mu.Unlock()
		w.finish(write, err)
	}
	apply := func(write *editorWrite) bool {
		confirmed := view.Confirm(context.WithValue(t.Context(), editorWriteKey{}, write))
		w.finish(write, nil)
		return confirmed
	}
	a, b := register("a", 1), register("b", 1)
	refuse(a)
	first := register("retry-a", 2)
	refuse(b)
	second := register("retry-b", 2)
	// The second retry can match either refusal. The first could only
	// have seen A, so it must still be able to replace A on failure.
	if apply(second) {
		t.Fatal("one insert confirmed both refusals")
	}
	refuse(first)
	if !view.Pending() || view.Wait(t.Context()) == nil {
		t.Fatal("missed the failed first retry")
	}
	if !apply(register("retry-a-again", 3)) || view.Pending() || view.Wait(t.Context()) != nil || view.Rejection() != 0 {
		t.Fatal("two applied inserts still block saving after both retries")
	}
}

func refuseEditorInsert(runner *Runner, text string) {
	w := &runner.editorWrites
	write := w.register(editorPlugin, []core.BackendEvent{editorInsert(text, "d1", 1, text)})[0]
	err := errors.New("conflict")
	w.mu.Lock()
	w.rejectLocked(write, err)
	w.mu.Unlock()
	w.finish(write, err)
}

func TestRunnerEditorWritesDiscardCurrentRejections(t *testing.T) {
	runner := New(&fakeKernel{}, nil)
	view := runner.BeginEditorSave(editorPlugin, "d1")
	defer view.End()
	other := runner.BeginEditorSave(editorPlugin, "d1")
	defer other.End()
	if view.Rejection() != 0 || view.DiscardRejected(0) {
		t.Fatal("discarded without a rejection")
	}
	refuseEditorInsert(runner, "alpha")
	first := view.Rejection()
	refuseEditorInsert(runner, "beta")
	if first == 0 || view.DiscardRejected(first) {
		t.Fatal("stale discard cleared a newer rejection")
	}
	view.Reject(context.DeadlineExceeded)
	retry := runner.editorWrites.register(editorPlugin, []core.BackendEvent{editorInsert("retry", "d1", 2, "beta")})[0]
	if view.DiscardRejected(view.Rejection()) {
		t.Fatal("discarded during an in-flight request")
	}
	view.Confirm(context.WithValue(t.Context(), editorWriteKey{}, retry))
	runner.editorWrites.finish(retry, nil)
	current := view.Rejection()
	if current == 0 || view.Wait(t.Context()) == nil || !view.DiscardRejected(current) || view.Pending() || !other.Pending() {
		t.Fatal("retry or discard lost another rejection or affected another view")
	}
	for _, text := range []string{"alpha", "beta"} {
		write := runner.editorWrites.register(editorPlugin, []core.BackendEvent{editorInsert("retry", "d1", 3, text)})[0]
		confirmed := other.Confirm(context.WithValue(t.Context(), editorWriteKey{}, write))
		runner.editorWrites.finish(write, nil)
		if confirmed != (text == "beta") {
			t.Fatalf("unexpected confirmation after retrying %q: %v", text, confirmed)
		}
	}
	view.Reject(context.DeadlineExceeded)
	if view.DiscardRejected(current) || !view.DiscardRejected(view.Rejection()) {
		t.Fatal("reused a generation after discard")
	}
}

func TestRunnerEditorWritesOverflowNeedsDiscard(t *testing.T) {
	runner := New(&fakeKernel{}, nil)
	view := runner.BeginEditorSave(editorPlugin, "d1")
	defer view.End()
	for i := 0; i <= maxRejectedEdits; i++ {
		refuseEditorInsert(runner, fmt.Sprint(i))
	}
	for i := 0; i <= maxRejectedEdits; i++ {
		write := runner.editorWrites.register(editorPlugin, []core.BackendEvent{editorInsert("retry", "d1", i+2, fmt.Sprint(i))})[0]
		view.Confirm(context.WithValue(t.Context(), editorWriteKey{}, write))
		runner.editorWrites.finish(write, nil)
	}
	if !view.Pending() || !view.DiscardRejected(view.Rejection()) || view.Pending() {
		t.Fatal("untracked refusals must require explicit discard")
	}
}
