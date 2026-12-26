package workbench

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file keeps the editor's Git change markers: the changes of an open file against the Git
// index, drawn in the gutter. Core computes the diff (git.diff); this file only groups its
// lines into changes, places the markers and forwards the staging of one change to Core
// (git.stageGutterChange). The markers are read in the background when a file is saved, when
// the Git status is read again, and when the file opens; they are never read per keystroke.

// gitGutterKernel is what the markers ask of the kernel.
type gitGutterKernel interface {
	GitDiff(ctx context.Context, request core.GitDiffRequest) ([]core.GitDiffFile, error)
	StageGutterChange(ctx context.Context, root, path string, change core.GutterChange) error
}

// gitGutterState is one open file's markers and the one whose popover is open.
type gitGutterState struct {
	// gen counts the reads; an answer for an older read is dropped.
	gen      int
	stale    bool
	cancel   context.CancelFunc
	provider *vcsGutterOwner
	hunks    []gitHunk
	// peek is the marker a click chose, and peekOpen says its popover is open.
	peek            *gitHunk
	peekOpen        bool
	peekLine        int
	peekAnchorTop   float32
	peekAnchorValid bool
	justDismissed   *gitHunk
}

func (g *gitGutterState) cancelPending() {
	g.gen++
	if g.cancel != nil {
		g.cancel()
		g.cancel = nil
	}
}

func (g *gitGutterState) closePeek() {
	g.peekOpen = false
	g.peek = nil
	g.peekAnchorValid = false
	g.justDismissed = nil
}

func (g *gitGutterState) syncPeek(hunks []gitHunk) {
	if !g.peekOpen || g.peek == nil {
		return
	}
	for _, h := range hunks {
		if sameGitHunk(*g.peek, h) {
			return
		}
	}
	g.closePeek()
}

// gitHunk is one change of a file: the change Core's gutter stage takes, and its kind.
type gitHunk struct {
	kind   editorview.GutterKind
	change core.GutterChange
}

// hunksOf groups the lines of a file's diff into changes. Consecutive removed and added lines
// form one change: added only is an addition, removed only a deletion that sits above the next
// line, and both a modification. Spans are one-based and end-exclusive, as the stage takes them.
func hunksOf(file core.GitDiffFile) []gitHunk {
	var hunks []gitHunk
	lastOld, lastNew := 0, 0
	var removed, added []string
	oldStart, newStart := 0, 0
	flush := func() {
		if len(removed) == 0 && len(added) == 0 {
			return
		}
		change := core.GutterChange{OriginalLines: removed, ModifiedLines: added}
		if len(removed) > 0 {
			change.OriginalStart, change.OriginalEnd = oldStart, oldStart+len(removed)
		} else {
			change.OriginalStart, change.OriginalEnd = lastOld+1, lastOld+1
		}
		if len(added) > 0 {
			change.ModifiedStart, change.ModifiedEnd = newStart, newStart+len(added)
		} else {
			change.ModifiedStart, change.ModifiedEnd = lastNew+1, lastNew+1
		}
		kind := editorview.GutterModified
		switch {
		case len(removed) == 0:
			kind = editorview.GutterAdded
		case len(added) == 0:
			kind = editorview.GutterDeleted
		}
		hunks = append(hunks, gitHunk{kind: kind, change: change})
		removed, added = nil, nil
	}
	for _, line := range file.Lines {
		switch line.LineType {
		case "removed":
			if line.OldLine == nil {
				continue
			}
			if len(removed) == 0 {
				oldStart = *line.OldLine
			}
			removed = append(removed, line.Content)
			lastOld = *line.OldLine
		case "added":
			if line.NewLine == nil {
				continue
			}
			if len(added) == 0 {
				newStart = *line.NewLine
			}
			added = append(added, line.Content)
			lastNew = *line.NewLine
		default:
			flush()
			if line.OldLine != nil {
				lastOld = *line.OldLine
			}
			if line.NewLine != nil {
				lastNew = *line.NewLine
			}
		}
	}
	flush()
	return hunks
}

