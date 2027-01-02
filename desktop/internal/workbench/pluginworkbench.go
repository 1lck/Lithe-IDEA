package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

// pluginWorkbench is the window as the plugin host services see it. Every method
// hands its work to the window's thread, where documents and editors may be
// touched, and returns when the work finished or the request's context ended.
// Work that already started is not undone by a cancellation, which the contract
// says a plugin must expect.
type pluginWorkbench struct{ app *App }

var _ pluginservice.Workbench = pluginWorkbench{}

// EditorActionsChanged recollects annotations when a plugin registers or withdraws actions,
// including registrations made after a language server finishes importing a project.
func (w pluginWorkbench) EditorActionsChanged(root string) {
	w.app.post(func(a *App) {
		p, err := a.projectAt(root)
		if err != nil {
			return // The window moved on; the old context has no visible documents.
		}
		for _, d := range p.docs.list {
			a.scheduleEditorActions(p, d)
		}
	})
}

// EditorColorDecorationsChanged refreshes the open documents when a plugin's color provider
// is registered or withdrawn.
func (w pluginWorkbench) EditorColorDecorationsChanged(root string) {
	w.app.post(func(a *App) {
		p, err := a.projectAt(root)
		if err != nil {
			return
		}
		a.colorProvidersChanged(p)
	})
}

// EditorLineDecorationsChanged asks again for the line decorations of the open documents when a
// plugin registers or withdraws a provider of them, which is also how it says its data changed.
func (w pluginWorkbench) EditorLineDecorationsChanged(root string) {
	w.app.post(func(a *App) {
		p, err := a.projectAt(root)
		if err != nil {
			return // The window moved on; the old context has no visible documents.
		}
		a.lineProvidersChanged(p)
	})
}

// RegisterThemes offers a running plugin's themes in every window of this preferences directory.
func (w pluginWorkbench) RegisterThemes(ctx context.Context, themes core.ThemePlugin) (func(), error) {
	runtime, err := onWindow(w.app, ctx, func(a *App) (*appearance.Runtime, error) {
		if a.settingsSubscription == nil || a.settingsSubscription.themes == nil {
			return nil, hostError(pluginservice.CodePreconditionFailed, "The window has not loaded its themes.")
		}
		return a.settingsSubscription.themes, nil
	})
	if err != nil {
		return nil, err
	}
	return runtime.Register(themes), nil
}

// EditorLanguageProvidersChanged invalidates only documents selected by the new or withdrawn registration.
func (w pluginWorkbench) EditorLanguageProvidersChanged(root string, matches func(string, string) bool, folds, tokens bool) {
	w.app.post(func(a *App) {
		p, err := a.projectAt(root)
		if err != nil {
			return
		}
		for _, d := range p.docs.list {
			if d.virtual || !matches(d.languageID, filepath.Base(d.path)) {
				continue
			}
			if folds && d.folds.source != foldServer {
				d.folds.reset(a)
			}
			if _, offered := a.editorServer(d, featureSemanticTokens); tokens && !offered {
				a.requestSemanticTokens(p, d)
			}
		}
		a.invalidator.Invalidate()
	})
}

// defaultRecentProjectCapacity is Core's unpinned retention default, the value
// recentProjects.list reports as defaultCapacity and setCapacity restores.
const defaultRecentProjectCapacity = 20

// RecentProjectsList reads the window's current recent projects list and
// retention capacity. A remote entry carries only its display name, never the
// connection route. It runs on the window thread and returns at once.
func (w pluginWorkbench) RecentProjectsList(ctx context.Context) (pluginservice.RecentProjectsListResult, error) {
	return onWindowAsync(w.app, ctx, func(a *App, finish func(pluginservice.RecentProjectsListResult, error)) {
		capacity := a.recentCapacity()
		if capacity == 0 {
			capacity = defaultRecentProjectCapacity
		}
		entries := make([]pluginservice.RecentProjectView, 0, len(a.recent))
		for _, entry := range a.recent {
			view := pluginservice.RecentProjectView{
				Path:         entry.Path,
				LastOpenedAt: entry.LastOpenedAt,
				Pinned:       entry.Pinned,
				Tags:         nonNilStrings(entry.Tags),
			}
			if entry.Remote != nil {
				view.Remote = &pluginservice.RecentProjectRemote{Name: entry.Remote.Name}
			}
			entries = append(entries, view)
		}
		finish(pluginservice.RecentProjectsListResult{
			Capacity:        capacity,
			DefaultCapacity: defaultRecentProjectCapacity,
			Entries:         entries,
		}, nil)
	})
}

