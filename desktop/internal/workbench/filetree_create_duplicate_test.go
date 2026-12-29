package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type refusingTreeCreateKernel struct {
	*testKernel
	called atomic.Bool
	err    error
}

func (k *refusingTreeCreateKernel) CreateWorkspaceEntry(context.Context, core.WorkspaceEntryCreation) (core.WorkspaceEntry, error) {
	k.called.Store(true)
	if k.err != nil {
		return core.WorkspaceEntry{}, k.err
	}
	return core.WorkspaceEntry{}, &core.Error{Command: "workspace.createEntry", Code: core.CodeEntryExists}
}

// TestProjectTreeHonorsCoreCreateRefusal verifies that New File and New Directory route through
// Core's workspace.createEntry rather than creating entries directly in Go, keeping the dialog
// open on entry_exists and reporting unexpected Core errors without leaving pending writes.
func TestProjectTreeHonorsCoreCreateRefusal(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind treePromptKind
	}{
		{name: "file", kind: treePromptNewFile},
		{name: "directory", kind: treePromptNewDirectory},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "keep.txt")
			k := &refusingTreeCreateKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h := newHarness(t, k)
			p := h.openTree(t, root)
			target := "unused-" + tc.name
			treePromptFor(h, p, tc.kind, p.tree.root, target)
			h.app.submitTreePrompt(p)
			h.await("create refusal from Core", func() bool {
				return !p.tree.prompt.busy && p.tree.prompt.err != "" && p.tree.pendingWrites == 0
			})
			if !k.called.Load() {
				t.Error("the project tree created the entry without consulting Core")
			}
			if !p.tree.prompt.open {
				t.Error("the prompt closed on Core entry_exists refusal")
			}
			if want := h.shared("desktop.files.nameExists"); p.tree.prompt.err != want {
				t.Errorf("prompt error = %q, want %q", p.tree.prompt.err, want)
			}
			if _, err := os.Lstat(filepath.Join(root, target)); !os.IsNotExist(err) {
				t.Errorf("entry %q exists on disk after Core refusal: %v", target, err)
			}
			if p.docs.byPath(filepath.Join(root, target)) != nil {
				t.Errorf("a document tab opened for refused entry %q", target)
			}
		})
	}

	t.Run("failure_notifies_and_clears_busy", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "keep.txt")
		k := &refusingTreeCreateKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			err:        &core.Error{Command: "workspace.createEntry", Code: core.CodeUnknown, Message: "disk error"},
		}
		h := newHarness(t, k)
		p := h.openTree(t, root)
		treePromptFor(h, p, treePromptNewFile, p.tree.root, "broken.txt")
		h.app.submitTreePrompt(p)
		want := i18n.SharedFormat(h.app.language(), "desktop.files.createFailed", map[string]string{"reason": k.err.Error()})
		h.await("create failure notice", func() bool {
			return !p.tree.prompt.busy && p.tree.pendingWrites == 0 && h.shows(want)
		})
		if !p.tree.prompt.open {
			t.Error("the prompt closed on unexpected create failure")
		}
	})
}

func TestProjectTreeCreateDirectory(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "parent/keep.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)

	for _, tc := range []struct {
		name   string
		folder *treeNode
		rel    string
	}{
		{name: "root_dir", folder: p.tree.root, rel: "topdir"},
		{name: "nested_dir", folder: p.tree.find("parent"), rel: "parent/child"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.folder == nil {
				t.Fatal("missing target folder node")
			}
			treePromptFor(h, p, treePromptNewDirectory, tc.folder, filepath.Base(tc.rel))
			h.app.submitTreePrompt(p)
			full := filepath.Join(root, filepath.FromSlash(tc.rel))
			h.await("created directory row", func() bool {
				n := p.tree.find(tc.rel)
				return n != nil && n.dir && !p.tree.prompt.open && p.tree.pendingWrites == 0
			})
			info, err := os.Stat(full)
			if err != nil || !info.IsDir() {
				t.Fatalf("Stat(%q) = %v, err=%v; want directory", full, info, err)
			}
			if p.docs.byPath(full) != nil {
				t.Fatalf("directory %q opened as a document tab", full)
			}
		})
	}
}

type gatedTreeCreateKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
	result  core.WorkspaceEntry
	err     error
}

