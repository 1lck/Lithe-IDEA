package aiwindow

import (
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// contextChartHeight is the height of the context curve, with its scale.
const contextChartHeight = 150

// contextView is the context curve laid out for the answer shown, with the chart's own hover state.
type contextView struct {
	key    stripKey
	built  bool
	area   chart.AreaChartView
	series []components.ChartSeries
	values [][]float32
	// top is the top of the scale, and fixed says it is a window, which the scale keeps whatever
	// the curve reaches.
	top   float32
	fixed bool
	// version identifies the laid-out curve, so the chart draws its labels afresh.
	version uint32
	// xFormat writes the time of a request.
	xFormat func(dst []byte, v float32) []byte
}

// contextCard is the context curve of the session the Requests tab is narrowed to: the prompt each
// request of its main thread sent, oldest first, under the model's window when Core knows it.
func (w *window) contextCard(r *requestsModel) {
	curve := &r.curve
	if r.session == nil || !curve.drawn() {
		return
	}
	p := &w.pal
	v := &w.overview.context
	key := stripKey{answer: r.version, lang: w.lang, dark: p.dark}
	if !v.built || v.key != key {
		v.key = key
		v.build(w, curve)
	}
	label := i18n.Shared(w.lang, "desktop.aiWindow.usage.contextTitle")
	ui.Part("context")
	ui.Column().FillWidth().Shrink(0).PadSides(8, 12, 6, 12).Gap(2).Background(p.card).Border(1, p.line).Radius(12).Children(func() {
		ui.Part("head")
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text(label).FontSize(11).Weight(gfx.WeightSemibold).Color(p.muted).Shrink(0)
			ui.Part("hint")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.contextTip"))
			ui.Spacer()
			ui.Text(w.contextSummary(curve)).FontSize(11).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
		})
		v.area.Chart = components.AreaChart{
			Series: v.series, Values: v.values, Dots: len(curve.points) <= denseDots,
			XAxis:       components.ChartAxis{Format: v.xFormat},
			YAxis:       components.ChartAxis{Fixed: v.fixed, Max: v.top, Format: appendCompact},
			Grid:        components.ChartGridHorizontal,
			ValueFormat: appendCount,
			Label:       label, Version: v.version,
		}
		ui.Part("chart")
		chart.View(label, &v.area).Height(contextChartHeight)
	})
}

// build lays the curve out: one point for each request, its prompt's tokens.
func (v *contextView) build(w *window, curve *contextCurve) {
	v.series = append(v.series[:0], components.ChartSeries{
		Key: "prompt", Label: i18n.Shared(w.lang, "desktop.aiWindow.usage.contextSeries"), Color: w.pal.series(0),
	})
	if len(v.values) == 0 {
		v.values = append(v.values, nil)
	}
	v.values = v.values[:1]
	v.values[0] = v.values[0][:0]
	for _, point := range curve.points {
		v.values[0] = append(v.values[0], float32(point.tokens))
	}
	top, window := curve.top()
	v.top, v.fixed = float32(top), window
	points := curve.points
	layout := "15:04"
	if len(points) > 0 && civilDate(time.UnixMilli(points[0].at)) != civilDate(time.UnixMilli(points[len(points)-1].at)) {
		layout = "01-02 15:04"
	}
	v.xFormat = func(dst []byte, x float32) []byte {
		i := int(x)
		if i < 0 || i >= len(points) {
			return dst
		}
		return time.UnixMilli(points[i].at).AppendFormat(dst, layout)
	}
	v.version++
	v.built = true
}

// contextSummary says how full the context got: the largest prompt and, when Core knows the
// model's window, the share of it; and that the curve shows only the latest requests when the
// session has more than one read lists.
func (w *window) contextSummary(curve *contextCurve) string {
	peak := curve.points[curve.peak]
	text := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.contextPeak", map[string]string{"tokens": compact(peak.tokens)})
	if peak.window > 0 {
		text = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.contextPeakShare", map[string]string{
			"tokens": compact(peak.tokens), "share": percent(peak.share), "window": compact(peak.window),
		})
	}
	if curve.latest {
		text += " · " + i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.contextLatest", map[string]string{"count": count(uint64(len(curve.points)))})
	}
	return text
}

// contextText is how full a request's context was: the tokens of its prompt and, when Core knows
// the model's window, the window and the share of it.
func (w *window) contextText(context agents.CallContext) string {
	if context.Window == nil || context.Share == nil {
		return count(context.Tokens)
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.contextOfWindow", map[string]string{
		"tokens": count(context.Tokens), "window": count(*context.Window), "share": percent(*context.Share),
	})
}
