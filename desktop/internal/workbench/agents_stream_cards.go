package workbench

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentStreamShadow paints the two layers of the prototype shadow outside the
// surface, so it leaves the fill and hover border intact.
func agentStreamShadow(shadow agentShadow, radius float32) func(*ui.DrawContext) {
	return func(dc *ui.DrawContext) {
		dc.Canvas.Shadow(dc.Rect, radius, gfx.ShadowStyle{OffsetY: shadow.OffsetY, Blur: shadow.Blur}, dc.Fade(shadow.Color))
		dc.Canvas.RoundedOutline(dc.Rect.Inset(gfx.All(-1)), radius+1, 1, dc.Fade(shadow.Ring))
	}
}
