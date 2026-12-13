package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file is the model of the three-pane merge of the conflict dialog. The left and right
// panes hold the whole ours and theirs versions of the file as the index keeps them; the centre is
// the working document itself, with Git's conflict markers. Core lays the three out with
// diff.mergeLayout: which lines of each side match which lines of the result, what each side
// changed against the common ancestor, and which conflict blocks it can resolve on its own. The
// layout is read again whenever the document changes, and every acceptance replaces a whole block,
// markers included, in one undoable edit of the document.

// gitMergeKernel is what the merge view asks Core for.
type gitMergeKernel interface {
	GitConflictVersions(ctx context.Context, root, path string) (core.GitConflictVersions, error)
	MergeLayout(ctx context.Context, request core.MergeLayoutRequest) (core.MergeLayout, error)
}

// gitMergeChoice is what an acceptance puts in place of a conflict block.
type gitMergeChoice int

const (
	gitMergeOurs gitMergeChoice = iota
	gitMergeTheirs
	// gitMergeOursThenTheirs and gitMergeTheirsThenOurs keep both sides, in that order.
	gitMergeOursThenTheirs
	gitMergeTheirsThenOurs
	// gitMergeResolved is the text Core resolved the block to, for blocks it could resolve.
	gitMergeResolved
)

// gitMergeState is the merge of one selected conflict file.
type gitMergeState struct {
	// requested says the index versions were asked for; loaded that they arrived, failed that
	// they could not be read, so the dialog shows the result alone.
	requested, loaded, failed bool
	versions                  core.GitConflictVersions
	// ours and theirs are the read-only editors of the two sides, made when the versions arrive.
	ours, theirs *gitMergePane
	// layout is Core's layout of the document at revision version with ignoreWhitespace as
	// laidOutWhitespace; nil before the first one arrived. pending says a layout is being read,
	// layoutFailed that the one of version could not be.
	layout            *core.MergeLayout
	version           int
	laidOutWhitespace bool
	pending           bool
	layoutFailed      bool
	generation        uint64
	cancel            context.CancelFunc
	// ignoreWhitespace is the toggle of the toolbar: Core then treats blocks that differ only in
	// whitespace as resolvable and aligns lines regardless of whitespace.
	ignoreWhitespace bool
	// left and right map lines between each side and the result for the scroll and the bands.
	left, right diffLayout
	// resultY is the centre's scroll at the last sync, so the sync sees which pane moved.
	resultX, resultY float32
	// highlighted is the layout the centre's tints were made from.
	highlighted *core.MergeLayout
}

// dispose stops the layout being read, so a closed or replaced selection publishes nothing.
func (m *gitMergeState) dispose() {
	m.generation++
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.pending = false
	for _, pane := range []*gitMergePane{m.ours, m.theirs} {
		if pane != nil {
			pane.view.Close()
		}
	}
	m.ours, m.theirs = nil, nil
}

// fresh says the layout describes the document as it is now, so its byte ranges may be edited.
func (m *gitMergeState) fresh(d *document) bool {
	return m.layout != nil && !m.pending && m.version == d.view.Revision() && m.laidOutWhitespace == m.ignoreWhitespace
}

// resolvable counts the blocks Core resolved on its own.
func (m *gitMergeState) resolvable() int {
	if m.layout == nil {
		return 0
	}
	n := 0
	for _, b := range m.layout.Blocks {
		if b.Resolution != nil {
			n++
		}
	}
	return n
}

// gitMergeFragments turns one side's fragments into the spans a diff layout maps lines with:
// before is the side, after the result.
func gitMergeFragments(side core.MergeSide) diffLayout {
	l := diffLayout{split: true, fragments: make([]diffFragment, len(side.Fragments))}
	for i, f := range side.Fragments {
		l.fragments[i] = diffFragment{before: diffSpan{f.Side[0], f.Side[1]}, after: diffSpan{f.Result[0], f.Result[1]}}
	}
	return l
}

// requestGitMergeVersions reads the index versions of the selected file once.
func (a *App) requestGitMergeVersions(p *project, root string, s *gitConflictSelection) {
	m := &s.merge
	kernel, ok := a.kernel.(gitMergeKernel)
	if m.requested || !ok {
		m.failed = m.failed || !ok
		return
	}
	m.requested = true
	relative := s.path
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		versions, err := kernel.GitConflictVersions(ctx, root, relative)
		return func(a *App) {
			r := &p.gitHistory.conflicts
			if a.project != p || !r.open || r.selection != s || r.root != root {
				return
			}
			if err != nil {
				m.failed = true
				// log-exempt: 用户取消：对话框关闭或选择了别的文件。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("git_conflict_versions", err)
				}
				return
			}
			m.versions, m.loaded = versions, true
			m.ours = a.gitMergePane(s, versions.Ours, true)
			m.theirs = a.gitMergePane(s, versions.Theirs, false)
		}
	})
}

