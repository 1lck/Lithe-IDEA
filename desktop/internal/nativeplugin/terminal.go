package nativeplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
)

// TerminalOptions describes a single already approved variant and generation.
// The caller must verify installation, authorization and native load consent
// before OpenTerminal: OS loading itself can run library initializers.
// Wake and Emit must be worker-safe, nonblocking and only enqueue work for this
// generation, never call back into Terminal. Emit owns its copy on return.
// Wake is coalesced: schedule a pump turn (even while hidden or draining)
// before the next visible frame. Discard queued work for retired owners.
type TerminalOptions struct {
	Package, Library, SHA256, PluginID string
	Selection                          TerminalSelection
	// ResolveAndOpenTerminal supplies the first two masks from Core's row
	// and the request. Admission must grant features explicitly; a grant
	// alone cannot add features to a row. Direct callers supply all three.
	SelectedFeatures, RequiredFeatures TerminalFeatures
	GrantedFeatures                    TerminalFeatures
	Stream                             *TerminalStream
	Wake                               func()
	Emit                               func(json.RawMessage) TerminalStatus
	// Execution decides which terminal ResolveAndOpenTerminal opens. Only a
	// stream terminal can be Isolated.
	Execution Execution
}

// OpenedTerminal is a terminal wherever its library runs. After opening, all
// methods belong to the UI thread, except Close before Mount.
type OpenedTerminal interface {
	Mount() error
	Configure(json.RawMessage) error
	Viewport(TerminalViewport) error
	Start(json.RawMessage) error
	Pump(events, budgetUS uint32) error
	View() error
	Caret() (gfx.Rect, error)
	Features() TerminalFeatures
	Prefill(string) error
	Snapshot(limit int) (string, error)
	Find() error
	Copy(limit int) (string, error)
	Clear() error
	BeginClose(reason uint32) error
	Close() error
}

// TerminalRestartedError reports a library that crashed or hung and runs again. The
// session goes on: Pump returns it once, for the log.
type TerminalRestartedError struct{ Err error }

func (e *TerminalRestartedError) Error() string {
	return "nativeplugin: restarted the terminal: " + e.Err.Error()
}
func (e *TerminalRestartedError) Unwrap() error { return e.Err }

// No execution parameters or environment are part of negotiation.
type TerminalSelection struct {
	Provider string `json:"provider"`
	Variant  string `json:"variant"`
	Session  string `json:"session"` // stream or managed
	Surface  string `json:"surface"` // canvas only
}

// TerminalStream is the selected session's nonblocking endpoint, not a PTY
// factory. Buffers are borrowed until return; Write must not mutate its input.
// Return progress with OK, then EOF or Later on a subsequent call.
type TerminalStream struct {
	Read   func([]byte) (int, TerminalStatus)
	Write  func([]byte) (int, TerminalStatus)
	Resize func(cols, rows, widthPX, heightPX uint32) TerminalStatus
}

type TerminalViewport struct {
	Width, Height, WidthPX, HeightPX uint32
	Scale, OriginX, OriginY          float32
	Visible, Focused                 bool
}

func (v TerminalViewport) valid() bool {
	finite := func(n float32) bool { return !math.IsNaN(float64(n)) && !math.IsInf(float64(n), 0) }
	return v.Scale > 0 && finite(v.Scale) && finite(v.OriginX) && finite(v.OriginY) && (v.Visible || !v.Focused) &&
		(!v.Visible || v.Width != 0 && v.Height != 0 && v.WidthPX != 0 && v.HeightPX != 0)
}

const (
	TerminalReadable uint32 = 1 << iota
	TerminalWritable
	TerminalTick
)

var (
	ErrTerminalEntry = errors.New("nativeplugin: missing lithe_native_terminal_bind_v1")
	ErrTerminalViva  = errors.New("nativeplugin: missing or incompatible terminal Viva descriptor")
	ErrTerminalBusy  = errors.New("nativeplugin: terminal call in progress; retry later")
	errTerminalState = errors.New("nativeplugin: invalid terminal lifecycle state")

	errTerminalViewport = errors.New("nativeplugin: invalid terminal viewport")
)

