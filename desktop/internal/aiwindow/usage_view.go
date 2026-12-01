package aiwindow

import (
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"
)

// chartHeight is the height of the chart of tokens by day, with its scale.
const chartHeight = 170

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
func (w *window) usagePage(c ui.C) {
	u := &w.model.usage
	if u.tab == usageRequests && u.requests.detail != nil {
		w.requestDetail(c, *u.requests.detail)
		return
	}
	w.usageHead(c)
	switch u.tab {
	case usageRequests:
		w.requestsTab(c)
	case usageSessions:
		w.usageSessionsTab(c)
	default:
		w.overviewTab(c)
	}
}

// usageHead is the row of the tabs and the periods.
func (w *window) usageHead(c ui.C) {
	u := &w.model.usage
	ui.Row(c).FillWidth().Height(34).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		tabs := []segment{
			{label: w.usageTabName(usageOverview)},
			{label: w.usageTabName(usageRequests)},
			{label: w.usageTabName(usageSessions)},
		}
		if i, ok := w.segmented(c.Part("tabs"), tabs, int(u.tab)); ok {
			c.After(func() { w.model.showUsageTab(usageTab(i)) })
		}
		ui.Spacer(c)
		periods := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.periodToday")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.period24h")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.period7d")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.period30d")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.periodAll")},
		}
		if i, ok := w.segmented(c.Part("period"), periods, int(u.period)); ok {
			c.After(func() { w.model.setPeriod(usagePeriod(i)) })
		}
	})
}

// overviewTab sums the period: the agents' allowance, the totals, the tokens by day, and what
// each agent and each model used.
func (w *window) overviewTab(c ui.C) {
	o := &w.model.usage.overview
	if o.err != "" {
		w.errorBanner(c.Part("error"), o.err, w.model.loadOverview)
	}
	if !o.answered {
		if o.err == "" {
			w.skeleton(c, 4, 64)
		}
		return
	}
	w.limitCards(c, o.limits)
	if o.calls == 0 {
		w.empty(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyTitle"), i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyText"), nil)
		return
	}
	w.kpiTiles(c, w.totalTiles(o.totals, o.calls, o.failed, o.cost, o.priced))
	if o.daily {
		w.dayChart(c, o)
	}
	grand := o.totals.total()
	agentRows := make([]shareRow, 0, len(o.byAgent))
	for i, summary := range o.byAgent {
		agentRows = append(agentRows, shareRow{
			agent: summary.Key.Agent, name: w.agentName(summary.Key.Agent), color: w.pal.series(i),
			sub: w.callsLine(summary.Calls, summary.FailedCalls, ""), summary: summary,
		})
	}
	w.shareList(c.Part("agents"), i18n.Shared(w.lang, "desktop.aiWindow.usage.agents"), agentRows, grand, o.priced)
	modelRows := make([]shareRow, 0, len(o.byModel))
	for i, summary := range o.byModel {
		name := summary.Key.Model
		speed := ""
		if rank, ok := o.speeds[name]; ok && rank.MedianTokensPerSecond > 0 {
			speed = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.medianSpeed", map[string]string{"speed": w.speed(rank.MedianTokensPerSecond, rank.LowerBound)})
		}
		if name == "" {
			name = i18n.Shared(w.lang, "desktop.aiWindow.usage.noModel")
		}
		modelRows = append(modelRows, shareRow{
			name: name, color: w.pal.series(i), sub: w.callsLine(summary.Calls, summary.FailedCalls, speed), summary: summary,
		})
	}
	w.shareList(c.Part("models"), i18n.Shared(w.lang, "desktop.aiWindow.usage.models"), modelRows, grand, o.priced)
}

// kpi is a tile of totals: what it counts, the number and a line under it.
type kpi struct {
	label, value, sub string
	// alert colors the number red: failures.
	alert bool
}

