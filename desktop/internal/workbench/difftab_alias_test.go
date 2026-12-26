package workbench

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestDiffTabAliasReturnsToOpenDocument(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires permission to create a directory symlink")
	}
	root := fileMenuDiffTestRoot(t)
	const relPath = "src/B.txt"
	fileMenuDiffRepository(t, root, relPath, "z.txt")
	fileMenuDiffLink(t, "src", filepath.Join(root, "alias"))

	h := newHarnessWithOptions(t, fileMenuDiffOptions(t, &gitKernel{Client: core.NewClient()}, "dark", "en-US"))
	p := h.openTree(t, root)
	h.settleUntil("both repository changes", func() bool {
		_, b := p.git.changeAt(relPath)
		_, z := p.git.changeAt("z.txt")
		return b && z
	})

	anchor := h.openTreeFileTab(p, filepath.Join(root, "z.txt"))
	original := h.openTreeFileTab(p, filepath.Join(root, "alias", "B.txt"))
	h.rightClickAt(h.tabHit("B.txt"))
	h.clickShared("desktop.contextMenu.split")
	h.clickShared("desktop.contextMenu.splitMoveRight")
	originalGroup := p.terms.bench.GroupOf(documentMember(original.id)).ID

	h.click(center(h.tabHit("B.txt")))
	h.click(center(h.hit(original.hit)))
	original.view.GoToLine(1)
	h.typeText("unsaved alias\n")
	unsaved := "unsaved alias\nafter src/B.txt\n"
	if got := original.view.TextSnapshot().String(); got != unsaved || !original.dirty() {
		t.Fatalf("original alias editor = %q (dirty=%v), want %q", got, original.dirty(), unsaved)
	}
	wantLine, wantCol := original.view.CaretUTF16()

	h.click(center(h.tabHit(anchor.name)))
	h.settleUntil("src folder in project tree", func() bool { return p.tree.find("src") != nil })
	h.app.toggleFolder(p, p.tree.find("src"))
	h.settleUntil("src/B.txt in project tree", func() bool { return p.tree.find(relPath) != nil })

	fileMenuDiffClick(h, h.treeRowHit("B.txt").Bounds)
	d := fileMenuDiffReady(h, p, relPath)
	if p.docs.group == originalGroup || d.plan == nil || d.after == nil || !d.after.view.ReadOnly() {
		t.Fatal("expected a read-only block Diff in the anchor split group")
	}

	h.clickShared("git.openFile")
	h.settleUntil("returning from Diff to B.txt editor", func() bool {
		selected := p.selectedDocument(p.docs.group)
		return selected != nil && selected.name == "B.txt"
	})
	selected := p.selectedDocument(p.docs.group)
	if selected != original || p.docs.group != originalGroup || len(p.docs.list) != 2 {
		t.Fatalf("returned to document %d (%q) in group %q with %d documents, want original %d (%q) in group %q with 2",
			selected.id, selected.path, p.docs.group, len(p.docs.list), original.id, original.path, originalGroup)
	}
	if got := original.view.TextSnapshot().String(); got != unsaved || !original.dirty() {
		t.Fatalf("original editor text = %q (dirty=%v), want %q", got, original.dirty(), unsaved)
	}
	if line, col := original.view.CaretUTF16(); line != wantLine || col != wantCol {
		t.Fatalf("original caret = (%d,%d), want (%d,%d)", line, col, wantLine, wantCol)
	}

	// Verify editable Diff mirroring, undo/redo, return, and explicit save to disk.
	h.app.selectDiff(p, d.id)
	h.redraw()
	h.settle()
	h.clickShared("native.diffSettings")
	h.clickShared("git.diff.ignoreWhitespace")
	h.settleUntil("writable Diff linked to alias editor", func() bool {
		return !d.loading && d.after != nil && !d.after.view.ReadOnly()
	})
	if got := d.after.view.TextSnapshot().String(); got != unsaved {
		t.Fatalf("editable side starts with %q, want %q", got, unsaved)
	}
	h.click(center(h.hit(d.after.hit)))
	d.after.view.GoToLine(1)
	h.typeText("from Diff\n")
	edited := "from Diff\n" + unsaved
	if got := original.view.TextSnapshot().String(); got != edited {
		t.Fatalf("alias editor after typing in Diff = %q, want %q", got, edited)
	}
	if err := h.driver.Chord(primaryModifier(), "z"); err != nil {
		t.Fatal(err)
	}
	if got := d.after.view.TextSnapshot().String(); got != unsaved {
		t.Fatalf("undo in Diff = %q, want %q", got, unsaved)
	}
	if err := h.driver.Chord(primaryModifier()|gfx.ModifierShift, "z"); err != nil {
		t.Fatal(err)
	}
	h.clickShared("git.openFile")
	h.settleUntil("returned to edited alias editor", func() bool {
		return p.selectedDocument(p.docs.group) == original
	})
	if got := original.view.TextSnapshot().String(); got != edited {
		t.Fatalf("redo and return text = %q, want %q", got, edited)
	}
	h.click(center(h.hit(original.hit)))
	if err := h.driver.Chord(primaryModifier(), "s"); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("saved alias document", func() bool { return !original.dirty() && !d.loading })
	expectTreeFileBytes(t, root, relPath, edited)

	// Closing the alias document makes Open File open the canonical path normally.
	h.app.closeDocument(p, original.id)
	h.await("original alias document closed", func() bool { return p.docs.find(original.id) == nil })
	h.app.selectDiff(p, d.id)
	h.redraw()
	h.settle()
	h.clickShared("git.openFile")
	canonicalPath := filepath.Join(root, filepath.FromSlash(relPath))
	h.settleUntil("opened canonical editor after alias close", func() bool {
		doc := p.selectedDocument(p.docs.group)
		return doc != nil && doc.path == canonicalPath
	})
	openedCanonical := p.selectedDocument(p.docs.group)
	if openedCanonical.id == original.id {
		t.Fatal("reused closed document id")
	}

	// Reopening the alias file reconnects the kept Diff to the new alias editor.
	h.app.closeDocument(p, openedCanonical.id)
	h.await("canonical editor closed", func() bool { return p.docs.find(openedCanonical.id) == nil })
	reopened := h.openTreeFileTab(p, filepath.Join(root, "alias", "B.txt"))
	h.click(center(h.hit(reopened.hit)))
	reopened.view.GoToLine(1)
	h.typeText("reopened alias\n")
	reopenedText := "reopened alias\n" + edited

	h.app.selectDiff(p, d.id)
	h.redraw()
	h.settleUntil("kept Diff reconnected to reopened alias editor", func() bool {
		return d.after != nil && !d.after.view.ReadOnly() && d.after.view.TextSnapshot().String() == reopenedText
	})
	h.clickShared("git.openFile")
	h.settleUntil("selected reopened alias editor", func() bool {
		doc := p.selectedDocument(p.docs.group)
		return doc != nil && doc.name == "B.txt"
	})
	tabs := 0
	for _, doc := range p.docs.list {
		if !doc.tabless {
			tabs++
		}
	}
	if got := p.selectedDocument(p.docs.group); got != reopened || tabs != 2 {
		t.Fatalf("returned to document %d (%q) with %d tabs, want reopened %d (%q) with 2",
			got.id, got.path, tabs, reopened.id, reopened.path)
	}
}

