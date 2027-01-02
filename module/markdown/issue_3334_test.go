package main

import (
	"context"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowncode"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

func TestInlineProjectionImagesAndUnsafeFallback(t *testing.T) {
	t.Run("standalone and inline image stay rendered on caret entry and expose inspector target", func(t *testing.T) {
		const src = "Before ![demo](./logo.png) after"
		var doc markdown.Document
		doc.Parse(src)
		p := newInlineProjection(&doc, src, "")
		if p == nil {
			t.Fatal("expected inlineProjection for paragraph containing Markdown image")
		}
		p.SetCaret(&doc, -1)
		spans := doc.Spans(&doc.Blocks[0])
		if len(spans) != 3 || spans[1].Image != "./logo.png" || spans[1].Text != "![demo](./logo.png)" {
			t.Fatalf("inactive image spans = %+v", spans)
		}
		// Entering image byte range keeps the image rendered (zero-jump) and exposes
		// an inline target for the anchored inspector popover.
		at := strings.Index(src, "demo")
		p.SetCaret(&doc, at)
		spans = doc.Spans(&doc.Blocks[0])
		if spans[1].Image != "./logo.png" {
			t.Fatalf("active image should stay rendered without layout jump: %+v", spans)
		}
		target, ok := p.targetAt(at)
		if !ok || target.kind != "image" || target.label != "demo" || target.dest != "./logo.png" {
			t.Fatalf("targetAt(%d) = %+v, ok=%v; want image target", at, target, ok)
		}
		// Leaving keeps rendered image destination intact.
		p.SetCaret(&doc, 0)
		if got := doc.Spans(&doc.Blocks[0])[1].Image; got != "./logo.png" {
			t.Fatalf("restored image destination = %q, want ./logo.png", got)
		}
	})

	t.Run("unsafe image scheme preserves source without image destination", func(t *testing.T) {
		const src = "![bad](javascript:alert(1))"
		var doc markdown.Document
		doc.Parse(src)
		p := newInlineProjection(&doc, src, "")
		if p == nil {
			t.Fatal("expected projection for unsafe image scheme")
		}
		p.SetCaret(&doc, -1)
		spans := doc.Spans(&doc.Blocks[0])
		if len(spans) != 1 || spans[0].Image != "" || spans[0].Text != src {
			t.Fatalf("unsafe image spans = %+v", spans)
		}
	})
}

func TestTableProjectionEscapedPipesAndInlineMath(t *testing.T) {
	const src = "| Expr | Meaning |\n| --- | --- |\n| `code` and a \\| b | $a_1 + b_2$ and **bold** |"
	var doc markdown.Document
	doc.Parse(src)
	tp := newTableProjection(&doc, src, "")
	if tp == nil {
		t.Fatal("newTableProjection returned nil for table containing escaped pipe and inline math")
	}
	cells := doc.Cells(&doc.Blocks[0])
	if len(cells) != 4 {
		t.Fatalf("cell count = %d, want 4", len(cells))
	}
	// Cell 2 (`code` and a \| b): inactive view hides backslash in `\|`.
	var c2 strings.Builder
	for _, sp := range doc.CellSpans(cells[2]) {
		c2.WriteString(sp.Text)
	}
	if got := c2.String(); got != "code and a | b" {
		t.Fatalf("cell 2 inactive = %q, want %q", got, "code and a | b")
	}
	// Cell 3 contains inline math span.
	c3Spans := doc.CellSpans(cells[3])
	foundMath := false
	for _, sp := range c3Spans {
		if sp.Image == technicalScheme+"inline:a_1 + b_2" {
			foundMath = true
		}
	}
	if !foundMath {
		t.Fatalf("cell 3 missing inline math span: %+v", c3Spans)
	}
	// Moving caret onto the escaped pipe reveals the backslash in place.
	escIdx := strings.Index(src, `\|`)
	if !tp.SetCaret(&doc, escIdx+1) {
		t.Fatal("expected caret on escaped pipe to update table projection")
	}
	cells = doc.Cells(&doc.Blocks[0])
	c2.Reset()
	for _, sp := range doc.CellSpans(cells[2]) {
		c2.WriteString(sp.Text)
	}
	if got := c2.String(); got != `code and a \| b` {
		t.Fatalf("cell 2 active escape = %q, want %q", got, `code and a \| b`)
	}
}

func TestInlineMathPreservesDestinations(t *testing.T) {
	const src = `[doc](./$foo$.md) ![img](./$foo$.png) <https://example.org/$id$> $a_1+b_2$`
	var doc markdown.Document
	doc.Parse(src)
	p := newInlineProjection(&doc, src, "")
	if p == nil {
		t.Fatal("mixed links and math lost their live projection")
	}
	p.SetCaret(&doc, -1)
	want := map[string]string{"doc": "./$foo$.md", "![img](./$foo$.png)": "./$foo$.png",
		"https://example.org/$id$": "https://example.org/$id$", "$a_1+b_2$": technicalScheme + "inline:a_1+b_2"}
	for _, sp := range doc.Spans(&doc.Blocks[0]) {
		if dest, ok := want[sp.Text]; ok {
			if got := sp.Link + sp.Image; got != dest {
				t.Errorf("%q targets %q, want %q", sp.Text, got, dest)
			}
			delete(want, sp.Text)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing spans: %v", want)
	}
}

func TestInvalidImagePathsDoNotRetainState(t *testing.T) {
	w := &previewWindow{rootID: "root", path: "docs/guide.md"}
	for i := range maxImages + 1 {
		if _, ok := w.previewImage(fmt.Sprintf("../../bad%d.png", i)); ok {
			t.Fatal("out-of-workspace image was rendered")
		}
	}
	if len(w.imageStates) != 0 || len(w.images) != 0 || w.loadingImages != 0 {
		t.Fatalf("invalid paths retained states=%d images=%d pending=%d", len(w.imageStates), len(w.images), w.loadingImages)
	}
}

func TestInlineMathHandlesEscapesCurrencySubscriptsAndErrors(t *testing.T) {
	const src = `Price \$5 and $10, code ` + "`$not_math$`" + `, formula $a_1 + b_2$ and $\{x\}$`
	var doc markdown.Document
	doc.Parse(src)
	p := newInlineProjection(&doc, src, "")
	if p == nil {
		t.Fatal("newInlineProjection returned nil for mixed currency, escape, code, and math")
	}
	p.SetCaret(&doc, -1)
	var mathBodies []string
	for _, sp := range doc.Spans(&doc.Blocks[0]) {
		if body, ok := strings.CutPrefix(sp.Image, technicalScheme+"inline:"); ok {
			mathBodies = append(mathBodies, body)
		}
	}
	if len(mathBodies) != 2 || mathBodies[0] != "a_1 + b_2" || mathBodies[1] != `\{x\}` {
		t.Fatalf("inline math bodies = %v, want [a_1 + b_2 \\{x\\}]", mathBodies)
	}
	// Entering first formula keeps rendered math anchored (zero-jump) and exposes
	// an inline math target for the anchored inspector popover.
	at := strings.Index(src, "a_1")
	p.SetCaret(&doc, at)
	stillRendered := false
	for _, sp := range doc.Spans(&doc.Blocks[0]) {
		if sp.Text == "$a_1 + b_2$" && sp.Image == technicalScheme+"inline:a_1 + b_2" {
			stillRendered = true
		}
	}
	if !stillRendered {
		t.Fatalf("active formula should stay rendered without layout jump: %+v", doc.Spans(&doc.Blocks[0]))
	}
	target, ok := p.targetAt(at)
	if !ok || target.kind != "math" || target.dest != "a_1 + b_2" {
		t.Fatalf("targetAt(%d) = %+v, ok=%v; want inline math target", at, target, ok)
	}
	// Invalid LaTeX produces empty bitmap so raw source remains visible without panic.
	var labels []diagramLabel
	if bmp := renderTechnical(t.Context(), technicalKey{kind: "inline", body: `\frac{1}{`}, &labels, new(float32)); bmp.Width != 0 {
		t.Fatalf("invalid formula unexpectedly rendered bitmap: %+v", bmp)
	}
}

func TestMathBlockProjectionEnterLeaveAndFencedLatex(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		body string
	}{
		{"display_dollars", "$$\n\\frac{a}{b}\n$$", `\frac{a}{b}`},
		{"single_line_dollars", "$$E=mc^2$$", `E=mc^2`},
		{"fenced_math", "```math\n\\sum_{i=1}^n i\n```", `\sum_{i=1}^n i`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var doc markdown.Document
			doc.Parse(tc.src)
			mp := newMathBlockProjection(&doc, tc.src)
			if mp == nil {
				t.Fatalf("newMathBlockProjection returned nil for %q", tc.src)
			}
			// Initially rendered as math image span with raw source fallback.
			if doc.Blocks[0].Kind != markdown.Paragraph {
				t.Fatalf("inactive kind = %v, want Paragraph", doc.Blocks[0].Kind)
			}
			sp := doc.Spans(&doc.Blocks[0])[0]
			if sp.Image != technicalScheme+"math:"+tc.body || sp.Text != tc.src {
				t.Fatalf("inactive math span = %+v", sp)
			}
			// Caret entry reveals editable LaTeX source code block.
			if !mp.SetCaret(&doc, 3) {
				t.Fatal("entering math block should switch to source")
			}
			if doc.Blocks[0].Kind != markdown.Code || doc.Blocks[0].Text != tc.src {
				t.Fatalf("active math block = %+v", doc.Blocks[0])
			}
			if got := mp.VisibleOffset(3); got != 3 {
				t.Fatalf("VisibleOffset(3) = %d, want 3", got)
			}
			// Leaving restores rendered math block.
			if !mp.SetCaret(&doc, -1) {
				t.Fatal("leaving math block should restore rendered image")
			}
			if doc.Blocks[0].Kind != markdown.Paragraph {
				t.Fatalf("restored kind = %v, want Paragraph", doc.Blocks[0].Kind)
			}
		})
	}
}

