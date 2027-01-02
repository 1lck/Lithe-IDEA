//go:build vivahead

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// hoverLine moves the pointer over a line, which brings up its block controls.
func hoverLine(t *testing.T, h *testHost, s *headless.Session, line int) {
	t.Helper()
	v := h.w.sourceView
	if err := s.Move(v.TextLeft()+60, v.LineTop(line)+v.LineHeight()/2); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
}

func TestBlockGutterTurnIntoMoveDuplicateDeleteAndInsert(t *testing.T) {
	const original = "Alpha\n\nBeta\n\nGamma"
	h, s := openLiveEditor(t, original)
	w := h.w
	w.lang = i18n.Chinese
	v := w.sourceView
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// Place caret on "Alpha" (line 0) and convert it to H2 via block menu.
	v.SetSelection(0, 0)
	check(s.Frame())
	hoverLine(t, h, s, 0)
	check(s.ClickLabel(tr(w.lang, "block.actions")))
	check(s.Frame())
	if !w.gutter.menuOpen || !s.HasText(tr(w.lang, "block.turnInto")) {
		t.Fatalf("block menu did not open: %v", s.Texts())
	}
	check(s.ClickLabel("二级标题"))
	h.acceptEdit()
	check(s.Frame())
	if got := v.TextSnapshot().Line(0); got != "## Alpha" {
		t.Fatalf("convert to h2 = %q, want ## Alpha", got)
	}

	// Move line 0 ("## Alpha") down past "Beta".
	v.SetSelection(0, 0)
	check(s.Frame())
	hoverLine(t, h, s, 0)
	check(s.ClickLabel(tr(w.lang, "block.actions")))
	check(s.Frame())
	check(s.ClickLabel(tr(w.lang, "block.moveDown")))
	h.acceptEdit()
	check(s.Frame())
	if got := w.draftText(); got != "Beta\n\n## Alpha\n\nGamma" {
		t.Fatalf("move down = %q", got)
	}

	// Move "## Alpha" back up.
	hoverLine(t, h, s, 2)
	check(s.ClickLabel(tr(w.lang, "block.actions")))
	check(s.Frame())
	check(s.ClickLabel(tr(w.lang, "block.moveUp")))
	h.acceptEdit()
	check(s.Frame())
	if got := w.draftText(); got != "## Alpha\n\nBeta\n\nGamma" {
		t.Fatalf("move up = %q", got)
	}

	// Duplicate "## Alpha".
	hoverLine(t, h, s, 0)
	check(s.ClickLabel(tr(w.lang, "block.actions")))
	check(s.Frame())
	check(s.ClickLabel(tr(w.lang, "block.duplicate")))
	h.acceptEdit()
	check(s.Frame())
	if got := w.draftText(); got != "## Alpha\n\n## Alpha\n\nBeta\n\nGamma" {
		t.Fatalf("duplicate = %q", got)
	}

	// Delete the duplicated second "## Alpha" (line 2).
	at := v.TextSnapshot().LineStart(2)
	v.SetSelection(at, at)
	check(s.Frame())
	hoverLine(t, h, s, 2)
	check(s.ClickLabel(tr(w.lang, "block.actions")))
	check(s.Frame())
	check(s.ClickLabel(tr(w.lang, "block.delete")))
	h.acceptEdit()
	check(s.Frame())
	if got := w.draftText(); got != "## Alpha\n\nBeta\n\nGamma" {
		t.Fatalf("delete = %q", got)
	}

	// Click "+" gutter button on line 0 to insert a block below and open slash menu.
	v.SetSelection(0, 0)
	check(s.Frame())
	hoverLine(t, h, s, 0)
	check(s.ClickLabel(tr(w.lang, "block.add")))
	h.acceptEdit()
	check(s.Frame())
	if w.slash == nil || !w.slash.visible {
		t.Fatalf("expected slash menu after + click, draft=%q", w.draftText())
	}
}

func TestTaskCheckboxClickToggle(t *testing.T) {
	const original = "# Tasks\n\n- [ ] Ship v2\n- [x] Done"
	h, s := openLiveEditor(t, original)
	w := h.w
	v := w.sourceView
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Click(v.TextLeft()+4, v.LineTop(2)+v.LineHeight()/2))
	h.acceptEdit()
	check(s.Frame())
	if got := v.TextSnapshot().Line(2); got != "- [x] Ship v2" {
		t.Fatalf("task toggle on = %q", got)
	}
	check(s.Click(v.TextLeft()+4, v.LineTop(2)+v.LineHeight()/2))
	h.acceptEdit()
	check(s.Frame())
	if got := v.TextSnapshot().Line(2); got != "- [ ] Ship v2" {
		t.Fatalf("task toggle off = %q", got)
	}
}

