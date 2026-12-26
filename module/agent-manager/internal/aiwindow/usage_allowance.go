package aiwindow

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// allowanceHistoryDays is how far back the history of an agent's allowance reaches: Core keeps 35
// days of it, and a week shows the last cycles of a weekly window. The history dialog's words say
// seven days; they change with it.
const allowanceHistoryDays = 7

// maxAlertThresholds is the most thresholds one window's alert takes, as Core keeps them.
const maxAlertThresholds = 4

// allowanceModel is what the allowance cards do besides showing it: the agents whose allowance is
// being asked for now, the dialog of the alerts on an agent's windows and the one of its history.
type allowanceModel struct {
	refreshing map[string]bool
	alerts     alertsDialog
	history    historyDialog
}

// alertsDialog edits the alerts on the windows of one agent's allowance: a field of thresholds for
// each window its latest snapshot reports, as the user types them, and what Core keeps for it.
type alertsDialog struct {
	open    bool
	agent   string
	windows []alertWindow
	saving  bool
	// err is the code of the change that failed, shown in the dialog.
	err string
}

// alertWindow is one window in the alerts dialog: its ID and name, the thresholds Core keeps and
// the text of the field.
type alertWindow struct {
	id, name string
	kept     []uint8
	text     string
}

// historyDialog shows how much of each window of one agent's allowance was used over the last
// days, as Core kept the readings.
type historyDialog struct {
	open  bool
	agent string
	loadState
	windows []agents.RateHistory
	// since and until are the stretch the dialog shows, in Unix milliseconds.
	since, until int64
	version      uint32
}

// usageFeature names a usage feature for the note that an agent's plugin does not support it.
type usageFeature uint8

const (
	featureRefresh usageFeature = iota
	featureAlerts
	featurePrices
)

// supports says the agent's plugin implements the feature.
func (a Agent) supports(feature usageFeature) bool {
	switch feature {
	case featureRefresh:
		return a.Usage.RateLimits
	case featureAlerts:
		return a.Usage.RateLimitAlerts
	case featurePrices:
		return a.Usage.CustomPrices
	}
	return false
}

// unsupported tells the user the agent's plugin does not implement the feature.
func (m *Model) unsupported(key string, feature usageFeature) {
	name := i18n.Shared(m.lang(), "desktop.aiWindow.usage.featureRefresh")
	switch feature {
	case featureAlerts:
		name = i18n.Shared(m.lang(), "desktop.aiWindow.usage.featureAlerts")
	case featurePrices:
		name = i18n.Shared(m.lang(), "desktop.aiWindow.usage.featurePrices")
	}
	m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.notSupported", map[string]string{
		"agent": m.agentName(key), "feature": name,
	}), "", ui.ToastInfo)
}

// refreshAllowance asks the agent's plugin for its allowance now and shows the answer in its card.
// A plugin that does not implement it is said to, and nothing is asked.
func (m *Model) refreshAllowance(key string) {
	agent, ok := m.agent(key)
	if !ok {
		return
	}
	if !agent.supports(featureRefresh) {
		m.unsupported(key, featureRefresh)
		return
	}
	a := &m.usage.allowance
	if a.refreshing[key] {
		return
	}
	if a.refreshing == nil {
		a.refreshing = map[string]bool{}
	}
	a.refreshing[key] = true
	parent, source := userAction(m.ctx, "agentUsage.refreshRateLimits"), m.opts.Source
	pluginID, agentID := agent.PluginID, agent.AgentID
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		snapshot, err := source.RefreshRateLimits(ctx, pluginID, agentID)
		cancel()
		m.post(func() {
			delete(a.refreshing, key)
			if err != nil {
				m.failed("agentUsage.refreshRateLimits", err)
				if code := errorCode(err); code == "agentUsage.notDeclared" {
					m.unsupported(key, featureRefresh)
				} else {
					m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.refreshFailed", map[string]string{"agent": m.agentName(key)}),
						failureTextIn(m.lang(), code), ui.ToastError)
				}
				return
			}
			snapshot.PluginID, snapshot.AgentID = pluginID, agentID
			m.usage.overview.limits = withSnapshot(m.usage.overview.limits, snapshot)
		})
	})
}

// withSnapshot is limits with the agent's snapshot replaced by snapshot, or added when the agent had
// none. The slice is copied, since a cached snapshot of the page may share it.
func withSnapshot(limits []agents.RateSnapshot, snapshot agents.RateSnapshot) []agents.RateSnapshot {
	out := slices.Clone(limits)
	for i, kept := range out {
		if kept.PluginID == snapshot.PluginID && kept.AgentID == snapshot.AgentID {
			out[i] = snapshot
			return out
		}
	}
	return append(out, snapshot)
}

