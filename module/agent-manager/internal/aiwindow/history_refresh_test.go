package aiwindow

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func TestHistoryRefreshWaitsForSyncAndPreservesTheCurrentPage(t *testing.T) {
	w, _ := openScenario(t, i18n.English, false, PageUsage)
	m, c := w.model, w.ctrl
	c.current, m.cache = w, c.usage
	requests := 0
	m.opts.SyncRecords = func() { requests++ }
	m.start()
	settle(t, m)
	m.showUsageTab(usageRequests)
	settle(t, m)
	m.usage.requests.fromSnapshot = true
	m.show(PageSessions)
	settle(t, m)
	source := m.opts.Source.(*fakeSource)
	before := m.sessions.list.Total
	m.refresh()
	m.refresh()
	if requests != 1 || !m.busy() || m.sessions.loading {
		t.Fatalf("refresh requests = %d, busy = %v, listed before sync = %v", requests, m.busy(), m.sessions.loading)
	}
	// The user can switch tabs before the source finishes, and a partial failure
	// should still show data imported by the other sources.
	m.show(PageUsage)
	source.mu.Lock()
	source.sessions = append(source.sessions, agents.RecordedSession{Agent: betaKey, SessionID: "backfill", Cwd: testHome})
	source.calls = nil
	source.mu.Unlock()
	c.RecordsSynced(true, true, context.DeadlineExceeded)
	settle(t, m)
	if m.page != PageUsage || m.busy() || m.usage.requests.list.Total != 0 || m.usage.requests.fromSnapshot {
		t.Fatalf("after sync: page %v, busy %v, requests %d", m.page, m.busy(), m.usage.requests.list.Total)
	}
	m.show(PageSessions)
	settle(t, m)
	if got := m.sessions.list.Total; got != before+1 || requests != 1 {
		t.Fatalf("after sync: sessions %d, want %d, syncs %d", got, before+1, requests)
	}
}

func TestHistoryRefreshInvalidatesClosedWindowCache(t *testing.T) {
	c := NewController(WindowOptions{})
	c.usage.overview.put(period7d, testNow, overviewContent{calls: 3})
	c.RecordsSynced(false, true, nil)
	if _, ok := c.usage.overview.get(period7d, testNow); ok {
		t.Fatal("closed window kept old usage after sync")
	}
}

// A gateway import can add or replace calls older than the last call in the snapshot.
func TestHistoryRefreshRecountsBeforeSnapshotWatermark(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	o := &m.usage.overview
	before := o.calls
	if before == 0 || o.coveredUntilMs == 0 {
		t.Fatal("expected a populated usage snapshot")
	}
	o.fromSnapshot = true
	source.mu.Lock()
	older := source.calls[0]
	older.Call.Key = "history-import"
	older.Call.StartedAtMs = o.coveredUntilMs - 1
	source.calls = append(source.calls, older)
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	if o.calls != before+1 {
		t.Fatalf("refresh counted %d calls, want %d including the backfill", o.calls, before+1)
	}
}
