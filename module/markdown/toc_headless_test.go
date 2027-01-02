//go:build vivahead

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func awaitStudioTOC(t *testing.T, s *headless.Session, w *previewWindow) {
	t.Helper()
	doneCh := make(chan struct{}, 1)
	w.toc.worker.mu.Lock()
	prev := w.toc.worker.onDone
	w.toc.worker.onDone = func() {
		select {
		case doneCh <- struct{}{}:
		default:
		}
		if prev != nil {
			prev()
		}
	}
	w.toc.worker.mu.Unlock()
	defer func() {
		w.toc.worker.mu.Lock()
		w.toc.worker.onDone = prev
		w.toc.worker.mu.Unlock()
	}()

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		if err := s.Frame(); err != nil {
			t.Fatalf("Frame: %v", err)
		}
		want, needed := w.desiredTOCKey()
		if !needed || (w.toc.appliedValid && w.toc.appliedKey == want) {
			// Render one more frame so UI declared before the Draw-phase poll reflects the adopted TOC.
			if err := s.Frame(); err != nil {
				t.Fatalf("Frame: %v", err)
			}
			return
		}
		select {
		case <-doneCh:
		case <-timer.C:
			t.Fatalf("timed out waiting for studio TOC projection: appliedValid=%v applied=%+v want=%+v", w.toc.appliedValid, w.toc.appliedKey, want)
		}
	}
}

func TestStudioTOCFoldedRowAndWindowHintRenderWithoutPanic(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DefaultViewMode = string(modeSplit)
	m := &module{settings: store, windows: make(map[*previewWindow]struct{})}
	w := &previewWindow{
		m:             m,
		wakes:         new(app.Invalidator),
		lang:          i18n.Chinese,
		outlinePinned: true,
	}
	m.windows[w] = struct{}{}
	w.initHandlers()
	defer w.close()

	src := strings.Join([]string{
		"# 指南",
		"",
		"简介段落。",
		"",
		"## 安装",
		"",
		"安装说明。",
		"",
		"### 子步骤",
		"",
		"子步骤正文。",
		"",
		"## 配置",
		"",
		"配置正文。",
		"",
	}, "\n")
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: src})

	cfg := w.config()
	cfg.Width, cfg.Height = 1200, 800
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	awaitStudioTOC(t, session, w)
	if len(w.toc.nodes) < 4 {
		t.Fatalf("nodes = %d, want >= 4", len(w.toc.nodes))
	}
	// Fold "## 安装" (which contains "### 子步骤") before rendering the pinned TOC.
	w.toggleBodySectionFold(1)
	awaitStudioTOC(t, session, w)
	if len(w.toc.hidden) == 0 {
		t.Fatal("expected hidden blocks after folding section body")
	}
	if _, err := session.Locate(tr(w.lang, "outline.sectionFoldedHint")); err != nil {
		t.Fatalf("folded TOC badge button missing interactive identity: %v", err)
	}

	// Jumping to the child heading inside the folded section must unfold and re-render cleanly.
	w.jumpHeading(2)
	awaitStudioTOC(t, session, w)
	if len(w.toc.hidden) != 0 {
		t.Fatalf("hidden blocks remain after jump unfold: %v", w.toc.hidden)
	}

	// Exercise the actual layout-anchor cap (>20000 visual lines) and verify out-of-range jump shifts window.
	var big strings.Builder
	big.WriteString("# Start\n\n")
	for i := range 20500 {
		if i == 20200 {
			big.WriteString("\n## Deep Tail Heading\n\nTail paragraph.\n\n")
		}
		fmt.Fprintf(&big, "Paragraph line %d with visible body text.\n\n", i)
	}
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "large.md", Version: 2, Text: big.String()})
	awaitStudioTOC(t, session, w)
	if err := session.Frame(); err != nil {
		t.Fatalf("frame with large-file TOC window help failed: %v", err)
	}
	if !w.splitCapped {
		t.Fatal("expected splitCapped=true for >20000 visual-line document")
	}
	if _, err := session.Locate(tr(w.lang, "outline.windowRangeHelp")); err != nil {
		t.Fatalf("large-file window help button missing interactive identity: %v", err)
	}
	// Jump to the out-of-range tail heading: splitBlockStart must shift and lay out the target block.
	tailIdx := len(w.headings) - 1
	w.jumpHeading(tailIdx)
	if err := session.Frame(); err != nil {
		t.Fatalf("frame after out-of-range jump failed: %v", err)
	}
	if w.splitBlockStart == 0 {
		t.Fatal("out-of-range jump did not shift splitBlockStart")
	}
	if _, ok := w.view.BlockAnchorTop(w.headings[tailIdx].blockIndex); !ok {
		t.Fatal("out-of-range target heading was not laid out after window shift")
	}
}

