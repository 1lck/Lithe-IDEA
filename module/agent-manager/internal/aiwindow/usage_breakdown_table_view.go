package aiwindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// groupColumn is a column of the table of groups after the one that names them.
type groupColumn uint8

const (
	groupTokens groupColumn = iota
	groupInput
	groupCacheWrite
	groupCacheRead
	groupOutput
	groupRequests
	groupFailed
	groupCost
	groupSpeed
	groupHitRate
	groupShare
)

// groupSpec is how a column of the table of groups lays out: its width, and the order it goes in when
// the page is too narrow for every column, 0 never going.
type groupSpec struct {
	width float32
	drop  int
}

var groupSpecs = [...]groupSpec{
	groupTokens:     {width: 66},
	groupInput:      {width: 84, drop: 2},
	groupCacheWrite: {width: 86, drop: 2},
	groupCacheRead:  {width: 88, drop: 2},
	groupOutput:     {width: 58, drop: 2},
	groupRequests:   {width: 72, drop: 3},
	groupFailed:     {width: 60, drop: 4},
	groupCost:       {width: 64},
	groupSpeed:      {width: 88, drop: 4},
	groupHitRate:    {width: 72, drop: 3},
	groupShare:      {width: 120, drop: 3},
}

// groupNameWidth is the least width the column that names the groups keeps.
const groupNameWidth = 124

// pageWidth is the width of the content of a page: the window less the sidebar and the page's
// padding, and no more than the design's widest.
func (w *window) pageWidth() float32 {
	return pageWidthOf(ui.PageBounds().Width, w.side.split.Pos, w.side.hidden)
}

// pageWidthOf is pageWidth for a window width wide with a sidebar side wide and its divider, or with
// the sidebar folded away.
func pageWidthOf(width, side float32, hidden bool) float32 {
	if hidden {
		side = -1
	}
	return min(width-(side+1)-2*22, contentMaxWidth)
}

// groupColumns are the columns of the table of groups for a page room wide: the cost only when some
// request has a price, less the least needed columns when the page is too narrow for them.
func groupColumns(room float32, priced bool) []groupColumn {
	var columns []groupColumn
	width := float32(groupNameWidth)
	for column := groupTokens; column <= groupShare; column++ {
		if column == groupCost && !priced {
			continue
		}
		columns = append(columns, column)
		width += groupSpecs[column].width
	}
	for drop := 4; drop > 0 && width > room; drop-- {
		kept := columns[:0]
		for _, column := range columns {
			if groupSpecs[column].drop == drop {
				width -= groupSpecs[column].width
				continue
			}
			kept = append(kept, column)
		}
		columns = kept
	}
	return columns
}

// groupColumnName is the heading of a column of the table of groups.
func (w *window) groupColumnName(column groupColumn) string {
	switch column {
	case groupInput:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnUncachedInput")
	case groupCacheWrite:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnCacheWrite")
	case groupCacheRead:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.cacheRead")
	case groupOutput:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnOutput")
	case groupRequests:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.requests")
	case groupFailed:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.failed")
	case groupCost:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.cost")
	case groupSpeed:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnSpeed")
	case groupHitRate:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnHitRate")
	case groupShare:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnShare")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens")
}

// breakdownTable is the groups the usage is divided into as a table: what each used, split into
// uncached input, cache writes, cache reads and output, its requests and the failed ones, its
// cost, speed and cache hits, and its share, each group in the color of its bars. A click on a row
// narrows the page to the group, as one on the list's card does. beside says the speeds of the
// models stand beside the table.
func (w *window) breakdownTable(o *overviewModel, beside bool) {
	p := &w.pal
	u := &w.model.usage
	room := w.pageWidth() - 2
	if beside {
		room -= breakdownListWidth + 10
	}
	columns := groupColumns(room, o.priced)
	rows := w.breakdownRows(o)
	grand := u.tokens(o.totals)
	nameWidth := w.breakdownNameWidth()
	totalWidth := nameWidth
	for _, column := range columns {
		totalWidth += w.breakdownColumnWidth(column)
	}
	nameFixed := totalWidth > room ||
		w.model.usage.breakdownColWidths[breakdownNameColKey] > 0 ||
		(w.colDrag.active && w.colDrag.kind == usageTableBreakdown && w.colDrag.key == breakdownNameColKey)

	body := func() {
		ui.Part("columns")
		ui.Row().FillWidth().Shrink(0).Height(28).Items(ui.Center).Children(func() {
			nameTitle := w.splitName(o.split)
			ui.Part("name")
			w.groupCellBoxSized(ui.Row(), 0, nameWidth, true, !nameFixed, func() {
				ui.Text(strings.ToUpper(nameTitle)).FontSize(10.5).Weight(gfx.WeightSemibold).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
				w.columnResizeHandle(usageTableBreakdown, breakdownNameColKey, nameTitle, nameWidth, groupNameWidth)
			})
			for _, column := range columns {
				ui.KeyInt(int(column))
				width := w.breakdownColumnWidth(column)
				title := w.groupColumnName(column)
				w.groupCellBoxSized(ui.Row(), column, width, false, false, func() {
					ui.Text(strings.ToUpper(title)).FontSize(10.5).Weight(gfx.WeightSemibold).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
					w.columnResizeHandle(usageTableBreakdown, breakdownColumnKeys[column], title, width, groupSpecs[column].width)
				})
			}
		})
		var keys rowkey.Keys
		for _, row := range rows {
			w.rule()
			ui.Key(keys.Next(row.rowName()))
			w.groupRow(row, o, columns, grand, nameWidth, !nameFixed)
		}
	}

	card := ui.Column().Background(p.card).Border(1, p.line).Radius(12).Clip()
	if beside {
		card = card.Grow(1).Basis(0).MinWidth(0)
	} else {
		card = card.FillWidth()
	}
	card.Children(func() {
		ui.Part("head")
		w.breakdownHead(o)
		ui.Part("headRule")
		w.rule()
		bodyHeight := float32(28) + float32(len(rows))*33
		if totalWidth > room {
			bodyHeight += 10
		}
		ui.Part("scroll")
		ui.Scroll().FillWidth().Height(bodyHeight).Scrollbars().Children(func() {
			ui.Column().Width(max(totalWidth, room)).Shrink(0).Children(body)
		})
		w.breakdownMore(o)
	})
}