// decoration is the gutter mark of a change, with the zero-based lines the editor takes.
func (h gitHunk) decoration() editorview.GutterDecoration {
	if h.kind == editorview.GutterDeleted {
		return editorview.GutterDecoration{Kind: h.kind, StartLine: h.change.ModifiedStart - 1}
	}
	return editorview.GutterDecoration{Kind: h.kind, StartLine: h.change.ModifiedStart - 1, EndLine: h.change.ModifiedEnd - 2}
}

// covers reports whether the marker of h covers the zero-based line: a deletion mark covers its
// own line.
func (h gitHunk) covers(line int) bool {
	d := h.decoration()
	return line >= d.StartLine && (line <= d.EndLine || h.kind == editorview.GutterDeleted && line == d.StartLine)
}

// gitHunkAt is the change a click on a marker line chose: the marker of kind that covers the line.
func gitHunkAt(hunks []gitHunk, line int, kind editorview.GutterKind) (gitHunk, bool) {
	for _, h := range hunks {
		if h.kind == kind && h.covers(line) {
			return h, true
		}
	}
	return gitHunk{}, false
}

// gitHunkAtLine is the change whose marker, of any kind, covers the zero-based line: the change a
// menu opened on that line acts on.
func gitHunkAtLine(hunks []gitHunk, line int) (gitHunk, bool) {
	for _, h := range hunks {
		if h.covers(line) {
			return h, true
		}
	}
	return gitHunk{}, false
}

