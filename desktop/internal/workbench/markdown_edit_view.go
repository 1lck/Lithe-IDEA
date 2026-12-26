package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	formatButtonWidth     = 36
	formatHeight          = 28
	markdownGap           = 4
	markdownInset         = semanticPopupPad + semanticPopupBorder
	markdownPreviewWidth  = float32(226)
	markdownPreviewHeight = float32(142)
)

var markdownFormatActions = [...]string{"bold", "italic", "strikethrough", "inlineCode", "link"}

func (a *App) markdownActionLabel(id string) string {
	lang := a.language()
	switch id {
	case "bold":
		return i18n.Shared(lang, "desktop.markdown.bold")
	case "italic":
		return i18n.Shared(lang, "desktop.markdown.italic")
	case "strikethrough":
		return i18n.Shared(lang, "desktop.markdown.strikethrough")
	case "inlineCode":
		return i18n.Shared(lang, "desktop.markdown.inlineCode")
	case "link":
		return i18n.Shared(lang, "desktop.markdown.link")
	case "table":
		return i18n.Shared(lang, "desktop.markdown.table")
	case "code":
		return i18n.Shared(lang, "desktop.markdown.code")
	case "quote":
		return i18n.Shared(lang, "desktop.markdown.quote")
	case "divider":
		return i18n.Shared(lang, "desktop.markdown.divider")
	case "bulletList":
		return i18n.Shared(lang, "desktop.markdown.bulletList")
	case "orderedList":
		return i18n.Shared(lang, "desktop.markdown.orderedList")
	case "taskList":
		return i18n.Shared(lang, "desktop.markdown.taskList")
	case "h1":
		return i18n.Shared(lang, "desktop.markdown.h1")
	case "h2":
		return i18n.Shared(lang, "desktop.markdown.h2")
	case "h3":
		return i18n.Shared(lang, "desktop.markdown.h3")
	case "h4":
		return i18n.Shared(lang, "desktop.markdown.h4")
	case "h5":
		return i18n.Shared(lang, "desktop.markdown.h5")
	case "h6":
		return i18n.Shared(lang, "desktop.markdown.h6")
	}
	return ""
}

func (a *App) markdownSource(group string, d *document) {
	if a.settings.MarkdownToolbar && !d.virtual && !d.view.ReadOnly() {
		ui.Part("markdown-toolbar")
		ui.Row().FillWidth().Height(formatHeight + 2*markdownGap).Shrink(0).PadX(markdownGap).Items(ui.Center).Clip().Children(func() {
			a.markdownButtons(d)
		})
		ui.Divider().Height(1)
	}
	a.documentView(group, d)
}

// Both bars deliberately leave the text surface focused on mouse down.
func (a *App) markdownButtons(d *document) {
	s := a.markdownEditing
	ready := s.current(d) && !s.slash && !d.view.IsComposing() && !d.view.HasExtraCarets()
	lang := a.language()
	for _, id := range markdownFormatActions {
		enabled := ready && s.index(id) >= 0
		label := a.markdownActionLabel(id)
		ui.Part(id)
		button := ui.Row().Size(formatButtonWidth, formatHeight).Center().Shrink(0).
			Radius(a.theme.Metrics.RadiusItem()).
			HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !enabled, SkipFocus: true, Cursor: gfx.PointerCursorHand})
		ink := a.colors.Subtle
		if enabled {
			button = button.Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
			ink = a.colors.Text
		}
		button.Tooltip(label).Children(func() {
			switch id {
			case "bold":
				ui.Text(i18n.Shared(lang, "desktop.markdown.boldSymbol")).Bold().FontSize(16).Color(ink)
			case "italic":
				ui.Text(i18n.Shared(lang, "desktop.markdown.italicSymbol")).Italic().FontSize(16).Color(ink)
			case "strikethrough":
				ui.Text(i18n.Shared(lang, "desktop.markdown.strikeSymbol")).Strike().FontSize(16).Color(ink)
			case "inlineCode":
				ui.Text(i18n.Shared(lang, "desktop.markdown.codeSymbol")).Mono().FontSize(13).Color(ink)
			case "link":
				ui.Icon(icons.Link2).Size(16, 16).Color(ink)
			}
		})
		if enabled && button.Clicked() {
			a.performed("markdown."+id, surfaceButton)
			a.startMarkdownEdit(d, id, 0)
			a.invalidator.Invalidate()
		}
	}
}

func (a *App) markdownFloatingBar(s *markdownEditing) {
	bounds := s.doc.lastArea
	anchor, ok := s.view.SelectionBounds()
	const width, height = float32(len(markdownFormatActions)*formatButtonWidth) + 2*markdownInset, formatHeight + 2*markdownInset
	if !ok || bounds.Width < width {
		return
	}
	x := min(max(anchor.X-width/2, bounds.X), bounds.Right()-width)
	y := anchor.Y - markdownGap - height
	if y < bounds.Y {
		y = anchor.Bottom() + markdownGap
	}
	if y+height > bounds.Bottom() {
		return
	}
	a.semanticPopup(x, y, width, height, i18n.Shared(a.language(), "desktop.markdown.format"), semanticPopupPad, func() {
		ui.Row().Items(ui.Center).Children(func() { a.markdownButtons(s.doc) })
	})
}

