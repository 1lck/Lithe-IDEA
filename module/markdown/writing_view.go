package main

import (
	"fmt"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (w *previewWindow) declareWritingTools(look windowLook) {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.HasExtraCarets() || w.contentsOpen {
		w.slash = nil
		w.gutter.menuOpen = false
		w.formatLinkOpen = false
		w.formatTurnOpen = false
		return
	}
	w.declareBlockGutter(look)
	w.declareLiveBlockDecorations(look)
	if w.formatLinkOpen {
		if bounds, ok := v.SelectionBounds(); ok {
			w.declareFormatLinkBar(look, bounds)
			return
		}
		w.formatLinkOpen = false
	}
	if !v.Owns(ui.Canvas().Focused()) {
		w.emoji = nil
		if w.slash == nil || !w.slash.awaitingFocus {
			w.slash = nil
			w.formatTurnOpen = false
			return
		}
	} else if w.slash != nil {
		w.slash.awaitingFocus = false
	}
	if m := w.emoji; m != nil {
		m.visible = false
		start, end := v.SelectionOffsets()
		caret, ok := v.CaretRect()
		if !ok || start != end || m.revision != v.Revision() || end <= m.start || end > m.end {
			w.emoji = nil
		} else if !v.IsComposing() {
			w.declareEmojiMenu(look.Colors, caret)
			return
		}
	}
	if m := w.slash; m != nil {
		m.visible = false
		// Keep the query through IME preedit, but give all keys to the IME.
		if v.IsComposing() {
			return
		}
		caret, ok := v.CaretRect()
		if !m.current(v) || !ok {
			w.slash = nil
			return
		}
		w.declareSlashMenu(look, m, caret)
		return
	}
	if w.m.settings.get().HideFloatingBar {
		return
	}
	if bounds, ok := v.SelectionBounds(); ok {
		if selection := w.formatRange(); selection.allowed {
			w.declareFormatBar(look, bounds, selection)
		}
	} else {
		w.formatTurnOpen = false
	}
}

// Keep overlays inside the source pane, above the caret when the lower edge
// would clip them. SelectionBounds anchors the floating bar on the active end.
func (w *previewWindow) writingOverlay(anchor gfx.Rect, width, height float32, above bool) ui.Rect {
	area := w.sourceArea
	if anchor.Y < area.Y || anchor.Bottom() > area.Bottom() || anchor.X < area.X || anchor.X > area.Right() {
		return ui.Rect{}
	}
	width = min(width, area.Width-8)
	x := anchor.X - 8
	if above {
		x = anchor.X - width/2
	}
	x = min(max(area.X+4, x), area.Right()-width-4)
	top, bottom := anchor.Y-area.Y-8, area.Bottom()-anchor.Bottom()-8
	if above && top >= height || bottom < height && top > bottom {
		height = min(height, top)
		return ui.Rect{X: x, Y: anchor.Y - height - 5, Width: width, Height: height}
	}
	return ui.Rect{X: x, Y: anchor.Bottom() + 5, Width: width, Height: min(height, bottom)}
}

func writingPanel(rect ui.Rect, c palette) ui.Box {
	return ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: rect}).
		Radius(8).Background(c.Panel).Border(1, c.Line).Shadow(gfx.ShadowMD).Clip().Pad(4)
}