func TestFenceProjectionEmptyAndIndentedFences(t *testing.T) {
	t.Run("empty fence block stays editable without panic", func(t *testing.T) {
		const src = "```go\n```"
		var doc markdown.Document
		doc.Parse(src)
		fp := newFenceProjection(&doc, src)
		if fp == nil {
			t.Fatal("expected fenceProjection for empty code fence")
		}
		if got := fp.VisibleOffset(fp.first); got != 0 {
			t.Fatalf("empty fence VisibleOffset = %d, want 0", got)
		}
		if got := fp.SourceOffset(0, false); got != fp.first {
			t.Fatalf("empty fence SourceOffset = %d, want %d", got, fp.first)
		}
		if !fp.SetCaret(&doc, 0) || doc.Blocks[0].Text != src {
			t.Fatalf("entering opening fence should reveal full source: %+v", doc.Blocks[0])
		}
		if !fp.SetCaret(&doc, -1) || doc.Blocks[0].Text != "" {
			t.Fatalf("leaving empty fence should hide fences: %+v", doc.Blocks[0])
		}
	})

	t.Run("indented fence block preserves offsets", func(t *testing.T) {
		const src = "  ```go\n  x := 1\n  ```"
		var doc markdown.Document
		doc.Parse(src)
		fp := newFenceProjection(&doc, src)
		if fp == nil {
			t.Fatal("expected fenceProjection for indented code fence")
		}
		at := strings.Index(src, "x := 1")
		if got := fp.VisibleOffset(at); got != 0 {
			t.Fatalf("indented fence VisibleOffset(%d) = %d, want 0", at, got)
		}
		if got := fp.SourceOffset(0, false); got != at {
			t.Fatalf("indented fence SourceOffset(0) = %d, want %d", got, at)
		}
	})
}

