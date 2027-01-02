package settingswindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// serverJSONView colors a TextArea with the editor's background highlighter. The field
// still owns editing, wrapping, scrolling, the selection and the input method.
type serverJSONView struct {
	source      string
	document    rope.Rope
	next        int
	highlighter *syntax.Highlighter
	theme       *syntax.Theme
	plain       gfx.Color
	tokens      []syntax.Token
	runs        []gfx.TextRun
}

func (v *serverJSONView) bind(w *window, field *ui.Field) {
	value := field.Text()
	if value == "" {
		field.PaintLine = nil // Keep the placeholder in the field's hint color.
		return
	}
	if value != v.source {
		v.source, v.document = value, rope.FromString(value)
		if v.highlighter == nil {
			v.highlighter = syntax.NewHighlighter(declarationGrammar(), v.document, syntax.HighlighterOptions{
				CacheLines: 128,
				OnChange:   func(_, _ int) { w.inv.Invalidate() },
			})
		} else {
			v.highlighter.SetText(v.document)
		}
	}
	v.next, v.theme, v.plain = 0, w.declarationTheme(), w.theme.Foreground
	if field.PaintLine == nil {
		field.PaintLine = v.paint
	}
}

func (v *serverJSONView) close() {
	if v.highlighter != nil {
		v.highlighter.Close()
	}
}

func (v *serverJSONView) paint(canvas *gfx.Canvas, row string, bounds gfx.Rect, style gfx.TextStyle) {
	// Viva paints the selected part again with its own foreground for contrast.
	plain := v.plain
	plain.Alpha = style.Color.Alpha
	if row == "" || style.Color != plain {
		canvas.Label(row, bounds, style)
		return
	}
	// PaintLine gets visible fragments in order, without line numbers. Keep the full
	// source line's tokens even when a long JSON string wraps in the middle.
	index := strings.Index(v.source[v.next:], row)
	if index < 0 {
		canvas.Label(row, bounds, style)
		return
	}
	start := v.next + index
	v.next = start + len(row)
	line := v.document.LineOf(start)
	column := start - v.document.LineStart(line)
	v.tokens = v.highlighter.Line(v.tokens[:0], line)
	v.runs = v.runs[:0]
	var cells int32
	for i, token := range v.tokens {
		from, to := max(0, int(token.Start)-column), len(row)
		if from >= to {
			break
		}
		if i+1 < len(v.tokens) {
			to = min(to, int(v.tokens[i+1].Start)-column)
		}
		if to <= from {
			continue
		}
		color := style.Color
		if fg := v.theme.Style(token.Name).Foreground; fg != v.theme.Default().Foreground {
			color = gfx.RGB24(uint32(fg))
			color.Alpha = style.Color.Alpha
		}
		run := gfx.TextRun{Column: cells, Bytes: int32(to - from), Weight: style.Weight, Color: color}
		for _, r := range row[from:to] {
			run.Cells += int32(text.CellWidth(r))
		}
		cells += run.Cells
		v.runs = append(v.runs, run)
	}
	cellWidth, _ := canvas.MonoCellSize(style.Size, style.MonoFace)
	canvas.LabelRuns(row, bounds, style, cellWidth, v.runs)
}
