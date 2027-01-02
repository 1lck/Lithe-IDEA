package workbench

import (
	"context"
	"errors"
	"math"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file keeps the Diff tabs. Each shows how one file changed, as a tab of the editor area
// that is selected, moved, split off and closed like an open file's or a terminal's: its
// member in a tab group is "diff:<id>". A tab shows the change of a file in the working tree
// or the index of a checkout, with Core's blocks to stage, unstage and roll back, or the
// change a commit made, read only. It lays the file out side by side or as unified lines,
// folds the unchanged lines between changes, steps through the differences and through the
// other changed files of the same list. As in IDEA, the two versions of the file are two
// read-only editors side by side, colored for the file's language, numbered as in their version,
// with the changed lines tinted, joined across the gap between them and scrolled in step; the
// unified view is one editor of the unified lines. Core decides everything about Git (the
// lines, the blocks and what a write runs); this file sequences the calls and keeps the
// editors' text (built by layoutDiff, diffpanes.go). difftab_view.go declares the tab's body.

const (
	// diffMemberPrefix starts the member name of a Diff tab in a tab group: "diff:3".
	diffMemberPrefix = "diff:"
	// diffContext is how many unchanged lines stay in view on each side of a change while the
	// unchanged lines are folded.
	diffContext = 3
	// diffFoldLeast is the fewest unchanged lines a fold hides; a shorter run stays in view.
	diffFoldLeast = 4
)

// diffSet is the project's Diff tabs and the way the next one opens: in the mode the user last
// chose, side by side or unified, with the unchanged lines folded or the whole file.
type diffSet struct {
	list []*diffTab
	// next is the id the last tab was given; ids are never reused while the project is open.
	next  int
	split bool
	whole bool
	// ignoreSpace reads the diffs ignoring whitespace, for the tabs opened after it is set.
	ignoreSpace bool
	// mirroring counts the edits the Diff tabs and the documents are mirroring into each other
	// (difftab_edit.go); a mirrored edit is not mirrored back. origin is the second view whose
	// edit a document is taking, so the document's mirror passes over the view it came from.
	mirroring int
	origin    *editorview.View
	// compareGen tracks the latest async comparison generation per comparison tab commit key
	// so out-of-order background comparisons do not overwrite a newer result.
	compareGen map[string]uint64
}

func (s *diffSet) nextCompareGen(key string) uint64 {
	if s.compareGen == nil {
		s.compareGen = make(map[string]uint64)
	}
	s.compareGen[key]++
	return s.compareGen[key]
}

// find is the tab with id, nil when there is none.
func (s *diffSet) find(id int) *diffTab {
	for _, t := range s.list {
		if t.id == id {
			return t
		}
	}
	return nil
}

// showing is the tab that shows path of the checkout at root, as commit changed it when
// commit is set; nil when no tab does.
func (s *diffSet) showing(root, commit, path string) *diffTab {
	for _, t := range s.list {
		if t.root == root && t.commit == commit && t.change.Path == path {
			return t
		}
	}
	return nil
}

// diffMember is the name of Diff tab id as a member of a tab group.
func diffMember(id int) string { return diffMemberPrefix + strconv.Itoa(id) }

// memberDiff is the Diff tab id a group member names, and false for a member that does not
// name one.
func memberDiff(member string) (int, bool) {
	rest, ok := strings.CutPrefix(member, diffMemberPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(rest)
	return id, err == nil && id > 0
}

// selectedDiff is the Diff tab group shows, nil when it shows a file, a terminal or nothing.
func (p *project) selectedDiff(group string) *diffTab {
	g := p.terms.bench.Group(group)
	if g == nil {
		return nil
	}
	if id, ok := memberDiff(g.Selected); ok {
		return p.diffs.find(id)
	}
	return nil
}

// diffTab is one Diff tab: which change of which file it shows, what Core read for it and the
// rows laid out from that.
type diffTab struct {
	id      int
	loading bool
	// gen counts the loads; the answer of an older one is dropped.
	gen int
	err string
	// root is the checkout the change is in: the project's repository or another of its
	// worktrees.
	root   string
	change core.GitChange
	// staged says the tab shows the index against HEAD, for a change that is only staged.
	staged bool
	// commit is the commit whose change of the file the tab shows against its first parent,
	// "" for a change of the working tree. A commit's change is read only. For a stash it is
	// the stash's commit and for a layer of a shelf the layer's key, and saved holds what the
	// tab shows; for a comparison it is the comparison's key, and compare holds its two sides.
	commit string
	// saved is the stash or the shelf whose saved file the tab shows, nil for any other change.
	saved *savedSource
	// compare is the comparison of two references whose file the tab shows, nil for any other
	// change.
	compare *diffComparison
	// files are the changed files the tab steps through with its previous and next file
	// buttons: the commit's files, or the checkout's changes when the tab opened.
	files []core.GitChange
	// treeOrder is the visible path order when the Commit tree opened this diff.
	// files is its live subset; a path restored by a stash pop returns to its slot.
	treeOrder []string
	// fileMenu supplies status for the repository that a file menu already resolved.
	fileMenu *fileMenuDiffSource
	// checkout retains the confirmed root spellings when Commit takes over navigation.
	checkout *fileMenuDiffSource
	// editorRoot keeps a dirty buffer at the other spelling when Git's root changes.
	editorRoot string
	// fileMenuDocument is a still-open editor of this file under the old menu's path.
	fileMenuDocument fileMenuDocumentRef
	// aliasDocument is a still-open editor of this file under another directory alias
	// (such as an internal directory symlink), confirmed by Core off the window thread.
	aliasDocument fileMenuDocumentRef
	// openFileGen drops an in-flight alias lookup from openDiffFile when a newer click
	// or file change supersedes it.
	openFileGen int
	// aliasReconnectGen drops an in-flight alias reconnection for a newly opened editor
	// when the tab switches files or starts a newer reconnection.
	aliasReconnectGen int
	// split shows the two sides next to each other instead of the unified lines, and whole
	// shows every unchanged line instead of folding the long runs of them.
	split, whole bool
	// ignoreSpace reads the diff ignoring all whitespace (see setDiffWhitespace).
	ignoreSpace bool
	// settingsOpen belongs to this tab, so closing it releases its menu.
	settingsOpen bool
	// expanded are the folds the user opened, by the unified index of the first unchanged line
	// of the run they hide, which is the same in both modes.
	expanded map[int]diffReveal
	file     *core.GitDiffFile
	plan     *core.DiffBlockPlan
	// grammar colors the text of the file at grammarPath; it is found away from the window
	// thread, and nil shows the text in one color.
	grammar         *syntax.Syntax
	grammarPath     string
	grammarGen      int
	languageID      string
	hasLangServer   bool
	semanticDocPath string
	pendingSemantic *diffPendingSemantic
	// layout keeps the diff rows and their source locations. When the right editor
	// mirrors a document, workingLayout holds the corresponding on-screen ranges.
	layout, workingLayout *diffLayout
	// editedLayout hides stale disk ranges until undo or a fresh diff after save.
	editedLayout *diffLayout
	// before and after are the editors of the two versions; the unified view shows only after.
	// They are made with the first layout of a file and closed with the tab.
	before, after *diffEditor
	// find is the find bar of the tab (diff_find.go).
	find diffFind
	// lastFocused is the side editor that most recently had keyboard focus, so opening the find
	// bar from a toolbar click or shortcut knows which side's selection to seed the query from.
	lastFocused *diffEditor
	// revealLine is the 1-based line of the after side the tab goes to once its layout is ready;
	// zero when nothing is pending (gitlinehistory.go).
	revealLine int
	// gap is the strip between the two editors, or before the unified one, that joins each
	// difference across and carries its block's checkbox and rollback; gapDraw paints it.
	gap     ui.Handlers
	gapDraw func(*ui.DrawContext)
	// numberCells is how many cells the widest line number of the before side takes: the gap
	// shows those numbers beside the before editor, as IDEA does, and is as wide as they are.
	// cellW is the width of a cell at the last paint of the gap.
	numberCells int
	cellW       float32
	// current is the difference, the fragment of the layout, the user last stepped to; -1
	// before the first step.
	current int
	// revealed says the first difference was scrolled into view since the file was read.
	revealed bool
	// busy is set while a block is written.
	busy bool
	// hideRollback is set for a file-menu Diff that the original menu could not open.
	hideRollback bool
	// confirm is the block waiting for the user to confirm its rollback, "" for none.
	confirm string
	// note is a refusal to show: the plan went stale, or a rollback is unsafe.
	note string
	// ruler paints the marks of the differences beside the editors, made once.
	ruler func(*ui.DrawContext)
}

// diffEditor is the editor of one side of a Diff tab: a read-only view of the side's lines,
// colored for the file's language, with the gutter numbering them as in that version and the
// changed lines tinted.
type diffEditor struct {
	view *editorview.View
	// label names the view's control: the side and the path.
	label string
	// grammar is the grammar currently applied to the view.
	grammar *syntax.Syntax
	hit     gfx.ID
	input   ui.Handlers
	draw    func(*ui.DrawContext)
	focused bool
	// decorated and palette are the layout and the colors the view's labels, notes and tints
	// were last set from.
	decorated *diffLayout
	palette   diffPalette
	// x and y are the scroll the tab last saw the view at: a scroll that differs is the
	// user's, and the other side follows it.
	x, y float32
}

// savedSource is the stash, shelf layer, inline plugin diff, clipboard comparison, or
// two-file comparison a Diff tab shows: the names its sides are labelled with, optional side
// display paths and source file targets, and the files Core read for it.
type savedSource struct {
	before, after string
	files         []core.GitDiffFile
	// title identifies inline text, clipboard comparison, or two-file comparison.
	title string
	kind  diffSourceKind
	// customPaths controls whether diffSides uses beforePath / afterPath instead of t.change.
	customPaths bool
	beforePath  string
	afterPath   string
	// leftFile and rightFile identify working-tree or external files for Jump to Source / Open File.
	leftFile, rightFile string
	// rightLineOffset and rightStartColumn map a selection diff line/column back into rightFile.
	rightLineOffset  int
	rightStartColumn int
}

func (s *savedSource) jumpTarget(before bool) string {
	if s == nil {
		return ""
	}
	if s.kind == diffSourceFiles {
		if before {
			return s.leftFile
		}
		return s.rightFile
	}
	return s.rightFile
}

// diffComparison is the comparison a Diff tab shows a file of: base against target, or against
// the working tree when target is nil.
type diffComparison struct {
	base   core.GitReference
	target *core.GitReference
}

// key is the comparison's identity among the tabs, kept in their commit: a comparison's file
// opens in the tab that already shows it.
func (c *diffComparison) key() string {
	target := "worktree"
	if c.target != nil {
		target = c.target.FullName
	}
	return "compare:" + c.base.FullName + ".." + target
}

// diffOrigin is where a Diff tab of a commit reads its file instead of the commit: the files
// a stash or a shelf saved, or the comparison of two references. The zero value reads the
// commit, or the working tree.
type diffOrigin struct {
	saved        *savedSource
	compare      *diffComparison
	fileMenu     *fileMenuDiffSource
	treeOrder    bool
	hideRollback bool
}

// fileMenuDiffSource remembers the file menu's confirmed repository and session. editorRoot is
// the status root the old own-repository menu used to find an already-open editor.
type fileMenuDiffSource struct {
	repoID, session, editorRoot string
	// statusRoot is set only for a confirmed alternate spelling of the own checkout.
	statusRoot, root string
}

// aliases reports whether a file-menu lookup confirmed both names for the current checkout.
func (s *fileMenuDiffSource) aliases(p *project, first, second string) bool {
	return s != nil && s.statusRoot != "" &&
		(first == s.statusRoot && second == s.root || first == s.root && second == s.statusRoot) &&
		p.git.repositoryRoot(p.root) == s.statusRoot && p.isOwnID(s.repoID) && s.current(p, s.root)
}

func (s *fileMenuDiffSource) current(p *project, root string) bool {
	session, ok := p.fileGitMenuSession()
	if !ok || session != s.session {
		return false
	}
	if p.isOwnID(s.repoID) {
		own, found := p.nested.own()
		return p.git.isRepository() && (!found || p.nested.discoveredSession != session || filepath.FromSlash(own.Path) == root)
	}
	repo, ok := p.nested.repo(s.repoID)
	return ok && p.nested.discoveredSession == session && repo.root == root && repo.err == nil
}

func (s *fileMenuDiffSource) files(p *project, root string) []core.GitChange {
	if !s.current(p, root) {
		return nil
	}
	return diffFileChanges(p.changesOf(s.repoID))
}

// name is the title of the tab: the name of the file.
func (t *diffTab) name() string {
	if t.saved != nil && t.saved.title != "" {
		return t.saved.title
	}
	return path.Base(t.change.Path)
}

// readOnly says the tab's right side cannot be written: a commit's change, or the index.
func (t *diffTab) readOnly() bool { return t.commit != "" || t.staged }

// untracked says the tab shows a file Git does not track yet.
func (t *diffTab) untracked() bool {
	return t.change.Untracked || t.change.Status == "??"
}

// openDiff opens the Diff tab of a change of the project's repository and reads it in the
// background.
func (a *App) openDiff(p *project, change core.GitChange, surface actionSurface) *diffTab {
	return a.openDiffIn(p, p.git.repositoryRoot(p.root), change, surface)
}

// openDiffIn opens the Diff tab of a change of the checkout at root. The tab steps through the
// checkout's other changes. surface is where the user asked.
func (a *App) openDiffIn(p *project, root string, change core.GitChange, surface actionSurface) *diffTab {
	return a.openWorkingDiff(p, root, change, a.changeSiblings(p, root), diffOrigin{}, surface)
}

func (a *App) openWorkingDiff(p *project, root string, change core.GitChange, files []core.GitChange, origin diffOrigin, surface actionSurface) *diffTab {
	t := a.showDiff(p, root, "", change, files, origin)
	if t != nil {
		a.performed("git.diff.open", surface)
	}
	return t
}

// openCommitDiff opens the Diff tab of what commit changed in file, against the commit's first
// parent, in the repository at root. The tab steps through the commit's other files.
func (a *App) openCommitDiff(p *project, root, commit string, file core.GitCommitFile) *diffTab {
	return a.openCommitDiffSurface(p, root, commit, file, surfaceButton)
}

func (a *App) openCommitDiffSurface(p *project, root, commit string, file core.GitCommitFile, surface actionSurface) *diffTab {
	if commit == "" || file.Path == "" {
		return nil
	}
	var files []core.GitChange
	if _, selected := p.logCommitAt(p.log.selected); p.log.selected != "" && selected == commit {
		for _, f := range p.log.files {
			files = append(files, core.GitChange{Path: f.Path, Status: f.Status})
		}
	}
	t := a.showDiff(p, root, commit, core.GitChange{Path: file.Path, Status: file.Status}, files, diffOrigin{})
	if t != nil {
		a.performed("git.diff.openCommit", surface)
	}
	return t
}

// openStashDiff opens the Diff tab of the file at path that stash saved, from the files read for
// it, in the repository at root. The tab steps through the stash's other files.
func (a *App) openStashDiff(p *project, root string, stash core.GitStash, path string, files []core.GitDiffFile) *diffTab {
	i := slices.IndexFunc(files, func(f core.GitDiffFile) bool { return f.Path == path })
	if stash.OID == "" || i < 0 {
		return nil
	}
	changes := make([]core.GitChange, len(files))
	for j, f := range files {
		changes[j] = core.GitChange{Path: f.Path, OriginalPath: f.OriginalPath, Status: f.Status}
	}
	source := &savedSource{before: stash.Reference + "^", after: stash.Reference, files: files}
	t := a.showDiff(p, root, stash.OID, changes[i], changes, diffOrigin{saved: source})
	if t != nil {
		a.performed("git.diff.openStash", surfaceButton)
	}
	return t
}

// changeSiblings are the changed files of the checkout at root a Diff tab steps through: the
// project's status for its own repository, the listed changes for another worktree, without
// the summarized untracked directories.
func (a *App) changeSiblings(p *project, root string) []core.GitChange {
	var changes []core.GitChange
	if p.ownCheckoutRoot(root) {
		changes = p.git.status.Changes
	} else if w := p.worktrees.changes[root]; w != nil {
		changes = w.changes
	}
	return diffFileChanges(changes)
}

func diffFileChanges(changes []core.GitChange) []core.GitChange {
	files := make([]core.GitChange, 0, len(changes))
	for _, change := range changes {
		if !strings.HasSuffix(change.Path, "/") {
			files = append(files, change)
		}
	}
	return files
}

// showDiff shows change in a Diff tab and reads it: the tab that already shows the file, or a
// new one in the group a file opens in. It is nil when the window's kernel has no review
// commands, for a summarized directory, and when the kernel refuses the new tab.
func (a *App) showDiff(p *project, root, commit string, change core.GitChange, files []core.GitChange, origin diffOrigin) *diffTab {
	if change.Path == "" || strings.HasSuffix(change.Path, "/") {
		return nil
	}
	if origin.saved == nil {
		if _, ok := a.reviewKernel(); !ok {
			return nil
		}
	}
	s := &p.diffs
	t := s.showing(root, commit, change.Path)
	if t == nil && commit == "" {
		for _, other := range s.list {
			if other.commit == "" && other.change.Path == change.Path &&
				(origin.fileMenu.aliases(p, root, other.root) || other.checkout.aliases(p, root, other.root)) {
				t = other
				break
			}
		}
	}
	// A restricted menu can select the tab already opened by an unrestricted entry.
	// Keep that entry's rollback eligibility and its navigation order.
	keepSource := t != nil && origin.hideRollback && !t.hideRollback
	var previousPath string
	if t != nil && !keepSource && (t.root != root || origin.fileMenu != nil || t.fileMenu != nil || t.fileMenuDocument.id != 0 || t.aliasDocument.id != 0) {
		previousPath = t.documentPath(p)
	}
	if t == nil {
		t = &diffTab{id: s.next + 1, root: root, commit: commit, split: s.split, whole: s.whole, ignoreSpace: s.ignoreSpace, current: -1}
		if _, ok := a.placeEditorMember(p, diffMember(t.id)); !ok {
			return nil
		}
		s.next = t.id
		s.list = append(s.list, t)
	}
	if origin.fileMenu != nil && origin.fileMenu.statusRoot != "" {
		// The match of the two roots outlives the source of the file list.
		t.checkout = origin.fileMenu
	}
	if !keepSource {
		if t.root != root {
			editorRoot := t.documentRoot(p)
			t.root, t.editorRoot = root, ""
			if doc := p.docs.byPath(previousPath); doc != nil && doc.dirty() {
				t.editorRoot = editorRoot
			}
			t.openFileGen++
			t.aliasReconnectGen++
		}
		t.files, t.saved, t.compare = files, origin.saved, origin.compare
		t.fileMenu, t.hideRollback = origin.fileMenu, origin.hideRollback
		t.treeOrder = nil
		if origin.treeOrder {
			t.treeOrder = make([]string, len(files))
			for i, file := range files {
				t.treeOrder[i] = file.Path
			}
		}
		t.bindFileMenuDocument(p, change.Path)
		if t.fileMenuDocument.id != 0 {
			t.aliasDocument = fileMenuDocumentRef{}
		}
	}
	if change.Path != t.change.Path {
		a.clearDiffLinkHover(t)
	}
	t.show(change)
	if previousPath != "" && previousPath != t.documentPath(p) {
		a.releaseIdleTablessDocument(p, previousPath)
	}
	a.selectDiff(p, t.id)
	a.loadDiff(p, t)
	return t
}

// show makes the tab show change of its checkout or commit, forgetting what it read before.
// Another file gets editors of its own, made for its language and scrolled to its top.
func (t *diffTab) show(change core.GitChange) {
	if change.Path != t.change.Path {
		t.closeEditors()
		t.lastFocused = nil
		t.grammarGen++
		t.grammarPath = ""
		t.grammar = nil
		t.languageID = ""
		t.hasLangServer = false
		t.semanticDocPath = ""
		t.pendingSemantic = nil
		t.editorRoot = ""
		t.aliasDocument = fileMenuDocumentRef{}
		t.openFileGen++
		t.aliasReconnectGen++
	}
	t.change = change
	t.staged = t.commit == "" && change.Staged && !change.Worktree
	t.file, t.plan, t.layout, t.workingLayout, t.editedLayout = nil, nil, nil, nil, nil
	t.expanded, t.current, t.revealed = nil, -1, false
	t.err, t.note, t.confirm = "", "", ""
}

// closeEditors closes the editors of the two sides.
func (t *diffTab) closeEditors() {
	for _, e := range []*diffEditor{t.before, t.after} {
		if e != nil {
			e.view.Close()
		}
	}
	t.before, t.after = nil, nil
}

// closeDiffs closes the editors of every Diff tab of the project, which is closing.
func (p *project) closeDiffs() {
	for _, t := range p.diffs.list {
		t.gen++
		t.grammarGen++
		t.closeEditors()
	}
	p.diffs.list = nil
}

// selectDiff shows Diff tab id in its group and gives its list the keyboard. Files open in
// its group after it.
func (a *App) selectDiff(p *project, id int) {
	member := diffMember(id)
	g := p.terms.bench.GroupOf(member)
	if g == nil {
		return
	}
	if g.Selected != member && !a.reduceTerminals(p, p.terms.bench, core.ActivateEditor(g.ID, member)) {
		return
	}
	p.docs.group = g.ID
	a.focus = focusTarget{diff: id}
}

func (a *App) clearDiffLinkHover(t *diffTab) {
	if a.linkHover.view != nil && ((t.before != nil && a.linkHover.view == t.before.view) || (t.after != nil && a.linkHover.view == t.after.view)) {
		a.linkHover.view = nil
	}
}

// closeDiffTab closes Diff tab id. Its group shows the neighbouring tab instead and gives it
// the keyboard; a group of the editor that this leaves empty goes, with its place in the
// layout.
func (a *App) closeDiffTab(p *project, id int) {
	t := p.diffs.find(id)
	if t == nil {
		return
	}
	member := diffMember(id)
	if g := p.terms.bench.GroupOf(member); g != nil {
		group := g.ID
		if !a.reduceTerminals(p, p.terms.bench, core.CloseEditor(group, member, emptyPolicy(group), core.SelectAdjacent)) {
			return
		}
		a.focusSelected(p, group)
	}
	t.gen++
	t.grammarGen++
	t.semanticDocPath = ""
	t.pendingSemantic = nil
	a.clearDiffLinkHover(t)
	t.closeEditors()
	p.diffs.list = slices.DeleteFunc(p.diffs.list, func(x *diffTab) bool { return x == t })
	a.releaseIdleTablessDocument(p, t.documentPath(p))
}

// focusSelected gives the keyboard to what group shows: a file, a Diff tab or a terminal.
func (a *App) focusSelected(p *project, group string) {
	switch {
	case p.selectedDocument(group) != nil:
		d := p.selectedDocument(group)
		a.focusDocument(d.id)
		a.refreshStaleDocumentGit(p, d)
	case p.selectedDiff(group) != nil:
		a.focus = focusTarget{diff: p.selectedDiff(group).id}
	case p.selectedPluginViewTab(group) != nil:
		a.focus = focusTarget{}
		p.docs.group = group
		p.selectedPluginViewTab(group).takeKeyboard()
	case p.terms.selected(group) != nil:
		a.focusTerminal(p.terms.selected(group).id)
	}
}

// target is the file of the tab as Core's block commands take it.
func (t *diffTab) target() core.DiffBlockTarget {
	return core.DiffBlockTarget{Root: t.root, Path: t.change.Path, OriginalPath: t.change.OriginalPath, Staged: t.staged}
}

// live says t is still a tab of the project and gen is still its latest load.
func (p *project) live(t *diffTab, gen int) bool {
	return p.diffs.find(t.id) == t && t.gen == gen
}

// loadDiff reads the diff of the tab's change again: the block plan for a tracked file of the
// working tree or the index, and the diff of the whole file for an untracked one, for a commit's
// change, for a comparison's file and for a file the plan has no section for. A stash's or a
// shelf's file was read with it, so it shows at once.
func (a *App) loadDiff(p *project, t *diffTab) {
	a.loadDiffAs(p, t, "", false)
}

// loadDiffAs is loadDiff with the console query category its reads are recorded under, one of
// core's GitQuery categories, or empty for the diff reads Core recognizes by their commands.
func (a *App) loadDiffAs(p *project, t *diffTab, category core.GitQueryCategory, cleanAfterRollback bool) {
	if t.saved != nil {
		a.loadDiffGrammar(p, t)
		t.loading, t.gen = false, t.gen+1
		i := slices.IndexFunc(t.saved.files, func(f core.GitDiffFile) bool { return f.Path == t.change.Path })
		if i < 0 {
			t.err = i18n.Shared(a.language(), "git.diff.noChangesInStash")
			return
		}
		file := t.saved.files[i]
		a.readDiff(t, &file, nil)
		return
	}
	kernel, ok := a.reviewKernel()
	if !ok {
		return
	}
	a.loadDiffGrammar(p, t)
	t.loading, t.gen = true, t.gen+1
	gen, change, target, commit, untracked, compare := t.gen, t.change, t.target(), t.commit, t.untracked(), t.compare
	// The block plan of a working-tree change is read without whitespace rules, so a diff that
	// ignores whitespace reads its file instead; its blocks cannot be staged meanwhile.
	ignore := t.ignoreSpace
	session, trusted := p.gitSession()
	owner := core.SnapshotRemoteWorkspace(p.ctx)
	resolver, hasResolver := a.kernel.(diffAliasResolver)
	var prevAlias fileMenuDocumentRef
	if t.boundAliasDocument(p) != nil {
		prevAlias = t.aliasDocument
	}
	var aliasCandidates []diffAliasCandidate
	if trusted && hasResolver && t.boundFileMenuDocument(p) == nil && logRemoteSession(owner) == session &&
		(t.fileMenu == nil || t.fileMenu.current(p, t.root)) {
		aliasCandidates = t.aliasDocumentCandidates(p)
	}
	workspaceRoot := p.root
	gitPath := filepath.Join(target.Root, filepath.FromSlash(change.Path))
	remote := p.remote != nil
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		if category != "" {
			ctx = core.WithQueryCategory(ctx, category)
		}
		var (
			file *core.GitDiffFile
			plan *core.DiffBlockPlan
			err  error
		)
		canPlan := commit == "" && !untracked && !ignore
		clean := cleanAfterRollback && canPlan && !target.Staged &&
			target.OriginalPath == "" && !strings.HasPrefix(change.Status, "A")
		if canPlan && !clean {
			var got core.DiffBlockPlan
			if got, err = kernel.PlanDiffBlocks(ctx, target); err == nil {
				plan = &got
				if got.Worktree != nil && len(got.Worktree.Files) > 0 {
					file = &got.Worktree.Files[0]
				}
			}
		}
		if err == nil && file == nil && !clean {
			plan = nil
			var files []core.GitDiffFile
			// The editors show both versions in full, so the diff is read with the whole file
			// as its context, as the block plan is.
			request := core.GitDiffRequest{Root: target.Root, Path: change.Path, Commit: commit, WholeFile: true}
			switch {
			case compare != nil:
				base := compare.base
				request = core.GitDiffRequest{Root: target.Root, Path: change.Path, Base: &base, Target: compare.target, Untracked: untracked, WholeFile: true}
			case commit == "":
				request.Staged, request.Untracked = target.Staged, untracked
			}
			request.IgnoreAllWhitespace = ignore
			files, err = kernel.GitDiff(ctx, request)
			if err == nil && len(files) > 0 {
				file = &files[0]
			}
		}
		var (
			matchedAlias diffAliasCandidate
			foundAlias   bool
			checkedAlias bool
		)
		if err == nil && len(aliasCandidates) > 0 {
			aliasCtx := core.WithRemoteWorkspace(ctx, core.RemoteWorkspaceOf(owner))
			matchedAlias, foundAlias, checkedAlias = a.resolveDiffAliasDocument(aliasCtx, resolver, workspaceRoot, gitPath, aliasCandidates, remote)
		}
		return func(a *App) {
			if !p.live(t, gen) {
				return
			}
			t.loading = false
			if err != nil {
				t.err = i18n.SharedFormat(a.language(), "git.diff.getFileDiffFailed", map[string]string{"file": change.Path, "error": reviewReason(err)})
				a.operationFailed("git_diff", err)
				return
			}
			if foundAlias {
				a.applyDiffAliasDocument(p, t, matchedAlias, session)
			} else if checkedAlias && prevAlias.id != 0 && t.aliasDocument == prevAlias {
				t.aliasDocument = fileMenuDocumentRef{}
			}
			a.readDiff(t, file, plan)
		}
	})
}

