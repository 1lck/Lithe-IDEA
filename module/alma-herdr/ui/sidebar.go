package ui

import (
	"fmt"
	"sort"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// historyView declares the conversations, in the hierarchy of Alma's Herdr:
//   - A title, in the app's own window; an editor has its own above the view
//   - Workspace filter chips ("All" + workspaces with Morandi waiting dots)
//   - Attention-ordered collapsible sections:
//     1. "Needs you" (blocked sessions on top with #bf927c dot + "Needs input")
//     2. "Working"   (dimmed rows + spinner)
//     3. "Settled"   (grouped by workspace with tabular timestamps / #7ba791 done dot)
//   - Footer "+ New session" launcher menu for all 5 CLIs (claude, codex, agy, pi, omp)
func (a *App) historyView() {
	p := a.palette
	active, hasActive := a.activeSession()
	workspaces := a.backend.Workspaces()
	allSessions := a.backend.Sessions()

	// Reference time for deterministic demo timestamps when all sessions are from a fixture clock.
	now := time.Now()
	if ds, ok := a.backend.(*DemoStore); ok {
		now = ds.now
	}

	// Track which workspaces have any blocked session so their chips show a waiting dot.
	wsWaiting := make(map[string]bool, len(workspaces))
	for _, s := range allSessions {
		if s.NeedsAttention() {
			wsWaiting[s.WorkspaceID] = true
		}
	}

	filtered := a.listedSessions()

	// Partition into attention buckets: Needs you / Working / Settled.
	var needsYou, working, settled []core.Session
	for _, s := range filtered {
		switch {
		case s.NeedsAttention():
			needsYou = append(needsYou, s)
		case s.Status == core.StatusWorking:
			working = append(working, s)
		default:
			settled = append(settled, s)
		}
	}
	sortByRecent := func(list []core.Session) {
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].LastActive.After(list[j].LastActive)
		})
	}
	sortByRecent(needsYou)
	sortByRecent(working)
	sortByRecent(settled)

	ui.Column().
		FillWidth().
		Grow(1).
		MinHeight(0).
		Background(p.Sidebar).
		Clip().
		Children(func() {
			if a.shell != nil {
				renderHistoryTitle(p, len(needsYou))
			}

			// Scrollable sidebar body
			ui.Scroll().Grow(1).FillWidth().Children(func() {
				ui.Column().FillWidth().PadSides(4, 8, 12, 8).Gap(2).Children(func() {
					// Workspaces filter chips
					if a.opts.Workspace == "" && len(workspaces) > 0 {
						ui.Text("Workspaces").
							FontSize(theme.FontMeta).
							Weight(gfx.WeightMedium).
							Color(p.MutedForeground).
							PadSides(6, 8, 4, 8)
						a.renderWorkspaceChips(p, workspaces, wsWaiting)
					}

					// 1. Needs you
					if len(needsYou) > 0 {
						a.renderSidebarSectionHeader(p, "needs", "Needs you", len(needsYou), true, &a.needsFolded)
						if !a.needsFolded {
							ui.Column().FillWidth().Gap(2).PadTop(2).Children(func() {
								for _, s := range needsYou {
									a.renderSessionRow(p, s, hasActive && s.ID == active.ID, false, now)
								}
							})
						}
					}

					// 2. Working (dimmed rows + spinner)
					if len(working) > 0 {
						a.renderSidebarSectionHeader(p, "working", "Working", len(working), false, &a.workingFolded)
						if !a.workingFolded {
							ui.Column().FillWidth().Gap(2).PadTop(2).Children(func() {
								for _, s := range working {
									a.renderSessionRow(p, s, hasActive && s.ID == active.ID, true, now)
								}
							})
						}
					}

					// 3. Settled (grouped by workspace with tabular timestamps)
					if len(settled) > 0 {
						a.renderSidebarSectionHeader(p, "settled", "Settled", len(settled), false, &a.settledFolded)
						if !a.settledFolded {
							a.renderSettledByWorkspace(p, workspaces, settled, active, hasActive, now)
						}
					}

					if len(filtered) == 0 {
						ui.Column().FillWidth().PadSides(24, 12, 12, 12).Center().Gap(4).Children(func() {
							ui.Text("No sessions in this workspace").
								FontSize(theme.FontControl).
								Color(p.MutedForeground)
						})
					}
				})
			})

			// Footer hairline + "+ New session" 5-CLI launcher
			ui.Container().FillWidth().Height(1).Background(p.LineSoft).Shrink(0)
			a.renderNewSessionFooter(p)
		})
}

// renderHistoryTitle draws the title with the number of sessions that wait.
func renderHistoryTitle(p theme.Palette, waiting int) {
	ui.Row().FillWidth().Height(theme.HeaderHeight).PadSides(0, 10, 0, 12).Items(ui.Center).Gap(6).Shrink(0).Children(func() {
		ui.Text("alma-herdr").FontSize(theme.FontBody).Weight(gfx.WeightSemibold).Color(p.Foreground)
		if waiting == 0 {
			return
		}
		ui.Row().Items(ui.Center).Gap(4).PadSides(2, 6, 2, 6).Radius(theme.RadiusPill).Background(p.StatusBlocked.WithAlpha(0.14)).Children(func() {
			renderStatusDot(p.StatusBlocked, 5)
			ui.Text(fmt.Sprint(waiting)).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.Foreground)
		})
	})
}

