//go:build cgo && !terminal_purego && !purego

package nativeplugin

/*
#include "lithe_native_terminal.h"

typedef struct {
    int32_t status;
    LitheTerminalPluginV1 plugin;
} TerminalBindResult;

typedef struct {
    int32_t status;
    uint32_t count;
} TerminalOutputResult;

typedef struct {
    int32_t status;
    LitheTerminalSettingsPluginV1 plugin;
} TerminalSettingsBindResult;

TerminalBindResult lithe_go_terminal_bind(uintptr_t fn, uintptr_t instance, uint64_t binding,
    const uint8_t *selection, uint32_t len, int stream, uint32_t allowed, uint32_t required);
TerminalSettingsBindResult lithe_go_terminal_settings_bind(uintptr_t fn, uintptr_t instance, uint64_t binding);
int32_t lithe_go_terminal_settings_configure(uintptr_t fn, uintptr_t instance, const uint8_t *data, uint32_t len);
int32_t lithe_go_terminal_input(uintptr_t fn, uintptr_t instance, const uint8_t *data, uint32_t len);
int32_t lithe_go_terminal_viewport(uintptr_t fn, uintptr_t instance, LitheViewportV1 view);
int32_t lithe_go_terminal_pump(uintptr_t fn, uintptr_t instance, uint32_t events, uint32_t budget_us);
int32_t lithe_go_terminal_caret(uintptr_t fn, uintptr_t instance, LitheTerminalCaretV1 *out);
int32_t lithe_go_terminal_begin_close(uintptr_t fn, uintptr_t instance, uint32_t reason);
int32_t lithe_go_terminal_action(uintptr_t fn, uintptr_t instance);
TerminalOutputResult lithe_go_terminal_output(uintptr_t fn, uintptr_t instance, uint8_t *dst, uint32_t capacity);
*/
import "C"

import (
	"unsafe"

	"github.com/vivaui/viva/capi"
)

// Only byte storage is borrowed from Go, pinned by cgo for the call. The
// instance and function addresses are native; binding is an integer token.
func (t *Terminal) callTerminalBind(slot *capi.Instance, stream bool) (terminalPlugin, error) {
	var hasStream C.int
	if stream {
		hasStream = 1
	}
	result := C.lithe_go_terminal_bind(C.uintptr_t(t.module.terminalBind), C.uintptr_t(slot.InstancePointer()), C.uint64_t(slot.Owner()),
		(*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(t.selection))), C.uint32_t(len(t.selection)), hasStream, C.uint32_t(t.allowed), C.uint32_t(t.required))
	if err := terminalResult("bind", TerminalStatus(result.status)); err != nil {
		return terminalPlugin{}, err
	}
	p := result.plugin
	out := terminalPlugin{
		size: uint32(p.size), abi: uint32(p.abi), features: uint64(p.features),
		startFn: uintptr(unsafe.Pointer(p.start)), viewportFn: uintptr(unsafe.Pointer(p.viewport)),
		pump: uintptr(unsafe.Pointer(p.pump)), beginClose: uintptr(unsafe.Pointer(p.begin_close)),
	}
	// Go must not hold a pointer read from beyond the table the plugin filled in.
	if uintptr(p.size) >= unsafe.Offsetof(p.configure) {
		out.extras = (*terminalExtras)(unsafe.Pointer(p.extras))
	}
	if p.size == C.sizeof_LitheTerminalPluginV1 {
		out.configureFn, out.caretFn = uintptr(unsafe.Pointer(p.configure)), uintptr(unsafe.Pointer(p.caret))
	}
	return out, nil
}

func (p terminalPlugin) start(instance uintptr, plan []byte) error {
	rc := C.lithe_go_terminal_input(C.uintptr_t(p.startFn), C.uintptr_t(instance),
		(*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(plan))), C.uint32_t(len(plan)))
	return terminalResult("start", TerminalStatus(rc))
}

func terminalSetViewport(fn, instance uintptr, v terminalView) error {
	rc := C.lithe_go_terminal_viewport(C.uintptr_t(fn), C.uintptr_t(instance), C.LitheViewportV1{
		size: C.sizeof_LitheViewportV1, abi: C.LITHE_TERM_ABI,
		width: C.uint32_t(v.width), height: C.uint32_t(v.height), visible: C.uint32_t(v.visible),
		width_px: C.uint32_t(v.widthPX), height_px: C.uint32_t(v.heightPX), focused: C.uint32_t(v.focused),
		scale: C.float(v.scale), origin_x: C.float(v.originX), origin_y: C.float(v.originY),
	})
	return terminalResult("viewport", TerminalStatus(rc))
}

func terminalPump(fn, instance uintptr, events, budgetUS uint32) error {
	rc := C.lithe_go_terminal_pump(C.uintptr_t(fn), C.uintptr_t(instance), C.uint32_t(events), C.uint32_t(budgetUS))
	return terminalResult("pump", TerminalStatus(rc))
}

