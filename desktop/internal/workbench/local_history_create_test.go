package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// createHistoryKernel intercepts local history plan, record, and rename RPCs for deterministic
// busy-state synchronization and failure recovery assertions.
type createHistoryKernel struct {
	*testKernel
	mu            sync.Mutex
	planErr       error
	recordErr     error
	renameErr     error
	recordGate    <-chan struct{}
	recordStarted func()
}

func (k *createHistoryKernel) PlanHistoryEvent(ctx context.Context, event string) ([]core.HistorySnapshotPlan, error) {
	k.mu.Lock()
	err := k.planErr
	k.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return k.testKernel.PlanHistoryEvent(ctx, event)
}

func (k *createHistoryKernel) RecordHistory(ctx context.Context, workspaceRoot, storageRoot, path, reason, content string, actor *core.HistoryActor, policy core.HistoryPolicy) (*core.HistoryEntry, error) {
	k.mu.Lock()
	gate := k.recordGate
	started := k.recordStarted
	err := k.recordErr
	k.mu.Unlock()
	if started != nil {
		started()
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return k.testKernel.RecordHistory(ctx, workspaceRoot, storageRoot, path, reason, content, actor, policy)
}

func (k *createHistoryKernel) RenameHistory(ctx context.Context, storageRoot, path, id, label string) error {
	k.mu.Lock()
	err := k.renameErr
	k.mu.Unlock()
	if err != nil {
		return err
	}
	return k.testKernel.RenameHistory(ctx, storageRoot, path, id, label)
}

func TestLocalHistoryContextMenuSubmenuAndCommandRegistered(t *testing.T) {
	action, ok := shortcuts.Find("localHistory.createEntry")
	if !ok {
		t.Fatalf("shortcuts.Find(%q) = false, want registered command", "localHistory.createEntry")
	}
	if action.Group != shortcuts.GroupProject {
		t.Fatalf("localHistory.createEntry group = %v, want %v", action.Group, shortcuts.GroupProject)
	}

	root := t.TempDir()
	writeTreeFiles(t, root, "src/main.txt")
	path := filepath.Join(root, "src", "main.txt")
	if err := os.WriteFile(path, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openTree(t, root)
	h.app.openFile(p, path)
	h.await("open main.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	h.settle()

	subLabel := h.shared("native.localHistory")
	showLabel := h.shared("desktop.history.show")
	createLabel := h.shared("desktop.contextMenu.createLocalHistoryEntry")

	// 1. Editor context menu exposes Local History submenu with Show and Create Entry.
	h.rightClickAt(h.topHit(d.hit))
	if h.hasPopupItem(showLabel) {
		t.Fatalf("editor menu should place %q inside %q submenu, not at top level", showLabel, subLabel)
	}
	if !h.hasPopupItem(subLabel) {
		t.Fatalf("editor context menu missing %q submenu", subLabel)
	}
	h.popupClick(subLabel)
	if !h.hasPopupItem(showLabel) || !h.hasPopupItem(createLabel) {
		t.Fatalf("editor Local History submenu items missing (show=%v create=%v)", h.hasPopupItem(showLabel), h.hasPopupItem(createLabel))
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 2. Editor tab context menu exposes Local History submenu with Show and Create Entry.
	h.rightClickAt(h.tabHit("main.txt"))
	if h.hasPopupItem(showLabel) {
		t.Fatalf("tab menu should place %q inside %q submenu, not at top level", showLabel, subLabel)
	}
	if !h.hasPopupItem(subLabel) {
		t.Fatalf("tab context menu missing %q submenu", subLabel)
	}
	h.popupClick(subLabel)
	if !h.hasPopupItem(showLabel) || !h.hasPopupItem(createLabel) {
		t.Fatalf("tab Local History submenu items missing (show=%v create=%v)", h.hasPopupItem(showLabel), h.hasPopupItem(createLabel))
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 3. Project tree folder row exposes Local History submenu with Show only (no Create Entry).
	h.rightClickNamed("src")
	if !h.hasPopupItem(subLabel) {
		t.Fatalf("project tree folder context menu missing %q submenu", subLabel)
	}
	h.popupClick(subLabel)
	if !h.hasPopupItem(showLabel) {
		t.Fatalf("project tree folder Local History submenu missing %q", showLabel)
	}
	if h.hasPopupItem(createLabel) {
		t.Fatalf("project tree folder Local History submenu should omit %q", createLabel)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 4. Project tree file row exposes Local History submenu with Show and Create Entry.
	srcNode := p.tree.find("src")
	if srcNode != nil && !srcNode.expanded {
		h.app.toggleFolder(p, srcNode)
		h.await("src folder expanded", func() bool { return srcNode.listed && p.tree.find("src/main.txt") != nil })
		h.settle()
	}
	h.rightClickNamed("main.txt")
	if !h.hasPopupItem(subLabel) {
		t.Fatalf("project tree file context menu missing %q submenu", subLabel)
	}
	h.popupClick(subLabel)
	if !h.hasPopupItem(showLabel) || !h.hasPopupItem(createLabel) {
		t.Fatalf("project tree file Local History submenu items missing (show=%v create=%v)", h.hasPopupItem(showLabel), h.hasPopupItem(createLabel))
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// 5. Standalone files omit Local History submenu and command.
	outside := filepath.Join(t.TempDir(), "standalone.txt")
	if err := os.WriteFile(outside, []byte("alone\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openStandaloneFile(outside)
	h.await("standalone file opened", func() bool {
		return h.app.project != nil && h.app.project.standalone && h.app.project.docs.byPath(outside) != nil
	})
	h.settle()
	sd := h.app.project.docs.byPath(outside)
	h.rightClickAt(h.topHit(sd.hit))
	if h.hasPopupItem(subLabel) {
		t.Fatalf("standalone editor menu should not show %q", subLabel)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if runCommand(h.app, "localHistory.createEntry") {
		t.Fatal("standalone project must not expose localHistory.createEntry command")
	}
}

func TestCreateLocalHistoryEntryFromEditorCapturesUnsavedBufferAndDeduplicates(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/main.txt")
	path := filepath.Join(root, "src", "main.txt")
	if err := os.WriteFile(path, []byte("disk v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	h.app.settings.DisableAutoSave = true
	p := h.openTree(t, root)
	h.app.openFile(p, path)
	h.await("open main.txt", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	cur, _ := d.view.Text()
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(cur)}, Text: "unsaved v2\n"}}); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Disk remains unchanged while editor buffer holds unsaved text.
	if disk, err := os.ReadFile(path); err != nil || string(disk) != "disk v1\n" {
		t.Fatalf("disk changed unexpectedly: %q (%v)", string(disk), err)
	}

	// Open Create Local History Entry modal from editor context menu.
	h.rightClickAt(h.topHit(d.hit))
	h.popupClick(h.shared("native.localHistory"))
	h.popupClick(h.shared("desktop.contextMenu.createLocalHistoryEntry"))
	h.settle()

	words := h.app.text.History
	if !p.history.create.open || !h.shows(words.CreateEntry) || !h.shows("src/main.txt") {
		t.Fatalf("create modal state open=%v, titleShown=%v, relShown=%v", p.history.create.open, h.shows(words.CreateEntry), h.shows("src/main.txt"))
	}

	h.typeInto(words.NamePrompt, func() { p.history.create.label.SetText("") }, "Checkpoint alpha")
	h.click(center(h.pageHit(h.shared("desktop.files.create")).Bounds))
	h.await("manual entry created", func() bool {
		return !p.history.create.open && !p.history.create.busy && h.app.notice == words.EntryCreated
	})

	if len(h.app.notifications.list) == 0 || h.app.notifications.list[0].kind != ui.ToastSuccess {
		t.Fatalf("latest notification = %+v, want ToastSuccess", h.app.notifications.list)
	}
	if !slices.Contains(recordedPerformedActions(logger), [2]string{"localHistory.createEntry", string(surfaceButton)}) {
		t.Fatalf("performed actions = %v, want localHistory.createEntry from button", recordedPerformedActions(logger))
	}

	// Verify Core stored the unsaved buffer text with the user actor and label.
	storage, ok := h.app.localHistoryDirectory(root)
	if !ok {
		t.Fatal("missing localHistoryDirectory")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := h.app.kernel.(localHistoryKernel).HistoryEntries(ctx, root, storage, "src/main.txt")
	if err != nil || len(entries) != 1 {
		t.Fatalf("HistoryEntries = %+v, err=%v; want 1 entry", entries, err)
	}
	if entries[0].Label != "Checkpoint alpha" || entries[0].Reason != "saved" || entries[0].Actor == nil || entries[0].Actor.Kind != core.HistoryActorUser {
		t.Fatalf("created entry = %+v, want labeled user saved snapshot", entries[0])
	}
	gotText, err := h.app.kernel.(localHistoryKernel).HistoryContent(ctx, storage, entries[0].ContentPath)
	if err != nil || gotText != "unsaved v2\n" {
		t.Fatalf("snapshot content = %q (%v), want %q", gotText, err, "unsaved v2\n")
	}

	// Show Local History displays the labeled snapshot.
	h.rightClickAt(h.topHit(d.hit))
	h.popupClick(h.shared("native.localHistory"))
	h.popupClick(h.shared("desktop.history.show"))
	h.await("Show Local History loaded", func() bool {
		return p.history.open && !p.history.loading && len(p.history.entries) == 1
	})
	if !h.shows("Checkpoint alpha") {
		t.Fatalf("Local History dialog does not display label %q", "Checkpoint alpha")
	}
	h.app.closeLocalHistory(p)
	h.settle()

	// Triggering Create Local History Entry via Command Palette with unchanged text deduplicates.
	if !runCommand(h.app, "localHistory.createEntry") {
		t.Fatal("command palette did not run localHistory.createEntry")
	}
	h.settle()
	if !p.history.create.open {
		t.Fatal("localHistory.createEntry command did not open create modal")
	}
	h.typeInto(words.NamePrompt, func() { p.history.create.label.SetText("") }, "Duplicate ignored")
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.await("duplicate snapshot notice", func() bool {
		return !p.history.create.open && !p.history.create.busy && h.app.notice == words.NoChanges
	})
	if len(h.app.notifications.list) == 0 || h.app.notifications.list[0].kind != ui.ToastInfo {
		t.Fatalf("duplicate notification = %+v, want ToastInfo", h.app.notifications.list)
	}
	entriesAfter, err := h.app.kernel.(localHistoryKernel).HistoryEntries(ctx, root, storage, "src/main.txt")
	if err != nil || len(entriesAfter) != 1 || entriesAfter[0].Label != "Checkpoint alpha" {
		t.Fatalf("entries after deduplicated submit = %+v (err=%v), want 1 entry keeping Checkpoint alpha", entriesAfter, err)
	}
}

func TestCreateLocalHistoryEntryFromTreeFileClosedEncodedAndDirectoryShow(t *testing.T) {
	root := t.TempDir()
	// UTF-16LE with BOM so closed-file read exercises Core decoding as well.
	wide := []byte{0xff, 0xfe, 'w', 0, 'i', 0, 'd', 0, 'e', 0, '\n', 0}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "sub", "wide.txt")
	if err := os.WriteFile(filePath, wide, 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"zh-Hans"})
	p := h.openTree(t, root)
	subNode := p.tree.find("sub")
	h.app.toggleFolder(p, subNode)
	awaitDocumentState(t, h, func() bool { return subNode.listed && p.tree.find("sub/wide.txt") != nil })
	h.settle()

	// Closed file from project tree with whitespace-only label records an unlabeled snapshot.
	h.rightClickNamed("wide.txt")
	h.popupClick(h.shared("native.localHistory"))
	h.popupClick(h.shared("desktop.contextMenu.createLocalHistoryEntry"))
	h.settle()
	words := h.app.text.History
	h.typeInto(words.NamePrompt, func() { p.history.create.label.SetText("") }, "   ")
	h.click(center(h.pageHit(h.shared("desktop.files.create")).Bounds))
	h.await("closed file snapshot created", func() bool {
		return !p.history.create.open && !p.history.create.busy && h.app.notice == words.EntryCreated
	})

	storage, _ := h.app.localHistoryDirectory(root)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := h.app.kernel.(localHistoryKernel).HistoryEntries(ctx, root, storage, "sub/wide.txt")
	if err != nil || len(entries) != 1 || entries[0].Label != "" {
		t.Fatalf("closed UTF-16 entries = %+v (err=%v), want 1 unlabeled entry", entries, err)
	}
	text, err := h.app.kernel.(localHistoryKernel).HistoryContent(ctx, storage, entries[0].ContentPath)
	if err != nil || text != "wide\n" {
		t.Fatalf("decoded content = %q (%v), want %q", text, err, "wide\n")
	}

	// Folder row opens directory Local History and lists the manual snapshot.
	h.rightClickNamed("sub")
	h.popupClick(h.shared("native.localHistory"))
	h.popupClick(h.shared("desktop.history.show"))
	h.await("directory Local History loaded", func() bool {
		return p.history.open && p.history.directory && !p.history.loading && len(p.history.events) >= 1
	})
	eventsBefore := len(p.history.events)
	wideV2 := []byte{0xff, 0xfe, 'v', 0, '2', 0, '\n', 0}
	if err := os.WriteFile(filePath, wideV2, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openCreateLocalHistoryEntry(p, filePath)
	h.settle()
	h.typeInto(words.NamePrompt, func() { p.history.create.label.SetText("") }, "Folder refresh")
	h.click(center(h.pageHit(h.shared("desktop.files.create")).Bounds))
	h.await("directory Local History refreshed after manual entry", func() bool {
		return !p.history.create.open && !p.history.create.busy && p.history.open && p.history.directory && !p.history.loading && len(p.history.events) > eventsBefore
	})
	h.app.closeLocalHistory(p)
}

func TestCreateLocalHistoryEntryBusyErrorsAndCancel(t *testing.T) {
	t.Run("busy-disables-controls-and-survives-history-refresh", func(t *testing.T) {
		kernel := &createHistoryKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		root := t.TempDir()
		writeTreeFiles(t, root, "note.txt")
		path := filepath.Join(root, "note.txt")
		if err := os.WriteFile(path, []byte("alpha\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		p := h.openTree(t, root)
		words := h.app.text.History

		gate := make(chan struct{})
		var closeGate sync.Once
		defer closeGate.Do(func() { close(gate) })
		started := make(chan struct{})
		var markStarted sync.Once
		kernel.mu.Lock()
		kernel.recordGate = gate
		kernel.recordStarted = func() { markStarted.Do(func() { close(started) }) }
		kernel.mu.Unlock()

		h.app.openCreateLocalHistoryEntry(p, path)
		h.settle()
		h.typeInto(words.NamePrompt, func() { p.history.create.label.SetText("") }, "Busy snapshot")
		h.sendClick(center(h.pageHit(h.shared("desktop.files.create")).Bounds))

		timer := time.NewTimer(5 * time.Second)
		select {
		case <-started:
			timer.Stop()
		case <-timer.C:
			t.Fatal("timed out waiting for RecordHistory to enter gated execution")
		}
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}

		if !p.history.create.busy || !p.history.create.open {
			t.Fatalf("create state while gated: busy=%v open=%v, want both true", p.history.create.busy, p.history.create.open)
		}
		if !h.pageHit(words.NamePrompt).Disabled ||
			!h.pageHit(h.shared("desktop.files.cancel")).Disabled ||
			!h.pageHit(h.shared("desktop.files.create")).Disabled {
			t.Fatal("modal field and buttons must be disabled while busy")
		}
		// Escape / close must not drop an in-flight create operation.
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.app.closeCreateLocalHistoryEntry(p)
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !p.history.create.open || !p.history.create.busy {
			t.Fatal("busy create modal closed before background write completed")
		}

		// Opening Show Local History must preserve in-flight create state.
		h.app.openLocalHistory(p, path)
		h.await("history modal loaded", func() bool { return p.history.open && !p.history.loading })
		if !p.history.create.open || !p.history.create.busy {
			t.Fatal("openLocalHistoryAt cleared active create modal state")
		}

		closeGate.Do(func() { close(gate) })
		h.await("create finished and refreshed open history", func() bool {
			return !p.history.create.open && !p.history.create.busy && len(p.history.entries) == 1 && p.history.entries[0].Label == "Busy snapshot"
		})
		h.app.closeLocalHistory(p)
	})

	t.Run("binary-file-and-core-errors-keep-dialog-and-log", func(t *testing.T) {
		kernel := &createHistoryKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		root := t.TempDir()
		binPath := filepath.Join(root, "blob.bin")
		if err := os.WriteFile(binPath, []byte("PNG\x00binary\x00data"), 0o600); err != nil {
			t.Fatal(err)
		}
		invalidPath := filepath.Join(root, "raw.dat")
		if err := os.WriteFile(invalidPath, []byte{0, 1, 2, 0xff, 0}, 0o600); err != nil {
			t.Fatal(err)
		}
		textPath := filepath.Join(root, "doc.txt")
		if err := os.WriteFile(textPath, []byte("hello\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		p := h.openTree(t, root)
		words := h.app.text.History

		// 1. Binary and undecodable closed files show TextFilesOnly error and log operationFailed.
		for _, badPath := range []string{binPath, invalidPath} {
			h.app.openCreateLocalHistoryEntry(p, badPath)
			h.settle()
			h.click(center(h.pageHit(h.shared("desktop.files.create")).Bounds))
			h.await("binary create error shown", func() bool {
				return !p.history.create.busy && p.history.create.err != ""
			})
			if p.history.create.err != words.TextFilesOnly {
				t.Fatalf("create err for %s = %q, want %q", filepath.Base(badPath), p.history.create.err, words.TextFilesOnly)
			}
			if !p.history.create.open || h.pageHit(h.shared("desktop.files.create")).Disabled {
				t.Fatal("binary error should keep create dialog open with enabled retry/cancel buttons")
			}
			h.click(center(h.pageHit(h.shared("desktop.files.cancel")).Bounds))
			h.settle()
			if p.history.create.open {
				t.Fatal("Cancel button did not close create dialog")
			}
		}

		// 2. Plan/Record Core failure keeps dialog open and recovers on retry.
		kernel.mu.Lock()
		kernel.recordErr = errors.New("storage read-only")
		kernel.mu.Unlock()
		h.app.openCreateLocalHistoryEntry(p, textPath)
		h.settle()
		h.typeInto(words.NamePrompt, func() { p.history.create.label.SetText("") }, "Retry label")
		h.click(center(h.pageHit(h.shared("desktop.files.create")).Bounds))
		h.await("record failure surfaced", func() bool {
			return !p.history.create.busy && strings.Contains(p.history.create.err, "storage read-only")
		})
		if !p.history.create.open {
			t.Fatal("create dialog closed on RecordHistory failure")
		}

		kernel.mu.Lock()
		kernel.recordErr = nil
		kernel.mu.Unlock()
		h.click(center(h.pageHit(h.shared("desktop.files.create")).Bounds))
		h.await("retry succeeded", func() bool {
			return !p.history.create.open && !p.history.create.busy && h.app.notice == words.EntryCreated
		})

		// 3. RenameHistory failure after new snapshot refreshes open history and keeps error visible.
		if err := os.WriteFile(textPath, []byte("hello v2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.openLocalHistory(p, textPath)
		h.await("history loaded before rename failure", func() bool { return p.history.open && len(p.history.entries) == 1 })
		kernel.mu.Lock()
		kernel.renameErr = errors.New("label store locked")
		kernel.mu.Unlock()
		h.app.openCreateLocalHistoryEntry(p, textPath)
		h.settle()
		h.typeInto(words.NamePrompt, func() { p.history.create.label.SetText("") }, "Failed label")
		h.click(center(h.pageHit(h.shared("desktop.files.create")).Bounds))
		h.await("rename failure surfaced and history refreshed", func() bool {
			return !p.history.create.busy && strings.Contains(p.history.create.err, "label store locked") && len(p.history.entries) == 2
		})
		h.click(center(h.pageHit(h.shared("desktop.files.cancel")).Bounds))
		h.app.closeLocalHistory(p)

		logger.mu.Lock()
		defer logger.mu.Unlock()
		var opFailedCount int
		for _, ev := range logger.events {
			if ev.Event == operationFailedEvent && ev.Level == operationFailedLevel && ev.Fields["operation"] == "local_history_create" {
				opFailedCount++
			}
		}
		if opFailedCount < 3 {
			t.Fatalf("local_history_create operationFailed count = %d, want >= 3", opFailedCount)
		}
	})

	t.Run("cancel-does-not-call-core", func(t *testing.T) {
		kernel := &createHistoryKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		root := t.TempDir()
		path := filepath.Join(root, "plain.txt")
		if err := os.WriteFile(path, []byte("clean\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		p := h.openTree(t, root)
		var called atomic.Bool
		kernel.mu.Lock()
		kernel.recordStarted = func() { called.Store(true) }
		kernel.mu.Unlock()

		h.app.openCreateLocalHistoryEntry(p, path)
		h.settle()
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if p.history.create.open || called.Load() {
			t.Fatalf("after cancel: open=%v called=%v, want false/false", p.history.create.open, called.Load())
		}
	})
}

type nonLocalHistoryKernel struct{ Kernel }

func hasCommand(a *App, id string) bool {
	return slices.ContainsFunc(a.commands(), func(c command) bool { return c.id == id })
}

func TestLocalHistoryShowCommandGuards(t *testing.T) {
	t.Run("in-project-file-and-root-directory-menu-allowed", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "src/main.txt")
		path := filepath.Join(root, "src", "main.txt")
		if err := os.WriteFile(path, []byte("hello\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openTree(t, root)
		h.app.openFile(p, path)
		h.await("open main.txt", func() bool { return p.docs.byPath(path) != nil })
		h.settle()

		if !hasCommand(h.app, "localHistory.show") || !hasCommand(h.app, "localHistory.createEntry") {
			t.Fatalf("expected both localHistory commands for in-project file (show=%v create=%v)",
				hasCommand(h.app, "localHistory.show"), hasCommand(h.app, "localHistory.createEntry"))
		}
		if !runCommand(h.app, "localHistory.show") {
			t.Fatal("command palette failed to run localHistory.show on in-project file")
		}
		h.await("localHistory.show opened modal", func() bool { return p.history.open && !p.history.loading })
		h.app.closeLocalHistory(p)
		h.settle()

		// Project root directory tree row still opens directory Local History through localHistoryMenu.
		h.rightClickNamed(filepath.Base(root))
		subLabel := h.shared("native.localHistory")
		if !h.hasPopupItem(subLabel) {
			t.Fatalf("project root context menu missing %q submenu", subLabel)
		}
		h.popupClick(subLabel)
		showLabel := h.shared("desktop.history.show")
		if !h.hasPopupItem(showLabel) {
			t.Fatalf("project root Local History submenu missing %q", showLabel)
		}
		h.popupClick(showLabel)
		h.await("directory local history opened on project root", func() bool {
			return p.history.open && p.history.directory && p.history.path == root && !p.history.loading
		})
		h.app.closeLocalHistory(p)
	})

	t.Run("standalone-omits", func(t *testing.T) {
		outside := filepath.Join(t.TempDir(), "standalone.txt")
		if err := os.WriteFile(outside, []byte("alone\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.app.openStandaloneFile(outside)
		h.await("standalone file opened", func() bool {
			return h.app.project != nil && h.app.project.standalone && h.app.project.docs.byPath(outside) != nil
		})
		h.settle()
		if hasCommand(h.app, "localHistory.show") || hasCommand(h.app, "localHistory.createEntry") {
			t.Fatalf("standalone file exposed localHistory commands (show=%v create=%v)",
				hasCommand(h.app, "localHistory.show"), hasCommand(h.app, "localHistory.createEntry"))
		}
		if runCommand(h.app, "localHistory.show") {
			t.Fatal("standalone file must not run localHistory.show")
		}
	})

	t.Run("outside-project-file-omits", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "in.txt")
		outside := filepath.Join(t.TempDir(), "outside.txt")
		if err := os.WriteFile(outside, []byte("external\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openTree(t, root)
		h.app.openFile(p, outside)
		h.await("outside file opened", func() bool {
			d := p.selectedDocument(p.docs.group)
			return d != nil && d.path == outside
		})
		h.settle()
		if hasCommand(h.app, "localHistory.show") || hasCommand(h.app, "localHistory.createEntry") {
			t.Fatalf("outside-project file exposed localHistory commands (show=%v create=%v)",
				hasCommand(h.app, "localHistory.show"), hasCommand(h.app, "localHistory.createEntry"))
		}
	})

	t.Run("remote-workspace-omits", func(t *testing.T) {
		h, k, _, _ := remoteWorkspaceHarness(t)
		k.put(remoteTestReadme, "# Remote\n")
		p := h.openRemoteTestProject(t)
		d := h.openRemoteFile(t, p, "README.md")
		if d == nil {
			t.Fatal("remote README.md did not open")
		}
		if hasCommand(h.app, "localHistory.show") || hasCommand(h.app, "localHistory.createEntry") {
			t.Fatalf("remote workspace exposed localHistory commands (show=%v create=%v)",
				hasCommand(h.app, "localHistory.show"), hasCommand(h.app, "localHistory.createEntry"))
		}
	})

	t.Run("missing-kernel-omits", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "in.txt")
		path := filepath.Join(root, "in.txt")
		h := newHarnessWithLanguages(t, nonLocalHistoryKernel{&testKernel{Client: core.NewClient()}}, []string{"en-US"})
		p := h.openTree(t, root)
		h.app.openFile(p, path)
		h.await("open in.txt", func() bool { return p.docs.byPath(path) != nil })
		h.settle()
		if hasCommand(h.app, "localHistory.show") || hasCommand(h.app, "localHistory.createEntry") {
			t.Fatalf("non-localHistory kernel exposed localHistory commands (show=%v create=%v)",
				hasCommand(h.app, "localHistory.show"), hasCommand(h.app, "localHistory.createEntry"))
		}
	})
}
