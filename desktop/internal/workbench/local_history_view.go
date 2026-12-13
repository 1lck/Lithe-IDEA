package workbench

import (
	"path"
	"path/filepath"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// localHistoryWidth and localHistoryHeight size the window; Viva keeps it inside the app's
	// window. localHistoryListWidth is the width of the single-file snapshot list.
	localHistoryWidth          = 1180
	localHistoryDirectoryWidth = 1240
	localHistoryHeight         = 760
	localHistoryListWidth      = 280
	localHistoryEventsWidth    = 250
	localHistoryFilesWidth     = 230
)

// drawLocalHistory declares the Local History window of one file or one directory (including
// the project root), laid out as IDEA's: snapshots or grouped directory events on the left,
// and on the right the editor's Diff page comparing the selected snapshot with the current
// text, side by side, with its toolbar. Restore puts the snapshot back (recreating deleted
// files when needed).
func (a *App) drawLocalHistory(c ui.C, p *project) {
	if p == nil || !p.history.open {
		return
	}
	h := &p.history
	t := a.text.History
	open := true
	title := t.TitleFor(filepath.Base(h.path))
	description := h.rel
	if h.directory && description == "" {
		description = h.path
	}
	width := float32(localHistoryWidth)
	if h.directory {
		width = localHistoryDirectoryWidth
	}
	spec := ui.ModalSpec{Width: width, Height: localHistoryHeight, Description: description}
	closed := ui.Modal(c, &open, title, spec, func() {
		ui.Column(c.Part("local-history")).Fill().Gap(8).Children(func() {
			if h.failure != "" {
				ui.Paragraph(c, h.failure, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Shrink(0)
			}
			if h.directory {
				a.drawDirectoryLocalHistoryBody(c, p)
				return
			}
			switch {
			case h.loading:
				a.gitEmpty(c, t.Loading)
				return
			case len(h.entries) == 0:
				a.gitEmpty(c, t.Empty)
				return
			}
			ui.Row(c).Fill().MinHeight(0).Radius(6).Border(1, a.colors.Line).Clip().Children(func() {
				a.localHistorySidebar(c, p)
				ui.Column(c).Width(1).FillHeight().Shrink(0).Background(a.colors.Line)
				a.localHistoryCompare(c, p)
			})
		})
	}, func() {
		if h.directory {
			entry, selected := h.selectedDirectoryEntry()
			if selected {
				ui.Text(c, entry.RelativePath).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
			}
			ui.Spacer(c)
			if ui.Button(c, t.Close).Outline().Clicked() {
				c.After(func() { a.closeLocalHistory(p) })
			}
			ready := !h.busy && selected && h.ready && h.textID == entry.ID
			if ui.Button(c, t.Restore).Icon(icons.RotateCcw).Disabled(!ready).Clicked() {
				c.After(func() { a.restoreLocalHistory(p) })
			}
			return
		}
		ready := !h.busy && h.selected >= 0 && h.selected < len(h.entries)
		if ui.Button(c, t.Delete).Outline().Icon(icons.Trash2).Disabled(!ready).Clicked() {
			c.After(func() { a.deleteLocalHistory(p) })
		}
		ui.Spacer(c)
		if ui.Button(c, t.Close).Outline().Clicked() {
			c.After(func() { a.closeLocalHistory(p) })
		}
		if ui.Button(c, t.Restore).Icon(icons.RotateCcw).Disabled(!ready || !h.ready).Clicked() {
			c.After(func() { a.restoreLocalHistory(p) })
		}
	})
	if closed || !open {
		c.After(func() { a.closeLocalHistory(p) })
	}
}

// drawDirectoryLocalHistoryBody declares the directory/project Local History layout: a filter
// bar over three columns — change events, affected files of the selected event, and the Diff.
func (a *App) drawDirectoryLocalHistoryBody(c ui.C, p *project) {
	h := &p.history
	t := a.text.History
	size := a.theme.Metrics.FontSizeS
	ui.Row(c.Part("filter")).FillWidth().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
		allBtn := ui.Button(c.Key("filter-all"), t.FilterAll).Small()
		if h.deletedOnly {
			allBtn = allBtn.Outline()
		}
		if allBtn.Clicked() {
			c.After(func() { a.setLocalHistoryDeletedOnly(p, false) })
		}
		deletedLabel := t.FilterDeleted
		if len(h.deletedPaths) > 0 {
			deletedLabel = t.FilterDeletedCount(len(h.deletedPaths))
		}
		delBtn := ui.Button(c.Key("filter-deleted"), deletedLabel).Small()
		if !h.deletedOnly {
			delBtn = delBtn.Outline()
		}
		if delBtn.Clicked() {
			c.After(func() { a.setLocalHistoryDeletedOnly(p, true) })
		}
		ui.Spacer(c)
		if h.truncated {
			ui.Text(c, t.Truncated).FontSize(size).Color(a.colors.Subtle).Shrink(0)
		}
	})
	switch {
	case h.loading:
		a.gitEmpty(c, t.Loading)
		return
	case len(h.events) == 0:
		if h.deletedOnly {
			a.gitEmpty(c, t.FolderEmptyDeleted)
		} else {
			a.gitEmpty(c, t.FolderEmpty)
		}
		return
	}
	ui.Row(c).Fill().MinHeight(0).Radius(6).Border(1, a.colors.Line).Clip().Children(func() {
		a.localHistoryEventsColumn(c, p)
		ui.Column(c).Width(1).FillHeight().Shrink(0).Background(a.colors.Line)
		a.localHistoryFilesColumn(c, p)
		ui.Column(c).Width(1).FillHeight().Shrink(0).Background(a.colors.Line)
		a.localHistoryCompare(c, p)
	})
}

