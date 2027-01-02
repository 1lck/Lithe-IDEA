package main

import (
	"context"
	"encoding/json"
	"image"
	"net"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowntoc"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
	"github.com/vivaui/viva/ui/video"
)

const previewPadding float32 = 20

type opening struct {
	language i18n.Language
	endpoint string
	docID    string
}

func readOpening(params json.RawMessage) (*opening, error) {
	var req struct {
		Event    string `json:"event"`
		Language string `json:"language"`
		Endpoint string `json:"endpoint"`
		Surface  struct {
			CustomEditorID string
			Document       struct{ DocumentID string }
		} `json:"surface"`
	}
	if err := json.Unmarshal(params, &req); err != nil || req.Event != "open" {
		return nil, err
	}
	lang, _ := i18n.Parse(req.Language)
	if req.Surface.CustomEditorID != markdownEditorID || req.Surface.Document.DocumentID == "" {
		return nil, lithe.NewPluginError("document.missing", "Markdown Studio requires a file tab.")
	}
	return &opening{language: lang, endpoint: req.Endpoint, docID: req.Surface.Document.DocumentID}, nil
}

func (o *opening) dial() (*net.UnixConn, error) {
	return net.DialUnix("unix", nil, &net.UnixAddr{Name: o.endpoint, Net: "unix"})
}

type headingItem struct {
	level      int
	text       string
	blockIndex int
	start      int
	line       int
}

type previewWindow struct {
	m        *module
	ref      lithe.WorkspaceContext
	rootID   string
	rootPath string
	lang     i18n.Language
	shown    *remote.Window
	region   func() gfx.Rect
	page     *ui.Page
	wakes    *app.Invalidator
	around   surroundings
	uiTheme  gfx.Theme

	// Current document snapshot state.
	docID             string
	loaded            bool
	readOnly          bool
	watch             *lithe.Subscription
	watching          bool
	watchFailed       bool
	edits             []editorview.Edit
	editFailed        bool
	resolvingConflict bool
	conflictRemote    *documentSnapshot
	baseSyncedRope    rope.Rope
	splitRebuildTimer *time.Timer
	sourceInput       ui.Handlers
	sourceHit         gfx.ID
	focusSource       bool
	path              string
	version           uint64
	docSeq            uint64
	rawSource         string
	source            string
	lineStarts        []int
	headings          []headingItem
	htmlAnchors       map[string]int
	liveHeadings      []headingItem
	liveHeadingsRev   int
	liveHeadingsSet   bool

	// Native Viva Markdown layout state.
	parsed             markdown.Document
	correctedFences    []fenceBlock
	doc                markdown.Document
	view               components.MarkdownView
	code               codeBlocksState
	frontMatter        *frontMatterBlock
	fmOffset           int
	fmLines            int
	fmExpanded         bool
	fmHeight           float32 // measured height of the front matter card
	fmUserToggled      bool
	fmEditKey          string
	fmEditVal          ui.Field
	fmAdding           bool
	fmNewKey           ui.Field
	fmNewVal           ui.Field
	alerts             []alertBlock
	alertGroups        []alertGroup
	sourceMarkers      []sourceLineMarker
	laidWidth          float32
	laidSeq            uint64
	laidHeadingNumbers bool
	splitBlockStart    int
	splitFirstLaidLine int
	splitLastLaidLine  int
	splitLastLaidBlock int
	splitCapped        bool
	tocInputSnap       []markdowntoc.HeadingInput
	scroll             float32
	height             float32
	area               gfx.Rect
	contentX           float32
	contentW           float32
	input              ui.Handlers
	images             map[string]*gfx.Bitmap
	imageStates        map[string]imageLoadState
	imageDims          map[string]image.Point
	remoteImgCtx       context.Context
	remoteImgCancel    context.CancelFunc
	technical          technicalCache
	codeHL             codeHighlightState
	notes              footnoteIndex
	drop               ui.FileDropState
	emoji              *emojiMenu
	equations          equationIndex
	paintDark          bool
	lastFontSize       float32
	imageWidths        map[string]int
	imageBytes         int
	loadingImages      int
	loadingLocal       int
	imageQueue         []imageJob
	imagePastes        []*imagePaste
	insertingImage     bool
	videos             []videoBlock
	videoPlayers       map[string]*videoPlayerSlot
	videosDirty        bool

	mode             viewMode
	splitH, splitV   splitPaneTrack
	sourceView       *editorview.View
	sourceArea       gfx.Rect
	liveColors       palette
	slash            *slashMenu
	live             *liveEditor
	previewDirty     bool
	lastSourceScroll float32

	// Notion-style block gutter, enhanced bubble bar, outline and stats.
	gutter                     blockGutterState
	formatTurnOpen             bool
	formatLinkOpen             bool
	formatLinkURL              ui.Field
	formatLinkSpan             formatRange
	codeLangOpen               bool
	alertPickerOpen            bool
	alertPickerLine            int
	inspectorOpen              bool
	inspectorKind              string
	inspectorLine              int
	inspectorStart             int
	inspectorEnd               int
	inspectorAnchorX           float32
	inspectorAnchorY           float32
	inspectorLabel             ui.Field
	inspectorDest              ui.Field
	inspectorWidth             ui.Field
	tableSizeOpen              bool
	tableGeometry              components.MarkdownTable // scratch
	tableSizeRow, tableSizeCol int                      // pointed at, 0 for none
	codeLangLine               int
	codeLangInput              ui.Field
	outlinePinned              bool
	outlineList                ui.ListState
	toc                        studioTOCState
	widthMenuOpen              bool
	find                       findBarState
	stats                      docStats
	statsJob                   statsWorker
	statsOpen                  bool
	statsInfoOpen              bool

	contents     ui.ListState
	contentsOpen bool
	toolsOpen    bool
	// Where the closed tools button is.
	toolsButtonRect gfx.Rect
	loading         bool
	refreshPending  bool
	closed          bool
	loadError       string
	saveError       string

	// Optional hooks for deterministic unit and headless tests.
	fetchSnapshot       func(lithe.WorkspaceContext, string) (*documentSnapshot, error)
	postUI              func(func())
	clipboardImage      func() ([]byte, error)
	fetchRemoteImage    func(string) ([]byte, string, error)
	fetchRemoteImageCtx func(context.Context, string) ([]byte, string, error)
	openVideo           func(videoBlock) (*video.Player, error)
	nowFunc             func() time.Time
	statsDebounce       func(bytes int) time.Duration
}