// RecentProjectsEdit applies a plugin's batch through the same queue, store and
// publication the window's own history uses; dryRun computes over the latest
// stored list without saving, publishing or touching the in-memory list. Work
// already queued is not undone by a cancellation: the caller gets the cancel
// error, but a started merge still lands and reaches the other windows.
func (w pluginWorkbench) RecentProjectsEdit(ctx context.Context, operations json.RawMessage, dryRun bool) (pluginservice.RecentProjectsChangeResult, error) {
	return onWindowAsync(w.app, ctx, func(a *App, finish func(pluginservice.RecentProjectsChangeResult, error)) {
		action := core.EditRecentProjects(operations)
		deliver := func(result core.RecentProjectsResult, err error) {
			finish(pluginservice.RecentProjectsChangeResult{
				Added:   nonNilStrings(result.Added),
				Removed: nonNilStrings(result.Removed),
			}, err)
		}
		if dryRun {
			a.previewRecent(action, a.recentCapacity(), deliver)
			return
		}
		a.queueRecent(action, true, deliver)
	})
}

// RecentProjectsSetCapacity persists the unpinned retention limit and trims the
// list to it; dryRun computes the trim without saving or publishing. The change
// reaches every window through the settings and recent-history publications.
// Work already queued is not undone by a cancellation.
func (w pluginWorkbench) RecentProjectsSetCapacity(ctx context.Context, capacity int, dryRun bool) (pluginservice.RecentProjectsCapacityResult, error) {
	return onWindowAsync(w.app, ctx, func(a *App, finish func(pluginservice.RecentProjectsCapacityResult, error)) {
		deliver := func(result core.RecentProjectsResult, err error) {
			finish(pluginservice.RecentProjectsCapacityResult{
				Capacity: capacity,
				Removed:  nonNilStrings(result.Removed),
			}, err)
		}
		if dryRun {
			a.previewRecent(core.NormalizeRecent(), capacity, deliver)
			return
		}
		if capacity == defaultRecentProjectCapacity {
			a.settings.RecentProjectCapacity = nil
		} else {
			a.settings.RecentProjectCapacity = &capacity
		}
		a.queueSettingsSave()
		a.queueRecent(core.NormalizeRecent(), true, deliver)
	})
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// onWindow runs fn on the window thread and waits for its result.
func onWindow[T any](a *App, ctx context.Context, fn func(*App) (T, error)) (T, error) {
	type outcome struct {
		value T
		err   error
	}
	done := make(chan outcome, 1)
	a.post(func(a *App) {
		if err := ctx.Err(); err != nil {
			done <- outcome{err: err}
			return
		}
		value, err := fn(a)
		done <- outcome{value, err}
	})
	select {
	case result := <-done:
		return result.value, result.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

func hostError(code, message string) error {
	return &pluginservice.HostError{Code: code, Message: message}
}

// projectAt is the open project whose folder is root. A context that names any
// other folder is stale: the window moved on.
func (a *App) projectAt(root string) (*project, error) {
	if a.project == nil || filepath.Clean(a.project.root) != filepath.Clean(root) {
		return nil, hostError(pluginservice.CodeContextExpired, "The workspace is no longer open.")
	}
	return a.project, nil
}

const documentIDPrefix = "d"

func documentPublicID(d *document) string { return documentIDPrefix + strconv.Itoa(d.id) }

func (p *project) publicDocument(id string) *document {
	rest, ok := strings.CutPrefix(id, documentIDPrefix)
	if !ok {
		return nil
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n <= 0 {
		return nil
	}
	return p.docs.find(n)
}

// summarize is the public description of a document. Version is the view's
// revision: the same number getSnapshot, getSelections and every edit use.
func summarize(p *project, d *document) pluginservice.DocumentSummary {
	summary := pluginservice.DocumentSummary{
		DocumentID: documentPublicID(d),
		Version:    d.view.Revision(),
		Path:       pluginservice.RelativePath(p.root, d.path),
		IsReadOnly: d.view.ReadOnly(),
		IsDirty:    d.dirty(),
		Encoding:   "utf-8",
		LineEnding: d.view.LineEnding(),
	}
	if d.languageID != "" {
		language := d.languageID
		summary.LanguageID = &language
	}
	return summary
}

func (w pluginWorkbench) Documents(ctx context.Context, root string) ([]pluginservice.DocumentSummary, error) {
	return onWindow(w.app, ctx, func(a *App) ([]pluginservice.DocumentSummary, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return nil, err
		}
		documents := make([]pluginservice.DocumentSummary, 0, len(p.docs.list))
		for _, d := range p.docs.list {
			documents = append(documents, summarize(p, d))
		}
		return documents, nil
	})
}

func (w pluginWorkbench) Snapshot(ctx context.Context, root string, request pluginservice.SnapshotRequest) (pluginservice.DocumentSnapshot, error) {
	return onWindow(w.app, ctx, func(a *App) (pluginservice.DocumentSnapshot, error) {
		var none pluginservice.DocumentSnapshot
		p, err := a.projectAt(root)
		if err != nil {
			return none, err
		}
		d := p.publicDocument(request.DocumentID)
		if d == nil {
			return none, hostError(pluginservice.CodeNotFound, "The document is not open.")
		}
		if request.ExpectedVersion != nil && *request.ExpectedVersion != d.view.Revision() {
			return none, staleDocument(d.view.Revision())
		}
		text := d.view.TextSnapshot()
		start, end := 0, text.Len()
		if request.Offset == nil {
			if end > pluginservice.DocumentSnapshotMaxBytes {
				return none, hostError(pluginservice.CodeLimitExceeded, "The document is larger than a snapshot may be.")
			}
		} else {
			// A part begins and ends between characters, so that each is valid text of its own.
			between := func(offset int) bool { return offset == text.Len() || utf8.RuneStart(text.ByteAt(offset)) }
			start = *request.Offset
			if start < 0 || start > end || !between(start) {
				return none, hostError(pluginservice.CodeInvalidParams, "The offset is not the start of a character in the document.")
			}
			end = min(end, start+pluginservice.DocumentSnapshotMaxBytes)
			for !between(end) {
				end--
			}
		}
		return pluginservice.DocumentSnapshot{Document: summarize(p, d), Text: string(text.AppendRange(nil, start, end)), ByteCount: text.Len()}, nil
	})
}

// staleDocument refuses a request about a version of the document that is not the current one.
func staleDocument(current int) error {
	return &pluginservice.HostError{Code: pluginservice.CodeVersionConflict,
		Message: "The document changed since the plugin read it.", Details: map[string]any{"currentVersion": current}}
}

func (w pluginWorkbench) Active(ctx context.Context, root string) (*pluginservice.DocumentSummary, error) {
	return onWindow(w.app, ctx, func(a *App) (*pluginservice.DocumentSummary, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return nil, err
		}
		d := p.selectedDocument(p.docs.group)
		if d == nil {
			return nil, nil
		}
		summary := summarize(p, d)
		return &summary, nil
	})
}

// position is the one-based public position of a byte offset.
func position(d *document, offset int) pluginservice.Position {
	line, column := d.view.PositionOf(offset)
	return pluginservice.Position{Line: line + 1, Column: column + 1}
}

func (w pluginWorkbench) Selections(ctx context.Context, root, id string) (pluginservice.SelectionsResult, error) {
	return onWindow(w.app, ctx, func(a *App) (pluginservice.SelectionsResult, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return pluginservice.SelectionsResult{}, err
		}
		d := p.publicDocument(id)
		if d == nil {
			return pluginservice.SelectionsResult{}, hostError(pluginservice.CodeNotFound, "The document is not open.")
		}
		anchor, active := d.view.SelectionOffsets()
		return pluginservice.SelectionsResult{
			DocumentID:             documentPublicID(d),
			Version:                d.view.Revision(),
			SupportsEditSelections: true,
			Selections:             []pluginservice.Selection{{Anchor: position(d, anchor), Active: position(d, active)}},
		}, nil
	})
}

// Edit validates, orders, and normalizes line endings through Core's
// editor.planTextEdits off the window thread, then rechecks project/document
// object identity, snapshot identity, revision, read-only state, and IME
// composition on the window thread before applying the batch as one undoable
// step. Documents marked large are rejected before taking a full text copy.
func (w pluginWorkbench) Edit(ctx context.Context, root string, request pluginservice.EditRequest) (pluginservice.EditResult, error) {
	if (request.SelectionBefore == nil) != (request.SelectionAfter == nil) || request.SelectionBefore != nil && len(request.Edits) == 0 {
		return pluginservice.EditResult{}, hostError(pluginservice.CodeInvalidParams, "Supply both selections with a non-empty edit batch.")
	}
	plugin := pluginCaller(ctx)
	coreEdits := make([]core.EditorTextEdit, 0, len(request.Edits))
	for _, edit := range request.Edits {
		if edit.Range.Start.Line < 0 || edit.Range.Start.Column < 0 || edit.Range.End.Line < 0 || edit.Range.End.Column < 0 {
			return pluginservice.EditResult{}, hostError(pluginservice.CodeInvalidParams, "An edit range is outside the document.")
		}
		if !utf8.ValidString(edit.Text) {
			return pluginservice.EditResult{}, hostError(pluginservice.CodeInvalidParams, "An edit contains invalid UTF-8.")
		}
		coreEdits = append(coreEdits, core.EditorTextEdit{
			Range: core.EditorTextRange{
				Start: core.EditorTextPosition{Line: edit.Range.Start.Line, Column: edit.Range.Start.Column},
				End:   core.EditorTextPosition{Line: edit.Range.End.Line, Column: edit.Range.End.Column},
			},
			Text: edit.Text,
		})
	}
	type prepared struct {
		project    *project
		doc        *document
		rope       rope.Rope
		documentID string
		version    int
		kernel     Kernel
		empty      bool
	}
	snapshot, err := onWindow(w.app, ctx, func(a *App) (prepared, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return prepared{}, err
		}
		d := p.publicDocument(request.DocumentID)
		if d == nil {
			return prepared{}, hostError(pluginservice.CodeNotFound, "The document is not open.")
		}
		current := d.view.Revision()
		if current != request.ExpectedVersion {
			a.nativeEditorEdit(ctx, d, plugin, current, false)
			return prepared{}, staleDocument(current)
		}
		if d.view.ReadOnly() {
			return prepared{}, hostError(pluginservice.CodeReadOnly, "The document is read-only.")
		}
		if d.view.IsComposing() || d.custom.view.composing() {
			return prepared{}, hostError(pluginservice.CodeBusy, "An input method composition is active.")
		}
		if d.large {
			return prepared{}, hostError(pluginservice.CodeLimitExceeded, "The document is too large to edit through the plugin API.")
		}
		if len(coreEdits) == 0 {
			return prepared{documentID: documentPublicID(d), version: current, empty: true}, nil
		}
		if a.kernel == nil {
			return prepared{}, hostError(pluginservice.CodeUnavailable, "The editor edit planner is unavailable.")
		}
		return prepared{
			project:    p,
			doc:        d,
			rope:       d.view.TextSnapshot(),
			documentID: documentPublicID(d),
			version:    current,
			kernel:     a.kernel,
		}, nil
	})
	if err != nil {
		return pluginservice.EditResult{}, err
	}
	if snapshot.empty {
		return pluginservice.EditResult{DocumentID: snapshot.documentID, Version: snapshot.version, Applied: true}, nil
	}
	text := snapshot.rope.String()
	input := core.EditorTextEditPlanRequest{Text: text, Edits: coreEdits}
	if s := request.SelectionBefore; s != nil {
		input.Positions = []core.EditorTextPosition{
			{Line: s.Anchor.Line, Column: s.Anchor.Column},
			{Line: s.Active.Line, Column: s.Active.Column},
		}
	}
	plan, err := snapshot.kernel.PlanEditorTextEdits(ctx, input)
	if err != nil {
		// log-exempt: 用户取消：请求上下文已取消，未修改文档。
		if !errors.Is(err, context.Canceled) {
			// Core's request_trace treats editor.* as hot and skips app.core.request.failed.
			w.app.backgroundFailedIn(ctx, "plugin_editor_edit_plan", err)
		}
		return pluginservice.EditResult{}, err
	}
	if plan.Rejection != nil {
		return pluginservice.EditResult{}, editorEditRejectionError(plan.Rejection)
	}
	byteEdits, err := plannedEditsToByteEdits(text, plan.Edits)
	if err != nil {
		w.app.backgroundFailedIn(ctx, "plugin_editor_edit_plan", err)
		return pluginservice.EditResult{}, err
	}
	needsFullSync := plan.LineEnding == "cr" || plan.LineEnding == "mixed"
	return onWindow(w.app, ctx, func(a *App) (pluginservice.EditResult, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return pluginservice.EditResult{}, err
		}
		if p != snapshot.project {
			return pluginservice.EditResult{}, hostError(pluginservice.CodeContextExpired, "The workspace is no longer open.")
		}
		d := p.publicDocument(request.DocumentID)
		if d == nil || d != snapshot.doc {
			return pluginservice.EditResult{}, hostError(pluginservice.CodeNotFound, "The document is not open.")
		}
		current := d.view.Revision()
		if current != request.ExpectedVersion || !d.view.TextSnapshot().Same(snapshot.rope) {
			a.nativeEditorEdit(ctx, d, plugin, current, false)
			return pluginservice.EditResult{}, staleDocument(current)
		}
		if d.view.ReadOnly() {
			return pluginservice.EditResult{}, hostError(pluginservice.CodeReadOnly, "The document is read-only.")
		}
		if d.view.IsComposing() || d.custom.view.composing() {
			return pluginservice.EditResult{}, hostError(pluginservice.CodeBusy, "An input method composition is active.")
		}
		if d.large {
			return pluginservice.EditResult{}, hostError(pluginservice.CodeLimitExceeded, "The document is too large to edit through the plugin API.")
		}
		// Rope only indexes LF, so ApplyEdits emits LF-based line/column deltas
		// that Core's lsp.syncDocument would misalign on lone CR or mixed text.
		// Mark full sync before ApplyEdits so OnEdit queues a full document sync.
		var wasFull bool
		var wasPending []core.PluginTextChange
		if needsFullSync {
			wasFull, wasPending = d.sync.full, d.sync.pending
			d.sync.full, d.sync.pending = true, nil
		}
		var applyErr error
		if before, after := request.SelectionBefore, request.SelectionAfter; before != nil {
			applyErr = d.view.ApplyEditsWithSelection(byteEdits, editSelection(*before), editSelection(*after))
		} else {
			applyErr = d.view.ApplyEdits(byteEdits)
		}
		if applyErr != nil {
			if needsFullSync {
				d.sync.full, d.sync.pending = wasFull, wasPending
			}
			// Core validated the original positions and edit ranges against this snapshot.
			if request.SelectionAfter != nil && errors.Is(applyErr, editorview.ErrPosition) {
				return pluginservice.EditResult{}, &pluginservice.HostError{
					Code: pluginservice.CodeInvalidParams, Message: "Invalid selection in the edited document.",
					Details: map[string]any{"field": "selectionAfter", "reason": "invalidPosition"},
				}
			}
			return pluginservice.EditResult{}, hostError(pluginservice.CodeInvalidParams, "An edit or selection has invalid positions.")
		}
		a.nativeEditorEdit(ctx, d, plugin, current, true)
		return pluginservice.EditResult{DocumentID: documentPublicID(d), Version: d.view.Revision(), Applied: true}, nil
	})
}

