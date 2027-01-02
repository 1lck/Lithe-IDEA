package editorview

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
)

// coloredLines is count lines of differing lengths and indents, for bars of many places.
func coloredLines(count int) string {
	var b strings.Builder
	for i := range count {
		b.WriteString(strings.Repeat("\t", i%4))
		fmt.Fprintf(&b, "value%d := compute(%d) // note %s\n", i, i*7, strings.Repeat("x", i%37))
	}
	return b.String()
}

// paintAt paints v in area on a canvas of a display at scale.
func paintAt(v *View, area gfx.Rect, scale float32, look Look) *gfx.Canvas {
	canvas := new(gfx.Canvas)
	canvas.SetPixelScale(scale)
	v.Paint(canvas, area, look)
	return canvas
}

// The picture of the minimap's bars has the pixels the bars have as rectangles: the same
// device pixels covered, in the same colors, at every display scale, wherever the view is and
// however far it is scrolled.
func TestMinimapPictureHasThePixelsOfItsRectangles(t *testing.T) {
	t.Cleanup(func() { minimapBarsAsRectangles = false })
	legend := syntax.NewSemanticLegend([]string{"class", "keyword", "comment"}, nil)
	for _, scale := range []float32{1, 1.25, 1.5, 1.75, 2, 3} {
		for _, dark := range []bool{false, true} {
			v := newChromeView(t, coloredLines(4000))
			var tokens []syntax.SemanticToken
			for line := range 4000 {
				tokens = append(tokens, syntax.SemanticToken{Line: uint32(line), StartChar: uint32(line % 4), Length: uint32(3 + line%9), Type: uint32(line % 3)})
			}
			if !v.SetSemantic(v.text, legend, tokens) {
				t.Fatal("the tokens were not taken")
			}
			// Not on whole points, so the edges are rounded to pixels.
			area := gfx.Rect{X: 10.3, Y: 7.6, Width: 803.4, Height: 411.7}
			look := Look{Dark: dark}
			for _, scroll := range []float32{0, 13.4, 5000.5, 31007.25, 1e9} {
				minimapBarsAsRectangles = false
				paintAt(v, area, scale, look)
				v.SetScrollOffset(0, scroll)
				canvas := paintAt(v, area, scale, look)
				var picture *gfx.Image
				for i, image := range canvas.Images() {
					if image.Bitmap.ID == v.mm.picture.id {
						picture = &canvas.Images()[i]
					}
				}
				if picture == nil || len(canvas.Images()) != 1 {
					t.Fatalf("scale %v: the minimap painted %d pictures", scale, len(canvas.Images()))
				}
				if !picture.HasClip {
					t.Fatal("the picture is not clipped to the minimap")
				}
				bitmap := picture.Bitmap
				left, top := int(math.Round(float64(picture.Bounds.X*scale))), int(math.Round(float64(picture.Bounds.Y*scale)))
				if float32(left)/scale != picture.Bounds.X || float32(bitmap.Width)/scale != picture.Bounds.Width {
					t.Fatalf("scale %v: the picture's pixels are not the screen's: %+v for %d pixels", scale, picture.Bounds, bitmap.Width)
				}

				minimapBarsAsRectangles = true
				plain := paintAt(v, area, scale, look)
				var bars []gfx.Rectangle
				for _, r := range plain.Rectangles() {
					if r.HasClip && r.ClipOf == picture.ClipOf {
						bars = append(bars, r)
					}
				}
				// The last rectangle in the minimap is its slider.
				bars = bars[:len(bars)-1]
				if len(bars) != len(v.mm.marks) || len(bars) < 500 {
					t.Fatalf("scale %v: %d rectangles for %d bars", scale, len(bars), len(v.mm.marks))
				}
				// The rectangles drawn over each other as a renderer draws them, in the
				// picture's pixels.
				want := make([]float32, bitmap.Width*bitmap.Height*4)
				for _, r := range bars {
					x0, x1 := int(math.Round(float64(r.Bounds.X*scale)))-left, int(math.Round(float64((r.Bounds.X+r.Bounds.Width)*scale)))-left
					y0, y1 := int(math.Round(float64(r.Bounds.Y*scale)))-top, int(math.Round(float64((r.Bounds.Y+r.Bounds.Height)*scale)))-top
					a := r.Color.Alpha
					source := [4]float32{r.Color.Blue * a, r.Color.Green * a, r.Color.Red * a, a}
					for y := max(y0, 0); y < min(y1, bitmap.Height); y++ {
						for x := max(x0, 0); x < min(x1, bitmap.Width); x++ {
							for c := range 4 {
								at := (y*bitmap.Width+x)*4 + c
								want[at] = source[c] + want[at]*(1-a)
							}
						}
					}
				}
				covered := 0
				for y := range bitmap.Height {
					for x := range bitmap.Width {
						for c := range 4 {
							got := float64(bitmap.Pix[y*bitmap.Stride+x*4+c])
							expected := float64(want[(y*bitmap.Width+x)*4+c]) * 255
							if math.Abs(got-expected) > 1 {
								t.Fatalf("scale %v, dark %t, scroll %v: pixel %d,%d channel %d is %v, and %v as rectangles", scale, dark, scroll, x, y, c, got, expected)
							}
						}
						if bitmap.Pix[y*bitmap.Stride+x*4+3] != 0 {
							covered++
						}
					}
				}
				if covered < 500 {
					t.Fatalf("scale %v: the picture covers %d pixels", scale, covered)
				}
			}
		}
	}
}