func (w *previewWindow) isReadOnly() bool {
	return w.readOnly || (w.sourceView != nil && w.sourceView.ReadOnly())
}

func (w *previewWindow) fileByte(local int) int { return w.fmOffset + local }
func (w *previewWindow) needsRefreshOnShow() bool {
	return !w.loaded || w.watch == nil || w.watchFailed || w.refreshPending
}

func (w *previewWindow) localByte(at int) int   { return at - w.fmOffset }
func (w *previewWindow) fileLine(local int) int { return w.fmLines + local }
func (w *previewWindow) localLine(line int) int { return line - w.fmLines }

func (m *module) openPreview(params json.RawMessage, call *lithe.Context) (any, error) {
	opened, err := readOpening(params)
	if opened == nil || err != nil {
		return nil, err
	}
	ref := call.WorkspaceContext()
	if ref == nil {
		return nil, lithe.NewPluginError("workspace.missing", "Markdown preview requires a workspace context.")
	}
	conn, err := opened.dial()
	if err != nil {
		return nil, err
	}
	m.guest.Show(conn, func(application *app.Application, shown *remote.Window) error {
		w := &previewWindow{
			m:      m,
			ref:    *ref,
			docID:  opened.docID,
			lang:   opened.language,
			shown:  shown,
			region: shown.Region,
			wakes:  new(app.Invalidator),
		}
		w.initHandlers()
		cfg := w.config()
		shown.OnMessage(func(data []byte) {
			wasHidden := w.around.hidden
			prev := w.around.theme
			if action, replace, ok := parseHostFindMessage(data); ok && action == "find" {
				w.openFindBar(replace)
				return
			}
			m.hearMessage(data, &w.around)
			w.uiTheme = lookFromSurroundings(&w.around).Theme
			if prev != w.around.theme {
				w.technical.clear()
				w.invalidateImageLayouts()
			}
			if wasHidden && !w.around.hidden && w.needsRefreshOnShow() {
				w.refreshAsync()
			}
			w.wakes.Invalidate()
		})
		m.mu.Lock()
		m.windows[w] = struct{}{}
		m.mu.Unlock()
		cfg.OnClosed = func() {
			w.close()
			m.mu.Lock()
			delete(m.windows, w)
			m.mu.Unlock()
		}
		if _, err := application.OpenWindow(cfg, nil); err != nil {
			m.mu.Lock()
			delete(m.windows, w)
			m.mu.Unlock()
			return err
		}
		w.watchDocument()
		return nil
	})
	return nil, nil
}

func (w *previewWindow) config() app.Config {
	var tree gfx.Tree
	// The native appearance is unavailable until a driver is running.
	// declareEditor applies the live palette on the first frame.
	w.uiTheme = gfx.LightTheme()
	if w.around.theme != nil {
		w.uiTheme = lookFromSurroundings(&w.around).Theme
	}
	w.page = ui.NewPage(ui.PageConfig{View: w.declare, Tree: &tree, Theme: &w.uiTheme, Invalidator: w.wakes})
	return desktop.Configure(w.page, app.Config{Title: tr(w.lang, "settings.heading"), OnShortcut: w.sourceShortcut, OnScroll: w.scrollUnderCard, Tree: &tree, Invalidator: w.wakes})
}

// scrollUnderCard gives the text the wheel that a card or a video lying in it
// has no use for.
func (w *previewWindow) scrollUnderCard(e gfx.ScrollEvent) gfx.EventResult {
	r := w.sourceArea
	if w.mode != modePreview || !w.loaded || w.sourceInput.Scroll == nil ||
		e.X < r.X || e.X >= r.Right() || e.Y < r.Y || e.Y >= r.Bottom() {
		return gfx.EventResult{}
	}
	e.Target = w.sourceHit
	return w.sourceInput.Scroll(e)
}

