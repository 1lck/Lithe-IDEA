package nativeplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/vivaui/viva/capi"
)

// Mirror lithe_native_terminal.h. Only pinned, call-scoped spans and tables
// cross into C. Callback addresses are process-wide, never Go closures or
// pointers to a Terminal, its stream or its context.
const (
	terminalABI     = 1
	terminalStream  = 1
	terminalManaged = 2
	maxTerminalIO   = 256 << 10
)

type TerminalStatus int32

const (
	TerminalOK          TerminalStatus = 0
	TerminalLater       TerminalStatus = 1
	TerminalEOF         TerminalStatus = 2
	TerminalInvalid     TerminalStatus = -1
	TerminalGone        TerminalStatus = -2
	TerminalUnsupported TerminalStatus = -3
	TerminalFailed      TerminalStatus = -4
)

// A Windows callback must return one machine word. C reads its low int32.
func (s TerminalStatus) word() uintptr { return uintptr(uint32(s)) }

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

type terminalPlugin struct {
	size, abi                             uint32
	features                              uint64
	startFn, viewportFn, pump, beginClose uintptr
	extras                                *terminalExtras
}

type terminalExtras struct {
	size, abi                            uint32
	find, copy, clear, snapshot, prefill uintptr
}

type terminalView struct {
	size, width, height, visible    uint32
	abi, widthPX, heightPX, focused uint32
	scale                           float32
}

var (
	terminalOwners    sync.Map // one capi.Owner per mount, never re-enabled
	terminalWakeAddr  = sync.OnceValue(func() uintptr { return purego.NewCallback(terminalWake) })
	terminalEmitAddr  = sync.OnceValue(func() uintptr { return purego.NewCallback(terminalEmit) })
	terminalStreamABI = sync.OnceValue(func() terminalStreamTable {
		return terminalStreamTable{uint32(unsafe.Sizeof(terminalStreamTable{})), terminalABI,
			purego.NewCallback(terminalRead), purego.NewCallback(terminalWrite), purego.NewCallback(terminalResize)}
	})
)

// TerminalCallError keeps retry, EOF and failure distinguishable without
// parsing diagnostics. It never contains a plan, event or terminal bytes.
type TerminalCallError struct {
	Operation string
	Status    TerminalStatus
}

func (e *TerminalCallError) Error() string {
	return fmt.Sprintf("nativeplugin: terminal %s returned %d", e.Operation, e.Status)
}

func terminalCall(name string, fn uintptr, args ...uintptr) error {
	result, _, _ := purego.SyscallN(fn, args...)
	if status := TerminalStatus(result); status != TerminalOK {
		return &TerminalCallError{Operation: name, Status: status}
	}
	return nil
}

func (t *Terminal) bindTerminal(slot *capi.Instance) (terminalPlugin, terminalExtras, error) {
	var pins runtime.Pinner
	defer pins.Unpin()
	host := terminalHost{
		size: uint32(unsafe.Sizeof(terminalHost{})), abi: terminalABI, binding: slot.Owner(),
		selection: &t.selection[0], length: uint32(len(t.selection)), wake: terminalWakeAddr(), emit: terminalEmitAddr(),
		allowed: t.allowed, required: t.required,
	}
	pins.Pin(host.selection)
	want := TerminalFeatures(terminalManaged)
	if t.callbacks.stream.Read != nil {
		table := terminalStreamABI()
		host.stream = &table
		pins.Pin(host.stream)
		want = terminalStream
	}
	var out terminalPlugin
	pins.Pin(&host)
	pins.Pin(&out)
	capacity := unsafe.Sizeof(out)
	if err := terminalCall("bind", t.module.terminalBind, slot.InstancePointer(), uintptr(unsafe.Pointer(&host)), capacity, uintptr(unsafe.Pointer(&out))); err != nil {
		return terminalPlugin{}, terminalExtras{}, err
	}
	// Never inspect the optional pointer of a prefix-only table.
	if (out.size != uint32(unsafe.Offsetof(out.extras)) && out.size != uint32(capacity)) || out.abi != terminalABI ||
		out.startFn == 0 || out.viewportFn == 0 || out.pump == 0 || out.beginClose == 0 {
		return terminalPlugin{}, terminalExtras{}, errors.New("nativeplugin: invalid terminal function table")
	}
	advertised, needs := TerminalFeatures(out.features), TerminalFeatures(out.features>>32)
	if advertised&(terminalStream|terminalManaged) != want || needs&^(advertised&(terminalKnownFeatures|want)) != 0 {
		return terminalPlugin{}, terminalExtras{}, errors.New("nativeplugin: unsupported terminal feature requirements")
	}
	var extra terminalExtras
	if out.size == uint32(capacity) && out.extras != nil {
		if out.extras.size != uint32(unsafe.Sizeof(extra)) || out.extras.abi != terminalABI {
			return terminalPlugin{}, terminalExtras{}, errors.New("nativeplugin: invalid terminal extras table")
		}
		extra = *out.extras
	}
	out.extras = nil
	if advertised&TerminalFind != 0 && t.module.find != 0 {
		extra.find = t.module.find
	}
	if (extra.find != 0) != (advertised&TerminalFind != 0) ||
		(extra.copy != 0) != (advertised&TerminalCopy != 0) ||
		(extra.clear != 0) != (advertised&TerminalClear != 0) ||
		(extra.snapshot != 0) != (advertised&TerminalRetainedText != 0) ||
		(extra.prefill != 0) != (advertised&TerminalRetainedText != 0) {
		return terminalPlugin{}, terminalExtras{}, errors.New("nativeplugin: terminal features disagree with extras")
	}
	return out, extra, nil
}

