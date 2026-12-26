package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	RecordHistory(ctx context.Context, workspaceRoot, storageRoot, path, reason, content string, actor *core.HistoryActor, policy core.HistoryPolicy) (*core.HistoryEntry, error)
	PreviewHistoryIgnore(ctx context.Context, rules core.HistoryIgnoreRules, workspaceRoot, path string) (core.HistoryIgnorePreview, error)
	LocalHistoryUsage(ctx context.Context, storageRoot string, limitBytes uint64) (core.HistoryUsage, error)
	ClearHistory(ctx context.Context, storageRoot string) error
	HistoryEntries(ctx context.Context, workspaceRoot, storageRoot, path string) ([]core.HistoryEntry, error)
	HistoryDirectoryEvents(ctx context.Context, workspaceRoot, storageRoot, directory string, deletedOnly bool) (core.HistoryDirectoryEvents, error)
	HistoryContent(ctx context.Context, storageRoot, contentPath string) (string, error)
	RenameHistory(ctx context.Context, storageRoot, path, id, label string) error
	DeleteHistory(ctx context.Context, storageRoot, path, id string) error
	RelocateHistory(ctx context.Context, storageRoot, source, destination string) error
	SnapshotHistoryBatch(ctx context.Context, workspaceRoot, storageRoot, reason string, paths []string, vcs *core.HistorySnapshotVcs, actor *core.HistoryActor, policy core.HistoryPolicy) (core.HistorySnapshotBatch, error)
}

// localHistoryDirectory is where the snapshots of the project at root are kept: the client's own
// data directory, <store>/LocalHistory/<hash of the project path>, as the shelves are. It is
// never the project, the installed application or the older Lithe's data folder, which this
// client only ever reads to import from. ok is false when the client has no data directory.
func (a *App) localHistoryDirectory(root string) (string, bool) {
	if a.store == nil {
		return "", false
	}
	return localHistoryDirectoryAt(a.store.Dir(), root), true
}

