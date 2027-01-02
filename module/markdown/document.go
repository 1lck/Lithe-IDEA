package main

import (
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
)

const (
	splitSyncImmediateMaxBytes = 16 << 10
	splitRebuildDebounce       = 80 * time.Millisecond
	liveFullParseMaxBytes      = 32 << 10
)

func (w *previewWindow) post(fn func()) {
	if w.postUI != nil {
		w.postUI(fn)
		return
	}
	if w.m == nil || w.m.guest == nil {
		return
	}
	w.m.guest.Post(fn)
}

func (w *previewWindow) close() {
	w.cancelStructureDrag(false)
	w.move = nil
	w.closed = true
	w.cancelSplitRebuild()
	w.cancelRemoteImages()
	w.technical.clear()
	w.codeHL.clear()
	w.refreshPending = false
	w.closeStats()
	w.closeSource()
	w.closeVideoPlayers()
	w.code.closeFullscreen()
	if w.watch != nil {
		go w.watch.Dispose()
		w.watch = nil
	}
}

func (w *previewWindow) cancelSplitRebuild() {
	if w.splitRebuildTimer != nil {
		w.splitRebuildTimer.Stop()
		w.splitRebuildTimer = nil
	}
}

func (w *previewWindow) scheduleSplitRebuild() {
	w.cancelSplitRebuild()
	w.splitRebuildTimer = time.AfterFunc(splitRebuildDebounce, func() {
		w.post(func() {
			if w.closed || w.splitRebuildTimer == nil {
				return
			}
			w.splitRebuildTimer = nil
			if w.mode != modePreview && w.previewDirty && w.sourceView != nil {
				w.setSource(w.sourceView.TextSnapshot().String())
				w.wakes.Invalidate()
			}
		})
	})
}

// Subscribe before reading so changes during the initial snapshot are observed.
func (w *previewWindow) watchDocument() {
	if w.closed || w.watching || w.watch != nil {
		return
	}
	w.watching = true
	ref, id := w.ref, w.docID
	go func() {
		rootID, rootPath := w.m.workspaceRoot(ref)
		sub, err := w.m.host().Documents().Watch(ref, map[string]any{"documentID": id})
		w.post(func() {
			w.watching = false
			if w.closed {
				if sub != nil {
					go sub.Dispose()
				}
				return
			}
			w.rootID = rootID
			w.rootPath = rootPath
			w.watchFailed = err != nil
			if err == nil {
				w.watch = sub
				go w.receiveDocument(sub)
			}
			w.refreshAsync()
			w.wakes.Invalidate()
		})
	}()
}

func (w *previewWindow) receiveDocument(sub *lithe.Subscription) {
	for {
		event, ok := sub.Recv()
		if !ok {
			return
		}
		var change struct {
			Document documentSnapshot
			Closed   bool
		}
		err := json.Unmarshal(event.Event(), &change)
		w.post(func() {
			if w.closed || w.watch != sub {
				return
			}
			doc := change.Document
			switch {
			case change.Closed:
				w.watch = nil
				w.docID = ""
				w.refreshPending = false
				w.clearDocument()
				w.wakes.Invalidate()
			case err != nil || event.Gap():
				w.cancelStructureDrag(true)
				w.refreshAsync()
			case doc.DocumentID == w.docID && (!w.loaded || doc.Version > w.version || doc.Path != w.path || doc.ReadOnly != w.readOnly):
				w.cancelStructureDrag(true)
				w.refreshAsync()
			}
		})
		if change.Closed {
			_ = sub.Dispose()
			return
		}
	}
}

// OnEdit runs after the local edit. Each following range refers to the result
// of its predecessor, so send them in order using the host's returned versions.
func (w *previewWindow) sourceEdited(edit editorview.Edit) {
	w.moveError = ""
	w.cancelStructureDrag(true)
	for _, pending := range w.imagePastes {
		pending.move(w.sourceView, edit, w.insertingImage)
	}
	w.edits = append(w.edits, edit)
	if len(w.edits) == 1 && w.move == nil {
		w.sendEdit()
	}
	if w.mode == modePreview {
		w.previewDirty = true
		w.code.moveOptions(w.sourceView.TextSnapshot())
		w.liveEdited(edit)
		w.noteLiveVideoEdit(edit)
	} else if w.sourceView != nil && w.sourceView.TextSnapshot().Len() > splitSyncImmediateMaxBytes {
		w.previewDirty = true
		w.scheduleSplitRebuild()
	} else {
		w.cancelSplitRebuild()
		w.setSource(w.sourceView.TextSnapshot().String())
	}
	w.scheduleStats(false)
	w.wakes.Invalidate()
}

