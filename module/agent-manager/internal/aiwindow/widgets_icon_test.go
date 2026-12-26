package aiwindow

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

// A plugin's original-color PNG icon compiles to a bitmap with no vector commands or layers; it
// still draws, so the window shows it instead of the generic agent icon.
func TestHasIconCountsRasterIcons(t *testing.T) {
	cases := []struct {
		name string
		icon gfx.Icon
		want bool
	}{
		{"empty", gfx.Icon{}, false},
		{"vector", gfx.Icon{Commands: []gfx.PathCommand{{}}}, true},
		{"layered", gfx.Icon{Layers: []gfx.IconLayer{{}}}, true},
		{"bitmap", gfx.Icon{ViewBox: 2, Bitmap: &gfx.Bitmap{Pix: make([]byte, 16), Width: 2, Height: 2, Stride: 8}}, true},
		{"empty bitmap", gfx.Icon{Bitmap: &gfx.Bitmap{}}, false},
	}
	for _, c := range cases {
		if got := hasIcon(c.icon); got != c.want {
			t.Errorf("%s: hasIcon = %v, want %v", c.name, got, c.want)
		}
	}
}
