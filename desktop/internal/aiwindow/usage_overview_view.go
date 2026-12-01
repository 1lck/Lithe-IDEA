package aiwindow

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"
)

const (
	// chartHeight is the height of the chart of the Overview, with its scale.
	chartHeight = 190
	// breakdownWideWidth is the width of the page from which the list of groups stands beside the
	// chart; under it the list is under the chart.
	breakdownWideWidth = 860
	// breakdownListWidth is the width of the list beside the chart.
	breakdownListWidth = 330
	// denseDots is the most points of a line that are marked with a dot.
	denseDots = 40
)

// overviewView is what the Overview keeps between two paints: the chart's series laid out for the
// answer shown, the metric, the language and the appearance, with the charts' own hover state, and
// whether the list shows every group.
type overviewView struct {
	key   chartKey
	built bool
	// version identifies the laid-out series, so the charts draw their labels afresh.
	version uint32
	bar     chart.BarChartView
	area    chart.AreaChartView
	series  []components.ChartSeries
	x       []float32
	values  [][]float32
	// The formats of the scale, the dates and the tooltip's values.
	xFormat, yFormat, valueFormat func(dst []byte, v float32) []byte
	// expanded says the list shows every group, not the first few with the rest folded into one.
	expanded bool
}

// chartKey is what the chart's series depend on. line is in it because the top of the scale, which
// the cost's decimals follow, is the tallest stack for bars and the highest point for lines.
type chartKey struct {
	answer uint32
	lang   i18n.Language
	dark   bool
	metric usageMetric
	line   bool
}

// overviewTab sums the period: the agents' allowance, the cards of totals, the chart of how the
// metric moved and the list of the groups it divides into, under the filters.
func (w *window) overviewTab(c ui.C) {
	u := &w.model.usage
	o := &u.overview
	w.filterBar(c.Part("filters"))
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
		title, text := i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyTitle"), i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyText")
		var action func()
		if !u.filter.none() {
			title, text = i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyFilteredTitle"), i18n.Shared(w.lang, "desktop.aiWindow.usage.emptyFilteredText")
			action = func() {
				if w.textButton(c.Part("clear"), i18n.Shared(w.lang, "desktop.aiWindow.usage.clearFilters"), gfx.Icon{}, buttonAction, false) {
					c.After(w.model.clearFilters)
				}
			}
		}
		w.empty(c, title, text, action)
		return
	}
	w.statCards(c.Part("cards"), o)
	ui.Container(c.Part("breakdown")).FillWidth().Children(func() {
		if c.AtLeast(ui.Width(breakdownWideWidth)) {
			ui.Row(c).FillWidth().Gap(10).Items(ui.Start).Children(func() {
				w.trendCard(c.Part("trend"), o, true)
				w.breakdownCard(c.Part("list"), o, true)
			})
			return
		}
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			w.trendCard(c.Part("trend"), o, false)
			w.breakdownCard(c.Part("list"), o, false)
		})
	})
}

// kpi is a tile of totals: what it counts, the number and a line under it.
type kpi struct {
	label, value, sub string
	// alert colors the number red: failures.
	alert bool
}

// statCard is one card of the row of totals: what it counts, the number, an optional bar of a
// share, and a line under it. subAlert reddens that line.
type statCard struct {
	label, value, sub string
	bar               float64
	hasBar            bool
	subAlert          bool
}

// samples says how many requests a speed or first-token figure was measured over; one request
// reads in the singular.
func (w *window) samples(n uint64) string {
	if n == 1 {
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.cardSamplesOne")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardSamples", map[string]string{"count": count(n)})
}

// cacheCard is the card of how much of the prompt the cache served. The rate is Core's: it is over
// the requests that report their cache counts. Dividing the sums of the whole period would count
// the prompts of the requests that report none as misses.
func (w *window) cacheCard(o *overviewModel) statCard {
	card := statCard{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.cardCacheHit"), value: "—",
		sub: i18n.Shared(w.lang, "desktop.aiWindow.usage.noCache"),
	}
	if rate := o.total.CacheHitRate; rate != nil {
		card.value, card.bar, card.hasBar = percent(*rate), *rate, true
		card.sub = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardCacheRead", map[string]string{"count": compact(o.totals.cacheRead)})
	}
	return card
}