func (w *previewWindow) initHandlers() {
	w.input = ui.Handlers{
		Scroll: func(e gfx.ScrollEvent) gfx.EventResult {
			dy := e.DeltaY
			if !e.Precise {
				dy *= 3
			}
			next := w.clampScroll(w.scroll + dy)
			if next == w.scroll {
				return gfx.EventResult{Handled: true}
			}
			w.scroll = next
			w.leadSourceFromPreview()
			return gfx.EventResult{Handled: true, Repaint: true}
		},
		Pointer: func(e gfx.PointerEvent) gfx.EventResult {
			if e.Kind != gfx.PointerDown || e.Button != gfx.PointerButtonPrimary {
				return gfx.EventResult{}
			}
			index, ok := e.Target.In(w.input.Parts())
			if !ok {
				return gfx.EventResult{}
			}
			w.followLink(w.view.Link(index))
			return gfx.EventResult{Handled: true, Repaint: true}
		},
	}
}

func (w *previewWindow) refreshAsync() {
	if w.closed || w.docID == "" || w.editFailed {
		return
	}
	if w.loading || len(w.edits) > 0 || (w.sourceView != nil && w.sourceView.IsComposing()) {
		w.refreshPending = true
		return
	}
	w.startRefresh()
}

func (w *previewWindow) startRefresh() {
	w.loading = true
	w.refreshPending = false
	ref := w.ref
	target := w.docID
	fetch := w.fetchSnapshot
	if fetch == nil {
		fetch = w.m.readMarkdownSnapshot
	}
	go func() {
		snap, err := fetch(ref, target)
		w.post(func() {
			w.finishRefresh(snap, err)
		})
	}()
}

func (w *previewWindow) finishRefresh(snap *documentSnapshot, err error) {
	w.loading = false
	if w.closed || w.docID == "" {
		w.refreshPending = false
		return
	}
	switch {
	case w.editFailed || len(w.edits) > 0 || (w.sourceView != nil && w.sourceView.IsComposing()):
		w.refreshPending = true
		return
	case snap != nil && (snap.DocumentID != w.docID || w.loaded && snap.Version < w.version):
		// An edit was acknowledged while this read was in flight.
	case err != nil:
		w.loadError = tr(w.lang, "preview.loadFailed")
	case snap == nil:
		w.clearDocument()
	default:
		w.loadError = ""
		w.applySnapshot(snap)
	}
	if w.refreshPending {
		w.refreshAsync()
	}
	w.wakes.Invalidate()
}

func (w *previewWindow) clearDocument() {
	w.loaded = false
	w.editFailed = false
	w.resolvingConflict = false
	w.conflictRemote = nil
	w.baseSyncedRope = rope.Rope{}
	w.cancelSplitRebuild()
	w.edits = nil
	w.path = ""
	w.version = 0
	w.docSeq++
	w.rawSource = ""
	w.source = ""
	w.lineStarts = nil
	w.htmlAnchors = nil
	w.headings = w.headings[:0]
	w.liveHeadings = w.liveHeadings[:0]
	w.liveHeadingsSet = false
	w.parsed = markdown.Document{}
	w.correctedFences = nil
	w.doc = markdown.Document{}
	w.view = components.MarkdownView{}
	w.resetImages()
	w.closeVideoPlayers()
	w.videos = nil
	w.imageWidths = nil
	w.sourceMarkers = nil
	w.code.resetForDocument()
	w.frontMatter = nil
	w.fmOffset = 0
	w.fmLines = 0
	w.fmUserToggled = false
	w.fmEditKey = ""
	w.fmAdding = false
	w.alerts = nil
	w.alertGroups = nil
	w.codeHL.clear()
	w.closeSource()
	w.lastSourceScroll = 0
	w.laidSeq = 0
	w.scroll = 0
	w.height = 0
	w.contentsOpen = false
	w.outlinePinned = false
	w.toc.reset()
	w.widthMenuOpen = false
	w.statsOpen = false
	w.statsInfoOpen = false
	w.closeWritingPopovers()
	w.closeFindBar()
	w.stopStats()
	w.stats = docStats{}
	w.loadError = ""
}

func (w *previewWindow) reportSettingsSaveError(err error) {
	msg := formatSettingsSaveError(w.lang, err)
	w.saveError = msg
	w.m.notifyError(w.ref, msg)
}

func (w *previewWindow) clearSettingsSaveError() {
	w.saveError = ""
}

func (w *previewWindow) applySnapshot(snap *documentSnapshot) {
	opened := !w.loaded || w.docID != snap.DocumentID
	if opened || w.path != snap.Path {
		w.imagePastes = nil
		w.resetImages()
		w.closeVideoPlayers()
		w.videos = nil
		w.videosDirty = true
		w.imageWidths = nil
	}
	w.path = snap.Path
	if opened {
		w.closeSource()
		w.code.resetForDocument()
		w.loaded = true
		w.scroll = 0
		w.contentsOpen = false
		w.fmUserToggled = false
		w.toc.reset()
		w.statsOpen = false
		w.statsInfoOpen = false
		w.stopStats()
		w.stats = docStats{}
		w.docID = snap.DocumentID
		w.applyOpenViewMode()
		w.focusSource = true
	}
	w.version = snap.Version
	w.readOnly = snap.ReadOnly
	w.loadError = ""
	w.conflictRemote = nil
	w.baseSyncedRope = rope.New([]byte(snap.Text))
	changed := opened || !w.matchesDraft(snap.Text)
	if v := w.sourceView; v != nil {
		if changed || w.readOnly {
			w.slash = nil
		}
		v.SetReadOnly(w.readOnly)
		v.SetLabel(w.sourceLabel())
		if changed {
			if !opened {
				w.replaceDraft(snap.Text)
				w.scheduleStats(true)
				return
			}
			w.stopLiveEditing()
			v.ShowContent(sourceContent(snap.Text))
		}
	}
	if changed {
		w.setSource(snap.Text)
		w.scheduleStats(true)
	} else if stats := w.pollStats(); !stats.ready && !stats.computing {
		w.scheduleStats(true)
	}
}

