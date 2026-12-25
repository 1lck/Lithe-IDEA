package ui

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/i18n"
	"alma-herdr/theme"
)

const (
	railWidth      float32 = 44
	tabStripHeight float32 = 34
)

// shell stands in for an editor in the app's own window, so that the views work
// there as they do in one: a bar with their button on the left, the history
// beside it, pages with tabs in the middle and a panel on the right.
type shell struct {
	app         *App
	historyOpen bool
	chatOpen    bool
}

var _ Host = (*shell)(nil)

func (s *shell) ShowChat(place Place) {
	s.chatOpen = true
	s.app.ChatAt(place)
}

func (s *shell) view() {
	a := s.app
	p := a.palette
	ui.Row().Fill().Background(p.Canvas).Children(func() {
		s.renderRail(p)
		hairline(p)
		room := ui.PageBounds().Width - railWidth - 1
		if s.historyOpen {
			ui.Column().Width(theme.SidebarWidth).FillHeight().Shrink(0).Children(a.historyView)
			hairline(p)
			room -= theme.SidebarWidth + 1
		}
		var side float32
		if s.chatOpen && a.place == PlaceSidebar {
			side = min(max(room*0.42, 360), 480)
			room -= side + 1
		}
		ui.Column().Grow(1).Basis(0).MinWidth(0).FillHeight().Clip().Children(func() { s.renderEditor(p, room) })
		if side > 0 {
			hairline(p)
			ui.Column().Width(side).FillHeight().Shrink(0).Clip().Children(func() { a.chatView(side) })
		}
	})
}

// renderRail draws the editor's bar of buttons. Only the first is the views' own.
func (s *shell) renderRail(p theme.Palette) {
	a := s.app
	ui.Column().Width(railWidth).FillHeight().Items(ui.Center).PadY(8).Gap(4).Background(p.Sidebar).Shrink(0).Children(func() {
		waiting := false
		for _, sess := range a.backend.Sessions() {
			waiting = waiting || sess.NeedsAttention()
		}
		label := "Show conversations"
		if s.historyOpen {
			label = "Hide conversations"
		}
		if railButton(p, label, iconMessages, s.historyOpen, waiting).Clicked() {
			s.historyOpen = !s.historyOpen
		}
		ui.Spacer()
		s.renderThemeButton(p)
	})
}

func railButton(p theme.Palette, label string, icon gfx.Icon, active, dot bool) ui.Box {
	ui.Key("rail-" + label)
	b := ui.ButtonBase(label).
		Size(30, 30).
		Radius(theme.RadiusRow).
		Center().
		Hover(ui.Look{}.Background(p.Hover)).
		Pressed(ui.Look{}.Background(p.Selected)).
		Shrink(0)
	color := p.MutedForeground
	if active {
		b = b.Background(p.Selected)
		color = p.Foreground
	}
	return b.Children(func() {
		ui.Icon(icon).Size(16, 16).Color(color)
		if dot {
			ui.Container().Absolute().Top(4).Right(4).Size(6, 6).Radius(theme.RadiusPill).Background(p.StatusBlocked)
		}
	})
}

// renderThemeButton chooses the theme, which is the editor's to choose.
func (s *shell) renderThemeButton(p theme.Palette) {
	a := s.app
	icon := iconSun
	if p.Dark {
		icon = iconMoon
	}
	anchor := railButton(p, "Theme: "+a.mode.Label(), icon, false, false)
	if anchor.Clicked() {
		a.themeMenuOpen = !a.themeMenuOpen
	}
	ui.Popover(anchor, &a.themeMenuOpen, ui.PopoverSpec{
		Side: style.PopoverRight, Align: ui.End, Offset: 6,
		Width: 148, Padding: 5, Radius: theme.RadiusPopup,
	}, func() {
		ui.Column().FillWidth().Gap(2).Children(func() {
			for _, m := range theme.AllModes() {
				if renderMenuRow(p, "Theme ", string(m), m.Label(), a.mode == m) {
					a.SetMode(m)
					a.themeMenuOpen = false
				}
			}
		})
	})
}

// renderMenuRow draws one choice of a menu and reports a click on it.
func renderMenuRow(p theme.Palette, kind, value, label string, selected bool) bool {
	ui.Key("menu-" + kind + value)
	return ui.ButtonBase(kind + label).FillWidth().Height(26).PadX(8).Gap(6).Radius(theme.RadiusControl).Items(ui.Center).
		Hover(ui.Look{}.Background(p.Hover)).Children(func() {
		ui.Text(label).FontSize(theme.FontControl).Color(p.Foreground).Ellipsis().Grow(1).Shrink(1)
		if selected {
			ui.Icon(iconCheck).Size(11.5, 11.5).Color(p.Foreground).Shrink(0)
		}
	}).Clicked()
}

// renderEditor draws the pages. The chat is the only one there is.
func (s *shell) renderEditor(p theme.Palette, width float32) {
	a := s.app
	if !s.chatOpen || a.place != PlaceEditor {
		ui.Column().Fill().Center().Gap(6).Pad(24).Children(func() {
			ui.Text(i18n.T("lithe.shell.empty", "No page open")).FontSize(theme.FontProse).Weight(gfx.WeightMedium).Color(p.MutedForeground)
			ui.Text(i18n.T("lithe.shell.emptyHint", "Pick a conversation on the left to open it.")).FontSize(theme.FontBody).Color(p.MutedForeground).TextCenter()
		})
		return
	}
	ui.Row().FillWidth().Height(tabStripHeight).Background(p.Sidebar).Shrink(0).Children(func() {
		ui.Row().FillHeight().MaxWidth(260).PadSides(0, 6, 0, 12).Gap(7).Items(ui.Center).Background(p.Canvas).Children(func() {
			if sess, ok := a.activeSession(); ok {
				renderAgentMark(p, sess.Agent, 13, false)
			}
			ui.Text(a.ChatTitle()).FontSize(theme.FontControl).Color(p.Foreground).Ellipsis().Shrink(1).MinWidth(0)
			closing := ui.ButtonBase(i18n.T("lithe.shell.close", "Close page")).Size(18, 18).Radius(theme.RadiusCode).Center().Shrink(0).
				Hover(ui.Look{}.Background(p.Hover)).
				Children(func() { ui.Icon(iconX).Size(10, 10).Color(p.MutedForeground) })
			if closing.Clicked() {
				s.chatOpen = false
			}
		})
		hairline(p)
	})
	ui.Container().FillWidth().Height(1).Background(p.LineSoft).Shrink(0)
	a.chatView(width)
}
