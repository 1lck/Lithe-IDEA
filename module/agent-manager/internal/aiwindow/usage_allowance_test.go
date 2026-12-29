package aiwindow

import (
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// allowanceOf is the fake's allowance part, read under its lock.
func allowanceOf(source *fakeSource, read func(a *allowanceFake)) {
	source.mu.Lock()
	defer source.mu.Unlock()
	read(&source.allowanceFake)
}

// alphaLimits is Alpha's snapshot as the Usage page shows it.
func alphaLimits(t *testing.T, m *Model) agents.RateSnapshot {
	t.Helper()
	for _, snapshot := range m.usage.overview.limits {
		if snapshot.PluginID == testPlugin && snapshot.AgentID == "alpha" {
			return snapshot
		}
	}
	t.Fatalf("no snapshot of Alpha in %+v", m.usage.overview.limits)
	return agents.RateSnapshot{}
}

// Refreshing asks the agent's plugin as the user, and the card shows the snapshot it answered,
// timed now.
func TestRefreshingTheAllowanceShowsWhatThePluginAnswers(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	if got := alphaLimits(t, m).Windows[0].UsedPercent; got != 42 {
		t.Fatalf("before the refresh the five-hour window is %v%% used, want 42", got)
	}
	m.refreshAllowance(alphaKey)
	if !m.usage.allowance.refreshing[alphaKey] {
		t.Fatal("the card does not say the allowance is being read")
	}
	m.refreshAllowance(alphaKey)
	settle(t, m)
	allowanceOf(source, func(a *allowanceFake) {
		if !slices.Equal(a.refreshes, []string{alphaKey}) {
			t.Fatalf("refreshes %v, want one of Alpha while the first runs", a.refreshes)
		}
	})
	snapshot := alphaLimits(t, m)
	if snapshot.Windows[0].UsedPercent != 57 || snapshot.AtMs != testNow.UnixMilli() {
		t.Fatalf("after the refresh %+v", snapshot)
	}
	if m.usage.allowance.refreshing[alphaKey] || m.toaster.Len() != 0 || len(log.failures) != 0 {
		t.Fatalf("refreshing %v, toasts %d, failures %v", m.usage.allowance.refreshing[alphaKey], m.toaster.Len(), log.failures)
	}
}

// An agent whose plugin does not read the allowance now, or set alerts, is said to, and Core is
// not asked.
func TestAnAllowanceFeatureThePluginLacksIsSaidToBeUnsupported(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.refreshAllowance(betaKey)
	m.openAlerts(agents.RateSnapshot{PluginID: testPlugin, AgentID: "beta", Windows: []agents.RateWindow{{ID: "primary"}}})
	settle(t, m)
	allowanceOf(source, func(a *allowanceFake) {
		if len(a.refreshes) != 0 {
			t.Fatalf("refreshes %v", a.refreshes)
		}
	})
	if m.usage.allowance.alerts.open || m.toaster.Len() != 2 {
		t.Fatalf("alerts open %v, toasts %d, want the two notes", m.usage.allowance.alerts.open, m.toaster.Len())
	}
}

// A refusal of Core's that the plugin does not implement the feature says so too; another refusal
// says the refresh failed and why, and is logged by its code.
func TestARefusedRefreshSaysWhy(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	source.fail["RefreshRateLimits"] = refusal("agentUsage.backendUnavailable")
	m.refreshAllowance(alphaKey)
	settle(t, m)
	if m.toaster.Len() != 1 || alphaLimits(t, m).Windows[0].UsedPercent != 42 {
		t.Fatalf("toasts %d, snapshot %+v", m.toaster.Len(), alphaLimits(t, m))
	}
	if want := [2]string{"agentUsage.refreshRateLimits", "agentUsage.backendUnavailable"}; !slices.Contains(log.failures, want) {
		t.Fatalf("failures %v, want %v", log.failures, want)
	}
	if got := failureTextIn(m.lang(), "agentUsage.notDeclared"); got == failureTextIn(m.lang(), "agentUsage.unknownCode") {
		t.Fatalf("the refusal of a feature the plugin lacks has no words of its own: %q", got)
	}
}

func TestParseThresholds(t *testing.T) {
	for _, c := range []struct {
		text string
		want []uint8
		ok   bool
	}{
		{"", nil, true},
		{"  ", nil, true},
		{"50, 80, 90", []uint8{50, 80, 90}, true},
		{"90，50、80%", []uint8{50, 80, 90}, true},
		{"80 80 50", []uint8{50, 80}, true},
		{"100 1", []uint8{1, 100}, true},
		{"10, 20, 30, 40", []uint8{10, 20, 30, 40}, true},
		{"10, 20, 30, 40, 50", nil, false},
		{"0", nil, false},
		{"101", nil, false},
		{"50.5", nil, false},
		{"half", nil, false},
	} {
		got, ok := parseThresholds(c.text)
		if ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("parseThresholds(%q) = %v, %v; want %v, %v", c.text, got, ok, c.want, c.ok)
		}
	}
}

