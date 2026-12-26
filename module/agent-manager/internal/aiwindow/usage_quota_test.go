package aiwindow

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// quotaWindowsOf are windows of an allowance that differ in what is used and when they reset: a, b,
// c and d reset later; e reports no reset; f reset an hour ago, so what it reports is of the window
// before and nothing is used of this one.
func quotaWindowsOf() []agents.RateWindow {
	at := func(d time.Duration) int64 { return testNow.Add(d).UnixMilli() }
	return []agents.RateWindow{
		{ID: "a", UsedPercent: 42, ResetsAtMs: at(3 * time.Hour)},
		{ID: "b", UsedPercent: 18, ResetsAtMs: at(4 * 24 * time.Hour)},
		{ID: "c", UsedPercent: 91, ResetsAtMs: at(90 * time.Minute)},
		{ID: "d", UsedPercent: 64, ResetsAtMs: at(2 * 24 * time.Hour)},
		{ID: "e", UsedPercent: 7},
		{ID: "f", UsedPercent: 99, ResetsAtMs: at(-time.Hour)},
	}
}

func windowIDs(windows []agents.RateWindow) string {
	var ids []string
	for _, window := range windows {
		ids = append(ids, window.ID)
	}
	return strings.Join(ids, "")
}

func TestWindowUsedIsWhatTheCardShows(t *testing.T) {
	for _, test := range []struct {
		window agents.RateWindow
		want   float64
	}{
		{agents.RateWindow{UsedPercent: 42, ResetsAtMs: testNow.Add(time.Hour).UnixMilli()}, 42},
		{agents.RateWindow{UsedPercent: 42}, 42},
		{agents.RateWindow{UsedPercent: 99, ResetsAtMs: testNow.Add(-time.Hour).UnixMilli()}, 0},
		{agents.RateWindow{UsedPercent: 140}, 100},
		{agents.RateWindow{UsedPercent: -3}, 0},
	} {
		if got := windowUsed(test.window, testNow); got != test.want {
			t.Errorf("windowUsed(%+v) = %v, want %v", test.window, got, test.want)
		}
	}
}

func TestSortedWindowsByUseAndByReset(t *testing.T) {
	windows := quotaWindowsOf()
	// The reported order is the one the agent gave, and the input is not touched.
	if got := windowIDs(sortedWindows(windows, quotaSortReported, testNow)); got != "abcdef" {
		t.Fatalf("as reported: %s", got)
	}
	// Most used first; the window that has reset has used nothing, and e has used some.
	if got := windowIDs(sortedWindows(windows, quotaSortUsed, testNow)); got != "cdabef" {
		t.Fatalf("most used: %s", got)
	}
	// Soonest reset first; the ones with no reset to come follow, as reported.
	if got := windowIDs(sortedWindows(windows, quotaSortReset, testNow)); got != "cadbef" {
		t.Fatalf("soonest reset: %s", got)
	}
	if got := windowIDs(windows); got != "abcdef" {
		t.Fatalf("the input was sorted in place: %s", got)
	}
	// Windows that tie keep the order they were reported in.
	tied := []agents.RateWindow{{ID: "x", UsedPercent: 10}, {ID: "y", UsedPercent: 10}, {ID: "z", UsedPercent: 10}}
	if got := windowIDs(sortedWindows(tied, quotaSortUsed, testNow)); got != "xyz" {
		t.Fatalf("tied windows: %s", got)
	}
}

func TestQuotaCardsAreOrderedByTheirFirstWindow(t *testing.T) {
	windows := quotaWindowsOf()
	limits := []agents.RateSnapshot{
		{PluginID: testPlugin, AgentID: "alpha", Windows: windows[:2]}, // a, b
		{PluginID: testPlugin, AgentID: "none"},                        // reports no window
		{PluginID: testPlugin, AgentID: "beta", Windows: windows[2:5]}, // c, d, e
	}
	agentsOf := func(cards []agents.RateSnapshot) string {
		var ids []string
		for _, card := range cards {
			ids = append(ids, card.AgentID+":"+windowIDs(card.Windows))
		}
		return strings.Join(ids, " ")
	}
	if got := agentsOf(quotaCards(limits, quotaSortReported, testNow)); got != "alpha:ab beta:cde" {
		t.Fatalf("as reported: %s", got)
	}
	// Beta's first window, c, has used the most and resets soonest, so it goes first either way.
	if got := agentsOf(quotaCards(limits, quotaSortUsed, testNow)); got != "beta:cde alpha:ab" {
		t.Fatalf("most used: %s", got)
	}
	if got := agentsOf(quotaCards(limits, quotaSortReset, testNow)); got != "beta:cde alpha:ab" {
		t.Fatalf("soonest reset: %s", got)
	}
	if got := windowIDs(limits[2].Windows); got != "cde" {
		t.Fatalf("the input snapshot was sorted in place: %s", got)
	}
}

func TestQuotaWindowsListEveryWindowWithItsAgent(t *testing.T) {
	windows := quotaWindowsOf()
	limits := []agents.RateSnapshot{
		{PluginID: testPlugin, AgentID: "alpha", Windows: windows[:2]},
		{PluginID: testPlugin, AgentID: "beta", Windows: windows[2:5]},
	}
	list := func(by quotaSort) string {
		var out []string
		for _, item := range quotaWindows(limits, by, testNow) {
			out = append(out, item.snapshot.AgentID[:1]+item.window.ID)
		}
		return strings.Join(out, " ")
	}
	if got := list(quotaSortReported); got != "aa ab bc bd be" {
		t.Fatalf("as reported: %s", got)
	}
	if got := list(quotaSortUsed); got != "bc bd aa ab be" {
		t.Fatalf("most used: %s", got)
	}
	if got := list(quotaSortReset); got != "bc aa bd ab be" {
		t.Fatalf("soonest reset: %s", got)
	}
}

