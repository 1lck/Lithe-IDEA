package aiwindow

import (
	"context"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// allowanceFake is the allowance part of fakeSource: what reading an agent's allowance now answers,
// the history Core kept of it, and every request the window made.
type allowanceFake struct {
	// used is the share of each window an agent's plugin answers when asked now, by agent key and
	// window; a window it leaves out keeps the share of the last snapshot.
	used map[string]map[string]float64
	// history is the readings Core kept of each agent's windows, by agent key.
	history map[string][]agents.RateHistory

	refreshes    []string
	alertSets    []alertSetCall
	historyReads []historyReadCall
}

type alertSetCall struct {
	agent, window string
	thresholds    []uint8
}

type historyReadCall struct {
	agent            string
	sinceMs, untilMs int64
}

// newAllowanceFake is the allowance of the synthetic data: Alpha's plugin answers 57% of the
// five-hour window when asked now, and Core kept a week of readings of both its windows.
func newAllowanceFake() allowanceFake {
	return allowanceFake{
		used:    map[string]map[string]float64{alphaKey: {"primary": 57}},
		history: map[string][]agents.RateHistory{alphaKey: testAllowanceHistory()},
	}
}

// testAllowanceHistory is a week of readings of Alpha's windows that ends with the snapshot the
// page shows: the five-hour window rises within each cycle of the day and starts again at each
// reset, idle at night; the weekly one rises across the week.
func testAllowanceHistory() []agents.RateHistory {
	start := testNow.Add(-7 * 24 * time.Hour)
	reset := testNow.Add(3 * time.Hour)
	var primary, weekly []agents.RatePoint
	for k := 34; k >= 0; k-- {
		end := reset.Add(-time.Duration(k) * 5 * time.Hour)
		begin := end.Add(-5 * time.Hour)
		if begin.Before(start) || begin.Hour() < 8 || begin.Hour() >= 22 {
			continue
		}
		steps, apart := []float64{0.2, 0.45, 0.7, 1}, 50*time.Minute
		peak := 30 + float64((k*37)%60)
		if k == 0 {
			// The cycle running now, up to the 42% the card shows, read 20 minutes ago.
			steps, apart, peak = []float64{12.0 / 42, 25.0 / 42, 1}, 45*time.Minute, 42
		}
		for i, step := range steps {
			at := begin.Add(10*time.Minute + time.Duration(i)*apart)
			primary = append(primary, agents.RatePoint{AtMs: at.UnixMilli(), UsedPercent: peak * step, ResetsAtMs: end.UnixMilli()})
		}
	}
	for day := range 6 {
		at := start.Add(time.Duration(day)*24*time.Hour + 20*time.Hour)
		weekly = append(weekly, agents.RatePoint{AtMs: at.UnixMilli(), UsedPercent: 3 + float64(day)*2.5})
	}
	weekly = append(weekly, agents.RatePoint{AtMs: ago(20 * time.Minute), UsedPercent: 18})
	return []agents.RateHistory{
		{Window: "primary", WindowMinutes: 300, Points: primary},
		{Window: "secondary", WindowMinutes: 10080, Points: weekly},
	}
}

// RefreshRateLimits answers as Core does once the plugin answered: the agent's snapshot, taken now,
// which Core then keeps as the latest, with the alerts kept on its windows.
func (f *fakeSource) RefreshRateLimits(ctx context.Context, pluginID, agentID string) (agents.RateSnapshot, error) {
	if err := userOnly(ctx); err != nil {
		return agents.RateSnapshot{}, err
	}
	if err := f.held(ctx, "RefreshRateLimits"); err != nil {
		return agents.RateSnapshot{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key := pluginID + "/" + agentID
	f.allowanceFake.refreshes = append(f.allowanceFake.refreshes, key)
	if err := f.failure("RefreshRateLimits"); err != nil {
		return agents.RateSnapshot{}, err
	}
	i := slices.IndexFunc(f.limits, func(s agents.RateSnapshot) bool { return s.PluginID == pluginID && s.AgentID == agentID })
	var snapshot agents.RateSnapshot
	if i >= 0 {
		snapshot = f.limits[i]
		snapshot.Windows = slices.Clone(snapshot.Windows)
	}
	snapshot.PluginID, snapshot.AgentID, snapshot.AtMs = pluginID, agentID, testNow.UnixMilli()
	for j := range snapshot.Windows {
		if used, ok := f.allowanceFake.used[key][snapshot.Windows[j].ID]; ok {
			snapshot.Windows[j].UsedPercent = used
		}
		markAlert(&snapshot.Windows[j])
	}
	limits := slices.Clone(f.limits)
	if i >= 0 {
		limits[i] = snapshot
	} else {
		limits = append(limits, snapshot)
	}
	f.limits = limits
	return snapshot, nil
}

// SetRateAlert keeps the thresholds on the agent's window, and the next read of the page marks the
// window with them, as Core does.
func (f *fakeSource) SetRateAlert(ctx context.Context, pluginID, agentID, window string, thresholds []uint8) error {
	if err := userOnly(ctx); err != nil {
		return err
	}
	if err := f.held(ctx, "SetRateAlert"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allowanceFake.alertSets = append(f.allowanceFake.alertSets, alertSetCall{pluginID + "/" + agentID, window, slices.Clone(thresholds)})
	if err := f.failure("SetRateAlert"); err != nil {
		return err
	}
	limits := slices.Clone(f.limits)
	for i := range limits {
		if limits[i].PluginID != pluginID || limits[i].AgentID != agentID {
			continue
		}
		limits[i].Windows = slices.Clone(limits[i].Windows)
		for j := range limits[i].Windows {
			if limits[i].Windows[j].ID != window {
				continue
			}
			limits[i].Windows[j].Alert = nil
			if len(thresholds) > 0 {
				limits[i].Windows[j].Alert = &agents.RateAlert{Thresholds: slices.Clone(thresholds)}
			}
			markAlert(&limits[i].Windows[j])
		}
	}
	f.limits = limits
	return nil
}

// markAlert marks the highest threshold of the window's alert its use reached, as Core does.
func markAlert(window *agents.RateWindow) {
	if window.Alert == nil {
		return
	}
	alert := *window.Alert
	alert.Reached = 0
	for _, t := range alert.Thresholds {
		if window.UsedPercent >= float64(t) {
			alert.Reached = t
		}
	}
	window.Alert = &alert
}

// RateLimitHistory answers the readings Core kept of the agent's windows from sinceMs, before
// untilMs when that is not 0.
func (f *fakeSource) RateLimitHistory(ctx context.Context, pluginID, agentID string, sinceMs, untilMs int64) ([]agents.RateHistory, error) {
	if err := f.held(ctx, "RateLimitHistory"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key := pluginID + "/" + agentID
	f.allowanceFake.historyReads = append(f.allowanceFake.historyReads, historyReadCall{key, sinceMs, untilMs})
	if err := f.failure("RateLimitHistory"); err != nil {
		return nil, err
	}
	var out []agents.RateHistory
	for _, window := range f.allowanceFake.history[key] {
		kept := window
		kept.Points = nil
		for _, point := range window.Points {
			if point.AtMs >= sinceMs && (untilMs == 0 || point.AtMs < untilMs) {
				kept.Points = append(kept.Points, point)
			}
		}
		if len(kept.Points) > 0 {
			out = append(out, kept)
		}
	}
	return out, nil
}