func TestDiffTabAliasNonFileMenuAndNestedRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires permission to create a directory symlink")
	}

	t.Run("commit-panel", func(t *testing.T) {
		root := fileMenuDiffTestRoot(t)
		const relPath = "src/B.txt"
		fileMenuDiffRepository(t, root, relPath)
		fileMenuDiffLink(t, "src", filepath.Join(root, "alias"))

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openTree(t, root)
		h.settleUntil("repository change in status", func() bool {
			_, ok := p.git.changeAt(relPath)
			return ok
		})
		original := h.openTreeFileTab(p, filepath.Join(root, "alias", "B.txt"))
		h.app.openChange(p, changeNamed(t, p, relPath), surfaceButton)
		d := fileMenuDiffReady(h, p, relPath)
		original.view.GoToNavigation(0, 4, false)
		// Simulate an editor discovered only when Open File resolves the alias.
		d.aliasDocument = fileMenuDocumentRef{}

		h.clickShared("git.openFile")
		h.settleUntil("returned to alias editor from Commit Diff", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.name == "B.txt"
		})
		if got := p.selectedDocument(p.docs.group); got != original || len(p.docs.list) != 1 {
			t.Fatalf("Commit Diff returned to %d (%q) with %d documents, want %d (%q) with 1",
				got.id, got.path, len(p.docs.list), original.id, original.path)
		}
		if line, col := original.view.CaretUTF16(); line != 0 || col != 4 {
			t.Fatalf("Open File moved the existing alias caret to %d:%d, want 0:4", line, col)
		}
	})

	t.Run("stash-diff", func(t *testing.T) {
		root := fileMenuDiffTestRoot(t)
		const relPath = "src/B.txt"
		fileMenuDiffRepository(t, root, relPath)
		fileMenuDiffLink(t, "src", filepath.Join(root, "alias"))
		gitRun(t, root, "stash", "push", "-m", "parked")

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openTree(t, root)
		h.settleUntil("repository status loaded", func() bool { return p.git.isRepository() })
		original := h.openTreeFileTab(p, filepath.Join(root, "alias", "B.txt"))

		h.app.loadStashes(p)
		h.await("stash list loaded", func() bool { return p.stash.loaded && len(p.stash.list) == 1 })
		h.app.selectStash(p, p.stash.list[0].OID)
		h.await("stash diff files loaded", func() bool { return !p.stash.filesLoading && len(p.stash.files) == 1 })
		h.app.openStashFile(p, relPath)
		d := fileMenuDiffReady(h, p, relPath)
		h.app.selectDiff(p, d.id)
		h.redraw()
		h.await("stash Diff Open File button", func() bool {
			_, shown := h.findPageHit(h.shared("git.openFile"))
			return shown
		})

		h.clickShared("git.openFile")
		h.settleUntil("returned to alias editor from Stash Diff", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.name == "B.txt"
		})
		if got := p.selectedDocument(p.docs.group); got != original || len(p.docs.list) != 1 {
			t.Fatalf("Stash Diff returned to %d (%q) with %d documents, want %d (%q) with 1",
				got.id, got.path, len(p.docs.list), original.id, original.path)
		}
	})

	t.Run("nested-symlink", func(t *testing.T) {
		workspace := fileMenuDiffTestRoot(t)
		a, b := filepath.Join(workspace, "A"), filepath.Join(workspace, "B")
		fileMenuDiffRepository(t, a, "A.txt")
		fileMenuDiffRepository(t, b, "B.txt")
		fileMenuDiffLink(t, filepath.Join("..", "B"), filepath.Join(a, "linked-B"))

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openWorkspaceFolder(workspace)
		original := h.openTreeFileTab(p, filepath.Join(a, "linked-B", "B.txt"))

		h.settleUntil("B folder in workspace tree", func() bool { return p.tree.find("B") != nil })
		h.app.toggleFolder(p, p.tree.find("B"))
		h.settleUntil("B/B.txt in workspace tree", func() bool { return p.tree.find("B/B.txt") != nil })
		fileMenuDiffClick(h, h.treeRowHit("B.txt").Bounds)
		fileMenuDiffReady(h, p, "B.txt")

		h.clickShared("git.openFile")
		h.settleUntil("returned to nested alias editor", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.name == "B.txt"
		})
		if got := p.selectedDocument(p.docs.group); got != original || len(p.docs.list) != 1 {
			t.Fatalf("nested symlink Diff returned to %d (%q) with %d documents, want %d (%q) with 1",
				got.id, got.path, len(p.docs.list), original.id, original.path)
		}
	})
}

