package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentShellPicker draws the prototype's picker surface and its searchable agent rows.
func (a *App) agentShellPicker(c ui.C, p *project, anchor ui.Box, owner *agentConversation) {
	v := &a.agentsView
	lang := a.language()
	open := true
	query := &v.switcherQuery
	targetEditor := owner != nil
	title := i18n.Shared(lang, "desktop.agents.picker.title")
	if targetEditor {
		title = i18n.Shared(lang, "desktop.agents.picker.titleTab")
	}
	var field ui.Box
	spec := ui.PopoverSpec{Side: components.PopoverBottom, Align: ui.End, Offset: 5, Width: 372, Padding: 1, Margin: 40, ConsumeOutsidePress: true}
	closed := a.agentPopover(c, anchor, &open, spec, func() {
		t := a.agentTokens()
		ui.Column(c).FillWidth().Gap(0).Children(func() {
			ui.Row(c.Part("head")).FillWidth().Height(28.75).PadSides(6, 10, 6, 10).Items(ui.Center).Justify(ui.Between).Background(t.elevated).Children(func() {
				ui.Text(c, title).FontSize(10.5).Weight(gfx.WeightSemibold).Color(t.textMuted).Ellipsis().Shrink(1).MinWidth(0)
				ui.Text(c, i18n.Shared(lang, "desktop.agents.picker.keys")).Mono().FontSize(10.5).Color(t.textMuted).Shrink(0)
			})
			ui.Row(c.Part("search")).FillWidth().Height(31.5).PadSides(7, 10, 7, 10).Gap(6).Items(ui.Center).Background(t.elevated).Children(func() {
				ui.Icon(c, icons.Search).Size(13, 13).Color(t.textMuted)
				searchPlaceholder := i18n.Shared(lang, "desktop.agents.picker.searchPlaceholderOne")
				if len(v.catalog) != 1 {
					searchPlaceholder = i18n.SharedFormat(lang, "desktop.agents.picker.searchPlaceholder", map[string]string{"count": strconv.Itoa(len(v.catalog))})
				}
				field = ui.TextField(c.Key("query"), query, i18n.Shared(lang, "desktop.agents.picker.searchLabel"), searchPlaceholder).FillWidth().Shrink(1).MinWidth(0).Height(16.5).Border(0, gfx.Color{}).Background(gfx.Color{})
			})
			field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if event.Release || event.Modifiers != 0 {
					return gfx.EventResult{}
				}
				if event.Key == gfx.KeyEscape {
					v.menu, v.menuFor = agentsMenuNone, nil
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
			})
			ui.Row(c.Part("search-divider")).FillWidth().Height(1).Background(t.borderSubtle)
			matches := make([]agents.CatalogAgent, 0, len(v.catalog))
			needle := strings.ToLower(strings.TrimSpace(*query))
			for _, agent := range v.catalog {
				if needle == "" || strings.Contains(strings.ToLower(agent.DisplayName), needle) || strings.Contains(strings.ToLower(agent.Tool), needle) || strings.Contains(strings.ToLower(agent.PluginID), needle) {
					matches = append(matches, agent)
				}
			}
			list := ui.Scroll(c.Part("list")).Scrollbars().FillWidth().Gap(2).Pad(5).MaxHeight(260)
			if len(matches) == 0 {
				list = list.MinHeight(56)
			}
			list.Children(func() {
				for index, agent := range matches {
					row := ui.ButtonBase(c.KeyInt(index), agent.DisplayName).FillWidth().Height(46.5).PadSides(6, 8, 6, 8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).Tooltip(agent.DisplayName).
						Hover(ui.Look{}.Background(t.surfaceHover))
					row.Children(func() {
						a.agentBadge(c, agent.Key())
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(0).Children(func() {
							ui.Text(c, agent.DisplayName).FillWidth().FontSize(12).Weight(gfx.WeightMedium).Color(t.textPrimary).Ellipsis()
							ui.Text(c, agent.Tool).FillWidth().FontSize(11).Color(t.textMuted).Ellipsis()
						})
					})
					if row.Clicked() && a.canStartConversation(agent) {
						c.After(func() {
							v.menu, v.menuFor = agentsMenuNone, nil
							a.startConversationIn(p, agent, "", targetEditor)
						})
					}
				}
				if len(matches) == 0 {
					ui.Text(c, i18n.Shared(lang, "desktop.agents.picker.noMatches")).FontSize(12).Color(t.textMuted).Pad(8)
				}
			})
			ui.Row(c.Part("footer-divider")).FillWidth().Height(1).Background(t.borderSubtle)
			ui.Row(c.Part("footer")).FillWidth().Height(37).PadSides(7, 10, 7, 10).Items(ui.Center).Justify(ui.Between).Background(t.elevated).Children(func() {
				installedCount := i18n.Shared(lang, "desktop.agents.picker.installedCountOne")
				if len(v.catalog) != 1 {
					installedCount = i18n.SharedFormat(lang, "desktop.agents.picker.installedCount", map[string]string{"count": strconv.Itoa(len(v.catalog))})
				}
				ui.Text(c, installedCount).FontSize(11).Color(t.textMuted).Ellipsis().Shrink(1).MinWidth(0)
				market := i18n.Shared(lang, "desktop.agents.openMarketplace")
				button := ui.ButtonBase(c.Part("marketplace"), market).Height(23).PadX(7).Radius(agentRadiusXS).Tooltip(market).Hover(ui.Look{}.Background(t.surfaceHover).Color(t.textPrimary))
				button.Children(func() { ui.Text(c, market).FontSize(11).Color(t.accentText).Ellipsis() })
				if button.Clicked() {
					c.After(func() {
						v.menu, v.menuFor = agentsMenuNone, nil
						a.openSettingsPage(surfaceButton, settingsMarketplace)
					})
				}
			})
		})
	})
	if closed || !open {
		v.menu, v.menuFor = agentsMenuNone, nil
	}
}
