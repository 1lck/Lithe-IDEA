package workbench

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
)

// This file makes the right side of a Diff tab editable when it is the working copy of the file
// (matrix id git-diff-review). The document of the file owns the text, its undo, its save and its
// autosave: an edit on the side goes into the document, and the document's edits come back to the
// side. The side only shows what the document holds. A file that no document has open keeps its
// side read only, since a document is opened with a tab, and the side does not open one.

// fileMenuDocumentRef identifies a real editor selected by the original own-repository menu.
type fileMenuDocumentRef struct {
	id      int
	session string
	path    string
}

// bindFileMenuDocument remembers an editor under the path the old own-repository menu used.
// When the same Diff is reopened, keep the buffer if it already holds unsaved edits.
func (t *diffTab) bindFileMenuDocument(p *project, path string) {
	bound := t.boundFileMenuDocument(p)
	if path == t.change.Path && bound != nil && bound.dirty() {
		return
	}
	t.fileMenuDocument = t.findFileMenuDocument(p, path)
}

// findFileMenuDocument checks only the editor path the current file menu had confirmed.
func (t *diffTab) findFileMenuDocument(p *project, path string) fileMenuDocumentRef {
	if t.fileMenu == nil || t.fileMenu.editorRoot == "" || !t.fileMenu.current(p, t.root) {
		return fileMenuDocumentRef{}
	}
	rel := filepath.FromSlash(path)
	doc := p.docs.byPath(filepath.Join(t.fileMenu.editorRoot, rel))
	if doc == nil || doc.virtual || doc.tabless || p.terms.bench.GroupOf(documentMember(doc.id)) == nil {
		return fileMenuDocumentRef{}
	}
	root := t.root
	if path == t.change.Path {
		root = t.documentRoot(p)
	}
	if fallback := p.docs.byPath(filepath.Join(root, rel)); fallback != nil && fallback != doc && fallback.dirty() {
		return fileMenuDocumentRef{}
	}
	return fileMenuDocumentRef{id: doc.id, session: t.fileMenu.session, path: doc.path}
}

// reconnectFileMenuDiffs lets a newly opened editor replace the fallback of a Diff that stayed
// on this file. Update the displayed text before its next edit can reach the new document.
func (a *App) reconnectFileMenuDiffs(p *project, doc *document) {
	if a.project != p || doc.virtual {
		return
	}
	for _, t := range p.diffs.list {
		if t.boundFileMenuDocument(p) != nil {
			continue
		}
		binding := t.findFileMenuDocument(p, t.change.Path)
		if binding.id != doc.id {
			continue
		}
		previousPath := t.documentPath(p)
		t.fileMenuDocument = binding
		if diffWritable(t) {
			a.presentDiff(t)
		}
		if previousPath != doc.path {
			a.releaseIdleTablessDocument(p, previousPath)
		}
	}
}

func (t *diffTab) boundFileMenuDocument(p *project) *document {
	binding := t.fileMenuDocument
	if binding.id == 0 {
		return nil
	}
	session, ok := p.fileGitMenuSession()
	if !ok || session != binding.session {
		return nil
	}
	if doc := p.docs.find(binding.id); doc != nil && doc.path == binding.path && !doc.tabless && !doc.virtual &&
		p.terms.bench.GroupOf(documentMember(doc.id)) != nil {
		return doc
	}
	return nil
}

// documentPath is the editor's path. Git still reads and writes the checkout at t.root.
func (t *diffTab) documentPath(p *project) string {
	if doc := t.boundFileMenuDocument(p); doc != nil {
		return doc.path
	}
	return filepath.Join(t.documentRoot(p), filepath.FromSlash(t.change.Path))
}

func (t *diffTab) documentRoot(p *project) string {
	if t.editorRoot != "" && t.checkout.aliases(p, t.editorRoot, t.root) {
		return t.editorRoot
	}
	return t.root
}

// releaseFileMenuDiffDocument stops a writable Diff from showing the buffer of a closed editor.
func (a *App) releaseFileMenuDiffDocument(p *project, id int) {
	for _, t := range p.diffs.list {
		if t.fileMenuDocument.id == id {
			t.fileMenuDocument = fileMenuDocumentRef{}
			if diffWritable(t) {
				a.rebuildDiff(t)
			}
		}
	}
}

// detachMovedFileMenuDiffs refreshes the old Git target after a tree move. The editor
// keeps its ID, but the old Diff must stop showing its text before the read comes back.
func (a *App) detachMovedFileMenuDiffs(p *project) {
	for _, t := range p.diffs.list {
		binding := t.fileMenuDocument
		if binding.id == 0 {
			continue
		}
		doc := p.docs.find(binding.id)
		if doc == nil || doc.path == binding.path {
			continue
		}
		t.fileMenuDocument = fileMenuDocumentRef{}
		if diffWritable(t) {
			a.rebuildDiff(t)
		}
		a.loadDiff(p, t)
	}
}

