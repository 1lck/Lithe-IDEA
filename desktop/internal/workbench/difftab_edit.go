package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/winpath"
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

type diffAliasResolver interface {
	ResolveGitFileContext(context.Context, string, string) (*core.GitFileContext, error)
}

type diffAliasCandidate struct {
	id    int
	path  string
	bound bool
	dirty bool
	used  uint64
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
	if a.project != p || doc == nil || doc.virtual {
		return
	}
	realTab := !doc.tabless && doc.path != "" && p.terms.bench.GroupOf(documentMember(doc.id)) != nil
	session, trusted := p.gitSession()
	resolver, hasResolver := a.kernel.(diffAliasResolver)
	owner := core.SnapshotRemoteWorkspace(p.ctx)
	canResolveAlias := realTab && trusted && hasResolver && logRemoteSession(owner) == session

	for _, t := range p.diffs.list {
		if t.boundFileMenuDocument(p) == nil {
			binding := t.findFileMenuDocument(p, t.change.Path)
			if binding.id == doc.id {
				previousPath := t.documentPath(p)
				t.fileMenuDocument = binding
				t.aliasDocument = fileMenuDocumentRef{}
				if diffWritable(t) {
					a.presentDiff(t)
				}
				if previousPath != doc.path {
					a.releaseIdleTablessDocument(p, previousPath)
				}
				continue
			}
		}
		if !canResolveAlias || (t.saved != nil && t.saved.title != "") || t.change.Path == "" {
			continue
		}
		if t.fileMenu != nil && !t.fileMenu.current(p, t.root) {
			continue
		}
		if t.boundFileMenuDocument(p) != nil || t.boundAliasDocument(p) != nil {
			continue
		}
		defaultPath := t.defaultDocumentPath(p)
		if doc.path == defaultPath || winpath.Equal(doc.path, defaultPath) ||
			!sameAliasBaseName(doc.path, filepath.Base(defaultPath), p.remote != nil) {
			continue
		}
		if fallback := p.docs.byPath(defaultPath); fallback != nil && (!fallback.tabless || fallback.dirty()) {
			continue
		}
		reconnectGen := t.aliasReconnectGen
		changePath, root, workspaceRoot, remote := t.change.Path, t.root, p.root, p.remote != nil
		gitPath := filepath.Join(root, filepath.FromSlash(changePath))
		candidate := diffAliasCandidate{id: doc.id, path: doc.path}
		tab := t
		a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
			aliasCtx := core.WithRemoteWorkspace(ctx, core.RemoteWorkspaceOf(owner))
			matched, found, _ := a.resolveDiffAliasDocument(aliasCtx, resolver, workspaceRoot, gitPath, []diffAliasCandidate{candidate}, remote)
			return func(a *App) {
				if !found || p.diffs.find(tab.id) != tab || tab.aliasReconnectGen != reconnectGen || tab.change.Path != changePath || tab.root != root {
					return
				}
				if tab.fileMenu != nil && !tab.fileMenu.current(p, tab.root) {
					return
				}
				if tab.boundFileMenuDocument(p) != nil || tab.boundAliasDocument(p) != nil {
					return
				}
				if a.applyDiffAliasDocument(p, tab, matched, session) && diffWritable(tab) {
					a.presentDiff(tab)
				}
			}
		})
	}
}

func (p *project) boundDiffDocument(binding fileMenuDocumentRef, currentSession func() (string, bool)) *document {
	if binding.id == 0 {
		return nil
	}
	session, ok := currentSession()
	if !ok || session != binding.session {
		return nil
	}
	if doc := p.docs.find(binding.id); doc != nil && doc.path == binding.path && !doc.tabless && !doc.virtual &&
		p.terms.bench.GroupOf(documentMember(doc.id)) != nil {
		return doc
	}
	return nil
}

func (t *diffTab) boundFileMenuDocument(p *project) *document {
	return p.boundDiffDocument(t.fileMenuDocument, p.fileGitMenuSession)
}

func (t *diffTab) boundAliasDocument(p *project) *document {
	return p.boundDiffDocument(t.aliasDocument, p.gitSession)
}

func (t *diffTab) defaultDocumentPath(p *project) string {
	return filepath.Join(t.documentRoot(p), filepath.FromSlash(t.change.Path))
}

// documentPath is the editor's path. Git still reads and writes the checkout at t.root.
func (t *diffTab) documentPath(p *project) string {
	if doc := t.boundFileMenuDocument(p); doc != nil {
		return doc.path
	}
	if doc := t.boundAliasDocument(p); doc != nil {
		return doc.path
	}
	return t.defaultDocumentPath(p)
}