func (a *App) markdownChoiceGroup(id string) string {
	switch id {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return i18n.Shared(a.language(), "desktop.markdown.headings")
	case "bulletList", "orderedList", "taskList":
		return i18n.Shared(a.language(), "desktop.markdown.lists")
	default:
		return i18n.Shared(a.language(), "desktop.markdown.blocks")
	}
}

func (a *App) markdownChoices(s *markdownEditing) bool {
	const (
		choiceHeight = float32(34)
		groupHeight  = float32(25)
		choicePad    = float32(6)
		inset        = 2 * (choicePad + semanticPopupBorder)
	)
	anchor, ok := s.view.CaretRect()
	bounds := s.doc.lastArea
	if !ok || anchor.Y < bounds.Y || anchor.Bottom() > bounds.Bottom() || bounds.Width < 100 {
		return false
	}
	width := min(float32(248), bounds.Width)
	x := min(max(anchor.X, bounds.X), bounds.Right()-width)
	below := bounds.Bottom() - anchor.Bottom() - markdownGap
	above := anchor.Y - bounds.Y - markdownGap
	content := float32(len(s.items)) * choiceHeight
	var previous string
	for _, item := range s.items {
		if group := a.markdownChoiceGroup(item.Action); group != previous {
			content += groupHeight
			previous = group
		}
	}
	height := min(content+inset, max(above, below))
	if height < groupHeight+choiceHeight+inset {
		return false
	}
	y := anchor.Bottom() + markdownGap
	if height > below {
		y = anchor.Y - markdownGap - height
	}
	// A preview never arms Enter. Typing an absolute path must still work.
	active := s.index(s.selected)
	if active < 0 {
		active = max(0, s.index(s.hovered))
	}
	lang := a.language()
	a.semanticPopup(x, y, width, height, i18n.Shared(lang, "desktop.markdown.insert"), choicePad, func() {
		// Keep focus in the source even when scrolling.
		list := ui.Scroll().Scrollbars().FillWidth().Height(height - inset)
		list.Children(func() {
			top := float32(0)
			var previous string
			for i, item := range s.items {
				id := item.Action
				if title := a.markdownChoiceGroup(id); title != previous {
					previous = title
					ui.Row().Height(groupHeight).Shrink(0).PadX(8).Items(ui.Center).Children(func() {
						ui.Text(title).FontSize(12).Bold().Color(a.colors.Subtle)
					})
					top += groupHeight
				}
				if i == active && s.revealChoice {
					scroll := list.ScrollState()
					if top < scroll.Offset {
						scroll.ScrollTo(top)
					} else if bottom := top + choiceHeight; bottom > scroll.Offset+height-inset {
						scroll.ScrollTo(bottom - (height - inset))
					}
					s.revealChoice = false
				}
				ui.Key(id)
				row := ui.Row().FillWidth().Height(choiceHeight).Shrink(0).Items(ui.Center).Gap(9).PadX(7).Radius(7).
					HitWith(ui.ID(), a.markdownActionLabel(id), gfx.HitOptions{Role: gfx.RoleOption, SkipFocus: true,
						Selected: id == s.selected, Cursor: gfx.PointerCursorHand})
				// Opening or scrolling under a stationary pointer must not
				// replace the first preview or undo a keyboard selection.
				if row.State().Hovered && ui.Canvas().HoverCrossed() && id != s.hovered {
					s.hovered, s.selected = id, ""
					a.invalidator.Invalidate()
				}
				a.markdownChoiceRow(row, id, i == active, width)
				if row.Clicked() {
					a.applyMarkdownEdit(s, item)
				}
				top += choiceHeight
			}
		})
	})
	page := ui.PageBounds()
	px := x + width + 8
	if px+markdownPreviewWidth > page.Right()-markdownGap {
		px = x - 8 - markdownPreviewWidth
	}
	if px >= page.X+markdownGap && max(above, below) >= markdownPreviewHeight {
		py := min(y, bounds.Bottom()-markdownPreviewHeight)
		a.markdownInsertPreview(px, py, s.items[active].Action)
	}
	return true
}

