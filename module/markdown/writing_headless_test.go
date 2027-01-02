//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func (h *testHost) acceptEdit() {
	h.t.Helper()
	id, params := h.request("editor/applyEdits")
	if params["expectedVersion"] != float64(h.w.version) {
		h.t.Fatal(params)
	}
	h.reply(id, object{"documentID": "doc", "version": h.w.version + 1, "applied": true})
	h.dispatch()
}

func TestSlashScrolledTab(t *testing.T) {
	h, s := openLiveEditor(t, strings.Repeat("## 标题\n\n一段正文。\n\n", 30))
	w := h.w
	v := w.sourceView
	w.region = func() gfx.Rect { return gfx.Rect{X: 310, Y: 60, Width: 1250, Height: 825} }
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Driver().Resize(1600, 907))
	check(s.Frame())
	end := v.TextSnapshot().Len()
	v.SetSelection(end, end)
	check(s.Frame())
	check(s.Frame())
	check(s.Keys("enter"))
	h.acceptEdit()
	check(s.Frame())
	// A hosted shortcut may get no subsequent TextInsert if the host times out.
	handled, err := s.Driver().ShortcutChord(0, '/')
	check(err)
	if !handled || !strings.HasSuffix(w.draftText(), "\n/") {
		t.Fatal("slash lost before text delivery")
	}
	h.acceptEdit()
	check(s.Frame())
	check(s.Frame())
	if w.slash == nil || !w.slash.visible {
		r, ok := v.CaretRect()
		t.Fatalf("no slash: caret %v %v area %v line %q", r, ok, w.sourceArea, v.TextSnapshot().Line(v.TextSnapshot().LineOf(v.TextSnapshot().Len())))
	}
	check(s.Keys("escape"))
	check(s.Keys("enter"))
	h.acceptEdit()
	check(s.Driver().Chord(0, "/"))
	h.acceptEdit()
	check(s.Frame())
	if !strings.HasSuffix(w.draftText(), "\n/\n\n/") || w.slash == nil || !w.slash.visible {
		t.Fatalf("normal keyboard delivery dropped or duplicated slash: %q", w.draftText())
	}
	check(s.Type("table"))
	h.acceptEdit()
	check(s.Keys("tab"))
	h.acceptEdit()
	if !strings.Contains(w.draftText(), "| --- |") {
		t.Fatal("keyboard command did not insert table")
	}
}

func TestLiveWorkspaceLinks(t *testing.T) {
	const src = "[正文](guide.md)\n\n| 任务 | 入口 |\n| --- | --- |\n| 编写 | [building-with-viva](.agents/skills/building-with-viva/SKILL.md) 和 [贡献](CONTRIBUTING.md) |\n\n# 标题"
	h, s := openLiveEditor(t, src)
	w := h.w
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []viewMode{modePreview, modeSplit} {
		w.switchViewMode(mode)
		at := strings.Index(src, "building-with-viva") + 2
		w.sourceView.SetSelection(at, at)
		check(s.Frame())
		check(s.Frame())
		if mode == modePreview {
			if got, ok := w.sourceView.RenderedDocBlockText(2); !ok || strings.Contains(got, "SKILL.md") || !strings.Contains(got, "building-with-viva") {
				t.Fatalf("table label exposed its path: %q", got)
			}
		}
		if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
			check(s.Screenshot(filepath.Join(dir, "links-"+string(mode)+".png")))
		}
		primaryModKey := gfx.KeyControlLeft
		if runtime.GOOS == "darwin" {
			primaryModKey = gfx.KeyMetaLeft
		}
		for _, tc := range []struct{ label, path string }{{"building-with-viva", ".agents/skills/building-with-viva/SKILL.md"}, {"贡献", "CONTRIBUTING.md"}, {"正文", "guide.md"}} {
			if mode == modePreview {
				// Typora behavior: plain click edits the link in place; Cmd/Ctrl+Click opens it.
				check(s.Driver().KeyDown(primaryModKey, ""))
				err := s.ClickLabel(tc.label)
				_ = s.Driver().KeyUp(primaryModKey, "")
				check(err)
			} else {
				check(s.ClickLabel(tc.label))
			}
			id, p := h.request("editor/open")
			if p["resource"].(object)["path"] != tc.path {
				t.Fatal(p)
			}
			h.reply(id, object{"opened": true})
			if w.draftText() != src {
				t.Fatal("link navigation edited the document")
			}
		}
	}
}

