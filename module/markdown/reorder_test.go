package main

import (
	"hash/maphash"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/vivaui/viva/markdown"
)

func TestMovableBlockBoundaries(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want []sourceUnit
	}{
		{"- item\n  > nested\n\n- next", []sourceUnit{{0, 3}}},
		{"1. item\n\n   > nested\n\n2. next", []sourceUnit{{0, 4}}},
		{"- item\n\n  > nested\n\n  > another\n\n> outside", []sourceUnit{{0, 4}, {6, 6}}},
		{"- item\n\n  > nested\n> outside", []sourceUnit{{0, 2}, {3, 3}}},
		{"10. item\n\n   > outside", []sourceUnit{{0, 0}, {2, 2}}},
		{"- item\n\n> - quoted\n> body", []sourceUnit{{0, 0}, {2, 3}}},
		{"> Q1\n\n> Q2", []sourceUnit{{0, 0}, {2, 2}}},
		{"> Q1\n>\n> Q2", []sourceUnit{{0, 2}}},
		{"> [!NOTE]\n> A\n\n> [!TIP]\n> B", []sourceUnit{{0, 1}, {3, 4}}},
		{"- item\n\n # Heading", []sourceUnit{{0, 0}, {2, 2}}},
		{"- a\n\n1. b", []sourceUnit{{0, 0}, {2, 2}}},
		{"- a\n  1. b\n\n  continuation\n- c", []sourceUnit{{0, 4}}},
		{"10. item\n\n  prose", []sourceUnit{{0, 0}, {2, 2}}},
	} {
		var doc markdown.Document
		doc.Parse(tc.src)
		index := liveEditor{seed: maphash.MakeSeed()}
		blocks := index.index(&doc, computeLineStarts(tc.src), 0)
		if got := groupedUnits(nil, blocks, rope.FromString(tc.src).Line); !slices.Equal(got, tc.want) {
			t.Errorf("%q: units %v, want %v", tc.src, got, tc.want)
		}
	}
}

func TestReorderLeavesOutdentedQuoteOutsideList(t *testing.T) {
	const list = "- item\n\n  > child"
	const outside = "> outside"
	s := moveSnapshot{text: rope.FromString(list + "\n" + outside), from: sourceUnit{0, 2}}
	p, reason := s.plan(sourceUnit{3, 3}, true)
	if p == nil || p.text != outside+"\n"+list {
		t.Fatalf("moving past an outdented quote: %q, %+v", reason, p)
	}
}

func TestReorderKeepsBoundariesAndPrefix(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		from, to      int
	}{
		{"## A\n   \n## B\n", "## B\n   \n## A\n", 0, 2},
		{"  A  \r\n \t\r\n  B", "  B\r\n \t\r\n  A  ", 0, 2},
		{"Para A\n\t\nPara B", "Para B\n\t\nPara A", 2, 0},
		{utf8BOM + "# A\n\n# B", utf8BOM + "# B\n\n# A", 0, 2},
		{utf8BOM + "# B\n\n# A", utf8BOM + "# A\n\n# B", 2, 0},
		{"> A\n\n# H\n\n> B", "> A\n\n> B\n\n# H", 2, 4},
		{"- a\n\n# H\n\n1. b", "- a\n\n1. b\n\n# H", 2, 4},
		{"- a\n\n # Heading", " # Heading\n\n- a", 0, 2},
		{"- a\n\n b", " b\n\n- a", 0, 2},
		{"- item\n\n> - quoted\n> body", "> - quoted\n> body\n\n- item", 0, 2},
	} {
		s := moveSnapshot{text: rope.FromString(tc.before), from: sourceUnit{tc.from, tc.from}}
		target := sourceUnit{tc.to, tc.to}
		if tc.to > tc.from {
			target.last = s.text.LineCount() - 1
		}
		p, reason := s.plan(target, tc.from < tc.to)
		if p == nil || p.text != tc.after {
			t.Errorf("moving %q: %q, %+v", tc.before, reason, p)
		}
	}
}

func TestSetextOutlineBoundaries(t *testing.T) {
	const source = "---\n\nFirst\nsecond\n---\n\nNext\n   ===\n\nNot a heading\n    ---"
	var doc markdown.Document
	doc.Parse(source)
	got := sourceHeadings(nil, &doc, computeLineStarts(source), 0)
	if len(got) != 2 || got[0].text != "First second" || got[0].level != 2 || got[1].text != "Next" || got[1].level != 1 {
		t.Fatalf("outline: %+v", got)
	}
}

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