// loadDiffGrammar finds the grammar of the tab's file away from the window thread, once for a
// file. Existing editors keep their views and state and receive the resolved grammar in place
// through syncDiffSyntax.
func (a *App) loadDiffGrammar(p *project, t *diffTab) {
	path := t.change.Path
	if t.grammarPath == path {
		return
	}
	t.grammarGen++
	grammarGen := t.grammarGen
	// Keep t.grammar intact on same-path refreshes so an in-flight presentDiff does not flash
	// unhighlighted text; t.show already clears t.grammar when switching to another path.
	t.grammarPath = path
	registry := a.syntaxRegistry()
	resolve := a.diffGrammarResolver
	if resolve == nil {
		resolve = a.resolvePathLanguage
	}
	a.background(p, 0, func(ctx context.Context) func(*App) {
		lang, grammar, ok := resolve(ctx, registry, path)
		if !ok {
			grammar = registry.SyntaxForPath(path)
		}
		hasServer := false
		if lang != "" && a.plugins != nil && a.plugins.Manager != nil {
			entries, err := a.plugins.Manager.Installed()
			if err != nil {
				if errors.Is(ctx.Err(), context.Canceled) {
					// log-exempt: 用户取消：关闭项目或标签会取消 Diff 语法与语言服务器探测。
				} else {
					a.backgroundFailedIn(ctx, "diff_grammar_installed_plugins", err)
				}
			} else if choice, providerErr := a.plugins.LanguageServers(ctx, entries, lang, p.root, p.trust.allowed()); providerErr != nil {
				if errors.Is(ctx.Err(), context.Canceled) {
					// log-exempt: 用户取消：关闭项目或标签会取消 Diff 语法与语言服务器探测。
				} else {
					a.backgroundFailedIn(ctx, "diff_grammar_language_server", providerErr)
				}
			} else {
				hasServer = choice.Server != nil
			}
		}
		return func(a *App) {
			if a.project != p || p.diffs.find(t.id) != t || t.grammarGen != grammarGen || t.grammarPath != path || t.change.Path != path {
				return
			}
			t.languageID = lang
			t.hasLangServer = hasServer
			t.grammar = grammar
			a.syncDiffSyntax(t)
		}
	})
}

