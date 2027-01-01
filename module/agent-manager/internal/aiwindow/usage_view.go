package aiwindow

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// usageTabName is the name of a tab of the Usage page.
func (w *window) usageTabName(tab usageTab) string {
	switch tab {
	case usageRequests:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.requests")
	case usageSessions:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.sessions")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.overview")
}

// usageCrumbs are the header's path on the Usage page: the page, the tab and the open request.
func (w *window) usageCrumbs() []string {
	u := &w.model.usage
	crumbs := []string{i18n.Shared(w.lang, "desktop.aiWindow.usage"), w.usageTabName(u.tab)}
	if u.tab == usageRequests && u.requests.detail != nil {
		crumbs = append(crumbs, w.servedModel(*u.requests.detail))
	}
	return crumbs
}

// usageScrollKey names the scroll of the Usage page by the tab, so each tab and the details of a
// request keep their own scroll position.
func (w *window) usageScrollKey() int {
	u := &w.model.usage
	if u.tab == usageRequests && u.requests.detail != nil {
		return 20
	}
	return 10 + int(u.tab)
}

// usagePage is the Usage page: the tabs and the period over the shown tab.
func (w *window) usagePage() {
	u := &w.model.usage
	ui.Part("allowanceDialogs")
	w.allowanceDialogs()
	if w.model.pricing.prices.open {
		ui.Part("prices")
		w.pricesDialog()
	}
	if u.tab == usageRequests && u.requests.detail != nil {
		w.requestDetail(*u.requests.detail)
		return
	}
	w.usageHead()
	switch u.tab {
	case usageRequests:
		w.requestsTab()
	case usageSessions:
		w.usageSessionsTab()
	default:
		w.overviewTab()
	}
}

// limitCardsPerRow is how many allowance cards sit in a row: a card takes half the width of the
// page, also when it is the only one.
const limitCardsPerRow = 2

// windowCardsPerRow is how many cards of one window sit in a row when the allowance is laid out by
// window: three on a wide page, two under it.
func windowCardsPerRow(wide bool) int {
	if wide {
		return 3
	}
	return 2
}

// limitCards are the agents' latest allowance: for each agent that reports one, how much of
// each window it has used and when the window resets. The choices over the cards lay them out by
// agent or by window and order them as the agents report, by how much is used, or by when they reset.
func (w *window) limitCards(limits []agents.RateSnapshot) {
	now := w.model.now()
	q := w.model.usage.quota
	cards := quotaCards(limits, q.sort, now)
	if len(cards) == 0 {
		return
	}
	windows := 0
	for _, snapshot := range cards {
		windows += len(snapshot.Windows)
	}
	ui.Column().FillWidth().Gap(10).Children(func() {
		// One window has nothing to arrange.
		if windows > 1 {
			ui.Part("controls")
			w.quotaControls()
		}
		if q.group == quotaByWindow {
			ui.Part("windows")
			w.windowCards(quotaWindows(cards, q.sort, now), now)
			return
		}
		// A card is named by its agent, which two snapshots of an answer may share.
		var keys rowkey.Keys
		for start := 0; start < len(cards); start += limitCardsPerRow {
			row := cards[start:min(start+limitCardsPerRow, len(cards))]
			ui.KeyInt(start)
			ui.Row().FillWidth().Gap(10).Children(func() {
				for _, snapshot := range row {
					ui.Key(keys.Next("agent\x00" + snapshot.PluginID + "/" + snapshot.AgentID))
					w.limitCard(snapshot, now)
				}
				// A row of one keeps the half width of a card.
				for i := len(row); i < limitCardsPerRow; i++ {
					ui.KeyInt(start + i)
					ui.Row().Grow(1).Basis(0).MinWidth(0)
				}
			})
		}
	})
}

// quotaControls are the choices over the allowance cards: a card for each agent or for each window,
// and the order of them.
func (w *window) quotaControls() {
	p := &w.pal
	q := &w.model.usage.quota
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.quotaTitle")).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
		ui.Spacer()
		groups := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.quotaGroupAgent")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.quotaGroupWindow")},
		}
		ui.Part("group")
		if i, ok := w.segmented(groups, int(q.group)); ok {
			ui.After(func() { w.model.setQuotaGroup(quotaGroup(i)) })
		}
		ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.quotaSortLabel")).FontSize(11.5).Color(p.muted).Shrink(0)
		sorts := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.quotaSortReported")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.quotaSortUsed")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.quotaSortReset")},
		}
		ui.Part("sort")
		if i, ok := w.segmented(sorts, int(q.sort)); ok {
			ui.After(func() { w.model.setQuotaSort(quotaSort(i)) })
		}
	})
}

