package main

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

// equationIndex holds the number of each formula block's first equation, for
// one revision of the source.
type equationIndex struct {
	built    bool
	revision int
	first    map[int]int // by the block's first line
}

var numberedEnvironments = []string{"align", "gather", "alignat", "eqnarray", "flalign"}

// equationRows lists the rows of a formula that get a number, as LaTeX gives
// them: one for a formula, one per row of an aligned group.
func equationRows(body string) []bool {
	numbered := func(row string) bool {
		return !strings.Contains(row, `\tag`) && !strings.Contains(row, `\notag`) && !strings.Contains(row, `\nonumber`)
	}
	if strings.TrimSpace(body) == "" {
		return nil
	}
	name, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(body), `\begin{`), "}")
	if !ok || !strings.HasPrefix(strings.TrimSpace(body), `\begin{`) {
		return []bool{numbered(body)}
	}
	if strings.HasSuffix(name, "*") {
		return []bool{false}
	}
	for _, env := range numberedEnvironments {
		if name != env {
			continue
		}
		text, _, _ := strings.Cut(body, `\end{`+name+`}`)
		var rows []bool
		for row := range strings.SplitSeq(text, `\\`) {
			rows = append(rows, numbered(row))
		}
		if last := strings.TrimSpace(text[strings.LastIndex(text, `\\`)+1:]); len(rows) > 1 && (last == "" || last == `\`) {
			rows = rows[:len(rows)-1]
		}
		return rows
	}
	return []bool{numbered(body)}
}

// formulaBody reads the formula of a block, or "" when it is none.
func formulaBody(src rope.Rope, b *liveBlock) string {
	from, to := src.LineStart(b.first), src.LineEnd(b.last)
	if b.quote > 0 || to-from > maxLiveBlockBytes || to-from < 4 {
		return ""
	}
	switch b.kind {
	case markdown.Paragraph:
		if lead, _ := src.Substring(from, min(from+6, to)); !strings.HasPrefix(strings.TrimLeft(lead, " "), "$$") {
			return ""
		}
		text, _ := src.Substring(from, to)
		if !isDisplayMathText(text) {
			return ""
		}
		text = strings.TrimSpace(text)
		return text[2 : len(text)-2]
	case markdown.Code:
		_, _, info, _, ok := parseFenceLine(strings.TrimSuffix(src.Line(b.first), "\r"))
		if lang := strings.ToLower(firstInfoWord(info)); !ok || lang != "math" && lang != "tex" && lang != "latex" {
			return ""
		}
		text, _ := src.Substring(src.LineEnd(b.first), src.LineStart(b.last))
		return text
	}
	return ""
}

func (w *previewWindow) firstEquation(line int) int {
	x, v := &w.equations, w.sourceView
	if !x.built || x.revision != v.Revision() {
		*x = equationIndex{built: true, revision: v.Revision(), first: map[int]int{}}
		src, next := v.TextSnapshot(), 1
		for i := range w.live.blocks {
			b := &w.live.blocks[i]
			if body := formulaBody(src, b); body != "" {
				x.first[b.first] = next
				for _, numbered := range equationRows(body) {
					if numbered {
						next++
					}
				}
			}
		}
	}
	return x.first[line]
}

// paintEquationNumbers puts the numbers at the right edge, level with the
// formula, which is the last thing in its block.
func (w *previewWindow) paintEquationNumbers(canvas *gfx.Canvas, p editorview.DocBlockPaint, math *mathBlockProjection) {
	if math.kind == "mermaid" || math.body == "" || w.m.settings.get().HideEquationNumbers {
		return
	}
	formula, ok := w.previewImage(technicalSpan("math", math.body, "").Image)
	number := w.firstEquation(p.StartLine)
	if !ok || number == 0 {
		return
	}
	height := float32(formula.Height)
	if width := float32(formula.Width); width > p.Content.Width {
		height *= p.Content.Width / width
	}
	rows := equationRows(math.body)
	top := p.Content.Bottom() - height - 4
	size := w.around.bodyFontSize()
	style := gfx.TextStyle{Size: size * 0.92, Color: dimFlow(w.liveColors.Subtle, p.Dimmed)}
	for i, numbered := range rows {
		if !numbered {
			continue
		}
		text := "(" + strconv.Itoa(number) + ")"
		number++
		lw := canvas.TextWidthStyle(text, style)
		lh := size * 1.2
		y := top + height*(float32(i)+0.5)/float32(len(rows)) - lh/2
		canvas.Label(text, gfx.Rect{X: p.Content.Right() - lw - 2, Y: y, Width: lw + 2, Height: lh}, style)
	}
}
