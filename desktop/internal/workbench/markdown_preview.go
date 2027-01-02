package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

// A Markdown file opens as a two-column editor: its source on the left and the rendered page on
// the right. They scroll together by default. The switch at the end of the group's tab
// strip shows the source alone, both, or the page alone, and the Contents button before it lists
// the page's headings to jump to.
//
// Where the system has a web engine the page is a web page of Core's HTML (markdown_web.go), so
// that the HTML, SVG, math and diagrams a file holds are shown. Before the window's web host is
// ready, without a web engine (Linux) and once a web page could not be opened, Viva draws the
// page natively from the source (package markdown and components.MarkdownView), which shows the
// Markdown but not the HTML. Both read the text from the editor, so the page follows edits, and
// both follow links and load images as Core resolves them (markdown.resolveReference). A file
// over markdownPreviewMaxBytes is rendered a window at a time (markdown_window.go): rendering and
// laying out grow with the source and the page redoes both on each change.

const (
	markdownPreviewMaxBytes = 1 << 20
	markdownPadding         = 12
	markdownLineHeight      = 20
	markdownContentsRow     = 22
	// markdownContentsMax is the most the heading list grows to before it scrolls.
	markdownContentsMax   = 400
	markdownContentsWidth = 280
	// markdownContentsInset is the space at each end of a row of the heading list, and
	// markdownContentsIndent how much further in each deeper level starts.
	markdownContentsInset  = 8
	markdownContentsIndent = 12
)

// pageMode is how the tab of a file with a page shows it, a Markdown, an SVG (svg_preview.go)
// or an HTML file (html_preview.go): its source, the page, or both. The zero mode, both side by side, is how a
// file opens.
type pageMode uint8

const (
	pageSplit pageMode = iota
	pageSource
	pageOnly
)

// pageModes are the switch's buttons in the order they are shown; pageModeSwitch names
// them in the same order.
var pageModes = [...]struct {
	mode pageMode
	icon gfx.Icon
}{
	{pageSource, icons.Pencil},
	{pageSplit, icons.Columns2},
	{pageOnly, icons.FileText},
}

// markdownHeading is one entry of the page's contents.
type markdownHeading struct {
	level      int
	text       string
	blockIndex int
	// start is the byte offset of the heading in the source, -1 on a web page; line is the
	// source line it starts on, from 1.
	start int
	line  float64
}

// markdownPreviewState is the rendered page of one Markdown file.
type markdownPreviewState struct {
	// revision is the editor revision the page was parsed from.
	revision int
	// path is the file shown; images are its images, by file or address (markdown_images.go).
	path      string
	images    map[string]*markdownImage
	imagesGen uint64
	source    string
	// lineStarts are the byte offsets of the source's lines, for the scroll that follows them.
	lineStarts []int
	// win is the window of a file rendered a window at a time (markdown_window.go). The fields
	// after it are the native page's: windowed says source is the window shown and not the whole
	// text, lineBase and byteBase how many lines and bytes of the file come before it.
	win                markdownWindowing
	windowed           bool
	shown              markdownWindow
	lineBase, byteBase int
	windowStartLine    int
	windowEndLine      int
	totalLines         int
	// Even one source window can exceed Viva's visual line limit after wrapping.
	// In that case layout covers only this part of source, keeping its full outline.
	layoutWindow markdownWindow
	layoutScroll float32
	paintX       float32
	paintY       float32
	wrapped      []markdownWrappedBlock
	// pendingLine is the line of the file, from 0, the page shows at its top once it has the
	// window that holds it, -1 for none; keepOffset is the byte of the file it keeps at its top
	// through the next layout, -1 for none.
	pendingLine, keepOffset int
	pendingColumn           int
	pendingWheelSync        bool
	// A source range can yield several blocks. Keep the block (from 1) and
	// the distance into it when the source offset alone would be ambiguous.
	keepBlock int
	keepInset float32
	// parsed is Viva's parse of source, which keeps the byte range of each block; doc is what
	// the page draws: parsed with the HTML of its common tags converted (markdownhtml).
	parsed    markdown.Document
	doc       markdown.Document
	view      components.MarkdownView
	headings  []markdownHeading
	topLevel  int
	tocInputs []core.MarkdownTocHeadingInput
	toc       markdownTOCState
	// These switches belong to the tab and survive mode and renderer changes.
	syncScroll   bool
	lineNumbers  bool
	numberSample string
	numberLabels *markdownNumberLabels
	// Images invalidate the width, keeping the old layout's source mapping intact.
	laidWidth          float32
	laidRevision       int
	laidSize           float32
	laidFonts          uint32
	laidHeadingNumbers bool
	// scroll is how far down the page is, in the page's own pixels; height is the page's height
	// and area where it was painted last. pageArea is the full preview pane before TOC docking.
	scroll, height float32
	area           gfx.Rect
	pageArea       gfx.Rect
	input          ui.Handlers
	draw           func(*ui.DrawContext)
	image          func(string) (gfx.Bitmap, bool)
	contents       ui.ListState
	contentsOpen   bool
	// editorScroll is the editor's scroll the page last followed; led says the page scrolled
	// the editor itself, so the next paint takes the editor's new place as followed, and
	// followOnce that the next paint follows the editor whatever the mode, as the page comes
	// back after the source was shown alone.
	editorScroll float32
	led          bool
	followOnce   bool
	// too says the window to show is too large to render: the file has a line of megabytes.
	too bool
	// web is the web page while the page is one; the fields above it, but for the headings, the
	// Contents list and the editor's scroll, are the native page's.
	web *markdownWeb
}