// syncDiffSyntax updates existing diff editors' syntax in place without replacing views or text,
// keeping caret, selection, focus and scroll intact.
func (a *App) syncDiffSyntax(t *diffTab) {
	if t == nil {
		return
	}
	a.syncDiffSideSyntax(t, t.before, true)
	a.syncDiffSideSyntax(t, t.after, false)
}

func (a *App) diffSideGrammar(t *diffTab, before bool) *syntax.Syntax {
	if !before {
		if doc := a.diffDocument(t); doc != nil {
			return doc.grammar
		}
	}
	return t.grammar
}

func (a *App) syncDiffSideSyntax(t *diffTab, e *diffEditor, before bool) {
	if e == nil || e.view == nil {
		return
	}
	grammar := a.diffSideGrammar(t, before)
	if e.grammar == grammar {
		return
	}
	e.grammar = grammar
	e.view.SetSyntax(grammar)
}

// readDiff shows what was read for the tab's file and, the first time after the file changed,
// scrolls to its first difference.
func (a *App) readDiff(t *diffTab, file *core.GitDiffFile, plan *core.DiffBlockPlan) {
	t.err, t.file, t.plan = "", file, plan
	a.rebuildDiff(t)
	a.ensureTablessDocument(t)
	if !t.revealed {
		t.revealed = true
		t.step(1)
	}
}

