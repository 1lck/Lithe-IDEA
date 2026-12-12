package workbench

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
)

func openStickyDocument(t *testing.T, h *harness, kernel *semanticTestKernel) *semanticFixture {
	t.Helper()
	text := "class OrderService {\n    // Submit one order\n    void submit(Order order) {\n" +
		strings.Repeat("        validate(order);\n", 70) + "    }\n\n    int count;\n}\n" + strings.Repeat("// Next section\n", 80)
	f := openSemanticFixtureText(t, h, kernel, text)
	h.app.reduceChrome(core.SetChromeOpen(itemStructure, false))
	f.server.features = map[string]bool{featureDocumentSymbols: true}
	h.settle()
	if kernel.requestCount() != 0 {
		t.Fatal("requested symbols before scrolling with Structure closed")
	}
	return f
}

func scrollStickyDocument(t *testing.T, f *semanticFixture, row int) {
	t.Helper()
	f.d.view.SetScrollOffset(0, float32(row)*f.d.view.LineHeight())
	f.h.app.invalidator.Invalidate()
	f.h.settle()
}

func showStickyDocument(t *testing.T, f *semanticFixture) {
	t.Helper()
	scrollStickyDocument(t, f, 24)
	f.waitForRequests(t, 1)
	if got := f.kernel.request(0).Operation; got != pluginSemanticDocumentSymbols {
		t.Fatalf("operation = %q", got)
	}
	method := symbolAt("submit", 6, 1, 74)
	method.SelectionRange.Start.Line = 2
	method.Range.End.UTF16Column = 0
	f.deliver(t, "op-1", pluginMethodDocumentSymbols, symbolsResult(t, symbolAt("OrderService", 5, 0, 76, method)))
	f.h.await("class and method with Structure closed", func() bool {
		return f.h.shows("OrderService") && f.h.shows("submit(")
	})
}

func TestStickyHeadersWithoutStructure(t *testing.T) {
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	f := openStickyDocument(t, h, kernel)
	showStickyDocument(t, f)
	v := f.d.view
	before, end := v.Selection()
	press := gfx.PointerEvent{Kind: gfx.PointerDown, Target: f.d.hit, Button: gfx.PointerButtonPrimary,
		X: v.TextLeft() + 12, Y: f.d.lastArea.Y + v.LineHeight()/2}
	if result := h.app.documentPointer(f.p, f.d, press); !result.Handled {
		t.Fatal("unhandled press on header")
	}
	if a, b := v.Selection(); a != before || b != end {
		t.Fatal("header press hit the text underneath")
	}
	scrollStickyDocument(t, f, 74)
	if !h.shows("OrderService") || h.shows("submit(") {
		t.Fatal("expected only the enclosing class after the method")
	}
	scrollStickyDocument(t, f, 80)
	if h.shows("OrderService") || h.shows("submit(") {
		t.Fatal("headers outlived the class")
	}
	scrollStickyDocument(t, f, 24)
	if !h.shows("submit(") || kernel.requestCount() != 1 {
		t.Fatal("scrolling did not reuse the current symbols")
	}
	if !v.ApplyTextChange(editorview.PrepareTextChange(v.TextSnapshot(), strings.Repeat("updated\n", 160), 0)) {
		t.Fatal("edit rejected")
	}
	h.settle()
	scrollStickyDocument(t, f, 24)
	if h.shows("OrderService") || v.StickyHit(press.X, press.Y) {
		t.Fatal("stale header survived an edit")
	}
}

func TestStickyHeadersEmptyAnswer(t *testing.T) {
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	f := openStickyDocument(t, h, kernel)
	scrollStickyDocument(t, f, 12)
	f.waitForRequests(t, 1)
	f.deliver(t, "op-1", pluginMethodDocumentSymbols, symbolsResult(t))
	scrollStickyDocument(t, f, 18)
	if kernel.requestCount() != 1 || h.shows("OrderService") || h.shows("submit(") {
		t.Fatal("empty answer should leave a normal viewport without repeated requests")
	}
}
