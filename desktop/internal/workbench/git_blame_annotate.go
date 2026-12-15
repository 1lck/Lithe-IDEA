package workbench

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// This file keeps the editor's IntelliJ-style "Annotate with Git Blame" gutter column:
// consecutive lines from the same commit are grouped into age-tinted blocks showing the
// modification date and author beside the line numbers. Hovering a block previews the commit
// details in a floating card; clicking a block jumps straight to that commit in Git Log.
// Blame is read in the background only when the user enables annotations, saves the file,
// or when repository history moves—never per keystroke.

const (
	// blameAnnotateMaxAuthorRunes bounds the pre-formatted author label in the annotation gutter.
	blameAnnotateMaxAuthorRunes = 16
	// blameAnnotateAgeBuckets matches editorview's heatmap bucket count.
	blameAnnotateAgeBuckets = 8
)

// blameAnnotateBlock is one contiguous commit (or uncommitted) block in the annotation gutter.
type blameAnnotateBlock struct {
	startLine   int // zero-based inclusive
	endLine     int // zero-based inclusive
	hash        string
	displayRev  string
	authorName  string
	authorTime  int64
	dateText    string
	message     string
	uncommitted bool
	ageBucket   uint8
}

// blameAnnotateState is one open document's annotation gutter state.
type blameAnnotateState struct {
	active         bool
	loading        bool
	stale          bool
	gen            int
	blocks         []blameAnnotateBlock
	lang           i18n.Language
	providerVcs    string
	providerName   string
	providerItemID string
	providerRootID string
	providerRel    string

	hoverOpen   bool
	hoverLine   int
	hoverBlock  int
	hoverAnchor gfx.Rect
}

// buildBlameAnnotateBlocks groups sorted blame lines into contiguous same-commit blocks and
// assigns each committed block an age bucket (0 = newest .. 7 = oldest) ranked across the
// distinct commit timestamps in this file.
func buildBlameAnnotateBlocks(lines []core.GitBlameLine) []blameAnnotateBlock {
	if len(lines) == 0 {
		return nil
	}
	var blocks []blameAnnotateBlock
	var times []int64
	seenTime := make(map[int64]struct{})
	for _, l := range lines {
		if l.Line < 1 {
			continue
		}
		lineIdx := l.Line - 1
		uncommitted := l.Uncommitted()
		hash := l.Hash
		if uncommitted {
			hash = ""
		} else if _, ok := seenTime[l.AuthorTime]; !ok {
			seenTime[l.AuthorTime] = struct{}{}
			times = append(times, l.AuthorTime)
		}
		if n := len(blocks); n > 0 {
			prev := &blocks[n-1]
			if prev.endLine+1 == lineIdx && prev.uncommitted == uncommitted && prev.hash == hash {
				prev.endLine = lineIdx
				continue
			}
		}
		blocks = append(blocks, blameAnnotateBlock{
			startLine:   lineIdx,
			endLine:     lineIdx,
			hash:        hash,
			authorName:  strings.TrimSpace(l.AuthorName),
			authorTime:  l.AuthorTime,
			uncommitted: uncommitted,
		})
	}
	assignBlameAgeBuckets(blocks, times)
	return blocks
}

// assignBlameAgeBuckets ranks committed blocks' timestamps descending and assigns 0 (newest) ..
// 7 (oldest) buckets across blocks.
func assignBlameAgeBuckets(blocks []blameAnnotateBlock, times []int64) {
	if len(times) == 0 {
		return
	}
	// Sort descending so index 0 is the newest commit.
	slices.SortFunc(times, func(a, b int64) int {
		switch {
		case a > b:
			return -1
		case a < b:
			return 1
		default:
			return 0
		}
	})
	rankOf := make(map[int64]uint8, len(times))
	if len(times) == 1 {
		rankOf[times[0]] = 2
	} else {
		maxRank := len(times) - 1
		for i, ts := range times {
			bucket := (i * (blameAnnotateAgeBuckets - 1)) / maxRank
			rankOf[ts] = uint8(bucket)
		}
	}
	for i := range blocks {
		if !blocks[i].uncommitted && blocks[i].authorTime > 0 {
			blocks[i].ageBucket = rankOf[blocks[i].authorTime]
		}
	}
}

// formatBlameDate formats a Unix timestamp as a compact IDEA-style date (e.g. "2026/6/23").
func formatBlameDate(unixSec int64) string {
	if unixSec <= 0 {
		return ""
	}
	return time.Unix(unixSec, 0).Format("2006/1/2")
}

