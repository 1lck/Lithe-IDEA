package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/draftstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"io"
	"os"
	"sync"
	"time"
)

type checkpoint struct {
	entry      draftstore.Entry
	text, base rope.Rope
	remove     bool
	caret      int
	after      func(*App)
}

// A single native worker drains coalesced immutable snapshots. Its queue and storage share
// Core's document limit. The UI lock never spans filesystem work or source flattening.
type recoveryWriter struct {
	mu       sync.Mutex
	pending  map[string]checkpoint
	removing string
	running  bool
	store    *draftstore.Store
	limit    int
}

func checkpointKey(root, path string) string {
	return root + "\x00" + path
}

// The single writer takes its next job only after the previous I/O finished.
// Keep an active removal visible until then, including the gap between taking
// it off the queue and acquiring the draft store's file lock.
func (writer *recoveryWriter) nextCheckpoint() (checkpoint, bool) {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	writer.removing = ""
	for key, job := range writer.pending {
		delete(writer.pending, key)
		if job.remove {
			writer.removing = key
		}
		return job, true
	}
	writer.running = false
	return checkpoint{}, false
}

func (writer *recoveryWriter) removalPending(root, path string) bool {
	key := checkpointKey(root, path)
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return writer.removing == key || writer.pending[key].remove
}

func (a *App) initRecovery() {
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	limits, err := core.NewClient().DecideEditorRecovery(ctx, core.EditorRecoveryRequest{})
	if err != nil {
		a.operationFailed("editor_recovery", err)
		return
	}
	a.recovery = &recoveryWriter{pending: map[string]checkpoint{}, store: draftstore.New(a.store.Dir(), limits), limit: limits.MaxDocuments}
}
func (a *App) checkpointDocument(p *project, d *document) {
	if d.virtual || d.large || a.recovery == nil {
		return
	}
	if d.recoveryTimer != nil {
		d.recoveryTimer.Stop()
	}
	// The timer retains only the document identity. Snapshot capture stays on the UI thread.
	d.recoveryTimer = time.AfterFunc(200*time.Millisecond, func() {
		a.post(func(a *App) {
			if a.project == p && p.docs.find(d.id) == d {
				d.recoveryTimer = nil
				a.flushCheckpoint(p, d, false)
			}
		})
	})
}
func (a *App) flushCheckpoint(p *project, d *document, remove bool) {
	a.writeCheckpoint(p, d, remove, false)
}

func (a *App) writeCheckpoint(p *project, d *document, remove, firstScratch bool) {
	// A large document keeps no draft: each one hashes its saved text and writes all of its own.
	if d.virtual || d.large || a.recovery == nil {
		return
	}
	if d.recoveryTimer != nil {
		d.recoveryTimer.Stop()
		d.recoveryTimer = nil
	}
	_, caret := d.view.SelectionOffsets()
	root := p.root
	if d.scratch {
		root = ""
	}
	job := checkpoint{caret: caret, entry: draftstore.Entry{Root: root, Path: d.path, Name: d.name, Scratch: d.scratch}, text: d.view.TextSnapshot(), base: d.view.SavedSnapshot(), remove: remove || (!d.scratch && !d.dirty())}
	if firstScratch || (d.scratch && remove) {
		job.after = (*App).refreshScratchTree
	}
	a.enqueueCheckpoint(job)
}
func (a *App) enqueueCheckpoint(job checkpoint) {
	writer := a.recovery
	if writer == nil {
		return
	}
	key := checkpointKey(job.entry.Root, job.entry.Path)
	writer.mu.Lock()
	if _, exists := writer.pending[key]; !exists && len(writer.pending) >= writer.limit {
		writer.mu.Unlock()
		a.recoveryFailed(context.DeadlineExceeded)
		if job.after != nil {
			job.after(a)
		}
		return
	}
	// Edits can supersede the first snapshot before the worker starts.
	// Keep its inventory update, without re-listing drafts on every edit.
	if job.entry.Scratch && job.after == nil {
		job.after = writer.pending[key].after
	}
	writer.pending[key] = job
	if writer.running {
		writer.mu.Unlock()
		return
	}
	writer.running = true
	writer.mu.Unlock()
	a.background(nil, 0, func(ctx context.Context) func(*App) {
		for {
			next, ok := writer.nextCheckpoint()
			if !ok {
				return nil
			}
			var err error
			if next.remove {
				err = writer.store.Remove(next.entry.Root, next.entry.Path)
			} else {
				next.entry.Line, next.entry.Column = editorview.SnapshotUTF16(next.text, next.caret)
				digest := sha256.New()
				next.base.Chunks(0, next.base.Len(), func(chunk string) bool { _, err = io.WriteString(digest, chunk); return err == nil })
				next.entry.BaseHash = hex.EncodeToString(digest.Sum(nil))
				if err == nil {
					err = writer.store.SaveSource(next.entry, int64(next.text.Len()), func(w io.Writer) error {
						var failure error
						next.text.Chunks(0, next.text.Len(), func(chunk string) bool { _, failure = io.WriteString(w, chunk); return failure == nil })
						return failure
					})
				}
			}
			if err != nil {
				// The shutdown checkpoint may finish after the window stops draining.
				a.operationFailedIn(ctx, "editor_recovery", documentLogError(err))
				a.post(func(a *App) { a.notifyError(i18n.Shared(a.language(), "desktop.drafts.failed")) })
			}
			if next.after != nil {
				a.post(next.after)
			}
		}
	})
}
func (a *App) recoveryFailed(err error) {
	a.operationFailed("editor_recovery", documentLogError(err))
	a.notifyError(i18n.Shared(a.language(), "desktop.drafts.failed"))
}