// statCards are the cards over the chart: the tokens, how much of the prompt the cache served,
// the requests and how many of them succeeded, and the speed and the first-token time of the ones
// that report them.
func (w *window) statCards(c ui.C, o *overviewModel) {
	p := &w.pal
	total := o.total
	cards := make([]statCard, 0, 5)
	cards = append(cards, statCard{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens"), value: compact(o.totals.total()),
		sub: i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.inOut", map[string]string{"input": compact(o.totals.prompt()), "output": compact(o.totals.output)}),
	})
	cards = append(cards, w.cacheCard(o))
	succeeded := o.calls - min(o.failed, o.calls)
	success := "—"
	if o.calls > 0 {
		success = percent(float64(succeeded) / float64(o.calls))
	}
	cards = append(cards, statCard{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.requests"), value: count(o.calls),
		sub:      i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardRequestsSub", map[string]string{"failed": count(o.failed), "rate": success}),
		subAlert: o.failed > 0,
	})
	speed := statCard{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.metricSpeed"), value: "—",
		sub: i18n.Shared(w.lang, "desktop.aiWindow.usage.cardNoData"),
	}
	if s := total.Speed; s != nil && s.Calls > 0 {
		speed.value = w.speed(s.MedianTokensPerSecond, s.LowerBound)
		speed.sub = w.samples(s.Calls)
	}
	cards = append(cards, speed)
	first := statCard{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.metricFirstToken"), value: "—",
		sub: i18n.Shared(w.lang, "desktop.aiWindow.usage.cardNoData"),
	}
	if f := total.FirstToken; f != nil && f.Calls > 0 {
		first.value = w.duration(uint64(max(f.AverageMs, 0)))
		first.sub = w.samples(f.Calls)
	}
	cards = append(cards, first)
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		for i, card := range cards {
			ui.Column(c.KeyInt(i)).Grow(1).Basis(0).MinWidth(0).PadSides(11, 13, 11, 13).Gap(3).
				Background(p.card).Border(1, p.line).Radius(12).Children(func() {
				ui.Text(c, strings.ToUpper(card.label)).FontSize(11).Weight(gfx.WeightSemibold).Color(p.muted).Ellipsis()
				ui.Text(c, card.value).FontSize(20).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis()
				if card.hasBar {
					w.shareBar(c.Part("bar"), card.bar, p.green, 4)
				}
				sub := p.muted
				if card.subAlert {
					sub = p.red
				}
				ui.Text(c, card.sub).FontSize(11).Color(sub).Ellipsis()
			})
		}
	})
}

// metricName is the name of a metric of the chart.
func (w *window) metricName(metric usageMetric) string {
	switch metric {
	case metricCost:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.cost")
	case metricRequests:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.requests")
	case metricSpeed:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.metricSpeed")
	case metricFirstToken:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.metricFirstToken")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens")
}

// splitName is the name of a dimension the usage is divided by.
func (w *window) splitName(split usageSplit) string {
	switch split {
	case splitModelProvider:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.splitModelProvider")
	case splitProvider:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.filterProvider")
	case splitAgent:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.filterAgent")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.filterModel")
}

// groupName is the name of a group of the chart and the list: the model, the provider, both, or
// the agent, by what the usage is divided by.
func (w *window) groupName(key agents.GroupKey, split usageSplit) string {
	model := key.Model
	if model == "" {
		model = i18n.Shared(w.lang, "desktop.aiWindow.usage.noModel")
	}
	provider := key.Provider
	if provider == "" {
		provider = i18n.Shared(w.lang, "desktop.aiWindow.usage.noProvider")
	}
	switch split {
	case splitAgent:
		return w.agentName(key.Agent)
	case splitProvider:
		return provider
	case splitModelProvider:
		if key.Provider == "" {
			return model
		}
		return model + " · " + provider
	}
	return model
}

// groupColor is the color of the i-th group of the chart and the list: one of the palette's, and
// the last of them for every group past maxGroupColors, where the others are folded together.
func (w *window) groupColor(i int) gfx.Color {
	if i < maxGroupColors {
		return w.pal.series(i)
	}
	return w.pal.chart[len(w.pal.chart)-1]
}

// plotted is what a group of a bar counts for the metric. A bar of a metric that adds up counts
// nothing as zero; for one that does not, nothing is a gap, which is NaN.
func plotted(metric usageMetric, s agents.Summary) float32 {
	value, ok := metric.value(s)
	if !ok {
		if metric.additive() {
			return 0
		}
		return float32(math.NaN())
	}
	return float32(value)
}

// granularityName says what a bar of the chart is: an hour, a day or a week.
func (w *window) granularityName(o *overviewModel) string {
	switch {
	case o.hourly:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.granularityHour")
	case len(o.slots) > 0 && o.slots[0].week:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.granularityWeek")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.granularityDay")
}

