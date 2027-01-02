package workbench

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/webpreview"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

func clickMarkdownSwitch(t testing.TB, h *harness, id string, want bool) {
	t.Helper()
	label := i18n.Shared(h.app.language(), id)
	hit := h.pageHit(label)
	if hit.Role != gfx.RoleSwitch || hit.Checked == want {
		t.Fatalf("%q before click: role %v, checked %v, want switch checked %v", label, hit.Role, hit.Checked, !want)
	}
	h.sendClick(center(hit.Bounds))
	if h.pageHit(label).Checked != want {
		t.Fatalf("%q did not switch to %v", label, want)
	}
}

func scrollMarkdown(t testing.TB, h *harness, area gfx.Rect, delta float32) {
	t.Helper()
	if err := h.driver.Scroll(gfx.ScrollEvent{X: area.X + 20, Y: area.Y + 40, DeltaY: delta, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestMarkdownSplitScrollSwitch(t *testing.T) {
	for _, renderer := range []string{"native", "web"} {
		t.Run(renderer, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			var pages *[]*fakePreview
			if renderer == "web" {
				pages = fakePreviews(h)
			}
			d := openMarkdown(t, h, longMarkdown())
			s := d.markdown
			var page *fakePreview
			if pages != nil {
				if len(*pages) != 1 || s.web == nil {
					t.Fatal("expected a web preview")
				}
				page = (*pages)[0]
				h.await("Markdown HTML", func() bool { return s.web.html != "" })
				page.load()
				page.config.OnMessage(webpreview.Message{Type: "rendered", Revision: d.view.Revision(), Headings: longMarkdownHeadings()})
				h.await("web contents button", func() bool {
					return controlShown(h, i18n.Shared(h.app.language(), "desktop.markdown.contents"))
				})
				if _, ok := h.findPageHit(i18n.Shared(h.app.language(), "desktop.markdown.sourceLineNumbers")); ok {
					t.Fatal("web preview offered native line numbers")
				}
			}
			checkPage := func(line int) {
				t.Helper()
				if page != nil {
					sent := sentOf[markdownPageScroll](page)
					if len(sent) == 0 || math.Abs(sent[len(sent)-1].Line-float64(line+1)) > 0.01 {
						t.Fatalf("want web scroll to file line %d, got %+v", line+1, sent)
					}
				} else if got := pageTopLine(s); got != line {
					t.Fatalf("preview at line %d, want %d", got, line)
				}
			}
			scrollPage := func(line int) {
				t.Helper()
				if page != nil {
					page.config.OnMessage(webpreview.Message{Type: "scrolled", Line: float64(line + 1)})
					if err := h.driver.Pump(); err != nil {
						t.Fatal(err)
					}
				} else {
					target, _ := s.view.YAtSource(s.source, s.lineStart(line))
					scrollMarkdown(t, h, s.area, target-s.scroll)
					checkPage(line)
				}
			}

			const syncID = "desktop.markdown.syncScroll"
			clickMarkdownSwitch(t, h, syncID, false)
			scrollMarkdown(t, h, editorRect(h, d), 95*d.view.LineHeight())
			checkPage(0)
			scrollPage(45)
			if line := editorTopLine(d); line != 95 {
				t.Fatalf("independent preview moved the source to %d", line)
			}
			if page != nil {
				if sent := sentOf[markdownPageScroll](page); len(sent) != 1 {
					t.Fatalf("unexpected scroll while detached: %+v", sent)
				}
				page.load()
				checkPage(45)
			}
			h.clickNamed(i18n.Shared(h.app.language(), "editor.markdownPreviewView"))
			if _, shown := h.findPageHit(i18n.Shared(h.app.language(), syncID)); shown {
				t.Fatal("single view offered scroll sync")
			}
			h.clickNamed(i18n.Shared(h.app.language(), "editor.markdownSplitView"))
			if editorTopLine(d) != 95 || h.pageHit(i18n.Shared(h.app.language(), syncID)).Checked {
				t.Fatal("returning to split view lost the independent source position or switch")
			}
			checkPage(45)
			if page != nil {
				h.click(center(h.hitLabeled(i18n.Shared(h.app.language(), "desktop.markdown.contents"))))
				h.settle()
				outlines := sentOf[markdownPageOutline](page)
				if len(outlines) == 0 || !outlines[len(outlines)-1].Open {
					t.Fatal("detached web preview did not open its outline")
				}
				for _, label := range h.driver.Snapshot().Labels {
					if label.Value == "Part 12" {
						t.Fatal("the host drew an outline over the web preview")
					}
				}
				page.config.OnMessage(webpreview.Message{Type: "jumped", Line: 56})
				h.settle()
				if s.web.line != 56 {
					t.Fatalf("outline selected source line %v, want 56", s.web.line)
				}
			} else {
				chooseMarkdownHeading(t, h, s, "Part 12")
				checkPage(55)
			}
			if line := editorTopLine(d); line != 55 {
				t.Fatalf("explicit jump left the source at %d", line)
			}
			scrollPage(25)
			if line := editorTopLine(d); line != 55 {
				t.Fatalf("choosing a heading reconnected scrolling: source at %d", line)
			}
			clickMarkdownSwitch(t, h, syncID, true)
			checkPage(55)
			scrollPage(75)
			if line := editorTopLine(d); line != 75 {
				t.Fatalf("source did not follow the preview after reconnecting: %d", line)
			}
			scrollMarkdown(t, h, editorRect(h, d), 10*d.view.LineHeight())
			checkPage(85)

			// Structure navigates both panes even when scrolling is independent.
			clickMarkdownSwitch(t, h, syncID, false)
			showStructure(t, h, d)
			h.clickNamed("Part 12")
			if line, _ := d.view.CaretUTF16(); line != 55 {
				t.Fatalf("Structure moved the caret to line %d, want 55", line)
			}
			checkPage(55)
			before := editorTopLine(d)
			scrollPage(25)
			if line := editorTopLine(d); line != before {
				t.Fatalf("scrolling after Structure jump moved the source from %d to %d", before, line)
			}
		})
	}
}

// Read only the number column of the preview, excluding the editor's gutter.
func markdownNumbers(h *harness, s *markdownPreviewState) []int {
	var numbers []int
	for _, label := range h.driver.Snapshot().Labels {
		if !label.Mono || label.Bounds.X < s.area.X || label.Bounds.X >= s.area.Right()-s.laidWidth-markdownPadding ||
			label.Bounds.Bottom() <= s.area.Y || label.Bounds.Y >= s.area.Bottom() {
			continue
		}
		if n, err := strconv.Atoi(label.Value); err == nil {
			numbers = append(numbers, n)
		}
	}
	return numbers
}

func TestMarkdownNativeSourceLineNumbers(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, "# Title\n\n"+strings.Repeat("wrapped text ", 18)+"\n\n```\none\ntwo\n```\n\n## End\n")
	s := d.markdown
	full := s.laidWidth
	const id = "desktop.markdown.sourceLineNumbers"
	clickMarkdownSwitch(t, h, id, true)
	anchors := s.view.Anchors()
	if s.laidWidth >= full || len(anchors) < 2 || anchors[1].Bottom-anchors[1].Top <= markdownLineHeight {
		t.Fatal("number column did not narrow the page or the paragraph did not wrap")
	}
	if got := markdownNumbers(h, s); !slices.Equal(got, []int{1, 3, 5, 10}) {
		t.Fatalf("block start lines after wrapping: %v", got)
	}
	clickMarkdownSwitch(t, h, id, false)
	if s.laidWidth != full || len(markdownNumbers(h, s)) != 0 {
		t.Fatal("hiding line numbers did not restore the full page")
	}
}

func markdownMarkerVisible(h *harness, s *markdownPreviewState, marker string) bool {
	// The marker itself may wrap across two painted rows.
	var visible strings.Builder
	for _, label := range h.driver.Snapshot().Labels {
		if label.Bounds.X >= s.area.X && label.Bounds.X < s.area.Right() &&
			label.Bounds.Y >= s.area.Y && label.Bounds.Bottom() <= s.area.Bottom() {
			visible.WriteString(label.Value)
		}
	}
	return strings.Contains(visible.String(), marker)
}

func TestMarkdownNativeSparseWrappedLine(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	gap := strings.Repeat(" ", 20000)
	d := openMarkdown(t, h, "Start"+gap+"MIDDLE"+gap+"End\n"+strings.Repeat("x\n", 21000))
	s := d.markdown
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	if s.layoutWindow.to == 0 || s.height > s.area.Height || !markdownMarkerVisible(h, s, "Start") {
		t.Fatalf("expected a sparse first layout, got %+v at height %v", s.layoutWindow, s.height)
	}
	for _, step := range []struct {
		delta  float32
		marker string
	}{{100, "MIDDLE"}, {100, "End"}, {-100, "MIDDLE"}, {-100, "Start"}} {
		for range 8 {
			scrollMarkdown(t, h, s.area, step.delta)
			if markdownMarkerVisible(h, s, step.marker) {
				break
			}
		}
		if !markdownMarkerVisible(h, s, step.marker) {
			t.Fatalf("wheel %v missed %s, layout %+v", step.delta, step.marker, s.layoutWindow)
		}
	}
}

func TestMarkdownNativeReconnectWithinWrappedLine(t *testing.T) {
	t.Run("separate paragraph", func(t *testing.T) { reconnectWrappedLine(t, "\n\n") })
	t.Run("same paragraph", func(t *testing.T) { reconnectWrappedLine(t, "\n") })
}

func reconnectWrappedLine(t *testing.T, separator string) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.softWrap = true
	const quarter, middle, tail = "QUARTER", "MIDDLE", "TAIL"
	line := strings.Repeat("x", 16<<10) + quarter + strings.Repeat("x", (16<<10)-len(quarter)) +
		middle + strings.Repeat("x", (32<<10)-len(middle)-len(tail)) + tail
	d := openMarkdown(t, h, line+separator+strings.Repeat("x\n", 21000))
	s := d.markdown
	cols := d.view.WrapColumns()
	if cols <= 0 || s.layoutWindow.to == 0 {
		t.Fatal("expected wrapped source and a windowed native layout")
	}
	const syncID = "desktop.markdown.syncScroll"
	for _, marker := range []string{middle, tail, quarter} {
		clickMarkdownSwitch(t, h, syncID, false)
		// Each ASCII byte occupies one editor cell. Leave one row above the marker.
		row := strings.Index(line, marker)/cols - 1
		_, scroll := d.view.ScrollOffset()
		scrollMarkdown(t, h, editorRect(h, d), float32(row)*d.view.LineHeight()-scroll)
		clickMarkdownSwitch(t, h, syncID, true)
		if !markdownMarkerVisible(h, s, marker) {
			t.Fatalf("%s not visible at preview scroll %v, layout %+v", marker, s.scroll, s.layoutWindow)
		}
		if marker == quarter || marker == tail {
			delta := float32(2 * markdownLineHeight)
			if marker == tail {
				delta = -delta // Stay on the long line.
			}
			scrollMarkdown(t, h, s.area, delta)
			_, after := d.view.ScrollOffset()
			if delta := math.Abs(float64(after/d.view.LineHeight()) - float64(row)); delta > 8 {
				t.Fatalf("preview moved two rows near %s, source jumped %.1f rows", marker, delta)
			}
			at, ok := s.sourceAtTop()
			if !ok || int(after/d.view.LineHeight()) != at/cols {
				t.Fatalf("source row %.1f does not follow preview byte %d (%d columns)", after/d.view.LineHeight(), at, cols)
			}
		}
	}
}