func editSelection(s pluginservice.Selection) editorview.EditSelection {
	return editorview.EditSelection{
		AnchorLine: s.Anchor.Line - 1, AnchorColumn: s.Anchor.Column - 1,
		ActiveLine: s.Active.Line - 1, ActiveColumn: s.Active.Column - 1,
	}
}

func editorEditRejectionError(rejection *core.EditorTextEditRejection) error {
	var message string
	switch rejection.Reason {
	case "rangeOutOfBounds":
		message = "An edit range is outside the document."
	case "reversed":
		message = "An edit range is reversed."
	case "splitsSurrogatePair":
		message = "An edit splits a surrogate pair."
	case "overlappingRanges":
		message = "The edits overlap."
	default:
		message = "The edits are invalid."
	}
	details := map[string]any{"reason": rejection.Reason}
	if rejection.EditIndex != nil {
		details["editIndex"] = *rejection.EditIndex
	}
	if rejection.OtherEditIndex != nil {
		details["otherEditIndex"] = *rejection.OtherEditIndex
	}
	if rejection.PositionIndex != nil {
		details["positionIndex"] = *rejection.PositionIndex
		details["field"] = "selectionBefore"
	}
	return &pluginservice.HostError{
		Code:    pluginservice.CodeInvalidParams,
		Message: message,
		Details: details,
	}
}

