package bgra

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"slices"
	"testing"
)

func TestBitmapIsPremultipliedBGRAFromTheImageOrigin(t *testing.T) {
	whole := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	whole.SetNRGBA(1, 1, color.NRGBA{R: 255, G: 64, A: 128})
	whole.SetNRGBA(2, 1, color.NRGBA{B: 200, A: 255})
	// A part of an image whose bounds do not start at the origin.
	part := whole.SubImage(image.Rect(1, 1, 3, 2))
	bitmap := Bitmap(part, 42)
	if bitmap.Width != 2 || bitmap.Height != 1 || bitmap.Stride != 8 || bitmap.ID != 42 || bitmap.Version != 1 {
		t.Fatalf("bitmap = %dx%d stride %d id %d version %d", bitmap.Width, bitmap.Height, bitmap.Stride, bitmap.ID, bitmap.Version)
	}
	want := []byte{0, 32, 128, 128, 200, 0, 0, 255}
	if !bytes.Equal(bitmap.Pix, want) {
		t.Fatalf("pixels = %v, want %v", bitmap.Pix, want)
	}
}

func TestScalePremultipliesAndAveragesDown(t *testing.T) {
	offset := image.NewNRGBA(image.Rect(10, 10, 30, 20))
	for y := 10; y < 20; y++ {
		for x := 10; x < 30; x++ {
			offset.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	pix, width, height, err := Scale(offset, 256)
	if err != nil || width != 20 || height != 10 {
		t.Fatalf("small image = %d×%d, %v; want its own 20×10", width, height, err)
	}
	if got := pix[:4]; !slices.Equal(got, []byte{50, 100, 200, 255}) {
		t.Fatalf("first pixel = %v, want BGRA 50 100 200 255", got)
	}

	_, width, height, err = Scale(image.NewNRGBA(image.Rect(0, 0, 512, 100)), 256)
	if err != nil || width != 256 || height != 50 {
		t.Fatalf("wide image = %d×%d, %v; want 256×50", width, height, err)
	}

	halves := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	halves.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	halves.SetNRGBA(1, 0, color.NRGBA{B: 255, A: 255})
	pix, width, height, err = Scale(halves, 1)
	if err != nil || width != 1 || height != 1 || !slices.Equal(pix, []byte{127, 0, 127, 255}) {
		t.Fatalf("red and blue to one pixel = %v at %d×%d, %v; want their average", pix, width, height, err)
	}

	translucent := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	translucent.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 128})
	pix, _, _, err = Scale(translucent, 1)
	if err != nil || !slices.Equal(pix, []byte{0, 0, 128, 128}) {
		t.Fatalf("half-transparent red = %v, %v; want premultiplied 0 0 128 128", pix, err)
	}

	if _, _, _, err := Scale(image.NewNRGBA(image.Rectangle{}), 256); !errors.Is(err, image.ErrFormat) {
		t.Fatalf("empty image: %v, want image.ErrFormat", err)
	}
}
