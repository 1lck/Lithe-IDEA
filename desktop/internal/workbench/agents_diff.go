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

const (
	agentDiffLineHeight float32 = 17.7
	agentDiffLineSize   float32 = 11.5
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
	sidebarHunks     []agentSidebarHunk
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
			hunks := agentSidebarHunks(file.Lines)
			return func(a *App) {
				if request.conversation.diffs[request.serial] != d || d.sig != request.sig {
					return
				}
				d.loading = false
				if sidebar := request.conversation.sidebarDiff; sidebar != nil {
					sidebar.dirty = true
				}
				if err != nil {
					if !errors.Is(err, context.Canceled) {
						a.backgroundFailed("agents_diff", err)
					}
					d.failed = true
					return
				}
				file.Path, file.Status = request.path, agentDiffStatus(request.added)
				d.file, d.ready, d.sidebarHunks = file, true, hunks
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
func (a *App) agentDiffCounts(added, deleted int) {
	ui.Row().Gap(4).Items(ui.Center).Shrink(0).Children(func() {
		ui.Text("+" + strconv.Itoa(added)).FontSize(11).Mono().Color(a.agentTokens().successText).Shrink(0)
		ui.Text("-" + strconv.Itoa(deleted)).FontSize(11).Mono().Color(a.agentTokens().dangerText).Shrink(0)
	})
}

// agentToolDiffPreview declares the preview of a tool call's file change in a card: how many
// lines it added and deleted, a button that opens the change in a Diff tab, and the changed lines
// with a little context, scrolled within maxHeight.
func (a *App) agentToolDiffPreview(p *project, lang i18n.Language, conversation *agentConversation, entry agents.Entry, d *agentEntryDiff, maxHeight float32) {
	if d == nil || d.failed || entry.Diff == nil {
		return
	}
	tones := a.agentTokens()
	canvas := a.agentCanvas(conversation)
	abs := filepath.Clean(agentFilePath(agentFileDir(p, conversation), entry.Diff.Path))
	layout := agentLayoutAt()
	// Prototype CSS 1564–1577 shows the mode toggle from a 740px Agent root.
	wide := layout == agentLayoutTab || layout == agentLayoutWide
	collapsed := conversation.diffCollapsed[entry.Serial]
	split := wide && !conversation.diffUnified[entry.Serial]
	ui.Part("diff-card")
	ui.Column().FillWidth().Radius(agentRadiusMD).Border(1, tones.border).Background(tones.elevated).Clip().Children(func() {
		ui.Row().FillWidth().Height(35).PadSides(6, 10, 6, 10).Gap(8).Items(ui.Center).Background(tones.surface).DrawOver(func(dc *ui.DrawContext) {
			dc.Canvas.Fill(gfx.Rect{X: dc.Rect.X, Y: dc.Rect.Y + dc.Rect.Height - 1, Width: dc.Rect.Width, Height: 1}, tones.borderSubtle)
		}).Children(func() {
			label := i18n.Shared(lang, "desktop.agents.stream2.diffToggle")
			ui.Part("toggle")
			toggle := ui.ButtonBase(label).Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Justify(ui.Start).Tooltip(label)
			toggle.Children(func() {
				chevron := icons.ChevronDown
				if collapsed {
					chevron = icons.ChevronRight
				}
				ui.Icon(chevron).Size(11, 11).Color(tones.textMuted).Shrink(0)
				a.agentFileBadgeBox(entry.Diff.Path)
				// Prototype CSS 1555–1559 shows the directory from a 500px Agent root.
				if layout != agentLayoutNarrow {
					if dir := filepath.Dir(agentShownPath(p, abs)); dir != "." {
						ui.Text(strings.TrimSuffix(filepath.ToSlash(dir), "/") + "/").FontSize(11).Mono().Color(tones.textMuted).Ellipsis().Shrink(1).MinWidth(0)
					}
				}
				ui.Text(filepath.Base(entry.Diff.Path)).FontSize(11.5).Weight(gfx.WeightMedium).Mono().Color(tones.textPrimary).Ellipsis().Shrink(1).MinWidth(0)
				if d.ready {
					a.agentDiffCounts(d.file.Additions, d.file.Deletions)
				} else {
					ui.Text(i18n.Shared(lang, "desktop.agents.diff.loading")).FontSize(11).Color(tones.textMuted).Shrink(1).MinWidth(0)
				}
			})
			if toggle.Clicked() {
				ui.After(func() { conversation.diffCollapsed = toggleKey(conversation.diffCollapsed, entry.Serial) })
			}
			ui.Row().Gap(4).Items(ui.Center).Shrink(0).Children(func() {
				if wide {
					ui.Part("view-mode")
					a.agentDiffModeToggle(lang, conversation, entry.Serial, split, canvas)
				}
				label := i18n.Shared(lang, "desktop.agents.diff.open")
				ui.Part("open-diff")
				open := ui.ButtonBase(label).Height(22).PadX(5).Radius(agentRadiusXS).
					Border(1, gfx.Color{}).Items(ui.Center).Justify(ui.Center).Hover(ui.Look{}.Background(tones.surfaceHover)).Tooltip(label)
				open.Children(func() {
					ink := tones.textSecondary
					if open.State().Hovered {
						ink = tones.textPrimary
					}
					ui.Icon(icons.GitCompare).Size(12, 12).Color(ink).Shrink(0)
				})
				if open.Clicked() {
					ui.After(func() { a.openAgentChangedFileDiff(p, conversation, abs, conversation.transcript.Files.Session) })
				}
			})
		})
		if collapsed || !d.ready || len(d.preview) == 0 {
			return
		}
		ui.Column().FillWidth().Background(canvas).Children(func() {
			ui.Row().FillWidth().Height(23.2).PadSides(3, 10, 3, 10).Background(tones.diffHunkBg).DrawOver(func(dc *ui.DrawContext) {
				dc.Canvas.Fill(gfx.Rect{X: dc.Rect.X, Y: dc.Rect.Y + dc.Rect.Height - 1, Width: dc.Rect.Width, Height: 1}, tones.borderSubtle)
			}).Children(func() { ui.Text(agentDiffHeader(d)).Height(16.2).FontSize(10.5).Mono().Color(tones.textMuted) })
			ui.Part("diff-scroll")
			scroll := ui.Scroll().Scrollbars().FillWidth().MaxHeight(maxHeight)
			if !split {
				scroll = scroll.Sideways()
			}
			scroll.Children(func() {
				lines := make([]core.GitDiffLine, 0, len(d.preview))
				for _, line := range d.preview {
					if line.LineType != "header" {
						lines = append(lines, line)
					}
				}
				if split {
					a.agentDiffSplitRows(lines)
					return
				}
				width := agentDiffNumberWidth(lines)
				signWidth := ui.Canvas().TextWidthStyle("+", gfx.TextStyle{Size: agentDiffLineSize, Mono: true}) + 4
				for i, line := range lines {
					ui.KeyInt(i)
					a.agentDiffUnifiedLine(line, width, signWidth)
				}
			})
		})
		if d.previewTruncated {
			ui.Divider().Background(tones.borderSubtle)
			ui.Text(i18n.SharedFormat(lang, "desktop.agents.diff.truncated", map[string]string{
				"shown": strconv.Itoa(d.previewChanged), "total": strconv.Itoa(d.totalChanged),
			})).FontSize(agentStepFontSize - 1).Color(a.colors.Subtle).PadX(8).PadY(5).Ellipsis().FillWidth()
		}
	})
}

// agentCanvas matches the conversation host's background, the --ide-canvas of CSS 984 and 1011.
func (a *App) agentCanvas(conversation *agentConversation) gfx.Color {
	if conversation.tab != 0 {
		return a.colors.Editor
	}
	return a.colors.Panel
}

func (a *App) agentDiffModeToggle(lang i18n.Language, conversation *agentConversation, serial uint64, split bool, canvas gfx.Color) {
	t := a.agentTokens()
	ui.Row().MarginSides(0, 3, 0, 0).Pad(1).Border(1, t.border).Radius(5).Background(canvas).Items(ui.Center).Children(func() {
		for i := range 2 {
			label := i18n.Shared(lang, "desktop.agents.diff.unified")
			if i == 1 {
				label = i18n.Shared(lang, "desktop.agents.diff.split")
			}
			modeSplit := i == 1
			ui.KeyInt(i)
			button := ui.ButtonBase(label).Height(19).PadX(6).Radius(3).Items(ui.Center)
			ink, weight := t.textSecondary, float32(gfx.WeightRegular)
			if split == modeSplit {
				button = button.Background(t.surfaceActive)
				ink, weight = t.textPrimary, gfx.WeightMedium
			}
			button.Children(func() { ui.Text(label).FontSize(10.5).Color(ink).Weight(weight).Shrink(0) })
			if button.Clicked() {
				ui.After(func() {
					if modeSplit {
						delete(conversation.diffUnified, serial)
						return
					}
					if conversation.diffUnified == nil {
						conversation.diffUnified = map[uint64]bool{}
					}
					conversation.diffUnified[serial] = true
				})
			}
		}
	})
}

func agentDiffNumber(line core.GitDiffLine) string {
	if line.NewLine != nil {
		return strconv.Itoa(*line.NewLine)
	}
	if line.OldLine != nil {
		return strconv.Itoa(*line.OldLine)
	}
	return ""
}

// agentDiffNumberWidth measures the longest displayed number once for the unified table.
func agentDiffNumberWidth(lines []core.GitDiffLine) float32 {
	var longest string
	for _, line := range lines {
		if num := agentDiffNumber(line); len(num) > len(longest) {
			longest = num
		}
	}
	return ui.Canvas().TextWidthStyle(longest, gfx.TextStyle{Size: agentDiffLineSize, Mono: true}) + 12
}

// agentDiffLine declares a standalone unified row. A preview shares measured columns across rows.
func (a *App) agentDiffLine(line core.GitDiffLine) {
	width := agentDiffNumberWidth([]core.GitDiffLine{line})
	signWidth := ui.Canvas().TextWidthStyle("+", gfx.TextStyle{Size: agentDiffLineSize, Mono: true}) + 4
	a.agentDiffUnifiedLine(line, width, signWidth)
}

func (a *App) agentDiffUnifiedLine(line core.GitDiffLine, numberWidth, signWidth float32) {
	t := a.agentTokens()
	if line.LineType == agentDiffGap {
		ui.Row().Height(agentDiffLineHeight).PadX(8).Items(ui.Center).Children(func() {
			ui.Text("⋯").FontSize(agentDiffLineSize).LineHeight(agentDiffLineHeight).Mono().Color(t.textMuted)
		})
		return
	}
	a.drawUnifiedDiffLine(line, agentDiffNumber(line), numberWidth, signWidth)
}

func (a *App) drawUnifiedDiffLine(line core.GitDiffLine, label string, numberWidth, signWidth float32) {
	t := a.agentTokens()
	mark, fill, numFill, ink := " ", gfx.Color{}, gfx.Color{}, t.editorGutterText
	switch line.LineType {
	case "added":
		mark, fill, numFill, ink = "+", t.diffAddBg, t.diffAddNum, t.successText
	case "removed":
		mark, fill, numFill, ink = "−", t.diffDelBg, t.diffDelNum, t.dangerText
	}
	text := agentDiffCode(line.Content)
	ui.Row().FillWidth().Height(agentDiffLineHeight).Background(fill).Items(ui.Stretch).Children(func() {
		a.agentDiffNumberCell(label, numberWidth, 6, numFill, ink, false)
		ui.Row().Width(signWidth).Shrink(0).PadX(2).Justify(ui.Center).Items(ui.Start).Children(func() {
			ui.Text(mark).FontSize(agentDiffLineSize).LineHeight(agentDiffLineHeight).Mono().Color(ink).Shrink(0)
		})
		width := ui.Canvas().TextWidthStyle(text, gfx.TextStyle{Size: agentDiffLineSize, Mono: true})
		ui.Text(text).Width(width + 16).PadX(8).FontSize(agentDiffLineSize).LineHeight(agentDiffLineHeight).Mono().Color(t.textPrimary).Shrink(0)
	})
}

func agentDiffCode(text string) string {
	return strings.ReplaceAll(strings.TrimRight(text, "\r\n"), "\t", "    ")
}

func (a *App) agentDiffNumberCell(number string, width, padding float32, fill, ink gfx.Color, middle bool) {
	t := a.agentTokens()
	ui.Row().Width(width).Shrink(0).PadX(padding).Background(fill).Justify(ui.End).Items(ui.Start).DrawOver(func(dc *ui.DrawContext) {
		r := dc.Rect
		dc.Canvas.Fill(gfx.Rect{X: r.X + r.Width - 1, Y: r.Y, Width: 1, Height: r.Height}, t.borderSubtle)
		if middle {
			dc.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y, Width: 1, Height: r.Height}, t.border)
		}
	}).Children(func() {
		ui.Text(number).FontSize(agentDiffLineSize).LineHeight(agentDiffLineHeight).Mono().Color(ink).Shrink(0)
	})
}

