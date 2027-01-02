package pluginbackend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type editorDocument struct {
	pluginID, documentID string
}

func editorTarget(pluginID, documentID string) editorDocument {
	// Match project.publicDocument, which also accepts d01 and d+1 for d1.
	if strings.HasPrefix(documentID, "d0") || strings.HasPrefix(documentID, "d+") {
		if n, err := strconv.Atoi(documentID[1:]); err == nil && n > 0 {
			documentID = "d" + strconv.Itoa(n)
		}
	}
	return editorDocument{pluginID, documentID}
}

type editorWrite struct {
	requestID  string
	target     editorDocument
	done       chan struct{}
	err        error // published by closing done
	rejected   bool  // already reported before sending the wire reply
	digest     [sha256.Size]byte
	registered uint64 // last rejection generation at registration
}

// As with answerGroup, Core bounds the number of live requests per session.
// Waiters keep their own snapshots. Only live views retain rejection digests.
type editorWrites struct {
	mu         sync.Mutex
	pending    map[editorDocument]map[*editorWrite]struct{}
	views      map[editorDocument]map[*EditorSave]struct{}
	generation uint64
}

// The target already identifies the document. Retries may use another alias,
// request ID or expected version. Encode sorted object keys without rounding
// numeric positions, and retain only the digest after dispatch.
func editorWriteRequest(pluginID string, event *core.BackendEvent) *editorWrite {
	var request struct {
		HostRequestID string         `json:"hostRequestID"`
		Params        map[string]any `json:"params"`
	}
	decoder := json.NewDecoder(bytes.NewReader(event.Result))
	decoder.UseNumber()
	if decoder.Decode(&request) != nil || request.HostRequestID == "" {
		return nil
	}
	documentID, _ := request.Params["documentID"].(string)
	if documentID == "" {
		return nil
	}
	delete(request.Params, "documentID")
	delete(request.Params, "expectedVersion")
	hash := sha256.New()
	if err := json.NewEncoder(hash).Encode([]any{event.Method, request.Params}); err != nil {
		// Only decoded JSON values reach the encoder.
		return nil
	}
	return &editorWrite{
		requestID: request.HostRequestID,
		target:    editorTarget(pluginID, documentID),
		done:      make(chan struct{}),
		digest:    [sha256.Size]byte(hash.Sum(nil)),
	}
}

// Register before dispatching any event in the batch. Core can deliver a
// function's requestCompleted before its editor requests in the same drain.
func (w *editorWrites) register(pluginID string, events []core.BackendEvent) map[int]*editorWrite {
	var batch map[int]*editorWrite
	for i := range events {
		event := &events[i]
		if event.Type != EventHostRequest {
			continue
		}
		switch event.Method {
		case pluginhost.MethodPrefix + "editor/applyEdits",
			pluginhost.MethodPrefix + "editor/replaceSelections",
			pluginhost.MethodPrefix + "editor/insertText":
		default:
			continue
		}
		write := editorWriteRequest(pluginID, event)
		if write == nil {
			continue
		}
		if batch == nil {
			batch = make(map[int]*editorWrite)
		}
		batch[i] = write
	}
	if len(batch) == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending == nil {
		w.pending = make(map[editorDocument]map[*editorWrite]struct{})
	}
	for _, write := range batch {
		if w.pending[write.target] == nil {
			w.pending[write.target] = make(map[*editorWrite]struct{})
		}
		write.registered = w.generation
		w.pending[write.target][write] = struct{}{}
	}
	return batch
}

func (w *editorWrites) finish(write *editorWrite, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.pending[write.target], write)
	if len(w.pending[write.target]) == 0 {
		delete(w.pending, write.target)
	}
	if err != nil && !write.rejected {
		// A lost reply does not tell us whether the edit was applied.
		for save := range w.views[write.target] {
			save.rejectLocked(err)
			save.unknown = true
		}
	}
	write.err = err
	close(write.done)
}

// Record a handler refusal before replying. A retry can arrive as soon as
// the backend receives the reply, even before finish runs.
func (w *editorWrites) rejectLocked(write *editorWrite, err error) {
	write.rejected = true
	for save := range w.views[write.target] {
		save.rejectLocked(err)
		// A failed retry replaces just one earlier refusal. Two calls
		// registered before either failed represent separate input.
		save.takeRefusal(write)
		if len(save.rejected) >= maxRejectedEdits {
			// Never evict an unconfirmed edit. Overflow needs explicit discard.
			save.unknown = true
			continue
		}
		save.rejected = append(save.rejected, refusedEdit{write.digest, save.generation})
	}
}

type editorWriteKey struct{}

// PendingEditorWrites reports whether the plugin has unanswered edits for the document.
func (r *Runner) PendingEditorWrites(pluginID, documentID string) bool {
	target := editorTarget(pluginID, documentID)
	w := &r.editorWrites
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.pending[target]) != 0
}

