package workbench

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui/textview"
)

func TestOutputSpansReuseViewStorage(t *testing.T) {
	var app App
	var p project
	p.links.loaded = true
	var ink outputInk
	line := styledLine{text: "😀 INFO 文件", spans: []core.OutputSpan{{Start: 3, Length: 4, Style: core.OutputStyle{Bold: true}}}}
	spans := make([]textview.Span, 0, 3)
	if got := testing.AllocsPerRun(16, func() {
		spans = app.outputSpans(&p, outputScopeRun, line, &ink, nil, nil, gfx.Color{}, gfx.Color{}, spans[:0])
	}); got != 0 {
		t.Fatalf("painting one ANSI range allocated %v times", got)
	}
	if len(spans) != 3 || !spans[1].Bold || line.text[spans[1].From:spans[1].To] != "INFO" {
		t.Fatalf("bad ANSI spans %+v", spans)
	}
	// More cuts than fit in the inline storage still map from UTF-16 to bytes.
	line = styledLine{text: strings.Repeat("😀a", 18)}
	for i := range 18 {
		line.spans = append(line.spans, core.OutputSpan{Start: 3*i + 2, Length: 1, Style: core.OutputStyle{Bold: true}})
	}
	spans = app.outputSpans(&p, outputScopeRun, line, &ink, nil, nil, gfx.Color{}, gfx.Color{}, spans[:0])
	if len(spans) != 36 {
		t.Fatalf("got %d spans, want 36", len(spans))
	}
	for i, span := range spans {
		if span.Bold != (i%2 == 1) || line.text[span.From:span.To] != []string{"😀", "a"}[i%2] {
			t.Fatalf("unexpected span %d: %+v", i, span)
		}
	}
}

func TestOutputBufferReusesFullHistory(t *testing.T) {
	buffer := newOutputBuffer(16, 1024)
	chunk := outputChunk{lines: []styledLine{{text: "one"}, {text: "two"}, {text: "three"}}}
	for range 16 {
		buffer.apply(chunk)
	}
	if got := testing.AllocsPerRun(8, func() {
		for range 32 {
			buffer.apply(chunk)
		}
	}); got != 0 {
		t.Fatalf("appending to a full console allocated %v times", got)
	}
}

func TestOutputHistoryAfterLimitsChange(t *testing.T) {
	buffer := newOutputBuffer(3, 1024)
	add := func(lines ...string) {
		chunk := outputChunk{open: styledLine{text: "tail"}}
		for _, text := range lines {
			chunk.lines = append(chunk.lines, styledLine{text: text})
		}
		buffer.apply(chunk)
	}
	check := func(start int, want ...string) {
		t.Helper()
		snapshot := snapshotOutputBuffer(&buffer)
		if snapshot.start != start || !slices.Equal(snapshot.lines, want) || buffer.all() != strings.Join(want, "\n") {
			t.Fatalf("got snapshot %+v, copy %q, want %q from %d", snapshot, buffer.all(), want, start)
		}
	}
	add("a", "b", "c", "d", "e")
	check(2, "c", "d", "e", "tail")
	if got := buffer.text(3, 5); got != "d\ne\n" {
		t.Fatalf("copy across wrap = %q", got)
	}
	buffer.maxLines = 6
	add("f", "g", "h")
	check(2, "c", "d", "e", "f", "g", "h", "tail")
	buffer.maxBytes = 5
	add()
	check(6, "g", "h", "tail")
	add("too long", "i")
	check(9, "i", "tail")
	buffer.maxLines = 0
	add("j")
	check(11, "tail")
	buffer.maxLines = 2
	buffer.seal()
	if buffer.all() != "tail\n" || buffer.start != 11 || buffer.count() != 1 {
		t.Fatal("seal lost the open row")
	}
}

// BenchmarkConsoleBurst measures the window thread after decoding: scroll a full
// console by one burst, then present the new lines with their ANSI styles.
func BenchmarkConsoleBurst(b *testing.B) {
	h := newHarness(b, &testKernel{Client: core.NewClient()})
	h.open(b.TempDir())
	p := h.app.project
	run := &runEntry{id: "burst", label: "Build", running: true, output: newOutputBuffer(runOutputMaxLines, runOutputBytes)}
	h.app.addRunSession(p, run)
	h.app.openToolWindow(itemRun)
	var chunk outputChunk
	for i := range 256 {
		chunk.lines = append(chunk.lines, styledLine{
			text:  fmt.Sprintf("INFO worker %d finished 编译", i),
			spans: []core.OutputSpan{{Length: 4, Style: core.OutputStyle{Bold: true}}},
		})
	}
	for range (runOutputMaxLines + len(chunk.lines) - 1) / len(chunk.lines) {
		h.app.applyRunOutput(run.id, chunk)
	}
	h.settleChain()
	if run.output.count() != runOutputMaxLines || !h.shows("worker 255") {
		b.Fatal("the end of the output is missing")
	}
	b.ReportAllocs()
	for b.Loop() {
		h.app.applyRunOutput(run.id, chunk)
		if err := h.driver.Paint(); err != nil {
			b.Fatal(err)
		}
	}
}
