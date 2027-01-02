package editorview

// The benchmarks in this file measure what the window thread does for the editor: the frame it
// paints and the work a keystroke, a scroll or an open adds to it. Every document comes from the
// editorperf fixtures, so a run is comparable with the one before it. Each iteration that edits the
// text undoes itself on the next, so a benchmark stays on the same document however long it runs.
//
// A benchmark name is <Benchmark>/<variant or kind>/<size>, and perfhistory compares runs by that
// exact name: rename nothing here without renaming its history.

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// benchRegistry is the language registry the benchmarks color with. It is shared, as the app's is,
// so the grammars compile once and not once per view.
var benchRegistry = sync.OnceValue(syntax.NewRegistry)

var (
	// benchArea is the editor's size in the frame: a window of a laptop's size.
	benchArea = gfx.Rect{Width: 1200, Height: 800}
	// benchLook is the look the frames are painted in. Its colors stay zero, as the paint tests'
	// do, because the colors do not change the work.
	benchLook = Look{Dark: true}
)

// benchSyntax is the syntax that colors kind, nil for a kind with no language.
func benchSyntax(kind editorperf.Kind) *syntax.Syntax {
	id := kind.Language()
	if id == "" {
		return nil
	}
	return benchRegistry().Syntax(id)
}

// benchConfig is the configuration the window gives a view of text: the same hits as the real
// window declares, so a frame lays out the minimap and both scrollbars, and an OnEdit, which the
// window sets for every document so that a language server can follow its edits, so an edit costs
// what reporting it costs. It stops the benchmark when a kind that has a language finds no syntax
// for it, which would otherwise time plain text under the name of a colored document.
func benchConfig(b testing.TB, kind editorperf.Kind, text []byte, highlight bool) Config {
	b.Helper()
	cfg := Config{
		HitID:           gfx.Item(1),
		Label:           "bench",
		Content:         Prepare(text),
		OnEdit:          func(Edit) {},
		MinimapID:       gfx.Item(2),
		MinimapToggleID: gfx.Item(3),
		VerticalBarID:   gfx.Item(4),
		HorizontalBarID: gfx.Item(5),
	}
	if highlight {
		cfg.Syntax = benchSyntax(kind)
		if cfg.Syntax == nil && kind.Language() != "" {
			b.Fatalf("no syntax for the language %q of the %s document", kind.Language(), kind)
		}
	}
	return cfg
}

// frame paints v into a canvas that starts empty, as the window does for every frame it draws, and
// reads the caret's UTF-16 position, as the window's status bar does for every frame.
func frame(v *View, canvas *gfx.Canvas) {
	canvas.Reset()
	v.Paint(canvas, benchArea, benchLook)
	line, column := v.CaretUTF16()
	sinkPosition += line + column
}

// sinkPosition receives the caret positions frame reads, so that the compiler cannot drop the
// work.
var sinkPosition int

// benchView is a view of the kind's document of the size, laid out and scrolled so that its middle
// line is in the middle of the window, with the colors of that viewport ready. Each layout func
// runs after the first frame and before the second, for a change that the layout of the second
// frame has to take in, such as soft wrapping.
//
// The frames that prepare the view are painted into canvas, the one the benchmark goes on to paint
// into. The window paints every frame into the same canvas, which keeps the room it grew for the
// first; a benchmark that started with a new canvas would count that growth, once, in its first
// frame, and spread it over every frame it measures.
func benchView(b testing.TB, canvas *gfx.Canvas, kind editorperf.Kind, size editorperf.Size, highlight bool, layout ...func(v *View)) *View {
	b.Helper()
	v := New(benchConfig(b, kind, editorperf.Text(kind, size.Bytes), highlight))
	b.Cleanup(v.Close)
	frame(v, canvas)
	v.GoToLine(v.text.LineCount()/2 + 1)
	for _, apply := range layout {
		if apply != nil {
			apply(v)
		}
	}
	frame(v, canvas)
	// Revealing the caret puts its line at the bottom edge of the window. Half a window up puts it
	// in the middle, so that the lines the benchmarks mark, select and scroll over are in view.
	v.scroll = max(v.scroll-benchArea.Height/2, 0)
	frame(v, canvas)
	// Warm the actual display tokens before stopping the worker. Close no longer
	// tokenizes cache misses on the caller's thread.
	ctx, cancel := context.WithTimeout(b.Context(), 30*time.Second)
	defer cancel()
	if err := v.hl.Wait(ctx); err != nil {
		b.Fatal(err)
	}
	v.hl.Close()
	frame(v, canvas)
	settleFrames(v, canvas)
	return v
}

