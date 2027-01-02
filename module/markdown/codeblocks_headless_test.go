//go:build vivahead

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func openCodeSplit(t *testing.T, text string) (*previewWindow, *headless.Session) {
	t.Helper()
	store := &settingsStore{data: moduleSettings{DefaultViewMode: string(modeSplit)}}
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.Chinese}
	w.initHandlers()
	t.Cleanup(w.close)
	w.applySnapshot(&documentSnapshot{Path: "notes.md", Version: 1, Text: text})
	s := openHeadlessWindow(t, w, 1100, 680)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	return w, s
}

func captureCodeBlock(t *testing.T, s *headless.Session, name string) {
	t.Helper()
	if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
		if err := s.Screenshot(filepath.Join(dir, "issue-3331-"+name+".png")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCodeBlockSplitToolbar(t *testing.T) {
	const first = "~~~go\nfunc greet(name string) {\n\tfmt.Println(\"你好，\", name)\n}\n~~~\n\n"
	body := "\n\tgreet(\"中文🙂\")\n\tfmt.Println(`\n> ~~~\n![[图片.png]]\n`)\n" +
		"\tfmt.Println(\"" + strings.Repeat("很长的代码", 1200) + "末尾\")"
	w, s := openCodeSplit(t, "# 代码示例\n\n"+first+"~~~go title=demo\n"+body+"\n~~~\n\n~~~\n~~~")
	if len(w.view.Codes()) != 3 {
		t.Fatalf("got %d code blocks", len(w.view.Codes()))
	}
	// Target a specific block even when the adjacent one has the same language and controls.
	button := func(index int, action string) gfx.Hit {
		t.Helper()
		bounds := w.view.Codes()[index].Bounds
		top := w.area.Y + previewPadding + bounds.Y - w.scroll
		for _, hit := range s.Snapshot().Hits {
			if !hit.Offscreen && hit.Label == tr(w.lang, action) && hit.Bounds.Y >= top && hit.Bounds.Y < top+bounds.Height {
				return hit
			}
		}
		t.Fatalf("block %d missing %s", index, action)
		return gfx.Hit{}
	}
	click := func(action string) {
		t.Helper()
		r := button(1, action).Bounds
		if err := s.Click(r.X+r.Width/2, r.Y+r.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	neighbor := w.view.Codes()[0].Bounds
	click("code.showNumbers")
	click("code.copy")
	if got := s.Driver().Clipboard(); got != body {
		t.Fatalf("wrapped copy has %d bytes, want original %d", len(got), len(body))
	}
	click("code.fold")
	button(1, "code.expand")
	if !button(2, "code.copy").Disabled || !s.HasText(tr(w.lang, "code.plain")) {
		t.Fatal("empty fence missing its plain text label or disabled copy button")
	}
	labels := 0
	for _, text := range s.Snapshot().Texts {
		if text.Bounds.X >= w.area.X && text.Value == "go" {
			labels++
		}
	}
	if w.view.Codes()[1].Bounds.Height != codeHeaderHeight || labels != 2 {
		t.Fatal("folded code must keep both language labels and only its header")
	}
	captureCodeBlock(t, s, "folded")
	s.Driver().SetClipboard("")
	click("code.copy")
	if s.Driver().Clipboard() != body {
		t.Fatal("folded copy lost code or copied its neighbor")
	}
	click("code.expand")
	click("code.unwrap")
	button(1, "code.hideNumbers")
	button(0, "code.showNumbers")
	codes := w.view.Codes()
	if codes[0].Bounds != neighbor || codes[1].ContentWidth <= codes[1].Body.Width {
		t.Fatal("disabling wrap must expose horizontal scrolling only on the selected block")
	}
}

func TestCodeBlockFullscreenControls(t *testing.T) {
	var body strings.Builder
	body.WriteString("# 导出任务\n任务队列  " + strings.Repeat("检查文档 → 渲染预览 → 保存截图 → ", 12) + "收尾\n")
	for i := range 64 {
		fmt.Fprintf(&body, "[完成]  docs/chapter-%02d.md  →  preview/chapter-%02d.png\n", i, i)
	}
	w, s := openCodeSplit(t, "# 批量导出\n\n本次导出的完整日志如下。\n\n~~~text\n"+body.String()+"结束\n~~~")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Scroll(gfx.ScrollEvent{X: w.area.X + 80, Y: w.area.Y + 230, DeltaY: 180, Precise: true}))
	check(s.Frame())
	saved := w.scroll
	tools := w.toolsButtonRect
	if tools.Width <= 0 || saved < previewPadding+w.view.Codes()[0].Bounds.Y {
		t.Fatal("expected the block header to stick next to the floating tools button")
	}
	for _, hit := range s.Snapshot().Hits {
		if hit.Label == tr(w.lang, "code.fullscreen") && hit.Bounds.Right() > tools.X && hit.Bounds.Y < tools.Bottom() && hit.Bounds.Bottom() > tools.Y {
			t.Fatal("floating tools button overlaps fullscreen")
		}
	}
	captureCodeBlock(t, s, "sticky")
	check(s.ClickLabel(tr(w.lang, "code.fullscreen")))
	check(s.Frame())
	if !s.HasText("尾") || slices.Contains(s.Texts(), "1") {
		t.Fatal("reader should open with lines wrapped and numbers hidden")
	}
	check(s.Expect("focus", tr(w.lang, "code.fullscreen")))
	check(s.Keys("tab"))
	check(s.Expect("focus", tr(w.lang, "code.copy")))
	check(s.Keys("shift+tab"))
	check(s.Expect("focus", tr(w.lang, "code.fullscreen")))
	check(s.Keys("shift+tab"))
	check(s.Expect("focus", tr(w.lang, "code.exitFullscreen")))
	check(s.Keys("shift+tab"))
	check(s.Expect("focus", tr(w.lang, "code.unwrap")))
	check(s.Keys("shift+tab"))
	check(s.Expect("focus", tr(w.lang, "code.showNumbers")))
	check(s.Keys("enter"))
	check(s.Frame())
	if !slices.Contains(s.Texts(), "1") || !slices.Contains(s.Texts(), "2") {
		t.Fatal("reader did not paint block-local numbers")
	}
	captureCodeBlock(t, s, "fullscreen")
	check(s.ClickLabel(tr(w.lang, "code.unwrap")))
	check(s.Frame())
	if s.HasText("尾") {
		t.Fatal("long line still wraps")
	}
	check(s.Scroll(gfx.ScrollEvent{X: 300, Y: 200, DeltaX: 10000, Precise: true}))
	check(s.Frame())
	if !s.HasText("尾") {
		t.Fatal("cannot scroll to the end of the long line")
	}
	check(s.Scroll(gfx.ScrollEvent{X: 300, Y: 200, DeltaX: -10000, DeltaY: 10000, Precise: true}))
	check(s.Frame())
	if !s.HasText("结束") {
		t.Fatal("cannot scroll to the end of the reader")
	}
	check(s.Expect("focus", tr(w.lang, "code.wrap")))
	check(s.Keys("escape"))
	check(s.Frame())
	if saved == 0 || w.code.fullscreen.open || w.scroll != saved || !w.sourceView.Owns(s.Snapshot().Focused) {
		t.Fatalf("Escape failed to restore editor focus and scroll: got %v, want %v", w.scroll, saved)
	}
}

func checkLiveCodeCopy(t *testing.T, h *testHost, s *headless.Session, want string) {
	t.Helper()
	if err := s.ClickLabel(tr(h.w.lang, "code.copy")); err != nil {
		t.Fatal(err)
	}
	if got := s.Driver().Clipboard(); got != want {
		t.Fatalf("live code copy = %q, want %q", got, want)
	}
	id, _ := h.request("window/showInformation")
	h.reply(id, object{})
}

func TestCodeBlockLiveCopyAfterParagraphInsertion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lines := strings.Repeat("读取文档\n检查链接\n渲染预览\n保存文件\n", 9)
		src := "正文\n\n~~~text\n前一段\n~~~\n\n  ~~~text\n\n  中文🙂\n" + lines + "    缩进\n 一格\n\t制表\n  ~~~"
		h, s := openLiveEditor(t, src)
		w := h.w
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		const prefix = "新增段落🙂\n\n"
		check(s.Type(prefix))
		h.acceptEdit()
		at := len(prefix) + strings.Index(src, "缩进")
		if w.draftText() != prefix+src || !w.sourceView.SetSelection(at, at) {
			t.Fatal("could not place caret in shifted code block")
		}
		check(s.Frame())
		// The bar hangs from the bottom of a tall block whose top is off screen.
		check(s.Scroll(gfx.ScrollEvent{X: 320, Y: 220, DeltaY: 2000, Precise: true}))
		check(s.Frame())
		captureCodeBlock(t, s, "live")
		checkLiveCodeCopy(t, h, s, "\n中文🙂\n"+lines+"  缩进\n一格\n\t制表")
		_, saved := w.sourceView.ScrollOffset()
		check(s.ClickLabel(tr(w.lang, "code.fullscreen")))
		check(s.Frame())
		if !s.HasText("中文") || w.code.fullscreen.key.start != len(prefix)+strings.Index(src, "  ~~~text") {
			t.Fatal("reader did not open at the beginning of the selected block")
		}
		check(s.Expect("focus", tr(w.lang, "code.fullscreen")))
		check(s.Keys("escape"))
		check(s.Frame())
		if !w.sourceView.Owns(s.Snapshot().Focused) {
			t.Fatal("Escape did not return focus to the live editor")
		}
		_, scroll := w.sourceView.ScrollOffset()
		if _, caret := w.sourceView.SelectionOffsets(); caret != at || saved == 0 || scroll != saved || w.code.fullscreen.open {
			t.Fatalf("live editor returned to caret %d and scroll %v, want %d and %v", caret, scroll, at, saved)
		}
	})
}