func (w *previewWindow) declareSlashMenu(look windowLook, m *slashMenu, caret gfx.Rect) {
	const rowH, groupH, footerH, inset = 34, 24, 24, 10
	groupStart := func(i int) bool { return i == 0 || m.matches[i-1].section != m.matches[i].section }
	height := float32(inset + footerH)
	for i := range min(len(m.matches), 8) {
		if groupStart(i) {
			height += groupH
		}
		height += rowH
	}
	r := w.writingOverlay(caret, 304, height, false)
	if r.Height < rowH+groupH+inset || r.Width < 120 {
		w.slash = nil
		return
	}
	m.visible = true
	c := look.Colors
	ui.Key("markdown-block-menu")
	chosen := -1
	writingPanel(r, c).Children(func() {
		ui.Column().Fill().Children(func() {
			list := ui.Scroll().Scrollbars().Grow(1).FillWidth().Label(tr(w.lang, "slash.insert"))
			list.Children(func() {
				top := float32(0)
				for i, item := range m.matches {
					if groupStart(i) {
						ui.Row().FillWidth().Height(groupH).Shrink(0).PadX(8).Items(ui.Center).Children(func() {
							ui.Text(tr(w.lang, "slash."+item.section)).Color(c.Subtle).FontSize(11).Weight(gfx.WeightMedium)
						})
						top += groupH
					}
					if m.reveal && i == max(m.selected, 0) {
						scroll := list.ScrollState()
						availH := max(rowH, r.Height-inset-footerH)
						if i == 0 || top < scroll.Offset {
							scroll.ScrollTo(max(0, top-groupH))
						} else if bottom := top + rowH; bottom > scroll.Offset+availH {
							scroll.ScrollTo(bottom - availH)
						}
						m.reveal = false
					}
					ui.Key(item.id)
					selected := i == m.selected
					entry := ui.Row().FillWidth().Height(rowH).Shrink(0).PadX(6).Gap(9).Items(ui.Center).Radius(5).
						HitWith(ui.ID(), item.title(w.lang), gfx.HitOptions{Role: gfx.RoleOption, SkipFocus: true, Selected: selected, Cursor: gfx.PointerCursorHand}).
						Hover(ui.Look{}.Background(c.Hover))
					if entry.State().Hovered && ui.Canvas().HoverCrossed() && i != m.hovered {
						m.hovered, m.selected = i, -1
						w.wakes.Invalidate()
					}
					if selected {
						entry.Background(c.Selection)
					}
					if item.id == "table" {
						entry.Tooltip(tr(w.lang, "slash.tableSize"))
					}
					entry.Children(func() { w.declareSlashItem(c, m, item, i == max(m.selected, 0), r.Width) })
					if entry.Clicked() {
						chosen = i
					}
					top += rowH
				}
			})
			if r.Height >= rowH+groupH+footerH+inset {
				ui.Row().FillWidth().Height(1).Background(c.Line)
				ui.Row().FillWidth().Height(footerH).Shrink(0).PadX(8).Items(ui.Center).Children(func() {
					ui.Text(tr(w.lang, "slash.hint")).FontSize(10.5).Color(c.Subtle).Ellipsis()
				})
			}
		})
	})
	if chosen >= 0 {
		w.insertSlash(m.matches[chosen])
		return
	}
	w.declareSlashExample(look, r, m.matches[max(m.selected, m.hovered, 0)])
}

// Preview a sample in the available space alongside the choices. It has no
// host document or image callbacks, so hovering can never initiate file I/O.
func (w *previewWindow) declareSlashExample(look windowLook, menu ui.Rect, item *slashItem) {
	const width = 250
	height := float32(82)
	if item.id == "table" {
		height = 140
	} else if item.section == "technical" || item.id == "frontmatter" || item.id == "callout" {
		height = 116
	}
	x := menu.X + menu.Width + 8
	if x+width > w.sourceArea.Right()-4 {
		x = menu.X - width - 8
	}
	if x < w.sourceArea.X+4 || w.sourceArea.Height < height+8 {
		return
	}
	y := min(menu.Y, w.sourceArea.Bottom()-height-4)
	sample := w.slashSample(item)
	ui.Key("markdown-insert-example")
	writingPanel(ui.Rect{X: x, Y: y, Width: width, Height: height}, look.Colors).Children(func() {
		ui.Column().Fill().Pad(6).Gap(5).Children(func() {
			ui.Text(tr(w.lang, "slash.example")).FontSize(11).Color(look.Colors.Subtle)
			ui.Column().Fill().Clip().Draw(func(dc *ui.DrawContext) {
				m := w.slash
				if m == nil {
					return
				}
				dark := w.around.dark()
				if m.exampleSample != sample {
					m.exampleSample = sample
					m.exampleDoc.Parse(sample)
					m.exampleWidth = -1
				}
				if m.exampleWidth != dc.Rect.Width || m.exampleDark != dark {
					m.exampleWidth = dc.Rect.Width
					m.exampleDark = dark
					m.exampleView.Layout(dc.Canvas, components.MarkdownStyle{Size: 13, LineHeight: 18}, &m.exampleDoc, dc.Rect.Width)
				}
				m.exampleView.Paint(dc.Canvas, components.MarkdownPaint{Look: components.MarkdownLookFor(look.Theme), X: dc.Rect.X, Y: dc.Rect.Y, Clip: dc.Rect})
			})
			if item.id == "table" {
				ui.Text(tr(w.lang, "slash.tableSize")).FontSize(11).Color(look.Colors.Subtle).Ellipsis()
			}
		})
	})
}

func (w *previewWindow) slashSample(item *slashItem) string {
	switch item.id {
	case "table":
		return tr(w.lang, "slash.tableExample")
	case "code":
		return "~~~go\nfmt.Println(42)\n~~~"
	case "frontmatter":
		return "~~~yaml\ntitle: Markdown\ntags: []\n~~~"
	case "image", "link":
		return "`" + item.syntax + "`"
	case "math":
		return "`$$ x^2 + y^2 = 1 $$`"
	case "rule", "toc":
		return item.syntax
	case "callout":
		return "> [!NOTE]\n> " + item.title(w.lang)
	case "footnote":
		return "[^1]: " + item.title(w.lang)
	}
	if sample, ok := mermaidTemplate(item.id, "\n"); ok {
		lines := strings.SplitN(sample, "\n", 3)
		if len(lines) == 3 {
			sample = strings.Join(lines[:2], "\n") + " …"
		}
		return "~~~mermaid\n" + sample + "\n~~~"
	}
	return strings.TrimSpace(item.syntax) + " " + item.title(w.lang)
}