func (t *diffTab) aliasDocumentCandidates(p *project) []diffAliasCandidate {
	if (t.saved != nil && t.saved.title != "") || t.change.Path == "" {
		return nil
	}
	defaultPath := t.defaultDocumentPath(p)
	if fallback := p.docs.byPath(defaultPath); fallback != nil && (!fallback.tabless || fallback.dirty()) {
		return nil
	}
	base := filepath.Base(defaultPath)
	remote := p.remote != nil
	bound := t.boundAliasDocument(p)
	var candidates []diffAliasCandidate
	for _, d := range p.docs.list {
		if d.virtual || d.tabless || d.path == "" || p.terms.bench.GroupOf(documentMember(d.id)) == nil {
			continue
		}
		if d.path == defaultPath || winpath.Equal(d.path, defaultPath) || !sameAliasBaseName(d.path, base, remote) {
			continue
		}
		candidates = append(candidates, diffAliasCandidate{
			id:    d.id,
			path:  d.path,
			bound: d == bound,
			dirty: d.dirty(),
			used:  d.used,
		})
	}
	slices.SortFunc(candidates, func(a, b diffAliasCandidate) int {
		if a.dirty != b.dirty {
			if a.dirty {
				return -1
			}
			return 1
		}
		if a.bound != b.bound {
			if a.bound {
				return -1
			}
			return 1
		}
		if a.used != b.used {
			if a.used > b.used {
				return -1
			}
			return 1
		}
		return a.id - b.id
	})
	return candidates
}

func sameAliasBaseName(path, base string, remote bool) bool {
	name := filepath.Base(path)
	if !remote && runtime.GOOS == "windows" {
		return strings.EqualFold(name, base)
	}
	return name == base
}

func sameGitFileContext(a, b *core.GitFileContext, remote bool) bool {
	if a == nil || b == nil {
		return false
	}
	if !remote && runtime.GOOS == "windows" {
		return strings.EqualFold(a.Root, b.Root) && strings.EqualFold(a.Path, b.Path)
	}
	return a.Root == b.Root && a.Path == b.Path
}

func (a *App) resolveDiffAliasDocument(ctx context.Context, resolver diffAliasResolver, workspaceRoot, gitPath string, candidates []diffAliasCandidate, remote bool) (diffAliasCandidate, bool, bool) {
	target, err := resolver.ResolveGitFileContext(ctx, workspaceRoot, gitPath)
	if err != nil {
		// log-exempt: 用户取消：关闭标签、切换文件或关闭项目都会取消这次查询。
		if !errors.Is(err, context.Canceled) {
			a.backgroundFailedIn(ctx, "git_resolve_file_context", err)
		}
		return diffAliasCandidate{}, false, false
	}
	if target == nil {
		return diffAliasCandidate{}, false, true
	}
	hadError := false
	for _, candidate := range candidates {
		resolved, err := resolver.ResolveGitFileContext(ctx, workspaceRoot, candidate.path)
		if err != nil {
			// log-exempt: 用户取消：关闭标签、切换文件或关闭项目都会取消这次查询。
			if errors.Is(err, context.Canceled) {
				return diffAliasCandidate{}, false, false
			}
			a.backgroundFailedIn(ctx, "git_resolve_file_context", err)
			hadError = true
			continue
		}
		if sameGitFileContext(target, resolved, remote) {
			return candidate, true, true
		}
	}
	return diffAliasCandidate{}, false, !hadError
}

func (a *App) applyDiffAliasDocument(p *project, t *diffTab, candidate diffAliasCandidate, session string) bool {
	curSession, trusted := p.gitSession()
	if !trusted || curSession != session || t.boundFileMenuDocument(p) != nil {
		return false
	}
	doc := p.docs.find(candidate.id)
	if doc == nil || doc.path != candidate.path || doc.tabless || doc.virtual || p.terms.bench.GroupOf(documentMember(doc.id)) == nil {
		return false
	}
	if fallback := p.docs.byPath(t.defaultDocumentPath(p)); fallback != nil && (!fallback.tabless || fallback.dirty()) {
		return false
	}
	previousPath := t.documentPath(p)
	t.aliasDocument = fileMenuDocumentRef{id: doc.id, session: session, path: doc.path}
	if previousPath != doc.path {
		a.releaseIdleTablessDocument(p, previousPath)
	}
	return true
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
		released := false
		if t.fileMenuDocument.id == id {
			t.fileMenuDocument = fileMenuDocumentRef{}
			released = true
		}
		if t.aliasDocument.id == id {
			t.aliasDocument = fileMenuDocumentRef{}
			t.openFileGen++
			t.aliasReconnectGen++
			released = true
		}
		if released && diffWritable(t) {
			a.rebuildDiff(t)
		}
	}
}

func movedDiffBinding(p *project, binding fileMenuDocumentRef) bool {
	if binding.id == 0 {
		return false
	}
	doc := p.docs.find(binding.id)
	return doc != nil && doc.path != binding.path
}

// detachMovedFileMenuDiffs refreshes the old Git target after a tree move. The editor
// keeps its ID, but the old Diff must stop showing its text before the read comes back.
func (a *App) detachMovedFileMenuDiffs(p *project) {
	for _, t := range p.diffs.list {
		detached := false
		if movedDiffBinding(p, t.fileMenuDocument) {
			t.fileMenuDocument = fileMenuDocumentRef{}
			detached = true
		}
		if movedDiffBinding(p, t.aliasDocument) {
			t.aliasDocument = fileMenuDocumentRef{}
			t.openFileGen++
			t.aliasReconnectGen++
			detached = true
		}
		if !detached {
			continue
		}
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
	if d == nil || d.virtual || d.navigationReadOnly {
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
		if t.after == nil || !diffWritable(t) || t.documentPath(p) != d.path {
			continue
		}
		if t.workingLayout != nil || t.editedLayout != nil {
			t.syncWorkingLayout(d)
		}
		if t.after.view == p.diffs.origin {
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