// replaceDraft shows text written outside this view, such as a host undo or a
// change on disk, without moving the reader.
func (w *previewWindow) replaceDraft(text string) {
	v := w.sourceView
	edit, changed := v.ApplyExternalText(text)
	if changed && w.mode == modePreview && w.live != nil {
		w.previewDirty = true
		w.code.moveOptions(v.TextSnapshot())
		w.liveEdited(edit)
		w.noteLiveVideoEdit(edit)
		// A large document is parsed in full only when another view needs it.
		if w.live != nil && len(text) > liveFullParseMaxBytes {
			return
		}
	}
	w.setSource(text)
}

func (w *previewWindow) setSource(text string) {
	w.technical.trimOnEdit()
	w.codeHL.trimOnEdit()
	w.previewDirty = false
	w.docSeq++
	w.rawSource = text
	if len(w.code.options) > 0 {
		w.code.moveOptions(rope.New([]byte(text)))
	}
	w.code.resetForRevision()
	w.rebuildDocument()
}

func (w *previewWindow) rebuildDocument() {
	w.applyFrontMatterAndAlerts()
	w.collectImageWidths(w.source)
	w.videos = nil
	w.videosDirty = false
	w.lineStarts = computeLineStarts(w.source)
	markdownhtml.Parse(&w.parsed, w.source)
	w.indexHTMLAnchors()
	w.correctedFences = nil
	processed := w.source
	videos := containsVideoSyntax(w.source)
	media := videos || strings.Contains(w.source, "![[") || hasPicture(w.source)
	if media || strings.Contains(w.source, ">") && (strings.Contains(w.source, "```") || strings.Contains(w.source, "~~~")) {
		// Both media passes must skip the same literal examples. Reuse
		// the source parse instead of parsing the entire document twice more.
		fences, corrected := mediaFences(w.source, &w.parsed)
		w.correctedFences = corrected
		if videos {
			w.videos = videosOutsideFences(w.source, w.fmLines, fences)
		}
		if media {
			processed = expandMediaOutsideFences(w.source, videos, fences)
		}
	}
	var richParsed markdown.Document
	if w.correctedFences != nil {
		parseAroundQuotedFences(&richParsed, processed, computeLineStarts(processed), w.correctedFences)
	} else {
		markdownhtml.Parse(&richParsed, processed)
	}
	w.restoreWorkspaceLinks(&richParsed, processed)
	applyStudioHTML(&w.doc, &richParsed, processed)
	technicalBlocks(&w.doc, processed, true)
	w.restorePreviewSourceRanges(processed)
	bindVideoDocBlocks(&w.doc, w.videos)
	w.applyAlertBlocks()
	w.indexCodeBlocks()
	w.scheduleDocCodeHighlights(&w.doc)
	w.headings = w.headings[:0]
	for i := range w.doc.Blocks {
		b := &w.doc.Blocks[i]
		if b.Kind != markdown.Heading {
			continue
		}
		var title strings.Builder
		for _, sp := range w.doc.Spans(b) {
			if sp.Text != markdown.Newline {
				title.WriteString(sp.Text)
			}
		}
		line := w.fileLine(lineOfOffset(w.lineStarts, b.Start)) + 1
		w.headings = append(w.headings, headingItem{
			level:      b.Level,
			text:       title.String(),
			blockIndex: i,
			start:      b.Start,
			line:       line,
		})
	}
	if len(w.headings) > 0 {
		snap := make([]markdowntoc.HeadingInput, len(w.headings))
		for i, h := range w.headings {
			snap[i] = markdowntoc.HeadingInput{
				Level:      h.level,
				Text:       h.text,
				BlockIndex: h.blockIndex,
				Start:      h.start,
				Line:       h.line,
			}
		}
		w.tocInputSnap = snap
	} else {
		w.tocInputSnap = nil
	}
	w.splitBlockStart = 0
	w.splitCapped = false
	w.splitFirstLaidLine = 0
	w.splitLastLaidLine = 0
	w.splitLastLaidBlock = 0
	w.toc.appliedValid = false
	w.laidWidth = -1
}

func (w *previewWindow) updateSplitLayoutRange() {
	w.splitCapped = false
	w.splitFirstLaidLine = 0
	w.splitLastLaidLine = 0
	w.splitLastLaidBlock = 0
	if len(w.doc.Blocks) == 0 {
		return
	}
	firstLaid := -1
	lastLaid := -1
	hasUnlaidAfter := false
	for i := range w.doc.Blocks {
		if w.blockHidden(i) {
			continue
		}
		if _, ok := w.view.BlockAnchorTop(i); ok {
			if firstLaid < 0 {
				firstLaid = i
			}
			lastLaid = i
		} else if lastLaid >= 0 {
			hasUnlaidAfter = true
			break
		}
	}
	if firstLaid < 0 {
		return
	}
	w.splitLastLaidBlock = lastLaid
	w.splitFirstLaidLine = w.fileLine(lineOfOffset(w.lineStarts, w.doc.Blocks[firstLaid].Start)) + 1
	endOff := max(w.doc.Blocks[lastLaid].End-1, w.doc.Blocks[lastLaid].Start)
	w.splitLastLaidLine = w.fileLine(lineOfOffset(w.lineStarts, endOff)) + 1
	w.splitCapped = hasUnlaidAfter || w.splitBlockStart > 0
}