func TestStudioLivePreviewModeNumberingFoldingAndJump(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Default mode is modePreview (Typora live editor)!
	m := &module{settings: store, windows: make(map[*previewWindow]struct{})}
	w := &previewWindow{
		m:             m,
		wakes:         new(app.Invalidator),
		lang:          i18n.English,
		outlinePinned: true,
	}
	m.windows[w] = struct{}{}
	w.initHandlers()
	defer w.close()

	src := strings.Join([]string{
		"# Guide",
		"",
		"Intro paragraph.",
		"",
		"## Setup",
		"",
		"Setup details.",
		"",
		"### Tokens",
		"",
		"Token details.",
		"",
		"## Usage",
		"",
		"Usage details.",
		"",
	}, "\n")
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: src})
	if w.mode != modePreview {
		t.Fatalf("default mode = %q, want %q", w.mode, modePreview)
	}

	cfg := w.config()
	cfg.Width, cfg.Height = 1280, 760
	s, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	awaitStudioTOC(t, s, w)
	if w.live == nil {
		t.Fatal("live editor was not initialized in default Preview mode")
	}

	// 1. Toggle heading numbering via the real TOC button and verify live heading style gets "1.1.1".
	if err := s.ClickLabel(tr(w.lang, "outline.numbering")); err != nil {
		t.Fatalf("click numbering toggle: %v", err)
	}
	store.flush()
	awaitStudioTOC(t, s, w)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	tokensLine := w.toc.nodes[2].Line - 1
	if hs := w.liveHeadingStyleForLine(tokensLine); hs.Prefix != "1.1.1" {
		t.Fatalf("live mode heading prefix = %q, want 1.1.1", hs.Prefix)
	}
	if w.draftText() != src {
		t.Fatal("live mode heading numbering mutated source text")
	}

	// 2. Fold "## Setup" in live mode and verify native editorView line folding collapses its body & child.
	setupLine := w.toc.nodes[1].Line - 1
	if _, err := s.Locate(tr(w.lang, "outline.sectionFold")); err != nil {
		t.Fatalf("live preview missing section fold button: %v", err)
	}
	w.toggleBodySectionFoldByLine(setupLine)
	awaitStudioTOC(t, s, w)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if !w.sourceView.Folded(setupLine) {
		t.Fatalf("live editor did not fold section starting at line %d", setupLine)
	}
	if hs := w.liveHeadingStyleForLine(setupLine); hs.FoldedBadge == "" {
		t.Fatal("folded live heading missing folded badge")
	}

	// 3. Jump to "### Tokens" inside the folded Setup section: parent must unfold in live editor!
	w.jumpHeading(2)
	awaitStudioTOC(t, s, w)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.sourceView.Folded(setupLine) {
		t.Fatal("jumping to child heading in live preview did not unfold parent section")
	}
}

