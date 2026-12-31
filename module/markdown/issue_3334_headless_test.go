//go:build vivahead

package main

import (
	"context"
	"encoding/base64"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/headless"
)

func openHeadlessWindow(t testing.TB, w *previewWindow, width, height int) *headless.Session {
	t.Helper()
	cfg := w.config()
	cfg.Width, cfg.Height = width, height
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func TestIssue3334TableEscapedPipeEditAndUndo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "# 表\r\n\r\n| Key | Value |\r\n| --- | --- |\r\n| a \\| b | ok |"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		if !v.DocBlockRendered(2) {
			t.Fatal("table with escaped pipe was not rendered in place")
		}
		if got, ok := v.RenderedDocBlockText(2); !ok || !strings.Contains(got, "a | b") {
			t.Fatalf("rendered table text = %q, want unescaped pipe display", got)
		}
		// Move caret into cell `ok` and type bare `|`: it must escape to `\|`
		// so the column count stays intact, and a single undo restores it.
		at := strings.Index(src, "ok") + 2
		v.SetSelection(at, at)
		check(s.Frame())
		check(s.Type("|"))
		h.acceptEdit()
		check(s.Frame())
		wantAfter := strings.Replace(src, "| ok |", `| ok\| |`, 1)
		if h.w.draftText() != wantAfter || !v.DocBlockRendered(2) {
			t.Fatalf("after typing pipe: rendered=%v text=%q want %q", v.DocBlockRendered(2), h.w.draftText(), wantAfter)
		}
		if !v.Undo() {
			t.Fatal("undo returned false")
		}
		h.acceptEdit()
		check(s.Frame())
		if h.w.draftText() != src {
			t.Fatalf("after single undo: %q, want %q", h.w.draftText(), src)
		}
	})
}

func TestIssue3334TableCodePipeEditAndUndo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "| Key | Value |\n| --- | --- |\n| `ab` | keep |"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		at := strings.Index(src, "ab") + 1
		v.SetSelection(at, at)
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := s.Type("|"); err != nil {
			t.Fatal(err)
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if got := h.w.draftText(); got != strings.Replace(src, "ab", `a\|b`, 1) {
			t.Fatalf("pipe inside table code: %q", got)
		}
		v.SetSelection(2, 2)
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if got, ok := v.RenderedDocBlockText(0); !ok || !strings.Contains(got, "a|b keep") {
			t.Fatalf("rendered table lost code or adjacent cell: %q", got)
		}
		if !v.Undo() {
			t.Fatal("undo returned false")
		}
		h.acceptEdit()
		if got := h.w.draftText(); got != src {
			t.Fatalf("after single undo: %q", got)
		}
	})
}

func TestIssue3334DuplicateTasksIndentCRLFAndSingleUndo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "- [ ] 检查图片\r\n  - [ ] 检查图片\r\n\t- [ ] 检查图片 与 **粗体**\r\n> - [ ] 检查图片"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		// Toggle only the second duplicate task (indented by 2 spaces).
		if !h.w.toggleTaskOnLine(1) {
			t.Fatal("toggle line 1 failed")
		}
		h.acceptEdit()
		check(s.Frame())
		want := "- [ ] 检查图片\r\n  - [x] 检查图片\r\n\t- [ ] 检查图片 与 **粗体**\r\n> - [ ] 检查图片"
		if h.w.draftText() != want {
			t.Fatalf("line 1 toggle = %q, want %q", h.w.draftText(), want)
		}
		// Toggle the tab-indented task with extra inline formatting.
		if !h.w.toggleTaskOnLine(2) {
			t.Fatal("toggle line 2 failed")
		}
		h.acceptEdit()
		check(s.Frame())
		want2 := "- [ ] 检查图片\r\n  - [x] 检查图片\r\n\t- [x] 检查图片 与 **粗体**\r\n> - [ ] 检查图片"
		if h.w.draftText() != want2 {
			t.Fatalf("line 2 toggle = %q, want %q", h.w.draftText(), want2)
		}
		// Toggle quoted task preserving `> ` prefix.
		if !h.w.toggleTaskOnLine(3) {
			t.Fatal("toggle line 3 failed")
		}
		h.acceptEdit()
		check(s.Frame())
		want3 := "- [ ] 检查图片\r\n  - [x] 检查图片\r\n\t- [x] 检查图片 与 **粗体**\r\n> - [x] 检查图片"
		if h.w.draftText() != want3 {
			t.Fatalf("line 3 toggle = %q, want %q", h.w.draftText(), want3)
		}
		// Single undo restores line 3 cleanly.
		if !v.Undo() {
			t.Fatal("undo returned false")
		}
		h.acceptEdit()
		check(s.Frame())
		if h.w.draftText() != want2 {
			t.Fatalf("single undo = %q, want %q", h.w.draftText(), want2)
		}
	})
}