// windowCards are the allowance as a card for each window, each with the agent that reports it.
func (w *window) windowCards(windows []quotaWindow, now time.Time) {
	ui.Container().FillWidth().Gap(10).Children(func() {
		perRow := windowCardsPerRow(ui.AtLeast(ui.Width(breakdownWideWidth)))
		// A card is named by its agent and window, which two windows of an answer may share: an agent
		// that reports a window twice, or two snapshots of one agent.
		var keys rowkey.Keys
		for start := 0; start < len(windows); start += perRow {
			row := windows[start:min(start+perRow, len(windows))]
			ui.KeyInt(start)
			ui.Row().FillWidth().Gap(10).Children(func() {
				for _, item := range row {
					name := "window\x00" + item.snapshot.PluginID + "/" + item.snapshot.AgentID + "\x00" + item.window.ID
					ui.Key(keys.Next(name))
					w.windowCard(item, now)
				}
				// A row that is not full keeps the width of its cards.
				for i := len(row); i < perRow; i++ {
					ui.KeyInt(start + i)
					ui.Row().Grow(1).Basis(0).MinWidth(0)
				}
			})
		}
	})
}

// windowCard is one window of an agent's allowance as a card of its own.
func (w *window) windowCard(item quotaWindow, now time.Time) {
	p := &w.pal
	ui.Column().Grow(1).Basis(0).MinWidth(0).PadSides(12, 14, 12, 14).Gap(10).Background(p.card).Border(1, p.line).Radius(12).Children(func() {
		ui.Part("head")
		w.limitHead(item.snapshot)
		ui.Part("window")
		w.limitWindow(item.window, now)
	})
}

// limitHead is the line over an agent's allowance: its name and plan, the buttons that read it now,
// set its alerts and show its history, and when it reported.
func (w *window) limitHead(snapshot agents.RateSnapshot) {
	p := &w.pal
	key := snapshot.PluginID + "/" + snapshot.AgentID
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		w.agentIcon(key, 16)
		ui.Text(w.agentName(key)).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		if snapshot.Plan != "" {
			w.tag(snapshot.Plan, tagAccent)
		}
		ui.Spacer()
		ui.Part("actions")
		w.limitActions(snapshot)
		if snapshot.AtMs > 0 {
			w.infoButton(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.limitInfo", map[string]string{"time": w.relativeTime(snapshot.AtMs)}))
		}
	})
}

// limitCard is one agent's allowance: its name and plan, and each of its windows.
func (w *window) limitCard(snapshot agents.RateSnapshot, now time.Time) {
	p := &w.pal
	ui.Column().Grow(1).Basis(0).MinWidth(0).PadSides(12, 14, 12, 14).Gap(10).Background(p.card).Border(1, p.line).Radius(12).Children(func() {
		ui.Part("head")
		w.limitHead(snapshot)
		var keys rowkey.Keys
		for _, window := range snapshot.Windows {
			ui.Key(keys.Next("window\x00" + window.ID))
			w.limitWindow(window, now)
		}
	})
}

// windowHasReset says an allowance window ended after the agent reported it: what it reported
// is the use of the window before, so its share is not shown as the current one.
func windowHasReset(window agents.RateWindow, now time.Time) bool {
	return window.ResetsAtMs > 0 && window.ResetsAtMs <= now.UnixMilli()
}

// windowShare is how much of its allowance a window has used, 0 to 100, the color that share is
// shown in, and whether the window has reset since the agent reported it: a reset window has none
// used and is shown muted.
func (w *window) windowShare(window agents.RateWindow, now time.Time) (used float64, tone gfx.Color, reset bool) {
	p := &w.pal
	reset = windowHasReset(window, now)
	used = min(max(window.UsedPercent, 0), 100)
	tone = p.green
	switch {
	case reset:
		used, tone = 0, p.muted
	case used >= 90:
		tone = p.red
	case used >= 70:
		tone = p.amber
	}
	return used, tone, reset
}

// limitWindow is one window of an allowance: its name, the share used as a bar, the reset and the
// alerts set on it.
func (w *window) limitWindow(window agents.RateWindow, now time.Time) {
	p := &w.pal
	used, tone, reset := w.windowShare(window, now)
	value := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.used", map[string]string{"percent": percent(used / 100)})
	if reset {
		value = i18n.Shared(w.lang, "desktop.aiWindow.usage.windowReset")
	}
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(w.windowName(window)).FontSize(12).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer()
			ui.Text(value).FontSize(12).Weight(gfx.WeightSemibold).Color(tone).Shrink(0)
		})
		w.shareBar(used/100, tone, 6)
		alerted := window.Alert != nil && len(window.Alert.Thresholds) > 0
		if !reset && window.ResetsAtMs <= now.UnixMilli() && !alerted {
			return
		}
		ui.Part("foot")
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			switch {
			case reset:
				ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.resetAgo", map[string]string{"time": w.relativeTime(window.ResetsAtMs)})).
					FontSize(11).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
			case window.ResetsAtMs > now.UnixMilli():
				left := time.UnixMilli(window.ResetsAtMs).Sub(now)
				ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.resetsIn", map[string]string{"time": w.span(left)})).
					FontSize(11).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
			}
			ui.Spacer()
			ui.Part("alert")
			w.alertNote(window, reset)
		})
	})
}

