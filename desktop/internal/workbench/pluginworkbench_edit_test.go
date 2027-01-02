package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

type spyPlanEditsKernel struct {
	*testKernel
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
	wake    func()
	err     error
}

func (k *spyPlanEditsKernel) PlanEditorTextEdits(ctx context.Context, request core.EditorTextEditPlanRequest) (core.EditorTextEditPlan, error) {
	k.calls.Add(1)
	if k.started != nil {
		select {
		case <-k.started:
		default:
			close(k.started)
			if k.wake != nil {
				k.wake()
			}
		}
	}
	if k.release != nil {
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.EditorTextEditPlan{}, ctx.Err()
		}
	}
	if k.err != nil {
		return core.EditorTextEditPlan{}, k.err
	}
	return k.testKernel.Client.PlanEditorTextEdits(ctx, request)
}

func awaitEditSignal(t *testing.T, h *harness, what string, ch <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for {
		select {
		case <-ch:
			return
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump while waiting for %s: %v", what, err)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func awaitEditError(t *testing.T, h *harness, what string, ch <-chan error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for {
		select {
		case err := <-ch:
			return err
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump while waiting for %s: %v", what, err)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func rangeEdit(startLine, startCol, endLine, endCol int, text string) pluginservice.RangeEdit {
	return pluginservice.RangeEdit{
		Range: pluginservice.Range{
			Start: pluginservice.Position{Line: startLine, Column: startCol},
			End:   pluginservice.Position{Line: endLine, Column: endCol},
		},
		Text: text,
	}
}

func TestPluginWorkbenchEditNormalizesLineEndingsAndHandlesCR(t *testing.T) {
	cases := []struct {
		name    string
		initial string
		edits   []pluginservice.RangeEdit
		want    string
	}{
		{
			name:    "CRLF document normalizes inserted line breaks to CRLF",
			initial: "a\r\nb",
			edits:   []pluginservice.RangeEdit{rangeEdit(2, 1, 2, 1, "x\ny\r\n")},
			want:    "a\r\nx\r\ny\r\nb",
		},
		{
			name:    "lone CR terminates a line",
			initial: "a\rb",
			edits:   []pluginservice.RangeEdit{rangeEdit(2, 1, 2, 2, "B")},
			want:    "a\rB",
		},
		{
			name:    "mixed endings rewrite inserted breaks to first separator",
			initial: "a\nb\r\nc",
			edits:   []pluginservice.RangeEdit{rangeEdit(3, 1, 3, 1, "1\r2")},
			want:    "a\nb\r\n1\n2c",
		},
		{
			name:    "LF document normalizes CRLF insertion to LF",
			initial: "a\nb",
			edits:   []pluginservice.RangeEdit{rangeEdit(2, 1, 2, 1, "x\r\ny")},
			want:    "a\nx\nyb",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			root, d := openNote(t, h, tc.initial)
			w := pluginWorkbench{app: h.app}
			result, err := callOnWindow(h, "edit", func(ctx context.Context) (pluginservice.EditResult, error) {
				return w.Edit(ctx, root, pluginservice.EditRequest{
					DocumentID:      documentPublicID(d),
					ExpectedVersion: d.view.Revision(),
					Edits:           tc.edits,
				})
			})
			if err != nil {
				t.Fatalf("Edit() error = %v, want %q", err, tc.want)
			}
			if !result.Applied {
				t.Fatalf("Edit() Applied = false, want true")
			}
			if got := d.view.TextSnapshot().String(); got != tc.want {
				t.Fatalf("text = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPluginWorkbenchEditLoneCRForcesFullLSPSync(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root, d := openNote(t, h, "a\rb")
	d.sync.pending = []core.PluginTextChange{{Text: "stale"}}
	d.sync.full = false
	service, err := pluginservice.Open(&testKernel{Client: core.NewClient()}, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	w := pluginWorkbench{app: h.app}

	res, err := callOnWindow(h, "cr edit", func(ctx context.Context) (pluginservice.EditResult, error) {
		return w.Edit(ctx, root, pluginservice.EditRequest{
			DocumentID:      documentPublicID(d),
			ExpectedVersion: d.view.Revision(),
			Edits:           []pluginservice.RangeEdit{rangeEdit(2, 1, 2, 2, "B")},
		})
	})
	if err != nil || !res.Applied {
		t.Fatalf("Edit() = %+v, %v", res, err)
	}
	if got := d.view.TextSnapshot().String(); got != "a\rB" {
		t.Fatalf("text = %q, want %q", got, "a\rB")
	}
	if !d.sync.full || len(d.sync.pending) != 0 {
		t.Fatalf("sync state after lone-CR edit = full:%v pending:%d, want full:true pending:0", d.sync.full, len(d.sync.pending))
	}
}

func TestPluginWorkbenchEditUTF16AndOrdering(t *testing.T) {
	cases := []struct {
		name    string
		initial string
		edits   []pluginservice.RangeEdit
		want    string
	}{
		{
			name:    "emoji counts two UTF-16 code units",
			initial: "a😀b",
			edits:   []pluginservice.RangeEdit{rangeEdit(1, 2, 1, 4, "X")},
			want:    "aXb",
		},
		{
			name:    "combining mark is its own UTF-16 unit",
			initial: "e\u0301x",
			edits:   []pluginservice.RangeEdit{rangeEdit(1, 2, 1, 3, "")},
			want:    "ex",
		},
		{
			name:    "same-position inserts preserve caller order",
			initial: "z",
			edits: []pluginservice.RangeEdit{
				rangeEdit(1, 1, 1, 1, "x"),
				rangeEdit(1, 1, 1, 1, "y"),
			},
			want: "xyz",
		},
		{
			name:    "insert at replacement start stays adjacent regardless of batch order",
			initial: "abcd",
			edits: []pluginservice.RangeEdit{
				rangeEdit(1, 2, 1, 4, "R"),
				rangeEdit(1, 2, 1, 2, "I"),
			},
			want: "aIRd",
		},
		{
			name:    "multi-line out-of-order batch",
			initial: "one\ntwo\nthree",
			edits: []pluginservice.RangeEdit{
				rangeEdit(3, 1, 3, 6, "3"),
				rangeEdit(1, 1, 1, 4, "1"),
				rangeEdit(1, 4, 2, 4, ""),
			},
			want: "1\n3",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			root, d := openNote(t, h, tc.initial)
			w := pluginWorkbench{app: h.app}
			result, err := callOnWindow(h, "edit", func(ctx context.Context) (pluginservice.EditResult, error) {
				return w.Edit(ctx, root, pluginservice.EditRequest{
					DocumentID:      documentPublicID(d),
					ExpectedVersion: d.view.Revision(),
					Edits:           tc.edits,
				})
			})
			if err != nil {
				t.Fatalf("Edit() error = %v", err)
			}
			if !result.Applied || d.view.TextSnapshot().String() != tc.want {
				t.Fatalf("result=%+v text=%q, want %q", result, d.view.TextSnapshot().String(), tc.want)
			}
		})
	}
}

func TestPluginWorkbenchEditRejectsInvalidRangesWithoutMutating(t *testing.T) {
	cases := []struct {
		name       string
		initial    string
		edits      []pluginservice.RangeEdit
		wantReason string
	}{
		{name: "line zero", initial: "ab\ncd", edits: []pluginservice.RangeEdit{rangeEdit(0, 1, 0, 1, "x")}, wantReason: "rangeOutOfBounds"},
		{name: "column zero", initial: "ab\ncd", edits: []pluginservice.RangeEdit{rangeEdit(1, 0, 1, 0, "x")}, wantReason: "rangeOutOfBounds"},
		{name: "past line end", initial: "ab\ncd", edits: []pluginservice.RangeEdit{rangeEdit(1, 4, 1, 4, "x")}, wantReason: "rangeOutOfBounds"},
		{name: "between CR and LF", initial: "a\r\nb", edits: []pluginservice.RangeEdit{rangeEdit(1, 3, 1, 3, "x")}, wantReason: "rangeOutOfBounds"},
		{name: "reversed range", initial: "abc", edits: []pluginservice.RangeEdit{rangeEdit(1, 3, 1, 1, "")}, wantReason: "reversed"},
		{name: "splits surrogate pair", initial: "a😀b", edits: []pluginservice.RangeEdit{rangeEdit(1, 3, 1, 4, "")}, wantReason: "splitsSurrogatePair"},
		{name: "overlapping ranges", initial: "abcdef", edits: []pluginservice.RangeEdit{rangeEdit(1, 3, 1, 5, ""), rangeEdit(1, 1, 1, 4, "")}, wantReason: "overlappingRanges"},
		{name: "negative coordinate", initial: "abc", edits: []pluginservice.RangeEdit{rangeEdit(-1, 1, 1, 1, "x")}},
		{name: "invalid utf8", initial: "abc", edits: []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 1, string([]byte{0xff}))}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			root, d := openNote(t, h, tc.initial)
			beforeRev := d.view.Revision()
			w := pluginWorkbench{app: h.app}
			_, err := callOnWindow(h, "invalid edit", func(ctx context.Context) (pluginservice.EditResult, error) {
				return w.Edit(ctx, root, pluginservice.EditRequest{
					DocumentID:      documentPublicID(d),
					ExpectedVersion: beforeRev,
					Edits:           tc.edits,
				})
			})
			var hostErr *pluginservice.HostError
			if !errors.As(err, &hostErr) || hostErr.Code != pluginservice.CodeInvalidParams {
				t.Fatalf("err = %v, want %s", err, pluginservice.CodeInvalidParams)
			}
			if tc.wantReason != "" && hostErr.Details["reason"] != tc.wantReason {
				t.Fatalf("details = %+v, want reason %q", hostErr.Details, tc.wantReason)
			}
			if got := d.view.TextSnapshot().String(); got != tc.initial || d.view.Revision() != beforeRev {
				t.Fatalf("rejected edit mutated document: text=%q rev=%d (want %q rev=%d)", got, d.view.Revision(), tc.initial, beforeRev)
			}
		})
	}
}

func TestPluginWorkbenchEditEmptyBatchAndPreconditionsSkipPlanner(t *testing.T) {
	spy := &spyPlanEditsKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, spy)
	root, d := openNote(t, h, "alpha")
	w := pluginWorkbench{app: h.app}
	rev := d.view.Revision()

	emptyRes, err := callOnWindow(h, "empty edit", func(ctx context.Context) (pluginservice.EditResult, error) {
		return w.Edit(ctx, root, pluginservice.EditRequest{DocumentID: documentPublicID(d), ExpectedVersion: rev})
	})
	if err != nil || !emptyRes.Applied || emptyRes.Version != rev || spy.calls.Load() != 0 {
		t.Fatalf("empty batch = %+v, err=%v, calls=%d", emptyRes, err, spy.calls.Load())
	}

	start := pluginservice.Position{Line: 1, Column: 1}
	selection := &pluginservice.Selection{Anchor: start, Active: start}
	_, err = callOnWindow(h, "empty selection edit", func(ctx context.Context) (pluginservice.EditResult, error) {
		return w.Edit(ctx, root, pluginservice.EditRequest{
			DocumentID: documentPublicID(d), ExpectedVersion: rev,
			SelectionBefore: selection, SelectionAfter: selection,
		})
	})
	if hostErrorCode(err) != pluginservice.CodeInvalidParams || spy.calls.Load() != 0 {
		t.Fatalf("empty batch with selections: %v", err)
	}

	_, err = callOnWindow(h, "stale edit", func(ctx context.Context) (pluginservice.EditResult, error) {
		return w.Edit(ctx, root, pluginservice.EditRequest{
			DocumentID:      documentPublicID(d),
			ExpectedVersion: rev + 1,
			Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 2, "A")},
		})
	})
	if hostErrorCode(err) != pluginservice.CodeVersionConflict || spy.calls.Load() != 0 {
		t.Fatalf("stale = %v, calls=%d", err, spy.calls.Load())
	}

	d.large = true
	_, err = callOnWindow(h, "large edit", func(ctx context.Context) (pluginservice.EditResult, error) {
		return w.Edit(ctx, root, pluginservice.EditRequest{
			DocumentID:      documentPublicID(d),
			ExpectedVersion: rev,
			Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 2, "A")},
		})
	})
	d.large = false
	if hostErrorCode(err) != pluginservice.CodeLimitExceeded || spy.calls.Load() != 0 {
		t.Fatalf("large = %v, calls=%d", err, spy.calls.Load())
	}

	d.view.SetReadOnly(true)
	_, err = callOnWindow(h, "read-only edit", func(ctx context.Context) (pluginservice.EditResult, error) {
		return w.Edit(ctx, root, pluginservice.EditRequest{
			DocumentID:      documentPublicID(d),
			ExpectedVersion: rev,
			Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 2, "A")},
		})
	})
	d.view.SetReadOnly(false)
	if hostErrorCode(err) != pluginservice.CodeReadOnly || spy.calls.Load() != 0 {
		t.Fatalf("read-only = %v, calls=%d", err, spy.calls.Load())
	}

	input := d.view.TextInput(app.TextInputContext{ID: d.hit})
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "ime"}); err != nil {
		t.Fatal(err)
	}
	_, err = callOnWindow(h, "composing edit", func(ctx context.Context) (pluginservice.EditResult, error) {
		return w.Edit(ctx, root, pluginservice.EditRequest{
			DocumentID:      documentPublicID(d),
			ExpectedVersion: rev,
			Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 2, "A")},
		})
	})
	if hostErrorCode(err) != pluginservice.CodeBusy || spy.calls.Load() != 0 {
		t.Fatalf("composing = %v, calls=%d", err, spy.calls.Load())
	}
}

