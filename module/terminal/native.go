//go:build mottyplugin

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"runtime/cgo"
	"unicode/utf8"
	"unsafe"

	"github.com/vivaui/viva/gfx"
)

func main() {}

// Compile-time equality checks for the Go pump's wire constants.
var (
	_ [ok]byte       = [C.LITHE_TERM_OK]byte{}
	_ [later]byte    = [C.LITHE_TERM_LATER]byte{}
	_ [eof]byte      = [C.LITHE_TERM_EOF]byte{}
	_ [-invalid]byte = [-C.LITHE_TERM_INVALID]byte{}
	_ [-gone]byte    = [-C.LITHE_TERM_GONE]byte{}
	_ [-failed]byte  = [-C.LITHE_TERM_FAILED]byte{}
	_ [readable]byte = [C.LITHE_TERM_READABLE]byte{}
	_ [writable]byte = [C.LITHE_TERM_WRITABLE]byte{}
	_ [tick]byte     = [C.LITHE_TERM_TICK]byte{}
	_ [maxText]byte  = [C.LITHE_TERM_MAX_TEXT]byte{}
)

func span(p *C.uint8_t, n C.uint32_t) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(p)), n)
}

type nativeHost struct{ m *C.Motty }

func (h nativeHost) read(dst []byte) (int, int) {
	var n C.uint32_t
	rc := C.host_read(h.m, (*C.uint8_t)(unsafe.Pointer(&dst[0])), C.uint32_t(len(dst)), &n)
	return int(n), int(rc)
}

func (h nativeHost) write(data []byte) (int, int) {
	var n C.uint32_t
	rc := C.host_write(h.m, (*C.uint8_t)(unsafe.Pointer(&data[0])), C.uint32_t(len(data)), &n)
	return int(n), int(rc)
}

func (h nativeHost) resize(cols, rows, w, height int) int {
	return int(C.host_resize(h.m, C.uint32_t(cols), C.uint32_t(rows), C.uint32_t(w), C.uint32_t(height)))
}

func (h nativeHost) wake() { C.host_wake(h.m) }

func (h nativeHost) emit(event string) {
	C.host_emit(h.m, (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(event))), C.uint32_t(len(event)))
}

// The C cookie lives from open through destroy. Bind creates its handle only
// after validation, and stop revokes it after the last callback has drained.
type plugin struct {
	*session
	batch  nativeCanvas
	marked unsafe.Pointer // C-owned IME return buffer for the optional text ABI
}

func instance(m *C.Motty) *plugin {
	return cgo.Handle(m.handle).Value().(*plugin)
}

//export mottyBind
func mottyBind(m *C.Motty, data *C.uint8_t, n C.uint32_t) C.uintptr_t {
	if !matchesSelection(span(data, n)) {
		return 0
	}
	p := &plugin{session: newSession(nativeHost{m})}
	p.grid = C.MOTTY_GRID != 0
	return C.uintptr_t(cgo.NewHandle(p))
}

//export mottyStop
func mottyStop(m *C.Motty) {
	p := instance(m)
	p.stop()
	C.free(p.marked)
	cgo.Handle(m.handle).Delete()
}

//export mottyStart
func mottyStart(m *C.Motty, plan *C.uint8_t, n C.uint32_t) C.int32_t {
	if plan == nil || n != 2 {
		return invalid
	}
	return C.int32_t(instance(m).start(span(plan, n)))
}

//export mottyViewport
func mottyViewport(m *C.Motty, v *C.LitheViewportV1) C.int32_t {
	return C.int32_t(instance(m).viewport(viewport{
		width: int(v.width), height: int(v.height), widthPX: int(v.width_px), heightPX: int(v.height_px),
		visible: v.visible != 0, focused: v.focused != 0,
	}))
}

//export mottyPump
func mottyPump(m *C.Motty, events, budget C.uint32_t) C.int32_t {
	return C.int32_t(instance(m).pump(uint32(events), uint32(budget)))
}

//export mottyClose
func mottyClose(m *C.Motty) C.int32_t { return C.int32_t(instance(m).beginClose()) }

//export mottyClear
func mottyClear(m *C.Motty) C.int32_t { return C.int32_t(instance(m).clear()) }

//export mottyPrefill
func mottyPrefill(m *C.Motty, data *C.uint8_t, n C.uint32_t) C.int32_t {
	if n > maxText || (data == nil && n != 0) {
		return invalid
	}
	return C.int32_t(instance(m).prefill(span(data, n)))
}

//export mottySnapshot
func mottySnapshot(m *C.Motty, dst *C.uint8_t, capacity C.uint32_t, count *C.uint32_t) C.int32_t {
	if dst == nil || count == nil || capacity == 0 || capacity > maxText {
		return invalid
	}
	n, rc := instance(m).snapshot(span(dst, capacity))
	if rc == ok {
		*count = C.uint32_t(n)
	}
	return C.int32_t(rc)
}