func (a *App) agentDiffSplitRows(lines []core.GitDiffLine) {
	row := 0
	for i := 0; i < len(lines); {
		if lines[i].LineType != "removed" && lines[i].LineType != "added" {
			if lines[i].LineType == agentDiffGap {
				ui.KeyInt(row)
				a.agentDiffLine(lines[i])
			} else {
				ui.KeyInt(row)
				a.agentDiffSplitPair(&lines[i], &lines[i])
			}
			i++
			row++
			continue
		}
		start := i
		for i < len(lines) && lines[i].LineType == "removed" {
			i++
		}
		middle := i
		for i < len(lines) && lines[i].LineType == "added" {
			i++
		}
		for pair := 0; pair < max(middle-start, i-middle); pair++ {
			var left, right *core.GitDiffLine
			if start+pair < middle {
				left = &lines[start+pair]
			}
			if middle+pair < i {
				right = &lines[middle+pair]
			}
			ui.KeyInt(row)
			a.agentDiffSplitPair(left, right)
			row++
		}
	}
}

func (a *App) agentDiffSplitPair(left, right *core.GitDiffLine) {
	ui.Row().FillWidth().MinHeight(agentDiffLineHeight).Items(ui.Stretch).Children(func() {
		a.agentDiffSplitCell(left, false)
		a.agentDiffSplitCell(right, true)
	})
}

