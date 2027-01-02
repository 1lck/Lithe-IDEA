package workbench

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowntoc"
)

func clickHitLabeled(t *testing.T, h *harness, label string) {
	t.Helper()
	h.click(center(h.hitLabeled(label)))
}

func clickTOCHitLabeled(t *testing.T, h *harness, s *markdownPreviewState, label string) {
	t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel && hit.Bounds.X >= s.pageArea.X {
			h.click(center(hit.Bounds))
			return
		}
	}
	t.Fatalf("no TOC control named %q in pageArea %+v", label, s.pageArea)
}

func typeIntoFocused(t *testing.T, h *harness, text string) {
	t.Helper()
	if err := h.driver.Type(text); err != nil {
		t.Fatalf("Type(%q): %v", text, err)
	}
	h.settleChain()
}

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

	// Switch to preview-only wide pane and open floating TOC via real UI buttons.
	lang := h.app.language()
	clickHitLabeled(t, h, i18n.Shared(lang, "editor.markdownPreviewView"))
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.contents"))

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

	// Toggle heading numbering via the real TOC quick toggle button and ensure source is untouched.
	beforeSource := d.view.TextSnapshot().String()
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.tocNumberingToggle"))
	if got := d.view.TextSnapshot().String(); got != beforeSource {
		t.Fatal("enabling heading numbering mutated document source")
	}
	if d.dirty() {
		t.Fatal("enabling heading numbering marked document dirty")
	}
	if idx := s.headingIndex("install"); idx != 2 {
		t.Fatalf("anchor resolution changed when numbering enabled: got %d, want 2", idx)
	}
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
	clickHitLabeled(t, h, i18n.Shared(lang, "editor.markdownPreviewView"))
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.contents"))

	unfoldedHeight := s.height
	if len(s.toc.nodes) != 3 {
		t.Fatalf("nodes = %d, want 3", len(s.toc.nodes))
	}

	// 1. Folding Chapter One in TOC via the real branch chevron button must NOT fold the body.
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.tocCollapseBranch"))
	if len(s.toc.rows) != 2 {
		t.Fatalf("TOC rows after collapsing Chapter One = %d, want 2", len(s.toc.rows))
	}
	if len(s.toc.hidden) != 0 || math.Abs(float64(s.height-unfoldedHeight)) > 1 {
		t.Fatalf("collapsing TOC branch unexpectedly folded body: hidden=%v height=%v vs %v", s.toc.hidden, s.height, unfoldedHeight)
	}

	// 2. Re-expand TOC branch via real button, then fold Chapter One in the body via real fold button.
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.tocExpandBranch"))
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.sectionFold"))
	if len(s.toc.rows) != 3 {
		t.Fatalf("folding body section unexpectedly collapsed TOC rows: got %d, want 3", len(s.toc.rows))
	}
	if len(s.toc.hidden) == 0 || s.height >= unfoldedHeight {
		t.Fatalf("body fold did not shrink rendered height: hidden=%d height=%v vs %v", len(s.toc.hidden), s.height, unfoldedHeight)
	}

	// 3. Also fold Sub Section itself, then jump to Sub Section: both ancestor and target must unfold!
	h.app.post(func(a *App) {
		a.toggleBodySectionFold(a.project, d, s, 1)
		a.jumpMarkdownHeading(a.project, d, s, 1)
	})
	h.settleChain()
	if len(s.toc.bodyFolded) != 0 || len(s.toc.hidden) != 0 {
		t.Fatalf("jumping to folded subsection did not unfold ancestor and target: bodyFolded=%v hidden=%v", s.toc.bodyFolded, s.toc.hidden)
	}
	if !s.contentsOpen {
		t.Fatal("wide floating TOC unexpectedly closed on jump")
	}
}

type countingTOCKernel struct {
	*testKernel
	mu               sync.Mutex
	empty, populated int
	queries          []string
	hold             chan struct{}
	started          chan string
}