func TestSlashAtWritingCaret(t *testing.T) {
	for _, tc := range []struct {
		src, typed string
		at         int
	}{{"正文", "/", len("正文")}, {"Hello world", "/", 5}, {"", "／", 0}, {"# Notes", "/", 2}, {"  ", "/", 0}} {
		t.Run(tc.src+tc.typed, func(t *testing.T) {
			h, s := openLiveEditor(t, tc.src)
			w := h.w
			w.sourceView.SetSelection(tc.at, tc.at)
			if err := s.Type(tc.typed); err != nil {
				t.Fatal(err)
			}
			h.acceptEdit()
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			if w.slash == nil || !w.slash.visible {
				t.Fatalf("missing menu: %q", w.draftText())
			}
			if err := s.Type("table"); err != nil {
				t.Fatal(err)
			}
			h.acceptEdit()
			if err := s.Keys("tab"); err != nil {
				t.Fatal(err)
			}
			h.acceptEdit()
			got := w.draftText()
			if !strings.HasPrefix(got, tc.src[:tc.at]) || !strings.HasSuffix(got, tc.src[tc.at:]) || !strings.Contains(got, "| --- |") || strings.Contains(got, tc.typed) {
				t.Fatalf("incorrect replacement: %q", got)
			}
		})
	}
}

func TestLiveSlashKeyboardAndClick(t *testing.T) {
	const original = "# 文档\r\n\r\n\r\n\r\nNext"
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
	at := v.TextSnapshot().LineStart(2)
	v.SetSelection(at, at)
	check(s.Type("/"))
	h.acceptEdit()
	check(s.Frame())
	if w.slash == nil || !s.HasText("一级标题") || !s.HasText("六级标题") || !s.HasText("插入示例") {
		t.Fatalf("missing menu %v", s.Texts())
	}
	if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
		check(s.Screenshot(filepath.Join(dir, "slash-zh.png")))
	}
	check(s.Keys("down"))
	check(s.Keys("down"))
	check(s.Keys("enter"))
	h.acceptEdit()
	if got := v.TextSnapshot().Line(2); got != "## \r" || w.slash != nil {
		t.Fatalf("heading %q", got)
	}
	check(s.Compose("biao"))
	check(s.Type("标题"))
	h.acceptEdit()
	check(s.Keys("enter"))
	h.acceptEdit()
	check(s.Frame())
	check(s.Type("/"))
	h.acceptEdit()
	check(s.Compose("biao"))
	check(s.Type("表格"))
	h.acceptEdit()
	check(s.Frame())
	if w.slash == nil || len(w.slash.matches) != 1 || !s.HasText("表格") {
		t.Fatalf("no table match: %v", s.Texts())
	}
	check(s.Keys("right"))
	check(s.Keys("shift+down"))
	check(s.Frame())
	if !s.HasText("4 × 4") {
		t.Fatalf("table dimensions: %v", s.Texts())
	}
	check(s.ClickLabel("表格"))
	h.acceptEdit()
	check(s.Frame())
	if !strings.Contains(w.draftText(), "## 标题\r\n\r\n| 列 1 | 列 2 | 列 3 | 列 4 |\r\n| --- | --- | --- | --- |\r\n") {
		t.Fatalf("table %q", w.draftText())
	}
	if got := v.SelectedText(); got != "列 1" {
		t.Fatalf("selected placeholder %q", got)
	}
	check(s.Type("A"))
	h.acceptEdit()
	if !strings.Contains(w.draftText(), "| A | 列 2") {
		t.Fatal("table lost keyboard focus")
	}
	for range 2 {
		if !v.Undo() {
			t.Fatal("undo table insertion")
		}
		h.acceptEdit()
	}
	check(s.Frame())
	if w.slash != nil || v.TextSnapshot().Line(4) != "/表格\r" {
		t.Fatalf("undo did not restore literal query: %q", w.draftText())
	}
}

