package workbench

import (
	"crypto/sha256"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// localHistorySelection is a 1-based inclusive line range in the current document.
type localHistorySelection struct {
	start int
	end   int
}

func (s localHistorySelection) active() bool {
	return s.start > 0 && s.end >= s.start
}

// selectionRestorePlan describes the scoped current-document replacement returned by Core
// diff.compareSelection, keeping only a hash and length of the compared text for stale checks.
type selectionRestorePlan struct {
	valid       bool
	changed     bool
	startLine   int
	endLine     int
	edit        editorview.TextEdit
	currentHash [32]byte
	currentLen  int
}

func (p selectionRestorePlan) changesText() bool {
	return p.valid && p.changed
}

func selectionRestorePlanFromCore(plan core.SelectionRestorePlan, comparedText []byte) selectionRestorePlan {
	out := selectionRestorePlan{
		valid:       plan.Valid,
		changed:     plan.Changed,
		startLine:   plan.StartLine,
		endLine:     plan.EndLine,
		currentHash: sha256.Sum256(comparedText),
		currentLen:  len(comparedText),
	}
	if plan.Edit != nil {
		out.edit = editorview.TextEdit{
			Range: editorview.Range{
				Start: plan.Edit.StartByte,
				End:   plan.Edit.EndByte,
			},
			Text: plan.Edit.Text,
		}
	}
	return out
}

// selectedEditorLineRange returns the 1-based inclusive line range of d's active selection,
// excluding a trailing line when the selection ends at column 0 of a subsequent line.
func selectedEditorLineRange(d *document) (localHistorySelection, bool) {
	if d == nil || d.view == nil {
		return localHistorySelection{}, false
	}
	startLine, _, endLine, endColumn, selected := d.view.SelectionUTF16()
	if !selected {
		return localHistorySelection{}, false
	}
	if endColumn == 0 && endLine > startLine {
		endLine--
	}
	return localHistorySelection{start: startLine + 1, end: endLine + 1}, true
}

// openLocalHistorySelection opens the Local History window for path filtered to the active
// 1-based inclusive line range sel.
func (a *App) openLocalHistorySelection(p *project, path string, sel localHistorySelection) {
	if !sel.active() {
		return
	}
	a.openLocalHistoryWithSelection(p, path, "", sel)
}

// restoreLocalHistorySelection applies only the Core-planned replacement back onto the open
// editor's corresponding line range, rejecting stale documents and refreshing the comparison.
func (a *App) restoreLocalHistorySelection(p *project) {
	h := &p.history
	if h.directory || !h.selection.active() || h.busy || h.restoreOpening || !h.ready || !h.selectionRestore.changesText() {
		return
	}
	if h.selected < 0 || h.selected >= len(h.entries) || h.textID != h.entries[h.selected].ID {
		return
	}
	cleanPath := filepath.Clean(h.path)
	if d := p.docs.byPath(cleanPath); d != nil && d.view.IsComposing() {
		return
	}
	plan := h.selectionRestore
	entry := h.entries[h.selected]
	gen := h.gen
	apply := func(d *document) {
		if d == nil || d.view.IsComposing() {
			return
		}
		data, _ := d.view.Text()
		if len(data) != plan.currentLen || sha256.Sum256(data) != plan.currentHash {
			a.operationRejected("local_history_restore_selection", "stale_selection")
			if h.open && h.gen == gen && filepath.Clean(h.path) == cleanPath && h.selection.active() {
				h.text, h.textID, h.ready = "", "", false
				h.selectionRestore = selectionRestorePlan{}
				a.selectLocalHistory(p, h.selected)
				h.failure = a.text.History.SelectionChanged
			}
			return
		}
		if err := d.view.ApplyEdits([]editorview.TextEdit{plan.edit}); err != nil {
			a.operationFailed("local_history_restore", documentLogError(err))
			a.notifyError(a.text.History.Failed(a.documentReason(err)))
			return
		}
		a.performed("localHistory.restoreSelection", surfaceButton)
		a.recordLocalHistory(p, cleanPath, "restore", historyTexts{before: data}, historyByUser)
		a.closeLocalHistory(p)
	}
	if d := p.docs.byPath(cleanPath); d != nil {
		apply(d)
		return
	}
	h.restoreOpening = true
	if p.docs.openWaiters == nil {
		p.docs.openWaiters = make(map[string][]func(*document, error))
	}
	p.docs.openWaiters[cleanPath] = append(p.docs.openWaiters[cleanPath], func(d *document, err error) {
		if a.project == p && h.gen == gen {
			h.restoreOpening = false
		}
		if err != nil {
			// log-exempt: 同一次失败已经记录过：openFile 已记录 open_failed 并通知用户。
			if a.project == p && h.open && h.gen == gen && h.textID == entry.ID {
				h.selectionRestore = selectionRestorePlan{}
				h.ready = false
			}
			return
		}
		if a.project == p && h.open && h.gen == gen && h.textID == entry.ID && h.ready && h.selectionRestore.changesText() {
			apply(d)
		}
	})
	a.openFile(p, cleanPath)
}