func (w *previewWindow) declareSlashItem(c palette, m *slashMenu, item *slashItem, active bool, width float32) {
	iconInk := c.Subtle
	if active {
		iconInk = c.Accent
	}
	ui.Row().Size(24, 24).Center().Shrink(0).Radius(5).Background(c.Editor).Border(1, c.Line).Children(func() {
		switch item.id {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			ui.Text(strings.ToUpper(item.id)).FontSize(10.5).Weight(gfx.WeightBold).Color(iconInk)
		case "code":
			ui.Icon(icons.FileCode).Size(14, 14).Color(iconInk)
		case "rule":
			ui.Icon(icons.Minus).Size(14, 14).Color(iconInk)
		case "toc":
			ui.Icon(icons.ListTree).Size(14, 14).Color(iconInk)
		case "frontmatter":
			ui.Icon(icons.Tag).Size(13, 13).Color(iconInk)
		case "bullet":
			ui.Icon(icons.ListTree).Size(14, 14).Color(iconInk)
		case "ordered":
			ui.Text("1.").FontSize(11).Weight(gfx.WeightMedium).Color(iconInk)
		case "task":
			ui.Icon(icons.ListChecks).Size(14, 14).Color(iconInk)
		case "quote":
			ui.Icon(icons.MessageSquare).Size(13, 13).Color(iconInk)
		case "callout":
			ui.Icon(icons.Sparkles).Size(14, 14).Color(iconInk)
		case "footnote":
			ui.Text("^1").FontSize(10.5).Weight(gfx.WeightMedium).Color(iconInk)
		case "table":
			ui.Icon(icons.LayoutGrid).Size(14, 14).Color(iconInk)
		case "image":
			ui.Icon(icons.Image).Size(14, 14).Color(iconInk)
		case "link":
			ui.Icon(icons.Link2).Size(14, 14).Color(iconInk)
		case "math":
			ui.Text("∑").FontSize(12.5).Weight(gfx.WeightMedium).Color(iconInk)
		default:
			ui.Icon(icons.ListTree).Size(14, 14).Color(iconInk)
		}
	})
	ui.Text(item.title(w.lang)).FontSize(13).Color(c.Text).Ellipsis().Grow(1).Shrink(1)
	if item.id == "table" && active {
		ui.Text(fmt.Sprintf("%d × %d", m.rows, m.columns)).FontSize(11.5).Weight(gfx.WeightMedium).Color(c.Accent).Shrink(0)
	} else if width >= 220 && item.section != "technical" {
		ui.Text("/" + item.id).Mono().FontSize(10.5).Color(c.Subtle).Shrink(0)
	}
}

func (w *previewWindow) declareFormatBar(look windowLook, selection gfx.Rect, span formatRange) {
	const width = 276
	r := w.writingOverlay(selection, width, 38, true)
	if r.Height < 38 || r.Width < 180 {
		return
	}
	c := look.Colors
	ui.Key("markdown-format-bar")
	writingPanel(r, c).Children(func() {
		ui.Row().Fill().Items(ui.Center).Gap(2).Children(func() {
			if r.Width >= 248 && w.sourceView != nil {
				line := w.sourceView.TextSnapshot().LineOf(span.start)
				curKind := w.currentLineBlockKind(line)
				turnTitle := tr(w.lang, "format.turnInto")
				ui.Part("turn-into")
				turnBtn := ui.Row().Height(28).PadX(6).Gap(3).Center().Shrink(0).Radius(4).
					HitWith(ui.ID(), turnTitle, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Cursor: gfx.PointerCursorHand}).
					Hover(ui.Look{}.Background(c.Hover)).Tooltip(turnTitle)
				if w.formatTurnOpen {
					turnBtn.Background(c.Active)
				}
				turnBtn.Children(func() {
					ui.Text(w.blockKindTitle(curKind)).FontSize(11.5).Weight(gfx.WeightMedium).Color(c.Text).Shrink(0)
					ui.Icon(icons.ChevronDown).Size(12, 12).Color(c.Subtle)
				})
				if turnBtn.Clicked() {
					w.formatTurnOpen = !w.formatTurnOpen
					w.wakes.Invalidate()
				}
				if w.formatTurnOpen {
					startLine, endLine, ok := w.activeBlockSpan(line)
					if !ok {
						startLine, endLine = line, line
					}
					ui.Popover(turnBtn, &w.formatTurnOpen, ui.PopoverSpec{Align: ui.Start, Width: 184, ConsumeOutsidePress: true, Title: turnTitle}, func() {
						ui.Column().FillWidth().Pad(4).Gap(2).Children(func() {
							for _, choice := range turnIntoChoices {
								label := w.blockKindTitle(choice.id)
								active := choice.id == curKind
								ui.Key("fmt-turn-" + choice.id)
								opt := ui.ButtonBase(label).FillWidth().Height(26).PadX(8).Radius(4).
									Hover(ui.Look{}.Background(c.Hover)).
									Pressed(ui.Look{}.Background(c.Active))
								if active {
									opt = opt.Background(c.Selection)
								}
								opt.Children(func() {
									ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
										ui.Text(label).FontSize(12).Color(c.Text).Grow(1).Shrink(1)
										if active {
											ui.Icon(icons.Check).Size(13, 13).Color(c.Accent)
										}
									})
								})
								if opt.Clicked() {
									w.formatTurnOpen = false
									w.convertBlockKind(startLine, endLine, choice.id)
								}
							}
						})
					})
				}
				ui.Row().Size(1, 16).Shrink(0).Background(c.Line)
			}
			w.declareFormatButtons(look, span)
		})
	})
}