func TestLiveSlashModesAndLiteralSlash(t *testing.T) {
	for _, mode := range []viewMode{modeSource, modePreview, modeSplit} {
		t.Run(string(mode), func(t *testing.T) {
			h, s := openLiveEditor(t, "~~~sh\n\n~~~\n\nhttps:\n\n\x60code \n\n")
			w := h.w
			w.switchViewMode(mode)
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			v := w.sourceView
			for _, line := range []int{1, 4, 6, 8} {
				at := v.TextSnapshot().LineEnd(line)
				v.SetSelection(at, at)
				if err := s.Type("/"); err != nil {
					t.Fatal(err)
				}
				h.acceptEdit()
				if (w.slash != nil) != (line == 8) {
					t.Fatalf("unexpected slash state at line %d", line)
				}
			}
			if err := s.Keys("escape"); err != nil {
				t.Fatal(err)
			}
			if w.slash != nil || v.TextSnapshot().Line(8) != "/" {
				t.Fatal("Esc must keep a literal slash")
			}
			start, end := v.TextSnapshot().LineSpan(4)
			v.SetSelection(start, end)
			if err := s.Type("/"); err != nil {
				t.Fatal(err)
			}
			h.acceptEdit()
			if w.slash != nil || v.TextSnapshot().Line(4) != "/" {
				t.Fatal("replacing selected text must keep a literal slash")
			}
		})
	}
}

func TestLiveSlashPreservesLiteralInput(t *testing.T) {
	h, s := openLiveEditor(t, "\n")
	w := h.w
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	typeText := func(text string) {
		t.Helper()
		check(s.Type(text))
		h.acceptEdit()
		check(s.Frame())
	}
	check(s.Compose("/"))
	typeText("/")
	if w.slash == nil || !w.slash.visible {
		t.Fatal("committed IME slash did not open insert menu")
	}
	check(s.Keys("escape"))
	check(s.Keys("enter"))
	h.acceptEdit()
	typeText("/")
	typeText("table")
	if w.slash == nil || !w.slash.visible || w.slash.selected >= 0 {
		t.Fatal("typed query must show choices without arming Enter")
	}
	check(s.Keys("enter"))
	h.acceptEdit()
	if w.draftText() != "/\n\n/table\n\n\n" || w.slash != nil {
		t.Fatalf("Enter rewrote an absolute path: %q", w.draftText())
	}
	typeText("/")
	typeText("h6")
	check(s.Keys("down"))
	check(s.Driver().Resize(800, 100))
	check(s.Frame())
	check(s.Frame())
	check(s.Keys("enter"))
	h.acceptEdit()
	if w.sourceView.TextSnapshot().Line(4) != "/h6" {
		t.Fatalf("hidden choice consumed Enter: %q", w.draftText())
	}
	check(s.Driver().Resize(800, 500))
	check(s.Frame())
	typeText("/")
	typeText("h6")
	check(s.Keys("tab"))
	h.acceptEdit()
	if w.sourceView.TextSnapshot().Line(6) != "###### " {
		t.Fatalf("Tab failed to complete a heading: %q", w.draftText())
	}
}

func TestLiveWritingPreferences(t *testing.T) {
	h, s := openLiveEditor(t, "text\n")
	w, v := h.w, h.w.sourceView
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(w.m.settings.update(func(p *moduleSettings) {
		p.DisableSlashMenu = true
		p.HideFloatingBar = true
	}))
	v.SetSelection(0, 4)
	check(s.Frame())
	bold := tr(w.lang, "format.bold")
	if err := s.ClickLabel(bold); err == nil {
		t.Fatal("disabled floating bar visible")
	}
	check(w.m.settings.update(func(p *moduleSettings) { p.ShowFormattingToolbar = true }))
	check(s.Frame())
	check(s.ClickLabel(bold))
	h.acceptEdit()
	if v.TextSnapshot().Line(0) != "**text**" {
		t.Fatal("persistent toolbar lost selection")
	}
	end := v.TextSnapshot().Len()
	v.SetSelection(end, end)
	check(s.Type("/"))
	h.acceptEdit()
	if w.slash != nil {
		t.Fatal("automatic menu opened despite preference")
	}
	v.SetReadOnly(true)
	check(s.Frame())
	if err := s.ClickLabel(bold); err == nil || w.formatSelection("**", "") || len(w.edits) > 0 {
		t.Fatal("read-only source offered an edit")
	}
}