// localHistoryDirectoryAt returns the local history storage directory under storeDir for the
// workspace or checkout rooted at root.
func localHistoryDirectoryAt(storeDir, root string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return filepath.Join(storeDir, "LocalHistory", hex.EncodeToString(sum[:8]))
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

// The actors local history names: who caused a snapshot, as the call site knows it (#2631).
// The history window shows it beside the snapshot's time.
var (
	historyByUser            = &core.HistoryActor{Kind: core.HistoryActorUser}
	historyByAutoSave        = &core.HistoryActor{Kind: core.HistoryActorAutoSave}
	historyByExternalProgram = &core.HistoryActor{Kind: core.HistoryActorExternalProgram}
)

// historyByPlugin names the plugin with id as a snapshot's actor, or nil when the caller is
// not known.
func historyByPlugin(id string) *core.HistoryActor {
	if id == "" {
		return nil
	}
	return &core.HistoryActor{Kind: core.HistoryActorPlugin, ID: id}
}

// recordLocalHistory records the snapshots Core plans for event on the file at path,
// in the background, as caused by actor. A text that is absent or not UTF-8 is not recorded.
// Failures are logged and never interrupt the edit that caused them.
func (a *App) recordLocalHistory(p *project, path, event string, texts historyTexts, actor *core.HistoryActor) {
	a.localHistoryJob(p, func(ctx context.Context, kernel localHistoryKernel, root, storage string, policy core.HistoryPolicy) error {
		rel, inside := projectRelative(root, path)
		if !inside {
			return nil
		}
		return recordPlannedHistory(ctx, kernel, root, storage, rel, event, texts.resolved(), actor, policy)
	})
}

// renamedLocalHistory records the text a rename moves away from, then moves the
// file's or folder's snapshots to its new path, in that order. before is nil for a
// folder or a file whose text was not read; actor is who renamed it.
func (a *App) renamedLocalHistory(p *project, oldPath, newPath string, before []byte, actor *core.HistoryActor) {
	a.localHistoryJob(p, func(ctx context.Context, kernel localHistoryKernel, root, storage string, policy core.HistoryPolicy) error {
		oldRel, inside := projectRelative(root, oldPath)
		newRel, insideToo := projectRelative(root, newPath)
		if !inside || !insideToo {
			return nil
		}
		if before != nil {
			if err := recordPlannedHistory(ctx, kernel, root, storage, oldRel, "beforeRename", historyTexts{before: before}, actor, policy); err != nil {
				return err
			}
		}
		return kernel.RelocateHistory(ctx, storage, oldRel, newRel)
	})
}

// History writes from the workbench and Clear from settings share an order per storage folder.
// Each value is a completion signal for the last reservation. Idle folders retain no entry.
var localHistoryWriteTails sync.Map // storage directory -> context.Context

func reserveLocalHistoryWrite(storage string) func(context.Context, func() error) error {
	done, complete := context.WithCancel(context.Background())
	previous, queued := localHistoryWriteTails.Swap(storage, done)
	finish := func() {
		complete()
		localHistoryWriteTails.CompareAndDelete(storage, done)
	}
	return func(ctx context.Context, write func() error) error {
		if queued {
			before := previous.(context.Context)
			select {
			case <-before.Done():
			case <-ctx.Done():
				// Return promptly, but keep later requests behind the earlier write.
				context.AfterFunc(before, finish)
				return ctx.Err()
			}
		}
		defer finish()
		if err := ctx.Err(); err != nil {
			return err
		}
		return write()
	}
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
	// Core skips consecutive identical texts. Finish one event's snapshots before the next
	// event can record its before-text. Each job gets its own timeout once it reaches disk.
	run := reserveLocalHistoryWrite(storage)
	a.background(p, 0, func(ctx context.Context) func(*App) {
		err := run(ctx, func() error {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			return work(ctx, kernel, root, storage, policy)
		})
		return func(a *App) {
			defer p.tree.endWrite()
			// log-exempt: 用户取消：项目关闭或取消排队中的历史写入，不记为后台失败。
			if err != nil && !errors.Is(err, context.Canceled) {
				a.backgroundFailed("local_history_record", documentLogError(err))
			}
		}
	})
}

// recordPlannedHistory records, under rel, each snapshot Core plans for event. Core leaves out a
// file policy's rules ignore and keeps the project's history under policy's limit. Each snapshot
// keeps actor.
func recordPlannedHistory(ctx context.Context, kernel localHistoryKernel, root, storage, rel, event string, texts historyTexts, actor *core.HistoryActor, policy core.HistoryPolicy) error {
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
		if _, err := kernel.RecordHistory(ctx, root, storage, rel, snapshot.Reason, string(text), actor, policy); err != nil {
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

// localHistoryState is the Local History window of one file or one directory (including the
// project root): its snapshots or grouped directory events, newest first, and the Diff of the
// selected snapshot against the file's current text.
type localHistoryState struct {
	open, loading bool
	// gen identifies one load of the window so stale background answers are dropped.
	gen int
	// directory is true when showing a folder or project root's grouped change events.
	directory bool
	// path is the file's or folder's absolute path, rel its project-relative path ("" for root).
	path, rel string
	// Single-file mode fields.
	entries          []core.HistoryEntry
	list             ui.ListState
	selected         int
	selection        localHistorySelection
	selectionRestore selectionRestorePlan
	// Directory mode fields.
	deletedOnly   bool
	events        []core.HistoryDirectoryEvent
	deletedPaths  []string
	truncated     bool
	eventList     ui.ListState
	selectedEvent int
	fileList      ui.ListState
	selectedFile  int
	// text is the selected snapshot's text once ready is true; textID is the entry it belongs to.
	// missing is true when the file did not exist on disk during the last comparison.
	text, textID string
	comparePath  string
	ready        bool
	missing      bool
	// diff is the editor's Diff page the window compares in. It is one of the project's Diff
	// tabs without a place in the editor area, made when the window first compares and released
	// when it closes (closeLocalHistory).
	diff *diffTab
	// identicalHidden hides the banner that says the snapshot matches the current text.
	identicalHidden bool
	label           ui.Field
	failure         string
	busy            bool
	restoreOpening  bool
	// want is the snapshot to select once a single file's list is read, empty for the newest.
	want string
	// wantEvent and wantFile preserve the selection across directory refreshes.
	wantEvent, wantFile string
	// create holds the Create Local History Entry prompt modal state.
	create localHistoryCreatePrompt
}

// localHistoryCreatePrompt is the modal state for creating a labeled manual local history entry.
type localHistoryCreatePrompt struct {
	open  bool
	busy  bool
	seq   uint64
	path  string
	rel   string
	label ui.Field
	err   string
}

// projectDirectoryRelative returns path relative to root ("" for root itself), or false when
// path lies outside root.
func projectDirectoryRelative(root, path string) (string, bool) {
	if filepath.Clean(path) == filepath.Clean(root) {
		return "", true
	}
	return projectRelative(root, path)
}

// selectedDirectoryEntry returns the selected file snapshot in directory mode, or false when
// none is selected.
func (h *localHistoryState) selectedDirectoryEntry() (core.HistoryDirectoryEntry, bool) {
	if !h.directory || h.selectedEvent < 0 || h.selectedEvent >= len(h.events) {
		return core.HistoryDirectoryEntry{}, false
	}
	entries := h.events[h.selectedEvent].Entries
	if h.selectedFile < 0 || h.selectedFile >= len(entries) {
		return core.HistoryDirectoryEntry{}, false
	}
	return entries[h.selectedFile], true
}

// openLocalHistory shows the snapshots of the file at path.
func (a *App) openLocalHistory(p *project, path string) {
	a.openLocalHistoryAt(p, path, "")
}

// openLocalHistoryAt shows the snapshots of the file at path with the snapshot whose ID is
// want selected, or the newest when want is empty or not among them. Opened again on the same
// file, after a rename or a delete, the window keeps its Diff page and its banner choice.
func (a *App) openLocalHistoryAt(p *project, path, want string) {
	a.openLocalHistoryWithSelection(p, path, want, localHistorySelection{})
}

func (a *App) openLocalHistoryWithSelection(p *project, path, want string, sel localHistorySelection) {
	kernel, ok := a.kernel.(localHistoryKernel)
	// A remote workspace keeps no local history yet (localHistoryJob), so there is none to show.
	if !ok || p == nil || p.standalone || p.history.busy || a.refuseRemote(p, "local_history") {
		return
	}
	rel, inside := projectRelative(p.root, path)
	if !inside || a.refuseLarge(p.docs.byPath(path)) {
		// A large document records no history, and comparing takes a copy of its text.
		return
	}
	root := p.root
	storage, ok := a.localHistoryDirectory(root)
	if !ok {
		return
	}
	h := &p.history
	gen := h.gen + 1
	create := h.create
	diff, hidden := h.diff, h.identicalHidden
	if !h.open || h.directory || h.path != path || h.selection != sel {
		a.releaseLocalHistoryDiff(p)
		diff, hidden = nil, false
	}
	*h = localHistoryState{
		open:            true,
		loading:         true,
		gen:             gen,
		path:            path,
		rel:             rel,
		selected:        -1,
		selection:       sel,
		selectedEvent:   -1,
		selectedFile:    -1,
		want:            want,
		diff:            diff,
		identicalHidden: hidden,
		create:          create,
	}
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		entries, err := kernel.HistoryEntries(ctx, root, storage, rel)
		return func(a *App) {
			if !h.open || h.gen != gen {
				return
			}
			h.loading = false
			if err != nil {
				h.failure = a.text.History.Failed(a.documentReason(err))
				return
			}
			h.entries = entries
			if a.pluginFacts.Load() == nil && slices.ContainsFunc(entries, func(entry core.HistoryEntry) bool {
				return entry.Actor != nil && entry.Actor.Kind == core.HistoryActorPlugin
			}) {
				a.refreshPluginState() // A plugin is named by its display name once it is known.
			}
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

// openDirectoryLocalHistory shows the grouped change events of the directory at path (or the
// project root when path is p.root), including deleted files that can be restored (#2631).
func (a *App) openDirectoryLocalHistory(p *project, path string) {
	a.openDirectoryLocalHistoryAt(p, path, false, "", "")
}

// openDirectoryLocalHistoryAt loads directory local history with the given filter and preferred
// event/file selection.
func (a *App) openDirectoryLocalHistoryAt(p *project, path string, deletedOnly bool, wantEvent, wantFile string) {
	kernel, ok := a.kernel.(localHistoryKernel)
	if !ok || p == nil || p.standalone || p.history.busy || a.refuseRemote(p, "local_history") {
		return
	}
	rel, inside := projectDirectoryRelative(p.root, path)
	if !inside {
		return
	}
	root := p.root
	storage, ok := a.localHistoryDirectory(root)
	if !ok {
		return
	}
	h := &p.history
	gen := h.gen + 1
	create := h.create
	diff, hidden := h.diff, h.identicalHidden
	if !h.open || !h.directory || h.path != path {
		a.releaseLocalHistoryDiff(p)
		diff, hidden = nil, false
	}
	*h = localHistoryState{
		open: true, loading: true, gen: gen, directory: true,
		path: path, rel: rel, deletedOnly: deletedOnly,
		selected: -1, selectedEvent: -1, selectedFile: -1,
		wantEvent: wantEvent, wantFile: wantFile,
		diff: diff, identicalHidden: hidden,
		create: create,
	}
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		result, err := kernel.HistoryDirectoryEvents(ctx, root, storage, rel, deletedOnly)
		return func(a *App) {
			if !h.open || h.gen != gen {
				return
			}
			h.loading = false
			if err != nil {
				h.failure = a.text.History.Failed(a.documentReason(err))
				return
			}
			h.events = result.Events
			h.deletedPaths = result.DeletedPaths
			h.truncated = result.Truncated
			if a.pluginFacts.Load() == nil && slices.ContainsFunc(result.Events, func(ev core.HistoryDirectoryEvent) bool {
				return slices.ContainsFunc(ev.Entries, func(entry core.HistoryDirectoryEntry) bool {
					return entry.Actor != nil && entry.Actor.Kind == core.HistoryActorPlugin
				})
			}) {
				a.refreshPluginState()
			}
			if len(h.events) > 0 {
				pick := 0
				for i, ev := range h.events {
					if ev.ID == h.wantEvent {
						pick = i
						break
					}
				}
				a.selectLocalHistoryEvent(p, pick)
			} else {
				a.releaseLocalHistoryDiff(p)
			}
		}
	})
}

// setLocalHistoryDeletedOnly switches the directory Local History filter and reloads from Core.
func (a *App) setLocalHistoryDeletedOnly(p *project, deletedOnly bool) {
	h := &p.history
	if !h.open || !h.directory || h.busy || h.deletedOnly == deletedOnly {
		return
	}
	var wantEvent, wantFile string
	if h.selectedEvent >= 0 && h.selectedEvent < len(h.events) {
		wantEvent = h.events[h.selectedEvent].ID
	}
	if entry, ok := h.selectedDirectoryEntry(); ok {
		wantFile = entry.RelativePath
	}
	a.openDirectoryLocalHistoryAt(p, h.path, deletedOnly, wantEvent, wantFile)
}

// selectLocalHistoryEvent selects one change event in directory mode and picks its file.
func (a *App) selectLocalHistoryEvent(p *project, index int) {
	h := &p.history
	if !h.directory || h.busy || index < 0 || index >= len(h.events) {
		return
	}
	h.selectedEvent = index
	h.selectedFile = -1
	entries := h.events[index].Entries
	if len(entries) == 0 {
		h.text, h.textID, h.comparePath, h.ready = "", "", "", false
		a.releaseLocalHistoryDiff(p)
		return
	}
	pick := 0
	if h.wantFile != "" {
		for i, entry := range entries {
			if entry.RelativePath == h.wantFile {
				pick = i
				break
			}
		}
		h.wantFile = ""
	}
	a.selectLocalHistoryFile(p, pick)
}

// selectLocalHistoryFile selects one file within the selected directory event and compares it
// with its current workspace text (empty when deleted).
func (a *App) selectLocalHistoryFile(p *project, index int) {
	h := &p.history
	if !h.directory || h.busy || h.selectedEvent < 0 || h.selectedEvent >= len(h.events) {
		return
	}
	entries := h.events[h.selectedEvent].Entries
	if index < 0 || index >= len(entries) {
		return
	}
	h.selectedFile = index
	entry := entries[index]
	filePath := filepath.Join(p.root, filepath.FromSlash(entry.RelativePath))
	if h.textID == entry.ID && h.comparePath == filePath {
		return
	}
	h.text, h.textID, h.comparePath, h.ready = "", entry.ID, filePath, false
	a.compareLocalHistoryEntry(p, filePath, entry.HistoryEntry)
}

// closeLocalHistory closes the window and releases its Diff page.
func (a *App) closeLocalHistory(p *project) {
	if p.history.busy {
		return
	}
	p.history.open = false
	p.history.restoreOpening = false
	p.history.selectionRestore = selectionRestorePlan{}
	a.releaseLocalHistoryDiff(p)
}

// selectLocalHistory selects one snapshot and compares it with the file's current text.
func (a *App) selectLocalHistory(p *project, index int) {
	h := &p.history
	if h.busy || index < 0 || index >= len(h.entries) {
		return
	}
	h.selected = index
	entry := h.entries[index]
	h.label.SetText(entry.Label)
	if h.textID == entry.ID && h.comparePath == h.path {
		return
	}
	h.text, h.textID, h.comparePath, h.ready = "", entry.ID, h.path, false
	h.restoreOpening = false
	h.selectionRestore = selectionRestorePlan{}
	a.compareLocalHistoryEntry(p, h.path, entry)
}

// historyComparer is the part of Core the Local History Diff uses: it compares two texts the
// client already holds, optionally restricted to a 1-based line range.
type historyComparer interface {
	CompareTexts(ctx context.Context, oldText, newText string) (core.GitDiffFile, error)
	CompareSelection(ctx context.Context, oldText, newText string, startLine, endLine int) (core.SelectionDiff, error)
}

// compareLocalHistoryEntry reads the text of snapshot entry and shows it in the window's Diff page
// against the file's current text: the open editor's, unsaved edits included, else the file on
// disk decoded as the editor opens it; a file that is gone compares as empty. Core compares the
// texts. The page shows every line even when the two match, so the snapshot can still be read.
//
// Only a snapshot that cannot be read keeps Restore off. When the current text cannot be read —
// a binary file, an encoding Core cannot decode, a file over the editor's limit — the snapshot
// is compared with an empty text so it can still be read, and the window says why; when Core
// cannot compare the texts either, the window says so and Restore still puts the snapshot back.
func (a *App) compareLocalHistoryEntry(p *project, filePath string, entry core.HistoryEntry) {
	kernel, ok := a.kernel.(localHistoryKernel)
	comparer, compares := a.kernel.(historyComparer)
	h := &p.history
	if !ok || !compares {
		return
	}
	storage, ok := a.localHistoryDirectory(p.root)
	if !ok {
		return
	}
	var current []byte
	read := true
	if d := p.docs.byPath(filePath); d != nil {
		data, _ := d.view.Text()
		current, read = append([]byte(nil), data...), false
	}
	rel := entry.RelativePath
	if rel == "" {
		rel = h.rel
	}
	gen := h.gen
	sel := h.selection
	if h.directory {
		sel = localHistorySelection{}
	}
	decoder, _ := a.kernel.(editorKernel)
	t := a.localHistoryDiff(p)
	t.show(core.GitChange{Path: rel, Status: "M", Worktree: true})
	t.saved = &savedSource{before: a.localHistorySide(entry), after: a.text.History.CurrentVersion}
	t.loading, t.gen = true, t.gen+1
	diffGen := t.gen
	h.failure = ""
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		before, err := kernel.HistoryContent(ctx, storage, entry.ContentPath)
		var (
			file        *core.GitDiffFile
			missing     bool
			sideErr     error
			restorePlan selectionRestorePlan
		)
		if err == nil {
			file, restorePlan, missing, sideErr = compareLocalHistoryTexts(ctx, comparer, decoder, rel, before, current, read, filePath, sel)
		}
		return func(a *App) {
			// The user may have selected another snapshot or closed the window meanwhile.
			if !h.open || h.gen != gen || h.textID != entry.ID || h.comparePath != filePath || h.selection != sel || !p.live(t, diffGen) {
				return
			}
			if err != nil {
				a.operationFailed("local_history_compare", documentLogError(err))
				h.failure = a.text.History.Failed(a.documentReason(err))
				t.loading = false
				return
			}
			h.text, h.ready, h.missing, h.selectionRestore = before, true, missing, restorePlan
			if sideErr != nil {
				a.operationFailed("local_history_compare", documentLogError(sideErr))
				h.failure = a.text.History.Failed(a.documentReason(sideErr))
			} else if sel.active() && !restorePlan.valid && file != nil {
				a.operationRejected("local_history_selection", "range_out_of_bounds")
				h.failure = a.text.History.SelectionOutOfRange
			}
			if file == nil {
				t.loading = false
				return
			}
			t.saved.files = []core.GitDiffFile{*file}
			a.loadDiff(p, t)
		}
	})
}

// compareLocalHistoryTexts compares snapshot text before with the file's current text: current
// when read is false, else the file at path decoded as the editor opens it, a file that is gone
// being empty. When the current text cannot be read, before is compared with an empty text so the
// snapshot can still be read, and the reason is returned. The file is nil, with the reason, only
// when Core cannot compare the texts at all. When sel is active, Core diff.compareSelection
// performs both filtering and restore-edit planning under LF-only line semantics.
func compareLocalHistoryTexts(ctx context.Context, comparer historyComparer, decoder editorKernel, rel, before string, current []byte, read bool, path string, sel localHistorySelection) (*core.GitDiffFile, selectionRestorePlan, bool, error) {
	var missing bool
	var sideErr error
	if read {
		document, err := readDocumentEncodedLimit(ctx, decoder, localDocumentBytes, path, localHistoryCurrentLimit)
		switch {
		case errors.Is(err, os.ErrNotExist):
			current, missing = nil, true
		case err != nil:
			current, sideErr = nil, err
		default:
			current = document.text
		}
	}
	var (
		compared    core.GitDiffFile
		restorePlan selectionRestorePlan
		err         error
	)
	if sel.active() {
		var selected core.SelectionDiff
		selected, err = comparer.CompareSelection(ctx, before, string(current), sel.start, sel.end)
		if err == nil {
			compared = selected.File
			restorePlan = selectionRestorePlanFromCore(selected.Restore, current)
		}
	} else {
		compared, err = comparer.CompareTexts(ctx, before, string(current))
	}
	if err != nil {
		return nil, selectionRestorePlan{}, missing, errors.Join(sideErr, err)
	}
	file := core.GitDiffFile{Path: rel, Status: "M", Lines: compared.Lines, Rows: compared.Rows,
		Additions: compared.Additions, Deletions: compared.Deletions}
	if file.Lines == nil {
		file.Lines = []core.GitDiffLine{}
	}
	if file.Rows == nil {
		file.Rows = []core.GitDiffRow{}
	}
	return &file, restorePlan, missing, sideErr
}

// localHistoryCurrentLimit is the most of a closed file the window reads to compare with a
// snapshot: the editor's own default limit, which is also the most Core compares.
const localHistoryCurrentLimit = 16 << 20

// localHistoryDiffKey is what the window's Diff page has in place of a commit: no other Diff tab
// shows it, so the page is never taken for a tab of the editor area.
const localHistoryDiffKey = "localHistory:window"

// localHistoryDiff is the window's Diff page, made the first time it is needed. It is read only
// and side by side, as IDEA's is, whatever the Diff tabs show; it folds unchanged lines as they do.
func (a *App) localHistoryDiff(p *project) *diffTab {
	h := &p.history
	if h.diff != nil && p.diffs.find(h.diff.id) == h.diff {
		return h.diff
	}
	s := &p.diffs
	t := &diffTab{id: s.next + 1, root: p.root, commit: localHistoryDiffKey, split: true, whole: s.whole, current: -1}
	s.next = t.id
	s.list = append(s.list, t)
	h.diff = t
	return t
}

// releaseLocalHistoryDiff closes the window's Diff page: its editors close, a read still running
// is dropped, and the keyboard it held goes back to the editor area.
func (a *App) releaseLocalHistoryDiff(p *project) {
	t := p.history.diff
	p.history.diff = nil
	if t == nil {
		return
	}
	t.gen++
	t.closeEditors()
	p.diffs.list = slices.DeleteFunc(p.diffs.list, func(x *diffTab) bool { return x == t })
	if a.focus.diff == t.id {
		a.focusSelected(p, p.docs.group)
	}
}

// restoreLocalHistory puts the selected snapshot's text back: in single-file mode it replaces
// the file's text and closes the window; in directory mode it restores the selected file
// (recreating deleted files and parent folders on disk when needed) and refreshes the folder
// history so the user can inspect or restore other files from the same change.
func (a *App) restoreLocalHistory(p *project) {
	h := &p.history
	if h.busy || !h.ready {
		return
	}
	if h.directory {
		entry, ok := h.selectedDirectoryEntry()
		if !ok || h.textID != entry.ID {
			return
		}
		filePath := filepath.Join(p.root, filepath.FromSlash(entry.RelativePath))
		eventID := h.events[h.selectedEvent].ID
		folderPath, deletedOnly := h.path, h.deletedOnly
		done := func() {
			a.notifySuccess(a.text.History.RestoredFile(filepath.Base(filePath)))
			if h.open && h.directory && h.path == folderPath {
				a.openDirectoryLocalHistoryAt(p, folderPath, deletedOnly, eventID, entry.RelativePath)
			}
		}
		if !entry.Exists && p.docs.byPath(filePath) == nil {
			a.restoreDeletedHistoryFile(p, filePath, h.text, done)
			return
		}
		a.restoreHistoryText(p, filePath, h.text, done)
		return
	}
	if h.selection.active() {
		a.restoreLocalHistorySelection(p)
		return
	}
	if h.selected < 0 || h.selected >= len(h.entries) || h.textID != h.entries[h.selected].ID {
		return
	}
	if h.missing && p.docs.byPath(h.path) == nil {
		a.restoreDeletedHistoryFile(p, h.path, h.text, func() { a.closeLocalHistory(p) })
		return
	}
	a.restoreHistoryText(p, h.path, h.text, func() { a.closeLocalHistory(p) })
}

// restoreDeletedHistoryFile recreates a deleted file and its parent folders on disk in the
// background, then refreshes the project tree, opens the restored file and runs done.
func (a *App) restoreDeletedHistoryFile(p *project, path, text string, done func()) {
	h := &p.history
	h.busy = true
	h.failure = ""
	a.background(p, 10*time.Second, func(ctx context.Context) func(*App) {
		var err error
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, []byte(text), 0o644)
		}
		return func(a *App) {
			h.busy = false
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				a.operationFailed("local_history_restore", documentLogError(err))
				msg := a.text.History.Failed(a.documentReason(err))
				h.failure = msg
				a.notifyError(msg)
				return
			}
			a.performed("localHistory.restore", surfaceButton)
			a.refreshProjectTree(p)
			a.openFile(p, path)
			done()
		}
	})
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
		a.recordLocalHistory(p, path, "restore", historyTexts{before: append([]byte(nil), data...)}, historyByUser)
		if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(data)}, Text: text}}); err != nil {
			a.operationFailed("local_history_restore", documentLogError(err))
			a.notifyError(a.text.History.Failed(a.documentReason(err)))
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

// changeLocalHistory runs one change to the selected snapshot and lists the file's snapshots
// again, with the same snapshot selected while it is still there.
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
	run := reserveLocalHistoryWrite(storage)
	a.background(p, 0, func(ctx context.Context) func(*App) {
		err := run(ctx, func() error {
			changeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			return change(changeCtx, kernel, storage, entry, label)
		})
		return func(a *App) {
			h.busy = false
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				h.failure = a.text.History.Failed(a.documentReason(err))
				return
			}
			if h.open && h.path == path {
				a.openLocalHistoryWithSelection(p, path, entry.ID, h.selection)
			}
		}
	})
}

