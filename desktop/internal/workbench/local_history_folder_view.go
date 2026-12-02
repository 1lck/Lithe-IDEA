package workbench

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
)

const (
	// folderHistoryWidth and folderHistoryBodyHeight size the dialog; folderHistoryEventsWidth is
	// its list of changes.
	folderHistoryWidth       = 980
	folderHistoryBodyHeight  = 440
	folderHistoryEventsWidth = 300
	// folderHistoryFilesHeight is the file list above the preview.
	folderHistoryFilesHeight = 132
	// folderHistoryPillTint is the background of the Deleted pill, the danger colour faded.
	folderHistoryPillTint = 0.14
)

// drawFolderHistory declares the Local History dialog of a folder: a summary with the Deleted
// Only switch above, the folder's changes newest first on the left, the selected change's files
// and the selected file's snapshot on the right, and Restore, Restore All Deleted and the file's
// own history below.
func (a *App) drawFolderHistory(c ui.C, p *project) {
	if p == nil || !p.folderHistory.open {
		return
	}
	h := &p.folderHistory
	lang := a.language()
	t := a.text.History
	description := h.dir
	if description == "" {
		description = filepath.Base(p.root)
	}
	deleted := h.restorableDeleted()
	open := true
	closed := ui.Modal(c, &open, i18n.Shared(lang, "desktop.history.folder.title"), ui.ModalSpec{Width: folderHistoryWidth, Description: description}, func() {
		ui.Column(c.Part("folder-history")).FillWidth().Gap(10).Children(func() {
			a.folderHistoryHeader(c, p, len(deleted))
			if h.failure != "" {
				ui.Paragraph(c, h.failure, 4).Color(a.theme.Danger)
			}
			ui.Row(c.Part("card")).FillWidth().Height(folderHistoryBodyHeight).Radius(8).Border(1, a.colors.Line).
				Background(a.colors.Editor).Clip().Children(func() {
				switch {
				case h.loading && len(h.events) == 0:
					a.folderHistoryPlaceholder(c, icons.History, t.Loading, "")
				case len(h.events) == 0:
					if h.deletedOnly {
						a.folderHistoryPlaceholder(c, icons.History, i18n.Shared(lang, "desktop.history.folder.emptyDeleted"), "")
					} else {
						a.folderHistoryPlaceholder(c, icons.History, i18n.Shared(lang, "desktop.history.folder.empty"), i18n.Shared(lang, "desktop.history.folder.emptyHint"))
					}
				default:
					a.folderHistoryEvents(c, p)
					ui.Row(c).Width(1).FillHeight().Background(a.colors.Line).Shrink(0)
					a.folderHistoryDetail(c, p)
				}
			})
			if h.truncated {
				ui.Text(c, i18n.Shared(lang, "desktop.history.folder.truncated")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
		})
	}, func() {
		entry, selected := h.selectedEntry()
		if ui.Button(c, i18n.SharedFormat(lang, "desktop.history.folder.restoreDeleted", map[string]string{"count": strconv.Itoa(len(deleted))})).
			Icon(icons.RotateCcw).Outline().Disabled(h.busy || len(deleted) == 0).Clicked() {
			c.After(func() { a.restoreAllDeleted(p) })
		}
		ui.Spacer(c)
		if ui.Button(c, i18n.Shared(lang, "desktop.history.folder.fileHistory")).Outline().Disabled(!selected).Clicked() {
			c.After(func() { a.openFolderHistoryFile(p) })
		}
		if ui.Button(c, t.Close).Outline().Clicked() {
			c.After(func() { h.open = false })
		}
		ready := selected && !h.busy && h.previewReady && h.previewID == entry.ID
		if ui.Button(c, i18n.Shared(lang, "desktop.history.folder.restoreFile")).Disabled(!ready).Clicked() {
			c.After(func() { a.restoreFolderHistoryFile(p) })
		}
	})
	if closed {
		c.After(func() { h.open = false })
	}
}

// folderHistoryHeader is the line above the card: how many changes and deleted files the folder
// has with an ⓘ on what a change is, and the Deleted Only switch.
func (a *App) folderHistoryHeader(c ui.C, p *project, deleted int) {
	h := &p.folderHistory
	lang := a.language()
	ui.Row(c.Part("header")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
		summary := i18n.SharedFormat(lang, "desktop.history.folder.summary", map[string]string{
			"events":  strconv.Itoa(len(h.events)),
			"deleted": strconv.Itoa(deleted),
		})
		ui.Text(c, summary).FontSize(a.theme.Metrics.FontSizeM).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		ui.Button(c.Part("help"), i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).Shrink(0).
			Tooltip(i18n.Shared(lang, "desktop.history.folder.help")).TooltipOn(ui.TooltipRight)
		ui.Spacer(c)
		before := h.deletedOnly
		ui.Switch(c.Part("deleted-only"), &h.deletedOnly, i18n.Shared(lang, "desktop.history.folder.deletedOnly")).Shrink(0)
		if h.deletedOnly != before {
			c.After(func() {
				h.event, h.file = -1, -1
				h.eventList = ui.ListState{}
				a.loadFolderHistory(p)
			})
		}
	})
}

// folderHistoryPlaceholder fills the card while there is nothing to list: an icon, a line and
// an optional hint, centred.
func (a *App) folderHistoryPlaceholder(c ui.C, icon gfx.Icon, title, hint string) {
	ui.Column(c.Part("placeholder")).Grow(1).FillHeight().Items(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
		ui.Icon(c, icon).Size(28, 28).Color(a.colors.Subtle)
		ui.Text(c, title).FontSize(a.theme.Metrics.FontSizeM).Weight(gfx.WeightMedium).Color(a.colors.Text)
		if hint != "" {
			ui.Paragraph(c, hint, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).MaxWidth(420)
		}
	})
}

