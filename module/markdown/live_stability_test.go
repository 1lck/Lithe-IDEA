//go:build vivahead

package main

import (
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"unicode/utf8"

	"github.com/vivaui/viva/headless"
)

// settleLive confirms every edit, refuses the images the text asks for, and
// paints until the page is at rest.
func settleLive(t *testing.T, h *testHost, s *headless.Session) {
	t.Helper()
	for len(h.w.edits) > 0 {
		frame := h.read()
		if frame["method"] != "lithe/host/editor/applyEdits" {
			h.send(object{"id": frame["id"], "error": object{"code": -32000, "message": "not available"}})
			continue
		}
		pending := len(h.w.edits)
		h.reply(frame["id"], object{"documentID": "doc", "version": h.w.version + 1, "applied": true})
		for len(h.w.edits) == pending {
			h.dispatch()
		}
	}
	for range 2 {
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
	}
}

// Syntax that is still being typed must neither drop its block back to source
// nor restyle it before the marker is complete, and the line stays in place.
func TestTypingKeepsTheBlockInPlace(t *testing.T) {
	const table = "| a | b |\n| --- | --- |\n| "
	for _, c := range []struct{ before, text, after string }{
		{"前文\n\n", "看 [文档](https://a.b/c) 好", ""},
		{"前文\n\n", "[x](./a b.md) ![图](./a.png) 后", ""},
		{"前文\n\n", "**粗体** *斜* __粗__ ~~删~~ ==亮== `code` 后", ""},
		{"前文\n\n", "*斜体* 后", ""},
		{"前文\n\n", "#标签 x", ""},
		{"前文\n\n", "1.5 倍", ""},
		{"前文\n\n", "- [ ] 做", ""},
		{"前文\n\n", "1) 项", ""},
		{"前文\n\n", "> 引 **粗**", ""},
		{"前文\n\n", "<u>下划</u> <kbd>A</kbd> x", ""},
		{"前文\n\n", "泛型 List<String> 与 a < b", ""},
		{"", "正文", ""},
		{"> ", "[文](https://a.b) x", ""},
		{"> 一\n>\n> ", "二", ""},
		{"- 一\n- ", "[文](https://a.b) **粗** x", ""},
		{"## ", "标题 [文](https://a.b) x", ""},
		{"| a |\n| --- |\n| 1 |\n\n", "表格后", ""},
		{table, "[文](https://a.b) **粗** <b>", " |  |"},
	} {
		t.Run(c.before+c.text, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, s := openLiveEditor(t, c.before+c.after)
				v := h.w.sourceView
				v.SetSelection(len(c.before), len(c.before))
				settleLive(t, h, s)
				was, ok := v.CaretRect()
				if !ok {
					t.Fatal("no caret")
				}
				for i, r := range c.text {
					if err := s.Type(string(r)); err != nil {
						t.Fatal(err)
					}
					settleLive(t, h, s)
					checkLiveIndex(t, h.w)
					typed := c.text[:i+utf8.RuneLen(r)]
					line, _ := v.Caret()
					if b := h.w.flowBlock(line); b != nil {
						line = b.first
					}
					if !v.DocBlockRendered(line) {
						t.Errorf("%q shows its source", typed)
					}
					now, ok := v.CaretRect()
					if !ok {
						t.Fatalf("%q has no caret", typed)
					}
					if d := now.Y - was.Y; d > 1 || d < -1 || now.Height != was.Height {
						t.Errorf("%q moved the caret from %v to %v", typed, was, now)
					}
					was = now
				}
			})
		})
	}
}

// Backspace takes a document apart to the last character without a marker
// ever turning up as source.
func TestBackspaceThroughADocument(t *testing.T) {
	const src = "# 标题\n\n这是**粗体**与[链接](https://a.b/c)，`code` 结束。\n\n> 引用 *斜体*\n\n- 列表 `代码`\n  - 子项\n- [ ] 任务\n\n1. 有序\n\n```go\nvar x\n```\n\n| 甲 | 乙 |\n| --- | --- |\n| 内 |  |\n\n结尾"
	synctest.Test(t, func(t *testing.T) {
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		v.SetSelection(len(src), len(src))
		settleLive(t, h, s)
		for range 200 {
			text := v.TextSnapshot().String()
			if text == "" {
				return
			}
			if err := s.Keys("backspace"); err != nil {
				t.Fatal(err)
			}
			settleLive(t, h, s)
			line, _ := v.Caret()
			if b := h.w.flowBlock(line); b != nil && !v.DocBlockRendered(b.first) {
				t.Fatalf("source shows in %q", v.TextSnapshot().String())
			}
		}
		t.Fatalf("still there: %q", v.TextSnapshot().String())
	})
}

