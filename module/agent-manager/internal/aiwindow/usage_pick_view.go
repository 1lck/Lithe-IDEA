package aiwindow

import (
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"
)

const (
	// stripHeight is the height of the strip of bars over the requests table, with its dates.
	stripHeight = 72
	// maxSpeedRows is how many models the list of speeds shows.
	maxSpeedRows = 8
)

// barClicks turns the pointer on a chart into the click on one of its bars: a press and a release
// on the same bar. The chart hovers the bar the pointer is over, which is the bar clicked.
type barClicks struct{ down int }

// handler is the chart's OnPointer: pick runs with the index of the bar clicked.
func (k *barClicks) handler(state *components.ChartState, pick func(index int)) func(gfx.PointerEvent) gfx.EventResult {
	return func(event gfx.PointerEvent) gfx.EventResult {
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		switch event.Kind {
		case gfx.PointerDown:
			// Handling the press keeps the pointer on the chart until the release.
			if index, ok := state.Index(); ok {
				k.down = index
				return gfx.EventResult{Handled: true}
			}
			k.down = -1
		case gfx.PointerUp:
			down := k.down
			k.down = -1
			if index, ok := state.Index(); ok && index == down {
				pick(index)
				return gfx.EventResult{Handled: true}
			}
		}
		return gfx.EventResult{}
	}
}

// stripView is what the strip over the requests table keeps between two paints: its bars laid out
// for the answer shown, and the chart's own hover state.
type stripView struct {
	key    stripKey
	built  bool
	bar    chart.BarChartView
	clicks barClicks
	series []components.ChartSeries
	x      []float32
	values [][]float32
	// version identifies the laid-out bars, so the chart draws its labels afresh.
	version uint32
	// xFormat writes a bar's time.
	xFormat func(dst []byte, v float32) []byte
}

// stripKey is what the strip's bars depend on.
type stripKey struct {
	answer uint32
	lang   i18n.Language
	dark   bool
}

// requestsStrip is the bars of how many requests came in each hour or day of the page's stretch,
// over the table. A click on a bar narrows the page to it, and a second click shows the stretch
// again.
func (w *window) requestsStrip(r *requestsModel) {
	p := &w.pal
	v := &w.overview.strip
	if len(r.slots) == 0 {
		return
	}
	key := stripKey{answer: r.version, lang: w.lang, dark: p.dark}
	if !v.built || v.key != key {
		v.key = key
		v.build(w, r)
	}
	if v.bar.OnPointer == nil {
		v.bar.OnPointer = v.clicks.handler(&v.bar.State, func(index int) {
			if slots := w.model.usage.requests.slots; index < len(slots) {
				picked := slots[index]
				w.model.post(func() { w.model.toggleFocus(picked) })
			}
		})
	}
	label := i18n.Shared(w.lang, "desktop.aiWindow.usage.stripTitle")
	ui.Part("strip")
	ui.Column().FillWidth().Shrink(0).PadSides(8, 12, 6, 12).Gap(2).Background(p.card).Border(1, p.line).Radius(12).Children(func() {
		ui.Part("head")
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text(label).FontSize(11).Weight(gfx.WeightSemibold).Color(p.muted).Shrink(0)
			ui.Part("hint")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.barHint"))
		})
		v.bar.Chart = components.BarChart{
			Series: v.series, X: v.x, Values: v.values, Stack: components.ChartStackNone, Radius: 2,
			XAxis: components.ChartAxis{Format: v.xFormat},
			YAxis: components.ChartAxis{Hidden: true},
			Grid:  components.ChartGridNone,
			ValueFormat: func(dst []byte, x float32) []byte {
				return append(dst, count(uint64(max(x, 0)))...)
			},
			Label: label, Version: v.version,
		}
		ui.Part("bars")
		chart.Bar(label, &v.bar).Height(stripHeight)
	})
}

// build lays the strip's bars out: one value for each hour or day, the requests of every group.
func (v *stripView) build(w *window, r *requestsModel) {
	v.series = append(v.series[:0], components.ChartSeries{
		Key: "requests", Label: i18n.Shared(w.lang, "desktop.aiWindow.usage.requests"), Color: w.pal.series(0),
	})
	v.x = v.x[:0]
	if len(v.values) == 0 {
		v.values = [][]float32{nil}
	}
	v.values = v.values[:1]
	v.values[0] = v.values[0][:0]
	for _, s := range r.slots {
		var calls uint64
		for _, group := range s.groups {
			calls += group.Calls
		}
		v.x = append(v.x, s.x)
		v.values[0] = append(v.values[0], float32(calls))
	}
	v.xFormat = slotLabelFormat(r.hourly, len(r.slots))
	v.version++
	v.built = true
}

// slotLabelFormat writes the time of a bar: the hour, with the day when the bars reach past a day,
// or the day.
func slotLabelFormat(hourly bool, bars int) func(dst []byte, v float32) []byte {
	switch {
	case hourly && bars > 24:
		return func(dst []byte, hours float32) []byte {
			return time.Unix(int64(hours)*3600, 0).UTC().AppendFormat(dst, "01-02 15:04")
		}
	case hourly:
		return func(dst []byte, hours float32) []byte {
			return time.Unix(int64(hours)*3600, 0).UTC().AppendFormat(dst, "15:04")
		}
	}
	return appendDate
}

