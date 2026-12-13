package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The columns of the commit list resize as IDEA's do: the edge of the repository column, the left
// edge of the author column and the edge between the author and the date take a drag, and Left and
// Right while the edge has the focus. A column that was never resized keeps the width it derives
// from its contents; the width a drag or a key chose is remembered (layout_memory.go).

const (
	// logColumnGripWidth is the width of an edge's hit target, centered on the edge.
	logColumnGripWidth = 6
	// logColumnKeyStep is how far Left or Right moves an edge.
	logColumnKeyStep = 16
	// logAuthorMinWidth and logDateMinWidth are the narrowest the author and date columns get,
	// logAuthorMaxWidth and logDateMaxWidth the widest. logRootChosenMaxWidth is the widest a drag
	// makes the repository column, past logRootMaxWidth the names ask for at most.
	logAuthorMinWidth     = 40
	logAuthorMaxWidth     = 480
	logDateMinWidth       = 40
	logDateMaxWidth       = 320
	logRootChosenMaxWidth = 400
	// logSubjectKeep is the room an author or date drag leaves the graph and the subject.
	logSubjectKeep = 120
)

// logColumnGrip is the edge of a column of the commit list that resizes it.
type logColumnGrip struct {
	input ui.Handlers
	// chosen is the column's chosen width, 0 while it keeps the width of its contents; shown is the
	// width it showed in the last paint, and lo and hi bound the width a drag or a key gives it then.
	// sign is +1 for an edge on the column's right, -1 for one on its left.
	// The author edge moves both columns' left boundary. Hold the date at its
	// visible width when an explicit resize would otherwise let it expand.
	date           *logColumnGrip
	chosen         *float32
	shown, lo, hi  float32
	sign           float32
	startX, startW float32
	active         bool
}

// place gives the grip the column it resizes in this paint.
func (g *logColumnGrip) place(chosen *float32, shown, lo, hi, sign float32) {
	if g.input.Key == nil {
		g.input = ui.Handlers{Role: gfx.RoleSeparator, Key: g.key, Pointer: g.pointer, Cursor: gfx.PointerCursorResizeHorizontal}
	}
	g.chosen, g.shown, g.lo, g.hi, g.sign = chosen, shown, lo, max(lo, hi), sign
}

func (g *logColumnGrip) limit(width float32) float32 {
	return min(max(width, g.lo), g.hi)
}