// windowName is the name of an allowance window: the agent's own, or its length.
func (w *window) windowName(window agents.RateWindow) string { return windowNameIn(w.lang, window) }

// windowNameIn is windowName in lang, for the dialogs the model fills.
func windowNameIn(lang i18n.Language, window agents.RateWindow) string {
	if window.Label != "" {
		return window.Label
	}
	minutes := window.WindowMinutes
	switch {
	case minutes == 0:
		return window.ID
	case minutes%(24*60) == 0:
		return i18n.SharedFormat(lang, "desktop.aiWindow.usage.windowDays", map[string]string{"count": strconv.FormatUint(minutes/(24*60), 10)})
	case minutes%60 == 0:
		return i18n.SharedFormat(lang, "desktop.aiWindow.usage.windowHours", map[string]string{"count": strconv.FormatUint(minutes/60, 10)})
	}
	return i18n.SharedFormat(lang, "desktop.aiWindow.usage.windowMinutes", map[string]string{"count": strconv.FormatUint(minutes, 10)})
}

// span is a stretch of time to come in days and hours, hours and minutes, or minutes.
func (w *window) span(d time.Duration) string {
	minutes := int64(d / time.Minute)
	switch {
	case minutes >= 24*60:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.unit.daysHours", map[string]string{
			"days": strconv.FormatInt(minutes/(24*60), 10), "hours": strconv.FormatInt(minutes%(24*60)/60, 10),
		})
	case minutes >= 60:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.unit.hoursMinutes", map[string]string{
			"hours": strconv.FormatInt(minutes/60, 10), "minutes": strconv.FormatInt(minutes%60, 10),
		})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.unit.minutesShort", map[string]string{"minutes": strconv.FormatInt(max(minutes, 1), 10)})
}

// shareBar is a thin track filled to share in color.
func (w *window) shareBar(share float64, color gfx.Color, height float32) {
	share = min(max(share, 0), 1)
	ui.Row().FillWidth().Height(height).Shrink(0).Radius(height / 2).Background(w.pal.pill).Clip().Children(func() {
		if share > 0 {
			ui.Row().Grow(float32(share * 1000)).Basis(0).FillHeight().Radius(height / 2).Background(color)
		}
		if share < 1 {
			ui.Row().Grow(float32((1 - share) * 1000)).Basis(0).FillHeight()
		}
	})
}

// appendCompact writes a token count as the chart's scale does: 12k, 3.4M.
func appendCompact(dst []byte, tokens float32) []byte {
	return append(dst, compact(uint64(max(tokens, 0)))...)
}

// appendCount writes a token count in full, with the thousands apart.
func appendCount(dst []byte, tokens float32) []byte {
	return append(dst, count(uint64(max(tokens, 0)))...)
}

// legend is a swatch and the series it colors.
func (w *window) legend(color gfx.Color, label string) {
	ui.Row().Shrink(0).Gap(5).Items(ui.Center).Children(func() {
		ui.Row().Size(8, 8).Radius(2).Background(color)
		ui.Text(label).FontSize(11).Color(w.pal.muted)
	})
}

// callsLine is a row's second line: its calls, the failed ones and, when there is one, a note.
func (w *window) callsLine(calls, failed uint64, note string) string {
	parts := []string{i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.callsCount", map[string]string{"count": count(calls)})}
	if calls == 1 {
		parts[0] = i18n.Shared(w.lang, "desktop.aiWindow.usage.callsCountOne")
	}
	if failed > 0 {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.failedCount", map[string]string{"count": count(failed)}))
	}
	if note != "" {
		parts = append(parts, note)
	}
	return strings.Join(parts, " · ")
}

// tokensBreakdown says what a sum of tokens is made of: the prompt, the output and the cache reads.
func (w *window) tokensBreakdown(t tokenSums) string {
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.tokensLine", map[string]string{
		"input": compact(t.prompt()), "output": compact(t.output), "cached": compact(t.cacheRead),
	})
}