func (w *previewWindow) declareFormatLinkBar(look windowLook, selection gfx.Rect) {
	const width = 286
	r := w.writingOverlay(selection, width, 42, true)
	if r.Height < 38 || r.Width < 200 {
		w.formatLinkOpen = false
		return
	}
	c := look.Colors
	ui.Key("markdown-format-link-bar")
	writingPanel(r, c).Children(func() {
		ui.Row().Fill().Items(ui.Center).Gap(4).PadX(2).Children(func() {
			ui.Part("link-url")
			field := ui.TextField(&w.formatLinkURL, tr(w.lang, "format.link"), tr(w.lang, "format.linkPlaceholder")).Grow(1).Height(28).AutoFocus()
			apply := field.Submitted()
			applyLabel := tr(w.lang, "format.linkApply")
			ui.Part("link-apply")
			btn := ui.ButtonBase(applyLabel).Height(28).PadX(8).Center().Shrink(0).Radius(4).
				Background(c.Selection).
				Hover(ui.Look{}.Background(c.Hover)).
				Focus(ui.Look{}.Ring(2, c.Accent))
			btn.Children(func() {
				ui.Text(applyLabel).FontSize(12).Weight(gfx.WeightMedium).Color(c.Text)
			})
			if btn.Clicked() {
				apply = true
			}
			if apply {
				dest := strings.TrimSpace(w.formatLinkURL.Text())
				w.formatLinkOpen = false
				if w.sourceView != nil && w.formatLinkSpan.allowed {
					w.sourceView.SetSelection(w.formatLinkSpan.start, w.formatLinkSpan.end)
					w.formatSelection("link", dest)
				}
				w.focusSource = true
				w.wakes.Invalidate()
			}
		})
	})
}

func (w *previewWindow) declareFormatButtons(look windowLook, span formatRange) {
	c := look.Colors
	for _, action := range []struct{ label, mark, key string }{
		{"B", "**", "bold"}, {"I", "*", "italic"}, {"S", "~~", "strike"}, {"<>", "`", "code"}, {"H", "==", "highlight"}, {"", "link", "link"},
	} {
		ui.Part(action.key)
		enabled := span.allowed && (span.codeWidth == 0 || action.key == "code")
		active := enabled && action.key != "link" && w.isWrappedWith(span, action.mark)
		title := tr(w.lang, "format."+action.key)
		button := ui.Row().Size(28, 28).Center().Shrink(0).Radius(4).
			HitWith(ui.ID(), title, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !enabled, SkipFocus: true, Cursor: gfx.PointerCursorHand}).Tooltip(title)
		ink := c.Subtle
		if enabled {
			button.Hover(ui.Look{}.Background(c.Hover))
			ink = c.Text
		}
		if active {
			button.Background(c.Selection)
			ink = c.Accent
		}
		button.Children(func() {
			if action.key == "link" {
				ui.Icon(icons.Link2).Size(15, 15).Color(ink)
				return
			}
			label := ui.Text(action.label).FontSize(12.5).Color(ink)
			switch action.key {
			case "bold":
				label.Weight(gfx.WeightBold)
			case "italic":
				label.Italic()
			case "strike":
				label.Strike()
			case "code":
				label.Mono()
			case "highlight":
				label.Weight(gfx.WeightMedium)
			}
		})
		if enabled && button.Clicked() {
			if action.key == "link" {
				w.formatLinkSpan = span
				w.formatLinkURL.SetText("")
				w.formatLinkOpen = true
				w.formatTurnOpen = false
				w.wakes.Invalidate()
			} else {
				w.formatSelection(action.mark, "")
			}
		}
	}
}