// settleFrames paints v until the rows of every line of a wrapped text are counted, which a view
// does over the frames after it opened or its width changed: a benchmark measures the frames
// after those, unless it is the change of width it measures.
func settleFrames(v *View, canvas *gfx.Canvas) {
	for v.wraps.pending() > 0 {
		frame(v, canvas)
	}
}

// placeCaret puts the caret, with nothing selected, at offset.
func placeCaret(v *View, offset int) {
	v.anchor, v.caret = offset, offset
}

// requireLength stops the benchmark unless the document is want bytes long. The mutating
// benchmarks undo each edit on the next iteration, so after the loop the text is at its original
// length, or one edit ahead of it when the loop ended between the two halves of a pair.
func requireLength(b *testing.B, v *View, want int) {
	b.Helper()
	if got := v.text.Len(); got != want {
		b.Fatalf("the document is %d bytes after the loop, want %d: an iteration did not undo what the one before it did", got, want)
	}
}

// paintCase is one variant of BenchmarkEditorViewPaint.
type paintCase struct {
	name      string
	kind      editorperf.Kind
	highlight bool
	// layout changes the view before the frame that lays it out, and arrange after it is laid out
	// and scrolled to the middle of the document.
	layout, arrange func(v *View)
}

var paintCases = []paintCase{
	{name: "plain", kind: editorperf.Go},
	{name: "large-fold", kind: editorperf.Go, arrange: arrangePaintFold},
	{name: "go", kind: editorperf.Go, highlight: true},
	{name: "indent-guides", kind: editorperf.Go, highlight: true, arrange: benchIndentGuides},
	{name: "java", kind: editorperf.Java, highlight: true},
	{name: "wrap", kind: editorperf.Go, highlight: true, layout: func(v *View) { v.SetWrap(true) }},
	{name: "minimap", kind: editorperf.Go, highlight: true, layout: func(v *View) { v.SetMinimap(true) }},
	{name: "longline", kind: editorperf.JSON, highlight: true, arrange: func(v *View) {
		// The visible columns are in the middle of the line, where neither end of it helps.
		v.scrollX = v.maxScrollX() / 2
	}},
	{name: "longline-wrap", kind: editorperf.JSON, highlight: true, layout: func(v *View) { v.SetWrap(true) }, arrange: func(v *View) {
		// Repainting near the end must not walk the wrapped rows above the viewport.
		v.moveTo(v.text.Len(), false)
	}},
	{name: "cjk", kind: editorperf.Markdown, highlight: true},
	{name: "mixed", kind: editorperf.Mixed},
	{name: "selection", kind: editorperf.Go, highlight: true, arrange: func(v *View) {
		mid := v.text.LineOf(v.caret)
		first, last := max(mid-20, 0), min(mid+20, v.text.LineCount()-1)
		v.anchor, v.caret = v.text.LineStart(first), v.text.LineEnd(last)
	}},
	{name: "markers", kind: editorperf.Go, highlight: true, arrange: func(v *View) {
		// A marker on every line of the viewport, as a file full of warnings has. A line with
		// no text gets none: SetMarkers drops a marker that covers no cell.
		mid := v.text.LineOf(v.caret)
		var markers []Marker
		for line := max(mid-30, 0); line <= min(mid+30, v.text.LineCount()-1); line++ {
			length := v.lineEnd(line) - v.text.LineStart(line)
			markers = append(markers, Marker{Line: line, Start: 0, End: min(8, length), Severity: MarkerWarning})
		}
		v.SetMarkers(markers)
	}},
	// Provider colors on the brackets around the viewport, as a rainbow-bracket plugin sets them.
	{name: "colors", kind: editorperf.Go, highlight: true, arrange: rainbowBrackets},
	{name: "line-bands", kind: editorperf.Go, highlight: true, arrange: providerLineBands},
	{name: "gutter", kind: editorperf.Go, highlight: true, arrange: func(v *View) {
		// What the Git integration sets: a change bar over every few lines of the viewport and
		// an annotation on each line, as a file full of blame has. The decorations and the
		// annotations of the lines far from the viewport are there too, to show they cost nothing.
		mid := v.text.LineOf(v.caret)
		var decorations []GutterDecoration
		var annotations []LineAnnotation
		for line := max(mid-2000, 0); line <= min(mid+2000, v.text.LineCount()-1); line += 3 {
			kind := GutterKind(1 + line/3%3)
			decorations = append(decorations, GutterDecoration{Kind: kind, StartLine: line, EndLine: line + 1})
			annotations = append(annotations, LineAnnotation{Line: line, Text: "Ada, 3 days ago \u00b7 fix the paint"})
		}
		v.SetGutterDecorations(decorations)
		v.SetLineAnnotations(annotations)
	}},
}