func TestPluginWorkbenchEditViaPluginServiceRPC(t *testing.T) {
	kernel := &testKernel{Client: core.NewClient()}
	h := newHarness(t, kernel)
	root, d := openNote(t, h, "a\r\nb\r\nc")
	service, err := pluginservice.Open(kernel, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := service.AttachWorkbench(pluginWorkbench{app: h.app}); err != nil {
		t.Fatal(err)
	}
	workspace := service.Contexts.Open(root)
	docID := documentPublicID(d)
	caller := func(ctx context.Context) context.Context {
		return pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: "dev.lithe.test.edits", SessionID: "s1"})
	}
	callRPC := func(method string, payload map[string]any) (json.RawMessage, *pluginhost.Failure) {
		t.Helper()
		payload["context"] = workspace.ContextRef
		params, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		type rpcOut struct {
			raw     json.RawMessage
			failure *pluginhost.Failure
		}
		out, err := callOnWindow(h, method, func(ctx context.Context) (rpcOut, error) {
			raw, failure := service.HostServices.Respond(caller(ctx), pluginhost.MethodPrefix+method, params)
			return rpcOut{raw: raw, failure: failure}, nil
		})
		if err != nil {
			t.Fatalf("%s call failed: %v", method, err)
		}
		return out.raw, out.failure
	}

	pos := func(line, column int) pluginservice.Position {
		return pluginservice.Position{Line: line, Column: column}
	}
	before := pluginservice.Selection{Anchor: pos(2, 2), Active: pos(1, 1)}
	after := pluginservice.Selection{Anchor: pos(3, 3), Active: pos(3, 1)}
	change := map[string]any{
		"documentID": docID, "expectedVersion": d.view.Revision(),
		"selectionBefore": before, "selectionAfter": after,
		"edits": []map[string]any{{"range": pluginservice.Range{Start: pos(2, 1), End: pos(2, 2)}, "text": "B1\nB2"}},
	}
	checkSelection := func(want pluginservice.Selection) {
		t.Helper()
		raw, refusal := callRPC("editor/getSelections", map[string]any{"documentID": docID})
		var got pluginservice.SelectionsResult
		if refusal != nil || json.Unmarshal(raw, &got) != nil || !got.SupportsEditSelections ||
			len(got.Selections) != 1 || got.Selections[0] != want {
			t.Fatalf("selection = %s (%v), want %+v", raw, refusal, want)
		}
	}
	revision := d.view.Revision()
	for _, field := range []string{"selectionBefore", "selectionAfter"} {
		saved := change[field]
		for _, invalid := range []any{nil, pluginservice.Selection{Anchor: pos(3, 4), Active: pos(1, 1)}} {
			change[field] = invalid
			_, refusal := callRPC("editor/applyEdits", change)
			if refusal == nil || refusal.Code != pluginservice.CodeInvalidParams || d.view.Revision() != revision {
				t.Fatalf("accepted invalid %s: %v", field, invalid)
			}
			if invalid != nil {
				var details struct{ Field string }
				if json.Unmarshal(refusal.Details, &details) != nil || details.Field != field {
					t.Fatalf("missing %s detail: %s", field, refusal.Details)
				}
			}
		}
		change[field] = saved
	}
	if _, refusal := callRPC("editor/applyEdits", change); refusal != nil {
		t.Fatal(refusal)
	}
	checkSelection(after)
	if !d.view.Undo() || d.view.TextSnapshot().String() != "a\r\nb\r\nc" {
		t.Fatal("one undo did not restore the document")
	}
	checkSelection(before)
	if !d.view.Redo() {
		t.Fatal("missing redo")
	}
	checkSelection(after)
	d.view.Undo()

	_, failure := callRPC("editor/applyEdits", map[string]any{
		"documentID":      docID,
		"expectedVersion": d.view.Revision(),
		"edits": []map[string]any{
			{"range": map[string]any{"start": map[string]int{"line": 2, "column": 1}, "end": map[string]int{"line": 2, "column": 2}}, "text": "B1\nB2"},
		},
	})
	if failure != nil {
		t.Fatalf("editor/applyEdits failure = %+v", failure)
	}
	if got := d.view.TextSnapshot().String(); got != "a\r\nB1\r\nB2\r\nc" {
		t.Fatalf("after applyEdits = %q", got)
	}

	_, failure = callRPC("editor/insertText", map[string]any{
		"documentID":      docID,
		"expectedVersion": d.view.Revision(),
		"at":              map[string]int{"line": 1, "column": 2},
		"text":            "\n!",
	})
	if failure != nil {
		t.Fatalf("editor/insertText failure = %+v", failure)
	}
	if got := d.view.TextSnapshot().String(); got != "a\r\n!\r\nB1\r\nB2\r\nc" {
		t.Fatalf("after insertText = %q", got)
	}

	_, failure = callRPC("editor/replaceSelections", map[string]any{
		"documentID":      docID,
		"expectedVersion": d.view.Revision(),
		"selections": []map[string]any{
			{"anchor": map[string]int{"line": 1, "column": 1}, "active": map[string]int{"line": 1, "column": 2}},
			{"anchor": map[string]int{"line": 5, "column": 2}, "active": map[string]int{"line": 5, "column": 1}},
		},
		"replacements": []string{"A", "C"},
	})
	if failure != nil {
		t.Fatalf("editor/replaceSelections failure = %+v", failure)
	}
	if got := d.view.TextSnapshot().String(); got != "A\r\n!\r\nB1\r\nB2\r\nC" {
		t.Fatalf("after replaceSelections = %q", got)
	}
}

