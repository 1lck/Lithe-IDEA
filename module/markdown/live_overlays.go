// Live-preview block overlays: interactive task checkboxes, floating code block
// language/copy/fullscreen bar, and clickable GitHub Alert type switcher.

package main

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

var alertKindsOrder = [...]string{"note", "tip", "important", "warning", "caution"}

func (w *previewWindow) declareLiveBlockDecorations(look windowLook) {
	v := w.sourceView
	l := w.live
	if w.mode != modePreview || v == nil || l == nil || w.liveTooLarge() || w.sourceArea.Width < 180 {
		return
	}
	w.declareEmptyDocPlaceholder(look)
	w.declareLiveTableBar(look)
	firstVis, lastVis, ok := v.VisibleLineRange()
	if !ok {
		return
	}
	textLeft := v.TextLeft()
	if textLeft <= 0 {
		return
	}
	src := v.TextSnapshot()
	lines := src.LineCount()
	c := look.Colors
	startIdx := l.lowerBound(firstVis)
	for i := startIdx; i < len(l.blocks); i++ {
		b := l.blocks[i]
		if b.first > lastVis {
			break
		}
		if b.first < w.fmLines || b.first >= lines || !v.DocBlockRendered(b.first) {
			continue
		}
		top := v.LineTop(b.first)
		if top < w.sourceArea.Y-4 || top > w.sourceArea.Bottom()-18 {
			continue
		}
		switch b.kind {
		case markdown.Item:
			if p, ok := v.DocProjectionAt(b.first).(*inlineProjection); ok && p.task && p.prefixRevealed() {
				continue
			}
			w.declareLiveTaskCheckbox(b, top, textLeft, src, look)
		case markdown.Code:
			w.declareLiveCodeOverlay(b, top, src, look)
		default:
			rawFirst := strings.TrimSuffix(src.Line(b.first), "\r")
			if kind, isAlert := parseAlertTag(rawFirst); isAlert && !w.isReadOnly() {
				w.declareLiveAlertBadge(b.first, kind, top, c)
			}
		}
	}
}

func (w *previewWindow) declareLiveTaskCheckbox(b liveBlock, top, textLeft float32, src interface {
	Line(int) string
}, look windowLook) {
	raw := strings.TrimSuffix(src.Line(b.first), "\r")
	m := taskLineRe.FindStringSubmatchIndex(raw)
	if m == nil {
		return
	}
	checked := raw[m[4]:m[5]] == "x" || raw[m[4]:m[5]] == "X"
	ro := w.isReadOnly()
	quoteDepth := countLeadingQuotes(raw)
	c := look.Colors
	lineH := max(w.sourceView.LineHeight(), 20)
	// Cover Viva's list bullet dot (markdownListStep=20, markdownQuoteStep=14) cleanly
	// while keeping a comfortable gap before the task text.
	x := textLeft + float32(b.level)*20 + float32(quoteDepth)*14
	y := top + max((lineH-20)*0.5, 0)
	if x+22 > w.sourceArea.Right() {
		return
	}
	boxRect := ui.Rect{X: x, Y: y, Width: 22, Height: 20}
	ui.Key("live-task-" + strconv.Itoa(b.first))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: boxRect}).Background(c.Editor).Children(func() {
		label := tr(w.lang, "block.toggleTask")
		tip := tr(w.lang, "block.taskUnchecked")
		if checked {
			tip = tr(w.lang, "block.taskChecked")
		}
		if ro {
			label = tr(w.lang, "block.toggleTaskReadOnly")
			tip = label
		}
		ui.Row().Fill().Center().Children(func() {
			btn := ui.ButtonBase(label).Size(15, 15).Center().Radius(4).Disabled(ro).
				Focus(ui.Look{}.Ring(2, c.Accent)).
				Tooltip(tip)
			if !ro {
				btn = btn.Hover(ui.Look{}.Background(c.Hover))
			}
			if checked {
				btn = btn.Background(c.Accent)
			} else {
				btn = btn.Background(c.Editor).Border(1.2, c.Subtle)
			}
			btn.Children(func() {
				if checked {
					ui.Icon(icons.Check).Size(11, 11).Color(c.Editor)
				}
			})
			if !ro && btn.Clicked() {
				w.toggleTaskOnLine(b.first)
			}
		})
	})
}