func (k *countingTOCKernel) MarkdownToc(ctx context.Context, req core.MarkdownTocRequest) (core.MarkdownTocResponse, error) {
	k.mu.Lock()
	if len(req.Headings) == 0 {
		k.empty++
	} else {
		k.populated++
		k.queries = append(k.queries, req.Query)
	}
	hold, started := k.hold, k.started
	k.mu.Unlock()

	if hold != nil {
		if started != nil {
			select {
			case started <- req.Query:
			case <-ctx.Done():
				return core.MarkdownTocResponse{}, ctx.Err()
			}
		}
		select {
		case <-hold:
		case <-ctx.Done():
			return core.MarkdownTocResponse{}, ctx.Err()
		}
	}
	return k.Client.MarkdownToc(ctx, req)
}

func (k *countingTOCKernel) counts() (empty, populated int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.empty, k.populated
}

func TestMarkdownNativeTOCSearchAndNoHeadingsEmptyState(t *testing.T) {
	kernel := &countingTOCKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	d := openMarkdown(t, h, "Just plain prose without any headings.\n")
	lang := h.app.language()
	clickHitLabeled(t, h, i18n.Shared(lang, "editor.markdownPreviewView"))
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.contents"))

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

	if empty, _ := kernel.counts(); empty != 0 {
		t.Errorf("sent %d empty TOC requests for prose without headings", empty)
	}

	// Insert headings, collapse Alpha via real branch button, and type "target" into the real search input.
	h.app.post(func(a *App) {
		a.insertForTest(d, "\n# Alpha\n\n## Beta\n\n### Target\n\n# Gamma\n")
	})
	h.settleChain()
	s := d.markdown
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.tocCollapseBranch"))

	searchRect := h.pageHit(i18n.Shared(lang, "desktop.markdown.tocSearch")).Bounds
	h.click(center(searchRect))
	typeIntoFocused(t, h, "target")
	if _, pop := kernel.counts(); pop == 0 {
		t.Fatal("adding headings did not request a Core projection")
	}
	if s.toc.filter != "target" {
		t.Fatalf("search input did not receive typed text: got %q", s.toc.filter)
	}
	if s.toc.matchCount != 1 || len(s.toc.rows) != 3 {
		t.Fatalf("search filter mismatch: matchCount=%d rows=%d, want 1 and 3 (with ancestors)", s.toc.matchCount, len(s.toc.rows))
	}

	// Clicking the real clear-search button restores the prior collapsed state of Alpha.
	clickHitLabeled(t, h, i18n.Shared(lang, "native.clearSearch"))
	if s.toc.filter != "" {
		t.Fatalf("clear search button did not clear filter: %q", s.toc.filter)
	}
	if len(s.toc.rows) != 2 {
		t.Fatalf("clearing search did not restore collapsed TOC state: rows=%d, want 2", len(s.toc.rows))
	}
}

func TestMarkdownNativeTOCAsyncCoalescingAndClosedSkip(t *testing.T) {
	kernel := &countingTOCKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	d := openMarkdown(t, h, "# One\n\nBody.\n\n## Two\n\nMore.\n\n### Target\n\nEnd.\n")
	s := d.markdown
	lang := h.app.language()

	// With TOC closed, numbering off, and no body folds, opening and editing must send ZERO Core TOC requests.
	clickHitLabeled(t, h, i18n.Shared(lang, "editor.markdownPreviewView"))
	h.app.post(func(a *App) {
		a.insertForTest(d, "\nExtra paragraph.\n")
	})
	h.settle()
	if _, pop := kernel.counts(); pop != 0 {
		t.Fatalf("closed TOC without numbering/folds triggered %d Core requests, want 0", pop)
	}

	// Gate Core to prove projection runs off the UI thread, coalesces rapid search changes, and discards stale results.
	hold := make(chan struct{})
	started := make(chan string, 4)
	kernel.mu.Lock()
	kernel.hold = hold
	kernel.started = started
	kernel.mu.Unlock()

	h.sendClick(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.contents"))))
	if got := awaitValueWithin(t, h, 5*time.Second, started, "initial TOC background call"); got != "" {
		t.Fatalf("first query = %q, want empty", got)
	}
	// While the background call is blocked, mutate the query twice: UI thread stays responsive and coalesces.
	h.app.post(func(a *App) {
		s.toc.filter = "t"
		a.scheduleMarkdownTOC(a.project, d, s)
		s.toc.filter = "target"
		a.scheduleMarkdownTOC(a.project, d, s)
	})
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("UI pump blocked while TOC call was in flight: %v", err)
	}

	kernel.mu.Lock()
	kernel.hold = nil
	kernel.started = nil
	kernel.mu.Unlock()
	close(hold)
	h.settleChain()

	if s.toc.appliedKey.query != "target" || s.toc.matchCount != 1 {
		t.Fatalf("coalesced final query mismatch: key=%q matchCount=%d", s.toc.appliedKey.query, s.toc.matchCount)
	}
}