// Terminal owns one Viva instance. After OpenTerminal all operations are
// serialized on the UI thread, except disposal before Mount. Never copy it.
type Terminal struct {
	mu        sync.Mutex
	module    module
	selection []byte
	callbacks *terminalCallbacks
	slot      *capi.Instance
	plugin    terminalPlugin
	extras    terminalExtras
	allowed   TerminalFeatures
	required  TerminalFeatures
	viewport  TerminalViewport
	closing   bool
	closed    bool
}

// negotiation checks the approved row before any of its code is loaded and
// returns the features the library may use and what it is told about the row.
func (o *TerminalOptions) negotiation() (TerminalFeatures, []byte, error) {
	for _, id := range []string{o.PluginID, o.Selection.Provider, o.Selection.Variant} {
		if len(id) > maxParams || !utf8.ValidString(id) || strings.TrimSpace(id) == "" || strings.ContainsRune(id, 0) {
			return 0, nil, errors.New("nativeplugin: invalid terminal identity")
		}
	}
	if o.Selection.Surface != "canvas" {
		return 0, nil, errors.New("nativeplugin: unsupported terminal surface")
	}
	allowed := o.SelectedFeatures & o.GrantedFeatures & terminalKnownFeatures
	if o.RequiredFeatures&^allowed != 0 {
		return 0, nil, errors.New("nativeplugin: required terminal feature unknown, undeclared or denied")
	}
	if o.Wake == nil || o.Emit == nil {
		return 0, nil, errors.New("nativeplugin: missing terminal callbacks")
	}
	switch o.Selection.Session {
	case "stream":
		if o.Stream == nil || o.Stream.Read == nil || o.Stream.Write == nil || o.Stream.Resize == nil {
			return 0, nil, errors.New("nativeplugin: incomplete terminal stream")
		}
	case "managed":
		if o.Stream != nil {
			return 0, nil, errors.New("nativeplugin: managed terminal cannot receive a stream")
		}
	default:
		return 0, nil, errors.New("nativeplugin: unsupported terminal session")
	}
	selection, err := json.Marshal(o.Selection)
	if err != nil || len(selection) > maxParams {
		return 0, nil, errors.New("nativeplugin: invalid terminal selection")
	}
	return allowed, selection, nil
}

