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
func (a *App) drawLocalHistory(p *project) {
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
	} else if !h.directory && h.selection.active() {
		title = t.TitleForSelection(filepath.Base(h.path))
		start, end := h.selection.start, h.selection.end
		if plan := h.selectionRestore; plan.valid {
			start, end = plan.startLine, plan.endLine
		}
		description = t.SelectionLines(h.rel, start, end)
	}
	width := float32(localHistoryWidth)
	if h.directory {
		width = localHistoryDirectoryWidth
	}
	spec := ui.ModalSpec{Width: width, Height: localHistoryHeight, Description: description, NoClose: h.busy}
	closed := ui.Modal(&open, title, spec, func() {
		ui.Part("local-history")
		ui.Column().Fill().Gap(8).Children(func() {
			if h.failure != "" {
				ui.Paragraph(h.failure, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Shrink(0)
			}
			if h.directory {
				a.drawDirectoryLocalHistoryBody(p)
				return
			}
			switch {
			case h.loading:
				a.gitEmpty(t.Loading)
				return
			case len(h.entries) == 0:
				a.gitEmpty(t.Empty)
				return
			}
			ui.Row().Fill().MinHeight(0).Radius(6).Border(1, a.colors.Line).Clip().Children(func() {
				a.localHistorySidebar(p)
				ui.Column().Width(1).FillHeight().Shrink(0).Background(a.colors.Line)
				a.localHistoryCompare(p)
			})
		})
	}, func() {
		if h.directory {
			entry, selected := h.selectedDirectoryEntry()
			if selected {
				ui.Text(entry.RelativePath).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
			}
			ui.Spacer()
			if ui.Button(t.Close).Outline().Disabled(h.busy).Clicked() {
				ui.After(func() { a.closeLocalHistory(p) })
			}
			ready := !h.busy && selected && h.ready && h.textID == entry.ID
			if ui.Button(t.Restore).Primary().Icon(icons.RotateCcw).Disabled(!ready).Clicked() {
				ui.After(func() { a.restoreLocalHistory(p) })
			}
			return
		}
		ready := !h.busy && h.selected >= 0 && h.selected < len(h.entries)
		if ui.Button(t.Delete).Outline().Icon(icons.Trash2).Disabled(!ready).Clicked() {
			ui.After(func() { a.deleteLocalHistory(p) })
		}
		ui.Spacer()
		if ui.Button(t.Close).Outline().Disabled(h.busy).Clicked() {
			ui.After(func() { a.closeLocalHistory(p) })
		}
		restoreLabel := t.Restore
		canRestore := ready && h.ready
		if h.selection.active() {
			restoreLabel = t.RestoreSelection
			canRestore = canRestore && !h.restoreOpening && h.selectionRestore.changesText()
		}
		if ui.Button(restoreLabel).Primary().Icon(icons.RotateCcw).Disabled(!canRestore).Clicked() {
			ui.After(func() { a.restoreLocalHistory(p) })
		}
	})
	if (closed || !open) && !h.busy {
		ui.After(func() { a.closeLocalHistory(p) })
	}
}

// drawDirectoryLocalHistoryBody declares the directory/project Local History layout: a filter
// bar over three columns — change events, affected files of the selected event, and the Diff.
func (a *App) drawDirectoryLocalHistoryBody(p *project) {
	h := &p.history
	t := a.text.History
	size := a.theme.Metrics.FontSizeS
	ui.Part("filter")
	ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
		ui.Key("filter-all")
		allBtn := ui.Button(t.FilterAll).Small().Disabled(h.busy)
		if h.deletedOnly {
			allBtn = allBtn.Outline()
		} else {
			allBtn = allBtn.Primary()
		}
		if !h.busy && allBtn.Clicked() {
			ui.After(func() { a.setLocalHistoryDeletedOnly(p, false) })
		}
		deletedLabel := t.FilterDeleted
		if len(h.deletedPaths) > 0 {
			deletedLabel = t.FilterDeletedCount(len(h.deletedPaths))
		}
		ui.Key("filter-deleted")
		delBtn := ui.Button(deletedLabel).Small().Disabled(h.busy)
		if !h.deletedOnly {
			delBtn = delBtn.Outline()
		} else {
			delBtn = delBtn.Primary()
		}
		if !h.busy && delBtn.Clicked() {
			ui.After(func() { a.setLocalHistoryDeletedOnly(p, true) })
		}
		ui.Spacer()
		if h.truncated {
			ui.Text(t.Truncated).FontSize(size).Color(a.colors.Subtle).Shrink(0)
		}
	})
	switch {
	case h.loading:
		a.gitEmpty(t.Loading)
		return
	case len(h.events) == 0:
		if h.deletedOnly {
			a.gitEmpty(t.FolderEmptyDeleted)
		} else {
			a.gitEmpty(t.FolderEmpty)
		}
		return
	}
	ui.Row().Fill().MinHeight(0).Radius(6).Border(1, a.colors.Line).Clip().Children(func() {
		a.localHistoryEventsColumn(p)
		ui.Column().Width(1).FillHeight().Shrink(0).Background(a.colors.Line)
		a.localHistoryFilesColumn(p)
		ui.Column().Width(1).FillHeight().Shrink(0).Background(a.colors.Line)
		a.localHistoryCompare(p)
	})
}

