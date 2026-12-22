package workbench

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type remoteOrderTestKernel struct {
	*remoteHostKernel
	dirs       map[string]core.RemoteDirectory
	orderCalls atomic.Int32
	orderFn    func(ctx context.Context, entries []core.WorkspaceOrderEntry, directoriesFirst bool) ([]int, error)
}

func (k *remoteOrderTestKernel) RemoteReadDir(ctx context.Context, session string, dir string) (core.RemoteDirectory, error) {
	if listing, ok := k.dirs[dir]; ok {
		return listing, nil
	}
	return k.remoteHostKernel.RemoteReadDir(ctx, session, dir)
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

func TestRemoteOrderFallbackLogsRedactedAndHandlesEmpty(t *testing.T) {
	listing := core.RemoteDirectory{
		Entries: []core.RemoteDirectoryEntry{
			{Name: ".hidden-dir", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: "dir-b", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindDirectory}},
			{Name: ".hidden-file", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
			{Name: "file-a", Metadata: core.RemoteFileMetadata{Kind: core.RemoteFileKindFile}},
		},
	}

	countRedactedFailures := func(t *testing.T, logger *treeRecordingLog) int {
		t.Helper()
		logger.mu.Lock()
		defer logger.mu.Unlock()
		failures := 0
		for _, ev := range logger.events {
			if ev.Event == "app.background.operation_failed" && ev.Fields["operation"] == "remote_read_dir" {
				failures++
			}
			encoded := fmt.Sprint(ev.Fields)
			if strings.Contains(encoded, "/secret/host/path") || strings.Contains(encoded, remoteTestHost) {
				t.Fatalf("log leaked remote detail: %+v", ev)
			}
		}
		return failures
	}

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
		before := countRedactedFailures(t, logger)
		h.app.listRemoteFolder(remoteTestHome + "/fail")
		h.await("fallback browser listing", func() bool { return !b.loading && b.dir == remoteTestHome+"/fail" })
		h.settle()
		if b.readErr != "" {
			t.Fatalf("browser readErr = %q, want fallback listing", b.readErr)
		}
		if !slices.Equal(b.folders, []string{"dir-b", ".hidden-dir"}) || !slices.Equal(b.files, []string{"file-a", ".hidden-file"}) {
			t.Fatalf("browser fallback folders=%q files=%q", b.folders, b.files)
		}
		if got := countRedactedFailures(t, logger); got != before+1 {
			t.Fatalf("browser app.background.operation_failed(remote_read_dir) delta = %d, want 1", got-before)
		}

		h.app.listRemoteFolder(remoteTestHome)
		h.await("home listing", func() bool { return !b.loading && b.dir == remoteTestHome })
		h.settle()
		p := h.openBrowsedProject(t, b)
		f := h.openHostFilesFromMenu(t, p)
		beforeHost := countRedactedFailures(t, logger)
		f.query.SetText("~/fail/")
		h.redraw()
		h.await("fallback host listing", func() bool { return !f.loading && f.dir == remoteTestHome+"/fail" })
		h.settle()
		if f.readErr != "" {
			t.Fatalf("host files readErr = %q, want fallback listing", f.readErr)
		}
		if got := remoteHostRowNames(f); !slices.Equal(got, []string{"dir-b/", "file-a"}) {
			t.Fatalf("host files fallback visible = %q", got)
		}
		h.typeText(".")
		if got := remoteHostRowNames(f); !slices.Equal(got, []string{".hidden-dir/", ".hidden-file"}) {
			t.Fatalf("host files fallback hidden = %q", got)
		}
		if got := countRedactedFailures(t, logger); got != beforeHost+1 {
			t.Fatalf("host files app.background.operation_failed(remote_read_dir) delta = %d, want 1", got-beforeHost)
		}
	})

	t.Run("invalid permutations fall back without panicking", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			order []int
		}{
			{"short", []int{0, 1}},
			{"duplicate", []int{0, 0, 2, 3}},
			{"out of range", []int{0, 1, 2, 9}},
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
				before := countRedactedFailures(t, logger)
				h.app.listRemoteFolder(remoteTestHome + "/bad")
				h.await("bad permutation listing", func() bool { return !b.loading && b.dir == remoteTestHome+"/bad" })
				h.settle()
				if !slices.Equal(b.folders, []string{"dir-b", ".hidden-dir"}) || !slices.Equal(b.files, []string{"file-a", ".hidden-file"}) {
					t.Fatalf("browser fallback folders=%q files=%q", b.folders, b.files)
				}
				if got := countRedactedFailures(t, logger); got != before+1 {
					t.Fatalf("bad permutation app.background.operation_failed(remote_read_dir) delta = %d, want 1", got-before)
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
			t.Fatalf("empty directory called OrderWorkspaceEntries %d times", got-before)
		}
	})
}