// totalTiles are the tiles of a set of calls: the tokens, the cache reads, the reasoning, the
// calls and, when any call has a price, the cost.
func (w *window) totalTiles(totals tokenSums, calls, failed uint64, cost float64, priced bool) []kpi {
	hit := i18n.Shared(w.lang, "desktop.aiWindow.usage.noCache")
	if rate, ok := hitRate(totals); ok {
		hit = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.hitRate", map[string]string{"rate": percent(rate)})
	}
	failures := i18n.Shared(w.lang, "desktop.aiWindow.usage.noneFailed")
	if failed > 0 {
		failures = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.failedCount", map[string]string{"count": count(failed)})
	}
	tiles := []kpi{
		{
			label: i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens"), value: compact(totals.total()),
			sub: i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.inOut", map[string]string{"input": compact(totals.prompt()), "output": compact(totals.output)}),
		},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.cacheRead"), value: compact(totals.cacheRead), sub: hit},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.reasoning"), value: compact(totals.reasoning), sub: i18n.Shared(w.lang, "desktop.aiWindow.usage.reasoningNote")},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.calls"), value: count(calls), sub: failures},
	}
	if priced {
		tiles = append(tiles, kpi{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.cost"), value: usd(cost), sub: i18n.Shared(w.lang, "desktop.aiWindow.usage.costNote")})
	}
	return tiles
}

// kpiTiles are tiles side by side in one card, a hairline between them.
func (w *window) kpiTiles(c ui.C, tiles []kpi) {
	p := &w.pal
	ui.Row(c).FillWidth().Background(p.card).Border(1, p.line).Radius(12).Children(func() {
		for i, tile := range tiles {
			if i > 0 {
				ui.Row(c).Width(1).FillHeight().Shrink(0).Background(p.line)
			}
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).PadSides(12, 14, 11, 14).Gap(3).Children(func() {
				ui.Text(c, strings.ToUpper(tile.label)).FontSize(11).Weight(gfx.WeightSemibold).Color(p.muted).Ellipsis()
				color := p.fg
				if tile.alert {
					color = p.red
				}
				ui.Text(c, tile.value).FontSize(20).Weight(gfx.WeightSemibold).Color(color).Ellipsis()
				if tile.sub != "" {
					ui.Text(c, tile.sub).FontSize(11).Color(p.muted).Ellipsis()
				}
			})
		}
	})
}

// limitCardsPerRow is how many allowance cards sit in a row: a card takes half the width of the
// page, also when it is the only one.
const limitCardsPerRow = 2

// limitCards are the agents' latest allowance: for each agent that reports one, how much of
// each window it has used and when the window resets.
func (w *window) limitCards(c ui.C, limits []agents.RateSnapshot) {
	reporting := make([]agents.RateSnapshot, 0, len(limits))
	for _, snapshot := range limits {
		if len(snapshot.Windows) > 0 {
			reporting = append(reporting, snapshot)
		}
	}
	if len(reporting) == 0 {
		return
	}
	now := w.model.now()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		for start := 0; start < len(reporting); start += limitCardsPerRow {
			row := reporting[start:min(start+limitCardsPerRow, len(reporting))]
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				for i, snapshot := range row {
					w.limitCard(c.KeyInt(start+i), snapshot, now)
				}
				// A row of one keeps the half width of a card.
				for i := len(row); i < limitCardsPerRow; i++ {
					ui.Row(c).Grow(1).Basis(0).MinWidth(0)
				}
			})
		}
	})
}

// limitCard is one agent's allowance: its name and plan, and each of its windows.
func (w *window) limitCard(c ui.C, snapshot agents.RateSnapshot, now time.Time) {
	p := &w.pal
	key := snapshot.PluginID + "/" + snapshot.AgentID
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).PadSides(12, 14, 12, 14).Gap(10).Background(p.card).Border(1, p.line).Radius(12).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			w.agentIcon(c, key, 16)
			ui.Text(c, w.agentName(key)).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			if snapshot.Plan != "" {
				w.tag(c, snapshot.Plan, tagAccent)
			}
			ui.Spacer(c)
			if snapshot.AtMs > 0 {
				w.infoButton(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.limitInfo", map[string]string{"time": w.relativeTime(snapshot.AtMs)}))
			}
		})
		for _, window := range snapshot.Windows {
			w.limitWindow(c, window, now)
		}
	})
}

// windowHasReset says an allowance window ended after the agent reported it: what it reported
// is the use of the window before, so its share is not shown as the current one.
func windowHasReset(window agents.RateWindow, now time.Time) bool {
	return window.ResetsAtMs > 0 && window.ResetsAtMs <= now.UnixMilli()
}

