package workbench

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/ui"
)

// Local history keeps versioned snapshots of the project's files. Core stores and
// prunes them and decides which snapshots an event takes (history.planEvent); the
// host names the event, supplies the text and chooses where the snapshots live:
// the client's own data directory, one folder per project (localHistoryDirectory),
// never the project or the installed application.

// localHistoryKernel is the part of Core local history uses.
type localHistoryKernel interface {
	PlanHistoryEvent(context.Context, string) ([]core.HistorySnapshotPlan, error)
	RecordHistory(ctx context.Context, workspaceRoot, storageRoot, path, reason, content string, policy core.HistoryPolicy) (*core.HistoryEntry, error)
	PreviewHistoryIgnore(ctx context.Context, rules core.HistoryIgnoreRules, workspaceRoot, path string) (core.HistoryIgnorePreview, error)
	LocalHistoryUsage(ctx context.Context, storageRoot string, limitBytes uint64) (core.HistoryUsage, error)
	ClearHistory(ctx context.Context, storageRoot string) error
	HistoryEntries(ctx context.Context, workspaceRoot, storageRoot, path string) ([]core.HistoryEntry, error)
	HistoryContent(ctx context.Context, storageRoot, contentPath string) (string, error)
	RenameHistory(ctx context.Context, storageRoot, path, id, label string) error
	DeleteHistory(ctx context.Context, storageRoot, path, id string) error
	RelocateHistory(ctx context.Context, storageRoot, source, destination string) error
	SnapshotHistoryBatch(ctx context.Context, workspaceRoot, storageRoot, reason string, paths []string, vcs *core.HistorySnapshotVcs, policy core.HistoryPolicy) (core.HistorySnapshotBatch, error)
	DirectoryHistoryEvents(ctx context.Context, workspaceRoot, storageRoot, directory string, deletedOnly bool) (core.HistoryDirectoryEvents, error)
}

// localHistoryDirectory is where the snapshots of the project at root are kept: the client's own
// data directory, <store>/LocalHistory/<hash of the project path>, as the shelves are. It is
// never the project, the installed application or the older Lithe's data folder, which this
// client only ever reads to import from. ok is false when the client has no data directory.
func (a *App) localHistoryDirectory(root string) (string, bool) {
	if a.store == nil {
		return "", false
	}
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return filepath.Join(a.store.Dir(), "LocalHistory", hex.EncodeToString(sum[:8])), true
}

// historyTexts is the text an event supplies for each snapshot source. beforeText, afterText
// and bufferText are immutable texts a window-thread caller hands over without copying them;
// the background job copies them into before, after and buffer when it runs (see resolved).
type historyTexts struct {
	before, after, buffer             []byte
	beforeText, afterText, bufferText rope.Rope
}

// resolved is t with the bytes of beforeText, afterText and bufferText copied in, where the
// caller gave a text rather than bytes. It copies, so it belongs on a background job.
func (t historyTexts) resolved() historyTexts {
	if t.before == nil && t.beforeText.Len() > 0 {
		t.before = t.beforeText.Bytes()
	}
	if t.after == nil && t.afterText.Len() > 0 {
		t.after = t.afterText.Bytes()
	}
	if t.buffer == nil && t.bufferText.Len() > 0 {
		t.buffer = t.bufferText.Bytes()
	}
	return t
}

// recordLocalHistory records the snapshots Core plans for event on the file at path,
// in the background. A text that is absent or not UTF-8 is not recorded. Failures are
// logged and never interrupt the edit that caused them.
func (a *App) recordLocalHistory(p *project, path, event string, texts historyTexts) {
	a.localHistoryJob(p, func(ctx context.Context, kernel localHistoryKernel, root, storage string, policy core.HistoryPolicy) error {
		rel, inside := projectRelative(root, path)
		if !inside {
			return nil
		}
		return recordPlannedHistory(ctx, kernel, root, storage, rel, event, texts.resolved(), policy)
	})
}