func TestDiffTabAliasSafetyBoundaries(t *testing.T) {
	t.Run("hard-link-stays-separate", func(t *testing.T) {
		root := fileMenuDiffTestRoot(t)
		fileMenuDiffRepository(t, root, "src/B.txt", "other/keep.txt")
		hardLinked := filepath.Join(root, "other", "B.txt")
		if err := os.Link(filepath.Join(root, "src", "B.txt"), hardLinked); err != nil {
			t.Fatal(err)
		}

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openTree(t, root)
		h.settleUntil("src/B.txt change in status", func() bool {
			_, ok := p.git.changeAt("src/B.txt")
			return ok
		})
		otherDoc := h.openTreeFileTab(p, hardLinked)
		h.app.openChange(p, changeNamed(t, p, "src/B.txt"), surfaceButton)
		fileMenuDiffReady(h, p, "src/B.txt")

		h.clickShared("git.openFile")
		wantCanonical := filepath.Join(root, "src", "B.txt")
		h.settleUntil("opened canonical src/B.txt instead of hard link", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.path == wantCanonical
		})
		if got := p.selectedDocument(p.docs.group); got == otherDoc || len(p.docs.list) != 2 {
			t.Fatalf("hard link reused wrong document %d (%q), list len=%d", got.id, got.path, len(p.docs.list))
		}
	})

	t.Run("retargeted-symlink-detaches", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("requires permission to create a directory symlink")
		}
		root := fileMenuDiffTestRoot(t)
		fileMenuDiffRepository(t, root, "src/B.txt", "other/B.txt")
		aliasDir := filepath.Join(root, "alias")
		fileMenuDiffLink(t, "src", aliasDir)

		h := newHarness(t, &gitKernel{Client: core.NewClient()})
		p := h.openTree(t, root)
		h.settleUntil("src/B.txt change in status", func() bool {
			_, ok := p.git.changeAt("src/B.txt")
			return ok
		})
		aliasDoc := h.openTreeFileTab(p, filepath.Join(aliasDir, "B.txt"))
		h.app.openChange(p, changeNamed(t, p, "src/B.txt"), surfaceButton)
		d := fileMenuDiffReady(h, p, "src/B.txt")

		// Confirm initial alias binding worked.
		h.clickShared("git.openFile")
		h.settleUntil("initial alias return", func() bool { return p.selectedDocument(p.docs.group) != nil })
		if got := p.selectedDocument(p.docs.group); got != aliasDoc {
			t.Fatalf("initial Open File selected %d (%q), want aliasDoc %d (%q)", got.id, got.path, aliasDoc.id, aliasDoc.path)
		}

		// Retarget alias -> other, reload Diff, and verify aliasDoc is detached.
		if err := os.Remove(aliasDir); err != nil {
			t.Fatal(err)
		}
		fileMenuDiffLink(t, "other", aliasDir)
		h.app.selectDiff(p, d.id)
		h.redraw()
		h.settle()
		h.app.reloadDiffs(p, d.root)
		h.settleUntil("reloaded Diff after symlink retarget", func() bool { return !d.loading })

		h.clickShared("git.openFile")
		wantCanonical := filepath.Join(root, "src", "B.txt")
		h.settleUntil("opened canonical src/B.txt after symlink retarget", func() bool {
			doc := p.selectedDocument(p.docs.group)
			return doc != nil && doc.path == wantCanonical
		})
		if got := p.selectedDocument(p.docs.group); got == aliasDoc {
			t.Fatalf("retargeted symlink remained bound to aliasDoc %d (%q)", got.id, got.path)
		}
	})

	t.Run("rename-detaches-alias-editor", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("requires permission to create a directory symlink")
		}
		root := fileMenuDiffTestRoot(t)
		const relPath = "src/B.txt"
		const newName = "renamed.txt"
		fileMenuDiffRepository(t, root, relPath)
		fileMenuDiffLink(t, "src", filepath.Join(root, "alias"))

		h := newHarnessWithOptions(t, fileMenuDiffOptions(t, &gitKernel{Client: core.NewClient()}, "dark", "en-US"))
		p := h.openTree(t, root)
		h.settleUntil("src/B.txt change in status", func() bool {
			_, ok := p.git.changeAt(relPath)
			return ok
		})
		oldAliasPath := filepath.Join(root, "alias", "B.txt")
		newAliasPath := filepath.Join(root, "alias", newName)
		doc := h.openTreeFileTab(p, oldAliasPath)

		h.app.openChange(p, changeNamed(t, p, relPath), surfaceButton)
		d := fileMenuDiffReady(h, p, relPath)
		h.clickShared("native.diffSettings")
		h.clickShared("git.diff.ignoreWhitespace")
		h.settleUntil("writable Diff via alias", func() bool {
			return !d.loading && d.after != nil && !d.after.view.ReadOnly()
		})

		// Rename alias/B.txt -> alias/renamed.txt through the project tree.
		h.settleUntil("alias folder in project tree", func() bool { return p.tree.find("alias") != nil })
		h.app.toggleFolder(p, p.tree.find("alias"))
		h.settleUntil("alias/B.txt in project tree", func() bool { return p.tree.find("alias/B.txt") != nil })
		h.rightClickAt(h.treeRowHit("B.txt").Bounds)
		h.popupClick(h.shared("desktop.files.rename"))
		h.clickShared("desktop.files.name")
		if err := h.driver.SelectText(0, len("B.txt")); err != nil {
			t.Fatal(err)
		}
		h.typeText(newName)
		h.clickShared("desktop.files.renameAction")
		h.settleUntil("renamed tree row and moved alias editor", func() bool {
			return p.tree.find("alias/"+newName) != nil && p.docs.byPath(newAliasPath) == doc && !d.loading
		})

		h.click(center(h.tabHit(newName)))
		h.click(center(h.hit(doc.hit)))
		doc.view.GoToLine(1)
		h.typeText("RENAMED-DRAFT\n")

		h.app.selectDiff(p, d.id)
		h.redraw()
		h.settle()
		if d.after != nil && (!d.after.view.ReadOnly() || strings.Contains(d.after.view.TextSnapshot().String(), "RENAMED-DRAFT")) {
			t.Fatal("old Diff still shows or targets the renamed alias editor")
		}
		h.clickShared("git.openFile")
		h.settle()
		if p.selectedDocument(p.docs.group) == doc {
			t.Fatal("old Diff Open File selected the renamed alias editor")
		}
	})

	t.Run("session-and-trust-boundary", func(t *testing.T) {
		root := filepath.Join(string(filepath.Separator), "host-project")
		aliasPath := filepath.Join(root, "alias", "B.txt")
		canonicalPath := filepath.Join(root, "src", "B.txt")
		binding := core.NewRemoteWorkspace(root, "/host/project", nil)
		binding.Attach("first")
		doc := &document{id: 1, path: aliasPath}
		p := &project{
			root:   root,
			ctx:    core.WithRemoteWorkspace(context.Background(), binding),
			remote: &remoteProject{binding: binding, session: "first"},
			docs:   documentSet{list: []*document{doc}},
			terms: terminalSet{
				bench: core.EditorWorkbench{
					Groups: []core.EditorGroup{{
						ID:       "editor:1",
						Members:  []string{documentMember(doc.id)},
						Selected: documentMember(doc.id),
					}},
				},
			},
		}
		p.trust.codeAllowed.Store(true)
		d := &diffTab{
			id:            1,
			root:          root,
			change:        core.GitChange{Path: "src/B.txt"},
			aliasDocument: fileMenuDocumentRef{id: doc.id, session: "first", path: aliasPath},
		}
		if got := d.boundAliasDocument(p); got != doc || d.documentPath(p) != aliasPath {
			t.Fatalf("trusted current session returned (%v, %q), want alias doc %q", got, d.documentPath(p), aliasPath)
		}
		p.trust.codeAllowed.Store(false)
		if got := d.boundAliasDocument(p); got != nil || d.documentPath(p) != canonicalPath {
			t.Fatalf("revoked trust kept alias binding (%v, %q)", got, d.documentPath(p))
		}
		p.trust.codeAllowed.Store(true)
		binding.Detach()
		if got := d.boundAliasDocument(p); got != nil {
			t.Fatalf("detached remote workspace kept alias binding %v", got)
		}
		p.remote.session = "second"
		binding.Attach("second")
		if got := d.boundAliasDocument(p); got != nil {
			t.Fatalf("replacement remote session reused old alias binding %v", got)
		}
		d.aliasDocument.session = "second"
		if got := d.boundAliasDocument(p); got != doc {
			t.Fatalf("replacement session rejected its own alias binding %v", got)
		}
	})

	t.Run("concurrent-reconnect-keeps-matching-alias", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("requires permission to create a directory symlink")
		}
		root := fileMenuDiffTestRoot(t)
		const relPath = "src/B.txt"
		fileMenuDiffRepository(t, root, relPath, "other/B.txt")
		fileMenuDiffLink(t, "src", filepath.Join(root, "alias"))

		aliasPath := filepath.Join(root, "alias", "B.txt")
		otherPath := filepath.Join(root, "other", "B.txt")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		kernel := &gatedAliasReconnectKernel{
			gitKernel:    gitKernel{Client: core.NewClient()},
			aliasPath:    aliasPath,
			otherPath:    otherPath,
			aliasStarted: make(chan struct{}),
			releaseAlias: make(chan struct{}),
			otherDone:    make(chan struct{}),
			stop:         ctx.Done(),
		}
		defer kernel.unblock()

		h := newHarness(t, kernel)
		p := h.openTree(t, root)
		h.settleUntil("src/B.txt change in status", func() bool {
			_, ok := p.git.changeAt(relPath)
			return ok
		})

		h.app.openChange(p, changeNamed(t, p, relPath), surfaceButton)
		d := fileMenuDiffReady(h, p, relPath)

		aliasDoc := h.openTreeFileTab(p, aliasPath)
		select {
		case <-kernel.aliasStarted:
		case <-ctx.Done():
			t.Fatal("timed out waiting for alias reconnect lookup")
		}

		h.openTreeFileTab(p, otherPath)
		select {
		case <-kernel.otherDone:
		case <-ctx.Done():
			t.Fatal("timed out waiting for non-alias reconnect lookup")
		}
		h.driver.Pump()
		kernel.unblock()

		h.settleUntil("Diff bound to matching alias after non-alias finished", func() bool {
			return d.boundAliasDocument(p) == aliasDoc
		})
		h.app.selectDiff(p, d.id)
		h.redraw()
		h.await("Diff Open File button after concurrent reconnect", func() bool {
			_, shown := h.findPageHit(h.shared("git.openFile"))
			return shown
		})
		h.clickShared("git.openFile")
		h.settleUntil("returned to matching alias document", func() bool {
			return p.selectedDocument(p.docs.group) == aliasDoc
		})
	})
}

type gatedAliasReconnectKernel struct {
	gitKernel
	aliasPath    string
	otherPath    string
	aliasStarted chan struct{}
	releaseAlias chan struct{}
	otherDone    chan struct{}
	stop         <-chan struct{}
	signalAlias  sync.Once
	unblockOnce  sync.Once
	signalOther  sync.Once
}

func (k *gatedAliasReconnectKernel) unblock() {
	k.unblockOnce.Do(func() { close(k.releaseAlias) })
}

func (k *gatedAliasReconnectKernel) ResolveGitFileContext(ctx context.Context, root, path string) (*core.GitFileContext, error) {
	if path == k.aliasPath {
		k.signalAlias.Do(func() { close(k.aliasStarted) })
		select {
		case <-k.releaseAlias:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-k.stop:
			return nil, context.Canceled
		}
	}
	res, err := k.gitKernel.ResolveGitFileContext(ctx, root, path)
	if path == k.otherPath {
		k.signalOther.Do(func() { close(k.otherDone) })
	}
	return res, err
}