func TestPluginWorkbenchEditVersionConflictAfterPlanning(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	spy := &spyPlanEditsKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		started:    started,
		release:    release,
	}
	h := newHarness(t, spy)
	spy.wake = func() { h.app.post(func(*App) {}) }
	root, d := openNote(t, h, "alpha")
	initialRev := d.view.Revision()
	w := pluginWorkbench{app: h.app}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := w.Edit(ctx, root, pluginservice.EditRequest{
			DocumentID:      documentPublicID(d),
			ExpectedVersion: initialRev,
			Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 6, "PLUGIN")},
		})
		done <- err
		h.app.post(func(*App) {})
	}()
	consumed := false
	releaseOnce := func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}
	defer func() {
		cancel()
		releaseOnce()
		if !consumed {
			<-done
		}
	}()

	awaitEditSignal(t, h, "planner started", started)

	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: 5}, Text: "USER"}}); err != nil {
		t.Fatal(err)
	}
	userRev := d.view.Revision()
	releaseOnce()

	editErr := awaitEditError(t, h, "edit returned", done)
	consumed = true

	var hostErr *pluginservice.HostError
	if !errors.As(editErr, &hostErr) || hostErr.Code != pluginservice.CodeVersionConflict {
		t.Fatalf("err = %v, want %s", editErr, pluginservice.CodeVersionConflict)
	}
	if got := hostErr.Details["currentVersion"]; got != userRev {
		t.Fatalf("currentVersion = %v, want %d", got, userRev)
	}
	if got := d.view.TextSnapshot().String(); got != "USER" {
		t.Fatalf("document text = %q, want USER", got)
	}
}