// limitWindow is one window of an allowance: its name, the share used as a bar, and the reset.
func (w *window) limitWindow(c ui.C, window agents.RateWindow, now time.Time) {
	p := &w.pal
	reset := windowHasReset(window, now)
	used := min(max(window.UsedPercent, 0), 100)
	tone := p.green
	switch {
	case reset:
		used, tone = 0, p.muted
	case used >= 90:
		tone = p.red
	case used >= 70:
		tone = p.amber
	}
	value := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.used", map[string]string{"percent": percent(used / 100)})
	if reset {
		value = i18n.Shared(w.lang, "desktop.aiWindow.usage.windowReset")
	}
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, w.windowName(window)).FontSize(12).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			ui.Text(c, value).FontSize(12).Weight(gfx.WeightSemibold).Color(tone).Shrink(0)
		})
		w.shareBar(c, used/100, tone, 6)
		switch {
		case reset:
			ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.resetAgo", map[string]string{"time": w.relativeTime(window.ResetsAtMs)})).
				FontSize(11).Color(p.muted).Ellipsis()
		case window.ResetsAtMs > now.UnixMilli():
			left := time.UnixMilli(window.ResetsAtMs).Sub(now)
			ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.resetsIn", map[string]string{"time": w.span(left)})).
				FontSize(11).Color(p.muted).Ellipsis()
		}
	})
}

// windowName is the name of an allowance window: the agent's own, or its length.
func (w *window) windowName(window agents.RateWindow) string {
	if window.Label != "" {
		return window.Label
	}
	minutes := window.WindowMinutes
	switch {
	case minutes == 0:
		return window.ID
	case minutes%(24*60) == 0:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.windowDays", map[string]string{"count": strconv.FormatUint(minutes/(24*60), 10)})
	case minutes%60 == 0:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.windowHours", map[string]string{"count": strconv.FormatUint(minutes/60, 10)})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.windowMinutes", map[string]string{"count": strconv.FormatUint(minutes, 10)})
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
func (w *window) shareBar(c ui.C, share float64, color gfx.Color, height float32) {
	share = min(max(share, 0), 1)
	ui.Row(c).FillWidth().Height(height).Shrink(0).Radius(height / 2).Background(w.pal.pill).Clip().Children(func() {
		if share > 0 {
			ui.Row(c).Grow(float32(share * 1000)).Basis(0).FillHeight().Radius(height / 2).Background(color)
		}
		if share < 1 {
			ui.Row(c).Grow(float32((1 - share) * 1000)).Basis(0).FillHeight()
		}
	})
}

// dayChartData is what the chart of tokens by day draws: the bars laid out for the answer shown,
// the language and the appearance. It is built again only when one of them changes, and keeps the
// chart's own hover state in between.
type dayChartData struct {
	key     dayChartKey
	built   bool
	version uint32
	view    chart.BarChartView
	weekly  bool
	series  []components.ChartSeries
	x       []float32
	// prompt and output are the series' values, one per bar.
	prompt, output []float32
}

// dayChartKey is what the chart's bars depend on.
type dayChartKey struct {
	answer uint32
	lang   i18n.Language
	dark   bool
	// today is the day the last bar is.
	today int
}

// build lays the bars of the answer out: a bar for each day, or week, from the period's first day
// to today, the prompt under the output.
func (d *dayChartData) build(w *window, o *overviewModel) {
	p := &w.pal
	now := w.model.now()
	bars := buckets(o.byDay, o.since, now)
	d.weekly = len(bars) > 0 && bars[0].week
	d.x, d.prompt, d.output = d.x[:0], d.prompt[:0], d.output[:0]
	for _, bar := range bars {
		y, mo, day := bar.start.Date()
		d.x = append(d.x, float32(time.Date(y, mo, day, 0, 0, 0, 0, time.UTC).Unix()/86400))
		d.prompt = append(d.prompt, float32(bar.in))
		d.output = append(d.output, float32(bar.out))
	}
	d.series = append(d.series[:0],
		components.ChartSeries{Key: "prompt", Label: i18n.Shared(w.lang, "desktop.aiWindow.usage.prompt"), Color: p.accent.WithAlpha(0.38)},
		components.ChartSeries{Key: "output", Label: i18n.Shared(w.lang, "desktop.aiWindow.usage.output"), Color: p.accent},
	)
	d.version++
	d.built = true
}

// dayChart is the tokens of each day, or week, of the period as bars with a scale: the output
// stacked over the prompt, the tokens on the left and the dates below, a tooltip for each bar.
func (w *window) dayChart(c ui.C, o *overviewModel) {
	p := &w.pal
	d := &w.days
	now := w.model.now()
	key := dayChartKey{answer: o.version, lang: w.lang, dark: p.dark, today: now.YearDay() + 1000*now.Year()}
	if !d.built || d.key != key {
		d.key = key
		d.build(w, o)
	}
	if len(d.x) == 0 {
		return
	}
	title := i18n.Shared(w.lang, "desktop.aiWindow.usage.byDay")
	if d.weekly {
		title = i18n.Shared(w.lang, "desktop.aiWindow.usage.byWeek")
	}
	d.view.Chart = components.BarChart{
		Series: d.series, X: d.x, Values: [][]float32{d.prompt, d.output},
		Stack: components.ChartStackStacked, Radius: 3,
		XAxis:       components.ChartAxis{Format: appendDate},
		YAxis:       components.ChartAxis{Format: appendCompact},
		Grid:        components.ChartGridHorizontal,
		ValueFormat: appendCount,
		Label:       title, Version: d.version,
	}
	ui.Column(c).FillWidth().PadSides(12, 14, 10, 14).Gap(8).Background(p.card).Border(1, p.line).Radius(12).Children(func() {
		ui.Row(c).FillWidth().Gap(12).Items(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			w.legend(c, p.accent.WithAlpha(0.38), i18n.Shared(w.lang, "desktop.aiWindow.usage.prompt"))
			w.legend(c, p.accent, i18n.Shared(w.lang, "desktop.aiWindow.usage.output"))
		})
		chart.Bar(c, title, &d.view).Height(chartHeight)
	})
}