// arrangePaintFold shows the top of the document with its second line's fold of a thousand lines
// closed.
func arrangePaintFold(v *View) {
	v.GoToLine(1)
	v.SetFoldRanges([]FoldRange{{1, min(1025, v.text.LineCount()-2)}})
	if !v.ToggleFold(1) {
		panic("large-fold fixture is too short")
	}
}

// arrangeScrollFold shows the top of the document with a fold of a thousand lines closed a few
// lines below it, so that a scroll of three lines has lines on each side of the fold in view.
func arrangeScrollFold(v *View) {
	v.SetFoldRanges([]FoldRange{{8, min(1032, v.text.LineCount()-2)}})
	if !v.ToggleFold(8) {
		panic("large-fold fixture is too short")
	}
	v.scroll = 0
}

// benchColorDecorations is the most provider colors Core sends for a document
// (MAX_MERGED_COLOR_DECORATIONS of its plugin-editor crate).
const benchColorDecorations = 10_000

// benchIndentGuides installs block geometry around the viewport before timing,
// as the color worker does for a completed snapshot.
func benchIndentGuides(v *View) {
	v.SetPresentation(Presentation{IndentGuides: true})
	mid := v.text.LineOf(v.caret)
	first, last := max(mid-128, 0), min(mid+128, v.text.LineCount()-1)
	var scopes []IndentGuideScope
	var stack []int
	for line := first; line <= last; line++ {
		start := v.text.LineStart(line)
		text, _ := v.text.Substring(start, v.lineEnd(line))
		for column, r := range text {
			switch r {
			case '{':
				stack = append(stack, len(scopes))
				scopes = append(scopes, IndentGuideScope{Open: start + column})
			case '}':
				if len(stack) > 0 {
					i := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					scopes[i].Close = start + column
				}
			}
		}
	}
	v.SetIndentGuideScopes(PrepareIndentGuideScopes(v.TextSnapshot(), scopes))
	if len(v.indentGuideScopes) == 0 {
		panic("indent-guides fixture has no block scopes")
	}
}

// rainbowBrackets colors the brackets of the lines around the caret's, the most that Core sends,
// cycling three colors as a rainbow-bracket plugin does by nesting depth. Half of them are after
// the caret, so an edit there moves as many colors as a rainbow in a file that size moves.
func rainbowBrackets(v *View) {
	palette := []string{"#C00050", "#0050C0", "#50A000"}
	mid := v.text.LineOf(v.caret)
	var before, after []ColorDecoration
	bracketsOf := func(line int) []ColorDecoration {
		var brackets []ColorDecoration
		text, _ := v.text.Substring(v.text.LineStart(line), v.lineEnd(line))
		for column, r := range text {
			if strings.ContainsRune("(){}[]", r) {
				color := palette[(line+column)%len(palette)]
				brackets = append(brackets, ColorDecoration{StartLine: line, StartCharacter: column, EndLine: line, EndCharacter: column + 1, Light: color, Dark: color})
			}
		}
		return brackets
	}
	for up, down := mid-1, mid; len(before)+len(after) < benchColorDecorations && (up >= 0 || down < v.text.LineCount()); up, down = up-1, down+1 {
		if down < v.text.LineCount() {
			after = append(after, bracketsOf(down)...)
		}
		if up >= 0 {
			before = append(bracketsOf(up), before...)
		}
	}
	decorations := append(before, after...)
	if len(decorations) > benchColorDecorations {
		trim := len(decorations) - benchColorDecorations
		decorations = decorations[trim/2 : len(decorations)-(trim-trim/2)]
	}
	if !v.SetPreparedColorDecorations(PrepareColorDecorations(v.TextSnapshot(), decorations)) {
		panic("colors were rejected")
	}
}

