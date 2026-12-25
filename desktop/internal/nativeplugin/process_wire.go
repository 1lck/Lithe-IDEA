//go:build cgo

package nativeplugin

import (
	"encoding/binary"
	"errors"
	"math"

	"github.com/vivaui/viva/gfx"
)

var errProcessMessage = errors.New("nativeplugin: the plugin's process sent an invalid message")

// wireReader reads the numbers of a message. Reading past the end yields zeros and
// marks the message bad, so callers check once.
type wireReader struct {
	data []byte
	at   int
	bad  bool
}

func (r *wireReader) take(n int) []byte {
	if n < 0 || n > len(r.data)-r.at {
		r.bad, r.at = true, len(r.data)
		return nil
	}
	r.at += n
	return r.data[r.at-n : r.at]
}

func (r *wireReader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.NativeEndian.Uint32(b)
	}
	return 0
}

func (r *wireReader) u64() uint64 {
	if b := r.take(8); b != nil {
		return binary.NativeEndian.Uint64(b)
	}
	return 0
}

func (r *wireReader) f32() float32 {
	f := math.Float32frombits(r.u32())
	if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
		r.bad = true
		return 0
	}
	return f
}

func (r *wireReader) rest() []byte { return r.take(len(r.data) - r.at) }

func (r *wireReader) rect() gfx.Rect {
	rect := gfx.Rect{X: r.f32(), Y: r.f32(), Width: r.f32(), Height: r.f32()}
	if !(rect.Width >= 0 && rect.Width <= 1e6 && rect.Height >= 0 && rect.Height <= 1e6) {
		r.bad = true
	}
	return rect
}

func (r *wireReader) color() gfx.Color {
	b := r.take(4)
	if b == nil {
		return gfx.Color{}
	}
	return gfx.RGBA(b[0], b[1], b[2], float32(b[3])/255)
}

func appendWords(b []byte, words ...uint32) []byte {
	for _, w := range words {
		b = binary.NativeEndian.AppendUint32(b, w)
	}
	return b
}

func appendFloats(b []byte, floats ...float32) []byte {
	for _, f := range floats {
		b = binary.NativeEndian.AppendUint32(b, math.Float32bits(f))
	}
	return b
}

func wireBits(flags ...bool) uint32 {
	var bits uint32
	for i, on := range flags {
		if on {
			bits |= 1 << i
		}
	}
	return bits
}

// appendMessage is a whole message that wants no answer.
func appendMessage(b []byte, kind uint32, body []byte) []byte {
	return append(appendWords(b, kind, uint32(len(body)), 0, 0), body...)
}