func vivaString(str C.VivaStr) (string, bool) {
	if str.len > maxText || (str.data == nil && str.len != 0) {
		return "", false
	}
	text := C.GoStringN(str.data, C.int(str.len))
	return text, utf8.ValidString(text)
}

//export mottyKey
func mottyKey(m *C.Motty, code, mods C.uint32_t, str C.VivaStr, repeat, release C.int) C.int32_t {
	text, valid := vivaString(str)
	if !valid || code > 0xffff || mods > 0xf {
		return 0
	}
	e := gfx.KeyEvent{Key: gfx.Key(code), Modifiers: gfx.Modifiers(mods), Text: text,
		Repeat: repeat != 0, Release: release != 0}
	// Ordinary printable input belongs to the text service, not raw key events.
	if e.Key == gfx.KeyUnknown && e.Modifiers & ^gfx.ModifierShift == 0 {
		return 0
	}
	if instance(m).key(e) {
		return 1
	}
	return 0
}

//export mottyDraw
func mottyDraw(m *C.Motty, ctx C.VivaCtx) C.VivaStatus {
	s := instance(m)
	if !s.view.visible || s.closing {
		return C.VIVA_OK
	}
	layers := len(s.prepare().layers)
	return C.declare_canvas(m, ctx, C.float(s.view.width), C.float(s.view.height), C.uint32_t(layers))
}

type nativeCanvas struct {
	ops    []C.PaintOp
	data   []byte
	lines  []C.MottyLine
	spans  []C.MottySpan
	before int // rects preceding the grid, excluding the cursor
}

func (c *nativeCanvas) gridLine(item uint64, y, width int, runs []run, data []byte) int {
	if len(c.lines) == 0 {
		c.before = len(c.ops)
	}
	c.lines = append(c.lines, C.MottyLine{item: C.uint64_t(item), y: C.float(y), width: C.float(width),
		bytes: C.uint32_t(len(data)), spans: C.uint32_t(len(runs))})
	c.data = append(c.data, data...)
	for _, r := range runs {
		span := C.MottySpan{column: C.uint16_t(r.left), bytes: C.uint16_t(r.end - r.start),
			cells: C.uint16_t(r.right - r.left), flags: C.uint8_t(r.flags), color: literal(r.color)}
		if r.bold {
			span.bold = 1
		}
		if r.dim {
			span.color.a = 153
		}
		c.spans = append(c.spans, span)
	}
	return 0
}

func literal(c rgb) C.VivaColor {
	return C.VivaColor{r: C.uint8_t(c[0]), g: C.uint8_t(c[1]), b: C.uint8_t(c[2]), a: 255, token: C.VIVA_COLOR_LITERAL}
}

func (c *nativeCanvas) rect(x, y, w, h int, color rgb) int {
	c.ops = append(c.ops, C.PaintOp{x: C.float(x), y: C.float(y), w: C.float(w), h: C.float(h), color: literal(color)})
	return 0
}

func (c *nativeCanvas) text(x, y, w int, color rgb, bold bool, data []byte) int {
	var weight C.float
	if bold {
		weight = 0.4
	}
	c.ops = append(c.ops, C.PaintOp{x: C.float(x), y: C.float(y), w: C.float(w), h: cellHeight,
		weight: weight, color: literal(color), offset: C.uint32_t(len(c.data)), len: C.uint32_t(len(data))})
	c.data = append(c.data, data...)
	return 0
}

//export mottyPaint
func mottyPaint(m *C.Motty, ctx C.VivaCtx, width, height C.float, layer C.uint32_t) C.VivaStatus {
	p := instance(m)
	if !p.view.visible || p.closing || int(layer) >= len(p.frame.layers) {
		return C.VIVA_OK
	}
	// One synchronous Go -> C call per layer. All borrowed slices contain
	// scalar values only; the bridge assembles Viva's nested pointers.
	c := &p.batch
	c.ops, c.data = c.ops[:0], c.data[:0]
	c.lines, c.spans, c.before = c.lines[:0], c.spans[:0], 0
	if rc := p.paintLayer(c, int(width), int(height), int(layer)); rc != 0 {
		return C.VivaStatus(rc)
	}
	return C.paint_layer(m, ctx, unsafe.SliceData(c.ops), C.uint32_t(len(c.ops)),
		(*C.char)(unsafe.Pointer(unsafe.SliceData(c.data))), unsafe.SliceData(c.lines), C.uint32_t(len(c.lines)),
		unsafe.SliceData(c.spans), C.uint32_t(len(c.spans)), C.uint32_t(c.before), cellWidth, cellHeight)
}