// localHistorySide names a snapshot as a side of the Diff: its time, who caused it when that is
// known, and its label when it has one.
func (a *App) localHistorySide(entry core.HistoryEntry) string {
	parts := []string{localHistoryTime(entry.Timestamp)}
	if actor := a.localHistoryActor(entry); actor != "" {
		parts = append(parts, actor)
	}
	if entry.Label != "" {
		parts = append(parts, entry.Label)
	}
	return strings.Join(parts, " · ")
}

// localHistoryActor says who caused the snapshot — the user, auto-save, a plugin by its display
// name (its identifier until the installed plugins are read), a program outside Lithe or Lithe
// itself — or "" for a snapshot recorded without it.
func (a *App) localHistoryActor(entry core.HistoryEntry) string {
	if entry.Actor == nil {
		return ""
	}
	name := entry.Actor.ID
	if entry.Actor.Kind == core.HistoryActorPlugin {
		if facts := a.pluginFacts.Load(); facts != nil {
			for _, plugin := range *facts {
				if plugin.ID == name && plugin.Name != "" {
					name = plugin.Name
					break
				}
			}
		}
	}
	return a.text.History.Actor(entry.Actor.Kind, name)
}

// openCreateLocalHistoryEntry opens the prompt modal to record a manual snapshot of path with an
// optional user label. Remote workspaces, standalone files, directories and oversized editors are
// ignored or refused before opening.
func (a *App) openCreateLocalHistoryEntry(p *project, path string) {
	if _, ok := a.kernel.(localHistoryKernel); !ok {
		return
	}
	if p == nil || p.standalone || a.refuseRemote(p, "local_history") {
		return
	}
	rel, inside := projectRelative(p.root, path)
	if !inside || rel == "" {
		return
	}
	if d := p.docs.byPath(path); d != nil && a.refuseLarge(d) {
		return
	}
	if _, ok := a.localHistoryDirectory(p.root); !ok {
		return
	}
	if p.history.create.busy {
		return
	}
	nextSeq := p.history.create.seq + 1
	p.history.create = localHistoryCreatePrompt{open: true, seq: nextSeq, path: path, rel: rel}
	p.history.create.label.SetText("")
	a.invalidator.Invalidate()
}

