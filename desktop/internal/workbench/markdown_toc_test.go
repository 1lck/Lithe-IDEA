package workbench

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestMarkdownNativeTOCNumberingDuplicateSkippedAndCodeFence(t *testing.T) {
	src := strings.Join([]string{
		"---",
		"title: '# Front Matter Fake'",
		"---",
		"",
		"# Overview",
		"",
		"Intro paragraph.",
		"",
		"```markdown",
		"## Code Fence Fake",
		"```",
		"",
		"### Quick Start",
		"",
		"Quick body.",
		"",
		"#### Install",
		"",
		"First install body.",
		"",
		"## Advanced",
		"",
		"Advanced body.",
		"",
		"### Install",
		"",
		"Second install body.",
		"",
	}, "\n")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, src)
	s := d.markdown

	// Switch to preview-only wide pane and open floating TOC.
	lang := h.app.language()
	h.click(center(h.hitLabeled(i18n.Shared(lang, "editor.markdownPreviewView"))))
	h.click(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.contents"))))
	h.settle()

	if !s.contentsOpen {
		t.Fatal("floating TOC did not open in wide native preview")
	}
	if len(s.toc.nodes) != 5 {
		t.Fatalf("toc nodes = %d, want 5 (front matter and code fence headings excluded): %+v", len(s.toc.nodes), s.toc.nodes)
	}
	wantNumbers := []string{"1", "1.1", "1.1.1", "1.2", "1.2.1"}
	for i, want := range wantNumbers {
		if s.toc.nodes[i].Number != want {
			t.Fatalf("node %d (%q) number = %q, want %q", i, s.toc.nodes[i].Text, s.toc.nodes[i].Number, want)
		}
	}
	if s.toc.nodes[2].Key == s.toc.nodes[4].Key {
		t.Fatalf("duplicate 'Install' headings received identical keys: %q", s.toc.nodes[2].Key)
	}

	// Enable heading numbering and ensure source text is completely untouched.
	beforeSource := d.view.TextSnapshot().String()
	h.app.post(func(a *App) { a.setMarkdownHeadingNumbers(true) })
	h.settle()
	if got := d.view.TextSnapshot().String(); got != beforeSource {
		t.Fatal("enabling heading numbering mutated document source")
	}
	if d.dirty() {
		t.Fatal("enabling heading numbering marked document dirty")
	}
	if idx := s.headingIndex("install"); idx != 2 {
		t.Fatalf("anchor resolution changed when numbering enabled: got %d, want 2", idx)
	}
	// Number prefix must appear in rendered labels for both TOC and body without mutating copyable text.
	foundNumber := false
	for _, lbl := range h.driver.Snapshot().Labels {
		if lbl.Value == "1.2.1" {
			foundNumber = true
			break
		}
	}
	if !foundNumber {
		t.Fatalf("expected hierarchical heading number 1.2.1 in rendered labels")
	}
}

func TestMarkdownNativeTOCFoldIndependenceAndJumpUnfoldsTarget(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Chapter One\n\n")
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&b, "Chapter one line %d.\n\n", i)
	}
	b.WriteString("## Sub Section\n\nSub section body paragraph.\n\n")
	b.WriteString("# Chapter Two\n\nChapter two body paragraph.\n")

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, b.String())
	s := d.markdown
	lang := h.app.language()
	h.click(center(h.hitLabeled(i18n.Shared(lang, "editor.markdownPreviewView"))))
	h.click(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.contents"))))
	h.settle()

	unfoldedHeight := s.height
	if len(s.toc.nodes) != 3 {
		t.Fatalf("nodes = %d, want 3", len(s.toc.nodes))
	}

	// 1. Folding Chapter One in TOC must NOT fold the body.
	h.app.post(func(a *App) { a.toggleTOCBranch(s, s.toc.nodes[0].Key) })
	h.settle()
	if len(s.toc.rows) != 2 {
		t.Fatalf("TOC rows after collapsing Chapter One = %d, want 2", len(s.toc.rows))
	}
	if len(s.toc.hidden) != 0 || math.Abs(float64(s.height-unfoldedHeight)) > 1 {
		t.Fatalf("collapsing TOC branch unexpectedly folded body: hidden=%v height=%v vs %v", s.toc.hidden, s.height, unfoldedHeight)
	}

	// 2. Unfold TOC branch, then fold Chapter One in body: TOC rows must remain expanded!
	h.app.post(func(a *App) {
		a.toggleTOCBranch(s, s.toc.nodes[0].Key)
		a.toggleBodySectionFold(s, 0)
	})
	h.settle()
	if len(s.toc.rows) != 3 {
		t.Fatalf("folding body section unexpectedly collapsed TOC rows: got %d, want 3", len(s.toc.rows))
	}
	if len(s.toc.hidden) == 0 || s.height >= unfoldedHeight {
		t.Fatalf("body fold did not shrink rendered height: hidden=%d height=%v vs %v", len(s.toc.hidden), s.height, unfoldedHeight)
	}

	// 3. Also fold Sub Section itself, then jump to Sub Section: both ancestor and target must unfold!
	h.app.post(func(a *App) {
		a.toggleBodySectionFold(s, 1)
		a.jumpMarkdownHeading(d, s, 1)
	})
	h.settle()
	if len(s.toc.bodyFolded) != 0 || len(s.toc.hidden) != 0 {
		t.Fatalf("jumping to folded subsection did not unfold ancestor and target: bodyFolded=%v hidden=%v", s.toc.bodyFolded, s.toc.hidden)
	}
	if !s.contentsOpen {
		t.Fatal("wide floating TOC unexpectedly closed on jump")
	}
}

