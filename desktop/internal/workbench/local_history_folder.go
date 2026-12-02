package workbench

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// The Local History of a folder, or of the whole project, lists the changes of the files under
// it as Core groups them (history.directoryEvents): a batch a Git operation or a deletion took
// is one change, every other snapshot one of its own. A file a change saved that no longer
// exists is marked deleted and can be restored from its newest snapshot (#2631).

// folderHistoryState is the Local History dialog of one folder.
type folderHistoryState struct {
	open, loading, busy bool
	// dir is the folder's project-relative path, empty for the whole project.
	dir string
	// deletedOnly keeps only the snapshots of files that no longer exist.
	deletedOnly bool
	events      []core.HistoryDirectoryEvent
	truncated   bool
	// event and file are the selected change and the selected file in it, -1 for none.
	event, file         int
	eventList, fileList ui.ListState
	// preview is the selected file's snapshot text, previewID the entry it belongs to.
	preview, previewID string
	previewReady       bool
	failure            string
	// generation drops the answer of a listing an earlier one has replaced.
	generation int
}

// openFolderHistory shows the Local History of the project-relative folder dir, empty for the
// whole project.
func (a *App) openFolderHistory(p *project, dir string) {
	if _, ok := a.kernel.(localHistoryKernel); !ok || p == nil || p.standalone || a.refuseRemote(p, "local_history") {
		return
	}
	p.folderHistory = folderHistoryState{open: true, dir: dir, event: -1, file: -1}
	a.loadFolderHistory(p)
}

// loadFolderHistory lists the folder's changes again, keeping the selected change when it is
// still listed.
func (a *App) loadFolderHistory(p *project) {
	kernel, ok := a.kernel.(localHistoryKernel)
	h := &p.folderHistory
	if !ok || !h.open {
		return
	}
	storage, ok := a.localHistoryDirectory(p.root)
	if !ok {
		return
	}
	keep := ""
	if h.event >= 0 && h.event < len(h.events) {
		keep = h.events[h.event].ID
	}
	h.generation++
	generation, root, dir, deletedOnly := h.generation, p.root, h.dir, h.deletedOnly
	h.loading, h.failure = true, ""
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		listed, err := kernel.DirectoryHistoryEvents(ctx, root, storage, dir, deletedOnly)
		return func(a *App) {
			h := &p.folderHistory
			if !h.open || h.generation != generation {
				return
			}
			h.loading = false
			if err != nil {
				h.failure = a.text.History.Failed(err.Error())
				return
			}
			h.events, h.truncated = listed.Events, listed.Truncated
			h.event, h.file, h.previewID, h.previewReady = -1, -1, "", false
			pick := 0
			for i, event := range h.events {
				if event.ID == keep {
					pick = i
				}
			}
			if len(h.events) > 0 {
				a.selectFolderHistoryEvent(p, pick)
			}
		}
	})
}

// selectFolderHistoryEvent selects one change and the first of its files.
func (a *App) selectFolderHistoryEvent(p *project, index int) {
	h := &p.folderHistory
	if index < 0 || index >= len(h.events) {
		return
	}
	h.event, h.file = index, -1
	h.fileList = ui.ListState{}
	a.selectFolderHistoryFile(p, 0)
}

// selectedEntry is the selected file's snapshot; ok is false when none is selected.
func (h *folderHistoryState) selectedEntry() (core.HistoryDirectoryEntry, bool) {
	if h.event < 0 || h.event >= len(h.events) {
		return core.HistoryDirectoryEntry{}, false
	}
	entries := h.events[h.event].Entries
	if h.file < 0 || h.file >= len(entries) {
		return core.HistoryDirectoryEntry{}, false
	}
	return entries[h.file], true
}

// selectFolderHistoryFile selects one file of the selected change and reads its snapshot for
// the preview.
func (a *App) selectFolderHistoryFile(p *project, index int) {
	kernel, ok := a.kernel.(localHistoryKernel)
	h := &p.folderHistory
	if !ok || h.event < 0 || h.event >= len(h.events) || index < 0 || index >= len(h.events[h.event].Entries) {
		return
	}
	h.file = index
	entry := h.events[h.event].Entries[index]
	if h.previewID == entry.ID {
		return
	}
	storage, ok := a.localHistoryDirectory(p.root)
	if !ok {
		return
	}
	h.preview, h.previewID, h.previewReady = "", entry.ID, false
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		text, err := kernel.HistoryContent(ctx, storage, entry.ContentPath)
		return func(a *App) {
			h := &p.folderHistory
			if h.previewID != entry.ID {
				return
			}
			if err != nil {
				h.failure = a.text.History.Failed(err.Error())
				return
			}
			h.preview, h.previewReady = text, true
		}
	})
}