// localHistoryEventsColumn declares the left column of directory Local History: grouped change
// events newest first, with file counts for multi-file batches.
func (a *App) localHistoryEventsColumn(c ui.C, p *project) {
	h := &p.history
	t := a.text.History
	size := a.theme.Metrics.FontSizeS
	events := h.events
	h.eventList.Label = func(i int) string {
		ev := events[i]
		return t.Reason(ev.Reason) + " " + localHistoryTime(ev.Timestamp)
	}
	if h.selectedEvent >= 0 && h.selectedEvent != h.eventList.Selected() {
		h.eventList.Select(h.selectedEvent)
	}
	pick := -1
	ui.Column(c.Part("events-col")).Width(localHistoryEventsWidth).FillHeight().Shrink(0).Background(a.colors.Panel).Children(func() {
		ui.Row(c).FillWidth().Shrink(0).Items(ui.Center).PadX(12).PadY(6).Children(func() {
			ui.Text(c, t.EventsHeading).FontSize(size).Weight(gfx.WeightMedium).Color(a.colors.Subtle)
		})
		ui.Column(c).Height(1).FillWidth().Shrink(0).Background(a.colors.Line)
		ui.List(c.Part("events"), &h.eventList, len(events), func(row ui.ListRow) {
			ev := events[row.Index]
			element := row.Element.FillWidth().PadX(12).PadY(7).Hover(ui.Look{}.Background(a.colors.Hover))
			if row.Index == h.selectedEvent {
				element = element.Background(a.colors.Selection)
			}
			element.Children(func() {
				ui.Column(row.C).FillWidth().Gap(3).Children(func() {
					ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(row.C, t.Reason(ev.Reason)).FontSize(13).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
						if len(ev.Entries) > 1 {
							ui.Row(row.C).Shrink(0).Items(ui.Center).PadX(5).PadY(1).Radius(4).Background(a.colors.Hover).Children(func() {
								ui.Text(row.C, t.FilesCount(len(ev.Entries))).FontSize(size).Color(a.colors.Subtle)
							})
						}
					})
					ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(row.C, localHistoryTime(ev.Timestamp)).FontSize(size).Color(a.colors.Subtle).Shrink(0)
						if len(ev.Entries) > 0 {
							if actor := a.localHistoryActor(ev.Entries[0].HistoryEntry); actor != "" {
								ui.Text(row.C, "·").FontSize(size).Color(a.colors.Subtle).Shrink(0)
								ui.Text(row.C, actor).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
							}
						}
					})
				})
			})
			if row.Element.Clicked() {
				pick = row.Index
			}
		}).Scrollbars().Label(t.EventsHeading).FillWidth().Grow(1).MinHeight(0)
	})
	if h.eventList.Changed() && h.eventList.Selected() >= 0 {
		pick = h.eventList.Selected()
	}
	if pick >= 0 && pick != h.selectedEvent {
		c.After(func() { a.selectLocalHistoryEvent(p, pick) })
	}
}