func (g *logColumnGrip) set(width float32) gfx.EventResult {
	width = g.limit(width)
	if g.chosen == nil || width == *g.chosen || width == g.shown {
		return gfx.EventResult{Handled: true}
	}
	if d := g.date; d != nil && *d.chosen > d.shown {
		*d.chosen = d.shown
	}
	*g.chosen = width
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (g *logColumnGrip) key(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Modifiers != 0 || g.active {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyLeft:
		return g.set(g.shown - g.sign*logColumnKeyStep)
	case gfx.KeyRight:
		return g.set(g.shown + g.sign*logColumnKeyStep)
	}
	return gfx.EventResult{}
}

func (g *logColumnGrip) pointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		g.startX, g.startW, g.active = event.ScreenX, g.shown, true
		return gfx.EventResult{Handled: true}
	case gfx.PointerMove:
		if !g.active {
			return gfx.EventResult{}
		}
		if !event.Captured {
			g.active = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return g.set(g.startW + g.sign*(event.ScreenX-g.startX))
	case gfx.PointerUp, gfx.PointerExit:
		if !g.active {
			return gfx.EventResult{}
		}
		// The paint this asks for remembers the width the drag ended at.
		g.active = false
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// logColumns is what the commit list knows of its resizable columns.
type logColumns struct {
	// author and date are the chosen widths of the author and date columns, 0 for the width of their
	// contents. The repository column's is logRootColumn.chosen.
	author, date float32
	// rowX and rowWidth are where the rows of the list were painted last, and listX where the list
	// was laid out, read from the draw callback listDraw gave its box.
	rowX, rowWidth, listX float32
	listDraw              func(*ui.DrawContext)
	root, authorGrip      logColumnGrip
	dateGrip              logColumnGrip
}

// authorColumn is the width of the author column.
func (v *logView) authorColumn() float32 {
	if v.columns.author > 0 {
		return v.columns.author
	}
	return logAuthorWidth
}

// dateShown is the width of the date column: the chosen one, or that of a date in the canvas's fonts.
func (v *logView) dateShown(canvas *gfx.Canvas) float32 {
	if v.columns.date > 0 {
		return v.columns.date
	}
	return v.dateColumn(canvas)
}

// fitMetadata keeps the chosen widths intact across window resizes. Share
// scarce space equally, giving unused room back to the larger column.
func (v *logView) fitMetadata(canvas *gfx.Canvas) (author, date float32) {
	author, date = v.authorColumn(), v.dateShown(canvas)
	width := v.columns.rowWidth
	if width <= 0 {
		return author, date
	}
	room := max(0, width-2*logDatePad)
	room -= min(logSubjectKeep, max(0, room-logAuthorMinWidth-logDateMinWidth))
	if author+date > room {
		date = min(date, room-min(author, room/2))
		author = room - date
	}
	return author, date
}

func (v *logView) metadataWidth(canvas *gfx.Canvas) float32 {
	author, date := v.fitMetadata(canvas)
	return author + date + 2*logDatePad
}

// syncLogColumns gives the columns the widths remembered for them the first time the list is
// declared, and remembers a width a drag or a key chose once the drag is over.
func (a *App) syncLogColumns() {
	c := &a.logView.columns
	a.chosenSize(layoutGitLogRootColumn, &a.logView.root.chosen, c.root.active)
	a.chosenSize(layoutGitLogAuthorWidth, &c.author, c.authorGrip.active)
	a.chosenSize(layoutGitLogDateWidth, &c.date, c.dateGrip.active || c.authorGrip.active)
}

// drawLogColumnGrips declares the resizable edges of the columns over the commit list, where the
// rows were painted last; before the first paint there are none.
func (a *App) drawLogColumnGrips(canvas *gfx.Canvas) {
	v := &a.logView
	c := &v.columns
	if c.rowWidth <= 0 {
		return
	}
	language := a.language()
	left := c.rowX - c.listX
	author, date := v.fitMetadata(canvas)
	meta := author + date + 2*logDatePad
	c.authorGrip.date = &c.dateGrip
	free := c.rowWidth - meta - v.root.offset() - logSubjectKeep
	if r := &v.root; r.width > 0 {
		c.root.place(&r.chosen, r.width, logRootMinWidth, min(logRootChosenMaxWidth, r.most(r.room)), 1)
		a.drawLogColumnGrip(&c.root, "root", i18n.Shared(language, "desktop.git.graph.resizeRootColumn"), left+r.width+logRootGap/2)
	}
	c.authorGrip.place(&c.author, author, logAuthorMinWidth, min(logAuthorMaxWidth, author+max(0, free)), -1)
	a.drawLogColumnGrip(&c.authorGrip, "author", i18n.Shared(language, "desktop.git.graph.resizeAuthorColumn"), left+c.rowWidth-meta)
	c.dateGrip.place(&c.date, date, logDateMinWidth, min(logDateMaxWidth, date+max(0, free)), -1)
	a.drawLogColumnGrip(&c.dateGrip, "date", i18n.Shared(language, "desktop.git.graph.resizeDateColumn"), left+c.rowWidth-date-logDatePad)
}

func (a *App) drawLogColumnGrip(g *logColumnGrip, part, label string, x float32) {
	ui.Part(part + "-grip")
	ui.Control(label, &g.input).Absolute().Top(0).Bottom(0).Left(x - logColumnGripWidth/2).Width(logColumnGripWidth).
		Focus(ui.Look{}.Ring(2, a.theme.Ring))
}
