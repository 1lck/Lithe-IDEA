//go:build mottyplugin

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"runtime/cgo"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/vivaui/viva/gfx"
)

func main() {}

// Compile-time equality checks for the Go pump's wire constants.
var (
	_ [ok]byte                     = [C.LITHE_TERM_OK]byte{}
	_ [later]byte                  = [C.LITHE_TERM_LATER]byte{}
	_ [eof]byte                    = [C.LITHE_TERM_EOF]byte{}
	_ [-invalid]byte               = [-C.LITHE_TERM_INVALID]byte{}
	_ [-gone]byte                  = [-C.LITHE_TERM_GONE]byte{}
	_ [-failed]byte                = [-C.LITHE_TERM_FAILED]byte{}
	_ [readable]byte               = [C.LITHE_TERM_READABLE]byte{}
	_ [writable]byte               = [C.LITHE_TERM_WRITABLE]byte{}
	_ [tick]byte                   = [C.LITHE_TERM_TICK]byte{}
	_ [maxText]byte                = [C.LITHE_TERM_MAX_TEXT]byte{}
	_ [pointerDown]byte            = [C.VIVA_POINTER_DOWN]byte{}
	_ [pointerMove]byte            = [C.VIVA_POINTER_MOVE]byte{}
	_ [pointerUp]byte              = [C.VIVA_POINTER_UP]byte{}
	_ [pointerExit]byte            = [C.VIVA_POINTER_EXIT]byte{}
	_ [pointerButtonNone]byte      = [C.VIVA_POINTER_BUTTON_NONE]byte{}
	_ [pointerButtonPrimary]byte   = [C.VIVA_POINTER_BUTTON_PRIMARY]byte{}
	_ [pointerButtonSecondary]byte = [C.VIVA_POINTER_BUTTON_SECONDARY]byte{}
	_ [pointerButtonMiddle]byte    = [C.VIVA_POINTER_BUTTON_MIDDLE]byte{}
	_ [pointerCaptured]byte        = [C.VIVA_POINTER_CAPTURED]byte{}
	_ [pointerOnSurface]byte       = [C.VIVA_POINTER_ON_SURFACE]byte{}
	_ [scrollPrecise]byte          = [C.VIVA_SCROLL_PRECISE]byte{}
	_ [cursorDefault]byte          = [C.VIVA_CURSOR_DEFAULT]byte{}
	_ [cursorText]byte             = [C.VIVA_CURSOR_TEXT]byte{}
	_ [cursorHand]byte             = [C.VIVA_CURSOR_HAND]byte{}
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
	return C.uintptr_t(cgo.NewHandle(&plugin{session: newSession(nativeHost{m})}))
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

//export mottyConfigure
func mottyConfigure(m *C.Motty, data *C.uint8_t, n C.uint32_t) C.int32_t {
	return C.int32_t(instance(m).configure(span(data, n)))
}

//export mottyCaret
func mottyCaret(m *C.Motty, x, y, width, height *C.float) C.int32_t {
	r, rc := instance(m).caret()
	*x, *y, *width, *height = C.float(r.x), C.float(r.y), C.float(r.w), C.float(r.h)
	return C.int32_t(rc)
}

//export mottyViewport
func mottyViewport(m *C.Motty, v *C.LitheViewportV1) C.int32_t {
	return C.int32_t(instance(m).viewport(viewport{
		width: int(v.width), height: int(v.height), widthPX: int(v.width_px), heightPX: int(v.height_px),
		originX: float32(v.origin_x), originY: float32(v.origin_y),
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

//export mottyCopy
func mottyCopy(m *C.Motty, dst *C.uint8_t, capacity C.uint32_t, count *C.uint32_t) C.int32_t {
	if dst == nil || count == nil || capacity == 0 || capacity > maxText {
		return invalid
	}
	n, rc := instance(m).copySelection(span(dst, capacity))
	if rc == ok {
		*count = C.uint32_t(n)
	}
	return C.int32_t(rc)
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

//export mottyPointer
func mottyPointer(m *C.Motty, kind, button, mods, flags, clicks C.uint32_t, x, y C.float) C.int32_t {
	if mods > 0xf {
		return 0
	}
	if instance(m).pointer(pointerEvent{
		kind:       uint32(kind),
		button:     uint32(button),
		modifiers:  gfx.Modifiers(mods),
		flags:      uint32(flags),
		clickCount: uint32(clicks),
		x:          float32(x),
		y:          float32(y),
	}) {
		return 1
	}
	return 0
}

//export mottyScroll
func mottyScroll(m *C.Motty, mods, flags C.uint32_t, x, y, dx, dy, pages C.float) C.int32_t {
	if mods > 0xf {
		return 0
	}
	if instance(m).scroll(scrollEvent{
		modifiers: gfx.Modifiers(mods),
		flags:     uint32(flags),
		x:         float32(x),
		y:         float32(y),
		deltaX:    float32(dx),
		deltaY:    float32(dy),
		pages:     float32(pages),
	}) {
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
	return C.declare_canvas(m, ctx, C.float(s.view.width), C.float(s.view.height), C.uint32_t(layers), C.uint32_t(s.cursorShape()), boolU8(s.look.optionAsMeta))
}

type nativeCanvas struct {
	ops    []C.PaintOp
	data   []byte
	lines  []C.MottyLine
	spans  []C.MottySpan
	before int           // rects preceding the grid, excluding what lies over it
	next   time.Duration // the frame to ask for, 0 for none
}

func (c *nativeCanvas) gridLine(item uint64, x, y, width float32, runs []run, data []byte) int {
	if len(c.lines) == 0 {
		c.before = len(c.ops)
	}
	c.lines = append(c.lines, C.MottyLine{item: C.uint64_t(item), x: C.float(x), y: C.float(y), width: C.float(width),
		bytes: C.uint32_t(len(data)), spans: C.uint32_t(len(runs))})
	c.data = append(c.data, data...)
	for _, r := range runs {
		c.spans = append(c.spans, C.MottySpan{column: C.uint16_t(r.left), bytes: C.uint16_t(r.end - r.start),
			cells: C.uint16_t(r.right - r.left), flags: C.uint8_t(r.flags), bold: boolU8(r.bold), color: literal(r.color)})
	}
	return 0
}

func literal(c rgba) C.VivaColor {
	return C.VivaColor{r: C.uint8_t(c[0]), g: C.uint8_t(c[1]), b: C.uint8_t(c[2]), a: C.uint8_t(c[3]), token: C.VIVA_COLOR_LITERAL}
}

func (c *nativeCanvas) rect(r pixelRect, color rgba) int {
	c.ops = append(c.ops, C.PaintOp{x: C.float(r.x), y: C.float(r.y), w: C.float(r.w), h: C.float(r.h), color: literal(color)})
	return 0
}

func (c *nativeCanvas) frameIn(delay time.Duration) int {
	c.next = delay
	return 0
}

//export mottyPaint
func mottyPaint(m *C.Motty, ctx C.VivaCtx, width, height C.float, layer, flags C.uint32_t, now C.int64_t) C.VivaStatus {
	p := instance(m)
	if !p.view.visible || p.closing || int(layer) >= len(p.frame.layers) {
		return C.VIVA_OK
	}
	// One synchronous Go -> C call per layer. All borrowed slices contain
	// scalar values only; the bridge assembles Viva's nested pointers.
	c := &p.batch
	*c = nativeCanvas{ops: c.ops[:0], data: c.data[:0], lines: c.lines[:0], spans: c.spans[:0]}
	at := moment{now: time.Duration(now),
		still: flags&C.VIVA_PAINT_FLAG_REDUCE_MOTION != 0 || flags&C.VIVA_PAINT_FLAG_HAS_CLOCK == 0}
	if rc := p.paintLayer(c, at, float32(width), float32(height), int(layer)); rc != 0 {
		return C.VivaStatus(rc)
	}
	l := &p.frame.look
	font := C.MottyFont{face: C.uint32_t(l.face), size: C.float(l.size),
		weight: C.float(l.strokeWeight(false)), bold: C.float(l.strokeWeight(true)),
		cell_width: C.float(l.cellW), cell_height: C.float(l.cellH)}
	return C.paint_layer(m, ctx, unsafe.SliceData(c.ops), C.uint32_t(len(c.ops)),
		(*C.char)(unsafe.Pointer(unsafe.SliceData(c.data))), unsafe.SliceData(c.lines), C.uint32_t(len(c.lines)),
		unsafe.SliceData(c.spans), C.uint32_t(len(c.spans)), C.uint32_t(c.before), font, C.int64_t(c.next))
}

func settingsInstance(m *C.Motty) *settingsSession {
	return cgo.Handle(m.handle).Value().(*settingsSession)
}

//export mottySettingsBind
func mottySettingsBind(m *C.Motty) C.uintptr_t {
	return C.uintptr_t(cgo.NewHandle(newSettingsSession()))
}

//export mottySettingsStop
func mottySettingsStop(m *C.Motty) {
	cgo.Handle(m.handle).Delete()
}

//export mottySettingsConfigure
func mottySettingsConfigure(m *C.Motty, data *C.uint8_t, n C.uint32_t) C.int32_t {
	return C.int32_t(settingsInstance(m).configure(span(data, n)))
}

func settingsColorOrToken(rgba [4]uint8, fallback C.uint32_t) C.VivaColor {
	if rgba[3] == 0 {
		return C.VivaColor{token: fallback}
	}
	return C.VivaColor{r: C.uint8_t(rgba[0]), g: C.uint8_t(rgba[1]), b: C.uint8_t(rgba[2]), a: C.uint8_t(rgba[3]), token: C.VIVA_COLOR_LITERAL}
}

func boolU8(v bool) C.uint8_t {
	if v {
		return 1
	}
	return 0
}

//export mottySettingsDraw
func mottySettingsDraw(m *C.Motty, ctx C.VivaCtx) C.VivaStatus {
	s := settingsInstance(m)
	var buf []byte
	addSpan := func(text string) C.SettingsSpan {
		off := C.uint32_t(len(buf))
		buf = append(buf, text...)
		return C.SettingsSpan{offset: off, len: C.uint32_t(len(text))}
	}
	_, shellLabels, shellIndex := s.shellOptions()
	// Keep the Go/C boundary pointer-free: one span table, ordered by field.
	fc := &s.cfg.fontSettings
	opts := make([]C.SettingsSpan, 0, len(shellLabels)+len(fc.FontFamilies)+len(sizeLabels)+1+len(spacingLabels))
	for _, label := range shellLabels {
		opts = append(opts, addSpan(label))
	}
	familyIndex := 0
	if len(fc.FontFamilies) > 0 {
		for i, family := range fc.FontFamilies {
			label := family
			if family == fc.Font.Family {
				familyIndex = i
				if fc.FontMissingLabel != "" {
					label = fc.FontMissingLabel
				}
			}
			if i == 0 {
				label = fc.FontAutoLabel
			}
			opts = append(opts, addSpan(label))
		}
		for _, label := range sizeLabels {
			opts = append(opts, addSpan(label))
		}
		opts = append(opts, addSpan(fc.FontSpacingAutoLabel))
		for _, label := range spacingLabels {
			opts = append(opts, addSpan(label))
		}
	}
	l := &s.cfg.Labels
	sb := &s.cfg.Scrollback
	beh := &s.cfg.Behavior
	// The provider outline uses the settings source-badge palette, not the action accent.
	badge := C.VivaColor{r: 0x9a, g: 0x67, b: 0x00, a: 255}
	if s.cfg.Dark {
		badge = C.VivaColor{r: 0xd2, g: 0x99, b: 0x22, a: 255}
	}
	model := C.SettingsModel{
		font_title: addSpan(l.FontTitle), font_help: addSpan(l.FontHelp),
		font_family: addSpan(l.FontFamily), font_size: addSpan(l.FontSize),
		font_weight: addSpan(l.FontWeight), font_weight_help: addSpan(l.FontWeightHelp),
		font_spacing: addSpan(l.FontSpacing), font_ligatures: addSpan(l.FontLigatures),
		font_ligatures_help: addSpan(l.FontLigaturesHelp), font_previous: addSpan(l.FontPrevious), font_next: addSpan(l.FontNext),
		weight_text: addSpan(s.weightField.text), weight_sync: boolU8(s.weightField.syncText),
		family_count: C.uint32_t(len(fc.FontFamilies)), size_count: C.uint32_t(len(sizeLabels)), spacing_count: C.uint32_t(1 + len(spacingLabels)),
		family_index: C.int32_t(familyIndex), size_index: C.int32_t(fc.Font.Size - minFontSize), spacing_index: C.int32_t(spacingIndex(fc.Font.LineSpacing)),
		fonts_loaded: boolU8(fc.FontsLoaded), font_has_previous: boolU8(fc.FontPage > 0), font_has_next: boolU8(fc.FontPage+1 < fc.FontPages), ligatures_on: boolU8(fc.Font.Ligatures),
		badge_color:            badge,
		title:                  addSpan(s.cfg.Title),
		badge:                  addSpan(s.cfg.Badge),
		shell_title:            addSpan(l.DefaultShellTitle),
		shell_help:             addSpan(l.DefaultShellHelp),
		shell_label:            addSpan(l.DefaultShellLabel),
		behavior_title:         addSpan(l.BehaviorTitle),
		shell_integration:      addSpan(l.ShellIntegration),
		shell_integration_help: addSpan(l.ShellIntegrationHelp),
		click_move:             addSpan(l.ClickMove),
		click_move_help:        addSpan(l.ClickMoveHelp),
		option_as_meta:         addSpan(l.OptionAsMeta),
		option_as_meta_help:    addSpan(l.OptionAsMetaHelp),
		ctrl_v_paste:           addSpan(l.CtrlVPaste),
		ctrl_v_paste_help:      addSpan(l.CtrlVPasteHelp),
		word_wrap:              addSpan(l.WordWrap),
		word_wrap_help:         addSpan(l.WordWrapHelp),
		scrollback_title:       addSpan(l.ScrollbackTitle),
		scrollback_help:        addSpan(l.ScrollbackHelp),
		scrollback_lines:       addSpan(l.ScrollbackLines),
		scrollback_less:        addSpan(l.ScrollbackLess),
		scrollback_more:        addSpan(l.ScrollbackMore),
		scrollback_default:     addSpan(l.ScrollbackDefault),
		scrollback_text:        addSpan(s.scrollbackText),
		cursor_title:           addSpan(l.CursorTitle),
		cursor_help:            addSpan(l.CursorHelp),
		cursor_shape_label:     addSpan(l.CursorShape),
		cursor_shape_opts:      [3]C.SettingsSpan{addSpan(l.CursorShapeBlock), addSpan(l.CursorShapeBar), addSpan(l.CursorShapeUnderline)},
		cursor_thickness_label: addSpan(l.CursorThickness),
		cursor_thickness_opts:  [3]C.SettingsSpan{addSpan(l.CursorThin), addSpan(l.CursorNormal), addSpan(l.CursorThick)},
		text_color:             settingsColorOrToken(s.cfg.Colors.Text, C.VIVA_COLOR_FOREGROUND),
		muted_color:            settingsColorOrToken(s.cfg.Colors.Muted, C.VIVA_COLOR_MUTED_FOREGROUND),
		card_color:             settingsColorOrToken(s.cfg.Colors.Card, C.VIVA_COLOR_CARD),
		line_color:             settingsColorOrToken(s.cfg.Colors.Line, C.VIVA_COLOR_BORDER),
		accent_color:           settingsColorOrToken(s.cfg.Colors.Accent, C.VIVA_COLOR_ACCENT),
		shell_index:            C.int32_t(shellIndex),
		cursor_shape_index:     C.int32_t(cursorShapeIndex(s.cfg.Cursor.Shape)),
		cursor_thickness_index: C.int32_t(cursorThicknessIndex(s.cfg.Cursor.Thickness)),
		shells_loaded:          boolU8(s.cfg.ShellsLoaded),
		shell_integration_on:   boolU8(!beh.DisableShellIntegration),
		click_move_on:          boolU8(!beh.DisableClickMove),
		option_as_meta_offered: boolU8(s.cfg.OptionAsMetaOffered),
		option_as_meta_on:      boolU8(beh.OptionAsMeta),
		ctrl_v_offered:         boolU8(s.cfg.CtrlVOffered),
		ctrl_v_on:              boolU8(!beh.CtrlVSendsToProgram),
		word_wrap_on:           boolU8(!beh.DisableWordWrap),
		scrollback_can_less:    boolU8(sb.Value > sb.Min),
		scrollback_can_more:    boolU8(sb.Value < sb.Max),
		scrollback_can_default: boolU8(sb.Value != sb.Default),
		scrollback_sync_text:   boolU8(s.scrollbackSyncText),
	}
	if len(buf) == 0 {
		buf = append(buf, 0)
	}
	var events C.SettingsEvents
	var textBuf [64]byte
	var textLen C.uint32_t
	rc := C.declare_settings(m, ctx, &model,
		(*C.char)(unsafe.Pointer(unsafe.SliceData(buf))), C.uint32_t(len(buf)),
		unsafe.SliceData(opts), C.uint32_t(len(opts)), C.uint32_t(len(shellLabels)),
		&events, (*C.char)(unsafe.Pointer(&textBuf[0])), C.uint32_t(len(textBuf)), &textLen)
	if rc != C.VIVA_OK {
		return rc
	}
	ev := settingsEventState{
		fontEvents: fontEvents{
			familyChanged: events.family_changed != 0, familyIndex: int(events.family_index), pageDelta: int(events.font_page_delta),
			sizeChanged: events.size_changed != 0, sizeIndex: int(events.size_index),
			spacingChanged: events.spacing_changed != 0, spacingIndex: int(events.spacing_index),
			ligaturesChanged: events.ligatures_changed != 0, ligaturesOn: events.ligatures_on != 0,
			weightChanged: events.weight_changed != 0, weightFocused: events.weight_focused != 0, weightSubmitted: events.weight_submitted != 0,
			weight: C.GoStringN(&events.weight[0], C.int(events.weight_len)),
		},
		shellChanged:             events.shell_changed != 0,
		shellIndex:               int(events.shell_index),
		shellIntegrationChanged:  events.shell_integration_changed != 0,
		shellIntegrationOn:       events.shell_integration_on != 0,
		clickMoveChanged:         events.click_move_changed != 0,
		clickMoveOn:              events.click_move_on != 0,
		optionAsMetaChanged:      events.option_as_meta_changed != 0,
		optionAsMetaOn:           events.option_as_meta_on != 0,
		ctrlVChanged:             events.ctrl_v_changed != 0,
		ctrlVOn:                  events.ctrl_v_on != 0,
		wordWrapChanged:          events.word_wrap_changed != 0,
		wordWrapOn:               events.word_wrap_on != 0,
		scrollbackLessClicked:    events.scrollback_less_clicked != 0,
		scrollbackMoreClicked:    events.scrollback_more_clicked != 0,
		scrollbackDefaultClicked: events.scrollback_default_clicked != 0,
		scrollbackTextChanged:    events.scrollback_text_changed != 0,
		scrollbackTextSubmitted:  events.scrollback_text_submitted != 0,
		scrollbackTextFocused:    events.scrollback_text_focused != 0,
		scrollbackText:           string(textBuf[:textLen]),
		cursorShapeChanged:       events.cursor_shape_changed != 0,
		cursorShapeIndex:         int(events.cursor_shape_index),
		cursorThicknessChanged:   events.cursor_thickness_changed != 0,
		cursorThicknessIndex:     int(events.cursor_thickness_index),
	}
	if patch := s.applyEvents(ev); len(patch) > 0 {
		C.host_settings_update(m, (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(patch))), C.uint32_t(len(patch)))
	}
	return C.VIVA_OK
}
