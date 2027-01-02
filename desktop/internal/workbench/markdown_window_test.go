package workbench

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/1lck/Lithe-IDEA/desktop/internal/webpreview"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

// bigMarkdown is a file of parts as longMarkdown's, five source lines a part, over
// markdownPreviewMaxBytes: part i's heading is on line 5*(i-1), from 0.
func bigMarkdown(parts int) string {
	var b strings.Builder
	for i := 1; i <= parts; i++ {
		fmt.Fprintf(&b, "## Part %d\n\nParagraph %d line one.\nline two.\n\n", i, i)
	}
	return b.String()
}

const bigMarkdownParts = 40000

func TestMarkdownFenceFollowsOpeningAndClosingLines(t *testing.T) {
	cases := []struct {
		lines []string
		open  string
	}{
		{[]string{"text", "```go", "code"}, "```go"},
		{[]string{"   ~~~", "```", "still code"}, "   ~~~"},
		{[]string{"```go", "code", "```"}, ""},
		{[]string{"````", "```", "code"}, "````"},
		{[]string{"````", "`````  "}, ""},
		{[]string{"```", "``` not a closing line"}, "```"},
		{[]string{"    ```", "indented code, not a fence"}, ""},
		{[]string{"``` a `code span` line"}, ""},
		{[]string{"~~~ a `tick` in the info string"}, "~~~ a `tick` in the info string"},
		{[]string{"``", "two are not a fence"}, ""},
		{[]string{"```go\r", "code\r", "```\r"}, ""},
	}
	for _, c := range cases {
		var f markdownFence
		for _, line := range c.lines {
			f.follow(line)
		}
		if f.opener != c.open {
			t.Errorf("after %q the scan is in %q, want %q", c.lines, f.opener, c.open)
		}
	}
}