// folderHistoryEvents is the list of changes: what took each and when, how many files it saved
// and the first of their names, and how many of them no longer exist.
func (a *App) folderHistoryEvents(c ui.C, p *project) {
	h := &p.folderHistory
	lang := a.language()
	t := a.text.History
	events := h.events
	small := a.theme.Metrics.FontSizeS
	h.eventList.Label = func(i int) string { return t.Reason(events[i].Reason) }
	if h.event >= 0 && h.event != h.eventList.Selected() {
		h.eventList.Select(h.event)
	}
	pick := -1
	ui.List(c.Part("events"), &h.eventList, len(events), func(row ui.ListRow) {
		event := events[row.Index]
		missing := 0
		for _, entry := range event.Entries {
			if !entry.Exists {
				missing++
			}
		}
		if row.Index == h.event {
			row.Element.Background(a.colors.Selection)
		}
		row.Element.FillWidth().PadX(12).PadY(8).Children(func() {
			ui.Column(row.C).FillWidth().MinWidth(0).Gap(3).Children(func() {
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(row.C, t.Reason(event.Reason)).FontSize(small + 1).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
					ui.Spacer(row.C)
					ui.Text(row.C, folderHistoryTime(event.Timestamp, time.Now())).FontSize(small).Color(a.colors.Subtle).Shrink(0)
				})
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					files := i18n.SharedFormat(lang, "desktop.history.folder.files", map[string]string{"count": strconv.Itoa(len(event.Entries))})
					ui.Text(row.C, files+" · "+folderHistoryNames(event)).FontSize(small).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					if missing > 0 {
						ui.Spacer(row.C)
						a.folderHistoryPill(row.C, i18n.SharedFormat(lang, "desktop.history.folder.deletedCount", map[string]string{"count": strconv.Itoa(missing)}))
					}
				})
			})
		})
		if row.Element.Clicked() {
			pick = row.Index
		}
	}).Scrollbars().Label(i18n.Shared(lang, "desktop.history.folder.title")).Width(folderHistoryEventsWidth).FillHeight().Shrink(0)
	if h.eventList.Changed() && h.eventList.Selected() >= 0 {
		pick = h.eventList.Selected()
	}
	if pick >= 0 && pick != h.event {
		c.After(func() { a.selectFolderHistoryEvent(p, pick) })
	}
}