func TestQuotaChoicesAreTheModelsOwn(t *testing.T) {
	m := newModel(testOptions(newFakeSource(), &hostLog{}), PageUsage, nil)
	defer m.close()
	if m.usage.quota != (quotaOptions{}) || m.usage.breakdown != breakdownCards {
		t.Fatalf("defaults = %+v, %v", m.usage.quota, m.usage.breakdown)
	}
	m.setQuotaGroup(quotaByWindow)
	m.setQuotaSort(quotaSortReset)
	m.setBreakdownMode(breakdownTable)
	if m.usage.quota != (quotaOptions{group: quotaByWindow, sort: quotaSortReset}) || m.usage.breakdown != breakdownTable {
		t.Fatalf("choices = %+v, %v", m.usage.quota, m.usage.breakdown)
	}
}

// The arrangement of the allowance cards and the view of the list of groups outlive the window, and
// the defaults are not written.
func TestUsageQuotaAndBreakdownChoicesReopenAsTheyWereLeft(t *testing.T) {
	dir := t.TempDir()
	first := openRemembering(t, dir, PageUsage)
	first.model.setQuotaGroup(quotaByWindow)
	first.model.setQuotaSort(quotaSortUsed)
	first.model.setBreakdownMode(breakdownTable)
	first.closed()
	first.model.running.Wait()

	second := openRemembering(t, dir, PageLast)
	t.Cleanup(func() {
		second.model.close()
		second.model.running.Wait()
	})
	got := &second.model.usage
	if got.quota != (quotaOptions{group: quotaByWindow, sort: quotaSortUsed}) || got.breakdown != breakdownTable {
		t.Fatalf("reopened with %+v and %v", got.quota, got.breakdown)
	}
}

func TestUsageQuotaAndBreakdownDefaultsAreNotWritten(t *testing.T) {
	m := newModel(testOptions(newFakeSource(), &hostLog{}), PageUsage, nil)
	defer m.close()
	written := func() string {
		data, err := json.Marshal(m.keptLayout(windowplace.Placement{}))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, key := range []string{"usageQuota", "usageBreakdown"} {
		if strings.Contains(written(), key) {
			t.Fatalf("a window with the defaults wrote %s", written())
		}
	}
	m.setQuotaGroup(quotaByWindow)
	m.setQuotaSort(quotaSortReset)
	m.setBreakdownMode(breakdownTable)
	for _, want := range []string{`"usageQuotaGroup":"window"`, `"usageQuotaSort":"reset"`, `"usageBreakdownView":"table"`} {
		if !strings.Contains(written(), want) {
			t.Fatalf("a changed choice was not written (%s): %s", want, written())
		}
	}
	// Going back to the defaults writes nothing again.
	m.setQuotaGroup(quotaByAgent)
	m.setQuotaSort(quotaSortReported)
	m.setBreakdownMode(breakdownCards)
	for _, key := range []string{"usageQuota", "usageBreakdown"} {
		if strings.Contains(written(), key) {
			t.Fatalf("a choice back at its default was written: %s", written())
		}
	}
}

// A name this release does not offer is ignored: the choice stays at its default.
func TestUsageLayoutIgnoresUnknownQuotaAndBreakdownNames(t *testing.T) {
	m := newModel(testOptions(newFakeSource(), &hostLog{}), PageUsage, nil)
	defer m.close()
	m.restoreLayout(windowLayout{usageLayout: usageLayout{QuotaGroup: "diagonal", QuotaSort: "random", BreakdownView: "chart"}})
	if m.usage.quota != (quotaOptions{}) || m.usage.breakdown != breakdownCards {
		t.Fatalf("restored %+v and %v from names it does not offer", m.usage.quota, m.usage.breakdown)
	}
}

// The columns of the table of groups go, the least needed first, as the page narrows, and the cost is
// there only when some request has a price.
func TestGroupColumnsDropTheLeastNeededFirst(t *testing.T) {
	for _, test := range []struct {
		room   float32
		priced bool
		want   []groupColumn
	}{
		{2000, true, []groupColumn{groupTokens, groupInput, groupCacheWrite, groupCacheRead, groupOutput, groupRequests, groupFailed, groupCost, groupSpeed, groupHitRate, groupShare}},
		{2000, false, []groupColumn{groupTokens, groupInput, groupCacheWrite, groupCacheRead, groupOutput, groupRequests, groupFailed, groupSpeed, groupHitRate, groupShare}},
		{900, true, []groupColumn{groupTokens, groupInput, groupCacheWrite, groupCacheRead, groupOutput, groupRequests, groupCost, groupHitRate, groupShare}},
		{600, true, []groupColumn{groupTokens, groupInput, groupCacheWrite, groupCacheRead, groupOutput, groupCost}},
		{400, true, []groupColumn{groupTokens, groupCost}},
		{0, true, []groupColumn{groupTokens, groupCost}},
	} {
		if got := groupColumns(test.room, test.priced); !reflect.DeepEqual(got, test.want) {
			t.Errorf("groupColumns(%v, %v) = %v, want %v", test.room, test.priced, got, test.want)
		}
	}
}