// servedModel is the model that answered a request, the one asked for when none answered, or a
// placeholder.
func (w *window) servedModel(row agents.CallRow) string {
	switch {
	case row.Call.Model != "":
		return w.displayModel(row.Call.Model)
	case row.Call.RequestedModel != "":
		return w.displayModel(row.Call.RequestedModel)
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.noModel")
}

// requestsTab lists the requests the Usage filters keep over the page's stretch: the filters, the
// bars of how many came in each hour or day, the totals of the same requests, a page of the table
// and the pager.
func (w *window) requestsTab() {
	u := &w.model.usage
	r := &u.requests
	ui.Part("filters")
	w.filterBar()
	if r.session != nil {
		ui.Part("sessionRow")
		ui.Row().FillWidth().Height(26).Shrink(0).Items(ui.Center).Children(func() {
			ui.Part("session")
			w.sessionChip(*r.session)
		})
	}
	if r.err != "" {
		ui.Part("error")
		w.errorBanner(r.err, w.model.loadRequests)
	}
	if !r.answered {
		if r.err == "" {
			w.skeleton(8, 30)
		}
		return
	}
	if len(r.list.Calls) == 0 {
		title := i18n.Shared(w.lang, "desktop.aiWindow.usage.noRequests")
		text := ""
		var action func()
		switch {
		case u.filter.outcome == outcomeFailed && u.filter.count() == 1 && u.focus == nil && r.session == nil:
			title = i18n.Shared(w.lang, "desktop.aiWindow.usage.noFailedRequests")
		case !u.filter.none() || u.focus != nil:
			title, text = i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyFilteredTitle"), i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyFilteredText")
			action = func() {
				ui.Part("clear")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.clearFilters"), gfx.Icon{}, buttonAction, false) {
					ui.After(w.model.clearNarrowing)
				}
			}
		}
		w.empty(title, text, action)
		return
	}
	w.contextCard(r)
	w.requestsStrip(r)
	w.requestTotals(r)
	w.requestsTable(r.list.Calls)
	if r.list.Total > requestsPage {
		ui.Part("pager")
		w.pager(r)
	}
}

// sessionChip is the filter to one session, with a button that drops it.
func (w *window) sessionChip(session sessionFilter) {
	p := &w.pal
	name := session.title
	if name == "" {
		name = shortID(session.id)
	}
	ui.Row().Height(26).Shrink(1).MinWidth(0).MaxWidth(360).PadSides(0, 0, 0, 10).Gap(4).Radius(7).Background(p.accentSoft).Items(ui.Center).Children(func() {
		ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.sessionFilter", map[string]string{"name": name})).
			FontSize(12).Color(p.accent).Ellipsis().Shrink(1).MinWidth(0)
		failedOnly := w.model.usage.filter.outcome == outcomeFailed
		ui.Part("clear")
		if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.usage.clearSession"), false) {
			ui.After(func() { w.model.showRequests(failedOnly, nil) })
		}
	})
}

// shortID is the first eight characters of an ID, which tell sessions apart at a glance.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// requestTotals is the strip of totals over the table, as Core sums the requests the table shows: the
// cache hit rate is Core's, over the requests that report their cache counts, and the requests
// without a price are said next to the cost they are left out of.
func (w *window) requestTotals(r *requestsModel) {
	p := &w.pal
	hit := "—"
	if r.hit != nil {
		hit = percent(*r.hit)
	}
	cells := []kpi{
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.requests"), value: count(r.calls)},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.filterFailed"), value: count(r.failed), alert: r.failed > 0},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens"), value: compact(w.model.usage.tokens(r.totals))},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.columnHitRate"), value: hit},
	}
	if r.priced || r.unpriced > 0 {
		cost := kpi{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.cost"), value: "—"}
		if r.priced {
			cost.value = w.money(r.cost)
		}
		if r.unpriced > 0 {
			cost.sub = w.unpricedLine(r.unpriced)
		}
		cells = append(cells, cost)
	}
	w.card().Children(func() {
		ui.Row().FillWidth().PadSides(10, 4, 10, 4).Children(func() {
			for _, cell := range cells {
				ui.Column().Grow(1).Basis(0).MinWidth(0).PadX(14).Gap(2).Children(func() {
					ui.Text(cell.label).FontSize(11).Color(p.muted).Ellipsis()
					color := p.fg
					if cell.alert {
						color = p.red
					}
					ui.Text(cell.value).FontSize(22).Weight(gfx.WeightSemibold).Color(color).Ellipsis()
					if cell.sub != "" {
						ui.Text(cell.sub).FontSize(10.5).Color(p.amber).Ellipsis()
					}
				})
			}
		})
	})
}

// requestColumn is a column of the requests table.
type requestColumn uint8

const (
	colTime requestColumn = iota
	colAgent
	colPrompt
	colRequested
	colProvider
	colServed
	colEffort
	colInput
	colCacheWrite
	colCacheRead
	colOutput
	colHitRate
	colCost
	colFirstToken
	colDuration
	colSpeed
	colStatus
)

// columnSpec is how a column lays out: its width, whether its cells align to the end, and the
// order it goes in when the window is too narrow for every column, the highest first and 0 never
// going.
type columnSpec struct {
	width float32
	end   bool
	drop  int
}

// maxDrop is the highest drop of columnSpecs.
const maxDrop = 7

// Billing columns (uncached input, cache write, cache read, output, cost) stay visible together
// at default window widths; optional timing and secondary metadata drop first when space narrows.
var columnSpecs = [...]columnSpec{
	colTime:       {width: 78},
	colAgent:      {width: 86},
	colPrompt:     {width: 144, drop: 3},
	colRequested:  {width: 116, drop: 2},
	colProvider:   {width: 84, drop: 7},
	colServed:     {width: 96},
	colEffort:     {width: 60, drop: 6},
	colInput:      {width: 96, end: true},
	colCacheWrite: {width: 98, end: true, drop: 1},
	colCacheRead:  {width: 100, end: true, drop: 1},
	colOutput:     {width: 68, end: true},
	colHitRate:    {width: 68, end: true, drop: 5},
	colCost:       {width: 58, end: true, drop: 1},
	colFirstToken: {width: 84, end: true, drop: 7},
	colDuration:   {width: 72, end: true, drop: 4},
	colSpeed:      {width: 88, end: true, drop: 4},
	colStatus:     {width: 70},
}