// folderHistoryDetail is the selected change's files, each with its folder and whether it was
// deleted, and the selected file's snapshot below them.
func (a *App) folderHistoryDetail(c ui.C, p *project) {
	h := &p.folderHistory
	lang := a.language()
	t := a.text.History
	small := a.theme.Metrics.FontSizeS
	ui.Column(c.Part("detail")).Grow(1).MinWidth(0).FillHeight().Children(func() {
		if h.event < 0 || h.event >= len(h.events) {
			a.folderHistoryPlaceholder(c, icons.History, i18n.Shared(lang, "desktop.history.folder.selectEvent"), "")
			return
		}
		entries := h.events[h.event].Entries
		h.fileList.Label = func(i int) string { return entries[i].RelativePath }
		if h.file >= 0 && h.file != h.fileList.Selected() {
			h.fileList.Select(h.file)
		}
		pick := -1
		ui.List(c.Part("files"), &h.fileList, len(entries), func(row ui.ListRow) {
			entry := entries[row.Index]
			name, dir := path.Base(entry.RelativePath), path.Dir(entry.RelativePath)
			if row.Index == h.file {
				row.Element.Background(a.colors.Selection)
			}
			row.Element.FillWidth().PadX(12).PadY(5).Items(ui.Center).Gap(8).Children(func() {
				ui.Icon(row.C, fileicons.ForFile(name, a.colors.Dark)).Size(14, 14).Shrink(0)
				label := ui.Text(row.C, name).FontSize(small + 1).Ellipsis().Shrink(0).MaxWidth(260)
				if entry.Exists {
					label.Color(a.colors.Text)
				} else {
					label.Color(a.theme.Danger)
				}
				if dir != "." {
					ui.Text(row.C, dir).FontSize(small).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
				}
				ui.Spacer(row.C)
				if !entry.Exists {
					a.folderHistoryPill(row.C, i18n.Shared(lang, "desktop.history.folder.deleted"))
				}
			})
			if row.Element.Clicked() {
				pick = row.Index
			}
		}).Scrollbars().Label(i18n.Shared(lang, "desktop.history.folder.title")).FillWidth().Height(folderHistoryFilesHeight).Shrink(0)
		if h.fileList.Changed() && h.fileList.Selected() >= 0 {
			pick = h.fileList.Selected()
		}
		if pick >= 0 && pick != h.file {
			c.After(func() { a.selectFolderHistoryFile(p, pick) })
		}
		ui.Row(c).FillWidth().Height(1).Background(a.colors.Line).Shrink(0)
		entry, ok := h.selectedEntry()
		if !ok {
			return
		}
		ui.Row(c.Part("preview-head")).FillWidth().PadX(12).PadY(6).Items(ui.Center).Gap(8).Background(a.colors.Panel).Children(func() {
			ui.Text(c, entry.RelativePath).FontSize(small).Mono().Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			ui.Text(c, localHistoryTime(entry.Timestamp)).FontSize(small).Color(a.colors.Subtle).Shrink(0)
		})
		ui.Scroll(c.Part("preview")).Scrollbars().Grow(1).MinHeight(0).FillWidth().PadX(12).PadY(6).Children(func() {
			if !h.previewReady {
				ui.Text(c, t.PreviewLoading).Muted()
				return
			}
			for i, line := range strings.SplitN(h.preview, "\n", localHistoryPreviewLines+1) {
				if i == localHistoryPreviewLines {
					ui.Text(c, "…").Muted()
					break
				}
				ui.Text(c, strings.ReplaceAll(line, "\t", "    ")).Mono().FontSize(12).Color(a.colors.Text)
			}
		})
	})
}

// folderHistoryPill is the small red tag that marks deleted files.
func (a *App) folderHistoryPill(c ui.C, text string) {
	ui.Row(c).Height(18).PadX(7).Radius(9).Items(ui.Center).Shrink(0).
		Background(a.theme.Danger.WithAlpha(folderHistoryPillTint)).Children(func() {
		ui.Text(c, text).FontSize(a.theme.Metrics.FontSizeS - 1).Weight(gfx.WeightMedium).Color(a.theme.Danger)
	})
}

// folderHistoryNames is the names of a change's first files, for its row in the list.
func folderHistoryNames(event core.HistoryDirectoryEvent) string {
	const shown = 3
	names := make([]string, 0, shown)
	for i, entry := range event.Entries {
		if i == shown {
			names = append(names, "…")
			break
		}
		names = append(names, path.Base(entry.RelativePath))
	}
	return strings.Join(names, ", ")
}

// folderHistoryTime is a change's time, kept short: the clock time for today, the date and time
// for this year, the full date before that.
func folderHistoryTime(seconds int64, now time.Time) string {
	at := time.Unix(seconds, 0).Local()
	now = now.Local()
	switch {
	case at.Year() == now.Year() && at.YearDay() == now.YearDay():
		return at.Format("15:04")
	case at.Year() == now.Year():
		return at.Format("01-02 15:04")
	default:
		return at.Format("2006-01-02")
	}
}
