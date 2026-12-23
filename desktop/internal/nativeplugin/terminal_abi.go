package nativeplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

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

// Viva #147 (66bccd57ddb3) exposes its table only after calling open. Require
// the same const VivaPlugin as a data export, named with the lowercase SHA-256
// of capi/viva.h. Build numbers alone have covered incompatible layouts. This
// is a compatibility check on approved code, not a substitute for trust.
const terminalVivaSymbol = "lithe_native_terminal_viva_v1_2d2aecb2bae0d71a8657feda4a51298832290fc41cacc7e893e793ed0fddfd13"

type terminalVivaPlugin struct {
	major, minor, size, build uint32
	features                  uint64
	draw, stop, destroy       uintptr
}

func (m module) checkTerminalViva() error {
	return m.checkTerminalVivaWith(m.terminalBind)
}

func (m module) checkTerminalVivaWith(bind uintptr) error {
	addr, err := symbol(m.handle, terminalVivaSymbol)
	if err != nil || addr == 0 || addr%unsafe.Alignof(terminalVivaPlugin{}) != 0 {
		return ErrTerminalViva
	}
	sizes, err := capi.ABISizes()
	if err != nil || uintptr(sizes[1]) != unsafe.Sizeof(terminalVivaPlugin{}) {
		return ErrTerminalViva
	}
	// Never borrow a descriptor or entry from a dependency or forwarded DLL.
	end := addr + uintptr(sizes[1]) - 1
	if end < addr || !m.ownsSymbols(addr, end, m.open, bind) {
		return ErrTerminalViva
	}
	// The loader never unmaps this native address. Inspect the fixed header
	// before the remaining fields; no plugin function runs during preflight.
	table := *(**terminalVivaPlugin)(unsafe.Pointer(&addr))
	if table.major != 1 || table.minor != 1 || table.size != sizes[1] || table.build != 2 ||
		table.features&^capi.HostFeatures() != 0 || table.draw == 0 || table.stop == 0 || table.destroy == 0 {
		return ErrTerminalViva
	}
	// capi.Mount independently validates the actual open result before it
	// activates the instance. No terminal callbacks are bound until then.
	return nil
}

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

type terminalPlugin struct {
	size, abi                             uint32
	features                              uint64
	startFn, viewportFn, pump, beginClose uintptr
	extras                                *terminalExtras
	configureFn, caretFn                  uintptr
}

type terminalCaret struct {
	size, abi           uint32
	x, y, width, height float32
}

type terminalExtras struct {
	size, abi                            uint32
	find, copy, clear, snapshot, prefill uintptr
}

type terminalView struct {
	size, width, height, visible    uint32
	abi, widthPX, heightPX, focused uint32
	scale, originX, originY         float32
}

var terminalOwners sync.Map // one capi.Owner per mount, never re-enabled

// TerminalCallError keeps retry, EOF and failure distinguishable without
// parsing diagnostics. It never contains a plan, event or terminal bytes.
type TerminalCallError struct {
	Operation string
	Status    TerminalStatus
}

func (e *TerminalCallError) Error() string {
	return fmt.Sprintf("nativeplugin: terminal %s returned %d", e.Operation, e.Status)
}

func terminalResult(name string, status TerminalStatus) error {
	if status != TerminalOK {
		return &TerminalCallError{Operation: name, Status: status}
	}
	return nil
}

func (t *Terminal) bindTerminal(slot *capi.Instance) (terminalPlugin, terminalExtras, error) {
	want := TerminalFeatures(terminalManaged)
	if t.callbacks.stream.Read != nil {
		want = terminalStream
	}
	out, err := t.callTerminalBind(slot, want == terminalStream)
	if err != nil {
		return terminalPlugin{}, terminalExtras{}, err
	}
	// Never inspect an optional slot of a table that ends before it.
	size := uintptr(out.size)
	if size != unsafe.Sizeof(out) {
		out.configureFn, out.caretFn = 0, 0
	}
	if (size != unsafe.Offsetof(out.extras) && size != unsafe.Offsetof(out.configureFn) && size != unsafe.Sizeof(out)) || out.abi != terminalABI ||
		out.startFn == 0 || out.viewportFn == 0 || out.pump == 0 || out.beginClose == 0 {
		return terminalPlugin{}, terminalExtras{}, errors.New("nativeplugin: invalid terminal function table")
	}
	advertised, needs := TerminalFeatures(out.features), TerminalFeatures(out.features>>32)
	if advertised&(terminalStream|terminalManaged) != want || needs&^(advertised&(terminalKnownFeatures|want)) != 0 {
		return terminalPlugin{}, terminalExtras{}, errors.New("nativeplugin: unsupported terminal feature requirements")
	}
	var extra terminalExtras
	if size > unsafe.Offsetof(out.extras) && out.extras != nil {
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

func (p terminalPlugin) viewport(instance uintptr, v TerminalViewport) error {
	view := terminalView{size: uint32(unsafe.Sizeof(terminalView{})), abi: terminalABI,
		width: v.Width, height: v.Height, widthPX: v.WidthPX, heightPX: v.HeightPX,
		scale: v.Scale, originX: v.OriginX, originY: v.OriginY}
	if v.Visible {
		view.visible = 1
	}
	if v.Focused {
		view.focused = 1
	}
	return terminalSetViewport(p.viewportFn, instance, view)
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

type terminalSettingsPlugin struct {
	size, abi uint32
	configure uintptr
}

var terminalSettingsOwners sync.Map // one capi.Owner per mount, never re-enabled

type terminalSettingsCallbacks struct {
	ctx      context.Context
	slot     *capi.Instance
	update   func(json.RawMessage) TerminalStatus
	revoked  atomic.Bool
	inFlight atomic.Int64
}

func (cb *terminalSettingsCallbacks) revoke() bool {
	cb.revoked.Store(true)
	return cb.inFlight.Load() == 0
}

func acquireTerminalSettings(owner uint64) *terminalSettingsCallbacks {
	v, ok := terminalSettingsOwners.Load(owner)
	if !ok {
		return nil
	}
	cb := v.(*terminalSettingsCallbacks)
	cb.inFlight.Add(1)
	if cb.revoked.Load() || cb.ctx.Err() != nil || !cb.slot.Active() {
		cb.inFlight.Add(-1)
		return nil
	}
	return cb
}

func terminalSettingsUpdate(owner uint64, data *byte, size uint32) uintptr {
	cb := acquireTerminalSettings(owner)
	if cb == nil {
		return TerminalGone.word()
	}
	defer cb.inFlight.Add(-1)
	if data == nil || size == 0 || size > maxParams {
		return TerminalInvalid.word()
	}
	patch := unsafe.Slice(data, size)
	if !terminalObject(patch) {
		return TerminalInvalid.word()
	}
	return cb.update(bytes.Clone(patch)).word()
}

func (s *TerminalSettings) bindTerminalSettings(slot *capi.Instance) (terminalSettingsPlugin, error) {
	out, err := s.callTerminalSettingsBind(slot)
	if err != nil {
		return terminalSettingsPlugin{}, err
	}
	if out.size != uint32(unsafe.Sizeof(out)) || out.abi != terminalABI || out.configure == 0 {
		return terminalSettingsPlugin{}, errors.New("nativeplugin: invalid terminal settings function table")
	}
	return out, nil
}
