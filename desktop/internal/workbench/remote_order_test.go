package workbench

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type remoteOrderTestKernel struct {
	*remoteHostKernel
	dirs       map[string]core.RemoteDirectory
	readCalls  atomic.Int32
	orderCalls atomic.Int32
	statCalls  atomic.Int32
	readDirFn  func(ctx context.Context, session, dir string) (core.RemoteDirectory, error)
	orderFn    func(ctx context.Context, entries []core.WorkspaceOrderEntry, directoriesFirst bool) ([]int, error)
}

func (k *remoteOrderTestKernel) RemoteReadDir(ctx context.Context, session string, dir string) (core.RemoteDirectory, error) {
	k.readCalls.Add(1)
	if k.readDirFn != nil {
		if listing, err := k.readDirFn(ctx, session, dir); listing.Entries != nil || err != nil {
			return listing, err
		}
	}
	if listing, ok := k.dirs[dir]; ok {
		return listing, nil
	}
	return k.remoteHostKernel.RemoteReadDir(ctx, session, dir)
}

func (k *remoteOrderTestKernel) RemoteStat(ctx context.Context, session, hostPath string) (core.RemoteFileMetadata, error) {
	k.statCalls.Add(1)
	return k.remoteHostKernel.RemoteStat(ctx, session, hostPath)
}

func (k *remoteOrderTestKernel) OrderWorkspaceEntries(ctx context.Context, entries []core.WorkspaceOrderEntry, directoriesFirst bool) ([]int, error) {
	k.orderCalls.Add(1)
	if k.orderFn != nil {
		return k.orderFn(ctx, entries, directoriesFirst)
	}
	return k.remoteHostKernel.OrderWorkspaceEntries(ctx, entries, directoriesFirst)
}