func TestFormatHighlightAndInlineLinkBar(t *testing.T) {
	const original = "Hello Lithe"
	h, s := openLiveEditor(t, original)
	w := h.w
	v := w.sourceView
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	v.SetSelection(0, 5)
	check(s.Frame())
	check(s.ClickLabel(tr(w.lang, "format.highlight")))
	h.acceptEdit()
	check(s.Frame())
	if got := v.TextSnapshot().Line(0); got != "==Hello== Lithe" {
		t.Fatalf("highlight = %q", got)
	}
	if !w.isWrappedWith(w.formatRange(), "==") {
		t.Fatal("expected highlight active state")
	}

	// Click link button to open inline link URL bar and apply URL.
	check(s.ClickLabel(tr(w.lang, "format.link")))
	check(s.Frame())
	if !w.formatLinkOpen {
		t.Fatal("inline link bar did not open")
	}
	check(s.Type("https://lithe.dev"))
	check(s.ClickLabel(tr(w.lang, "format.linkApply")))
	h.acceptEdit()
	check(s.Frame())
	if w.formatLinkOpen || !strings.Contains(w.draftText(), "[Hello](https://lithe.dev)") {
		t.Fatalf("inline link apply failed: open=%v draft=%q", w.formatLinkOpen, w.draftText())
	}
}

func TestFrontMatterInPreviewOutlinePinAndStatusWidth(t *testing.T) {
	const doc = "---\ntitle: Markdown v2\nstatus: Active\ntags: [notion, viva]\n---\n\n# Overview\n\nHello world 你好世界\n\n## Details\n\nMore prose here.\n"
	h, s := openLiveEditor(t, doc)
	w := h.w
	w.lang = i18n.Chinese
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Frame())

	// Front Matter property card appears in Preview mode with summary chips.
	if !s.HasText(tr(w.lang, "fm.title")) {
		t.Fatalf("missing Front Matter card in preview mode: %v", s.Texts())
	}

	// Wait deterministically for async stats to settle (bounded deadline).
	statsReady := make(chan struct{}, 4)
	w.statsJob.mu.Lock()
	w.statsJob.onDone = func() {
		select {
		case statsReady <- struct{}{}:
		default:
		}
	}
	w.statsJob.mu.Unlock()
	if !w.pollStats().ready {
		select {
		case <-statsReady:
		case <-time.After(2 * time.Second):
			t.Fatal("async stats did not become ready before deadline")
		}
	}
	check(s.Frame())
	if !w.stats.ready {
		t.Fatal("async stats did not become ready after frame")
	}

	// Status strip displays compact Chinese/English counts (excluding Front Matter),
	// with full character and paragraph breakdown inside the details popover.
	// Body: Overview(1 EN) + Hello(1 EN) + world(1 EN) + 你好世界(4 ZH) + Details(1 EN) + More(1 EN) + prose(1 EN) + here(1 EN).
	wantStats := trFormat(w.lang, "status.statsCompact", map[string]string{
		"cjk": "4",
		"en":  "7",
	})
	if !s.HasText(wantStats) {
		t.Fatalf("missing stats summary %q in status strip: %v", wantStats, s.Texts())
	}
	if w.stats.chars != 43 || w.stats.paragraphs != 2 {
		t.Fatalf("unexpected detailed body stats: %+v", w.stats)
	}
	check(s.ClickLabel(tr(w.lang, "status.width")))
	check(s.Frame())
	check(s.ClickLabel(tr(w.lang, "width.narrow")))
	check(s.Frame())
	if got := w.m.settings.get().ContentWidthPreset; got != "narrow" {
		t.Fatalf("width preset = %q, want narrow", got)
	}

	// Mini-TOC is hidden by default to avoid scrollbar overlap; enabling ShowMiniTOC
	// shows the trigger, which pins the outline sidebar and unpins it on click.
	if _, err := s.Locate(tr(w.lang, "outline.pin")); err == nil {
		t.Fatal("Mini-TOC trigger should be hidden by default")
	}
	_ = w.m.settings.update(func(cfg *moduleSettings) { cfg.ShowMiniTOC = true })
	check(s.Frame())
	check(s.ClickLabel(tr(w.lang, "outline.pin")))
	check(s.Frame())
	if !w.outlinePinned || !s.HasText("Overview") || !s.HasText("Details") {
		t.Fatalf("outline sidebar did not pin: pinned=%v texts=%v", w.outlinePinned, s.Texts())
	}
	check(s.ClickLabel(tr(w.lang, "outline.unpin")))
	check(s.Frame())
	if w.outlinePinned {
		t.Fatal("outline sidebar did not unpin")
	}
}