// providerLineBands gives every other line of the text a background and a gutter bar, up to the
// most Core sends, as a coverage plugin does for a file whose covered lines alternate.
func providerLineBands(v *View) {
	lines := v.text.LineCount()
	first := max(v.text.LineOf(v.caret)-benchColorDecorations, 0)
	var bands []LineDecoration
	for line := first; line < lines && len(bands) < benchColorDecorations; line += 2 {
		bands = append(bands, LineDecoration{StartLine: line, EndLine: line, Light: "#E6F4EA", Dark: "#1E3A2A"})
	}
	if !v.SetPreparedLineDecorations(PrepareLineDecorations(v.TextSnapshot(), bands, bands)) {
		panic("line bands were rejected")
	}
}

// BenchmarkEditorViewPaint is one frame of a view that nothing has changed since its last, as the
// window paints it for the caret to blink. It is the floor of every other benchmark here: the work
// of a frame that shows the same text, at a size of file, in a language and in a mode of the view.
func BenchmarkEditorViewPaint(b *testing.B) {
	for _, c := range paintCases {
		for _, size := range editorperf.Sizes() {
			b.Run(c.name+"/"+size.Name, func(b *testing.B) {
				b.ReportAllocs()
				canvas := new(gfx.Canvas)
				v := benchView(b, canvas, c.kind, size, c.highlight, c.layout)
				if c.arrange != nil {
					c.arrange(v)
					frame(v, canvas)
					settleFrames(v, canvas)
				}
				for b.Loop() {
					frame(v, canvas)
				}
			})
		}
	}
}

// typeCase is one variant of BenchmarkEditorViewType.
type typeCase struct {
	name string
	kind editorperf.Kind
	// layout changes the view before the frame that lays it out, as for paintCase.
	layout func(v *View)
}

var typeCases = []typeCase{
	{name: "go", kind: editorperf.Go},
	// The JSON document is one line as long as the file, as a minified file is: a keystroke then
	// edits a line whose length is the document's.
	{name: "longline", kind: editorperf.JSON},
	{name: "longline-wrap", kind: editorperf.JSON, layout: func(v *View) { v.SetWrap(true) }},
	{name: "minimap", kind: editorperf.Go, layout: func(v *View) { v.SetMinimap(true) }},
	// A minified file with the minimap shown and soft wrap on: the minimap lays out the long line
	// again on every edit unless the view's rows of the line are kept.
	{name: "longline-wrap-minimap", kind: editorperf.JSON, layout: func(v *View) { v.SetWrap(true); v.SetMinimap(true) }},
	// Provider colors on the brackets around the caret: each keystroke moves the colors after it,
	// so that they stay on their brackets until the provider answers for the new text.
	{name: "colors", kind: editorperf.Go, layout: rainbowBrackets},
	{name: "line-bands", kind: editorperf.Go, layout: providerLineBands},
	// Prose with soft wrap on, as a Markdown file is edited: the view keeps how many rows each
	// line takes, and a keystroke must not walk the rows of every line to find where one starts.
	{name: "wrap", kind: editorperf.Markdown, layout: func(v *View) { v.SetWrap(true) }},
}

// BenchmarkEditorViewType is a keystroke and the frame that shows it: a character typed at the end
// of the middle line, and then deleted. It is the latency between a key and the text on screen, and
// what an edit costs a document the size of the file: the rope, the highlighter, the widest-line
// scan, the wrap layout and the comparison with the saved text. The longline variants type on a
// line as long as the file, and the minimap variant types with the minimap shown.
func BenchmarkEditorViewType(b *testing.B) {
	for _, c := range typeCases {
		for _, size := range editorperf.Sizes() {
			b.Run(c.name+"/"+size.Name, func(b *testing.B) {
				b.ReportAllocs()
				canvas := new(gfx.Canvas)
				v := benchView(b, canvas, c.kind, size, true, c.layout)
				original := v.text.Len()
				placeCaret(v, v.lineEnd(v.text.LineOf(v.caret)))
				typed := app.TextEvent{Kind: app.TextInsert, Text: "x"}
				i := 0
				for ; b.Loop(); i++ {
					if i%2 == 0 {
						v.applyText(typed)
					} else {
						v.press(gfx.KeyBackspace, 0)
					}
					frame(v, canvas)
				}
				requireLength(b, v, original+i%2)
			})
		}
	}
}

