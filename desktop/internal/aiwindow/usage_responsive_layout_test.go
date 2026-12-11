package aiwindow

import (
	"math"
	"sort"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func textBoundsByValue(t *testing.T, driver *app.Driver, value string) gfx.Rect {
	t.Helper()
	for _, item := range driver.Snapshot().Texts {
		if item.Value == value {
			return item.Bounds
		}
	}
	t.Fatalf("no painted text %q", value)
	return gfx.Rect{}
}

func hitsByLabel(driver *app.Driver, label string) []gfx.Hit {
	var matched []gfx.Hit
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label {
			matched = append(matched, hit)
		}
	}
	return matched
}

func firstHitByLabel(t *testing.T, driver *app.Driver, label string) gfx.Hit {
	t.Helper()
	hits := hitsByLabel(driver, label)
	if len(hits) == 0 {
		t.Fatalf("no control hit %q", label)
	}
	return hits[0]
}

// TestUsageOverviewResponsiveWideAndNarrowLayouts verifies that the Usage Overview
// switches between side-by-side wide layout and stacked narrow layout at breakdownWideWidth
// for the breakdown/speed cards, breakdown table/speed card, ranking cards, and allowance
// window cards.
func TestUsageOverviewResponsiveWideAndNarrowLayouts(t *testing.T) {
	w, driver, log := usageWindowOver(t, newFakeSource())
	lowerUsage(w.model)
	settle(t, w.model)

	chartLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.tokens") + " · " + i18n.Shared(i18n.English, "desktop.aiWindow.usage.granularityDay")
	tableLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.breakdownTable")
	speedTitle := i18n.Shared(i18n.English, "desktop.aiWindow.usage.speedRankTitle")
	projectsTitle := i18n.Shared(i18n.English, "desktop.aiWindow.usage.projectsTitle")
	sessionsTitle := i18n.Shared(i18n.English, "desktop.aiWindow.usage.topSessionsTitle")
	refreshLabel := i18n.Shared(i18n.English, "desktop.aiWindow.usage.refreshAllowance")

	repaintTwice := func(height, width int) {
		t.Helper()
		if err := driver.Resize(width, height); err != nil {
			t.Fatal(err)
		}
		// Container breakpoints settle on the second paint after a size or layout change.
		paint(t, driver)
		paint(t, driver)
	}

	// Wide window (1180px -> page width 923 >= breakdownWideWidth 860):
	// breakdown beside chart, projects beside costliest sessions, table beside speed, and
	// 3 allowance window cards per row.
	repaintTwice(2700, windowWidth)

	chartHit := firstHitByLabel(t, driver, chartLabel)
	breakdownSwitchHit := firstHitByLabel(t, driver, tableLabel)
	modelRowHit := firstHitByLabel(t, driver, "test-model-small")
	if breakdownSwitchHit.Bounds.X < chartHit.Bounds.X+chartHit.Bounds.Width-1 ||
		breakdownSwitchHit.Bounds.Y >= chartHit.Bounds.Y+chartHit.Bounds.Height {
		t.Fatalf("wide breakdownCard should sit beside chart: chart=%+v switch=%+v", chartHit.Bounds, breakdownSwitchHit.Bounds)
	}
	if modelRowHit.Bounds.X < chartHit.Bounds.X+chartHit.Bounds.Width-1 {
		t.Fatalf("wide breakdown model row should sit beside chart: chart=%+v model=%+v", chartHit.Bounds, modelRowHit.Bounds)
	}

	projectsRect := textBoundsByValue(t, driver, projectsTitle)
	sessionsRect := textBoundsByValue(t, driver, sessionsTitle)
	if math.Abs(float64(projectsRect.Y-sessionsRect.Y)) >= 12 || sessionsRect.X <= projectsRect.X+200 {
		t.Fatalf("wide rankCards should sit side by side: projects=%+v sessions=%+v", projectsRect, sessionsRect)
	}

	w.model.setBreakdownMode(breakdownTable)
	w.model.setQuotaGroup(quotaByWindow)
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)

	tableSwitchHit := firstHitByLabel(t, driver, tableLabel)
	speedRect := textBoundsByValue(t, driver, speedTitle)
	if speedRect.X <= tableSwitchHit.Bounds.X+20 || math.Abs(float64(speedRect.Y-tableSwitchHit.Bounds.Y)) >= 40 {
		t.Fatalf("wide breakdownTable should have speedCard beside it: tableSwitch=%+v speed=%+v", tableSwitchHit.Bounds, speedRect)
	}

	refreshHits := hitsByLabel(driver, refreshLabel)
	if len(refreshHits) != 5 {
		t.Fatalf("got %d window card refresh hits, want 5", len(refreshHits))
	}
	sort.Slice(refreshHits, func(i, j int) bool {
		if math.Abs(float64(refreshHits[i].Bounds.Y-refreshHits[j].Bounds.Y)) > 4 {
			return refreshHits[i].Bounds.Y < refreshHits[j].Bounds.Y
		}
		return refreshHits[i].Bounds.X < refreshHits[j].Bounds.X
	})
	row0Y := refreshHits[0].Bounds.Y
	if math.Abs(float64(refreshHits[1].Bounds.Y-row0Y)) > 4 ||
		math.Abs(float64(refreshHits[2].Bounds.Y-row0Y)) > 4 ||
		refreshHits[3].Bounds.Y <= row0Y+40 ||
		math.Abs(float64(refreshHits[4].Bounds.Y-refreshHits[3].Bounds.Y)) > 4 {
		t.Fatalf("wide windowCards should place 3 cards on row 0 and 2 on row 1: %+v", []gfx.Rect{
			refreshHits[0].Bounds, refreshHits[1].Bounds, refreshHits[2].Bounds, refreshHits[3].Bounds, refreshHits[4].Bounds,
		})
	}

	// Narrow window (900px -> page width 643 < breakdownWideWidth 860):
	// all three sections stack vertically and windowCards place 2 cards per row.
	w.model.setBreakdownMode(breakdownCards)
	settle(t, w.model)
	repaintTwice(3600, windowMinWidth)

	chartHit = firstHitByLabel(t, driver, chartLabel)
	breakdownSwitchHit = firstHitByLabel(t, driver, tableLabel)
	if breakdownSwitchHit.Bounds.Y < chartHit.Bounds.Y+chartHit.Bounds.Height-1 ||
		breakdownSwitchHit.Bounds.X >= chartHit.Bounds.X+chartHit.Bounds.Width {
		t.Fatalf("narrow breakdownCard should stack below chart: chart=%+v switch=%+v", chartHit.Bounds, breakdownSwitchHit.Bounds)
	}

	projectsRect = textBoundsByValue(t, driver, projectsTitle)
	sessionsRect = textBoundsByValue(t, driver, sessionsTitle)
	if sessionsRect.Y <= projectsRect.Y+40 || math.Abs(float64(sessionsRect.X-projectsRect.X)) >= 12 {
		t.Fatalf("narrow rankCards should stack vertically: projects=%+v sessions=%+v", projectsRect, sessionsRect)
	}

	refreshHits = hitsByLabel(driver, refreshLabel)
	if len(refreshHits) != 5 {
		t.Fatalf("got %d narrow window card refresh hits, want 5", len(refreshHits))
	}
	sort.Slice(refreshHits, func(i, j int) bool {
		if math.Abs(float64(refreshHits[i].Bounds.Y-refreshHits[j].Bounds.Y)) > 4 {
			return refreshHits[i].Bounds.Y < refreshHits[j].Bounds.Y
		}
		return refreshHits[i].Bounds.X < refreshHits[j].Bounds.X
	})
	narrowRow0Y := refreshHits[0].Bounds.Y
	if math.Abs(float64(refreshHits[1].Bounds.Y-narrowRow0Y)) > 4 ||
		refreshHits[2].Bounds.Y <= narrowRow0Y+40 ||
		math.Abs(float64(refreshHits[3].Bounds.Y-refreshHits[2].Bounds.Y)) > 4 ||
		refreshHits[4].Bounds.Y <= refreshHits[2].Bounds.Y+40 {
		t.Fatalf("narrow windowCards should lay out 2+2+1 rows: %+v", []gfx.Rect{
			refreshHits[0].Bounds, refreshHits[1].Bounds, refreshHits[2].Bounds, refreshHits[3].Bounds, refreshHits[4].Bounds,
		})
	}

	w.model.setBreakdownMode(breakdownTable)
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)

	tableSwitchHit = firstHitByLabel(t, driver, tableLabel)
	speedRect = textBoundsByValue(t, driver, speedTitle)
	if speedRect.Y <= tableSwitchHit.Bounds.Y+40 {
		t.Fatalf("narrow breakdownTable should stack speedCard below it: tableSwitch=%+v speed=%+v", tableSwitchHit.Bounds, speedRect)
	}

	// Resizing back to wide restores side-by-side layout.
	w.model.setBreakdownMode(breakdownCards)
	settle(t, w.model)
	repaintTwice(2700, windowWidth)

	chartHit = firstHitByLabel(t, driver, chartLabel)
	breakdownSwitchHit = firstHitByLabel(t, driver, tableLabel)
	if breakdownSwitchHit.Bounds.X < chartHit.Bounds.X+chartHit.Bounds.Width-1 {
		t.Fatalf("restored wide window did not move breakdownCard back beside chart: chart=%+v switch=%+v", chartHit.Bounds, breakdownSwitchHit.Bounds)
	}
	projectsRect = textBoundsByValue(t, driver, projectsTitle)
	sessionsRect = textBoundsByValue(t, driver, sessionsTitle)
	if math.Abs(float64(projectsRect.Y-sessionsRect.Y)) >= 12 || sessionsRect.X <= projectsRect.X+200 {
		t.Fatalf("restored wide window did not move rankCards side by side: projects=%+v sessions=%+v", projectsRect, sessionsRect)
	}
	if len(log.failures) != 0 {
		t.Fatalf("unexpected call failures: %v", log.failures)
	}
}