// openAlerts opens the dialog of the alerts on the windows of the agent's snapshot. A plugin that
// does not implement alerts is said to.
func (m *Model) openAlerts(snapshot agents.RateSnapshot) {
	if m.usage.allowance.alerts.saving {
		return
	}
	key := snapshot.PluginID + "/" + snapshot.AgentID
	if agent, ok := m.agent(key); !ok || !agent.supports(featureAlerts) {
		m.unsupported(key, featureAlerts)
		return
	}
	d := alertsDialog{open: true, agent: key}
	for _, window := range snapshot.Windows {
		var kept []uint8
		if window.Alert != nil {
			kept = slices.Clone(window.Alert.Thresholds)
		}
		d.windows = append(d.windows, alertWindow{id: window.ID, name: windowNameIn(m.lang(), window), kept: kept, text: thresholdsText(kept)})
	}
	m.usage.allowance.alerts = d
}

// thresholdsText is thresholds as the field shows them: "50, 80, 90".
func thresholdsText(thresholds []uint8) string {
	parts := make([]string, len(thresholds))
	for i, t := range thresholds {
		parts[i] = strconv.Itoa(int(t))
	}
	return strings.Join(parts, ", ")
}

// parseThresholds reads the thresholds the user typed: whole percentages from 1 to 100, separated by
// commas, spaces or percent signs, at most four. They come back ascending without repeats; ok is
// false when the text holds anything else.
func parseThresholds(text string) ([]uint8, bool) {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == '，' || r == '、' || r == ' ' || r == '%' || r == '\t'
	})
	var out []uint8
	for _, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > 100 {
			return nil, false
		}
		out = append(out, uint8(n))
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > maxAlertThresholds {
		return nil, false
	}
	return out, true
}

// alertsValid says every field of the dialog holds thresholds Core takes.
func (d *alertsDialog) alertsValid() bool {
	for _, window := range d.windows {
		if _, ok := parseThresholds(window.text); !ok {
			return false
		}
	}
	return true
}

// saveAlerts sends Core the thresholds of every window whose field changed, one window after another,
// and closes the dialog once all are kept. A refusal stays in the dialog with the windows not yet
// sent; the cards show the kept alerts after the next read of the page.
func (m *Model) saveAlerts() {
	d := &m.usage.allowance.alerts
	if d.saving || !d.alertsValid() {
		return
	}
	agent, ok := m.agent(d.agent)
	if !ok {
		return
	}
	type change struct {
		window     string
		thresholds []uint8
	}
	var changes []change
	for _, window := range d.windows {
		thresholds, _ := parseThresholds(window.text)
		if !slices.Equal(thresholds, window.kept) {
			changes = append(changes, change{window.id, thresholds})
		}
	}
	if len(changes) == 0 {
		d.open = false
		return
	}
	d.saving, d.err = true, ""
	parent, source := userAction(m.ctx, "agentUsage.setAlert"), m.opts.Source
	pluginID, agentID, key := agent.PluginID, agent.AgentID, d.agent
	m.spawn(func() {
		done := make(map[string][]uint8, len(changes))
		var err error
		for _, c := range changes {
			ctx, cancel := context.WithTimeout(parent, callTimeout)
			err = source.SetRateAlert(ctx, pluginID, agentID, c.window, c.thresholds)
			cancel()
			if err != nil {
				break
			}
			done[c.window] = slices.Clone(c.thresholds)
		}
		m.post(func() {
			mine := d.open && d.agent == key
			if mine {
				d.saving = false
				for i := range d.windows {
					if thresholds, ok := done[d.windows[i].id]; ok {
						d.windows[i].kept = slices.Clone(thresholds)
					}
				}
			}
			if len(done) > 0 {
				m.usage.overview.stale()
				m.ensureUsage()
			}
			if err != nil {
				m.failed("agentUsage.setAlert", err)
				if mine {
					d.err = errorCode(err)
				}
				return
			}
			if mine {
				d.open = false
			}
			m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.alertsSaved", map[string]string{"agent": m.agentName(key)}), "", ui.ToastSuccess)
		})
	})
}

// openHistory opens the dialog of the history of the agent's allowance and reads it: the readings
// Core kept of each window over the last allowanceHistoryDays days.
func (m *Model) openHistory(key string) {
	agent, ok := m.agent(key)
	if !ok {
		return
	}
	now := m.now()
	h := &m.usage.allowance.history
	// The version goes on counting, so the charts of another agent's answer are laid out afresh.
	seq, version := h.seq, h.version
	*h = historyDialog{open: true, agent: key, since: now.Add(-allowanceHistoryDays * 24 * time.Hour).UnixMilli(), until: now.UnixMilli(), version: version}
	h.seq = seq
	source, since, pluginID, agentID := m.opts.Source, h.since, agent.PluginID, agent.AgentID
	h.begin()
	load(m, &h.seq, "agentUsage.rateLimitHistory", func(ctx context.Context) ([]agents.RateHistory, error) {
		return source.RateLimitHistory(ctx, pluginID, agentID, since, 0)
	}, func(windows []agents.RateHistory, err error) {
		h.finish(err)
		if err != nil {
			return
		}
		h.windows = windows
		h.version++
	})
}