func (p terminalPlugin) start(instance uintptr, plan []byte) error {
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&plan[0])
	return terminalCall("start", p.startFn, instance, uintptr(unsafe.Pointer(&plan[0])), uintptr(len(plan)))
}

func (p terminalPlugin) viewport(instance uintptr, v TerminalViewport) error {
	view := terminalView{size: uint32(unsafe.Sizeof(terminalView{})), abi: terminalABI,
		width: v.Width, height: v.Height, widthPX: v.WidthPX, heightPX: v.HeightPX, scale: v.Scale}
	if v.Visible {
		view.visible = 1
	}
	if v.Focused {
		view.focused = 1
	}
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&view)
	return terminalCall("viewport", p.viewportFn, instance, uintptr(unsafe.Pointer(&view)))
}

type terminalCallbacks struct {
	ctx          context.Context
	slot         *capi.Instance
	wake         func()
	emit         func(json.RawMessage) TerminalStatus
	stream       TerminalStream
	wakePending  atomic.Bool
	readProgress atomic.Bool
	started      atomic.Bool
	draining     atomic.Bool
	revoked      atomic.Bool
	inFlight     atomic.Int64
}

// Delete the owner first. A racing lookup either observes revocation before
// borrowing plugin memory, or keeps Close from destroying it. Never wait for
// a worker on the UI thread.
func (cb *terminalCallbacks) revoke() bool {
	cb.revoked.Store(true)
	return cb.inFlight.Load() == 0
}

func acquireTerminal(owner uint64) *terminalCallbacks {
	v, ok := terminalOwners.Load(owner)
	if !ok {
		return nil
	}
	cb := v.(*terminalCallbacks)
	cb.inFlight.Add(1)
	if cb.revoked.Load() || cb.ctx.Err() != nil || !cb.slot.Active() {
		cb.inFlight.Add(-1)
		return nil
	}
	return cb
}

func terminalWake(owner uint64) uintptr {
	cb := acquireTerminal(owner)
	if cb == nil {
		return TerminalGone.word()
	}
	defer cb.inFlight.Add(-1)
	// Both host.wake and Viva's slot.Wake can arrive on a worker. Never
	// reenter the instance or take the UI lock here.
	if cb.wakePending.CompareAndSwap(false, true) {
		cb.wake()
	}
	return TerminalOK.word()
}

func terminalEmit(owner uint64, data *byte, size uint32) uintptr {
	cb := acquireTerminal(owner)
	if cb == nil {
		return TerminalGone.word()
	}
	defer cb.inFlight.Add(-1)
	if data == nil || size == 0 || size > maxParams {
		return TerminalInvalid.word()
	}
	event := unsafe.Slice(data, size)
	if !terminalObject(event) {
		return TerminalInvalid.word()
	}
	return cb.emit(bytes.Clone(event)).word()
}

func terminalRead(owner uint64, data *byte, size uint32, n *uint32) uintptr {
	return terminalTransfer(owner, data, size, n, false)
}

func terminalWrite(owner uint64, data *byte, size uint32, n *uint32) uintptr {
	return terminalTransfer(owner, data, size, n, true)
}

func terminalTransfer(owner uint64, data *byte, size uint32, n *uint32, write bool) uintptr {
	if n == nil {
		return TerminalInvalid.word()
	}
	*n = 0
	cb := acquireTerminal(owner)
	if cb == nil {
		return TerminalGone.word()
	}
	defer cb.inFlight.Add(-1)
	if !cb.started.Load() {
		return TerminalGone.word()
	}
	transfer := cb.stream.Read
	if write {
		if cb.draining.Load() {
			return TerminalGone.word()
		}
		transfer = cb.stream.Write
	}
	if transfer == nil {
		return TerminalUnsupported.word()
	}
	if data == nil || size == 0 || size > maxTerminalIO {
		return TerminalInvalid.word()
	}
	count, status := transfer(unsafe.Slice(data, size))
	if count < 0 || count > int(size) || count != 0 && status != TerminalOK {
		return TerminalFailed.word()
	}
	if count == 0 && status == TerminalOK {
		return TerminalLater.word()
	}
	if !write && count > 0 {
		cb.readProgress.Store(true)
	}
	*n = uint32(count)
	return status.word()
}

func terminalResize(owner uint64, cols, rows, width, height uint32) uintptr {
	cb := acquireTerminal(owner)
	if cb == nil {
		return TerminalGone.word()
	}
	defer cb.inFlight.Add(-1)
	if cb.draining.Load() {
		return TerminalGone.word()
	}
	if cb.stream.Resize == nil {
		return TerminalUnsupported.word()
	}
	if cols == 0 || rows == 0 || width == 0 || height == 0 {
		return TerminalInvalid.word()
	}
	return cb.stream.Resize(cols, rows, width, height).word()
}
