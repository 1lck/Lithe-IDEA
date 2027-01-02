package main

import (
	"hash/maphash"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/vivaui/viva/markdown"
)

const (
	tocScheme   = "lithe-toc:"
	maxTOCLines = 200
)

type tocEntry struct {
	line, level int
	text        string
}

func isTOCMarker(text string) bool {
	return strings.EqualFold(strings.TrimSpace(text), "[toc]")
}

// headingLabel is a heading's text without its markers.
func headingLabel(line string) string {
	text := strings.TrimLeft(strings.TrimSuffix(line, "\r"), " \t")
	text = strings.TrimLeft(strings.TrimLeft(text, "#"), " \t")
	return text[:trimATXClosingHashes(text, 0, len(text))]
}

// tocEntries lists the document's headings. Formatting is dropped the way
// Typora does: the table of contents is plain text.
func (l *liveEditor) tocEntries(src rope.Rope) []tocEntry {
	var out []tocEntry
	for i := range l.blocks {
		b := &l.blocks[i]
		if b.kind != markdown.Heading || b.quote > 0 || src.LineEnd(b.first)-src.LineStart(b.first) > 1024 {
			continue
		}
		label := strings.NewReplacer("**", "", "__", "", "`", "", "~~", "", "==", "").Replace(headingLabel(src.Line(b.first)))
		if label == "" {
			continue
		}
		out = append(out, tocEntry{line: b.first, level: b.level, text: label})
		if len(out) >= maxTOCLines {
			break
		}
	}
	return out
}

// tocHash changes whenever the table of contents would read differently.
func (l *liveEditor) tocHash(src rope.Rope) uint64 {
	var h maphash.Hash
	h.SetSeed(l.seed)
	for _, e := range l.tocEntries(src) {
		h.WriteByte(byte(e.level))
		h.WriteString(strconv.Itoa(e.line))
		h.WriteString(e.text)
		h.WriteByte(0)
	}
	return h.Sum64() | 1
}

// tocProjection shows the headings in place of a [toc] line. The caret brings
// the line itself back.
type tocProjection struct {
	source  string
	entries []tocEntry
	editing bool
	visible int
}

func newTOCProjection(doc *markdown.Document, source string, entries []tocEntry) *tocProjection {
	p := &tocProjection{source: source, entries: entries, editing: true}
	p.SetCaret(doc, -1)
	return p
}

func (p *tocProjection) SetCaret(doc *markdown.Document, caret int) bool {
	editing := caret >= 0 || len(p.entries) == 0
	if editing == p.editing && p.visible > 0 {
		return false
	}
	p.editing = editing
	doc.Reset()
	if editing {
		p.visible = len(p.source)
		doc.AppendParagraph(0, 0, []markdown.Span{{Text: p.source, Style: syntaxStyle}})
		return true
	}
	var spans []markdown.Span
	p.visible = 0
	add := func(sp markdown.Span) {
		spans = append(spans, sp)
		p.visible += len(sp.Text)
	}
	for i, e := range p.entries {
		if i > 0 {
			add(markdown.Span{Text: markdown.Newline})
		}
		if e.level > 1 {
			add(markdown.Span{Text: strings.Repeat("\u2003", 2*(e.level-1))})
		}
		sp := markdown.Span{Text: e.text, Link: tocScheme + strconv.Itoa(e.line)}
		if e.level == 1 {
			sp.Style = markdown.Bold
		}
		add(sp)
	}
	doc.AppendParagraph(0, 0, spans)
	return true
}

func (p *tocProjection) VisibleOffset(source int) int {
	if p.editing {
		return min(max(source, 0), len(p.source))
	}
	if source <= 0 {
		return 0
	}
	return p.visible
}

func (p *tocProjection) SourceOffset(visible int, _ bool) int {
	if p.editing {
		return min(max(visible, 0), len(p.source))
	}
	return len(p.source)
}

func (w *previewWindow) followTOC(dest string) bool {
	rest, ok := strings.CutPrefix(dest, tocScheme)
	if !ok {
		return false
	}
	line, err := strconv.Atoi(rest)
	v := w.sourceView
	if err != nil || v == nil {
		return true
	}
	src := v.TextSnapshot()
	if line < 0 || line >= src.LineCount() {
		return true
	}
	at := src.LineStart(line) + len(strings.TrimSuffix(src.Line(line), "\r")) - len(headingLabel(src.Line(line)))
	v.SetSelection(at, at)
	v.CenterLine(line)
	w.wakes.Invalidate()
	return true
}