type recoveredDocument struct {
	found, missing, conflict bool
	prepared                 editorview.PreparedEdit
	disk                     editorview.Content
	line, column             int
	err                      error
}

func (a *App) prepareRecoveredDocument(ctx context.Context, p *project, path string, data []byte, readErr error) recoveredDocument {
	var result recoveredDocument
	// A save or discard has already retired this draft. Reopening the file
	// can overtake the background removal and otherwise restore stale text.
	if a.recovery == nil || a.recovery.removalPending(p.root, path) {
		return result
	}
	entry, found, err := a.recovery.store.Load(p.root, path)
	if err != nil {
		result.err = err
		return result
	}
	if !found {
		return result
	}
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return result
	}
	hash := draftstore.Hash(data)
	var diskHash *string
	if readErr == nil {
		diskHash = &hash
	}
	decision, err := core.NewClient().DecideEditorRecovery(ctx, core.EditorRecoveryRequest{BaseHash: entry.BaseHash, DiskHash: diskHash, Bytes: uint64(len(entry.Text))})
	if err != nil {
		result.err = err
		return result
	}
	result.disk = editorview.Prepare(data)
	result.prepared, err = editorview.PrepareEdits(result.disk.Snapshot(), result.disk.Snapshot(), []editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(data)}, Text: entry.Text}})
	result.err = err
	result.found = err == nil
	result.missing = readErr != nil
	result.conflict = decision.Action == "restoreConflict"
	result.line, result.column = entry.Line, entry.Column
	return result
}
func (a *App) applyRecoveredDocument(p *project, d *document, restored recoveredDocument) {
	if restored.err != nil {
		a.recoveryFailed(restored.err)
		return
	}
	if !restored.found {
		return
	}
	// Reuse the exact native baseline captured by the prepared edit, not an equivalent rope.
	if restored.conflict {
		d.conflicted, d.conflictMissing = true, restored.missing
		d.recoveredConflict = true
		d.conflictBytes = d.diskBytes
		d.conflictContent = restored.disk
	}
	d.view.ApplyPreparedEdit(restored.prepared)
	d.view.GoToNavigation(restored.line, restored.column, false)
	message := i18n.Shared(a.language(), "desktop.drafts.recovered")
	if restored.conflict {
		message = i18n.Shared(a.language(), "desktop.drafts.conflict")
	}
	a.emit(core.LevelInfo, "editor.recovery.applied", map[string]any{"conflict": restored.conflict})
	a.notifyInfo(message)
}
func (a *App) restoreCheckpoints(p *project) {
	if a.recovery == nil {
		return
	}
	storage := a.recovery.store
	a.background(p, kernelCallTimeout, func(context.Context) func(*App) {
		entries, err := storage.List(p.root, false)
		return func(a *App) {
			if err != nil {
				a.recoveryFailed(err)
				return
			}
			for _, entry := range entries {
				a.openFile(p, entry.Path)
			}
		}
	})
}