func (a *App) markdownChoiceRow(row ui.Box, id string, active bool, width float32) {
	ink, tint := a.colors.Subtle, a.colors.Subtle.WithAlpha(0.12)
	if active {
		ink, tint = a.colors.Accent, a.colors.Accent.WithAlpha(0.15)
		row.Background(a.colors.Accent.WithAlpha(0.13))
	}
	row.Children(func() {
		var syntax string
		ui.Row().Size(25, 25).Shrink(0).Radius(6).Center().Background(tint).Children(func() {
			switch id {
			case "table":
				syntax = "|…|"
				ui.Icon(icons.LayoutGrid).Size(15, 15).Color(ink)
			case "code":
				syntax = "```"
				ui.Icon(icons.Braces).Size(16, 16).Color(ink)
			case "quote":
				syntax = ">"
				ui.Icon(icons.MessageSquare).Size(15, 15).Color(ink)
			case "divider":
				syntax = "***"
				ui.Icon(icons.Minus).Size(16, 16).Color(ink)
			case "bulletList":
				syntax = "-"
				ui.Icon(icons.ListTree).Size(16, 16).Color(ink)
			case "orderedList":
				syntax = "1."
				ui.Text(syntax).FontSize(13).Bold().Color(ink)
			case "taskList":
				syntax = "- [ ]"
				ui.Icon(icons.ListChecks).Size(16, 16).Color(ink)
			case "h1", "h2", "h3", "h4", "h5", "h6":
				syntax = strings.Repeat("#", int(id[1]-'0'))
				ui.Text(strings.ToUpper(id)).FontSize(12).Bold().Color(ink)
			}
		})
		label := ui.Text(a.markdownActionLabel(id)).FontSize(13).Color(a.colors.Text).Ellipsis().Grow(1).MinWidth(0)
		if active {
			label.Weight(gfx.WeightSemibold)
		}
		if width >= 192 {
			ui.Row().Height(19).Shrink(0).PadX(5).Radius(5).Center().Background(tint).Children(func() {
				ui.Text(syntax).Mono().FontSize(11).Color(ink)
			})
		}
	})
}

func (a *App) markdownInsertPreview(x, y float32, id string) {
	lang := a.language()
	title := i18n.Shared(lang, "desktop.markdown.insertPreview")
	ui.Part("markdown-insert-preview")
	a.semanticPopup(x, y, markdownPreviewWidth, markdownPreviewHeight, title, 12, func() {
		ui.Column().FillWidth().Height(markdownPreviewHeight - 26).Gap(12).Children(func() {
			ui.Text(title).FontSize(12).Bold().Color(a.colors.Subtle)
			switch id {
			case "table":
				ui.Column().FillWidth().Border(1, a.theme.Border).Radius(5).Clip().Children(func() {
					for i, cells := range [][2]string{
						{i18n.Shared(lang, "desktop.markdown.sampleName"), i18n.Shared(lang, "desktop.markdown.sampleCount")},
						{i18n.Shared(lang, "desktop.markdown.sampleTree"), "3"},
					} {
						line := ui.Row().FillWidth().Height(27).Items(ui.Center)
						if i == 0 {
							line.Background(a.colors.Subtle.WithAlpha(0.1))
						}
						line.Children(func() {
							for j, cell := range cells {
								if j == 1 {
									ui.Divider().Width(1).FillHeight()
								}
								ui.Row().Width(94).PadX(8).Children(func() {
									ui.Text(cell).FontSize(12).Color(a.colors.Text)
								})
							}
						})
					}
				})
			case "code":
				ui.Column().FillWidth().Pad(9).Gap(3).Radius(6).Background(a.colors.Subtle.WithAlpha(0.1)).Children(func() {
					for _, line := range strings.Split(i18n.Shared(lang, "desktop.markdown.sampleCode"), "\n") {
						ink := a.colors.Accent
						if strings.HasPrefix(line, " ") {
							ink = a.colors.Text
						}
						ui.Text(line).Mono().FontSize(12).Color(ink)
					}
				})
			case "quote":
				ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
					ui.Column().Size(3, 38).Radius(2).Background(a.colors.Accent)
					ui.Text(i18n.Shared(lang, "desktop.markdown.sampleQuote")).Italic().FontSize(13).Color(a.colors.Text)
				})
			case "divider":
				ui.Row().FillWidth().Height(52).Items(ui.Center).Children(func() {
					ui.Row().FillWidth().Height(2).Background(a.colors.Subtle.WithAlpha(0.5))
				})
			case "bulletList", "orderedList", "taskList":
				for i, sample := range []string{i18n.Shared(lang, "desktop.markdown.sampleListFirst"), i18n.Shared(lang, "desktop.markdown.sampleListSecond")} {
					ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
						switch id {
						case "taskList":
							ui.Icon(icons.Square).Size(14, 14).Color(a.colors.Subtle)
						case "orderedList":
							ui.Text([...]string{"1.", "2."}[i]).FontSize(13).Color(a.colors.Text)
						default:
							ui.Column().Size(5, 5).Radius(3).Background(a.colors.Text)
						}
						ui.Text(sample).FontSize(13).Color(a.colors.Text)
					})
				}
			case "h1", "h2", "h3", "h4", "h5", "h6":
				size := [...]float32{24, 21, 18, 16, 14, 12}[id[1]-'1']
				ui.Text(i18n.Shared(lang, "desktop.markdown.sampleHeading")).FontSize(size).Bold().Color(a.colors.Text)
				if id == "h1" || id == "h2" {
					ui.Divider().Height(1).FillWidth()
				}
			}
		})
	})
}
