package main

import (
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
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
	w.closed = true
	w.cancelRemoteImages()
	w.technical.clear()
	w.codeHL.clear()
	w.refreshPending = false
	w.closeStats()
	w.closeTOC()
	w.closeSource()
	w.closeVideoPlayers()
	w.code.closeFullscreen()
	if w.watch != nil {
		go w.watch.Dispose()
		w.watch = nil
	}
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
				w.refreshAsync()
			case doc.DocumentID == w.docID && (!w.loaded || doc.Version > w.version || doc.Path != w.path || doc.ReadOnly != w.readOnly):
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
	w.edits = append(w.edits, edit)
	if len(w.edits) == 1 {
		w.sendEdit()
	}
	if w.mode == modePreview {
		w.previewDirty = true
		w.liveEdited(edit)
		w.noteLiveVideoEdit(edit)
	} else {
		w.setSource(w.sourceView.TextSnapshot().String())
	}
	w.scheduleStats(false)
	w.wakes.Invalidate()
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
				w.wakes.Invalidate()
				return
			}
			w.version = next
			w.edits[0] = editorview.Edit{}
			w.edits = w.edits[1:]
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

// A refused or timed-out write may have raced a different host edit. Preserve
// the entire draft before reloading, never replay the old range on new text.
func (w *previewWindow) recoverDraft() {
	if err := app.SetClipboardText(w.draftText()); err != nil {
		w.m.notifyError(w.ref, tr(w.lang, "edit.copyFailed"))
		return
	}
	w.editFailed = false
	w.refreshAsync()
}