func applyRopeEdit(r rope.Rope, edit editorview.Edit) (rope.Rope, bool) {
	start, err1 := editorview.OffsetOfSnapshot(r, edit.StartLine, edit.StartColumn)
	end, err2 := editorview.OffsetOfSnapshot(r, edit.EndLine, edit.EndColumn)
	if err1 != nil || err2 != nil || end < start || end > r.Len() {
		return r, false
	}
	return r.Replace(start, end, []byte(edit.Text)), true
}

func diffEditBetween(from, to rope.Rope) (editorview.Edit, bool) {
	start, oldEnd, newEnd := rope.Diff(from, to)
	if start == oldEnd && start == newEnd {
		return editorview.Edit{}, false
	}
	startLine, startCol := from.UTF16Position(start)
	endLine, endCol := from.UTF16Position(oldEnd)
	text, _ := to.Substring(start, newEnd)
	return editorview.Edit{
		StartLine:   startLine,
		StartColumn: startCol,
		EndLine:     endLine,
		EndColumn:   endCol,
		Text:        text,
	}, true
}

// mergeThreeWay combines disjoint local and remote edits relative to base.
// Returns (merged, true) when the byte spans changed by local and remote do
// not overlap, preserving both edits deterministically.
func mergeThreeWay(base, local, remote string) (string, bool) {
	if local == remote {
		return local, true
	}
	if local == base {
		return remote, true
	}
	if remote == base {
		return local, true
	}
	baseRope := rope.New([]byte(base))
	localRope := rope.New([]byte(local))
	remoteRope := rope.New([]byte(remote))
	lStart, lOldEnd, lNewEnd := rope.Diff(baseRope, localRope)
	rStart, rOldEnd, rNewEnd := rope.Diff(baseRope, remoteRope)
	if lOldEnd < rStart {
		// Local edit precedes remote edit without touching.
		rText, _ := remoteRope.Substring(rStart, rNewEnd)
		lText, _ := localRope.Substring(lStart, lNewEnd)
		merged := baseRope.Replace(rStart, rOldEnd, []byte(rText))
		merged = merged.Replace(lStart, lOldEnd, []byte(lText))
		return merged.String(), true
	}
	if rOldEnd < lStart {
		// Remote edit precedes local edit without touching.
		lText, _ := localRope.Substring(lStart, lNewEnd)
		rText, _ := remoteRope.Substring(rStart, rNewEnd)
		merged := baseRope.Replace(lStart, lOldEnd, []byte(lText))
		merged = merged.Replace(rStart, rOldEnd, []byte(rText))
		return merged.String(), true
	}
	return "", false
}

func isVersionConflictError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "conflict") || strings.Contains(msg, "version") || strings.Contains(msg, "stale")
}

func (w *previewWindow) sendEdit() {
	ref, id, version, edit := w.ref, w.docID, w.version, w.edits[0]
	go func() {
		next, err := w.m.applyEdit(ref, id, version, edit)
		w.post(func() {
			if id != w.docID {
				return
			}
			if err != nil {
				w.edits = nil
				if w.closed {
					w.m.notifyError(ref, tr(w.lang, "edit.closed"))
					return
				}
				w.editFailed = true
				if w.sourceView != nil {
					w.sourceView.SetReadOnly(true)
				}
				if isVersionConflictError(err) && !w.resolvingConflict {
					w.resolveConflictAsync()
				}
				w.wakes.Invalidate()
				return
			}
			w.version = next
			if updated, ok := applyRopeEdit(w.baseSyncedRope, edit); ok {
				w.baseSyncedRope = updated
			} else if w.sourceView != nil && len(w.edits) == 1 {
				w.baseSyncedRope = w.sourceView.TextSnapshot()
			}
			w.edits[0] = editorview.Edit{}
			w.edits = w.edits[1:]
			// Coalesce backlogged edits into a single diff against the confirmed host rope.
			if len(w.edits) > 1 && w.sourceView != nil {
				if coalesced, ok := diffEditBetween(w.baseSyncedRope, w.sourceView.TextSnapshot()); ok {
					w.edits = w.edits[:1]
					w.edits[0] = coalesced
				} else {
					w.edits = nil
				}
			}
			if len(w.edits) > 0 {
				w.sendEdit()
				return
			}
			if w.refreshPending {
				w.refreshAsync()
			}
		})
	}()
}

