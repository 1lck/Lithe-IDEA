package workbench

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/1lck/Lithe-IDEA/desktop/internal/winpath"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// documentMemberPrefix starts the member name of an open file in a tab group: "file:3".
	documentMemberPrefix = "file:"
	// documentDirty is the side of the dot a tab shows while its file has unsaved changes.
	documentDirty = 6

	// The log events of a file that could not be opened or saved, the level the kernel's event
	// catalog declares for both, and the stage a save fails at. The log store drops an event
	// whose level or fields differ from its declaration.
	documentEventOpenFailed = "editor.document.open_failed"
	documentEventSaveFailed = "editor.document.save_failed"
	documentFailedLevel     = core.LevelError
	documentSaveStage       = "write"
)

// These errors explain why a file cannot be opened, besides the system's errors.
var (
	errNotText             = errors.New("not a text file")
	errUnsupportedEncoding = errors.New("unsupported text encoding")
	errTooLarge            = documentio.ErrTooLarge
	errComposing           = errors.New("input method composition is active")
)

// document is a file open in a tab of the editor area.
type document struct {
	// Each replacement cancels diagnostic geometry still being prepared.
	markerCancel      context.CancelFunc
	markerGeneration  uint64
	find              editorFind
	gitConflicts      gitDocumentConflicts
	scratch           bool
	recoveredConflict bool
	recoveryTimer     *time.Timer
	autoSaveTimer     *time.Timer
	inlay             documentInlayHints
	lastArea          gfx.Rect
	codeActionGutter  codeActionGutterState
	// folds is the document's code folding requests (folding.go).
	folds documentFolds
	// docComments is the document's native rendered doc-comment state (doc_comments.go).
	docComments documentDocComments
	// gutterMenu is the secondary press on the gutter whose menu the editor menu shows, or nil
	// for the editor's own menu (editor_menu.go).
	gutterMenu *gutterMenuPress
	// serverLinks are the links the language server reported for the text, and pluginLinks the
	// plugin providers' (document_links.go); both are shown together.
	serverLinks documentServerLinks
	pluginLinks []pluginservice.EditorLink
	// tabless says the document has no tab: a Diff tab opened it (documents_tabless.go).
	tabless bool
	// id identifies the document for as long as the project is open; it is never reused.
	id int
	// path is the file's absolute path, name its base name, which is the tab's
	// title, and languageID the editor language a language server is selected
	// by.
	path, name string
	// previewKind explicitly enables safe read-only plugin content previews.
	previewKind string
	languageID  string
	// grammar is the syntax selected on open, including any bundled fallback.
	// Views of this document share it for the lifetime of the open document.
	grammar *syntax.Syntax
	view    *editorview.View
	// lens is a second view of the text that the user last typed or clicked in: the editable
	// preview of the Problems tool window (source_preview.go). The language features follow its
	// caret while it is set, so completion, hover and the rest work there as in the editor; nil
	// when the document's own editor was the last to take a key or a press.
	lens *editorview.View
	// conflict is the notice shown while the file changed on disk under unsaved edits.
	conflict conflictBanner
	// sync is the document's state in its language-server session.
	sync      documentSync
	saving    bool
	saveAgain bool
	// linkedAutoSaveOff stops auto-save for a file that is still hard-linked: only a save
	// the user asks for may write it (document_autosave.go).
	linkedAutoSaveOff bool
	// autoSave counts the edits that scheduled an auto-save; a timer saves only when no
	// later edit came.
	autoSave     uint64
	closeWaiters []func(bool)
	// saveWaiters are plugin saves waiting for the write in flight and any after it; each
	// learns why a save failed (pluginfilechanges.go).
	saveWaiters []func(error)
	// pluginSaver is the plugin whose documents/save asked for the latest plugin write; local
	// history names it as the one who saved.
	pluginSaver        string
	checkWaiters       []func(bool)
	checkFailed        bool
	savedRevision      int
	checkPending       bool
	checking           bool
	conflicted         bool
	conflictMissing    bool
	conflictContent    editorview.Content
	conflictGeneration uint64
	resolvingConflict  bool
	// recreateMissing records the user's explicit choice to save a deleted file.
	recreateMissing bool
	// input and draw are the Control's handlers and painter, made once with the document;
	// hit is the identity and group the editor group the last paint declared it in.
	input ui.Handlers
	draw  func(*ui.DrawContext)
	hit   gfx.ID
	group string
	// gutter, blame and annotate are the Git markers, inline blame and annotation gutter of the
	// file (git_gutter.go, git_blame_inline.go and git_blame_annotate.go).
	gutter   gitGutterState
	blame    inlineBlame
	annotate blameAnnotateState
	// debugGutter is the debugger's breakpoints and paused line the view was given
	// (debug_gutter.go).
	debugGutter debugGutter
	// markdown is the rendered page of a Markdown file, svg the picture of an SVG file and html
	// the page of an HTML file, each made the first time it is shown, and pageMode how the file's
	// tab shows them: source, both side by side, or the page alone (markdown_preview.go,
	// svg_preview.go, html_preview.go).
	markdown *markdownPreviewState
	svg      *svgPreviewState
	html     *htmlPreviewState
	pageMode pageMode
	// custom is what the document keeps of the plugins' editors for it (custom_editors.go).
	custom customEditorState
	// virtual marks a read-only document a plugin provides for a URI that names no
	// file (a class inside a jar). path then holds the URI: the document is never
	// watched, saved or synchronized with a language server, and the host keeps no
	// copy once it closes.
	virtual bool
	// hostOutside marks a remote workspace's file outside its host folder, which opens
	// read-only and stays so (remote_host_files.go, S25).
	hostOutside bool
	// A navigation restriction cannot be lifted by the status bar.
	navigationReadOnly bool
	// encoding is the id of the text encoding the file is read and written in; "" is plain
	// UTF-8. hasBOM says a byte order mark leads the file. diskBytes are the bytes the file
	// held when it was last read or written, kept only for a document whose bytes differ from
	// its text (see encoding.go); a large document keeps their length and hash there instead
	// (large_document_encoding.go). encodingChanged says the user chose another encoding to save
	// in, which makes an unedited document worth saving.
	encoding        string
	hasBOM          bool
	diskBytes       []byte
	encodingChanged bool
	// previousEncoding is what encodingChanged replaced, until the save succeeds.
	previousEncoding *encodingChoice
	// actions are the plugin editor actions the last collection answered for this text, and
	// actionTimer the pending collection after an edit (editor_actions.go).
	actions []pluginservice.EditorAction
	// actionCollection invalidates pending presentation results when bindings
	// change without changing this document's text revision.
	actionCollection uint64
	// links are the document links of the current text, from the plugin providers, indexed by
	// the ID the view reports them with.
	links       []pluginservice.EditorLink
	actionTimer *time.Timer
	// actionRetries counts the collections retried after a timeout since the last trigger
	// (editor_actions.go); it bounds how long a busy server is asked again.
	actionRetries int
	// actionsTimedOut says the last collection timed out while no editor group showed the
	// document, so it was not retried; selecting the document collects it again.
	actionsTimedOut bool
	// actionAnnotated says the line annotations show code lens titles, so clearing them is needed.
	actionAnnotated bool
	// actionPanel holds the lanes of the action icons and the lane menu a press opened.
	actionPanel editorActionPanel
	// breakpointText is the text the breakpoints of this file were last placed in, so an edit can
	// be given to Core with the text before it (debug_relocate.go).
	breakpointText rope.Rope
	// conflictBytes are the bytes of the disk version a conflict notice shows.
	conflictBytes []byte
	// used is when the document was last shown, on documentSet.clock (tab_limit.go).
	used uint64
	// large marks a file over the budget of the whole-file path, which is read, saved and
	// checked a part at a time and keeps only the features that cost the same whatever the
	// size of the text (large_documents.go).
	large bool
}

func (d *document) dirty() bool {
	return d.dirtySnapshot() || d.custom.detachedInput != nil || d.custom.view.pendingInput()
}

func (d *document) dirtySnapshot() bool {
	return d.view.Dirty() || d.recreateMissing || d.encodingChanged
}

