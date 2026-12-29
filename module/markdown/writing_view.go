package main

import (
	"fmt"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

func (w *previewWindow) declareWritingTools(look windowLook) {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.HasExtraCarets() || w.contentsOpen || !v.Owns(ui.Canvas().Focused()) {
		w.slash = nil
		return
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
	const rowH, groupH, inset = 30, 23, 10
	groupStart := func(i int) bool { return i == 0 || m.matches[i-1].section != m.matches[i].section }
	height := float32(inset)
	for i := range min(len(m.matches), 8) {
		if groupStart(i) {
			height += groupH
		}
		height += rowH
	}
	r := w.writingOverlay(caret, 296, height, false)
	if r.Height < rowH+groupH+inset || r.Width < 120 {
		w.slash = nil
		return
	}
	m.visible = true
	c := look.Colors
	ui.Key("markdown-block-menu")
	chosen := -1
	writingPanel(r, c).Children(func() {
		list := ui.Scroll().Scrollbars().Fill().Label(tr(w.lang, "slash.insert"))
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
					if i == 0 || top < scroll.Offset {
						scroll.ScrollTo(max(0, top-groupH))
					} else if bottom := top + rowH; bottom > scroll.Offset+r.Height-inset {
						scroll.ScrollTo(bottom - (r.Height - inset))
					}
					m.reveal = false
				}
				ui.Key(item.id)
				selected := i == m.selected
				entry := ui.Row().FillWidth().Height(rowH).Shrink(0).PadX(8).Gap(9).Items(ui.Center).Radius(5).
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
				var doc markdown.Document
				doc.Parse(sample)
				var view components.MarkdownView
				view.Layout(dc.Canvas, components.MarkdownStyle{Size: 13, LineHeight: 18}, &doc, dc.Rect.Width)
				view.Paint(dc.Canvas, components.MarkdownPaint{Look: components.MarkdownLookFor(look.Theme), X: dc.Rect.X, Y: dc.Rect.Y, Clip: dc.Rect})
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
	switch {
	case item.section == "technical" && item.id != "math":
		ui.Icon(icons.ListTree).Size(16, 16).Color(c.Subtle)
	case item.id == "table":
		ui.Icon(icons.LayoutGrid).Size(16, 16).Color(c.Subtle)
	default:
		ui.Text(item.syntax).Mono().FontSize(11).Color(c.Subtle).Width(48).Ellipsis()
	}
	ui.Text(item.title(w.lang)).FontSize(13).Color(c.Text).Ellipsis().Grow(1).Shrink(1)
	if item.id == "table" && active {
		ui.Text(fmt.Sprintf("%d × %d", m.rows, m.columns)).FontSize(12).Color(c.Text)
	} else if width >= 218 && item.section != "technical" {
		ui.Text("/" + item.id).FontSize(11).Color(c.Subtle)
	}
}

func (w *previewWindow) declareFormatBar(look windowLook, selection gfx.Rect, span formatRange) {
	const width = 158
	r := w.writingOverlay(selection, width, 38, true)
	if r.Height < 38 || r.Width < width {
		return
	}
	ui.Key("markdown-format-bar")
	writingPanel(r, look.Colors).Children(func() {
		ui.Row().Fill().Items(ui.Center).Gap(2).Children(func() { w.declareFormatButtons(look, span) })
	})
}

func (w *previewWindow) declareFormatButtons(look windowLook, span formatRange) {
	c := look.Colors
	for _, action := range []struct{ label, mark, key string }{
		{"B", "**", "bold"}, {"I", "*", "italic"}, {"S", "~~", "strike"}, {"<>", "`", "code"}, {"", "link", "link"},
	} {
		ui.Part(action.key)
		enabled := span.allowed && (span.codeWidth == 0 || action.key == "code")
		title := tr(w.lang, "format."+action.key)
		button := ui.Row().Size(28, 28).Center().Shrink(0).Radius(4).
			HitWith(ui.ID(), title, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !enabled, SkipFocus: true, Cursor: gfx.PointerCursorHand}).Tooltip(title)
		ink := c.Subtle
		if enabled {
			button.Hover(ui.Look{}.Background(c.Hover))
			ink = c.Text
		}
		button.Children(func() {
			if action.key == "link" {
				ui.Icon(icons.Link2).Size(16, 16).Color(ink)
				return
			}
			label := ui.Text(action.label).FontSize(13).Color(ink)
			switch action.key {
			case "bold":
				label.Weight(gfx.WeightBold)
			case "italic":
				label.Italic()
			case "strike":
				label.Strike()
			case "code":
				label.Mono()
			}
		})
		if enabled && button.Clicked() {
			w.formatSelection(action.mark, "")
		}
	}
}