// isMarkdownDocument reports whether d is a Markdown file by its language or name.
func isMarkdownDocument(d *document) bool {
	if d != nil && d.previewKind == "Markdown" {
		return true
	}
	if d == nil || d.virtual {
		return false
	}
	if d.languageID == "markdown" {
		return true
	}
	switch strings.ToLower(filepath.Ext(d.path)) {
	case ".md", ".markdown", ".mdown":
		return true
	}
	return false
}

// markdownState is d's page, made with its handlers the first time it is shown.
func (a *App) markdownState(p *project, d *document) *markdownPreviewState {
	if d.markdown != nil {
		return d.markdown
	}
	s := &markdownPreviewState{revision: -1, laidRevision: -1, pendingLine: -1, keepOffset: -1, syncScroll: true}
	s.toc.pendingJump = -1
	s.toc.pendingFold = -1
	s.win.revision = -1
	d.markdown = s
	s.input = ui.Handlers{
		Scroll: func(event gfx.ScrollEvent) gfx.EventResult {
			dy := event.DeltaY
			if !event.Precise {
				dy *= 3
			}
			before := s.scroll
			s.scroll = s.clamp(s.scroll + dy)
			if s.scroll == before {
				// A sparse layout may fit on screen before the top reaches
				// the margin. Only an actual wheel event advances past it.
				w := s.layoutWindow
				// A cut can be in the middle of a line longer than both
				// layouts. Rounding to either line start would skip text.
				var line, column int
				if w.to != 0 && dy > 0 && w.to < len(s.source) {
					line = sort.SearchInts(s.lineStarts, w.to+1) - 1
					column = w.to - s.lineStart(line)
				} else if dy < 0 && w.from > 0 {
					line = sort.SearchInts(s.lineStarts, w.from) - 1
					if s.source[w.from-1] != '\n' || w.from-s.lineStart(line) > markdownLayoutSpan {
						column = w.from - s.lineStart(line)
					}
				} else {
					return gfx.EventResult{Handled: true}
				}
				s.pendingLine, s.pendingColumn = s.lineBase+line, column
				s.pendingWheelSync = s.syncScroll
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			if s.syncScroll {
				s.leadEditor(d)
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		},
		Pointer: func(event gfx.PointerEvent) gfx.EventResult {
			if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonPrimary {
				return gfx.EventResult{}
			}
			// A press on the page makes its group the one the editor commands act on, as a
			// press in the source does.
			p.docs.group = d.group
			index, ok := event.Target.In(s.input.Parts())
			if !ok {
				return gfx.EventResult{Repaint: true}
			}
			destination := s.view.Link(index)
			if destination == "" {
				return gfx.EventResult{Repaint: true}
			}
			a.followMarkdownLink(p, d, s, destination)
			return gfx.EventResult{Handled: true, Repaint: true}
		},
	}
	s.image = func(destination string) (gfx.Bitmap, bool) { return a.markdownImageBitmap(p, d, s, destination) }
	s.draw = func(dc *ui.DrawContext) { a.paintMarkdown(dc, p, d, s) }
	return s
}

// sync parses the document's text again when it changed since the last frame, or the window of
// it to show did (windowMarkdown, which is called first).
func (s *markdownPreviewState) sync(d *document) {
	revision := d.view.Revision()
	text := d.view.TextSnapshot()
	windowed := text.Len() > markdownPreviewMaxBytes
	var window markdownWindow
	if windowed {
		if !s.win.picked {
			// The text is being read for its cuts; the page stays as it is until it has a window.
			return
		}
		window = s.win.window
	}
	if s.revision == revision && s.path == d.path && s.windowed == windowed && s.shown == window {
		return
	}
	if s.path != d.path {
		s.scroll = 0
		s.keepOffset = -1
		s.layoutWindow = markdownWindow{}
		s.contents = ui.ListState{}
		s.toc.reset()
		s.cancelImages()
		s.path = d.path
	} else if (windowed || s.windowed || s.layoutWindow.to != 0) && s.laidRevision == s.revision {
		// This includes crossing the whole-document threshold in either direction.
		s.rememberTop()
	}
	if s.shown != window {
		s.layoutWindow = markdownWindow{}
	}
	s.revision, s.windowed, s.shown = revision, windowed, window
	s.lineBase, s.byteBase = window.lineBase(), window.byteBase()
	s.totalLines = max(text.LineCount(), 1)
	if windowed {
		s.windowStartLine = window.line + 1
		endByte := max(window.to-1, window.from)
		s.windowEndLine = min(text.LineOf(endByte)+1, s.totalLines)
	} else {
		s.windowStartLine = 1
		s.windowEndLine = s.totalLines
	}
	s.numberSample = strconv.Itoa(max(text.LineCount(), 10))
	s.too = window.to-window.from > markdownWindowMaxBytes
	s.headings = s.headings[:0]
	s.tocInputs = nil
	s.lineStarts = s.lineStarts[:0]
	s.laidRevision = -1
	if s.too {
		s.source = ""
		markdownhtml.Parse(&s.parsed, "")
		markdownhtml.Apply(&s.doc, &s.parsed, "")
		return
	}
	if windowed {
		s.source = window.source(text)
	} else {
		s.source = text.String()
	}
	s.lineStarts = append(s.lineStarts, 0)
	for i := 0; i < len(s.source); i++ {
		if s.source[i] == '\n' {
			s.lineStarts = append(s.lineStarts, i+1)
		}
	}
	markdownhtml.Parse(&s.parsed, s.source)
	markdownhtml.Apply(&s.doc, &s.parsed, s.source)
	for i := range s.doc.Blocks {
		b := &s.doc.Blocks[i]
		if b.Kind != markdown.Heading {
			continue
		}
		var title strings.Builder
		for _, span := range s.doc.Spans(b) {
			if span.Text != markdown.Newline {
				title.WriteString(span.Text)
			}
		}
		line := float64(sort.SearchInts(s.lineStarts, b.Start+1) + s.lineBase)
		s.addHeading(markdownHeading{level: b.Level, text: title.String(), blockIndex: i, start: b.Start, line: line})
	}
	if len(s.headings) > 0 {
		inputs := make([]core.MarkdownTocHeadingInput, len(s.headings))
		for i, h := range s.headings {
			inputs[i] = core.MarkdownTocHeadingInput{
				Level:      h.level,
				Text:       h.text,
				BlockIndex: h.blockIndex,
				Start:      h.start,
				Line:       int(h.line),
			}
		}
		s.tocInputs = inputs
	}
}

func (s *markdownPreviewState) addHeading(h markdownHeading) {
	if len(s.headings) == 0 || h.level < s.topLevel {
		s.topLevel = h.level
	}
	s.headings = append(s.headings, h)
}

func (a *App) markdownPreviewSwitches(p *project, d *document) {
	if d.pageMode == pageSource {
		return
	}
	s := a.markdownState(p, d)
	if d.pageMode == pageSplit {
		label := i18n.Shared(a.language(), "desktop.markdown.syncScroll")
		if a.editorStripSwitch("mdSync", label, icons.Link2, &s.syncScroll) {
			s.led, s.followOnce = false, s.syncScroll
			s.showContents(false)
		}
	}
	if !a.markdownWebEnabled() {
		a.editorStripSwitch("mdNumbers", i18n.Shared(a.language(), "desktop.markdown.sourceLineNumbers"), icons.ScrollText, &s.lineNumbers)
	}
}

// pageModeSwitch declares the buttons at the end of the tab strip that show d's source, both
// side by side, or the page.
func (a *App) pageModeSwitch(d *document) {
	language := a.language()
	labels := [len(pageModes)]string{
		i18n.Shared(language, "editor.markdownSourceView"),
		i18n.Shared(language, "editor.markdownSplitView"),
		i18n.Shared(language, "editor.markdownPreviewView"),
	}
	for i, entry := range pageModes {
		label := labels[i]
		on := d.pageMode == entry.mode
		ui.Part("md" + strconv.Itoa(int(entry.mode)))
		mode := d.pageMode
		button := ui.RadioBase(&mode, entry.mode, label).
			Size(shellHideSize, shellHideSize).Shrink(0).
			Radius(a.theme.Metrics.RadiusItem()).
			Pressed(ui.Look{}.Background(a.colors.Active)).
			Focus(ui.Look{}.Ring(2, a.theme.Ring))
		icon := a.colors.Subtle
		if on {
			button = button.Background(a.colors.Active)
			icon = a.colors.Text
		} else {
			button = button.Hover(ui.Look{}.Background(a.colors.Hover))
		}
		button.Tooltip(label).Children(func() {
			ui.Icon(entry.icon).Size(shellIconSize, shellIconSize).Color(icon).
				StateFrom(button).Hover(ui.Look{}.Color(a.colors.Text))
		})
		if button.Changed() {
			next := mode
			ui.After(func() {
				if d.pageMode == next {
					return
				}
				from := d.pageMode
				d.pageMode = next
				// The side coming back takes up where the side shown alone was.
				if s := d.markdown; s != nil && s.syncScroll {
					switch from {
					case pageSource:
						s.led, s.followOnce = false, true
					case pageOnly:
						s.moveEditor(d)
					}
				}
			})
		}
	}
}

// markdownDocument declares the body of group for Markdown file d in the file's mode: the
// source, the page, or the two in equal halves.
func (a *App) markdownDocument(p *project, group string, d *document) {
	switch d.pageMode {
	case pageSource:
		a.markdownSource(group, d)
		return
	case pageOnly:
		d.group = group
		a.markdownPage(p, d)
		return
	}
	ui.Row().Fill().Children(func() {
		ui.Part("source")
		ui.Column().Grow(1).Basis(0).FillHeight().Clip().Children(func() {
			a.markdownSource(group, d)
		})
		ui.Row().Width(1).FillHeight().Shrink(0).Background(a.colors.Line)
		ui.Part("page")
		ui.Column().Grow(1).Basis(0).FillHeight().Clip().Children(func() {
			a.markdownPage(p, d)
		})
	})
}

// markdownPage declares d's rendered page: the web page where one can be shown, and otherwise
// the page Viva draws.
func (a *App) markdownPage(p *project, d *document) {
	language := a.language()
	s := a.markdownState(p, d)
	if w := a.markdownWebPage(p, d, s); w != nil {
		ui.Column().Fill().Background(a.colors.Editor).Clip().Children(func() {
			a.markdownWebBody(p, d, s, w)
		})
		return
	}
	a.windowMarkdown(p, d, s)
	s.sync(d)
	if s.too {
		a.panelMessage(i18n.Shared(language, "desktop.markdown.tooLarge"), a.colors.Subtle)
		return
	}
	a.scheduleMarkdownTOC(p, d, s)
	dockTOC := s.contentsOpen && s.nativeTOCWide(d)
	ui.Row().Fill().Background(a.colors.Editor).Clip().Draw(func(dc *ui.DrawContext) {
		wasWide := s.nativeTOCWide(d)
		s.pageArea = dc.Rect
		if s.contentsOpen && s.nativeTOCWide(d) != wasWide {
			a.invalidator.Invalidate()
		}
	}).Children(func() {
		ui.Stack().Grow(1).Basis(0).FillHeight().Clip().Children(func() {
			ui.Part("markdown" + strconv.Itoa(d.id))
			ui.Control(i18n.Shared(language, "desktop.markdown.preview"), &s.input).Fill().Draw(s.draw)
			a.declareSectionFoldOverlays(p, d, s)
		})
		if dockTOC {
			ui.Row().Width(1).FillHeight().Shrink(0).Background(a.colors.Line)
			ui.Part("markdown-toc-sidebar")
			ui.Column().Width(markdownTOCSidebarWidth).FillHeight().Shrink(0).Background(a.colors.Panel).Clip().Children(func() {
				a.declareNativeTOCPanel(p, d, s, false, 0)
			})
		}
	})
}

// markdownContentsButton declares, in the tab strip before the mode switch, the Contents button
// of d's page, which looks pressed while the contents are shown. It is not shown with the source
// alone or while the page has no headings.
//
// A web page draws its own outline. Keep it in the page even when independent scrolling
// is enabled. Only an explicit heading selection should then move the source.
func (a *App) markdownContentsButton(p *project, d *document) {
	if d.pageMode == pageSource {
		return
	}
	s := a.markdownState(p, d)
	if s.web == nil && !a.markdownWebEnabled() {
		// The page Viva draws reads its headings from the source; the strip is declared before it.
		a.windowMarkdown(p, d, s)
		s.sync(d)
	}
	if s.too || (s.web != nil && len(s.headings) == 0) {
		s.showContents(false)
		return
	}
	title := i18n.Shared(a.language(), "desktop.markdown.contents")
	on := s.contentsOpen
	ui.Part("contents")
	button := ui.Row().Size(shellHideSize, shellHideSize).Shrink(0).Center().Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), title, gfx.HitOptions{Role: gfx.RoleButton, Expandable: true, Expanded: on, Cursor: gfx.PointerCursorHand}).
		Pressed(ui.Look{}.Background(a.colors.Active))
	icon := a.colors.Subtle
	if on {
		button = button.Background(a.colors.Active)
		icon = a.colors.Text
	} else {
		button = button.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	button.Tooltip(title).Children(func() {
		ui.Icon(icons.ListTree).Size(shellIconSize, shellIconSize).Color(icon).
			StateFrom(button).Hover(ui.Look{}.Color(a.colors.Text))
	})
	if button.Clicked() {
		s.showContents(!on)
	}
	if s.web != nil || s.nativeTOCWide(d) {
		return
	}
	popW := float32(markdownContentsWidth)
	if s.pageArea.Width > 0 {
		popW = min(popW, max(s.pageArea.Width-24, 220))
	}
	spec := ui.PopoverSpec{Align: ui.End, Width: popW, ConsumeOutsidePress: true, Title: title}
	ui.Popover(button, &s.contentsOpen, spec, func() {
		a.declareNativeTOCPanel(p, d, s, true, markdownContentsMax)
	})
}

// showContents shows or hides the page's contents, telling a web page, which draws them.
func (s *markdownPreviewState) showContents(open bool) {
	if s.contentsOpen == open {
		return
	}
	s.contentsOpen = open
	if w := s.web; w != nil {
		w.entry.view.Send(markdownPageOutline{Type: "outline", Open: open})
	}
}

// jump puts heading index at the top of d's page and, beside the source, the editor at its line.
func (s *markdownPreviewState) jump(d *document, index int) {
	heading := s.headings[index]
	if w := s.web; w != nil {
		w.line = heading.line
		w.entry.view.Send(markdownPageScroll{Type: "scroll", Line: heading.line})
	} else if y, ok := s.view.BlockAnchorTop(heading.blockIndex); ok {
		s.scroll = s.clamp(y)
	} else {
		s.scrollTo(heading.start)
	}
	// A short layout can clamp the preview to its start, far from the heading.
	if d.pageMode == pageSplit {
		if y, ok := editorOffsetForLine(d, heading.line); ok {
			s.setEditorScroll(d, y)
		}
	}
}

// showLine puts source line (from 0) at the top of d's page for a place chosen outside it.
func (s *markdownPreviewState) showLine(d *document, line int) {
	if w := s.web; w != nil {
		w.line = float64(line + 1)
		w.entry.view.Send(markdownPageScroll{Type: "scroll", Line: w.line})
		return
	}
	if d.view.TextSnapshot().Len() > markdownPreviewMaxBytes {
		// The line may be outside the window shown: the paint that has its window goes there.
		s.pendingLine, s.pendingColumn = line, 0
		return
	}
	s.scrollTo(d.view.TextSnapshot().LineStart(line))
}

// Viva maps the very top and bottom to the ends of its input. A partial
// layout uses the full source's coordinates, so stay within its actual cuts.
func (s *markdownPreviewState) sourceAtTop() (int, bool) {
	if s.win.anchorScroll == s.scroll && len(s.view.Anchors()) != 0 {
		return s.win.anchorOffset, true
	}
	offset, ok := s.sourceAtY(s.scroll)
	if w := s.layoutWindow; w.to != 0 {
		offset = min(max(offset, w.from), w.to)
	}
	if ok {
		s.win.anchorScroll, s.win.anchorOffset = s.scroll, offset
	}
	return offset, ok
}

// rememberTop keeps a file offset across both layout and source window changes.
// Several HTML paragraphs can share one source range. In that case YAtSource
// always finds the first one, so keep the paragraph and the distance into it.
func (s *markdownPreviewState) rememberTop() {
	s.keepOffset, s.keepBlock = -1, 0
	blocks := s.view.Anchors()
	i := sort.Search(len(blocks), func(i int) bool { return blocks[i].Bottom >= s.scroll })
	if i < len(blocks) && (i > 0 && blocks[i-1].Start == blocks[i].Start ||
		i+1 < len(blocks) && blocks[i+1].Start == blocks[i].Start) {
		first := sort.Search(i, func(j int) bool { return blocks[j].Start >= blocks[i].Start })
		s.keepOffset = s.byteBase + blocks[i].Start
		s.keepBlock, s.keepInset = i-first+1, s.scroll-blocks[i].Top
	} else if offset, ok := s.sourceAtTop(); ok {
		s.keepOffset = s.byteBase + offset
	}
}

func (s *markdownPreviewState) restoreTop() {
	at := s.keepOffset - s.byteBase
	s.keepOffset = -1
	if at < 0 || at > len(s.source) {
		return
	}
	if s.keepBlock > 0 {
		blocks := s.view.Anchors()
		i := sort.Search(len(blocks), func(i int) bool { return blocks[i].Start >= at }) + s.keepBlock - 1
		if i < len(blocks) && blocks[i].Start == at {
			s.scroll = blocks[i].Top + s.keepInset
			return
		}
	}
	if y, ok := s.yAtSource(at); ok {
		s.scroll = y
	}
}

// paintMarkdown lays the page out for the width it has and draws it scrolled. Beside the source
// it first follows the editor when the editor scrolled or the page was laid out again.
func (a *App) paintMarkdown(dc *ui.DrawContext, p *project, d *document, s *markdownPreviewState) {
	s.area = dc.Rect
	gutter := float32(0)
	var numberStyle gfx.TextStyle
	if s.lineNumbers {
		numberStyle = gfx.TextStyle{Size: a.theme.Metrics.FontSizeS, Color: a.colors.Subtle, Mono: true, MonoFace: a.editorFont().Face}
		gutter = dc.Canvas.TextWidthStyle(s.numberSample, numberStyle) + markdownPadding
	}
	width := dc.Rect.Width - 2*markdownPadding - gutter
	if width <= 0 {
		return
	}
	a.scheduleMarkdownTOC(p, d, s)
	relaid := false
	size, fonts := a.theme.Metrics.FontSizeM, dc.Canvas.FontGeneration()
	numbering := a.settings.MarkdownHeadingNumbers
	move := s.moveLayout(d)
	if move || s.laidRevision != s.revision || s.laidWidth != width || s.laidSize != size || s.laidFonts != fonts || s.laidHeadingNumbers != numbering {
		// A new width or an image can move the content above the visible source.
		if s.laidRevision == s.revision {
			s.rememberTop()
		}
		style := components.MarkdownStyle{
			Size:         size,
			LineHeight:   markdownLineHeight,
			Image:        s.image,
			HeadingBlock: func(index int) components.MarkdownHeadingStyle { return a.headingStyleFor(s, index) },
			BlockHidden:  s.blockHidden,
		}
		s.height = s.layout(dc.Canvas, style, width, d, move) + 2*markdownPadding
		s.indexWrappedBlocks(dc.Canvas)
		s.win.anchorScroll = -1
		s.laidWidth, s.laidRevision, s.laidHeadingNumbers = width, s.revision, numbering
		s.laidSize, s.laidFonts = size, fonts
		relaid = true
		s.restoreTop()
	}
	if s.toc.pendingJump >= 0 && s.toc.pendingJump < len(s.headings) && s.tocReadyForLayout(numbering) && !s.toc.inflight {
		idx := s.toc.pendingJump
		s.toc.pendingJump = -1
		s.jump(d, idx)
	}
	if s.pendingLine >= 0 && s.revision == d.view.Revision() && (!s.windowed || (s.win.picked && s.shown == s.win.window)) && s.tocReadyForLayout(numbering) && !s.toc.inflight {
		if y, ok := s.yAtSource(s.lineStart(s.pendingLine-s.lineBase) + s.pendingColumn); ok {
			s.scroll = y
		}
		s.pendingLine, s.pendingColumn = -1, 0
		if s.pendingWheelSync {
			s.pendingWheelSync = false
			s.scroll = s.clamp(s.scroll)
			s.leadEditor(d)
		}
	}
	if s.syncScroll && (d.pageMode == pageSplit || s.followOnce) {
		s.followEditor(d.view, relaid || s.followOnce)
		s.followOnce = false
	}
	s.scroll = s.clamp(s.scroll)
	s.layoutScroll = s.scroll
	if s.lineNumbers {
		s.paintLineNumbers(dc.Canvas, gutter-markdownPadding, numberStyle)
	}
	s.paintX = dc.Rect.X + markdownPadding + gutter
	s.paintY = dc.Rect.Y + markdownPadding - s.scroll
	s.view.Paint(dc.Canvas, components.MarkdownPaint{
		Look: components.MarkdownLookFor(a.theme),
		X:    s.paintX, Y: s.paintY,
		Clip:  dc.Rect,
		Links: s.input.Parts(),
	})
}

// Keep labels for a screenful of blocks. Positions always come from the current layout,
// including after images load or a paragraph wraps at a different width.
type markdownNumberLabels [128]struct {
	line int
	text string
}

func (s *markdownPreviewState) blockLine(start int) int {
	if start == 0 && s.shown.firstBlockLine != 0 {
		return s.shown.firstBlockLine
	}
	return s.lineBase + sort.SearchInts(s.lineStarts, start+1)
}

func (s *markdownPreviewState) paintLineNumbers(canvas *gfx.Canvas, width float32, style gfx.TextStyle) {
	anchors := s.view.Anchors()
	if s.numberLabels == nil {
		s.numberLabels = new(markdownNumberLabels)
	}
	top := s.scroll - markdownPadding
	first := sort.Search(len(anchors), func(i int) bool { return anchors[i].Top+markdownLineHeight > top })
	for i := first; i < len(anchors) && anchors[i].Top < top+s.area.Height; i++ {
		block := anchors[i]
		if i > 0 && anchors[i-1].Start == block.Start {
			continue // One HTML source block can produce several layout blocks.
		}
		line := s.blockLine(block.Start)
		if i == 0 && s.layoutWindow.firstBlockLine != 0 {
			line = s.layoutWindow.firstBlockLine
		}
		label := &s.numberLabels[i%len(s.numberLabels)]
		if label.line != line {
			label.line, label.text = line, strconv.Itoa(line)
		}
		rect := gfx.Rect{X: s.area.X + markdownPadding, Y: s.area.Y + block.Top - top, Width: width, Height: markdownLineHeight}
		canvas.LabelAligned(label.text, rect, style, gfx.AlignRight)
	}
}

// clamp keeps a scroll of the page inside it.
func (s *markdownPreviewState) clamp(y float32) float32 {
	return min(max(y, 0), max(s.height-s.area.Height, 0))
}

// lineStart is the byte offset in the source where its line i starts; past the last line it is
// the end. Line i of the source is line lineBase+i of the file.
func (s *markdownPreviewState) lineStart(i int) int {
	if i < 0 {
		return 0
	}
	if i >= len(s.lineStarts) {
		return len(s.source)
	}
	return s.lineStarts[i]
}

// scrollTo puts the offset of the page's source at the top of the native page.
func (s *markdownPreviewState) scrollTo(offset int) {
	s.pendingWheelSync = false
	s.pendingColumn = 0
	if w := s.layoutWindow; w.to != 0 && (offset < w.from || offset >= w.to) {
		s.pendingLine = s.lineBase + sort.SearchInts(s.lineStarts, offset+1) - 1
		return
	}
	if y, ok := s.view.YAtSource(s.source, offset); ok {
		s.scroll = s.clamp(y)
	}
}

// followEditor scrolls the page to the source line at the top of the editor when the editor
// moved or force says to, unless the page moved the editor there itself.
func (s *markdownPreviewState) followEditor(v *editorview.View, force bool) {
	_, scroll := v.ScrollOffset()
	if s.led {
		s.led = false
		s.editorScroll = scroll
		return
	}
	if scroll == s.editorScroll && !force {
		return
	}
	s.editorScroll = scroll
	if y, ok := s.pageOffsetForEditor(v); ok {
		s.scroll = s.clamp(y)
	}
}

// A long line can span several layouts. Hit the left edge of the editor's
// top row so both layout selection and scrolling use the same source byte,
// even when wrapped rows contain different numbers of bytes.
func (s *markdownPreviewState) wrappedRowStart(v *editorview.View, line int) (int, bool) {
	local := line - s.lineBase
	if !v.Wrap() || s.lineStart(local+1)-s.lineStart(local) <= markdownLayoutSpan {
		return 0, false
	}
	_, scroll := v.ScrollOffset()
	row, column, ok := v.PositionAt(0, v.LineTop(0)+scroll)
	if !ok || row != line {
		return 0, false
	}
	offset, ok := v.ByteOffset(line, column)
	return offset - s.byteBase, ok
}

// pageOffsetForEditor is the page scroll that shows at its top the source line at the top of the
// editor, as far into the line's rendering as the editor is into the line.
func (s *markdownPreviewState) pageOffsetForEditor(v *editorview.View) (float32, bool) {
	_, scroll := v.ScrollOffset()
	top := v.LineTop(0) + scroll
	line, ok := v.LineAt(top)
	if !ok {
		// Before the editor was painted it has no lines to read; past its last row the page
		// shows its end.
		if v.LineHeight() > 0 && scroll > 0 {
			return s.height, true
		}
		return 0, false
	}
	start, end := s.lineStart(line-s.lineBase), s.lineStart(line-s.lineBase+1)
	if w := s.layoutWindow; w.to != 0 && (start < w.from || end > w.to) {
		if at, ok := s.wrappedRowStart(v, line); ok {
			y, ok := s.yAtSource(at)
			// Leave a row above the target when only an estimate is available.
			if len(s.wrapped) == 0 {
				y -= markdownLineHeight
			}
			return y, ok
		}
	}
	from, to := v.LineTop(line), v.LineTop(line+1)
	fraction := float32(0)
	if to > from {
		fraction = min(max((top-from)/(to-from), 0), 1)
	}
	y0, ok := s.yAtSource(start)
	if !ok {
		return 0, false
	}
	y1, ok := s.yAtSource(end)
	if !ok {
		y1 = y0
	}
	return y0 + (y1-y0)*fraction, true
}

// editorOffsetForPage is the editor scroll that shows at its top the source line at the top of
// the page, as far into the line as the page is into its rendering.
func (s *markdownPreviewState) editorOffsetForPage(v *editorview.View) (float32, bool) {
	if v.LineHeight() <= 0 || len(s.lineStarts) == 0 {
		return 0, false
	}
	offset, ok := s.sourceAtTop()
	if !ok {
		return 0, false
	}
	line := max(sort.SearchInts(s.lineStarts, offset+1)-1, 0)
	if w := s.layoutWindow; w.to != 0 && v.Wrap() &&
		(s.lineStart(line) < w.from || s.lineStart(line+1) > w.to) {
		// A partial layout's progress covers only its slice of the
		// line. Use the same source byte as the editor's wrap layout.
		return v.SourceRowOffset(s.byteBase + offset), true
	}
	fraction := float32(0)
	y0, ok0 := s.yAtSource(s.lineStart(line))
	y1, ok1 := s.yAtSource(s.lineStart(line + 1))
	if ok0 && ok1 && y1 > y0 {
		fraction = min(max((s.scroll-y0)/(y1-y0), 0), 1)
	}
	origin := v.LineTop(0)
	line += s.lineBase
	from, to := v.LineTop(line)-origin, v.LineTop(line+1)-origin
	return from + (to-from)*fraction, true
}

// leadEditor scrolls the source beside the page to the line at the page's top.
func (s *markdownPreviewState) leadEditor(d *document) {
	if d.pageMode == pageSplit {
		s.moveEditor(d)
	}
}

// moveEditor scrolls d's editor to the source line at the page's top.
func (s *markdownPreviewState) moveEditor(d *document) {
	var y float32
	var ok bool
	if s.web != nil {
		y, ok = editorOffsetForLine(d, s.web.line)
	} else {
		y, ok = s.editorOffsetForPage(d.view)
	}
	if ok {
		s.setEditorScroll(d, y)
	}
}

func (s *markdownPreviewState) setEditorScroll(d *document, y float32) {
	x, _ := d.view.ScrollOffset()
	d.view.SetScrollOffset(x, y)
	s.led = true
}

// followMarkdownLink opens what a link of d's page points at (followDocumentLink), an anchor at
// the heading it names.
func (a *App) followMarkdownLink(p *project, d *document, s *markdownPreviewState, destination string) {
	a.followDocumentLink(p, d.path, destination, func(anchor string) {
		if d.markdown == s {
			if index := s.headingIndex(anchor); index >= 0 {
				a.jumpMarkdownHeading(p, d, s, index)
			}
		}
	})
}

// followDocumentLink opens what a link of the page of path points at, as Core resolves it: a web
// or mail address in the system's browser or mail client, a file in the editor, or an anchor of
// the page through anchor, when the page has anchors. Another scheme is not followed: a preview
// never launches a local handler from a file's content. The file is looked at off the window
// thread.
func (a *App) followDocumentLink(p *project, path, destination string, anchor func(string)) {
	kernel, ok := a.kernel.(markdownKernel)
	if !ok {
		return
	}
	root := p.previewWorkspaceRoot()
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		target, err := kernel.ResolveMarkdownReference(ctx, path, root, destination, core.MarkdownLink)
		if err != nil {
			return func(a *App) {
				a.operationFailed("preview_link", err)
			}
		}
		if target.Kind == "file" {
			if info, err := os.Stat(target.Path); err != nil || info.IsDir() {
				return nil
			}
		}
		return func(a *App) {
			switch target.Kind {
			case "external":
				if err := openURL(target.URL); err != nil {
					a.operationFailed("preview_link", err)
				}
			case "anchor":
				if anchor != nil {
					anchor(target.Anchor)
				}
			case "file":
				a.openFileAtPosition(p, target.Path, 0, 0)
			}
		}
	})
}

// headingIndex finds the heading an anchor names, matching GitHub's slug of the heading text.
func (s *markdownPreviewState) headingIndex(anchor string) int {
	want := strings.ToLower(strings.TrimSpace(anchor))
	for index, heading := range s.headings {
		slug := strings.ToLower(strings.TrimSpace(heading.text))
		slug = strings.ReplaceAll(slug, " ", "-")
		if slug == want {
			return index
		}
	}
	return -1
}