// gitRelativePath is the path of file below the repository root, with "/" separators, or false
// when the file is outside it.
func gitRelativePath(root, file string) (string, bool) {
	if root == "" || file == "" {
		return "", false
	}
	rel, err := filepath.Rel(root, file)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func gitRelativePathThroughAliases(root, canonicalRepo, fromRoot, toRoot, file string) (string, bool) {
	if sub, ok := gitRelativePath(fromRoot, file); ok {
		mapped := filepath.Join(toRoot, filepath.FromSlash(sub))
		if rel, ok := gitRelativePath(root, mapped); ok {
			return rel, true
		}
		if canonicalRepo != "" && canonicalRepo != root {
			return gitRelativePath(canonicalRepo, mapped)
		}
		return "", false
	}
	if filepath.Clean(file) == filepath.Clean(fromRoot) {
		if rel, ok := gitRelativePath(root, toRoot); ok {
			return rel, true
		}
		if canonicalRepo != "" && canonicalRepo != root {
			return gitRelativePath(canonicalRepo, toRoot)
		}
	}
	return "", false
}

// gitRelativePath maps file into p's Git repository using the repository root and any cached
// project/repository symlink aliases (without touching the filesystem).
func (p *project) gitRelativePath(file string) (string, bool) {
	if p == nil || file == "" {
		return "", false
	}
	root := p.git.repositoryRoot(p.root)
	if rel, ok := gitRelativePath(root, file); ok {
		return rel, true
	}
	aliases := p.git.aliases
	canonicalRepo := ""
	if aliases.repoRoot == p.git.status.RepositoryRoot {
		canonicalRepo = aliases.canonicalRepo
	}
	if canonicalRepo != "" && canonicalRepo != root {
		if rel, ok := gitRelativePath(canonicalRepo, file); ok {
			return rel, true
		}
	}
	if aliases.projectRoot == p.root && aliases.canonicalProject != "" && aliases.canonicalProject != p.root {
		if rel, ok := gitRelativePathThroughAliases(root, canonicalRepo, p.root, aliases.canonicalProject, file); ok {
			return rel, true
		}
		if rel, ok := gitRelativePathThroughAliases(root, canonicalRepo, aliases.canonicalProject, p.root, file); ok {
			return rel, true
		}
	}
	return "", false
}

// isRepositoryRootPath reports whether file names the project's Git repository root directly or
// through its cached symlink alias.
func (p *project) isRepositoryRootPath(file string) bool {
	if p == nil || file == "" {
		return false
	}
	cleanFile := filepath.Clean(file)
	repo := filepath.Clean(p.git.repositoryRoot(p.root))
	if cleanFile == repo {
		return true
	}
	aliases := p.git.aliases
	canonicalRepo := ""
	if aliases.repoRoot == p.git.status.RepositoryRoot {
		canonicalRepo = aliases.canonicalRepo
	}
	if canonicalRepo != "" && cleanFile == filepath.Clean(canonicalRepo) {
		return true
	}
	if aliases.projectRoot == p.root && aliases.canonicalProject != "" && cleanFile == filepath.Clean(p.root) {
		cleanCanonical := filepath.Clean(aliases.canonicalProject)
		return cleanCanonical == repo || (canonicalRepo != "" && cleanCanonical == filepath.Clean(canonicalRepo))
	}
	return false
}

// changeAt is the status change of one repository-relative path.
func (g gitState) changeAt(path string) (core.GitChange, bool) {
	return gitChangeAt(g.status.Changes, path)
}

func gitChangeAt(changes []core.GitChange, path string) (core.GitChange, bool) {
	for _, change := range changes {
		if change.Path == path {
			return change, true
		}
	}
	return core.GitChange{}, false
}

// gitGutterEnabled reports whether the markers show; the setting is stored as its negative.
func (a *App) gitGutterEnabled() bool { return !a.settings.HideGitGutter }

// isDocumentVisible reports whether d is currently the active tab of its editor group (or is
// not assigned to any group, such as a tabless or test-only document).
func (p *project) isDocumentVisible(d *document) bool {
	if p == nil || d == nil {
		return false
	}
	member := documentMember(d.id)
	if g := p.terms.bench.GroupOf(member); g != nil {
		return g.Selected == member
	}
	return true
}

// refreshGitGutter reads the markers of one open file in the background. The old markers stay
// until the answer arrives; a failed read keeps them too. Calls from save/open/tab-switch bypass
// the cached-status shortcut because a freshly saved file can predate the next GitStatus refresh.
func (a *App) refreshGitGutter(p *project, d *document) {
	a.refreshGitGutterWithStatusShortcut(p, d, false)
}

func (a *App) clearDocumentGutter(d *document) {
	if d == nil {
		return
	}
	d.gutter.cancelPending()
	d.gutter.stale = false
	d.gutter.provider = nil
	hadState := len(d.gutter.hunks) > 0 || d.gutter.peekOpen || d.gutter.peek != nil || d.gutter.justDismissed != nil
	d.gutter.hunks = nil
	d.gutter.closePeek()
	d.view.SetGutterDecorations(nil)
	if hadState {
		a.invalidator.Invalidate()
	}
}

func (a *App) applyDocumentGutterHunks(d *document, provider *vcsGutterOwner, hunks []gitHunk) {
	d.gutter.provider = provider
	d.gutter.hunks = hunks
	d.gutter.syncPeek(hunks)
	decorations := make([]editorview.GutterDecoration, 0, len(hunks))
	for _, h := range hunks {
		decorations = append(decorations, h.decoration())
	}
	d.view.SetGutterDecorations(decorations)
	a.invalidator.Invalidate()
}

func (a *App) refreshGitGutterWithStatusShortcut(p *project, d *document, trustCachedStatus bool) {
	if p == nil || d == nil || d.virtual || d.large || p.docs.find(d.id) != d {
		return
	}
	d.gutter.stale = false
	if !a.gitGutterEnabled() {
		a.clearDocumentGutter(d)
		return
	}
	if p.remote == nil && !p.safeMode() {
		if p.vcs.detecting {
			// Defer while root detection is in flight so an enclosing Git repo cannot briefly
			// claim a nested plugin VCS file or an unmapped ambiguous directory.
			d.gutter.cancelPending()
			d.gutter.stale = true
			return
		}
		if p.vcs.detected && p.vcs.hasNonGitScope() {
			a.refreshVcsRoutedGutter(p, d, trustCachedStatus)
			return
		}
	}
	a.refreshGitRepositoryGutter(p, d, trustCachedStatus)
}

func (a *App) refreshGitRepositoryGutter(p *project, d *document, trustCachedStatus bool) {
	d.gutter.cancelPending()
	kernel, ok := a.kernel.(gitGutterKernel)
	if !ok || !p.git.isRepository() {
		if d.gutter.provider != nil || p.git.loaded {
			a.clearDocumentGutter(d)
		}
		return
	}
	root := p.git.repositoryRoot(p.root)
	rel, ok := p.gitRelativePath(d.path)
	if !ok {
		if d.gutter.provider != nil || p.git.loaded {
			a.clearDocumentGutter(d)
		}
		return
	}
	// A file Git does not track yet, or one added to the index, has no earlier version in
	// the index to compare with: it is compared with HEAD so its lines show as added.
	request := core.GitDiffRequest{Root: root, Path: rel}
	if change, found := p.git.changeAt(rel); found {
		request.Untracked = change.Untracked || change.Status == "??"
		if !request.Untracked && strings.HasPrefix(change.Status, "A") {
			request.Reference = "HEAD"
		}
	} else if trustCachedStatus && !d.dirty() {
		// When triggered directly from a freshly published GitStatus, clean files absent
		// from GitStatus have no working-tree or index diff; clear any stale markers without
		// spawning a GitDiff subprocess.
		a.clearDocumentGutter(d)
		return
	}
	d.gutter.gen++
	gen := d.gutter.gen
	d.gutter.cancel = a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		// The markers follow every edit and status, too often for the console.
		files, err := kernel.GitDiff(core.AutomaticRefresh(ctx), request)
		var hunks []gitHunk
		if err == nil && len(files) > 0 {
			hunks = hunksOf(files[0])
		}
		return func(a *App) {
			if d.gutter.gen != gen || p.docs.find(d.id) != d || !a.gitGutterEnabled() ||
				p.safeMode() || (p.remote == nil && p.vcs.detecting) {
				return
			}
			d.gutter.cancel = nil
			if err != nil {
				// log-exempt: 用户取消：新的边栏刷新、关闭文档或工作副本检测取消了 Git 行差异读取。
				if errors.Is(err, context.Canceled) {
					return
				}
				a.backgroundFailed("git_gutter", err)
				return
			}
			a.applyDocumentGutterHunks(d, nil, hunks)
		}
	})
}

