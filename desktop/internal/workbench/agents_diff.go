package workbench

import (
	"context"
	"errors"
	"hash/fnv"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file shows the file changes an agent's tool calls carry: Core compares each change's text
// before and after (CompareTexts, as the Local History Diff does), the step and the permission
// card preview the comparison, and the changed files open it in a Diff tab. Nothing here compares
// text itself.

const (
	// agentDiffContextLines is how many unchanged lines a preview keeps around each change.
	agentDiffContextLines = 2
	// agentDiffPreviewMax is how many lines a preview shows at most.
	agentDiffPreviewMax = 120
	// agentDiffPreviewHeight and agentPermissionDiffHeight bound the preview's scroll in a step and
	// in the permission card, which keeps its answers in view.
	agentDiffPreviewHeight    = 200
	agentPermissionDiffHeight = 160
	// agentDiffAutoShown is how many changed lines a permission request's preview may have to show
	// without the user asking for it.
	agentDiffAutoShown = 24
	// agentDiffGap is the line type of the mark a preview puts where it leaves unchanged lines out.
	agentDiffGap = "gap"
	// agentOutputScrollHeight bounds the scroll of a tool call's whole output.
	agentOutputScrollHeight = 260
)

// agentDiffSignature identifies the texts of a file change without keeping a copy of them: its
// path, whether it had a text before, the lengths and a hash of both texts.
type agentDiffSignature struct {
	path           string
	oldPresent     bool
	oldLen, newLen int
	hash           uint64
}

// agentDiffSignatureOf is the signature of diff.
func agentDiffSignatureOf(diff *agents.ToolDiff) agentDiffSignature {
	sig := agentDiffSignature{path: diff.Path, oldPresent: diff.OldText != nil, newLen: len(diff.NewText)}
	h := fnv.New64a()
	if diff.OldText != nil {
		sig.oldLen = len(*diff.OldText)
		h.Write([]byte(*diff.OldText))
	}
	h.Write([]byte{0})
	h.Write([]byte(diff.NewText))
	sig.hash = h.Sum64()
	return sig
}

// agentEntryDiff is Core's comparison of the file change of a tool call. It is queued until the
// paint ends, loading while Core compares, then ready with the comparison or failed. preview is
// what the step shows of it, picked once it is ready.
type agentEntryDiff struct {
	// source is the change the comparison is for, so the paint finds it again without hashing.
	source *agents.ToolDiff
	sig    agentDiffSignature

	queued, loading, ready, failed bool
	file                           core.GitDiffFile

	preview          []core.GitDiffLine
	previewChanged   int
	totalChanged     int
	previewTruncated bool
}

// agentDiffRequest is a comparison the paint asked for, started at the end of the paint.
type agentDiffRequest struct {
	p            *project
	conversation *agentConversation
	serial       uint64
	diff         *agentEntryDiff
	sig          agentDiffSignature
	// path is the file as the Diff tab names it; oldText is empty for a new file.
	path             string
	oldText, newText string
	added            bool
}

// ensureAgentEntryDiff is the comparison of entry's file change, nil when it carries none. A
// change not compared yet is queued for the end of the paint, once.
func (a *App) ensureAgentEntryDiff(p *project, conversation *agentConversation, entry agents.Entry) *agentEntryDiff {
	if entry.Diff == nil || conversation == nil {
		return nil
	}
	cached := conversation.diffs[entry.Serial]
	if cached != nil && cached.source == entry.Diff {
		return cached
	}
	sig := agentDiffSignatureOf(entry.Diff)
	if cached != nil && cached.sig == sig {
		cached.source = entry.Diff
		return cached
	}
	d := &agentEntryDiff{source: entry.Diff, sig: sig, queued: true}
	if conversation.diffs == nil {
		conversation.diffs = map[uint64]*agentEntryDiff{}
	}
	conversation.diffs[entry.Serial] = d
	v := &a.agentsView
	for _, pending := range v.pendingDiffs {
		if pending.conversation == conversation && pending.serial == entry.Serial && pending.sig == sig {
			return d
		}
	}
	request := agentDiffRequest{p: p, conversation: conversation, serial: entry.Serial, diff: d, sig: sig,
		path: agentDiffPath(p, agentFilePath(agentFileDir(p, conversation), entry.Diff.Path)), newText: entry.Diff.NewText,
		added: entry.Diff.OldText == nil}
	if entry.Diff.OldText != nil {
		request.oldText = *entry.Diff.OldText
	}
	v.pendingDiffs = append(v.pendingDiffs, request)
	return d
}

// agentDiffPath is how a Diff tab names a changed file: relative to the project when it is in
// it, with forward slashes.
func agentDiffPath(p *project, abs string) string {
	return filepath.ToSlash(agentShownPath(p, abs))
}

// flushAgentDiffs has Core compare the file changes the paint queued, away from the window
// thread; each comparison reaches its step while the step still shows the same change.
func (a *App) flushAgentDiffs() {
	v := &a.agentsView
	queued := v.pendingDiffs
	v.pendingDiffs = nil
	if len(queued) == 0 {
		return
	}
	comparer, compares := a.kernel.(historyComparer)
	for _, request := range queued {
		d := request.diff
		if request.conversation.diffs[request.serial] != d {
			continue
		}
		d.queued = false
		if !compares {
			d.failed = true
			continue
		}
		d.loading = true
		a.background(request.p, kernelCallTimeout, func(ctx context.Context) func(*App) {
			file, err := comparer.CompareTexts(ctx, request.oldText, request.newText)
			return func(a *App) {
				if request.conversation.diffs[request.serial] != d || d.sig != request.sig {
					return
				}
				d.loading = false
				if err != nil {
					if !errors.Is(err, context.Canceled) {
						a.backgroundFailed("agents_diff", err)
					}
					d.failed = true
					return
				}
				file.Path, file.Status = request.path, agentDiffStatus(request.added)
				d.file, d.ready = file, true
				d.preview, d.totalChanged, d.previewTruncated = agentDiffPreviewLines(file.Lines, agentDiffContextLines, agentDiffPreviewMax)
				d.previewChanged = 0
				for _, line := range d.preview {
					if line.LineType == "added" || line.LineType == "removed" {
						d.previewChanged++
					}
				}
			}
		})
	}
}

// agentDiffStatus is the Git status of a file change: added when the file had no text before.
func agentDiffStatus(added bool) string {
	if added {
		return "A"
	}
	return "M"
}

// agentFileDiffStats sums the lines added and deleted by the compared file changes among entries
// to the file at absPath; ok says at least one is compared. It queues the changes to the file not
// compared yet, so the numbers come without opening each step.
func (a *App) agentFileDiffStats(p *project, conversation *agentConversation, entries []agents.Entry, absPath string) (added, deleted int, ok bool) {
	dir, absPath := agentFileDir(p, conversation), filepath.Clean(absPath)
	for _, entry := range entries {
		if entry.Kind != agents.EntryTool || entry.Diff == nil || entry.Diff.Path == "" {
			continue
		}
		if filepath.Clean(agentFilePath(dir, entry.Diff.Path)) != absPath {
			continue
		}
		if d := a.ensureAgentEntryDiff(p, conversation, entry); d != nil && d.ready {
			added += d.file.Additions
			deleted += d.file.Deletions
			ok = true
		}
	}
	return added, deleted, ok
}

// agentDiffPreviewLines picks what a preview shows of a comparison's lines: each changed line
// with up to contextLines unchanged lines around it, a gap mark where it leaves lines out, at
// most maxLines lines. totalChanged counts the changed lines of the whole comparison; truncated
// says the preview stops before its last change.
func agentDiffPreviewLines(lines []core.GitDiffLine, contextLines, maxLines int) (shown []core.GitDiffLine, totalChanged int, truncated bool) {
	keep := make([]bool, len(lines))
	for i, line := range lines {
		if line.LineType != "added" && line.LineType != "removed" {
			continue
		}
		totalChanged++
		for j := max(0, i-contextLines); j <= min(len(lines)-1, i+contextLines); j++ {
			keep[j] = true
		}
	}
	last, count := -1, 0
	for i, line := range lines {
		if !keep[i] {
			continue
		}
		if count == maxLines {
			truncated = true
			break
		}
		if i > last+1 && len(shown) > 0 {
			shown = append(shown, core.GitDiffLine{LineType: agentDiffGap})
		}
		shown = append(shown, line)
		last = i
		count++
	}
	return shown, totalChanged, truncated
}

// agentDiffCounts declares the lines a change added and deleted, as +N and -M.
func (a *App) agentDiffCounts(c ui.C, added, deleted int) {
	ui.Text(c, "+"+strconv.Itoa(added)).FontSize(agentCommandFontSize - 0.5).Mono().Weight(gfx.WeightSemibold).Color(a.colors.Success).Shrink(0)
	ui.Text(c, "-"+strconv.Itoa(deleted)).FontSize(agentCommandFontSize - 0.5).Mono().Weight(gfx.WeightSemibold).Color(a.colors.Deleted).Shrink(0)
}

// agentToolDiffPreview declares the preview of a tool call's file change in a card: how many
// lines it added and deleted, a button that opens the change in a Diff tab, and the changed lines
// with a little context, scrolled within maxHeight.
func (a *App) agentToolDiffPreview(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, entry agents.Entry, d *agentEntryDiff, maxHeight float32) {
	if d == nil || d.failed || entry.Diff == nil {
		return
	}
	tones := a.agentTones()
	abs := filepath.Clean(agentFilePath(agentFileDir(p, conversation), entry.Diff.Path))
	ui.Column(c).FillWidth().Radius(8).Border(1, tones.line).Background(a.colors.Editor).Clip().Children(func() {
		ui.Row(c).FillWidth().Height(26).PadX(8).Gap(6).Items(ui.Center).Children(func() {
			if d.ready {
				a.agentDiffCounts(c, d.file.Additions, d.file.Deletions)
			} else {
				ui.Text(c, i18n.Shared(lang, "desktop.agents.diff.loading")).FontSize(agentStepFontSize - 1).Color(a.colors.Subtle).Shrink(1).MinWidth(0)
			}
			ui.Spacer(c)
			if a.agentActionButton(c.Part("open-diff"), i18n.Shared(lang, "desktop.agents.diff.open"), icons.GitCompare, true, "", false) {
				c.After(func() {
					a.openAgentChangedFileDiff(p, conversation, abs, agentChangedFiles(agentFileDir(p, conversation), conversation.transcript.Entries))
				})
			}
		})
		if !d.ready || len(d.preview) == 0 {
			return
		}
		ui.Divider(c).Background(tones.line)
		ui.Scroll(c.Part("diff-scroll")).Scrollbars().FillWidth().MaxHeight(maxHeight).PadY(4).Children(func() {
			for i, line := range d.preview {
				a.agentDiffLine(c.KeyInt(i), line)
			}
		})
		if d.previewTruncated {
			ui.Divider(c).Background(tones.line)
			ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.diff.truncated", map[string]string{
				"shown": strconv.Itoa(d.previewChanged), "total": strconv.Itoa(d.totalChanged),
			})).FontSize(agentStepFontSize - 1).Color(a.colors.Subtle).PadX(8).PadY(5).Ellipsis().FillWidth()
		}
	})
}