func TestCodeBlockLiveHoverUnclosedFence(t *testing.T) {
	checkLiveFenceActions(t, "~~~text\n第一行\n最后一行", "第一行\n最后一行")
}

func TestCodeBlockLiveQuotedBody(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
	}{
		{"quoted", "> ~~~diff\n> > added\n> ~~~", "> added"},
		{"literal fence", "> ~~~md\n> > ~~~\n> 后续正文\n> ~~~", "> ~~~\n后续正文"},
		{"nested", "> >   ```diff\r\n>>\r\n>>   > 中文  \r\n> >     >>\r\n>> ````", "\n> 中文  \n  >>"},
		{"quoted unclosed", "> ~~~\n> >", ">"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkLiveFenceActions(t, tc.source, tc.want)
		})
	}
}

func checkLiveFenceActions(t *testing.T, source, want string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		h, s := openLiveEditor(t, "正文\n\n"+source)
		r, ok := h.w.sourceView.DocBlockBounds(2)
		if !ok {
			t.Fatal("fence was not rendered")
		}
		if err := s.Move(r.X+r.Width/2, r.Y+r.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		checkLiveCodeCopy(t, h, s, want)
		checkCodeFullscreenText(t, h.w, s, want)
	})
}

func TestCodeBlockSplitQuotedBody(t *testing.T) {
	w, s := openCodeSplit(t, "> ~~~diff\n> > added\n> ~~~")
	if err := s.ClickLabel(tr(w.lang, "code.copy")); err != nil {
		t.Fatal(err)
	}
	if got := s.Driver().Clipboard(); got != "> added" {
		t.Fatalf("split code copy = %q, want %q", got, "> added")
	}
	checkCodeFullscreenText(t, w, s, "> added")
}

func checkCodeFullscreenText(t *testing.T, w *previewWindow, s *headless.Session, want string) {
	t.Helper()
	if err := s.ClickLabel(tr(w.lang, "code.fullscreen")); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	view := w.code.fullscreen.view
	if view == nil {
		t.Fatal("fullscreen reader did not open")
	}
	if got := view.TextSnapshot().String(); got != want {
		t.Fatalf("fullscreen reader text = %q, want %q", got, want)
	}
}
