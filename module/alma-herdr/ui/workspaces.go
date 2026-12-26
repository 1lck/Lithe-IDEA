package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

const (
	// chipsShown is how many workspaces stay in sight, with All, once there are
	// more than one above that: a "+1" would take the room of the one it hides.
	chipsShown = 9
	// workspaceSearchFrom is how many there have to be for a search to be of use.
	workspaceSearchFrom = 6
)

// workspacePicker is the panel with the workspaces that have no chip.
type workspacePicker struct {
	open  bool
	query string
	focus bool
}

// foldWorkspaces picks the workspaces that get a chip: those with news last, and
// always the folder of the editor and the one chosen. Both parts keep the order
// of list, so that a chip does not move as its conversations do.
func foldWorkspaces(list []core.Workspace, sessions []core.Session, home, selected string) (shown, hidden []core.Workspace) {
	room := chipsShown - 1 // All
	if len(list) <= room+1 {
		return list, nil
	}
	last := map[string]time.Time{}
	for _, s := range sessions {
		if s.LastActive.After(last[s.WorkspaceID]) {
			last[s.WorkspaceID] = s.LastActive
		}
	}
	first := func(w core.Workspace) int {
		if w.ID == selected || home != "" && w.Folder == home {
			return 0
		}
		return 1
	}
	byNews := slices.Clone(list)
	slices.SortStableFunc(byNews, func(x, y core.Workspace) int {
		return cmp.Or(first(x)-first(y), last[y.ID].Compare(last[x.ID]))
	})
	for _, w := range list {
		if slices.ContainsFunc(byNews[:room], func(o core.Workspace) bool { return o.ID == w.ID }) {
			shown = append(shown, w)
		} else {
			hidden = append(hidden, w)
		}
	}
	return shown, hidden
}

func (a *App) renderWorkspaceChips(p theme.Palette, workspaces []core.Workspace) {
	sessions := a.backend.Sessions()
	waiting := map[string]bool{}
	for _, s := range sessions {
		if s.NeedsAttention() {
			waiting[s.WorkspaceID] = true
		}
	}
	shown, hidden := foldWorkspaces(workspaces, sessions, a.opts.Workspace, a.selectedWorkspace)
	ui.Flow().FillWidth().Gap(2).LineGap(2).PadY(2).Children(func() {
		a.renderWorkspaceChip(p, "", i18n.T("herdr.sidebar.all", "All"), "", false)
		for _, ws := range shown {
			a.renderWorkspaceChip(p, ws.ID, ws.Title(), core.ShortCwd(ws.Folder), waiting[ws.ID])
		}
		if len(hidden) > 0 {
			a.renderMoreWorkspaces(p, workspaces, hidden, waiting)
		}
	})
}

// renderMoreWorkspaces is the chip that stands for hidden and opens a panel with
// all of them.
func (a *App) renderMoreWorkspaces(p theme.Palette, all, hidden []core.Workspace, waiting map[string]bool) {
	pick := &a.workspaces
	n := strconv.Itoa(len(hidden))
	label := i18n.T("herdr.sidebar.wsMore", "{{count}} more", "count", n)
	ui.Key("ws-chip-more")
	b := ui.ButtonBase(label).Height(26).PadX(8).Gap(4).Radius(theme.RadiusRow).Items(ui.Center).Shrink(0)
	a.tipOn(b, label)
	ink := p.MutedForeground
	if pick.open {
		ink = p.Foreground
		b.Background(p.Hover)
	} else {
		b.Hover(ui.Look{}.Background(p.Hover))
	}
	b.Children(func() {
		if slices.ContainsFunc(hidden, func(w core.Workspace) bool { return waiting[w.ID] }) {
			renderStatusDot(p.StatusBlocked, 7)
		}
		ui.Text("+" + n).FontSize(12).Weight(gfx.WeightMedium).Color(ink)
		ui.Icon(iconChevronDown).Size(10.5, 10.5).Color(ink.WithAlpha(ink.Alpha * .8))
	})
	if b.Clicked() {
		*pick = workspacePicker{open: !pick.open, focus: true}
	}
	ui.Popover(b, &pick.open, ui.PopoverSpec{
		Side: style.PopoverBottom, Align: ui.Start, Offset: 5, Width: 240, Padding: 4, Radius: theme.RadiusPopup,
	}, func() {
		if len(all) >= workspaceSearchFrom {
			a.renderWorkspaceSearch(p)
		}
		query := strings.ToLower(strings.TrimSpace(pick.query))
		list := slices.DeleteFunc(slices.Clone(all), func(w core.Workspace) bool {
			return !strings.Contains(strings.ToLower(w.Title()+"\n"+w.Folder), query)
		})
		if len(list) == 0 {
			ui.Text(i18n.T("commandPalette.noResults", "No results found.")).FontSize(theme.FontControl).Color(p.MutedForeground).PadSides(6, 8, 8, 8)
			return
		}
		const row = 40
		ui.Scroll().FillWidth().Height(min(float32(len(list))*row, 7.5*row)).Children(func() {
			ui.Column().FillWidth().Children(func() {
				for _, ws := range list {
					if a.renderWorkspaceOption(p, ws, waiting[ws.ID], row) {
						a.selectedWorkspace, pick.open = ws.ID, false
					}
				}
			})
		})
	})
}

func (a *App) renderWorkspaceSearch(p theme.Palette) {
	pick := &a.workspaces
	label := i18n.T("lithe.sidebar.wsSearch", "Search workspaces")
	ui.Row().FillWidth().Height(30).PadX(8).Gap(7).Items(ui.Center).Children(func() {
		ui.Icon(iconSearch).Size(12, 12).Color(p.MutedForeground).Shrink(0)
		ui.Key("ws-search")
		field := ui.TextFieldBase(&pick.query, label, label).Grow(1).MinWidth(0).FontSize(theme.FontControl).
			OnKey(func(ev gfx.KeyEvent) gfx.EventResult {
				if ev.Key != gfx.KeyEscape {
					return gfx.EventResult{}
				}
				pick.open = false
				return gfx.EventResult{Handled: true, Repaint: true}
			})
		if pick.focus {
			pick.focus = false
			field.RequestFocus()
		}
	})
}

func (a *App) renderWorkspaceOption(p theme.Palette, ws core.Workspace, waiting bool, height float32) bool {
	ui.Key("ws-option-" + ws.ID)
	return ui.ButtonBase(ws.Title() + " " + ws.Folder).FillWidth().Height(height).PadX(8).Gap(7).Radius(theme.RadiusRow).Items(ui.Center).
		Hover(ui.Look{}.Background(p.Hover)).Children(func() {
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(ws.Title()).FontSize(theme.FontControl).LineHeight(16).Color(p.Foreground).Ellipsis().FillWidth().MinWidth(0)
			if ws.Folder != "" {
				ui.Text(core.ShortCwd(ws.Folder)).FontSize(10.5).LineHeight(14).Color(p.MutedForeground).Ellipsis().FillWidth().MinWidth(0)
			}
		})
		if waiting {
			renderStatusDot(p.StatusBlocked, 7)
		}
		if a.selectedWorkspace == ws.ID {
			ui.Icon(iconCheck).Size(11.5, 11.5).Color(p.Foreground).Shrink(0)
		}
	}).Clicked()
}
