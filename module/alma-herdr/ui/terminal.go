package ui

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// renderTerminalView draws the live/mock VT100 fixed-pitch cell grid when the
// "Terminal" segmented tab is active, using Viva's gfx.MonoClassic face and
// per-cell RGB attributes from core.TerminalSnapshot.
func (a *App) renderTerminalView(p theme.Palette, sess core.Session) {
	ps := a.pane(sess.ID)
	snap := a.backend.Terminal(sess.ID)
	if len(snap.Cells) == 0 && len(snap.Lines) == 0 {
		a.renderNoTerminal(p, sess)
		return
	}

	if !ps.termBound {
		ps.termBound = true
		ps.termHandlers.Key = func(ev gfx.KeyEvent) gfx.EventResult {
			key := mapKeyEventToTerminal(ev)
			if key == "" {
				return gfx.EventResult{}
			}
			ps.termPanned = false
			_ = a.backend.SendTerminalKeys(sess.ID, key)
			return gfx.EventResult{Handled: true}
		}
		ps.termHandlers.Scroll = func(ev gfx.ScrollEvent) gfx.EventResult {
			by := ev.DeltaX
			if by == 0 && ev.Modifiers&gfx.ModifierShift != 0 {
				by = ev.DeltaY
			}
			if by == 0 {
				return gfx.EventResult{}
			}
			ps.termPan, ps.termPanned = ps.termPan+by, true
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}

	cols := snap.Cols
	if cols <= 0 {
		cols = 88
	}
	rows := snap.Rows
	if rows <= 0 {
		rows = max(len(snap.Lines), 22)
	}

	pad := float32(16)
	if a.narrow() {
		pad = 8
	}
	ui.Column().
		Grow(1).
		FillWidth().
		Pad(pad).
		Gap(8).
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
					ui.Control("Terminal", &ps.termHandlers).
						Fill().
						Draw(func(d *ui.DrawContext) {
							grid := newTerminalGrid(d.Canvas, d.Rect, p.Terminal)
							a.fitTerminal(grid, sess, ps)
							if !ps.termPanned {
								ps.termPan = grid.follow(ps.termPan, snap.CursorCol)
							}
							ps.termPan = grid.clampPan(ps.termPan, snap.Cols)
							grid.paint(d.Canvas, snap, ps.termPan)
						})
				})

			// Compact terminal footer bar with dimensions and quick PTY keys
			ui.Row().
				FillWidth().
				Height(28).
				Items(ui.Center).
				Gap(6).
				Shrink(0).
				Children(func() {
					ui.Icon(iconTerminal).Size(12, 12).Color(p.MutedForeground).Shrink(0)
					ui.Text(fmt.Sprintf("%s PTY · %dx%d", sess.Agent.DisplayName(), cols, rows)).
						FontSize(theme.FontMeta).
						Mono().
						Color(p.MutedForeground)
					ui.Spacer()
					quickKey := func(label, key string) {
						ui.Key("tkey-" + key)
						b := ui.ButtonBase("Send "+label).
							Height(22).
							PadX(8).
							Radius(theme.RadiusControl).
							Border(1, p.Border).
							Background(p.Canvas).
							Hover(ui.Look{}.Background(p.Hover)).
							Children(func() {
								ui.Text(label).FontSize(theme.FontMeta).Mono().Color(p.ControlForeground)
							})
						if b.Clicked() {
							_ = a.backend.SendTerminalKeys(sess.ID, key)
						}
					}
					quickKey("Ctrl+C", "ctrl+c")
					quickKey("Esc", "esc")
					quickKey("Enter", "enter")
				})
		})
}

