package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// Until the user drags its right border, the popover is as wide as the text, so that long lines
	// and subjects show as much as they can. lineHistoryNarrowest is what a narrow editor, such as
	// one beside its preview, still gets: the popover then reaches over what is next to it.
	// lineHistoryWidest only holds on a very wide editor.
	lineHistoryNarrowest = 680
	lineHistoryWidest    = 1200
	// lineHistoryMinWidth is the narrowest a drag makes it.
	lineHistoryMinWidth = 400
	lineHistoryPadding  = 4
	// lineHistoryMaxHeight is about ten one-line commits; more of them scroll.
	lineHistoryMaxHeight = 260
	lineHistoryRowHeight = 24
	// lineHistoryPreviewRows is the most uncommitted lines the popover shows above the commits.
	lineHistoryPreviewRows = 3
	lineHistoryNumberWidth = 30
	lineHistorySignWidth   = 16
	// lineHistoryTextLimit is the most bytes of a line the popover lays out: it shows a line from
	// lineHistoryCut on and cuts the rest at its edge.
	lineHistoryTextLimit = 400
	// lineHistoryPreviewPercent is the most of a commit's row its change takes.
	lineHistoryPreviewPercent = 50
	// lineHistoryColumnEms is the width of a column of the code face, in its font size.
	lineHistoryColumnEms = 0.6
)

// lineHistoryAnchorTop is the top of the last traced line in d, under which the popover stands.
func (h *lineHistoryState) lineHistoryAnchorTop(d *document) (float32, bool) {
	if !h.open || d == nil || h.doc != d.id || d.lastArea.Height <= 0 || d.view.LineHeight() <= 0 {
		return 0, false
	}
	return d.view.LineTop(h.end - 1), true
}

// lineHistoryOverlay declares the line history as a popover in the text, under the traced lines:
// a line for the uncommitted edit, then a line for each commit, newest first. It takes no room
// from the editor. State and the trace are in gitlinehistory.go.
func (a *App) lineHistoryOverlay(p *project) {
	if p == nil || !p.lineHistory.open {
		return
	}
	h := &p.lineHistory
	d := p.docs.find(h.doc)
	if d == nil || p.selectedDocument(d.group) != d || d.view.Revision() != h.revision {
		a.closeLineHistory(p)
		return
	}
	top, ok := h.lineHistoryAnchorTop(d)
	if !ok {
		return
	}
	h.anchorTop = top
	area := d.lastArea
	left := max(area.X, d.view.TextLeft()-9)
	top = min(max(top, area.Y), area.Bottom()-1)
	// The next line's top, so that every row of a wrapped line stays uncovered.
	bottom := min(max(d.view.LineTop(h.end), h.anchorTop+d.view.LineHeight(), top+1), area.Bottom())
	fallback := min(max(area.Right()-left-popoverResizeMargin, lineHistoryNarrowest), lineHistoryWidest)
	resize := &a.lineHistoryResize
	if left != resize.anchorX && !resize.active {
		// The text moved, as beside a tool window that opened: the popover goes with it.
		resize.placed = false
	}
	a.chosenSize(layoutLineHistoryWidth, &a.lineHistoryWidth, resize.active)
	width, offset := resize.layout(ui.PageBounds(), &a.lineHistoryWidth, fallback, lineHistoryMinWidth)
	h.columns = int(width / (a.theme.Metrics.FontSizeS * lineHistoryColumnEms))
	var anchor ui.Box
	ui.Part("line-history-anchor")
	ui.Stack().Fill().Children(func() {
		anchor = ui.Row().Absolute().Left(left).Top(top).Width(width).Height(bottom - top).
			Draw(resize.recordAnchor)
	})
	spec := ui.PopoverSpec{
		Side: components.PopoverBottom, Align: ui.Start, AlignOffset: offset, Offset: 2, Width: width,
		Margin: popoverResizeMargin, Padding: lineHistoryPadding, Instant: true, KeepOpenOnAnchor: true,
	}
	open := true
	ui.Key("line-history")
	ui.Popover(anchor, &open, spec, func() {
		ui.Column().FillWidth().Draw(resize.recordPanel).Children(func() {
			a.drawLineHistory(p, h)
			ui.Part("resize")
			resize.handle(a.text.Panel.Resize, lineHistoryPadding, a.theme.Ring)
		})
	})
	if !open {
		a.closeLineHistory(p)
	}
}