func (k *gatedTreeCreateKernel) CreateWorkspaceEntry(ctx context.Context, creation core.WorkspaceEntryCreation) (core.WorkspaceEntry, error) {
	close(k.entered)
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case <-k.release:
		if k.err != nil {
			return k.result, k.err
		}
		return k.Client.CreateWorkspaceEntry(ctx, creation)
	case <-wait.Done():
		return core.WorkspaceEntry{}, wait.Err()
	}
}

func TestProjectTreeCreateLateRefusalDoesNotClobberReplacedDialog(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "keep.txt")
	k := &gatedTreeCreateKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
		err:        &core.Error{Command: "workspace.createEntry", Code: core.CodeEntryExists},
	}
	unblock := sync.OnceFunc(func() { close(k.release) })
	defer unblock()
	h := newHarness(t, k)
	t.Cleanup(unblock)
	p := h.openTree(t, root)

	treePromptFor(h, p, treePromptNewFile, p.tree.root, "race.txt")
	h.app.submitTreePrompt(p)

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	select {
	case <-k.entered:
	case <-deadline.C:
		t.Fatal("create did not reach controlled Core boundary")
	}

	keep := p.tree.find("keep.txt")
	if keep == nil {
		t.Fatal("missing keep.txt node")
	}
	// User cancels the create dialog and opens Rename on keep.txt before Core answers.
	p.tree.prompt.open = false
	h.app.openTreePrompt(p, treePromptRename, keep)
	p.tree.prompt.name = "renamed.txt"

	unblock()
	h.await("late refusal toast", func() bool {
		return p.tree.pendingWrites == 0 && h.shows(h.shared("desktop.files.nameExists"))
	})
	if !p.tree.prompt.open || p.tree.prompt.kind != treePromptRename || p.tree.prompt.node != keep || p.tree.prompt.name != "renamed.txt" || p.tree.prompt.err != "" || p.tree.prompt.busy {
		t.Fatalf("late create response mutated replacement dialog: %+v", p.tree.prompt)
	}
}

type duplicateProbeKernel struct {
	*testKernel
	mu             sync.Mutex
	plans          int
	copies         int
	refuseTarget   string
	refuseCopyErr  error
	forceCopyError error
}

func (k *duplicateProbeKernel) PlanWorkspaceDuplicate(ctx context.Context, name string, isDirectory bool, existing []string, caseInsensitive bool) (string, error) {
	k.mu.Lock()
	k.plans++
	k.mu.Unlock()
	return k.Client.PlanWorkspaceDuplicate(ctx, name, isDirectory, existing, caseInsensitive)
}

func (k *duplicateProbeKernel) CopyWorkspaceEntry(ctx context.Context, root, path, target string) (core.WorkspaceEntry, error) {
	k.mu.Lock()
	k.copies++
	refuseTarget := k.refuseTarget
	refuseErr := k.refuseCopyErr
	forceErr := k.forceCopyError
	k.mu.Unlock()
	if forceErr != nil {
		return core.WorkspaceEntry{}, forceErr
	}
	if refuseTarget != "" && target == refuseTarget {
		return core.WorkspaceEntry{}, refuseErr
	}
	return k.Client.CopyWorkspaceEntry(ctx, root, path, target)
}