// requestColumns are the columns the table shows for the width the page has now: the window less
// the sidebar as it is, dragged wider or folded away, as the table of groups takes it.
func (w *window) requestColumns(rows []agents.CallRow) []requestColumn {
	return requestColumnsFor(rows, w.pageWidth()-2)
}

// requestColumnsFor are the columns a table of rows shows in room: those any request of the page has
// a value in, less the least needed ones when room is too narrow for them.
func requestColumnsFor(rows []agents.CallRow, room float32) []requestColumn {
	has := map[requestColumn]bool{}
	for _, row := range rows {
		call := row.Call
		has[colPrompt] = has[colPrompt] || row.PromptPreview != ""
		has[colRequested] = has[colRequested] || call.RequestedModel != ""
		has[colProvider] = has[colProvider] || call.Provider != ""
		has[colEffort] = has[colEffort] || call.Effort != ""
		_, writes := call.Tokens.CacheWrite()
		has[colCacheWrite] = has[colCacheWrite] || writes
		has[colCacheRead] = has[colCacheRead] || call.Tokens.CacheRead != nil
		has[colHitRate] = has[colHitRate] || row.CacheHitRate != nil
		has[colCost] = has[colCost] || row.Cost != nil
		has[colFirstToken] = has[colFirstToken] || call.FirstTokenMs != nil
		has[colDuration] = has[colDuration] || call.DurationMs != nil
		has[colSpeed] = has[colSpeed] || row.Speed != nil
	}
	optional := map[requestColumn]bool{
		colPrompt: true, colRequested: true, colProvider: true, colEffort: true, colCacheWrite: true, colCacheRead: true,
		colHitRate: true, colCost: true, colFirstToken: true, colDuration: true, colSpeed: true,
	}
	var columns []requestColumn
	var width float32
	for column := colTime; column <= colStatus; column++ {
		if optional[column] && !has[column] {
			continue
		}
		columns = append(columns, column)
		width += columnSpecs[column].width
	}
	for drop := maxDrop; drop > 0 && width > room; drop-- {
		kept := columns[:0]
		for _, column := range columns {
			if columnSpecs[column].drop == drop {
				width -= columnSpecs[column].width
				continue
			}
			kept = append(kept, column)
		}
		columns = kept
	}
	return columns
}

// columnName is the heading of a column.
func (w *window) columnName(column requestColumn) string {
	switch column {
	case colTime:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnTime")
	case colAgent:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnAgent")
	case colPrompt:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnPrompt")
	case colRequested:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnRequested")
	case colProvider:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnProvider")
	case colServed:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnServed")
	case colEffort:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnEffort")
	case colInput:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnUncachedInput")
	case colOutput:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnOutput")
	case colCacheWrite:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnCacheWrite")
	case colCacheRead:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.cacheRead")
	case colHitRate:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnHitRate")
	case colCost:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.cost")
	case colFirstToken:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnFirstToken")
	case colDuration:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnDuration")
	case colSpeed:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnSpeed")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnStatus")
}

// requestsTable is the table of a page of requests; a click on a row opens its details.
func (w *window) requestsTable(rows []agents.CallRow) {
	p := &w.pal
	room := w.pageWidth() - 2
	columns := requestColumnsFor(rows, room)
	grows := growingColumn(columns)
	var totalWidth float32
	for _, column := range columns {
		totalWidth += w.requestColumnWidth(column)
	}
	growsFixed := totalWidth > room ||
		w.model.usage.requestColWidths[requestColumnKeys[grows]] > 0 ||
		(w.colDrag.active && w.colDrag.kind == usageTableRequests && w.colDrag.key == requestColumnKeys[grows])

	tableContent := func() {
		ui.Part("header")
		ui.Row().FillWidth().Shrink(0).Height(28).Items(ui.Center).Children(func() {
			for _, column := range columns {
				ui.KeyInt(int(column))
				width := w.requestColumnWidth(column)
				title := w.columnName(column)
				w.cellSized(column, width, column == grows && !growsFixed, func() {
					ui.Text(strings.ToUpper(title)).FontSize(10.5).Weight(gfx.WeightSemibold).Color(p.muted).
						Ellipsis().Shrink(1).MinWidth(0)
					w.columnResizeHandle(usageTableRequests, requestColumnKeys[column], title, width, columnSpecs[column].width)
				})
			}
		})
		for i, row := range rows {
			w.rule()
			label := w.servedModel(row) + " " + w.clock(row.Call.StartedAtMs)
			ui.KeyInt(i)
			button := ui.ButtonBase(label).FillWidth().Height(30).Shrink(0).Items(ui.Center).
				Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
			button.Children(func() {
				for _, column := range columns {
					width := w.requestColumnWidth(column)
					w.cellSized(column, width, column == grows && !growsFixed, func() { w.requestCell(column, row) })
				}
			})
			if button.Clicked() {
				picked := row
				ui.After(func() { w.model.usage.requests.detail = &picked })
			}
		}
	}

	tableHeight := float32(28) + float32(len(rows))*31
	if totalWidth > room {
		tableHeight += 10
	}
	w.card().Children(func() {
		// Always keep the scroll container mounted with explicit height so it never collapses to
		// zero and dragging a column past room never remounts the header or drops pointer capture.
		ui.Part("scroll")
		ui.Scroll().FillWidth().Height(tableHeight).Scrollbars().Children(func() {
			ui.Column().Width(max(totalWidth, room)).Shrink(0).Children(tableContent)
		})
	})
}

