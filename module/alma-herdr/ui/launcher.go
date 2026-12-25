package ui

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// renderNewButton starts a conversation with the CLI picked from its panel.
func (a *App) renderNewButton(p theme.Palette) {
	label := i18n.T("herdr.newTab.title", "New chat")
	ui.Key("new-chat")
	b := ui.ButtonBase(label).Height(26).PadSides(0, 9, 0, 7).Gap(6).Radius(theme.RadiusRow).Items(ui.Center).Shrink(1).MinWidth(0).
		Hover(ui.Look{}.Background(p.Hover))
	if a.launcherOpen {
		b.Background(p.Hover)
	}
	b.Children(func() {
		ui.Icon(iconSquarePen).Size(13.5, 13.5).Color(p.ControlForeground).Shrink(0)
		ui.Text(label).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(p.Foreground).Ellipsis().Shrink(1).MinWidth(0)
	})
	if b.Clicked() {
		a.launcherOpen = !a.launcherOpen
	}
	ui.Popover(b, &a.launcherOpen, ui.PopoverSpec{
		Side: style.PopoverBottom, Align: ui.Start, Offset: 5, Width: 212, Padding: 4, Radius: theme.RadiusPopup,
	}, func() {
		ui.Column().FillWidth().Gap(1).Children(func() {
			for _, agent := range core.AllAgents() {
				if a.renderAgentOption(p, agent) {
					a.launchSession(agent)
				}
			}
		})
	})
}

func (a *App) renderAgentOption(p theme.Palette, agent core.AgentKind) bool {
	ui.Key("launch-" + string(agent))
	return ui.ButtonBase(i18n.T("herdr.launch.ready", "New {{name}} chat", "name", agent.DisplayName())).
		FillWidth().Height(28).PadX(7.5).Gap(8).Radius(theme.RadiusRow).Items(ui.Center).Hover(ui.Look{}.Background(p.Hover)).Children(func() {
		renderAgentMark(p, agent, 14, false)
		ui.Text(agent.DisplayName()).FontSize(theme.FontControl).Color(p.Foreground).Ellipsis().Grow(1).MinWidth(0)
		ui.Text(agent.Command()).FontSize(10.5).Mono().Color(p.MutedForeground.WithAlpha(.75)).Shrink(0)
	}).Clicked()
}

// renderLaunchError says below the list why a CLI did not start.
func (a *App) renderLaunchError(p theme.Palette, fail *launchFailure) {
	ui.Key("launch-error")
	ui.Column().FillWidth().PadSides(0, 8, 8, 8).Shrink(0).Children(func() {
		ui.Column().FillWidth().PadSides(9, 10, 9, 10).Gap(6).Radius(theme.RadiusRow).Background(p.Destructive.WithAlpha(.07)).Children(func() {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Icon(iconAlertCircle).Size(12, 12).Color(p.Destructive).Shrink(0)
				ui.Text(fail.title).FontSize(theme.FontSub).Weight(gfx.WeightMedium).Color(p.Destructive).Ellipsis().Grow(1).MinWidth(0)
			})
			ui.Wrap(fail.detail).FontSize(theme.FontMeta).LineHeight(15.5).Color(p.Foreground.WithAlpha(.8))
			ui.Row().FillWidth().Gap(6).Justify(ui.End).Children(func() {
				if textButton(p, i18n.T("common.dismiss", "Dismiss"), false).Clicked() {
					a.launchErr = nil
				}
				if textButton(p, i18n.T("common.retry", "Retry"), false).Clicked() {
					a.launchSession(fail.agent)
				}
			})
		})
	})
}
