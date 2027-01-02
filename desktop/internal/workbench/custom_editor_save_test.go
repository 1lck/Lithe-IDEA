package workbench

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/ui"
)

// The native field has accepted the text, but its backend has not yet sent the
// edits. The test controls both the host requests and the backend's reply.
type delayedEditor struct {
	field    ui.Field
	filter   ui.Field
	calls    int
	reply    chan error
	released bool
}

func (e *delayedEditor) Draw(pluginview.Palette, bool) {
	ui.TextField(&e.field, "Page text", "").FillWidth()
	ui.TextField(&e.filter, "Filter", "").FillWidth()
}

func (e *delayedEditor) Find() bool { return false }
func (e *delayedEditor) Close()     {}

func (e *delayedEditor) BeginEditorSave() (<-chan error, func()) {
	e.calls++
	e.released = false
	return e.reply, func() { e.released = true }
}

func openDelayedEditor(t *testing.T) (*harness, *document, *delayedEditor) {
	t.Helper()
	h := newHarnessWithOptions(t, customEditorOptions(t, newWorkbenchPluginViewKernel(), "dark", "en", "Page", "Outline"))
	h.app.settings.DisableAutoSave = true
	openUIPlugin(h)
	d := h.openMarkdown("a.md")
	editor := h.app.pluginEditor(pageEditorID)
	if editor == nil {
		t.Fatal("the plugin's custom editor was not registered")
	}
	editor.View.ProcessView = nil
	editor.View.NativeView = &core.PluginNativeView{Library: "lib/page"}
	field := &delayedEditor{reply: make(chan error, 2)}
	// Once all assertions have run, the mock has no more backend work.
	// Allow a normal close-time save of any edits made after the snapshot.
	t.Cleanup(func() { close(field.reply) })
	d.custom.pick(pageEditorID)
	d.custom.view = &customEditorView{editor: *editor, native: &pluginViewState{language: h.app.language(), native: field}}
	h.app.invalidator.Invalidate()
	h.settle()
	h.clickNamed("Page text")
	if h.app.focusedCustomEditor(h.driver.Snapshot().Focused) != d {
		t.Fatal("the native editor did not take focus")
	}
	return h, d, field
}

func saveEditorChord(t *testing.T, h *harness) {
	t.Helper()
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 's'); err != nil || !handled {
		t.Fatalf("save shortcut handled=%v, error=%v", handled, err)
	}
}