func TestRemoteBrowserAndHostFilesOrder(t *testing.T) {
	mixed := core.RemoteDirectory{
		Entries: []core.RemoteDirectoryEntry{
			{Name: "part10", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: "alpha", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: "part2", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: "Alpha", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: ".cache10", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: ".cache2", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: "v0.1.12.md", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "b.txt", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "v0.1.4.md", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "TEMPLATE.md", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "B.txt", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "v0.2.0.md", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "v0.1.13.md", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: ".env10", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: ".env2", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
		},
	}

	h, base, _, _ := remoteWorkspaceHarness(t)
	k := &remoteOrderTestKernel{
		remoteHostKernel: base,
		dirs: map[string]core.RemoteDirectory{
			remoteTestHome + "/mixed": mixed,
		},
	}
	h.app.kernel = k

	b := h.connectAndBrowse(t)
	h.app.listRemoteFolder(remoteTestHome + "/mixed")
	h.await("mixed folder listing", func() bool { return !b.loading && b.dir == remoteTestHome+"/mixed" })
	h.settle()

	wantFolders := []string{"Alpha", "alpha", "part2", "part10", ".cache2", ".cache10"}
	wantFiles := []string{"B.txt", "b.txt", "TEMPLATE.md", "v0.1.4.md", "v0.1.12.md", "v0.1.13.md", "v0.2.0.md", ".env2", ".env10"}
	if !slices.Equal(b.folders, wantFolders) {
		t.Fatalf("browser folders = %q, want %q", b.folders, wantFolders)
	}
	if !slices.Equal(b.files, wantFiles) {
		t.Fatalf("browser files = %q, want %q", b.files, wantFiles)
	}

	// Open the project workspace and verify Open File on Host uses the same Core natural order.
	h.app.listRemoteFolder(remoteTestHome)
	h.await("home folder listing", func() bool { return !b.loading && b.dir == remoteTestHome })
	h.settle()
	p := h.openBrowsedProject(t, b)
	f := h.openHostFilesFromMenu(t, p)
	f.query.SetText("~/mixed/")
	h.redraw()
	h.await("host files mixed listing", func() bool { return !f.loading && f.dir == remoteTestHome+"/mixed" })
	h.settle()

	wantVisible := []string{"Alpha/", "alpha/", "part2/", "part10/", "B.txt", "b.txt", "TEMPLATE.md", "v0.1.4.md", "v0.1.12.md", "v0.1.13.md", "v0.2.0.md"}
	if got := remoteHostRowNames(f); !slices.Equal(got, wantVisible) {
		t.Fatalf("host files visible rows = %q, want %q", got, wantVisible)
	}
	h.typeText(".")
	wantHidden := []string{".cache2/", ".cache10/", ".env2", ".env10"}
	if got := remoteHostRowNames(f); !slices.Equal(got, wantHidden) {
		t.Fatalf("host files hidden rows = %q, want %q", got, wantHidden)
	}
}

func orderLogEvents(t *testing.T, logger *treeRecordingLog, event, operation string) []core.LogEvent {
	t.Helper()
	logger.mu.Lock()
	defer logger.mu.Unlock()
	var matched []core.LogEvent
	for _, ev := range logger.events {
		if ev.Event == event && ev.Fields["operation"] == operation {
			matched = append(matched, ev)
		}
		encoded := fmt.Sprint(ev.Fields)
		if strings.Contains(encoded, "/secret/host/path") || strings.Contains(encoded, remoteTestHost) {
			t.Fatalf("log leaked remote detail: %+v", ev)
		}
	}
	return matched
}

func TestRemoteOrderFallbackLogsRedactedAndHandlesEmpty(t *testing.T) {
	listing := core.RemoteDirectory{
		Entries: []core.RemoteDirectoryEntry{
			{Name: ".hidden-z", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: "dir-z", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: ".hidden-a", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: "dir-b", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: ".env-z", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "file-z", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: ".env-a", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "file-a", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
		},
	}
	wantFallbackFolders := []string{"dir-z", "dir-b", ".hidden-z", ".hidden-a"}
	wantFallbackFiles := []string{"file-z", "file-a", ".env-z", ".env-a"}
	wantFallbackVisible := []string{"dir-z/", "dir-b/", "file-z", "file-a"}
	wantFallbackHidden := []string{".hidden-z/", ".hidden-a/", ".env-z", ".env-a"}

	t.Run("error falls back and redacts", func(t *testing.T) {
		h, base, _, logger := remoteWorkspaceHarness(t)
		k := &remoteOrderTestKernel{
			remoteHostKernel: base,
			dirs:             map[string]core.RemoteDirectory{remoteTestHome + "/fail": listing},
			orderFn: func(context.Context, []core.WorkspaceOrderEntry, bool) ([]int, error) {
				return nil, &core.Error{
					Command: "workspace.orderEntries",
					Code:    core.CodeInvalidRequest,
					Message: "too many entries /secret/host/path on " + remoteTestHost,
				}
			},
		}
		h.app.kernel = k
		b := h.connectAndBrowse(t)
		before := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
		beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))
		h.app.listRemoteFolder(remoteTestHome + "/fail")
		h.await("fallback browser listing", func() bool { return !b.loading && b.dir == remoteTestHome+"/fail" })
		h.settle()
		if b.readErr != "" {
			t.Fatalf("browser readErr = %q, want fallback listing", b.readErr)
		}
		if !slices.Equal(b.folders, wantFallbackFolders) || !slices.Equal(b.files, wantFallbackFiles) {
			t.Fatalf("browser fallback folders=%q files=%q, want %q / %q", b.folders, b.files, wantFallbackFolders, wantFallbackFiles)
		}
		events := orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")
		if len(events) != before+1 {
			t.Fatalf("browser remote_order_entries delta = %d, want 1", len(events)-before)
		}
		if got := fmt.Sprint(events[len(events)-1].Fields["error"]); !strings.Contains(got, "workspace.orderEntries") || !strings.Contains(got, string(core.CodeInvalidRequest)) {
			t.Fatalf("browser log error = %q, want workspace.orderEntries and %s", got, core.CodeInvalidRequest)
		}
		if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
			t.Fatalf("browser remote_read_dir delta = %d, want 0", got-beforeRead)
		}

		h.app.listRemoteFolder(remoteTestHome)
		h.await("home listing", func() bool { return !b.loading && b.dir == remoteTestHome })
		h.settle()
		p := h.openBrowsedProject(t, b)
		f := h.openHostFilesFromMenu(t, p)
		beforeHost := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
		beforeHostRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))
		f.query.SetText("~/fail/")
		h.redraw()
		h.await("fallback host listing", func() bool { return !f.loading && f.dir == remoteTestHome+"/fail" })
		h.settle()
		if f.readErr != "" {
			t.Fatalf("host files readErr = %q, want fallback listing", f.readErr)
		}
		if got := remoteHostRowNames(f); !slices.Equal(got, wantFallbackVisible) {
			t.Fatalf("host files fallback visible = %q, want %q", got, wantFallbackVisible)
		}
		h.typeText(".")
		if got := remoteHostRowNames(f); !slices.Equal(got, wantFallbackHidden) {
			t.Fatalf("host files fallback hidden = %q, want %q", got, wantFallbackHidden)
		}
		hostEvents := orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")
		if len(hostEvents) != beforeHost+1 {
			t.Fatalf("host files remote_order_entries delta = %d, want 1", len(hostEvents)-beforeHost)
		}
		if got := fmt.Sprint(hostEvents[len(hostEvents)-1].Fields["error"]); !strings.Contains(got, "workspace.orderEntries") || !strings.Contains(got, string(core.CodeInvalidRequest)) {
			t.Fatalf("host files log error = %q, want workspace.orderEntries and %s", got, core.CodeInvalidRequest)
		}
		if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeHostRead {
			t.Fatalf("host files remote_read_dir delta = %d, want 0", got-beforeHostRead)
		}
	})

	t.Run("deadline exceeded logs remote_order_entries", func(t *testing.T) {
		h, base, _, logger := remoteWorkspaceHarness(t)
		k := &remoteOrderTestKernel{
			remoteHostKernel: base,
			dirs:             map[string]core.RemoteDirectory{remoteTestHome + "/timeout": listing},
			orderFn: func(context.Context, []core.WorkspaceOrderEntry, bool) ([]int, error) {
				return nil, context.DeadlineExceeded
			},
		}
		h.app.kernel = k
		b := h.connectAndBrowse(t)
		before := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
		h.app.listRemoteFolder(remoteTestHome + "/timeout")
		h.await("timeout browser listing", func() bool { return !b.loading && b.dir == remoteTestHome+"/timeout" })
		h.settle()
		if !slices.Equal(b.folders, wantFallbackFolders) || !slices.Equal(b.files, wantFallbackFiles) {
			t.Fatalf("timeout browser fallback folders=%q files=%q", b.folders, b.files)
		}
		timeoutEvents := orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")
		if len(timeoutEvents) != before+1 {
			t.Fatalf("timeout browser remote_order_entries delta = %d, want 1", len(timeoutEvents)-before)
		}
		if got := fmt.Sprint(timeoutEvents[len(timeoutEvents)-1].Fields["error"]); !strings.Contains(got, "deadline exceeded") {
			t.Fatalf("timeout browser log error = %q, want deadline exceeded", got)
		}

		h.app.listRemoteFolder(remoteTestHome)
		h.await("home listing", func() bool { return !b.loading && b.dir == remoteTestHome })
		h.settle()
		p := h.openBrowsedProject(t, b)
		f := h.openHostFilesFromMenu(t, p)
		beforeHost := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
		f.query.SetText("~/timeout/")
		h.redraw()
		h.await("timeout host listing", func() bool { return !f.loading && f.dir == remoteTestHome+"/timeout" })
		h.settle()
		if got := remoteHostRowNames(f); !slices.Equal(got, wantFallbackVisible) {
			t.Fatalf("timeout host files fallback visible = %q, want %q", got, wantFallbackVisible)
		}
		hostTimeoutEvents := orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")
		if len(hostTimeoutEvents) != beforeHost+1 {
			t.Fatalf("timeout host files remote_order_entries delta = %d, want 1", len(hostTimeoutEvents)-beforeHost)
		}
		if got := fmt.Sprint(hostTimeoutEvents[len(hostTimeoutEvents)-1].Fields["error"]); !strings.Contains(got, "deadline exceeded") {
			t.Fatalf("timeout host files log error = %q, want deadline exceeded", got)
		}
	})

	t.Run("invalid permutations fall back without panicking", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			order []int
		}{
			{"short", []int{0, 1}},
			{"negative", []int{-1, 1, 2, 3, 4, 5, 6, 7}},
			{"duplicate", []int{0, 0, 2, 3, 4, 5, 6, 7}},
			{"out of range", []int{0, 1, 2, 3, 4, 5, 6, 9}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h, base, _, logger := remoteWorkspaceHarness(t)
				k := &remoteOrderTestKernel{
					remoteHostKernel: base,
					dirs:             map[string]core.RemoteDirectory{remoteTestHome + "/bad": listing},
					orderFn: func(context.Context, []core.WorkspaceOrderEntry, bool) ([]int, error) {
						return tc.order, nil
					},
				}
				h.app.kernel = k
				b := h.connectAndBrowse(t)
				before := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
				h.app.listRemoteFolder(remoteTestHome + "/bad")
				h.await("bad permutation listing", func() bool { return !b.loading && b.dir == remoteTestHome+"/bad" })
				h.settle()
				if !slices.Equal(b.folders, wantFallbackFolders) || !slices.Equal(b.files, wantFallbackFiles) {
					t.Fatalf("browser fallback folders=%q files=%q, want %q / %q", b.folders, b.files, wantFallbackFolders, wantFallbackFiles)
				}
				if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != before+1 {
					t.Fatalf("bad permutation remote_order_entries delta = %d, want 1", got-before)
				}
			})
		}
	})

	t.Run("empty directory skips orderEntries", func(t *testing.T) {
		h, base, _, _ := remoteWorkspaceHarness(t)
		k := &remoteOrderTestKernel{
			remoteHostKernel: base,
			dirs:             map[string]core.RemoteDirectory{remoteTestHome + "/empty": {}},
		}
		h.app.kernel = k
		b := h.connectAndBrowse(t)
		before := k.orderCalls.Load()
		h.app.listRemoteFolder(remoteTestHome + "/empty")
		h.await("empty browser listing", func() bool { return !b.loading && b.dir == remoteTestHome+"/empty" })
		h.settle()
		if len(b.folders) != 0 || len(b.files) != 0 {
			t.Fatalf("empty listing got folders=%q files=%q", b.folders, b.files)
		}
		if got := k.orderCalls.Load(); got != before {
			t.Fatalf("empty browser directory called OrderWorkspaceEntries %d times", got-before)
		}

		h.app.listRemoteFolder(remoteTestHome)
		h.await("home listing", func() bool { return !b.loading && b.dir == remoteTestHome })
		h.settle()
		p := h.openBrowsedProject(t, b)
		f := h.openHostFilesFromMenu(t, p)
		beforeHost := k.orderCalls.Load()
		f.query.SetText("~/empty/")
		h.redraw()
		h.await("empty host listing", func() bool { return !f.loading && f.dir == remoteTestHome+"/empty" })
		h.settle()
		if len(f.entries) != 0 || len(f.rows) != 0 {
			t.Fatalf("empty host listing got entries=%d rows=%d", len(f.entries), len(f.rows))
		}
		if got := k.orderCalls.Load(); got != beforeHost {
			t.Fatalf("empty host directory called OrderWorkspaceEntries %d times", got-beforeHost)
		}
	})
}