func TestLiveSelectionFormatCopyPasteAndList(t *testing.T) {
	h, s := openLiveEditor(t, "中文🙂\n\n- [x] 完成")
	v := h.w.sourceView
	primary := "ctrl+"
	if runtime.GOOS == "darwin" {
		primary = "cmd+"
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	v.SetSelection(0, len("中文🙂"))
	check(s.Frame())
	check(s.ClickLabel(tr(h.w.lang, "format.bold")))
	h.acceptEdit()
	check(s.Frame())
	if v.SelectedText() != "中文🙂" || v.TextSnapshot().Line(0) != "**中文🙂**" {
		t.Fatal(h.w.draftText())
	}
	check(s.Keys(primary + "b"))
	h.acceptEdit()
	if v.TextSnapshot().Line(0) != "中文🙂" {
		t.Fatal("shortcut failed to toggle bold")
	}
	s.Driver().SetClipboard("https://example.org")
	check(s.Keys(primary + "v"))
	h.acceptEdit()
	if v.TextSnapshot().Line(0) != "[中文🙂](https://example.org)" {
		t.Fatal(h.w.draftText())
	}
	v.SelectAll()
	check(s.Frame())
	check(s.Keys(primary + "c"))
	if s.Driver().Clipboard() != h.w.draftText() {
		t.Fatalf("copy %q", s.Driver().Clipboard())
	}
	end := v.TextSnapshot().Len()
	v.SetSelection(end, end)
	check(s.Keys("enter"))
	h.acceptEdit()
	if v.TextSnapshot().Line(3) != "- [ ] " {
		t.Fatal("task continuation")
	}
	check(s.Keys("enter"))
	h.acceptEdit()
	if v.TextSnapshot().Line(3) != "" {
		t.Fatal("empty list item did not exit")
	}
	check(s.Keys(primary + "/"))
	if h.w.slash == nil {
		t.Fatal("missing shortcut insert menu")
	}
	check(s.Keys("escape"))
	if len(h.w.edits) > 0 || h.w.slash != nil {
		t.Fatal("cancel changed source")
	}
}

func TestEditLinkPreservesTitleAndAdjacentText(t *testing.T) {
	const original = `[Guide](guide.md "Details ) here") next [Other](<a%20b.md> 'See also')`
	h, _ := openLiveEditor(t, original)
	w, v := h.w, h.w.sourceView
	v.SetSelection(1, 6)
	if !w.formatSelection("link", "") || v.SelectedText() != "guide.md" {
		t.Fatalf("expected the destination alone, selected %q", v.SelectedText())
	}
	v.SetSelection(1, 6)
	if !w.formatSelection("link", "other.md") || w.draftText() != `[Guide](other.md "Details ) here") next [Other](<a%20b.md> 'See also')` {
		t.Fatalf("unexpected link replacement: %q", w.draftText())
	}
	h.acceptEdit()
	at := strings.Index(w.draftText(), "Other")
	v.SetSelection(at, at+len("Other"))
	if !w.formatSelection("link", "") || v.SelectedText() != "<a%20b.md>" {
		t.Fatalf("unexpected second destination: %q", v.SelectedText())
	}
}

func TestLiveFormatExistingMarkup(t *testing.T) {
	const original = "a`b\n[示例](https://example.org/a(b))\n*italic*"
	h, _ := openLiveEditor(t, original)
	w, v := h.w, h.w.sourceView
	v.SetSelection(0, 3)
	if !w.formatSelection("`", "") || v.TextSnapshot().Line(0) != "``a`b``" {
		t.Fatalf("embedded backtick: %q", w.draftText())
	}
	h.acceptEdit()
	v.SetSelection(2, 3)
	if w.formatSelection("**", "") || w.formatSelection("`", "") || len(w.edits) != 0 {
		t.Fatal("edited a partial inline code span")
	}
	v.SetSelection(2, 5)
	if !w.formatSelection("`", "") || w.draftText() != original {
		t.Fatal("inline code toggle changed the content")
	}
	h.acceptEdit()
	at := v.TextSnapshot().LineStart(1) + 1
	v.SetSelection(at, at+len("示例"))
	if !w.formatSelection("link", "") || v.SelectedText() != "https://example.org/a(b)" || len(w.edits) != 0 {
		t.Fatal("link action should select the existing destination")
	}
	at = v.TextSnapshot().LineStart(2) + 1
	v.SetSelection(at, at+len("italic"))
	if !w.formatSelection("*", "") || v.TextSnapshot().Line(2) != "italic" {
		t.Fatal("italic toggle")
	}
	h.acceptEdit()
}

func BenchmarkMarkdownSlashFilter(b *testing.B) {
	h, s := openLiveEditor(b, "")
	if err := s.Type("/"); err != nil {
		b.Fatal(err)
	}
	h.acceptEdit()
	if m := h.w.slash; m == nil || !m.visible || len(m.matches) != len(slashCatalog) {
		b.Fatal("insert menu did not open")
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i%2 == 0 {
			if err := s.Type("h"); err != nil {
				b.Fatal(err)
			}
		} else if err := s.Keys("backspace"); err != nil {
			b.Fatal(err)
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			b.Fatal(err)
		}
		if m := h.w.slash; m == nil || !m.visible || (len(m.matches) == len(slashCatalog)) != (i%2 != 0) {
			b.Fatal("slash menu did not filter")
		}
	}
}

func TestLiveSlashTemplates(t *testing.T) {
	h, _ := openLiveEditor(t, "[^4]")
	m := &slashMenu{rows: 3, columns: 2}
	for _, item := range slashCatalog {
		text, caret := h.w.slashTemplate(&item, m, "\r\n")
		if text == "" || caret < 0 || caret > len(text) || strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") {
			t.Errorf("%s template %q caret %d", item.id, text, caret)
		}
		if item.id == "footnote" && !strings.Contains(text, "[^5]") {
			t.Errorf("footnote %q", text)
		}
		if strings.HasPrefix(item.id, "mermaid-") && !strings.HasPrefix(text, "```mermaid\r\n") {
			t.Error(item.id)
		}
	}
}

