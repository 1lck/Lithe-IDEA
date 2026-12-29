package workbench

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// list projects a remote entry to its display name only, never the connection
// route, and reports the capacity and default.
func TestPluginRecentProjectsListHidesRemoteConnectionInfo(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	fingerprint := strings.Repeat("a", 64)
	remote := &core.RecentRemoteProject{
		ConnectionID: "conn", Name: "dev-box", Folder: "/srv/code",
		SSHConnectionID: "conn", SSHTargetFingerprint: fingerprint,
	}
	remoteKey := "remote:ssh:4:conn" + fingerprint + "/srv/code"
	h.seedRecent([]core.RecentProject{
		{Path: "/projects/atlas", LastOpenedAt: 3, Pinned: true, Tags: []string{"work"}},
		{Path: remoteKey, LastOpenedAt: 2, Remote: remote},
	})
	w := pluginWorkbench{app: h.app}
	result, err := callOnWindow(h, "list", func(ctx context.Context) (pluginservice.RecentProjectsListResult, error) {
		return w.RecentProjectsList(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Capacity != 20 || result.DefaultCapacity != 20 || len(result.Entries) != 2 {
		t.Fatalf("result = %+v", result)
	}
	var remoteView *pluginservice.RecentProjectView
	for i := range result.Entries {
		if result.Entries[i].Remote != nil {
			remoteView = &result.Entries[i]
		}
	}
	if remoteView == nil || remoteView.Remote.Name != "dev-box" {
		t.Fatalf("remote view = %+v", remoteView)
	}
	encoded, _ := json.Marshal(result)
	// The path is Core's opaque remote identity (the key remove/setPinned/setTags
	// use); what must not leak are the structured connection fields.
	for _, field := range []string{"connectionId", "sshConnectionId", "sshTargetFingerprint", "wsl", "container", "folder"} {
		if strings.Contains(string(encoded), field) {
			t.Fatalf("list leaks connection field %q: %s", field, encoded)
		}
	}
}

// A dryRun edit computes added/removed without saving; a real edit persists.
func TestPluginRecentProjectsEditDryRunDoesNotPersist(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	base := t.TempDir()
	fresh := welcomeRecentDir(t, base, "fresh")
	w := pluginWorkbench{app: h.app}
	operationsBytes, err := json.Marshal([]map[string]any{{
		"op": "upsert",
		"entries": []map[string]any{{
			"path":         fresh,
			"lastOpenedAt": 2000,
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	operations := json.RawMessage(operationsBytes)

	preview, err := callOnWindow(h, "dryRun", func(ctx context.Context) (pluginservice.RecentProjectsChangeResult, error) {
		return w.RecentProjectsEdit(ctx, operations, true)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(preview.Added, []string{fresh}) {
		t.Fatalf("preview = %+v", preview)
	}
	var entries []core.RecentProject
	if found, _ := h.store.Load(recentFile, &entries); found && len(entries) != 0 {
		t.Fatalf("a dryRun persisted: %+v", entries)
	}

	applied, err := callOnWindow(h, "edit", func(ctx context.Context) (pluginservice.RecentProjectsChangeResult, error) {
		return w.RecentProjectsEdit(ctx, operations, false)
	})
	if err != nil || !slices.Equal(applied.Added, []string{fresh}) {
		t.Fatalf("applied = %+v, %v", applied, err)
	}
	if _, err := h.store.Load(recentFile, &entries); err != nil ||
		!slices.ContainsFunc(entries, func(e core.RecentProject) bool { return e.Path == fresh && e.LastOpenedAt == 2000 }) {
		t.Fatalf("stored = %+v, %v", entries, err)
	}
}

// Lowering the capacity trims unpinned projects beyond it and keeps pinned ones,
// and persists the new limit.
func TestPluginRecentProjectsSetCapacityTrimsUnpinnedAndKeepsPinned(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	base := t.TempDir()
	pinned := welcomeRecentDir(t, base, "pinned")
	var seed []core.RecentProject
	seed = append(seed, core.RecentProject{Path: pinned, LastOpenedAt: 1, Pinned: true})
	for i := 0; i < 5; i++ {
		seed = append(seed, core.RecentProject{Path: welcomeRecentDir(t, base, string(rune('a'+i))), LastOpenedAt: int64(10 + i)})
	}
	h.seedRecent(seed)
	w := pluginWorkbench{app: h.app}
	result, err := callOnWindow(h, "setCapacity", func(ctx context.Context) (pluginservice.RecentProjectsCapacityResult, error) {
		return w.RecentProjectsSetCapacity(ctx, 2, false)
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Capacity != 2 || len(result.Removed) != 3 {
		t.Fatalf("result = %+v", result)
	}
	var entries []core.RecentProject
	if _, err := h.store.Load(recentFile, &entries); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(e core.RecentProject) bool { return e.Path == pinned }) {
		t.Fatalf("a pinned project was trimmed: %+v", entries)
	}
	unpinned := 0
	for _, e := range entries {
		if !e.Pinned {
			unpinned++
		}
	}
	if unpinned != 2 {
		t.Fatalf("unpinned = %d, want 2: %+v", unpinned, entries)
	}
	if h.app.settings.RecentProjectCapacity == nil || *h.app.settings.RecentProjectCapacity != 2 {
		t.Fatalf("capacity not persisted: %v", h.app.settings.RecentProjectCapacity)
	}
}

// A cancelled request answers with the cancellation. Work already queued is not
// undone (the merge still lands), which the interface comment documents.
func TestPluginRecentProjectsHonorsCancellation(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	w := pluginWorkbench{app: h.app}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := w.RecentProjectsEdit(ctx, json.RawMessage(`[{"op":"remove","paths":["/projects/atlas"]}]`), false)
	if err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