// scheduleGitMergeLayout reads the layout of the document again when it changed since the last
// one, or the whitespace toggle did.
func (a *App) scheduleGitMergeLayout(p *project, d *document, s *gitConflictSelection) {
	m := &s.merge
	kernel, ok := a.kernel.(gitMergeKernel)
	if !ok || !m.loaded || m.pending {
		return
	}
	version, whitespace := d.view.Revision(), m.ignoreWhitespace
	if m.version == version && m.laidOutWhitespace == whitespace && (m.layout != nil || m.layoutFailed) {
		return
	}
	text := d.view.TextSnapshot()
	request := core.MergeLayoutRequest{Ours: deref(m.versions.Ours), Theirs: deref(m.versions.Theirs), Base: m.versions.Base, IgnoreWhitespace: whitespace}
	m.pending = true
	m.generation++
	gen := m.generation
	m.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		ctx = core.AutomaticRefresh(ctx)
		request.Result = text.String()
		layout, err := kernel.MergeLayout(ctx, request)
		return func(a *App) {
			if m.generation != gen {
				return
			}
			m.cancel, m.pending = nil, false
			m.version, m.laidOutWhitespace = version, whitespace
			if err != nil {
				m.layoutFailed = true
				// log-exempt: 用户取消：文档又改了或对话框已关闭。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("git_merge_layout", err)
				}
				return
			}
			m.layout, m.layoutFailed = &layout, false
			m.left, m.right = gitMergeFragments(layout.Ours), gitMergeFragments(layout.Theirs)
			a.invalidator.Invalidate()
		}
	})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// canAcceptGitMerge says the selected file's document may take an acceptance now: the dialog
// still shows it, the file is still conflicted, and the layout describes the text as it is.
func (a *App) canAcceptGitMerge(p *project, d *document, selection *gitConflictSelection) bool {
	r := &p.gitHistory.conflicts
	if a.project != p || !r.open || r.selection != selection || selection.document != d.id || p.docs.find(d.id) != d || r.resolving || r.root != p.historyOperationRoot() || filepath.Join(r.root, filepath.FromSlash(selection.path)) != d.path {
		return false
	}
	paths := p.gitHistory.operation.ConflictedPaths
	if r.staged {
		paths = p.gitHistory.markerPaths
	}
	return !selection.applying && !d.saving && !d.conflicted && !d.view.ReadOnly() && !d.view.IsComposing() && selection.merge.fresh(d) && slices.Contains(paths, selection.path)
}

// gitMergeText is what choice puts in place of block b of text.
func gitMergeText(text string, b core.MergeBlock, choice gitMergeChoice) (string, bool) {
	ours, theirs := text[b.Ours.Bytes[0]:b.Ours.Bytes[1]], text[b.Theirs.Bytes[0]:b.Theirs.Bytes[1]]
	switch choice {
	case gitMergeOurs:
		return ours, true
	case gitMergeTheirs:
		return theirs, true
	case gitMergeOursThenTheirs:
		return ours + theirs, true
	case gitMergeTheirsThenOurs:
		return theirs + ours, true
	case gitMergeResolved:
		if b.Resolution != nil {
			return b.Resolution.Text, true
		}
	}
	return "", false
}

// acceptGitMerge replaces the conflict blocks listed in blocks with what choice puts there, in
// one edit the user can undo at once. A block choice leaves as it is, such as one Core did not
// resolve, is skipped.
func (a *App) acceptGitMerge(p *project, d *document, selection *gitConflictSelection, blocks []int, choice gitMergeChoice) {
	if !a.canAcceptGitMerge(p, d, selection) {
		return
	}
	layout := selection.merge.layout
	before, saved, wrap := d.view.TextSnapshot(), d.view.SavedSnapshot(), d.view.WrapColumns()
	selection.applying = true
	a.performed("git.conflict.accept", surfaceButton)
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		text := before.String()
		var edits []editorview.TextEdit
		for _, i := range blocks {
			if i < 0 || i >= len(layout.Blocks) {
				continue
			}
			b := layout.Blocks[i]
			if b.Whole.Bytes[1] > len(text) || b.Theirs.Bytes[1] > len(text) {
				continue
			}
			if replacement, ok := gitMergeText(text, b, choice); ok {
				edits = append(edits, editorview.TextEdit{Range: editorview.Range{Start: b.Whole.Bytes[0], End: b.Whole.Bytes[1]}, Text: replacement})
			}
		}
		var prepared editorview.PreparedEdit
		var err error
		switch len(edits) {
		case 0:
		case 1:
			prepared, err = editorview.PrepareSingleEdit(before, saved, edits[0], wrap)
		default:
			prepared, err = editorview.PrepareEdits(before, saved, edits)
		}
		if err == nil {
			err = ctx.Err()
		}
		return func(a *App) {
			selection.applying = false
			if len(edits) == 0 || !a.canAcceptGitMerge(p, d, selection) {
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

// gitMergeBlocks lists every block of the layout, or every block Core resolved when choice is
// gitMergeResolved.
func gitMergeBlocks(layout *core.MergeLayout, choice gitMergeChoice) []int {
	if layout == nil {
		return nil
	}
	var blocks []int
	for i, b := range layout.Blocks {
		if choice != gitMergeResolved || b.Resolution != nil {
			blocks = append(blocks, i)
		}
	}
	return blocks
}