func TestStudioPlainTextTOCPopoverCloseAndCrossWindowNumbering(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DefaultViewMode = string(modeSplit)
	m := &module{settings: store, windows: make(map[*previewWindow]struct{})}
	w1 := &previewWindow{m: m, wakes: new(app.Invalidator), lang: i18n.English, outlinePinned: true}
	w2 := &previewWindow{m: m, wakes: new(app.Invalidator), lang: i18n.English, outlinePinned: true}
	m.windows[w1] = struct{}{}
	m.windows[w2] = struct{}{}
	w1.initHandlers()
	w2.initHandlers()
	defer w1.close()
	defer w2.close()

	src := "# One\n\nBody.\n\n## Two\n\nMore.\n"
	w1.applySnapshot(&documentSnapshot{DocumentID: "d1", Path: "a.md", Version: 1, Text: src})
	w2.applySnapshot(&documentSnapshot{DocumentID: "d2", Path: "b.md", Version: 1, Text: src})

	cfg1 := w1.config()
	cfg1.Width, cfg1.Height = 1100, 700
	s1, err := headless.Open(cfg1, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()

	cfg2 := w2.config()
	cfg2.Width, cfg2.Height = 1100, 700
	s2, err := headless.Open(cfg2, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()

	awaitStudioTOC(t, s1, w1)
	awaitStudioTOC(t, s2, w2)
	if w2.laidHeadingNumbers {
		t.Fatal("expected w2 laidHeadingNumbers=false initially")
	}

	// Toggling numbering in w1 must invalidate and re-layout w2 as well.
	if err := s1.ClickLabel(tr(w1.lang, "outline.numbering")); err != nil {
		t.Fatal(err)
	}
	store.flush()
	awaitStudioTOC(t, s2, w2)
	if err := s2.Frame(); err != nil {
		t.Fatal(err)
	}
	if !w2.laidHeadingNumbers {
		t.Fatal("sibling Studio window did not relayout body when numbering toggled in another window")
	}

	// Plain-text mode TOC popover close button must close contentsOpen without clearing outlinePinned.
	w1.mode = modeSource
	w1.outlinePinned = true
	w1.contentsOpen = true
	if err := s1.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s1.ClickLabel(tr(w1.lang, "preview.dismiss")); err != nil {
		t.Fatalf("plain-text TOC popover missing close button: %v", err)
	}
	if err := s1.Frame(); err != nil {
		t.Fatal(err)
	}
	if w1.contentsOpen {
		t.Fatal("plain-text TOC popover did not close")
	}
	if !w1.outlinePinned {
		t.Fatal("closing plain-text TOC popover unexpectedly cleared outlinePinned")
	}
}

func TestStudioSplitMultiHeadingHTMLActiveAndJump(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DefaultViewMode = string(modeSplit)
	m := &module{settings: store, windows: make(map[*previewWindow]struct{})}
	w := &previewWindow{m: m, wakes: new(app.Invalidator), lang: i18n.English, outlinePinned: true}
	m.windows[w] = struct{}{}
	w.initHandlers()
	defer w.close()

	var html strings.Builder
	html.WriteString("<div><h2>HTML First</h2>")
	for i := range 22 {
		fmt.Fprintf(&html, "<p>Separator paragraph %d inside a single HTML block.</p>", i)
	}
	html.WriteString("<h2>HTML Second</h2>")
	for i := range 25 {
		fmt.Fprintf(&html, "<p>Bottom paragraph %d so the second heading can reach the viewport top.</p>", i)
	}
	html.WriteString("</div>\n")

	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "html.md", Version: 1, Text: html.String()})
	cfg := w.config()
	cfg.Width, cfg.Height = 1200, 700
	s, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	awaitStudioTOC(t, s, w)
	if len(w.toc.nodes) != 2 {
		t.Fatalf("expected 2 HTML headings, got %d", len(w.toc.nodes))
	}
	top0, ok0 := w.view.BlockAnchorTop(w.toc.nodes[0].BlockIndex)
	top1, ok1 := w.view.BlockAnchorTop(w.toc.nodes[1].BlockIndex)
	if !ok0 || !ok1 || top1 <= top0 {
		t.Fatalf("expected distinct HTML heading anchors: (%v,%v) vs (%v,%v)", top0, ok0, top1, ok1)
	}
	if active := w.activeHeadingIndex(); active != 0 {
		t.Fatalf("active heading at top = %d, want 0", active)
	}
	w.jumpHeading(1)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.scroll <= top0 {
		t.Fatalf("jump to second HTML heading did not scroll past first: scroll=%v top0=%v top1=%v", w.scroll, top0, top1)
	}
	if active := w.activeHeadingIndex(); active != 1 {
		t.Fatalf("active heading after jump = %d, want 1", active)
	}
}

