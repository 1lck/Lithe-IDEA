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
		case markdown.Heading:
			w.declareLiveHeadingFoldOverlay(b, top, textLeft, look)
		case markdown.Item:
			w.declareLiveTaskCheckbox(b, top, textLeft, src, look)
		case markdown.Code:
			w.declareLiveCodeOverlay(b, top, src, look)
		default:
			rawFirst := strings.TrimSuffix(src.Line(b.first), "\r")
			if kind, isAlert := parseAlertTag(rawFirst); isAlert && !w.isReadOnly() && w.gutter.hoverValid && w.gutter.hoverLine >= b.first && w.gutter.hoverLine <= b.last {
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
	c := look.Colors
	// Centered where the bullet of a plain item would be.
	x := textLeft + b.insetLeft() - flowMarkerGap - 11
	y := top + (liveLineHeight-20)/2
	if x+22 > w.sourceArea.Right() {
		return
	}
	boxRect := ui.Rect{X: x, Y: y, Width: 22, Height: 20}
	ui.Key("live-task-" + strconv.Itoa(b.first))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: boxRect}).Children(func() {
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
			btn := ui.ButtonBase(label).Size(14, 14).Center().Radius(4).Disabled(ro).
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
					ui.Icon(icons.Check).Size(10, 10).Color(c.Editor)
				}
			})
			if !ro && btn.Clicked() {
				w.toggleTaskOnLine(b.first)
			}
		})
	})
}

// codeBlockActive reports whether the caret or the pointer is in a fenced block.
func (w *previewWindow) codeBlockActive(b liveBlock) bool {
	if w.codeLangOpen && w.codeLangLine == b.first {
		return true
	}
	if w.gutter.hoverValid && w.gutter.hoverLine >= b.first && w.gutter.hoverLine <= b.last {
		return true
	}
	_, caret := w.sourceView.SelectionOffsets()
	line := w.sourceView.TextSnapshot().LineOf(caret)
	return !w.isReadOnly() && line >= b.first && line <= b.last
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
	if !ok || bounds.Width < 120 || !w.codeBlockActive(b) {
		return
	}
	// Like Typora's language field, the bar hangs from the lower right corner
	// of the block being edited, so it never covers code.
	const barW, barH float32 = 196, 24
	headerRect := ui.Rect{X: bounds.Right() - barW, Y: bounds.Bottom() - 3, Width: barW, Height: barH}
	if headerRect.Bottom() > w.sourceArea.Bottom() || headerRect.Y < w.sourceArea.Y {
		return
	}
	ui.Key("live-code-" + strconv.Itoa(b.first))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: headerRect}).
		Radius(4).Background(c.Panel).Border(1, c.Line).PadSides(0, 4, 0, 4).Children(func() {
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
	// The bar fits in the margin above the table, so it covers no text.
	const barH float32 = 20
	y := bounds.Y - barH - 2
	if y < w.sourceArea.Y {
		y = bounds.Bottom() + 2
	}
	if y+barH > w.sourceArea.Bottom() {
		return
	}
	x := max(bounds.X-4, w.sourceArea.X)
	right := min(bounds.Right()+5, w.sourceArea.Right())
	if t := w.toolsButtonRect; t.Width > 0 && y < t.Bottom() && y+barH > t.Y {
		right = min(right, t.X-4) // the button of the page covers what is below it
	}
	width := right - x
	c := look.Colors
	curAlign := markdown.AlignLeft
	if colIdx >= 0 && colIdx < len(grid.align) && grid.align[colIdx] != 0 {
		curAlign = grid.align[colIdx]
	}
	button := func(id string, icon gfx.Icon, tip string, active bool) ui.Box {
		ui.Part(id)
		ink := c.Text.WithAlpha(0.75)
		if active {
			ink = c.Accent
		}
		btn := ui.Row().Size(22, barH).Center().Shrink(0).Radius(3).
			HitWith(ui.ID(), tip, gfx.HitOptions{Role: gfx.RoleButton, Selected: active, SkipFocus: true, Cursor: gfx.PointerCursorHand}).
			Hover(ui.Look{}.Background(c.Hover)).Tooltip(tip)
		btn.Children(func() { ui.Icon(icon).Size(13, 13).Color(ink) })
		return btn
	}

	ui.Key("live-table-bar-" + strconv.Itoa(b.first))
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.Rect{X: x, Y: y, Width: width, Height: barH}}).Children(func() {
		ui.Row().Fill().Items(ui.Center).Children(func() {
			size := button("tbl-size", icons.LayoutGrid, tr(w.lang, "table.resize"), w.tableSizeOpen)
			if size.Clicked() {
				w.tableSizeOpen = !w.tableSizeOpen
				w.tableSizeRow, w.tableSizeCol = 0, 0
			}
			w.declareTableSizeBoard(size, grid, rowIdx, c)
			ui.Row().Size(3, 1).Shrink(0)
			for _, a := range []struct {
				id, tip string
				icon    gfx.Icon
				align   markdown.Align
			}{
				{"tbl-al", "table.alignLeft", iconAlignLeft, markdown.AlignLeft},
				{"tbl-ac", "table.alignCenter", iconAlignCenter, markdown.AlignCenter},
				{"tbl-ar", "table.alignRight", iconAlignRight, markdown.AlignRight},
			} {
				if button(a.id, a.icon, tr(w.lang, a.tip), curAlign == a.align).Clicked() {
					w.setTableColumnAlign(a.align)
				}
			}
			ui.Spacer()
			if button("tbl-del", icons.Trash2, tr(w.lang, "table.delete"), false).Clicked() {
				w.deleteActiveTable()
			}
		})
	})
}