func TestRemoteOrderCancellationSkipsLoggingAndPreservesList(t *testing.T) {
	cancelCases := []struct {
		name string
		err  error
	}{
		{"context.Canceled", context.Canceled},
		{"core.CodeCancelled", &core.Error{Command: "workspace.orderEntries", Code: core.CodeCancelled, Message: "cancelled"}},
	}
	nonEmpty := core.RemoteDirectory{
		Entries: []core.RemoteDirectoryEntry{
			{Name: "other", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
		},
	}

	t.Run("browser", func(t *testing.T) {
		for _, tc := range cancelCases {
			t.Run("order/"+tc.name, func(t *testing.T) {
				h, base, _, logger := remoteWorkspaceHarness(t)
				k := &remoteOrderTestKernel{
					remoteHostKernel: base,
					dirs:             map[string]core.RemoteDirectory{remoteTestHome + "/cancel": nonEmpty},
				}
				h.app.kernel = k
				b := h.connectAndBrowse(t)
				wantFolders := slices.Clone(b.folders)
				wantFiles := slices.Clone(b.files)
				if len(wantFolders) == 0 || len(wantFiles) == 0 {
					t.Fatalf("expected non-empty initial browser list, got folders=%q files=%q", wantFolders, wantFiles)
				}
				k.orderFn = func(context.Context, []core.WorkspaceOrderEntry, bool) ([]int, error) {
					return nil, tc.err
				}
				beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
				beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))
				beforeOrderCalls := k.orderCalls.Load()
				beforeStats := k.statCalls.Load()

				h.app.listRemoteFolder(remoteTestHome + "/cancel")
				h.await("cancelled browser order", func() bool { return !b.loading && k.orderCalls.Load() > beforeOrderCalls })
				h.settle()
				if b.listCancel != nil || b.readErr != "" {
					t.Fatalf("listCancel=%v readErr=%q, want nil and empty", b.listCancel != nil, b.readErr)
				}
				if b.dir != remoteTestHome || b.path.Text() != remoteTestHome {
					t.Fatalf("cancelled order left dir=%q path=%q, want %q", b.dir, b.path.Text(), remoteTestHome)
				}
				if !slices.Equal(b.folders, wantFolders) || !slices.Equal(b.files, wantFiles) {
					t.Fatalf("cancelled order overwrote list: folders=%q files=%q, want %q / %q", b.folders, b.files, wantFolders, wantFiles)
				}
				if got := k.statCalls.Load(); got != beforeStats {
					t.Fatalf("cancelled order triggered %d RemoteStat calls, want 0", got-beforeStats)
				}
				if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
					t.Fatalf("cancelled order logged remote_order_entries delta=%d, want 0", got-beforeOrder)
				}
				if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
					t.Fatalf("cancelled order logged remote_read_dir delta=%d, want 0", got-beforeRead)
				}
			})

			t.Run("readDir/"+tc.name, func(t *testing.T) {
				h, base, _, logger := remoteWorkspaceHarness(t)
				k := &remoteOrderTestKernel{
					remoteHostKernel: base,
					readDirFn: func(_ context.Context, _, dir string) (core.RemoteDirectory, error) {
						if dir == remoteTestHome+"/cancel" {
							return core.RemoteDirectory{}, tc.err
						}
						return core.RemoteDirectory{}, nil
					},
				}
				h.app.kernel = k
				b := h.connectAndBrowse(t)
				wantFolders := slices.Clone(b.folders)
				wantFiles := slices.Clone(b.files)
				if len(wantFolders) == 0 || len(wantFiles) == 0 {
					t.Fatalf("expected non-empty initial browser list, got folders=%q files=%q", wantFolders, wantFiles)
				}
				beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
				beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))
				beforeReadCalls := k.readCalls.Load()
				beforeStats := k.statCalls.Load()

				h.app.listRemoteFolder(remoteTestHome + "/cancel")
				h.await("cancelled browser readDir", func() bool { return !b.loading && k.readCalls.Load() > beforeReadCalls })
				h.settle()
				if b.listCancel != nil || b.readErr != "" {
					t.Fatalf("listCancel=%v readErr=%q, want nil and empty", b.listCancel != nil, b.readErr)
				}
				if b.dir != remoteTestHome || b.path.Text() != remoteTestHome {
					t.Fatalf("cancelled readDir left dir=%q path=%q, want %q", b.dir, b.path.Text(), remoteTestHome)
				}
				if !slices.Equal(b.folders, wantFolders) || !slices.Equal(b.files, wantFiles) {
					t.Fatalf("cancelled readDir overwrote list: folders=%q files=%q, want %q / %q", b.folders, b.files, wantFolders, wantFiles)
				}
				if got := k.statCalls.Load(); got != beforeStats {
					t.Fatalf("cancelled readDir triggered %d RemoteStat calls, want 0", got-beforeStats)
				}
				if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
					t.Fatalf("cancelled readDir logged remote_order_entries delta=%d, want 0", got-beforeOrder)
				}
				if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
					t.Fatalf("cancelled readDir logged remote_read_dir delta=%d, want 0", got-beforeRead)
				}
			})
		}
	})

	t.Run("host files", func(t *testing.T) {
		for _, tc := range cancelCases {
			t.Run("direct/order/"+tc.name, func(t *testing.T) {
				h, base, _, logger := remoteWorkspaceHarness(t)
				k := &remoteOrderTestKernel{
					remoteHostKernel: base,
					dirs:             map[string]core.RemoteDirectory{remoteTestHome + "/cancel": nonEmpty},
				}
				h.app.kernel = k
				p := h.openRemoteTestProject(t)
				f := h.openHostFilesFromMenu(t, p)
				wantRows := remoteHostRowNames(f)
				if len(wantRows) == 0 {
					t.Fatal("expected non-empty initial host files list")
				}
				k.orderFn = func(context.Context, []core.WorkspaceOrderEntry, bool) ([]int, error) {
					return nil, tc.err
				}
				beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
				beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))
				beforeOrderCalls := k.orderCalls.Load()

				h.app.listRemoteHostFolder(p, remoteTestHome+"/cancel")
				h.await("cancelled host order", func() bool { return !f.loading && k.orderCalls.Load() > beforeOrderCalls })
				h.settle()
				if f.listCancel != nil || f.readErr != "" {
					t.Fatalf("listCancel=%v readErr=%q, want nil and empty", f.listCancel != nil, f.readErr)
				}
				if f.dir != remoteTestHome {
					t.Fatalf("cancelled host order left dir=%q, want %q", f.dir, remoteTestHome)
				}
				if got := remoteHostRowNames(f); !slices.Equal(got, wantRows) {
					t.Fatalf("cancelled host order overwrote rows: %q, want %q", got, wantRows)
				}
				if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
					t.Fatalf("cancelled host order logged remote_order_entries delta=%d, want 0", got-beforeOrder)
				}
				if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
					t.Fatalf("cancelled host order logged remote_read_dir delta=%d, want 0", got-beforeRead)
				}
			})

			t.Run("direct/readDir/"+tc.name, func(t *testing.T) {
				h, base, _, logger := remoteWorkspaceHarness(t)
				k := &remoteOrderTestKernel{
					remoteHostKernel: base,
					readDirFn: func(_ context.Context, _, dir string) (core.RemoteDirectory, error) {
						if dir == remoteTestHome+"/cancel" {
							return core.RemoteDirectory{}, tc.err
						}
						return core.RemoteDirectory{}, nil
					},
				}
				h.app.kernel = k
				p := h.openRemoteTestProject(t)
				f := h.openHostFilesFromMenu(t, p)
				wantRows := remoteHostRowNames(f)
				if len(wantRows) == 0 {
					t.Fatal("expected non-empty initial host files list")
				}
				beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
				beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))
				beforeReadCalls := k.readCalls.Load()

				h.app.listRemoteHostFolder(p, remoteTestHome+"/cancel")
				h.await("cancelled host readDir", func() bool { return !f.loading && k.readCalls.Load() > beforeReadCalls })
				h.settle()
				if f.listCancel != nil || f.readErr != "" {
					t.Fatalf("listCancel=%v readErr=%q, want nil and empty", f.listCancel != nil, f.readErr)
				}
				if f.dir != remoteTestHome {
					t.Fatalf("cancelled host readDir left dir=%q, want %q", f.dir, remoteTestHome)
				}
				if got := remoteHostRowNames(f); !slices.Equal(got, wantRows) {
					t.Fatalf("cancelled host readDir overwrote rows: %q, want %q", got, wantRows)
				}
				if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
					t.Fatalf("cancelled host readDir logged remote_order_entries delta=%d, want 0", got-beforeOrder)
				}
				if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
					t.Fatalf("cancelled host readDir logged remote_read_dir delta=%d, want 0", got-beforeRead)
				}
			})

			t.Run("sync/order/"+tc.name, func(t *testing.T) {
				h, base, _, logger := remoteWorkspaceHarness(t)
				k := &remoteOrderTestKernel{
					remoteHostKernel: base,
					dirs:             map[string]core.RemoteDirectory{remoteTestHome + "/cancel": nonEmpty},
				}
				h.app.kernel = k
				p := h.openRemoteTestProject(t)
				f := h.openHostFilesFromMenu(t, p)
				k.orderFn = func(context.Context, []core.WorkspaceOrderEntry, bool) ([]int, error) {
					return nil, tc.err
				}
				beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
				beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))
				beforeOrderCalls := k.orderCalls.Load()

				f.query.SetText("~/cancel/")
				h.redraw()
				h.await("cancelled sync host order", func() bool { return !f.loading && k.orderCalls.Load() > beforeOrderCalls })
				h.settle()
				if f.listCancel != nil || f.readErr != "" {
					t.Fatalf("listCancel=%v readErr=%q, want nil and empty", f.listCancel != nil, f.readErr)
				}
				if f.dir != "" || len(f.entries) != 0 || len(f.rows) != 0 {
					t.Fatalf("cancelled sync host order left dir=%q entries=%d rows=%d, want empty consistent state", f.dir, len(f.entries), len(f.rows))
				}
				if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
					t.Fatalf("cancelled sync host order logged remote_order_entries delta=%d, want 0", got-beforeOrder)
				}
				if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
					t.Fatalf("cancelled sync host order logged remote_read_dir delta=%d, want 0", got-beforeRead)
				}
			})

			t.Run("sync/readDir/"+tc.name, func(t *testing.T) {
				h, base, _, logger := remoteWorkspaceHarness(t)
				k := &remoteOrderTestKernel{
					remoteHostKernel: base,
					readDirFn: func(_ context.Context, _, dir string) (core.RemoteDirectory, error) {
						if dir == remoteTestHome+"/cancel" {
							return core.RemoteDirectory{}, tc.err
						}
						return core.RemoteDirectory{}, nil
					},
				}
				h.app.kernel = k
				p := h.openRemoteTestProject(t)
				f := h.openHostFilesFromMenu(t, p)
				beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
				beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))
				beforeReadCalls := k.readCalls.Load()

				f.query.SetText("~/cancel/")
				h.redraw()
				h.await("cancelled sync host readDir", func() bool { return !f.loading && k.readCalls.Load() > beforeReadCalls })
				h.settle()
				if f.listCancel != nil || f.readErr != "" {
					t.Fatalf("listCancel=%v readErr=%q, want nil and empty", f.listCancel != nil, f.readErr)
				}
				if f.dir != "" || len(f.entries) != 0 || len(f.rows) != 0 {
					t.Fatalf("cancelled sync host readDir left dir=%q entries=%d rows=%d, want empty consistent state", f.dir, len(f.entries), len(f.rows))
				}
				if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
					t.Fatalf("cancelled sync host readDir logged remote_order_entries delta=%d, want 0", got-beforeOrder)
				}
				if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
					t.Fatalf("cancelled sync host readDir logged remote_read_dir delta=%d, want 0", got-beforeRead)
				}
			})
		}
	})
}