func TestIssue3334ReadOnlyBlocksAllMutations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "# 只读文档\n\n- [ ] 待办任务\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n```go\nvar x = 1\n```"
		h := newTestHost(t)
		w := h.w
		w.lang = i18n.Chinese
		w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "ro.md", Version: 1, Text: src, ReadOnly: true})
		s := openHeadlessWindow(t, w, 1000, 720)
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Frame())
		if !w.isReadOnly() {
			t.Fatal("expected read-only window state")
		}
		// Task toggle must fail and leave source untouched.
		if w.toggleTaskOnLine(2) {
			t.Fatal("toggleTaskOnLine succeeded on read-only document")
		}
		// Table Tab at last cell must NOT append a row on read-only document.
		v := w.sourceView
		at := strings.Index(src, "| 2 |") + 2
		v.SetSelection(at, at)
		check(s.Frame())
		check(s.Keys("tab"))
		check(s.Keys("enter"))
		check(s.Type("ignored"))
		check(s.Frame())
		if w.draftText() != src {
			t.Fatalf("read-only document mutated: %q", w.draftText())
		}
		if len(w.edits) != 0 {
			t.Fatalf("read-only document queued %d host edits", len(w.edits))
		}
	})
}

func TestIssue3334DisplayMathInlineEditAndFenceIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "价格 \\$5 与 $a_1 + b_2$\n\n$$\n\\frac{a}{b}\n$$\n\n$$\n\\frac{1}{\n$$\n\n```markdown\n![not-img](./a.png)\n| x | y |\n$E=mc^2$\n- [ ] not-task\n```"
		h, s := openLiveEditor(t, src)
		w := h.w
		v := w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		// Enter display math block: reveals LaTeX source in place without leaving DocBlock.
		mathAt := strings.Index(src, `\frac{a}{b}`) + 2
		v.SetSelection(mathAt, mathAt)
		check(s.Frame())
		if got, ok := v.RenderedDocBlockText(2); !ok || !strings.Contains(got, `\frac{a}{b}`) {
			t.Fatalf("active display math block = %q ok=%v", got, ok)
		}
		// Leave display math block: returns to rendered projection.
		v.SetSelection(0, 0)
		check(s.Frame())
		if !v.DocBlockRendered(2) {
			t.Fatal("display math block should remain rendered after leaving")
		}
		// Invalid display math keeps raw source safely.
		if got, ok := v.RenderedDocBlockText(6); !ok || !strings.Contains(got, `\frac{1}{`) {
			t.Fatalf("invalid display math did not preserve source: %q ok=%v", got, ok)
		}
		// Code fence preserves literal Markdown examples without rendering them as tasks/tables/math/images.
		fenceLine := strings.Count(src[:strings.Index(src, "```markdown")], "\n")
		if got, ok := v.RenderedDocBlockText(fenceLine); !ok || !strings.Contains(got, "![not-img](./a.png)") || !strings.Contains(got, "- [ ] not-task") {
			t.Fatalf("code fence altered literal examples: %q ok=%v", got, ok)
		}
	})
}