// renamedLocalHistory records the text a rename moves away from, then moves the
// file's or folder's snapshots to its new path, in that order. before is nil for a
// folder or a file whose text was not read.
func (a *App) renamedLocalHistory(p *project, oldPath, newPath string, before []byte) {
	a.localHistoryJob(p, func(ctx context.Context, kernel localHistoryKernel, root, storage string, policy core.HistoryPolicy) error {
		oldRel, inside := projectRelative(root, oldPath)
		newRel, insideToo := projectRelative(root, newPath)
		if !inside || !insideToo {
			return nil
		}
		if before != nil {
			if err := recordPlannedHistory(ctx, kernel, root, storage, oldRel, "beforeRename", historyTexts{before: before}, policy); err != nil {
				return err
			}
		}
		return kernel.RelocateHistory(ctx, storage, oldRel, newRel)
	})
}

// localHistoryJob runs one local history step for the project in the background and
// logs its failure. The step records under the user's local history settings as they are
// when it is asked for.
func (a *App) localHistoryJob(p *project, work func(ctx context.Context, kernel localHistoryKernel, root, storage string, policy core.HistoryPolicy) error) {
	kernel, ok := a.kernel.(localHistoryKernel)
	// Core keys local history by the project's real folder on this computer, which a remote
	// workspace's placeholder is not, so a remote workspace keeps none yet (#2231).
	if !ok || p == nil || p.standalone || p.remote != nil {
		return
	}
	root, policy := p.root, a.settings.LocalHistory.Policy()
	storage, ok := a.localHistoryDirectory(root)
	if !ok {
		return
	}
	p.tree.beginWrite()
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		err := work(ctx, kernel, root, storage, policy)
		return func(a *App) {
			defer p.tree.endWrite()
			if err != nil {
				a.backgroundFailed("local_history_record", err)
			}
		}
	})
}

// recordPlannedHistory records, under rel, each snapshot Core plans for event. Core leaves out a
// file policy's rules ignore and keeps the project's history under policy's limit.
func recordPlannedHistory(ctx context.Context, kernel localHistoryKernel, root, storage, rel, event string, texts historyTexts, policy core.HistoryPolicy) error {
	plan, err := kernel.PlanHistoryEvent(ctx, event)
	if err != nil {
		return err
	}
	for _, snapshot := range plan {
		var text []byte
		switch snapshot.Source {
		case "beforeChange":
			text = texts.before
		case "afterChange":
			text = texts.after
		case "editorBuffer":
			text = texts.buffer
		}
		if text == nil || !utf8.Valid(text) {
			continue
		}
		if _, err := kernel.RecordHistory(ctx, root, storage, rel, snapshot.Reason, string(text), policy); err != nil {
			return err
		}
	}
	return nil
}

// localHistoryReadLimit is the largest file a rename snapshots from disk.
const localHistoryReadLimit = 8 << 20

// readForLocalHistory is the text of the regular file at path for a snapshot, or nil
// for a folder, a large file or one that cannot be read.
func readForLocalHistory(path string) []byte {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > localHistoryReadLimit {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}

// localHistoryState is the Local History dialog of one file.
type localHistoryState struct {
	open, loading bool
	// path is the file's absolute path, rel its project-relative path.
	path, rel string
	entries   []core.HistoryEntry
	list      ui.ListState
	selected  int
	// preview is the selected snapshot's text, previewID the entry it belongs to.
	preview, previewID string
	// previewReady is true once preview holds the selected snapshot's text.
	previewReady bool
	label        ui.Field
	failure      string
	busy         bool
	// want is the snapshot to select once the list is read, empty for the newest.
	want string
}

// openLocalHistory shows the snapshots of the file at path.
func (a *App) openLocalHistory(p *project, path string) {
	a.openLocalHistoryAt(p, path, "")
}

// openLocalHistoryAt shows the snapshots of the file at path with the snapshot whose ID is
// want selected, or the newest when want is empty or not among them.
func (a *App) openLocalHistoryAt(p *project, path, want string) {
	kernel, ok := a.kernel.(localHistoryKernel)
	// A remote workspace keeps no local history yet (localHistoryJob), so there is none to show.
	if !ok || p == nil || p.standalone || a.refuseRemote(p, "local_history") {
		return
	}
	rel, inside := projectRelative(p.root, path)
	if !inside {
		return
	}
	root := p.root
	storage, ok := a.localHistoryDirectory(root)
	if !ok {
		return
	}
	h := &p.history
	*h = localHistoryState{open: true, loading: true, path: path, rel: rel, selected: -1, want: want}
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		entries, err := kernel.HistoryEntries(ctx, root, storage, rel)
		return func(a *App) {
			if !h.open || h.path != path {
				return
			}
			h.loading = false
			if err != nil {
				h.failure = a.text.History.Failed(err.Error())
				return
			}
			h.entries = entries
			if len(entries) > 0 {
				pick := 0
				for i, entry := range entries {
					if entry.ID == h.want {
						pick = i
					}
				}
				a.selectLocalHistory(p, pick)
			}
		}
	})
}

