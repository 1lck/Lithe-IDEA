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