func TestNotionInputRulesAndListIndent(t *testing.T) {
	h, s := openLiveEditor(t, "")
	w := h.w
	v := w.sourceView
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// Typing "[] " converts automatically to "- [ ] ".
	check(s.Type("["))
	h.acceptEdit()
	check(s.Type("]")) // Steps over the bracket that "[" closed.
	check(s.Type(" "))
	h.acceptEdit()
	h.acceptEdit() // input rule rewrite
	check(s.Frame())
	if got := v.TextSnapshot().Line(0); got != "- [ ] " {
		t.Fatalf("task input rule = %q, want '- [ ] '", got)
	}

	// Tab nests an item under the one above it. Shift+Tab takes it out again.
	check(s.Keys("tab"))
	if got := w.draftText(); got != "- [ ] " {
		t.Fatalf("tab nested the first item: %q", got)
	}
	check(s.Type("top"))
	h.acceptEdit()
	check(s.Keys("enter"))
	h.acceptEdit()
	check(s.Frame())
	check(s.Keys("tab"))
	h.acceptEdit()
	if got := v.TextSnapshot().Line(1); got != "  - [ ] " {
		t.Fatalf("tab indent = %q", got)
	}
	check(s.Keys("shift+tab"))
	h.acceptEdit()
	if got := v.TextSnapshot().Line(1); got != "- [ ] " {
		t.Fatalf("shift+tab outdent = %q", got)
	}

	// Wrap selection with parentheses.
	check(s.Type("note"))
	h.acceptEdit()
	start := v.TextSnapshot().LineStart(1) + len("- [ ] ")
	v.SetSelection(start, start+len("note"))
	check(s.Type("("))
	h.acceptEdit()
	if got := v.TextSnapshot().Line(1); got != "- [ ] (note)" {
		t.Fatalf("pair wrap = %q", got)
	}

	// Opening code fence + Enter auto-closes the fence.
	end := v.TextSnapshot().Len()
	v.SetSelection(end, end)
	check(s.Type("\n\n```go"))
	h.acceptEdit()
	check(s.Keys("enter"))
	h.acceptEdit()
	if !strings.Contains(w.draftText(), "```go\n\n```") {
		t.Fatalf("code fence auto-close = %q", w.draftText())
	}
}

func TestBlockDragReorderLiveOverlaysAndFrontMatterEdit(t *testing.T) {
	const original = "---\ntitle: Draft\nstatus: WIP\n---\n\n# First\n\n> [!TIP]\n> Helpful note\n\n- [ ] Live task\n\n```go\nfmt.Println(1)\n```\n\nLast paragraph"
	h, s := openLiveEditor(t, original)
	w := h.w
	w.lang = i18n.Chinese
	v := w.sourceView
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Frame())

	hoverLine(t, h, s, w.fmLines+4)

	// Click live alert badge to open 5-kind dropdown and choose [!IMPORTANT].
	check(s.ClickLabel(tr(w.lang, "alert.changeKind")))
	check(s.Frame())
	check(s.ClickLabel(tr(w.lang, "alert.important")))
	h.acceptEdit()
	check(s.Frame())
	if !strings.Contains(w.draftText(), "> [!IMPORTANT]") {
		t.Fatalf("alert kind switch failed: %q", w.draftText())
	}

	// Click live checkbox overlay button to toggle task.
	check(s.ClickLabel(tr(w.lang, "block.toggleTask")))
	h.acceptEdit()
	check(s.Frame())
	if !strings.Contains(w.draftText(), "- [x] Live task") {
		t.Fatalf("live checkbox toggle failed: %q", w.draftText())
	}

	// Drag "# First" block handle down past the last paragraph.
	firstLine := w.fmLines + 1
	at := v.TextSnapshot().LineStart(firstLine)
	v.SetSelection(at, at)
	hoverLine(t, h, s, firstLine)
	handle, err := s.Locate(tr(w.lang, "block.actions"))
	check(err)
	hx := handle.Bounds.X + handle.Bounds.Width/2
	hy := handle.Bounds.Y + handle.Bounds.Height/2
	targetY := v.LineTop(v.TextSnapshot().LineCount()-1) + v.LineHeight()*0.8
	check(s.Press(hx, hy))
	check(s.Move(hx, targetY))
	check(s.Release(hx, targetY))
	h.acceptEdit()
	check(s.Frame())
	if !strings.HasSuffix(strings.TrimSpace(w.draftText()), "# First") {
		t.Fatalf("drag reorder did not move # First to end: %q", w.draftText())
	}

	// Expand Front Matter card, edit "status", and add a new property.
	check(s.ClickLabel(tr(w.lang, "fm.expand")))
	check(s.Frame())
	if !w.updateFrontMatterProperty("status", "Done") {
		t.Fatal("failed to update front matter status")
	}
	h.acceptEdit()
	if !w.updateFrontMatterProperty("author", "Lithe") {
		t.Fatal("failed to add front matter author")
	}
	h.acceptEdit()
	check(s.Frame())
	if !strings.Contains(w.draftText(), "status: Done\n") || !strings.Contains(w.draftText(), "author: Lithe\n") {
		t.Fatalf("front matter edits missing: %q", w.draftText())
	}
}