// agentDiffLine declares a line of a change's preview: tinted and marked + when added, - when
// removed, plain when unchanged, and a quiet ellipsis where lines are left out.
func (a *App) agentDiffLine(c ui.C, line core.GitDiffLine) {
	size := float32(agentCommandFontSize - 0.5)
	if line.LineType == agentDiffGap {
		ui.Text(c, "⋯").FontSize(size).Mono().Color(a.colors.Subtle).PadX(8).Height(size * 1.5)
		return
	}
	mark, color, row := " ", a.colors.Text, ui.Row(c).FillWidth().PadX(8).Gap(6)
	switch line.LineType {
	case "added":
		mark, color = "+", a.colors.Success
		row = row.Background(a.colors.Success.WithAlpha(diffTint))
	case "removed":
		mark, color = "-", a.colors.Deleted
		row = row.Background(a.colors.Deleted.WithAlpha(diffTint))
	}
	text := strings.ReplaceAll(strings.TrimRight(line.Content, "\r\n"), "\t", "    ")
	row.Children(func() {
		ui.Text(c, mark).FontSize(size).LineHeight(size * 1.5).Mono().Color(color).Shrink(0)
		ui.Text(c, text).FontSize(size).LineHeight(size * 1.5).Mono().Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
	})
}

// agentPermissionDiff declares the change a permission request would make, under the call it
// asks for: a toggle that shows or hides the preview, with the lines added and deleted. A small
// change shows at once; the user's toggle overrides that.
func (a *App) agentPermissionDiff(c ui.C, p *project, lang i18n.Language, conversation *agentConversation, call agents.Entry) {
	d := a.ensureAgentEntryDiff(p, conversation, call)
	if d == nil || d.failed {
		return
	}
	shown, set := conversation.expandedDiff[call.Serial]
	if !set {
		shown = d.ready && d.file.Additions+d.file.Deletions <= agentDiffAutoShown
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		label := i18n.Shared(lang, "desktop.agents.diff.showPreview")
		if shown {
			label = i18n.Shared(lang, "desktop.agents.diff.hidePreview")
		}
		ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			head := a.agentRowHead(c.Part("diff-toggle"), label).Height(agentStepHeight).PadSides(0, 6, 0, 6)
			head.Children(func() {
				ui.Icon(c, icons.GitCompare).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
				ui.Text(c, label).FontSize(agentStepFontSize).Color(a.colors.Subtle).Shrink(0)
				if d.ready {
					a.agentDiffCounts(c, d.file.Additions, d.file.Deletions)
				}
				a.agentChevron(c, shown, 11)
			})
			if head.Clicked() {
				serial, next := call.Serial, !shown
				c.After(func() {
					if conversation.expandedDiff == nil {
						conversation.expandedDiff = map[uint64]bool{}
					}
					conversation.expandedDiff[serial] = next
				})
			}
		})
		if shown {
			a.agentToolDiffPreview(c.Part("diff"), p, lang, conversation, call, d, agentPermissionDiffHeight)
		}
	})
}