// TestProjectTreeDuplicateUsesCorePlanAndCopy verifies that Duplicate plans names and copies
// through Core (including collision replanning, leading-dot filenames, directories, symlinks,
// and error release).
func TestProjectTreeDuplicateUsesCorePlanAndCopy(t *testing.T) {
	t.Run("collision_replan", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "notes.txt")
		k := &duplicateProbeKernel{
			testKernel:    &testKernel{Client: core.NewClient()},
			refuseTarget:  "notes copy.txt",
			refuseCopyErr: &core.Error{Command: "workspace.copyEntry", Code: core.CodeEntryExists},
		}
		h := newHarness(t, k)
		p := h.openTree(t, root)
		node := p.tree.find("notes.txt")
		if node == nil {
			t.Fatal("missing notes.txt node")
		}
		h.app.duplicateTreeItem(p, node)
		h.await("replanned duplicate row", func() bool {
			return p.tree.find("notes copy 2.txt") != nil && p.tree.pendingWrites == 0
		})
		k.mu.Lock()
		plans, copies := k.plans, k.copies
		k.mu.Unlock()
		if plans != 2 || copies != 2 {
			t.Errorf("plans=%d copies=%d, want 2 and 2", plans, copies)
		}
		if _, err := os.Lstat(filepath.Join(root, "notes copy.txt")); !os.IsNotExist(err) {
			t.Errorf("refused target notes copy.txt exists on disk: %v", err)
		}
		expectTreeFileBytes(t, root, "notes copy 2.txt", "notes.txt\n")
	})

	t.Run("dotfile_and_directory", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, ".gitignore", "my.pkg/sub.txt")
		k := &duplicateProbeKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		p := h.openTree(t, root)

		dot := p.tree.find(".gitignore")
		if dot == nil {
			t.Fatal("missing .gitignore node")
		}
		h.app.duplicateTreeItem(p, dot)
		h.await(".gitignore copy row", func() bool {
			return p.tree.find(".gitignore copy") != nil && p.tree.pendingWrites == 0
		})
		expectTreeFileBytes(t, root, ".gitignore copy", ".gitignore\n")

		pkg := p.tree.find("my.pkg")
		if pkg == nil {
			t.Fatal("missing my.pkg node")
		}
		h.app.duplicateTreeItem(p, pkg)
		h.await("my.pkg copy row", func() bool {
			return p.tree.find("my.pkg copy") != nil && p.tree.pendingWrites == 0
		})
		expectTreeFileBytes(t, root, "my.pkg copy/sub.txt", "my.pkg/sub.txt\n")
	})

	t.Run("directory_with_symlink", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "my.pkg/sub.txt")
		linkPath := filepath.Join(root, "my.pkg", "link")
		if err := os.Symlink("sub.txt", linkPath); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		k := &duplicateProbeKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		p := h.openTree(t, root)

		pkg := p.tree.find("my.pkg")
		if pkg == nil {
			t.Fatal("missing my.pkg node")
		}
		h.app.duplicateTreeItem(p, pkg)
		h.await("my.pkg copy row", func() bool {
			return p.tree.find("my.pkg copy") != nil && p.tree.pendingWrites == 0
		})
		expectTreeFileBytes(t, root, "my.pkg copy/sub.txt", "my.pkg/sub.txt\n")
		copiedLink := filepath.Join(root, "my.pkg copy", "link")
		info, err := os.Lstat(copiedLink)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("Lstat(%q) = %v, err=%v; want symlink", copiedLink, info, err)
		}
		target, err := os.Readlink(copiedLink)
		if err != nil || target != "sub.txt" {
			t.Fatalf("Readlink(%q) = %q, %v; want sub.txt", copiedLink, target, err)
		}
	})

	t.Run("symlink_duplicate_stays_symlink", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "notes.txt")
		if err := os.Symlink("notes.txt", filepath.Join(root, "alias.txt")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		k := &duplicateProbeKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		p := h.openTree(t, root)
		alias := p.tree.find("alias.txt")
		if alias == nil {
			t.Fatal("missing alias.txt node")
		}
		h.app.duplicateTreeItem(p, alias)
		h.await("alias copy row", func() bool {
			return p.tree.find("alias copy.txt") != nil && p.tree.pendingWrites == 0
		})
		copied := filepath.Join(root, "alias copy.txt")
		info, err := os.Lstat(copied)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("Lstat(%q) = %v, err=%v; want symlink", copied, info, err)
		}
		target, err := os.Readlink(copied)
		if err != nil || target != "notes.txt" {
			t.Fatalf("Readlink(%q) = %q, %v; want notes.txt", copied, target, err)
		}
	})

	t.Run("copy_error_notifies_and_releases_write", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "notes.txt")
		copyErr := &core.Error{Command: "workspace.copyEntry", Code: core.CodeUnknown, Message: "copy denied"}
		k := &duplicateProbeKernel{
			testKernel:     &testKernel{Client: core.NewClient()},
			forceCopyError: copyErr,
		}
		h := newHarness(t, k)
		p := h.openTree(t, root)
		h.app.duplicateTreeItem(p, p.tree.find("notes.txt"))
		want := i18n.SharedFormat(h.app.language(), "desktop.files.duplicateFailed", map[string]string{"reason": copyErr.Error()})
		h.await("duplicate failure notice", func() bool {
			return p.tree.pendingWrites == 0 && h.shows(want)
		})
	})
}

type gatedTreeDuplicateKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
}

func (k *gatedTreeDuplicateKernel) CopyWorkspaceEntry(ctx context.Context, root, path, target string) (core.WorkspaceEntry, error) {
	close(k.entered)
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case <-k.release:
		return k.Client.CopyWorkspaceEntry(ctx, root, path, target)
	case <-wait.Done():
		return core.WorkspaceEntry{}, wait.Err()
	}
}

