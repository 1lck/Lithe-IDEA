package treelist

import (
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const fadeWidth = 20

// overflowSlack ignores subpixel flex-shrink rounding (e.g. when a sibling detail label
// carries a large Shrink weight like buildDetailShrink) so an intact label is not hidden
// beneath the 20px fade gradient.
const overflowSlack = 0.5

// OverflowName decorates an unshrunk, single-line tree label. The returned box
// remains the row's label, drag source and menu target. Only the paint escapes
// the viewport; the preview never participates in layout or hit testing.
type OverflowName struct {
	Row            gfx.ID
	Style          gfx.TextStyle
	Height         float32
	Selected       bool
	Tint           gfx.Color
	File           bool
	Limit          int
	Suppress       bool
	Active         *gfx.Rect     // Optional wheel-dismissal region for the currently revealed row.
	RevealDuration time.Duration // Zero (the default) shows the preview immediately.
}

func (n OverflowName) Label(value string) ui.Box {
	return ui.Text(value).FontSize(n.Style.Size).Weight(n.Style.Weight).Color(n.Style.Color).Shrink(0).DrawOver(func(d *ui.DrawContext) {
		c := d.Canvas
		clip, ok := c.ClipBounds()
		r := d.Rect
		if !ok || r.Right() <= clip.Right()+overflowSlack || r.X >= clip.Right() || r.Bottom() <= clip.Y || r.Y >= clip.Bottom() {
			return
		}
		hover := c.Hovered() == n.Row
		bg := n.Tint.Over(d.Theme.Card)
		if n.Selected {
			bg = d.Theme.Accent.Over(bg)
		} else if hover {
			bg = d.Theme.Muted.Over(bg)
		}
		if c.FocusVisible() == n.Row {
			ring := d.Theme.Ring
			ring.Alpha *= 0.5
			bg = ring.Over(bg)
		}
		// Text and shapes have separate paint lists. The fade belongs above
		// the glyphs, in the same band as the expanded label, below menus.
		c.PushLayer(uint16(ui.LayerPaneChrome))
		defer c.PopLayer()
		var preview string
		if hover && !n.Suppress && c.Pressed().IsZero() && !c.HoverFromLayout() && c.WindowActive() {
			preview = previewName(value, n.Limit, n.File)
			if preview != value {
				r.Width = c.TextWidthStyle(preview, n.Style)
			}
		}
		// A wide pane may already show more than the preview budget. Never
		// replace visible text with a shorter version under the pointer.
		expand := preview != "" && r.Right() > clip.Right()
		progress := float32(1)
		if n.RevealDuration > 0 {
			// Re-arm immediately on leave; only the current row drives frames.
			const revealSlot = 73
			var duration time.Duration
			if expand {
				duration = n.RevealDuration
			}
			progress, _ = c.PlayOnce(n.Row, revealSlot, expand, duration)
		}
		if !expand {
			left := max(r.X, clip.Right()-fadeWidth)
			fade := gfx.Rect{X: left, Y: r.Y, Width: clip.Right() - left, Height: r.Height}
			c.FillGradient(fade, 0, 90, []gfx.GradientStop{gfx.Stop(0, gfx.Color{}), gfx.Stop(1, d.Fade(bg))})
			return
		}

		if n.Active != nil {
			*n.Active = gfx.Rect{X: clip.X, Y: r.Y + (r.Height-n.Height)/2, Width: clip.Width, Height: n.Height}
		}

		// Keep the original label origin, even when scrolled horizontally.
		right := min(d.Frame.Bounds().Right(), r.Right()+Trailing)
		// Unroll a shared clip, never move or rescale the text itself.
		if progress < 1 {
			remaining := 1 - progress
			right -= (right - clip.Right()) * remaining * remaining
		}
		left := max(clip.X, r.X)
		c.PushOverlayClip(gfx.Rect{X: left, Y: clip.Y, Width: right - left, Height: clip.Height})
		defer c.PopOverlayClip()
		bgRect := gfx.Rect{X: left, Y: r.Y + (r.Height-n.Height)/2, Width: right - left, Height: n.Height}
		c.Fill(bgRect, d.Fade(bg))
		style := n.Style
		style.Color = d.Fade(style.Color)
		c.Label(preview, r, style)
	})
}

// previewName budgets the ellipsis and optional final extension in user-
// perceived characters. Always leave room for at least one stem character.
func previewName(value string, limit int, file bool) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	end := 0
	for range limit - 1 {
		end = text.NextGraphemeBoundary(value, end)
		if end >= len(value) {
			return value
		}
	}
	if text.NextGraphemeBoundary(value, end) >= len(value) {
		return value
	}
	if file {
		if dot := strings.LastIndexByte(value, '.'); dot > 0 && dot < len(value)-1 {
			prefix := end
			for i := dot; i < len(value) && prefix > 0; i = text.NextGraphemeBoundary(value, i) {
				prefix = text.PreviousGraphemeBoundary(value, prefix)
			}
			if prefix > 0 {
				return value[:prefix] + "…" + value[dot:]
			}
		}
	}
	return value[:end] + "…"
}
