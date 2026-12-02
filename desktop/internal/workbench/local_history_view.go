package workbench

import (
	"path/filepath"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// localHistoryWidth and localHistoryHeight size the window; Viva keeps it inside the app's
	// window. localHistoryListWidth is the width of the snapshot list.
	localHistoryWidth     = 1180
	localHistoryHeight    = 760
	localHistoryListWidth = 280
)

// drawLocalHistory declares the Local History window of one file, laid out as IDEA's: the
// snapshots newest first on the left, each named by why it was taken and when, with its label;
// on the right the editor's Diff page comparing the selected snapshot with the current text,
// side by side, with its toolbar. Restore puts the snapshot back in the editor.
func (a *App) drawLocalHistory(c ui.C, p *project) {
	h := &p.history
	if p == nil || !h.open {
		return
	}
	t := a.text.History
	open := true
	title := t.TitleFor(filepath.Base(h.path))
	spec := ui.ModalSpec{Width: localHistoryWidth, Height: localHistoryHeight, Description: h.rel}
	closed := ui.Modal(c, &open, title, spec, func() {
		ui.Column(c.Part("local-history")).Fill().Gap(8).Children(func() {
			if h.failure != "" {
				ui.Paragraph(c, h.failure, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Shrink(0)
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
