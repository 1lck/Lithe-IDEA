package aiwindow

import (
	"math"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func openStoredWindow(t *testing.T, st *store.Store, page Page) (*window, *app.Driver) {
	t.Helper()
	w, _ := openScenario(t, i18n.English, false, page)
	w.ctrl.opts.Store = st
	w.model.opts.Store = st
	w.restore(w.model.loadLayout())
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	// Closing the driver schedules an async usage snapshot write; drop the store first so the
	// write never races t.TempDir cleanup after the test ends.
	t.Cleanup(func() { w.model.opts.Store = nil })
	settle(t, w.model)
	paint(t, driver)
	return w, driver
}

func TestUsageColumnResizeDragsAndPersistsAcrossReopen(t *testing.T) {
	st := store.At(t.TempDir())
	w, driver := openStoredWindow(t, st, PageUsage)
	w.model.showUsageTab(usageRequests)
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)

	// Locate the resize handle for the Cache Write column and drag it +40px wider.
	title := w.columnName(colCacheWrite)
	handleLabel := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.resizeColumn", map[string]string{"column": title})
	handle := mustHit(t, driver, handleLabel)
	startX := handle.Bounds.X + handle.Bounds.Width/2
	startY := handle.Bounds.Y + handle.Bounds.Height/2
	origWidth := columnSpecs[colCacheWrite].width

	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("Press: %v", err)
	}
	paint(t, driver)
	if err := driver.Move(startX+40, startY); err != nil {
		t.Fatalf("Move: %v", err)
	}
	paint(t, driver)
	if got := w.requestColumnWidth(colCacheWrite); got != origWidth+40 {
		t.Fatalf("live width while dragging = %v, want %v", got, origWidth+40)
	}
	if err := driver.Release(startX+40, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("Release: %v", err)
	}
	paint(t, driver)

	wantWidth := origWidth + 40
	if got := w.model.usage.requestColWidths[requestColumnKeys[colCacheWrite]]; got != wantWidth {
		t.Fatalf("saved requestColWidths[cacheWrite] = %v, want %v", got, wantWidth)
	}

	// Open a fresh window backed by the same store and verify the resized width is restored.
	w2, driver2 := openStoredWindow(t, st, PageUsage)
	w2.model.showUsageTab(usageRequests)
	settle(t, w2.model)
	paint(t, driver2)
	if got := w2.requestColumnWidth(colCacheWrite); got != wantWidth {
		t.Fatalf("restored requestColumnWidth(colCacheWrite) = %v, want %v", got, wantWidth)
	}
}

func TestUsageColumnWidthSanitizeBoundsAndUnknownKeys(t *testing.T) {
	w, _ := openScenario(t, i18n.English, false, PageUsage)
	m := w.model
	m.restoreLayout(windowLayout{usageLayout: usageLayout{
		RequestColumnWidths: map[string]float32{
			"cacheWrite": 10,                   // below min -> clamped
			"cacheRead":  9999,                 // above max -> clamped
			"input":      float32(math.NaN()),  // invalid -> dropped
			"output":     float32(math.Inf(1)), // invalid -> dropped
			"bogus":      120,                  // unknown -> dropped
		},
		BreakdownColumnWidths: map[string]float32{
			breakdownNameColKey: 220,
			"cacheWrite":        110,
			"unknown":           80,
		},
	}})

	if got := m.usage.requestColWidths["cacheWrite"]; got != minUsageColumnWidth {
		t.Fatalf("clamped min width = %v, want %v", got, minUsageColumnWidth)
	}
	if got := m.usage.requestColWidths["cacheRead"]; got != maxUsageColumnWidth {
		t.Fatalf("clamped max width = %v, want %v", got, maxUsageColumnWidth)
	}
	for _, k := range []string{"input", "output", "bogus"} {
		if _, ok := m.usage.requestColWidths[k]; ok {
			t.Fatalf("expected invalid/unknown request key %q to be dropped", k)
		}
	}
	if got := m.usage.breakdownColWidths[breakdownNameColKey]; got != 220 {
		t.Fatalf("breakdown name width = %v, want 220", got)
	}
	if got := m.usage.breakdownColWidths["cacheWrite"]; got != 110 {
		t.Fatalf("breakdown cacheWrite width = %v, want 110", got)
	}
	if _, ok := m.usage.breakdownColWidths["unknown"]; ok {
		t.Fatalf("expected unknown breakdown key to be dropped")
	}
}

func TestCallDetailSplits5mAnd1hCacheWrites(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageUsage)
	w.model.showUsageTab(usageRequests)
	settle(t, w.model)
	w5, w1 := uint64(509), uint64(1200)
	detail := agents.CallRow{
		Agent: alphaKey,
		Call: agents.CallRecord{
			Model: "claude-test",
			Tokens: agents.CallTokens{
				Input:        tokens(2),
				Output:       tokens(102),
				CacheRead:    tokens(110140),
				CacheWrite5m: &w5,
				CacheWrite1h: &w1,
			},
		},
	}
	w.model.usage.requests.detail = &detail
	paint(t, driver)
	paint(t, driver)

	var texts []string
	for _, item := range driver.Snapshot().Texts {
		texts = append(texts, item.Value)
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{
		i18n.Shared(w.lang, "desktop.aiWindow.usage.columnUncachedInput"),
		i18n.Shared(w.lang, "desktop.aiWindow.usage.columnCacheWrite5m"),
		i18n.Shared(w.lang, "desktop.aiWindow.usage.columnCacheWrite1h"),
		i18n.Shared(w.lang, "desktop.aiWindow.usage.cacheRead"),
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("call detail missing %q", want)
		}
	}
}