// formatBlameDateTime formats a Unix timestamp with date and time for the hover preview card.
func formatBlameDateTime(unixSec int64) string {
	if unixSec <= 0 {
		return ""
	}
	return time.Unix(unixSec, 0).Format("2006/1/2 15:04")
}

// truncateBlameAuthor shortens long author names to fit the gutter column without mid-rune cuts.
func truncateBlameAuthor(name string, maxRunes int) string {
	if maxRunes <= 1 {
		return name
	}
	runes := []rune(name)
	if len(runes) <= maxRunes {
		return name
	}
	return string(runes[:maxRunes-1]) + "…"
}

// toEditorBlameBlocks converts workbench blocks into pre-formatted editorview blocks so Paint
// performs zero allocations per frame.
func toEditorBlameBlocks(blocks []blameAnnotateBlock, lang i18n.Language) []editorview.BlameBlock {
	if len(blocks) == 0 {
		return nil
	}
	uncommittedLabel := i18n.Shared(lang, "desktop.git.blame.uncommitted")
	out := make([]editorview.BlameBlock, len(blocks))
	for i, b := range blocks {
		if b.uncommitted {
			out[i] = editorview.BlameBlock{
				StartLine:   b.startLine,
				EndLine:     b.endLine,
				GroupKey:    "uncommitted",
				Author:      uncommittedLabel,
				Uncommitted: true,
			}
			continue
		}
		date := formatBlameDate(b.authorTime)
		if date == "" {
			date = truncateBlameAuthor(b.dateText, 11)
		}
		author := truncateBlameAuthor(b.authorName, blameAnnotateMaxAuthorRunes)
		if author == "" {
			author = truncateBlameAuthor(b.displayRev, blameAnnotateMaxAuthorRunes)
		}
		out[i] = editorview.BlameBlock{
			StartLine: b.startLine,
			EndLine:   b.endLine,
			GroupKey:  b.hash,
			Date:      date,
			Author:    author,
			AgeBucket: b.ageBucket,
		}
	}
	return out
}

// applyBlameAnnotate pushes the document's annotation gutter blocks into its editor view.
func (a *App) applyBlameAnnotate(d *document) {
	if d == nil {
		return
	}
	s := &d.annotate
	if !s.active {
		d.view.SetBlameGutter(nil, false, "")
		return
	}
	lang := a.language()
	s.lang = lang
	loading := ""
	if s.loading && len(s.blocks) == 0 {
		loading = i18n.Shared(lang, "desktop.git.blame.loading")
	}
	d.view.SetBlameGutter(toEditorBlameBlocks(s.blocks, lang), true, loading)
}

// syncBlameAnnotateLanguage re-applies pre-formatted labels if the window language changed.
func (a *App) syncBlameAnnotateLanguage(d *document) {
	if d == nil || !d.annotate.active {
		return
	}
	if d.annotate.lang != a.language() {
		a.applyBlameAnnotate(d)
	}
}

// closeBlameAnnotate turns off the annotation gutter of d and clears its hover card.
func (a *App) closeBlameAnnotate(d *document) {
	if d == nil {
		return
	}
	s := &d.annotate
	s.active = false
	s.loading = false
	s.gen++
	s.blocks = nil
	s.providerVcs = ""
	s.providerName = ""
	s.providerItemID = ""
	s.providerRootID = ""
	s.providerRel = ""
	s.hoverOpen = false
	s.hoverBlock = -1
	s.hoverLine = -1
	d.view.SetBlameGutter(nil, false, "")
	a.invalidator.Invalidate()
}

// toggleBlameAnnotate switches the editor's Git Blame annotation gutter on or off for d.
func (a *App) toggleBlameAnnotate(p *project, d *document, surface actionSurface) {
	if p == nil || d == nil || d.virtual || d.large {
		return
	}
	if d.annotate.active {
		a.performed("git.blame.hide", surface)
		a.closeBlameAnnotate(d)
		return
	}
	a.performed("git.blame.annotate", surface)
	d.annotate.active = true
	d.annotate.hoverOpen = false
	d.annotate.hoverBlock = -1
	d.annotate.hoverLine = -1
	a.refreshBlameAnnotate(p, d, false)
}

