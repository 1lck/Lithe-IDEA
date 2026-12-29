package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file holds what the status bar's editor items do when they are clicked: switch the
// indentation Tab inserts, switch the line break of the whole file, and lock the document
// against changes. Each one changes only the open document; the file on disk is written by Save.

// statusIndentSpaceCount is the width of the spaces the status item switches Tab to.
const statusIndentSpaceCount = 4

// toggleIndentation switches what Tab inserts between spaces and a tab.
func (a *App) toggleIndentation(d *document) {
	if d == nil || d.virtual {
		return
	}
	insertsSpaces := func() bool {
		_, spaces := d.view.IndentSettings()
		return spaces
	}()
	if insertsSpaces {
		d.view.SetIndentUnit("\t")
		return
	}
	d.view.SetIndentUnit(strings.Repeat(" ", statusIndentSpaceCount))
}

// toggleLineEnding converts every line break of the document (CRLF, lone CR, or LF) to the other
// style reported by LineEnding, as one undoable edit. A document that is already consistent with
// the other style changes nothing, and a read-only document is left alone.
func (a *App) toggleLineEnding(d *document) {
	if d == nil || d.virtual || d.view.ReadOnly() || a.refuseLarge(d) {
		return
	}
	text, _ := d.view.Text()
	current := string(text)
	withoutCRLF := strings.ReplaceAll(current, "\r\n", "\n")
	hasLoneCR := strings.ContainsRune(withoutCRLF, '\r')
	plain := withoutCRLF
	if hasLoneCR {
		plain = strings.ReplaceAll(withoutCRLF, "\r", "\n")
	}
	next := plain
	if d.view.LineEnding() == "lf" {
		next = strings.ReplaceAll(plain, "\n", "\r\n")
	}
	if next == current {
		return
	}
	// Rope only indexes LF, so ApplyEdits emits LF-based line/column deltas
	// that Core's lsp.syncDocument would misalign on documents containing lone CR.
	// Mark full sync before ApplyEdits so OnEdit queues a full document sync.
	var wasFull bool
	var wasPending []core.PluginTextChange
	if hasLoneCR {
		wasFull, wasPending = d.sync.full, d.sync.pending
		d.sync.full, d.sync.pending = true, nil
	}
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(text)}, Text: next}}); err != nil {
		if hasLoneCR {
			d.sync.full, d.sync.pending = wasFull, wasPending
		}
		a.operationFailed("line_ending_toggle", err)
		a.notifyError(a.text.Errors.OpenFailed(err.Error()))
	}
}

// toggleReadOnly locks or unlocks the document against changes. Virtual documents are read-only
// by their nature and keep that, and so does a host file outside a remote workspace's folder,
// which the editor never writes (S25).
func (a *App) toggleReadOnly(d *document) {
	if d == nil || d.virtual || d.navigationReadOnly {
		return
	}
	if d.hostOutside {
		a.operationRejected("toggle_read_only", "remote_outside_folder")
		a.notifyInfo(i18n.Shared(a.language(), "desktop.remote.hostFile.readOnly"))
		return
	}
	d.view.SetReadOnly(!d.view.ReadOnly())
	a.syncSourcePreviewReadOnly(d)
	a.updateDocCommentReadOnly(d)
}
