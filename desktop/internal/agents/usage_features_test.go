package agents

import (
	"context"
	"slices"
	"testing"
)

// Refreshing the allowance names the agent and decodes the snapshot Core kept, with the alert of
// each window and the threshold its use reached.
func TestRefreshRateLimitsDecodesTheSnapshotWithItsAlerts(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.refreshRateLimits": `{"rateLimits": {
		"pluginID": "dev.lithe.test.agent", "agentID": "sample", "atMs": 1764806400000, "plan": "Team",
		"windows": [
			{"id": "primary", "usedPercent": 57, "windowMinutes": 300, "resetsAtMs": 1764817200000, "alert": {"thresholds": [50, 90], "reached": 50}},
			{"id": "secondary", "usedPercent": 18, "windowMinutes": 10080}
		]}}`}}
	got, err := NewClient(core).RefreshRateLimits(context.Background(), "dev.lithe.test.agent", "sample")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agentID":"sample","pluginID":"dev.lithe.test.agent"}`; core.payloads[0] != want {
		t.Fatalf("payload = %s\nwant      %s", core.payloads[0], want)
	}
	if got.AgentID != "sample" || got.AtMs != 1764806400000 || got.Plan != "Team" || len(got.Windows) != 2 {
		t.Fatalf("snapshot = %+v", got)
	}
	alert := got.Windows[0].Alert
	if alert == nil || !slices.Equal(alert.Thresholds, []uint8{50, 90}) || alert.Reached != 50 {
		t.Fatalf("alert = %+v", alert)
	}
	if got.Windows[1].Alert != nil {
		t.Fatalf("a window without alerts has %+v", got.Windows[1].Alert)
	}
}

// The thresholds go to Core as numbers, not as the base64 text encoding/json writes for a []uint8,
// and removing an alert sends an empty list.
func TestSetRateAlertSendsTheThresholdsAsNumbers(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.setAlert": `{}`}}
	client := NewClient(core)
	if err := client.SetRateAlert(context.Background(), "dev.lithe.test.agent", "sample", "primary", []uint8{50, 90}); err != nil {
		t.Fatal(err)
	}
	if err := client.SetRateAlert(context.Background(), "dev.lithe.test.agent", "sample", "primary", nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"agentID":"sample","pluginID":"dev.lithe.test.agent","thresholds":[50,90],"window":"primary"}`,
		`{"agentID":"sample","pluginID":"dev.lithe.test.agent","thresholds":[],"window":"primary"}`,
	}
	if !slices.Equal(core.payloads, want) {
		t.Fatalf("payloads = %v\nwant       %v", core.payloads, want)
	}
}

// The history leaves out a bound that is zero and decodes each window's points.
func TestRateLimitHistoryLeavesOpenBoundsOut(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.rateLimitHistory": `{"windows": [
		{"window": "primary", "label": "5h", "windowMinutes": 300, "points": [
			{"atMs": 1764806400000, "usedPercent": 12.5, "resetsAtMs": 1764817200000},
			{"atMs": 1764806700000, "usedPercent": 20}
		]}]}`}}
	got, err := NewClient(core).RateLimitHistory(context.Background(), "dev.lithe.test.agent", "sample", 1764806000000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agentID":"sample","pluginID":"dev.lithe.test.agent","sinceMs":1764806000000}`; core.payloads[0] != want {
		t.Fatalf("payload = %s\nwant      %s", core.payloads[0], want)
	}
	if len(got) != 1 || got[0].Window != "primary" || got[0].Label != "5h" || got[0].WindowMinutes != 300 || len(got[0].Points) != 2 {
		t.Fatalf("history = %+v", got)
	}
	if p := got[0].Points[0]; p.AtMs != 1764806400000 || p.UsedPercent != 12.5 || p.ResetsAtMs != 1764817200000 {
		t.Fatalf("first point = %+v", p)
	}
}
