// Document outline sidebar, floating Notion-style mini-TOC and quiet status strip.
// Inspired by MarkStack cmd/markstack/{ui_chrome_toc,doc_stats}.go.

package main

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (w *previewWindow) activeHeadingIndex() int {
	if len(w.headings) == 0 {
		return -1
	}
	curLine := 1
	if w.mode == modeSplit && len(w.lineStarts) > 0 {
		if offset, ok := w.view.SourceAtY(w.source, w.scroll+24); ok {
			curLine = w.fileLine(lineOfOffset(w.lineStarts, offset)) + 1
		}
	} else if v := w.sourceView; v != nil {
		if first, _, ok := v.VisibleLineRange(); ok {
			curLine = first + 2
		}
	}
	active := 0
	for i, h := range w.headings {
		if h.line <= curLine {
			active = i
		} else {
			break
		}
	}
	return active
}

const outlinePanelWidth = 220

func (w *previewWindow) declareOutlineSidebar(look windowLook) {
	w.syncPreview()
	c := look.Colors
	ui.Row().FillHeight().Width(1).Shrink(0).Background(c.Line)
	ui.Part("outline-sidebar")
	ui.Column().FillHeight().Width(outlinePanelWidth).Shrink(0).Background(c.Panel).Clip().Children(func() {
		ui.Row().FillWidth().Height(34).Shrink(0).PadSides(0, 8, 0, 12).Items(ui.Center).Children(func() {
			ui.Text(tr(w.lang, "outline.title")).FontSize(11.5).Weight(gfx.WeightMedium).Color(c.Subtle).Grow(1).Shrink(1)
			unpinLabel := tr(w.lang, "outline.unpin")
			if w.codeButton("outline-unpin", unpinLabel, icons.X, false, false, look).Clicked() {
				w.outlinePinned = false
				w.wakes.Invalidate()
			}
		})
		ui.Row().FillWidth().Height(1).Background(c.Line)
		if len(w.headings) == 0 {
			ui.Column().Fill().Center().Pad(16).Children(func() {
				ui.Text("—").FontSize(12).Color(c.Subtle)
			})
			return
		}
		topLevel := w.headings[0].level
		for _, h := range w.headings {
			topLevel = min(topLevel, h.level)
		}
		active := w.activeHeadingIndex()
		jump := -1
		ui.List(&w.outlineList, len(w.headings), func(row ui.ListRow) {
			h := w.headings[row.Index]
			indent := 12 + float32(h.level-topLevel)*12
			isActive := row.Index == active
			ink := c.Subtle
			if isActive {
				ink = c.Accent
			} else if h.level == topLevel {
				ink = c.Text
			}
			row.Element.FillWidth().Height(26).PadSides(0, 10, 0, indent).Items(ui.Center).
				Radius(4).Hover(ui.Look{}.Background(c.Hover))
			if isActive {
				row.Element = row.Element.Background(c.Selection)
			}
			row.Element.Children(func() {
				ui.Text(h.text).FontSize(12).Color(ink).Ellipsis().Shrink(1)
			})
			if row.Element.Clicked() {
				jump = row.Index
			}
		}).Scrollbars().Label(tr(w.lang, "outline.title")).Fill()
		if row, ok := w.outlineList.Submitted(); ok {
			jump = row
		}
		if jump >= 0 {
			w.jumpHeading(jump)
		}
	})
}