type reopenCloseHooks struct {
	afterCloseDocument func()
	beforeCloseProject func()
	afterCloseProject  func()
}

// closeAndReopenProjectWithFile closes openDoc and waits for its asynchronous
// disk check and tab removal to finish, closes the project until neither a
// project nor an in-flight close remains, reopens root as a distinct *project,
// and opens nextPath in the reopened project.
func closeAndReopenProjectWithFile(t *testing.T, h *harness, root string, openDoc *document, nextPath string, hooks *reopenCloseHooks) *document {
	t.Helper()
	oldProject := h.app.project
	if oldProject == nil {
		t.Fatal("expected an open project before closing")
	}
	h.app.closeDocument(oldProject, openDoc.id)
	if hooks != nil && hooks.afterCloseDocument != nil {
		hooks.afterCloseDocument()
	}
	h.await("closed document before project close", func() bool {
		return oldProject.docs.find(openDoc.id) == nil
	})
	if hooks != nil && hooks.beforeCloseProject != nil {
		hooks.beforeCloseProject()
	}
	h.app.closeProject()
	if hooks != nil && hooks.afterCloseProject != nil {
		hooks.afterCloseProject()
	}
	h.await("closed project before reopen", func() bool {
		return h.app.project == nil && !h.app.closingProject
	})
	h.open(root)
	h.await("reopened project", func() bool {
		return h.app.project != nil && h.app.project != oldProject && !h.app.closingProject
	})
	reopenedProject := h.app.project
	h.app.openFile(reopenedProject, nextPath)
	h.await("reopened "+filepath.Base(nextPath), func() bool {
		return h.app.project == reopenedProject && reopenedProject.docs.byPath(nextPath) != nil
	})
	return reopenedProject.docs.byPath(nextPath)
}

