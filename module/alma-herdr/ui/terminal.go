package ui

import (
	"context"
	"math"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// termView is how the terminal of one conversation is looked at.
type termView struct {
	handlers ui.Handlers
	bound    bool
	cols     int // what the program was told
	rows     int

	grid    terminalGrid // as last painted
	origin  gfx.Rect     // the first cell, in the window
	above   int          // lines above the screen
	first   int          // the number of the first of them
	atTop   bool
	atEnd   bool
	program bool // the wheel is the program's

	pan    float32 // how far to the right a terminal wider than its panel shows
	panned bool    // by the user, so it does not follow the cursor
	pages  int     // to turn, up when negative
	toEnd  bool    // the user typed
	wheel  float32 // the part of a line the wheel has turned
}

// renderTerminalView draws the live/mock VT100 fixed-pitch cell grid when the
// "Terminal" segmented tab is active, using Viva's gfx.MonoClassic face and
// per-cell RGB attributes from core.TerminalSnapshot. The lines that scrolled
// off the screen are above it.
func (a *App) renderTerminalView(p theme.Palette, sess core.Session) {
	ps := a.pane(sess.ID)
	snap := a.backend.Terminal(sess.ID)
	if len(snap.Cells) == 0 && len(snap.Lines) == 0 {
		a.renderNoTerminal(p, sess)
		return
	}
	view := &ps.term
	if !view.bound {
		view.bound = true
		view.handlers.Key = func(ev gfx.KeyEvent) gfx.EventResult {
			if pages := view.turnsPage(ev); pages != 0 {
				view.pages += pages
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			key := mapKeyEventToTerminal(ev)
			if key == "" {
				return gfx.EventResult{}
			}
			view.panned, view.toEnd = false, true
			_ = a.backend.SendTerminalKeys(sess.ID, key)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		view.handlers.Scroll = func(ev gfx.ScrollEvent) gfx.EventResult {
			lines, col, row, ok := view.turnsWheel(ev)
			if ok && lines != 0 {
				_ = a.backend.TurnTerminalWheel(sess.ID, lines, col, row)
			}
			return gfx.EventResult{Handled: ok}
		}
	}

	pad := float32(16)
	if a.narrow() {
		pad = 8
	}
	ui.Column().
		Grow(1).
		FillWidth().
		Pad(pad).
		Background(p.Canvas).
		Children(func() {
			// Terminal viewport frame
			ui.Column().
				Grow(1).
				FillWidth().
				Radius(theme.RadiusCard).
				Background(p.Terminal.Background).
				Border(1, p.Border).
				Clip().
				Children(func() {
					// The control is around what scrolls: inside, moving the focus to it
					// would scroll to its first line.
					ui.Control("Terminal", &view.handlers).Fill().Children(func() {
						a.renderTerminalLines(p, sess, view, snap)
					})
				})
		})
}

func (a *App) renderTerminalLines(p theme.Palette, sess core.Session, view *termView, snap core.TerminalSnapshot) {
	area := ui.Scroll().Sideways().Scrollbars().Follow(true).Fill()
	scroll := area.ScrollState()
	room := gfx.Size{Width: scroll.ViewportWidth, Height: scroll.Viewport} // as of the last layout
	grid := newTerminalGrid(ui.Canvas(), room, p.Terminal)
	a.fitTerminal(grid, sess, view)

	rows := snap.Above + grid.shownRows(snap)
	if gone := snap.AboveFirst - view.first; gone > 0 {
		scroll.Prepend(-float32(gone) * grid.line) // keeps the lines that are looked at in place
	}
	view.above, view.first, view.program = snap.Above, snap.AboveFirst, snap.TakesWheel
	switch {
	case view.toEnd, scroll.Max() <= 0:
		scroll.ScrollToEnd()
	case view.pages != 0:
		scroll.ScrollTo(min(scroll.Offset+float32(view.pages)*gfx.ScrollPage(scroll.Viewport), scroll.Max()))
	}
	view.toEnd, view.pages = false, 0

	if diff := scroll.OffsetX - view.pan; diff > 0.5 || diff < -0.5 {
		view.panned = true
	}
	if !view.panned {
		scroll.ScrollToX(grid.clampPan(grid.follow(scroll.OffsetX, snap.CursorCol), snap.Cols))
	}
	view.pan = scroll.OffsetX

	width := max(float32(snap.Cols)*grid.cellW+2*termPadX, room.Width)
	height := max(float32(rows)*grid.line+2*termPadY, room.Height)
	area.Children(func() {
		ui.Column().Size(width, height).Shrink(0).Draw(func(d *ui.DrawContext) {
			if scroll.ViewportWidth != room.Width || scroll.Viewport != room.Height {
				d.Canvas.RequestFrame() // for the size it has now
			}
			view.grid, view.atTop, view.atEnd = grid, scroll.Offset <= 0.5, scroll.AtEnd()
			view.origin = gfx.Rect{X: d.Rect.X + termPadX, Y: d.Rect.Y + termPadY}
			grid.paint(d.Canvas, view.origin, snap, rows, func(from, count int) [][]core.TerminalCell {
				return a.backend.TerminalHistory(sess.ID, snap.AboveFirst+from, count)
			})
		})
	})
}

// turnsPage says how many pages the key turns the view, up when negative. Page
// Up and Page Down are the program's where nothing is above the screen, and
// with Shift always the view's.
func (v *termView) turnsPage(ev gfx.KeyEvent) int {
	if ev.Release || ev.Modifiers&^gfx.ModifierShift != 0 || ev.Modifiers == 0 && v.above == 0 {
		return 0
	}
	switch ev.Key {
	case gfx.KeyPageUp:
		return -1
	case gfx.KeyPageDown:
		return 1
	}
	return 0
}

// notchLines is the least one notch of a mouse wheel scrolls.
const notchLines = 3

// turnsWheel gives the wheel to a program that takes it, once the view shows the
// edge of its screen on that side: whole lines, over a cell counted from 1.
func (v *termView) turnsWheel(ev gfx.ScrollEvent) (lines, col, row int, ok bool) {
	sideways := ev.Modifiers&gfx.ModifierShift != 0 || math.Abs(float64(ev.DeltaX)) > math.Abs(float64(ev.DeltaY))
	if !v.program || sideways || ev.DeltaY == 0 || ev.Phase != gfx.ScrollPhaseWheel || v.grid.line <= 0 {
		return 0, 0, 0, false
	}
	if ev.DeltaY < 0 && !v.atTop || ev.DeltaY > 0 && !v.atEnd {
		return 0, 0, 0, false
	}
	by := ev.StepYIn(v.grid.line, v.grid.room.Height) / v.grid.line
	if !ev.Precise && by > 0 {
		by = max(by, notchLines)
	} else if !ev.Precise {
		by = min(by, -notchLines)
	}
	v.wheel += by
	lines = int(v.wheel)
	v.wheel -= float32(lines)
	col = int((ev.X-v.origin.X)/v.grid.cellW) + 1
	row = int((ev.Y-v.origin.Y)/v.grid.line) + 1
	return lines, col, row, true
}

// renderNoTerminal stands in for a session that is only read from disk.
func (a *App) renderNoTerminal(p theme.Palette, sess core.Session) {
	name := sess.Agent.DisplayName()
	title := i18n.T("lithe.terminal.detached", "No terminal attached")
	detail := i18n.T("lithe.terminal.detachedDetail", "Connect resumes this conversation in {{name}} here.", "name", name)
	switch {
	case sess.External:
		title = i18n.T("lithe.terminal.external", "Running in another terminal")
		detail = i18n.T("lithe.terminal.externalDetail", "Close {{name}} there to continue the conversation here.", "name", name)
	case sess.Connecting:
		title, detail = i18n.T("lithe.terminal.starting", "Starting {{name}}…", "name", name), ""
	}
	ui.Column().Grow(1).FillWidth().Center().Gap(8).Children(func() {
		ui.Text(title).FontSize(theme.FontProse).Weight(gfx.WeightMedium).Color(p.Foreground)
		if detail != "" {
			ui.Text(detail).FontSize(theme.FontBody).Color(p.MutedForeground)
		}
		if !sess.External && !sess.Connecting && ui.Button(i18n.T("lithe.terminal.connect", "Connect")).Primary().Clicked() {
			a.report(a.backend.Connect(context.Background(), sess.ID))
		}
		a.renderNotice(p, 0)
	})
}

const (
	termPadX float32 = 14
	termPadY float32 = 12
	// termLeastCols and termLeastRows keep the dialogs whole that the chat view
	// reads off the screen.
	termLeastCols = 80
	termLeastRows = 24
	// termLeastFont is as small as the text gets to show those columns in a narrow
	// panel. What still does not fit is panned to.
	termLeastFont float32 = 10
)

// terminalGrid is where the cells of the terminal go.
type terminalGrid struct {
	room              gfx.Size
	look              theme.TerminalPalette
	font, cellW, line float32
}

func newTerminalGrid(canvas *gfx.Canvas, room gfx.Size, look theme.TerminalPalette) terminalGrid {
	g := terminalGrid{room: room, look: look, font: look.FontSize}
	g.cellW, _ = canvas.MonoCellSize(g.font, look.Face)
	if room := g.width(); g.cellW > 0 && room > 0 && room < termLeastCols*g.cellW {
		g.font = min(g.font, max(termLeastFont, g.font*room/(termLeastCols*g.cellW)))
		g.cellW, _ = canvas.MonoCellSize(g.font, look.Face)
	}
	if g.cellW <= 0 {
		g.cellW = 0.6 * g.font
	}
	g.line = float32(math.Round(float64(g.font) * 1.46))
	return g
}

func (g terminalGrid) width() float32 { return g.room.Width - 2*termPadX }

// height is how many rows can be seen at once.
func (g terminalGrid) height() int { return int((g.room.Height - 2*termPadY) / g.line) }

// shownRows is how much of the screen is there to scroll to. The blank rows at
// the end of one that is higher than its panel are not, or a program that has
// just started would be out of view above them.
func (g terminalGrid) shownRows(snap core.TerminalSnapshot) int {
	rows := max(len(snap.Cells), len(snap.Lines))
	used := min(snap.CursorRow+1, rows)
	for r := rows - 1; r >= used; r-- {
		if r < len(snap.Lines) && strings.TrimSpace(snap.Lines[r]) != "" {
			used = r + 1
			break
		}
	}
	return max(used, min(rows, g.height()))
}

// follow moves the view so that the cursor's column can be seen.
func (g terminalGrid) follow(pan float32, col int) float32 {
	left := float32(col) * g.cellW
	if left+g.cellW > pan+g.width() {
		return left + g.cellW - g.width()
	}
	if left < pan {
		if left+g.cellW <= g.width() {
			return 0
		}
		return left
	}
	return pan
}

// clampPan keeps the view within cols columns.
func (g terminalGrid) clampPan(pan float32, cols int) float32 {
	return max(0, min(pan, float32(cols)*g.cellW-g.width()))
}

// fitTerminal gives the CLI's terminal the size of the area it is drawn in.
func (a *App) fitTerminal(g terminalGrid, sess core.Session, view *termView) {
	if !sess.Attached || g.room.Width <= 0 {
		return
	}
	cols := max(termLeastCols, int(g.width()/g.cellW))
	rows := max(termLeastRows, g.height())
	if cols == view.cols && rows == view.rows {
		return
	}
	view.cols, view.rows = cols, rows
	_ = a.backend.ResizeTerminal(sess.ID, cols, rows)
}

// readable lifts text that all but vanishes in its background. A CLI set to a
// light theme writes near-black, which the dark terminal would swallow.
func readable(fg, bg gfx.Color) gfx.Color {
	const least, wanted = 2, 4.5
	base := luminance(bg)
	contrast := func(c gfx.Color) float64 {
		// Dim cells are painted translucent. Measure the visible text, not
		// the opaque color the CLI selected before dimming it.
		if c.Alpha < 1 {
			c = bg.Mix(c, c.Alpha)
		}
		a, b := luminance(c), base
		return (max(a, b) + 0.05) / (min(a, b) + 0.05)
	}
	if contrast(fg) >= least {
		return fg
	}
	toward := gfx.Color{Alpha: fg.Alpha}
	if base < 0.18 {
		toward = gfx.Color{Red: 1, Green: 1, Blue: 1, Alpha: fg.Alpha}
	}
	for t := float32(0.1); t < 1; t += 0.1 {
		if c := fg.Mix(toward, t); contrast(c) >= wanted {
			return c
		}
	}
	return toward
}

// luminance is the relative luminance WCAG defines, with a plain 2.2 gamma.
func luminance(c gfx.Color) float64 {
	linear := func(v float32) float64 { return math.Pow(float64(v), 2.2) }
	return 0.2126*linear(c.Red) + 0.7152*linear(c.Green) + 0.0722*linear(c.Blue)
}

// paint draws the rows that can be seen of the lines above the screen and the
// screen itself. The first cell is at origin.
func (g terminalGrid) paint(canvas *gfx.Canvas, origin gfx.Rect, snap core.TerminalSnapshot, rows int, above func(from, count int) [][]core.TerminalCell) {
	seen, ok := canvas.ClipBounds()
	if !ok || seen.Width <= 0 || seen.Height <= 0 {
		return
	}
	canvas.Fill(seen, g.look.Background)

	from := max(0, int((seen.Y-origin.Y)/g.line))
	to := min(rows, int((seen.Y+seen.Height-origin.Y)/g.line)+1)
	if from < snap.Above {
		for i, row := range above(from, min(to, snap.Above)-from) {
			g.paintRow(canvas, row, origin.X, origin.Y+float32(from+i)*g.line)
		}
	}
	for r := max(from, snap.Above); r < to; r++ {
		y := origin.Y + float32(r)*g.line
		if at := r - snap.Above; at < len(snap.Cells) {
			g.paintRow(canvas, snap.Cells[at], origin.X, y)
		} else if len(snap.Cells) == 0 {
			canvas.Label(snap.Lines[at], gfx.Rect{X: origin.X, Y: y, Width: max(seen.Width, float32(snap.Cols)*g.cellW), Height: g.line},
				gfx.TextStyle{Size: g.font, Color: g.look.Foreground, Mono: true, MonoFace: g.look.Face})
		}
	}

	if snap.CursorRow >= 0 && snap.CursorCol >= 0 {
		canvas.Rounded(gfx.Rect{
			X: origin.X + float32(snap.CursorCol)*g.cellW, Y: origin.Y + float32(snap.Above+snap.CursorRow)*g.line + 2,
			Width: max(g.cellW, 7), Height: g.line - 4,
		}, 1.5, g.look.Cursor.WithAlpha(0.75))
	}
}

// paintRow draws a row, as few runs of cells that look the same as it has.
func (g terminalGrid) paintRow(canvas *gfx.Canvas, row []core.TerminalCell, x, y float32) {
	col := 0
	for col < len(row) {
		cell := row[col]
		if cell.Width == 0 && cell.Rune == 0 {
			col++
			continue
		}
		fg, bg := resolveCellColors(cell, g.look)
		startCol := col
		var run strings.Builder
		for col < len(row) {
			next := row[col]
			if next.Width == 0 && next.Rune == 0 {
				col++
				continue
			}
			nfg, nbg := resolveCellColors(next, g.look)
			if nfg != fg || nbg != bg || next.Bold != cell.Bold || next.Italic != cell.Italic || next.Underline != cell.Underline {
				break
			}
			ch := next.Rune
			if ch == 0 {
				ch = ' '
			}
			run.WriteRune(ch)
			col++
		}
		text := run.String()
		area := gfx.Rect{X: x + float32(startCol)*g.cellW, Y: y, Width: float32(col-startCol) * g.cellW, Height: g.line}
		if bg != g.look.Background {
			canvas.Fill(area, bg)
		}
		if strings.TrimSpace(text) != "" {
			weight := gfx.WeightRegular
			if cell.Bold {
				weight = gfx.WeightSemibold
			}
			area.Width = max(g.room.Width, area.Width+g.cellW)
			canvas.Label(text, area, gfx.TextStyle{
				Size:     g.font,
				Weight:   weight,
				Italic:   cell.Italic,
				Color:    readable(fg, bg),
				Mono:     true,
				MonoFace: g.look.Face,
			})
		}
	}
}

func resolveCellColors(cell core.TerminalCell, look theme.TerminalPalette) (fg, bg gfx.Color) {
	resolve := func(c uint32, unset gfx.Color) gfx.Color {
		if r, g, b, ok := core.DecodeCellRGB(c); ok {
			return gfx.RGB(r, g, b)
		}
		if i, ok := core.DecodeCellANSI(c); ok {
			return look.ANSI[i]
		}
		return unset
	}
	fg, bg = resolve(cell.FG, look.Foreground), resolve(cell.BG, look.Background)
	if cell.Inverse {
		fg, bg = bg, fg
	}
	if cell.Dim {
		fg = fg.WithAlpha(fg.Alpha * 0.6)
	}
	return fg, bg
}

func mapKeyEventToTerminal(ev gfx.KeyEvent) string {
	if ev.Modifiers&gfx.ModifierControl != 0 && ev.Text != "" {
		return "ctrl+" + strings.ToLower(ev.Text)
	}
	switch ev.Key {
	case gfx.KeyEnter:
		return "enter"
	case gfx.KeyEscape:
		return "esc"
	case gfx.KeyUp:
		return "up"
	case gfx.KeyDown:
		return "down"
	case gfx.KeyLeft:
		return "left"
	case gfx.KeyRight:
		return "right"
	case gfx.KeyTab:
		return "tab"
	case gfx.KeyBackspace:
		return "backspace"
	case gfx.KeySpace:
		return "space"
	case gfx.KeyPageUp:
		return "pageup"
	case gfx.KeyPageDown:
		return "pagedown"
	case gfx.KeyHome:
		return "home"
	case gfx.KeyEnd:
		return "end"
	case gfx.KeyDelete:
		return "delete"
	}
	if ev.Text != "" {
		return ev.Text
	}
	return ""
}