// documentLocation is where a document should place its caret once it has
// opened. line is one-based, as the editor and search results use; column is
// zero-based UTF-16, as Core and LSP report a position.
type documentLocation struct {
	line      int
	column    int
	columnSet bool
	scrollX   float32
	scrollY   float32
	scrollSet bool
	// group is the editor group the file opens in when it is still there; "" opens it
	// where files open (placeEditorMember). A restored session sets it (editor_session.go).
	group string
	// rightSplit asks openFileWithTreeFocus to open or move the target into the group to
	// the right of group, splitting group right when it has no right neighbor.
	rightSplit bool
	// readOnly opens the document read-only when Core or the server marks the target read-only.
	readOnly bool
}

// documentSet is the files a project has open. The zero value has none.
type documentSet struct {
	list []*document
	next int
	// followers are the plugins that follow a document (document_watch.go).
	followers []*documentFollower
	// clock orders the documents by when they were last shown (tab_limit.go).
	clock uint64
	// opening are the paths being read, so a second click while one is read opens nothing.
	opening map[string]bool
	// openingWantsTab tracks tabless reads. The first request for a tab changes false to true;
	// a later explicit open always takes precedence over a pending automatic reveal.
	openingWantsTab map[string]bool
	// openingTreeFocus marks previews that must not move keyboard focus when their read
	// completes. An explicit open replaces this intent even while the read is in flight.
	openingTreeFocus map[string]gfx.ID
	// openingOptions holds per-path overrides for an automatic background open (such as quiet
	// missing-file handling and stale-open cancellation when stepping in the debugger). An
	// explicit open clears the entry so user clicks always complete.
	openingOptions map[string]documentOpenOptions
	// openWaiters are the callers that wait for a file being read to become a tab, or to fail.
	openWaiters map[string][]func(*document, error)
	// locations hold the latest requested position while a document opens.
	locations map[string]documentLocation
	// restore is the editor session being reopened as the project opens (editor_session.go).
	restore *editorRestore
	// group is the editor group a document was last shown or focused in, where the next file
	// opens while it is still there.
	group    string
	watches  map[string]*documentWatch
	checking int
	// hostWrites follows the operations of Lithe that write the open files on disk, so local
	// history names who caused a reload (document_host_writes.go).
	hostWrites documentHostWrites
}

// find is the document with id, and nil when there is none.
func (s *documentSet) find(id int) *document {
	for _, d := range s.list {
		if d.id == id {
			return d
		}
	}
	return nil
}

// byPath is the open document of the file at path, and nil when it is not open.
func (s *documentSet) byPath(path string) *document {
	for _, d := range s.list {
		if d.path == path || winpath.Equal(d.path, path) {
			return d
		}
	}
	return nil
}

// documentMember is the name of document id as a member of a tab group.
func documentMember(id int) string { return documentMemberPrefix + strconv.Itoa(id) }