func TestStudioTOCNumberedSearchInFoldedSection(t *testing.T) {
	for _, tc := range []struct {
		lang             i18n.Language
		name, query, src string
	}{
		{i18n.English, "en", "Shortcuts", "# Workspace guide\n\nBrowse your projects and configure the editor.\n\n## Editor\n\nChoose the font and theme.\n\n### Shortcuts\n\nCustomize keyboard bindings.\n\n## Project tree\n\nBrowse files and folders.\n"},
		{i18n.Chinese, "zh", "快捷键", "# 工作区指南\n\n浏览项目，配置编辑器。\n\n## 编辑器\n\n选择字体与主题。\n\n### 快捷键\n\n自定义按键绑定。\n\n## 项目树\n\n浏览文件和文件夹。\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := loadSettingsStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			store.data.DefaultViewMode = string(modeSplit)
			m := &module{settings: store, windows: make(map[*previewWindow]struct{})}
			w := &previewWindow{m: m, wakes: new(app.Invalidator), lang: tc.lang}
			m.windows[w] = struct{}{}
			w.initHandlers()
			defer w.close()
			w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: tc.src})
			w.outlinePinned = true
			cfg := w.config()
			cfg.Width, cfg.Height = 1280, 620
			s, err := headless.Open(cfg, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			s.SetSystemAppearance(app.AppearanceLight)
			awaitStudioTOC(t, s, w)
			check(s.ClickLabel(tr(w.lang, "outline.numbering")))
			store.flush()
			awaitStudioTOC(t, s, w)
			if len(w.toc.nodes) != 4 || w.headingStyleFor(w.toc.nodes[2].BlockIndex).Prefix != "1.1.1" {
				t.Fatalf("heading numbering did not take effect: %+v", w.toc.nodes)
			}
			child := w.toc.nodes[2].BlockIndex
			if _, visible := w.view.BlockAnchorTop(child); !visible {
				t.Fatal("child missing before folding")
			}
			w.toggleBodySectionFold(1)
			w.toc.filter = tc.query
			capture := func(theme string) {
				t.Helper()
				awaitStudioTOC(t, s, w)
				check(s.Frame())
				if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
					check(s.Screenshot(filepath.Join(dir, "toc-"+theme+"-"+tc.name+".png")))
				}
			}
			capture("light")
			if _, visible := w.view.BlockAnchorTop(child); visible {
				t.Fatal("folded result still laid out")
			}
			if w.toc.matchCount != 1 || !w.blockHidden(w.toc.nodes[2].BlockIndex) {
				t.Fatalf("search did not preserve the body fold: %d matches, hidden %v", w.toc.matchCount, w.toc.hidden)
			}
			s.SetSystemAppearance(app.AppearanceDark)
			capture("dark")
			w.jumpHeading(2)
			awaitStudioTOC(t, s, w)
			check(s.Frame())
			if _, visible := w.view.BlockAnchorTop(child); !visible {
				t.Fatal("jump did not restore the hidden heading in the preview")
			}
			if len(w.toc.hidden) != 0 || w.toc.filter != tc.query {
				t.Fatalf("jump lost the query or left the result hidden: %q, %v", w.toc.filter, w.toc.hidden)
			}
		})
	}
}