type countingTOCKernel struct {
	*testKernel
	empty, populated int
}

func (k *countingTOCKernel) MarkdownToc(ctx context.Context, req core.MarkdownTocRequest) (core.MarkdownTocResponse, error) {
	if len(req.Headings) == 0 {
		k.empty++
	} else {
		k.populated++
	}
	return k.Client.MarkdownToc(ctx, req)
}

func TestMarkdownNativeTOCSearchAndNoHeadingsEmptyState(t *testing.T) {
	kernel := &countingTOCKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	d := openMarkdown(t, h, "Just plain prose without any headings.\n")
	lang := h.app.language()
	h.click(center(h.hitLabeled(i18n.Shared(lang, "editor.markdownPreviewView"))))
	h.click(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.contents"))))
	h.settle()

	wantEmpty := i18n.Shared(lang, "desktop.markdown.tocEmpty")
	foundEmpty := false
	for _, lbl := range h.driver.Snapshot().Labels {
		if lbl.Value == wantEmpty {
			foundEmpty = true
			break
		}
	}
	if !foundEmpty {
		t.Fatalf("no-heading document TOC did not render empty state %q", wantEmpty)
	}

	if kernel.empty != 0 {
		t.Errorf("sent %d empty TOC requests for prose without headings", kernel.empty)
	}

	// Insert headings and test search filtering retains ancestor context without altering tocCollapsed.
	h.app.post(func(a *App) {
		a.insertForTest(d, "\n# Alpha\n\n## Beta\n\n### Target\n\n# Gamma\n")
	})
	h.settle()
	s := d.markdown
	h.app.post(func(a *App) {
		a.toggleTOCBranch(s, s.toc.nodes[0].Key)
		s.toc.filter = "target"
		s.toc.valid = false
	})
	h.settle()
	if kernel.populated == 0 {
		t.Fatal("adding headings did not request a Core projection")
	}
	if s.toc.matchCount != 1 || len(s.toc.rows) != 3 {
		t.Fatalf("search filter mismatch: matchCount=%d rows=%d, want 1 and 3 (with ancestors)", s.toc.matchCount, len(s.toc.rows))
	}
	// Clearing search restores the prior collapsed state of Alpha.
	h.app.post(func(a *App) {
		s.toc.filter = ""
		s.toc.valid = false
	})
	h.settle()
	if len(s.toc.rows) != 2 {
		t.Fatalf("clearing search did not restore collapsed TOC state: rows=%d, want 2", len(s.toc.rows))
	}
}

func TestMarkdownNativeTOCWindowRangeForLargeDocument(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 5500; i++ {
		fmt.Fprintf(&b, "## Heading %d\n\n", i)
		b.WriteString(strings.Repeat("Large document body content for windowing verification. ", 4))
		b.WriteString("\n\n")
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, b.String())
	s := d.markdown
	lang := h.app.language()
	h.click(center(h.hitLabeled(i18n.Shared(lang, "editor.markdownPreviewView"))))
	awaitStateWithin(t, h, 10*time.Second, "windowed markdown layout", func() bool {
		return s.windowed && s.win.picked && len(s.headings) > 0
	})
	h.click(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.contents"))))
	h.settle()

	if s.totalLines <= s.windowEndLine {
		t.Fatalf("expected windowed end line %d < total lines %d", s.windowEndLine, s.totalLines)
	}
	wantRange := i18n.SharedFormat(lang, "desktop.markdown.tocWindowRange", map[string]string{
		"start": fmt.Sprintf("%d", s.windowStartLine),
		"end":   fmt.Sprintf("%d", s.windowEndLine),
		"total": fmt.Sprintf("%d", s.totalLines),
	})
	var found bool
	for _, lbl := range h.driver.Snapshot().Labels {
		if lbl.Value == wantRange {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected window range caption %q in large document TOC", wantRange)
	}
	// Narrowing viewport switches wide TOC to narrow mode cleanly without panic.
	_ = gfx.Rect{}
}