// build lays the chart's series out for the answer and the metric: the first groups each as a
// series of their own and the rest folded into one, a value for every bar.
func (v *overviewView) build(w *window, o *overviewModel, metric usageMetric, line bool) {
	top := o.groups[:min(len(o.groups), maxGroupColors)]
	rest := o.groups[len(top):]
	n := len(top)
	if len(rest) > 0 {
		n++
	}
	v.series, v.x = v.series[:0], v.x[:0]
	for len(v.values) < n {
		v.values = append(v.values, nil)
	}
	v.values = v.values[:n]
	for i := range v.values {
		v.values[i] = v.values[i][:0]
	}
	for i, group := range top {
		v.series = append(v.series, components.ChartSeries{
			Key: "g" + strconv.Itoa(i), Label: w.groupName(group.key, o.split), Color: w.groupColor(i),
		})
	}
	if len(rest) > 0 {
		v.series = append(v.series, components.ChartSeries{
			Key: "other", Label: i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.otherGroups", map[string]string{"count": strconv.Itoa(len(rest))}),
			Color: w.groupColor(maxGroupColors),
		})
	}
	for _, s := range o.slots {
		v.x = append(v.x, s.x)
		for i, group := range top {
			v.values[i] = append(v.values[i], plotted(metric, s.groups[group.id]))
		}
		if len(rest) > 0 {
			var merged agents.Summary
			for _, group := range rest {
				if row, ok := s.groups[group.id]; ok {
					addSummary(&merged, row)
				}
			}
			v.values[len(top)] = append(v.values[len(top)], plotted(metric, merged))
		}
	}
	v.setFormats(w, o, metric, scaleTop(v.values, metric.additive() && !line))
	v.version++
	v.built = true
}

// scaleTop is the largest value the chart's scale has to reach: the tallest stack when the series
// stack, and the highest point otherwise. A gap (NaN) counts for nothing.
func scaleTop(values [][]float32, stacked bool) float64 {
	var top float64
	if len(values) == 0 {
		return 0
	}
	for slot := range values[0] {
		var sum float64
		for _, series := range values {
			if slot >= len(series) || math.IsNaN(float64(series[slot])) {
				continue
			}
			if stacked {
				sum += float64(series[slot])
			} else {
				top = max(top, float64(series[slot]))
			}
		}
		top = max(top, sum)
	}
	return top
}

// costDecimals is how many decimals every tick of a cost scale reaching top is written with, so
// they all have as many. The scale ticks at 1, 2 or 5 of a power of ten and no finer than a tenth
// of its reach: from 20 dollars on that is whole dollars, and under it the cents, with one more
// decimal for each power of ten the finest tick can fall below a cent.
func costDecimals(top float64) int {
	if top >= 20 {
		return 0
	}
	if top <= 0 {
		return 2
	}
	return min(max(2, -int(math.Floor(math.Log10(top/10)))), 6)
}

// setFormats chooses how the scale, the dates and the tooltip's values are written. top is the
// largest value the scale reaches.
func (v *overviewView) setFormats(w *window, o *overviewModel, metric usageMetric, top float64) {
	whole := func(dst []byte, x float32) []byte { return append(dst, count(uint64(max(x, 0)))...) }
	short := func(dst []byte, x float32) []byte { return append(dst, compact(uint64(max(x, 0)))...) }
	switch metric {
	case metricCost:
		decimals := costDecimals(top)
		v.yFormat = func(dst []byte, x float32) []byte {
			return strconv.AppendFloat(append(dst, '$'), float64(max(x, 0)), 'f', decimals, 32)
		}
		v.valueFormat = func(dst []byte, x float32) []byte { return append(dst, usd(float64(max(x, 0)))...) }
	case metricRequests:
		v.yFormat, v.valueFormat = short, whole
	case metricSpeed:
		v.yFormat = func(dst []byte, x float32) []byte { return append(dst, figures(float64(max(x, 0)))...) }
		v.valueFormat = func(dst []byte, x float32) []byte { return append(dst, w.speed(float64(max(x, 0)), false)...) }
	case metricFirstToken:
		duration := func(dst []byte, x float32) []byte { return append(dst, w.duration(uint64(max(x, 0)))...) }
		v.yFormat, v.valueFormat = duration, duration
	default:
		v.yFormat, v.valueFormat = short, whole
	}
	switch {
	case o.hourly && len(o.slots) > 24:
		v.xFormat = func(dst []byte, hours float32) []byte {
			return time.Unix(int64(hours)*3600, 0).UTC().AppendFormat(dst, "01-02 15:04")
		}
	case o.hourly:
		v.xFormat = func(dst []byte, hours float32) []byte {
			return time.Unix(int64(hours)*3600, 0).UTC().AppendFormat(dst, "15:04")
		}
	default:
		v.xFormat = appendDate
	}
}

