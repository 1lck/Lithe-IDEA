package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// The past conversations are the ones the user archived. Alma lists them in a
// dialog; beside an editor they take the place of the list, so that reading one
// after the other does not cover the page they are read in.
type pastPage struct {
	open  bool
	query string
	focus bool // the search field, as the page opens
}

// pastSearchFrom is how many there have to be for a search to be of use.
const pastSearchFrom = 6

func (a *App) openPast() { a.past = pastPage{open: true, focus: true} }

func (a *App) closePast() {
	a.past = pastPage{}
	if s, ok := a.activeSession(); ok && s.Archived {
		a.leaveArchived()
	}
}

// leaveArchived goes back from a past conversation to one of the list.
func (a *App) leaveArchived() {
	a.activeSessionID = ""
	if sessions := a.listedSessions(); len(sessions) > 0 {
		a.activeSessionID = sessions[0].ID
	}
}

// renderPastRow leads to the page, under the list, while there is anything on it.
func (a *App) renderPastRow(p theme.Palette) {
	count := len(a.archivedSessions())
	if count == 0 {
		return
	}
	title := i18n.T("herdr.archive.title", "Past chats")
	ui.Key("past")
	row := ui.ButtonBase(title).FillWidth().PadSides(4, 8, 4, 8).Gap(6).MarginTop(9).Radius(theme.RadiusControl).Items(ui.Center)
	over := ui.Look{}.Color(p.ControlForeground)
	row.Children(func() {
		ui.Icon(iconArchive).Size(11, 11).Color(p.MutedForeground).Shrink(0).StateFrom(row).Hover(over)
		ui.Text(title).FontSize(theme.FontMeta).LineHeight(15.75).Weight(gfx.WeightMedium).Color(p.MutedForeground).StateFrom(row).Hover(over)
		ui.Spacer()
		ui.Text(strconv.Itoa(count)).FontSize(theme.FontMeta).Color(p.MutedForeground).StateFrom(row).Hover(over)
	})
	if row.Clicked() {
		a.openPast()
	}
}

// renderPast draws the page: a way back, a search, and the conversations under
// the workspace each was in.
func (a *App) renderPast(p theme.Palette) {
	list := a.archivedSessions()
	title := i18n.T("herdr.archive.title", "Past chats")
	ui.Row().FillWidth().Height(theme.HeaderHeight).PadSides(0, 12, 0, 8).Gap(4).Items(ui.Center).Shrink(0).Children(func() {
		ui.Key("past-back")
		if iconButton(p, i18n.T("lithe.past.back", "Back to conversations"), iconChevronLeft, 26, 14).Clicked() {
			a.closePast()
		}
		ui.Text(title).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(p.Foreground).Grow(1).Ellipsis()
		if len(list) > 0 {
			ui.Text(strconv.Itoa(len(list))).FontSize(theme.FontMeta).Color(p.MutedForeground)
		}
	})
	if len(list) >= pastSearchFrom {
		a.renderPastSearch(p)
	}
	ui.Key("past-list")
	ui.Scroll().Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column().FillWidth().PadSides(0, 8, 10, 8).Children(func() { a.renderPastGroups(p, list) })
	})
}

func (a *App) renderPastSearch(p theme.Palette) {
	label := i18n.T("herdr.archive.search", "Search past chats")
	ui.Row().FillWidth().PadSides(0, 8, 6, 8).Shrink(0).Children(func() {
		ui.Row().Grow(1).Height(28).PadSides(0, 4, 0, 9).Gap(7).Items(ui.Center).Radius(theme.RadiusRow).Background(p.Foreground.WithAlpha(.045)).Children(func() {
			ui.Icon(iconSearch).Size(12, 12).Color(p.MutedForeground).Shrink(0)
			ui.Key("past-search")
			field := ui.TextFieldBase(&a.past.query, label, label).Grow(1).MinWidth(0).Height(26).FontSize(theme.FontControl).
				OnKey(func(ev gfx.KeyEvent) gfx.EventResult {
					if ev.Key != gfx.KeyEscape {
						return gfx.EventResult{}
					}
					if a.past.query == "" {
						a.closePast()
					}
					a.past.query = ""
					return gfx.EventResult{Handled: true}
				})
			if a.past.focus {
				a.past.focus = false
				field.RequestFocus()
			}
			if a.past.query != "" && iconButton(p, i18n.T("lithe.search.clear", "Clear"), iconX, 20, 11).Clicked() {
				a.past.query = ""
			}
		})
	})
}