func countLeadingQuotes(raw string) int {
	depth := 0
	s := strings.TrimLeft(raw, " \t")
	for strings.HasPrefix(s, ">") {
		depth++
		s = strings.TrimLeft(s[1:], " \t")
	}
	return depth
}

func (w *previewWindow) declareLiveCodeOverlay(b liveBlock, top float32, src interface {
	Line(int) string
	LineCount() int
}, look windowLook) {
	rawFirst := strings.TrimSuffix(src.Line(b.first), "\r")
	_, _, info, _, ok := parseFenceLine(rawFirst)
	if !ok {
		return
	}
	rawLang := ""
	if fields := strings.Fields(info); len(fields) > 0 {
		rawLang = fields[0]
	}
	lang := trimCodeDisplayLanguage(rawLang, tr(w.lang, "code.plain"))
	switch strings.ToLower(rawLang) {
	case "mermaid", "math", "tex", "latex":
		return
	}
	bodyLast := min(b.last, src.LineCount()-1)
	var body strings.Builder
	for ln := b.first + 1; ln < bodyLast; ln++ {
		if body.Len() > 0 {
			body.WriteByte('\n')
		}
		body.WriteString(strings.TrimSuffix(src.Line(ln), "\r"))
	}
	codeText := body.String()
	c := look.Colors
	bounds, ok := w.sourceView.DocBlockBounds(b.first)
	if !ok || bounds.Width < 120 || bounds.Y < w.sourceArea.Y-4 || bounds.Y+liveCodeHeaderHeight > w.sourceArea.Bottom() {
		return
	}
	headerRect := ui.Rect{
		X:      bounds.X + 1,
		Y:      bounds.Y + 1,
		Width:  bounds.Width - 2,
		Height: liveCodeHeaderHeight - 1,
	}
	ui.Key("live-code-" + strconv.Itoa(b.first))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: headerRect}).
		Radius(4).Background(c.Panel).PadSides(0, 6, 0, 6).Children(func() {
		ui.Row().Fill().Gap(4).Items(ui.Center).Children(func() {
			if w.isReadOnly() {
				ui.Text(lang).Mono().FontSize(11.5).Weight(gfx.WeightMedium).Color(c.Subtle).Ellipsis().Shrink(1)
			} else {
				langLabel := tr(w.lang, "code.language")
				langOpen := w.codeLangOpen && w.codeLangLine == b.first
				ui.Part("live-code-lang")
				langBtn := ui.ButtonBase(langLabel).Height(22).PadX(6).Shrink(0).Radius(4).
					Hover(ui.Look{}.Background(c.Hover)).
					Pressed(ui.Look{}.Background(c.Active)).
					Focus(ui.Look{}.Ring(2, c.Accent)).
					Tooltip(langLabel)
				if langOpen {
					langBtn = langBtn.Background(c.Active)
				}
				langBtn.Children(func() {
					ui.Row().Items(ui.Center).Gap(4).Children(func() {
						ui.Text(lang).Mono().FontSize(11.5).Weight(gfx.WeightMedium).Color(c.Subtle).Shrink(0)
						ui.Icon(icons.ChevronDown).Size(11, 11).Color(c.Subtle)
					})
				})
				if langBtn.Clicked() {
					if langOpen {
						w.codeLangOpen = false
					} else {
						w.codeLangOpen = true
						w.codeLangLine = b.first
						w.codeLangInput.SetText("")
					}
					w.wakes.Invalidate()
				}
				if langOpen {
					w.declareLiveCodeLangPopover(langBtn, b.first, rawLang, look)
				}
			}
			ui.Spacer()
			infoBlock := codeBlockInfo{
				key:      codeBlockKey{start: b.first, ordinal: 0},
				language: rawLang,
				text:     codeText,
			}
			if w.codeButton("live-copy", tr(w.lang, "code.copy"), icons.Copy, false, codeText == "", look).Clicked() {
				w.copyCodeBlock(infoBlock)
			}
			if w.codeButton("live-full", tr(w.lang, "code.fullscreen"), icons.ExternalLink, false, false, look).Clicked() {
				w.openCodeFullscreen(infoBlock)
			}
		})
	})
}