func TestMarkdownNativeReconnectAfterWrappedCodeLine(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.softWrap = true
	prefix := "```\n" + strings.Repeat("x", 64<<10) + "\n"
	d := openMarkdown(t, h, prefix+"TARGET\n"+strings.Repeat("x\n", 21000)+"```\n")
	s := d.markdown
	const syncID = "desktop.markdown.syncScroll"
	clickMarkdownSwitch(t, h, syncID, false)
	scrollMarkdown(t, h, editorRect(h, d), d.view.LineTop(2)-d.view.LineTop(0))
	clickMarkdownSwitch(t, h, syncID, true)
	if !markdownMarkerVisible(h, s, "TARGET") {
		t.Fatalf("TARGET missing after reconnect at %v, layout %+v", s.scroll, s.layoutWindow)
	}
	scrollMarkdown(t, h, s.area, -2*markdownLineHeight)
	at, ok := s.sourceAtTop()
	_, scroll := d.view.ScrollOffset()
	if !ok || at < len(prefix)-512 || at >= len(prefix) || scroll != d.view.SourceRowOffset(at) {
		t.Fatalf("preview byte %d before TARGET at %d, editor scroll %v", at, len(prefix), scroll)
	}
}

func TestMarkdownNativeWrappedFenceReachesLastHeading(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	const rows = 10001
	line := strings.Repeat("x", 40)
	const last = "end-of-code"
	d := openMarkdown(t, h, "```\n"+strings.Repeat(line+"\n", rows-1)+last+line[len(last):]+"\n```\n\n## Tail\n")
	s := d.markdown
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	// Fit exactly 40 cells before the gutter takes some of them.
	first, ok := s.view.CaretAt(0)
	second, nextOK := s.view.CaretAt(1)
	if !ok || !nextOK || second.X <= first.X || len(s.view.Codes()) != 1 {
		t.Fatal("missing code cell geometry")
	}
	frame := h.driver.Snapshot()
	delta := 40.5*(second.X-first.X) - s.view.Codes()[0].Body.Width
	if err := h.driver.Resize(frame.Width+int(2*delta), frame.Height); err != nil {
		t.Fatal(err)
	}
	for _, numbered := range []bool{false, true} {
		if numbered {
			scrollMarkdown(t, h, s.area, -s.height)
			clickMarkdownSwitch(t, h, "desktop.markdown.sourceLineNumbers", true)
		}
		start, ok := s.view.CaretAt(0)
		end, endOK := s.view.CaretAt(len(line) - 1)
		if !ok || !endOK || (end.Y > start.Y) != numbered {
			t.Fatalf("numbered %v: first code line runs from %v to %v", numbered, start, end)
		}
		if numbered {
			// Wheel into the next portion of the same fence before using the outline.
			before := s.view.Anchors()[0].End
			scrollMarkdown(t, h, s.area, s.height)
			if got := s.view.Anchors(); len(got) == 0 || got[0].End <= before || got[0].Start >= before || pageTopLine(s) == 0 {
				t.Fatalf("no overlapping continuation after byte %d", before)
			}
		}
		chooseMarkdownHeading(t, h, s, "Tail")
		var code, heading bool
		for _, label := range h.driver.Snapshot().Labels {
			if label.Bounds.X >= s.area.X && label.Bounds.Y >= s.area.Y && label.Bounds.Bottom() <= s.area.Bottom() {
				code = code || strings.HasPrefix(label.Value, last)
				heading = heading || label.Value == "Tail"
			}
		}
		if !code || !heading || numbered && !slices.Contains(markdownNumbers(h, s), rows+4) {
			t.Fatalf("numbered %v: last code visible %v, heading %v, lines %v", numbered, code, heading, markdownNumbers(h, s))
		}
	}
}

