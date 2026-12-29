package workbench

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file keeps the line history of the editor (matrix id git-line-history): the first-parent
// commits that touched the caret line or the selected lines of a file. Core traces the lines
// (git.lineHistory) against the editor's snapshot, so unsaved edits are answered too; this file
// starts the trace in the background, keeps the answer, drops an answer the popover no longer
// waits for, reads the lines around a commit's change when its row is opened, and opens the
// file's diff of a commit. The popover under the traced lines is declared in
// gitlinehistory_view.go, and the editor menu item in editor_menu.go.

// lineHistoryKernel is the part of the kernel the line history uses. *core.Client implements
// it; a kernel that does not (a test double) hides the item.
type lineHistoryKernel interface {
	GitLineHistory(ctx context.Context, request core.LineHistoryRequest) (core.LineHistory, error)
}

const (
	// lineHistoryContext is how many unchanged lines an opened commit shows around its change.
	lineHistoryContext = 2
	// lineHistoryDetailRows is the most lines an opened commit shows; the file's diff has the rest.
	lineHistoryDetailRows = 80
)

// lineHistoryDetail is a commit of the popover whose row was opened: the lines of the file's diff
// around the traced ones, once they are read.
type lineHistoryDetail struct {
	open      bool
	loaded    bool
	busy      bool
	err       string
	rows      []core.GitDiffRow
	truncated bool
}

// lineHistoryState is the open line history popover of a project.
type lineHistoryState struct {
	open bool
	// gen counts the traces started; an answer of an older trace is dropped.
	gen     int
	busy    bool
	root    string
	path    string
	start   int
	end     int
	err     string
	history core.LineHistory
	// details are the commits opened so far, by hash.
	details map[string]*lineHistoryDetail
	// failed is the trace to run again after a failure, nil otherwise.
	failed *core.LineHistoryRequest
	// doc is the document the popover stands in, by id so that a closed one is not kept, and
	// revision its text when the lines were traced: an edit closes the popover.
	doc, revision int
	// anchorTop is where the last paint of the popover found its line.
	anchorTop float32
	// columns is about how many columns of code the popover is wide.
	columns int
}

// previewColumns is about how many columns the change on a commit's row has.
func (h *lineHistoryState) previewColumns() int { return h.columns * lineHistoryPreviewPercent / 100 }

// contextColumns is about how many columns a line of an opened commit has beside its number.
func (h *lineHistoryState) contextColumns() int { return max(h.columns-12, 0) }

// lineHistoryLead is the least columns of a cut line that stay before its change.
const lineHistoryLead = 12

// lineHistoryCut is the byte of text to start showing it from in a row of columns, so that the
// change from the byte change to the byte end is in sight: 0 when all of text fits or the change
// is near its start. What comes before the change gets the room the change leaves, at most half of
// the row and at least lineHistoryLead.
func lineHistoryCut(text string, change, end, columns int) int {
	width := 0
	for _, r := range text {
		if width += lineHistoryRuneColumns(r); width > columns {
			break
		}
	}
	if width <= columns {
		return 0
	}
	lead := columns
	for _, r := range text[change:end] {
		if lead -= lineHistoryRuneColumns(r); lead <= lineHistoryLead {
			break
		}
	}
	lead = max(min(lead, columns/2), lineHistoryLead)
	cut := change
	for cut > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:cut])
		if lead -= lineHistoryRuneColumns(r); lead < 0 {
			break
		}
		cut -= size
	}
	return cut
}

// lineHistoryRuneColumns is about how many columns r takes: East Asian text and emoji take two.
func lineHistoryRuneColumns(r rune) int {
	switch {
	case r == '\t':
		return 4
	case r >= 0x2E80:
		return 2
	}
	return 1
}

// lineHistoryRange is the one-based inclusive line range an editor asks about: the selected
// lines, or the caret line when nothing is selected. A selection that ends at the start of a
// line does not include that line.
func lineHistoryRange(d *document) (start, end int) {
	startLine, _, endLine, endColumn, selected := d.view.SelectionUTF16()
	if !selected {
		line, _ := d.view.CaretUTF16()
		return line + 1, line + 1
	}
	if endColumn == 0 && endLine > startLine {
		endLine--
	}
	return startLine + 1, endLine + 1
}

// startLineHistory traces the lines the editor asks about in d against the repository of the
// project and opens the popover with the answer.
func (a *App) startLineHistory(p *project, d *document, surface actionSurface) {
	root := p.git.repositoryRoot(p.root)
	rel, inside := p.gitRelativePath(d.path)
	if !inside {
		a.notify(i18n.Shared(a.language(), "desktop.lineHistory.outsideRepository"))
		return
	}
	a.startLineHistoryIn(p, d, root, rel, surface)
}