func editorWriteParams(t *testing.T, h *harness, d *document, version int, text string) json.RawMessage {
	t.Helper()
	service := h.app.plugins
	workspace, _ := service.Contexts.ByPath(h.app.project.root)
	params, err := json.Marshal(map[string]any{
		"context": workspace.ContextRef, "documentID": documentPublicID(d), "expectedVersion": version,
		"edits": []map[string]any{{"range": rangeEdit(1, 1, 1, 1, text).Range, "text": text}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return params
}

func writeBackEditor(t *testing.T, h *harness, d *document, version int, text string) *pluginhost.Failure {
	t.Helper()
	service := h.app.plugins
	params := editorWriteParams(t, h, d, version, text)
	failure, err := callOnWindow(h, "editor/applyEdits", func(ctx context.Context) (*pluginhost.Failure, error) {
		ctx = pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: declarativeUIPluginID, SessionID: "s1"})
		_, failure := service.HostServices.Respond(ctx, pluginhost.MethodPrefix+"editor/applyEdits", params)
		return failure, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return failure
}

// Model writes accepted by the backend runner independently of the native
// callback. Only the window adds/removes requests. The worker waits on its
// own snapshot. The Runner tests exercise the real event and reply ordering.
type delayedWrites struct {
	mu       sync.Mutex
	requests []chan struct{}
	waiting  atomic.Bool
	h        *harness
}

func (w *delayedWrites) submit() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.requests = append(w.requests, make(chan struct{}))
}

func (w *delayedWrites) finish() {
	w.mu.Lock()
	defer w.mu.Unlock()
	request := w.requests[0]
	w.requests = w.requests[1:]
	close(request)
}

func (w *delayedWrites) Pending() bool                { return len(w.requests) != 0 }
func (w *delayedWrites) Confirm(context.Context) bool { return true }
func (w *delayedWrites) Reject(error)                 {}
func (w *delayedWrites) Rejection() uint64            { return 0 }
func (w *delayedWrites) DiscardRejected(uint64) bool  { return false }
func (w *delayedWrites) End()                         {}

func (w *delayedWrites) Wait(ctx context.Context) error {
	w.mu.Lock()
	batch := slices.Clone(w.requests)
	w.mu.Unlock()
	w.waiting.Store(true)
	w.h.app.post(func(*App) {})
	for _, request := range batch {
		select {
		case <-request:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (w *delayedWrites) waitForCallback(t *testing.T, editor *delayedEditor) {
	t.Helper()
	w.h.await("the callback before the backend write", w.waiting.Load)
	if editor.released {
		t.Fatal("released the native calls before the backend edit")
	}
}

func TestNativeCustomEditorSaveWaitsForDetachedWriteback(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	w := &delayedWrites{h: h}
	d.custom.view.input.writes = w
	if err := h.driver.Type("new "); err != nil {
		t.Fatal(err)
	}
	w.submit()
	if !d.dirty() {
		t.Fatal("an accepted editor write must participate in Save All")
	}
	editor.reply <- nil
	saveEditorChord(t, h)
	w.waitForCallback(t, editor)
	if err := h.driver.Type("later "); err != nil {
		t.Fatal(err)
	}
	if editor.released || !d.dirty() {
		t.Fatal("a backend reply marked the pending input saved")
	}
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "new "); failure != nil {
		t.Fatal(failure)
	}
	w.finish()
	h.await("the delayed snapshot", func() bool { return editor.released })
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "later "); failure != nil {
		t.Fatal(failure)
	}
	h.await("the delayed save", func() bool { return !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "new # Title\n" || !d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorSaveWaitsForEachCommittedInput(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	w := &delayedWrites{h: h}
	d.custom.view.input.writes = w
	for _, text := range []string{"one ", "two "} {
		if err := h.driver.Type(text); err != nil {
			t.Fatal(err)
		}
		w.submit()
	}
	editor.reply <- nil
	saveEditorChord(t, h)
	w.waitForCallback(t, editor)
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "one "); failure != nil {
		t.Fatal(failure)
	}
	w.finish()
	if editor.released || !d.custom.view.pendingInput() || d.saving {
		t.Fatal("the first writeback acknowledged both inputs")
	}
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "two "); failure != nil {
		t.Fatal(failure)
	}
	w.finish()
	h.await("the second writeback", func() bool { return editor.released && !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "two one # Title\n" || d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorSaveMergedInputsAndUnrelatedEdit(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	w := &delayedWrites{h: h}
	d.custom.view.input.writes = w
	insertFirst(t, d, "old ")
	var writes atomic.Int32
	write := h.app.documentWriter
	h.app.documentWriter = func(path string, data, expected []byte) error {
		writes.Add(1)
		return write(path, data, expected)
	}
	for _, input := range []string{"A", "B"} {
		if err := h.driver.Type(input); err != nil {
			t.Fatal(err)
		}
	}
	w.submit()
	saveEditorChord(t, h)
	editor.reply <- nil
	w.waitForCallback(t, editor)
	for _, edit := range []string{"", "also "} {
		if failure := writeBackEditor(t, h, d, d.view.Revision(), edit); failure != nil {
			t.Fatal(failure)
		}
		if d.saving || editor.released || writes.Load() != 0 {
			t.Fatalf("unrelated edit %q acknowledged the in-flight write", edit)
		}
	}
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "AB"); failure != nil {
		t.Fatal(failure)
	}
	w.finish()
	h.await("the coalesced request", func() bool { return editor.released && !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "ABalso old # Title\n" || d.dirty() || writes.Load() != 1 {
		t.Fatalf("disk=%q, error=%v, dirty=%v, writes=%d", data, err, d.dirty(), writes.Load())
	}
}

func TestNativeCustomEditorFilterDoesNotRequireAnEdit(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	h.clickNamed("Filter")
	if err := h.driver.Type("query"); err != nil {
		t.Fatal(err)
	}
	if d.dirty() {
		t.Fatal("typing in a filter changed the document")
	}
	insertFirst(t, d, "old ")
	editor.reply <- nil
	saveEditorChord(t, h)
	h.await("save while filtering", func() bool { return editor.released && !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "old # Title\n" || d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorRepeatedSaveIncludesNextBatch(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	saveEditorChord(t, h)
	if err := h.driver.Type("next "); err != nil {
		t.Fatal(err)
	}
	saveEditorChord(t, h)
	editor.reply <- nil
	h.await("a new boundary after repeated save", func() bool { return editor.calls == 2 })
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "next "); failure != nil {
		t.Fatal(failure)
	}
	editor.reply <- nil
	h.await("the latest save", func() bool { return editor.released && !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "next # Title\n" || d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorSaveWaitsForSubmittedEdits(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	var writes atomic.Int32
	write := h.app.documentWriter
	h.app.documentWriter = func(path string, data, expected []byte) error {
		writes.Add(1)
		return write(path, data, expected)
	}
	insertFirst(t, d, "old ")
	if err := h.driver.Type("AB"); err != nil {
		t.Fatal(err)
	}
	saveEditorChord(t, h)
	for _, text := range []string{"B", "A"} {
		if d.saving || !d.dirty() {
			t.Fatal("saved before the backend had applied all the input")
		}
		if failure := writeBackEditor(t, h, d, d.view.Revision(), text); failure != nil {
			t.Fatal(failure)
		}
	}
	editor.reply <- nil
	h.await("the host taking the save snapshot", func() bool { return editor.released })
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "later "); failure != nil {
		t.Fatal(failure)
	}
	h.await("the single requested save", func() bool { return !d.saving })
	if got := writes.Load(); got != 1 {
		t.Fatalf("one save wrote the file %d times", got)
	}
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "ABold # Title\n" || !d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorSaveRefusesAnInterveningEdit(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	if err := h.driver.Type("new "); err != nil {
		t.Fatal(err)
	}
	saveEditorChord(t, h)
	insertFirst(t, d, "unrelated ")
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "new "); failure != nil {
		t.Fatal(failure)
	}
	editor.reply <- nil
	h.await("save conflict", func() bool { return strings.Contains(lastNotification(h), "detected a conflict") })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" || !d.dirty() || !editor.released {
		t.Fatalf("disk=%q, error=%v, dirty=%v, released=%v", data, err, d.dirty(), editor.released)
	}
}

func TestNativeCustomEditorSaveStopsWhenTheViewIsReplaced(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	if err := h.driver.Type("new "); err != nil {
		t.Fatal(err)
	}
	saveEditorChord(t, h)
	var finished, closed bool
	h.app.saveBeforeClose(h.app.project, d, func(ok bool) { finished, closed = true, ok })
	d.custom.pick("")
	h.app.invalidator.Invalidate()
	h.await("the pending close to stop", func() bool { return finished })
	editor.reply <- nil
	h.settle()
	if closed || !editor.released || d.custom.view != nil || !d.dirty() || d.saving {
		t.Fatalf("closed=%v, released=%v, dirty=%v, saving=%v", closed, editor.released, d.dirty(), d.saving)
	}
	discard := refuseEditorClose(t, h, d, nil)
	insertFirst(t, d, "host ")
	h.app.saveDocumentMode(h.app.project, d.id, saveAuto)
	if d.saving {
		t.Fatal("auto-save started with unconfirmed input")
	}
	discard(h.app)
	discard = refuseEditorClose(t, h, d, nil)
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" {
		t.Fatalf("disk=%q, error=%v", data, err)
	}
	discard(h.app)
	h.app.saveBeforeClose(h.app.project, d, func(ok bool) { closed = ok })
	h.await("closing the text editor after discard", func() bool { return closed })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "host # Title\n" {
		t.Fatalf("disk=%q, error=%v", data, err)
	}
}

func refuseEditorClose(t *testing.T, h *harness, d *document, editor *delayedEditor) func(*App) {
	t.Helper()
	var finished, closed bool
	h.app.saveBeforeClose(h.app.project, d, func(ok bool) { finished, closed = true, ok })
	if editor != nil {
		editor.reply <- nil
	}
	h.await("refusing to close with unconfirmed input", func() bool { return finished })
	list := h.app.notifications.list
	if closed || !d.dirty() || len(list) == 0 || list[0].actLabel != "Discard unconfirmed input" || list[0].act == nil {
		t.Fatalf("closed=%v dirty=%v notification=%q", closed, d.dirty(), lastNotification(h))
	}
	return list[0].act
}

type callingEditor struct{ *delayedEditor }

func (callingEditor) EditorInputPending() bool { return true }

func TestNativeCustomEditorReplacementKeepsUnconfirmedInput(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	v := d.custom.view
	trackEditorWrites(t, h, d)
	v.input.writes.Reject(context.DeadlineExceeded)
	h.app.settings.Language = "zh-Hans"
	h.app.settleCustomEditor(d, &v.editor)
	h.app.settings.Language = "en"
	if d.custom.view != nil || !d.dirty() {
		t.Fatal("language change lost the rejected input")
	}
	d.custom.pick("")
	first := refuseEditorClose(t, h, d, nil)

	// The next showing has a call but no host request or save yet.
	d.custom.view = &customEditorView{editor: v.editor, native: &pluginViewState{native: callingEditor{editor}}}
	h.app.settleCustomEditor(d, nil)
	first(h.app)
	discard := refuseEditorClose(t, h, d, nil)
	discard(h.app)
	if d.dirty() || editor.calls != 0 {
		t.Fatalf("dirty=%v native saves=%d", d.dirty(), editor.calls)
	}
}

func TestNativeCustomEditorReplacementWithPendingWrite(t *testing.T) {
	h, d, _ := openDelayedEditor(t)
	writes := &delayedWrites{h: h}
	d.custom.view.input.writes = writes
	writes.submit()
	d.custom.pick("")
	h.app.settleCustomEditor(d, nil)
	writes.finish()
	discard := refuseEditorClose(t, h, d, nil)
	discard(h.app)
	if d.dirty() {
		t.Fatal("discard did not clear the interrupted write")
	}
}

func TestNativeCustomEditorSaveWaitsForPreviousWrite(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	write := h.app.documentWriter
	release := make(chan struct{})
	h.app.documentWriter = func(path string, data, expected []byte) error {
		select {
		case <-release:
			return write(path, data, expected)
		case <-t.Context().Done():
			return t.Context().Err()
		}
	}
	insertFirst(t, d, "old ")
	h.app.saveDocumentMode(h.app.project, d.id, saveAuto)
	editor.reply <- nil
	h.await("auto-save snapshot", func() bool { return editor.released && d.saving })
	h.app.documentWriter = write
	if err := h.driver.Type("new "); err != nil {
		t.Fatal(err)
	}
	saveEditorChord(t, h)
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "new "); failure != nil {
		t.Fatal(failure)
	}
	editor.reply <- nil
	close(release)
	h.await("both saves", func() bool { return editor.released && !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "new old # Title\n" || d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorSaveIgnoresRefreshAndCancelledComposition(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	editor.field.SetText("loaded from the document")
	h.app.invalidator.Invalidate()
	h.settle()
	if err := h.driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.CancelComposition(); err != nil {
		t.Fatal(err)
	}
	if d.dirty() {
		t.Fatal("loading the field or cancelling marked text created a pending edit")
	}
	insertFirst(t, d, "old ")
	editor.reply <- nil
	saveEditorChord(t, h)
	h.await("the host's own edit", func() bool { return editor.released && !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "old # Title\n" || d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorSaveRejectsUnconfirmedInput(t *testing.T) {
	for _, reason := range []string{"detected a conflict", "timed out", "input method"} {
		t.Run(reason, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			insertFirst(t, d, "old ")
			if reason == "input method" {
				if err := h.driver.Compose("ni"); err != nil {
					t.Fatal(err)
				}
			} else if err := h.driver.Type("new"); err != nil {
				t.Fatal(err)
			}
			saveEditorChord(t, h)
			switch reason {
			case "detected a conflict":
				if failure := writeBackEditor(t, h, d, d.view.Revision()-1, "new"); failure == nil || failure.Code != pluginservice.CodeVersionConflict {
					t.Fatalf("expected stale edit, got %+v", failure)
				}
				editor.reply <- nil // the backend handled the refusal itself
			case "timed out":
				editor.reply <- context.DeadlineExceeded
			case "input method":
				if failure := writeBackEditor(t, h, d, d.view.Revision(), "ni"); failure == nil || failure.Code != pluginservice.CodeBusy {
					t.Fatalf("expected a refusal during composition, got %+v", failure)
				}
			}
			h.await("save refusal", func() bool { return strings.Contains(lastNotification(h), reason) })
			if reason == "timed out" {
				if failure := writeBackEditor(t, h, d, d.view.Revision(), "late "); failure != nil {
					t.Fatal(failure)
				}
				h.app.saveDocumentMode(h.app.project, d.id, saveAuto)
				h.settle()
			}
			if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" || d.saving || !d.dirty() {
				t.Fatalf("disk=%q, error=%v, saving=%v, dirty=%v", data, err, d.saving, d.dirty())
			}
		})
	}
}

func TestNativeCustomEditorSaveDeadlineBoundsAMissingWriteback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), pluginhost.RequestTimeout)
		defer cancel()
		ready := make(chan error, 1)
		ready <- nil
		wait := func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}
		if err := waitEditorSave(ctx, ready, wait, nil); err != context.DeadlineExceeded {
			t.Fatalf("missing writeback returned %v", err)
		}
	})
}

func TestNativeCustomEditorCloseWaitsForFirstInput(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	if err := h.driver.Type("first "); err != nil {
		t.Fatal(err)
	}
	var finished, closed bool
	h.app.saveBeforeClose(h.app.project, d, func(ok bool) { finished, closed = true, ok })
	if editor.calls != 1 || finished || d.saving {
		t.Fatalf("close missed native calls: calls=%d finished=%v saving=%v", editor.calls, finished, d.saving)
	}
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "first "); failure != nil {
		t.Fatal(failure)
	}
	editor.reply <- nil
	h.await("closing after saving the first input", func() bool { return finished })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "first # Title\n" || !closed || d.dirty() {
		t.Fatalf("disk=%q, error=%v, closed=%v, dirty=%v", data, err, closed, d.dirty())
	}
}

func TestNativeCustomEditorRejectedEditStopsAutoSave(t *testing.T) {
	for _, source := range []string{"window", "service"} {
		t.Run(source, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			a, p := h.app, h.app.project
			submit := trackEditorWrites(t, h, d)
			version := d.view.Revision()
			if failure := submit(version, "first "); failure != nil {
				t.Fatal(failure)
			}
			if source == "service" {
				version = -1 // refused before reaching the window
			}
			if failure := submit(version, "second "); failure == nil {
				t.Fatal("expected rejected write")
			}
			// Drive the same entry as an expired timer, without waiting for
			// the configured delay or leaving any active requests.
			a.settings.DisableAutoSave = false
			a.saveDocumentMode(p, d.id, saveAuto)
			if d.autoSaveTimer != nil || !d.dirtySnapshot() || d.saving || editor.calls != 0 {
				t.Fatalf("refusal scheduled a retry: timer=%v dirty=%v saving=%v calls=%d", d.autoSaveTimer != nil, d.dirtySnapshot(), d.saving, editor.calls)
			}
			a.settings.DisableAutoSave = true
			var answered, closed bool
			a.saveBeforeClose(p, d, func(ok bool) { answered, closed = true, ok })
			editor.reply <- nil
			h.await("refusing to drop the rejected edit", func() bool { return answered })
			if closed || !d.dirty() {
				t.Fatal("refusal did not protect the tab")
			}
			if failure := submit(d.view.Revision(), "second "); failure != nil {
				t.Fatal(failure)
			}
			saveEditorChord(t, h)
			editor.reply <- nil
			h.await("saving the retried edit", func() bool { return editor.released && !d.saving })
			if data, err := os.ReadFile(d.path); err != nil || string(data) != "second first # Title\n" || d.dirty() {
				t.Fatalf("disk=%q error=%v dirty=%v", data, err, d.dirty())
			}
		})
	}
}

func TestNativeCustomEditorFocusLossKeepsPendingAutosave(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	w := &delayedWrites{h: h}
	d.custom.view.input.writes = w
	w.submit()
	insertFirst(t, d, "old ")
	h.app.settings.DisableAutoSave = false
	h.app.onFocusLost()
	if d.saving || d.autoSaveTimer == nil {
		t.Fatalf("pending native edit lost its timer: saving=%v timer=%v", d.saving, d.autoSaveTimer != nil)
	}
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "later "); failure != nil {
		t.Fatal(failure)
	}
	w.finish()
	h.app.onFocusLost()
	editor.reply <- nil
	h.await("auto save after accepted write", func() bool { return editor.released && !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "later old # Title\n" || d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorCloseDuringSave(t *testing.T) {
	for _, stage := range []string{"disk", "callback"} {
		t.Run(stage, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			p := h.app.project
			insertFirst(t, d, "old ")
			var release chan struct{}
			if stage == "disk" {
				release = make(chan struct{})
				write := h.app.documentWriter
				h.app.documentWriter = func(path string, data, expected []byte) error {
					select {
					case <-release:
						return write(path, data, expected)
					case <-t.Context().Done():
						return t.Context().Err()
					}
				}
				h.app.saveDocumentMode(p, d.id, saveAuto)
				editor.reply <- nil
				h.await("first disk write", func() bool { return editor.released && d.saving })
				h.app.documentWriter = write
			} else {
				saveEditorChord(t, h)
			}
			if err := h.driver.Type("new "); err != nil {
				t.Fatal(err)
			}
			var calls int
			var closed bool
			h.app.saveBeforeClose(p, d, func(ok bool) { calls++; closed = ok })
			if stage == "disk" {
				close(release)
				h.await("the previous write", func() bool { return !d.saving })
			} else {
				editor.reply <- nil
				h.await("the next boundary", func() bool { return editor.calls > 1 || editor.released })
			}
			// The current boundary is deliberately blocked on the reply below.
			if calls != 0 || editor.calls != 2 || editor.released {
				t.Fatalf("close skipped the new input: closes=%d saves=%d released=%v", calls, editor.calls, editor.released)
			}
			if failure := writeBackEditor(t, h, d, d.view.Revision(), "new "); failure != nil {
				t.Fatal(failure)
			}
			editor.reply <- nil
			h.await("closing after both inputs", func() bool { return calls != 0 })
			if data, err := os.ReadFile(d.path); err != nil || string(data) != "new old # Title\n" || calls != 1 || !closed || d.dirty() {
				t.Fatalf("disk=%q err=%v callbacks=%d closed=%v dirty=%v", data, err, calls, closed, d.dirty())
			}
		})
	}
}

type editorReplyKernel struct {
	*workbenchPluginViewKernel
	failure *core.PluginHostFailure
}

func (k *editorReplyKernel) AuthorizePluginHostAPI(context.Context, string, string, []string) (core.PluginHostAPIAuthorization, error) {
	return core.PluginHostAPIAuthorization{Allowed: true}, nil
}

func (k *editorReplyKernel) RespondPluginHostRequest(_ context.Context, session, _ string, _ json.RawMessage, failure *core.PluginHostFailure) error {
	k.failure = failure
	k.sessions[session] <- core.BackendEvent{Type: "stateChanged", State: "stopped"}
	return nil
}

func trackEditorWrites(t *testing.T, h *harness, d *document) func(int, string) *core.PluginHostFailure {
	t.Helper()
	kernel := &editorReplyKernel{workbenchPluginViewKernel: newWorkbenchPluginViewKernel()}
	runner := pluginbackend.New(kernel, h.app.plugins.HostServices)
	session := pluginbackend.Session{ID: "s1", PluginID: declarativeUIPluginID}
	kernel.sessions[session.ID] = make(chan core.BackendEvent, 1)
	d.custom.view.input.writes = runner.BeginEditorSave(session.PluginID, documentPublicID(d))
	return func(version int, text string) *core.PluginHostFailure {
		t.Helper()
		payload, err := json.Marshal(map[string]any{
			"hostRequestID": "edit", "service": "editor", "params": editorWriteParams(t, h, d, version, text),
		})
		if err != nil {
			t.Fatal(err)
		}
		kernel.sessions[session.ID] <- core.BackendEvent{
			Type: pluginbackend.EventHostRequest, Method: pluginhost.MethodPrefix + "editor/applyEdits", Result: payload,
		}
		if err := callOnWindowErr(h, "editor response", func(ctx context.Context) error {
			return runner.Serve(ctx, session, nil)
		}); err != nil {
			t.Fatal(err)
		}
		return kernel.failure
	}
}

func TestNativeCustomEditorSaveNativeFailureAndRejectedWrite(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	submit := trackEditorWrites(t, h, d)
	if err := h.driver.Type("first "); err != nil {
		t.Fatal(err)
	}
	saveEditorChord(t, h)
	// Reject in the service before Edit reaches the window. The native
	// deadline then ends the save without waiting on the Runner.
	if failure := submit(-1, "first "); failure == nil || failure.Code != pluginservice.CodeInvalidParams {
		t.Fatalf("expected invalid edit, got %+v", failure)
	}
	editor.reply <- context.DeadlineExceeded
	h.await("native timeout", func() bool { return editor.released && strings.Contains(lastNotification(h), "timed out") })
	if failure := submit(d.view.Revision(), ""); failure != nil {
		t.Fatal(failure)
	}
	if failure := submit(d.view.Revision(), "first "); failure != nil {
		t.Fatal(failure)
	}
	// The failed callback may have lost a different edit. Its identity
	// cannot be inferred from a resubmission of the known refusal.
	discard := refuseEditorClose(t, h, d, editor)
	discard(h.app)
	editor.reply <- nil
	saveEditorChord(t, h)
	h.await("confirmed host text", func() bool { return editor.released && !d.saving })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "first # Title\n" || d.dirty() {
		t.Fatalf("disk=%q err=%v dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorRejectedInputNeedsResubmission(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	if err := h.driver.Type("first "); err != nil {
		t.Fatal(err)
	}
	saveEditorChord(t, h)
	if failure := writeBackEditor(t, h, d, d.view.Revision()+1, "first "); failure == nil || failure.Code != pluginservice.CodeVersionConflict {
		t.Fatalf("expected stale edit, got %+v", failure)
	}
	h.await("rejected write", func() bool { return editor.released })
	checkEditorResubmission(t, h, d, editor, func() {
		if failure := writeBackEditor(t, h, d, d.view.Revision(), "first "); failure != nil {
			t.Fatal(failure)
		}
	})
}

func checkEditorResubmission(t *testing.T, h *harness, d *document, editor *delayedEditor, resubmit func()) {
	t.Helper()
	p := h.app.project
	saveEditorChord(t, h)
	editor.reply <- nil
	h.await("empty retry", func() bool { return editor.released && !d.saving })
	if !d.dirty() || d.dirtySnapshot() {
		t.Fatal("empty retry confirmed input that was never applied")
	}
	var calls int
	var closed bool
	h.app.saveBeforeClose(p, d, func(ok bool) { calls++; closed = ok })
	editor.reply <- nil
	h.await("refusing to close", func() bool { return calls > 0 })
	if calls != 1 || closed || !d.dirty() {
		t.Fatalf("closed with unconfirmed input: calls=%d closed=%v dirty=%v", calls, closed, d.dirty())
	}
	resubmit()
	h.app.saveBeforeClose(p, d, func(ok bool) { calls++; closed = ok })
	editor.reply <- nil
	h.await("closing after re-submission", func() bool { return calls > 1 })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "first # Title\n" || calls != 2 || !closed || d.dirty() {
		t.Fatalf("disk=%q err=%v callbacks=%d closed=%v dirty=%v", data, err, calls, closed, d.dirty())
	}
}

func TestNativeCustomEditorDiscardCancelsProjectClose(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	p := h.app.project
	d.conflicted, d.conflictMissing = true, true
	var cancelled int
	h.app.requestCloseProjectWithCancel(nil, func() { cancelled++ })
	h.await("a pending native save", func() bool { return editor.calls > 0 })
	h.app.discardDeletedDocument(p, d)
	editor.reply <- nil
	h.settle()
	if p.docs.find(d.id) != nil || cancelled != 1 || h.app.closingProject || !editor.released {
		t.Fatalf("discard left a pending close: cancelled=%d closing=%v released=%v", cancelled, h.app.closingProject, editor.released)
	}
	h.app.closeProject()
	h.await("a subsequent project close", func() bool { return h.app.project == nil })
	if cancelled != 1 {
		t.Fatalf("cancelled %d times", cancelled)
	}
}

func TestNativeCustomEditorNativeFailureNeedsResubmission(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	if err := h.driver.Type("first "); err != nil {
		t.Fatal(err)
	}
	saveEditorChord(t, h)
	editor.reply <- context.DeadlineExceeded
	h.await("native timeout", func() bool { return editor.released && strings.Contains(lastNotification(h), "timed out") })
	checkEditorResubmission(t, h, d, editor, func() {
		if failure := writeBackEditor(t, h, d, d.view.Revision(), "first "); failure != nil {
			t.Fatal(failure)
		}
	})
}

func TestNativeCustomEditorFocusLossDuringSave(t *testing.T) {
	for _, stage := range []string{"callback", "disk", "hard link"} {
		t.Run(stage, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			a, p := h.app, h.app.project
			insertFirst(t, d, "old ")
			write := a.documentWriter
			var release chan struct{}
			if stage == "disk" {
				release = make(chan struct{})
				a.documentWriter = func(path string, data, expected []byte) error {
					select {
					case <-release:
						return write(path, data, expected)
					case <-t.Context().Done():
						return t.Context().Err()
					}
				}
			}
			a.settings.DisableAutoSave = false
			a.saveDocumentMode(p, d.id, saveAuto)
			if stage == "disk" {
				editor.reply <- nil
				h.await("first snapshot", func() bool { return editor.released && d.saving })
				a.documentWriter = write
			}
			if err := h.driver.Type("late "); err != nil {
				t.Fatal(err)
			}
			h.openMarkdown("other.txt")
			if stage == "disk" {
				close(release)
			} else {
				editor.reply <- nil
			}
			h.await("the hidden editor's next input", func() bool {
				return editor.calls == 2 || editor.released && !d.saving
			})
			if editor.calls != 2 || editor.released || p.selectedDocument(p.docs.group) == d {
				t.Fatalf("focus loss skipped the new input: saves=%d released=%v", editor.calls, editor.released)
			}
			if failure := writeBackEditor(t, h, d, d.view.Revision(), "late "); failure != nil {
				t.Fatal(failure)
			}
			if stage == "hard link" {
				a.documentWriter = func(string, []byte, []byte) error {
					return &documentio.HardLinkRequired{Identity: "linked"}
				}
				defer func() { a.documentWriter = write }()
			}
			editor.reply <- nil
			h.await("auto save without returning to the tab", func() bool { return editor.released && !d.saving })
			if stage == "hard link" {
				if !d.linkedAutoSaveOff || len(a.prompts.queue) != 0 || !d.dirty() {
					t.Fatalf("automatic retry asked for consent or lost edits: stopped=%v prompts=%d dirty=%v", d.linkedAutoSaveOff, len(a.prompts.queue), d.dirty())
				}
				if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" {
					t.Fatalf("automatic retry wrote a linked file: disk=%q error=%v", data, err)
				}
				return
			}
			if data, err := os.ReadFile(d.path); err != nil || string(data) != "late old # Title\n" || d.dirty() || editor.calls != 2 {
				t.Fatalf("disk=%q error=%v dirty=%v saves=%d", data, err, d.dirty(), editor.calls)
			}
		})
	}
}

func TestNativeCustomEditorFocusLossWaitsForNativeCallback(t *testing.T) {
	for _, focus := range []string{"window", "other tab"} {
		t.Run(focus, func(t *testing.T) { checkNativeFocusSave(t, focus) })
	}
}

func checkNativeFocusSave(t *testing.T, focus string) {
	t.Helper()
	h, d, editor := openDelayedEditor(t)
	if focus == "window" {
		insertFirst(t, d, "old ")
	}
	h.app.settings.DisableAutoSave = false
	if err := h.driver.Type("first "); err != nil {
		t.Fatal(err)
	}
	write := h.app.documentWriter
	writes := make(chan string, 2)
	h.app.documentWriter = func(path string, data, expected []byte) error {
		writes <- string(data)
		return write(path, data, expected)
	}
	if focus == "window" {
		h.app.onFocusLost()
	} else {
		if d.dirty() {
			t.Fatal("the host should not know about the first edit yet")
		}
		h.openMarkdown("other.txt")
		h.await("the hidden editor's save request", func() bool { return editor.calls > 0 })
	}
	if d.saving || editor.calls != 1 || editor.released {
		t.Fatalf("saved before native reply: saving=%v calls=%d released=%v", d.saving, editor.calls, editor.released)
	}
	if failure := writeBackEditor(t, h, d, d.view.Revision(), "first "); failure != nil {
		t.Fatal(failure)
	}
	editor.reply <- nil
	h.await("auto save after native reply", func() bool { return editor.released && !d.saving })
	want := "first # Title\n"
	if focus == "window" {
		want = "first old # Title\n"
	}
	if len(writes) != 1 || <-writes != want {
		t.Fatal("expected exactly one write of the final text")
	}
	if data, err := os.ReadFile(d.path); err != nil || string(data) != want || d.dirty() {
		t.Fatalf("disk=%q, error=%v, dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorUnidentifiedFailureNeedsExplicitDecision(t *testing.T) {
	for _, when := range []string{"before save", "during save"} {
		t.Run(when, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			submit := trackEditorWrites(t, h, d)
			if err := h.driver.Type("A"); err != nil {
				t.Fatal(err)
			}
			if when == "during save" {
				saveEditorChord(t, h)
			}
			d.custom.view.input.writes.Reject(context.DeadlineExceeded)
			if failure := submit(d.view.Revision(), "B"); failure != nil {
				t.Fatal(failure)
			}
			if when == "during save" {
				editor.reply <- nil
				h.await("failed native call", func() bool { return editor.released })
			}
			discard := refuseEditorClose(t, h, d, editor)
			if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" {
				t.Fatalf("unrelated input acknowledged A: disk=%q err=%v", data, err)
			}
			discard(h.app)
			var closed bool
			h.app.saveBeforeClose(h.app.project, d, func(ok bool) { closed = ok })
			editor.reply <- nil
			h.await("close after keeping the host text", func() bool { return closed })
			if data, err := os.ReadFile(d.path); err != nil || string(data) != "B# Title\n" || d.dirty() {
				t.Fatalf("disk=%q error=%v dirty=%v", data, err, d.dirty())
			}
		})
	}
}

func TestNativeCustomEditorAnotherWriteCannotConfirmRejectedInput(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	submit := trackEditorWrites(t, h, d)
	if failure := submit(d.view.Revision()+1, "A"); failure == nil || failure.Code != pluginservice.CodeVersionConflict {
		t.Fatalf("expected stale edit, got %+v", failure)
	}
	if failure := submit(d.view.Revision(), "B"); failure != nil {
		t.Fatal(failure)
	}
	closed, answered := false, false
	checkClose := func() {
		t.Helper()
		answered = false
		h.app.saveBeforeClose(h.app.project, d, func(ok bool) { closed, answered = ok, true })
		editor.reply <- nil
		h.await("save before closing", func() bool { return answered })
	}
	checkClose()
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" || closed || !d.dirty() {
		t.Fatalf("unrelated edit confirmed A: disk=%q err=%v closed=%v dirty=%v", data, err, closed, d.dirty())
	}
	if failure := submit(d.view.Revision(), "A"); failure != nil {
		t.Fatal(failure)
	}
	checkClose()
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "AB# Title\n" || !closed || d.dirty() {
		t.Fatalf("resubmission: disk=%q err=%v closed=%v dirty=%v", data, err, closed, d.dirty())
	}
}

func TestNativeCustomEditorFilterFailureCanBeDiscarded(t *testing.T) {
	h, d, editor := openDelayedEditor(t)
	trackEditorWrites(t, h, d)
	h.clickNamed("Filter")
	if err := h.driver.Type("query"); err != nil {
		t.Fatal(err)
	}
	reject := func() func(*App) {
		t.Helper()
		d.custom.view.input.writes.Reject(context.DeadlineExceeded)
		saveEditorChord(t, h)
		editor.reply <- nil
		h.await("filter failure", func() bool { return editor.released && d.dirty() })
		list := h.app.notifications.list
		if len(list) == 0 || list[0].actLabel != "Discard unconfirmed input" || list[0].act == nil {
			t.Fatalf("missing recovery action: %q", lastNotification(h))
		}
		return list[0].act
	}
	first := reject()
	second := reject()
	first(h.app)
	if !d.dirty() {
		t.Fatal("an old notification acknowledged a later refusal")
	}
	second(h.app)
	if d.dirty() {
		t.Fatal("filter failure still blocks the document")
	}
	saveEditorChord(t, h)
	editor.reply <- nil
	h.await("manual save after discard", func() bool { return editor.released })
	var closed bool
	h.app.saveBeforeClose(h.app.project, d, func(ok bool) { closed = ok })
	editor.reply <- nil
	h.await("close after discard", func() bool { return closed })
	if data, err := os.ReadFile(d.path); err != nil || string(data) != "# Title\n" || d.dirty() {
		t.Fatalf("discard changed text: disk=%q err=%v dirty=%v", data, err, d.dirty())
	}
}

func TestNativeCustomEditorHardLinkChoiceIsForOneSave(t *testing.T) {
	for _, outcome := range []string{"timeout", "no changes", "success"} {
		t.Run(outcome, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			a, p := h.app, h.app.project
			trackEditorWrites(t, h, d)
			// Use a real pair of hard links, including a path the editor never opens.
			other := d.path + ".linked"
			if err := os.Link(d.path, other); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.Remove(other); err != nil {
					t.Error(err)
				}
			}()
			checkLinks := func(want string) {
				t.Helper()
				for _, path := range []string{d.path, other} {
					if data, err := os.ReadFile(path); err != nil || string(data) != want {
						t.Fatalf("link %s: disk=%q error=%v, want %q", path, data, err, want)
					}
				}
			}
			ask := func() {
				t.Helper()
				a.saveDocument(p, d.id)
				editor.reply <- nil
				h.await("hard link choice", func() bool { return editor.released && !d.saving })
				if len(a.prompts.queue) != 1 {
					t.Fatalf("expected a new hard link prompt, got %d", len(a.prompts.queue))
				}
			}
			insertFirst(t, d, "old ")
			ask()
			if outcome == "no changes" && (!d.view.Undo() || d.dirtySnapshot()) {
				t.Fatal("undo did not restore the saved snapshot")
			}
			choice := 1 // update all links
			a.answerPrompt(&choice)
			if editor.released || editor.calls != 2 {
				t.Fatal("the user's choice must still wait for the editor")
			}
			switch outcome {
			case "timeout":
				editor.reply <- context.DeadlineExceeded
				h.await("native reply timeout", func() bool { return editor.released })
				list := a.notifications.list
				if len(list) == 0 || list[0].act == nil || list[0].actLabel != "Discard unconfirmed input" {
					t.Fatalf("missing recovery action: %q", lastNotification(h))
				}
				list[0].act(a)
			case "no changes":
				editor.reply <- nil
				h.await("cancelled save", func() bool { return editor.released && !d.saving })
			case "success":
				editor.reply <- nil
				h.await("authorized write", func() bool { return editor.released && !d.saving })
				checkLinks("old # Title\n")
				if d.dirty() || len(a.prompts.queue) != 0 {
					t.Fatal("the authorized write did not complete")
				}
				return
			}
			checkLinks("# Title\n")
			insertFirst(t, d, "later ")
			var result error
			replies := 0
			a.pluginSave(p, d, "other", func(err error) { result = err; replies++ })
			h.await("plugin save refused", func() bool { return replies != 0 })
			checkLinks("# Title\n")
			if replies != 1 || hostErrorCode(result) != pluginservice.CodePreconditionFailed || !d.dirty() || len(a.prompts.queue) != 0 {
				t.Fatalf("plugin save: err=%v replies=%d dirty=%v prompts=%d", result, replies, d.dirty(), len(a.prompts.queue))
			}
			ask()
			a.answerPrompt(nil)
			checkLinks("# Title\n")
		})
	}
}