func TestMarkdownNativeParagraphAcrossSourceAndLayoutWindows(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	// The first forced cut sees only indentation in its bounded lookahead.
	text := strings.Repeat("x\n", 65536) + strings.Repeat(" ", 512) + strings.Repeat("x\n", 524288-65536) +
		strings.Repeat("x"+strings.Repeat(" ", 1022)+"\n", 8) + "## Tail\n"
	d := openMarkdown(t, h, text)
	s := d.markdown
	h.await("first source window", func() bool { return s.win.picked && s.source != "" })
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	clickMarkdownSwitch(t, h, "desktop.markdown.sourceLineNumbers", true)
	// The preview contents only cover the current window. Jump from outside it.
	for _, line := range []int{524297, 1, 524297} {
		s.showLine(d, line-1)
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		want := []int{1, 524297}
		if line == 1 {
			want = want[:1]
		}
		if got := markdownNumbers(h, s); !slices.Equal(got, want) {
			t.Fatalf("jump to %d: visible block lines %v, want %v", line, got, want)
		}
	}
}

func TestMarkdownNativeHeadingAfterInlineFenceCut(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	// The layout cut before Tail lands exactly on the inline tildes.
	text := strings.Repeat("x\n", 21000) + strings.Repeat("a", 2000) + "~~~" + strings.Repeat("b", 8699) + "\n\n## Tail\n"
	d := openMarkdown(t, h, text)
	s := d.markdown
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	clickMarkdownSwitch(t, h, "desktop.markdown.sourceLineNumbers", true)
	chooseMarkdownHeading(t, h, s, "Tail")
	if got := markdownNumbers(h, s); !slices.Contains(got, 21003) {
		t.Fatalf("visible block lines %v, missing Tail at 21003", got)
	}
	blocks := s.doc.Blocks
	if len(blocks) == 0 || blocks[len(blocks)-1].Kind != markdown.Heading || blocks[len(blocks)-1].Start != strings.Index(text, "## Tail") {
		t.Fatal("Tail did not retain its heading and source offset")
	}
	requireMarkdownTail(t, h, s)
}