// refreshGitGutters refreshes visible open files immediately and marks background tabs stale
// so they refresh lazily when selected instead of launching a diff storm on every status read.
func (a *App) refreshGitGutters(p *project) {
	if !a.gitGutterEnabled() {
		for _, d := range p.docs.list {
			a.refreshGitGutter(p, d)
		}
		return
	}
	for _, d := range p.docs.list {
		if p.isDocumentVisible(d) {
			a.refreshGitGutterWithStatusShortcut(p, d, true)
		} else {
			d.gutter.stale = true
		}
	}
}

// setHideGitGutter stores the Version Control switch and applies it to the open files at once.
func (a *App) setHideGitGutter(hide bool) {
	if a.settings.HideGitGutter == hide {
		return
	}
	a.settings.HideGitGutter = hide
	a.saveSettings()
	if p := a.project; p != nil {
		a.refreshGitGutters(p)
	}
}

func sameGitHunk(a, b gitHunk) bool {
	return a.kind == b.kind &&
		a.change.ModifiedStart == b.change.ModifiedStart &&
		a.change.ModifiedEnd == b.change.ModifiedEnd &&
		a.change.OriginalStart == b.change.OriginalStart &&
		a.change.OriginalEnd == b.change.OriginalEnd
}

func (a *App) closeOtherGitGutterPeeks(p *project, keep *document) {
	if p == nil {
		return
	}
	for _, doc := range p.docs.list {
		if doc != keep && doc.gutter.peekOpen {
			doc.gutter.peekOpen = false
			doc.gutter.peek = nil
			doc.gutter.peekAnchorValid = false
			doc.gutter.justDismissed = nil
		}
	}
}

func (a *App) clearGitGutterDismissed() {
	if a.project == nil {
		return
	}
	for _, doc := range a.project.docs.list {
		doc.gutter.justDismissed = nil
	}
}

