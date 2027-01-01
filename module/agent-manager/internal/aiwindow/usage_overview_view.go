package aiwindow

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"
)

const (
	// chartHeight is the height of the chart of the Overview, with its scale.
	chartHeight = 236
	// breakdownWideWidth is the width of the page from which the list of groups stands beside the
	// chart; under it the list is under the chart.
	breakdownWideWidth = 860
	// breakdownListWidth is the width of the list beside the chart.
	breakdownListWidth = 272
	// breakdownCardHeight is the height of the list of groups when it stands alone under the chart:
	// the chart card's padding, controls and gaps around chartHeight.
	breakdownCardHeight = chartHeight + 96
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
	// clicks turns a click on a bar or a point of the chart into the narrowing of the page to it.
	clicks barClicks
	// strip is the bars over the Requests tab's table.
	strip stripView
	// context is the context curve over the table of one session's requests.
	context contextView
	// heat is the activity calendar's squares laid out for the answer shown.
	heat heatView
	// breakdownList is the virtual list state of the groups beside the chart.
	breakdownList ui.ListState
}

// chartKey is what the chart's series depend on. line is in it because the top of the scale, which
// the cost's decimals follow, is the tallest stack for bars and the highest point for lines.
type chartKey struct {
	answer uint32
	lang   i18n.Language
	dark   bool
	metric usageMetric
	line   bool
	// excludeCache says the tokens are counted without the cache's.
	excludeCache bool
	// showModelID formats model series labels as standard IDs instead of official display names.
	showModelID bool
	// money is the currency a cost is plotted in.
	money money
}

