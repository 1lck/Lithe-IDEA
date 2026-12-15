package aiwindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// groupColumn is a column of the table of groups after the one that names them.
type groupColumn uint8

const (
	groupTokens groupColumn = iota
	groupInput
	groupOutput
	groupCacheRead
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
	groupTokens:    {width: 72},
	groupInput:     {width: 72, drop: 3},
	groupOutput:    {width: 72, drop: 3},
	groupCacheRead: {width: 96, drop: 4},
	groupRequests:  {width: 84, drop: 1},
	groupFailed:    {width: 66, drop: 2},
	groupCost:      {width: 68},
	groupSpeed:     {width: 96, drop: 2},
	groupHitRate:   {width: 84, drop: 4},
	groupShare:     {width: 136, drop: 1},
}

// groupNameWidth is the least width the column that names the groups keeps.
const groupNameWidth = 150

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
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnInput")
	case groupOutput:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnOutput")
	case groupCacheRead:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.cacheRead")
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
// input, output and cache reads, its requests and the failed ones, its cost, speed and cache hits,
// and its share, each group in the color of its bars. A click on a row narrows the page to the group,
// as one on the list's card does. beside says the speeds of the models stand beside the table.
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
		ui.Part("columns")
		ui.Row().FillWidth().Shrink(0).PadSides(7, 0, 6, 0).Items(ui.Center).Children(func() {
			w.groupCell(0, true, func() {
				ui.Text(strings.ToUpper(w.splitName(o.split))).FontSize(10.5).Weight(gfx.WeightSemibold).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
			})
			for _, column := range columns {
				ui.KeyInt(int(column))
				w.groupCellBox(ui.Row(), column, false, func() {
					ui.Text(strings.ToUpper(w.groupColumnName(column))).FontSize(10.5).Weight(gfx.WeightSemibold).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
				})
			}
		})
		var keys rowkey.Keys
		for _, row := range rows {
			w.rule()
			ui.Key(keys.Next(row.rowName()))
			w.groupRow(row, o, columns, grand)
		}
		w.breakdownMore(o)
	})
}

// groupCell is a cell of the table of groups: the one that names the group takes the room that is
// left, the others have the width of their column and align to the end. The cells have no key: a row
// that is a button does not scope the names of what is in it, so a key there would meet the keys of the
// rows, and the cells of a row are the same ones in the same order in every paint.
func (w *window) groupCell(column groupColumn, name bool, content func()) {
	w.groupCellBox(ui.Row(), column, name, content)
}

func (w *window) groupCellBox(row ui.Box, column groupColumn, name bool, content func()) {
	box := row.PadX(9).Gap(6).Items(ui.Center).MinWidth(0)
	if name {
		box.Grow(1).Shrink(1).Basis(groupNameWidth).Children(content)
		return
	}
	box.Width(groupSpecs[column].width).Shrink(0).Justify(ui.End).Children(content)
}

// groupRow is a group of the table. A row of one group narrows the page to it when clicked and shows
// every group again when clicked once more; the row that folds several groups is not clickable.
func (w *window) groupRow(row listRow, o *overviewModel, columns []groupColumn, grand uint64) {
	p := &w.pal
	u := &w.model.usage
	body := func() {
		w.groupCell(0, true, func() {
			ui.Part("dot")
			ui.Row().Size(8, 8).Shrink(0).Radius(2).Background(row.color)
			ui.Text(row.name).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		})
		for _, column := range columns {
			w.groupCell(column, false, func() { w.groupFigure(column, row.summary, row.color, grand) })
		}
	}
	if !row.single {
		ui.Row().FillWidth().Height(32).Shrink(0).Items(ui.Center).Children(body)
		return
	}
	button := ui.ButtonBase(row.name).FillWidth().Height(32).Shrink(0).Items(ui.Center).
		Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing()).
		Tooltip(i18n.Shared(w.lang, "desktop.aiWindow.usage.pickHint"))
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
func (w *window) groupFigure(column groupColumn, s agents.Summary, color gfx.Color, grand uint64) {
	p := &w.pal
	u := &w.model.usage
	t := sums(s.Tokens)
	plain := func(text string) { ui.Text(text).FontSize(12).Color(p.fg2).Shrink(0) }
	dash := func() { ui.Text("—").FontSize(12).Color(p.faint).Shrink(0) }
	switch column {
	case groupTokens:
		ui.Text(compact(u.tokens(t))).FontSize(12).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
	case groupInput:
		if u.excludeCache {
			plain(compact(t.input))
		} else {
			plain(compact(t.prompt()))
		}
	case groupOutput:
		plain(compact(t.output))
	case groupCacheRead:
		plain(compact(t.cacheRead))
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