// appendDate writes the date of a bar, given as days since 1970, as month and day.
func appendDate(dst []byte, days float32) []byte {
	return time.Unix(int64(days)*86400, 0).UTC().AppendFormat(dst, "01-02")
}

// trendCard is the chart of the metric over the period: the metric, bars or lines and the
// dimension it is divided by chosen above it, a bar for each hour, day or week, a color for each
// group.
func (w *window) trendCard(c ui.C, o *overviewModel, wide bool) {
	p := &w.pal
	u := &w.model.usage
	v := &w.overview
	key := chartKey{answer: o.version, lang: w.lang, dark: p.dark, metric: u.metric, line: u.line}
	if !v.built || v.key != key {
		v.key = key
		v.build(w, o, u.metric, u.line)
	}
	card := ui.Column(c).PadSides(12, 14, 12, 14).Gap(10).Background(p.card).Border(1, p.line).Radius(12)
	if wide {
		card = card.Grow(1).Basis(0).MinWidth(0)
	} else {
		card = card.FillWidth()
	}
	card.Children(func() {
		ui.Row(c.Part("metrics")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			metrics := []segment{
				{label: w.metricName(metricTokens)},
				{label: w.metricName(metricCost)},
				{label: w.metricName(metricRequests)},
				{label: w.metricName(metricSpeed)},
				{label: w.metricName(metricFirstToken)},
			}
			if i, ok := w.segmented(c.Part("metric"), metrics, int(u.metric)); ok {
				c.After(func() { u.metric = usageMetric(i) })
			}
			ui.Spacer(c)
			ui.Text(c, w.granularityName(o)).FontSize(11.5).Color(p.muted).Shrink(0)
			shapes := []segment{
				{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.shapeBar")},
				{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.shapeLine")},
			}
			chosen := 0
			if u.line {
				chosen = 1
			}
			if i, ok := w.segmented(c.Part("shape"), shapes, chosen); ok {
				c.After(func() { u.line = i == 1 })
			}
		})
		ui.Row(c.Part("splits")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.splitBy")).FontSize(11.5).Color(p.muted).Shrink(0)
			splits := []segment{
				{label: w.splitName(splitModel)},
				{label: w.splitName(splitModelProvider)},
				{label: w.splitName(splitProvider)},
				{label: w.splitName(splitAgent)},
			}
			if i, ok := w.segmented(c.Part("split"), splits, int(o.split)); ok {
				c.After(func() { w.model.setSplit(usageSplit(i)) })
			}
		})
		w.plot(c, o, u.metric, u.line)
	})
}

// plot draws the chart: stacked bars when the metric adds up and bars side by side when it does
// not, or a line for each group.
func (w *window) plot(c ui.C, o *overviewModel, metric usageMetric, line bool) {
	v := &w.overview
	if len(v.x) == 0 {
		return
	}
	// The name tells the chart from the metric's own tab, which has the metric's name too.
	label := w.metricName(metric) + " · " + w.granularityName(o)
	xAxis := components.ChartAxis{Format: v.xFormat}
	yAxis := components.ChartAxis{Format: v.yFormat}
	if line {
		v.area.Chart = components.AreaChart{
			Series: v.series, X: v.x, Values: v.values, Fill: components.ChartFillNone, Dots: len(v.x) <= denseDots,
			XAxis: xAxis, YAxis: yAxis, Grid: components.ChartGridHorizontal, ValueFormat: v.valueFormat,
			Label: label, Version: v.version,
		}
		chart.View(c.Part("line"), label, &v.area).Height(chartHeight)
		return
	}
	stack := components.ChartStackNone
	if metric.additive() {
		stack = components.ChartStackStacked
	}
	v.bar.Chart = components.BarChart{
		Series: v.series, X: v.x, Values: v.values, Stack: stack, Radius: 3,
		XAxis: xAxis, YAxis: yAxis, Grid: components.ChartGridHorizontal, ValueFormat: v.valueFormat,
		Label: label, Version: v.version,
	}
	chart.Bar(c.Part("bars"), label, &v.bar).Height(chartHeight)
}

// listRow is a row of the list beside the chart: a group, or the groups folded into one.
type listRow struct {
	name    string
	color   gfx.Color
	summary agents.Summary
}