func TestProjectCloseWaitsForCreateAndDuplicateWithoutBlockingInput(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "keep.txt")
		k := &gatedTreeCreateKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			entered:    make(chan struct{}),
			release:    make(chan struct{}),
		}
		unblock := sync.OnceFunc(func() { close(k.release) })
		defer unblock()
		h := newHarness(t, k)
		t.Cleanup(unblock)
		p := h.openTree(t, root)

		treePromptFor(h, p, treePromptNewFile, p.tree.root, "created.txt")
		h.app.submitTreePrompt(p)

		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
	waiting:
		for {
			select {
			case <-k.entered:
				break waiting
			case <-h.driver.Wakes():
				if err := h.driver.Pump(); err != nil {
					t.Fatal(err)
				}
			case <-deadline.C:
				t.Fatal("create did not reach controlled Core boundary")
			}
		}

		// Close the prompt modal so tree clicks are not intercepted by the modal scrim.
		// Pump the invalidated frame directly instead of calling h.settle(), which waits for all
		// running background tasks including the gated CreateWorkspaceEntry call.
		p.tree.prompt.open = false
		h.app.invalidator.Invalidate()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h.sendClick(center(h.treeRowHit("keep.txt").Bounds))
		if p.tree.selected == nil || p.tree.selected.path != "keep.txt" {
			t.Fatal("input did not respond while create was blocked")
		}
		h.app.closeProject()
		if h.app.project != p {
			t.Fatal("project closed before create receipt")
		}
		unblock()
		h.await("close after create receipt", func() bool { return h.app.project == nil })
		if _, err := os.Stat(filepath.Join(root, "created.txt")); err != nil {
			t.Fatalf("created.txt missing after close: %v", err)
		}
	})

	t.Run("duplicate", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "keep.txt", "source.txt")
		k := &gatedTreeDuplicateKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			entered:    make(chan struct{}),
			release:    make(chan struct{}),
		}
		unblock := sync.OnceFunc(func() { close(k.release) })
		defer unblock()
		h := newHarness(t, k)
		t.Cleanup(unblock)
		p := h.openTree(t, root)

		h.app.duplicateTreeItem(p, p.tree.find("source.txt"))

		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
	waiting:
		for {
			select {
			case <-k.entered:
				break waiting
			case <-h.driver.Wakes():
				if err := h.driver.Pump(); err != nil {
					t.Fatal(err)
				}
			case <-deadline.C:
				t.Fatal("duplicate did not reach controlled Core boundary")
			}
		}

		h.sendClick(center(h.treeRowHit("keep.txt").Bounds))
		if p.tree.selected == nil || p.tree.selected.path != "keep.txt" {
			t.Fatal("input did not respond while duplicate was blocked")
		}
		h.app.closeProject()
		if h.app.project != p {
			t.Fatal("project closed before duplicate receipt")
		}
		unblock()
		h.await("close after duplicate receipt", func() bool { return h.app.project == nil })
		expectTreeFileBytes(t, root, "source copy.txt", "source.txt\n")
	})
}

type gatedPartialFolderDuplicateKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (k *gatedPartialFolderDuplicateKernel) CopyWorkspaceEntry(ctx context.Context, root, source, target string) (core.WorkspaceEntry, error) {
	destFull := filepath.Join(root, filepath.FromSlash(target))
	if err := os.MkdirAll(destFull, 0o755); err != nil {
		return core.WorkspaceEntry{}, err
	}
	// Simulate Core creating the destination folder and copying the first child before pausing.
	if err := os.WriteFile(filepath.Join(destFull, "a.txt"), []byte("pkg/a.txt\n"), 0o644); err != nil {
		return core.WorkspaceEntry{}, err
	}
	k.once.Do(func() { close(k.entered) })
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case <-k.release:
	case <-wait.Done():
		return core.WorkspaceEntry{}, wait.Err()
	}
	// Finish copying the remaining child into destFull; if destFull was renamed or deleted
	// mid-copy, this fails and Core's cleanup leaves partial state behind.
	if err := os.WriteFile(filepath.Join(destFull, "b.txt"), []byte("pkg/b.txt\n"), 0o644); err != nil {
		_ = os.RemoveAll(destFull)
		return core.WorkspaceEntry{}, &core.Error{Command: "workspace.copyEntry", Code: core.CodeUnknown, Message: err.Error()}
	}
	return core.WorkspaceEntry{Path: target, FullPath: destFull, Kind: "directory"}, nil
}