// growingColumn is the column of the requests table that takes the room the others leave: the
// prompt when the table shows it, otherwise the status.
func growingColumn(columns []requestColumn) requestColumn {
	if slices.Contains(columns, colPrompt) {
		return colPrompt
	}
	return colStatus
}

// cellSized is a cell of the requests table in column with explicit width: its padding and
// alignment around what content declares. The growing column takes the room that is left unless
// resized or horizontally scrolled.
func (w *window) cellSized(column requestColumn, width float32, grows bool, content func()) {
	spec := columnSpecs[column]
	box := ui.Row().PadX(9).Gap(6).Items(ui.Center).MinWidth(0).FillHeight()
	if grows {
		box = box.Grow(1).Shrink(1).Basis(width)
	} else {
		box = box.Width(width).Shrink(0)
	}
	if spec.end {
		box = box.Justify(ui.End)
	}
	box.Children(content)
}

// requestCell is what a request shows in column.
func (w *window) requestCell(column requestColumn, row agents.CallRow) {
	p := &w.pal
	call := row.Call
	text := func(value string, color gfx.Color) {
		if value == "" {
			value, color = "—", p.faint
		}
		ui.Text(value).FontSize(11.5).Color(color).Ellipsis().Shrink(1).MinWidth(0)
	}
	number := func(v *uint64) {
		if v == nil {
			text("", p.fg)
			return
		}
		text(count(*v), p.fg)
	}
	switch column {
	case colTime:
		text(w.clock(call.StartedAtMs), p.fg2)
	case colAgent:
		w.agentIcon(row.Agent, 13)
		text(w.agentName(row.Agent), p.fg)
	case colPrompt:
		text(row.PromptPreview, p.fg2)
	case colRequested:
		text(call.RequestedModel, p.fg2)
	case colProvider:
		text(call.Provider, p.fg2)
	case colServed:
		text(w.displayModel(call.Model), p.fg)
	case colEffort:
		text(call.Effort, p.fg2)
	case colInput:
		number(call.Tokens.Input)
	case colOutput:
		number(call.Tokens.Output)
	case colCacheWrite:
		if writes, ok := call.Tokens.CacheWrite(); ok {
			text(count(writes), p.fg)
		} else {
			text("", p.fg)
		}
	case colCacheRead:
		number(call.Tokens.CacheRead)
	case colHitRate:
		if row.CacheHitRate != nil {
			text(percent(*row.CacheHitRate), p.fg2)
		} else {
			text("", p.fg)
		}
	case colCost:
		if row.Cost != nil {
			cost := w.money(row.Cost.USD)
			if row.Cost.Approximate {
				cost = "≈" + cost
			}
			text(cost, p.green)
		} else {
			text("", p.fg)
		}
	case colFirstToken:
		if call.FirstTokenMs != nil {
			text(w.duration(*call.FirstTokenMs), p.fg2)
		} else {
			text("", p.fg)
		}
	case colDuration:
		if call.DurationMs != nil {
			text(w.duration(*call.DurationMs), w.durationColor(*call.DurationMs))
		} else {
			text("", p.fg)
		}
	case colSpeed:
		if row.Speed != nil {
			text(w.speed(row.Speed.TokensPerSecond, row.Speed.Kind == "atLeast"), p.fg2)
		} else {
			text("", p.fg)
		}
	case colStatus:
		w.status(row)
	}
}

// durationColor is the color of a request's duration: green while quick, amber when slow, red
// when it took long.
func (w *window) durationColor(ms uint64) gfx.Color {
	switch {
	case ms <= 10_000:
		return w.pal.fast
	case ms <= 30_000:
		return w.pal.amber
	}
	return w.pal.red
}