// localHistoryEventsColumn declares the left column of directory Local History: grouped change
// events newest first, with file counts for multi-file batches.
func (a *App) localHistoryEventsColumn(p *project) {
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
	ui.Part("events-col")
	ui.Column().Width(localHistoryEventsWidth).FillHeight().Shrink(0).Background(a.colors.Panel).Children(func() {
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).PadX(12).PadY(6).Children(func() {
			ui.Text(t.EventsHeading).FontSize(size).Weight(gfx.WeightMedium).Color(a.colors.Subtle)
		})
		ui.Column().Height(1).FillWidth().Shrink(0).Background(a.colors.Line)
		ui.Part("events")
		ui.List(&h.eventList, len(events), func(row ui.ListRow) {
			ev := events[row.Index]
			element := row.Element.FillWidth().PadX(12).PadY(7)
			if row.Index == h.selectedEvent {
				element = element.Background(a.colors.Selection)
			} else if !h.busy {
				element = element.Hover(ui.Look{}.Background(a.colors.Hover))
			}
			element.Children(func() {
				ui.Column().FillWidth().Gap(3).Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(t.Reason(ev.Reason)).FontSize(13).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
						if len(ev.Entries) > 1 {
							ui.Row().Shrink(0).Items(ui.Center).PadX(5).PadY(1).Radius(4).Background(a.colors.Hover).Children(func() {
								ui.Text(t.FilesCount(len(ev.Entries))).FontSize(size).Color(a.colors.Subtle)
							})
						}
					})
					ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(localHistoryTime(ev.Timestamp)).FontSize(size).Color(a.colors.Subtle).Shrink(0)
						if len(ev.Entries) > 0 {
							if actor := a.localHistoryActor(ev.Entries[0].HistoryEntry); actor != "" {
								ui.Text("·").FontSize(size).Color(a.colors.Subtle).Shrink(0)
								ui.Text(actor).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
							}
						}
					})
				})
			})
			if !h.busy && row.Element.Clicked() {
				pick = row.Index
			}
		}).Scrollbars().Label(t.EventsHeading).FillWidth().Grow(1).MinHeight(0).Disabled(h.busy)
	})
	finishLocalHistoryPick(&h.eventList, h.selectedEvent, pick, h.busy, func(index int) {
		a.selectLocalHistoryEvent(p, index)
	})
}