// reloadDiffs reads again every tab that shows the working tree or index of
// the checkout at root, including a comparison with the working tree.
func (a *App) reloadDiffs(p *project, root string) {
	for _, t := range p.diffs.list {
		if t.readsCheckout(p, root) {
			a.loadDiffAs(p, t, core.GitQueryReload, false)
		}
	}
}

func (t *diffTab) readsCheckout(p *project, root string) bool {
	return (t.root == root || t.checkout.aliases(p, root, t.root)) &&
		(t.commit == "" || t.compare != nil && t.compare.target == nil)
}

// reloadRestoredDiffs uses the status already read after the successful write.
// A proven clean path can skip the block plan, whose temporary-index read may
// otherwise yield only a Git metadata separator for the clean file.
func (a *App) reloadRestoredDiffs(p *project, root, session string, restored []core.GitChange) {
	type pending struct {
		tab *diffTab
		gen int
	}
	var diffs []pending
	for _, t := range p.diffs.list {
		if t.readsCheckout(p, root) {
			diffs = append(diffs, pending{tab: t, gen: t.gen})
		}
	}
	if len(diffs) == 0 {
		a.checkoutWritten(p, root)
		return
	}
	a.checkoutWrittenWithStatus(p, root, func(readRoot string, status *core.GitStatus) {
		var observedRoot string
		var clean map[string]bool
		current, trusted := p.gitSession()
		sameSession := trusted && current == session
		if sameSession && status != nil &&
			status.RepositoryRoot != "" && status.Branch != "" && status.Changes != nil {
			observedRoot = gitState{status: *status}.repositoryRoot(readRoot)
			clean = restoredPathsAbsentFromStatus(restored, status.Changes)
		}
		for _, diff := range diffs {
			t := diff.tab
			stillMatches := t.readsCheckout(p, root)
			if !p.live(t, diff.gen) || !sameSession && !stillMatches {
				continue
			}
			// A status failure can invalidate the menu's alias proof. The
			// original tab still gets a normal read at its own Git root.
			sameCheckout := stillMatches && (observedRoot == root || t.checkout.aliases(p, root, observedRoot))
			a.loadDiffAs(p, t, core.GitQueryReload, sameCheckout && clean[t.change.Path])
		}
	})
}