// appendDate writes the date of a bar, given as days since 1970, as month and day.
func appendDate(dst []byte, days float32) []byte {
	return time.Unix(int64(days)*86400, 0).UTC().AppendFormat(dst, "01-02")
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
func (w *window) legend(c ui.C, color gfx.Color, label string) {
	ui.Row(c).Shrink(0).Gap(5).Items(ui.Center).Children(func() {
		ui.Row(c).Size(8, 8).Radius(2).Background(color)
		ui.Text(c, label).FontSize(11).Color(w.pal.muted)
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

// shareRow is a row of the agents or the models: who, what they used and their share of it.
type shareRow struct {
	// agent is the agent's key, whose icon leads the row; a model's row has none and leads with
	// its color.
	agent   string
	name    string
	sub     string
	color   gfx.Color
	summary agents.Summary
}

// shareList is a titled card of rows, each with its share of grand as a bar.
func (w *window) shareList(c ui.C, title string, rows []shareRow, grand uint64, priced bool) {
	p := &w.pal
	if len(rows) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		w.sectionHead(c, title, "", nil)
		w.card(c).Children(func() {
			for i, row := range rows {
				if i > 0 {
					w.rule(c)
				}
				t := sums(row.summary.Tokens)
				ui.Row(c).FillWidth().Height(54).PadX(14).Gap(12).Items(ui.Center).Children(func() {
					if row.agent != "" {
						w.agentIcon(c, row.agent, 18)
					} else {
						ui.Row(c).Size(18, 18).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
							ui.Row(c).Size(8, 8).Radius(4).Background(row.color)
						})
					}
					ui.Column(c).Width(180).Shrink(0).Gap(2).Children(func() {
						ui.Text(c, row.name).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis()
						ui.Text(c, row.sub).FontSize(11).Color(p.muted).Ellipsis()
					})
					ui.Column(c).Grow(1).Shrink(1).MinWidth(40).Children(func() {
						share := 0.0
						if grand > 0 {
							share = float64(t.total()) / float64(grand)
						}
						w.shareBar(c, share, row.color, 4)
					})
					ui.Column(c).Width(260).Shrink(0).Gap(2).Items(ui.End).Children(func() {
						ui.Text(c, compact(t.total())).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg)
						ui.Text(c, w.tokensLine(t)).FontSize(10.5).Color(p.muted).Ellipsis().TextEnd()
					})
					if priced {
						cost := "—"
						if row.summary.Cost != nil && row.summary.Cost.PricedCalls > 0 {
							cost = usd(row.summary.Cost.USD)
						}
						ui.Text(c, cost).Width(64).Shrink(0).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).TextEnd()
					}
				})
			}
		})
	})
}