// renderNoTerminal stands in for a session that is only read from disk.
func (a *App) renderNoTerminal(p theme.Palette, sess core.Session) {
	name := sess.Agent.DisplayName()
	title, detail := "No terminal attached", "Connect resumes this conversation in "+name+" here."
	switch {
	case sess.External:
		title, detail = "Running in another terminal", "Close "+name+" there to continue the conversation here."
	case sess.Connecting:
		title, detail = "Starting "+name+"…", ""
	}
	ui.Column().Grow(1).FillWidth().Center().Gap(8).Children(func() {
		ui.Text(title).FontSize(theme.FontProse).Weight(gfx.WeightMedium).Color(p.Foreground)
		if detail != "" {
			ui.Text(detail).FontSize(theme.FontBody).Color(p.MutedForeground)
		}
		if a.toastText != "" && time.Since(a.toastAt) < toastFor {
			ui.Text(a.toastText).FontSize(theme.FontMeta).Color(p.ControlForeground)
		}
		if !sess.External && !sess.Connecting && ui.Button("Connect").Primary().Clicked() {
			a.report(a.backend.Connect(context.Background(), sess.ID))
		}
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
	area              gfx.Rect
	look              theme.TerminalPalette
	font, cellW, line float32
}

func newTerminalGrid(canvas *gfx.Canvas, area gfx.Rect, look theme.TerminalPalette) terminalGrid {
	g := terminalGrid{area: area, look: look, font: look.FontSize}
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

func (g terminalGrid) width() float32 { return g.area.Width - 2*termPadX }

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
func (a *App) fitTerminal(g terminalGrid, sess core.Session, ps *paneState) {
	if !sess.Attached || g.area.Width <= 0 {
		return
	}
	cols := max(termLeastCols, int(g.width()/g.cellW))
	rows := max(termLeastRows, int((g.area.Height-2*termPadY)/g.line))
	if cols == ps.termCols && rows == ps.termRows {
		return
	}
	ps.termCols, ps.termRows = cols, rows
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

// paint draws the screen from the column pan pixels in.
func (g terminalGrid) paint(canvas *gfx.Canvas, snap core.TerminalSnapshot, pan float32) {
	bounds, cellW, fontSize, lineHeight, face := g.area, g.cellW, g.font, g.line, g.look.Face
	defaultBG, defaultFG := g.look.Background, g.look.Foreground
	if bounds.Width <= 0 || bounds.Height <= 0 {
		return
	}
	padX := termPadX - pan
	const padY = termPadY

	canvas.Fill(bounds, defaultBG)
	canvas.Clip(bounds)
	defer canvas.Unclip()

	// Prefer structured VT100 cell grid when populated.
	if len(snap.Cells) > 0 {
		for r, row := range snap.Cells {
			y := bounds.Y + padY + float32(r)*lineHeight
			if y > bounds.Y+bounds.Height {
				break
			}
			// Batch contiguous runs with identical visual style per row for crisp rendering.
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
				if bg != defaultBG {
					bgRect := gfx.Rect{
						X:      bounds.X + padX + float32(startCol)*cellW,
						Y:      y,
						Width:  float32(col-startCol) * cellW,
						Height: lineHeight,
					}
					canvas.Fill(bgRect, bg)
				}
				if strings.TrimSpace(text) != "" {
					weight := gfx.WeightRegular
					if cell.Bold {
						weight = gfx.WeightSemibold
					}
					rect := gfx.Rect{
						X:      bounds.X + padX + float32(startCol)*cellW,
						Y:      y,
						Width:  max(bounds.Width, float32(col-startCol+1)*cellW),
						Height: lineHeight,
					}
					canvas.Label(text, rect, gfx.TextStyle{
						Size:     fontSize,
						Weight:   weight,
						Italic:   cell.Italic,
						Color:    readable(fg, bg),
						Mono:     true,
						MonoFace: face,
					})
				}
			}
		}
	} else {
		// Fallback to plain Lines when Cells are not populated.
		for r, line := range snap.Lines {
			y := bounds.Y + padY + float32(r)*lineHeight
			if y > bounds.Y+bounds.Height {
				break
			}
			rect := gfx.Rect{
				X:      bounds.X + padX,
				Y:      y,
				Width:  max(bounds.Width, float32(snap.Cols)*cellW),
				Height: lineHeight,
			}
			canvas.Label(line, rect, gfx.TextStyle{
				Size:     fontSize,
				Color:    defaultFG,
				Mono:     true,
				MonoFace: face,
			})
		}
	}

	// Draw crisp terminal cursor block at (CursorRow, CursorCol).
	if snap.CursorRow >= 0 && snap.CursorCol >= 0 {
		cx := bounds.X + padX + float32(snap.CursorCol)*cellW
		cy := bounds.Y + padY + float32(snap.CursorRow)*lineHeight
		if cy >= bounds.Y && cy+lineHeight <= bounds.Y+bounds.Height {
			canvas.Rounded(gfx.Rect{X: cx, Y: cy + 2, Width: max(cellW, 7), Height: lineHeight - 4}, 1.5, g.look.Cursor.WithAlpha(0.75))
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
	}
	if ev.Text != "" {
		return ev.Text
	}
	return ""
}