func TestFocusTypewriterAndAsyncStatsInMarkdownStudio(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\ntitle: 长文测试\n---\n\n# 第一章\n\n")
	for i := 0; i < 40; i++ {
		b.WriteString("这是中文写作段落 with English words.\n\n")
	}
	b.WriteString("## 结尾章节\n\n末尾段落内容。\n")

	h, s := openLiveEditor(t, b.String())
	w := h.w
	w.lang = i18n.Chinese
	w.statsDebounce = func(int) time.Duration { return 0 }
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// Enable both focus and typewriter modes via settings store.
	if err := w.m.settings.update(func(st *moduleSettings) {
		st.FocusMode = true
		st.TypewriterMode = true
	}); err != nil {
		t.Fatal(err)
	}
	check(s.Frame())

	// Wait for async stats via notification channel (bounded deadline, no busy polling).
	statsDone := make(chan struct{}, 8)
	w.statsJob.mu.Lock()
	w.statsJob.onDone = func() {
		select {
		case statsDone <- struct{}{}:
		default:
		}
	}
	w.statsJob.mu.Unlock()
	waitStats := func(wantMinCJK int) {
		t.Helper()
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		for {
			check(s.Frame())
			if w.stats.ready && w.stats.cjkChars >= wantMinCJK {
				return
			}
			select {
			case <-statsDone:
			case <-deadline.C:
				t.Fatalf("stats did not reach cjk>=%d: %+v", wantMinCJK, w.stats)
			}
		}
	}
	waitStats(320)

	// Open stats popover and toggle the ⓘ counting rules explanation.
	check(s.ClickLabel(tr(w.lang, "status.statsTitle")))
	check(s.Frame())
	if !w.statsOpen || !s.HasText(tr(w.lang, "status.statsCjk")) || !s.HasText(tr(w.lang, "status.statsParagraphs")) {
		t.Fatalf("stats popover missing metrics: open=%v texts=%v", w.statsOpen, s.Texts())
	}
	check(s.ClickLabel(tr(w.lang, "status.statsMethodTitle")))
	check(s.Frame())
	if !w.statsInfoOpen || !hasWrappedText(s.Texts(), tr(w.lang, "status.statsMethod")) {
		t.Fatalf("stats method explanation did not open: open=%v texts=%v", w.statsInfoOpen, s.Texts())
	}
	// Close popover and return keyboard focus to the source editor before typing.
	w.statsOpen = false
	w.statsInfoOpen = false
	w.focusSource = true
	check(s.Frame())

	// Type at the end of the file with Chinese IME composition and verify typewriter centers + stats update.
	v := w.sourceView
	endOff := v.TextSnapshot().Len()
	v.SetSelection(endOff, endOff)
	if !v.TypewriterPaused() {
		t.Fatal("SetSelection must pause typewriter before typing")
	}
	beforeCJK := w.stats.cjkChars
	check(s.Compose("xuxie"))
	check(s.Type("续写"))
	h.acceptEdit()
	check(s.Frame())
	if v.TypewriterPaused() {
		t.Fatal("typing must resume typewriter mode")
	}
	waitStats(beforeCJK + 2)

	// Heading navigation must pause typewriter mode.
	w.jumpHeading(0)
	check(s.Frame())
	if !v.TypewriterPaused() {
		t.Fatal("heading jump must pause typewriter mode")
	}
}