// restorableDeleted is, for each listed file that no longer exists, its newest listed snapshot:
// what Restore All Deleted recreates. Events are newest first, so the first one seen wins.
func (h *folderHistoryState) restorableDeleted() []core.HistoryDirectoryEntry {
	var out []core.HistoryDirectoryEntry
	seen := map[string]bool{}
	for _, event := range h.events {
		for _, entry := range event.Entries {
			if entry.Exists || seen[entry.RelativePath] {
				continue
			}
			seen[entry.RelativePath] = true
			out = append(out, entry)
		}
	}
	return out
}

// restoreFolderHistoryFile restores the selected file from its snapshot: a file that still
// exists gets the text in its editor as one undoable edit, as the file's own Local History
// restores it; a deleted file is created again with that text.
func (a *App) restoreFolderHistoryFile(p *project) {
	h := &p.folderHistory
	entry, ok := h.selectedEntry()
	if !ok || h.busy || !h.previewReady || h.previewID != entry.ID {
		return
	}
	full := filepath.Join(p.root, filepath.FromSlash(entry.RelativePath))
	if _, err := os.Lstat(full); err == nil {
		a.restoreHistoryText(p, full, h.preview, func() { h.open = false })
		return
	}
	a.recreateDeletedFiles(p, []core.HistoryDirectoryEntry{entry})
}

// restoreAllDeleted creates again every listed file that no longer exists, from its newest
// snapshot.
func (a *App) restoreAllDeleted(p *project) {
	a.recreateDeletedFiles(p, p.folderHistory.restorableDeleted())
}

// recreateDeletedFiles writes each entry's snapshot to its file, creating the folders it sits
// in, in the background. A file that exists again meanwhile is left as it is: restoring never
// overwrites a file on disk. The tree and the folder's history are read again after it.
func (a *App) recreateDeletedFiles(p *project, entries []core.HistoryDirectoryEntry) {
	kernel, ok := a.kernel.(localHistoryKernel)
	h := &p.folderHistory
	if !ok || h.busy || len(entries) == 0 {
		return
	}
	paths := make([]string, len(entries))
	for i, entry := range entries {
		paths[i] = entry.RelativePath
	}
	if a.rejectRemovalWrite(p, "local_history_restore", paths...) {
		return
	}
	storage, ok := a.localHistoryDirectory(p.root)
	if !ok {
		return
	}
	root := p.root
	h.busy, h.failure = true, ""
	p.tree.beginWrite()
	a.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
		var restored []string
		var failure error
		for _, entry := range entries {
			if err := recreateFromHistory(ctx, kernel, root, storage, entry); err != nil {
				failure = err
				continue
			}
			restored = append(restored, entry.RelativePath)
		}
		return func(a *App) {
			defer p.tree.endWrite()
			h := &p.folderHistory
			h.busy = false
			if failure != nil {
				a.operationFailed("local_history_restore", documentLogError(failure))
				h.failure = a.text.History.Failed(treeErrorReason(failure))
			}
			if len(restored) == 0 {
				return
			}
			a.performed("localHistory.restoreDeleted", surfaceButton)
			a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.history.folder.restored", map[string]string{"count": strconv.Itoa(len(restored))}))
			a.listTree(p, restoredTreeFolders(p, restored)...)
			a.loadGit(p)
			a.loadFolderHistory(p)
		}
	})
}

// errRestoreTargetExists says a deleted file was created again before its restore wrote it.
var errRestoreTargetExists = errors.New("file exists again")

// recreateFromHistory writes entry's snapshot to its file under root, creating the folders it
// sits in, and fails rather than overwrite a file that exists.
func recreateFromHistory(ctx context.Context, kernel localHistoryKernel, root, storage string, entry core.HistoryDirectoryEntry) error {
	text, err := kernel.HistoryContent(ctx, storage, entry.ContentPath)
	if err != nil {
		return err
	}
	full := filepath.Join(root, filepath.FromSlash(entry.RelativePath))
	if rel, inside := projectRelative(root, full); !inside || rel != entry.RelativePath {
		return errors.New("snapshot path is outside the project")
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return errRestoreTargetExists
	}
	if err != nil {
		return err
	}
	if _, err := file.WriteString(text); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// restoredTreeFolders are the folders the tree lists again after files were restored: for each
// file, the deepest folder above it the tree already holds, since the folders a restore created
// are new to it. The root's path in the tree is empty.
func restoredTreeFolders(p *project, restored []string) []string {
	var out []string
	for _, rel := range restored {
		dir := path.Dir(rel)
		for dir != "." && p.tree.find(dir) == nil {
			dir = path.Dir(dir)
		}
		if dir == "." {
			dir = ""
		}
		if !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	return out
}

// openFolderHistoryFile closes the folder's history and opens the selected file's own Local
// History at the selected snapshot, where it can be compared, labelled or deleted.
func (a *App) openFolderHistoryFile(p *project) {
	h := &p.folderHistory
	entry, ok := h.selectedEntry()
	if !ok {
		return
	}
	h.open = false
	a.openLocalHistoryAt(p, filepath.Join(p.root, filepath.FromSlash(entry.RelativePath)), entry.ID)
}
