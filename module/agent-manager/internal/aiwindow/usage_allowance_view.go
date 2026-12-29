package aiwindow

import (
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"
)

const (
	// alertsDialogWidth and historyDialogWidth are the widths of the allowance dialogs.
	alertsDialogWidth  = 440
	historyDialogWidth = 620
	// historyChartHeight is the height of the chart of one window's history.
	historyChartHeight = 150
)

// allowanceView is the charts of the history dialog laid out for the answer shown, the language and
// the appearance, with the charts' own hover state.
type allowanceView struct {
	key    historyKey
	built  bool
	charts []historyChart
	// version identifies the laid-out series, so the charts draw their labels afresh.
	version uint32
}

// historyKey is what the history charts depend on.
type historyKey struct {
	answer uint32
	lang   i18n.Language
	dark   bool
}

// historyChart is the chart of one window's history: the share used at each reading, by the hours
// since the start of the stretch the dialog shows.
type historyChart struct {
	view   chart.AreaChartView
	window agents.RateHistory
	x      []float32
	values [][]float32
}

// limitActions are the buttons on an agent's allowance card: read the allowance now, set alerts on
// its windows and show its history. A button of a feature the agent's plugin does not implement
// stays, and its click says so.
func (w *window) limitActions(snapshot agents.RateSnapshot) {
	key := snapshot.PluginID + "/" + snapshot.AgentID
	refreshing := w.model.usage.allowance.refreshing[key]
	ui.Row().Gap(2).Items(ui.Center).Shrink(0).Children(func() {
		ui.Part("refresh")
		if w.iconButton(icons.RefreshCw, i18n.Shared(w.lang, "desktop.aiWindow.usage.refreshAllowance"), refreshing) {
			ui.After(func() { w.model.refreshAllowance(key) })
		}
		ui.Part("alerts")
		if w.iconButton(icons.Bell, i18n.Shared(w.lang, "desktop.aiWindow.usage.allowanceAlerts"), false) {
			ui.After(func() { w.model.openAlerts(snapshot) })
		}
		ui.Part("history")
		if w.iconButton(icons.History, i18n.Shared(w.lang, "desktop.aiWindow.usage.allowanceHistory"), false) {
			ui.After(func() { w.model.openHistory(key) })
		}
	})
}

// alertNote is the line of a window's alerts: the thresholds set on it, or the highest one its use
// has reached. A window that ended since shows only the thresholds, as its use starts again.
func (w *window) alertNote(window agents.RateWindow, reset bool) {
	alert := window.Alert
	if alert == nil || len(alert.Thresholds) == 0 {
		return
	}
	p := &w.pal
	if alert.Reached > 0 && !reset {
		ui.Row().Gap(4).Items(ui.Center).Shrink(0).Children(func() {
			ui.Icon(icons.Bell).Size(11, 11).Color(p.amber)
			ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.alertReached", map[string]string{"percent": strconv.Itoa(int(alert.Reached))})).
				FontSize(11).Weight(gfx.WeightMedium).Color(p.amber)
		})
		return
	}
	parts := make([]string, len(alert.Thresholds))
	for i, t := range alert.Thresholds {
		parts[i] = strconv.Itoa(int(t)) + "%"
	}
	ui.Row().Gap(4).Items(ui.Center).Shrink(0).Children(func() {
		ui.Icon(icons.Bell).Size(11, 11).Color(p.faint)
		ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.alertSet", map[string]string{"thresholds": strings.Join(parts, " · ")})).
			FontSize(11).Color(p.muted)
	})
}

// allowanceDialogs are the dialogs the allowance cards open, while one is open.
func (w *window) allowanceDialogs() {
	a := &w.model.usage.allowance
	if a.alerts.open {
		ui.Part("alerts")
		w.alertsDialog()
	}
	if a.history.open {
		ui.Part("history")
		w.historyDialog()
	}
}

// alertsDialog edits the alerts on the windows of one agent's allowance: a field of thresholds for
// each window.
func (w *window) alertsDialog() {
	p := &w.pal
	m := w.model
	d := &m.usage.allowance.alerts
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.alertsTitle", map[string]string{"agent": m.agentName(d.agent)})
	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: alertsDialogWidth, NoClose: d.saving}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.alertsHelp")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
			if len(d.windows) == 0 {
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.alertsNoWindows")).FontSize(12).Color(p.fg2).FillWidth()
			}
			var keys rowkey.Keys
			for i := range d.windows {
				window := &d.windows[i]
				ui.Key(keys.Next("window\x00" + window.id))
				w.field(window.name, func() {
					ui.Part("thresholds")
					ui.TextField(&window.text, window.name, i18n.Shared(w.lang, "desktop.aiWindow.usage.alertsPlaceholder")).Disabled(d.saving).FillWidth().Mono()
					if _, ok := parseThresholds(window.text); !ok {
						ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.alertsInvalid")).FontSize(11.5).Color(p.red).FillWidth()
					}
				})
			}
			if d.err != "" {
				ui.Part("error")
				w.noticeBanner(d.err, func() { d.err = "" })
			}
		})
	}, func() {
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, d.saving) {
			ui.After(func() {
				if !d.saving {
					d.open = false
				}
			})
		}
		ui.Part("save")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, d.saving || !d.alertsValid()) {
			ui.After(m.saveAlerts)
		}
	})
	if closed && !d.saving {
		ui.After(func() {
			if !d.saving {
				d.open = false
			}
		})
	}
}