func TestIssue3334RichBlocksVisualAndRemoteGate(t *testing.T) {
	pngBytes := makeTestPNG(t, 96, 64, color.RGBA{0x2b, 0x6c, 0xb0, 0xff})
	var remoteHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	src := strings.Join([]string{
		"# 图文教程实时编辑 / Rich Live Blocks",
		"",
		"本地图片 ![本地示意图](./local.png) 与损坏图片 ![损坏图](./broken.png) 以及远程图 ![远程图](" + srv.URL + "/remote.png)。",
		"",
		"| 表达式 | 说明 |",
		"| --- | --- |",
		`| a \| b | 行内公式 $a_1 + b_2$ 与 **加粗** |`,
		"",
		"$$",
		`\frac{a^2 + b^2}{\sqrt{c}}`,
		"$$",
		"",
		"```go",
		"package main",
		"// Compute square",
		"func square(n int) int { return n * n }",
		"```",
		"",
		"- [ ] 检查图片与公式",
		"  - [x] 检查转义竖线与代码高亮",
		"- [ ] 检查图片与公式",
	}, "\n")

	h := newTestHost(t)
	w := h.w
	w.rootID = "root1"
	w.path = "docs/guide.md"
	// Start with remote images disabled to verify zero remote hits in live mode.
	if err := w.m.settings.update(func(s *moduleSettings) { s.DisableRemoteImages = true }); err != nil {
		t.Fatal(err)
	}
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "docs/guide.md", Version: 1, Text: src})
	s := openHeadlessWindow(t, w, 1280, 920)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Frame())

	// Reply to the 2 local workspace image reads: local.png valid, broken.png corrupted bytes.
	for range 2 {
		id, params := h.request("workspace/readFile")
		res, _ := params["resource"].(object)
		p, _ := res["path"].(string)
		if strings.HasSuffix(p, "local.png") {
			h.reply(id, object{"base64": base64.StdEncoding.EncodeToString(pngBytes), "isTruncated": false})
		} else {
			h.reply(id, object{"base64": base64.StdEncoding.EncodeToString([]byte("not-a-valid-png")), "isTruncated": false})
		}
	}
	// Images and formulas share the UI queue and may finish in either order.
	drainMedia := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		for w.loadingImages > 0 || w.technical.running > 0 {
			select {
			case fn := <-h.posted:
				fn()
				check(s.Frame())
			case <-ctx.Done():
				t.Fatalf("media timeout: images=%d formulas=%d", w.loadingImages, w.technical.running)
			}
		}
	}
	drainMedia()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if !w.codeHL.waitIdle(ctx) {
		t.Fatal("code highlighting timed out")
	}
	check(s.Frame())
	check(s.Frame())

	if remoteHits.Load() != 0 {
		t.Fatalf("remote image fetched while disabled: hits=%d", remoteHits.Load())
	}
	if bmp := w.images["docs/local.png"]; bmp == nil || bmp.Width <= 0 {
		t.Fatalf("local image did not decode: %+v", bmp)
	}
	if w.imageStates["docs/broken.png"] != imgStateFailed {
		t.Fatalf("broken image state = %v, want failed", w.imageStates["docs/broken.png"])
	}
	if runs := w.highlightLiveCodeLine("go", "func square(n int) int { return n * n }", nil); len(runs) == 0 {
		t.Fatal("live Go code block missing syntax highlighting runs")
	} else {
		hasKw := false
		for _, r := range runs {
			if r.Class == components.CodeKeyword {
				hasKw = true
			}
		}
		if !hasKw {
			t.Fatalf("expected keyword highlight run, got %+v", runs)
		}
	}

	if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
		for _, cfg := range []struct {
			name string
			lang i18n.Language
			app  app.Appearance
		}{
			{"issue3334-light-zh.png", i18n.Chinese, app.AppearanceLight},
			{"issue3334-dark-zh.png", i18n.Chinese, app.AppearanceDark},
			{"issue3334-light-en.png", i18n.English, app.AppearanceLight},
			{"issue3334-dark-en.png", i18n.English, app.AppearanceDark},
		} {
			w.lang = cfg.lang
			s.SetSystemAppearance(cfg.app)
			check(s.Frame())
			check(s.Frame())
			drainMedia()
			check(s.Frame())
			check(s.Screenshot(filepath.Join(dir, cfg.name)))
		}
	}
}