// benchEmptyLine is the first empty line from the caret's on.
func benchEmptyLine(b testing.TB, v *View) int {
	b.Helper()
	mid := v.text.LineOf(v.caret)
	for line, last := mid, min(mid+10000, v.text.LineCount()); line < last; line++ {
		if v.lineEnd(line) == v.text.LineStart(line) {
			return line
		}
	}
	b.Fatal("the Go document has no empty line within 10000 lines after its middle")
	return 0
}

// BenchmarkEditorViewEnter is the Enter key and the frame that shows it, on an empty line, and then
// Backspace to take the line break back. Unlike a typed character it adds a line, so the line index
// of the rope, the highlighter's line states and the wrap layout all shift for every line below.
func BenchmarkEditorViewEnter(b *testing.B) {
	for _, size := range editorperf.Sizes() {
		b.Run("go/"+size.Name, func(b *testing.B) {
			b.ReportAllocs()
			canvas := new(gfx.Canvas)
			v := benchView(b, canvas, editorperf.Go, size, true)
			original := v.text.Len()
			placeCaret(v, v.text.LineStart(benchEmptyLine(b, v)))
			i := 0
			for ; b.Loop(); i++ {
				if i%2 == 0 {
					v.press(gfx.KeyEnter, 0)
				} else {
					v.press(gfx.KeyBackspace, 0)
				}
				frame(v, canvas)
			}
			// An Enter on an empty line has no indentation to repeat, so it adds the line break alone.
			requireLength(b, v, original+i%2)
		})
	}
}

// BenchmarkEditorViewUndoRedo is Undo and Redo of one typed character, each with the frame that
// shows it: the cost a user waits for on the undo chord. Undo puts back a whole earlier text, so
// this is where finding what it changed, and keeping the colors and the layout of the rest, counts.
func BenchmarkEditorViewUndoRedo(b *testing.B) {
	for _, size := range editorperf.Sizes() {
		b.Run("go/"+size.Name, func(b *testing.B) {
			b.ReportAllocs()
			canvas := new(gfx.Canvas)
			v := benchView(b, canvas, editorperf.Go, size, true)
			original := v.text.Len()
			placeCaret(v, v.lineEnd(v.text.LineOf(v.caret)))
			v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "x"})
			i := 0
			for ; b.Loop(); i++ {
				var ok bool
				if i%2 == 0 {
					ok = v.Undo()
				} else {
					ok = v.Redo()
				}
				if !ok {
					b.Fatalf("iteration %d had no step to undo or redo", i)
				}
				frame(v, canvas)
			}
			// The typed character is in the text before the first iteration, and each Undo takes it
			// out and each Redo puts it back.
			requireLength(b, v, original+1-i%2)
		})
	}
}

// BenchmarkEditorViewCaretMove is the Down key and then the Up key, each with the frame that shows
// it: holding an arrow key, which is a frame per repeat, in a document of the size.
func BenchmarkEditorViewCaretMove(b *testing.B) {
	for _, size := range editorperf.Sizes() {
		b.Run("go/"+size.Name, func(b *testing.B) {
			b.ReportAllocs()
			canvas := new(gfx.Canvas)
			v := benchView(b, canvas, editorperf.Go, size, true)
			for i := 0; b.Loop(); i++ {
				if i%2 == 0 {
					v.press(gfx.KeyDown, 0)
				} else {
					v.press(gfx.KeyUp, 0)
				}
				frame(v, canvas)
			}
		})
	}
}

// BenchmarkEditorViewPageMove is Page Down and then Page Up, each with the frame that shows it. A
// page is a jump to lines the view has not painted, so its frame colors a viewport of lines that
// were not in view before, unlike a frame of a caret that moved one line.
func BenchmarkEditorViewPageMove(b *testing.B) {
	for _, size := range editorperf.Sizes() {
		b.Run("go/"+size.Name, func(b *testing.B) {
			b.ReportAllocs()
			canvas := new(gfx.Canvas)
			v := benchView(b, canvas, editorperf.Go, size, true)
			for i := 0; b.Loop(); i++ {
				if i%2 == 0 {
					v.press(gfx.KeyPageDown, 0)
				} else {
					v.press(gfx.KeyPageUp, 0)
				}
				frame(v, canvas)
			}
		})
	}
}

