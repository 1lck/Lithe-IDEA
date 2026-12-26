package main

import (
	"encoding/json"
	"net"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

const previewPadding float32 = 14

type opening struct {
	language i18n.Language
	endpoint string
	tabKey   string
}

func readOpening(params json.RawMessage) (*opening, error) {
	var req struct {
		Event    string `json:"event"`
		Language string `json:"language"`
		Endpoint string `json:"endpoint"`
		Surface  struct {
			EditorTab *struct {
				Key string `json:"key"`
			} `json:"editorTab"`
		} `json:"surface"`
	}
	if err := json.Unmarshal(params, &req); err != nil || req.Event != "open" {
		return nil, err
	}
	lang, _ := i18n.Parse(req.Language)
	o := &opening{language: lang, endpoint: req.Endpoint}
	if req.Surface.EditorTab != nil {
		o.tabKey = req.Surface.EditorTab.Key
	}
	return o, nil
}

func (o *opening) dial() (*net.UnixConn, error) {
	return net.DialUnix("unix", nil, &net.UnixAddr{Name: o.endpoint, Net: "unix"})
}

type headingItem struct {
	level int
	text  string
	start int
	line  int
}

type previewWindow struct {
	m      *module
	ref    lithe.WorkspaceContext
	tabKey string
	lang   i18n.Language
	shown  *remote.Window
	page   *ui.Page
	wakes  *app.Invalidator
	around surroundings

	// Current document snapshot state.
	docID      string
	path       string
	version    uint64
	rawSource  string
	source     string
	lineStarts []int
	headings   []headingItem

	// Native Viva Markdown layout state.
	parsed        markdown.Document
	doc           markdown.Document
	view          components.MarkdownView
	code          codeBlocksState
	frontMatter   *frontMatterBlock
	fmOffset      int
	fmLines       int
	fmExpanded    bool
	fmUserToggled bool
	alerts        []alertBlock
	alertGroups   []alertGroup
	laidWidth     float32
	laidVersion   uint64
	scroll        float32
	height        float32
	area          gfx.Rect
	contentX      float32
	contentW      float32
	input         ui.Handlers

	mode              viewMode
	splitH, splitV    ui.SplitterState
	splitHDragging    bool
	splitVDragging    bool
	sourceView        *editorview.View
	sourceViewVersion uint64
	sourceViewPath    string
	lastSourceScroll  float32
	syncLed           bool

	contents     ui.ListState
	contentsOpen bool
	loading      bool
}

func (w *previewWindow) fileByte(local int) int { return w.fmOffset + local }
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
			tabKey: opened.tabKey,
			lang:   opened.language,
			shown:  shown,
			wakes:  new(app.Invalidator),
		}
		w.initHandlers()
		cfg := w.config()
		shown.OnMessage(func(data []byte) {
			wasHidden := w.around.hidden
			m.hearMessage(data, &w.around)
			if wasHidden && !w.around.hidden {
				w.refreshAsync()
			}
			w.wakes.Invalidate()
		})
		m.mu.Lock()
		m.windows[w] = struct{}{}
		m.mu.Unlock()
		cfg.OnClosed = func() {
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
		w.refreshAsync()
		return nil
	})
	return nil, nil
}

func (w *previewWindow) config() app.Config {
	var tree gfx.Tree
	w.page = ui.NewPage(ui.PageConfig{View: w.declare, Tree: &tree, Invalidator: w.wakes})
	return desktop.Configure(w.page, app.Config{Title: tr(w.lang, "preview.title"), Tree: &tree, Invalidator: w.wakes})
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
			dest := w.view.Link(index)
			if strings.HasPrefix(dest, "#") {
				w.jumpAnchor(dest[1:])
			} else if err := app.OpenURL(dest); err != nil {
				return gfx.EventResult{}
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		},
	}
}

