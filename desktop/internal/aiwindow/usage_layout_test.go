package aiwindow

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
)

// The choices of the Usage page outlive the window: the last hours and the period, the refresh,
// the basis of the tokens and the times of day of the custom range come back as they were left.
func TestUsageChoicesReopenAsTheyWereLeft(t *testing.T) {
	dir := t.TempDir()
	first := openRemembering(t, dir, PageUsage)
	u := &first.model.usage
	u.period = periodHours
	u.hours = 36
	u.excludeCache = true
	u.custom.fromMin, u.custom.toMin = 9*60+30, 18*60
	first.model.setRefreshInterval(5 * time.Minute)
	first.closed()
	first.model.running.Wait()

	second := openRemembering(t, dir, PageLast)
	t.Cleanup(func() {
		second.model.close()
		second.model.running.Wait()
	})
	got := &second.model.usage
	if got.period != periodHours || got.hours != 36 || !got.excludeCache || got.refreshEvery != 5*time.Minute || got.stopRefresh == nil {
		t.Fatalf("reopened with period %v, %d hours, exclude cache %v, refresh %v", got.period, got.hours, got.excludeCache, got.refreshEvery)
	}
	if got.custom.fromMin != 9*60+30 || got.custom.toMin != 18*60 {
		t.Fatalf("custom times = %d..%d", got.custom.fromMin, got.custom.toMin)
	}
}

// What is at its default is not written, so a window whose choices were never changed follows the
// defaults of the release that opens it.
func TestUsageDefaultsAreNotWritten(t *testing.T) {
	m := newModel(testOptions(newFakeSource(), &hostLog{}), PageUsage, nil)
	defer m.close()
	data, err := json.Marshal(m.keptLayout(windowplace.Placement{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"usageHours", "usageRefresh", "usageExclude", "usageRange"} {
		if strings.Contains(string(data), key) {
			t.Fatalf("a window with the defaults wrote %s", data)
		}
	}
	m.usage.hours = 12
	data, _ = json.Marshal(m.keptLayout(windowplace.Placement{}))
	if !strings.Contains(string(data), `"usageHours":12`) {
		t.Fatalf("a changed choice was not written: %s", data)
	}
}

// A saved choice the page does not offer is ignored, and a custom period reopens as the default
// period with its times, not its days.
func TestUsageLayoutIgnoresWhatThePageDoesNotOffer(t *testing.T) {
	m := newModel(testOptions(newFakeSource(), &hostLog{}), PageUsage, nil)
	defer m.close()
	minute := 99999
	m.restoreLayout(windowLayout{usageLayout: usageLayout{Hours: 9999, RefreshSeconds: 7, RangeFromMinute: &minute}})
	u := &m.usage
	if u.hours != defaultHours || u.refreshEvery != 0 || u.stopRefresh != nil {
		t.Fatalf("hours %d, refresh %v", u.hours, u.refreshEvery)
	}
	if u.custom.fromMin != lastMinute {
		t.Fatalf("a minute past the day = %d", u.custom.fromMin)
	}

	m.usage.period = periodCustom
	m.usage.custom.fromMin = 7 * 60
	kept := m.keptLayout(windowplace.Placement{})
	if kept.Period != "7d" || kept.RangeFromMinute == nil || *kept.RangeFromMinute != 7*60 {
		t.Fatalf("custom kept as %q with times %v", kept.Period, kept.RangeFromMinute)
	}
}