func requireMarkdownTail(t *testing.T, h *harness, s *markdownPreviewState) {
	t.Helper()
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == "Tail" && label.Bounds.X >= s.area.X && label.Bounds.Right() <= s.area.Right() &&
			label.Bounds.Y >= s.area.Y && label.Bounds.Bottom() <= s.area.Bottom() {
			return
		}
	}
	t.Fatal("Tail is not visible in the preview")
}

func TestMarkdownNativeHeadingAcrossLayoutWindows(t *testing.T) {
	for _, tc := range []struct {
		name, beforeTail string
		lines            []int
	}{
		{"blank lines", strings.Repeat("\n", 10000), []int{31001}},
		{"continued paragraph", strings.Repeat("x"+strings.Repeat(" ", 1022)+"\n", 8), []int{1, 21009}},
		{"continued list item", "- item\n" + strings.Repeat("  x"+strings.Repeat(" ", 1020)+"\n", 8), []int{21001, 21010}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			// Leave enough blank rows to put Tail at the top of the editor.
			d := openMarkdown(t, h, strings.Repeat("x\n", 21000)+tc.beforeTail+"## Tail"+strings.Repeat("\n", 100))
			s := d.markdown
			const syncID = "desktop.markdown.syncScroll"
			clickMarkdownSwitch(t, h, syncID, false)
			clickMarkdownSwitch(t, h, "desktop.markdown.sourceLineNumbers", true)
			chooseMarkdownHeading(t, h, s, "Tail")
			if got := markdownNumbers(h, s); !slices.Equal(got, tc.lines) {
				t.Errorf("visible block lines %v, want %v", got, tc.lines)
			}
			if got, want := editorTopLine(d)+1, tc.lines[len(tc.lines)-1]; got != want {
				t.Errorf("source at line %d, want Tail at %d", got, want)
			}
			if h.pageHit(i18n.Shared(h.app.language(), syncID)).Checked {
				t.Error("heading jump reconnected scrolling")
			}
			requireMarkdownTail(t, h, s)
		})
	}
}