func (w *previewWindow) scrollSplitToHeading(idx int) {
	if idx < 0 || idx >= len(w.headings) {
		return
	}
	h := w.headings[idx]
	if y, ok := w.view.BlockAnchorTop(h.blockIndex); ok {
		w.scroll = w.clampScroll(y)
		return
	}
	if y, ok := w.view.YAtSource(w.source, h.start); ok {
		w.scroll = w.clampScroll(y)
	}
}

func (w *previewWindow) clampScroll(y float32) float32 {
	return min(max(y, 0), max(w.height-w.area.Height, 0))
}

func (w *previewWindow) currentHeadings() []headingItem {
	if w.live == nil || w.sourceView == nil || !w.previewDirty {
		return w.headings
	}
	rev := w.sourceView.Revision()
	if w.liveHeadingsSet && w.liveHeadingsRev == rev {
		return w.liveHeadings
	}
	src := w.sourceView.TextSnapshot()
	w.liveHeadings = w.liveHeadings[:0]
	for i := range w.live.blocks {
		b := &w.live.blocks[i]
		if b.kind != markdown.Heading || b.first < 0 || b.first >= src.LineCount() {
			continue
		}
		line := strings.TrimSuffix(src.Line(b.first), "\r")
		title := strings.TrimSpace(stripHeadingSyntax(line))
		if title == "" {
			continue
		}
		start := src.LineStart(b.first)
		localStart := max(0, start-w.fmOffset)
		w.liveHeadings = append(w.liveHeadings, headingItem{
			level: max(1, b.level),
			text:  title,
			start: localStart,
			line:  b.first + 1,
		})
	}
	w.liveHeadingsRev = rev
	w.liveHeadingsSet = true
	return w.liveHeadings
}

func stripHeadingSyntax(line string) string {
	s := strings.TrimLeft(line, " \t>")
	s = strings.TrimLeft(s, " \t")
	for len(s) > 0 && s[0] == '#' {
		s = s[1:]
	}
	s = strings.TrimSpace(s)
	// Strip optional closing ATX hashes preceded by whitespace.
	trimmed := strings.TrimRight(s, "#")
	if len(trimmed) < len(s) && (trimmed == "" || trimmed[len(trimmed)-1] == ' ' || trimmed[len(trimmed)-1] == '\t') {
		s = strings.TrimSpace(trimmed)
	}
	return plainText.Replace(s)
}

func (w *previewWindow) jumpHeading(idx int) {
	w.pollTOC()
	if w.mode == modePreview && w.tocMatchesCurrentDoc() && idx >= 0 && idx < len(w.toc.nodes) {
		unfolded := w.unfoldBodyForJump(idx)
		if unfolded {
			w.scheduleTOC()
		}
		line := w.toc.nodes[idx].Line
		w.ensureSourceEditor().GoToLine(line)
		w.focusSource = true
		w.wakes.Invalidate()
		return
	}
	headings := w.currentHeadings()
	if idx < 0 || idx >= len(headings) {
		return
	}
	unfolded := w.unfoldBodyForJump(idx)
	h := headings[idx]
	if w.mode == modeSplit {
		outOfWindow := h.blockIndex < w.splitBlockStart || (w.splitCapped && h.blockIndex > w.splitLastLaidBlock)
		if outOfWindow {
			nextStart := max(h.blockIndex-4, 0)
			if h.blockIndex < w.splitBlockStart && h.blockIndex <= 8 {
				nextStart = 0
			}
			w.splitBlockStart = nextStart
			w.laidWidth = -1
			w.toc.pendingJump = idx
		} else if unfolded {
			w.toc.pendingJump = idx
		} else {
			w.scrollSplitToHeading(idx)
		}
		if unfolded {
			w.scheduleTOC()
		}
	}
	w.ensureSourceEditor().GoToLine(h.line)
	w.focusSource = true
	w.wakes.Invalidate()
}

func (w *previewWindow) jumpToSource(h headingItem) {
	if w.mode == modeSplit {
		if y, ok := w.view.YAtSource(w.source, h.start); ok {
			w.scroll = w.clampScroll(y)
		}
	}
	w.ensureSourceEditor().GoToLine(h.line)
	w.focusSource = true
	w.wakes.Invalidate()
}

func (w *previewWindow) jumpAnchor(anchor string) {
	needle := strings.ToLower(strings.TrimSpace(anchor))
	if offset, ok := w.htmlAnchors[needle]; ok {
		w.jumpToSource(headingItem{start: offset, line: w.fileLine(lineOfOffset(w.lineStarts, offset)) + 1})
		return
	}
	for i, h := range w.currentHeadings() {
		slug := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(h.text), " ", "-"))
		if slug == needle {
			w.jumpHeading(i)
			return
		}
	}
}