// localHistoryFilesColumn declares the middle column of directory Local History: the files of
// the selected change event, marking those that no longer exist in the workspace.
func (a *App) localHistoryFilesColumn(p *project) {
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
	ui.Part("files-col")
	ui.Column().Width(localHistoryFilesWidth).FillHeight().Shrink(0).Background(a.colors.Panel).Children(func() {
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).PadX(12).PadY(6).Children(func() {
			ui.Text(t.FilesHeading).FontSize(size).Weight(gfx.WeightMedium).Color(a.colors.Subtle)
		})
		ui.Column().Height(1).FillWidth().Shrink(0).Background(a.colors.Line)
		ui.Part("files")
		ui.List(&h.fileList, len(entries), func(row ui.ListRow) {
			entry := entries[row.Index]
			element := row.Element.FillWidth().PadX(12).PadY(7)
			if row.Index == h.selectedFile {
				element = element.Background(a.colors.Selection)
			} else if !h.busy {
				element = element.Hover(ui.Look{}.Background(a.colors.Hover))
			}
			element.Children(func() {
				ui.Column().FillWidth().Gap(2).Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(path.Base(entry.RelativePath)).FontSize(13).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
						if !entry.Exists {
							ui.Row().Shrink(0).Items(ui.Center).PadX(5).PadY(1).Radius(4).Background(a.colors.Hover).Children(func() {
								ui.Text(t.DeletedBadge).FontSize(size).Color(a.theme.Danger)
							})
						}
					})
					if dir := path.Dir(entry.RelativePath); dir != "." {
						ui.Text(dir).FontSize(size).Color(a.colors.Subtle).Ellipsis()
					}
				})
			})
			if !h.busy && row.Element.Clicked() {
				pick = row.Index
			}
		}).Scrollbars().Label(t.FilesHeading).FillWidth().Grow(1).MinHeight(0).Disabled(h.busy)
	})
	finishLocalHistoryPick(&h.fileList, h.selectedFile, pick, h.busy, func(index int) {
		a.selectLocalHistoryFile(p, index)
	})
}

// localHistorySidebar declares the left column: the snapshot list over the label of the
// selected snapshot.
func (a *App) localHistorySidebar(p *project) {
	h := &p.history
	t := a.text.History
	ui.Part("sidebar")
	ui.Column().Width(localHistoryListWidth).FillHeight().Shrink(0).Background(a.colors.Panel).Children(func() {
		a.localHistoryList(p)
		ui.Column().Height(1).FillWidth().Shrink(0).Background(a.colors.Line)
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).Pad(8).Children(func() {
			ui.Icon(icons.Tag).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
			ui.Key("label")
			ui.TextField(&h.label, t.Rename, t.LabelPlaceholder).Grow(1).MinWidth(0).Disabled(h.busy || h.selected < 0)
			ui.Key("rename")
			if ui.Button(t.Rename).Small().Outline().Disabled(h.busy || h.selected < 0).Clicked() {
				ui.After(func() { a.renameLocalHistory(p) })
			}
		})
	})
}

// localHistoryList is the snapshot list: why each was taken as its title, with its label when it
// has one, then when and who caused it.
func (a *App) localHistoryList(p *project) {
	h := &p.history
	t := a.text.History
	size := a.theme.Metrics.FontSizeS
	entries := h.entries
	h.list.Label = func(i int) string { return t.Reason(entries[i].Reason) + " " + a.localHistorySide(entries[i]) }
	if h.selected >= 0 && h.selected != h.list.Selected() {
		h.list.Select(h.selected)
	}
	pick := -1
	ui.Part("entries")
	ui.List(&h.list, len(entries), func(row ui.ListRow) {
		entry := entries[row.Index]
		element := row.Element.FillWidth().PadX(12).PadY(7)
		if row.Index == h.selected {
			element = element.Background(a.colors.Selection)
		} else if !h.busy {
			element = element.Hover(ui.Look{}.Background(a.colors.Hover))
		}
		element.Children(func() {
			ui.Column().FillWidth().Gap(3).Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(t.Reason(entry.Reason)).FontSize(13).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(0)
					if entry.Label != "" {
						ui.Row().Shrink(1).MinWidth(0).Items(ui.Center).Gap(3).PadX(5).PadY(1).Radius(4).Background(a.colors.Hover).Children(func() {
							ui.Icon(icons.Tag).Size(11, 11).Color(a.colors.Accent).Shrink(0)
							ui.Text(entry.Label).FontSize(size).Color(a.colors.Text).Ellipsis().Shrink(1)
						})
					}
				})
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(localHistoryTime(entry.Timestamp)).FontSize(size).Color(a.colors.Subtle).Shrink(0)
					if actor := a.localHistoryActor(entry); actor != "" {
						ui.Text("·").FontSize(size).Color(a.colors.Subtle).Shrink(0)
						ui.Text(actor).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					}
				})
			})
		})
		if !h.busy && row.Element.Clicked() {
			pick = row.Index
		}
	}).Scrollbars().Label(t.Title).FillWidth().Grow(1).MinHeight(0).Disabled(h.busy)
	finishLocalHistoryPick(&h.list, h.selected, pick, h.busy, func(index int) {
		a.selectLocalHistory(p, index)
	})
}

