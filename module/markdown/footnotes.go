package main

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

const (
	noteScheme     = "lithe-note:"
	noteBackScheme = "lithe-noteback:"
	noteBackText   = "↩"
	maxNoteHint    = 400
)

// footnoteIndex finds a footnote's first reference and its text. Offsets are
// into the source of one revision.
type footnoteIndex struct {
	built    bool
	revision int
	refs     map[string]int
	defs     map[string]footnoteDef
}

type footnoteDef struct {
	at   int
	text string
}

// noteLabel reads the label of a footnote reference at the start of s.
func noteLabel(s string) (string, bool) {
	if !strings.HasPrefix(s, "[^") {
		return "", false
	}
	end := strings.IndexByte(s[:min(len(s), 67)], ']')
	if end <= 2 || strings.ContainsAny(s[2:end], " \t\r\n[") {
		return "", false
	}
	return s[2:end], true
}

func (w *previewWindow) footnotes() *footnoteIndex {
	v := w.sourceView
	x := &w.notes
	if x.built && x.revision == v.Revision() {
		return x
	}
	*x = footnoteIndex{built: true, revision: v.Revision(), refs: map[string]int{}, defs: map[string]footnoteDef{}}
	src := v.TextSnapshot()
	lines := src.LineCount()
	for lineIdx := 0; lineIdx < lines; lineIdx++ {
		if !w.proseLine(lineIdx) {
			continue
		}
		line := strings.TrimSuffix(src.Line(lineIdx), "\r")
		if !strings.Contains(line, "[^") {
			continue
		}
		lineStart := src.LineStart(lineIdx)
		for pos := 0; pos < len(line); {
			i := strings.Index(line[pos:], "[^")
			if i < 0 {
				break
			}
			pos += i
			label, ok := noteLabel(line[pos:])
			lead := line[:pos]
			if !ok || insideBacktickCode(lead, len(lead)) {
				pos += 2
				continue
			}
			end := pos + len(label) + 3
			if rest, isDef := strings.CutPrefix(line[end:], ":"); isDef && len(lead) <= 3 && strings.Trim(lead, " ") == "" {
				trimmed := strings.TrimLeft(rest, " \t")
				if _, known := x.defs[label]; !known {
					x.defs[label] = footnoteDef{at: lineStart + end + 1 + len(rest) - len(trimmed), text: strings.TrimSpace(trimmed)}
				}
			} else if _, known := x.refs[label]; !known {
				x.refs[label] = lineStart + end
			}
			pos = end
		}
	}
	return x
}

// followNote goes from a footnote's reference to its text, or back.
func (w *previewWindow) followNote(dest string) bool {
	label, back := strings.CutPrefix(dest, noteBackScheme)
	if !back {
		var ok bool
		if label, ok = strings.CutPrefix(dest, noteScheme); !ok {
			return false
		}
	}
	v := w.sourceView
	if v == nil {
		return true
	}
	x := w.footnotes()
	at, known := x.refs[label]
	if !back {
		var def footnoteDef
		def, known = x.defs[label]
		at = def.at
	}
	if known {
		v.SetSelection(at, at)
		v.CenterLine(v.TextSnapshot().LineOf(at))
		w.wakes.Invalidate()
	}
	return true
}

// plainText drops the inline markers of a footnote shown as a tooltip.
var plainText = strings.NewReplacer("**", "", "__", "", "`", "", "~~", "", "==", "")

// declareNoteHints shows a footnote's text while the pointer rests on its
// reference.
func (w *previewWindow) declareNoteHints(canvas *gfx.Canvas, p editorview.DocBlockPaint) {
	eachSpan(p.Doc, func(sp markdown.Span, start int) {
		label, ok := strings.CutPrefix(sp.Link, noteScheme)
		if !ok {
			return
		}
		from, ok1 := p.View.CaretAt(start)
		to, ok2 := p.View.CaretAt(start + len(sp.Text))
		if !ok1 || !ok2 || from.Y != to.Y {
			return
		}
		text := plainText.Replace(w.footnotes().defs[label].text)
		if runes := []rune(text); len(runes) > maxNoteHint {
			text = string(runes[:maxNoteHint]) + "…"
		}
		canvas.HoverHint(0, gfx.Rect{X: from.X - 4, Y: from.Y, Width: to.X - from.X + 8, Height: from.Height}, text)
	})
}

// paintMissingImages draws the sign of a broken image in the room left in front
// of its source.
func (w *previewWindow) paintMissingImages(canvas *gfx.Canvas, p editorview.DocBlockPaint) {
	eachSpan(p.Doc, func(sp markdown.Span, start int) {
		if sp.Style&imageSourceStyle != imageSourceStyle {
			return
		}
		if sp.Image != "" {
			if _, ok := w.previewImage(sp.Image); ok {
				return
			}
		}
		if at, ok := p.View.CaretAt(start); ok {
			r := gfx.Rect{X: at.X - missingImageLead, Y: at.Y + (at.Height-13)/2, Width: 13, Height: 13}
			canvas.DrawIcon(iconMissingImage, r, dimFlow(w.liveColors.Text, p.Dimmed))
		}
	})
}

// eachSpan visits a block's spans with where their text starts in it.
func eachSpan(doc *markdown.Document, visit func(sp markdown.Span, start int)) {
	if len(doc.Blocks) == 0 || doc.Blocks[0].Kind == markdown.Code {
		return
	}
	b := &doc.Blocks[0]
	at := 0
	walk := func(spans []markdown.Span) {
		for _, sp := range spans {
			visit(sp, at)
			at += len(sp.Text)
		}
	}
	if b.Kind != markdown.Table {
		walk(doc.Spans(b))
		return
	}
	for _, cell := range doc.Cells(b) {
		walk(doc.CellSpans(cell))
		at++
	}
}