// localHistoryFilesColumn declares the middle column of directory Local History: the files of
// the selected change event, marking those that no longer exist in the workspace.
func (a *App) localHistoryFilesColumn(c ui.C, p *project) {
	h := &p.history
	t := a.text.History
	size := a.theme.Metrics.FontSizeS
	var entries []core.HistoryDirectoryEntry
	if h.selectedEvent >= 0 && h.selectedEvent < len(h.events) {
		entries = h.events[h.selectedEvent].Entries
	}
	h.fileList.Label = func(i int) string {
		entry := entries[i]
		if !entry.Exists {
			return entry.RelativePath + " (" + t.DeletedBadge + ")"
		}
		return entry.RelativePath
	}
	if h.selectedFile >= 0 && h.selectedFile != h.fileList.Selected() {
		h.fileList.Select(h.selectedFile)
	}
	pick := -1
	ui.Column(c.Part("files-col")).Width(localHistoryFilesWidth).FillHeight().Shrink(0).Background(a.colors.Panel).Children(func() {
		ui.Row(c).FillWidth().Shrink(0).Items(ui.Center).PadX(12).PadY(6).Children(func() {
			ui.Text(c, t.FilesHeading).FontSize(size).Weight(gfx.WeightMedium).Color(a.colors.Subtle)
		})
		ui.Column(c).Height(1).FillWidth().Shrink(0).Background(a.colors.Line)
		ui.List(c.Part("files"), &h.fileList, len(entries), func(row ui.ListRow) {
			entry := entries[row.Index]
			element := row.Element.FillWidth().PadX(12).PadY(7).Hover(ui.Look{}.Background(a.colors.Hover))
			if row.Index == h.selectedFile {
				element = element.Background(a.colors.Selection)
			}
			element.Children(func() {
				ui.Column(row.C).FillWidth().Gap(2).Children(func() {
					ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(row.C, path.Base(entry.RelativePath)).FontSize(13).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
						if !entry.Exists {
							ui.Row(row.C).Shrink(0).Items(ui.Center).PadX(5).PadY(1).Radius(4).Background(a.colors.Hover).Children(func() {
								ui.Text(row.C, t.DeletedBadge).FontSize(size).Color(a.theme.Danger)
							})
						}
					})
					if dir := path.Dir(entry.RelativePath); dir != "." {
						ui.Text(row.C, dir).FontSize(size).Color(a.colors.Subtle).Ellipsis()
					}
				})
			})
			if row.Element.Clicked() {
				pick = row.Index
			}
		}).Scrollbars().Label(t.FilesHeading).FillWidth().Grow(1).MinHeight(0)
	})
	if h.fileList.Changed() && h.fileList.Selected() >= 0 {
		pick = h.fileList.Selected()
	}
	if pick >= 0 && pick != h.selectedFile {
		c.After(func() { a.selectLocalHistoryFile(p, pick) })
	}
}

// localHistorySidebar declares the left column: the snapshot list over the label of the
// selected snapshot.
func (a *App) localHistorySidebar(c ui.C, p *project) {
	h := &p.history
	t := a.text.History
	ui.Column(c.Part("sidebar")).Width(localHistoryListWidth).FillHeight().Shrink(0).Background(a.colors.Panel).Children(func() {
		a.localHistoryList(c, p)
		ui.Column(c).Height(1).FillWidth().Shrink(0).Background(a.colors.Line)
		ui.Row(c).FillWidth().Shrink(0).Items(ui.Center).Gap(6).Pad(8).Children(func() {
			ui.Icon(c, icons.Tag).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
			ui.TextField(c.Key("label"), &h.label, t.Rename, t.LabelPlaceholder).Grow(1).MinWidth(0)
			if ui.Button(c.Key("rename"), t.Rename).Small().Outline().Disabled(h.busy || h.selected < 0).Clicked() {
				c.After(func() { a.renameLocalHistory(p) })
			}
		})
	})
}