// openAgentChangedFileDiff opens the change of an agent to the file at absPath in a Diff tab,
// stepping through allAbsPaths: the working tree's change when Git lists the file, else Core's
// comparison of the last change a tool call carried for each file. A file neither knows opens in
// the editor instead, and it reports false.
func (a *App) openAgentChangedFileDiff(p *project, conversation *agentConversation, absPath string, allAbsPaths []string) bool {
	if p == nil || conversation == nil || absPath == "" {
		return false
	}
	absPath = filepath.Clean(absPath)
	if p.remote == nil {
		if repoRoot := p.git.repositoryRoot(p.root); repoRoot != "" {
			if opened, found := a.openAgentWorkingDiff(p, repoRoot, absPath, allAbsPaths); found {
				return opened
			}
		}
	}
	if a.openAgentSavedDiff(p, conversation, absPath, allAbsPaths) {
		return true
	}
	a.openAgentFile(p, absPath, 0)
	return false
}

// openAgentWorkingDiff opens the working tree's change to absPath in the repository at repoRoot,
// stepping through the changes Git lists of allAbsPaths, else through all of its changes. found
// says Git lists the file.
func (a *App) openAgentWorkingDiff(p *project, repoRoot, absPath string, allAbsPaths []string) (opened, found bool) {
	byPath := map[string]core.GitChange{}
	for _, change := range p.git.status.Changes {
		if strings.HasSuffix(change.Path, "/") {
			continue
		}
		byPath[filepath.Clean(filepath.Join(repoRoot, filepath.FromSlash(change.Path)))] = change
	}
	target, found := byPath[absPath]
	if !found {
		return false, false
	}
	var matched []core.GitChange
	seen := map[string]bool{}
	collect := func(path string) {
		path = filepath.Clean(path)
		if change, ok := byPath[path]; ok && !seen[path] {
			seen[path] = true
			matched = append(matched, change)
		}
	}
	for _, path := range allAbsPaths {
		collect(path)
	}
	collect(absPath)
	if len(matched) == 0 {
		matched = a.changeSiblings(p, repoRoot)
	}
	return a.openWorkingDiff(p, repoRoot, target, matched, true, surfaceButton) != nil, true
}