// restoredPathsAbsentFromStatus only returns restored paths the status leaves
// clean. Rename sources and paths inside untracked directory summaries count
// as changes even when they have no entry of their own.
func restoredPathsAbsentFromStatus(restored, changes []core.GitChange) map[string]bool {
	clean := make(map[string]bool, len(restored))
	for _, change := range restored {
		clean[change.Path] = true
	}
	directories := make(map[string]bool)
	for _, change := range changes {
		if change.Path == "" {
			return nil
		}
		delete(clean, change.Path)
		delete(clean, change.OriginalPath)
		if dir, ok := strings.CutSuffix(change.Path, "/"); ok {
			directories[change.Path] = true
			delete(clean, dir)
		}
	}
	if len(directories) > 0 {
		for path := range clean {
			for i := strings.LastIndexByte(path, '/'); i >= 0; i = strings.LastIndexByte(path[:i], '/') {
				if directories[path[:i+1]] {
					delete(clean, path)
					break
				}
			}
		}
	}
	return clean
}

// rebuildDiff lays the tab's file out again for its modes and hands the text to the editors:
// each side's lines in split mode, the unified lines otherwise, with the long runs of unchanged
// lines folded unless the tab shows the whole file or the user opened them.
func (a *App) rebuildDiff(t *diffTab) {
	if t.file == nil {
		t.layout, t.workingLayout, t.editedLayout = nil, nil, nil
		return
	}
	lang := a.language()
	l := layoutDiff(t.file.Lines, t.file.Rows, t.blockAnchors(), t.split, t.whole, t.expanded, func(n int) string {
		return i18n.SharedFormat(lang, "native.lldUnchangedLines", map[string]string{"arg1": strconv.Itoa(n)})
	})
	t.numberCells = 0
	for _, label := range l.before.labels {
		t.numberCells = max(t.numberCells, len(label))
	}
	a.presentDiffLayout(t, l)
	a.applyDiffReveal(t)
}

// presentDiff hands the tab's layout to its editors: the before side's only side by side, the
// after side's always. An editor is made once per side and reused on layout or syntax updates.
func (a *App) presentDiff(t *diffTab) {
	a.presentDiffLayout(t, t.layout)
}

