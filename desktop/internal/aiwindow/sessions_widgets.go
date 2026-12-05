package aiwindow

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// folderMenuWidth is the width of a folder's menu.
	folderMenuWidth = 200
	// folderMenuButton is the size of the button that opens a folder's menu.
	folderMenuButton = 28
	// modelNameWidth and modelTokensWidth are the widths of the columns of a session's models in its
	// details, so the costs after them line up; both give way in a narrow panel.
	modelNameWidth, modelTokensWidth = 200, 290
)

// byteSize is a size in bytes in decimal units, one decimal under ten: 340 KB, 1.2 MB.
func byteSize(n uint64) string {
	units := [...]string{"B", "KB", "MB", "GB", "TB"}
	size, unit := float64(n), 0
	for size >= 1000 && unit < len(units)-1 {
		size /= 1000
		unit++
	}
	if unit > 0 && size < 10 {
		return strconv.FormatFloat(size, 'f', 1, 64) + " " + units[unit]
	}
	return strconv.FormatFloat(size, 'f', 0, 64) + " " + units[unit]
}

// modelsText is the models a session called, the first two and how many more, such as
// "model-a, model-b +1": the sums by model when they are there, else the one model the list names.
func modelsText(session agents.RecordedSession, usage sessionUsage, known bool) string {
	var names []string
	if known {
		for _, summary := range usage.models {
			if name := modelOf(summary); name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return session.Model
	}
	text := names[0]
	if len(names) > 1 {
		text += ", " + names[1]
	}
	if len(names) > 2 {
		text += " +" + strconv.Itoa(len(names)-2)
	}
	return text
}

// folderMenu is the ⋯ button at the end of a folder's row, which row gave an identity, and while
// its menu is open the menu of what can be done to the folder: copy its path, and show it in the
// file manager. The button shows while the pointer or the keyboard is on the row and while its
// menu is open, and keeps its room otherwise, so the row does not move.
func (w *window) folderMenu(c ui.C, row ui.Box, cwd string) {
	s := &w.model.sessions
	open := s.menuOpen && s.menu == cwd
	label := i18n.Shared(w.lang, "desktop.aiWindow.sessions.folderActions")
	group := reveal(c.Part("actions"), row)
	if open {
		group = group.Opacity(1)
	}
	var button ui.Box
	group.Children(func() {
		button = w.rowButton(c.Part("more"), icons.Ellipsis, label, false)
	})
	clicked := button.Clicked()
	if open {
		stay := true
		pop := ui.PopoverSpec{Align: ui.End, Offset: 4, Width: folderMenuWidth, Padding: 4, ConsumeOutsidePress: true}
		ui.Popover(c.Part("menu"), button, &stay, pop, func() {
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				lead := func(icon gfx.Icon) func() {
					return func() { ui.Icon(c, icon).Size(13, 13).Color(w.pal.ctlFg).Shrink(0) }
				}
				if w.menuRow(c.Part("copy"), i18n.Shared(w.lang, "desktop.aiWindow.sessions.copyPath"), false, lead(icons.Copy), "") {
					c.After(func() {
						s.menuOpen = false
						w.model.copy(cwd)
					})
				}
				if w.model.opts.Reveal != nil && w.menuRow(c.Part("reveal"), w.revealLabel(), false, lead(icons.FolderOpen), "") {
					c.After(func() {
						s.menuOpen = false
						w.model.revealSession(cwd)
					})
				}
			})
		})
		if !stay {
			s.menuOpen = false
		}
	}
	if clicked && !open {
		s.menu, s.menuOpen = cwd, true
	}
}

// consentCard says why sessions may be missing: the agents whose plugins can read their sessions
// but have not been allowed to, as a row of chips, and a button to the settings page where the
// user allows them. It is the whole page's answer while none of the agents shown is readable.
func (w *window) consentCard(c ui.C, waiting []Agent, more bool) {
	p := &w.pal
	title := i18n.Shared(w.lang, "desktop.aiWindow.sessions.consentTitle")
	if more {
		title = i18n.Shared(w.lang, "desktop.aiWindow.sessions.consentTitleMore")
	}
	w.card(c.Part("consent")).PadSides(12, 14, 12, 14).Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(14).Items(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, title).FontSize(13).Weight(gfx.WeightSemibold).Color(p.fg)
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.agents.history.noConsent")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
			})
			if w.model.opts.OpenSessionSettings != nil &&
				w.textButton(c.Part("settings"), i18n.Shared(w.lang, "desktop.agents.history.openSettings"), icons.Settings, buttonAction, false) {
				c.After(w.model.openSessionSettings)
			}
		})
		ui.Flow(c).FillWidth().Gap(6).LineGap(6).Children(func() {
			for _, agent := range waiting {
				ui.Row(c.Key(agent.Key)).Height(26).PadSides(0, 10, 0, 8).Gap(6).Radius(13).Border(1, p.line).Items(ui.Center).Children(func() {
					w.agentIcon(c, agent.Key, 14)
					ui.Text(c, w.agentName(agent.Key)).FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
				})
			}
		})
	})
}

// modelsTable is the models a session called, in the details' value column: each one's name, what
// it used and the cost of its priced requests, or a dash for none.
func (w *window) modelsTable(c ui.C, models []agents.Summary) {
	p := &w.pal
	ui.Column(c.Part("models")).Grow(1).Shrink(1).MinWidth(0).Gap(5).Children(func() {
		for i, summary := range models {
			name := modelOf(summary)
			if name == "" {
				name = i18n.Shared(w.lang, "desktop.aiWindow.usage.noModel")
			}
			ui.Row(c.KeyInt(i)).FillWidth().Gap(12).Items(ui.Center).Children(func() {
				ui.Text(c, name).FontSize(12).Color(p.fg).Ellipsis().Width(modelNameWidth).Shrink(1).MinWidth(0)
				ui.Text(c, w.tokensBreakdown(sums(summary.Tokens))).FontSize(11.5).Color(p.muted).Ellipsis().Width(modelTokensWidth).Shrink(1).MinWidth(0)
				cost, ink := "—", p.faint
				if summary.Cost != nil && summary.Cost.PricedCalls > 0 {
					cost, ink = w.money(summary.Cost.USD), p.green
				}
				ui.Text(c, cost).FontSize(12).Color(ink).Width(56).Shrink(0).TextEnd()
			})
		}
	})
}

// fileLine is the path of a session's record in the details, which a click shows in the file
// manager when the host can.
func (w *window) fileLine(c ui.C, path string) {
	p := &w.pal
	shown := w.homePath(path)
	if w.model.opts.Reveal == nil {
		ui.Text(c, shown).FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		return
	}
	tip := w.revealLabel()
	link := ui.ButtonBase(c.Part("file"), shown).Shrink(1).MinWidth(0).Height(20).Radius(4).Items(ui.Center).Focus(w.focusRing()).
		Hover(ui.Look{}.Color(p.accent)).Tooltip(tip)
	link.Children(func() {
		ui.Text(c, shown).FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
	})
	if link.Clicked() {
		c.After(func() { w.model.revealSession(path) })
	}
}
