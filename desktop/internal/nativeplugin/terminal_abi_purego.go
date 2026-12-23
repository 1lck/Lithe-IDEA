//go:build !cgo || terminal_purego || purego

package nativeplugin

import (
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/vivaui/viva/capi"
)

type terminalHost struct {
	size, abi           uint32
	binding             uint64
	selection           *byte
	length              uint32
	stream              *terminalStreamTable
	wake, emit, surface uintptr
	allowed, required   TerminalFeatures
}

type terminalStreamTable struct {
	size, abi           uint32
	read, write, resize uintptr
}

var (
	terminalWakeAddr  = sync.OnceValue(func() uintptr { return purego.NewCallback(terminalWake) })
	terminalEmitAddr  = sync.OnceValue(func() uintptr { return purego.NewCallback(terminalEmit) })
	terminalStreamABI = sync.OnceValue(func() terminalStreamTable {
		return terminalStreamTable{uint32(unsafe.Sizeof(terminalStreamTable{})), terminalABI,
			purego.NewCallback(terminalRead), purego.NewCallback(terminalWrite), purego.NewCallback(terminalResize)}
	})
)

func terminalCall(name string, fn uintptr, args ...uintptr) error {
	result, _, _ := purego.SyscallN(fn, args...)
	return terminalResult(name, TerminalStatus(result))
}

func (t *Terminal) callTerminalBind(slot *capi.Instance, stream bool) (terminalPlugin, error) {
	var pins runtime.Pinner
	defer pins.Unpin()
	host := terminalHost{
		size: uint32(unsafe.Sizeof(terminalHost{})), abi: terminalABI, binding: slot.Owner(),
		selection: &t.selection[0], length: uint32(len(t.selection)), wake: terminalWakeAddr(), emit: terminalEmitAddr(),
		allowed: t.allowed, required: t.required,
	}
	pins.Pin(host.selection)
	if stream {
		table := terminalStreamABI()
		host.stream = &table
		pins.Pin(host.stream)
	}
	var out terminalPlugin
	pins.Pin(&host)
	pins.Pin(&out)
	capacity := unsafe.Sizeof(out)
	if err := terminalCall("bind", t.module.terminalBind, slot.InstancePointer(), uintptr(unsafe.Pointer(&host)), capacity, uintptr(unsafe.Pointer(&out))); err != nil {
		return terminalPlugin{}, err
	}
	return out, nil
}

func (p terminalPlugin) start(instance uintptr, plan []byte) error {
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&plan[0])
	return terminalCall("start", p.startFn, instance, uintptr(unsafe.Pointer(&plan[0])), uintptr(len(plan)))
}

func terminalSetViewport(fn, instance uintptr, view terminalView) error {
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&view)
	return terminalCall("viewport", fn, instance, uintptr(unsafe.Pointer(&view)))
}

func terminalPump(fn, instance uintptr, events, budgetUS uint32) error {
	return terminalCall("pump", fn, instance, uintptr(events), uintptr(budgetUS))
}

func terminalBeginClose(fn, instance uintptr, reason uint32) error {
	return terminalCall("begin_close", fn, instance, uintptr(reason))
}

func terminalAction(op string, fn, instance uintptr) error {
	return terminalCall(op, fn, instance)
}

func terminalOutput(op string, fn, instance uintptr, buf []byte) (uint32, error) {
	var n uint32
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&buf[0])
	pins.Pin(&n)
	err := terminalCall(op, fn, instance, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))
	return n, err
}

func terminalPrefill(fn, instance uintptr, text string) error {
	data := []byte(text)
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&data[0])
	return terminalCall("prefill", fn, instance, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
}

type terminalSettingsHost struct {
	size, abi uint32
	binding   uint64
	update    uintptr
}

var terminalSettingsUpdateAddr = sync.OnceValue(func() uintptr { return purego.NewCallback(terminalSettingsUpdate) })

func (s *TerminalSettings) callTerminalSettingsBind(slot *capi.Instance) (terminalSettingsPlugin, error) {
	var pins runtime.Pinner
	defer pins.Unpin()
	host := terminalSettingsHost{
		size: uint32(unsafe.Sizeof(terminalSettingsHost{})), abi: terminalABI,
		binding: slot.Owner(), update: terminalSettingsUpdateAddr(),
	}
	var out terminalSettingsPlugin
	pins.Pin(&host)
	pins.Pin(&out)
	capacity := unsafe.Sizeof(out)
	if err := terminalCall("settings_bind", s.module.terminalSettingsBind, slot.InstancePointer(), uintptr(unsafe.Pointer(&host)), capacity, uintptr(unsafe.Pointer(&out))); err != nil {
		return terminalSettingsPlugin{}, err
	}
	return out, nil
}

func terminalConfigure(fn, instance uintptr, config []byte) error {
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&config[0])
	return terminalCall("configure", fn, instance, uintptr(unsafe.Pointer(&config[0])), uintptr(len(config)))
}

func terminalReadCaret(fn, instance uintptr) (terminalCaret, error) {
	out := terminalCaret{size: uint32(unsafe.Sizeof(terminalCaret{})), abi: terminalABI}
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&out)
	err := terminalCall("caret", fn, instance, uintptr(unsafe.Pointer(&out)))
	return out, err
}