// selectLocalHistory selects one snapshot and reads its text for the preview.
func (a *App) selectLocalHistory(p *project, index int) {
	kernel, ok := a.kernel.(localHistoryKernel)
	h := &p.history
	if !ok || index < 0 || index >= len(h.entries) {
		return
	}
	h.selected = index
	entry := h.entries[index]
	h.label.SetText(entry.Label)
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

// restoreLocalHistory puts the selected snapshot's text in the file's editor as one
// undoable edit, opening the file first when needed. The text it replaces is recorded
// as a restore snapshot first, so a restore can itself be undone from history.
func (a *App) restoreLocalHistory(p *project) {
	h := &p.history
	if h.selected < 0 || h.selected >= len(h.entries) || !h.previewReady || h.previewID != h.entries[h.selected].ID {
		return
	}
	a.restoreHistoryText(p, h.path, h.preview, func() { h.open = false })
}

// restoreHistoryText puts text in the editor of the file at path as one undoable edit, opening
// the file first when needed, then runs done. The text it replaces is recorded as a restore
// snapshot first, so a restore can itself be undone from history.
func (a *App) restoreHistoryText(p *project, path, text string, done func()) {
	apply := func(d *document) {
		if d == nil || d.view.IsComposing() {
			return
		}
		data, _ := d.view.Text()
		a.recordLocalHistory(p, path, "restore", historyTexts{before: append([]byte(nil), data...)})
		if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(data)}, Text: text}}); err != nil {
			a.operationFailed("local_history_restore", err)
			a.notifyError(a.text.History.Failed(err.Error()))
			return
		}
		a.performed("localHistory.restore", surfaceButton)
		done()
	}
	if d := p.docs.byPath(path); d != nil {
		apply(d)
		return
	}
	if p.docs.openWaiters == nil {
		p.docs.openWaiters = make(map[string][]func(*document, error))
	}
	p.docs.openWaiters[path] = append(p.docs.openWaiters[path], func(d *document, err error) {
		if err == nil {
			apply(d)
		}
	})
	a.openFile(p, path)
}

// renameLocalHistory saves the label field on the selected snapshot.
func (a *App) renameLocalHistory(p *project) {
	a.changeLocalHistory(p, func(ctx context.Context, kernel localHistoryKernel, storage string, entry core.HistoryEntry, label string) error {
		return kernel.RenameHistory(ctx, storage, entry.RelativePath, entry.ID, label)
	})
}

// deleteLocalHistory deletes the selected snapshot.
func (a *App) deleteLocalHistory(p *project) {
	a.changeLocalHistory(p, func(ctx context.Context, kernel localHistoryKernel, storage string, entry core.HistoryEntry, _ string) error {
		return kernel.DeleteHistory(ctx, storage, entry.RelativePath, entry.ID)
	})
}

// changeLocalHistory runs one change to the selected snapshot and lists the file's
// snapshots again.
func (a *App) changeLocalHistory(p *project, change func(context.Context, localHistoryKernel, string, core.HistoryEntry, string) error) {
	kernel, ok := a.kernel.(localHistoryKernel)
	h := &p.history
	if !ok || h.busy || h.selected < 0 || h.selected >= len(h.entries) {
		return
	}
	storage, ok := a.localHistoryDirectory(p.root)
	if !ok {
		return
	}
	entry, label, path := h.entries[h.selected], h.label.Text(), h.path
	h.busy = true
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		err := change(ctx, kernel, storage, entry, label)
		return func(a *App) {
			h.busy = false
			if err != nil {
				h.failure = a.text.History.Failed(err.Error())
				return
			}
			if h.open && h.path == path {
				a.openLocalHistory(p, path)
			}
		}
	})
}