// groupCellSized is a cell of the table of groups: the one that names the group takes the room
// that is left unless resized or horizontally scrolled, and the others have the width of their
// column and align to the end.
func (w *window) groupCellSized(column groupColumn, width float32, name, grows bool, content func()) {
	w.groupCellBoxSized(ui.Row(), column, width, name, grows, content)
}

func (w *window) groupCellBoxSized(row ui.Box, column groupColumn, width float32, name, grows bool, content func()) {
	box := row.PadX(9).Gap(6).Items(ui.Center).MinWidth(0).FillHeight()
	if name {
		if grows {
			box.Grow(1).Shrink(1).Basis(width).Children(content)
		} else {
			box.Width(width).Shrink(0).Children(content)
		}
		return
	}
	box.Width(width).Shrink(0).Justify(ui.End).Children(content)
}

// groupRow is a group of the table. A row of one group narrows the page to it when clicked and shows
// every group again when clicked once more; the row that folds several groups is not clickable.
func (w *window) groupRow(row listRow, o *overviewModel, columns []groupColumn, grand uint64, nameWidth float32, nameGrows bool) {
	p := &w.pal
	u := &w.model.usage
	body := func() {
		w.groupCellSized(0, nameWidth, true, nameGrows, func() {
			ui.Part("dot")
			ui.Row().Size(8, 8).Shrink(0).Radius(2).Background(row.color)
			ui.Text(row.name).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		})
		for _, column := range columns {
			w.groupCellSized(column, w.breakdownColumnWidth(column), false, false, func() { w.groupFigure(column, row.summary, o.split, row.color, grand) })
		}
	}
	if !row.single {
		ui.Row().FillWidth().Height(32).Shrink(0).Items(ui.Center).Children(body)
		return
	}
	button := ui.ButtonBase(row.name).FillWidth().Height(32).Shrink(0).Items(ui.Center).
		Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
	if u.filter.holds(row.key, o.split) {
		button = button.Background(p.accentSoft)
	}
	button.Children(body)
	if button.Clicked() {
		key, split := row.key, o.split
		ui.After(func() { w.model.toggleGroup(key, split) })
	}
}

// groupFigure is what a group has in a column. A figure that the group has no value for is a dash.
func (w *window) groupFigure(column groupColumn, s agents.Summary, split usageSplit, color gfx.Color, grand uint64) {
	p := &w.pal
	u := &w.model.usage
	t := sums(s.Tokens)
	plain := func(text string) { ui.Text(text).FontSize(12).Color(p.fg2).Shrink(0) }
	dash := func() { ui.Text("—").FontSize(12).Color(p.faint).Shrink(0) }
	switch column {
	case groupTokens:
		ui.Text(compact(u.tokens(t))).FontSize(12).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
	case groupInput:
		plain(compact(t.input))
	case groupCacheWrite:
		plain(compact(t.cacheWrite))
	case groupCacheRead:
		plain(compact(t.cacheRead))
	case groupOutput:
		plain(compact(t.output))
	case groupRequests:
		plain(count(s.Calls))
	case groupFailed:
		if s.FailedCalls == 0 {
			dash()
			return
		}
		ui.Text(count(s.FailedCalls)).FontSize(12).Color(p.red).Shrink(0)
	case groupCost:
		if !hasPrice(s) {
			dash()
			return
		}
		ui.Text(w.money(s.Cost.USD)).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).Shrink(0)
	case groupSpeed:
		if s.Speed == nil || s.Speed.Calls == 0 {
			dash()
			return
		}
		plain(w.speed(s.Speed.MedianTokensPerSecond, s.Speed.LowerBound))
	case groupHitRate:
		if s.CacheHitRate == nil {
			dash()
			return
		}
		if lowHit(s, split) {
			ui.Text(percent(*s.CacheHitRate)).FontSize(12).Color(p.red).Shrink(0)
			return
		}
		plain(percent(*s.CacheHitRate))
	case groupShare:
		share := 0.0
		if grand > 0 {
			share = float64(u.tokens(t)) / float64(grand)
		}
		ui.Part("bar")
		ui.Row().Grow(1).Basis(0).MinWidth(0).Children(func() {
			ui.Part("share")
			w.shareBar(share, color, 4)
		})
		ui.Text(percent(share)).Width(34).Shrink(0).FontSize(11.5).Color(p.muted).TextEnd()
	}
}