func TestMarkdownNativeTOCWindowRangeAndWideNarrowResize(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 5500; i++ {
		fmt.Fprintf(&b, "## Heading %d\n\n", i)
		b.WriteString(strings.Repeat("Large document body content for windowing verification. ", 4))
		b.WriteString("\n\n")
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	if err := h.driver.Resize(1680, 720); err != nil {
		t.Fatalf("Resize wide initial: %v", err)
	}
	d := openMarkdown(t, h, b.String())
	s := d.markdown
	lang := h.app.language()
	// Use split view so resizing between 1680px and minWindowWidth (900px) moves pageArea.Width across 600px.
	clickHitLabeled(t, h, i18n.Shared(lang, "editor.markdownSplitView"))
	awaitStateWithin(t, h, 10*time.Second, "windowed markdown layout", func() bool {
		return s.windowed && s.win.picked && len(s.headings) > 0
	})
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.contents"))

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
	if !s.nativeTOCWide(d) {
		t.Fatalf("expected wide docked TOC initially at 1680px, pageArea=%+v", s.pageArea)
	}

	// Fold first heading in body while wide, then resize down to minWindowWidth across the 600px threshold.
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.sectionFold"))
	if len(s.toc.bodyFolded) != 1 {
		t.Fatalf("expected 1 folded section before resize, got %d", len(s.toc.bodyFolded))
	}

	if err := h.driver.Resize(minWindowWidth, 720); err != nil {
		t.Fatalf("Resize narrow: %v", err)
	}
	h.settleChain()
	if s.nativeTOCWide(d) {
		t.Fatalf("expected narrow popover mode below 600px, pageArea=%+v", s.pageArea)
	}
	if len(s.toc.bodyFolded) != 1 {
		t.Fatalf("narrow resize lost bodyFolded state: %v", s.toc.bodyFolded)
	}

	// In narrow popover mode, jumping to a heading closes the TOC popover while retaining fold state of other sections.
	h.app.post(func(a *App) {
		s.showContents(false)
		a.jumpMarkdownHeading(a.project, d, s, 2)
	})
	h.settleChain()
	if s.contentsOpen {
		t.Fatal("narrow TOC popover stayed open after jump")
	}
	if len(s.toc.bodyFolded) != 1 {
		t.Fatalf("unrelated body fold was lost in narrow mode: %v", s.toc.bodyFolded)
	}

	// Resize back wide (>= 600px) and reopen TOC: docks again and keeps fold state.
	if err := h.driver.Resize(1680, 720); err != nil {
		t.Fatalf("Resize wide: %v", err)
	}
	h.settleChain()
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.contents"))
	if !s.nativeTOCWide(d) {
		t.Fatalf("expected wide docked TOC after resizing back to 1680px, pageArea=%+v", s.pageArea)
	}
	if len(s.toc.bodyFolded) != 1 {
		t.Fatalf("wide resize lost bodyFolded state: %v", s.toc.bodyFolded)
	}
}

func TestMarkdownNativeTOCMultiHeadingHTMLDisambiguation(t *testing.T) {
	// One HTML fragment produces multiple headings sharing Start=0.
	var html strings.Builder
	html.WriteString("<div><h2>HTML Alpha</h2>")
	for i := range 20 {
		fmt.Fprintf(&html, "<p>Filler paragraph %d for vertical separation between HTML headings.</p>", i)
	}
	html.WriteString("<h2>HTML Beta</h2>")
	for i := range 25 {
		fmt.Fprintf(&html, "<p>Beta tail paragraph %d so Beta can reach the viewport top.</p>", i)
	}
	html.WriteString("</div>\n")

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, html.String())
	s := d.markdown
	lang := h.app.language()
	clickHitLabeled(t, h, i18n.Shared(lang, "editor.markdownPreviewView"))
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.contents"))

	if len(s.toc.nodes) != 2 {
		t.Fatalf("expected 2 HTML headings, got %d: %+v", len(s.toc.nodes), s.toc.nodes)
	}
	if s.toc.nodes[0].Start != s.toc.nodes[1].Start {
		t.Fatalf("expected shared source Start for single HTML block, got %d vs %d", s.toc.nodes[0].Start, s.toc.nodes[1].Start)
	}
	top0, ok0 := s.view.BlockAnchorTop(s.toc.nodes[0].BlockIndex)
	top1, ok1 := s.view.BlockAnchorTop(s.toc.nodes[1].BlockIndex)
	if !ok0 || !ok1 || top1 <= top0 {
		t.Fatalf("expected distinct vertical anchors for HTML headings: (%v,%v) vs (%v,%v)", top0, ok0, top1, ok1)
	}
	// At top of document, active heading must be Alpha (0), NOT Beta (1).
	if active := s.activeHeadingIndex(); active != 0 {
		t.Fatalf("active heading at top = %d, want 0 (HTML Alpha)", active)
	}
	// Jumping to HTML Beta must scroll to Beta's distinct block anchor, not Alpha's.
	h.app.post(func(a *App) { a.jumpMarkdownHeading(a.project, d, s, 1) })
	h.settleChain()
	if s.scroll <= top0 {
		t.Fatalf("jump to second HTML heading did not scroll past first: scroll=%v top0=%v top1=%v", s.scroll, top0, top1)
	}
	if active := s.activeHeadingIndex(); active != 1 {
		t.Fatalf("active heading after jump to Beta = %d, want 1", active)
	}
}

