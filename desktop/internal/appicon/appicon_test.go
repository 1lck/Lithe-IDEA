package appicon

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/assets"
	"github.com/vivaui/viva/app/iconpng"
)

func TestWindowIcon(t *testing.T) {
	icon := Window()
	if icon.Size < 1 || icon.Size > 1024 {
		t.Fatalf("icon size = %d, want a value in 1..1024", icon.Size)
	}
	if got, want := len(icon.RGBA), icon.Size*icon.Size*4; got != want {
		t.Fatalf("RGBA length = %d, want %d for size %d", got, want, icon.Size)
	}
	if icon.Size < 512 {
		t.Fatalf("icon size = %d, want at least 512", icon.Size)
	}
}

func TestWelcomeIconIsRetainedAndPremultiplied(t *testing.T) {
	icon, again := Welcome(), Welcome()
	if icon.Width != 64 || icon.Height != 64 || icon.Stride != 64*4 || len(icon.Pix) != 64*64*4 {
		t.Fatalf("welcome icon has unexpected geometry: %dx%d stride %d, %d bytes", icon.Width, icon.Height, icon.Stride, len(icon.Pix))
	}
	if icon.ID == 0 || icon.ID != again.ID || &icon.Pix[0] != &again.Pix[0] {
		t.Fatal("welcome icon was not retained between calls")
	}
	if icon.Pix[3] != 0 || icon.Pix[(32*64+32)*4+3] == 0 {
		t.Fatal("welcome icon does not have transparent rounded corners and a visible center")
	}
	for i := 0; i < len(icon.Pix); i += 4 {
		alpha := icon.Pix[i+3]
		if icon.Pix[i] > alpha || icon.Pix[i+1] > alpha || icon.Pix[i+2] > alpha {
			t.Fatalf("pixel %d is not premultiplied", i/4)
		}
	}
}

// The welcome page's icon is shrunk from the window icon's pixels, so the picture is decoded
// once for both. It shows what shrinking the picture while decoding it shows.
func TestWelcomeIconMatchesThePictureDecodedAtItsSize(t *testing.T) {
	fitted, err := iconpng.DecodeFit(assets.Icon, welcomeSide)
	if err != nil {
		t.Fatal(err)
	}
	window := Window()
	if window.Size == welcomeSide || window.Size%welcomeSide != 0 {
		t.Fatalf("the picture is %d pixels, so it is not shrunk block by block to %d", window.Size, welcomeSide)
	}
	got := shrink(window, welcomeSide)
	if len(got) != len(fitted.RGBA) {
		t.Fatalf("the shrunk picture has %d bytes, want %d", len(got), len(fitted.RGBA))
	}
	for i := 0; i < len(got); i += 4 {
		// Colors are compared as they are drawn, weighed by alpha: the color of a pixel
		// that is all but transparent does not show.
		for channel := range 3 {
			drawn := int(got[i+channel]) * int(got[i+3]) / 255
			want := int(fitted.RGBA[i+channel]) * int(fitted.RGBA[i+3]) / 255
			if drawn-want > 2 || want-drawn > 2 {
				t.Fatalf("pixel %d channel %d is drawn as %d, want %d", i/4, channel, drawn, want)
			}
		}
		if alpha, want := int(got[i+3]), int(fitted.RGBA[i+3]); alpha-want > 2 || want-alpha > 2 {
			t.Fatalf("pixel %d has alpha %d, want %d", i/4, alpha, want)
		}
	}
}

// Preload only starts the decoding early: the icon is the one Window returns without it.
func TestPreloadDecodesTheIconWindowReturns(t *testing.T) {
	Preload()
	icon, again := Window(), Window()
	if icon.Size == 0 || &icon.RGBA[0] != &again.RGBA[0] {
		t.Fatal("the window icon was decoded more than once")
	}
}