// plannedEditsToByteEdits converts Core's ascending, non-overlapping UTF-16
// edit plan into byte-range edits in one forward walk over text.
func plannedEditsToByteEdits(text string, planned []core.EditorPlannedTextEdit) ([]editorview.TextEdit, error) {
	edits := make([]editorview.TextEdit, 0, len(planned))
	walkByte, walkUTF16, lastEnd := 0, 0, 0
	advanceTo := func(targetUTF16 int) (int, error) {
		for walkUTF16 < targetUTF16 {
			if walkByte >= len(text) {
				return 0, errors.New("planned edit exceeds document length")
			}
			r, size := utf8.DecodeRuneInString(text[walkByte:])
			units := 1
			if r > 0xffff {
				units = 2
			}
			if walkUTF16+units > targetUTF16 {
				return 0, errors.New("planned edit splits a surrogate pair")
			}
			walkByte += size
			walkUTF16 += units
		}
		return walkByte, nil
	}
	for _, item := range planned {
		if item.UTF16Offset < 0 || item.UTF16Length < 0 || item.UTF16Offset < lastEnd {
			return nil, errors.New("planned edits are negative, out of order, or overlapping")
		}
		endUTF16 := item.UTF16Offset + item.UTF16Length
		if endUTF16 < item.UTF16Offset {
			return nil, errors.New("planned edit range overflows")
		}
		start, err := advanceTo(item.UTF16Offset)
		if err != nil {
			return nil, err
		}
		end, err := advanceTo(endUTF16)
		if err != nil {
			return nil, err
		}
		lastEnd = endUTF16
		edits = append(edits, editorview.TextEdit{
			Range: editorview.Range{Start: start, End: end},
			Text:  item.Text,
		})
	}
	return edits, nil
}