func (a *App) presentDiffLayout(t *diffTab, l *diffLayout) {
	if l == nil {
		return
	}
	// A tabless document can arrive after the initial step. A byte offset in
	// a folded or unified pane is not a position in the complete working file.
	doc := a.diffDocument(t)
	switching := t.after != nil && t.after.view.ReadOnly() == (doc != nil)
	parked := switching && t.atCurrentStep()
	var line, column int
	var manual bool
	if switching && !parked && doc != nil && !doc.dirty() && t.layout != nil {
		row, col := t.after.view.CaretUTF16()
		line, column, manual = t.layout.workingPosition(false, row, col)
	}
	t.layout = l
	t.current = min(t.current, len(l.fragments)-1)
	if l.split {
		t.before = a.diffSideEditor(t, t.before, &l.before, true)
	} else if t.before != nil {
		if a.linkHover.view == t.before.view {
			a.linkHover.view = nil
		}
		if t.lastFocused == t.before {
			t.lastFocused = nil
		}
		t.before.view.Close()
		t.before = nil
	}
	t.after = a.diffSideEditor(t, t.after, &l.after, false)
	t.workingLayout, t.editedLayout = nil, nil
	if doc != nil {
		t.syncWorkingLayout(doc)
	}
	if parked {
		t.scrollToCurrent()
	} else if manual {
		t.after.view.GoToNavigation(line, column, false)
	}
}

// Document edits invalidate the disk positions on both sides. Keep the clean
// projection for undo and switch only once per dirty period, not per keystroke.
func (t *diffTab) syncWorkingLayout(doc *document) {
	if doc.dirty() {
		if t.editedLayout == nil {
			left := t.layout.before
			t.editedLayout = &diffLayout{split: t.layout.split, before: diffPane{labels: left.labels, notes: left.notes}}
		}
		return
	}
	t.editedLayout = nil
	if t.workingLayout == nil {
		t.workingLayout = t.layout.forDocument(doc.view.TextSnapshot().LineCount())
	}
}

func (t *diffTab) editorLayout() *diffLayout {
	if t.editedLayout != nil {
		return t.editedLayout
	}
	if t.workingLayout != nil {
		return t.workingLayout
	}
	return t.layout
}

// diffSideEditor shows pane in e, reusing an existing editor and updating its syntax in place
// when the grammar changed, or creating a new editor when e is nil.
func (a *App) diffSideEditor(t *diffTab, e *diffEditor, pane *diffPane, before bool) *diffEditor {
	// The right side of a working copy shows its document, which may hold edits the disk does not.
	var doc *document
	if !before {
		doc = a.diffDocument(t)
	}
	grammar := t.grammar
	var content editorview.Content
	if doc != nil {
		grammar = doc.grammar
		content = doc.view.CopyContent()
	} else {
		content = editorview.Prepare(pane.text)
	}
	editable := doc != nil
	left, right := a.diffSideLabels(t)
	label := right + " " + t.change.Path
	if before {
		label = left + " " + t.change.Path
	}
	if e != nil && e.view != nil {
		if e.label != label {
			e.label = label
			e.view.SetLabel(label)
		}
		e.view.ShowContent(content)
		if e.grammar != grammar {
			e.grammar = grammar
			e.view.SetSyntax(grammar)
		}
		e.view.SetReadOnly(!editable)
		e.decorated = nil
		return e
	}
	e = &diffEditor{label: label, grammar: grammar}
	cfg := editorview.Config{Label: label, Content: content, Syntax: grammar, Notify: a.invalidator.Invalidate}
	if !before {
		cfg.OnEdit = func(edit editorview.Edit) { a.diffEdited(t, edit) }
		cfg.Save = func() {
			if d := a.diffDocument(t); d != nil {
				a.saveDocument(a.project, d.id)
			}
		}
	}
	e.view = editorview.New(cfg)
	e.view.SetReadOnly(!editable)
	e.view.SetWrap(false)
	e.view.SetMinimap(false)
	a.diffEditorInput(t, e, before)
	return e
}