const (
	tableBoardCols = 8
	tableBoardRows = 10
)

// declareTableSizeBoard is the grid that gives the table another size, with
// the row and column commands below it.
func (w *previewWindow) declareTableSizeBoard(anchor ui.Box, grid *tableProjection, row int, c palette) {
	open := w.tableSizeOpen
	ui.Popover(anchor, &open, ui.PopoverSpec{Align: ui.Start, Width: 158, ConsumeOutsidePress: true, Title: tr(w.lang, "table.resize")}, func() {
		rows, cols := len(grid.cells)/grid.columns, grid.columns
		if w.tableSizeRow > 0 {
			rows, cols = w.tableSizeRow, w.tableSizeCol
		}
		ui.Column().FillWidth().Pad(8).Gap(6).Children(func() {
			ui.Column().Gap(3).Children(func() {
				for r := 1; r <= tableBoardRows; r++ {
					ui.Key("size-row-" + strconv.Itoa(r))
					ui.Row().Gap(3).Children(func() {
						for col := 1; col <= tableBoardCols; col++ {
							ui.Key("size-col-" + strconv.Itoa(col))
							cell := ui.Row().Size(14, 14).Shrink(0).Border(1, c.Line).
								HitWith(ui.ID(), tableSizeLabel(col, r), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Cursor: gfx.PointerCursorHand})
							if cell.State().Hovered && ui.Canvas().HoverCrossed() && (w.tableSizeRow != r || w.tableSizeCol != col) {
								w.tableSizeRow, w.tableSizeCol = r, col
								w.wakes.Invalidate()
							}
							switch {
							case r <= rows && col <= cols:
								cell.Background(c.Selection)
							case r == 1:
								cell.Background(c.Hover)
							}
							if cell.Clicked() {
								open = false
								w.resizeActiveTable(r, col)
							}
						}
					})
				}
			})
			ui.Row().FillWidth().Center().Children(func() {
				ui.Text(tableSizeLabel(cols, rows)).FontSize(11).Color(c.Subtle)
			})
			ui.Row().FillWidth().Height(1).Background(c.Line)
			for _, item := range []struct {
				label   string
				run     func() bool
				enabled bool
			}{
				{"table.addRow", w.addTableRowBelow, true},
				{"table.addCol", w.addTableColumnRight, grid.columns < 16},
				{"table.deleteRow", w.deleteActiveTableRow, len(grid.cells) > grid.columns},
				{"table.deleteCol", w.deleteActiveTableColumn, grid.columns > 1},
			} {
				ui.Key(item.label)
				label := tr(w.lang, item.label)
				ink := c.Text
				if !item.enabled {
					ink = c.Subtle.WithAlpha(0.6)
				}
				entry := ui.ButtonBase(label).FillWidth().Height(24).PadX(6).Radius(4).Disabled(!item.enabled).
					Hover(ui.Look{}.Background(c.Hover))
				entry.Children(func() {
					ui.Row().Fill().Items(ui.Center).Children(func() {
						ui.Text(label).FontSize(12).Color(ink).Ellipsis()
					})
				})
				if entry.Clicked() {
					open = false
					item.run()
				}
			}
		})
	})
	if !open {
		w.tableSizeOpen = false
	}
}

func tableSizeLabel(cols, rows int) string {
	return strconv.Itoa(cols) + " × " + strconv.Itoa(rows)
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