// OpenTerminal verifies and maps the approved library off the UI thread. It
// does not mount, start, or grant the regular native backend bridge. Always Close.
func OpenTerminal(ctx context.Context, o TerminalOptions) (*Terminal, error) {
	allowed, selection, err := o.negotiation()
	if err != nil {
		return nil, err
	}
	cb := &terminalCallbacks{ctx: ctx, wake: o.Wake, emit: o.Emit}
	if o.Stream != nil {
		cb.stream = *o.Stream
	}
	// Core refuses a terminal provider that declares native dependencies, so a terminal surface
	// never stages any: the entry library is the only verified image it loads.
	m, err := load(ctx, Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256, Execution: o.Execution})
	if err != nil {
		return nil, fmt.Errorf("nativeplugin: %s: %w", o.PluginID, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.terminalBind == 0 {
		return nil, ErrTerminalEntry
	}
	if err := m.checkTerminalViva(); err != nil {
		return nil, err
	}
	return &Terminal{module: m, selection: selection, callbacks: cb, allowed: allowed, required: o.RequiredFeatures}, nil
}

// Mount binds while hidden, without a page, a drawing context or a launch.
func (t *Terminal) Mount() error {
	if !t.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer t.mu.Unlock()
	if t.closed || t.slot != nil || t.callbacks == nil {
		return errTerminalState
	}
	cb := t.callbacks
	if err := cb.ctx.Err(); err != nil {
		return errors.Join(err, t.closeLocked())
	}
	slot, err := mount(t.module.open)
	if err != nil {
		return errors.Join(err, t.closeLocked())
	}
	t.slot = slot
	cb.slot = slot
	owner := slot.Owner()
	slot.Wake = func() { terminalWake(owner) }
	plugin, extras, err := t.bindTerminal(slot)
	t.selection = nil
	if err != nil {
		return errors.Join(err, t.closeLocked())
	}
	t.plugin, t.extras = plugin, extras
	// Even a valid binding can offer less than the selected row. Retire it
	// without publishing the owner or sending a launch plan.
	actual := TerminalFeatures(plugin.features) & t.allowed
	needs := TerminalFeatures(plugin.features>>32) &^ (terminalStream | terminalManaged)
	if (t.required|needs)&^actual != 0 {
		return errors.Join(errors.New("nativeplugin: required terminal feature unavailable at bind"), t.closeLocked())
	}
	terminalOwners.Store(owner, cb)
	if err := cb.ctx.Err(); err != nil {
		return errors.Join(err, t.closeLocked())
	}
	return nil
}

func (t *Terminal) enter() error {
	if !t.mu.TryLock() {
		return ErrTerminalBusy
	}
	if t.closed || t.slot == nil || !t.slot.Active() {
		t.mu.Unlock()
		return errTerminalState
	}
	if err := t.callbacks.ctx.Err(); err != nil {
		t.mu.Unlock()
		return err
	}
	return nil
}

func terminalObject(data []byte) bool {
	return len(data) <= maxParams && utf8.Valid(data) && json.Valid(data) && bytes.TrimSpace(data)[0] == '{'
}

// Start submits one approved managed plan. Stream launches belong to the
// transport; pass nil or {}. Acceptance is not evidence of process startup.
func (t *Terminal) Start(plan json.RawMessage) error {
	if err := t.enter(); err != nil {
		return err
	}
	defer t.mu.Unlock()
	if t.callbacks.started.Load() || t.closing {
		return errTerminalState
	}
	if t.callbacks.stream.Read != nil {
		if plan != nil && !bytes.Equal(plan, []byte("{}")) {
			return errors.New("nativeplugin: stream cannot receive a launch plan")
		}
		plan = []byte("{}")
	}
	if !terminalObject(plan) {
		return errors.New("nativeplugin: invalid terminal plan")
	}
	// Allow synchronous stream I/O from start, but not from a pre-launch
	// viewport. Even a rejected call may have side effects. Never retry it.
	t.callbacks.started.Store(true)
	if err := t.plugin.start(t.slot.InstancePointer(), plan); err != nil {
		return errors.Join(err, t.closeLocked())
	}
	t.invalidate()
	return nil
}

// Configure hands over one complete set of appearance and behavior values, in
// the shape the ABI header describes. A plugin that has no use for them leaves
// the slot empty and answers TerminalUnsupported.
func (t *Terminal) Configure(config json.RawMessage) error {
	if err := t.enter(); err != nil {
		return err
	}
	defer t.mu.Unlock()
	if t.closing {
		return errTerminalState
	}
	if !terminalObject(config) {
		return errors.New("nativeplugin: invalid terminal configuration")
	}
	if t.plugin.configureFn == 0 {
		return &TerminalCallError{Operation: "configure", Status: TerminalUnsupported}
	}
	if err := terminalConfigure(t.plugin.configureFn, t.slot.InstancePointer(), config); err != nil {
		return err
	}
	t.invalidate()
	return nil
}

// Caret is where an input method composes, relative to the content's top left.
// A plugin that draws the composition itself leaves the slot empty and answers
// TerminalUnsupported.
func (t *Terminal) Caret() (gfx.Rect, error) {
	if err := t.enter(); err != nil {
		return gfx.Rect{}, err
	}
	defer t.mu.Unlock()
	if t.closing {
		return gfx.Rect{}, errTerminalState
	}
	if t.plugin.caretFn == 0 {
		return gfx.Rect{}, &TerminalCallError{Operation: "caret", Status: TerminalUnsupported}
	}
	c, err := terminalReadCaret(t.plugin.caretFn, t.slot.InstancePointer())
	if err != nil {
		return gfx.Rect{}, err
	}
	for _, n := range []float32{c.x, c.y, c.width, c.height} {
		if math.IsNaN(float64(n)) || math.IsInf(float64(n), 0) {
			return gfx.Rect{}, errors.New("nativeplugin: invalid terminal caret")
		}
	}
	return gfx.Rect{X: c.x, Y: c.y, Width: c.width, Height: c.height}, nil
}

func (t *Terminal) Viewport(v TerminalViewport) error {
	if err := t.enter(); err != nil {
		return err
	}
	defer t.mu.Unlock()
	if t.closing {
		return errTerminalState
	}
	if !v.valid() {
		return errTerminalViewport
	}
	if err := t.plugin.viewport(t.slot.InstancePointer(), v); err != nil {
		return err
	}
	if t.viewport != v {
		t.viewport = v
		t.invalidate()
	}
	return nil
}

// Only the UI thread changes the memo key. Showing a hidden terminal always
// invalidates, so hidden output and drain work need no redraws.
func (t *Terminal) invalidate() {
	if t.viewport.Visible && !t.closing {
		t.slot.Invalidate()
	}
}

// A wake can mean new pixels or a request to continue pumping. Keep the
// notification latched through Invalidate (which itself calls slot.Wake),
// then rearm BEFORE entering the plugin, even for a hidden pump. A worker
// arriving after the reset schedules another turn instead of losing it.
func (t *Terminal) consumeWake() {
	if t.callbacks.wakePending.Load() {
		t.invalidate()
		t.callbacks.wakePending.Store(false)
	}
}

// Pump runs without a draw context, including while hidden or draining.
func (t *Terminal) Pump(events, budgetUS uint32) error {
	if err := t.enter(); err != nil {
		return err
	}
	defer t.mu.Unlock()
	if !t.callbacks.started.Load() && !t.closing {
		return errTerminalState
	}
	allowed := TerminalTick
	if t.callbacks.stream.Read != nil {
		allowed |= TerminalReadable | TerminalWritable
	}
	if events == 0 || events & ^allowed != 0 || budgetUS == 0 {
		return errors.New("nativeplugin: unsupported terminal pump events or budget")
	}
	t.consumeWake()
	t.callbacks.readProgress.Store(false)
	err := terminalPump(t.plugin.pump, t.slot.InstancePointer(), events, budgetUS)
	// Providers may consume output on a continuation tick without waking
	// again. Neither readiness alone nor writing replies implies new pixels.
	if t.callbacks.readProgress.Load() {
		t.invalidate()
	}
	return err
}

// View declares the visible Viva canvas; it never mounts or starts a session.
func (t *Terminal) View() error {
	if err := t.enter(); err != nil {
		return err
	}
	defer t.mu.Unlock()
	if t.closing {
		return errTerminalState
	}
	if t.viewport.Visible {
		t.consumeWake()
		t.slot.View()
		if !t.slot.Active() {
			return errors.Join(errors.New("nativeplugin: terminal draw failed"), t.closeLocked())
		}
	}
	return nil
}

// BeginClose stops new input. The caller can keep pumping pending output and
// cleanup events, then call Close when the provider can safely be stopped.
func (t *Terminal) BeginClose(reason uint32) error {
	if !t.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer t.mu.Unlock()
	if t.closed || t.slot == nil || !t.slot.Active() {
		return errTerminalState
	}
	return t.beginCloseLocked(reason)
}

func (t *Terminal) beginCloseLocked(reason uint32) error {
	if t.closing {
		return nil
	}
	t.closing = true
	t.callbacks.draining.Store(true)
	return terminalBeginClose(t.plugin.beginClose, t.slot.InstancePointer(), reason)
}

// Close also handles cancellation before Start. Retry on ErrTerminalBusy or
// a Viva drain timeout; neither permits destroying an instance still in use.
func (t *Terminal) Close() error {
	if !t.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer t.mu.Unlock()
	return t.closeLocked()
}

func (t *Terminal) closeLocked() error {
	t.closed = true
	t.selection = nil
	if t.slot == nil {
		t.callbacks = nil
		return nil
	}
	var err error
	if t.plugin.beginClose != 0 && t.slot.Active() {
		err = t.beginCloseLocked(0)
	}
	terminalOwners.Delete(t.slot.Owner())
	if !t.callbacks.revoke() {
		return errors.Join(err, ErrTerminalBusy)
	}
	if closeErr := t.slot.Close(); closeErr != nil {
		return errors.Join(err, closeErr)
	}
	t.slot, t.callbacks = nil, nil
	return err
}