func (a *App) renderPastGroups(p theme.Palette, list []core.Session) {
	if len(list) == 0 {
		text := i18n.T("herdr.archive.empty", "No past chats")
		if a.selectedWorkspace != "" {
			text = i18n.T("herdr.archive.emptyWorkspace", "No past chats in this workspace")
		}
		ui.Column().FillWidth().PadSides(28, 12, 12, 12).Center().Gap(6).Children(func() {
			ui.Text(text).FontSize(theme.FontControl).Color(p.MutedForeground)
			ui.Wrap(i18n.T("lithe.past.hint", "Archive a conversation from its row to keep it here.")).
				FontSize(theme.FontMeta).LineHeight(15).Color(p.MutedForeground.WithAlpha(.8)).TextCenter()
		})
		return
	}
	if q := strings.ToLower(strings.TrimSpace(a.past.query)); q != "" {
		list = slices.DeleteFunc(list, func(s core.Session) bool {
			return !strings.Contains(strings.ToLower(s.Title+"\n"+s.TurnTitle+"\n"+s.Agent.DisplayName()+"\n"+s.EffectiveGitBranch()), q)
		})
		if len(list) == 0 {
			ui.Text(i18n.T("commandPalette.noResults", "No results found.")).FontSize(theme.FontControl).Color(p.MutedForeground).PadSides(10, 8, 0, 8)
		}
	}
	slices.SortStableFunc(list, func(x, y core.Session) int { return y.LastActive.Compare(x.LastActive) })
	groups := map[string][]core.Session{}
	for _, s := range list {
		groups[s.WorkspaceID] = append(groups[s.WorkspaceID], s)
	}
	now := a.clock()
	for _, ws := range a.backend.Workspaces() {
		if len(groups[ws.ID]) == 0 {
			continue
		}
		if a.selectedWorkspace == "" {
			ui.Text(ws.Title()).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground).PadSides(10, 8, 3, 8).Ellipsis()
		}
		for _, s := range groups[ws.ID] {
			a.renderPastItem(p, s, now)
		}
	}
}

func (a *App) renderPastItem(p theme.Palette, s core.Session, now time.Time) {
	active, hovered := s.ID == a.activeSessionID, a.hoveredRow == s.ID
	ui.Key("past-" + s.ID)
	row := ui.ButtonBase(s.DisplayTitle()).FillWidth().PadSides(6, 6, 6, 8).Gap(9).Radius(theme.RadiusRow).Items(ui.Center).
		Tooltip(i18n.T("herdr.archive.previewTip", "Preview read-only history")).Hover(ui.Look{}.Background(p.Foreground.WithAlpha(.035)))
	if active {
		row.Background(p.Foreground.WithAlpha(rowOn))
	}
	taken := false
	row.Children(func() {
		renderAgentMark(p, s.Agent, rowMark, !active)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1.5).Children(func() {
			ink := p.ControlForeground
			if active || hovered {
				ink = p.Foreground
			}
			ui.Text(s.DisplayTitle()).FontSize(theme.FontControl).Color(ink).Ellipsis().FillWidth()
			ui.Row().FillWidth().Gap(5).Items(ui.Center).Children(func() {
				ui.Text(rowTime(s.LastActive, now)).FontSize(theme.FontMeta).Color(p.MutedForeground).Shrink(0)
				if pr := s.PullRequest; pr != nil {
					ui.Text("#" + strconv.Itoa(pr.Number)).FontSize(theme.FontMeta).Color(prInk(p, *pr).WithAlpha(.85)).Shrink(0)
				}
				if branch := s.EffectiveGitBranch(); branch != "" {
					ui.Text(branch).FontSize(theme.FontMeta).Color(p.MutedForeground.WithAlpha(.75)).Ellipsis().Shrink(1).MinWidth(0)
				}
			})
		})
		if hovered || active {
			reopen := i18n.T("herdr.archive.reopen", "Reopen")
			ui.Key("reopen-" + s.ID)
			if iconButtonFor(p, reopen, s, iconArchiveRestore, 13).Clicked() {
				taken = true
				a.reopen(s.ID)
			}
			ui.Key("forget-" + s.ID)
			if iconButtonFor(p, i18n.T("herdr.archive.forget", "Remove from list"), s, iconX, 13).Clicked() {
				taken = true
				a.askDelete(s.ID)
			}
		}
	})
	if over := row.StateWithin().Hovered; over != hovered {
		a.hoveredRow = ""
		if over {
			a.hoveredRow = s.ID
		}
		ui.Canvas().RequestFrame()
	}
	if row.Clicked() && !taken {
		a.openSession(s.ID)
	}
	if a.confirmDeleteID == s.ID {
		a.renderDeleteQuestion(p, s)
	}
}

func iconButtonFor(p theme.Palette, label string, s core.Session, icon gfx.Icon, size float32) ui.Box {
	b := ui.ButtonBase(label+" "+s.DisplayTitle()).Tooltip(label).Size(22, 22).Radius(theme.RadiusControl).Center().Shrink(0).
		Hover(ui.Look{}.Background(p.Foreground.WithAlpha(.06)))
	return b.Children(func() {
		ui.Icon(icon).Size(size, size).Color(p.MutedForeground).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	})
}

// reopen takes a past conversation back into the list and shows it there.
func (a *App) reopen(id string) {
	a.archiveSession(id, false)
	a.past = pastPage{}
	a.openSession(id)
}
