package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file is the model of the three-pane merge of the conflict dialog. The left and right
// panes hold the whole ours and theirs versions of the file as the index keeps them; the centre
// holds a clean, marker-free result buffer seeded from the common ancestor (or empty where both
// sides added lines) so Git's <<<<<<< / ||||||| / ======= / >>>>>>> markers never clutter the
// merge view. Core lays the three out with diff.mergeLayout: which lines of each side match
// which lines of the result, what each side changed against the common ancestor, each block's
// clean ancestor text, and which conflict blocks it can resolve on its own. Every acceptance
// replaces a block in one undoable edit of the centre buffer; Save applies the clean result back
// to the working document and writes it to disk.

// mergeLayoutKernel is what the merge view asks Core for to compute line/word alignments and
// conflict blocks. Both Git and plugin VCS providers use it.
type mergeLayoutKernel interface {
	MergeLayout(ctx context.Context, request core.MergeLayoutRequest) (core.MergeLayout, error)
}

// gitMergeKernel is what the Git merge view asks Core for.
type gitMergeKernel interface {
	mergeLayoutKernel
	GitConflictVersions(ctx context.Context, root, path string) (core.GitConflictVersions, error)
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

// gitMergeCleanBlock is one conflict block projected into the clean marker-free centre buffer.
type gitMergeCleanBlock struct {
	oursText    string
	theirsText  string
	baseText    string
	oursLabel   string
	theirsLabel string
	oursSide    [2]int
	theirsSide  [2]int
	resultLines [2]int
	resultBytes [2]int
	resolution  *core.MergeResolution
	resolved    bool
}

// gitMergeSnapshot records the clean block and fragment coordinates at one revision of the
// centre buffer so Undo and Redo restore highlights, bands and conflict counts exactly.
type gitMergeSnapshot struct {
	blocks            []gitMergeCleanBlock
	nonConflictOurs   []core.MergeFragment
	nonConflictTheirs []core.MergeFragment
	dirty             bool
}

// gitMergeState is the merge of one selected conflict file.
type gitMergeState struct {
	// requested says the index versions were asked for; loaded that they arrived, failed that
	// they could not be read, so the dialog shows the working document alone.
	requested, loaded, failed bool
	versions                  core.GitConflictVersions
	// ours and theirs are the read-only editors of the two sides, made when the versions arrive.
	ours, theirs *gitMergePane
	// clean is the editable, marker-free centre pane seeded from base + non-conflicting lines.
	clean        *gitMergePane
	cleanRev     int
	cleanStateID uint64
	cleanRope    rope.Rope
	cleanDirty   bool
	// blocks and nonConflict* are in clean-buffer coordinates.
	blocks            []gitMergeCleanBlock
	nonConflictOurs   []core.MergeFragment
	nonConflictTheirs []core.MergeFragment
	snapshots         map[uint64]gitMergeSnapshot
	// layout is Core's layout of the raw working document at revision version with
	// ignoreWhitespace as laidOutWhitespace; nil before the first one arrived.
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
	// oursFrags and theirsFrags are the live fragments drawn in the two gaps.
	oursFrags, theirsFrags []core.MergeFragment
	// resultY is the centre's vertical scroll at the last sync, so the sync sees which pane moved.
	resultY float32
	// highlighted tracks the last painted revision of the centre buffer (or raw layout).
	highlighted    *core.MergeLayout
	highlightedRev int
}

// dispose stops the layout being read and closes all merge editors, so a closed or replaced
// selection publishes nothing.
func (m *gitMergeState) dispose() {
	m.generation++
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.pending = false
	for _, pane := range []*gitMergePane{m.ours, m.theirs, m.clean} {
		if pane != nil {
			pane.view.Close()
		}
	}
	m.ours, m.theirs, m.clean = nil, nil, nil
	m.cleanRope = rope.Rope{}
	m.blocks, m.nonConflictOurs, m.nonConflictTheirs = nil, nil, nil
	m.oursFrags, m.theirsFrags = nil, nil
	m.snapshots = nil
}

// cleanActive reports that the marker-free three-pane centre buffer is active.
func (m *gitMergeState) cleanActive() bool {
	return m.loaded && m.ours != nil && m.theirs != nil && m.clean != nil
}

// fresh says the merge state is ready to accept block edits.
func (m *gitMergeState) fresh(d *document) bool {
	if m.cleanActive() {
		return !m.pending && !m.layoutFailed && m.laidOutWhitespace == m.ignoreWhitespace
	}
	return m.layout != nil && !m.pending && !m.layoutFailed && m.version == d.view.Revision() && m.laidOutWhitespace == m.ignoreWhitespace
}

// unresolvedCount counts the conflict blocks that still need a choice.
func (m *gitMergeState) unresolvedCount() int {
	if m.cleanActive() {
		n := 0
		for _, b := range m.blocks {
			if !b.resolved {
				n++
			}
		}
		return n
	}
	if m.layout == nil {
		return 0
	}
	return len(m.layout.Blocks)
}

// unresolvedLines returns the 0-based start line of every unresolved block in the centre buffer.
func (m *gitMergeState) unresolvedLines() []int {
	if !m.cleanActive() {
		return nil
	}
	var lines []int
	for _, b := range m.blocks {
		if !b.resolved {
			lines = append(lines, b.resultLines[0])
		}
	}
	return lines
}

// resolvable counts the unresolved blocks Core resolved on its own.
func (m *gitMergeState) resolvable() int {
	if m.cleanActive() {
		n := 0
		for _, b := range m.blocks {
			if !b.resolved && b.resolution != nil {
				n++
			}
		}
		return n
	}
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
func gitMergeFragments(frags []core.MergeFragment) diffLayout {
	l := diffLayout{split: true, fragments: make([]diffFragment, len(frags))}
	for i, f := range frags {
		l.fragments[i] = diffFragment{before: diffSpan{f.Side[0], f.Side[1]}, after: diffSpan{f.Result[0], f.Result[1]}}
	}
	return l
}

// cleanBlockLineCount is how many logical lines text occupies when spliced into a clean buffer.
func cleanBlockLineCount(text string) int {
	if text == "" {
		return 0
	}
	if strings.HasSuffix(text, "\n") {
		return strings.Count(text, "\n")
	}
	return strings.Count(text, "\n") + 1
}

// rebuildCleanFragments combines non-conflict fragments with live block ranges for scroll sync
// and gap band rendering.
func (m *gitMergeState) rebuildCleanFragments() {
	build := func(base []core.MergeFragment, ours bool) []core.MergeFragment {
		out := make([]core.MergeFragment, 0, len(base)+len(m.blocks))
		out = append(out, base...)
		for i, b := range m.blocks {
			side := b.theirsSide
			if ours {
				side = b.oursSide
			}
			var blockRef *int
			if !b.resolved {
				idx := i
				blockRef = &idx
			}
			out = append(out, core.MergeFragment{Side: side, Result: b.resultLines, Block: blockRef})
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Result[0] != out[j].Result[0] {
				return out[i].Result[0] < out[j].Result[0]
			}
			return out[i].Side[0] < out[j].Side[0]
		})
		return out
	}
	m.oursFrags = build(m.nonConflictOurs, true)
	m.theirsFrags = build(m.nonConflictTheirs, false)
	m.left = gitMergeFragments(m.oursFrags)
	m.right = gitMergeFragments(m.theirsFrags)
}

func (m *gitMergeState) takeSnapshot() gitMergeSnapshot {
	return gitMergeSnapshot{
		blocks:            slices.Clone(m.blocks),
		nonConflictOurs:   slices.Clone(m.nonConflictOurs),
		nonConflictTheirs: slices.Clone(m.nonConflictTheirs),
		dirty:             m.cleanDirty,
	}
}

// initCleanFromLayout strips Git's conflict markers from rawText using layout and seeds the
// editable marker-free centre pane with each block's clean ancestor text.
func (a *App) initCleanFromLayout(s *gitConflictSelection, rawText string, layout *core.MergeLayout) {
	m := &s.merge
	var buf strings.Builder
	buf.Grow(len(rawText))
	blocks := make([]gitMergeCleanBlock, len(layout.Blocks))
	// Map each block index to its side line spans from Core's fragments.
	oursSpans := make([][2]int, len(layout.Blocks))
	theirsSpans := make([][2]int, len(layout.Blocks))
	for _, f := range layout.Ours.Fragments {
		if f.Block != nil && *f.Block >= 0 && *f.Block < len(oursSpans) {
			oursSpans[*f.Block] = f.Side
		}
	}
	for _, f := range layout.Theirs.Fragments {
		if f.Block != nil && *f.Block >= 0 && *f.Block < len(theirsSpans) {
			theirsSpans[*f.Block] = f.Side
		}
	}

	rawByte := 0
	cleanLine := 0
	type lineShift struct {
		rawStart, rawEnd     int
		cleanStart, cleanEnd int
	}
	shifts := make([]lineShift, len(layout.Blocks))
	for i, b := range layout.Blocks {
		prefix := rawText[rawByte:b.Whole.Bytes[0]]
		buf.WriteString(prefix)
		cleanLine += strings.Count(prefix, "\n")

		baseText := deref(b.BaseText)
		startByte := buf.Len()
		buf.WriteString(baseText)
		endByte := buf.Len()
		bLines := cleanBlockLineCount(baseText)

		blocks[i] = gitMergeCleanBlock{
			oursText:    rawText[b.Ours.Bytes[0]:b.Ours.Bytes[1]],
			theirsText:  rawText[b.Theirs.Bytes[0]:b.Theirs.Bytes[1]],
			baseText:    baseText,
			oursLabel:   b.OursLabel,
			theirsLabel: b.TheirsLabel,
			oursSide:    oursSpans[i],
			theirsSide:  theirsSpans[i],
			resultLines: [2]int{cleanLine, cleanLine + bLines},
			resultBytes: [2]int{startByte, endByte},
			resolution:  b.Resolution,
		}
		shifts[i] = lineShift{
			rawStart: b.Whole.Lines[0], rawEnd: b.Whole.Lines[1],
			cleanStart: cleanLine, cleanEnd: cleanLine + bLines,
		}
		cleanLine += bLines
		rawByte = b.Whole.Bytes[1]
	}
	buf.WriteString(rawText[rawByte:])
	cleanText := buf.String()

	mapRawLine := func(line int) int {
		delta := 0
		for _, sh := range shifts {
			if line <= sh.rawStart {
				break
			}
			if line < sh.rawEnd {
				return sh.cleanStart
			}
			delta += (sh.cleanEnd - sh.cleanStart) - (sh.rawEnd - sh.rawStart)
		}
		return max(line+delta, 0)
	}
	remapNonConflict := func(frags []core.MergeFragment) []core.MergeFragment {
		var out []core.MergeFragment
		for _, f := range frags {
			if f.Block != nil {
				continue
			}
			out = append(out, core.MergeFragment{
				Side:   f.Side,
				Result: [2]int{mapRawLine(f.Result[0]), mapRawLine(f.Result[1])},
			})
		}
		return out
	}

	if m.clean != nil {
		m.clean.view.Close()
	}
	m.clean = a.gitMergeCleanPane(s, cleanText)
	m.cleanRope = m.clean.view.TextSnapshot()
	m.cleanRev = m.clean.view.Revision()
	m.cleanStateID = m.clean.view.StateID()
	m.cleanDirty = false
	m.blocks = blocks
	m.nonConflictOurs = remapNonConflict(layout.Ours.Fragments)
	m.nonConflictTheirs = remapNonConflict(layout.Theirs.Fragments)
	m.snapshots = map[uint64]gitMergeSnapshot{m.cleanStateID: m.takeSnapshot()}
	m.highlightedRev = -1
	m.rebuildCleanFragments()
}

const gitMergeMaxSnapshots = 1024

func (m *gitMergeState) saveSnapshot() {
	if m.snapshots == nil {
		m.snapshots = make(map[uint64]gitMergeSnapshot)
	}
	if _, exists := m.snapshots[m.cleanStateID]; !exists && len(m.snapshots) >= gitMergeMaxSnapshots {
		// Evict the oldest non-initial, non-current entry so initial clean state remains restorable.
		var victim uint64
		for k := range m.snapshots {
			if k == m.cleanStateID {
				continue
			}
			if victim == 0 || (victim == 1 && k != 1) || (k != 1 && k < victim) {
				victim = k
			}
		}
		if victim != 0 {
			delete(m.snapshots, victim)
		}
	}
	m.snapshots[m.cleanStateID] = m.takeSnapshot()
}

// syncGitMergeCleanState reconciles m.blocks when the user undoes, redoes, or manually edits
// the clean centre buffer.
func (m *gitMergeState) syncGitMergeCleanState() {
	if !m.cleanActive() {
		return
	}
	rev := m.clean.view.Revision()
	stateID := m.clean.view.StateID()
	if rev == m.cleanRev && stateID == m.cleanStateID {
		return
	}
	newRope := m.clean.view.TextSnapshot()
	if stateID != m.cleanStateID {
		if snap, ok := m.snapshots[stateID]; ok {
			m.blocks = slices.Clone(snap.blocks)
			// Always apply the active whitespace policy's resolutions to reopened blocks so Undo
			// never revives a whitespace-only resolution after the toggle was turned off.
			if m.layout != nil && len(m.layout.Blocks) == len(m.blocks) {
				for i := range m.blocks {
					if !m.blocks[i].resolved {
						m.blocks[i].resolution = m.layout.Blocks[i].Resolution
					}
				}
			}
			m.nonConflictOurs = slices.Clone(snap.nonConflictOurs)
			m.nonConflictTheirs = slices.Clone(snap.nonConflictTheirs)
			m.cleanRope = newRope
			m.cleanRev = rev
			m.cleanStateID = stateID
			m.cleanDirty = snap.dirty
			m.highlightedRev = -1
			m.rebuildCleanFragments()
			return
		}
	}
	// Manual edit: adjust block and fragment ranges around [prefix, oldEnd) -> [prefix, newEnd)
	// via rope.Diff without duplicating full-document strings.
	prefix, oldEnd, newEnd := rope.Diff(m.cleanRope, newRope)
	byteDelta := (newEnd - prefix) - (oldEnd - prefix)
	oldSub, _ := m.cleanRope.Substring(prefix, oldEnd)
	newSub, _ := newRope.Substring(prefix, newEnd)
	lineDelta := strings.Count(newSub, "\n") - strings.Count(oldSub, "\n")
	editLine := m.cleanRope.LineOf(prefix)
	for i := range m.blocks {
		b := &m.blocks[i]
		s, e := b.resultBytes[0], b.resultBytes[1]
		emptyInsert := s == e && prefix == oldEnd && prefix == s
		var ns, ne int
		switch {
		case s < prefix:
			ns = s
		case s == prefix:
			if oldEnd > prefix || s == e {
				ns = s
			} else {
				ns = newEnd
			}
		case s <= oldEnd:
			ns = newEnd
		default:
			ns = s + byteDelta
		}
		switch {
		case emptyInsert:
			ne = newEnd
		case e <= prefix:
			ne = e
		case e <= oldEnd:
			ne = newEnd
		default:
			ne = e + byteDelta
		}
		if ne < ns {
			ne = ns
		}
		b.resultBytes = [2]int{ns, ne}
		startLine := newRope.LineOf(ns)
		bLines := 0
		if ne > ns {
			sub, _ := newRope.Substring(ns, ne)
			bLines = cleanBlockLineCount(sub)
		}
		b.resultLines = [2]int{startLine, startLine + bLines}
	}
	shiftFrags := func(frags []core.MergeFragment) {
		for i := range frags {
			if editLine < frags[i].Result[0] {
				frags[i].Result[0] = max(0, frags[i].Result[0]+lineDelta)
				frags[i].Result[1] = max(frags[i].Result[0], frags[i].Result[1]+lineDelta)
			} else if editLine < frags[i].Result[1] {
				frags[i].Result[1] = max(frags[i].Result[0], frags[i].Result[1]+lineDelta)
			}
		}
	}
	shiftFrags(m.nonConflictOurs)
	shiftFrags(m.nonConflictTheirs)
	m.cleanRope = newRope
	m.cleanRev = rev
	m.cleanStateID = stateID
	m.cleanDirty = true
	m.saveSnapshot()
	m.highlightedRev = -1
	m.rebuildCleanFragments()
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
	m.generation++
	gen := m.generation
	relative := s.path
	m.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		versions, err := kernel.GitConflictVersions(ctx, root, relative)
		return func(a *App) {
			r := &p.gitHistory.conflicts
			if a.project != p || !r.active(p) || r.selection != s || r.root != root || m.generation != gen {
				return
			}
			m.cancel = nil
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

// scheduleGitMergeLayout reads the layout of the working document when it first loads or when
// the whitespace toggle changes. When index stages are absent (such as in the Staged Markers
// tab), it still parses the working document's conflict markers so accept actions remain usable.
func (a *App) scheduleGitMergeLayout(p *project, d *document, s *gitConflictSelection) {
	m := &s.merge
	kernel, ok := a.kernel.(mergeLayoutKernel)
	if !ok || (!m.loaded && !m.failed) || m.pending {
		return
	}
	version, whitespace := d.view.Revision(), m.ignoreWhitespace
	if m.version == version && m.laidOutWhitespace == whitespace && (m.layout != nil || m.layoutFailed) {
		return
	}
	text := d.view.TextSnapshot()
	request := core.MergeLayoutRequest{IgnoreWhitespace: whitespace}
	if m.loaded {
		request.Ours = deref(m.versions.Ours)
		request.Theirs = deref(m.versions.Theirs)
		request.Base = m.versions.Base
	}
	m.pending = true
	m.generation++
	gen := m.generation
	m.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		ctx = core.AutomaticRefresh(ctx)
		rawText := text.String()
		request.Result = rawText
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
			if m.loaded && m.clean == nil {
				if len(layout.Blocks) > 0 {
					a.initCleanFromLayout(s, rawText, &layout)
				} else {
					m.oursFrags, m.theirsFrags = layout.Ours.Fragments, layout.Theirs.Fragments
					m.left, m.right = gitMergeFragments(layout.Ours.Fragments), gitMergeFragments(layout.Theirs.Fragments)
				}
			} else if m.clean != nil && len(layout.Blocks) == len(m.blocks) {
				// Whitespace toggle: update auto-resolutions on remaining unresolved blocks without discarding edits.
				for i := range m.blocks {
					if !m.blocks[i].resolved {
						m.blocks[i].resolution = layout.Blocks[i].Resolution
					}
				}
				m.saveSnapshot()
				m.highlightedRev = -1
			}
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

// canAcceptGitMerge says the selected file's merge buffer may take an acceptance now.
func (a *App) canAcceptGitMerge(p *project, d *document, selection *gitConflictSelection) bool {
	r := &p.gitHistory.conflicts
	if a.project != p || !r.active(p) || r.selection != selection || selection.document != d.id || p.docs.find(d.id) != d || r.isBusy() || filepath.Join(r.root, filepath.FromSlash(selection.path)) != d.path {
		return false
	}
	paths := r.conflictPaths(p)
	target := d.view
	if selection.merge.cleanActive() {
		target = selection.merge.clean.view
	}
	return !selection.applying && !d.saving && !d.conflicted && !target.ReadOnly() && !target.IsComposing() && selection.merge.fresh(d) && slices.Contains(paths, selection.path)
}

// gitMergeCleanText is what choice puts in place of clean block b.
func gitMergeCleanText(b gitMergeCleanBlock, choice gitMergeChoice) (string, bool) {
	switch choice {
	case gitMergeOurs:
		return b.oursText, true
	case gitMergeTheirs:
		return b.theirsText, true
	case gitMergeOursThenTheirs:
		return b.oursText + b.theirsText, true
	case gitMergeTheirsThenOurs:
		return b.theirsText + b.oursText, true
	case gitMergeResolved:
		if b.resolution != nil {
			return b.resolution.Text, true
		}
	}
	return "", false
}

// gitMergeRawText is what choice puts in place of raw marker block b of text (used in
// marker-only fallback mode such as the Staged Markers tab).
func gitMergeRawText(text string, b core.MergeBlock, choice gitMergeChoice) (string, bool) {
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

// acceptGitMerge replaces the unresolved conflict blocks listed in blocks with what choice puts
// there, in one edit the user can undo at once.
func (a *App) acceptGitMerge(p *project, d *document, selection *gitConflictSelection, blocks []int, choice gitMergeChoice) {
	if !a.canAcceptGitMerge(p, d, selection) {
		return
	}
	if !selection.merge.cleanActive() {
		a.acceptGitMergeRaw(p, d, selection, blocks, choice)
		return
	}
	m := &selection.merge
	m.syncGitMergeCleanState()
	sorted := slices.Clone(blocks)
	sort.Ints(sorted)
	sorted = slices.Compact(sorted)

	type appliedBlock struct {
		index       int
		replacement string
		oldBytes    [2]int
		oldLines    [2]int
	}
	var applied []appliedBlock
	var edits []editorview.TextEdit
	for _, i := range sorted {
		if i < 0 || i >= len(m.blocks) || m.blocks[i].resolved {
			continue
		}
		b := m.blocks[i]
		replacement, ok := gitMergeCleanText(b, choice)
		if !ok {
			continue
		}
		applied = append(applied, appliedBlock{index: i, replacement: replacement, oldBytes: b.resultBytes, oldLines: b.resultLines})
		edits = append(edits, editorview.TextEdit{Range: editorview.Range{Start: b.resultBytes[0], End: b.resultBytes[1]}, Text: replacement})
	}
	if len(edits) == 0 {
		return
	}
	v := m.clean.view
	before, saved, wrap := v.TextSnapshot(), v.SavedSnapshot(), v.WrapColumns()
	selection.applying = true
	if p.gitHistory.conflicts.isGit() {
		a.performed("git.conflict.accept", surfaceButton)
	} else {
		a.performed("vcs.conflict.accept", surfaceButton)
	}
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		var prepared editorview.PreparedEdit
		var err error
		if len(edits) == 1 {
			prepared, err = editorview.PrepareSingleEdit(before, saved, edits[0], wrap)
		} else {
			prepared, err = editorview.PrepareEdits(before, saved, edits)
		}
		if err == nil {
			err = ctx.Err()
		}
		return func(a *App) {
			selection.applying = false
			if !a.canAcceptGitMerge(p, d, selection) || !m.cleanActive() {
				return
			}
			if err != nil {
				a.backgroundFailed("git_merge_edit", err)
				return
			}
			prevRev := v.Revision()
			if !v.ApplyPreparedEdit(prepared) {
				a.notifyInfo(i18n.Shared(a.language(), "desktop.editorFind.stale"))
				return
			}
			if v.Revision() == prevRev {
				v.RecordUndoCheckpoint()
			}
			if _, exists := m.snapshots[m.cleanStateID]; !exists {
				m.saveSnapshot()
			}
			// Update block and non-conflict fragment coordinates in ascending order.
			byteShift := 0
			lineShift := 0
			appliedIdx := 0
			for i := range m.blocks {
				b := &m.blocks[i]
				if appliedIdx < len(applied) && applied[appliedIdx].index == i {
					ap := applied[appliedIdx]
					appliedIdx++
					oldB := ap.oldBytes[1] - ap.oldBytes[0]
					newB := len(ap.replacement)
					oldL := ap.oldLines[1] - ap.oldLines[0]
					newL := cleanBlockLineCount(ap.replacement)
					b.resultBytes = [2]int{ap.oldBytes[0] + byteShift, ap.oldBytes[0] + byteShift + newB}
					b.resultLines = [2]int{ap.oldLines[0] + lineShift, ap.oldLines[0] + lineShift + newL}
					b.resolved = true
					byteShift += newB - oldB
					lineShift += newL - oldL
				} else {
					b.resultBytes[0] += byteShift
					b.resultBytes[1] += byteShift
					b.resultLines[0] += lineShift
					b.resultLines[1] += lineShift
				}
			}
			shiftNonConflict := func(frags []core.MergeFragment) {
				for i := range frags {
					delta := 0
					for _, ap := range applied {
						if frags[i].Result[0] >= ap.oldLines[1] {
							delta += cleanBlockLineCount(ap.replacement) - (ap.oldLines[1] - ap.oldLines[0])
						}
					}
					frags[i].Result[0] = max(0, frags[i].Result[0]+delta)
					frags[i].Result[1] = max(frags[i].Result[0], frags[i].Result[1]+delta)
				}
			}
			shiftNonConflict(m.nonConflictOurs)
			shiftNonConflict(m.nonConflictTheirs)
			m.cleanRope = v.TextSnapshot()
			m.cleanRev = v.Revision()
			m.cleanStateID = v.StateID()
			m.cleanDirty = true
			m.saveSnapshot()
			m.highlightedRev = -1
			m.rebuildCleanFragments()
			a.invalidator.Invalidate()
		}
	})
}

// acceptGitMergeRaw replaces conflict marker blocks directly in d.view when index stages are
// unavailable (for example, in the Staged Markers tab).
func (a *App) acceptGitMergeRaw(p *project, d *document, selection *gitConflictSelection, blocks []int, choice gitMergeChoice) {
	layout := selection.merge.layout
	if layout == nil {
		return
	}
	before, saved, wrap := d.view.TextSnapshot(), d.view.SavedSnapshot(), d.view.WrapColumns()
	selection.applying = true
	if p.gitHistory.conflicts.isGit() {
		a.performed("git.conflict.accept", surfaceButton)
	} else {
		a.performed("vcs.conflict.accept", surfaceButton)
	}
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
			if replacement, ok := gitMergeRawText(text, b, choice); ok {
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

// applyGitMergeToDocument writes the clean marker-free centre buffer into the working document d
// as one undoable edit when d can safely accept it, clearing cleanDirty on success.
func (a *App) applyGitMergeToDocument(d *document, s *gitConflictSelection) bool {
	if s == nil || d == nil || !s.merge.cleanActive() || d.saving || d.conflicted || d.view.ReadOnly() || d.view.IsComposing() || s.merge.clean.view.IsComposing() {
		return false
	}
	m := &s.merge
	m.syncGitMergeCleanState()
	cleanText := m.clean.view.TextSnapshot().String()
	rawLen := d.view.TextSnapshot().Len()
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: rawLen}, Text: cleanText}}); err != nil {
		a.backgroundFailed("git_merge_apply", err)
		return false
	}
	m.cleanDirty = false
	return true
}

// applyAndSaveGitMerge writes the clean marker-free centre buffer into the working document d
// as one undoable edit and saves d to disk.
func (a *App) applyAndSaveGitMerge(p *project, d *document, s *gitConflictSelection) {
	if p == nil || d == nil || s == nil || p.gitHistory.conflicts.dialogBusy(p) {
		return
	}
	if !a.applyGitMergeToDocument(d, s) {
		return
	}
	if p.gitHistory.conflicts.isGit() {
		a.performed("git.conflict.save", surfaceButton)
	} else {
		a.performed("vcs.conflict.save", surfaceButton)
	}
	a.saveDocument(p, d.id)
}

// gitMergeBlocks lists every unresolved block, or every unresolved block Core resolved when
// choice is gitMergeResolved.
func gitMergeBlocks(m *gitMergeState, choice gitMergeChoice) []int {
	if m == nil {
		return nil
	}
	var blocks []int
	if m.cleanActive() {
		for i, b := range m.blocks {
			if b.resolved {
				continue
			}
			if choice != gitMergeResolved || b.resolution != nil {
				blocks = append(blocks, i)
			}
		}
		return blocks
	}
	if m.layout == nil {
		return nil
	}
	for i, b := range m.layout.Blocks {
		if choice != gitMergeResolved || b.Resolution != nil {
			blocks = append(blocks, i)
		}
	}
	return blocks
}

// stepGitMergeConflict moves the caret in the clean centre buffer to the previous or next
// unresolved conflict block.
func (a *App) stepGitMergeConflict(s *gitConflictSelection, backwards bool) {
	if s == nil || !s.merge.cleanActive() {
		return
	}
	lines := s.merge.unresolvedLines()
	if len(lines) == 0 {
		return
	}
	v := s.merge.clean.view
	line, _ := v.Caret()
	index := sort.SearchInts(lines, line)
	if backwards {
		index = (index - 1 + len(lines)) % len(lines)
	} else {
		if index < len(lines) && lines[index] == line {
			index++
		}
		index %= len(lines)
	}
	if a.project != nil && !a.project.gitHistory.conflicts.isGit() {
		a.performed("vcs.conflict.navigate", surfaceButton)
	} else {
		a.performed("git.conflict.navigate", surfaceButton)
	}
	v.GoToNavigation(lines[index], 0, false)
	a.invalidator.Invalidate()
}