// basisControl is the choice of counting the tokens with the cache's or without, which every figure
// of the page that sums tokens follows.
func (w *window) basisControl() {
	p := &w.pal
	u := &w.model.usage
	ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.basisLabel")).FontSize(11.5).Color(p.muted).Shrink(0)
		options := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.basisWithCache")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.basisWithoutCache")},
		}
		chosen := 0
		if u.excludeCache {
			chosen = 1
		}
		ui.Part("basis")
		if i, ok := w.segmented(options, chosen); ok {
			ui.After(func() { w.model.setExcludeCache(i == 1) })
		}
		ui.Part("tip")
		w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.basisTip"))
	})
}

// modelNameControl switches actual model labels between official display names from models.dev and
// canonical standard IDs.
func (w *window) modelNameControl() {
	p := &w.pal
	u := &w.model.usage
	ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.modelNameLabel")).FontSize(11.5).Color(p.muted).Shrink(0)
		options := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.modelNameOfficial")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.modelNameID")},
		}
		chosen := 0
		if u.showModelID {
			chosen = 1
		}
		ui.Part("mode")
		if i, ok := w.segmented(options, chosen); ok {
			ui.After(func() { w.model.setShowModelID(i == 1) })
		}
		ui.Part("tip")
		w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.modelNameTip"))
	})
}

// focusLabel names the stretch the page was narrowed to: the day, or the day and the hours from
// the first to the last.
func (w *window) focusLabel(f usageFocus) string {
	now := w.model.now()
	location := now.Location()
	from := time.UnixMilli(f.from).In(location)
	until := now
	if f.until > 0 {
		until = time.UnixMilli(f.until).In(location)
	}
	// A whole local day is named by its date alone.
	if f.until > 0 && from.Hour() == 0 && from.Minute() == 0 && until.Sub(from) >= 23*time.Hour && until.Sub(from) <= 25*time.Hour {
		return from.Format("2006-01-02")
	}
	return from.Format("2006-01-02 15:04") + "–" + until.Format("15:04")
}

// focusChip is the stretch a click on a bar narrowed the page to, with a button that takes the
// narrowing off. It is nothing while the page shows the whole period.
func (w *window) focusChip() {
	f := w.model.usage.focus
	if f == nil {
		return
	}
	p := &w.pal
	name := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.focusChip", map[string]string{"range": w.focusLabel(*f)})
	ui.Row().Height(26).Shrink(1).MinWidth(0).MaxWidth(320).PadSides(0, 0, 0, 10).Gap(4).Radius(7).Background(p.accentSoft).Items(ui.Center).Children(func() {
		ui.Text(name).FontSize(12).Color(p.accent).Ellipsis().Shrink(1).MinWidth(0)
		ui.Part("clear")
		if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.usage.focusClear"), false) {
			ui.After(func() { w.model.setFocus(nil) })
		}
	})
}

// speedCard is the models ranked by their median output speed over the requests the page shows,
// fastest first, with a bar of each speed against the fastest. A click on a model narrows the page to
// it, and a second click shows every model again.
func (w *window) speedCard(o *overviewModel) {
	if !o.speedsOK {
		return
	}
	p := &w.pal
	u := &w.model.usage
	ui.Column().FillWidth().Background(p.card).Border(1, p.line).Radius(12).Clip().Children(func() {
		ui.Part("head")
		ui.Row().FillWidth().PadSides(11, 14, 6, 14).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.speedRankTitle")).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			ui.Text(count(uint64(len(o.speeds)))).FontSize(11.5).Color(p.faint).Shrink(0)
			ui.Part("tip")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.speedRankTip"))
		})
		if len(o.speeds) == 0 {
			ui.Part("rule")
			w.rule()
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.cardNoData")).FontSize(11.5).Color(p.muted).PadSides(9, 14, 11, 14)
			return
		}
		fastest := 0.0
		for _, rank := range o.speeds {
			fastest = max(fastest, rank.MedianTokensPerSecond)
		}
		for i, rank := range o.speeds[:min(len(o.speeds), maxSpeedRows)] {
			ui.KeyInt(i * 2)
			w.rule()
			ui.KeyInt(i*2 + 1)
			w.speedRow(rank, fastest, u.filter.keepsModel(rank.Model), i)
		}
	})
}

// speedRow is one model of the list of speeds: its name and speed, a bar of the speed against the
// fastest model's, and how many requests the median covers.
func (w *window) speedRow(rank agents.SpeedRank, fastest float64, active bool, i int) {
	p := &w.pal
	name := w.displayModel(rank.Model)
	if name == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.usage.noModel")
	}
	share := 0.0
	if fastest > 0 {
		share = rank.MedianTokensPerSecond / fastest
	}
	row := ui.ButtonBase(name).FillWidth().Shrink(0).PadSides(8, 14, 8, 14).Items(ui.Center).
		Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
	if active {
		row = row.Background(p.accentSoft)
	}
	row.Children(func() {
		ui.Part("body")
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(5).Children(func() {
			ui.Part("line")
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(strconv.Itoa(i + 1)).Width(14).Shrink(0).FontSize(11.5).Color(p.faint)
				ui.Text(name).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				ui.Text(w.speed(rank.MedianTokensPerSecond, rank.LowerBound)).FontSize(12).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
			})
			ui.Part("share")
			w.shareBar(share, p.fast, 4)
			ui.Text(w.samples(rank.Calls)).FontSize(10.5).Color(p.muted).Ellipsis()
		})
	})
	if row.Clicked() {
		model := rank.Model
		ui.After(func() { w.model.toggleModel(model) })
	}
}