func (w *previewWindow) refreshAsync() {
	if w.loading {
		return
	}
	w.loading = true
	ref := w.ref
	target := w.tabKey
	go func() {
		snap, err := w.m.readMarkdownSnapshot(ref, target)
		w.m.guest.Post(func() {
			w.loading = false
			if err != nil || snap == nil {
				w.wakes.Invalidate()
				return
			}
			w.applySnapshot(snap)
			w.wakes.Invalidate()
		})
	}()
}

func (w *previewWindow) applySnapshot(snap *documentSnapshot) {
	if w.path == snap.Path && w.version == snap.Version && w.rawSource == snap.Text {
		return
	}
	if w.path != snap.Path {
		w.scroll = 0
		w.contentsOpen = false
		w.fmUserToggled = false
		w.path = snap.Path
		w.applyOpenViewMode()
	}
	w.docID = snap.DocumentID
	w.path = snap.Path
	w.version = snap.Version
	w.rawSource = snap.Text
	w.code.resetForRevision()
	w.rebuildDocument()
}

func (w *previewWindow) rebuildDocument() {
	w.applyFrontMatterAndAlerts()
	w.lineStarts = computeLineStarts(w.source)
	w.parsed.Parse(w.source)
	markdownhtml.Apply(&w.doc, &w.parsed, w.source)
	w.applyAlertBlocks()
	w.indexCodeBlocks()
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
			level: b.Level,
			text:  title.String(),
			start: b.Start,
			line:  line,
		})
	}
	w.laidWidth = -1
}

func (w *previewWindow) clampScroll(y float32) float32 {
	return min(max(y, 0), max(w.height-w.area.Height, 0))
}

func (w *previewWindow) jumpHeading(idx int) {
	if idx < 0 || idx >= len(w.headings) {
		return
	}
	h := w.headings[idx]
	if y, ok := w.view.YAtSource(w.source, h.start); ok {
		w.scroll = w.clampScroll(y)
	}
	w.m.revealSourceLine(w.ref, w.docID, h.line)
	w.wakes.Invalidate()
}

func (w *previewWindow) jumpAnchor(anchor string) {
	needle := strings.ToLower(strings.TrimSpace(anchor))
	for i, h := range w.headings {
		slug := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(h.text), " ", "-"))
		if slug == needle {
			w.jumpHeading(i)
			return
		}
	}
}

func (w *previewWindow) declare() {
	look := lookFromSurroundings(&w.around)
	if w.code.fullscreen.open {
		w.declareCodeFullscreen(look)
		return
	}
	ui.Column().Fill().Background(look.Colors.Editor).Clip().Children(func() {
		w.declareToolbar(look)
		ui.Row().FillWidth().Height(1).Background(look.Colors.Line)
		if w.path == "" {
			ui.Column().Fill().Center().Pad(24).Children(func() {
				ui.Text(tr(w.lang, "preview.empty")).FontSize(13).Color(look.Colors.Subtle)
			})
			return
		}
		w.declareBody(look)
	})
}