// finishLocalHistoryPick ignores clicks and keyboard list navigation while an operation is running,
// keeping the widget selection synchronized with the model's locked selection.
func finishLocalHistoryPick(list *ui.ListState, selected, pick int, busy bool, onPick func(int)) {
	if busy {
		if selected >= 0 && selected != list.Selected() {
			list.Select(selected)
		}
		return
	}
	if list.Changed() && list.Selected() >= 0 {
		pick = list.Selected()
	}
	if pick >= 0 && pick != selected {
		ui.After(func() { onPick(pick) })
	}
}

// localHistoryCompare declares the right side: the Diff page's toolbar, the banner when the
// snapshot matches the current text, the names of the two sides and the two editors.
func (a *App) localHistoryCompare(p *project) {
	h := &p.history
	d := h.diff
	ui.Part("compare")
	ui.Column().Grow(1).MinWidth(0).FillHeight().Background(a.colors.Editor).Children(func() {
		if d == nil || p.diffs.find(d.id) != d {
			a.gitEmpty(i18n.Shared(a.language(), "git.loadingDiff"))
			return
		}
		a.localHistoryToolbar(d)
		ui.Divider()
		if h.failure == "" && d.file != nil && !d.file.IsBinary && d.differences() == 0 && !h.identicalHidden && (!h.selection.active() || h.selectionRestore.valid) {
			a.localHistoryIdentical(p)
		}
		a.diffSides(d)
		ui.Divider()
		a.diffBody(p, d)
	})
}