// breakdownCard is the list of the groups the usage is divided into, each in the color of its
// bars: what it used, its share, its requests, its cost, its speed and its cache hits. The groups
// past the first few fold into one row until the list is opened.
func (w *window) breakdownCard(c ui.C, o *overviewModel, wide bool) {
	p := &w.pal
	v := &w.overview
	shown, folded := o.groups, []groupRow(nil)
	if !v.expanded && len(o.groups) > maxGroupColors {
		shown, folded = o.groups[:maxGroupColors], o.groups[maxGroupColors:]
	}
	rows := make([]listRow, 0, len(shown)+1)
	for i, group := range shown {
		rows = append(rows, listRow{name: w.groupName(group.key, o.split), color: w.groupColor(i), summary: group.summary})
	}
	if len(folded) > 0 {
		var merged agents.Summary
		for _, group := range folded {
			addSummary(&merged, group.summary)
		}
		rows = append(rows, listRow{
			name:    i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.otherGroups", map[string]string{"count": strconv.Itoa(len(folded))}),
			color:   w.groupColor(maxGroupColors),
			summary: merged,
		})
	}
	grand := o.totals.total()
	card := ui.Column(c).Background(p.card).Border(1, p.line).Radius(12).Clip()
	if wide {
		card = card.Width(breakdownListWidth).Shrink(0)
	} else {
		card = card.FillWidth()
	}
	card.Children(func() {
		ui.Row(c.Part("head")).FillWidth().PadSides(11, 14, 6, 14).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, w.splitName(o.split)).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			ui.Text(c, count(uint64(len(o.groups)))).FontSize(11.5).Color(p.faint).Shrink(0)
		})
		for i, row := range rows {
			w.rule(c.KeyInt(i * 2))
			w.breakdownRow(c.KeyInt(i*2+1), row, grand, o.priced)
		}
		if len(o.groups) > maxGroupColors {
			w.rule(c.Part("moreRule"))
			label := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.showAll", map[string]string{"count": strconv.Itoa(len(o.groups))})
			if v.expanded {
				label = i18n.Shared(w.lang, "desktop.aiWindow.usage.showLess")
			}
			ui.Row(c.Part("more")).FillWidth().Height(34).Items(ui.Center).Justify(ui.Center).Children(func() {
				if w.textButton(c.Part("toggle"), label, gfx.Icon{}, buttonGhost, false) {
					c.After(func() { v.expanded = !v.expanded })
				}
			})
		}
	})
}

// breakdownNotes are the speed and the cache hits a row of the list adds to its line of requests.
// A row that folds several groups has no cache rate: Core's rate does not add up.
func (w *window) breakdownNotes(s agents.Summary) []string {
	var notes []string
	if s.Speed != nil && s.Speed.Calls > 0 {
		notes = append(notes, w.speed(s.Speed.MedianTokensPerSecond, s.Speed.LowerBound))
	}
	if s.CacheHitRate != nil {
		notes = append(notes, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.hitRateInline", map[string]string{"rate": percent(*s.CacheHitRate)}))
	}
	return notes
}

// breakdownRow is one row of the list: the color of the group's bars and its name, the tokens, the
// cost and the share, a bar of the share, and a line of its requests, speed and cache hits.
func (w *window) breakdownRow(c ui.C, row listRow, grand uint64, priced bool) {
	p := &w.pal
	s := row.summary
	t := sums(s.Tokens)
	share := 0.0
	if grand > 0 {
		share = float64(t.total()) / float64(grand)
	}
	notes := w.breakdownNotes(s)
	ui.Column(c).FillWidth().PadSides(9, 14, 9, 14).Gap(5).Children(func() {
		ui.Row(c.Part("line")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Row(c.Part("dot")).Size(8, 8).Shrink(0).Radius(2).Background(row.color)
			ui.Text(c, row.name).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			ui.Text(c, compact(t.total())).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
			if priced {
				cost := "—"
				if s.Cost != nil && s.Cost.PricedCalls > 0 {
					cost = usd(s.Cost.USD)
				}
				ui.Text(c, cost).Width(54).Shrink(0).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).TextEnd()
			}
			ui.Text(c, percent(share)).Width(38).Shrink(0).FontSize(11.5).Color(p.muted).TextEnd()
		})
		w.shareBar(c.Part("share"), share, row.color, 4)
		ui.Text(c.Part("sub"), w.callsLine(s.Calls, s.FailedCalls, strings.Join(notes, " · "))).FontSize(10.5).Color(p.muted).Ellipsis()
	})
}