func TestRemoteImageToggleCancelsInFlightAndBlocksZeroRequests(t *testing.T) {
	pngBytes := makeTestPNG(t, 16, 16, color.RGBA{0x10, 0x80, 0xd0, 0xff})
	var hits atomic.Int32
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/slow.png" {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				return
			case <-release:
			}
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()
	defer close(release)

	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DisableRemoteImages = true
	posted := make(chan func(), 16)
	m := &module{settings: store, windows: map[*previewWindow]struct{}{}}
	w := &previewWindow{
		m:      m,
		wakes:  new(app.Invalidator),
		lang:   i18n.Chinese,
		postUI: func(fn func()) { posted <- fn },
	}
	m.windows[w] = struct{}{}
	defer w.close()

	// Disabled initially: zero HTTP requests for normal PNG and shields.io URL.
	if _, ok := w.previewImage(srv.URL + "/a.png"); ok {
		t.Fatal("remote image returned ready while disabled")
	}
	if _, ok := w.previewImage("https://img.shields.io/badge/Build-passing-brightgreen"); ok {
		t.Fatal("shields.io URL should not synthesize a bitmap while remote images are disabled")
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("remote hits while disabled = %d, want 0", got)
	}

	for i := range maxImages + 1 {
		w.previewRemoteImage(fmt.Sprintf("https://example.org/blocked/%d", i))
	}
	if len(w.imageStates) != 0 {
		t.Fatalf("disabled URLs retained %d image states", len(w.imageStates))
	}

	// Enable remote images and load fast PNG.
	if err := store.update(func(s *moduleSettings) { s.DisableRemoteImages = false }); err != nil {
		t.Fatal(err)
	}
	w.applyRemoteImagePolicy(false)
	_, _ = w.previewImage(srv.URL + "/fast.png")
	drainPostedUI(t, posted)
	if bmp, ok := w.previewImage(srv.URL + "/fast.png"); !ok || bmp.Width <= 0 {
		t.Fatalf("fast remote image not loaded: %+v ok=%v", bmp, ok)
	}
	// Start an in-flight slow request, then disable remote images immediately.
	_, _ = w.previewImage(srv.URL + "/slow.png")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("slow request did not start")
	}
	if err := store.update(func(s *moduleSettings) { s.DisableRemoteImages = true }); err != nil {
		t.Fatal(err)
	}
	m.applyRemoteImagePolicy(true)
	// Apply broadcast callback and in-flight cancellation callback.
	for range 2 {
		drainPostedUI(t, posted)
	}
	if len(w.images) != 0 {
		t.Fatalf("remote image cache not cleared on disable: %v", w.images)
	}
	before := hits.Load()
	if _, ok := w.previewImage(srv.URL + "/fast.png"); ok || hits.Load() != before {
		t.Fatalf("disabled toggle still served or fetched remote image: hits %d -> %d", before, hits.Load())
	}
}