func TestPluginWorkbenchEditRejectsReopenedProjectDuringPlanning(t *testing.T) {
	run := func(t *testing.T, overlapClose bool) {
		started := make(chan struct{})
		release := make(chan struct{})
		spy := &spyPlanEditsKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			started:    started,
			release:    release,
		}
		h := newHarness(t, spy)
		spy.wake = func() { h.app.post(func(*App) {}) }
		root, d := openNote(t, h, "alpha")
		docID := documentPublicID(d)
		initialRev := d.view.Revision()
		w := pluginWorkbench{app: h.app}

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := w.Edit(ctx, root, pluginservice.EditRequest{
				DocumentID:      docID,
				ExpectedVersion: initialRev,
				Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 6, "STALE")},
			})
			done <- err
			h.app.post(func(*App) {})
		}()
		consumed := false
		var releaseOnce sync.Once
		releasePlanner := func() { releaseOnce.Do(func() { close(release) }) }
		defer func() {
			cancel()
			releasePlanner()
			if !consumed {
				<-done
			}
		}()

		awaitEditSignal(t, h, "planner started", started)

		// Close and reopen the same folder as a fresh *project so the first opened
		// file reuses document ID "d1" and revision 0.
		other := filepath.Join(root, "other.txt")
		if err := os.WriteFile(other, []byte("other"), 0o600); err != nil {
			t.Fatal(err)
		}

		var hooks *reopenCloseHooks
		if overlapClose {
			// Wait for openNote's watch check to finish and stop the OS watch so
			// the in-flight document check and pending project-close write run in
			// a deterministic order (#3605).
			oldProject := h.app.project
			h.await("initial document check idle", func() bool { return !d.checking && !d.checkPending })
			for _, watch := range oldProject.docs.watches {
				watch.close()
			}
			oldProject.docs.watches = nil

			checkStarted := make(chan struct{})
			checkRelease := make(chan struct{})
			var startOnce, releaseCheckOnce sync.Once
			releaseCheck := func() { releaseCheckOnce.Do(func() { close(checkRelease) }) }
			treeWriteHeld := false
			releaseTreeWrite := func() {
				if treeWriteHeld {
					treeWriteHeld = false
					oldProject.tree.endWrite()
				}
			}
			defer func() {
				releaseCheck()
				releaseTreeWrite()
				h.app.documentReader = readDocument
			}()
			var readCount atomic.Int32
			h.app.documentReader = func(path string) ([]byte, error) {
				if readCount.Add(1) == 1 {
					startOnce.Do(func() {
						close(checkStarted)
						h.app.post(func(*App) {})
					})
					<-checkRelease
				}
				return readDocument(path)
			}

			d.checkPending = true
			h.app.scheduleDocumentChecks(oldProject)
			awaitEditSignal(t, h, "overlapping document check started", checkStarted)

			hooks = &reopenCloseHooks{
				afterCloseDocument: func() {
					if !d.checking || !d.checkPending {
						t.Fatalf("expected closeDocument to queue a follow-up check while checking=%v pending=%v", d.checking, d.checkPending)
					}
					releaseCheck()
				},
				beforeCloseProject: func() {
					if readCount.Load() < 2 {
						t.Fatalf("expected overlapping closeDocument to complete at least 2 disk checks, got %d", readCount.Load())
					}
					oldProject.tree.beginWrite()
					treeWriteHeld = true
				},
				afterCloseProject: func() {
					if !h.app.closingProject || h.app.project != oldProject {
						t.Fatalf("expected project close to wait asynchronously (closing=%v sameProject=%v)", h.app.closingProject, h.app.project == oldProject)
					}
					h.app.background(nil, time.Second, func(context.Context) func(*App) {
						return func(*App) { releaseTreeWrite() }
					})
				},
			}
		}

		reopened := closeAndReopenProjectWithFile(t, h, root, d, other, hooks)
		if documentPublicID(reopened) != docID || reopened.view.Revision() != initialRev {
			t.Fatalf("expected reopened doc to collide on id/rev (%s/%d), got %s/%d", docID, initialRev, documentPublicID(reopened), reopened.view.Revision())
		}

		releasePlanner()
		editErr := awaitEditError(t, h, "edit rejected after reopen", done)
		consumed = true

		if hostErrorCode(editErr) != pluginservice.CodeContextExpired {
			t.Fatalf("err = %v, want %s", editErr, pluginservice.CodeContextExpired)
		}
		if got := reopened.view.TextSnapshot().String(); got != "other" {
			t.Fatalf("reopened document was mutated: %q, want %q", got, "other")
		}
	}

	t.Run("reopen after close", func(t *testing.T) {
		run(t, false)
	})
	t.Run("in-flight document check overlaps close", func(t *testing.T) {
		run(t, true)
	})
}