var commonCodeLanguages = [...]string{
	"", "go", "typescript", "javascript", "python", "rust", "java", "c", "cpp",
	"bash", "json", "yaml", "toml", "sql", "html", "css", "markdown", "mermaid", "math",
}

func (w *previewWindow) declareLiveCodeLangPopover(anchor ui.Box, fenceLine int, currentLang string, look windowLook) {
	c := look.Colors
	open := w.codeLangOpen && w.codeLangLine == fenceLine
	ui.Popover(anchor, &open, ui.PopoverSpec{Align: ui.Start, Width: 210, ConsumeOutsidePress: true, Title: tr(w.lang, "code.language")}, func() {
		ui.Column().FillWidth().Pad(6).Gap(4).Children(func() {
			ui.Part("code-lang-input")
			field := ui.TextField(&w.codeLangInput, tr(w.lang, "code.language"), tr(w.lang, "code.languagePlaceholder")).FillWidth().Height(26).AutoFocus()
			if field.Submitted() {
				nextLang := strings.TrimSpace(w.codeLangInput.Text())
				open = false
				w.setCodeBlockLanguage(fenceLine, nextLang)
			}
			query := strings.ToLower(strings.TrimSpace(w.codeLangInput.Text()))
			list := ui.Scroll().Scrollbars().FillWidth().MaxHeight(180)
			list.Children(func() {
				for _, langID := range commonCodeLanguages {
					label := langID
					if label == "" {
						label = tr(w.lang, "code.plain")
					}
					if query != "" && !strings.Contains(strings.ToLower(langID), query) && !strings.Contains(strings.ToLower(label), query) {
						continue
					}
					active := strings.EqualFold(langID, currentLang)
					key := langID
					if key == "" {
						key = "plain"
					}
					ui.Key("code-lang-" + key)
					opt := ui.ButtonBase(label).FillWidth().Height(24).PadX(8).Radius(4).
						Hover(ui.Look{}.Background(c.Hover)).
						Pressed(ui.Look{}.Background(c.Active))
					if active {
						opt = opt.Background(c.Selection)
					}
					opt.Children(func() {
						ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
							t := ui.Text(label).FontSize(12).Color(c.Text).Ellipsis().Grow(1).Shrink(1)
							if langID != "" {
								t.Mono()
							}
							if active {
								ui.Icon(icons.Check).Size(12, 12).Color(c.Accent)
							}
						})
					})
					if opt.Clicked() {
						open = false
						w.setCodeBlockLanguage(fenceLine, langID)
					}
				}
			})
		})
	})
	if !open {
		w.codeLangOpen = false
	}
}

func (w *previewWindow) setCodeBlockLanguage(fenceLine int, language string) bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	if fenceLine < 0 || fenceLine >= src.LineCount() {
		return false
	}
	from := src.LineStart(fenceLine)
	to := trimCR(src, src.LineEnd(fenceLine))
	raw, _ := src.Substring(from, to)
	marker, length, _, quoted, ok := parseFenceLine(raw)
	if !ok || quoted {
		return false
	}
	indent := raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
	cleanLang := strings.Fields(language)
	nextInfo := ""
	if len(cleanLang) > 0 {
		nextInfo = cleanLang[0]
	}
	nextLine := indent + strings.Repeat(string(marker), length) + nextInfo
	caret := from + len(nextLine)
	if fenceLine+1 < src.LineCount() {
		caret = src.LineStart(fenceLine+1) + len(nextLine) - len(raw)
	}
	return w.replaceSource(from, to, nextLine, caret, caret)
}