func TestMarkdownNativeImageKeepsIndependentBlockAndLineNumbers(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	data := pngOf(t, 120, 150)
	h.app.previewRemote().Fetch = func(context.Context, string) ([]byte, error) { return data, nil }
	h.app.setDisableMarkdownRemoteImages(true)
	const address = "https://example.com/chart.png"
	d := openMarkdown(t, h, "![chart]("+address+")\n\n"+longMarkdown())
	s := d.markdown
	h.await("image placeholder", func() bool { return s.images[address] != nil && s.images[address].failed })
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	clickMarkdownSwitch(t, h, "desktop.markdown.sourceLineNumbers", true)
	target, _ := s.view.YAtSource(s.source, s.lineStart(47))
	scrollMarkdown(t, h, s.area, target)
	before := markdownNumbers(h, s)
	if len(before) < 2 || before[0] != 48 || before[1] != 50 {
		t.Fatalf("unexpected visible block lines before loading: %v", before)
	}
	h.app.setDisableMarkdownRemoteImages(false)
	h.await("loaded image and relayout", func() bool {
		return s.scroll > target && s.images[address] != nil && s.images[address].bitmap.Height == 150
	})
	if got := markdownNumbers(h, s); !slices.Equal(got, before) || pageTopLine(s) != 47 || editorTopLine(d) != 0 {
		t.Fatalf("after loading, block lines %v, preview %d, source %d", got, pageTopLine(s), editorTopLine(d))
	}
}