func (w *previewWindow) declare() {
	// A process view receives the whole workbench canvas. Only the host's
	// assigned file group belongs to the editor, including in reader mode.
	page := ui.PageBounds()
	region := page
	if w.region != nil {
		region = w.region()
	}
	ui.Column().Fill().PadSides(region.Y, page.Width-region.Right(), page.Height-region.Bottom(), region.X).Children(func() {
		w.declareEditor(region)
	})
}

func (w *previewWindow) declareEditor(region gfx.Rect) {
	// A cancelled IME composition ends without an edit callback.
	if w.refreshPending && !w.loading && len(w.edits) == 0 {
		w.refreshAsync()
	}
	look := lookFromSurroundings(&w.around)
	w.uiTheme = look.Theme
	if dark := w.around.dark(); dark != w.paintDark {
		w.paintDark = dark
		w.technical.clear()
		w.invalidateImageLayouts()
	}
	if w.code.fullscreen.open {
		w.declareCodeFullscreen(look)
		return
	}
	ui.Column().Fill().Background(look.Colors.Editor).Clip().Children(func() {
		bannerHeight := w.declareNoticeBanners(look)
		if !w.loaded {
			if w.loading || w.watching || w.loadError != "" {
				return
			}
			msg := tr(w.lang, "preview.closed")
			ui.Column().Fill().Center().Pad(24).Children(func() {
				ui.Text(msg).FontSize(13).Color(look.Colors.Subtle)
			})
			return
		}
		showOutline := w.outlinePinned && region.Width >= 560 && w.mode != modeSource
		showStatus := region.Height >= 260 && region.Width >= 320
		body := region
		if showOutline {
			body.Width -= outlinePanelWidth + 1
		}
		if showStatus {
			body.Height -= 24 + 1 // Status strip and divider.
		}
		body.Height = max(0, body.Height-bannerHeight)
		ui.Row().Fill().Clip().Children(func() {
			ui.Column().Fill().Clip().Children(func() {
				w.declareBody(look, body)
			})
			if showOutline {
				w.declareOutlineSidebar(look)
			}
		})
		if showStatus {
			w.declareStatusStrip(look, region.Width)
		}
		w.declareWritingTools(look)
		if !w.outlinePinned && w.m.settings.get().ShowMiniTOC && region.Width >= 600 && w.mode != modeSource {
			w.declareMiniTOC(look, region)
		}
		region.Width = body.Width
		w.declareToolbar(look, region)
		w.declareFindBar(look, region)
	})
}

// Only error banners with an action button can appear above a split view.
func (w *previewWindow) declareNoticeBanners(look windowLook) float32 {
	if w.mode == modePreview && w.liveTooLarge() {
		w.declareBanner("live-large", tr(w.lang, "live.large"), "", nil, look)
	}
	var height float32
	if w.editFailed {
		if w.conflictRemote != nil {
			height += w.declareConflictBanner(look)
		} else {
			height += w.declareBanner("edit-error", tr(w.lang, "edit.failed"), tr(w.lang, "edit.recover"), w.recoverDraft, look)
		}
	}
	if w.watchFailed {
		height += w.declareBanner("watch-error", tr(w.lang, "watch.failed"), tr(w.lang, "preview.retry"), w.watchDocument, look)
	}
	if w.loadError != "" {
		height += w.declareBanner("load-error", w.loadError, tr(w.lang, "preview.retry"), func() {
			w.refreshAsync()
		}, look)
	}
	if w.saveError != "" {
		height += w.declareBanner("save-error", w.saveError, tr(w.lang, "preview.dismiss"), func() {
			w.saveError = ""
			w.wakes.Invalidate()
		}, look)
	}
	return height
}

// Banners with actions share these heights so the split view can size itself.
const (
	bannerPadY         = 6
	bannerActionHeight = 24
	bannerDivider      = 1
	bannerRowHeight    = 2*bannerPadY + bannerActionHeight
)

func (w *previewWindow) declareConflictBanner(look windowLook) float32 {
	ui.Key("md-banner-edit-conflict")
	ui.Row().FillWidth().Height(bannerRowHeight).Shrink(0).Background(look.Colors.Panel).PadSides(6, 10, 6, 10).Gap(8).Items(ui.Center).Children(func() {
		ui.Icon(icons.CircleAlert).Size(14, 14).Color(look.Colors.Accent)
		ui.Text(tr(w.lang, "edit.conflict")).FontSize(12).Color(look.Colors.Text).Grow(1).Shrink(1)
		bannerAction := func(part, label string, onClick func()) {
			ui.Part(part)
			btn := ui.ButtonBase(label).Height(24).PadX(8).Shrink(0).Center().
				Radius(4).Background(look.Colors.Editor).Border(1, look.Colors.Line).
				Hover(ui.Look{}.Background(look.Colors.Hover)).
				Pressed(ui.Look{}.Background(look.Colors.Active)).
				Focus(ui.Look{}.Ring(2, look.Colors.Accent))
			btn.Children(func() {
				ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(look.Colors.Text)
			})
			if btn.Clicked() {
				onClick()
			}
		}
		if !w.conflictRemote.ReadOnly {
			bannerAction("edit-conflict-keep", tr(w.lang, "edit.keepLocal"), w.keepLocalDraft)
		}
		bannerAction("edit-conflict-external", tr(w.lang, "edit.useExternal"), w.acceptHostDraft)
	})
	ui.Row().FillWidth().Height(bannerDivider).Shrink(0).Background(look.Colors.Line)
	return bannerRowHeight + bannerDivider
}

