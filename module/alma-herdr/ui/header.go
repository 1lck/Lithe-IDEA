package ui

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// renderHeader draws the bar above the chat: what it shows, the "Chat | Terminal"
// switch, and the button that moves the chat to its other place.
func (a *App) renderHeader(p theme.Palette, sess core.Session, open bool) {
	narrow := a.narrow()
	left := float32(20)
	if narrow {
		left = 12
	}
	ui.Row().
		FillWidth().
		Height(theme.HeaderHeight).
		PadSides(0, 10, 0, left).
		Items(ui.Center).
		Gap(8).
		Background(p.Canvas).
		Shrink(0).
		Children(func() {
			if a.shell == nil || narrow {
				a.renderMoveButton(p)
			}
			if open && a.chatWidth >= 365 {
				a.renderBreadcrumb(p, sess, narrow)
			}
			ui.Spacer()
			if open {
				a.renderViewSegmented(p)
			}
			if a.shell != nil && !narrow {
				a.renderMoveButton(p)
			}
		})
}

// renderBreadcrumb names the conversation, and where there is room its folder,
// branch and CLI.
func (a *App) renderBreadcrumb(p theme.Palette, sess core.Session, narrow bool) {
	if narrow {
		renderAgentMark(p, sess.Agent, true)
	}
	ui.Row().Items(ui.Center).Gap(6).Shrink(1).MinWidth(0).Children(func() {
		if label := a.workspaceLabel(sess.WorkspaceID); label != "" && !narrow {
			ui.Text(label).FontSize(theme.FontBody).Color(p.MutedForeground).Shrink(0)
			ui.Text("/").FontSize(12).Color(p.MutedForeground.WithAlpha(0.5)).Shrink(0)
		}
		ui.Text(sess.DisplayTitle()).
			FontSize(theme.FontBody).
			Weight(gfx.WeightMedium).
			Color(p.Foreground).
			Ellipsis().
			Shrink(1)
	})
	if narrow {
		return
	}
	if branch := sess.EffectiveGitBranch(); branch != "" {
		ui.Row().Items(ui.Center).Gap(4).PadSides(2, 6, 2, 6).Shrink(0).Children(func() {
			ui.Icon(iconGitBranch).Size(10.5, 10.5).Color(p.MutedForeground).Shrink(0)
			ui.Text(branch).FontSize(theme.FontSub).Color(p.MutedForeground).Ellipsis()
		})
	}
	renderAgentPill(p, sess.Agent)
}

// renderMoveButton moves the chat between the editor and the sidebar.
func (a *App) renderMoveButton(p theme.Palette) {
	label, icon := "Move chat to the sidebar", iconPanelRight
	if a.place == PlaceSidebar {
		label, icon = "Move chat to the editor", iconPanelTop
	}
	move := ui.ButtonBase(label).
		Size(theme.IconButtonSize, theme.IconButtonSize).
		Radius(theme.RadiusRow).
		Center().
		Hover(ui.Look{}.Background(p.Hover)).
		Pressed(ui.Look{}.Background(p.Selected)).
		Tooltip(label).
		Shrink(0).
		Children(func() { ui.Icon(icon).Size(15, 15).Color(p.ControlForeground) })
	if move.Clicked() {
		a.moveChat()
	}
}

func (a *App) renderViewSegmented(p theme.Palette) {
	trackBg := p.Foreground.WithAlpha(0.045)
	ui.Row().
		Items(ui.Center).
		Pad(2).
		Gap(2).
		Radius(theme.RadiusRow).
		Background(trackBg).
		Shrink(0).
		Children(func() {
			segBtn := func(label string, target ViewMode) {
				active := a.viewMode == target
				ui.Key("seg-view-" + label)
				b := ui.ButtonBase(label).
					Height(22).
					PadX(9).
					Radius(5).
					Center()
				fg := p.MutedForeground
				if active {
					fg = p.Foreground
					if p.Dark {
						b = b.Background(p.Foreground.WithAlpha(0.10))
					} else {
						b = b.Background(p.Canvas).Border(1, p.Border)
					}
				} else {
					b = b.Hover(ui.Look{}.Background(p.Foreground.WithAlpha(0.04)))
				}
				b.Children(func() {
					weight := gfx.WeightRegular
					if active {
						weight = gfx.WeightMedium
					}
					ui.Text(label).FontSize(12).Weight(weight).Color(fg)
				})
				if b.Clicked() {
					a.SetViewMode(target)
				}
			}
			segBtn("Chat", ViewChat)
			segBtn("Terminal", ViewTerminal)
		})
}