// refreshBlameAnnotate reads git.blame for d in the background when its annotation gutter is on.
// When automatic is true (file save / HEAD move), the read is marked as an automatic refresh so
// it does not clutter the Git console, and failures keep any previous blocks.
func (a *App) refreshBlameAnnotate(p *project, d *document, automatic bool) {
	if p == nil || d == nil || !d.annotate.active || d.virtual || d.large || p.docs.find(d.id) != d {
		return
	}
	if d.annotate.providerVcs != "" {
		a.refreshVcsAnnotate(p, d, automatic)
		return
	}
	kernel, ok := a.reviewKernel()
	if !ok || !p.git.isRepository() {
		if !automatic {
			a.closeBlameAnnotate(d)
		}
		return
	}
	root := p.git.repositoryRoot(p.root)
	rel, ok := gitRelativePath(root, d.path)
	if !ok {
		if !automatic {
			a.closeBlameAnnotate(d)
		}
		return
	}
	s := &d.annotate
	s.stale = false
	s.gen++
	s.loading = true
	gen := s.gen
	a.applyBlameAnnotate(d)
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		readCtx := ctx
		if automatic {
			readCtx = core.AutomaticRefresh(ctx)
		}
		lines, err := kernel.GitBlame(readCtx, root, rel)
		return func(a *App) {
			if s.gen != gen || !s.active || p.docs.find(d.id) != d {
				return
			}
			s.loading = false
			if err != nil {
				if automatic {
					a.backgroundFailed("git_blame_annotate", err)
					a.applyBlameAnnotate(d)
					return
				}
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.gitReview.blameFailed", map[string]string{"reason": reviewReason(err)}))
				a.operationFailed("git_blame_annotate", err)
				if len(s.blocks) == 0 {
					a.closeBlameAnnotate(d)
				} else {
					a.applyBlameAnnotate(d)
				}
				return
			}
			s.blocks = buildBlameAnnotateBlocks(lines)
			s.hoverOpen = false
			s.hoverBlock = -1
			s.hoverLine = -1
			a.applyBlameAnnotate(d)
			a.invalidator.Invalidate()
		}
	})
}

// refreshBlameAnnotates refreshes visible active annotation gutters immediately and marks
// inactive ones stale until their tab is selected again.
func (a *App) refreshBlameAnnotates(p *project) {
	if p == nil {
		return
	}
	for _, d := range p.docs.list {
		if !d.annotate.active {
			continue
		}
		if p.isDocumentVisible(d) {
			a.refreshBlameAnnotate(p, d, true)
		} else {
			d.annotate.stale = true
		}
	}
}