func (w *previewWindow) declareBanner(id, message, actionLabel string, onAction func(), look windowLook) float32 {
	hasAction := actionLabel != "" && onAction != nil
	var splitHeight float32
	ui.Key("md-banner-" + id)
	row := ui.Row().FillWidth().Shrink(0).Background(look.Colors.Panel).PadSides(bannerPadY, 10, bannerPadY, 10).Gap(8).Items(ui.Center)
	if hasAction {
		row.Height(bannerRowHeight)
		splitHeight = bannerRowHeight + bannerDivider
	}
	row.Children(func() {
		ui.Icon(icons.CircleAlert).Size(14, 14).Color(look.Colors.Accent)
		ui.Text(message).FontSize(12).Color(look.Colors.Text).Grow(1).Shrink(1)
		if hasAction {
			ui.Part(id + "-action")
			btn := ui.ButtonBase(actionLabel).Height(bannerActionHeight).PadX(8).Shrink(0).Center().
				Radius(4).Background(look.Colors.Editor).Border(1, look.Colors.Line).
				Hover(ui.Look{}.Background(look.Colors.Hover)).
				Pressed(ui.Look{}.Background(look.Colors.Active)).
				Focus(ui.Look{}.Ring(2, look.Colors.Accent))
			btn.Children(func() {
				ui.Text(actionLabel).FontSize(12).Weight(gfx.WeightMedium).Color(look.Colors.Text)
			})
			if btn.Clicked() {
				onAction()
			}
		}
	})
	ui.Row().FillWidth().Height(bannerDivider).Shrink(0).Background(look.Colors.Line)
	return splitHeight
}

func (w *previewWindow) declareToolbar(look windowLook, region gfx.Rect) {
	w.toolsButtonRect = gfx.Rect{}
	if region.Width < 52 || region.Height < 50 || w.slash != nil {
		return
	}
	c := look.Colors
	width := region.Width - 20
	r := gfx.Rect{X: region.Right() - 44, Y: region.Y + 8, Width: 32, Height: 32}
	if w.editFailed || w.watchFailed || w.loadError != "" || w.saveError != "" || w.mode == modePreview && w.liveTooLarge() {
		r.Y = max(r.Y, w.sourceArea.Y+4)
	}
	if w.m.settings.get().ShowFormattingToolbar && !w.readOnly {
		r.Y = max(r.Y, w.sourceArea.Y+4)
	}
	if r.Bottom() > region.Bottom() {
		return
	}
	w.toolsButtonRect = r
	// A loaded document with no headings still offers the empty TOC.
	showContents := w.loaded && width >= 180
	if !showContents {
		w.contentsOpen = false
	}
	if w.toolsOpen || w.contentsOpen {
		buttons := 1
		if width >= 210 {
			buttons++
		}
		if showContents {
			buttons++
		}
		if width >= 240 && w.mode != modeSource {
			buttons++
			if w.mode == modeSplit {
				buttons++
			}
		}
		r.Width = min(width, 112+float32(buttons)*28)
		r.X = region.Right() - 12 - r.Width
	}
	ui.Key("markdown-tools")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: r}).Radius(8).Border(1, c.Line).Background(c.Panel).Shadow(gfx.ShadowSM).Pad(2).Children(func() {
		ui.Row().Fill().Gap(2).Items(ui.Center).Children(func() {
			if w.toolsOpen || w.contentsOpen {
				if w.loaded {
					if width >= 240 {
						w.declareSourceLinesButton(look)
						w.declareSyncScrollButton(look)
					}
					if width >= 140 {
						w.declareModeSwitch(look)
					}
				}
				if showContents {
					w.declareContentsButton(look)
				}
				if width >= 210 && w.codeButton("refresh", tr(w.lang, "preview.refresh"), icons.RefreshCw, false, w.editFailed, look).Clicked() {
					w.resetImages()
					w.technical.clear()
					w.closeVideoPlayers()
					w.videos = nil
					w.videosDirty = true
					w.imageWidths = nil
					w.refreshAsync()
				}
				if w.codeButton("settings", tr(w.lang, "settings.open"), icons.Settings, false, false, look).Clicked() {
					go w.openSettings()
				}
			}
			ui.Spacer()
			btn := w.codeButton("tools", tr(w.lang, "preview.tools"), icons.Ellipsis, w.toolsOpen, false, look)
			if btn.Clicked() {
				w.toolsOpen = !w.toolsOpen
				if !w.toolsOpen {
					w.contentsOpen = false
				}
				w.wakes.Invalidate()
			}
		})
	})
}

func (w *previewWindow) openSettings() {
	if _, err := w.m.host().Window().OpenSettings(w.ref, map[string]any{"target": "plugin"}); err != nil {
		w.m.notifyError(w.ref, tr(w.lang, "settings.openFailed"))
	}
}

