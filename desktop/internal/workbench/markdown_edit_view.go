package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	formatButtonWidth = 60
	formatHeight      = 28
	markdownGap       = 4
	markdownInset     = semanticPopupPad + semanticPopupBorder
)

func (a *App) markdownActionLabel(id string) string {
	lang := a.language()
	switch id {
	case "bold":
		return i18n.Shared(lang, "desktop.markdown.bold")
	case "italic":
		return i18n.Shared(lang, "desktop.markdown.italic")
	case "link":
		return i18n.Shared(lang, "desktop.markdown.link")
	case "table":
		return i18n.Shared(lang, "desktop.markdown.table")
	case "code":
		return i18n.Shared(lang, "desktop.markdown.code")
	case "quote":
		return i18n.Shared(lang, "desktop.markdown.quote")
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
	for _, id := range []string{"bold", "italic", "link"} {
		enabled := ready && s.index(id) >= 0
		label := a.markdownActionLabel(id)
		ui.Part(id)
		button := ui.Row().Size(formatButtonWidth, formatHeight).Center().Gap(4).Shrink(0).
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
				ui.Text(label).Bold().FontSize(13).Color(ink)
			case "italic":
				ui.Text(label).Italic().FontSize(13).Color(ink)
			case "link":
				ui.Icon(icons.Link2).Size(14, 14).Color(ink)
				ui.Text(label).FontSize(13).Color(ink)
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
	const width, height = 3*formatButtonWidth + 2*markdownInset, formatHeight + 2*markdownInset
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

func (a *App) markdownChoices(s *markdownEditing) {
	anchor, ok := s.view.CaretRect()
	bounds := s.doc.lastArea
	if !ok || anchor.Y < bounds.Y || anchor.Bottom() > bounds.Bottom() || bounds.Width < 100 {
		return
	}
	width := min(float32(184), bounds.Width)
	x := min(max(anchor.X, bounds.X), bounds.Right()-width)
	below := bounds.Bottom() - anchor.Bottom() - markdownGap
	above := anchor.Y - bounds.Y - markdownGap
	selected := s.index(s.selected)
	rows := min(len(s.items), int((max(below, above)-2*markdownInset)/semanticRowHeight))
	if rows < 1 {
		return
	}
	first := max(0, selected-rows+1)
	height := float32(rows)*semanticRowHeight + 2*markdownInset
	y := anchor.Bottom() + markdownGap
	if height > below {
		y = anchor.Y - markdownGap - height
	}
	a.semanticPopup(x, y, width, height, i18n.Shared(a.language(), "desktop.markdown.insert"), semanticPopupPad, func() {
		for i := first; i < first+rows; i++ {
			item := s.items[i]
			label := a.markdownActionLabel(item.Action)
			if a.semanticRow(i, label, i == selected, func() {
				ui.Text(label).FontSize(13).Color(a.colors.Text).Ellipsis()
			}) {
				a.applyMarkdownEdit(s, item)
			}
		}
	})
}