// tokensBreakdown says what a sum of tokens is made of: the prompt, the output and the cache reads.
func (w *window) tokensBreakdown(t tokenSums) string {
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.tokensLine", map[string]string{
		"input": compact(t.prompt()), "output": compact(t.output), "cached": compact(t.cacheRead),
	})
}

// tokensLine is tokensBreakdown and, when anything was sent, the cache hit rate.
func (w *window) tokensLine(t tokenSums) string {
	line := w.tokensBreakdown(t)
	if rate, ok := hitRate(t); ok {
		line += " · " + i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.hitRateInline", map[string]string{"rate": percent(rate)})
	}
	return line
}

// servedModel is the model that answered a request, the one asked for when none answered, or a
// placeholder.
func (w *window) servedModel(row agents.CallRow) string {
	switch {
	case row.Call.Model != "":
		return row.Call.Model
	case row.Call.RequestedModel != "":
		return row.Call.RequestedModel
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.noModel")
}

// requestsTab lists the period's requests: the filters, the totals of the same filters, a page
// of the table and the pager.
func (w *window) requestsTab(c ui.C) {
	r := &w.model.usage.requests
	ui.Row(c).FillWidth().Height(30).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		filters := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.filterAll")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.filterFailed")},
		}
		chosen := 0
		if r.failedOnly {
			chosen = 1
		}
		if i, ok := w.segmented(c.Part("filter"), filters, chosen); ok {
			session := r.session
			c.After(func() { w.model.showRequests(i == 1, session) })
		}
		if r.session != nil {
			w.sessionChip(c.Part("session"), *r.session)
		}
	})
	if r.err != "" {
		w.errorBanner(c.Part("error"), r.err, w.model.loadRequests)
	}
	if !r.answered {
		if r.err == "" {
			w.skeleton(c, 8, 30)
		}
		return
	}
	w.requestTotals(c, r)
	if len(r.list.Calls) == 0 {
		title := i18n.Shared(w.lang, "desktop.aiWindow.usage.noRequests")
		if r.failedOnly {
			title = i18n.Shared(w.lang, "desktop.aiWindow.usage.noFailedRequests")
		}
		w.empty(c, title, "", nil)
		return
	}
	w.requestsTable(c, r.list.Calls)
	if r.list.Total > requestsPage {
		w.pager(c.Part("pager"), r)
	}
}