func (a *App) openGitGutterPeek(p *project, d *document, h gitHunk, line int) {
	a.closeOtherGitGutterPeeks(p, d)
	d.gutter.peek = &h
	d.gutter.peekLine = line
	d.gutter.peekOpen = true
	d.gutter.peekAnchorValid = false
	d.gutter.justDismissed = nil
	a.invalidator.Invalidate()
}

// gitGutterClicked opens the popover of the marker a click chose, switches directly when a
// different marker was clicked while one was already open, or closes it when the active marker
// is clicked again. The popover is declared in the overlay layer anchored to the changed line.
func (a *App) gitGutterClicked(d *document, click editorview.GutterClick) {
	dismissed := d.gutter.justDismissed
	d.gutter.justDismissed = nil
	h, ok := gitHunkAt(d.gutter.hunks, click.Line, click.Kind)
	if !ok {
		return
	}
	if dismissed != nil && sameGitHunk(*dismissed, h) {
		return
	}
	if d.gutter.peekOpen && d.gutter.peek != nil && sameGitHunk(*d.gutter.peek, h) {
		d.gutter.peekOpen = false
		d.gutter.peek = nil
		d.gutter.peekAnchorValid = false
		a.invalidator.Invalidate()
		return
	}
	a.openGitGutterPeek(a.project, d, h, click.Line)
}

// stageGitGutter stages exactly one change, read from the saved file. Core refuses the change
// when the index or the file moved since the markers were read; the markers are read again
// after the status is.
func (a *App) stageGitGutter(p *project, d *document, h gitHunk) {
	kernel, ok := a.kernel.(gitGutterKernel)
	if !ok || d.dirty() || d.virtual {
		return
	}
	root := p.git.repositoryRoot(p.root)
	rel, ok := p.gitRelativePath(d.path)
	if !ok {
		return
	}
	d.gutter.peekOpen, d.gutter.peek = false, nil
	d.gutter.peekAnchorValid, d.gutter.justDismissed = false, nil
	a.performed("git.gutter.stage", surfaceButton)
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		err := kernel.StageGutterChange(ctx, root, rel, h.change)
		return func(a *App) {
			a.reloadGit(p)
			if err != nil {
				a.reviewFailed(p, "git_gutter_stage", err)
			}
		}
	})
}

// revertGitGutter opens the Diff of the file, where its blocks are rolled back under the
// existing confirmation. The marker does not roll back on its own: a rollback discards work.
// surface is where the user asked.
func (a *App) revertGitGutter(p *project, d *document, surface actionSurface) {
	rel, ok := p.gitRelativePath(d.path)
	if !ok {
		return
	}
	d.gutter.peekOpen, d.gutter.peek = false, nil
	d.gutter.peekAnchorValid, d.gutter.justDismissed = false, nil
	a.openDiff(p, core.GitChange{Path: rel, Status: "M", Worktree: true}, surface)
}

func gitGutterAnchorSpan(d *document, h gitHunk) (top, bottom float32, ok bool) {
	if d == nil || d.lastArea.Width <= 0 || d.lastArea.Height <= 0 {
		return 0, 0, false
	}
	lineH := d.view.LineHeight()
	if lineH <= 0 {
		return 0, 0, false
	}
	dec := h.decoration()
	if h.kind == editorview.GutterDeleted {
		top = d.view.LineTop(dec.StartLine)
		return top, top + 2, true
	}
	top = d.view.LineTop(dec.StartLine)
	bottom = d.view.LineTop(dec.EndLine + 1)
	if bottom <= top {
		bottom = top + lineH
	}
	// Very tall hunks should anchor to the clicked line instead of forcing the popover off-screen.
	if bottom-top > d.lastArea.Height*0.5 && d.gutter.peekLine >= dec.StartLine && d.gutter.peekLine <= dec.EndLine {
		top = d.view.LineTop(d.gutter.peekLine)
		bottom = max(d.view.LineTop(d.gutter.peekLine+1), top+lineH)
	}
	return top, bottom, true
}

func (d *document) gutterPeekAnchorTop() (float32, bool) {
	if d == nil || !d.gutter.peekOpen || d.gutter.peek == nil {
		return 0, false
	}
	top, _, ok := gitGutterAnchorSpan(d, *d.gutter.peek)
	return top, ok
}