// The cuts of a text are line starts at least a span apart, each with its line number and the
// fence that is open there, whatever the chunks of the rope the lines are read from.
func TestScanMarkdownCutsKeepsTheFenceOfEachCut(t *testing.T) {
	var b strings.Builder
	b.WriteString(bigMarkdown(4000))
	fenceStart := b.Len()
	b.WriteString("```go\n")
	for b.Len() < fenceStart+5*markdownCutSpan {
		b.WriteString("\tcall(1) // 注释 without a blank line\n")
	}
	fenceEnd := b.Len()
	b.WriteString("```\n\n")
	b.WriteString(bigMarkdown(4000))
	// A paragraph without a blank line for longer than a cut waits.
	b.WriteString(strings.Repeat("words of one long paragraph\n", 3*markdownCutSpan/28))
	text := b.String()
	cuts, err := scanMarkdownCuts(context.Background(), rope.New([]byte(text)))
	if err != nil || cuts.length != len(text) {
		t.Fatalf("length %d, error %v", cuts.length, err)
	}
	if len(cuts.cuts) < 10 || cuts.cuts[0] != (markdownCut{}) {
		t.Fatalf("%d cuts, the first %+v", len(cuts.cuts), cuts.cuts[0])
	}
	inFence, afterBlank := 0, 0
	for i, cut := range cuts.cuts[1:] {
		before := cuts.cuts[i]
		if cut.offset-before.offset < markdownCutSpan || cut.offset >= len(text) || text[cut.offset-1] != '\n' {
			t.Fatalf("cut %d at %d, after the cut at %d, is not a line start a span on", i+1, cut.offset, before.offset)
		}
		if want := strings.Count(text[:cut.offset], "\n"); cut.line != want {
			t.Fatalf("cut at %d is line %d, want %d", cut.offset, cut.line, want)
		}
		wantFence := ""
		if cut.offset > fenceStart && cut.offset <= fenceEnd {
			wantFence = "```go"
			inFence++
		}
		if cut.fence != wantFence {
			t.Fatalf("cut at %d is in fence %q, want %q", cut.offset, cut.fence, wantFence)
		}
		if cut.fence == "" && strings.HasSuffix(text[:cut.offset], "\n\n") {
			afterBlank++
		} else if cut.fence == "" && cut.offset-before.offset < 2*markdownCutSpan {
			t.Fatalf("cut at %d splits a paragraph %d bytes after the cut before", cut.offset, cut.offset-before.offset)
		}
	}
	if inFence < 3 || afterBlank < 3 {
		t.Fatalf("%d cuts in the fenced block and %d after a blank line", inFence, afterBlank)
	}

	// A window that starts in the fenced block is given the fence, and its lines and bytes are
	// the file's from its bases on.
	anchor := fenceStart + 4*markdownCutSpan
	w := cuts.window(anchor)
	source := w.source(rope.New([]byte(text)))
	if w.fence != "```go" || !strings.HasPrefix(source, "```go\n\tcall(1)") {
		t.Fatalf("the window for a line in the fenced block starts %.20q in fence %q", source, w.fence)
	}
	if want := strings.Count(text[:fenceStart], "\n") + 1; w.firstBlockLine != want {
		t.Fatalf("repeated fence starts at line %d, want original line %d", w.firstBlockLine, want)
	}
	// Paint the repeated opener at both a source cut and a later layout cut.
	s := markdownPreviewState{shown: w, lineBase: w.lineBase(), area: gfx.Rect{Height: 100}, lineStarts: []int{0}}
	s.source, _, _ = strings.Cut(source, "\n```")
	for i := range s.source {
		if s.source[i] == '\n' {
			s.lineStarts = append(s.lineStarts, i+1)
		}
	}
	markdownhtml.Parse(&s.parsed, s.source)
	for _, at := range []int{0, 2 * markdownLayoutSpan} {
		var canvas gfx.Canvas
		s.parseLayoutWindow(at)
		s.view.Layout(&canvas, components.MarkdownStyle{}, &s.doc, 600)
		s.paintLineNumbers(&canvas, 80, gfx.TextStyle{Size: 12, Mono: true})
		if labels := canvas.Texts(); len(labels) != 1 || labels[0].Value != fmt.Sprint(w.firstBlockLine) {
			t.Fatalf("at byte %d painted fence line %v, want original opener %d", at, labels, w.firstBlockLine)
		}
	}
	if !w.holds(anchor, len(text)) || w.from > anchor-markdownWindowBefore || w.to < anchor+markdownWindowAfter {
		t.Fatalf("the window %d to %d does not hold the line at %d", w.from, w.to, anchor)
	}
	if w.from == 0 || w.holds(w.from+markdownWindowMargin-1, len(text)) {
		t.Fatal("the window holds a line within the margin of its start")
	}
	if early := cuts.window(markdownWindowBefore); early.to >= len(text) || early.holds(early.to-markdownWindowMargin+1, len(text)) {
		t.Fatal("a window that ends before the text holds a line within the margin of its end")
	}
	if source[1+len(w.fence):] != text[w.from:w.to] || w.byteBase()+len(w.fence)+1 != w.from {
		t.Fatal("the window's source is not the text from its byte base on")
	}
	if got := strings.Count(text[:w.from], "\n"); w.lineBase()+1 != got {
		t.Fatalf("the window's second line is the file's line %d, want %d", w.lineBase()+1, got)
	}
	// The windows at the text's ends reach them and hold every line near them.
	if first := cuts.window(0); first.from != 0 || first.fence != "" || !first.holds(0, len(text)) || first.lineBase() != 0 {
		t.Fatalf("the first window is %+v", first)
	}
	if last := cuts.window(len(text) - 1); last.to != len(text) || !last.holds(len(text)-1, len(text)) {
		t.Fatalf("the last window is %+v", last)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := scanMarkdownCuts(ctx, rope.New([]byte(strings.Repeat(text, 4)))); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled scan: %v", err)
	}
}

func TestMarkdownLayoutCutInsideCodeDoesNotCloseFence(t *testing.T) {
	body := "~~~" + strings.Repeat(" ", markdownLayoutSpan+markdownLineHead) + "\n## still code"
	s := markdownPreviewState{source: "~~~\n" + strings.Repeat("a", 2000) + body + "\n~~~\n## Tail\n"}
	s.lineStarts = []int{0}
	for i := range s.source {
		if s.source[i] == '\n' {
			s.lineStarts = append(s.lineStarts, i+1)
		}
	}
	markdownhtml.Parse(&s.parsed, s.source)
	// Only spaces follow the inline tildes on this line.
	at := strings.Index(s.source, body) + markdownLayoutSpan + markdownLineHead
	s.parseLayoutWindow(at)
	if len(s.doc.Blocks) != 2 || s.doc.Blocks[0].Text != body || s.doc.Blocks[1].Start != strings.Index(s.source, "## Tail") {
		t.Fatal("inline tildes changed the code body or the following heading offset")
	}
}