func TestVisualMarkdownStudioFocusTypewriterAndStats(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	var sample strings.Builder
	sample.WriteString("---\ntitle: Long-form Writing Notes\n---\n\n# Chapter 1 写作笔记\n\n")
	for i := 0; i < 18; i++ {
		sample.WriteString("这是一段用于验证专注模式淡化效果与打字机模式居中的中英文混排长文段落 with cross-platform Markdown writing.\n\n")
	}
	sample.WriteString("```go\nfunc excludedCode() { println(\"not counted\") }\n```\n\n")
	sample.WriteString("当前正在编辑的末尾段落：开启专注模式后，上方上下文柔和淡化，打字机模式让末行稳稳居中便于续写。\n")

	for _, theme := range []struct {
		name string
		dark bool
	}{
		{"dark", true},
		{"light", false},
	} {
		for _, langCase := range []struct {
			name string
			lang i18n.Language
		}{
			{"zh-Hans", i18n.Chinese},
			{"en-US", i18n.English},
		} {
			t.Run(theme.name+"-"+langCase.name, func(t *testing.T) {
				h, s := openLiveEditor(t, sample.String())
				w := h.w
				w.lang = langCase.lang
				if theme.dark {
					s.SetSystemAppearance(app.AppearanceDark)
				} else {
					s.SetSystemAppearance(app.AppearanceLight)
				}
				w.statsDebounce = func(int) time.Duration { return 0 }
				check := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := w.m.settings.update(func(st *moduleSettings) {
					st.FocusMode = true
					st.TypewriterMode = true
				}); err != nil {
					t.Fatal(err)
				}
				statsDone := make(chan struct{}, 8)
				w.statsJob.mu.Lock()
				w.statsJob.onDone = func() {
					select {
					case statsDone <- struct{}{}:
					default:
					}
				}
				w.statsJob.mu.Unlock()
				deadline := time.NewTimer(2 * time.Second)
				defer deadline.Stop()
				for {
					check(s.Frame())
					if w.stats.ready {
						break
					}
					select {
					case <-statsDone:
					case <-deadline.C:
						t.Fatalf("stats did not finish for %s-%s", theme.name, langCase.name)
					}
				}

				v := w.sourceView
				end := v.TextSnapshot().Len()
				v.SetSelection(end, end)
				w.focusSource = true
				check(s.Frame())
				check(s.Type("。"))
				h.acceptEdit()
				check(s.Frame())
				if err := s.Screenshot(filepath.Join(out, "studio-focus-typewriter-"+theme.name+"-"+langCase.name+".png")); err != nil {
					t.Fatal(err)
				}

				// Open stats details popover and expand ⓘ counting rules.
				check(s.ClickLabel(tr(w.lang, "status.statsTitle")))
				check(s.Frame())
				check(s.ClickLabel(tr(w.lang, "status.statsMethodTitle")))
				check(s.Frame())
				s.Advance(300 * time.Millisecond)
				check(s.Frame())
				if !w.statsOpen || !w.statsInfoOpen || !hasWrappedText(s.Texts(), tr(w.lang, "status.statsMethod")) {
					t.Fatalf("popover not visible before screenshot: open=%v info=%v texts=%v", w.statsOpen, w.statsInfoOpen, s.Texts())
				}
				if err := s.Screenshot(filepath.Join(out, "studio-stats-popover-"+theme.name+"-"+langCase.name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func hasWrappedText(texts []string, want string) bool {
	joined := strings.Join(texts, "")
	normalize := func(s string) string {
		return strings.Join(strings.Fields(s), "")
	}
	return strings.Contains(normalize(joined), normalize(want))
}