// blameBlockAtLine returns the annotation block covering zero-based line, if any.
func (d *document) blameBlockAtLine(line int) (blameAnnotateBlock, bool) {
	if d == nil || !d.annotate.active || len(d.annotate.blocks) == 0 {
		return blameAnnotateBlock{}, false
	}
	blocks := d.annotate.blocks
	lo, hi := 0, len(blocks)
	for lo < hi {
		mid := (lo + hi) / 2
		if blocks[mid].startLine <= line {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	i := lo - 1
	if i >= 0 && line <= blocks[i].endLine {
		return blocks[i], true
	}
	return blameAnnotateBlock{}, false
}

// clearBlameHover dismisses any open annotation hover card on d.
func (a *App) clearBlameHover(d *document) {
	if d == nil || !d.annotate.hoverOpen {
		return
	}
	d.annotate.hoverOpen = false
	d.annotate.hoverBlock = -1
	d.annotate.hoverLine = -1
}

// blameGutterHovered handles hover enter/move/exit on the annotation gutter of d.
func (a *App) blameGutterHovered(p *project, d *document, ev editorview.BlameGutterEvent, inside bool) {
	s := &d.annotate
	if !inside || !s.active || ev.BlockIndex < 0 || ev.BlockIndex >= len(s.blocks) {
		if s.hoverOpen {
			s.hoverOpen = false
			s.hoverBlock = -1
			s.hoverLine = -1
			a.invalidator.Invalidate()
		}
		return
	}
	// Close hover cards on any other open split documents.
	if p != nil {
		for _, other := range p.docs.list {
			if other != d {
				a.clearBlameHover(other)
			}
		}
	}
	s.hoverOpen = true
	s.hoverLine = ev.Line
	s.hoverBlock = ev.BlockIndex
	s.hoverAnchor = gfx.Rect{
		X:      ev.ColumnLeft,
		Y:      ev.LineTop,
		Width:  max(ev.ColumnRight-ev.ColumnLeft, 1),
		Height: max(d.view.LineHeight(), 16),
	}
	blk := s.blocks[ev.BlockIndex]
	if s.providerVcs == "" && !blk.uncommitted && blk.hash != "" {
		// Pre-warm the commit detail cache in the background for the hover card.
		a.blameCommitDetail(p, blk.hash)
	}
	a.invalidator.Invalidate()
}

// blameGutterClicked handles a primary click on a block in the annotation gutter.
func (a *App) blameGutterClicked(p *project, d *document, ev editorview.BlameGutterEvent) {
	if p == nil || d == nil || !d.annotate.active || ev.BlockIndex < 0 || ev.BlockIndex >= len(d.annotate.blocks) {
		return
	}
	a.clearBlameHover(d)
	blk := d.annotate.blocks[ev.BlockIndex]
	a.jumpToBlameCommit(p, d, blk, ev.Line, surfaceButton)
}

// jumpToBlameCommit opens the Git tool window on the Log tab and navigates to the commit of blk.
// For uncommitted lines it opens the file's working-tree diff.
func (a *App) jumpToBlameCommit(p *project, d *document, blk blameAnnotateBlock, line int, surface actionSurface) {
	if p == nil || d == nil {
		return
	}
	if d.annotate.providerVcs != "" {
		a.jumpToVcsAnnotate(p, d, blk, line, surface)
		return
	}
	root := p.git.repositoryRoot(p.root)
	rel, ok := gitRelativePath(root, d.path)
	if !ok {
		return
	}
	if blk.uncommitted || blk.hash == "" {
		a.performed("git.blame.openUncommittedDiff", surface)
		t := a.openDiff(p, core.GitChange{Path: rel, Status: "M", Worktree: true}, surface)
		a.revealDiffLine(t, line+1)
		return
	}
	a.performed("git.blame.showInLog", surface)
	a.showCommitInGitLog(p, blk.hash)
}

// showCommitInGitLog opens the Git Log tab, selects hash, and scrolls it into view once loaded.
func (a *App) showCommitInGitLog(p *project, hash string) {
	if p == nil || hash == "" {
		return
	}
	a.layout.gitTab = gitTabLog
	if !a.chrome.isOpen(catalogIndex[itemGit]) {
		a.reduceChrome(core.SetChromeOpen(itemGit, true))
	}
	l := &p.log
	if !l.started {
		a.loadLog(p)
		l.pendingSelectHash = hash
		return
	}
	if l.loading {
		l.pendingSelectHash = hash
		return
	}
	// If a filter is currently hiding the commit, clear filters so the commit can be revealed.
	if l.visibleRow(hash) < 0 && l.filtered() {
		a.clearLogFilters(p)
	}
	l.pendingSelectHash = ""
	a.selectCommit(p, hash)
	if l.visibleRow(hash) >= 0 {
		l.reveal = logRevealWithFocus
	}
	a.invalidator.Invalidate()
}

// clearLogFilters resets active Git Log filters so a jumped-to commit becomes visible.
func (a *App) clearLogFilters(p *project) {
	l, v := &p.log, &a.logView
	l.text, l.user, l.path, l.date = "", "", "", logAnyTime
	l.fileHistoryRoot = ""
	v.search.SetText("")
	v.pathField.SetText("")
	if !l.loading {
		a.reproject(p, 0)
	}
}

// showBlameCommitDiff opens the diff of the commit that last touched line in d and scrolls to line.
func (a *App) showBlameCommitDiff(p *project, d *document, blk blameAnnotateBlock, line int, surface actionSurface) {
	if p == nil || d == nil {
		return
	}
	if d.annotate.providerVcs != "" {
		a.showVcsAnnotateDiff(p, d, blk, line, surface)
		return
	}
	root := p.git.repositoryRoot(p.root)
	rel, ok := gitRelativePath(root, d.path)
	if !ok {
		return
	}
	if blk.uncommitted || blk.hash == "" {
		a.performed("git.blame.showDiff", surface)
		t := a.openDiff(p, core.GitChange{Path: rel, Status: "M", Worktree: true}, surface)
		a.revealDiffLine(t, line+1)
		return
	}
	a.performed("git.blame.showDiff", surface)
	t := a.openCommitDiff(p, root, blk.hash, core.GitCommitFile{Status: "M", Path: rel})
	a.revealDiffLine(t, line+1)
}

// copyRevisionToClipboard writes revision to the system clipboard and shows the shared copied toast.
func (a *App) copyRevisionToClipboard(revision string) {
	if err := app.SetClipboardText(revision); err != nil {
		// log-exempt: 剪贴板写入失败属于系统环境不可控错误，已通过界面通知反馈给用户。
		a.notifyError(err.Error())
		return
	}
	a.notify(i18n.Shared(a.language(), "git.blame.revisionCopied"))
}

// copyBlameRevision copies the commit hash of blk to the clipboard and notifies the user.
func (a *App) copyBlameRevision(blk blameAnnotateBlock, surface actionSurface) {
	if blk.uncommitted || blk.hash == "" {
		return
	}
	a.performed("git.blame.copyRevision", surface)
	a.copyRevisionToClipboard(blk.hash)
}