func (w *previewWindow) declareEmptyDocPlaceholder(look windowLook) {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() || w.slash != nil || w.sourceArea.Width < 160 {
		return
	}
	if v.TextSnapshot().Len() != 0 {
		return
	}
	x := v.TextLeft() + 2
	y := v.LineTop(0)
	if x <= 0 || y < w.sourceArea.Y || y+24 > w.sourceArea.Bottom() {
		return
	}
	ui.Key("live-empty-placeholder")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.Rect{
		X: x, Y: y, Width: max(v.TextRight()-x, 120), Height: max(v.LineHeight(), 22),
	}}).Items(ui.Center).Children(func() {
		ui.Row().Fill().Items(ui.Center).Children(func() {
			ui.Text(tr(w.lang, "live.emptyPlaceholder")).FontSize(15).Color(look.Colors.Subtle.WithAlpha(0.55)).Ellipsis()
		})
	})
}

func (w *previewWindow) declareLiveTableBar(look windowLook) {
	if w.isReadOnly() || w.slash != nil || w.formatLinkOpen || w.gutter.menuOpen || w.contentsOpen {
		return
	}
	b, grid, _, _, rowIdx, colIdx, ok := w.activeTableCell()
	if !ok {
		return
	}
	bounds, ok := w.sourceView.DocBlockBounds(b.first)
	if !ok || bounds.Width < 180 {
		return
	}
	const barH float32 = 26
	const barW float32 = 312
	wBar := min(barW, max(bounds.Width, 180))
	prevBusy := false
	if b.first > 0 {
		src := w.sourceView.TextSnapshot()
		if b.first-1 < src.LineCount() {
			prevBusy = strings.TrimSpace(src.Line(b.first-1)) != ""
		}
	}
	y := bounds.Y - barH - 3
	if prevBusy && bounds.Bottom()+4+barH <= w.sourceArea.Bottom()-4 {
		y = bounds.Bottom() + 4
	} else if y < w.sourceArea.Y+4 {
		y = bounds.Bottom() + 4
	}
	if y+barH > w.sourceArea.Bottom()-4 {
		return
	}
	x := min(max(bounds.X, w.sourceArea.X+4), w.sourceArea.Right()-wBar-4)
	c := look.Colors
	curAlign := markdown.AlignLeft
	if colIdx >= 0 && colIdx < len(grid.align) {
		curAlign = grid.align[colIdx]
	}
	canDelRow := rowIdx > 0 && len(grid.cells)/grid.columns > 2
	canDelCol := grid.columns > 1

	tablePillBtn := func(id, short, tip string, active, disabled bool) bool {
		ui.Part(id)
		btn := ui.Row().Height(20).PadX(6).Center().Shrink(0).Radius(4).
			HitWith(ui.ID(), tip, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled, SkipFocus: true, Cursor: gfx.PointerCursorHand}).
			Tooltip(tip)
		ink := c.Subtle
		if !disabled {
			btn.Hover(ui.Look{}.Background(c.Hover))
			ink = c.Text
		}
		if active {
			btn.Background(c.Selection)
			ink = c.Accent
		}
		btn.Children(func() {
			ui.Text(short).FontSize(11).Weight(gfx.WeightMedium).Color(ink).Shrink(0)
		})
		return !disabled && btn.Clicked()
	}

	ui.Key("live-table-bar-" + strconv.Itoa(b.first))
	writingPanel(ui.Rect{X: x, Y: y, Width: wBar, Height: barH}, c).Pad(2).Children(func() {
		ui.Row().Fill().Gap(2).Items(ui.Center).Children(func() {
			if tablePillBtn("tbl-al", tr(w.lang, "table.alignLeftShort"), tr(w.lang, "table.alignLeft"), curAlign == markdown.AlignLeft || curAlign == 0, false) {
				w.setTableColumnAlign(markdown.AlignLeft)
			}
			if tablePillBtn("tbl-ac", tr(w.lang, "table.alignCenterShort"), tr(w.lang, "table.alignCenter"), curAlign == markdown.AlignCenter, false) {
				w.setTableColumnAlign(markdown.AlignCenter)
			}
			if tablePillBtn("tbl-ar", tr(w.lang, "table.alignRightShort"), tr(w.lang, "table.alignRight"), curAlign == markdown.AlignRight, false) {
				w.setTableColumnAlign(markdown.AlignRight)
			}
			ui.Row().Size(1, 13).Shrink(0).Background(c.Line)
			if tablePillBtn("tbl-add-row", tr(w.lang, "table.addRowShort"), tr(w.lang, "table.addRow"), false, false) {
				w.addTableRowBelow()
			}
			if tablePillBtn("tbl-del-row", tr(w.lang, "table.deleteRowShort"), tr(w.lang, "table.deleteRow"), false, !canDelRow) {
				w.deleteActiveTableRow()
			}
			if tablePillBtn("tbl-add-col", tr(w.lang, "table.addColShort"), tr(w.lang, "table.addCol"), false, grid.columns >= 16) {
				w.addTableColumnRight()
			}
			if tablePillBtn("tbl-del-col", tr(w.lang, "table.deleteColShort"), tr(w.lang, "table.deleteCol"), false, !canDelCol) {
				w.deleteActiveTableColumn()
			}
			ui.Spacer()
			ui.Part("tbl-del")
			delTip := tr(w.lang, "table.delete")
			delBtn := ui.Row().Size(20, 20).Center().Shrink(0).Radius(4).
				HitWith(ui.ID(), delTip, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Cursor: gfx.PointerCursorHand}).
				Hover(ui.Look{}.Background(c.Hover)).Tooltip(delTip)
			delBtn.Children(func() { ui.Icon(icons.Trash2).Size(12, 12).Color(c.Subtle) })
			if delBtn.Clicked() {
				w.deleteActiveTable()
			}
		})
	})
}