// diffEditorInput makes the handlers and the painter of editor e of tab t, once, when it is
// made. A press on a fold's line opens the fold; anything else is the editor's.
func (a *App) diffEditorInput(t *diffTab, e *diffEditor, before bool) {
	e.input = ui.Handlers{
		Role: gfx.RoleTerminal,
		Key: func(event gfx.KeyEvent) gfx.EventResult {
			if result := a.pluginSemanticsKey(event); result.Handled {
				return result
			}
			if t.commit != localHistoryDiffKey && a.diffFindChord(t, event) || !before && a.diffUndoChord(t, event) {
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			if result, handled := a.diffNavigationShortcut(a.project, t, e, before, event); handled {
				return result
			}
			defer a.pluginSemanticsCaretSync()
			result, _ := e.view.Key(event)
			return result
		},
		Pointer: func(event gfx.PointerEvent) gfx.EventResult {
			if a.diffFoldPressed(t, e, before, event) {
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			if event.Kind == gfx.PointerDown {
				t.lastFocused = e
			}
			if linkResult, handled := a.diffLinkPointer(event, a.project, t, e, before); handled {
				return linkResult
			} else {
				changed := a.diffFoldHover(t, e, before, event)
				result, _ := e.view.Pointer(event)
				result.Repaint = result.Repaint || changed || linkResult.Repaint
				return result
			}
		},
		Scroll: func(event gfx.ScrollEvent) gfx.EventResult {
			if d := a.diffSemanticDocument(a.project, t); d != nil {
				a.pluginSemanticsScrolled(d)
			} else {
				a.clearHoveredLink()
				a.closeSemanticDefinition()
			}
			result, _ := e.view.Scroll(event)
			return result
		},
		Text: e.view.TextInput,
	}
	e.draw = func(dc *ui.DrawContext) { a.drawDiffEditor(dc, t, e, before) }
}

// diffShortcut handles editor chords pressed while a Diff tab's side editor has the keyboard:
// find opens the tab's find bar, undo and redo on the editable side go to its document, and
// the other editor chords (copy, cut, paste, select all, save) go to the side's view.
func (a *App) diffShortcut(event gfx.KeyEvent) (gfx.EventResult, bool) {
	p := a.project
	if p == nil {
		return gfx.EventResult{}, false
	}
	for _, t := range p.diffs.list {
		for _, side := range []struct {
			editor *diffEditor
			before bool
		}{{t.before, true}, {t.after, false}} {
			if side.editor == nil || side.editor.view == nil || !side.editor.view.Owns(event.Target) {
				continue
			}
			t.lastFocused = side.editor
			if t.commit != localHistoryDiffKey && a.diffFindChord(t, event) {
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			if !side.before && a.diffUndoChord(t, event) {
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			if result, handled := a.diffNavigationShortcut(p, t, side.editor, side.before, event); handled {
				return result, true
			}
			return side.editor.view.Shortcut(event)
		}
	}
	return gfx.EventResult{}, false
}

// diffFoldPressed opens the fold whose line the primary button pressed on in editor e, and
// reports whether there was one.
func (a *App) diffFoldPressed(t *diffTab, e *diffEditor, before bool, event gfx.PointerEvent) bool {
	if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonPrimary || event.Target != e.hit || t.layout == nil || !e.view.ReadOnly() {
		return false
	}
	line, fraction, ok := e.view.LineRowAt(event.Y)
	if !ok {
		return false
	}
	fold, ok := t.layout.foldAt(line, before)
	if !ok {
		return false
	}
	switch diffFoldBand(fraction) {
	case 0:
		a.revealDiff(t, fold.at, diffReveal{above: diffRevealStep})
	case 2:
		a.revealDiff(t, fold.at, diffReveal{below: diffRevealStep})
	default:
		a.revealDiff(t, fold.at, diffReveal{all: true})
	}
	return true
}

// diffFoldBand is the band of a fold's placeholder row a pointer at fraction of the row is in: 0 the
// top third, which opens the lines above the fold, 2 the bottom third, which opens the lines below
// it, and 1 the middle, which opens all of it.
func diffFoldBand(fraction float32) int {
	switch {
	case fraction < 1.0/3:
		return 0
	case fraction >= 2.0/3:
		return 2
	}
	return 1
}

// diffFoldHover shows the band of a fold's placeholder under the pointer, and clears it when the
// pointer leaves the fold. It reports whether the hover changed. A pointer move with no button is
// delivered to the editor, as the document's link hover is.
func (a *App) diffFoldHover(t *diffTab, e *diffEditor, before bool, event gfx.PointerEvent) bool {
	if event.Kind == gfx.PointerExit || !e.view.ReadOnly() {
		return e.view.SetHoverBand(0, -1)
	}
	if event.Kind != gfx.PointerMove || event.Target != e.hit || t.layout == nil {
		return false
	}
	if line, fraction, ok := e.view.LineRowAt(event.Y); ok {
		if _, ok := t.layout.foldAt(line, before); ok {
			return e.view.SetHoverBand(line, diffFoldBand(fraction))
		}
	}
	return e.view.SetHoverBand(0, -1)
}

// followDiffScroll keeps the two sides in step: when the user scrolled one of them, the other
// is scrolled to the place that matches the middle of its view, and sideways as far, on a whole
// pixel so its text stays sharp. height is the height of the editors. A side moved after it was
// painted is painted again.
func (a *App) followDiffScroll(t *diffTab, height float32) {
	l, b, f := t.editorLayout(), t.before, t.after
	if l == nil || t.editedLayout != nil || !l.split || b == nil || f == nil {
		return
	}
	bx, by := b.view.ScrollOffset()
	ax, ay := f.view.ScrollOffset()
	lineH := max(b.view.LineHeight(), f.view.LineHeight())
	switch {
	case lineH <= 0:
	case bx != b.x || by != b.y:
		y := l.mapLine(float64((by+height/2)/lineH), true)
		f.view.SetScrollOffset(bx, float32(math.Round(y*float64(lineH)-float64(height/2))))
		a.invalidator.Invalidate()
	case ax != f.x || ay != f.y:
		y := l.mapLine(float64((ay+height/2)/lineH), false)
		b.view.SetScrollOffset(ax, float32(math.Round(y*float64(lineH)-float64(height/2))))
		a.invalidator.Invalidate()
	}
	b.x, b.y = b.view.ScrollOffset()
	f.x, f.y = f.view.ScrollOffset()
}

// blockAnchors maps the unified line each block starts at to the block.
func (t *diffTab) blockAnchors() map[int]*core.DiffBlock {
	anchors := map[int]*core.DiffBlock{}
	if t.plan == nil {
		return anchors
	}
	for i := range t.plan.Blocks {
		if n, ok := blockLine(t.plan.Blocks[i].ID); ok {
			anchors[n] = &t.plan.Blocks[i]
		}
	}
	return anchors
}

// blockLine is the unified-line index a block ID names ("line-<index>").
func blockLine(id string) (int, bool) {
	rest, ok := strings.CutPrefix(id, "line-")
	if !ok || rest == "" {
		return 0, false
	}
	n := 0
	for _, r := range rest {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// differences is how many differences the tab shows.
func (t *diffTab) differences() int {
	l := t.editorLayout()
	if l == nil {
		return 0
	}
	return len(l.fragments)
}

// step moves by differences, forward for a positive by, and scrolls the one it lands on to the
// middle of the editors. It stops at the first and the last.
func (t *diffTab) step(by int) {
	n := t.differences()
	if n == 0 {
		return
	}
	t.current = min(max(t.current+by, 0), n-1)
	t.scrollToCurrent()
}

// scrollToCurrent scrolls the difference the user stands on to the middle of the editors and
// puts their carets on it. When the sides disagree, at an end of the file, the before side wins
// and the after side follows it (see followDiffScroll).
func (t *diffTab) scrollToCurrent() {
	l := t.editorLayout()
	if l == nil || t.current < 0 || t.current >= len(l.fragments) || t.after == nil {
		return
	}
	f := l.fragments[t.current]
	// Each side puts its caret on the difference and centers it, so the caret never stays on a
	// fold's row and the two sides agree when they follow each other.
	center := func(e *diffEditor, span diffSpan) {
		e.view.GoToLine(span.start + 1)
		e.view.CenterLine(span.start + max(span.end-span.start-1, 0)/2)
	}
	center(t.after, f.after)
	if l.split && t.before != nil {
		center(t.before, f.before)
	}
}

// setMode lays the tab out side by side or unified, folded or whole, and remembers the choice
// for the next tab. The difference the user stood on stays in view.
func (a *App) setDiffMode(p *project, t *diffTab, split, whole bool) {
	p.diffs.split, p.diffs.whole = split, whole
	a.layoutDiffMode(t, split, whole)
}

// layoutDiffMode lays tab t out side by side or unified, folded or whole, without remembering
// the choice for other tabs. The difference the user stood on stays in view.
func (a *App) layoutDiffMode(t *diffTab, split, whole bool) {
	if t.whole != whole {
		t.expanded = nil
	}
	t.split, t.whole = split, whole
	a.rebuildDiff(t)
	if t.current >= 0 {
		t.scrollToCurrent()
	}
}

// revealDiff opens by more of the fold of tab t that starts at unified line at.
func (a *App) revealDiff(t *diffTab, at int, by diffReveal) {
	if t.expanded == nil {
		t.expanded = map[int]diffReveal{}
	}
	t.expanded[at] = t.expanded[at].add(by)
	a.rebuildDiff(t)
}

// fileIndex is the position of the tab's file among the files it steps through, -1 when it is
// not one of them.
func (t *diffTab) fileIndex() int {
	return slices.IndexFunc(t.files, func(c core.GitChange) bool { return c.Path == t.change.Path })
}

// A Commit diff keeps its tree order, but cleaned files leave its navigation list.
// Keep a cleaned current file as the cursor until the user steps away from it.
func (p *project) refreshCommitDiffFiles() {
	var fresh map[string]core.GitChange
	for _, t := range p.diffs.list {
		if t.treeOrder == nil {
			continue
		}
		if fresh == nil {
			fresh = make(map[string]core.GitChange, len(p.git.status.Changes))
			for _, change := range p.git.status.Changes {
				fresh[change.Path] = change
			}
		}
		files := t.files[:0]
		for _, path := range t.treeOrder {
			if change, ok := fresh[path]; ok {
				files = append(files, change)
			} else if path == t.change.Path {
				files = append(files, t.change)
			}
		}
		if len(files) < len(t.files) {
			clear(t.files[len(files):])
		}
		t.files = files
	}
}

// stepFile shows the previous or the next of the files the tab steps through, for a negative or
// a positive by. A change of the working tree is looked up again in the checkout's changes, so
// the tab reads it as it is now.
func (a *App) stepFile(p *project, t *diffTab, by int) {
	i := t.fileIndex()
	if i < 0 || t.busy {
		return
	}
	next := i + by
	if next < 0 || next >= len(t.files) {
		return
	}
	change := t.files[next]
	previousPath := ""
	if t.fileMenu != nil {
		if !t.fileMenu.current(p, t.root) {
			return
		}
		fresh := t.fileMenu.files(p, t.root)
		t.files = fresh
		i := slices.IndexFunc(fresh, func(c core.GitChange) bool { return c.Path == change.Path })
		if i < 0 {
			return
		}
		change = fresh[i]
	} else if t.treeOrder != nil {
		if _, changed := p.git.changeAt(t.change.Path); p.git.err == nil && !changed {
			t.files = slices.Delete(t.files, i, i+1)
		}
	} else if t.commit == "" {
		fresh := a.changeSiblings(p, t.root)
		if i := slices.IndexFunc(fresh, func(c core.GitChange) bool { return c.Path == change.Path }); i >= 0 {
			change = fresh[i]
			t.files = fresh
		}
	}
	if change.Path != t.change.Path || t.fileMenu != nil || t.fileMenuDocument.id != 0 || t.aliasDocument.id != 0 {
		previousPath = t.documentPath(p)
	}
	if t.fileMenu != nil || t.fileMenuDocument.id != 0 || t.aliasDocument.id != 0 {
		t.bindFileMenuDocument(p, change.Path)
		if t.fileMenuDocument.id != 0 {
			t.aliasDocument = fileMenuDocumentRef{}
		}
	}
	if change.Path != t.change.Path {
		a.clearDiffLinkHover(t)
	}
	t.show(change)
	if previousPath != "" && previousPath != t.documentPath(p) {
		a.releaseIdleTablessDocument(p, previousPath)
	}
	a.performed("git.diff.stepFile", surfaceButton)
	a.loadDiff(p, t)
}

// openDiffFile opens the tab's file of the working tree in the editor.
func (a *App) openDiffFile(p *project, t *diffTab) {
	e, before := t.activeSide()
	// A pure insertion has no left row. scrollToCurrent parks the left
	// caret on adjacent context (the last line at EOF). Use the right
	// caret only while both are still where the step put them.
	if before && t.atInsertionBoundary() {
		e, before = t.after, false
	}
	line, column := a.diffCursorSourceLocation(t, e, before)
	a.openDiffWorkingFile(p, t, line, column, false)
}

func (t *diffTab) atInsertionBoundary() bool {
	if t.before == nil || !t.atCurrentStep() {
		return false
	}
	f := t.editorLayout().fragments[t.current]
	return f.before.empty() && !f.after.empty()
}

// atCurrentStep checks the caret positions set by scrollToCurrent, including
// the last real line when an empty side ends just past the file.
func (t *diffTab) atCurrentStep() bool {
	if t.current < 0 || t.current >= t.differences() {
		return false
	}
	l := t.editorLayout()
	f := l.fragments[t.current]
	parked := func(e *diffEditor, span diffSpan, lines int) bool {
		if e == nil {
			return false
		}
		line, column := e.view.Caret()
		start, end := e.view.Selection()
		return start == end && line == min(span.start, lines-1) && column == 0
	}
	return parked(t.after, f.after, l.after.lineCount()) &&
		(!l.split || parked(t.before, f.before, l.before.lineCount()))
}

func (a *App) openDiffWorkingFile(p *project, t *diffTab, line, column int, explicitJump bool) {
	if t.fileMenu != nil && !t.fileMenu.current(p, t.root) {
		return
	}
	if t.saved != nil && t.saved.title != "" {
		// Explicit jumps in saved comparisons use their own targets and offsets.
		_, before := t.activeSide()
		if path := t.saved.jumpTarget(before); path != "" {
			a.openFile(p, path)
		}
		return
	}
	// Open File preserves an existing editor's caret, including an editor found by the
	// asynchronous alias lookup. Jump to Source always goes to the requested position.
	openExisting := func(path string) bool {
		doc := p.docs.byPath(path)
		if doc == nil || doc.tabless && !doc.dirty() {
			return false
		}
		if explicitJump {
			a.openFileAtPosition(p, path, line, column)
		} else {
			a.openFile(p, path)
		}
		return true
	}
	path := t.documentPath(p)
	if openExisting(path) {
		return
	}
	candidates := t.aliasDocumentCandidates(p)
	session, trusted := p.gitSession()
	resolver, hasResolver := a.kernel.(diffAliasResolver)
	owner := core.SnapshotRemoteWorkspace(p.ctx)
	if !trusted || !hasResolver || len(candidates) == 0 || logRemoteSession(owner) != session {
		a.openFileAtPosition(p, path, line, column)
		return
	}
	t.openFileGen++
	openGen := t.openFileGen
	changePath, root, workspaceRoot, remote := t.change.Path, t.root, p.root, p.remote != nil
	gitPath := filepath.Join(root, filepath.FromSlash(changePath))
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		aliasCtx := core.WithRemoteWorkspace(ctx, core.RemoteWorkspaceOf(owner))
		matched, found, _ := a.resolveDiffAliasDocument(aliasCtx, resolver, workspaceRoot, gitPath, candidates, remote)
		return func(a *App) {
			if p.diffs.find(t.id) != t || t.openFileGen != openGen || t.change.Path != changePath || t.root != root {
				return
			}
			if t.fileMenu != nil && !t.fileMenu.current(p, t.root) {
				return
			}
			if found {
				if a.applyDiffAliasDocument(p, t, matched, session) && diffWritable(t) {
					a.presentDiff(t)
				}
			}
			if resolved := t.documentPath(p); !openExisting(resolved) {
				a.openFileAtPosition(p, resolved, line, column)
			}
		}
	})
}

// toggleDiffBlock stages the block, or unstages it when it is staged.
func (a *App) toggleDiffBlock(p *project, t *diffTab, block core.DiffBlock) {
	action := core.DiffBlockInclude
	if block.Checked {
		action = core.DiffBlockExclude
	}
	a.writeDiffBlock(p, t, block.ID, action)
}

// writeDiffBlock applies one action to a block of the plan the tab shows, then reads again the
// tabs of the checkout. A plan that went stale is read again too, so the user reviews the file
// as it is now.
func (a *App) writeDiffBlock(p *project, t *diffTab, id string, action core.DiffBlockAction) {
	kernel, ok := a.reviewKernel()
	if !ok || t.busy || t.plan == nil || t.hideRollback && action == core.DiffBlockRollback ||
		t.fileMenu != nil && !t.fileMenu.current(p, t.root) {
		return
	}
	t.busy, t.confirm, t.note = true, "", ""
	plan, target, root := *t.plan, t.target(), t.root
	a.performed("git.diff.block."+string(action), surfaceButton)
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		err := kernel.ApplyDiffBlock(ctx, plan, target, id, action)
		return func(a *App) {
			a.checkoutWritten(p, root)
			if p.diffs.find(t.id) != t {
				return
			}
			t.busy = false
			if err != nil {
				a.diffBlockRefused(t, err)
			}
			a.reloadDiffs(p, root)
		}
	})
}

// diffBlockRefused tells the user in the tab why Core refused a block write and logs it.
func (a *App) diffBlockRefused(t *diffTab, err error) {
	switch text := err.Error() + " " + reviewReason(err); {
	case strings.Contains(text, "GIT_DIFF_BLOCK_STALE"), strings.Contains(text, "GIT_DIFF_BLOCK_UNAVAILABLE"):
		t.note = i18n.Shared(a.language(), "git.diff.hunkStale")
	case strings.Contains(text, "GIT_HUNK_ROLLBACK_UNSAFE"):
		t.note = i18n.Shared(a.language(), "git.diff.rollbackUnsafe")
	default:
		t.note = i18n.Shared(a.language(), "git.diff.stageFailed")
	}
	a.operationFailed("git_diff_block", err)
}
