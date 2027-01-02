package workbench

import (
	"context"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// This file keeps the documents that have no tab (matrix id git-diff-review). The right side of a
// working-copy Diff tab and the Problems preview edit the file's text, and an unopened file has no
// document to edit. Such a document is read in the background and joins the project's documents: it
// is saved, autosaved and checked on close like any other, but no group holds it and it takes no
// focus. The editor attaches a tab to it when the file is opened (selectDocument), and it is released
// when no Diff tab and no editable preview shows it and it is saved (releaseIdleTablessDocument).

// ensureTablessDocument makes sure the working-copy file of tab t has a document, opening it in the
// background when none is open, and lays the tab out again when it has one.
func (a *App) ensureTablessDocument(t *diffTab) {
	p := a.project
	if p == nil || !diffWritable(t) || t.fileMenu != nil && !t.fileMenu.current(p, t.root) {
		return
	}
	path := t.documentPath(p)
	if p.docs.byPath(path) != nil {
		return
	}
	a.openTablessDocument(p, path)
}

// openTablessDocument reads path in the background and makes it a document without a tab. The Diff
// tabs of the file are laid out again once it is there, so their right sides become editable.
func (a *App) openTablessDocument(p *project, path string) {
	if p.docs.opening[path] {
		return
	}
	if p.docs.opening == nil {
		p.docs.opening = map[string]bool{}
	}
	p.docs.opening[path] = true
	if p.docs.openingWantsTab == nil {
		p.docs.openingWantsTab = map[string]bool{}
	}
	p.docs.openingWantsTab[path] = false
	registry := a.syntaxRegistry()
	kernel, _ := a.kernel.(editorKernel)
	bytesOf := a.documentBytesOf(p)
	a.background(p, 0, func(ctx context.Context) func(*App) {
		file := a.readTablessFile(ctx, kernel, bytesOf, registry, path)
		return func(a *App) {
			delete(p.docs.opening, path)
			wantsTab := p.docs.openingWantsTab[path]
			delete(p.docs.openingWantsTab, path)
			treeFocus := p.docs.openingTreeFocus[path]
			if wantsTab {
				delete(p.docs.openingTreeFocus, path)
			}
			// A file that is not text, or that cannot be read, has no document; its Diff stays read only.
			if file.err == nil && a.project == p && p.docs.byPath(path) == nil {
				a.addTablessDocument(p, path, file)
			}
			if a.project == p {
				a.resumeDiffSemantics(p, path)
			}
			if wantsTab && a.project == p {
				opts := p.docs.openingOptions[path]
				delete(p.docs.openingOptions, path)
				if opts.stale != nil && opts.stale() {
					delete(p.docs.locations, path)
					a.openFinished(p, path, context.Canceled)
					return
				}
				a.openFileWithOptions(p, path, treeFocus, opts)
			}
		}
	})
}

// tablessFile is what a worker read of a file that becomes a document without a tab.
type tablessFile struct {
	read       documentRead
	content    editorview.Content
	grammar    *syntax.Syntax
	languageID string
	err        error
}

// readTablessFile reads path with read and prepares its text and grammar; it runs on a worker.
func (a *App) readTablessFile(ctx context.Context, kernel editorKernel, read documentBytes, registry *syntax.Registry, path string) tablessFile {
	text, err := readDocumentEncoded(ctx, kernel, read, path)
	file := tablessFile{read: text, err: err}
	if err != nil {
		return file
	}
	file.content = editorview.Prepare(text.text)
	file.languageID, file.grammar = a.resolveDocumentLanguage(ctx, registry, path, file.content.Snapshot())
	return file
}

// addTablessDocument makes file the document of path without a tab and lays the Diff tabs of the
// file out again, so their right sides become editable.
func (a *App) addTablessDocument(p *project, path string, file tablessFile) *document {
	p.docs.next++
	d := a.newTablessDocument(p, p.docs.next, path, filepath.Base(path), file.content, file.grammar, file.languageID)
	d.encoding, d.hasBOM, d.diskBytes = file.read.encoding, file.read.hasBOM, file.read.disk
	d.tabless = true
	p.docs.list = append(p.docs.list, d)
	for _, t := range p.diffs.list {
		if diffWritable(t) && t.documentPath(p) == path {
			a.rebuildDiff(t)
		}
	}
	return d
}

// newTablessDocument makes the document of path with its editor, wired the way a tab's document is,
// except for its tab, its input and its watch, which attachDocumentTab adds.
func (a *App) newTablessDocument(p *project, id int, path, name string, content editorview.Content, grammar *syntax.Syntax, languageID string) *document {
	d := &document{id: id, path: path, name: name, languageID: languageID, grammar: grammar}
	d.view = editorview.New(editorview.Config{
		Label:   name,
		Content: content,
		Syntax:  grammar,
		Notify:  a.invalidator.Invalidate,
		Save:    func() { a.saveDocument(p, id) },
		OnEdit: func(edit editorview.Edit) {
			a.documentEdited(p, d, edit)
			a.mirrorDocumentEdit(p, d, edit)
		},
	})
	d.view.SetVimExit(func(cmd string) bool { return a.vimExit(p, d, cmd) })
	setupFolding(d, a.editorPreferences)
	a.setupDocComments(p, d)
	d.breakpointText = d.view.TextSnapshot()
	return d
}

// attachDocumentTab gives the tabless document d a tab in the editor, in the group a new file would
// open in, and reports whether the tab was made.
func (a *App) attachDocumentTab(p *project, d *document) bool {
	return a.attachDocumentTabWith(p, d, false, "")
}

// attachDocumentTabWith gives the tabless document d a tab in the editor, placing it in the
// right split relative to anchor when rightSplit is set, and reports whether the tab was made.
func (a *App) attachDocumentTabWith(p *project, d *document, rightSplit bool, anchor string) bool {
	var group string
	var ok bool
	if rightSplit {
		group, ok = a.placeEditorMemberInRightSplit(p, documentMember(d.id), anchor)
	} else {
		group, ok = a.placeEditorMember(p, documentMember(d.id))
	}
	if !ok {
		return false
	}
	d.tabless = false
	d.group = group
	p.docs.group = group
	a.documentInput(p, d)
	a.reconnectFileMenuDiffs(p, d)
	a.refreshGitGutter(p, d)
	a.refreshInlineBlame(p, d)
	a.watchDocument(p, d)
	a.startDocumentSync(p, d)
	if d.languageID != "" {
		a.startPluginServer(d.languageID)
	}
	a.scheduleEditorActions(p, d)
	a.schedulePluginDecorations(p, d, 0)
	a.enforceTabLimit(p, d)
	return true
}

// releaseIdleTablessDocument releases the tabless document of path once no Diff tab and no editable
// preview shows the file and the document has nothing unsaved.
func (a *App) releaseIdleTablessDocument(p *project, path string) {
	path = filepath.Clean(path)
	d := p.docs.byPath(path)
	if d == nil || !d.tabless || a.previewShowsDocument(d) {
		return
	}
	for _, t := range p.diffs.list {
		if t.documentPath(p) == path && (diffWritable(t) || t.semanticDocPath == path) {
			return
		}
	}
	if !d.dirty() {
		a.removeDocument(p, d)
	}
}