// drawLineHistory declares what the popover holds.
func (a *App) drawLineHistory(p *project, h *lineHistoryState) {
	lang := a.language()
	switch {
	case h.busy:
		ui.Row().FillWidth().Height(lineHistoryRowHeight).Items(ui.Center).PadX(6).Children(func() {
			a.lineHistoryNote(i18n.Shared(lang, "desktop.lineHistory.loading"))
		})
		return
	case h.err != "":
		ui.Part("failure")
		ui.Row().FillWidth().Items(ui.Center).Gap(8).PadX(6).PadY(2).Children(func() {
			ui.Paragraph(i18n.SharedFormat(lang, "desktop.lineHistory.failed", map[string]string{"reason": h.err}), 4).
				FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Grow(1).Shrink(1).MinWidth(0)
			ui.Part("retry")
			if ui.Button(i18n.Shared(lang, "desktop.lineHistory.retry")).Outline().Small().Shrink(0).Clicked() {
				ui.After(func() { a.retryLineHistory(p) })
			}
		})
		return
	}
	ui.Part("answer")
	ui.Scroll().Scrollbars().FillWidth().MaxHeight(lineHistoryMaxHeight).Children(func() {
		ui.Column().FillWidth().Children(func() {
			a.drawLineHistoryHead(p, h)
			for i, commit := range h.history.Commits {
				ui.KeyInt(i)
				a.drawLineHistoryCommit(p, h, commit)
			}
			if h.history.Truncated {
				a.lineHistoryNote(i18n.Shared(lang, "desktop.lineHistory.truncated"))
			}
		})
	})
}

// drawLineHistoryHead declares what stands over the commits: the uncommitted change, and the
// lines without a history and why.
func (a *App) drawLineHistoryHead(p *project, h *lineHistoryState) {
	lang := a.language()
	small := a.theme.Metrics.FontSizeS
	history := &h.history
	if rows := history.LocalChanges.Rows; len(rows) > 0 {
		ui.Part("local")
		ui.Row().FillWidth().Items(ui.Start).Gap(8).PadX(6).PadY(3).Radius(4).Background(a.colors.Accent.WithAlpha(0.08)).Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.lineHistory.uncommitted")).FontSize(small).Color(a.colors.Accent).Shrink(0)
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				for i, row := range rows {
					if i == lineHistoryPreviewRows {
						ui.Text("…").FontSize(small).Color(a.colors.Subtle)
						break
					}
					a.drawLineHistoryChange(row, h.previewColumns())
				}
			})
			if len(history.RewrittenLines) > 0 && len(history.Commits) > 0 {
				ui.Text(i18n.Shared(lang, "desktop.lineHistory.beforeEdit")).FontSize(small).Color(a.colors.Subtle).Shrink(0)
			}
		})
	}
	inserted := unmappedLinesOf(history.UnmappedLines, "new", "")
	ambiguous := unmappedLinesOf(history.UnmappedLines, "unreliable", "ambiguous")
	dissimilar := unmappedLinesOf(history.UnmappedLines, "unreliable", "dissimilar")
	if inserted != "" || ambiguous != "" || dissimilar != "" {
		ui.Part("notes")
		ui.Row().FillWidth().Items(ui.Center).Gap(8).PadX(6).PadY(3).Children(func() {
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				if inserted != "" {
					a.lineHistoryNote(i18n.SharedFormat(lang, "desktop.lineHistory.inserted", map[string]string{"lines": inserted}))
				}
				if ambiguous != "" {
					a.lineHistoryNote(i18n.SharedFormat(lang, "desktop.lineHistory.ambiguous", map[string]string{"lines": ambiguous}))
				}
				if dissimilar != "" {
					a.lineHistoryNote(i18n.SharedFormat(lang, "desktop.lineHistory.dissimilar", map[string]string{"lines": dissimilar}))
				}
			})
			if ambiguous != "" || dissimilar != "" {
				ui.Part("file-history")
				if ui.Button(i18n.Shared(lang, "desktop.lineHistory.fileHistory")).Link().Small().PadX(0).Shrink(0).Clicked() {
					ui.After(func() { a.lineHistoryFileHistory(p) })
				}
			}
		})
	}
	// The notes already say why there is nothing to list.
	if len(history.Commits) == 0 && len(history.UnmappedLines) == 0 {
		a.lineHistoryNote(i18n.Shared(lang, "desktop.lineHistory.empty"))
	}
}

// lineHistoryNote declares small secondary text.
func (a *App) lineHistoryNote(text string) {
	ui.Paragraph(text, 4).FillWidth().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
}