// localHistoryToolbar declares the buttons over the Diff: the previous and the next difference,
// fold the unchanged lines, the count of the differences and the two modes. The modes are the
// window's own and leave the Diff tabs' as they are.
func (a *App) localHistoryToolbar(d *diffTab) {
	lang, size := a.language(), a.theme.Metrics.FontSizeS
	n := d.differences()
	ui.Row().Height(logToolbarHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(4).PadX(6).Children(func() {
		if a.gitIconButton(i18n.Shared(lang, "git.diff.previousDifference"), icons.ArrowUp, false, n == 0 || d.current <= 0) {
			ui.After(func() { d.step(-1) })
		}
		if a.gitIconButton(i18n.Shared(lang, "git.diff.nextDifference"), icons.ArrowDown, false, n == 0 || d.current >= n-1) {
			ui.After(func() { d.step(1) })
		}
		if a.gitIconButton(i18n.Shared(lang, "native.collapseUnchangedFragments"), icons.FoldVertical, !d.whole, d.file == nil) {
			ui.After(func() { a.layoutDiffMode(d, d.split, !d.whole) })
		}
		ui.Spacer()
		if d.file != nil {
			count := i18n.Shared(lang, "git.diff.noDifferences")
			if n > 0 {
				count = i18n.SharedFormat(lang, "git.diff.differences", map[string]string{"count": strconv.Itoa(n)})
			}
			ui.Text(count).FontSize(size).Color(a.colors.Subtle).Shrink(0)
		}
		ui.Row().Shrink(0).Items(ui.Center).Gap(2).Label(i18n.Shared(lang, "desktop.gitReview.diffTab")).Children(func() {
			if a.gitIconButton(i18n.Shared(lang, "git.diff.split"), icons.Columns2, d.split, false) && !d.split {
				ui.After(func() { a.layoutDiffMode(d, true, d.whole) })
			}
			if a.gitIconButton(i18n.Shared(lang, "git.diff.unified"), icons.Square, !d.split, false) && d.split {
				ui.After(func() { a.layoutDiffMode(d, false, d.whole) })
			}
		})
	})
}

// localHistoryIdentical declares the banner that says the snapshot matches the current text,
// with the link that hides it while the window is open.
func (a *App) localHistoryIdentical(p *project) {
	h := &p.history
	t := a.text.History
	size := a.theme.Metrics.FontSizeS
	message := t.Identical
	if !h.directory && h.selection.active() {
		message = t.SelectionIdentical
	}
	ui.Part("identical")
	ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(10).PadY(6).Background(a.colors.Panel).Children(func() {
		ui.Icon(icons.Info).Size(14, 14).Color(a.colors.Accent).Shrink(0)
		ui.Text(message).FontSize(size).Color(a.colors.Text).Grow(1).Ellipsis()
		ui.Key("hide")
		if ui.Button(t.Hide).Small().Ghost().Clicked() {
			ui.After(func() { h.identicalHidden = true })
		}
	})
	ui.Divider()
}

// localHistoryTime shows a snapshot's time (Core's Unix seconds) in local time.
func localHistoryTime(seconds int64) string {
	return time.Unix(seconds, 0).Local().Format("2006-01-02 15:04:05")
}

// localHistoryMenu declares the Local History submenu shared by the editor tab and the
// project tree: Show Local History for files and folders, and Create Local History Entry for
// single files.
func (a *App) localHistoryMenu(p *project, menu *ui.MenuItems, full string, isDir bool) {
	a.localHistoryMenuWithDoc(p, menu, full, isDir, nil)
}

// editorLocalHistoryMenu declares the editor's Local History submenu, adding Show History for
// Selection alongside Show Local History and Create Local History Entry.
func (a *App) editorLocalHistoryMenu(p *project, menu *ui.MenuItems, d *document) {
	if d == nil {
		return
	}
	a.localHistoryMenuWithDoc(p, menu, d.path, false, d)
}

func (a *App) localHistoryMenuWithDoc(p *project, menu *ui.MenuItems, full string, isDir bool, doc *document) {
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
			ui.After(func() {
				a.performed("localHistory.show", surfaceContextMenu)
				if isDir {
					a.openDirectoryLocalHistory(p, full)
				} else {
					a.openLocalHistory(p, full)
				}
			})
		}
		if !isDir && doc != nil {
			sel, hasSelection := selectedEditorLineRange(doc)
			if a.withCommandKeys(sub.Item(i18n.Shared(language, "desktop.contextMenu.showSelectionHistory")).Icon(a.actionIcon(actionicons.History)), "localHistory.showSelection").Disabled(!hasSelection).Clicked() {
				ui.After(func() {
					a.performed("localHistory.showSelection", surfaceContextMenu)
					a.openLocalHistorySelection(p, full, sel)
				})
			}
		}
		if !isDir {
			if a.withCommandKeys(sub.Item(i18n.Shared(language, "desktop.contextMenu.createLocalHistoryEntry")).Icon(a.actionIcon(actionicons.Add)), "localHistory.createEntry").Clicked() {
				ui.After(func() { a.openCreateLocalHistoryEntry(p, full) })
			}
		}
	}).Icon(a.actionIcon(actionicons.History))
}

// drawLocalHistoryCreate declares the prompt dialog that records a manual local history
// snapshot with an optional label.
func (a *App) drawLocalHistoryCreate(p *project) {
	if p == nil || !p.history.create.open {
		return
	}
	pr := &p.history.create
	t := a.text.History
	language := a.language()
	open, submitted := true, false
	closed := ui.Modal(&open, t.CreateEntry, ui.ModalSpec{Description: pr.rel, Width: 420, NoClose: pr.busy}, func() {
		ui.Part("local-history-create")
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Text(t.NamePrompt).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			ui.Key("label")
			submitted = ui.TextField(&pr.label, t.NamePrompt, t.OptionalName).FillWidth().AutoFocus().Disabled(pr.busy).Submitted()
			if pr.err != "" {
				ui.Paragraph(pr.err, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
		})
	}, func() {
		ui.Key("cancel")
		if ui.Button(i18n.Shared(language, "desktop.files.cancel")).Outline().Disabled(pr.busy).Clicked() && !pr.busy {
			open = false
		}
		ui.Key("create")
		if ui.Button(i18n.Shared(language, "desktop.files.create")).Primary().Disabled(pr.busy).Clicked() {
			ui.After(func() { a.submitCreateLocalHistoryEntry(p) })
		}
	})
	if submitted && !pr.busy {
		ui.After(func() { a.submitCreateLocalHistoryEntry(p) })
	}
	if (closed || !open) && !pr.busy {
		ui.After(func() { a.closeCreateLocalHistoryEntry(p) })
	}
}