// The alerts dialog lists each window the agent reports with the thresholds Core keeps. Saving
// sends only the windows whose field changed, as the user, and the page reads again to show them.
func TestSavingAlertsSendsTheChangedWindowsAndShowsThem(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	m.openAlerts(alphaLimits(t, m))
	d := &m.usage.allowance.alerts
	if !d.open || d.agent != alphaKey || len(d.windows) != 2 || d.windows[0].id != "primary" || d.windows[0].text != "" {
		t.Fatalf("dialog %+v", *d)
	}
	d.windows[0].text = "90, 40"
	m.saveAlerts()
	settle(t, m)
	allowanceOf(source, func(a *allowanceFake) {
		want := []alertSetCall{{alphaKey, "primary", []uint8{40, 90}}}
		if len(a.alertSets) != 1 || a.alertSets[0].agent != want[0].agent || a.alertSets[0].window != want[0].window || !slices.Equal(a.alertSets[0].thresholds, want[0].thresholds) {
			t.Fatalf("alert sets %+v, want %+v", a.alertSets, want)
		}
	})
	if d.open || d.saving || m.toaster.Len() != 1 || len(log.failures) != 0 {
		t.Fatalf("open %v, saving %v, toasts %d, failures %v", d.open, d.saving, m.toaster.Len(), log.failures)
	}
	alert := alphaLimits(t, m).Windows[0].Alert
	if alert == nil || !slices.Equal(alert.Thresholds, []uint8{40, 90}) || alert.Reached != 40 {
		t.Fatalf("the card's alert after the read %+v", alert)
	}

	// Emptying the field removes the alert; an unchanged dialog closes without a request.
	m.openAlerts(alphaLimits(t, m))
	if d.windows[0].text != "40, 90" {
		t.Fatalf("the field shows %q, want the kept thresholds", d.windows[0].text)
	}
	d.windows[0].text = ""
	m.saveAlerts()
	settle(t, m)
	m.openAlerts(alphaLimits(t, m))
	m.saveAlerts()
	settle(t, m)
	allowanceOf(source, func(a *allowanceFake) {
		if len(a.alertSets) != 2 || a.alertSets[1].thresholds != nil {
			t.Fatalf("alert sets %+v, want the removal and nothing for the unchanged dialog", a.alertSets)
		}
	})
	if alphaLimits(t, m).Windows[0].Alert != nil || d.open {
		t.Fatalf("alert %+v, open %v", alphaLimits(t, m).Windows[0].Alert, d.open)
	}
}

// A field that is not up to four whole percentages keeps the dialog from saving; a refusal of
// Core's stays in the dialog with the field as typed.
func TestAlertsThatCannotBeSavedStayInTheDialog(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	m.openAlerts(alphaLimits(t, m))
	d := &m.usage.allowance.alerts
	d.windows[1].text = "120"
	m.saveAlerts()
	settle(t, m)
	allowanceOf(source, func(a *allowanceFake) {
		if len(a.alertSets) != 0 {
			t.Fatalf("an invalid field was sent: %+v", a.alertSets)
		}
	})
	d.windows[1].text = "75"
	source.fail["SetRateAlert"] = refusal("agentUsage.saveFailed")
	m.saveAlerts()
	settle(t, m)
	if !d.open || d.saving || d.err != "agentUsage.saveFailed" || d.windows[1].text != "75" || d.windows[1].kept != nil {
		t.Fatalf("dialog %+v", *d)
	}
	if want := [2]string{"agentUsage.setAlert", "agentUsage.saveFailed"}; !slices.Contains(log.failures, want) {
		t.Fatalf("failures %v, want %v", log.failures, want)
	}
}

// The history dialog reads the last week of the agent's readings and lays out a chart for each
// window with any.
func TestTheHistoryDialogReadsTheLastWeek(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.openHistory(alphaKey)
	settle(t, m)
	allowanceOf(source, func(a *allowanceFake) {
		want := historyReadCall{alphaKey, testNow.Add(-7 * 24 * time.Hour).UnixMilli(), 0}
		if len(a.historyReads) != 1 || a.historyReads[0] != want {
			t.Fatalf("history reads %+v, want %+v", a.historyReads, want)
		}
	})
	h := &m.usage.allowance.history
	if !h.open || !h.answered || h.err != "" || len(h.windows) != 2 {
		t.Fatalf("dialog open %v, answered %v, err %q, %d windows", h.open, h.answered, h.err, len(h.windows))
	}
	w := &window{model: m, lang: m.lang()}
	w.layOutHistory(h)
	if len(w.allowance.charts) != 2 {
		t.Fatalf("%d charts, want one for each window", len(w.allowance.charts))
	}
	first := w.allowance.charts[0]
	if first.x[0] < 0 || first.x[len(first.x)-1] > float32(7*24) || len(first.values[0]) != len(first.x) {
		t.Fatalf("the first chart's hours run %v to %v over %d values", first.x[0], first.x[len(first.x)-1], len(first.values[0]))
	}

	// Another agent's history is laid out afresh, though its answer is the first of the dialog too.
	source.mu.Lock()
	source.allowanceFake.history[betaKey] = []agents.RateHistory{{Window: "primary", Points: []agents.RatePoint{{AtMs: testNow.Add(-time.Hour).UnixMilli(), UsedPercent: 12}}}}
	source.mu.Unlock()
	m.openHistory(betaKey)
	settle(t, m)
	w.layOutHistory(h)
	if len(w.allowance.charts) != 1 || w.allowance.charts[0].values[0][0] != 12 {
		t.Fatalf("charts after Beta's history %+v", w.allowance.charts)
	}
}

// A failed read of the history says why in the dialog.
func TestAFailedHistoryReadSaysWhy(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	source.fail["RateLimitHistory"] = refusal("agentUsage.notConfigured")
	m.openHistory(alphaKey)
	settle(t, m)
	if h := &m.usage.allowance.history; !h.open || h.err != "agentUsage.notConfigured" {
		t.Fatalf("open %v, err %q", h.open, h.err)
	}
}