// sessionChip is the filter to one session, with a button that drops it.
func (w *window) sessionChip(c ui.C, session sessionFilter) {
	p := &w.pal
	name := session.title
	if name == "" {
		name = shortID(session.id)
	}
	ui.Row(c).Height(26).Shrink(1).MinWidth(0).MaxWidth(360).PadSides(0, 0, 0, 10).Gap(4).Radius(7).Background(p.accentSoft).Items(ui.Center).Children(func() {
		ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.sessionFilter", map[string]string{"name": name})).
			FontSize(12).Color(p.accent).Ellipsis().Shrink(1).MinWidth(0)
		failedOnly := w.model.usage.requests.failedOnly
		if w.iconButton(c.Part("clear"), icons.X, i18n.Shared(w.lang, "desktop.aiWindow.usage.clearSession"), false) {
			c.After(func() { w.model.showRequests(failedOnly, nil) })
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

// requestTotals is the strip of totals over the table, for the filters the table shows.
func (w *window) requestTotals(c ui.C, r *requestsModel) {
	p := &w.pal
	hit := "—"
	if rate, ok := hitRate(r.totals); ok {
		hit = percent(rate)
	}
	cells := []kpi{
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.requests"), value: count(r.calls)},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.filterFailed"), value: count(r.failed), alert: r.failed > 0},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens"), value: compact(r.totals.total())},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.columnHitRate"), value: hit},
	}
	if r.priced {
		cells = append(cells, kpi{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.cost"), value: usd(r.cost)})
	}
	w.card(c).Children(func() {
		ui.Row(c).FillWidth().PadSides(10, 4, 10, 4).Children(func() {
			for _, cell := range cells {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).PadX(14).Gap(2).Children(func() {
					ui.Text(c, cell.label).FontSize(11).Color(p.muted).Ellipsis()
					color := p.fg
					if cell.alert {
						color = p.red
					}
					ui.Text(c, cell.value).FontSize(22).Weight(gfx.WeightSemibold).Color(color).Ellipsis()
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
	colRequested
	colProvider
	colServed
	colEffort
	colInput
	colOutput
	colCacheWrite
	colCacheRead
	colHitRate
	colCost
	colFirstToken
	colDuration
	colSpeed
	colStatus
)

// columnSpec is how a column lays out: its width, whether its cells align to the end, and the
// order it goes in when the window is too narrow for every column, 0 never going.
type columnSpec struct {
	width float32
	end   bool
	drop  int
}

var columnSpecs = [...]columnSpec{
	colTime:       {width: 106},
	colAgent:      {width: 118},
	colRequested:  {width: 128, drop: 3},
	colProvider:   {width: 88, drop: 4},
	colServed:     {width: 136},
	colEffort:     {width: 64, drop: 3},
	colInput:      {width: 64, end: true},
	colOutput:     {width: 64, end: true},
	colCacheWrite: {width: 90, end: true, drop: 2},
	colCacheRead:  {width: 90, end: true, drop: 2},
	colHitRate:    {width: 74, end: true, drop: 3},
	colCost:       {width: 66, end: true, drop: 1},
	colFirstToken: {width: 90, end: true, drop: 4},
	colDuration:   {width: 80, end: true},
	colSpeed:      {width: 78, end: true, drop: 1},
	colStatus:     {width: 104},
}

// requestColumns are the columns the table shows: those any request of the page has a value in,
// less the least needed ones when the window is too narrow for them.
func (w *window) requestColumns(c ui.C, rows []agents.CallRow) []requestColumn {
	has := map[requestColumn]bool{}
	for _, row := range rows {
		call := row.Call
		has[colRequested] = has[colRequested] || call.RequestedModel != ""
		has[colProvider] = has[colProvider] || call.Provider != ""
		has[colEffort] = has[colEffort] || call.Effort != ""
		_, writes := call.Tokens.CacheWrite()
		has[colCacheWrite] = has[colCacheWrite] || writes
		has[colCacheRead] = has[colCacheRead] || call.Tokens.CacheRead != nil
		has[colHitRate] = has[colHitRate] || row.CacheHitRate != nil
		has[colCost] = has[colCost] || row.Cost != nil
		has[colFirstToken] = has[colFirstToken] || call.FirstTokenMs != nil
		has[colSpeed] = has[colSpeed] || row.Speed != nil
	}
	optional := map[requestColumn]bool{
		colRequested: true, colProvider: true, colEffort: true, colCacheWrite: true, colCacheRead: true,
		colHitRate: true, colCost: true, colFirstToken: true, colSpeed: true,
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
	room := min(c.Bounds().Width-sidebarWidth-46, contentMaxWidth) - 2
	for drop := 4; drop > 0 && width > room; drop-- {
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
	case colRequested:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnRequested")
	case colProvider:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnProvider")
	case colServed:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnServed")
	case colEffort:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnEffort")
	case colInput:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.columnInput")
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
func (w *window) requestsTable(c ui.C, rows []agents.CallRow) {
	p := &w.pal
	columns := w.requestColumns(c, rows)
	w.card(c).Children(func() {
		ui.Row(c).FillWidth().Shrink(0).PadSides(7, 0, 6, 0).Items(ui.Center).Children(func() {
			for _, column := range columns {
				w.cell(c, column, func() {
					ui.Text(c, strings.ToUpper(w.columnName(column))).FontSize(10.5).Weight(gfx.WeightSemibold).Color(p.muted).
						Ellipsis().Shrink(1).MinWidth(0)
				})
			}
		})
		for i, row := range rows {
			w.rule(c)
			label := w.servedModel(row) + " " + w.clock(row.Call.StartedAtMs)
			button := ui.ButtonBase(c.KeyInt(i), label).FillWidth().Height(30).Shrink(0).Items(ui.Center).
				Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
			button.Children(func() {
				for _, column := range columns {
					w.cell(c, column, func() { w.requestCell(c, column, row) })
				}
			})
			if button.Clicked() {
				picked := row
				c.After(func() { w.model.usage.requests.detail = &picked })
			}
		}
	})
}

// cell is a cell of the requests table in column: its width, padding and alignment around what
// content declares. The status column takes the room that is left.
func (w *window) cell(c ui.C, column requestColumn, content func()) {
	spec := columnSpecs[column]
	box := ui.Row(c).PadX(9).Gap(6).Items(ui.Center).MinWidth(0)
	if column == colStatus {
		box = box.Grow(1).Shrink(1).Basis(spec.width)
	} else {
		box = box.Width(spec.width).Shrink(0)
	}
	if spec.end {
		box = box.Justify(ui.End)
	}
	box.Children(content)
}

// requestCell is what a request shows in column.
func (w *window) requestCell(c ui.C, column requestColumn, row agents.CallRow) {
	p := &w.pal
	call := row.Call
	text := func(value string, color gfx.Color) {
		if value == "" {
			value, color = "—", p.faint
		}
		ui.Text(c, value).FontSize(11.5).Color(color).Ellipsis().Shrink(1).MinWidth(0)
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
		w.agentIcon(c, row.Agent, 13)
		text(w.agentName(row.Agent), p.fg)
	case colRequested:
		text(call.RequestedModel, p.fg2)
	case colProvider:
		text(call.Provider, p.fg2)
	case colServed:
		text(call.Model, p.fg)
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
			cost := usd(row.Cost.USD)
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
		w.status(c, row)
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

// status is a request's outcome: a dot and succeeded, or failed with its category.
func (w *window) status(c ui.C, row agents.CallRow) {
	p := &w.pal
	color, label, weight := p.green, i18n.Shared(w.lang, "desktop.aiWindow.usage.succeeded"), float32(0)
	if row.Failed() {
		color, weight = p.red, gfx.WeightSemibold
		label = i18n.Shared(w.lang, "desktop.aiWindow.usage.failed") + " · " + row.Call.ErrorCategory
	}
	ui.Row(c).Size(6, 6).Radius(3).Background(color).Shrink(0)
	ink := p.fg2
	if row.Failed() {
		ink = p.red
	}
	ui.Text(c, label).FontSize(11.5).Weight(weight).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
}

// pager moves between the pages of the requests.
func (w *window) pager(c ui.C, r *requestsModel) {
	p := &w.pal
	from := r.offset + 1
	to := r.offset + len(r.list.Calls)
	older := uint64(r.offset+requestsPage) >= r.list.Total || r.offset+requestsPage > maxRequestsOffset
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Spacer(c)
		ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.pageRange", map[string]string{
			"from": count(uint64(from)), "to": count(uint64(to)), "total": count(r.list.Total),
		})).FontSize(11.5).Color(p.muted)
		offset := r.offset
		if w.textButton(c.Part("newer"), i18n.Shared(w.lang, "desktop.aiWindow.usage.newer"), icons.ChevronLeft, buttonAction, offset == 0 || r.loading) {
			c.After(func() { w.model.pageRequests(offset - requestsPage) })
		}
		if w.textButton(c.Part("older"), i18n.Shared(w.lang, "desktop.aiWindow.usage.older"), icons.ChevronRight, buttonAction, older || r.loading) {
			c.After(func() { w.model.pageRequests(offset + requestsPage) })
		}
	})
}

// requestDetail is one request in full: every field its session file records and what Core
// derives from them. Escape goes back to the table.
func (w *window) requestDetail(c ui.C, row agents.CallRow) {
	p := &w.pal
	back := func() { w.model.usage.requests.detail = nil }
	if ui.Shortcut(c, 0, "escape") {
		back()
	}
	call := row.Call
	ui.Row(c).FillWidth().Gap(10).Items(ui.Center).PadTop(4).Children(func() {
		if w.textButton(c.Part("back"), i18n.Shared(w.lang, "desktop.aiWindow.usage.requests"), icons.ChevronLeft, buttonGhost, false) {
			c.After(back)
		}
		ui.Text(c, w.servedModel(row)).FontSize(17).Weight(0.27).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		if row.Failed() {
			w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.failed"), tagRed)
		}
		ui.Spacer(c)
		if call.SessionID != "" {
			session := &sessionFilter{agent: row.Agent, id: call.SessionID}
			if w.textButton(c.Part("session"), i18n.Shared(w.lang, "desktop.aiWindow.usage.sessionRequests"), icons.ListFilter, buttonAction, false) {
				c.After(func() { w.model.showRequests(false, session) })
			}
		}
	})
	ui.Column(c).FillWidth().PadSides(14, 18, 14, 18).Gap(6).Background(p.card).Border(1, p.line).Radius(14).Children(func() {
		item := func(key, value string) {
			if value == "" {
				return
			}
			ui.Row(c).FillWidth().Gap(16).Items(ui.Start).Children(func() {
				ui.Text(c, key).Width(150).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
				ui.Wrap(c, value).FontSize(12).Color(p.fg).Grow(1).Shrink(1).MinWidth(0)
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
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnRequested"), call.RequestedModel)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnServed"), call.Model)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnProvider"), call.Provider)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnEffort"), call.Effort)
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.detailContextWindow"), call.ContextWindow)
		tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnInput"), call.Tokens.Input)
		tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnOutput"), call.Tokens.Output)
		if writes, ok := call.Tokens.CacheWrite(); ok {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnCacheWrite"), count(writes))
		}
		tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.cacheRead"), call.Tokens.CacheRead)
		tokens(i18n.Shared(w.lang, "desktop.aiWindow.usage.reasoning"), call.Tokens.Reasoning)
		if row.CacheHitRate != nil {
			item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnHitRate"), percent(*row.CacheHitRate))
		}
		if row.Cost != nil {
			cost := usd(row.Cost.USD)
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
		status := i18n.Shared(w.lang, "desktop.aiWindow.usage.succeeded")
		if row.Failed() {
			status = i18n.Shared(w.lang, "desktop.aiWindow.usage.failed") + " · " + call.ErrorCategory
		}
		item(i18n.Shared(w.lang, "desktop.aiWindow.usage.columnStatus"), status)
		if call.RequestID != "" {
			ui.Row(c).FillWidth().Gap(16).Items(ui.Center).Children(func() {
				ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.detailRequestID")).Width(150).Shrink(0).FontSize(12).Color(p.muted).Ellipsis()
				ui.Text(c, call.RequestID).FontSize(12).Mono().Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
				id := call.RequestID
				if w.iconButton(c.Part("copy"), icons.Copy, i18n.Shared(w.lang, "desktop.aiWindow.copy"), false) {
					w.model.copy(id)
				}
			})
		}
	})
}

// usageSessionsTab lists the period's sessions, latest first, with what each used; a click
// shows the session's requests.
func (w *window) usageSessionsTab(c ui.C) {
	p := &w.pal
	s := &w.model.usage.sessions
	if s.err != "" {
		w.errorBanner(c.Part("error"), s.err, w.model.loadUsageSessions)
	}
	if !s.answered {
		if s.err == "" {
			w.skeleton(c, 6, 48)
		}
		return
	}
	if len(s.rows) == 0 {
		w.empty(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyTitle"), i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyText"), nil)
		return
	}
	shown := min(s.shown, len(s.rows))
	w.card(c).Children(func() {
		for i, row := range s.rows[:shown] {
			if i > 0 {
				w.rule(c)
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
			button := ui.ButtonBase(c.KeyInt(i), title).FillWidth().Height(52).Shrink(0).PadX(14).Gap(12).Items(ui.Center).
				Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
			button.Children(func() {
				w.agentIcon(c, row.Key.Agent, 16)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					color := p.fg
					if untitled {
						color = p.faint
					}
					ui.Text(c, title).FontSize(13).Weight(gfx.WeightMedium).Color(color).Ellipsis()
					ui.Text(c, strings.Join(sub, " · ")).FontSize(11.5).Color(p.muted).Ellipsis()
				})
				ui.Column(c).Shrink(0).Gap(2).Items(ui.End).Children(func() {
					ui.Text(c, compact(t.total())).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg)
					ui.Text(c, w.callsLine(row.Calls, row.FailedCalls, "")).FontSize(10.5).Color(p.muted)
				})
				if s.priced {
					cost := "—"
					if row.Cost != nil && row.Cost.PricedCalls > 0 {
						cost = usd(row.Cost.USD)
					}
					ui.Text(c, cost).Width(64).Shrink(0).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).TextEnd()
				}
			})
			if button.Clicked() {
				filter := &sessionFilter{agent: row.Key.Agent, id: row.Key.SessionID}
				if !untitled {
					filter.title = title
				}
				c.After(func() { w.model.showRequests(false, filter) })
			}
		}
	})
	if shown < len(s.rows) {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			if w.textButton(c.Part("more"), i18n.Shared(w.lang, "desktop.aiWindow.showMore"), gfx.Icon{}, buttonAction, false) {
				c.After(func() { s.shown += usageSessionsShown })
			}
		})
	}
}