func TestCaptureMarkdownStudioVisualQA(t *testing.T) {
	outDir := os.Getenv("LITHE_MD_VISUAL_OUT")
	if outDir == "" {
		t.Skip("set LITHE_MD_VISUAL_OUT to capture headless PNG screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const writing = "# Release notes\n\nEdit **bold text** beside *italics*, `code`, ==highlights== and [a link](https://example.org).\n\n> 选中文字时，段落保持排版。\n\n- [x] Write the first draft\n- [ ] Review the changes\n\n| Feature | Status |\n| --- | --- |\n| Live editing | Ready |\n| Table navigation |   |"
	h, live := openLiveEditor(t, writing)
	live.SetSystemAppearance(app.AppearanceLight)
	at := strings.Index(writing, "bold") + 2
	h.w.sourceView.SetSelection(at, at)
	for range 2 {
		if err := live.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	if err := live.Screenshot(filepath.Join(outDir, "inline-light-en.png")); err != nil {
		t.Fatal(err)
	}
	at = strings.Index(writing, "Ready") + 2
	h.w.sourceView.SetSelection(at, at)
	if err := live.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := live.Screenshot(filepath.Join(outDir, "table-light-en.png")); err != nil {
		t.Fatal(err)
	}
	const sample = "---\ntitle: Lithe Markdown Studio\nstatus: Ready\ntags: [markdown, notion, viva]\n---\n\n# Markdown Studio v2\n\n这里支持**无跳动所见即所得**、左侧块操作柄、斜杠命令与浮动格式栏。\n\n> [!TIP]\n> 使用柔和圆角卡片替代彩色左侧竖条，并自动适配亮暗与 DIY 主题。\n\n## 任务与结构\n\n- [x] 顶栏减法与分段模式胶囊\n- [ ] 右侧悬浮刻度大纲与可固定侧栏\n\n```go\nfunc hello() {\n\tfmt.Println(\"Lithe Markdown Studio\")\n}\n```\n\n## 对比表格\n\n| 模块 | 旧版 | v2 |\n| --- | --- | --- |\n| 顶栏 | 堆叠杂乱 | 38px 轻盈分段 |\n| 块操作 | 缺失 | + / ⋮⋮ 句柄 |\n"

	for _, tc := range []struct {
		name string
		dark bool
		mode viewMode
		pin  bool
		fm   bool
	}{
		{"preview-dark-zh", true, modePreview, false, false},
		{"preview-light-zh", false, modePreview, true, true},
		{"split-dark-zh", true, modeSplit, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := loadSettingsStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			store.data.DefaultViewMode = string(tc.mode)
			store.data.FrontMatterExpanded = tc.fm
			w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.Chinese}
			w.initHandlers()
			w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "docs/markdown-studio.md", Version: 1, Text: sample})
			w.outlinePinned = tc.pin
			cfg := w.config()
			cfg.Width, cfg.Height = 1120, 720
			session, err := headless.Open(cfg, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			if tc.dark {
				session.SetSystemAppearance(app.AppearanceDark)
			} else {
				session.SetSystemAppearance(app.AppearanceLight)
			}
			for range 2 {
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			}
			hlCtx, hlCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer hlCancel()
			w.codeHL.waitIdle(hlCtx)
			for range 2 {
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			}
			shotPath := filepath.Join(outDir, tc.name+".png")
			if err := session.Screenshot(shotPath); err != nil {
				t.Fatal(err)
			}
		})
	}
}