// A frame that changes nothing of the minimap paints the picture it had, so the window uploads
// nothing; one that scrolls draws it anew in the other buffer, and leaves the pixels of the
// frame before, which the window may still hold, as they were.
func TestMinimapPictureIsDrawnOnlyWhenItChanges(t *testing.T) {
	v := newChromeView(t, coloredLines(4000))
	area := gfx.Rect{Width: 800, Height: 400}
	paintAt(v, area, 2, Look{})
	first := v.mm.picture.bitmap
	held := bytes.Clone(first.Pix)
	paintAt(v, area, 2, Look{})
	if again := v.mm.picture.bitmap; again.Version != first.Version || &again.Pix[0] != &first.Pix[0] {
		t.Fatalf("an unchanged frame drew the picture again: version %d after %d", again.Version, first.Version)
	}
	for step := range 3 {
		v.SetScrollOffset(0, float32(4000*(step+1)))
		paintAt(v, area, 2, Look{})
		next := v.mm.picture.bitmap
		if next.Version == first.Version || next.ID != first.ID || &next.Pix[0] == &first.Pix[0] {
			t.Fatalf("step %d: the scrolled frame has version %d after %d, in the same buffer: %t", step, next.Version, first.Version, &next.Pix[0] == &first.Pix[0])
		}
		if !bytes.Equal(first.Pix, held) {
			t.Fatalf("step %d: the pixels of the frame before were drawn over", step)
		}
		first, held = next, bytes.Clone(next.Pix)
	}
	// A canvas that was not told the display's scale paints for the reference scale, and the
	// picture is made for that.
	canvas := paintIn(v, area)
	if images := canvas.Images(); len(images) != 1 || float32(images[0].Bitmap.Width) != images[0].Bounds.Width*canvas.PixelScale() {
		t.Fatalf("a canvas without a display scale has %d pictures", len(images))
	}
}

// An open tab keeps its view, so the views shown longest ago must give up the pixels of their
// minimap. A frame that was painted keeps what it shows, and the view draws the same picture
// under a newer version when it is shown again.
func TestOnlyRecentViewsKeepMinimapPixels(t *testing.T) {
	area := gfx.Rect{Width: 800, Height: 400}
	views := make([]*View, minimapPictureLimit+1)
	for i := range views {
		views[i] = newChromeView(t, coloredLines(400))
	}
	frame := paintAt(views[0], area, 2, Look{}).Images()[0].Bitmap
	shown := bytes.Clone(frame.Pix)
	if len(bytes.Trim(shown, "\x00")) == 0 {
		t.Fatal("the minimap painted no bar")
	}
	for _, v := range views[1:] {
		paintAt(v, area, 2, Look{})
	}
	first := views[0].mm.picture
	if first.pix[0] != nil || first.pix[1] != nil || first.bitmap.Pix != nil {
		t.Fatal("the view painted longest ago keeps its pixels")
	}
	for i, v := range views[1:] {
		if v.mm.picture.bitmap.Pix == nil {
			t.Fatalf("view %d lost its pixels within the limit", i+1)
		}
	}
	if !bytes.Equal(frame.Pix, shown) {
		t.Fatal("releasing the pixels changed a painted frame")
	}
	again := paintAt(views[0], area, 2, Look{}).Images()[0].Bitmap
	if !bytes.Equal(again.Pix, shown) || again.ID != frame.ID || again.Version == frame.Version {
		t.Fatalf("shown again: same pixels %v, id %x to %x, version %d to %d", bytes.Equal(again.Pix, shown), frame.ID, again.ID, frame.Version, again.Version)
	}
	last := views[len(views)-1]
	picture := last.mm.picture
	last.Close()
	if last.mm.picture != nil || picture.bitmap.Pix != nil || slices.Contains(minimapPictures.recent, picture) {
		t.Fatal("a closed view keeps its minimap picture")
	}
}