func TestPluginWorkbenchEditCancelAndKernelError(t *testing.T) {
	t.Run("cancelled during planning", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		spy := &spyPlanEditsKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			started:    started,
			release:    release,
		}
		h := newHarness(t, spy)
		spy.wake = func() { h.app.post(func(*App) {}) }
		root, d := openNote(t, h, "alpha")
		w := pluginWorkbench{app: h.app}

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := w.Edit(ctx, root, pluginservice.EditRequest{
				DocumentID:      documentPublicID(d),
				ExpectedVersion: d.view.Revision(),
				Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 6, "BETA")},
			})
			done <- err
			h.app.post(func(*App) {})
		}()
		consumed := false
		defer func() {
			cancel()
			close(release)
			if !consumed {
				<-done
			}
		}()

		awaitEditSignal(t, h, "planner started", started)
		cancel()

		editErr := awaitEditError(t, h, "edit cancelled", done)
		consumed = true

		if !errors.Is(editErr, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", editErr)
		}
		if got := d.view.TextSnapshot().String(); got != "alpha" {
			t.Fatalf("cancelled edit mutated document: %q", got)
		}
	})

	t.Run("kernel error leaves document untouched", func(t *testing.T) {
		sentinel := errors.New("planner failed")
		spy := &spyPlanEditsKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			err:        sentinel,
		}
		h := newHarness(t, spy)
		root, d := openNote(t, h, "alpha")
		w := pluginWorkbench{app: h.app}

		_, err := callOnWindow(h, "kernel error edit", func(ctx context.Context) (pluginservice.EditResult, error) {
			return w.Edit(ctx, root, pluginservice.EditRequest{
				DocumentID:      documentPublicID(d),
				ExpectedVersion: d.view.Revision(),
				Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 6, "BETA")},
			})
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want %v", err, sentinel)
		}
		if got := d.view.TextSnapshot().String(); got != "alpha" {
			t.Fatalf("failed edit mutated document: %q", got)
		}
	})
}

