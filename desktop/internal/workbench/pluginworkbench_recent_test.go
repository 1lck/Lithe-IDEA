package workbench

import (
	"context"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// A plugin's import goes through the same history queue and store as the
// window's own opens: a listed path keeps the newer time, the new path is
// added, and the answer names what was added.
func TestPluginImportRecentProjectsMergesThroughTheHistoryQueue(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	base := t.TempDir()
	known := welcomeRecentDir(t, base, "known")
	fresh := welcomeRecentDir(t, base, "fresh")
	h.seedRecent([]core.RecentProject{{Path: known, LastOpenedAt: 5000}})
	w := pluginWorkbench{app: h.app}

	result, err := callOnWindow(h, "import", func(ctx context.Context) (pluginservice.RecentProjectsImportResult, error) {
		return w.ImportRecentProjects(ctx, []pluginservice.RecentProjectEntry{
			{Path: known, LastOpenedAt: 1000},
			{Path: fresh, LastOpenedAt: 2000},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Added, []string{fresh}) || len(result.Removed) != 0 {
		t.Fatalf("result = %+v", result)
	}
	var entries []core.RecentProject
	if _, err := h.store.Load(recentFile, &entries); err != nil ||
		!slices.ContainsFunc(entries, func(e core.RecentProject) bool { return e.Path == known && e.LastOpenedAt == 5000 }) ||
		!slices.ContainsFunc(entries, func(e core.RecentProject) bool { return e.Path == fresh && e.LastOpenedAt == 2000 }) {
		t.Fatalf("stored = %+v, %v", entries, err)
	}
	h.settle()
	if !slices.ContainsFunc(h.app.recent, func(e core.RecentProject) bool { return e.Path == fresh }) {
		t.Fatalf("the welcome list did not refresh: %+v", h.app.recent)
	}
}

// A cancelled request answers with the cancellation and queues nothing.
func TestPluginImportRecentProjectsHonorsCancellation(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	w := pluginWorkbench{app: h.app}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := w.ImportRecentProjects(ctx, []pluginservice.RecentProjectEntry{{Path: "/projects/atlas", LastOpenedAt: 1}})
	if err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