func (w *previewWindow) declareMiniTOC(look windowLook, region gfx.Rect) {
	if len(w.headings) < 2 || w.contentsOpen {
		return
	}
	area := w.sourceArea
	if w.mode == modeSplit {
		area = w.area
	}
	if area.Width < 360 || area.Height < 180 {
		return
	}
	maxTicks := min(len(w.headings), 16)
	height := float32(maxTicks*9 + 12)
	x := region.Right() - 26
	if w.mode == modeSplit {
		x = area.Right() - 26
	}
	bounds := ui.Rect{
		X:      x,
		Y:      area.Y + 44,
		Width:  20,
		Height: min(height, area.Height-68),
	}
	active := w.activeHeadingIndex()
	topLevel := w.headings[0].level
	for _, h := range w.headings[:maxTicks] {
		topLevel = min(topLevel, h.level)
	}
	c := look.Colors
	ui.Key("markdown-mini-toc")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: bounds}).Children(func() {
		label := tr(w.lang, "outline.pin")
		ui.Part("mini-toc-trigger")
		btn := ui.ButtonBase(label).Fill().Radius(5).
			Hover(ui.Look{}.Background(c.Hover)).
			Focus(ui.Look{}.Ring(2, c.Accent)).
			Tooltip(label)
		btn.Children(func() {
			ui.Column().Fill().PadSides(6, 3, 6, 3).Gap(6).Items(ui.End).Children(func() {
				for i := range maxTicks {
					h := w.headings[i]
					tickW := float32(14)
					if d := h.level - topLevel; d == 1 {
						tickW = 10
					} else if d >= 2 {
						tickW = 6
					}
					tickColor := c.Line
					if i == active {
						tickColor = c.Accent
					}
					ui.Key("toc-tick-" + strconv.Itoa(i))
					ui.Row().Size(tickW, 2).Shrink(0).Radius(1).Background(tickColor)
				}
			})
		})
		if btn.Clicked() {
			w.syncPreview()
			w.outlinePinned = true
			w.wakes.Invalidate()
		}
	})
}

func (w *previewWindow) declareStatusStrip(look windowLook, width float32) {
	c := look.Colors
	stats := w.pollStats()
	if !stats.ready && !stats.computing && w.loaded {
		w.scheduleStats(true)
	}
	ui.Row().FillWidth().Height(1).Background(c.Line)
	ui.Part("markdown-status-strip")
	ui.Row().FillWidth().Height(24).Shrink(0).Background(c.Panel).PadX(10).Gap(10).Items(ui.Center).Children(func() {
		var summary string
		if !stats.ready {
			summary = tr(w.lang, "status.statsCalculating")
		} else if width >= 540 {
			summary = trFormat(w.lang, "status.statsSummary", map[string]string{
				"cjk":   strconv.Itoa(stats.cjkChars),
				"en":    strconv.Itoa(stats.englishWords),
				"chars": strconv.Itoa(stats.chars),
				"paras": strconv.Itoa(stats.paragraphs),
			})
		} else {
			summary = trFormat(w.lang, "status.statsCompact", map[string]string{
				"cjk": strconv.Itoa(stats.cjkChars),
				"en":  strconv.Itoa(stats.englishWords),
			})
		}
		ui.Part("status-stats")
		statsBtn := ui.ButtonBase(tr(w.lang, "status.statsTitle")).Height(20).PadX(6).Shrink(0).Center().Radius(4).
			Hover(ui.Look{}.Background(c.Hover)).
			Pressed(ui.Look{}.Background(c.Active)).
			Focus(ui.Look{}.Ring(2, c.Accent)).
			Tooltip(tr(w.lang, "status.statsMethod"))
		statsBtn.Children(func() {
			ui.Text(summary).FontSize(11).Color(c.Subtle)
		})
		if stats.ready && statsBtn.Clicked() {
			w.statsOpen = !w.statsOpen
			if !w.statsOpen {
				w.statsInfoOpen = false
			}
			w.wakes.Invalidate()
		}
		if stats.ready && w.statsOpen {
			w.declareStatsPopover(look, statsBtn, stats)
		}
		if stats.ready && width >= 700 {
			ui.Text(trFormat(w.lang, "status.lines", map[string]string{"count": strconv.Itoa(stats.lines)})).FontSize(11).Color(c.Subtle).Shrink(0)
			if stats.readMins > 0 {
				ui.Text(trFormat(w.lang, "status.readTime", map[string]string{"min": strconv.Itoa(stats.readMins)})).FontSize(11).Color(c.Subtle).Shrink(0)
			}
		}
		ui.Spacer()
		if w.mode != modeSource {
			w.declareQuickWidthPicker(look)
		}
	})
}

