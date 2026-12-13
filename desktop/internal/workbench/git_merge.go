package workbench

import (
	"context"
	"path/filepath"
	"slices"
	"sort"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// Keep marker-like lines out of every body, including the diff3 ancestor.
// editor.find returns whole matches only. Prefix matches give the byte offsets
// of the two bodies without transporting captures or decoding text in Go.
const (
	gitMergeOpen       = `^<<<<<<< [^\r\n]+\r?\n`
	gitMergeBody       = `(?:^(?:[<=>|]{0,6}(?:[^<=>|\n][^\n]*)?)\n)*`
	gitMergeBase       = `(?:^\|{7} [^\r\n]+\r?\n` + gitMergeBody + `)?`
	gitMergeDivider    = `^=======\r?\n`
	gitMergeClose      = `^>>>>>>> [^\r\n]+(?:\r?\n|\z)`
	gitMergeLeft       = gitMergeOpen + gitMergeBody
	gitMergeRightStart = gitMergeLeft + gitMergeBase + gitMergeDivider
	gitMergeRight      = gitMergeRightStart + gitMergeBody
	gitMergeFull       = gitMergeRight + gitMergeClose
)

type gitMergeBlock struct {
	whole, ours, theirs core.EditorByteRange
}

func findGitMergeBlocks(ctx context.Context, kernel editorFindKernel, source []byte, navigation core.EditorFindResult) ([]gitMergeBlock, error) {
	if navigation.Truncated || len(navigation.Matches) == 0 {
		return nil, nil
	}
	blocks := make([]gitMergeBlock, len(navigation.Matches))
	for i, query := range []string{gitMergeFull, gitMergeOpen, gitMergeLeft, gitMergeRightStart, gitMergeRight} {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := kernel.FindEditorText(ctx, source, core.EditorFindRequest{Query: query, Regex: true, CaseSensitive: true})
		if err != nil {
			return nil, err
		}
		if result.Truncated || len(result.Matches) != len(blocks) {
			return nil, nil
		}
		for j, m := range result.Matches {
			b := &blocks[j]
			if m.Start != navigation.Matches[j].Start || m.Start < 0 || m.End <= m.Start || m.End > len(source) {
				return nil, nil
			}
			switch i {
			case 0:
				if m != navigation.Matches[j] || j > 0 && m.Start < blocks[j-1].whole.End {
					return nil, nil
				}
				b.whole = m
			case 1:
				b.ours.Start = m.End
			case 2:
				b.ours.End = m.End
			case 3:
				b.theirs.Start = m.End
			case 4:
				b.theirs.End = m.End
				if b.ours.Start > b.ours.End || b.ours.End >= b.theirs.Start || b.theirs.Start > b.theirs.End || b.theirs.End >= b.whole.End {
					return nil, nil
				}
			}
		}
	}
	return blocks, nil
}

func (d *document) currentGitMerge() *gitMergeBlock {
	s := &d.gitConflicts
	if !s.computed || s.pending || s.failed || s.version != d.view.Revision() || len(s.blocks) == 0 {
		return nil
	}
	line, _ := d.view.Caret()
	index := sort.SearchInts(s.lines, line)
	if index > 0 && d.view.TextSnapshot().LineStart(line) < s.blocks[index-1].whole.End {
		index--
	}
	return &s.blocks[index%len(s.blocks)]
}

func (a *App) canAcceptGitMerge(p *project, d *document, selection *gitConflictSelection, b *gitMergeBlock) bool {
	r := &p.gitHistory.conflicts
	if a.project != p || !r.open || r.selection != selection || selection.document != d.id || p.docs.find(d.id) != d || r.resolving || r.root != p.historyOperationRoot() || filepath.Join(r.root, filepath.FromSlash(selection.path)) != d.path {
		return false
	}
	paths := p.gitHistory.operation.ConflictedPaths
	if r.staged {
		paths = p.gitHistory.markerPaths
	}
	return !d.saving && !d.conflicted && !d.view.ReadOnly() && !d.view.IsComposing() && b != nil && d.currentGitMerge() == b && slices.Contains(paths, selection.path)
}

func (a *App) acceptGitMerge(p *project, d *document, selection *gitConflictSelection, b *gitMergeBlock, ours bool) {
	if selection.applying || !a.canAcceptGitMerge(p, d, selection, b) {
		return
	}
	side := b.theirs
	if ours {
		side = b.ours
	}
	before, saved, wrap := d.view.TextSnapshot(), d.view.SavedSnapshot(), d.view.WrapColumns()
	selection.applying = true
	a.performed("git.conflict.accept", surfaceButton)
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		text, _ := before.Substring(side.Start, side.End)
		edit := editorview.TextEdit{Range: editorview.Range{Start: b.whole.Start, End: b.whole.End}, Text: text}
		prepared, err := editorview.PrepareSingleEdit(before, saved, edit, wrap)
		if err == nil {
			err = ctx.Err()
		}
		return func(a *App) {
			selection.applying = false
			if !a.canAcceptGitMerge(p, d, selection, b) {
				return
			}
			if err != nil {
				a.backgroundFailed("git_merge_edit", err)
				return
			}
			if !d.view.ApplyPreparedEdit(prepared) {
				a.notifyInfo(i18n.Shared(a.language(), "desktop.editorFind.stale"))
				return
			}
			d.gitConflicts.refocus = true
			a.focusDocument(d.id)
		}
	})
}
