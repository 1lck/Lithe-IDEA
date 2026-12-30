package main

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/vivaui/viva/markdown"
)

func TestReorderSectionKeepsHiddenChildrenAndDuplicateTitles(t *testing.T) {
	const meta = "---\ntitle: 文档\n---\n"
	const first = "## 安装\n甲🙂\n#### Windows\n- 下载\n  - 校验\n\n~~~text\n## 只是代码\n~~~"
	const rest = "安装\n---\n乙\n## 排错\n丙"
	body := first + "\n\n" + rest
	var doc markdown.Document
	doc.Parse(body)
	headings := sourceHeadings(nil, &doc, computeLineStarts(body), 3)
	if len(headings) != 4 || headings[0].text != headings[2].text || headings[0].next != 2 || headings[1].level != 4 {
		t.Fatalf("outline: %+v", headings)
	}
	for _, to := range []int{0, 1} {
		for _, after := range []bool{false, true} {
			if _, ok := sectionDrop(headings, 0, to, after); ok {
				t.Fatal("accepted a drop on the source subtree")
			}
		}
	}
	if _, ok := sectionDrop(headings, 0, 2, false); ok {
		t.Fatal("accepted a no-op")
	}
	text := rope.FromString(meta + body)
	at := strings.Index(meta+body, "甲")
	s := moveSnapshot{text: text, from: sectionRange(headings, 0, text.LineCount()), anchor: at + len("甲🙂"), caret: at, selections: true}
	p, reason := s.plan(sectionRange(headings, 3, text.LineCount()), true)
	if p == nil || p.text != meta+rest+"\n\n"+first || p.anchor <= p.caret || p.text[p.caret:p.anchor] != "甲🙂" {
		t.Fatalf("section move failed: %s, %+v", reason, p)
	}
}

func TestReorderPreservesSourceAndSeparators(t *testing.T) {
	for _, block := range []string{"正文🙂", "- a\n  - b\n\n    continued\n- c", "> quote\n>\n> body", "|a|b|\n|---|---|\n|c|d|", "~~~go\n# literal\n\n~~~"} {
		for _, nl := range []string{"\n", "\r\n"} {
			b := strings.ReplaceAll(block, "\n", nl)
			gap := strings.Repeat(nl, 3)
			for _, suffix := range []string{"", nl} {
				text := rope.FromString(b + gap + "end" + suffix)
				last := strings.Count(b, "\n")
				s := moveSnapshot{text: text, from: sourceUnit{0, last}}
				p, reason := s.plan(sourceUnit{last + 3, last + 3}, true)
				if p == nil || p.text != "end"+gap+b+suffix {
					t.Fatalf("moving %q down: %s, %+v", b, reason, p)
				}
				s.text = rope.FromString(p.text)
				s.from = sourceUnit{3, 3 + last}
				back, reason := s.plan(sourceUnit{0, 0}, false)
				if back == nil || back.text != text.String() {
					t.Fatalf("moving %q back: %s, %+v", b, reason, back)
				}
			}
		}
	}
}

func TestReorderRejectsFenceAbsorbingNextBlock(t *testing.T) {
	s := moveSnapshot{text: rope.FromString("intro\n\n~~~\ncode"), from: sourceUnit{2, 3}}
	if plan, _ := s.plan(sourceUnit{0, 0}, false); plan != nil {
		t.Fatal("moved an unclosed fence over prose")
	}
}