// closeCreateLocalHistoryEntry dismisses the create-entry modal when no write is in flight.
func (a *App) closeCreateLocalHistoryEntry(p *project) {
	if p == nil || p.history.create.busy {
		return
	}
	seq := p.history.create.seq + 1
	p.history.create = localHistoryCreatePrompt{seq: seq}
	a.invalidator.Invalidate()
}

// submitCreateLocalHistoryEntry snapshots the file at pr.path via Core's "manual" event plan and,
// when a non-blank label was entered and a new snapshot was recorded, attaches the label.
func (a *App) submitCreateLocalHistoryEntry(p *project) {
	if p == nil || a.project != p {
		return
	}
	pr := &p.history.create
	if !pr.open || pr.busy {
		return
	}
	kernel, ok := a.kernel.(localHistoryKernel)
	if !ok || p.standalone || p.remote != nil {
		return
	}
	storage, ok := a.localHistoryDirectory(p.root)
	if !ok {
		return
	}
	if d := p.docs.byPath(pr.path); d != nil && a.refuseLarge(d) {
		a.closeCreateLocalHistoryEntry(p)
		return
	}
	a.performed("localHistory.createEntry", surfaceButton)
	path, rel, root := pr.path, pr.rel, p.root
	policy := a.settings.LocalHistory.Policy()
	label := strings.TrimSpace(pr.label.Text())
	decoder, _ := a.kernel.(editorKernel)
	var bufferText rope.Rope
	fromEditor := false
	if d := p.docs.byPath(path); d != nil {
		bufferText = d.view.TextSnapshot()
		fromEditor = true
	}
	pr.busy = true
	pr.err = ""
	pr.seq++
	seq := pr.seq
	run := reserveLocalHistoryWrite(storage)
	p.tree.beginWrite()
	a.background(p, 0, func(ctx context.Context) func(*App) {
		var recorded *core.HistoryEntry
		err := run(ctx, func() error {
			stepCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			var textBytes []byte
			if fromEditor {
				textBytes = bufferText.Bytes()
			} else {
				doc, readErr := readDocumentEncodedLimit(stepCtx, decoder, localDocumentBytes, path, localHistoryReadLimit)
				if readErr != nil {
					return readErr
				}
				textBytes = doc.text
			}
			if !utf8.Valid(textBytes) {
				return errNotText
			}
			plan, planErr := kernel.PlanHistoryEvent(stepCtx, "manual")
			if planErr != nil {
				return planErr
			}
			for _, snapshot := range plan {
				var content []byte
				switch snapshot.Source {
				case "afterChange", "editorBuffer", "beforeChange":
					content = textBytes
				default:
					continue
				}
				entry, recErr := kernel.RecordHistory(stepCtx, root, storage, rel, snapshot.Reason, string(content), historyByUser, policy)
				if recErr != nil {
					return recErr
				}
				if entry != nil {
					recorded = entry
				}
			}
			if recorded != nil && label != "" {
				if renameErr := kernel.RenameHistory(stepCtx, storage, rel, recorded.ID, label); renameErr != nil {
					return renameErr
				}
			}
			return nil
		})
		return func(a *App) {
			defer p.tree.endWrite()
			if errors.Is(err, context.Canceled) {
				// log-exempt: 用户取消：项目关闭或取消排队中的手动本地历史创建，不记为操作失败。
				if pr.seq == seq {
					pr.busy = false
				}
				return
			}
			if a.project != p {
				return
			}
			if pr.seq == seq {
				pr.busy = false
			}
			if err != nil {
				a.operationFailed("local_history_create", documentLogError(err))
				msg := a.text.History.Failed(a.documentReason(err))
				if errors.Is(err, errNotText) || errors.Is(err, errUnsupportedEncoding) {
					msg = a.text.History.TextFilesOnly
				}
				if pr.seq == seq && pr.open {
					pr.err = msg
				}
				if recorded != nil {
					a.refreshOpenLocalHistoryAfterCreate(p, path, rel, recorded.ID)
				}
				return
			}
			if pr.seq == seq {
				p.history.create = localHistoryCreatePrompt{seq: seq + 1}
			}
			if recorded == nil {
				a.notifyInfo(a.text.History.NoChanges)
				return
			}
			a.notifySuccess(a.text.History.EntryCreated)
			a.refreshOpenLocalHistoryAfterCreate(p, path, rel, recorded.ID)
		}
	})
}

func (a *App) refreshOpenLocalHistoryAfterCreate(p *project, path, rel, entryID string) {
	if p.history.open && !p.history.directory && p.history.path == path {
		a.openLocalHistoryWithSelection(p, path, entryID, p.history.selection)
	} else if p.history.open && p.history.directory && (p.history.rel == "" || treePathWithin(p.history.rel, rel)) {
		a.openDirectoryLocalHistoryAt(p, p.history.path, p.history.deletedOnly, entryID, rel)
	}
}