// diffWritable says the right side of tab t is the working copy of its file: the change of a
// checkout's file against the file on disk, not a commit, a stash, the index or a plan.
func diffWritable(t *diffTab) bool {
	return t.file != nil && t.saved == nil && t.commit == "" && !t.staged && t.plan == nil &&
		(t.compare == nil || t.compare.target == nil)
}

// diffDocument is the open document the right side of tab t mirrors, nil when the side is not
// editable: the tab is not a working copy, or no document of the file is open in the project.
func (a *App) diffDocument(t *diffTab) *document {
	p := a.project
	if p == nil || !diffWritable(t) || t.fileMenu != nil && !t.fileMenu.current(p, t.root) {
		return nil
	}
	d := p.docs.byPath(t.documentPath(p))
	if d == nil || d.virtual {
		return nil
	}
	return d
}

// diffEdited mirrors an edit the user made on the right side of tab t into its document. The
// document records it as one undo step of its own.
func (a *App) diffEdited(t *diffTab, edit editorview.Edit) {
	p := a.project
	if p == nil || p.diffs.mirroring > 0 {
		return
	}
	d := a.diffDocument(t)
	if d == nil {
		return
	}
	if !a.editDocumentFrom(p, d, t.after.view, edit) {
		// The document and the side disagree on the text; the side shows the document again.
		a.rebuildDiff(t)
	}
}

// editDocumentFrom applies an edit the user made in from, a second view of document d (a Diff
// tab's side or the Problems preview), to the document as one undo step of its own. The
// document then mirrors it into its other second views, but not back into from. It reports
// false when the two disagree on the text, and the caller shows the document again.
func (a *App) editDocumentFrom(p *project, d *document, from *editorview.View, edit editorview.Edit) bool {
	origin := p.diffs.origin
	p.diffs.origin = from
	ok := d.view.ApplyEdit(edit, true)
	p.diffs.origin = origin
	return ok
}

// mirrorDocumentEdit mirrors an edit of document d into its second views: the right side of every
// Diff tab that shows its file and the editable preview that shows it, except the view the edit
// came from. The document's own undo already holds the edit, so a second view does not record it,
// and the report each view makes of the mirrored edit is not mirrored back.
func (a *App) mirrorDocumentEdit(p *project, d *document, edit editorview.Edit) {
	for _, t := range p.diffs.list {
		if t.after == nil || t.after.view == p.diffs.origin || !diffWritable(t) || t.documentPath(p) != d.path {
			continue
		}
		p.diffs.mirroring++
		ok := t.after.view.ApplyEdit(edit, false)
		p.diffs.mirroring--
		if !ok {
			a.rebuildDiff(t)
		}
	}
	a.mirrorPreviewEdit(p, d, edit)
}

// diffUndoChord takes the undo and redo chords of an editable side for its document, which owns
// the undo of the text both show, and reports whether event was one of them. The side's own undo
// is never used, so the two cannot disagree.
func (a *App) diffUndoChord(t *diffTab, event gfx.KeyEvent) bool {
	if event.Release || event.Key != gfx.KeyUnknown {
		return false
	}
	return documentUndoChord(a.diffDocument(t), event)
}

// documentUndoChord takes back or does again in document d the edit an undo or redo chord pressed
// in a second view of it asks for, as the document holds the undo of every edit made in its views:
// Command+Z and Shift+Command+Z on macOS, Control+Z, Shift+Control+Z and Control+Y elsewhere. It
// reports false for any other key.
func documentUndoChord(d *document, event gfx.KeyEvent) bool {
	if d == nil || event.Release || event.Key != gfx.KeyUnknown || event.Modifiers&^gfx.ModifierShift != primaryModifier() {
		return false
	}
	shift := event.Modifiers&gfx.ModifierShift != 0
	switch {
	case strings.EqualFold(event.Text, "z") && shift:
		d.view.Redo()
	case strings.EqualFold(event.Text, "z"):
		d.view.Undo()
	case runtime.GOOS != "darwin" && strings.EqualFold(event.Text, "y") && !shift:
		d.view.Redo()
	default:
		return false
	}
	return true
}

// reloadDiffsOfPath reads again every Diff tab of the file at path, after the document of it was
// saved, so the change the tabs show is the one on disk. The console records these reads only
// when it shows the diff refreshes after saving.
func (a *App) reloadDiffsOfPath(p *project, path string) {
	for _, t := range p.diffs.list {
		if t.saved == nil && t.documentPath(p) == path {
			a.loadDiffAs(p, t, core.GitQueryDiffRefresh, false)
		}
	}
}