func (a *App) agentDiffSplitCell(line *core.GitDiffLine, right bool) {
	t := a.agentTokens()
	fill, numberFill, ink := t.elevated.WithAlpha(0.45), gfx.Color{}, t.editorGutterText
	text, number := "", ""
	if line != nil {
		text, fill = agentDiffCode(line.Content), gfx.Color{}
		lineNumber := line.OldLine
		if right {
			lineNumber = line.NewLine
		}
		if lineNumber != nil {
			number = strconv.Itoa(*lineNumber)
		}
		switch line.LineType {
		case "removed":
			fill, numberFill, ink = t.diffDelBg, t.diffDelNum, t.dangerText
		case "added":
			fill, numberFill, ink = t.diffAddBg, t.diffAddNum, t.successText
		}
	}
	ui.Row().Basis(0).Grow(1).Shrink(1).MinWidth(0).Items(ui.Stretch).Background(fill).Children(func() {
		a.agentDiffNumberCell(number, 32, 5, numberFill, ink, right)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).PadX(7).Children(func() {
			ui.Paragraph(text, 0).FillWidth().FontSize(agentDiffLineSize).LineHeight(agentDiffLineHeight).
				Mono().OverflowWrap(ui.OverflowWrapAnywhere).Color(t.textPrimary)
		})
	})
}