func TestCodeHighlightProducesSyntaxRunsForLiveAndPreview(t *testing.T) {
	w := &previewWindow{
		wakes: new(app.Invalidator),
	}
	defer w.codeHL.clear()

	const code = "package main\nfunc add(a, b int) int { return a + b } // sum"
	w.scheduleCodeHighlight("go", code)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if !w.codeHL.waitIdle(ctx) {
		t.Fatal("background syntax highlighting timed out")
	}
	w.codeHL.palette.Use(false, nil)
	const line = "func add(a, b int) int { return a + b } // sum"
	runs := w.highlightPreviewCodeLine("go", line, nil)
	colorOf := func(text string) gfx.Color {
		at := strings.Index(line, text)
		for _, r := range runs {
			if r.Start <= at && at < r.End {
				return w.codeHL.palette.Colors[r.Class]
			}
		}
		return gfx.Color{}
	}
	keyword, comment := colorOf("func"), colorOf("// sum")
	if keyword.Alpha == 0 || comment.Alpha == 0 || keyword == comment {
		t.Fatalf("keyword %v, comment %v in %+v", keyword, comment, runs)
	}
}

func TestCodeHighlightQueuesEveryPreviewFence(t *testing.T) {
	w := &previewWindow{}
	defer w.codeHL.clear()
	var source strings.Builder
	for i := range 12 {
		fmt.Fprintf(&source, "~~~go\nvar name%d = 1\n~~~\n\n", i)
	}
	var doc markdown.Document
	doc.Parse(source.String())
	w.scheduleDocCodeHighlights(&doc)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if !w.codeHL.waitIdle(ctx) {
		t.Fatal("preview highlighting did not drain")
	}
	w.codeHL.palette.Use(false, nil)
	for i := range 12 {
		line := fmt.Sprintf("var name%d = 1", i)
		if len(w.highlightPreviewCodeLine("go", line, nil)) == 0 {
			t.Fatalf("preview fence %d has no tokens", i)
		}
	}
}