func (a *App) startLineHistoryIn(p *project, d *document, root, rel string, surface actionSurface) {
	kernel, ok := a.kernel.(lineHistoryKernel)
	if !ok || a.refuseLarge(d) {
		return
	}
	a.performed("git.lineHistory", surface)
	start, end := lineHistoryRange(d)
	content, _ := d.view.Text()
	a.traceLineHistory(p, kernel, d.id, d.view.Revision(), core.LineHistoryRequest{Root: root, Path: rel, Content: string(content), StartLine: start, EndLine: end})
}

// traceLineHistory runs request and shows its answer, in place of what the popover showed.
func (a *App) traceLineHistory(p *project, kernel lineHistoryKernel, doc, revision int, request core.LineHistoryRequest) {
	a.lineHistoryResize.reset()
	h := &p.lineHistory
	*h = lineHistoryState{
		open: true, gen: h.gen + 1, busy: true, doc: doc, revision: revision,
		root: request.Root, path: request.Path, start: request.StartLine, end: request.EndLine,
	}
	gen := h.gen
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		history, err := kernel.GitLineHistory(ctx, request)
		return func(a *App) {
			h := &p.lineHistory
			if !h.open || h.gen != gen {
				return
			}
			h.busy = false
			if err != nil {
				h.err = reviewReason(err)
				h.failed = &request
				a.operationFailed("git_line_history", err)
				return
			}
			h.history = history
		}
	})
}

// retryLineHistory runs the trace that failed again.
func (a *App) retryLineHistory(p *project) {
	kernel, ok := a.kernel.(lineHistoryKernel)
	if request := p.lineHistory.failed; ok && request != nil {
		a.performed("git.lineHistory.retry", surfaceButton)
		a.traceLineHistory(p, kernel, p.lineHistory.doc, p.lineHistory.revision, *request)
	}
}

// toggleLineHistoryCommit opens or closes the row of commit. The first time it opens, the lines
// around the change are read from the file's diff; until then the change itself is shown.
func (a *App) toggleLineHistoryCommit(p *project, commit core.LineHistoryCommit) {
	h := &p.lineHistory
	detail := h.details[commit.Hash]
	if detail == nil {
		detail = &lineHistoryDetail{}
		if h.details == nil {
			h.details = map[string]*lineHistoryDetail{}
		}
		h.details[commit.Hash] = detail
	}
	detail.open = !detail.open
	kernel, ok := a.kernel.(gitReviewKernel)
	// The diff of the new name alone reads a renamed file as an added one, so a rename keeps the
	// lines the trace answered.
	if !detail.open || detail.loaded || detail.busy || !ok || commit.PreviousPath != "" {
		return
	}
	detail.busy, detail.err = true, ""
	gen := h.gen
	request := core.GitDiffRequest{Root: h.root, Path: commit.PathAtCommit, Commit: commit.Hash}
	a.background(p, reviewTimeout, func(ctx context.Context) func(*App) {
		files, err := kernel.GitDiff(ctx, request)
		return func(a *App) {
			if p.lineHistory.gen != gen {
				return
			}
			detail.busy = false
			if err != nil {
				detail.err = reviewReason(err)
				a.operationFailed("git_line_history_context", err)
				return
			}
			detail.loaded = true
			for _, file := range files {
				if file.Path == commit.PathAtCommit {
					detail.rows, detail.truncated = lineHistoryContextRows(file.Rows, commit.RelevantRanges)
				}
			}
		}
	})
}

// lineHistoryContextRows are the rows of a file's diff that lie in ranges, with the unchanged
// lines next to them, and whether more than lineHistoryDetailRows were cut.
func lineHistoryContextRows(rows []core.GitDiffRow, ranges []core.LineHistoryRange) ([]core.GitDiffRow, bool) {
	within := func(row core.GitDiffRow) bool {
		for _, r := range ranges {
			if row.NewLine != nil && *row.NewLine >= r.NewStart && *row.NewLine <= r.NewEnd ||
				row.NewLine == nil && row.OldLine != nil && *row.OldLine >= r.OldStart && *row.OldLine <= r.OldEnd {
				return true
			}
		}
		return false
	}
	var out []core.GitDiffRow
	next := 0
	for i, row := range rows {
		if row.Kind == "information" || !within(row) {
			continue
		}
		from := i
		for from > next && i-from < lineHistoryContext && rows[from-1].Kind == "context" {
			from--
		}
		to := i + 1
		for to < len(rows) && to-i <= lineHistoryContext && rows[to].Kind == "context" {
			to++
		}
		for ; next < to; next++ {
			if next < from {
				continue
			}
			if len(out) == lineHistoryDetailRows {
				return out, true
			}
			out = append(out, rows[next])
		}
	}
	return out, false
}

// closeLineHistory closes the popover, drops the trace it waits for and frees the answer.
func (a *App) closeLineHistory(p *project) {
	a.lineHistoryResize.reset()
	h := &p.lineHistory
	*h = lineHistoryState{gen: h.gen + 1}
}

// lineHistoryFileHistory shows the history of the whole traced file in the Git Log.
func (a *App) lineHistoryFileHistory(p *project) {
	h := &p.lineHistory
	for _, repo := range p.workspaceRepositories() {
		if repo.root == h.root {
			rel := h.path
			a.closeLineHistory(p)
			a.showFileHistory(p, repo.id, rel)
			return
		}
	}
}