func TestEmptyCellCaret(t *testing.T) {
	const src = "| a | b |\n| --- | --- |\n|  |  |"
	synctest.Test(t, func(t *testing.T) {
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		x := func(at int) float32 {
			t.Helper()
			v.SetSelection(at, at)
			settleLive(t, h, s)
			r, ok := v.CaretRect()
			if !ok {
				t.Fatalf("no caret at %d", at)
			}
			return r.X
		}
		row := strings.LastIndex(src, "\n") + 1
		first, second := x(row+2), x(row+5)
		if head := x(2); first-head > 2 || head-first > 2 {
			t.Errorf("the caret of the first cell is at %v, its column at %v", first, head)
		}
		if head := x(6); second-head > 2 || head-second > 2 {
			t.Errorf("the caret of the second cell is at %v, its column at %v", second, head)
		}
		// Composing text stays in the cell as well.
		x(row + 2)
		if err := s.Compose("ni hao"); err != nil {
			t.Fatal(err)
		}
		settleLive(t, h, s)
		if r, _ := v.CaretRect(); r.X != first {
			t.Errorf("composing moved the caret from %v to %v", first, r.X)
		}
	})
}

func TestTabIndentsSelectedItems(t *testing.T) {
	for _, c := range []struct{ name, src, from, to, key, want string }{
		{"in", "- a\n- b\n- c\n  - d\n- e", "b", "c", "tab", "- a\n  - b\n  - c\n    - d\n- e"},
		{"out", "- a\n  - b\n  - c\n- d", "b", "c", "shift+tab", "- a\n- b\n- c\n- d"},
		{"numbers", "1. a\n2. b\n3. c\n4. d", "b", "c", "tab", "1. a\n   1. b\n   2. c\n2. d"},
		{"nothing above", "- a\n- b", "a", "b", "tab", "- a\n- b"},
		{"paragraphs", "a\n\nb", "a", "b", "tab", "a\n\nb"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, s := openLiveEditor(t, c.src)
				v := h.w.sourceView
				v.SetSelection(strings.Index(c.src, c.from), strings.Index(c.src, c.to)+1)
				if err := s.Keys(c.key); err != nil {
					t.Fatal(err)
				}
				settleLive(t, h, s)
				text := v.TextSnapshot().String()
				if text != c.want {
					t.Errorf("got %q\nwant %q", text, c.want)
				}
				if a, b := v.SelectionOffsets(); text[a:a+1] != c.from || text[b-1:b] != c.to {
					t.Errorf("selected %q", text[a:b])
				}
			})
		})
	}
}

func TestBoldAroundCode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, s := openLiveEditor(t, "a `b` c")
		v := h.w.sourceView
		v.SetSelection(3, 4)
		mod := "ctrl+"
		if runtime.GOOS == "darwin" {
			mod = "cmd+"
		}
		if err := s.Keys(mod + "b"); err != nil {
			t.Fatal(err)
		}
		settleLive(t, h, s)
		if got := v.TextSnapshot().String(); got != "a **`b`** c" {
			t.Errorf("got %q", got)
		}
	})
}

// A press on the first letter of a task places the caret. Only the box ticks.
func TestTaskTextIsNotItsBox(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "- [ ] task\n  - [ ] inner"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		for _, word := range []string{"task", "inner"} {
			at := strings.Index(src, word)
			v.SetSelection(at, at)
			settleLive(t, h, s)
			r, _ := v.CaretRect()
			y := r.Y + r.Height/2
			if err := s.Click(r.X+1, y); err != nil {
				t.Fatal(err)
			}
			settleLive(t, h, s)
			if got := v.TextSnapshot().String(); got != src {
				t.Fatalf("a press on %q made %q", word, got)
			}
			if err := s.Click(r.X-flowMarkerGap, y); err != nil {
				t.Fatal(err)
			}
			settleLive(t, h, s)
			if got := v.TextSnapshot().String(); !strings.Contains(got, "[x] "+word) {
				t.Fatalf("the box of %q did not tick: %q", word, got)
			}
			if err := s.Click(r.X-flowMarkerGap, y); err != nil {
				t.Fatal(err)
			}
			settleLive(t, h, s)
		}
	})
}