// historyDialog shows how much of each window of one agent's allowance was used over the last days:
// a chart of the readings Core kept for each window.
func (w *window) historyDialog() {
	p := &w.pal
	m := w.model
	h := &m.usage.allowance.history
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.historyTitle", map[string]string{"agent": m.agentName(h.agent)})
	ui.Modal(&h.open, title, ui.ModalSpec{Width: historyDialogWidth}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.historyHelp")).
				FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
			switch {
			case h.err != "":
				key := h.agent
				ui.Part("error")
				w.errorBanner(h.err, func() { m.openHistory(key) })
			case !h.answered:
				ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.historyLoading")).FontSize(12).Color(p.muted)
			default:
				ui.Part("charts")
				w.historyCharts(h)
			}
		})
	}, func() {
		ui.Part("close")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.historyClose"), gfx.Icon{}, buttonGhost, false) {
			ui.After(func() { h.open = false })
		}
	})
}

// historyCharts are the charts of the history dialog, one for each window with readings.
func (w *window) historyCharts(h *historyDialog) {
	p := &w.pal
	v := &w.allowance
	w.layOutHistory(h)
	if len(v.charts) == 0 {
		ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.historyEmpty")).FontSize(12).Color(p.fg2).LineHeight(18).FillWidth()
		return
	}
	location := w.model.now().Location()
	since := h.since
	hours := float32(time.Duration(h.until-h.since) * time.Millisecond / time.Hour)
	xFormat := func(dst []byte, x float32) []byte {
		at := time.UnixMilli(since + int64(float64(x)*float64(time.Hour/time.Millisecond)))
		return at.In(location).AppendFormat(dst, "01-02 15:04")
	}
	yFormat := func(dst []byte, x float32) []byte { return append(strconv.AppendInt(dst, int64(x), 10), '%') }
	valueFormat := func(dst []byte, x float32) []byte { return append(dst, percent(float64(x)/100)...) }
	ui.Column().FillWidth().Gap(14).Children(func() {
		var keys rowkey.Keys
		for i := range v.charts {
			hc := &v.charts[i]
			name := w.windowName(agents.RateWindow{ID: hc.window.Window, Label: hc.window.Label, WindowMinutes: hc.window.WindowMinutes})
			last := hc.window.Points[len(hc.window.Points)-1]
			ui.Key(keys.Next("window\x00" + hc.window.Window))
			ui.Column().FillWidth().Gap(6).Children(func() {
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(name).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					ui.Spacer()
					ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.historyLatest", map[string]string{
						"percent": percent(min(max(last.UsedPercent, 0), 100) / 100), "time": w.relativeTime(last.AtMs),
					})).FontSize(11.5).Color(p.muted).Shrink(0)
				})
				label := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.historyChart", map[string]string{"window": name})
				hc.view.Chart = components.AreaChart{
					Series: []components.ChartSeries{{Key: "used", Label: i18n.Shared(w.lang, "desktop.aiWindow.usage.historySeries"), Color: w.groupColor(i)}},
					X:      hc.x, Values: hc.values, Dots: len(hc.x) <= denseDots,
					XAxis:       components.ChartAxis{Linear: true, Fixed: true, Min: 0, Max: hours, Format: xFormat},
					YAxis:       components.ChartAxis{Fixed: true, Min: 0, Max: 100, Format: yFormat},
					Grid:        components.ChartGridHorizontal,
					ValueFormat: valueFormat, Label: label, Version: v.version,
				}
				ui.Part("chart")
				chart.View(label, &hc.view).Height(historyChartHeight)
			})
		}
	})
}

// layOutHistory lays out the charts of the history dialog for the answer it shows, once for each
// answer, language and appearance: a series of the share used at each reading of a window, at the
// hours since the start of the stretch.
func (w *window) layOutHistory(h *historyDialog) {
	v := &w.allowance
	key := historyKey{answer: h.version, lang: w.lang, dark: w.pal.dark}
	if v.built && v.key == key {
		return
	}
	v.key, v.built = key, true
	v.version++
	v.charts = v.charts[:0]
	for _, window := range h.windows {
		if len(window.Points) == 0 {
			continue
		}
		x := make([]float32, len(window.Points))
		used := make([]float32, len(window.Points))
		for i, point := range window.Points {
			x[i] = float32(float64(point.AtMs-h.since) / float64(time.Hour/time.Millisecond))
			used[i] = float32(min(max(point.UsedPercent, 0), 100))
		}
		v.charts = append(v.charts, historyChart{window: window, x: x, values: [][]float32{used}})
	}
}