func terminalBeginClose(fn, instance uintptr, reason uint32) error {
	rc := C.lithe_go_terminal_begin_close(C.uintptr_t(fn), C.uintptr_t(instance), C.uint32_t(reason))
	return terminalResult("begin_close", TerminalStatus(rc))
}

func terminalAction(op string, fn, instance uintptr) error {
	return terminalResult(op, TerminalStatus(C.lithe_go_terminal_action(C.uintptr_t(fn), C.uintptr_t(instance))))
}

func terminalOutput(op string, fn, instance uintptr, buf []byte) (uint32, error) {
	result := C.lithe_go_terminal_output(C.uintptr_t(fn), C.uintptr_t(instance),
		(*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(buf))), C.uint32_t(len(buf)))
	return uint32(result.count), terminalResult(op, TerminalStatus(result.status))
}

func terminalPrefill(fn, instance uintptr, text string) error {
	rc := C.lithe_go_terminal_input(C.uintptr_t(fn), C.uintptr_t(instance),
		(*C.uint8_t)(unsafe.Pointer(unsafe.StringData(text))), C.uint32_t(len(text)))
	return terminalResult("prefill", TerminalStatus(rc))
}

// Export only fixed-width C values and borrowed buffers. The shared callback
// path acquires the owner before accessing data and clones retained events.

//export goLitheTerminalWake
func goLitheTerminalWake(owner C.uint64_t) C.int32_t {
	return C.int32_t(terminalWake(uint64(owner)))
}

//export goLitheTerminalEmit
func goLitheTerminalEmit(owner C.uint64_t, data *C.uint8_t, size C.uint32_t) C.int32_t {
	return C.int32_t(terminalEmit(uint64(owner), (*byte)(unsafe.Pointer(data)), uint32(size)))
}

//export goLitheTerminalRead
func goLitheTerminalRead(owner C.uint64_t, data *C.uint8_t, size C.uint32_t, n *C.uint32_t) C.int32_t {
	return C.int32_t(terminalRead(uint64(owner), (*byte)(unsafe.Pointer(data)), uint32(size), (*uint32)(unsafe.Pointer(n))))
}

//export goLitheTerminalWrite
func goLitheTerminalWrite(owner C.uint64_t, data *C.uint8_t, size C.uint32_t, n *C.uint32_t) C.int32_t {
	return C.int32_t(terminalWrite(uint64(owner), (*byte)(unsafe.Pointer(data)), uint32(size), (*uint32)(unsafe.Pointer(n))))
}

//export goLitheTerminalResize
func goLitheTerminalResize(owner C.uint64_t, cols, rows, width, height C.uint32_t) C.int32_t {
	return C.int32_t(terminalResize(uint64(owner), uint32(cols), uint32(rows), uint32(width), uint32(height)))
}

func (s *TerminalSettings) callTerminalSettingsBind(slot *capi.Instance) (terminalSettingsPlugin, error) {
	result := C.lithe_go_terminal_settings_bind(C.uintptr_t(s.module.terminalSettingsBind),
		C.uintptr_t(slot.InstancePointer()), C.uint64_t(slot.Owner()))
	if err := terminalResult("settings_bind", TerminalStatus(result.status)); err != nil {
		return terminalSettingsPlugin{}, err
	}
	p := result.plugin
	return terminalSettingsPlugin{
		size:      uint32(p.size),
		abi:       uint32(p.abi),
		configure: uintptr(unsafe.Pointer(p.configure)),
	}, nil
}

func terminalConfigure(fn, instance uintptr, config []byte) error {
	rc := C.lithe_go_terminal_settings_configure(C.uintptr_t(fn), C.uintptr_t(instance),
		(*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(config))), C.uint32_t(len(config)))
	return terminalResult("configure", TerminalStatus(rc))
}

func terminalReadCaret(fn, instance uintptr) (terminalCaret, error) {
	out := C.LitheTerminalCaretV1{size: C.sizeof_LitheTerminalCaretV1, abi: C.LITHE_TERM_ABI}
	rc := C.lithe_go_terminal_caret(C.uintptr_t(fn), C.uintptr_t(instance), &out)
	return terminalCaret{x: float32(out.x), y: float32(out.y), width: float32(out.width), height: float32(out.height)},
		terminalResult("caret", TerminalStatus(rc))
}

//export goLitheTerminalSettingsUpdate
func goLitheTerminalSettingsUpdate(owner C.uint64_t, data *C.uint8_t, size C.uint32_t) C.int32_t {
	return C.int32_t(terminalSettingsUpdate(uint64(owner), (*byte)(unsafe.Pointer(data)), uint32(size)))
}