// overviewTab sums the period: the agents' allowance, the cards of totals, the chart of how the
// metric moved and the list of the groups it divides into, under the filters.
func (w *window) overviewTab() {
	u := &w.model.usage
	o := &u.overview
	ui.Part("filters")
	w.filterBar()
	if o.err != "" {
		ui.Part("error")
		w.errorBanner(o.err, w.model.loadOverview)
	}
	if !o.answered {
		if o.err == "" {
			w.skeleton(4, 64)
		}
		return
	}
	w.limitCards(o.limits)
	if o.calls == 0 {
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
	ui.Part("cards")
	w.statCards(o)
	ui.Part("breakdown")
	w.breakdownSection(o)
	ui.Part("heat")
	w.heatCard(&u.heat)
	ui.Part("ranks")
	w.rankCards(o)
	ui.Part("perSession")
	w.perSessionCard(o)
}

// breakdownSection is the chart of the metric and the groups it divides into. The groups are a narrow
// list of cards beside the chart, or a table of their figures under it, as the choice over the list
// says; the speeds of the models stand beside or under the groups either way.
func (w *window) breakdownSection(o *overviewModel) {
	table := w.model.usage.breakdown == breakdownTable
	ui.Container().FillWidth().Children(func() {
		wide := ui.AtLeast(ui.Width(breakdownWideWidth))
		switch {
		case table && wide:
			ui.Column().FillWidth().Gap(10).Children(func() {
				ui.Part("trend")
				w.trendCard(o, false)
				ui.Part("table")
				ui.Row().FillWidth().Gap(10).Items(ui.Start).Children(func() {
					ui.Part("list")
					w.breakdownTable(o, true)
					if o.speedsOK {
						ui.Part("side")
						ui.Column().Width(breakdownListWidth).Shrink(0).Children(func() {
							ui.Part("speeds")
							w.speedCard(o)
						})
					}
				})
			})
		case table:
			ui.Column().FillWidth().Gap(10).Children(func() {
				ui.Part("trend")
				w.trendCard(o, false)
				ui.Part("list")
				w.breakdownTable(o, false)
				ui.Part("speeds")
				w.speedCard(o)
			})
		case wide:
			ui.Column().FillWidth().Gap(10).Children(func() {
				ui.Row().FillWidth().Gap(10).Children(func() {
					ui.Part("trend")
					w.trendCard(o, true)
					ui.Part("side")
					ui.Column().Width(breakdownListWidth).Shrink(0).Children(func() {
						ui.Part("list")
						w.breakdownCard(o, true)
					})
				})
				ui.Part("speeds")
				w.speedCard(o)
			})
		default:
			ui.Column().FillWidth().Gap(10).Children(func() {
				ui.Part("trend")
				w.trendCard(o, false)
				ui.Part("list")
				w.breakdownCard(o, false)
				ui.Part("speeds")
				w.speedCard(o)
			})
		}
	})
}

// kpi is a tile of totals: what it counts, the number and a line under it.
type kpi struct {
	label, value, sub string
	// alert colors the number red: failures.
	alert bool
}

// statLine is one small line under a card's value. alert reddens it and warn makes it amber.
type statLine struct {
	text        string
	alert, warn bool
}

// statCard is one card of the row of totals: what it counts, the number, an optional bar of a
// share, and the lines under it. sub is the first line; lines are the extra details under it.
// subAlert reddens sub, subWarn makes it amber.
type statCard struct {
	label, value, sub string
	bar               float64
	hasBar            bool
	subAlert, subWarn bool
	lines             []statLine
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

const (
	// statCardMaxColumns is the most cards the totals row holds: one row of five equal cards.
	statCardMaxColumns = 5
	// statCardMinWidth is the narrowest a totals card may be before the row wraps.
	statCardMinWidth float32 = 160
	// statCardGap is the gap between totals cards.
	statCardGap float32 = 8
	// statCardMinHeight is the least height of a totals card. The cards of a row grow to its tallest.
	statCardMinHeight float32 = 96
)

// statCardColumnsFor is how many cards of the totals sit in a row on a page room wide: up to five
// equal cards, wrapping to fewer columns only when a card would be narrower than statCardMinWidth.
func statCardColumnsFor(room float32) int {
	columns := int((room + statCardGap) / (statCardMinWidth + statCardGap))
	return max(1, min(columns, statCardMaxColumns))
}

// tokensCard is the card of the tokens, counted as the page counts them: with the cache's, or
// without, then the input is the part of the prompt that was not cached.
func (w *window) tokensCard(o *overviewModel) statCard {
	t := o.totals
	card := statCard{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.tokens")}
	if w.model.usage.excludeCache {
		card.value = compact(t.uncached())
		card.sub = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.inOut", map[string]string{"input": compact(t.input), "output": compact(t.output)})
		return card
	}
	card.value = compact(t.total())
	card.sub = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.inOut", map[string]string{"input": compact(t.prompt()), "output": compact(t.output)})
	return card
}

// costCard is the card of the cost of the requests that have a price, and how many have none: those
// are left out of it, so a total that counts fewer requests than the page says so.
func (w *window) costCard(o *overviewModel) statCard {
	card := statCard{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.cost"), value: "—",
		sub: i18n.Shared(w.lang, "desktop.aiWindow.usage.cardCostBasis"),
	}
	if o.priced {
		card.value = w.money(o.cost)
	}
	if o.unpriced > 0 {
		card.sub, card.subWarn = w.unpricedLine(o.unpriced), true
	}
	return card
}

// unpricedLine says how many requests have no price.
func (w *window) unpricedLine(n uint64) string {
	if n == 1 {
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.cardUnpricedOne")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardUnpriced", map[string]string{"count": count(n)})
}

// speedStatCard is the card of the output speed, with the first-token time and the samples of both
// under it.
func (w *window) speedStatCard(o *overviewModel) statCard {
	total := o.total
	card := statCard{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.metricSpeed"), value: "—",
		sub: i18n.Shared(w.lang, "desktop.aiWindow.usage.cardNoData"),
	}
	if s := total.Speed; s != nil && s.Calls > 0 {
		card.value = w.speed(s.MedianTokensPerSecond, s.LowerBound)
		card.sub = w.samples(s.Calls)
	}
	if f := total.FirstToken; f != nil && f.Calls > 0 {
		card.lines = append(card.lines, statLine{text: i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardFirstTokenLine", map[string]string{
			"time":    w.duration(uint64(max(f.AverageMs, 0))),
			"samples": w.samples(f.Calls),
		})})
	} else {
		card.lines = append(card.lines, statLine{text: i18n.Shared(w.lang, "desktop.aiWindow.usage.cardFirstTokenNone")})
	}
	return card
}

// requestsStatCard is the card of the requests, with the failed and cancelled ones, the reasoning
// tokens, the tool calls and the messages under it.
func (w *window) requestsStatCard(o *overviewModel) statCard {
	total := o.total
	// A cancelled request is neither a failed nor a successful one.
	cancelled := total.CancelledCalls
	succeeded := o.calls - min(o.failed+cancelled, o.calls)
	success := "—"
	if o.calls > 0 {
		success = percent(float64(succeeded) / float64(o.calls))
	}
	card := statCard{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.requests"), value: count(o.calls),
		sub:      i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardRequestsSub", map[string]string{"failed": count(o.failed), "rate": success}),
		subAlert: o.failed > 0,
	}
	if cancelled > 0 {
		card.sub = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardRequestsSubCancelled",
			map[string]string{"failed": count(o.failed), "cancelled": count(cancelled), "rate": success})
	}
	if reasoning := o.totals.reasoning; reasoning > 0 {
		line := i18n.Shared(w.lang, "desktop.aiWindow.usage.reasoning") + " " + compact(reasoning)
		if output := o.totals.output; output > 0 {
			share := min(float64(reasoning)/float64(output), 1)
			line += " · " + i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardReasoningSub", map[string]string{"rate": percent(share)})
		}
		card.lines = append(card.lines, statLine{text: line})
	}
	if uses := total.ToolUses; uses > 0 {
		card.lines = append(card.lines, statLine{text: i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardToolUsesLine", map[string]string{"count": count(uses)})})
	}
	if o.messagesOK {
		card.lines = append(card.lines, statLine{text: i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.cardMessagesLine", map[string]string{"count": count(o.messages)})})
	}
	return card
}

// statCards are the cards over the chart: one row of up to five equal cards for the tokens, how
// much of the prompt the cache served, the cost and the requests without a price, the output speed
// with the first-token time under it, and the requests with their reasoning, tool calls and
// messages under them. The requests' card counts the cancelled ones apart when there are some.
func (w *window) statCards(o *overviewModel) {
	cards := []statCard{
		w.tokensCard(o), w.cacheCard(o), w.costCard(o), w.speedStatCard(o), w.requestsStatCard(o),
	}
	columns := statCardColumnsFor(w.pageWidth())
	ui.Column().FillWidth().Gap(statCardGap).Children(func() {
		for start := 0; start < len(cards); start += columns {
			row := cards[start:min(start+columns, len(cards))]
			ui.KeyInt(start)
			ui.Row().FillWidth().Gap(statCardGap).Children(func() {
				for i, card := range row {
					ui.KeyInt(start + i)
					w.statCard(card)
				}
				// A row that is not full keeps the width of its cards.
				for i := len(row); i < columns; i++ {
					ui.KeyInt(start + i)
					ui.Row().Grow(1).Basis(0).MinWidth(0)
				}
			})
		}
	})
}

// statCard paints one totals card, with its label, value, optional bar and the lines under it.
func (w *window) statCard(card statCard) {
	p := &w.pal
	ui.Column().Grow(1).Basis(0).MinWidth(0).MinHeight(statCardMinHeight).PadSides(11, 13, 11, 13).Gap(3).
		Background(p.card).Border(1, p.line).Radius(12).Children(func() {
		ui.Text(strings.ToUpper(card.label)).FontSize(11).Weight(gfx.WeightSemibold).Color(p.muted).Ellipsis()
		ui.Text(card.value).FontSize(20).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis()
		if card.hasBar {
			ui.Part("bar")
			w.shareBar(card.bar, p.green, 4)
		}
		if card.sub == "" && len(card.lines) == 0 {
			return
		}
		ui.Column().FillWidth().Gap(1).Children(func() {
			line := func(text string, alert, warn bool) {
				color := p.muted
				switch {
				case alert:
					color = p.red
				case warn:
					color = p.amber
				}
				ui.Wrap(text).FontSize(11).Color(color).LineHeight(15).FillWidth()
			}
			if card.sub != "" {
				line(card.sub, card.subAlert, card.subWarn)
			}
			for _, item := range card.lines {
				line(item.text, item.alert, item.warn)
			}
		})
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
	case splitPurpose:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.filterPurpose")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.filterModel")
}

// groupName is the name of a group of the chart and the list: the model, the provider, both, the
// agent or the purpose, by what the usage is divided by.
func (w *window) groupName(key agents.GroupKey, split usageSplit) string {
	model := w.displayModel(key.Model)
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
	case splitPurpose:
		return w.purposeName(key.Purpose)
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

// purposeName is a purpose as the agent's plugin names it, or the name of the requests that name
// none. The plugins' words are not translated: they are the agents' own.
func (w *window) purposeName(purpose string) string {
	if purpose == "" {
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.noPurpose")
	}
	return purpose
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
func plotted(metric usageMetric, s agents.Summary) float32 { return plottedOn(metric, s, false) }

// plottedOn is plotted with the tokens counted without the cache's when excludeCache says so.
func plottedOn(metric usageMetric, s agents.Summary, excludeCache bool) float32 {
	value, ok := metric.valueOn(s, excludeCache)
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
func (v *overviewView) build(w *window, o *overviewModel, metric usageMetric, line, excludeCache bool) {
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
	// A cost is plotted in the currency the user chose, so the scale ticks at round amounts of it.
	plot := func(s agents.Summary) float32 {
		value := plottedOn(metric, s, excludeCache)
		if metric == metricCost {
			value = float32(v.key.money.of(float64(value)))
		}
		if value == 0 {
			// A gap keeps the chart the same and leaves the series out of the hover tooltip, which
			// only lists the groups with a non-zero value for the hovered slot.
			return float32(math.NaN())
		}
		return value
	}
	for _, s := range o.slots {
		v.x = append(v.x, s.x)
		for i, group := range top {
			v.values[i] = append(v.values[i], plot(s.groups[group.id]))
		}
		if len(rest) > 0 {
			var merged agents.Summary
			for _, group := range rest {
				if row, ok := s.groups[group.id]; ok {
					addSummary(&merged, row)
				}
			}
			v.values[len(top)] = append(v.values[len(top)], plot(merged))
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
		// The series are in the currency already: build converted them.
		code := v.key.money.code
		decimals, sign := costDecimals(top), currencySign(code)
		if wholeCurrency(code) {
			decimals = max(decimals-2, 0)
		}
		v.yFormat = func(dst []byte, x float32) []byte {
			return strconv.AppendFloat(append(dst, sign...), float64(max(x, 0)), 'f', decimals, 32)
		}
		v.valueFormat = func(dst []byte, x float32) []byte { return append(dst, moneyText(float64(max(x, 0)), code)...) }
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
func (w *window) trendCard(o *overviewModel, wide bool) {
	p := &w.pal
	u := &w.model.usage
	v := &w.overview
	key := chartKey{answer: o.version, lang: w.lang, dark: p.dark, metric: u.metric, line: u.line, excludeCache: u.excludeCache, showModelID: u.showModelID, money: w.model.pricing.money()}
	if !v.built || v.key != key {
		v.key = key
		v.build(w, o, u.metric, u.line, u.excludeCache)
	}
	if v.bar.OnPointer == nil {
		pick := func(index int) {
			if slots := w.model.usage.overview.slots; index < len(slots) {
				picked := slots[index]
				w.model.post(func() { w.model.toggleFocus(picked) })
			}
		}
		v.bar.OnPointer = v.clicks.handler(&v.bar.State, pick)
		v.area.OnPointer = v.clicks.handler(&v.area.State, pick)
	}
	card := ui.Column().PadSides(12, 14, 12, 14).Gap(10).Background(p.card).Border(1, p.line).Radius(12)
	if wide {
		card = card.Grow(1).Basis(0).MinWidth(0)
	} else {
		card = card.FillWidth()
	}
	card.Children(func() {
		ui.Part("metrics")
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			metrics := []segment{
				{label: w.metricName(metricTokens)},
				{label: w.metricName(metricCost)},
				{label: w.metricName(metricRequests)},
				{label: w.metricName(metricSpeed)},
				{label: w.metricName(metricFirstToken)},
			}
			ui.Part("metric")
			if i, ok := w.segmented(metrics, int(u.metric)); ok {
				ui.After(func() { u.metric = usageMetric(i) })
			}
			ui.Spacer()
			ui.Text(w.granularityName(o)).FontSize(11.5).Color(p.muted).Shrink(0)
			ui.Part("barHint")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.barHint"))
			shapes := []segment{
				{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.shapeBar")},
				{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.shapeLine")},
			}
			chosen := 0
			if u.line {
				chosen = 1
			}
			ui.Part("shape")
			if i, ok := w.segmented(shapes, chosen); ok {
				ui.After(func() { u.line = i == 1 })
			}
		})
		ui.Part("splits")
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.splitBy")).FontSize(11.5).Color(p.muted).Shrink(0)
			splits := []segment{
				{label: w.splitName(splitModel)},
				{label: w.splitName(splitModelProvider)},
				{label: w.splitName(splitProvider)},
				{label: w.splitName(splitAgent)},
				{label: w.splitName(splitPurpose)},
			}
			ui.Part("split")
			if i, ok := w.segmented(splits, int(o.split)); ok {
				ui.After(func() { w.model.setSplit(usageSplit(i)) })
			}
		})
		w.plot(o, u.metric, u.line)
	})
}

// plot draws the chart: stacked bars when the metric adds up and bars side by side when it does
// not, or a line for each group.
func (w *window) plot(o *overviewModel, metric usageMetric, line bool) {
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
		ui.Part("line")
		chart.View(label, &v.area).Height(chartHeight)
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
	ui.Part("bars")
	chart.Bar(label, &v.bar).Height(chartHeight)
}

// listRow is a row of the list beside the chart: a group, or the groups folded into one. A row of
// one group has its key, and a click on it narrows the page to the group.
type listRow struct {
	name    string
	color   gfx.Color
	summary agents.Summary
	key     agents.GroupKey
	single  bool
}

// rowName is what names the row among its siblings: the group's key, or "other" for the row of the
// folded groups. Two groups of an answer may share a key, which rowkey.Keys then tells apart.
func (r listRow) rowName() string {
	if !r.single {
		return "other"
	}
	return "group\x00" + groupID(r.key)
}

// breakdownCard is the virtual list of the groups the usage is divided into, each in the color of
// its bars: what it used, its share, its requests, its cost, its speed, its first-token time and its
// cache hits. It scrolls inside the height of the chart card beside it, or its own height under it.
func (w *window) breakdownCard(o *overviewModel, fill bool) {
	p := &w.pal
	u := &w.model.usage
	v := &w.overview
	rows := w.breakdownListRows(o)
	grand := u.tokens(o.totals)
	card := ui.Column().FillWidth().Background(p.card).Border(1, p.line).Radius(12).Clip()
	if fill {
		card = card.FillHeight()
	} else {
		card = card.Height(breakdownCardHeight)
	}
	card.Children(func() {
		ui.Part("head")
		w.breakdownHead(o)
		if len(rows) == 0 {
			return
		}
		v.breakdownList.Label = func(i int) string {
			if i < 0 || i >= len(rows) {
				return ""
			}
			return rows[i].name
		}
		ui.Part("list")
		ui.List(&v.breakdownList, len(rows), func(r ui.ListRow) {
			w.breakdownListRow(r, rows[r.Index], o.split, grand, o.priced)
		}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Label(w.splitName(o.split))
	})
}

// breakdownListRows are every non-empty group of the list beside the chart, in rank order, each in
// the color of its bars.
func (w *window) breakdownListRows(o *overviewModel) []listRow {
	rows := make([]listRow, 0, len(o.groups))
	for i, group := range o.groups {
		t := sums(group.summary.Tokens)
		if group.summary.Calls == 0 && t.total() == 0 {
			continue
		}
		rows = append(rows, listRow{name: w.groupName(group.key, o.split), color: w.groupColor(i), summary: group.summary, key: group.key, single: true})
	}
	return rows
}

// breakdownRows are the rows of the list of groups: the first groups, each in the color of its bars,
// and the rest folded into one row until the list is opened.
func (w *window) breakdownRows(o *overviewModel) []listRow {
	v := &w.overview
	shown, folded := o.groups, []groupRow(nil)
	if !v.expanded && len(o.groups) > maxGroupColors {
		shown, folded = o.groups[:maxGroupColors], o.groups[maxGroupColors:]
	}
	rows := make([]listRow, 0, len(shown)+1)
	for i, group := range shown {
		rows = append(rows, listRow{name: w.groupName(group.key, o.split), color: w.groupColor(i), summary: group.summary, key: group.key, single: true})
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
	return rows
}

// breakdownHead is the line over the list of groups: the dimension they are of, how many there are,
// and the choice of showing them as cards or as a table.
func (w *window) breakdownHead(o *overviewModel) {
	p := &w.pal
	u := &w.model.usage
	ui.Row().FillWidth().PadSides(8, 14, 6, 14).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(w.splitName(o.split)).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
		ui.Text(count(uint64(len(o.groups)))).FontSize(11.5).Color(p.faint).Shrink(0)
		ui.Spacer()
		modes := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.breakdownCards")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.breakdownTable")},
		}
		ui.Part("mode")
		if i, ok := w.segmented(modes, int(u.breakdown)); ok {
			ui.After(func() { w.model.setBreakdownMode(breakdownMode(i)) })
		}
	})
}

// breakdownMore is the button under the list that shows every group, or folds them again. There is
// none while the list has no more groups than it shows.
func (w *window) breakdownMore(o *overviewModel) {
	v := &w.overview
	if len(o.groups) <= maxGroupColors {
		return
	}
	ui.Part("more")
	ui.Column().FillWidth().Children(func() {
		ui.Part("rule")
		w.rule()
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.showAll", map[string]string{"count": strconv.Itoa(len(o.groups))})
		if v.expanded {
			label = i18n.Shared(w.lang, "desktop.aiWindow.usage.showLess")
		}
		ui.Part("row")
		ui.Row().FillWidth().Height(34).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Part("toggle")
			if w.textButton(label, gfx.Icon{}, buttonGhost, false) {
				ui.After(func() { v.expanded = !v.expanded })
			}
		})
	})
}

// A cache that works reads most of an agent's prompt back, so a group whose rate is under
// lowHitRate is likely paying for prompts in full. Groups of fewer than lowHitCalls requests are the
// first turns of a conversation, which only write the cache.
const (
	lowHitRate         = 0.5
	lowHitCalls uint64 = 5
)

// lowHit says the cache of a group served too little of its prompts to be working. It judges models
// and providers alone: an agent's or a purpose's requests mix providers.
func lowHit(s agents.Summary, split usageSplit) bool {
	switch split {
	case splitModel, splitModelProvider, splitProvider:
		return s.CacheHitRate != nil && *s.CacheHitRate < lowHitRate && s.Calls >= lowHitCalls
	}
	return false
}

// hitRateText says how much of the prompt the cache served.
func (w *window) hitRateText(rate float64) string {
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.hitRateInline", map[string]string{"rate": percent(rate)})
}

// breakdownNotes are the speed and the cache hits a row of the list adds to its line of requests.
// A row that folds several groups has no cache rate: Core's rate does not add up. A low rate is left
// out: the row says it in red on a line of its own.
func (w *window) breakdownNotes(s agents.Summary, split usageSplit) []string {
	var notes []string
	if s.Speed != nil && s.Speed.Calls > 0 {
		notes = append(notes, w.speed(s.Speed.MedianTokensPerSecond, s.Speed.LowerBound)+" · "+w.samples(s.Speed.Calls))
	}
	if s.FirstToken != nil && s.FirstToken.Calls > 0 {
		notes = append(notes, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.firstTokenInline", map[string]string{
			"time": w.duration(uint64(max(s.FirstToken.AverageMs, 0))),
		}))
	}
	if s.CacheHitRate != nil && !lowHit(s, split) {
		notes = append(notes, w.hitRateText(*s.CacheHitRate))
	}
	return notes
}

// breakdownListRow is one virtualized row of the list beside the chart: the color of the group's
// bars and its name, the tokens, the cost and the share, a bar of the share, and the requests,
// failures, speed, timing samples, first-token time and cache hits under them. A click narrows the
// page to the group, and a second click shows every group again.
func (w *window) breakdownListRow(r ui.ListRow, row listRow, split usageSplit, grand uint64, priced bool) {
	p := &w.pal
	u := &w.model.usage
	s := row.summary
	used := u.tokens(sums(s.Tokens))
	share := 0.0
	if grand > 0 {
		share = float64(used) / float64(grand)
	}
	notes := w.breakdownNotes(s, split)
	r.Element.FillWidth().Shrink(0)
	if row.single {
		r.Element = r.Element.Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
		if u.filter.holds(row.key, split) {
			r.Element = r.Element.Background(p.accentSoft)
		}
	}
	r.Element.Children(func() {
		ui.Part("body")
		ui.Column().FillWidth().Shrink(0).Children(func() {
			w.rule()
			ui.Column().FillWidth().PadSides(9, 14, 9, 14).Gap(5).Children(func() {
				ui.Part("line")
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Part("dot")
					ui.Row().Size(8, 8).Shrink(0).Radius(2).Background(row.color)
					ui.Text(row.name).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
					ui.Text(compact(used)).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
					if priced {
						cost := "—"
						if s.Cost != nil && s.Cost.PricedCalls > 0 {
							cost = w.money(s.Cost.USD)
						}
						ui.Text(cost).Width(50).Shrink(0).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).TextEnd()
					}
				})
				ui.Part("shareLine")
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Part("bar")
					ui.Row().Grow(1).Basis(0).MinWidth(0).Children(func() {
						ui.Part("share")
						w.shareBar(share, row.color, 4)
					})
					ui.Text(percent(share)).Width(34).Shrink(0).FontSize(11.5).Color(p.muted).TextEnd()
				})
				ui.Wrap(w.callsLine(s.Calls, s.FailedCalls, strings.Join(notes, " · "))).FontSize(10.5).Color(p.muted).LineHeight(15).FillWidth()
				if lowHit(s, split) {
					ui.Text(w.hitRateText(*s.CacheHitRate)).FontSize(10.5).Color(p.red).Ellipsis()
				}
			})
		})
	})
	if row.single && r.Element.Clicked() {
		key := row.key
		ui.After(func() { w.model.toggleGroup(key, split) })
	}
}
