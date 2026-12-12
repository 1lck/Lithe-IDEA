package workbench

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/ui"
)

// The layout belongs to the selected file's outline, not to each tab. A nil layout
// after preparation also caches the result for files without eligible headers.
type stickyHeaders struct {
	layout *editorview.StickyLayout
	cancel context.CancelFunc
}

func (s *outlineState) clearStickyHeaders() {
	if s.headers != nil && s.headers.cancel != nil {
		s.headers.cancel()
	}
	s.headers = nil
}

// syncStickyHeaders borrows Structure's versioned request only after a declaration
// could have scrolled out of view. It never opens the panel or starts a server.
func (a *App) syncStickyHeaders(c ui.C, p *project, d *document) {
	v := d.view
	s := &a.editor.outline
	_, y := v.ScrollOffset()
	if y <= 0 || y < v.LineHeight() || d.virtual || d.languageID == "" || a.plugins == nil ||
		p.selectedDocument(p.docs.group) != d || isMarkdownDocument(d) {
		v.SetStickyLayout(nil, 0)
		return
	}
	if retry := a.outlineSync(p, d, a.now()); retry > 0 {
		c.Canvas().RequestFrameIn(retry)
	}
	if s.availability != outlineAsk || !s.loaded || s.failed || s.revision != v.Revision() || len(s.symbols) == 0 {
		v.SetStickyLayout(nil, 0)
		return
	}
	if s.headers == nil {
		headers := new(stickyHeaders)
		s.headers = headers
		symbols, revision, lines := s.symbols, s.revision, v.TextSnapshot().LineCount()
		headers.cancel = a.background(p, 5*time.Second, func(ctx context.Context) func(*App) {
			layout := stickyLayout(ctx, symbols, lines)
			return func(a *App) {
				if a.editor.outline.headers == headers && v.Revision() == revision {
					headers.layout = layout
					headers.cancel = nil
					a.invalidator.Invalidate()
				}
			}
		})
	}
	v.SetStickyLayout(s.headers.layout, s.revision)
}

// The server supplies the exact scopes. A selection range names the declaration
// even when the outer range starts with documentation or annotations. Do not infer
// scopes from syntax, indentation, names, or the panel's filtered display order.
func stickyLayout(ctx context.Context, symbols []core.DocumentSymbol, lines int) *editorview.StickyLayout {
	const maxHeaders = 8192
	var spans []editorview.LineSpan
	var visit func([]core.DocumentSymbol)
	visit = func(nodes []core.DocumentSymbol) {
		for i := range nodes {
			if ctx.Err() != nil || len(spans) == maxHeaders {
				return
			}
			n := &nodes[i]
			switch n.Kind {
			case 5, 6, 9, 10, 11, 12, 23: // Class, method, constructor, enum, interface, function, struct.
				first, last := n.SelectionRange.Start.Line, n.Range.End.Line
				if n.Range.End.UTF16Column == 0 {
					last-- // The protocol's end position is exclusive.
				}
				if first >= 0 && first >= n.Range.Start.Line && first < last && last < lines {
					spans = append(spans, editorview.LineSpan{First: first, Last: last})
				}
			}
			visit(n.Children)
		}
	}
	visit(symbols)
	if ctx.Err() != nil {
		return nil
	}
	return editorview.NewStickyLayout(spans)
}