// BenchmarkEditorViewScroll is a trackpad scroll step of three lines down and then three lines up,
// each with the frame that shows it: dragging two fingers over the text, which is a frame per
// report of the trackpad. In large-fold the top of the file is in view with a fold of a thousand
// lines starting a few lines below it, so both positions show lines on each side of the fold.
func BenchmarkEditorViewScroll(b *testing.B) {
	cases := []struct {
		name    string
		arrange func(v *View)
	}{
		{name: "go"},
		{name: "large-fold", arrange: arrangeScrollFold},
	}
	for _, c := range cases {
		for _, size := range editorperf.Sizes() {
			b.Run(c.name+"/"+size.Name, func(b *testing.B) {
				b.ReportAllocs()
				canvas := new(gfx.Canvas)
				v := benchView(b, canvas, editorperf.Go, size, true)
				if c.arrange != nil {
					c.arrange(v)
					frame(v, canvas)
					settleFrames(v, canvas)
				}
				benchScroll(b, v, canvas)
			})
		}
	}
}

// benchScroll scrolls v three lines down and up on alternate iterations, with a frame after each.
func benchScroll(b *testing.B, v *View, canvas *gfx.Canvas) {
	for i := 0; b.Loop(); i++ {
		scrollStep(b, v, canvas, i)
	}
}

// scrollStep scrolls v three lines, down when i is even and up when it is odd, and paints a frame.
func scrollStep(b testing.TB, v *View, canvas *gfx.Canvas, i int) {
	delta := 3 * v.lineH
	if i%2 != 0 {
		delta = -delta
	}
	result, ok := v.Scroll(gfx.ScrollEvent{Target: v.cfg.HitID, DeltaY: delta, Precise: true})
	if !ok || !result.Repaint {
		b.Fatalf("iteration %d did not scroll the view: handled %v, repaint %v", i, ok, result.Repaint)
	}
	frame(v, canvas)
}

// BenchmarkEditorViewPaste is a paste of 1 MiB of text at the end of the middle line, the frame that
// shows it, the undo that takes it back and the frame that shows that. The paste is the largest edit
// a user makes in one step, and the undo after it is the one the user waits for.
func BenchmarkEditorViewPaste(b *testing.B) {
	for _, size := range editorperf.Sizes() {
		b.Run("go/"+size.Name, func(b *testing.B) {
			b.ReportAllocs()
			canvas := new(gfx.Canvas)
			v := benchView(b, canvas, editorperf.Go, size, true)
			original := v.text.Len()
			at := v.lineEnd(v.text.LineOf(v.caret))
			paste := app.TextEvent{Kind: app.TextPaste, Text: string(editorperf.Text(editorperf.Go, 1<<20))}
			for b.Loop() {
				placeCaret(v, at)
				v.applyText(paste)
				frame(v, canvas)
				if !v.Undo() {
					b.Fatal("the paste left no step to undo")
				}
				frame(v, canvas)
			}
			requireLength(b, v, original)
		})
	}
}

// BenchmarkEditorViewOpen is what the window thread does to show a file a worker has read and
// prepared: it builds the view of the prepared content and paints the first frame, which colors
// the first screen. It is the pause between the file being ready and the user seeing it. The
// worker's half is BenchmarkEditorViewPrepareReload.
func BenchmarkEditorViewOpen(b *testing.B) {
	for _, kind := range editorperf.Kinds() {
		for _, size := range editorperf.Sizes() {
			b.Run(string(kind)+"/"+size.Name, func(b *testing.B) {
				b.ReportAllocs()
				canvas := new(gfx.Canvas)
				text := editorperf.Text(kind, size.Bytes)
				cfg := benchConfig(b, kind, text, true)
				for b.Loop() {
					// The background pass runs beside the window thread and is measured by the syntax
					// benchmarks; stopping it at once keeps it from competing with the next iteration.
					v := New(cfg)
					v.hl.Close()
					frame(v, canvas)
					v.Close()
				}
			})
		}
	}
}