func (w *previewWindow) declareStatsPopover(look windowLook, anchor ui.Box, stats docStats) {
	c := look.Colors
	ui.Popover(anchor, &w.statsOpen, ui.PopoverSpec{Side: components.PopoverTop, Align: ui.Start, Offset: 4, Width: 296, ConsumeOutsidePress: true}, func() {
		ui.Column().FillWidth().Pad(10).Gap(6).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(tr(w.lang, "status.statsTitle")).FontSize(12).Weight(gfx.WeightMedium).Color(c.Text).Grow(1).Shrink(1)
				ui.Part("stats-method-info")
				infoBtn := ui.ButtonBase(tr(w.lang, "status.statsMethodTitle")).Size(20, 20).Center().Radius(4).
					Hover(ui.Look{}.Background(c.Hover)).
					Pressed(ui.Look{}.Background(c.Active)).
					Focus(ui.Look{}.Ring(2, c.Accent)).
					Tooltip(tr(w.lang, "status.statsMethod"))
				infoBtn.Children(func() {
					ui.Icon(icons.Info).Size(13, 13).Color(c.Subtle)
				})
				if infoBtn.Clicked() {
					w.statsInfoOpen = !w.statsInfoOpen
					w.wakes.Invalidate()
				}
			})
			ui.Row().FillWidth().Height(1).Background(c.Line)
			row := func(labelKey, value string) {
				ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(tr(w.lang, labelKey)).FontSize(11.5).Color(c.Subtle).Grow(1).Shrink(1)
					ui.Text(value).FontSize(11.5).Weight(gfx.WeightMedium).Color(c.Text).Shrink(0)
				})
			}
			row("status.statsCjk", strconv.Itoa(stats.cjkChars))
			row("status.statsEnglish", strconv.Itoa(stats.englishWords))
			row("status.statsChars", strconv.Itoa(stats.chars))
			row("status.statsCharsWithSpaces", strconv.Itoa(stats.charsWithSpaces))
			row("status.statsParagraphs", strconv.Itoa(stats.paragraphs))
			row("status.statsLines", strconv.Itoa(stats.lines))
			row("status.statsCodeLines", strconv.Itoa(stats.codeLines))
			if stats.readMins > 0 {
				row("status.statsReadTime", trFormat(w.lang, "status.readTime", map[string]string{"min": strconv.Itoa(stats.readMins)}))
			}
			if w.statsInfoOpen {
				ui.Row().FillWidth().Height(1).Background(c.Line)
				ui.Wrap(tr(w.lang, "status.statsMethod")).FontSize(11).LineHeight(15).Color(c.Subtle).FillWidth()
			}
		})
	})
}

func (w *previewWindow) declareQuickWidthPicker(look windowLook) {
	c := look.Colors
	preset := normalizeWidthPreset(w.m.settings.get().ContentWidthPreset)
	label := tr(w.lang, "width."+preset)
	ui.Part("status-width")
	btn := ui.ButtonBase(tr(w.lang, "status.width")).Height(20).PadX(6).Shrink(0).Center().Radius(4).
		Hover(ui.Look{}.Background(c.Hover)).
		Pressed(ui.Look{}.Background(c.Active)).
		Focus(ui.Look{}.Ring(2, c.Accent)).
		Tooltip(tr(w.lang, "status.width"))
	btn.Children(func() {
		ui.Text(label).FontSize(11).Color(c.Subtle)
	})
	if btn.Clicked() {
		w.widthMenuOpen = !w.widthMenuOpen
		w.wakes.Invalidate()
	}
	if !w.widthMenuOpen {
		return
	}
	ui.Popover(btn, &w.widthMenuOpen, ui.PopoverSpec{Align: ui.End, Width: 172, ConsumeOutsidePress: true, Title: tr(w.lang, "status.width")}, func() {
		ui.Column().FillWidth().Pad(4).Gap(2).Children(func() {
			for _, id := range []string{"narrow", "standard", "wide", "full"} {
				optLabel := tr(w.lang, "width."+id)
				selected := id == preset
				ui.Key("width-opt-" + id)
				opt := ui.ButtonBase(optLabel).FillWidth().Height(26).PadX(8).Radius(4).
					Hover(ui.Look{}.Background(c.Hover)).
					Pressed(ui.Look{}.Background(c.Active)).
					Focus(ui.Look{}.Ring(2, c.Accent))
				if selected {
					opt = opt.Background(c.Selection)
				}
				opt.Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(optLabel).FontSize(12).Color(c.Text).Grow(1).Shrink(1)
						if selected {
							ui.Icon(icons.Check).Size(13, 13).Color(c.Accent)
						}
					})
				})
				if opt.Clicked() {
					w.widthMenuOpen = false
					if err := w.m.settings.update(func(s *moduleSettings) { s.ContentWidthPreset = id }); err != nil {
						w.reportSettingsSaveError(err)
					} else {
						w.clearSettingsSaveError()
						w.laidWidth = -1
					}
					w.wakes.Invalidate()
				}
			}
		})
	})
}