// memberDocument is the document id a group member names, and false for a member that does
// not name one.
func memberDocument(member string) (int, bool) {
	rest, ok := strings.CutPrefix(member, documentMemberPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(rest)
	return id, err == nil && id > 0
}

// selectedDocument is the document group shows, and nil when it shows a terminal or none.
func (p *project) selectedDocument(group string) *document {
	g := p.terms.bench.Group(group)
	if g == nil {
		return nil
	}
	if id, ok := memberDocument(g.Selected); ok {
		return p.docs.find(id)
	}
	return nil
}

// syntaxRegistry is the languages the editor knows, made the first time a file is opened.
func (a *App) syntaxRegistry() *syntax.Registry {
	if a.languages == nil {
		a.languages = syntax.NewRegistry()
	}
	return a.languages
}

// openFile shows the file at path in the editor: its tab if it is open already, or else a new
// tab in the editor group the last file was shown in, which is made when the editor has no
// group. The file is read and its language's grammar loaded away from the window thread; a
// file that cannot be read, is binary or is too large is not opened and the banner says why.
func (a *App) openFile(p *project, path string) {
	a.openFileWithTreeFocus(p, path, gfx.ID{})
}

// documentOpenOptions customizes an internal background file open. The zero value is a normal
// user-initiated open.
type documentOpenOptions struct {
	quietMissing bool
	stale        func() bool
}

// A single tree click previews a file while the row keeps Copy/Delete and arrow
// keys. Enter, double-click and other open actions still give the editor focus.
func (a *App) openFileWithTreeFocus(p *project, path string, treeFocus gfx.ID) {
	// Explicit navigation wins over any pending debugger follow, even before this read finishes.
	if path != "" {
		p.debug.revealSeq++
	}
	a.openFileWithOptions(p, path, treeFocus, documentOpenOptions{})
}

func (a *App) openFileWithOptions(p *project, path string, treeFocus gfx.ID, opts documentOpenOptions) {
	if path == "" {
		return
	}
	path = filepath.Clean(path)
	if d := p.docs.byPath(path); d != nil {
		location, hasLocation := p.docs.locations[path]
		delete(p.docs.locations, path)
		if location.readOnly && !a.lockNavigationTarget(d) {
			a.openFinished(p, path, context.Canceled)
			return
		}
		focus := a.focus
		if hasLocation && location.rightSplit {
			a.openExistingDocumentInRightSplit(p, d, location.group)
		} else {
			a.selectDocument(p, d.id)
		}
		if !treeFocus.IsZero() {
			a.focus = focus
		}
		if hasLocation {
			a.applyDocumentLocation(d, location)
		}
		a.openFinished(p, path, nil)
		return
	}
	if p.remote != nil {
		// A remote workspace edits the files of its host folder and shows other host files
		// read-only (remote_host_files.go); the viewers still read this computer's files.
		if _, ok := remoteplaceholder.HostPath(p.root, p.remote.binding.RemoteRoot(), path); !ok && a.refuseRemote(p, "open_file") {
			delete(p.docs.locations, path)
			a.openFinished(p, path, errors.New("the file cannot be opened in a remote workspace"))
			return
		}
		if _, ok := viewerKindOf(path); ok && a.refuseRemote(p, "open_viewer") {
			delete(p.docs.locations, path)
			a.openFinished(p, path, errors.New("the viewer cannot open in a remote workspace"))
			return
		}
	}
	if kind, ok := viewerKindOf(path); ok && !p.standalone {
		location := p.docs.locations[path]
		delete(p.docs.locations, path)
		a.openViewerWith(p, path, kind, location.rightSplit, location.group)
		a.openFinished(p, path, errors.New("the file opens in a viewer"))
		return
	}
	if treeFocus.IsZero() {
		delete(p.docs.openingTreeFocus, path)
	} else {
		if p.docs.openingTreeFocus == nil {
			p.docs.openingTreeFocus = make(map[string]gfx.ID)
		}
		p.docs.openingTreeFocus[path] = treeFocus
	}
	hasOpts := opts.quietMissing || opts.stale != nil
	loading := p.docs.opening[path]
	if loading {
		wantsTab, tabless := p.docs.openingWantsTab[path]
		if tabless {
			p.docs.openingWantsTab[path] = true
		}
		// The first tab request joining a preview owns its promotion. Once
		// the user explicitly asks for a tab, no automatic request may drop it.
		if _, automated := p.docs.openingOptions[path]; hasOpts && !automated && (!tabless || wantsTab) {
			return
		}
	}
	if hasOpts {
		if p.docs.openingOptions == nil {
			p.docs.openingOptions = make(map[string]documentOpenOptions)
		}
		p.docs.openingOptions[path] = opts
	} else {
		delete(p.docs.openingOptions, path)
	}
	if loading {
		return
	}
	if p.docs.opening == nil {
		p.docs.opening = map[string]bool{}
	}
	p.docs.opening[path] = true
	registry := a.syntaxRegistry()
	name := filepath.Base(path)
	kernel, _ := a.kernel.(editorKernel)
	budget := int64(a.searchPreferences.MaxFileBytes)
	bytesOf := a.documentBytesOf(p)
	remote := p.remote != nil
	a.background(p, 0, func(ctx context.Context) func(*App) {
		// A host file is read over the session (remote_documents.go); decoding, recovery and the
		// language are payload-only Core commands, so they need no connection.
		read, err := readDocumentEncodedLimit(ctx, kernel, bytesOf, path, budget)
		restored := a.prepareRecoveredDocument(ctx, p, path, read.text, err)
		if restored.found && restored.missing {
			err = nil
		}
		data := read.text
		var content editorview.Content
		var grammar *syntax.Syntax
		languageID := ""
		large := false
		if errors.Is(err, errTooLarge) && !remote {
			// A file over the budget is read a part at a time instead (large_documents.go). A
			// host file is not: Core reads no more of one in a request.
			var opened largeRead
			opened, err = openLargeDocument(ctx, kernel, path, largeDocumentMaxBytes)
			content, large = opened.content, err == nil
			read.encoding, read.hasBOM, read.disk = opened.encoding, opened.hasBOM, opened.disk
		}
		switch {
		case err != nil:
		case large:
			// A large document has a grammar to colour it but no language: nothing that
			// follows the language of a file is asked to read all of it.
			_, grammar = a.resolveDocumentLanguage(ctx, registry, path, content.Snapshot())
		default:
			// The rope and the measure of the lines take time in proportion to the file, so
			// they are made here and the window thread only shows them.
			if restored.found {
				content = restored.disk
			} else {
				content = editorview.Prepare(data)
			}
			snapshot := content.Snapshot()
			if restored.found {
				snapshot = restored.prepared.Snapshot()
			}
			languageID, grammar = a.resolveDocumentLanguage(ctx, registry, path, snapshot)
		}
		return func(a *App) {
			delete(p.docs.opening, path)
			delete(p.docs.openingWantsTab, path)
			preview := !p.docs.openingTreeFocus[path].IsZero()
			delete(p.docs.openingTreeFocus, path)
			opts := p.docs.openingOptions[path]
			delete(p.docs.openingOptions, path)
			location := p.docs.locations[path]
			delete(p.docs.locations, path)
			if opts.stale != nil && opts.stale() {
				a.openFinished(p, path, context.Canceled)
				return
			}
			// Applying a recovery edit to a locked view would silently fail.
			// Leave the stored draft for a normal, editable open.
			if location.readOnly && restored.found {
				a.rejectUnsavedNavigation()
				a.openFinished(p, path, context.Canceled)
				return
			}
			defer a.openFinished(p, path, err)
			if errors.Is(err, errNotText) && !p.standalone && !remote {
				// A binary file opens in the hex viewer rather than not at all. The viewer reads
				// this computer's files, so a remote workspace says the file is not text instead.
				a.openViewerWith(p, path, viewerHex, location.rightSplit, location.group)
				return
			}
			if err != nil {
				// log-exempt: 预期的缺失：调试器自动跟随的栈帧源文件在本地不存在（如标准库、内置模块或外部构建路径）。
				if opts.quietMissing && errors.Is(err, fs.ErrNotExist) {
					return
				}
				a.emit(documentFailedLevel, documentEventOpenFailed, documentOpenFields(err))
				a.notifyError(a.text.Editor.OpenFailed(name, a.documentReason(err)))
				return
			}
			if !location.rightSplit && location.group != "" {
				// The kernel opens the file there only while the layout shows the group.
				p.docs.group = location.group
			}
			focus := a.focus
			a.placeDocumentWith(p, path, name, content, grammar, languageID, documentKind{large: large, readOnly: location.readOnly}, location.rightSplit, location.group)
			if preview {
				a.focus = focus
			}
			if d := p.docs.byPath(path); d != nil {
				d.encoding, d.hasBOM, d.diskBytes = read.encoding, read.hasBOM, read.disk
				a.applyRecoveredDocument(p, d, restored)
				if large {
					a.notifyInfo(i18n.SharedFormat(a.language(), "desktop.editor.largeDocumentOpened", map[string]string{"name": name}))
				}
			}
			// A plugin that serves this language starts its server the first time a
			// file of it is opened, not when the project opens: a workspace of Go
			// files must not pay for a Java server. A remote workspace runs none on this
			// computer, which would read the placeholder.
			if languageID != "" && !remote {
				a.startPluginServer(languageID)
			}
			if d := p.docs.byPath(path); d != nil {
				a.applyDocumentLocation(d, location)
			}
		}
	})
}

func (a *App) applyDocumentLocation(d *document, location documentLocation) {
	if d == nil {
		return
	}
	if location.line > 0 && !location.scrollSet {
		// Only the text editor shows a line; a tab of an earlier session comes back as it was.
		d.custom.pick("")
	}
	if location.columnSet {
		d.view.GoToNavigation(location.line-1, location.column, false)
	} else if location.line > 0 {
		d.view.GoToLine(location.line)
	}
	if location.scrollSet {
		d.view.SetScrollOffset(location.scrollX, location.scrollY)
	}
}

// openFileAt coalesces repeated navigation requests while the file is being read.
func (a *App) openFileAt(p *project, path string, line int) {
	if path == "" {
		return
	}
	path = filepath.Clean(path)
	if d := p.docs.byPath(path); d != nil {
		a.selectDocument(p, d.id)
		if line > 0 {
			d.custom.pick("")
			d.view.GoToLine(line)
		}
		return
	}
	p.docs.setLocation(path, documentLocation{line: line})
	a.openFile(p, path)
}

// openFileInRightSplit opens path in the editor group to the right of the active group,
// creating a right split when none exists.
func (a *App) openFileInRightSplit(p *project, path string) {
	if p == nil || path == "" {
		return
	}
	path = filepath.Clean(path)
	anchor := activeEditorGroup(p)
	if d := p.docs.byPath(path); d != nil {
		a.openExistingDocumentInRightSplit(p, d, anchor)
		return
	}
	if v := p.viewers.byPath(path); v != nil {
		a.moveMemberToRightSplit(p, viewerMember(v.id), anchor)
		a.selectViewer(p, v.id)
		return
	}
	p.docs.setLocation(path, documentLocation{group: anchor, rightSplit: true})
	a.openFile(p, path)
}

// openFileAtPosition opens a file at a zero-based LSP line and UTF-16 column.
// A file that is already open is selected and its caret moved without reading
// it again.
func (a *App) openFileAtPosition(p *project, path string, line, column int) {
	a.openFileAtPositionWithReadOnly(p, path, line, column, false, false)
}

// selectDocumentAtPosition remembers the spelling already matched by byPath (including
// Windows 8.3 names), so the debugger need not repeat that lookup on each paint.
func (a *App) selectDocumentAtPosition(p *project, d *document, path string, line, column int) {
	if path != d.path && (path == p.debug.executionPath || path == p.debug.executionAlias) {
		p.debug.executionAlias = d.path
	}
	d.custom.pick("")
	a.selectDocument(p, d.id)
	d.view.GoToNavigation(line, column, false)
}

// openFileAtPositionInRightSplit opens path at a zero-based LSP line and UTF-16 column in
// the group to the right of the active group, creating a right split when none exists.
func (a *App) openFileAtPositionInRightSplit(p *project, path string, line, column int) {
	a.openFileAtPositionWithReadOnly(p, path, line, column, true, false)
}

// Coalesced opens share one file read. Keep the latest position without
// dropping a read-only restriction imposed by an earlier request.
func (s *documentSet) setLocation(path string, location documentLocation) {
	if s.locations == nil {
		s.locations = make(map[string]documentLocation)
	}
	location.readOnly = location.readOnly || s.locations[path].readOnly
	s.locations[path] = location
}

// openFileAtPositionWithReadOnly opens path at a zero-based LSP line and UTF-16 column,
// optionally splitting to the right and forcing read-only mode when required by Core policy.
func (a *App) openFileAtPositionWithReadOnly(p *project, path string, line, column int, rightSplit, readOnly bool) {
	a.openFileAtPositionWithOptions(p, path, line, column, rightSplit, readOnly, documentOpenOptions{})
}

func (a *App) openFileAtPositionWithOptions(p *project, path string, line, column int, rightSplit, readOnly bool, opts documentOpenOptions) {
	if p == nil || path == "" {
		return
	}
	path = filepath.Clean(path)
	d := p.docs.byPath(path)
	if d != nil && readOnly && !a.lockNavigationTarget(d) {
		return
	}
	a.recordNavigationJump(p, path, line, column)
	anchor := ""
	if rightSplit {
		anchor = activeEditorGroup(p)
	}
	if d != nil {
		if rightSplit {
			a.openExistingDocumentInRightSplit(p, d, anchor)
			d.custom.pick("")
			d.view.GoToNavigation(line, column, false)
			return
		}
		a.selectDocumentAtPosition(p, d, path, line, column)
		return
	}
	p.docs.setLocation(path, documentLocation{
		line:       line + 1,
		column:     column,
		columnSet:  true,
		group:      anchor,
		rightSplit: rightSplit,
		readOnly:   readOnly,
	})
	p.debug.revealSeq++
	a.openFileWithOptions(p, path, gfx.ID{}, opts)
}

// readDocument reads an editor file and asks Core to classify its complete
// contents, refusing binary controls or bytes that cannot be edited as UTF-8.
func readDocument(path string) ([]byte, error) {
	return classifiedDocument(documentio.ReadFile(path))
}

// classifiedDocument is data, the complete contents of a file read with err, when Core
// classifies it as editor text: binary controls and bytes that cannot be edited as UTF-8 are
// refused.
func classifiedDocument(data []byte, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	kind, err := core.ClassifyDocumentText(data)
	if err != nil {
		return nil, err
	}
	switch kind {
	case core.DocumentInvalidUTF8:
		return nil, errUnsupportedEncoding
	case core.DocumentBinary:
		return nil, errNotText
	}
	return data, nil
}

// documentLogError is err without the file paths its wrappers name, before it enters a log.
func documentLogError(err error) error { return core.PathlessError(err) }

// documentOpenFields are the fields of editor.document.open_failed: the error, and the
// catalog's token for why the file was not opened.
func documentOpenFields(err error) map[string]any {
	fields := core.LogErrorFields(documentLogError(err))
	fields["reason"] = documentOpenReason(err)
	return fields
}

// documentOpenReason is the token for why a file could not be opened.
func documentOpenReason(err error) string {
	switch {
	case errors.Is(err, errNotText):
		return "not_text"
	case errors.Is(err, errUnsupportedEncoding):
		return "unsupported_encoding"
	case errors.Is(err, errTooLarge):
		return "too_large"
	case errors.Is(err, documentio.ErrNotRegular):
		return "not_regular"
	case errors.Is(err, documentio.ErrSymbolicLink):
		return "symbolic_link"
	case errors.Is(err, errRemoteDisconnected):
		return "remote_disconnected"
	case errors.Is(err, errRemoteTimedOut):
		return "remote_timed_out"
	case errors.Is(err, errRemoteFileFailed):
		return "remote_failed"
	case errors.Is(err, fs.ErrNotExist):
		return "not_found"
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	}
	return "read_failed"
}

// documentReason is the words for why a file could not be opened or saved: the editor's own
// reasons in the current language, and the system's message for the others.
func (a *App) documentReason(err error) string {
	switch {
	case errors.Is(err, errNotText):
		return a.text.Editor.NotText
	case errors.Is(err, errUnsupportedEncoding):
		return i18n.Shared(a.language(), "desktop.editor.unsupportedEncoding")
	case errors.Is(err, errTooLarge):
		return a.text.Editor.TooLarge
	case errors.Is(err, documentio.ErrNotRegular):
		return i18n.Shared(a.language(), "document.fileAccess.onlyRegularFilesCanBeOpenedAsTextDevicesSocketsAndNamedPipesAreNotSupported")
	case errors.Is(err, documentio.ErrSymbolicLink):
		return i18n.Shared(a.language(), "document.fileAccess.openTheTargetFileDirectlySymbolicLinkEditingIsNotSupportedByThisFileAdapter")
	}
	if reason, ok := a.remoteDocumentReason(err); ok {
		return reason
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}

// placeDocument opens a read file as a new tab, shown and given the keyboard.
func (a *App) placeDocument(p *project, path, name string, content editorview.Content, grammar *syntax.Syntax, languageID string) {
	a.placeDocumentAs(p, path, name, content, grammar, languageID, false)
}

// placeDocumentAs is placeDocument for a file or, with virtual, for the text a plugin
// provided under a URI.
func (a *App) placeDocumentAs(p *project, path, name string, content editorview.Content, grammar *syntax.Syntax, languageID string, virtual bool) {
	a.placeDocumentWith(p, path, name, content, grammar, languageID, documentKind{virtual: virtual}, false, "")
}

// documentKind is what a document being placed is besides an ordinary file: the text a
// plugin provided under a URI, or a large document (large_documents.go).
type documentKind struct {
	virtual, large, readOnly bool
}

// placeDocumentWith places a file or plugin-provided document, optionally placing it into
// the right split relative to anchor when rightSplit is set.
func (a *App) placeDocumentWith(p *project, path, name string, content editorview.Content, grammar *syntax.Syntax, languageID string, kind documentKind, rightSplit bool, anchor string) {
	virtual := kind.virtual
	if d := p.docs.byPath(path); d != nil {
		if rightSplit {
			a.openExistingDocumentInRightSplit(p, d, anchor)
		} else {
			a.selectDocument(p, d.id)
		}
		return
	}
	id := p.docs.next + 1
	var group string
	var ok bool
	if rightSplit {
		group, ok = a.placeEditorMemberInRightSplit(p, documentMember(id), anchor)
	} else {
		group, ok = a.placeEditorMember(p, documentMember(id))
	}
	if !ok {
		return
	}
	p.docs.next = id
	d := &document{id: id, path: path, name: name, languageID: languageID, grammar: grammar, group: group, virtual: virtual, large: kind.large, hostOutside: !virtual && p.remoteOutsideDocument(path)}
	d.view = editorview.New(editorview.Config{
		Label:   name,
		Content: content,
		Syntax:  grammar,
		Notify:  a.invalidator.Invalidate,
		Save:    func() { a.saveDocument(p, id) },
		OnEdit: func(edit editorview.Edit) {
			a.documentEdited(p, d, edit)
			a.mirrorDocumentEdit(p, d, edit)
		},
	})
	d.navigationReadOnly = kind.readOnly
	d.view.SetReadOnly(virtual || d.hostOutside || d.navigationReadOnly)
	d.view.SetVimExit(func(cmd string) bool { return a.vimExit(p, d, cmd) })
	setupFolding(d, a.editorPreferences)
	a.setupDocComments(p, d)
	d.breakpointText = d.view.TextSnapshot()
	a.documentInput(p, d)
	p.docs.list = append(p.docs.list, d)
	a.reconnectFileMenuDiffs(p, d)
	a.refreshGitGutter(p, d)
	a.refreshInlineBlame(p, d)
	a.scheduleGitDocumentConflicts(p, d, true)
	p.docs.group = group
	if !virtual && p.remote == nil {
		// A remote document is checked when the host watch reports a change of its file
		// (remote_watch.go), when it is saved, before it closes and after the connection opens
		// again (remote_documents.go).
		a.watchDocument(p, d)
	}
	a.focusDocument(id)
	p.touchDocument(id)
	if !virtual {
		a.startDocumentSync(p, d)
		a.scheduleEditorActions(p, d)
		a.schedulePluginDecorations(p, d, 0)
		if a.plugins != nil && a.plugins.HasSemanticTokensProvider(p.root, d.path, d.languageID) {
			a.scheduleSemanticTokens(p, d, 0)
		}
	}
	a.enforceTabLimit(p, d)
	if !virtual {
		a.noteRecentFile(p, d, "opened")
	}
	a.refreshOpenFilesSearchIfActive(p)
}

// placeEditorMember opens member, a file's, a Diff tab's, a viewer tab's or the LSP Logs tab's,
// in the group a file opens in, and shows it. The kernel picks the group: the one a file was
// last shown in while the layout shows it, else the first group of the layout, else a group it
// makes as the whole layout. It returns that group and whether the kernel accepted the member.
func (a *App) placeEditorMember(p *project, member string) (string, bool) {
	set := &p.terms
	added := editorGroupID(set.nextGroup + 1)
	result, ok := a.reduceEditorLayout(p, set.bench, core.OpenEditorTab(member, p.docs.group, added))
	if !ok {
		return "", false
	}
	if result.Group == added {
		set.nextGroup++
	}
	return result.Group, true
}

// resolveAnchorGroup resolves anchor when it is still laid out, else falls back to the active
// editor group.
func resolveAnchorGroup(p *project, anchor string) string {
	if p == nil || p.terms.layout == nil {
		return ""
	}
	if anchor != "" && p.terms.layout.contains(anchor) {
		return anchor
	}
	return activeEditorGroup(p)
}

// placeEditorMemberInRightSplit places member in the group immediately to the right of anchor,
// or splits anchor right to create that group when none exists.
func (a *App) placeEditorMemberInRightSplit(p *project, member, anchor string) (string, bool) {
	anchor = resolveAnchorGroup(p, anchor)
	if anchor == "" {
		return a.placeEditorMember(p, member)
	}
	if right := rightEditorGroup(p.terms.layout, anchor); right != "" {
		prev := p.docs.group
		p.docs.group = right
		group, ok := a.placeEditorMember(p, member)
		if !ok {
			p.docs.group = prev
			return "", false
		}
		return group, true
	}
	if g := p.terms.bench.Group(anchor); g != nil && len(g.Members) >= 1 && !slices.Contains(dockedGroups, anchor) {
		// Open inactive so dropping member into the new right split keeps anchor's active tab and MRU intact.
		if a.reduceTerminals(p, p.terms.bench, core.OpenEditor(anchor, member, false)) {
			if splitGroup, splitOK := a.applyEditorDrop(p, member, dropTarget{kind: dropSplit, group: anchor, edge: edgeRight}); splitOK {
				return splitGroup, true
			}
			a.reduceTerminals(p, p.terms.bench, core.ActivateEditor(anchor, member))
			return anchor, true
		}
	}
	prev := p.docs.group
	p.docs.group = anchor
	group, ok := a.placeEditorMember(p, member)
	if !ok {
		p.docs.group = prev
		return "", false
	}
	return group, true
}

// moveMemberToRightSplit moves an existing tab member into the group immediately to the right
// of anchor, or splits anchor right when no right group exists and the move can split.
func (a *App) moveMemberToRightSplit(p *project, member, anchor string) {
	anchor = resolveAnchorGroup(p, anchor)
	if anchor == "" {
		return
	}
	cur := p.terms.bench.GroupOf(member)
	if cur == nil {
		return
	}
	if right := rightEditorGroup(p.terms.layout, anchor); right != "" {
		if cur.ID == right {
			return
		}
		if dest := p.terms.bench.Group(right); dest != nil {
			a.dropTab(member, dropTarget{kind: dropJoin, group: right, index: len(dest.Members)})
		}
		return
	}
	if slices.Contains(dockedGroups, anchor) || (cur.ID == anchor && len(cur.Members) < 2) {
		return
	}
	a.dropTab(member, dropTarget{kind: dropSplit, group: anchor, edge: edgeRight})
}

// openExistingDocumentInRightSplit promotes a tabless document or moves a tabbed document into
// the right split relative to anchor and focuses it.
func (a *App) openExistingDocumentInRightSplit(p *project, d *document, anchor string) {
	if d.tabless {
		a.attachDocumentTabWith(p, d, true, anchor)
	} else {
		a.moveMemberToRightSplit(p, documentMember(d.id), anchor)
	}
	a.selectDocument(p, d.id)
}

// selectDocument shows document id in its group and gives it the keyboard.
func (a *App) selectDocument(p *project, id int) {
	member := documentMember(id)
	g := p.terms.bench.GroupOf(member)
	if g == nil {
		// A document without a tab (documents_tabless.go) gets one when it is asked for.
		if d := p.docs.find(id); d != nil && d.tabless && a.attachDocumentTab(p, d) {
			a.selectDocument(p, id)
		}
		return
	}
	if a.semantics.documentID != 0 && a.semantics.documentID != id {
		a.closePluginSemantics()
	}
	if d := a.semantics.symbolHighlights.key.document; d != nil && d.id != id {
		a.clearSymbolHighlights()
	}
	for _, doc := range p.docs.list {
		if doc.id != id {
			a.clearEditorActionHover(doc)
		}
	}
	if g.Selected != member && !a.reduceTerminals(p, p.terms.bench, core.ActivateEditor(g.ID, member)) {
		return
	}
	p.debug.revealSeq++
	p.docs.group = g.ID
	a.focusDocument(id)
	p.touchDocument(id)
	if d := p.docs.find(id); d != nil {
		a.syncSymbolHighlights(p, d)
		a.noteRecentFile(p, d, "opened")
		if d.actionsTimedOut {
			a.scheduleEditorActions(p, d)
		}
		a.refreshStaleDocumentGit(p, d)
	}
}

// refreshStaleDocumentGit triggers lazy gutter and blame refreshes for a document that became
// visible after being marked stale while in a background tab.
func (a *App) refreshStaleDocumentGit(p *project, d *document) {
	if p == nil || d == nil {
		return
	}
	if d.gutter.stale {
		a.refreshGitGutter(p, d)
	}
	if d.blame.stale {
		a.refreshInlineBlame(p, d)
	}
	if d.annotate.active && d.annotate.stale {
		a.refreshBlameAnnotate(p, d, true)
	}
}

// focusDocument asks for the keyboard to go to document id as soon as it is painted.
func (a *App) focusDocument(id int) { a.focus = focusTarget{doc: id} }

// saveDocument serializes writes for a document. A repeated request is coalesced,
// and close waiters resume only after the latest editor contents are persisted.
func (a *App) saveDocument(p *project, id int) {
	a.saveUserDocument(p, id, nil)
}

// Consent travels only with the save that asked for it. A failed, cancelled
// or empty save must not leave a later writer permission to update all links.
func (a *App) saveUserDocument(p *project, id int, consent *documentio.HardLinkConsent) {
	if d := p.docs.find(id); d != nil && d.custom.detachedInput == nil {
		if v := d.custom.view; v != nil && v.native != nil && v.native.native != nil {
			a.saveCustomEditor(p, d, v, saveUser, consent)
			return
		}
	}
	a.saveAfterEditor(p, id, saveUser, false, consent)
}

// saveMode says who asked for a save.
type saveMode int

const (
	// saveUser is the user's Save, which may ask how to write a hard-linked file.
	saveUser saveMode = iota
	// saveAuto is auto-save, which never overwrites a conflict, recreates a deleted file or
	// asks about a hard link.
	saveAuto
	// savePlugin is a plugin's documents/save (pluginfilechanges.go). It never asks the user
	// anything: its caller refused conflicts before, and a hard link fails it.
	savePlugin
)

// saveActor is who local history says saved d in mode: the user, auto-save, or the plugin
// that asked for it, or nil when that plugin is not known.
func saveActor(d *document, mode saveMode) *core.HistoryActor {
	switch mode {
	case saveAuto:
		return historyByAutoSave
	case savePlugin:
		return historyByPlugin(d.pluginSaver)
	}
	return historyByUser
}

// saveDocumentMode is saveDocument for whoever mode names.
func (a *App) saveDocumentMode(p *project, id int, mode saveMode) {
	a.saveAfterEditor(p, id, mode, false, nil)
}

// Recheck disk guards after asynchronous input, keeping the original
// mode so auto-save cannot ask for consent or overwrite a conflict.
func (a *App) saveAfterEditor(p *project, id int, mode saveMode, ready bool, consent *documentio.HardLinkConsent) {
	auto := mode == saveAuto
	d := p.docs.find(id)
	if d == nil || d.virtual {
		return
	}
	if d.custom.detachedInput != nil {
		switch mode {
		case saveUser:
			a.customEditorSaveFailed(d, errEditorConflict)
		case savePlugin:
			a.finishSaveWaiters(d, errEditorConflict)
		}
		return
	}
	if d.recoveredConflict {
		if !auto {
			a.saveFailed(d.id, d.view.Revision(), d.name, documentio.ErrConflict)
		}
		return
	}
	if d.scratch {
		if !auto {
			a.saveScratchAs(p, d)
		}
		return
	}
	if auto && (d.conflicted || d.recreateMissing || d.linkedAutoSaveOff) {
		return
	}
	if v := d.custom.view; auto && !ready && v != nil && v.save != nil {
		// A hidden editor may never draw again. Give calls received after
		// the current boundary another chance to deliver their replies.
		v.save.again = true
		return
	}
	if v := d.custom.view; mode != saveUser && v.busy() {
		if mode == savePlugin {
			a.finishSaveWaiters(d, errEditorConflict)
		} else if v.canRetryAutoSave() && d.dirtySnapshot() {
			// Losing focus may cancel the timer just as a write is
			// applied. Retry once the pending response or IME settles.
			a.scheduleAutoSave(p, d)
		}
		return
	}
	if d.view.IsComposing() {
		a.saveFailed(id, d.view.Revision(), d.name, errComposing)
		return
	}
	if v := d.custom.view; auto && !ready && v != nil && v.native != nil && v.native.native != nil {
		// Even if the current disk write leaves the buffer clean, the
		// view can still owe the host another edit.
		a.saveCustomEditor(p, d, v, saveAuto, nil)
		return
	}
	if d.saving {
		d.saveAgain = true
		return
	}
	if !d.dirtySnapshot() {
		return
	}
	// A large document is written from its rope and compared with the disk as the file is
	// read (large_documents.go); any other is written from a copy of its text.
	large := d.large
	text, saved := d.view.TextSnapshot(), d.view.SavedSnapshot()
	var data, expected, before []byte
	if !large {
		data, _ = d.view.Text()
		expected = d.expectedDiskBytes()
		before = append([]byte(nil), d.view.SavedBytes()...)
	}
	path, name, revision := d.path, d.name, d.view.Revision()
	// A large document that is not plain UTF-8 is encoded by Core as it is written, and its
	// file is compared by its identity (large_document_encoding.go).
	var encoded *encodedRope
	var largeDisk *largeIdentity
	if large {
		largeDisk = largeIdentityOf(d.diskBytes)
		if d.needsCodec() {
			kernel, _ := a.kernel.(editorKernel)
			encoded = &encodedRope{kernel: kernel, text: text, encoding: d.encodingID(), bom: d.hasBOM}
		}
	}
	write := a.documentWriter
	if len(data) > 16<<20 {
		budget := int64(a.searchPreferences.MaximumFileBytes)
		write = func(path string, data, expected []byte) error {
			return documentio.WriteGuardedLimit(path, data, expected, budget)
		}
	}
	writeLinked := a.documentLinkedWriter
	create := a.documentCreator
	missing := d.recreateMissing
	d.saving = true
	actor := saveActor(d, mode)
	remote := a.remoteDocuments(p)
	wantBuildStamp := remote == nil && p.isBuildMarkerFile(path)
	a.background(p, 0, func(ctx context.Context) func(*App) {
		var err error
		bytesOut := data
		if large {
			var out documentio.Text = text
			var held documentio.Baseline = saved
			limit := int64(largeDocumentMaxBytes)
			if largeDisk != nil {
				held = largeDisk
			}
			if encoded != nil {
				encoded.ctx = ctx
				out = encoded
				// The most the text can take, encoded.
				limit = 2*limit + 4
				switch {
				case encoded.kernel == nil:
					err = errors.New("encoding is not available")
				case consent != nil && consent.Mode == documentio.HardLinkUpdateShared:
					err = encoded.check()
				}
			}
			switch {
			case err != nil:
			case missing:
				err = documentio.WriteMissingText(path, out, limit)
			default:
				err = documentio.WriteGuardedText(path, out, held, consent, limit)
			}
			if err == nil && encoded != nil {
				bytesOut = encoded.written.bytes()
			}
		} else if bytesOut, err = a.encodeForSave(ctx, d, data); err == nil {
			switch {
			case remote != nil && missing:
				err = remote.create(ctx, path, bytesOut)
			case remote != nil:
				// The host replaces the file as its own, so a remote save never asks about
				// hard links.
				err = remote.save(ctx, path, bytesOut, expected)
			case missing:
				err = create(path, bytesOut)
			case consent != nil:
				err = writeLinked(path, bytesOut, expected, consent)
			default:
				err = write(path, bytesOut, expected)
			}
		}
		var savedBuildStamp buildFileStamp
		var hasBuildStamp bool
		var buildStampErr error
		if err == nil && wantBuildStamp {
			savedBuildStamp, hasBuildStamp, buildStampErr = fingerprintBuildMarkerFile(path)
		}
		return func(a *App) {
			d.saving = false
			defer a.scheduleDocumentChecks(p)
			if err != nil {
				d.custom.view.cancelSave()
				d.saveAgain = false
				a.finishSaveWaiters(d, err)
				var required *documentio.HardLinkRequired
				if errors.As(err, &required) {
					if mode == savePlugin && len(d.closeWaiters) == 0 {
						return // Only the user may choose how a hard-linked file is written.
					}
					a.hardLinkSaveRequired(p, d, required.Identity, auto && len(d.closeWaiters) == 0)
					return
				}
				if _, unmappable := core.IsEncodingUnmappable(err); unmappable && d.encodingChanged {
					// The reason names the encoding that failed, so it is shown first.
					a.saveFailed(id, revision, name, err)
					d.revertEncodingChoice()
					waiters := d.closeWaiters
					d.closeWaiters = nil
					for _, done := range waiters {
						done(false)
					}
					return
				}
				if missing {
					// Restore the last observed deletion so a failed recreation still offers
					// a way to discard the buffer. The fresh check updates that observation.
					d.recreateMissing = false
					d.conflicted, d.conflictMissing = true, true
					d.conflictGeneration++
				}
				if missing || errors.Is(err, documentio.ErrConflict) {
					d.checkPending = true
				}
				a.saveFailed(id, revision, name, err)
				waiters := d.closeWaiters
				d.closeWaiters = nil
				for _, done := range waiters {
					done(false)
				}
				return
			}
			d.view.MarkSaved(text)
			a.flushCheckpoint(p, d, false)
			a.reloadDiffsOfPath(p, path)
			if !large {
				a.recordLocalHistory(p, path, "save", historyTexts{before: before, after: data}, actor)
			}
			d.encodingChanged, d.previousEncoding = false, nil
			if d.needsCodec() {
				d.diskBytes = bytesOut
			} else {
				d.diskBytes = nil
			}
			d.recreateMissing = false
			// A file saved as its own is no longer linked; one written through its links still is.
			d.linkedAutoSaveOff = consent != nil && consent.Mode == documentio.HardLinkUpdateShared
			d.savedRevision = revision
			a.clearDocumentConflict(d)
			a.syncDocumentSaved(p, d, data)
			a.refreshGitGutter(p, d)
			a.refreshInlineBlame(p, d)
			a.refreshBlameAnnotate(p, d, true)
			if buildStampErr != nil {
				a.backgroundFailed("build_marker_watch", buildStampErr)
			}
			a.reloadBuildForSavedFileWithStamp(p, path, savedBuildStamp, hasBuildStamp)
			if rel, relErr := filepath.Rel(p.root, path); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				a.refreshIndexingForChangedFiles(p, []string{filepath.ToSlash(rel)})
			}
			if v := d.custom.view; v != nil && v.save != nil && v.save.prior != nil {
				close(v.save.prior)
				// A native callback can be waiting for documents/save. Settle
				// that write before asking the callback for its next snapshot.
				if d.dirtySnapshot() || v.composing() || d.view.IsComposing() {
					a.finishSaveWaiters(d, errEditorBusy)
				} else {
					a.finishSaveWaiters(d, nil)
				}
				return // Only the native save owns the close waiters.
			}
			if d.view.IsComposing() && d.dirty() && len(d.saveWaiters) > 0 {
				// The text typed during the write is not settled; a plugin's save fails as busy.
				a.finishSaveWaiters(d, errComposing)
			}
			if d.view.IsComposing() && len(d.closeWaiters) > 0 {
				a.saveFailed(id, d.view.Revision(), name, errComposing)
				waiters := d.closeWaiters
				d.closeWaiters = nil
				d.saveAgain = false
				for _, done := range waiters {
					done(false)
				}
				return
			}
			if (d.saveAgain || len(d.closeWaiters) > 0 || len(d.saveWaiters) > 0) && d.dirty() {
				// Only a plugin waiting keeps the next write a plugin's, which asks nothing.
				user := d.saveAgain || len(d.closeWaiters) > 0
				d.saveAgain = false
				if user {
					a.saveDocument(p, id)
				} else {
					a.saveDocumentMode(p, id, savePlugin)
				}
				return
			}
			d.saveAgain = false
			a.finishDocumentSave(d, nil)
		}
	})
}

func (a *App) finishDocumentSave(d *document, err error) {
	a.finishSaveWaiters(d, err)
	waiters := d.closeWaiters
	d.closeWaiters = nil
	for _, done := range waiters {
		done(err == nil)
	}
}

// saveBeforeClose waits asynchronously for any in-flight save and the latest edits.
func (a *App) saveBeforeClose(p *project, d *document, done func(bool)) {
	if d.virtual {
		done(true)
		return
	}
	if d.recoveredConflict {
		done(false)
		return
	}
	if d.view.IsComposing() || d.custom.view.composing() {
		a.saveFailed(d.id, d.view.Revision(), d.name, errComposing)
		done(false)
		return
	}
	if d.scratch {
		if d.saving {
			d.closeWaiters = append(d.closeWaiters, done)
			return
		}
		a.flushCheckpoint(p, d, false)
		done(true)
		return
	}
	// Even a clean native tab may have its first input queued in the
	// view, before any backend request has reached the workbench.
	v := d.custom.view
	native := v != nil && v.native != nil && v.native.native != nil
	if !d.saving && !d.dirty() && !native {
		a.checkBeforeClose(p, d, done)
		return
	}
	d.closeWaiters = append(d.closeWaiters, func(ok bool) {
		if !ok {
			done(false)
			return
		}
		a.checkBeforeClose(p, d, done)
	})
	// Even during a disk write or an earlier drain, Close needs its
	// own boundary for input received since the previous Save.
	if native || !d.saving {
		a.saveDocument(p, d.id)
	}
}

// A user closing a tab can start another save if input arrives during
// the disk check. A plugin close must never inherit that permission.
func (a *App) checkBeforeClose(p *project, d *document, done func(bool)) {
	a.checkDiskForClose(p, d, func(ok bool) {
		if !ok || d.virtual || !d.hasUnsettledEdits() {
			done(ok)
			return
		}
		if d.checkFailed {
			done(false)
			return
		}
		a.saveBeforeClose(p, d, done)
	})
}

// Make a fresh bounded disk check even if the watcher has not yet
// delivered an external deletion. Wait for queued checks to settle.
func (a *App) checkDiskForClose(p *project, d *document, done func(bool)) {
	d.checkWaiters = append(d.checkWaiters, done)
	d.checkPending = true
	a.scheduleDocumentChecks(p)
}

// saveFailed logs that document id could not be saved at revision and shows that the file
// name was not saved.
func (a *App) saveFailed(id, revision int, name string, err error) {
	a.emit(documentFailedLevel, documentEventSaveFailed, documentSaveFields(id, revision, err))
	reason := a.documentReason(err)
	switch {
	case func() bool { _, ok := core.IsEncodingUnmappable(err); return ok }():
		reason = i18n.SharedFormat(a.language(), "desktop.encoding.unmappable", map[string]string{"encoding": a.saveEncodingName(id)})
	case errors.Is(err, errComposing):
		reason = i18n.Shared(a.language(), "editor.completeInputBeforeSaving")
	case errors.Is(err, documentio.ErrTooLarge):
		reason = i18n.Shared(a.language(), "editor.fileTooLargeToSave")
	case errors.Is(err, documentio.ErrUnsupported):
		reason = i18n.Shared(a.language(), "editor.guardedSaveUnavailable")
	case errors.Is(err, documentio.ErrNotRegular):
		reason = i18n.Shared(a.language(), "document.fileAccess.onlyRegularFilesCanBeOpenedAsTextDevicesSocketsAndNamedPipesAreNotSupported")
	case errors.Is(err, documentio.ErrConflict):
		reason = i18n.Shared(a.language(), "editor.externalConflict")
	case errors.Is(err, documentio.ErrHardLinkChanged):
		reason = i18n.Shared(a.language(), "document.fileAccess.theFileOrItsHardLinksChangedWhileSavingYourEditsAreStillUnsavedCheckTheFileAndSaveAgain")
	case errors.Is(err, documentio.ErrInPlaceWriteFailed):
		reason = i18n.Shared(a.language(), "document.fileAccess.theSharedFileCouldNotBeFullySavedAllHardLinksMayContainPartialChangesYourEditorContentsAreRetainedCheckTheFileBeforeRetrying")
	case errors.Is(err, documentio.ErrHardLink):
		reason = i18n.Shared(a.language(), "editor.hardLinkSaveUnavailable")
	case errors.Is(err, documentio.ErrSymbolicLink):
		reason = i18n.Shared(a.language(), "document.fileAccess.openTheTargetFileDirectlySymbolicLinkEditingIsNotSupportedByThisFileAdapter")
	}
	a.notifyError(a.text.Editor.SaveFailed(name, reason))
}

// documentSaveFields are the fields of editor.document.save_failed for document id, whose
// text was at revision when it was written.
func documentSaveFields(id, revision int, err error) map[string]any {
	fields := core.LogErrorFields(documentLogError(err))
	fields["document"] = strconv.Itoa(id)
	fields["revision"] = revision
	fields["stage"] = documentSaveStage
	return fields
}

// closeDocument keeps the tab and its contents alive until its last save succeeds.
func (a *App) closeDocument(p *project, id int) {
	d := p.docs.find(id)
	if d == nil {
		return
	}
	a.saveBeforeClose(p, d, func(ok bool) {
		if !ok || a.project != p || p.docs.find(id) != d {
			return
		}
		a.removeDocument(p, d)
	})
}

// removeDocument takes a tab away without asking about its text. The caller has saved it or
// decided that it is going away: deleting its file, for one.
func (a *App) removeDocument(p *project, d *document) {
	if s := a.markdownEditing; s != nil && s.doc == d {
		a.markdownEditing = nil
	}
	a.clearMarkdownStatsFor(d)
	if a.semantics.symbolHighlights.key.document == d {
		a.clearSymbolHighlights()
	}
	a.closePreviewsOfDocument(d)
	d.find.dispose()
	d.cancelAutoSave()
	a.flushCheckpoint(p, d, false)
	delete(p.docs.hostWrites.written, d.path)
	member := documentMember(d.id)
	g := p.terms.bench.GroupOf(member)
	if g == nil {
		// A document without a tab is released with nothing to close, once it is saved.
		if d.tabless && !d.dirty() {
			d.gutter.cancelPending()
			d.cancelEditorActions()
			a.invalidateEditorActions(d)
			d.folds.release(a)
			if d.markdown != nil {
				d.markdown.cancelImages()
			}
			a.semanticTokensDropped(d)
			a.dropPluginDecorations(d)
			a.clearDocumentInlayHints(d)
			a.clearDocumentDocComments(d)
			d.closeEditorView()
			p.docs.list = slices.DeleteFunc(p.docs.list, func(x *document) bool { return x.id == d.id })
			// The preview's language features may have opened it in a server.
			a.closeDocumentInSession(p, d)
			d.abortPendingChecks()
		}
		return
	}
	group := g.ID
	if !a.reduceTerminals(p, p.terms.bench, core.CloseEditor(group, member, emptyPolicy(group), core.SelectAdjacent)) {
		return
	}
	d.gutter.cancelPending()
	d.cancelEditorActions()
	a.invalidateEditorActions(d)
	d.folds.release(a)
	if d.markdown != nil {
		d.markdown.cancelImages()
	}
	a.semanticTokensDropped(d)
	a.dropPluginDecorations(d)
	a.clearDocumentInlayHints(d)
	a.clearDocumentDocComments(d)
	d.closeEditorView()
	p.docs.list = slices.DeleteFunc(p.docs.list, func(x *document) bool { return x.id == d.id })
	a.unwatchDocument(p, d)
	a.closeDocumentInSession(p, d)
	a.releaseFileMenuDiffDocument(p, d.id)
	a.focusSelected(p, group)
	d.abortPendingChecks()
	a.refreshOpenFilesSearchIfActive(p)
}

// Removal can cancel a native save before it ever reaches the disk
// check. Detach both lists before callbacks can re-enter project close.
func (d *document) abortPendingChecks() {
	checks, saves := d.checkWaiters, d.closeWaiters
	d.checkWaiters, d.closeWaiters = nil, nil
	for _, done := range checks {
		done(false)
	}
	for _, done := range saves {
		done(false)
	}
}

// saveProjectDocuments drains writes and verifies each current document before closing.
func (a *App) saveProjectDocuments(p *project, done func(bool)) {
	a.saveProjectPass(p, make(map[int]int), done)
}

func (a *App) saveProjectPass(p *project, verified map[int]int, done func(bool)) {
	for _, d := range p.docs.list {
		if d.saving {
			a.saveBeforeClose(p, d, func(ok bool) {
				if !ok {
					done(false)
					return
				}
				verified[d.id] = d.view.Revision()
				a.saveProjectPass(p, verified, done)
			})
			return
		}
	}
	documents := make([]core.SaveBatchDocument, 0, len(p.docs.list))
	for _, d := range p.docs.list {
		documents = append(documents, core.SaveBatchDocument{ID: documentMember(d.id), Dirty: !d.scratch && (d.dirty() || d.conflicted), ContentSynchronized: !d.view.IsComposing()})
	}
	// The save batch is planned from the documents' states alone, so it goes without a remote
	// workspace's binding, which Core refuses for a request with no remote adapter.
	ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
	plan, err := a.kernel.PlanDocumentSaveBatch(ctx, documents)
	cancel()
	if err != nil {
		a.operationFailed("document_save_batch", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		done(false)
		return
	}
	var d *document
	if len(plan.Members) > 0 {
		id, valid := memberDocument(plan.Members[0])
		d = p.docs.find(id)
		if !valid || d == nil {
			done(false)
			return
		}
	} else {
		for _, candidate := range p.docs.list {
			if candidate.virtual {
				continue
			}
			// While another tab was being saved, a verified editor may
			// have received input that has not advanced its revision yet.
			revision, ok := verified[candidate.id]
			if !ok || revision != candidate.view.Revision() || candidate.checkPending || candidate.checking ||
				(!candidate.scratch && candidate.hasUnsettledEdits()) {
				d = candidate
				break
			}
		}
		if d == nil {
			ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
			decision, err := a.kernel.ReduceDocumentSaveBatch(ctx, plan.Members, nil, documents)
			cancel()
			if err != nil {
				a.operationFailed("document_save_batch", err)
				a.notifyError(a.text.Errors.Core(err.Error()))
				done(false)
				return
			}
			done(decision.Status == core.SaveBatchSaved)
			return
		}
	}
	a.saveBeforeClose(p, d, func(ok bool) {
		if !ok {
			done(false)
			return
		}
		verified[d.id] = d.view.Revision()
		a.saveProjectPass(p, verified, done)
	})
}

// closeDocuments releases views after their saves have completed.
func (a *App) closeDocuments(p *project) {
	a.clearSymbolHighlights()
	for _, watch := range p.docs.watches {
		watch.close()
	}
	for _, d := range p.docs.list {
		a.clearMarkdownStatsFor(d)
		a.closePreviewsOfDocument(d)
		if d.markdown != nil {
			d.markdown.cancelImages()
		}
		d.gutter.cancelPending()
		d.cancelEditorActions()
		a.invalidateEditorActions(d)
		d.folds.release(a)
		a.semanticTokensDropped(d)
		a.flushCheckpoint(p, d, false)
		d.find.dispose()
		d.cancelAutoSave()
		a.dropPluginDecorations(d)
		a.clearDocumentInlayHints(d)
		a.clearDocumentDocComments(d)
		d.closeEditorView()
		d.abortPendingChecks()
	}
	p.docs = documentSet{}
}

// editorLook is the editor's colors for the frame being painted, in the workbench theme
// with the terminal's caret and selection colors. The minimap's button is a quiet button on
// the panel's ground.
func (a *App) editorLook() editorview.Look {
	terminal := bootstrapTerminalLook(a.colors)
	line := a.colors.Hover
	line.Alpha *= 0.6
	bar := a.colors.Subtle
	bar.Alpha *= 0.45
	look := editorview.Look{
		Dark:         a.colors.Dark,
		Background:   a.colors.Editor,
		Foreground:   a.colors.Text,
		Subtle:       a.colors.Subtle,
		CurrentLine:  line,
		Selection:    terminal.Selection,
		Caret:        terminal.Cursor,
		Scrollbar:    bar,
		Button:       a.colors.Panel,
		ButtonHover:  a.colors.Hover,
		ButtonBorder: a.theme.Border,
		// Git change markers use the palette's gutter tokens, the lighter marks IDEA draws
		// beside a changed line, so they match the change list without shouting.
		GutterAdded:    a.colors.GutterAdded,
		GutterModified: a.colors.GutterModified,
		GutterDeleted:  a.colors.GutterDeleted,
		// Breakpoints use the palette's danger red and log points its warning amber, the
		// colors the Debug tool window marks them with.
		Breakpoint: a.theme.Danger,
		LogPoint:   a.colors.Warning,
	}
	if s := a.themes.rendered; s != nil {
		look.Syntax = s.Syntax
		// Only implicit surfaces let the wallpaper through. An inherited
		// background or a saved picker value is as explicit as the leaf's.
		origin := s.Slot.Origins["editor.background"]
		if !a.backdropShown() || origin == "theme" || origin == "inherited" || origin == "global" || origin == "scoped" {
			look.Background = s.Color("editor.background", look.Background)
		}
		look.Foreground = s.Color("editor.foreground", look.Foreground)
		look.CurrentLine = s.Color("editor.currentLine", look.CurrentLine)
		look.Scrollbar = s.Color("editor.scrollbar", look.Scrollbar)
		look.Caret = s.Color("editor.cursor", look.Caret)
		look.Selection = s.Color("editor.selection", look.Selection)
	}
	return look
}

// editorMessages is the words the editors give assistive technology for their parts.
func (a *App) editorMessages() editorview.Messages {
	words := &a.text.Editor
	return editorview.Messages{
		Minimap:             words.Minimap,
		HideMinimap:         words.HideMinimap,
		ShowMinimap:         words.ShowMinimap,
		VerticalScrollbar:   words.VerticalScrollbar,
		HorizontalScrollbar: words.HorizontalScrollbar,
		VimNormal:           words.VimNormal,
		VimInsert:           words.VimInsert,
		VimReplace:          words.VimReplace,
		VimVisual:           words.VimVisual,
		VimVisualLine:       words.VimVisualLine,
		VimUnknown:          words.VimUnknown,
		VimNotFound:         words.VimNotFound,
	}
}

// toggleMinimap hides the minimap of every editor, or shows it again, for a click on the button
// beside it. The choice is written to the settings once the paint is over, as writing a file
// must not hold up the frame.
func (a *App) toggleMinimap(canvas *gfx.Canvas) {
	a.settings.HideMinimap = !a.settings.HideMinimap
	canvas.AfterPaint(a.saveSettings)
}

// focusedDocument is the open project's document whose text owns the hit id, and nil when
// none does.
func (a *App) focusedDocument(id gfx.ID) *editorview.View {
	p := a.project
	if p == nil {
		return nil
	}
	for _, d := range p.docs.list {
		if d.view.Owns(id) {
			return d.view
		}
	}
	return nil
}

// caretView is the view whose caret, selection and geometry the language features follow: the
// preview the user last worked in, or the document's own editor. Both show the same text, so a
// position or an offset is the same in either; the document's own view keeps the revision.
func (d *document) caretView() *editorview.View {
	if d.lens != nil {
		return d.lens
	}
	return d.view
}

func (d *document) closeEditorView() {
	d.custom.close()
	d.gitConflicts.dispose()
	if d.markerCancel != nil {
		d.markerCancel()
		d.markerCancel = nil
	}
	d.view.Close()
}