func TestMarkdownNativeTOCOver512BranchesAndCrossWindowNumbering(t *testing.T) {
	const chapters = markdowntoc.MaxFoldStateKeys + 10
	var b strings.Builder
	for i := range chapters {
		fmt.Fprintf(&b, "# Chapter %d\n\n## Sub %d\n\nBody %d.\n\n", i, i, i)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	d := openMarkdown(t, h, b.String())
	s := d.markdown
	lang := h.app.language()
	clickHitLabeled(t, h, i18n.Shared(lang, "editor.markdownPreviewView"))
	clickHitLabeled(t, h, i18n.Shared(lang, "desktop.markdown.contents"))

	// Collapse all >512 branches via the real button and verify the last branch stays collapsed.
	clickTOCHitLabeled(t, h, s, i18n.Shared(lang, "desktop.markdown.tocCollapseAll"))
	if len(s.toc.rows) != chapters {
		t.Fatalf("visible rows after collapsing %d branches = %d, want %d", chapters, len(s.toc.rows), chapters)
	}
	if !s.toc.rows[chapters-1].TocCollapsed {
		t.Fatalf("branch %d past 512 was not collapsed", chapters-1)
	}

	// Verify layout cache invalidation tracks MarkdownHeadingNumbers even if updated externally via publication.
	beforeLaid := s.laidHeadingNumbers
	h.app.post(func(a *App) {
		a.settings.MarkdownHeadingNumbers = !beforeLaid
		a.invalidator.Invalidate()
	})
	h.settleChain()
	if s.laidHeadingNumbers == beforeLaid {
		t.Fatal("paintMarkdown did not relayout when MarkdownHeadingNumbers changed")
	}
}