func (w *previewWindow) declareToolbar(look windowLook) {
	title := tr(w.lang, "preview.title")
	if w.path != "" {
		title = filepath.Base(w.path)
	}
	ui.Row().FillWidth().Height(34).Background(look.Colors.Panel).PadX(8).Gap(6).Items(ui.Center).Children(func() {
		ui.Icon(icons.FileText).Size(15, 15).Color(look.Colors.Subtle)
		ui.Text(title).FontSize(12.5).Weight(gfx.WeightMedium).Color(look.Colors.Text).Ellipsis().Shrink(1)
		ui.Spacer()
		if len(w.headings) > 0 {
			w.declareContentsButton(look)
		}
		if w.path != "" {
			w.declareSourceLinesButton(look)
			w.declareSyncScrollButton(look)
			w.declareModeSwitch(look)
		}
		if w.codeButton("refresh", tr(w.lang, "preview.refresh"), icons.RefreshCw, false, false, look).Clicked() {
			w.refreshAsync()
		}
		if w.tabKey == "" && w.path != "" {
			if w.codeButton("open-tab", tr(w.lang, "preview.openTab"), icons.ExternalLink, false, false, look).Clicked() {
				go func() {
					_, _ = w.m.host().Request("editor/openView", map[string]any{
						"context": w.ref,
						"viewID":  previewWindowID,
						"key":     filepath.ToSlash(w.path),
						"title":   filepath.Base(w.path),
					})
				}()
			}
		}
	})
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
	jump := -1
	topLevel := w.headings[0].level
	for _, h := range w.headings {
		topLevel = min(topLevel, h.level)
	}
	ui.Popover(btn, &w.contentsOpen, ui.PopoverSpec{Align: ui.End, Width: 260, ConsumeOutsidePress: true, Title: label}, func() {
		height := min(float32(len(w.headings))*24, 360)
		ui.List(&w.contents, len(w.headings), func(row ui.ListRow) {
			h := w.headings[row.Index]
			indent := 8 + float32(h.level-topLevel)*12
			row.Element.FillWidth().Height(24).PadSides(0, 8, 0, indent).Items(ui.Center).
				Radius(4).Hover(ui.Look{}.Background(look.Colors.Hover)).Children(func() {
				ui.Text(h.text).FontSize(12.5).Color(look.Colors.Text).Ellipsis().Shrink(1)
			})
			if row.Element.Clicked() {
				jump = row.Index
			}
		}).Scrollbars().Label(label).FillWidth().Height(height)
		if row, ok := w.contents.Submitted(); ok {
			jump = row
		}
	})
	if jump >= 0 {
		w.contentsOpen = false
		w.jumpHeading(jump)
	}
}

func (w *previewWindow) declarePreviewCanvas(look windowLook) {
	layout := resolveLayout(w.m.settings.get(), 0, float64(previewPadding), 0, w.path)
	ui.Column().Fill().Clip().Children(func() {
		w.declareFrontMatterCard(look, float32(layout.MaxWidth))
		ui.Part("markdown-canvas")
		ui.Control(tr(w.lang, "preview.title"), &w.input).Fill().Draw(func(dc *ui.DrawContext) {
			w.paintPreview(dc, look)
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
	layout := resolveLayout(w.m.settings.get(), float64(max(dc.Rect.Width-gutterSpace, 0)), float64(previewPadding), 0, w.path)
	width := float32(layout.ContentWidth)
	if width <= 0 {
		return
	}
	w.contentX = dc.Rect.X + previewPadding + gutterSpace + float32(layout.OffsetX)
	w.contentW = width
	gutterX := w.contentX - gutterSpace
	relaid := false
	if w.laidVersion != w.version || w.laidWidth != width {
		keep := -1
		if w.laidVersion == w.version && w.laidWidth > 0 {
			if offset, ok := w.view.SourceAtY(w.source, w.scroll); ok {
				keep = offset
			}
		}
		style := components.MarkdownStyle{
			Size:       look.Theme.Metrics.FontSizeM,
			LineHeight: 20,
			CodeBlock:  w.codeStyleFor,
		}
		w.height = w.view.Layout(dc.Canvas, style, &w.doc, width) + 2*previewPadding
		w.laidWidth, w.laidVersion = width, w.version
		relaid = true
		if keep >= 0 {
			if y, ok := w.view.YAtSource(w.source, keep); ok {
				w.scroll = y
			}
		}
	}
	w.scroll = w.clampScroll(w.scroll)
	if len(w.code.blocks) > 0 && (relaid || oldArea != w.area || oldScroll != w.scroll) {
		w.wakes.Invalidate()
	}
	originY := dc.Rect.Y + previewPadding - w.scroll
	w.paintSourceLineGutter(dc, look, gutterX, gutterW, originY)
	w.paintAlertFrames(dc, look, w.contentX, w.contentW, originY)
	w.view.Paint(dc.Canvas, components.MarkdownPaint{
		CodeOffset: w.codeOffsetFor,
		Look:       components.MarkdownLookFor(look.Theme),
		X:          w.contentX,
		Y:          originY,
		Clip:       dc.Rect,
		Links:      w.input.Parts(),
	})
	w.paintAlertIcons(dc, look, w.contentX, originY)
}