func gitGutterPeekAnchor(d *document, h gitHunk) (anchor gfx.Rect, rawTop float32, ok bool) {
	top, bottom, ok := gitGutterAnchorSpan(d, h)
	if !ok {
		return gfx.Rect{}, 0, false
	}
	rawTop = top
	area := d.lastArea
	top = min(max(top, area.Y), area.Bottom()-1)
	bottom = min(max(bottom, top+1), area.Bottom())
	anchorX := area.X
	if tl := d.view.TextLeft(); tl > area.X {
		anchorX = max(area.X, tl-9)
	}
	return gfx.Rect{
		X:      anchorX,
		Y:      top,
		Width:  max(area.Right()-anchorX, 1),
		Height: bottom - top,
	}, rawTop, true
}

func expandGutterTabs(line string, tabSize int) string {
	if !strings.ContainsRune(line, '\t') {
		return line
	}
	if tabSize <= 0 {
		tabSize = 4
	}
	var b strings.Builder
	b.Grow(len(line) + tabSize)
	col := 0
	for _, r := range line {
		if r == '\t' {
			spaces := tabSize - (col % tabSize)
			for range spaces {
				b.WriteByte(' ')
			}
			col += spaces
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// gitGutterPeekOverlay declares the popover of a clicked or stepped change marker in the
// workbench overlay layer, anchored directly below (or flipped above) the changed lines and
// aligned with the editor's code column.
func (a *App) gitGutterPeekOverlay(p *project) {
	if p == nil {
		return
	}
	var d *document
	for _, doc := range p.docs.list {
		if doc.gutter.peekOpen && doc.gutter.peek != nil {
			d = doc
			break
		}
	}
	if d == nil {
		return
	}
	if p.selectedDocument(d.group) != d {
		d.gutter.peekOpen = false
		d.gutter.peek = nil
		d.gutter.peekAnchorValid = false
		d.gutter.justDismissed = nil
		return
	}
	h := *d.gutter.peek
	anchorRect, rawTop, ok := gitGutterPeekAnchor(d, h)
	if !ok {
		return
	}
	d.gutter.peekAnchorTop = rawTop
	d.gutter.peekAnchorValid = true

	lang := a.language()
	editorFont := a.editorFont()
	codeFontSize := max(editorFont.Size, 12)
	codeStyle := gfx.TextStyle{Size: codeFontSize, Mono: true, MonoFace: editorFont.Face}
	tabSize, _ := d.view.IndentSettings()
	const maxLines = 40
	displayCount := min(len(h.change.OriginalLines), maxLines)
	displayLines := make([]string, displayCount)
	var maxLineWidth float32
	for i := range displayCount {
		line := expandGutterTabs(h.change.OriginalLines[i], tabSize)
		displayLines[i] = line
		maxLineWidth = max(maxLineWidth, ui.Canvas().TextWidthStyle(line, codeStyle))
	}
	if len(displayLines) == 0 {
		maxLineWidth = ui.Canvas().TextWidth(i18n.Shared(lang, "desktop.git.gutter.noEarlier"), 12)
	}

	isProvider := d.gutter.provider != nil
	stageLabel := i18n.Shared(lang, "desktop.git.gutter.stage")
	toolbarWidth := float32(3*shellHideSize + 2*4 + 8)
	if !isProvider {
		toolbarWidth += 4 + ui.Canvas().TextWidth(stageLabel, a.theme.Metrics.FontSizeS) + 28
	}
	minWidth := max(float32(260), toolbarWidth)
	availRight := ui.PageBounds().Right() - anchorRect.X - 8
	maxWidth := min(max(availRight, minWidth), ui.PageBounds().Width-16)
	maxWidth = min(maxWidth, 760)
	width := min(max(float32(math.Ceil(float64(maxLineWidth)))+26, minWidth), maxWidth)

	var anchor ui.Box
	ui.Part("gutter-peek-anchor")
	ui.Stack().Fill().Children(func() {
		anchor = ui.Row().Absolute().Left(anchorRect.X).Top(anchorRect.Y).Width(width).Height(anchorRect.Height)
	})

	spec := ui.PopoverSpec{
		Side:             components.PopoverBottom,
		Align:            ui.Start,
		Offset:           2,
		Width:            width,
		Padding:          2,
		Instant:          true,
		KeepOpenOnAnchor: true,
	}
	ui.Key("gutterpeek")
	ui.Popover(anchor, &d.gutter.peekOpen, spec, func() {
		ui.Column().FillWidth().Gap(0).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(4).PadX(4).PadY(3).Children(func() {
				ui.Key("previous")
				if a.gitIconButton(i18n.Shared(lang, "desktop.git.gutter.previous"), icons.ArrowUp, false, len(d.gutter.hunks) <= 1) {
					ui.After(func() { a.gitGutterStep(d, -1) })
				}
				ui.Key("next")
				if a.gitIconButton(i18n.Shared(lang, "desktop.git.gutter.next"), icons.ArrowDown, false, len(d.gutter.hunks) <= 1) {
					ui.After(func() { a.gitGutterStep(d, 1) })
				}
				if isProvider {
					ui.Key("diff")
					if a.gitIconButton(i18n.Shared(lang, "desktop.files.showDiff"), a.actionIcon(actionicons.Diff), false, false) {
						ui.After(func() { a.openVcsGutterDiff(p, d, h, surfaceButton) })
					}
				} else {
					ui.Key("revert")
					if a.gitIconButton(i18n.Shared(lang, "desktop.git.gutter.revert"), a.actionIcon(actionicons.Revert), false, false) {
						ui.After(func() { a.revertGitGutter(p, d, surfaceButton) })
					}
					ui.Key("stage")
					stageBtn := ui.Button(stageLabel).Small().Outline().Disabled(d.dirty())
					if d.dirty() {
						stageBtn = stageBtn.Tooltip(i18n.Shared(lang, "desktop.git.gutter.saveFirst"))
					}
					if stageBtn.Clicked() {
						ui.After(func() { a.stageGitGutter(p, d, h) })
					}
				}
			})
			ui.Divider()
			renderLines := func() {
				if len(displayLines) == 0 {
					ui.Text(i18n.Shared(lang, "desktop.git.gutter.noEarlier")).FontSize(12).Color(a.colors.Subtle)
					return
				}
				for _, line := range displayLines {
					ui.Text(line).MonoFace(editorFont.Face).FontSize(codeFontSize).Color(a.colors.Text).Ellipsis()
				}
			}
			ui.Column().FillWidth().PadX(6).PadY(6).Gap(2).Background(a.colors.Ground).Radius(a.theme.Metrics.RadiusItem()).Children(func() {
				if len(displayLines) > 10 {
					ui.Scroll().Scrollbars().FillWidth().MaxHeight(240).Children(func() {
						ui.Column().FillWidth().Gap(2).Children(renderLines)
					})
				} else {
					renderLines()
				}
			})
		})
	})
	if !d.gutter.peekOpen {
		dismissed := h
		d.gutter.justDismissed = &dismissed
		d.gutter.peek = nil
		d.gutter.peekAnchorValid = false
	}
}

// gitGutterStep moves to the next (by > 0) or the previous (by < 0) change marker of d in marker
// order, wrapping around the file. The change's first line is selected and its peek opens.
func (a *App) gitGutterStep(d *document, by int) {
	hunks := d.gutter.hunks
	if len(hunks) == 0 {
		return
	}
	caret, _ := d.view.CaretUTF16()
	i := -1
	if by > 0 {
		for k, h := range hunks {
			if h.decoration().StartLine > caret {
				i = k
				break
			}
		}
		if i < 0 {
			i = 0
		}
	} else {
		for k := len(hunks) - 1; k >= 0; k-- {
			if hunks[k].decoration().StartLine < caret {
				i = k
				break
			}
		}
		if i < 0 {
			i = len(hunks) - 1
		}
	}
	h := hunks[i]
	d.view.GoToLine(h.decoration().StartLine + 1)
	a.openGitGutterPeek(a.project, d, h, h.decoration().StartLine)
}