func (w *previewWindow) declareContentsButton(look windowLook) {
	label := tr(w.lang, "preview.contents")
	btn := w.codeButton("contents", label, icons.ListTree, w.contentsOpen, false, look)
	if btn.Clicked() {
		w.contentsOpen = !w.contentsOpen
		w.wakes.Invalidate()
	}
	if !w.contentsOpen {
		return
	}
	ui.Popover(btn, &w.contentsOpen, ui.PopoverSpec{Align: ui.End, Width: 270, ConsumeOutsidePress: true, Title: label}, func() {
		ui.Column().FillWidth().Children(func() {
			w.declareTOCPanel(look, &w.contents, true, w.mode != modeSource, 360)
		})
	})
}

func (w *previewWindow) declarePreviewCanvas(look windowLook) {
	layout := resolveLayout(w.m.settings.get(), 0, float64(previewPadding), 0, "")
	ui.Column().Fill().Clip().Children(func() {
		w.declareFrontMatterCard(look, float32(layout.MaxWidth))
		ui.Stack().Fill().Clip().Children(func() {
			ui.Part("markdown-canvas")
			ui.Control(tr(w.lang, "preview.title"), &w.input).Fill().Draw(func(dc *ui.DrawContext) {
				w.paintPreview(dc, look)
			})
			w.declareSectionFoldOverlays(look)
			w.declarePreviewVideoPlayers(look)
		})
		w.declareCodeOverlays(look)
	})
}

func (w *previewWindow) paintPreview(dc *ui.DrawContext, look windowLook) {
	oldArea, oldScroll := w.area, w.scroll
	w.area = dc.Rect
	gutterW := w.sourceGutterWidth(dc.Canvas, look)
	gutterSpace := float32(0)
	if gutterW > 0 {
		gutterSpace = gutterW + sourceGutterGap
	}
	layout := resolveLayout(w.m.settings.get(), float64(max(dc.Rect.Width-gutterSpace, 0)), float64(previewPadding), 0, "")
	width := float32(layout.ContentWidth)
	if width <= 0 {
		return
	}
	w.contentX = dc.Rect.X + previewPadding + gutterSpace + float32(layout.OffsetX)
	gutterX := w.contentX - gutterSpace
	w.scheduleTOC()
	w.syncCodeHighlights()
	w.codeHL.palette.Use(look.Colors.Dark, nil)
	relaid := false
	numbering := w.showHeadingNumbers()
	bodySize := w.around.bodyFontSize()
	if w.laidSeq != w.docSeq || w.laidWidth != width || w.laidHeadingNumbers != numbering || w.lastFontSize != bodySize {
		keep := -1
		// Images can change the layout even at the same width. Preserve the
		// distance to the source anchor since SourceAtY rounds to a character.
		var oldY float32
		if w.laidSeq == w.docSeq && w.scroll > 0 {
			if offset, ok := w.view.SourceAtY(w.source, w.scroll); ok {
				keep = offset
				oldY, _ = w.view.YAtSource(w.source, offset)
			}
		}
		style := components.MarkdownStyle{
			Size:         bodySize,
			LineHeight:   bodySize * 1.6,
			CodeSize:     w.around.codeFontSize(),
			MonoFace:     w.around.mono,
			FillTables:   true,
			CodeBlock:    w.codeStyleFor,
			HeadingBlock: w.headingStyleFor,
			BlockHidden:  w.blockHidden,
			Highlight:    w.highlightPreviewCodeLine,
			Image:        w.previewImage,
			ImageDescent: w.imageDescent,
			DecorateSpan: w.decorateInline,
		}
		w.height = w.view.Layout(dc.Canvas, style, &w.doc, width) + 2*previewPadding
		w.sourceMarkers = nil
		w.laidWidth, w.laidSeq, w.laidHeadingNumbers, w.lastFontSize = width, w.docSeq, numbering, bodySize
		w.updateSplitLayoutRange()
		relaid = true
		if keep >= 0 {
			if y, ok := w.view.YAtSource(w.source, keep); ok {
				w.scroll += y - oldY
			}
		}
	}
	w.contentW = width
	if w.toc.pendingJump >= 0 && w.toc.pendingJump < len(w.headings) && w.tocReadyForSplitLayout() {
		idx := w.toc.pendingJump
		w.toc.pendingJump = -1
		w.scrollSplitToHeading(idx)
	}
	w.scroll = w.clampScroll(w.scroll)
	if (len(w.code.blocks) > 0 || len(w.videos) > 0 || len(w.toc.nodes) > 0) && (relaid || oldArea != w.area || oldScroll != w.scroll) {
		w.wakes.Invalidate()
	}
	originY := dc.Rect.Y + previewPadding - w.scroll
	w.paintSourceLineGutter(dc, look, gutterX, gutterW, originY)
	w.paintAlertFrames(dc, look, w.contentX, w.contentW, originY)
	images, texts := len(dc.Canvas.Images()), len(dc.Canvas.Texts())
	mdLook := components.MarkdownLookFor(look.Theme)
	mdLook.Code = w.codeHL.palette.Colors
	mdLook.Link = look.Colors.Accent
	w.view.Paint(dc.Canvas, components.MarkdownPaint{
		CodeOffset: w.codeOffsetFor,
		Look:       mdLook,
		X:          w.contentX,
		Y:          originY,
		Clip:       dc.Rect,
		Links:      w.input.Parts(),
	})
	finishMarkdownPaint(dc.Canvas, images, texts)
	w.paintAlertIcons(dc, look, w.contentX, originY)
}
