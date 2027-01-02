// Package editorview is the code editor's view of one document: it paints the text with its
// syntax colors, the line numbers, the caret and the selection, and edits the text with the
// keyboard, the pointer and the platform's text input.
//
// The text is a rope, which is persistent: an edit makes a new rope and leaves the old one
// whole, so undo keeps the ropes an edit replaced instead of a record of the change. Positions
// are byte offsets into the text.
package editorview

import (
	"context"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

const (
	// tabSize is how many columns a tab character advances to the next stop.
	tabSize = 4
	// undoLimit bounds how many steps undo keeps.
	undoLimit = 1000
	// blinkPeriod is how long the caret stays on, and then off, while it blinks.
	blinkPeriod = 530 * time.Millisecond
)

// Config is what a view needs from its window.
type Config struct {
	// HitID is the view's hit, which takes the keyboard focus.
	HitID gfx.ID
	// Label names the view for assistive technology: the file's name.
	Label string
	// Content is the document as it was read, made by Prepare on a worker: building its rope
	// and measuring its lines take time in proportion to the file, which the window thread
	// must not spend.
	Content Content
	// Syntax colors the text; nil shows it in one color.
	Syntax *syntax.Syntax
	// Notify wakes the window when the background highlighter has colored lines anew.
	Notify func()
	// Save asks the window to write the text out, for the save chord.
	Save func()
	// OnEdit reports every replacement made to the view, for a language
	// server's versioned document synchronization, except the text ShowContent
	// puts in, which no one edited. It runs on the view's thread and must not block.
	OnEdit func(Edit)
	// MinimapID is the minimap's hit and MinimapToggleID the button beside it that hides and
	// shows it; VerticalBarID and HorizontalBarID are the tracks of the scrollbars. The window
	// owns what the toggle does: it asks canvas.Clicked of MinimapToggleID and calls
	// SetMinimap. A zero ID leaves the part out of the hits, and the bar or the minimap does
	// not take the pointer.
	MinimapID, MinimapToggleID     gfx.ID
	VerticalBarID, HorizontalBarID gfx.ID
}

// Edit is one replaced range of the document. Start and End are zero-based LSP
// lines and UTF-16 columns in the text before the replacement; Text is the
// replacement text.
type Edit struct {
	StartLine   int
	StartColumn int
	EndLine     int
	EndColumn   int
	Text        string
}

// Messages are the words the view gives assistive technology for its parts.
type Messages struct {
	// Minimap names the minimap, and HideMinimap and ShowMinimap the button that hides it and
	// shows it again.
	Minimap, HideMinimap, ShowMinimap string
	// VerticalScrollbar and HorizontalScrollbar name the scrollbars.
	VerticalScrollbar, HorizontalScrollbar string
	// VimNormal, VimInsert, VimReplace, VimVisual and VimVisualLine name the Vim modes in the status bar.
	VimNormal, VimInsert, VimReplace, VimVisual, VimVisualLine string
	// VimUnknown names a command line the Vim mode does not know, and VimNotFound a pattern that
	// no line has; each takes the text of the command or pattern.
	VimUnknown, VimNotFound func(string) string
}

// Look is the view's colors for the frame being painted.
type Look struct {
	// Syntax is an immutable theme compiled on the preferences worker.
	Syntax *syntax.Theme
	Dark   bool
	// Background is the editor's ground, Foreground its plain text and Subtle the line
	// numbers.
	Background, Foreground, Subtle gfx.Color
	// CurrentLine is the band behind the caret's line, Selection the selected text's ground
	// and Caret the caret.
	CurrentLine, Selection, Caret gfx.Color
	// Scrollbar is the thumb of the scrollbars.
	Scrollbar gfx.Color
	// Button is the ground of the button that hides and shows the minimap, ButtonHover its
	// ground under the pointer and ButtonBorder its edge.
	Button, ButtonHover, ButtonBorder gfx.Color
	// GutterAdded, GutterModified and GutterDeleted color the gutter decorations (see
	// gutter.go); a color left transparent takes a default.
	GutterAdded, GutterModified, GutterDeleted gfx.Color
	// Breakpoint and LogPoint color the debugger's breakpoints in the gutter (see
	// breakpoints.go); a color left transparent takes a default.
	Breakpoint, LogPoint gfx.Color
}

// snapshot is the text and the selection before or after an edit, as undo restores them.
type snapshot struct {
	text            rope.Rope
	anchor, caret   int
	extra           []span
	scrollX, scroll float32
	// widest is the view's widest at the time, no less than the widest line of text, so undo
	// restores the scroll range without measuring the document again.
	widest  int
	stateID uint64
	pushed  int
}

// editKind says how an edit merges with the one before it into one undo step.
type editKind uint8

const (
	editOther editKind = iota
	editTyping
	editDeleting
)

// View is the editor of one document.
type View struct {
	cfg Config

	text rope.Rope
	// saved is the text as it was last read or written, and dirty says the text differs
	// from it.
	saved rope.Rope
	dirty bool
	// revision counts the changes to the text since the file was read, undo and redo
	// included.
	revision    int
	stateID     uint64
	nextStateID uint64
	// readOnly makes every change a no-op; see SetReadOnly.
	readOnly bool
	// extra holds ordered, disjoint selections beyond the primary one. It
	// may borrow the last occurrence search's ranges (multicaret.go).
	extra       []span
	occurrences occurrenceSet
	// multiEdit says eachCaret is running, multiBefore is the state its undo step goes
	// back to and multiUndo whether that step was recorded. extraCells is paint scratch.
	multiEdit   bool
	multiUndo   bool
	multiBefore snapshot
	extraCells  [][2]int
	// columnDrag says the drag selects a column (Alt); columnStart is where it started.
	columnDrag  bool
	columnStart [2]float32
	// remoteNoUndo makes the edit ApplyEdit makes leave the undo history alone (remote.go).
	remoteNoUndo bool
	// hoverFold says the pointer is on a band of a fold row (SetHoverBand): hoverLine is the row,
	// hoverBand its band, and the pointer turns to a hand over the view.
	hoverFold bool
	hoverLine int
	hoverBand int
	// anchor and caret are the ends of the selection; they are equal when nothing is
	// selected. goal is the column, in cells, that up and down keep to; -1 is the caret's.
	anchor, caret                                      int
	goal                                               int
	goalX                                              float32
	caretUTF16Text                                     rope.Rope
	caretUTF16Offset, caretUTF16Line, caretUTF16Column int
	caretUTF16Valid                                    bool
	undo, redo                                         []snapshot
	history                                            historyBudget
	// cursorUndo and cursorRedo hold the selections keyboard moves left, newest last.
	// cursorPending says Undo should restore a selection before undoing text, and
	// cursorRedoPending says Redo should restore a selection before redoing text.
	cursorUndo, cursorRedo           []cursorSpot
	cursorPending, cursorRedoPending bool
	// lastKind and lastEnd say what the last edit was and where it left the caret, so that
	// typing on goes into the same undo step.
	lastKind editKind
	lastEnd  int
	// indentUnit is what Tab inserts: a tab in a file indented with tabs, spaces otherwise.
	indentUnit string
	// widest is the most cells any line takes, for the horizontal scroll range. It only grows
	// while the view is open.
	widest int
	// caretLine is the cells of the line the last edit left the caret on, while that line has no
	// tab; see lineCells.
	caretLine lineCells
	// markers are diagnostics projected into display cells and grouped by line. They are the view's only
	// knowledge of a language server: the text and the caret never depend on them.
	markers map[int][]Marker
	// Diagnostic glyphs are view-local and bounded; Viva reuses their immutable meshes.
	markerWaves        map[markerWaveKey]gfx.Icon
	markerWaveCommands int
	// links are the document links the view can underline on hover; hovered is the one the pointer is
	// over while the link modifier is held, or nil.
	links   []Link
	hovered *Link
	// Inline hints are prepared from one revision. Runs are styled into
	// scratch space before each draw without mutating worker results.
	inlay     inlayState
	inlayRuns []gfx.TextRun

	hl              *syntax.Highlighter
	theme           *syntax.Theme
	publishedTheme  *syntax.Theme
	highlightRanges []syntax.LineRange
	// themeDark and themeFG are what theme was built for.
	themeDark bool
	themeFG   gfx.Color

	// wrap says soft wrapping is on, and wrapCols is the columns the last paint wrapped the text
	// at, 0 when it did not. wraps keeps every line's rows at wrapCols and finds where each
	// line's first row is; it is empty until the rows are asked for. rowCache keeps the rows of
	// the lines painted lately. See wrap.go and wrap_index.go.
	wrap     bool
	wrapCols int
	wraps    wrapIndex
	// settleRead is how much text the paint under way broke into rows for lines out of view.
	settleRead int
	// lineSpans keeps where the lines the view read last begin and end (longline.go).
	lineSpans spanCache
	// wrapsMade says the index was made since a frame last counted rows out of view.
	wrapsMade bool
	// rowsJob counts the rows of a large wrapped document on workers; nil while none does.
	// rowsCalm is how many frames went by since the last one was dropped (wrap_rows_job.go).
	rowsJob  *rowsJob
	rowsCalm int
	rowCache map[int][]wrapRow
	rowBuf   []wrapRow

	// minimap says the window wants the minimap shown; a view too narrow for it leaves it out.
	// See minimap.go.
	minimap bool
	mm      minimapState
	// hlGen counts the highlighter's reports of lines colored anew, from its goroutine, so
	// the minimap knows its colors are stale.
	hlGen atomic.Uint64
	// hlLines is the lines those reports were about since the minimap last took them in.
	hlLines             changedLines
	words               Messages
	presentation        Presentation
	writing             writingState
	whitespaceColor     gfx.Color
	searchRanges        []Range
	searchRevision      int
	indentGuideColors   []gfx.Color
	indentGuideScopes   []indentScopeGuide
	indentGuideRevision int
	indentGuideActive   fallbackIndentGuide
	sticky              stickyState
	symbolRanges        []Range
	symbolRevision      int
	symbolSelection     Range
	bracketMatches      []BracketMatch
	bracketRevision     int
	clickedBracket      bracketClick

	// font is the font the view draws with, normalized; see SetFont. The cell size and line height
	// below are measured from it at each paint.
	font Font
	// scroll and scrollX are how far the text is scrolled, in pixels.
	scroll, scrollX float32
	wheel           wheelMotion
	// The window canvas supplies the event time between paints, even after a long idle.
	wheelCanvas *gfx.Canvas
	// reveal asks the next paint to scroll the caret into view.
	reveal bool
	// The geometry of the last paint, which the pointer and the text input use. textRight is
	// where the text ends: at the minimap while it shows, else at the view's right edge.
	area                gfx.Rect
	textLeft, textRight float32
	cellW, cellH        float32
	lineH               float32
	painted, focused    bool

	dragging bool
	// dragUnit is what a drag selects by: 1 characters, 2 words, 3 lines; dragFrom and
	// dragTo are the unit the drag started on.
	dragUnit         int
	dragFrom, dragTo int
	// grip is the scrollbar thumb or the minimap slider a press holds, and the last paint's
	// scrollbars; edgeHot says the pointer is near the right edge, which shows the button
	// that brings the minimap back. See scrollbar.go.
	grip    grip
	bars    barLayout
	edgeHot bool

	preedit app.TextState
	input   app.TextInput
	// blinkFrom is when the caret last moved; it is solid for a period after.
	blinkFrom time.Duration
	clock     time.Duration

	tokens []syntax.Token
	runs   []gfx.TextRun
	// joined keeps the lines the rope had to copy to read while the text is at joinedRevision,
	// so a frame that shows one again does not copy it again, and joinedSize is their bytes.
	// See line in paint.go.
	joined         map[int]string
	joinedRevision int
	joinedSize     int
	// stops is the stops of the long lines read while the text is at stopsRevision, and parts
	// the parts of them painted while it is at partsRevision. See longline.go.
	stops         map[int]*lineStops
	stopsRevision int
	parts         map[partKey]part
	partsRevision int
	// numbers is the line numbers a paint puts in the gutter once the text is drawn, and
	// numberText their text.
	numbers []gutterNumber
	// gutter is what the host decorates the gutter and the line ends with.
	gutter gutterState
	// blame is the Git Blame annotation gutter column (blame_gutter.go).
	blame blameGutterState
	// fold is the code folding (fold.go).
	fold foldState
	// docs is native rendered doc comment blocks (docblocks.go).
	docs docBlocksState
	// iconX is where the per-line icon column starts and numbersRight where the line numbers'
	// column ends, set when the view paints.
	iconX        float32
	numbersRight float32
	numberText   lineNumbers
	// decor is the line highlights and labels a diff viewer sets, and the line it asked to
	// center. See diffdecor.go.
	decor decorState
	// snippet is the inserted snippet whose tab stops Tab visits, or nil (snippet_stops.go).
	snippet *snippetStops
	// vim is the Vim mode (vim.go); it is off until SetVimMode turns it on.
	vim vimState
}

// New makes the view of a document.
func New(cfg Config) *View {
	content := cfg.Content
	// The view keeps cfg for its hits and callbacks. It must not keep the text it opened with
	// alive once edits have replaced it.
	cfg.Content = Content{}
	text := content.text
	v := &View{cfg: cfg, text: text, saved: text, stateID: 1, nextStateID: 1, goal: -1, goalX: -1, indentUnit: content.indent, widest: content.widest, font: DefaultFont()}
	v.history.limit = historyByteLimit
	v.history.Move(rope.Rope{}, text)
	v.history.Move(rope.Rope{}, text)
	v.blame.clearHover()
	content.rows.take(v)
	if v.indentUnit == "" {
		// A zero Content is an empty document, which Prepare was not asked to measure.
		v.indentUnit = indentUnit(text)
	}
	notify := cfg.Notify
	v.hl = syntax.NewHighlighter(cfg.Syntax, text, syntax.HighlighterOptions{
		CollectCandidates: true,
		OnChange: func(first, last int) {
			v.hlLines.add(first, last)
			v.hlGen.Add(1)
			if notify != nil {
				notify()
			}
		},
	})
	return v
}

// Bind gives the view the identities a page's Control declared for it: hit is the Control's own,
// which takes the keyboard focus, and parts is its Handlers.Parts scope, whose parts are the
// minimap (0), the button beside it (1) and the vertical (2) and horizontal (3) scrollbars. The
// host calls it from the Control's draw callback, before Paint, so the view's own hits are the
// Control's parts and the page routes their events to the Control's handlers.
func (v *View) Bind(hit gfx.ID, parts gfx.Scope) {
	c := &v.cfg
	c.HitID = hit
	c.MinimapID, c.MinimapToggleID = parts.At(0), parts.At(1)
	c.VerticalBarID, c.HorizontalBarID = parts.At(2), parts.At(3)
	v.docs.linkScope = parts
}

// Owns reports whether id is one of the view's hits: the text, the minimap, its button or a
// scrollbar.
func (v *View) Owns(id gfx.ID) bool {
	if id.IsZero() {
		return false
	}
	c := &v.cfg
	return id == c.HitID || id == c.MinimapID || id == c.MinimapToggleID || id == c.VerticalBarID || id == c.HorizontalBarID || v.docBlockOwnsHit(id)
}

// SetMessages hands the view the words for its parts, each frame, so a change of language
// reaches it at once.
func (v *View) SetMessages(words Messages) { v.words = words }

// MarkerSeverity chooses the colour a marker is drawn in.
type MarkerSeverity uint8

const (
	// MarkerError is a problem that stops the code from working.
	MarkerError MarkerSeverity = iota + 1
	// MarkerWarning is a problem worth reading.
	MarkerWarning
	// MarkerInfo is a note the server chose to publish.
	MarkerInfo
)

// Marker is one diagnostic the view underlines.
//
// Line, Start and End are zero-based, and End counts UTF-16 code units within the
// line, which is the unit the language protocol reports.
type Marker struct {
	Line               int
	Start              int
	End                int
	Severity           MarkerSeverity
	byteStart, byteEnd int
}

// SetMarkers replaces the diagnostics the view underlines.
//
// A marker that covers no cell is dropped: an underline of zero width is invisible
// and would only cost paint time. Markers never affect the text, the caret or the
// selection, so a server cannot change what the document says.
func (v *View) SetMarkers(markers []Marker) {
	if len(markers) == 0 {
		v.markers = nil
		return
	}
	projected, _ := ProjectMarkers(context.Background(), v.text, markers)
	v.markers = projected.lines
}

// Close stops the view's background highlighter.
func (v *View) Close() {
	v.extra = nil
	v.occurrences = occurrenceSet{}
	v.clearHistory()
	v.wheelCanvas = nil
	v.dropRowsJob()
	dropMinimapPicture(v.mm.picture)
	v.mm.picture = nil
	v.hl.Close()
}

// SetSyntax replaces the view's syntax grammar and restarts highlighting on the current text.
func (v *View) SetSyntax(s *syntax.Syntax) {
	if v.hl != nil && v.hl.Syntax() == s {
		return
	}
	if v.hl != nil {
		v.hl.Close()
	}
	v.cfg.Syntax = s
	notify := v.cfg.Notify
	v.hl = syntax.NewHighlighter(s, v.text, syntax.HighlighterOptions{
		CollectCandidates: true,
		OnChange: func(first, last int) {
			v.hlLines.add(first, last)
			v.hlGen.Add(1)
			if notify != nil {
				notify()
			}
		},
	})
	v.hlLines.add(0, math.MaxInt)
	v.hlGen.Add(1)
	if notify != nil {
		notify()
	}
}

// IsComposing reports input method text that has not been committed to the document.
func (v *View) IsComposing() bool { return v.preedit.Composing }

// Dirty reports whether the text differs from the text last read or written.
func (v *View) Dirty() bool { return v.dirty }

// compare works out whether the text differs from the saved text, after it changed.
func (v *View) compare() {
	v.dirty = !v.text.Equal(v.saved)
}

// Revision counts the changes made to the text since the file was read, undo and redo
// included, so a failed save can be told apart from a later one.
func (v *View) Revision() int { return v.revision }

// textChanged invalidates positions tied to the previous text, including on undo.
func (v *View) textChanged() {
	v.revision++
	v.clearCursorHistory()
	v.occurrences = occurrenceSet{}
}

// StateID returns the monotonic identity of the view's current undo state.
func (v *View) StateID() uint64 { return v.stateID }

// RecordUndoCheckpoint pushes the current view state as an undoable step without altering text,
// so host metadata transitions (such as resolving a conflict block whose chosen text matches the
// current buffer text) can still be undone and redone.
func (v *View) RecordUndoCheckpoint() {
	if v.readOnly || v.preedit.Composing {
		return
	}
	v.pushUndo(v.snapshot())
	v.trimHistory()
	v.revision++
	v.lastKind = editOther
	if v.cfg.Notify != nil {
		v.cfg.Notify()
	}
}

// Text is the document's current content, and the rope it was taken from for MarkSaved.
func (v *View) Text() ([]byte, rope.Rope) { return v.text.Bytes(), v.text }

// Content is a document read and laid out away from the window thread: its rope, the indent it
// uses and its widest line. A view opens with it or reloads it. It never changes, so a read that
// has become stale may simply be dropped.
type Content struct {
	text   rope.Rope
	indent string
	widest int
	// rows is an index of the text's rows for the view that opens it; nil for a short text.
	rows *rowsSeed
	// base is the text the change was measured against, when it was prepared with one. change
	// is the replacement that turns base into text, as OnEdit reports it; changed is false when
	// the two are the same bytes.
	base    rope.Rope
	change  Edit
	changed bool
	hasBase bool
}

// Prepare makes the content of data, the bytes of a file as they were read. It takes time in
// proportion to data, so it runs on a worker, not on the window thread.
func Prepare(data []byte) Content {
	return PrepareText(rope.New(data))
}

// PrepareText is Prepare for a text that is a rope already, as one built while a large file was
// read a part at a time (rope.Builder): the text is measured but never copied.
func PrepareText(text rope.Rope) Content {
	return Content{text: text, indent: indentUnit(text), widest: widestOf(text), rows: seedRows(text)}
}

// measureShare is the least text one goroutine measures when the widest line of a whole text
// is found on several: a smaller text is measured on the calling goroutine alone.
const measureShare = 4 << 20

// widestOf is the most cells a line of text takes, as widestLine finds it. A large text is
// measured on several goroutines, each a run of lines of its own: the rope never changes, so
// they read it together. It runs on a worker, where a text is prepared.
func widestOf(text rope.Rope) int {
	lines := text.LineCount()
	workers := min(runtime.GOMAXPROCS(0), lines, text.Len()/measureShare)
	if workers < 2 {
		return widestLine(text, 0, lines-1)
	}
	widths := make([]int, workers)
	var running sync.WaitGroup
	for i := range workers {
		first, last := i*lines/workers, (i+1)*lines/workers-1
		running.Go(func() { widths[i] = widestLine(text, first, last) })
	}
	running.Wait()
	return slices.Max(widths)
}

// PrepareAgainst is Prepare for bytes that replace base, the text the view holds: it also finds
// the bytes that differ from base, so that applying the content on the window thread reports the
// change without reading the document. It runs on a worker with the snapshot base, which is
// immutable, so the view may move on meanwhile; the content then only applies to base's text.
func PrepareAgainst(base rope.Rope, data []byte) Content {
	return PrepareTextAgainst(base, rope.New(data))
}

// PrepareTextAgainst is PrepareAgainst for a text that is a rope already.
func PrepareTextAgainst(base, text rope.Rope) Content {
	return PrepareText(text).Against(base)
}

// Against is c with the bytes that differ from base, the text a view holds, found as
// PrepareAgainst finds them. It reads the two texts where they differ, so it runs on a worker.
func (c Content) Against(base rope.Rope) Content {
	start, baseEnd, end := rope.Diff(base, c.text)
	c.base, c.hasBase = base, true
	if start == baseEnd && start == end {
		return c
	}
	c.changed = true
	inserted, _ := c.text.Substring(start, end)
	c.change.Text = strings.Clone(inserted)
	c.change.StartLine, c.change.StartColumn = SnapshotUTF16(base, start)
	c.change.EndLine, c.change.EndColumn = SnapshotUTF16(base, baseEnd)
	return c
}

// SavedSnapshot returns an immutable baseline for background comparison.
func (v *View) SavedSnapshot() rope.Rope { return v.saved }

// HasSavedSnapshot reports whether a background read still uses the current baseline.
func (v *View) HasSavedSnapshot(snapshot rope.Rope) bool { return v.saved.Same(snapshot) }

// Reload installs an externally changed file only while no local edit or input-method
// composition needs protection. Undo retains the previous contents as a recovery path.
func (v *View) Reload(content Content) bool {
	if v.dirty || v.preedit.Composing {
		return false
	}
	return v.replaceFromDisk(content)
}

// ResolveWithDisk applies an explicit conflict decision while preserving undo history.
func (v *View) ResolveWithDisk(content Content) bool {
	if v.preedit.Composing {
		return false
	}
	return v.replaceFromDisk(content)
}

// Snapshot returns the immutable disk contents that were prepared on a worker.
func (c Content) Snapshot() rope.Rope { return c.text }

// diskEdit is the change OnEdit hears for replacing the view's text with content, and whether
// there is one. A content prepared against the view's text, or against a text with the same
// bytes, carries it. Any other content is measured here: rope.Diff passes over the nodes two
// texts share, so only a content that shares none of the view's text reads all of it.
func (v *View) diskEdit(content Content) (Edit, bool) {
	if content.hasBase && (content.base.Same(v.text) || !v.dirty && v.saved.Same(content.base)) {
		return content.change, content.changed
	}
	start, viewEnd, end := rope.Diff(v.text, content.text)
	if start == viewEnd && start == end {
		return Edit{}, false
	}
	inserted, _ := content.text.Substring(start, end)
	change := Edit{Text: strings.Clone(inserted)}
	change.StartLine, change.StartColumn = SnapshotUTF16(v.text, start)
	change.EndLine, change.EndColumn = SnapshotUTF16(v.text, viewEnd)
	return change, true
}

func (v *View) replaceFromDisk(content Content) bool {
	return v.replaceContent(content, true)
}

// replaceContent makes content the view's text and its saved baseline. Content read from disk
// changes the file the view edits: undo keeps the text it replaces and OnEdit hears the change.
// Other content is text the host shows (ShowContent): the view drops its undo and redo history,
// and OnEdit hears nothing, so a host that mirrors the view's edits does not get the text back.
func (v *View) replaceContent(content Content, fromDisk bool) bool {
	v.wheel = wheelMotion{}
	v.extra = nil
	var change Edit
	changed := false
	if fromDisk && v.cfg.OnEdit != nil {
		change, changed = v.diskEdit(content)
	}
	if fromDisk {
		v.pushUndo(v.snapshot())
	} else {
		v.clearHistory()
		v.nextStateID++
		v.stateID = v.nextStateID
	}
	v.ClearInlayHints()
	if fromDisk {
		v.history.Move(v.text, content.text)
		v.history.Move(v.saved, content.text)
	} else {
		v.history.Move(rope.Rope{}, content.text)
		v.history.Move(rope.Rope{}, content.text)
	}
	v.text = content.text
	v.saved = v.text
	v.trimHistory()
	v.textChanged()
	v.hl.SetText(v.text)
	v.clearColors()
	v.forgetLineDecorations()
	v.snippet = nil
	v.forgetRows()
	boundary := func(at int) int {
		at = min(max(at, 0), v.text.Len())
		for at > 0 && at < v.text.Len() && !utf8.RuneStart(v.text.ByteAt(at)) {
			at--
		}
		if at > 0 && at < v.text.Len() && v.text.ByteAt(at) == '\n' && v.text.ByteAt(at-1) == '\r' {
			at--
		}
		return at
	}
	v.anchor, v.caret = boundary(v.anchor), boundary(v.caret)
	v.indentUnit = content.indent
	v.widest = content.widest
	v.lastKind, v.goal = editOther, -1
	v.dirty = false
	v.blinkFrom = v.clock
	if changed {
		v.reportEdit(change)
	}
	return true
}

// SavedBytes returns the last persisted content for a guarded save.
func (v *View) SavedBytes() []byte { return v.saved.Bytes() }

// MarkSaved records that text was written out, so the view is clean while it shows it.
func (v *View) MarkSaved(text rope.Rope) {
	v.history.Move(v.saved, text)
	v.saved = text
	v.trimHistory()
	v.compare()
}

// SetLabel changes the name the view gives assistive technology.
func (v *View) SetLabel(label string) { v.cfg.Label = label }

// Selection is the selection's start and end, in order.
func (v *View) Selection() (int, int) {
	return v.vimSelection(min(v.anchor, v.caret), max(v.anchor, v.caret))
}

// GoToLine selects the start of a one-based line and reveals it on the next paint.
// Active input-method composition retains its selection until it is committed.
func (v *View) GoToLine(line int) bool {
	v.extra = nil
	if v.preedit.Composing {
		return false
	}
	line = min(max(line, 1), v.text.LineCount())
	v.expandDocBlockAtLine(line - 1)
	v.anchor = v.text.LineStart(line - 1)
	v.caret = v.anchor
	v.clickedBracket = bracketClick{}
	v.goal, v.lastKind, v.reveal = -1, editOther, true
	v.pauseTypewriter()
	return true
}

// GoToNavigation applies Core's zero-based UTF-16 position to the live text.
// A position inside a surrogate pair snaps to the preceding rune boundary.
func (v *View) GoToNavigation(line, column int, wholeLine bool) bool {
	v.extra = nil
	if v.preedit.Composing {
		return false
	}
	line = min(max(line, 0), v.text.LineCount()-1)
	v.expandDocBlockAtLine(line)
	start, end := lineContentSpan(v.text, line)
	v.anchor, v.caret = start, start
	if wholeLine {
		v.caret = end
	} else {
		v.caret, _ = v.text.UTF16Offset(start, end, column)
		v.anchor = v.caret
	}
	v.clickedBracket = bracketClick{}
	v.goal, v.lastKind, v.reveal = -1, editOther, true
	v.pauseTypewriter()
	return true
}

// CaretUTF16 is the caret's zero-based line and column in UTF-16 code units.
func (v *View) CaretUTF16() (int, int) {
	if v.caretUTF16Valid && v.caretUTF16Offset == v.caret && v.caretUTF16Text.Same(v.text) {
		return v.caretUTF16Line, v.caretUTF16Column
	}
	line, column := v.text.UTF16Position(v.caret)
	v.caretUTF16Text, v.caretUTF16Offset = v.text, v.caret
	v.caretUTF16Line, v.caretUTF16Column, v.caretUTF16Valid = line, column, true
	return line, column
}

// Caret is the caret's line and column, both from zero; the column counts bytes.
func (v *View) Caret() (int, int) {
	line := v.text.LineOf(v.caret)
	return line, v.caret - v.text.LineStart(line)
}

// indentUnit is a tab for a text whose first indented lines use tabs, and four spaces for any
// other.
func indentUnit(text rope.Rope) string {
	tabs, spaces := 0, 0
	for line := 0; line < min(text.LineCount(), 200); line++ {
		start := text.LineStart(line)
		if start >= text.Len() {
			break
		}
		switch text.ByteAt(start) {
		case '\t':
			tabs++
		case ' ':
			spaces++
		}
	}
	if tabs > spaces {
		return "\t"
	}
	return "    "
}

// lineEnd is where the content of line ends: before its line feed, and before a carriage
// return that comes with it.
func (v *View) lineEnd(line int) int {
	end := v.text.LineEnd(line)
	if end > v.text.LineStart(line) && v.text.ByteAt(end-1) == '\r' {
		end--
	}
	return end
}

// cellsOf is how many cells the bytes of line take up to byte column col.
func cellsOf(line string, col int) int {
	cells := 0
	for i, r := range line {
		if i >= col {
			break
		}
		cells += runeCells(r, cells)
	}
	return cells
}

// columnAt is the byte column of line whose cell holds cells, rounding to the nearer edge of
// the character under it.
func columnAt(line string, cells float32) int {
	return columnIn(line, 0, len(line), 0, cells)
}

// columnIn is columnAt for the part of line from byte from to byte to, where from is startCells
// columns into the line; cells counts from the line's start too. It is to when cells lies past
// the part.
func columnIn(line string, from, to, startCells int, cells float32) int {
	at := startCells
	for i, r := range line[from:to] {
		i += from
		if r == '\r' && i == len(line)-1 {
			return i
		}
		w := runeCells(r, at)
		if cells < float32(at)+float32(w)/2 {
			return i
		}
		at += w
	}
	return to
}

// runeCells is how many cells r takes when it starts at column at.
func runeCells(r rune, at int) int {
	switch {
	case r == '\t':
		return tabSize - at%tabSize
	case r == '\r':
		return 0
	case r < 0x80:
		return 1
	}
	return max(text.CellWidth(r), 1)
}

// widestLine is the most cells a line of text from first to last takes. It reads the lines
// once, a leaf at a time and without copying them, and counts the cells of a line only when it
// could be wider than the widest so far: a character takes at most a cell per byte, and a tab
// at most tabSize.
func widestLine(text rope.Rope, first, last int) int {
	last = min(last, text.LineCount()-1)
	if first > last {
		return 0
	}
	widest := 0
	start := text.LineStart(first)
	offset, lineStart, length, tabs := start, start, 0, 0
	// ended measures the line that ends at offset, when it may be the widest.
	ended := func() {
		if length+(tabSize-1)*tabs > widest {
			widest = max(widest, rangeCells(text, lineStart, offset, 0))
		}
	}
	text.Chunks(start, text.LineEnd(last), func(chunk string) bool {
		for {
			i := strings.IndexByte(chunk, '\n')
			part := chunk
			if i >= 0 {
				part = chunk[:i]
			}
			length += len(part)
			tabs += strings.Count(part, "\t")
			offset += len(part)
			if i < 0 {
				return true
			}
			ended()
			offset++
			lineStart, length, tabs = offset, 0, 0
			chunk = chunk[i+1:]
		}
	})
	ended()
	return widest
}

// rangeCells is the column the bytes of text from start to end reach, the first at column
// cells, as cellsOf counts them. It reads the text a leaf at a time without copying it: a leaf
// never ends inside a character of valid UTF-8.
func rangeCells(text rope.Rope, start, end, cells int) int {
	text.Chunks(start, end, func(chunk string) bool {
		cells = addCells(chunk, cells)
		return true
	})
	return cells
}

// addCells is cells plus the cells of the characters of chunk, the first at column cells.
func addCells(chunk string, cells int) int {
	for i := 0; i < len(chunk); {
		if c := chunk[i]; c < utf8.RuneSelf {
			cells += runeCells(rune(c), cells)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(chunk[i:])
		cells += runeCells(r, cells)
		i += size
	}
	return cells
}

// lineCellsOf is the cells the line from start to end takes, from column 0, and whether it has a
// tab. It reads the line a leaf at a time, as rangeCells does.
func lineCellsOf(text rope.Rope, start, end int) (cells int, tabs bool) {
	text.Chunks(start, end, func(chunk string) bool {
		tabs = tabs || strings.IndexByte(chunk, '\t') >= 0
		cells = addCells(chunk, cells)
		return true
	})
	return cells, tabs
}

// lineCells is the cells of one line of a text, for the text it was measured in. It is kept for
// the line the caret is on, and only while that line has no tab: a tab takes the cells up to the
// next tab stop, which depend on the column, so the cells of a line with one cannot be adjusted
// by the text an edit adds or removes. Tab-free text takes the same cells at any column.
type lineCells struct {
	text  rope.Rope
	line  int
	cells int
	ok    bool
}

// adjustCaretLine is the cells of the caret line after the edit that replaces start to end of
// line, with text, when they can be found from the cells the line had: the line had no tab, the
// edit stays on the line, and text adds no tab or newline. It is called before the edit, while
// the text still is the one the cells were measured in. ok is false when the cells must be
// measured again.
func (v *View) adjustCaretLine(line, start, end int, text string) (cells int, ok bool) {
	c := v.caretLine
	if !c.ok || c.line != line || !c.text.Same(v.text) || v.text.LineOf(start) != line || v.text.LineOf(end) != line ||
		strings.ContainsAny(text, "\n\t") {
		return 0, false
	}
	removed := rangeCells(v.text, start, end, 0)
	return c.cells - removed + addCells(text, 0), true
}

// edit replaces the bytes from start to end with text, leaves the caret after it and keeps
// what was there for undo. Typing and deleting on from where the last such edit stopped go
// into its undo step.
func (v *View) edit(start, end int, text string, kind editKind) {
	if v.readOnly || start == end && len(text) == 0 {
		return
	}
	// Typing merges when it goes on where the last typing ended; deleting merges when it goes
	// on backwards (Backspace) or forwards (Delete) from where the last deletion left the caret.
	merge := kind != editOther && kind == v.lastKind && len(v.undo) > 0
	switch kind {
	case editTyping:
		merge = merge && start == v.lastEnd &&
			!strings.ContainsRune(text, '\n') && !(len(text) > 0 && text[0] == ' ' && start > 0 && v.text.ByteAt(start-1) != ' ')
	case editDeleting:
		merge = merge && (end == v.lastEnd || start == v.lastEnd)
	}
	// With the Vim keys on, a command is one undo step: its first edit opens the step and the
	// edits after it, up to the end of the command (see vimIdle), join it.
	if v.vim.on && !v.vim.grouped {
		merge = false
	}
	if v.multiEdit {
		// An edit at every caret is one undo step, recorded before its first edit,
		// unless a Vim command already opened its undo step (v.vim.grouped).
		if !v.multiUndo && !v.vim.grouped && !v.remoteNoUndo {
			v.multiUndo = true
			v.pushUndo(v.multiBefore)
		}
		merge = true
	} else {
		v.extra = nil
	}
	if !merge && !v.vim.grouped && !v.remoteNoUndo {
		v.pushUndo(v.snapshot())
	}
	if v.vim.on {
		v.vim.grouped = true
	}
	v.discardRedo()
	var change Edit
	if v.cfg.OnEdit != nil {
		change = v.editBetween(start, end, text)
	}
	firstLine, oldLast, oldCount := v.text.LineOf(start), v.text.LineOf(end), v.text.LineCount()
	// Keep the status column incremental for ordinary typing and deletion, even
	// on a very long line. Other edits invalidate the cached rope naturally.
	cacheEdit := v.caretUTF16Valid && v.caretUTF16Text.Same(v.text) && v.caretUTF16Line == firstLine && firstLine == oldLast &&
		start <= v.caretUTF16Offset && v.caretUTF16Offset <= end && !strings.ContainsRune(text, '\n')
	column := 0
	if cacheEdit {
		column = v.caretUTF16Column - v.text.UTF16Units(start, v.caretUTF16Offset) + rope.UTF16Length(text)
	}
	adjustedCells, adjusted := v.adjustCaretLine(firstLine, start, end, text)
	before := v.text
	v.text = before.Replace(start, end, []byte(text))
	v.moveAfterEdit(before)
	if len(v.vim.marks) > 0 {
		v.vimShiftMarks(start, end, len(text))
	}
	v.textChanged()
	v.activateTypewriter()
	newLast := v.text.LineOf(start + len(text))
	v.measureEdited(firstLine, newLast, adjusted, adjustedCells)
	v.keepStops(firstLine, oldLast, newLast, start-v.text.LineStart(firstLine))
	v.hl.Edit(v.text, start, end, start+len(text))
	v.shiftColors(start, end, start+len(text))
	v.shiftLineDecorations(firstLine, oldLast, newLast)
	v.shiftSnippet(start, end, start+len(text))
	v.shiftInlayHints(before, start, end, start+len(text))
	v.spliceRows(firstLine, oldLast, newLast, oldCount)
	v.reflowShiftedInlayRows()
	v.anchor, v.caret = start+len(text), start+len(text)
	if cacheEdit {
		v.caretUTF16Text, v.caretUTF16Offset = v.text, v.caret
		v.caretUTF16Line, v.caretUTF16Column = firstLine, column
	}
	v.lastKind, v.lastEnd = kind, v.caret
	if kind == editDeleting {
		v.lastEnd = start
	}
	v.compare()
	v.moved()
	v.reportEdit(change)
}

// measureEdited updates the widest line and the caret line's cells after an edit that turned
// lines first to last, the caret line being the last. adjusted and cells are what
// adjustCaretLine found before the edit: when adjusted, the caret line's cells are cells and the
// edit did not touch any other line, so no line is read again.
func (v *View) measureEdited(first, last int, adjusted bool, cells int) {
	switch {
	case adjusted:
		v.caretLine = lineCells{text: v.text, line: last, cells: cells, ok: true}
		v.widest = max(v.widest, cells)
	case first == last:
		cells, tabs := lineCellsOf(v.text, v.text.LineStart(last), v.text.LineEnd(last))
		v.caretLine = lineCells{text: v.text, line: last, cells: cells, ok: !tabs}
		v.widest = max(v.widest, cells)
	default:
		v.caretLine = lineCells{}
		v.widest = max(v.widest, widestLine(v.text, first, last))
	}
}

// editBetween is the Edit that replaces the bytes from start to end of the current text with
// text.
func (v *View) editBetween(start, end int, text string) Edit {
	startLine, startColumn := v.positionAt(start)
	endLine, endColumn := v.positionAt(end)
	return Edit{StartLine: startLine, StartColumn: startColumn, EndLine: endLine, EndColumn: endColumn, Text: text}
}

// positionAt is the zero-based LSP line and UTF-16 column of a byte offset in the current text.
// It counts the UTF-16 units from whichever of two known columns is nearer: the start of the line,
// or the caret's column that CaretUTF16 keeps while the caret's line is the offset's. The status
// bar reads that column on every frame, so a keystroke on a line of megabytes counts the few bytes
// between the caret and the edit, not the line before it.
func (v *View) positionAt(offset int) (line, column int) {
	if !v.caretUTF16Valid || !v.caretUTF16Text.Same(v.text) {
		return v.text.UTF16Position(offset)
	}
	line = v.text.LineOf(offset)
	lineStart := v.text.LineStart(line)
	if v.caretUTF16Line == line {
		known := v.caretUTF16Offset
		switch {
		case offset >= known && offset-known < offset-lineStart:
			return line, v.caretUTF16Column + v.text.UTF16Units(known, offset)
		case offset < known && known-offset < offset-lineStart:
			return line, v.caretUTF16Column - v.text.UTF16Units(offset, known)
		}
	}
	return line, v.text.UTF16Units(lineStart, offset)
}

// reportEdit gives edit to OnEdit, when the window set one.
func (v *View) reportEdit(edit Edit) {
	if v.cfg.OnEdit != nil {
		v.cfg.OnEdit(edit)
	}
}

// snapshot is the text and selection as they are now.
func (v *View) snapshot() snapshot {
	return snapshot{pushed: v.revision, text: v.text, anchor: v.anchor, caret: v.caret, extra: slices.Clone(v.extra), scroll: v.scroll, scrollX: v.scrollX, widest: v.widest, stateID: v.stateID}
}

// restore makes s the view's text and selection. The texts of an undo step are versions of one
// text, so rope.Diff finds the bytes the step changes by reading little more than them, and the
// view and the highlighter follow it as they follow an edit, keeping what they know of the rest.
// OnEdit hears of the same bytes, not of a new document, so a language server receives what the
// step changed. Those bytes lie in a leaf or two of s's text, which Substring shares rather than
// copies.
func (v *View) restore(s snapshot) {
	start, oldEnd, newEnd := rope.Diff(v.text, s.text)
	changed := start != oldEnd || start != newEnd
	var change Edit
	if v.cfg.OnEdit != nil && changed {
		text, _ := s.text.Substring(start, newEnd)
		change = v.editBetween(start, oldEnd, text)
	}
	firstLine, oldLast, oldCount := v.text.LineOf(start), v.text.LineOf(oldEnd), v.text.LineCount()
	before := v.text
	v.text = s.text
	v.stateID = s.stateID
	v.textChanged()
	newLast := v.text.LineOf(newEnd)
	v.keepStops(firstLine, oldLast, newLast, start-v.text.LineStart(firstLine))
	v.hl.Edit(v.text, start, oldEnd, newEnd)
	v.shiftColors(start, oldEnd, newEnd)
	v.shiftLineDecorations(firstLine, oldLast, newLast)
	v.shiftSnippet(start, oldEnd, newEnd)
	v.shiftInlayHints(before, start, oldEnd, newEnd)
	v.spliceRows(firstLine, oldLast, newLast, oldCount)
	v.reflowShiftedInlayRows()
	v.anchor, v.caret = s.anchor, s.caret
	v.extra = slices.Clone(s.extra)
	if v.docs.cb.Flow && v.anchor == v.caret {
		v.caret = v.snapHiddenMarker(v.caret)
		v.anchor = v.caret
	}
	if v.vim.on && !v.vimBlockKeepsCarets() {
		v.extra = nil
		if v.vim.mode == vimNormal {
			v.vimClamp()
		}
	}
	v.lastKind = editOther
	v.widest = max(v.widest, s.widest)
	v.compare()
	v.moved()
	if changed {
		v.activateTypewriter()
		v.reportEdit(change)
	}
}

// Undo takes back the last edit; Redo does it again.
func (v *View) Undo() bool {
	return v.stepHistory(&v.undo, &v.redo)
}

func (v *View) Redo() bool {
	return v.stepHistory(&v.redo, &v.undo)
}

// insert puts text in place of the selection.
func (v *View) insert(text string, kind editKind) {
	start, end := v.Selection()
	v.edit(start, end, text, kind)
}

// SelectAll selects the whole text.
func (v *View) SelectAll() {
	v.extra = nil
	start := 0
	if v.fold.hiddenPrefix > 0 && v.fold.hiddenPrefix < v.text.LineCount() {
		start = v.text.LineStart(v.fold.hiddenPrefix)
	}
	v.anchor, v.caret = start, v.text.Len()
	v.moved()
}

// SelectedText is the selected text, and empty when nothing is selected.
func (v *View) SelectedText() string {
	start, end := v.Selection()
	return string(v.text.AppendRange(nil, start, end))
}

// moveTo puts the caret at offset; extend keeps the anchor where it is, so the selection
// grows or shrinks, and otherwise the selection collapses to the caret.
func (v *View) moveTo(offset int, extend bool) {
	offset = min(max(offset, 0), v.text.Len())
	if v.docs.cb.Flow {
		offset = v.snapHiddenMarker(v.skipSpacers(v.caret, offset))
	}
	v.caret = offset
	if !extend {
		v.anchor = v.caret
	}
	if len(v.docs.active) > 0 || v.docs.activeDirty {
		v.expandDocBlockAtLine(v.text.LineOf(v.caret))
	}
	v.lastKind = editOther
	v.moved()
}

// moved notes that the caret moved: it shows solid, the next paint scrolls to it, and up and
// down aim at its new column. A vertical move puts the column it aims at back afterwards.
func (v *View) moved() {
	v.clickedBracket = bracketClick{}
	v.reveal = true
	v.blinkFrom = v.clock
	v.goal = -1
	v.goalX = -1
}

// prevRune and nextRune are the offsets of the character before and after offset.
func (v *View) prevRune(offset int) int {
	if offset <= 0 {
		return 0
	}
	at := offset - 1
	for at > 0 && !utf8.RuneStart(v.text.ByteAt(at)) {
		at--
	}
	// A line break written as CR LF is one step.
	if v.text.ByteAt(at) == '\n' && at > 0 && v.text.ByteAt(at-1) == '\r' {
		at--
	}
	return at
}

func (v *View) nextRune(offset int) int {
	n := v.text.Len()
	if offset >= n {
		return n
	}
	if v.text.ByteAt(offset) == '\r' && offset+1 < n && v.text.ByteAt(offset+1) == '\n' {
		return offset + 2
	}
	at := offset + 1
	for at < n && !utf8.RuneStart(v.text.ByteAt(at)) {
		at++
	}
	return at
}

// runeAt is the character at offset.
func (v *View) runeAt(offset int) rune {
	var buf [utf8.UTFMax]byte
	n := 0
	for n < len(buf) && offset+n < v.text.Len() {
		buf[n] = v.text.ByteAt(offset + n)
		n++
		if utf8.FullRune(buf[:n]) {
			break
		}
	}
	r, _ := utf8.DecodeRune(buf[:n])
	return r
}

// charClass sorts characters for word steps: spaces, word characters and the rest.
func charClass(r rune) int {
	switch {
	case r == '\n' || r == '\r':
		return 0
	case unicode.IsSpace(r):
		return 1
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return 2
	}
	return 3
}

// wordLeft and wordRight step over the spaces next to offset and then over a run of one class
// of characters, as Option and the arrow keys do on a Mac.
func (v *View) wordLeft(offset int) int {
	at := offset
	for at > 0 && charClass(v.runeAt(v.prevRune(at))) == 1 {
		at = v.prevRune(at)
	}
	if at > 0 {
		class := charClass(v.runeAt(v.prevRune(at)))
		if class == 0 {
			return v.prevRune(at)
		}
		for at > 0 && charClass(v.runeAt(v.prevRune(at))) == class {
			at = v.prevRune(at)
		}
	}
	return at
}

func (v *View) wordRight(offset int) int {
	n := v.text.Len()
	at := offset
	for at < n && charClass(v.runeAt(at)) == 1 {
		at = v.nextRune(at)
	}
	if at < n {
		class := charClass(v.runeAt(at))
		if class == 0 {
			return v.nextRune(at)
		}
		for at < n && charClass(v.runeAt(at)) == class {
			at = v.nextRune(at)
		}
	}
	return at
}

// wordAt is the word, run of spaces, or punctuation around offset.
func (v *View) wordAt(offset int) (int, int) {
	return v.wordRangeAt(offset, charClass)
}

// clickedWordAt selects a source-language identifier in one gesture. Text
// grammars keep the normal word selection used by plain text.
func (v *View) clickedWordAt(offset int) (int, int) {
	language := v.hl.Syntax()
	if language == nil || !strings.HasPrefix(language.Language().Scope, "source.") {
		return v.wordAt(offset)
	}
	return v.wordRangeAt(offset, func(r rune) int {
		class := charClass(r)
		if class == 3 && syntax.IdentifierContinuation(r) {
			return 2
		}
		return class
	})
}

func (v *View) wordRangeAt(offset int, classify func(rune) int) (int, int) {
	n := v.text.Len()
	if n == 0 {
		return 0, 0
	}
	at := offset
	if at >= n || classify(v.runeAt(at)) == 0 {
		if at == 0 {
			return 0, 0
		}
		at = v.prevRune(at)
	}
	class := classify(v.runeAt(at))
	if class == 0 {
		return offset, offset
	}
	start, end := at, v.nextRune(at)
	for start > 0 && classify(v.runeAt(v.prevRune(start))) == class {
		start = v.prevRune(start)
	}
	for end < n && classify(v.runeAt(end)) == class {
		end = v.nextRune(end)
	}
	return start, end
}

// lineRange is line with its line break, for a triple click.
func (v *View) lineRange(line int) (int, int) {
	end := v.text.LineEnd(line)
	if end < v.text.Len() {
		end++
	}
	return v.text.LineStart(line), end
}

// leadingSpace is the indentation of the line offset is on.
func (v *View) leadingSpace(line int) string {
	start, end := v.text.LineStart(line), v.lineEnd(line)
	at := start
	for at < end {
		if b := v.text.ByteAt(at); b != ' ' && b != '\t' {
			break
		}
		at++
	}
	return string(v.text.AppendRange(nil, start, at))
}

// verticalTarget is the offset on row nearest the goal column, counted from the row's start.
func (v *View) verticalTarget(row int) int {
	if v.goal < 0 {
		l, rows, k := v.caretPlace()
		if len(rows) > 0 {
			v.goal = v.cellsAt(l, v.caret-l.start) - rows[k].cells
		} else {
			v.goal = 0
		}
		if r, ok := v.projectedCaret(v.caret); ok {
			v.goal = max(0, int((r.X-v.textLeft)/v.cellW+0.5))
		}
	}
	dr := v.displayRowAt(row)
	if dr.kind == displayDocBlock {
		if v.docs.blocks[v.docs.active[dr.block].blockIdx].projection != nil {
			return v.offsetAt(v.textLeft+float32(v.goal)*v.cellW, v.area.Y+v.rowTop(row)+0.5*v.lineH-v.scroll)
		}
		return v.text.LineStart(dr.line)
	}
	return v.text.LineStart(dr.line) + v.columnOnRow(dr.line, dr.sub, float32(v.goal))
}
