package aiwindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func waitForSnapshotFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for async snapshot file %q", path)
}

func TestUsageSnapshotPersistsAsyncOnCloseAndRestoresIncrementalReads(t *testing.T) {
	dir := t.TempDir()
	st := store.At(dir)

	w, _ := openScenario(t, i18n.English, false, PageUsage)
	clock := w.model.now()
	w.ctrl.opts.Store = st
	w.model.opts.Store = st
	w.model.start()
	settle(t, w.model)

	// Load requests tab as well so both overview and requests caches are populated.
	w.model.showUsageTab(usageRequests)
	settle(t, w.model)

	initialCalls := w.model.usage.overview.calls
	initialWatermark := w.model.usage.overview.coveredUntilMs
	if initialCalls == 0 || initialWatermark == 0 {
		t.Fatalf("expected populated overview before snapshot: calls=%d watermark=%d", initialCalls, initialWatermark)
	}

	// Trigger async snapshot write on close and wait for the file to appear.
	w.model.saveUsageSnapshotAsync()
	snapPath := filepath.Join(dir, usageSnapshotFile)
	waitForSnapshotFile(t, snapPath)

	// Verify PromptPreview is stripped before writing to disk.
	var persisted usageSnapshot
	found, err := st.Load(usageSnapshotFile, &persisted)
	if err != nil || !found {
		t.Fatalf("load persisted snapshot: found=%v err=%v", found, err)
	}
	for _, req := range persisted.Requests {
		for _, row := range req.List.Calls {
			if row.PromptPreview != "" {
				t.Fatalf("persisted snapshot leaked PromptPreview %q", row.PromptPreview)
			}
		}
	}

	// Simulate reopening the window 2 minutes later (past usageFreshFor, same calendar day) on a
	// fresh controller with empty in-memory cache and one new unmarked call after initialWatermark.
	later := clock.Add(2 * time.Minute)
	w2, _ := openScenario(t, i18n.English, false, PageUsage)
	w2.ctrl.opts.Store = st
	w2.model.opts.Store = st
	w2.model.opts.Now = func() time.Time { return later }

	source := w2.model.opts.Source.(*fakeSource)
	newCallAt := initialWatermark + 5_000
	source.mu.Lock()
	source.calls = append([]agents.CallRow{{
		Agent: alphaKey,
		Call: agents.CallRecord{
			SessionID:   "a-new",
			Key:         "new-1",
			StartedAtMs: newCallAt,
			Model:       "test-model-large",
			Tokens:      agents.CallTokens{Input: tokens(500), Output: tokens(100), CacheRead: tokens(2000)},
		},
		Cost: &agents.CallCost{USD: 0.05},
	}}, source.calls...)
	source.mu.Unlock()

	// Restore snapshot synchronously before starting loads: overview data is immediately available.
	w2.model.restoreUsageSnapshot()
	w2.model.restoreUsage(false)
	if w2.model.usage.overview.calls != initialCalls {
		t.Fatalf("restored overview calls = %d, want %d before refresh", w2.model.usage.overview.calls, initialCalls)
	}
	if w2.model.usage.overview.coveredUntilMs != initialWatermark {
		t.Fatalf("restored coveredUntilMs = %d, want %d", w2.model.usage.overview.coveredUntilMs, initialWatermark)
	}

	// Trigger incremental overview refresh and assert it only queried unmarked calls (> initialWatermark).
	w2.model.loadOverview()
	settle(t, w2.model)

	source.mu.Lock()
	var sawIncremental bool
	for _, q := range source.statsQueries {
		if q.Overview != nil && q.SinceMs == initialWatermark+1 {
			sawIncremental = true
			break
		}
	}
	source.mu.Unlock()
	if !sawIncremental {
		t.Fatalf("expected incremental overview query with SinceMs=%d, got %+v", initialWatermark+1, source.statsQueries)
	}
	if w2.model.usage.overview.calls != initialCalls+1 {
		t.Fatalf("merged overview calls = %d, want %d", w2.model.usage.overview.calls, initialCalls+1)
	}
	if w2.model.usage.overview.coveredUntilMs != newCallAt {
		t.Fatalf("advanced overview coveredUntilMs = %d, want %d", w2.model.usage.overview.coveredUntilMs, newCallAt)
	}

	// Also verify incremental requests refresh queries only unmarked calls and prepends the new one.
	w2.model.showUsageTab(usageRequests)
	settle(t, w2.model)
	source.mu.Lock()
	var sawIncCalls bool
	for _, q := range source.callsQueries {
		if q.SinceMs == initialWatermark+1 {
			sawIncCalls = true
			break
		}
	}
	source.mu.Unlock()
	if !sawIncCalls {
		t.Fatalf("expected incremental calls query with SinceMs=%d, got %+v", initialWatermark+1, source.callsQueries)
	}
	if len(w2.model.usage.requests.list.Calls) == 0 || w2.model.usage.requests.list.Calls[0].Call.Key != "new-1" {
		t.Fatalf("expected new unmarked call prepended to requests list")
	}
}

func TestUsageSnapshotIgnoresPreviousDayAndClearsOnReset(t *testing.T) {
	dir := t.TempDir()
	st := store.At(dir)

	w, _ := openScenario(t, i18n.English, false, PageUsage)
	day1 := w.model.now()
	day2 := day1.Add(24 * time.Hour) // next calendar day
	w.ctrl.opts.Store = st
	w.model.opts.Store = st
	w.model.start()
	settle(t, w.model)
	w.model.saveUsageSnapshotAsync()
	snapPath := filepath.Join(dir, usageSnapshotFile)
	waitForSnapshotFile(t, snapPath)

	// Next day ignores yesterday's snapshot.
	w2, _ := openScenario(t, i18n.English, false, PageUsage)
	w2.ctrl.opts.Store = st
	w2.model.opts.Store = st
	w2.model.opts.Now = func() time.Time { return day2 }
	w2.model.restoreUsageSnapshot()
	if _, ok := w2.model.cache.overview.get(period7d, day2); ok {
		t.Fatalf("expected previous-day snapshot to be ignored")
	}

	// Clearing snapshot deletes the file asynchronously.
	w.model.clearUsageSnapshotAsync()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(snapPath); os.IsNotExist(err) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected snapshot file %q to be deleted", snapPath)
}

func TestUsageSnapshotLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	st, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	w, _ := openScenario(t, i18n.English, false, PageUsage)
	w.ctrl.opts.Store = st
	w.model.opts.Store = st
	w.model.start()
	settle(t, w.model)
	w.model.saveUsageSnapshotAsync()
	snapPath := filepath.Join(st.Dir(), usageSnapshotFile)
	waitForSnapshotFile(t, snapPath)
	installedpackagetest.Outside(t, snapPath)
}