func (a *App) renderWorkspaceChips(p theme.Palette, workspaces []core.Workspace, waiting map[string]bool) {
	ui.Flow().FillWidth().Gap(4).LineGap(4).PadSides(2, 2, 6, 2).Children(func() {
		a.renderWorkspaceChip(p, "", "All", false)
		for _, ws := range workspaces {
			a.renderWorkspaceChip(p, ws.ID, ws.Label, waiting[ws.ID])
		}
	})
}

func (a *App) renderWorkspaceChip(p theme.Palette, id, label string, hasWaiting bool) {
	selected := a.selectedWorkspace == id
	ui.Key("ws-chip-" + id)
	btn := ui.ButtonBase("Workspace: " + label).
		Height(26).
		PadX(9).
		Radius(theme.RadiusRow).
		Items(ui.Center).
		Gap(5)

	fg := p.ControlForeground
	if selected {
		fg = p.Foreground
		btn = btn.Background(p.SidebarAccent).Border(1, p.Border)
	} else {
		btn = btn.Hover(ui.Look{}.Background(p.Hover)).Pressed(ui.Look{}.Background(p.Selected))
	}

	btn.Children(func() {
		if hasWaiting {
			renderStatusDot(p.StatusBlocked, 5.5)
		}
		weight := gfx.WeightRegular
		if selected {
			weight = gfx.WeightMedium
		}
		ui.Text(label).FontSize(theme.FontControl).Weight(weight).Color(fg)
	})
	if btn.Clicked() {
		a.selectedWorkspace = id
	}
}

func (a *App) renderSidebarSectionHeader(p theme.Palette, key, title string, count int, blocked bool, folded *bool) {
	ui.Key("sec-hdr-" + key)
	btn := ui.ButtonBase(title+" section").
		FillWidth().
		Height(24).
		PadSides(4, 8, 2, 8).
		MarginTop(10).
		Radius(theme.RadiusControl).
		Items(ui.Center).
		Gap(5).
		Hover(ui.Look{}.Background(p.Hover.WithAlpha(0.5)))

	btn.Children(func() {
		ui.Text(title).
			FontSize(theme.FontMeta).
			Weight(gfx.WeightMedium).
			Color(p.MutedForeground)
		if *folded {
			if blocked {
				renderStatusDot(p.StatusBlocked, 5)
			}
			ui.Text(fmt.Sprintf("%d", count)).
				FontSize(theme.FontMeta).
				Mono().
				Color(p.MutedForeground)
		}
		ui.Spacer()
		chev := iconChevronDown
		if *folded {
			chev = iconChevronRight
		}
		ui.Icon(chev).Size(11, 11).Color(p.MutedForeground.WithAlpha(0.75))
	})
	if btn.Clicked() {
		*folded = !*folded
	}
}

func (a *App) renderSettledByWorkspace(p theme.Palette, workspaces []core.Workspace, settled []core.Session, active core.Session, hasActive bool, now time.Time) {
	// If filtered to a single workspace, render flat rows without redundant workspace sub-headers.
	if a.selectedWorkspace != "" {
		ui.Column().FillWidth().Gap(2).PadTop(2).Children(func() {
			for _, s := range settled {
				a.renderSessionRow(p, s, hasActive && s.ID == active.ID, false, now)
			}
		})
		return
	}

	byWS := make(map[string][]core.Session, len(workspaces))
	for _, s := range settled {
		byWS[s.WorkspaceID] = append(byWS[s.WorkspaceID], s)
	}
	ui.Column().FillWidth().Gap(4).PadTop(2).Children(func() {
		for _, ws := range workspaces {
			list := byWS[ws.ID]
			if len(list) == 0 {
				continue
			}
			ui.Key("settled-ws-" + ws.ID)
			ui.Column().FillWidth().Gap(1).Children(func() {
				ui.Text(ws.Label).
					FontSize(theme.FontMeta).
					Color(p.MutedForeground.WithAlpha(0.78)).
					PadSides(4, 8, 2, 8)
				for _, s := range list {
					a.renderSessionRow(p, s, hasActive && s.ID == active.ID, false, now)
				}
			})
		}
	})
}