// localHistoryList is the snapshot list: why each was taken as its title, with its label when it
// has one, then when and who caused it.
func (a *App) localHistoryList(c ui.C, p *project) {
	h := &p.history
	t := a.text.History
	size := a.theme.Metrics.FontSizeS
	entries := h.entries
	h.list.Label = func(i int) string { return t.Reason(entries[i].Reason) + " " + a.localHistorySide(entries[i]) }
	if h.selected >= 0 && h.selected != h.list.Selected() {
		h.list.Select(h.selected)
	}
	pick := -1
	ui.List(c.Part("entries"), &h.list, len(entries), func(row ui.ListRow) {
		entry := entries[row.Index]
		element := row.Element.FillWidth().PadX(12).PadY(7).Hover(ui.Look{}.Background(a.colors.Hover))
		if row.Index == h.selected {
			element = element.Background(a.colors.Selection)
		}
		element.Children(func() {
			ui.Column(row.C).FillWidth().Gap(3).Children(func() {
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(row.C, t.Reason(entry.Reason)).FontSize(13).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(0)
					if entry.Label != "" {
						ui.Row(row.C).Shrink(1).MinWidth(0).Items(ui.Center).Gap(3).PadX(5).PadY(1).Radius(4).Background(a.colors.Hover).Children(func() {
							ui.Icon(row.C, icons.Tag).Size(11, 11).Color(a.colors.Accent).Shrink(0)
							ui.Text(row.C, entry.Label).FontSize(size).Color(a.colors.Text).Ellipsis().Shrink(1)
						})
					}
				})
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(row.C, localHistoryTime(entry.Timestamp)).FontSize(size).Color(a.colors.Subtle).Shrink(0)
					if actor := a.localHistoryActor(entry); actor != "" {
						ui.Text(row.C, "·").FontSize(size).Color(a.colors.Subtle).Shrink(0)
						ui.Text(row.C, actor).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					}
				})
			})
		})
		if row.Element.Clicked() {
			pick = row.Index
		}
	}).Scrollbars().Label(t.Title).FillWidth().Grow(1).MinHeight(0)
	if h.list.Changed() && h.list.Selected() >= 0 {
		pick = h.list.Selected()
	}
	if pick >= 0 && pick != h.selected {
		c.After(func() { a.selectLocalHistory(p, pick) })
	}
}

// localHistoryCompare declares the right side: the Diff page's toolbar, the banner when the
// snapshot matches the current text, the names of the two sides and the two editors.
func (a *App) localHistoryCompare(c ui.C, p *project) {
	h := &p.history
	d := h.diff
	ui.Column(c.Part("compare")).Grow(1).MinWidth(0).FillHeight().Background(a.colors.Editor).Children(func() {
		if d == nil || p.diffs.find(d.id) != d {
			a.gitEmpty(c, i18n.Shared(a.language(), "git.loadingDiff"))
			return
		}
		a.localHistoryToolbar(c, d)
		ui.Divider(c)
		if d.file != nil && !d.file.IsBinary && d.differences() == 0 && !h.identicalHidden {
			a.localHistoryIdentical(c, p)
		}
		a.diffSides(c, d)
		ui.Divider(c)
		a.diffBody(c, p, d)
	})
}

