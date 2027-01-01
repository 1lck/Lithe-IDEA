package aiwindow

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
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
func (w *window) folderMenu(row ui.Box, cwd string) {
	s := &w.model.sessions
	open := s.menuOpen && s.menu == cwd
	label := i18n.Shared(w.lang, "desktop.aiWindow.sessions.folderActions")
	ui.Part("actions")
	group := reveal(row)
	if open {
		group = group.Opacity(1)
	}
	var button ui.Box
	group.Children(func() {
		ui.Part("more")
		button = w.rowButton(icons.Ellipsis, label, false)
	})
	clicked := button.Clicked()
	if open {
		stay := true
		pop := ui.PopoverSpec{Align: ui.End, Offset: 4, Width: folderMenuWidth, Padding: 4, ConsumeOutsidePress: true}
		ui.Part("menu")
		ui.Popover(button, &stay, pop, func() {
			ui.Column().FillWidth().Gap(1).Children(func() {
				lead := func(icon gfx.Icon) func() {
					return func() { ui.Icon(icon).Size(13, 13).Color(w.pal.ctlFg).Shrink(0) }
				}
				ui.Part("copy")
				if w.menuRow(i18n.Shared(w.lang, "desktop.aiWindow.sessions.copyPath"), false, lead(icons.Copy), "") {
					ui.After(func() {
						s.menuOpen = false
						w.model.copy(cwd)
					})
				}
				if w.model.opts.Reveal != nil {
					ui.Part("reveal")
					if w.menuRow(w.revealLabel(), false, lead(icons.FolderOpen), "") {
						ui.After(func() {
							s.menuOpen = false
							w.model.revealSession(cwd)
						})
					}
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

// modelsTable is the models a session called, in the details' value column: each one's name, what
// it used and the cost of its priced requests, or a dash for none.
func (w *window) modelsTable(models []agents.Summary) {
	p := &w.pal
	ui.Part("models")
	ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(5).Children(func() {
		for i, summary := range models {
			name := w.displayModel(modelOf(summary))
			if name == "" {
				name = i18n.Shared(w.lang, "desktop.aiWindow.usage.noModel")
			}
			ui.KeyInt(i)
			ui.Row().FillWidth().Gap(12).Items(ui.Center).Children(func() {
				ui.Text(name).FontSize(12).Color(p.fg).Ellipsis().Width(modelNameWidth).Shrink(1).MinWidth(0)
				ui.Text(w.tokensBreakdown(sums(summary.Tokens))).FontSize(11.5).Color(p.muted).Ellipsis().Width(modelTokensWidth).Shrink(1).MinWidth(0)
				cost, ink := "—", p.faint
				if summary.Cost != nil && summary.Cost.PricedCalls > 0 {
					cost, ink = w.money(summary.Cost.USD), p.green
				}
				ui.Text(cost).FontSize(12).Color(ink).Width(56).Shrink(0).TextEnd()
			})
		}
	})
}

// fileLine is the path of a session's record in the details, which a click shows in the file
// manager when the host can.
func (w *window) fileLine(path string) {
	p := &w.pal
	shown := w.homePath(path)
	if w.model.opts.Reveal == nil {
		ui.Text(shown).FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		return
	}
	tip := w.revealLabel()
	ui.Part("file")
	link := ui.ButtonBase(shown).Shrink(1).MinWidth(0).Height(20).Radius(4).Items(ui.Center).Focus(w.focusRing()).
		Hover(ui.Look{}.Color(p.accent)).Tooltip(tip)
	link.Children(func() {
		ui.Text(shown).FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
	})
	if link.Clicked() {
		ui.After(func() { w.model.revealSession(path) })
	}
}