func TestMarkdownNativeIndependentScrollAcrossWindowThreshold(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	var text strings.Builder
	for i := 1; i <= 4096; i++ {
		fmt.Fprintf(&text, "## Part %04d\n%242s\n", i, "")
	}
	if text.Len() != markdownPreviewMaxBytes {
		t.Fatalf("expected exactly one full page, got %d bytes", text.Len())
	}
	d := openMarkdown(t, h, text.String())
	s := d.markdown
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	clickMarkdownSwitch(t, h, "desktop.markdown.sourceLineNumbers", true)
	const line = 4096 // Part 2049, zero-based
	target, _ := s.view.YAtSource(s.source, s.lineStart(line))
	scrollMarkdown(t, h, s.area, target)
	checkTop := func() {
		t.Helper()
		if got := markdownNumbers(h, s); len(got) == 0 || got[0] != line+1 || s.lineBase+pageTopLine(s) != line {
			t.Fatalf("window base %d, top line %d, labels %v", s.lineBase, pageTopLine(s), got)
		}
		for _, label := range h.driver.Snapshot().Labels {
			if label.Value == "Part 2049" && label.Bounds.X >= s.area.X &&
				label.Bounds.Y >= s.area.Y && label.Bounds.Y < s.area.Y+markdownPadding+markdownLineHeight {
				return
			}
		}
		t.Fatal("Part 2049 is not at the preview top")
	}
	checkTop()
	h.app.post(func(a *App) { a.insertForTest(d, "x") })
	h.await("window after append", func() bool {
		return s.windowed && s.revision == d.view.Revision() && s.laidRevision == s.revision
	})
	checkTop()
	if !d.view.Undo() {
		t.Fatal("could not undo the append")
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if s.windowed || s.revision != d.view.Revision() {
		t.Fatal("undo did not restore the whole document")
	}
	checkTop()
}

// A Markdown file over the size rendered whole shows a window of its source in the web page,
// with how many lines of the file come before it, and another window once the source is
// scrolled out of the one shown; an edit is rendered in the window it is in.
func TestMarkdownWebPageRendersALargeFileAWindowAtATime(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	pages := fakePreviews(h)
	text := bigMarkdown(bigMarkdownParts)
	if len(text) <= markdownPreviewMaxBytes {
		t.Fatalf("the file is %d bytes", len(text))
	}
	d := openMarkdown(t, h, text)
	s := d.markdown
	if len(*pages) != 1 || s == nil || s.web == nil {
		t.Fatalf("the Markdown file opened %d web pages", len(*pages))
	}
	page := (*pages)[0]
	h.await("the first window's HTML", func() bool { return s.web.html != "" })
	if s.too || h.showsWrapped(i18n.Shared(h.app.language(), "desktop.markdown.tooLarge")) {
		t.Fatal("the page says the file is too large")
	}
	w := s.web
	if w.base != 0 || w.window.from != 0 || w.window.to >= len(text) || w.window.to < markdownWindowAfter {
		t.Fatalf("the first window is %+v with %d lines before it", w.window, w.base)
	}
	if !strings.Contains(w.html, ">Part 1<") || strings.Contains(w.html, fmt.Sprintf(">Part %d<", bigMarkdownParts)) {
		t.Fatal("the first window's HTML is not the start of the file alone")
	}
	page.load()
	if renders := sentOf[markdownPageRender](page); len(renders) != 1 || renders[0].Base != 0 {
		t.Fatalf("the loaded page was given %d renders", len(renders))
	}

	// The source scrolled far down, the page is given the window around its top line.
	part := bigMarkdownParts * 3 / 4
	line := 5 * (part - 1)
	h.app.post(func(a *App) {
		x, _ := d.view.ScrollOffset()
		d.view.SetScrollOffset(x, d.view.LineTop(line)-d.view.LineTop(0))
		a.invalidator.Invalidate()
	})
	h.await("the window around the source's line", func() bool { return len(sentOf[markdownPageRender](page)) == 2 })
	render := sentOf[markdownPageRender](page)[1]
	if render.Base <= 0 || render.Base >= line || render.Base != w.window.lineBase() || strings.Count(text[:w.window.from], "\n") != render.Base {
		t.Fatalf("the window from byte %d was sent with %d lines before it, the source at line %d", w.window.from, render.Base, line)
	}
	if !strings.Contains(render.HTML, fmt.Sprintf(">Part %d<", part)) || strings.Contains(render.HTML, ">Part 1<") {
		t.Fatal("the window's HTML does not hold the part at the source's top alone")
	}
	scrolls := sentOf[markdownPageScroll](page)
	if last := scrolls[len(scrolls)-1]; int(last.Line) != line+1 {
		t.Fatalf("the page was scrolled to line %v, want the file's line %d", last.Line, line+1)
	}
	// A line the page reports is the file's: the source follows it without another window.
	page.config.OnMessage(webpreview.Message{Type: "scrolled", Line: float64(line + 11)})
	h.settle()
	if got := editorTopLine(d); got != line+10 {
		t.Fatalf("the source's top line is %d, want %d", got, line+10)
	}
	if got := len(sentOf[markdownPageRender](page)); got != 2 {
		t.Fatalf("a scroll inside the window rendered again: %d renders", got)
	}

	// An edit is rendered in its window.
	h.app.post(func(a *App) {
		d.view.GoToLine(line + 3)
		a.insertForTest(d, "Appendix words ")
	})
	h.await("the edit's rendering", func() bool { return len(sentOf[markdownPageRender](page)) >= 3 })
	renders := sentOf[markdownPageRender](page)
	if last := renders[len(renders)-1]; !strings.Contains(last.HTML, "Appendix words") || last.Revision != d.view.Revision() || last.Base <= 0 {
		t.Fatalf("the edit was rendered at revision %d with %d lines before the window", last.Revision, last.Base)
	}
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	_, scroll := d.view.ScrollOffset()
	scrollMarkdown(t, h, editorRect(h, d), -scroll)
	if editorTopLine(d) != 0 || s.win.window != w.window || w.rendering >= 0 || w.base == 0 {
		t.Fatal("scrolling the source independently replaced the web preview window")
	}
}

// Without a web page, the page Viva draws shows a window of a large file too: its headings are
// on the file's lines, and it follows the source to another window.
func TestMarkdownNativePageRendersALargeFileAWindowAtATime(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	text := bigMarkdown(bigMarkdownParts)
	d := openMarkdown(t, h, text)
	s := d.markdown
	if s == nil || s.web != nil {
		t.Fatal("the page is not the native one")
	}
	h.await("the first window", func() bool { return s.win.picked && s.source != "" })
	if s.too || !s.windowed || s.lineBase != 0 || len(s.source) >= len(text) || len(s.headings) == 0 || s.headings[0].text != "Part 1" {
		t.Fatalf("the first window: too %t, windowed %t, base %d, %d bytes, %d headings", s.too, s.windowed, s.lineBase, len(s.source), len(s.headings))
	}
	part := bigMarkdownParts / 2
	line := 5 * (part - 1)
	h.app.post(func(a *App) {
		x, _ := d.view.ScrollOffset()
		d.view.SetScrollOffset(x, d.view.LineTop(line)-d.view.LineTop(0))
		a.invalidator.Invalidate()
	})
	h.await("the window around the source's line", func() bool { return s.lineBase > 0 && s.laidRevision == s.revision })
	h.settle()
	if s.lineBase >= line || strings.Count(text[:s.byteBase], "\n") != s.lineBase || s.source != text[s.shown.from:s.shown.to] {
		t.Fatalf("the window shown has %d lines and %d bytes before it, the source at line %d", s.lineBase, s.byteBase, line)
	}
	found := false
	for _, heading := range s.headings {
		if heading.text == fmt.Sprintf("Part %d", part) {
			found = heading.line == float64(line+1)
		}
	}
	if !found {
		t.Fatalf("the window's headings do not have Part %d on the file's line %d", part, line+1)
	}
	// The page is at the source's line: the source's place read back from the page is the line.
	offset, ok := s.editorOffsetForPage(d.view)
	_, scroll := d.view.ScrollOffset()
	if !ok || offset < scroll-d.view.LineHeight() || offset > scroll+d.view.LineHeight() {
		t.Fatalf("the page is at the source's offset %v (%t), the source at %v", offset, ok, scroll)
	}

	clickMarkdownSwitch(t, h, "desktop.markdown.sourceLineNumbers", true)
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	scrollMarkdown(t, h, editorRect(h, d), -scroll)
	if got := markdownNumbers(h, s); editorTopLine(d) != 0 || len(got) == 0 || got[0] != line+1 {
		t.Fatalf("independent preview lost absolute line %d: %v", line+1, got)
	}
	// Scroll the preview itself into the margin so the cut changes under the same heading.
	before := s.shown
	if len(s.headings) < 2 {
		t.Fatal("window has no second heading")
	}
	next := s.headings[1]
	y, _ := s.view.YAtSource(s.source, next.start)
	scrollMarkdown(t, h, s.area, y-s.scroll)
	if got := markdownNumbers(h, s); s.shown == before || editorTopLine(d) != 0 || len(got) == 0 || got[0] != int(next.line) {
		t.Fatalf("preview after changing windows: want line %.0f, got %v, source at %d", next.line, got, editorTopLine(d))
	}
	s.showLine(d, 55)
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := markdownNumbers(h, s); s.lineBase != 0 || len(got) == 0 || got[0] != 56 {
		t.Fatalf("explicit jump did not return to file line 56: %v", got)
	}
}