// drawLineHistoryCommit declares a commit on one line: what it changed, its subject, author, date
// and hash. A click opens the lines around the change under it.
func (a *App) drawLineHistoryCommit(p *project, h *lineHistoryState, commit core.LineHistoryCommit) {
	lang := a.language()
	small := a.theme.Metrics.FontSizeS
	detail := h.details[commit.Hash]
	expanded := detail != nil && detail.open
	hash := shortHash(commit.Hash)
	ui.Column().FillWidth().Children(func() {
		label, chevron := i18n.SharedFormat(lang, "desktop.lineHistory.expand", map[string]string{"commit": hash}), icons.ChevronRight
		if expanded {
			label, chevron = i18n.SharedFormat(lang, "desktop.lineHistory.collapse", map[string]string{"commit": hash}), icons.ChevronDown
		}
		open := expanded
		ui.Part("row")
		row := ui.DisclosureBase(&open, label).FillWidth().Height(lineHistoryRowHeight).Items(ui.Center).Gap(8).PadX(6).Radius(4).
			Hover(ui.Look{}.Background(a.colors.Hover)).
			Focus(ui.Look{}.Ring(2, a.theme.Ring))
		row.Children(func() {
			ui.Icon(chevron).Size(10, 10).Color(a.colors.Subtle).Shrink(0)
			if rows := commit.Changes.Rows; len(rows) > 0 {
				ui.Row().Items(ui.Center).Gap(4).MaxWidthPercent(lineHistoryPreviewPercent).Shrink(1).MinWidth(0).Clip().Children(func() {
					a.drawLineHistoryChange(rows[min(max(commit.Changes.PrimaryRow, 0), len(rows)-1)], h.previewColumns())
					if len(rows) > 1 {
						ui.Text("…").FontSize(small).Color(a.colors.Subtle).Shrink(0)
					}
				})
			}
			ui.Text(commit.Subject).FontSize(small).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(60)
			ui.Text(truncateBlameAuthor(commit.AuthorName, 16)).FontSize(small).Color(a.colors.Subtle).Shrink(0)
			ui.Text(formatBlameDate(commit.AuthorTime)).FontSize(small).Color(a.colors.Subtle).Shrink(0)
			ui.Text(hash).Mono().FontSize(small).Color(a.colors.Accent).Shrink(0)
		})
		if row.Changed() {
			ui.After(func() { a.toggleLineHistoryCommit(p, commit) })
		}
		if !expanded {
			return
		}
		rows, truncated := commit.Changes.Rows, commit.Changes.Truncated
		if len(detail.rows) > 0 {
			rows, truncated = detail.rows, detail.truncated
		}
		ui.Part("context")
		ui.Column().FillWidth().PadX(6).PadY(4).Gap(4).Children(func() {
			ui.Column().FillWidth().Radius(4).Background(a.colors.Editor).Clip().Children(func() {
				for _, row := range rows {
					a.drawLineHistoryRow(row, h.contextColumns())
				}
			})
			if truncated {
				a.lineHistoryNote(i18n.Shared(lang, "desktop.lineHistory.changesTruncated"))
			}
			if detail.err != "" {
				ui.Paragraph(detail.err, 3).FillWidth().FontSize(small).Color(a.theme.Danger)
			}
			ui.Part("diff")
			if ui.Button(i18n.Shared(lang, "desktop.lineHistory.openDiff")).Link().Small().PadX(0).Clicked() {
				ui.After(func() { a.openLineHistoryCommit(p, commit) })
			}
		})
	})
}

// drawLineHistoryChange declares a changed row on one line of about columns and without
// indentation: the old text before the new one where they differ, the new text alone when they
// differ in several places. A line too long for it starts shortly before its first change.
func (a *App) drawLineHistoryChange(row core.GitDiffRow, columns int) {
	palette := a.diffPalette()
	ui.Row().Items(ui.Center).Shrink(1).MinWidth(0).Clip().Children(func() {
		if before, removed, added, after, ok := lineHistoryInline(row); ok {
			before = strings.TrimLeft(before, " \t")
			arrow := ""
			if removed != "" && added != "" {
				arrow = " → "
			}
			if cut := lineHistoryCut(before+removed+arrow+added+after, len(before), len(before)+len(removed)+len(arrow)+len(added), columns); cut > 0 {
				a.lineHistoryGap()
				before = before[cut:]
			}
			a.lineHistoryCode(before)
			if removed != "" {
				a.lineHistoryWord(removed, palette.removed).Strike()
			}
			if arrow != "" {
				a.lineHistoryCode(arrow)
			}
			if added != "" {
				a.lineHistoryWord(added, palette.added)
			}
			a.lineHistoryCode(after)
			return
		}
		sign, text, changes, color := "+ ", row.Right, row.RightChanges, palette.added
		if row.Kind == "removal" {
			sign, text, changes, color = "- ", row.Left, nil, palette.removed
		}
		at := len(text) - len(strings.TrimLeft(text, " \t"))
		if row.Kind == "changed" && len(changes) > 0 {
			stretch := utf16ByteOffsets(text, changes[0][:])
			at += lineHistoryCut(text[at:], max(stretch[0]-at, 0), max(stretch[1]-at, 0), columns)
		}
		if at > 0 && strings.TrimLeft(text[:at], " \t") != "" {
			sign += "…"
		}
		a.lineHistoryWord(sign+text[at:], color)
	})
}