// agentDiffJob is a file change a saved Diff tab needs Core to compare first.
type agentDiffJob struct {
	index            int
	oldText, newText string
}

// openAgentSavedDiff opens Core's comparison of the last change a tool call of conversation
// carried for absPath in a read-only Diff tab, which steps through the last changes to
// allAbsPaths. Comparisons already made are reused; the others are made first, away from the
// window thread. It reports whether it had a change to show.
func (a *App) openAgentSavedDiff(p *project, conversation *agentConversation, absPath string, allAbsPaths []string) bool {
	comparer, compares := a.kernel.(historyComparer)
	if _, reviews := a.reviewKernel(); !compares || !reviews {
		return false
	}
	dir := agentFileDir(p, conversation)
	latest := map[string]agents.Entry{}
	for _, entry := range conversation.transcript.Entries {
		if entry.Kind == agents.EntryTool && entry.Diff != nil && entry.Diff.Path != "" {
			latest[filepath.Clean(agentFilePath(dir, entry.Diff.Path))] = entry
		}
	}
	if _, ok := latest[absPath]; !ok {
		return false
	}
	var (
		files   []core.GitDiffFile
		changes []core.GitChange
		jobs    []agentDiffJob
		target  int
	)
	// The tab steps through the files in the order the conversation changed them.
	paths := allAbsPaths
	if agentPathIndex(paths, absPath) < 0 {
		paths = append([]string{absPath}, paths...)
	}
	seen := map[string]bool{}
	for _, path := range paths {
		path = filepath.Clean(path)
		entry, ok := latest[path]
		if !ok || seen[path] {
			continue
		}
		seen[path] = true
		if path == absPath {
			target = len(files)
		}
		file := core.GitDiffFile{Path: agentDiffPath(p, path), Status: agentDiffStatus(entry.Diff.OldText == nil), Lines: []core.GitDiffLine{}, Rows: []core.GitDiffRow{}}
		if d := conversation.diffs[entry.Serial]; d != nil && d.ready && d.source == entry.Diff {
			file = d.file
		} else {
			job := agentDiffJob{index: len(files), newText: entry.Diff.NewText}
			if entry.Diff.OldText != nil {
				job.oldText = *entry.Diff.OldText
			}
			jobs = append(jobs, job)
		}
		files = append(files, file)
		changes = append(changes, core.GitChange{Path: file.Path, Status: file.Status, Worktree: true})
	}
	session := conversation.transcript.Session
	lang := a.language()
	before, after := i18n.Shared(lang, "desktop.agents.diff.before"), i18n.Shared(lang, "desktop.agents.diff.after")
	show := func(a *App, files []core.GitDiffFile) {
		saved := &savedSource{before: before, after: after, files: files}
		if a.showDiff(p, p.root, "agent:"+session, changes[target], changes, diffOrigin{saved: saved}) != nil {
			a.performed("agents.openDiff", surfaceButton)
		}
	}
	if len(jobs) == 0 {
		show(a, files)
		return true
	}
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		for _, job := range jobs {
			compared, err := comparer.CompareTexts(ctx, job.oldText, job.newText)
			if err != nil {
				return func(a *App) { a.operationFailed("agents_diff", err) }
			}
			file := &files[job.index]
			file.Lines, file.Rows, file.Additions, file.Deletions = compared.Lines, compared.Rows, compared.Additions, compared.Deletions
		}
		return func(a *App) { show(a, files) }
	})
	return true
}

// agentPathIndex is the index of path among paths, compared clean, -1 when it is not there.
func agentPathIndex(paths []string, path string) int {
	for i, each := range paths {
		if filepath.Clean(each) == path {
			return i
		}
	}
	return -1
}