func TestPlannedEditsToByteEditsGuards(t *testing.T) {
	valid, err := plannedEditsToByteEdits("a😀b", []core.EditorPlannedTextEdit{
		{Index: 0, UTF16Offset: 1, UTF16Length: 0, Text: "I"},
		{Index: 1, UTF16Offset: 1, UTF16Length: 2, Text: "R"},
	})
	if err != nil {
		t.Fatalf("valid adjacent edits failed: %v", err)
	}
	want := []editorview.TextEdit{
		{Range: editorview.Range{Start: 1, End: 1}, Text: "I"},
		{Range: editorview.Range{Start: 1, End: 5}, Text: "R"},
	}
	if !reflect.DeepEqual(valid, want) {
		t.Fatalf("valid = %+v, want %+v", valid, want)
	}

	cases := []struct {
		name  string
		text  string
		edits []core.EditorPlannedTextEdit
	}{
		{name: "negative offset", text: "abc", edits: []core.EditorPlannedTextEdit{{UTF16Offset: -1, UTF16Length: 0}}},
		{name: "negative length", text: "abc", edits: []core.EditorPlannedTextEdit{{UTF16Offset: 0, UTF16Length: -1}}},
		{name: "out of order", text: "abc", edits: []core.EditorPlannedTextEdit{{UTF16Offset: 2, UTF16Length: 0}, {UTF16Offset: 1, UTF16Length: 0}}},
		{name: "overlapping", text: "abc", edits: []core.EditorPlannedTextEdit{{UTF16Offset: 0, UTF16Length: 2}, {UTF16Offset: 1, UTF16Length: 1}}},
		{name: "past end", text: "ab", edits: []core.EditorPlannedTextEdit{{UTF16Offset: 3, UTF16Length: 0}}},
		{name: "splits surrogate", text: "a😀b", edits: []core.EditorPlannedTextEdit{{UTF16Offset: 2, UTF16Length: 1}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := plannedEditsToByteEdits(tc.text, tc.edits); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}