func TestProjectTreeDuplicateGuardsInFlightCopy(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "pkg/a.txt", "pkg/b.txt", "dest/.keep")
	k := &gatedPartialFolderDuplicateKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	unblock := sync.OnceFunc(func() { close(k.release) })
	defer unblock()
	h := newHarness(t, k)
	t.Cleanup(unblock)
	p := h.openTree(t, root)

	pkg := p.tree.find("pkg")
	if pkg == nil {
		t.Fatal("missing pkg node")
	}
	h.app.duplicateTreeItem(p, pkg)

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
waiting:
	for {
		select {
		case <-k.entered:
			break waiting
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-deadline.C:
			t.Fatal("duplicate did not reach controlled Core boundary")
		}
	}

	// Simulate file watcher exposing the in-flight "pkg copy" folder in the tree.
	h.app.listTree(p, "")
	h.await("in-flight pkg copy row", func() bool {
		return p.tree.find("pkg copy") != nil && p.tree.find("dest") != nil
	})
	copyNode := p.tree.find("pkg copy")
	destNode := p.tree.find("dest")

	wantNotice := h.shared("desktop.files.copyInProgress")

	// 1. Concurrent rename of the in-flight destination folder must be rejected.
	h.app.notice = ""
	treePromptFor(h, p, treePromptRename, copyNode, "pkg renamed")
	h.app.submitTreePrompt(p)
	if h.app.notice != wantNotice {
		t.Errorf("rename notice = %q, want %q", h.app.notice, wantNotice)
	}
	if !p.tree.prompt.open || p.tree.prompt.err != wantNotice {
		t.Errorf("rename prompt state = %+v, want open with err %q", p.tree.prompt, wantNotice)
	}
	if _, err := os.Stat(filepath.Join(root, "pkg renamed")); !os.IsNotExist(err) {
		t.Errorf("concurrent rename moved in-flight destination to pkg renamed: %v", err)
	}
	p.tree.prompt = treePrompt{}

	// 1b. Concurrent create or duplicate on the in-flight destination folder must be rejected.
	h.app.notice = ""
	treePromptFor(h, p, treePromptNewFile, copyNode, "inside.txt")
	h.app.submitTreePrompt(p)
	if h.app.notice != wantNotice {
		t.Errorf("create inside in-flight copy notice = %q, want %q", h.app.notice, wantNotice)
	}
	if _, err := os.Stat(filepath.Join(root, "pkg copy", "inside.txt")); !os.IsNotExist(err) {
		t.Errorf("concurrent create wrote inside in-flight destination: %v", err)
	}
	p.tree.prompt = treePrompt{}

	h.app.notice = ""
	h.app.duplicateTreeItem(p, copyNode)
	if h.app.notice != wantNotice {
		t.Errorf("duplicate of in-flight copy notice = %q, want %q", h.app.notice, wantNotice)
	}

	// 2. Concurrent drag-drop / move of the in-flight destination folder must be rejected.
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	copyHit := h.treeRowHit("pkg copy")
	destHit := h.treeRowHit("dest")
	if h.app.treeDragAccept(copyHit.ID, destHit.ID) {
		t.Error("treeDragAccept accepted dropping in-flight copy destination")
	}
	if h.app.treeDragAccept(h.treeRowHit("pkg").ID, destHit.ID) {
		t.Error("treeDragAccept accepted dropping in-flight copy source")
	}
	h.app.notice = ""
	h.app.moveTreeItem(p, "pkg copy", destNode.path)
	if h.app.notice != wantNotice {
		t.Errorf("move notice = %q, want %q", h.app.notice, wantNotice)
	}
	if _, err := os.Stat(filepath.Join(root, "dest", "pkg copy")); !os.IsNotExist(err) {
		t.Errorf("concurrent move moved in-flight destination into dest: %v", err)
	}

	// 3. Concurrent delete of the in-flight destination folder (or source) must be rejected.
	h.app.notice = ""
	h.app.removeTreeItems(p, []string{"pkg copy"}, true)
	if h.app.notice != wantNotice {
		t.Errorf("delete destination notice = %q, want %q", h.app.notice, wantNotice)
	}
	if _, err := os.Stat(filepath.Join(root, "pkg copy")); err != nil {
		t.Errorf("concurrent delete removed in-flight destination: %v", err)
	}
	h.app.notice = ""
	h.app.removeTreeItems(p, []string{"pkg"}, true)
	if h.app.notice != wantNotice {
		t.Errorf("delete source notice = %q, want %q", h.app.notice, wantNotice)
	}
	if _, err := os.Stat(filepath.Join(root, "pkg")); err != nil {
		t.Errorf("concurrent delete removed in-flight source: %v", err)
	}

	// Release the copy and verify the complete folder was copied intact.
	unblock()
	h.await("duplicate completed", func() bool {
		return p.tree.pendingWrites == 0
	})
	if len(p.tree.copyTargets) != 0 || len(p.tree.copySources) != 0 {
		t.Errorf("in-flight copy guards not released: targets=%v sources=%v", p.tree.copyTargets, p.tree.copySources)
	}
	expectTreeFileBytes(t, root, "pkg copy/a.txt", "pkg/a.txt\n")
	expectTreeFileBytes(t, root, "pkg copy/b.txt", "pkg/b.txt\n")

	// After completion, renaming "pkg copy" must succeed.
	treePromptFor(h, p, treePromptRename, p.tree.find("pkg copy"), "pkg renamed")
	h.app.submitTreePrompt(p)
	h.await("post-copy rename", func() bool {
		return p.tree.find("pkg renamed") != nil && p.tree.pendingWrites == 0
	})
	expectTreeFileBytes(t, root, "pkg renamed/a.txt", "pkg/a.txt\n")
	expectTreeFileBytes(t, root, "pkg renamed/b.txt", "pkg/b.txt\n")
}