// status is a request's outcome: a dot and succeeded, cancelled, or failed with its category.
func (w *window) status(row agents.CallRow) {
	p := &w.pal
	color, label, weight := p.green, i18n.Shared(w.lang, "desktop.aiWindow.usage.succeeded"), float32(0)
	switch {
	case row.Failed():
		color, weight = p.red, gfx.WeightSemibold
		label = i18n.Shared(w.lang, "desktop.aiWindow.usage.failed") + " · " + row.Call.ErrorCategory
	case row.Cancelled():
		color, label = p.amber, i18n.Shared(w.lang, "desktop.aiWindow.usage.cancelled")
	}
	ui.Row().Size(6, 6).Radius(3).Background(color).Shrink(0)
	ink := p.fg2
	if row.Failed() {
		ink = p.red
	}
	ui.Text(label).FontSize(11.5).Weight(weight).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
}

// pager moves between the pages of the requests.
func (w *window) pager(r *requestsModel) {
	p := &w.pal
	from := r.offset + 1
	to := r.offset + len(r.list.Calls)
	older := uint64(r.offset+requestsPage) >= r.list.Total || r.offset+requestsPage > maxRequestsOffset
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Spacer()
		ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.pageRange", map[string]string{
			"from": count(uint64(from)), "to": count(uint64(to)), "total": count(r.list.Total),
		})).FontSize(11.5).Color(p.muted)
		offset := r.offset
		ui.Part("newer")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.newer"), icons.ChevronLeft, buttonAction, offset == 0 || r.loading) {
			ui.After(func() { w.model.pageRequests(offset - requestsPage) })
		}
		ui.Part("older")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.older"), icons.ChevronRight, buttonAction, older || r.loading) {
			ui.After(func() { w.model.pageRequests(offset + requestsPage) })
		}
	})
}

// requestDetail is one request in full: every field its session file records and what Core
// derives from them. Escape goes back to the table.
func (w *window) requestDetail(row agents.CallRow) {
	p := &w.pal
	back := func() { w.model.usage.requests.detail = nil }
	if ui.Shortcut(0, "escape") {
		back()
	}
	call := row.Call
	ui.Row().FillWidth().Gap(10).Items(ui.Center).PadTop(4).Children(func() {
		ui.Part("back")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.requests"), icons.ChevronLeft, buttonGhost, false) {
			ui.After(back)
		}
		ui.Text(w.servedModel(row)).FontSize(17).Weight(0.27).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		if row.Failed() {
			w.tag(i18n.Shared(w.lang, "desktop.aiWindow.usage.failed"), tagRed)
		}
		ui.Spacer()
		if call.SessionID != "" {
			session := &sessionFilter{agent: row.Agent, id: call.SessionID}
			ui.Part("session")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.sessionRequests"), icons.ListFilter, buttonAction, false) {
				ui.After(func() { w.model.showRequests(false, session) })
			}
		}
		if w.model.opts.View != nil && callLocatable(row) {
			ui.Part("view")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.viewCall"), icons.MessageSquare, buttonAction, false) {
				ui.After(func() { w.model.viewCall(row) })
			}
		}
	})
	ui.Column().FillWidth().PadSides(14, 18, 14, 18).Gap(6).Background(p.card).Border(1, p.line).Radius(14).Children(func() {
		item := func(key, value string) {
			if value == "" {
				return
			}
			ui.Row().FillWidth().Gap(16).Items(ui.Start).Children(func() {
				ui.Text(key).Width(150).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
				ui.Wrap(value).FontSize(12).Color(p.fg).Grow(1).Shrink(1).MinWidth(0)
			})
		}
		tokens := func(key string, v *uint64) {
			if v != nil {
				item(key, count(*v))
			}
		}
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailTime"), time.UnixMilli(call.StartedAtMs).Format("2006-01-02 15:04:05"))
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnAgent"), w.agentName(row.Agent))
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailSession"), call.SessionID)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailThread"), call.ThreadID)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailDirectory"), w.homePath(row.Cwd))
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnPrompt"), row.PromptPreview)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnRequested"), call.RequestedModel)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnServed"), w.displayModel(call.Model))
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnProvider"), call.Provider)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnEffort"), call.Effort)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailContextWindow"), call.ContextWindow)
		if row.Context != nil {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailContext"), w.contextText(*row.Context))
		}
		tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnUncachedInput"), call.Tokens.Input)
		if call.Tokens.CacheWrite1h != nil && *call.Tokens.CacheWrite1h > 0 {
			tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnCacheWrite5m"), call.Tokens.CacheWrite5m)
			tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnCacheWrite1h"), call.Tokens.CacheWrite1h)
		} else if writes, ok := call.Tokens.CacheWrite(); ok {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnCacheWrite"), count(writes))
		}
		tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.cacheRead"), call.Tokens.CacheRead)
		tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnOutput"), call.Tokens.Output)
		tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.reasoning"), call.Tokens.Reasoning)
		if row.CacheHitRate != nil {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnHitRate"), percent(*row.CacheHitRate))
		}
		if row.Cost != nil {
			cost := w.money(row.Cost.USD)
			if row.Cost.Approximate {
				cost = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.costApproximate", map[string]string{"cost": cost})
			}
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.cost"), cost)
		}
		if call.FirstTokenMs != nil {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnFirstToken"), w.duration(*call.FirstTokenMs))
		}
		if call.DurationMs != nil {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnDuration"), w.duration(*call.DurationMs))
		}
		if row.Speed != nil {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnSpeed"), w.speed(row.Speed.TokensPerSecond, row.Speed.Kind == "atLeast"))
		}
		if call.Compaction {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailCompaction"), i18n.Shared(w.lang, "desktop.aiWindow.usage.detailCompactionYes"))
		}
		if call.ToolUses != nil {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.toolUses"), count(*call.ToolUses))
		}
		if call.Purpose != "" {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.filterPurpose"), call.Purpose)
		}
		status := i18n.Shared(w.lang, "desktop.aiWindow.usage.succeeded")
		switch {
		case row.Failed():
			status = i18n.Shared(w.lang, "desktop.aiWindow.usage.failed") + " · " + call.ErrorCategory
		case row.Cancelled():
			status = i18n.Shared(w.lang, "desktop.aiWindow.usage.cancelled")
		}
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnStatus"), status)
		if call.RequestID != "" {
			ui.Row().FillWidth().Gap(16).Items(ui.Center).Children(func() {
				ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailRequestID")).Width(150).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
				ui.Text(call.RequestID).FontSize(12).Mono().Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
				id := call.RequestID
				ui.Part("copy")
				if w.iconButton(icons.Copy, i18n.Shared(w.lang, "desktop.aiWindow.copy"), false) {
					w.model.copy(id)
				}
			})
		}
	})
}

