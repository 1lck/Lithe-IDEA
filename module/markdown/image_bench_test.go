package main

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func BenchmarkMarkdownImageThumbnail(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	for i := range img.Pix {
		img.Pix[i] = byte(i)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		b.Fatal(err)
	}
	data := buf.Bytes()
	if bmp := decodeImageBytes(data, 112); bmp.Width != 112 || bmp.Stride != 224*4 {
		b.Fatal("unexpected thumbnail size")
	}
	b.ReportAllocs()
	for b.Loop() {
		decodeImageBytes(data, 112)
	}
}