func TestProjectTreePromptLockedWhileBusyAndDismissedDoesNotOpenTab(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "keep.txt")
	k := &gatedTreeCreateKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	unblock := sync.OnceFunc(func() { close(k.release) })
	defer unblock()
	h := newHarness(t, k)
	t.Cleanup(unblock)
	p := h.openTree(t, root)

	keepPath := filepath.Join(root, "keep.txt")
	h.app.openFile(p, keepPath)
	h.await("keep.txt tab open", func() bool {
		return p.docs.byPath(keepPath) != nil
	})

	treePromptFor(h, p, treePromptNewFile, p.tree.root, "made.txt")
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	h.app.submitTreePrompt(p)

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
waiting:
	for {
		select {
		case <-k.entered:
			break waiting
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-deadline.C:
			t.Fatal("create did not reach controlled Core boundary")
		}
	}

	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// While busy, Cancel, Create, TextField, Close button, and Escape must all be locked.
	if cancelHit := h.pageHit(h.shared("desktop.files.cancel")); !cancelHit.Disabled {
		t.Error("Cancel button was not disabled while tree prompt is busy")
	} else {
		h.sendClick(center(cancelHit.Bounds))
		if !p.tree.prompt.open {
			t.Error("clicking Cancel closed busy tree prompt")
		}
	}
	if createHit := h.pageHit(h.shared("desktop.files.create")); !createHit.Disabled {
		t.Error("Create button was not disabled while tree prompt is busy")
	}
	if nameHit := h.pageHit(h.shared("desktop.files.name")); !nameHit.Disabled {
		t.Error("Name text field was not disabled while tree prompt is busy")
	}
	if _, hasClose := h.findPageHit("Close dialog"); hasClose {
		t.Error("dialog close button was shown while tree prompt is busy")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !p.tree.prompt.open {
		t.Error("Escape closed busy tree prompt")
	}

	// Even if the prompt is dismissed before Core returns, completion must not open or focus made.txt.
	p.tree.prompt.open = false
	unblock()
	h.await("create finished after dismissal", func() bool {
		return p.tree.pendingWrites == 0 && p.tree.find("made.txt") != nil
	})
	madePath := filepath.Join(root, "made.txt")
	if _, err := os.Stat(madePath); err != nil {
		t.Fatalf("made.txt missing on disk: %v", err)
	}
	if p.docs.byPath(madePath) != nil {
		t.Errorf("dismissed create prompt still opened tab for %q", madePath)
	}
	if sel := p.selectedDocument(p.docs.group); sel == nil || sel.path != keepPath {
		t.Errorf("selected document changed after dismissed create: got %v, want %q", sel, keepPath)
	}
}
