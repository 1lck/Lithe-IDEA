package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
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
	err     error
}

func (k *spyPlanEditsKernel) PlanEditorTextEdits(ctx context.Context, request core.EditorTextEditPlanRequest) (core.EditorTextEditPlan, error) {
	k.calls.Add(1)
	if k.started != nil {
		select {
		case <-k.started:
		default:
			close(k.started)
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
		name    string
		initial string
		edits   []pluginservice.RangeEdit
	}{
		{name: "line zero", initial: "ab\ncd", edits: []pluginservice.RangeEdit{rangeEdit(0, 1, 0, 1, "x")}},
		{name: "column zero", initial: "ab\ncd", edits: []pluginservice.RangeEdit{rangeEdit(1, 0, 1, 0, "x")}},
		{name: "past line end", initial: "ab\ncd", edits: []pluginservice.RangeEdit{rangeEdit(1, 4, 1, 4, "x")}},
		{name: "between CR and LF", initial: "a\r\nb", edits: []pluginservice.RangeEdit{rangeEdit(1, 3, 1, 3, "x")}},
		{name: "reversed range", initial: "abc", edits: []pluginservice.RangeEdit{rangeEdit(1, 3, 1, 1, "")}},
		{name: "splits surrogate pair", initial: "a😀b", edits: []pluginservice.RangeEdit{rangeEdit(1, 3, 1, 4, "")}},
		{name: "overlapping ranges", initial: "abcdef", edits: []pluginservice.RangeEdit{rangeEdit(1, 3, 1, 5, ""), rangeEdit(1, 1, 1, 4, "")}},
		{name: "negative coordinate", initial: "abc", edits: []pluginservice.RangeEdit{rangeEdit(-1, 1, 1, 1, "x")}},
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
			if hostErrorCode(err) != "plugin.host.invalidParams" {
				t.Fatalf("err = %v, want plugin.host.invalidParams", err)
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
		releaseOnce()
		if !consumed {
			<-done
		}
	}()

	// Pump until PlanEditorTextEdits begins off the window thread.
	h.await("planner started", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})

	// Mutate the document on the window thread while planning is paused.
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: 5}, Text: "USER"}}); err != nil {
		t.Fatal(err)
	}
	userRev := d.view.Revision()
	releaseOnce()

	var editErr error
	h.await("edit returned", func() bool {
		select {
		case editErr = <-done:
			consumed = true
			return true
		default:
			return false
		}
	})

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
		root, d := openNote(t, h, "alpha")
		w := pluginWorkbench{app: h.app}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := w.Edit(ctx, root, pluginservice.EditRequest{
				DocumentID:      documentPublicID(d),
				ExpectedVersion: d.view.Revision(),
				Edits:           []pluginservice.RangeEdit{rangeEdit(1, 1, 1, 6, "BETA")},
			})
			done <- err
		}()
		consumed := false
		defer func() {
			cancel()
			close(release)
			if !consumed {
				<-done
			}
		}()

		h.await("planner started", func() bool {
			select {
			case <-started:
				return true
			default:
				return false
			}
		})
		cancel()

		var editErr error
		h.await("edit cancelled", func() bool {
			select {
			case editErr = <-done:
				consumed = true
				return true
			default:
				return false
			}
		})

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