// openFinished runs the callers that waited for path to open.
func (a *App) openFinished(p *project, path string, err error) {
	waiters := p.docs.openWaiters[path]
	delete(p.docs.openWaiters, path)
	d := p.docs.byPath(path)
	for _, waiter := range waiters {
		waiter(d, err)
	}
	a.continueEditorRestore(p, path)
}

func (w pluginWorkbench) Open(ctx context.Context, root string, request pluginservice.OpenRequest) (pluginservice.OpenResult, error) {
	type outcome struct {
		result pluginservice.OpenResult
		err    error
	}
	done := make(chan outcome, 1)
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return struct{}{}, err
		}
		if request.Path == "" {
			return struct{}{}, hostError(pluginservice.CodeNotFound, "The file does not exist.")
		}
		path := filepath.Clean(request.Path)
		info, statErr := os.Stat(path)
		switch {
		case statErr != nil:
			return struct{}{}, hostError(pluginservice.CodeNotFound, "The file does not exist.")
		case info.IsDir():
			return struct{}{}, hostError(pluginservice.CodeInvalidParams, "The resource is a directory.")
		}
		previous := p.selectedDocument(p.docs.group)
		finish := func(d *document, openErr error, already bool) {
			if openErr != nil || d == nil {
				done <- outcome{err: hostError(pluginservice.CodeNotFound, "The file could not be opened.")}
				return
			}
			var applied *pluginservice.AppliedCaret
			if request.Caret != nil {
				d.view.GoToNavigation(request.Caret.Line-1, request.Caret.Column-1, false)
				line, column := d.view.CaretUTF16()
				applied = &pluginservice.AppliedCaret{Kind: "caret", Line: line + 1, Column: column + 1}
			}
			if request.Background && previous != nil && previous != d {
				// A background open must not take the foreground tab.
				a.selectDocument(p, previous.id)
			}
			done <- outcome{result: pluginservice.OpenResult{
				DocumentSummary: summarize(p, d), WasAlreadyOpen: already,
				WindowIsForeground: true, AppliedSelection: applied,
			}}
		}
		if d := p.docs.byPath(path); d != nil {
			if !request.Background {
				a.selectDocument(p, d.id)
			}
			finish(d, nil, true)
			return struct{}{}, nil
		}
		if p.docs.openWaiters == nil {
			p.docs.openWaiters = make(map[string][]func(*document, error))
		}
		p.docs.openWaiters[path] = append(p.docs.openWaiters[path], func(d *document, openErr error) { finish(d, openErr, false) })
		a.openFile(p, path)
		return struct{}{}, nil
	})
	if err != nil {
		return pluginservice.OpenResult{}, err
	}
	select {
	case result := <-done:
		return result.result, result.err
	case <-ctx.Done():
		return pluginservice.OpenResult{}, ctx.Err()
	}
}

// openURL opens an address in the system browser. Tests replace it.
var openURL = app.OpenURL

func (w pluginWorkbench) OpenExternal(ctx context.Context, address string) error {
	_, err := onWindow(w.app, ctx, func(*App) (struct{}, error) {
		return struct{}{}, openURL(address)
	})
	return err
}