// localHistoryToolbar declares the buttons over the Diff: the previous and the next difference,
// fold the unchanged lines, the count of the differences and the two modes. The modes are the
// window's own and leave the Diff tabs' as they are.
func (a *App) localHistoryToolbar(c ui.C, d *diffTab) {
	lang, size := a.language(), a.theme.Metrics.FontSizeS
	n := d.differences()
	ui.Row(c).Height(logToolbarHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(4).PadX(6).Children(func() {
		if a.gitIconButton(c, i18n.Shared(lang, "git.diff.previousDifference"), icons.ArrowUp, false, n == 0 || d.current <= 0) {
			c.After(func() { d.step(-1) })
		}
		if a.gitIconButton(c, i18n.Shared(lang, "git.diff.nextDifference"), icons.ArrowDown, false, n == 0 || d.current >= n-1) {
			c.After(func() { d.step(1) })
		}
		if a.gitIconButton(c, i18n.Shared(lang, "native.collapseUnchangedFragments"), icons.FoldVertical, !d.whole, d.file == nil) {
			c.After(func() { a.layoutDiffMode(d, d.split, !d.whole) })
		}
		ui.Spacer(c)
		if d.file != nil {
			count := i18n.Shared(lang, "git.diff.noDifferences")
			if n > 0 {
				count = i18n.SharedFormat(lang, "git.diff.differences", map[string]string{"count": strconv.Itoa(n)})
			}
			ui.Text(c, count).FontSize(size).Color(a.colors.Subtle).Shrink(0)
		}
		ui.Row(c).Shrink(0).Items(ui.Center).Gap(2).Label(i18n.Shared(lang, "desktop.gitReview.diffTab")).Children(func() {
			if a.gitIconButton(c, i18n.Shared(lang, "git.diff.split"), icons.Columns2, d.split, false) && !d.split {
				c.After(func() { a.layoutDiffMode(d, true, d.whole) })
			}
			if a.gitIconButton(c, i18n.Shared(lang, "git.diff.unified"), icons.Square, !d.split, false) && d.split {
				c.After(func() { a.layoutDiffMode(d, false, d.whole) })
			}
		})
	})
}

// localHistoryIdentical declares the banner that says the snapshot matches the current text,
// with the link that hides it while the window is open.
func (a *App) localHistoryIdentical(c ui.C, p *project) {
	h := &p.history
	t := a.text.History
	size := a.theme.Metrics.FontSizeS
	ui.Row(c.Part("identical")).FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(10).PadY(6).Background(a.colors.Panel).Children(func() {
		ui.Icon(c, icons.Info).Size(14, 14).Color(a.colors.Accent).Shrink(0)
		ui.Text(c, t.Identical).FontSize(size).Color(a.colors.Text).Grow(1).Ellipsis()
		if ui.Button(c.Key("hide"), t.Hide).Small().Ghost().Clicked() {
			c.After(func() { h.identicalHidden = true })
		}
	})
	ui.Divider(c)
}

// localHistoryTime shows a snapshot's time (Core's Unix seconds) in local time.
func localHistoryTime(seconds int64) string {
	return time.Unix(seconds, 0).Local().Format("2006-01-02 15:04:05")
}

// localHistoryMenu declares the Local History submenu shared by the editor, its tab, and the
// project tree: Show Local History for files and folders, and Create Local History Entry for
// single files.
func (a *App) localHistoryMenu(c ui.C, p *project, menu *ui.MenuItems, full string, isDir bool) {
	if p == nil || p.standalone || p.remote != nil {
		return
	}
	if _, ok := a.kernel.(localHistoryKernel); !ok {
		return
	}
	language := a.language()
	menu.Sub(i18n.Shared(language, "native.localHistory"), func(sub *ui.MenuItems) {
		sub.WidthRange(220, 300)
		if a.withCommandKeys(sub.Item(i18n.Shared(language, "desktop.history.show")).Icon(a.actionIcon(actionicons.History)), "localHistory.show").Clicked() {
			c.After(func() {
				a.performed("localHistory.show", surfaceContextMenu)
				if isDir {
					a.openDirectoryLocalHistory(p, full)
				} else {
					a.openLocalHistory(p, full)
				}
			})
		}
		if !isDir {
			if a.withCommandKeys(sub.Item(i18n.Shared(language, "desktop.contextMenu.createLocalHistoryEntry")).Icon(a.actionIcon(actionicons.Add)), "localHistory.createEntry").Clicked() {
				c.After(func() { a.openCreateLocalHistoryEntry(p, full) })
			}
		}
	}).Icon(a.actionIcon(actionicons.History))
}

// drawLocalHistoryCreate declares the prompt dialog that records a manual local history
// snapshot with an optional label.
func (a *App) drawLocalHistoryCreate(c ui.C, p *project) {
	if p == nil || !p.history.create.open {
		return
	}
	pr := &p.history.create
	t := a.text.History
	language := a.language()
	open, submitted := true, false
	closed := ui.Modal(c, &open, t.CreateEntry, ui.ModalSpec{Description: pr.rel, Width: 420, NoClose: pr.busy}, func() {
		ui.Column(c.Part("local-history-create")).FillWidth().Gap(8).Children(func() {
			ui.Text(c, t.NamePrompt).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			submitted = ui.TextField(c.Key("label"), &pr.label, t.NamePrompt, t.OptionalName).FillWidth().AutoFocus().Disabled(pr.busy).Submitted()
			if pr.err != "" {
				ui.Paragraph(c, pr.err, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(c.Key("cancel"), i18n.Shared(language, "desktop.files.cancel")).Outline().Disabled(pr.busy).Clicked() && !pr.busy {
			open = false
		}
		if ui.Button(c.Key("create"), i18n.Shared(language, "desktop.files.create")).Disabled(pr.busy).Clicked() {
			c.After(func() { a.submitCreateLocalHistoryEntry(p) })
		}
	})
	if submitted && !pr.busy {
		c.After(func() { a.submitCreateLocalHistoryEntry(p) })
	}
	if (closed || !open) && !pr.busy {
		c.After(func() { a.closeCreateLocalHistoryEntry(p) })
	}
}