func (a *App) renderSessionRow(p theme.Palette, s core.Session, active bool, dimmed bool, now time.Time) {
	ui.Key("sess-" + s.ID)
	row := ui.ButtonBase(s.DisplayTitle()).
		FillWidth().
		Height(theme.RowHeight).
		PadSides(0, 8, 0, 8).
		Radius(theme.RadiusRow).
		Items(ui.Center).
		Gap(8)

	if active {
		row = row.Background(p.Selected)
	} else {
		row = row.Hover(ui.Look{}.Background(p.Hover.WithAlpha(0.7))).
			Pressed(ui.Look{}.Background(p.Selected))
	}

	titleColor := p.ControlForeground
	titleWeight := gfx.WeightRegular
	switch {
	case active:
		titleColor = p.Foreground
		titleWeight = gfx.WeightMedium
	case s.Unread:
		titleColor = p.Foreground
		titleWeight = gfx.WeightSemibold
	case dimmed:
		titleColor = p.MutedForeground.WithAlpha(0.72)
	}

	row.Children(func() {
		renderAgentMark(p, s.Agent, active || s.NeedsAttention())

		ui.Text(s.DisplayTitle()).
			FontSize(theme.FontBody).
			Weight(titleWeight).
			Color(titleColor).
			Ellipsis().
			Grow(1).
			Shrink(1)

		// Trailing attention accessory: Needs input / Spinner / Done dot / Tabular time
		switch {
		case s.NeedsAttention():
			ui.Row().Items(ui.Center).Gap(5).Shrink(0).Children(func() {
				renderStatusDot(p.StatusBlocked, 6)
				lbl := "Needs input"
				if s.BlockedKind == core.BlockedUsageLimit {
					lbl = "Usage limit"
				} else if s.BlockedKind == core.BlockedDisconnected {
					lbl = "Disconnected"
				}
				ui.Text(lbl).
					FontSize(theme.FontMeta).
					Color(p.ControlForeground)
			})
		case s.Status == core.StatusWorking:
			ui.Spinner().Size(12, 12).Shrink(0)
		case s.Status == core.StatusDone && s.Unread:
			ui.Row().Items(ui.Center).Gap(6).Shrink(0).Children(func() {
				renderStatusDot(p.StatusDone, 6)
				if ts := formatShortTime(s.LastActive, now); ts != "" {
					ui.Text(ts).FontSize(theme.FontMeta).Mono().Color(p.MutedForeground)
				}
			})
		default:
			if ts := formatShortTime(s.LastActive, now); ts != "" {
				ui.Text(ts).
					FontSize(theme.FontMeta).
					Mono().
					Color(p.MutedForeground.WithAlpha(0.82)).
					Shrink(0)
			}
		}
	})

	if row.Clicked() {
		a.openSession(s.ID)
	}
}

func (a *App) renderNewSessionFooter(p theme.Palette) {
	ui.Row().
		FillWidth().
		PadSides(8, 10, 8, 10).
		Items(ui.Center).
		Gap(6).
		Shrink(0).
		Children(func() {
			anchor := ui.ButtonBase("+ New session").
				FillWidth().
				Height(28).
				PadSides(0, 10, 0, 10).
				Radius(theme.RadiusRow).
				Items(ui.Center).
				Gap(6).
				Background(p.SidebarAccent).
				Border(1, p.Border).
				Hover(ui.Look{}.Background(p.Hover)).
				Pressed(ui.Look{}.Background(p.Selected)).
				Children(func() {
					ui.Icon(iconPlus).Size(12.5, 12.5).Color(p.ControlForeground).Shrink(0)
					ui.Text("New session").
						FontSize(theme.FontControl).
						Weight(gfx.WeightMedium).
						Color(p.Foreground).
						Grow(1)
					ui.Icon(iconChevronUp).Size(11, 11).Color(p.MutedForeground).Shrink(0)
				})
			if anchor.Clicked() {
				a.launcherOpen = !a.launcherOpen
			}

			ui.Popover(anchor, &a.launcherOpen, ui.PopoverSpec{
				Side:   style.PopoverTop,
				Align:  ui.Start,
				Offset: 6,
			}, func() {
				ui.Column().
					Width(228).
					Pad(6).
					Gap(2).
					Background(p.Popover).
					Border(1, p.Border).
					Radius(theme.RadiusPopup).
					Shadow(gfx.ShadowMD).
					Children(func() {
						ui.Text("Launch coding CLI").
							FontSize(theme.FontMeta).
							Weight(gfx.WeightMedium).
							Color(p.MutedForeground).
							PadSides(4, 8, 4, 8)
						for _, ag := range core.AllAgents() {
							ag := ag
							ui.Key("launch-" + string(ag))
							item := ui.ButtonBase("New "+ag.DisplayName()+" session").
								FillWidth().
								Height(28).
								PadSides(0, 8, 0, 8).
								Radius(theme.RadiusControl).
								Items(ui.Center).
								Gap(8).
								Hover(ui.Look{}.Background(p.Hover)).
								Pressed(ui.Look{}.Background(p.Selected)).
								Children(func() {
									renderAgentMark(p, ag, true)
									ui.Text(ag.DisplayName()).
										FontSize(theme.FontControl).
										Weight(gfx.WeightMedium).
										Color(p.Foreground).
										Grow(1)
									ui.Text(ag.Command()).
										FontSize(theme.FontMeta).
										Mono().
										Color(p.MutedForeground)
								})
							if item.Clicked() {
								a.launchSession(ag)
							}
						}
					})
			})
		})
}