// usageSessionsTab lists the sessions of the requests the page shows, latest first, with what each
// used, under the filter bar the other tabs have; a click shows the session's requests.
func (w *window) usageSessionsTab() {
	p := &w.pal
	u := &w.model.usage
	s := &u.sessions
	ui.Part("filters")
	w.filterBar()
	if s.err != "" {
		ui.Part("error")
		w.errorBanner(s.err, w.model.loadUsageSessions)
	}
	if !s.answered {
		if s.err == "" {
			w.skeleton(6, 48)
		}
		return
	}
	if len(s.rows) == 0 {
		title, text := i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyTitle"), i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyText")
		var action func()
		if !u.filter.none() || u.focus != nil {
			title, text = i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyFilteredTitle"), i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyFilteredText")
			action = func() {
				ui.Part("clear")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.clearFilters"), gfx.Icon{}, buttonAction, false) {
					ui.After(w.model.clearNarrowing)
				}
			}
		}
		w.empty(title, text, action)
		return
	}
	shown := min(s.shown, len(s.rows))
	w.card().Children(func() {
		for i, row := range s.rows[:shown] {
			if i > 0 {
				w.rule()
			}
			session, known := s.sessions[sessionRef{row.Key.Agent, row.Key.SessionID}]
			title := session.Title
			untitled := title == ""
			if untitled {
				title = i18n.Shared(w.lang, "desktop.aiWindow.usage.noPrompt")
			}
			var sub []string
			if known && session.Cwd != "" {
				sub = append(sub, w.folderName(session.Cwd))
			}
			if known && session.Model != "" {
				sub = append(sub, session.Model)
			}
			sub = append(sub, w.relativeTime(row.LastStartedAt))
			t := sums(row.Tokens)
			ui.KeyInt(i)
			button := ui.ButtonBase(title).FillWidth().Height(52).Shrink(0).PadX(14).Gap(12).Items(ui.Center).
				Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
			button.Children(func() {
				w.agentIcon(row.Key.Agent, 16)
				ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					color := p.fg
					if untitled {
						color = p.faint
					}
					ui.Text(title).FontSize(13).Weight(gfx.WeightMedium).Color(color).Ellipsis()
					ui.Text(strings.Join(sub, " · ")).FontSize(11.5).Color(p.muted).Ellipsis()
				})
				ui.Column().Shrink(0).Gap(2).Items(ui.End).Children(func() {
					ui.Text(compact(w.model.usage.tokens(t))).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg)
					ui.Text(w.callsLine(row.Calls, row.FailedCalls, "")).FontSize(10.5).Color(p.muted)
				})
				if s.priced {
					cost := "—"
					if row.Cost != nil && row.Cost.PricedCalls > 0 {
						cost = w.money(row.Cost.USD)
					}
					ui.Text(cost).Width(64).Shrink(0).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).TextEnd()
				}
			})
			if button.Clicked() {
				filter := &sessionFilter{agent: row.Key.Agent, id: row.Key.SessionID}
				if !untitled {
					filter.title = title
				}
				ui.After(func() { w.model.showRequests(false, filter) })
			}
		}
	})
	if shown < len(s.rows) || len(s.rows) < s.total {
		ui.Row().FillWidth().Justify(ui.Center).Children(func() {
			ui.Part("more")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.showMore"), gfx.Icon{}, buttonAction, s.loading) {
				ui.After(w.model.loadMoreUsageSessions)
			}
		})
	}
}