// BenchmarkEditorViewPrepareReload is the half of opening or reloading a file that runs on a worker:
// Prepare, which builds the rope from the bytes read and scans for the widest line. Both are linear
// in the file, and they keep the window from freezing as long as they stay off the window thread.
// The name is older than opening a file prepared on a worker too, and is kept so that the history
// stays comparable.
func BenchmarkEditorViewPrepareReload(b *testing.B) {
	for _, kind := range editorperf.Kinds() {
		for _, size := range editorperf.Sizes() {
			b.Run(string(kind)+"/"+size.Name, func(b *testing.B) {
				b.ReportAllocs()
				text := editorperf.Text(kind, size.Bytes)
				b.SetBytes(int64(len(text)))
				for b.Loop() {
					Prepare(text)
				}
			})
		}
	}
}

// BenchmarkEditorViewRewrap is a wrapped editor painted at 1200 points wide and then at 900, as it is
// while the user drags the window's edge: every resize changes the columns the text wraps at, so the
// view counts the rows again of the lines it shows and of as many of the others as a frame has
// time for.
func BenchmarkEditorViewRewrap(b *testing.B) {
	wide, narrow := gfx.Rect{Width: 1200, Height: 800}, gfx.Rect{Width: 900, Height: 800}
	for _, size := range editorperf.Sizes() {
		b.Run("go/"+size.Name, func(b *testing.B) {
			b.ReportAllocs()
			canvas := new(gfx.Canvas)
			v := benchView(b, canvas, editorperf.Go, size, true, func(v *View) { v.SetWrap(true) })
			// The view is laid out at the wide size now. A frame at the narrow one, before the loop,
			// makes the first iteration a resize too, as every other one is.
			canvas.Reset()
			v.Paint(canvas, narrow, benchLook)
			for i := 0; b.Loop(); i++ {
				area := wide
				if i%2 != 0 {
					area = narrow
				}
				canvas.Reset()
				v.Paint(canvas, area, benchLook)
			}
		})
	}
}

// BenchmarkEditorViewMemory measures open documents and edited views with history. The original
// open cases count what one document keeps alive besides the bytes the worker read:
// the rope, the line index, the highlighter's caches and the first frame's buffers, in bytes, as
// "retained-B" and per byte of the text as "retained/text-byte". The timing of this benchmark is not
// meaningful, as it forces collections to count.
func BenchmarkEditorViewMemory(b *testing.B) {
	kinds := []editorperf.Kind{editorperf.Go, editorperf.JSON, editorperf.Markdown, editorperf.Mixed}
	for _, kind := range kinds {
		for _, size := range editorperf.Sizes() {
			b.Run(string(kind)+"/"+size.Name, func(b *testing.B) {
				b.ReportAllocs()
				canvas := new(gfx.Canvas)
				text := editorperf.Text(kind, size.Bytes)
				cfg := benchConfig(b, kind, text, true)
				// One view that is not counted pays for what opening a file does only once per process:
				// compiling the grammar, building the theme and sizing the canvas's buffers. Without it
				// the first document would be charged for them.
				warm := New(cfg)
				warm.hl.Close()
				frame(warm, canvas)
				warm.Close()
				// The rope is part of what a document keeps, so each view is opened from content
				// prepared inside the measured span, and the warm view's content is let go.
				cfg.Content = Content{}
				var retained uint64
				for b.Loop() {
					before := editorperf.LiveHeap()
					open := cfg
					open.Content = Prepare(text)
					v := New(open)
					// The background pass would add checkpoints while the heap is read, so how far it
					// got would decide the result; its memory is the syntax package's to measure.
					v.hl.Close()
					frame(v, canvas)
					after := editorperf.LiveHeap()
					runtime.KeepAlive(v)
					v.Close()
					retained = 0
					if after > before {
						retained = after - before
					}
				}
				b.ReportMetric(float64(retained), "retained-B")
				b.ReportMetric(float64(retained)/float64(len(text)), "retained/text-byte")
			})
		}
	}
	for _, size := range editorperf.Sizes() {
		for _, scenario := range []string{"typing", "replace", "branch", "undo-redo", "close-multiple"} {
			for _, minimap := range []bool{false, true} {
				name := "history-" + scenario + "-minimap-off"
				if minimap {
					name = "history-" + scenario + "-minimap-on"
				}
				b.Run(name+"/"+size.Name, func(b *testing.B) {
					benchHistoryMemory(b, size, scenario, minimap)
				})
			}
		}
	}
}