func TestCodeHighlightCapacityDoesNotRestartLayout(t *testing.T) {
	w := &previewWindow{}
	defer w.codeHL.clear()
	w.codeHL.tokens = markdowncode.Tokens{}
	for i := range maxCodeHighlightLines {
		w.codeHL.tokens[markdowncode.Key{Language: "go", Line: fmt.Sprintf("var x%d int", i)}] = nil
	}
	before := w.codeHL.version.Load()
	w.scheduleCodeHighlight("go", "const more = 1")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if !w.codeHL.waitIdle(ctx) {
		t.Fatal("highlight job did not finish")
	}
	if got := len(w.codeHL.tokens); got != maxCodeHighlightLines || w.codeHL.version.Load() != before {
		t.Fatalf("a full cache restarted layout and retained %d entries", got)
	}
}

func TestCodeHighlightLateCompletionKeepsNewDocumentJob(t *testing.T) {
	var c codeHighlightState
	defer c.clear()
	block := markdowncode.Block{Language: "go", Text: "var a int"}
	c.ctx, c.cancel = context.WithCancel(t.Context())
	old := c.ctx
	c.clear()
	c.ctx, c.cancel = context.WithCancel(t.Context())
	c.pending = map[markdowncode.Block]struct{}{block: {}}
	c.running = 1
	c.idleCh = make(chan struct{})
	key := markdowncode.Key{Language: block.Language, Line: block.Text}
	if _, added := c.finish(old, block, markdowncode.Tokens{key: nil}); added || len(c.tokens) != 0 || c.running != 1 || c.idleCh == nil {
		t.Fatalf("old completion changed active state: added=%v, running=%d", added, c.running)
	}
	if _, ok := c.pending[block]; !ok {
		t.Fatal("old completion removed the new job")
	}
	if _, added := c.finish(c.ctx, block, markdowncode.Tokens{key: nil}); !added || c.running != 0 || c.idleCh != nil {
		t.Fatal("new job did not publish and wake waiters")
	}
}

func TestRemoteImageToggleReleasesFullQueueForRelayout(t *testing.T) {
	posted := make(chan func(), maxConcurrentImages)
	w := &previewWindow{
		wakes:  new(app.Invalidator),
		postUI: func(fn func()) { posted <- fn },
		fetchRemoteImageCtx: func(ctx context.Context, _ string) ([]byte, string, error) {
			<-ctx.Done()
			return nil, "", ctx.Err()
		},
	}
	defer w.cancelRemoteImages()
	for i := range maxConcurrentImages {
		w.previewRemoteImage(fmt.Sprintf("https://example.org/%d.png", i))
	}
	w.applyRemoteImagePolicy(true)
	w.applyRemoteImagePolicy(false)
	w.laidWidth = 800
	w.previewRemoteImage("https://example.org/next.png")
	for range maxConcurrentImages {
		drainPostedUI(t, posted)
	}
	if w.loadingImages != 0 || w.laidWidth != -1 {
		t.Fatalf("released image slots did not trigger a new layout: loading=%d width=%v", w.loadingImages, w.laidWidth)
	}
}