// WaitEditorWrites waits for every edit pending at entry, even if one fails.
// Cancelling the wait leaves the plugin's requests running.
func (r *Runner) WaitEditorWrites(ctx context.Context, pluginID, documentID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target := editorTarget(pluginID, documentID)
	w := &r.editorWrites
	w.mu.Lock()
	writes := slices.Collect(maps.Keys(w.pending[target]))
	w.mu.Unlock()
	var failure error
	for _, write := range writes {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-write.done:
			if failure == nil {
				failure = write.err
			}
		}
	}
	return failure
}

const maxRejectedEdits = 32

type refusedEdit struct {
	digest     [sha256.Size]byte
	generation uint64
}

// Match the newest refusal visible at registration. An earlier request
// can finish later and may only have seen the older refusals.
func (s *EditorSave) takeRefusal(write *editorWrite) {
	for i, edit := range slices.Backward(s.rejected) {
		if edit.digest == write.digest && write.registered >= edit.generation {
			s.rejected = slices.Delete(s.rejected, i, i+1)
			return
		}
	}
}

// EditorSave observes one native view across save attempts. Its first
// unresolved refusal survives cancelled waits and failed native callbacks.
type EditorSave struct {
	runner *Runner
	target editorDocument

	// Protected by editorWrites.mu.
	failure    error
	generation uint64
	rejected   []refusedEdit
	unknown    bool // cannot safely acknowledge by resubmission
}

// BeginEditorSave starts observing a single document. End releases the
// observation even when the view disappears before its callbacks return.
func (r *Runner) BeginEditorSave(pluginID, documentID string) *EditorSave {
	s := &EditorSave{runner: r, target: editorTarget(pluginID, documentID)}
	w := &r.editorWrites
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.views == nil {
		w.views = make(map[editorDocument]map[*EditorSave]struct{})
	}
	if w.views[s.target] == nil {
		w.views[s.target] = make(map[*EditorSave]struct{})
	}
	w.views[s.target][s] = struct{}{}
	return s
}

// Pending includes rejected input even when no request is left to wait on.
func (s *EditorSave) Pending() bool {
	w := &s.runner.editorWrites
	w.mu.Lock()
	defer w.mu.Unlock()
	return s.failure != nil || len(w.pending[s.target]) != 0
}

func (s *EditorSave) rejectLocked(err error) {
	w := &s.runner.editorWrites
	w.generation++
	s.generation = w.generation
	if s.failure == nil {
		s.failure = err
	}
}

// Rejection returns the current refusal generation, or zero if none is pending.
func (s *EditorSave) Rejection() uint64 {
	w := &s.runner.editorWrites
	w.mu.Lock()
	defer w.mu.Unlock()
	return s.generation
}

// DiscardRejected drops only this view's refusals from the user's prompt.
func (s *EditorSave) DiscardRejected(generation uint64) bool {
	w := &s.runner.editorWrites
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, live := w.views[s.target][s]; !live || generation == 0 || generation != s.generation || len(w.pending[s.target]) != 0 {
		return false
	}
	s.failure, s.generation, s.rejected, s.unknown = nil, 0, nil, false
	return true
}

// Reject records a native callback failure with no submitted edit to match.
func (s *EditorSave) Reject(err error) {
	w := &s.runner.editorWrites
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, live := w.views[s.target][s]; live && err != nil {
		s.rejectLocked(err)
		// A callback that never submitted an edit has no matching
		// payload. A later write may be unrelated to the failed input.
		s.unknown = true
	}
}

// Confirm is called only when a version-checked edit changes the document.
// A request already registered at refusal time cannot be a resubmission.
func (s *EditorSave) Confirm(ctx context.Context) bool {
	write, _ := ctx.Value(editorWriteKey{}).(*editorWrite)
	w := &s.runner.editorWrites
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, live := w.views[s.target][s]; !live {
		return false
	}
	if _, pending := w.pending[s.target][write]; !pending || write.rejected {
		return false
	}
	s.takeRefusal(write)
	if s.unknown || len(s.rejected) != 0 {
		return false
	}
	s.failure, s.generation = nil, 0
	return true
}

// Wait runs after the native callbacks and waits for already dispatched edits.
func (s *EditorSave) Wait(ctx context.Context) error {
	if err := s.runner.WaitEditorWrites(ctx, s.target.pluginID, s.target.documentID); err != nil {
		return err
	}
	w := &s.runner.editorWrites
	w.mu.Lock()
	defer w.mu.Unlock()
	return s.failure
}

// End detaches the observer when the view closes.
func (s *EditorSave) End() {
	w := &s.runner.editorWrites
	w.mu.Lock()
	delete(w.views[s.target], s)
	if len(w.views[s.target]) == 0 {
		delete(w.views, s.target)
	}
	w.mu.Unlock()
}