func (w *previewWindow) resolveConflictAsync() {
	if w.closed || w.docID == "" || w.resolvingConflict {
		return
	}
	fetch := w.fetchSnapshot
	if fetch == nil && w.m != nil && w.m.backend != nil {
		fetch = w.m.readMarkdownSnapshot
	}
	if fetch == nil {
		return
	}
	w.resolvingConflict = true
	ref, target := w.ref, w.docID
	go func() {
		snap, err := fetch(ref, target)
		w.post(func() {
			w.resolvingConflict = false
			if w.closed || target != w.docID || !w.editFailed {
				return
			}
			if err != nil || snap == nil || snap.DocumentID != w.docID {
				// The banner stays, with the draft still recoverable.
				log.Print("markdown: edit conflict unresolved reason=document_read_failed")
				w.wakes.Invalidate()
				return
			}
			local := w.draftText()
			remote := snap.Text
			base := w.baseSyncedRope.String()
			if remote == local {
				w.editFailed = false
				w.conflictRemote = nil
				w.version = snap.Version
				w.readOnly = snap.ReadOnly
				w.baseSyncedRope = rope.New([]byte(remote))
				if w.sourceView != nil {
					w.sourceView.SetReadOnly(w.readOnly)
				}
				w.wakes.Invalidate()
				return
			}
			if merged, ok := mergeThreeWay(base, local, remote); ok && !snap.ReadOnly {
				w.editFailed = false
				w.conflictRemote = nil
				w.version = snap.Version
				w.readOnly = snap.ReadOnly
				w.baseSyncedRope = rope.New([]byte(remote))
				if v := w.sourceView; v != nil {
					v.SetReadOnly(false)
					if merged != local {
						w.replaceDraft(merged)
					}
				}
				if diff, ok := diffEditBetween(w.baseSyncedRope, rope.New([]byte(merged))); ok {
					w.edits = []editorview.Edit{diff}
					w.sendEdit()
				}
				w.scheduleStats(false)
				w.wakes.Invalidate()
				return
			}
			w.conflictRemote = snap
			w.wakes.Invalidate()
		})
	}()
}

// keepLocalDraft resolves an overlapping conflict by writing the preserved
// local draft onto the latest host snapshot version without losing scroll or edits.
func (w *previewWindow) keepLocalDraft() {
	snap := w.conflictRemote
	if snap == nil {
		w.recoverDraft()
		return
	}
	local := w.draftText()
	w.conflictRemote = nil
	w.editFailed = false
	w.version = snap.Version
	w.readOnly = snap.ReadOnly
	w.baseSyncedRope = rope.New([]byte(snap.Text))
	if w.sourceView != nil {
		w.sourceView.SetReadOnly(w.readOnly)
	}
	if !w.readOnly {
		if diff, ok := diffEditBetween(w.baseSyncedRope, rope.New([]byte(local))); ok {
			w.edits = []editorview.Edit{diff}
			w.sendEdit()
		}
	}
	w.wakes.Invalidate()
}

// acceptHostDraft resolves an overlapping conflict by adopting the latest host
// snapshot in-place, preserving scroll and live editor state.
func (w *previewWindow) acceptHostDraft() {
	snap := w.conflictRemote
	w.conflictRemote = nil
	w.editFailed = false
	if snap != nil {
		w.applySnapshot(snap)
	} else {
		w.refreshAsync()
	}
	w.wakes.Invalidate()
}

// A refused or timed-out write may have raced a different host edit. Preserve
// the entire draft before reloading, never replay the old range on new text.
func (w *previewWindow) recoverDraft() {
	if err := app.SetClipboardText(w.draftText()); err != nil {
		w.m.notifyError(w.ref, tr(w.lang, "edit.copyFailed"))
		return
	}
	w.conflictRemote = nil
	w.editFailed = false
	w.refreshAsync()
}