func agentDiffHeader(d *agentEntryDiff) string {
	for _, line := range d.file.Lines {
		if line.LineType == "header" {
			return line.Content
		}
	}
	return ""
}

// agentPermissionDiff declares the change a permission request would make, under the call it
// asks for: a toggle that shows or hides the preview, with the lines added and deleted. A small
// change shows at once; the user's toggle overrides that.
func (a *App) agentPermissionDiff(p *project, lang i18n.Language, conversation *agentConversation, call agents.Entry) {
	d := a.ensureAgentEntryDiff(p, conversation, call)
	if d == nil || d.failed {
		return
	}
	shown, set := conversation.expandedDiff[call.Serial]
	if !set {
		shown = d.ready && d.file.Additions+d.file.Deletions <= agentDiffAutoShown
	}
	ui.Part("change")
	ui.Column().FillWidth().Gap(6).Children(func() {
		label := i18n.Shared(lang, "desktop.agents.diff.showPreview")
		if shown {
			label = i18n.Shared(lang, "desktop.agents.diff.hidePreview")
		}
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Part("diff-toggle")
			head := a.agentRowHead(label).Height(agentStepHeight).PadSides(0, 6, 0, 6)
			head.Children(func() {
				ui.Icon(icons.GitCompare).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
				ui.Text(label).FontSize(agentStepFontSize).Color(a.colors.Subtle).Shrink(0)
				if d.ready {
					a.agentDiffCounts(d.file.Additions, d.file.Deletions)
				}
				a.agentChevron(shown, 11)
			})
			if head.Clicked() {
				serial, next := call.Serial, !shown
				ui.After(func() {
					if conversation.expandedDiff == nil {
						conversation.expandedDiff = map[uint64]bool{}
					}
					conversation.expandedDiff[serial] = next
				})
			}
		})
		if shown {
			a.agentToolDiffPreview(p, lang, conversation, call, d, agentPermissionDiffHeight)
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
	return a.openWorkingDiff(p, repoRoot, target, matched, diffOrigin{treeOrder: true}, surfaceButton) != nil, true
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