func (w *previewWindow) declareLiveAlertBadge(line int, kind string, top float32, c palette) {
	accent, fill := alertPalette(kind, c.Dark)
	border := c.Editor.Mix(accent, 0.28)
	const badgeW float32 = 92
	rightEdge := w.sourceView.TextRight()
	if bounds, ok := w.sourceView.DocBlockBounds(line); ok {
		rightEdge = bounds.Right()
	}
	x := rightEdge - badgeW - 4
	y := top + 2
	if x < w.sourceArea.X+24 || y+22 > w.sourceArea.Bottom() {
		return
	}
	label := tr(w.lang, "alert.changeKind")
	ui.Key("live-alert-" + strconv.Itoa(line))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.Rect{X: x, Y: y, Width: badgeW, Height: 22}}).Children(func() {
		btn := ui.ButtonBase(label).Fill().PadX(7).Radius(5).Background(fill).Border(1, border).
			Hover(ui.Look{}.Background(c.Hover)).
			Focus(ui.Look{}.Ring(2, c.Accent)).
			Tooltip(label)
		btn.Children(func() {
			ui.Row().Fill().Gap(4).Items(ui.Center).Children(func() {
				ui.Icon(alertIcon(kind)).Size(12, 12).Color(accent)
				ui.Text(alertDisplayLabel(w.lang, kind)).FontSize(11).Weight(gfx.WeightMedium).Color(accent).Ellipsis().Grow(1).Shrink(1)
				ui.Icon(icons.ChevronDown).Size(11, 11).Color(accent)
			})
		})
		if btn.Clicked() {
			w.cycleAlertKindOnLine(line, kind)
		}
	})
}

func (w *previewWindow) cycleAlertKindOnLine(line int, currentKind string) bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	if line < 0 || line >= src.LineCount() {
		return false
	}
	nextKind := alertKindsOrder[0]
	for i, k := range alertKindsOrder {
		if k == currentKind {
			nextKind = alertKindsOrder[(i+1)%len(alertKindsOrder)]
			break
		}
	}
	raw := strings.TrimSuffix(src.Line(line), "\r")
	open := strings.Index(raw, "[!")
	closeIdx := strings.IndexByte(raw, ']')
	if open < 0 || closeIdx <= open+2 {
		return false
	}
	from := src.LineStart(line) + open + 2
	to := src.LineStart(line) + closeIdx
	upper := strings.ToUpper(nextKind)
	return w.replaceSource(from, to, upper, from+len(upper), from+len(upper))
}