// drawLineHistoryRow declares a row of a diff, a changed one as the old line over the new one.
func (a *App) drawLineHistoryRow(row core.GitDiffRow, columns int) {
	palette := a.diffPalette()
	switch row.Kind {
	case "changed":
		// Both lines start at the same place, so that what they share stays aligned. They are equal
		// up to the first change of either.
		var first *[2]int
		for _, changes := range [][][2]int{row.LeftChanges, row.RightChanges} {
			if len(changes) > 0 && (first == nil || changes[0][0] < first[0]) {
				first = &changes[0]
			}
		}
		from := 0
		if first != nil {
			longer := row.Left
			if len(row.Right) > len(longer) {
				longer = row.Right
			}
			stretch := utf16ByteOffsets(longer, first[:])
			from = lineHistoryCut(longer, stretch[0], stretch[1], columns)
			if from > len(row.Left) || from > len(row.Right) || row.Left[:from] != row.Right[:from] {
				from = 0
			}
		}
		a.drawLineHistoryLine(row.OldLine, "-", row.Left, from, row.LeftChanges, &palette.removed)
		a.drawLineHistoryLine(row.NewLine, "+", row.Right, from, row.RightChanges, &palette.added)
	case "removal":
		a.drawLineHistoryLine(row.OldLine, "-", row.Left, 0, nil, &palette.removed)
	case "addition":
		a.drawLineHistoryLine(row.NewLine, "+", row.Right, 0, nil, &palette.added)
	case "context":
		a.drawLineHistoryLine(row.NewLine, " ", row.Text(), 0, nil, nil)
	}
}

// drawLineHistoryLine declares one line of code from the byte from on, tinted when it changed,
// with its changed stretches tinted once more.
func (a *App) drawLineHistoryLine(number *int, sign, text string, from int, changes [][2]int, color *gfx.Color) {
	line := ui.Row().FillWidth().Items(ui.Center).PadX(4).Clip()
	if color != nil {
		line.Background(color.WithAlpha(diffTint))
	}
	line.Children(func() {
		ui.Text(lineNumber(number)).Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Width(lineHistoryNumberWidth).Shrink(0)
		ui.Text(sign).Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Width(lineHistorySignWidth).Shrink(0)
		if from > 0 {
			a.lineHistoryGap()
		}
		cuts := make([]int, 0, 2*len(changes))
		for _, c := range changes {
			cuts = append(cuts, c[0], c[1])
		}
		offsets := utf16ByteOffsets(text, cuts)
		at, limit := from, from+lineHistoryTextLimit
		for i := 0; i < len(offsets) && at < limit; i += 2 {
			a.lineHistoryCode(text[at:offsets[i]])
			a.lineHistoryWord(text[offsets[i]:offsets[i+1]], *color)
			at = offsets[i+1]
		}
		if at < limit {
			a.lineHistoryCode(text[at:])
		}
	})
}

// lineHistoryGap declares the mark for the start of a line that is left out.
func (a *App) lineHistoryGap() {
	ui.Text("…").Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
}

// lineHistoryCode declares a stretch of code. A row of a file with CRLF line ends keeps its CR.
func (a *App) lineHistoryCode(text string) ui.Box {
	text = strings.TrimSuffix(text, "\r")
	if len(text) > lineHistoryTextLimit {
		text = strings.ToValidUTF8(text[:lineHistoryTextLimit], "")
	}
	return ui.Text(strings.ReplaceAll(text, "\t", "    ")).Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Shrink(0)
}

// lineHistoryWord declares a changed stretch of code on a tint of color.
func (a *App) lineHistoryWord(text string, color gfx.Color) ui.Box {
	return a.lineHistoryCode(text).Background(color.WithAlpha(2 * diffTint)).Radius(3)
}