// Compare live heaps, not the logical sizes of snapshots. The edit delta includes changes to
// the view's caches and current text; it is not the history implementation's own accounting.
func benchHistoryMemory(b *testing.B, size editorperf.Size, scenario string, minimap bool) {
	b.ReportAllocs()
	text := editorperf.Text(editorperf.Go, size.Bytes)
	cfg := benchConfig(b, editorperf.Go, text, true)
	canvas := new(gfx.Canvas)
	warm := New(cfg)
	warm.hl.Close()
	warm.SetMinimap(minimap)
	frame(warm, canvas)
	warm.Close()
	cfg.Content = Content{}
	open := func() *View {
		c := cfg
		c.Content = Prepare(text)
		v := New(c)
		v.hl.Close()
		v.SetMinimap(minimap)
		frame(v, canvas)
		return v
	}
	count := 1
	if scenario == "close-multiple" {
		count = 3
	}
	var retained, edited, closed int64
	for b.Loop() {
		before := int64(editorperf.LiveHeap())
		views := make([]*View, count)
		for i := range views {
			views[i] = open()
		}
		opened := int64(editorperf.LiveHeap())
		for _, v := range views {
			benchHistoryEdits(b, v, canvas, text, scenario)
		}
		live := int64(editorperf.LiveHeap())
		runtime.KeepAlive(views)
		edited += live - opened
		for _, v := range views {
			v.Close()
		}
		if count > 1 {
			// Release the last frame along with the documents, not via b.Cleanup at run end.
			clear(views)
			canvas.Reset()
			closed += int64(editorperf.LiveHeap()) - before
		}
		retained += live - before
	}
	runtime.KeepAlive(canvas)
	perDoc := float64(b.N * count)
	b.ReportMetric(float64(retained)/perDoc, "retained-B")
	b.ReportMetric(float64(retained)/perDoc/float64(len(text)), "retained/text-byte")
	b.ReportMetric(float64(edited)/perDoc, "edit-delta-B/doc")
	if count > 1 {
		b.ReportMetric(float64(closed)/float64(b.N), "after-close-B")
	}
}

func benchHistoryEdits(b *testing.B, v *View, canvas *gfx.Canvas, text []byte, scenario string) {
	b.Helper()
	if scenario == "typing" {
		v.GoToLine(v.text.LineCount()/2 + 1)
		// Spaces start new undo groups while adjacent letters coalesce.
		const word = " abc"
		for range 64 {
			for _, ch := range word {
				v.applyText(app.TextEvent{Kind: app.TextInsert, Text: string(ch)})
				frame(v, canvas)
			}
		}
		requireLength(b, v, len(text)+64*len(word))
		return
	}

	// Eight distinct replacements at the default large size put 80 MiB of old text under
	// pressure. Shorter sequences leave room for both stacks and bound the multi-view case.
	steps := 4
	switch scenario {
	case "replace":
		steps = 8
	case "close-multiple":
		steps = 2
	}
	for i := range steps {
		v.SelectAll()
		paste := string(rune('A'+i)) + string(text[1:])
		v.applyText(app.TextEvent{Kind: app.TextPaste, Text: paste})
		frame(v, canvas)
		if v.text.Len() != len(text) || v.text.ByteAt(0) != paste[0] {
			b.Fatalf("replacement %d did not install the expected document", i)
		}
	}
	if scenario == "branch" || scenario == "undo-redo" {
		if !v.Undo() {
			b.Fatal("no replacement to undo")
		}
		frame(v, canvas)
		if scenario == "branch" {
			placeCaret(v, 0)
			v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "x"})
			if v.Redo() {
				b.Fatal("branch edit left the discarded replacement redoable")
			}
		} else {
			if !v.Redo() {
				b.Fatal("no replacement to redo")
			}
			frame(v, canvas)
			if !v.Undo() { // Sample with history on both sides of the current document.
				b.Fatal("cannot undo the redone replacement")
			}
		}
		frame(v, canvas)
	}
}