func TestMarkdownNativeImageKeepsParagraphInsideHTMLBlock(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	data := pngOf(t, 120, 150)
	h.app.previewRemote().Fetch = func(context.Context, string) ([]byte, error) { return data, nil }
	h.app.setDisableMarkdownRemoteImages(true)
	const address = "https://example.com/chart.png"
	var text strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&text, "<p>Paragraph%d</p>", i)
	}
	d := openMarkdown(t, h, text.String()+"\n\n![chart]("+address+")\n")
	s := d.markdown
	h.await("image placeholder", func() bool { return s.images[address] != nil && s.images[address].failed })
	clickMarkdownSwitch(t, h, "desktop.markdown.syncScroll", false)
	anchors := s.view.Anchors()
	if len(anchors) < 100 || anchors[0].Start != anchors[49].Start || anchors[0].End != anchors[49].End {
		t.Fatal("the paragraphs do not share a source range")
	}
	scrollMarkdown(t, h, s.area, anchors[49].Top+5)
	paragraphY := func() float32 {
		t.Helper()
		for _, label := range h.driver.Snapshot().Labels {
			if label.Value == "Paragraph50" && label.Bounds.X >= s.area.X {
				return label.Bounds.Y
			}
		}
		t.Fatal("paragraph 50 is not visible")
		return 0
	}
	before, height := paragraphY(), s.height
	h.app.setDisableMarkdownRemoteImages(false)
	h.await("image below the paragraphs laid out", func() bool { return s.height > height })
	if got := paragraphY(); got != before {
		t.Fatalf("image below paragraph 50 moved it from %v to %v", before, got)
	}
}

func BenchmarkMarkdownNativeLineNumbers(b *testing.B) {
	for _, parts := range []int{40, 8000} {
		b.Run(fmt.Sprintf("%dparts", parts), func(b *testing.B) {
			h := perfHarness(b)
			d := openMarkdown(b, h, bigMarkdown(parts))
			clickMarkdownSwitch(b, h, "desktop.markdown.sourceLineNumbers", true)
			area := d.markdown.area
			before := markdownNumbers(h, d.markdown)
			scrollMarkdown(b, h, area, 80)
			if after := markdownNumbers(h, d.markdown); len(after) == 0 || len(before) == 0 || after[0] == before[0] {
				b.Fatalf("number column did not scroll: %v -> %v", before, after)
			}
			delta := float32(80)
			b.ReportAllocs()
			for b.Loop() {
				scrollMarkdown(b, h, area, delta)
				delta = -delta
			}
		})
	}
}