// historyComparer is the part of Core the Local History Diff uses: it compares two texts the
// client already holds.
type historyComparer interface {
	CompareTexts(ctx context.Context, oldText, newText string) (core.GitDiffFile, error)
}

// compareLocalHistory opens a read-only Diff tab of the selected snapshot against the file's
// current text, or, with previous, of the snapshot before it against the selected one. The
// current text is the open editor's, unsaved edits included, else the file on disk; a file
// that is gone compares as empty. Core compares the texts; a comparison without differences
// is reported in the dialog instead of opening a tab.
func (a *App) compareLocalHistory(p *project, previous bool) {
	kernel, ok := a.kernel.(localHistoryKernel)
	comparer, compares := a.kernel.(historyComparer)
	h := &p.history
	if !ok || !compares || h.busy || h.selected < 0 || h.selected >= len(h.entries) {
		return
	}
	storage, ok := a.localHistoryDirectory(p.root)
	if !ok {
		return
	}
	t := a.text.History
	left, rightEntry := h.entries[h.selected], (*core.HistoryEntry)(nil)
	leftLabel, rightLabel := localHistorySide(left), t.CurrentVersion
	var current []byte
	read := true
	if previous {
		if h.selected+1 >= len(h.entries) {
			return
		}
		right := left
		left, rightEntry = h.entries[h.selected+1], &right
		leftLabel, rightLabel = localHistorySide(left), localHistorySide(right)
	} else if d := p.docs.byPath(h.path); d != nil {
		data, _ := d.view.Text()
		current, read = append([]byte(nil), data...), false
	}
	path, rel := h.path, h.rel
	key := "localHistory:" + left.ID + "..current"
	if rightEntry != nil {
		key = "localHistory:" + left.ID + ".." + rightEntry.ID
	}
	h.busy, h.failure = true, ""
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		file := core.GitDiffFile{Path: rel, Status: "M", Lines: []core.GitDiffLine{}, Rows: []core.GitDiffRow{}}
		before, err := kernel.HistoryContent(ctx, storage, left.ContentPath)
		var after string
		switch {
		case err != nil:
		case rightEntry != nil:
			after, err = kernel.HistoryContent(ctx, storage, rightEntry.ContentPath)
		default:
			if read {
				current, err = os.ReadFile(path)
				if errors.Is(err, os.ErrNotExist) {
					current, err = nil, nil
				}
			}
			after = string(current)
			file.IsBinary = !utf8.Valid(current) || bytes.IndexByte(current, 0) >= 0
		}
		if err == nil && !file.IsBinary {
			var compared core.GitDiffFile
			if compared, err = comparer.CompareTexts(ctx, before, after); err == nil {
				file.Lines, file.Rows, file.Additions, file.Deletions = compared.Lines, compared.Rows, compared.Additions, compared.Deletions
			}
		}
		return func(a *App) {
			// The dialog may have moved on to another file meanwhile; its state is that file's.
			same := h.path == path
			if same {
				h.busy = false
			}
			if err != nil {
				a.operationFailed("local_history_compare", err)
				if same {
					h.failure = a.text.History.Failed(err.Error())
				}
				return
			}
			if !file.IsBinary && file.Additions == 0 && file.Deletions == 0 {
				if same {
					h.failure = a.text.History.NoChanges
				}
				return
			}
			action := "localHistory.compareWithCurrent"
			if previous {
				action = "localHistory.compareWithPrevious"
			}
			change := core.GitChange{Path: rel, Status: "M", Worktree: true}
			saved := &savedSource{before: leftLabel, after: rightLabel, files: []core.GitDiffFile{file}}
			if a.showDiff(p, p.root, key, change, []core.GitChange{change}, diffOrigin{saved: saved}) != nil {
				a.performed(action, surfaceButton)
				if same {
					h.open = false
				}
			}
		}
	})
}

// localHistorySide names a snapshot as a side of a Diff tab: its time, and its label when it
// has one.
func localHistorySide(entry core.HistoryEntry) string {
	if entry.Label != "" {
		return localHistoryTime(entry.Timestamp) + " · " + entry.Label
	}
	return localHistoryTime(entry.Timestamp)
}