func TestRemoteOrderCancelsInFlightListings(t *testing.T) {
	awaitDir := func(t *testing.T, ch <-chan string, desc string) string {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case dir := <-ch:
			return dir
		case <-timer.C:
			t.Fatalf("timed out waiting for %s", desc)
			return ""
		}
	}
	newBlockingKernel := func(t *testing.T, base *remoteHostKernel) (*remoteOrderTestKernel, chan string, chan string) {
		t.Helper()
		started := make(chan string, 4)
		canceled := make(chan string, 4)
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		k := &remoteOrderTestKernel{
			remoteHostKernel: base,
			readDirFn: func(ctx context.Context, _, dir string) (core.RemoteDirectory, error) {
				switch dir {
				case remoteTestHome + "/first", remoteTestHome + "/second", remoteTestHome + "/third":
					started <- dir
					select {
					case <-ctx.Done():
						canceled <- dir
						return core.RemoteDirectory{}, ctx.Err()
					case <-release:
						return core.RemoteDirectory{}, context.Canceled
					}
				}
				return core.RemoteDirectory{}, nil
			},
		}
		return k, started, canceled
	}

	t.Run("browser directory switch and leave", func(t *testing.T) {
		h, base, _, logger := remoteWorkspaceHarness(t)
		k, started, canceled := newBlockingKernel(t, base)
		h.app.kernel = k
		b := h.connectAndBrowse(t)
		beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
		beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))

		h.app.listRemoteFolder(remoteTestHome + "/first")
		if got := awaitDir(t, started, "first browser listing started"); got != remoteTestHome+"/first" {
			t.Fatalf("started %q, want /first", got)
		}
		h.app.listRemoteFolder(remoteTestHome + "/second")
		if got := awaitDir(t, canceled, "first browser listing canceled"); got != remoteTestHome+"/first" {
			t.Fatalf("canceled %q, want /first", got)
		}
		if got := awaitDir(t, started, "second browser listing started"); got != remoteTestHome+"/second" {
			t.Fatalf("started %q, want /second", got)
		}
		h.app.backFromRemoteBrowser()
		if got := awaitDir(t, canceled, "second browser listing canceled"); got != remoteTestHome+"/second" {
			t.Fatalf("canceled %q, want /second", got)
		}
		if h.app.remote.browser != nil || b.listCancel != nil {
			t.Fatalf("backFromRemoteBrowser left browser=%v listCancel=%v", h.app.remote.browser != nil, b.listCancel != nil)
		}
		h.app.wait()
		h.settle()
		if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
			t.Fatalf("canceled browser listings logged remote_order_entries delta=%d, want 0", got-beforeOrder)
		}
		if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
			t.Fatalf("canceled browser listings logged remote_read_dir delta=%d, want 0", got-beforeRead)
		}
	})

	t.Run("browser orderEntries canceled on leave", func(t *testing.T) {
		h, base, _, logger := remoteWorkspaceHarness(t)
		orderStarted := make(chan string, 2)
		orderCanceled := make(chan string, 2)
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		k := &remoteOrderTestKernel{
			remoteHostKernel: base,
			dirs: map[string]core.RemoteDirectory{
				remoteTestHome + "/order-block": {
					Entries: []core.RemoteDirectoryEntry{{Name: "a", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}}},
				},
			},
		}
		h.app.kernel = k
		b := h.connectAndBrowse(t)
		k.orderFn = func(ctx context.Context, _ []core.WorkspaceOrderEntry, _ bool) ([]int, error) {
			orderStarted <- "order-block"
			select {
			case <-ctx.Done():
				orderCanceled <- "order-block"
				return nil, ctx.Err()
			case <-release:
				return nil, context.Canceled
			}
		}
		beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
		beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))

		h.app.listRemoteFolder(remoteTestHome + "/order-block")
		awaitDir(t, orderStarted, "browser orderEntries started")
		h.app.backFromRemoteBrowser()
		awaitDir(t, orderCanceled, "browser orderEntries canceled")
		if h.app.remote.browser != nil || b.listCancel != nil {
			t.Fatalf("backFromRemoteBrowser left browser=%v listCancel=%v", h.app.remote.browser != nil, b.listCancel != nil)
		}
		h.app.wait()
		h.settle()
		if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
			t.Fatalf("canceled browser orderEntries logged remote_order_entries delta=%d, want 0", got-beforeOrder)
		}
		if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
			t.Fatalf("canceled browser orderEntries logged remote_read_dir delta=%d, want 0", got-beforeRead)
		}
	})

	t.Run("host files directory switch, invalid path, and close", func(t *testing.T) {
		h, base, _, logger := remoteWorkspaceHarness(t)
		k, started, canceled := newBlockingKernel(t, base)
		h.app.kernel = k
		p := h.openRemoteTestProject(t)
		f := h.openHostFilesFromMenu(t, p)
		beforeOrder := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries"))
		beforeRead := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir"))

		pumpFrame := func() {
			t.Helper()
			h.app.invalidator.Invalidate()
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}

		f.query.SetText("~/first/")
		pumpFrame()
		if got := awaitDir(t, started, "first host listing started"); got != remoteTestHome+"/first" {
			t.Fatalf("started %q, want /first", got)
		}
		f.query.SetText("~/second/")
		pumpFrame()
		if got := awaitDir(t, canceled, "first host listing canceled"); got != remoteTestHome+"/first" {
			t.Fatalf("canceled %q, want /first", got)
		}
		if got := awaitDir(t, started, "second host listing started"); got != remoteTestHome+"/second" {
			t.Fatalf("started %q, want /second", got)
		}
		f.query.SetText("relative")
		pumpFrame()
		if got := awaitDir(t, canceled, "second host listing canceled by invalid path"); got != remoteTestHome+"/second" {
			t.Fatalf("canceled %q, want /second", got)
		}
		if f.listCancel != nil {
			t.Fatal("invalid path left listCancel set")
		}
		f.query.SetText("~/third/")
		pumpFrame()
		if got := awaitDir(t, started, "third host listing started"); got != remoteTestHome+"/third" {
			t.Fatalf("started %q, want /third", got)
		}
		p.closeRemoteHostFiles()
		if got := awaitDir(t, canceled, "third host listing canceled by close"); got != remoteTestHome+"/third" {
			t.Fatalf("canceled %q, want /third", got)
		}
		if f.listCancel != nil {
			t.Fatal("closeRemoteHostFiles left listCancel set")
		}
		h.app.wait()
		h.settle()
		if got := len(orderLogEvents(t, logger, "app.background.operation_failed", "remote_order_entries")); got != beforeOrder {
			t.Fatalf("canceled host listings logged remote_order_entries delta=%d, want 0", got-beforeOrder)
		}
		if got := len(orderLogEvents(t, logger, "app.notification.operation_failed", "remote_read_dir")); got != beforeRead {
			t.Fatalf("canceled host listings logged remote_read_dir delta=%d, want 0", got-beforeRead)
		}
	})
}