// openLineHistoryCommit opens the diff of the file a traced commit changed, the file as it is
// at that commit.
func (a *App) openLineHistoryCommit(p *project, commit core.LineHistoryCommit) {
	if commit.Hash == "" || commit.PathAtCommit == "" {
		return
	}
	a.performed("git.lineHistory.openCommit", surfaceButton)
	root := p.lineHistory.root
	a.closeLineHistory(p)
	t := a.openCommitDiff(p, root, commit.Hash, core.GitCommitFile{Status: "M", Path: commit.PathAtCommit})
	if len(commit.RelevantRanges) > 0 {
		a.revealDiffLine(t, commit.RelevantRanges[0].NewStart)
	}
}

// unmappedLinesOf is the traced lines of kind and reason, as line numbers and ranges of them.
func unmappedLinesOf(lines []core.LineHistoryUnmapped, kind, reason string) string {
	var out strings.Builder
	first, last := 0, 0
	flush := func() {
		if first == 0 {
			return
		}
		if out.Len() > 0 {
			out.WriteString(", ")
		}
		out.WriteString(lineRangeText(first, last))
	}
	for _, line := range lines {
		if line.Kind != kind || line.Reason != reason {
			continue
		}
		if first != 0 && line.Line == last+1 {
			last = line.Line
			continue
		}
		flush()
		first, last = line.Line, line.Line
	}
	flush()
	return out.String()
}

// lineRangeText is a line number, or the first and last of several.
func lineRangeText(start, end int) string {
	if start == end {
		return strconv.Itoa(start)
	}
	return strconv.Itoa(start) + "-" + strconv.Itoa(end)
}

// lineHistoryInline splits a changed row into what its two sides share and the one stretch in
// which they differ, so the change reads on a single line; a stretch only one side has leaves the
// other empty. ok is false for any other change.
func lineHistoryInline(row core.GitDiffRow) (before, removed, added, after string, ok bool) {
	if row.Kind != "changed" || len(row.LeftChanges) > 1 || len(row.RightChanges) > 1 || len(row.LeftChanges)+len(row.RightChanges) == 0 {
		return "", "", "", "", false
	}
	// A side without the stretch lacks it at the place where the other has it.
	var l, r [2]int
	if len(row.LeftChanges) == 1 {
		l = row.LeftChanges[0]
		r = [2]int{l[0], l[0]}
	}
	if len(row.RightChanges) == 1 {
		r = row.RightChanges[0]
		if len(row.LeftChanges) == 0 {
			l = [2]int{r[0], r[0]}
		}
	}
	left := utf16ByteOffsets(row.Left, l[:])
	right := utf16ByteOffsets(row.Right, r[:])
	if row.Left[:left[0]] != row.Right[:right[0]] || row.Left[left[1]:] != row.Right[right[1]:] {
		return "", "", "", "", false
	}
	return row.Left[:left[0]], row.Left[left[0]:left[1]], row.Right[right[0]:right[1]], row.Left[left[1]:], true
}

// gutterContextLine is called for a secondary press on line (zero-based) of the gutter of d. The
// menu it opens is the gutter's menu of that line, and the line history then traces it: unless
// the press lands inside the selection, the caret moves there, so Show Line History asks about it.
func (a *App) gutterContextLine(d *document, line int) {
	inBlame := d.gutterMenu != nil && d.gutterMenu.inBlame
	d.gutterMenu = &gutterMenuPress{line: line, inBlame: inBlame}
	startLine, _, endLine, _, selected := d.view.SelectionUTF16()
	if selected && line >= startLine && line <= endLine {
		return
	}
	d.view.GoToLine(line + 1)
}

// revealDiffLine makes the diff tab t go to the change block that holds line (1-based, of the
// after side). A tab whose layout is not ready yet goes there when it is laid out.
func (a *App) revealDiffLine(t *diffTab, line int) {
	if t == nil || line <= 0 {
		return
	}
	t.revealLine = line
	a.applyDiffReveal(t)
}

// applyDiffReveal selects the difference whose after side holds the pending reveal line, the first
// one after it when the line is unchanged, and scrolls to it.
func (a *App) applyDiffReveal(t *diffTab) {
	l := t.editorLayout()
	if t.revealLine <= 0 || l == nil || t.after == nil {
		return
	}
	line := t.revealLine - 1
	pick := -1
	for i, f := range l.fragments {
		// Callers give a line in the file, even before its editable document
		// arrives. Fold placeholders and unified deletions are not file lines.
		span := f.after
		if l.after.documentLines == 0 {
			span = l.documentSpan(span)
		}
		if line >= span.start && line < span.end {
			pick = i
			break
		}
		if span.start > line && pick < 0 {
			pick = i
		}
	}
	t.revealLine = 0
	if pick < 0 {
		return
	}
	t.current, t.revealed = pick, true
	t.scrollToCurrent()
}
