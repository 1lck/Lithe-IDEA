package nativeplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/vivaui/viva/app"
)

// Keep in sync with lithe_native.h.
const (
	ok = iota
	invalid
	busy
	unavailable
	failed
	duplicate
)

const (
	maxFunction       = 256
	maxParams         = 256 << 10
	maxResult         = 1 << 20
	defaultMaxPending = 64
	maxPendingLimit   = 256
)

var (
	bindings sync.Map // monotonically unique Viva owner -> *bridge
	// Callback trampolines live forever. Allocate once, not per session.
	invokeAddress = sync.OnceValue(func() uintptr { return purego.NewCallback(request) })
	cancelAddress = sync.OnceValue(func() uintptr { return purego.NewCallback(cancelRequest) })
)

type bridge struct {
	ctx    context.Context
	cancel context.CancelFunc
	opts   Options
	multi  bool

	// Admission includes queued replies. Never hold mu across a backend,
	// wake, or C callback: complete can immediately submit another request.
	mu         sync.Mutex
	pending    map[uint64]*call
	unacked    int     // isolated replies awaiting completion or cancellation in the helper
	ready      []*call // completion order, not submission order
	save       *editorSave
	saveNumber uint32
}

type call struct {
	id     uint64
	fn     uintptr
	ctx    context.Context
	cancel context.CancelFunc
	status uintptr
	data   []byte
	after  <-chan struct{} // an earlier editor save must take its snapshot first
	err    error           // failure category still owed to the save
}

func newBridge(parent context.Context, o Options, multi bool) *bridge {
	// Keep the effective limit on the instance, not the shared image. A v2
	// limit of one still supports duplicate detection and cancellation.
	if !multi {
		o.MaxPending = 1
	} else if o.MaxPending == 0 {
		o.MaxPending = defaultMaxPending
	}
	ctx, cancel := context.WithCancel(parent)
	return &bridge{ctx: ctx, cancel: cancel, opts: o, multi: multi}
}

// EditorInputPending samples admission without entering a library or
// waiting for a callback. A busy bridge cannot certify an empty queue.
func (s *Session) EditorInputPending() bool {
	if !s.mu.TryLock() {
		return true
	}
	defer s.mu.Unlock()
	return s.bridge.editorInputPending()
}

func (b *bridge) editorInputPending() bool {
	if b == nil {
		return false
	}
	if !b.mu.TryLock() {
		return true
	}
	defer b.mu.Unlock()
	return len(b.pending) != 0 || b.unacked != 0
}

func (b *bridge) retire() {
	b.cancel()
	b.mu.Lock()
	if s := b.save; s != nil {
		if !s.sealed || s.left > 0 {
			s.ready <- context.Canceled
		}
		b.save = nil
	}
	b.pending = nil
	b.unacked = 0
	b.ready = nil
	b.mu.Unlock()
}

func (b *bridge) wake() {
	if b.opts.Wake != nil && b.ctx.Err() == nil {
		b.opts.Wake()
	}
}

func (b *bridge) bind(fn, instance uintptr, owner uint64) error {
	surface, locale := []byte(b.opts.Surface+"\x00"), []byte(b.opts.Locale+"\x00")
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&surface[0])
	pins.Pin(&locale[0])
	if b.multi {
		var bind func(uintptr, uint64, *byte, *byte, uintptr, uintptr, uint32) int32
		purego.RegisterFunc(&bind, fn)
		if status := bind(instance, owner, &surface[0], &locale[0], invokeAddress(), cancelAddress(), b.opts.MaxPending); status != 0 {
			return fmt.Errorf("nativeplugin: lithe_native_bind_v2 returned %d", status)
		}
		return nil
	}
	var bind func(uintptr, uint64, *byte, *byte, uintptr) int32
	purego.RegisterFunc(&bind, fn)
	if status := bind(instance, owner, &surface[0], &locale[0], invokeAddress()); status != 0 {
		return fmt.Errorf("nativeplugin: lithe_native_bind_v1 returned %d", status)
	}
	return nil
}

// Reserve before copying any borrowed memory, even for concurrent C callers.
func (b *bridge) reserve(id uint64, fn uintptr) (*call, uintptr) {
	return b.reserveAfter(id, fn, 0)
}

func (b *bridge) reserveAfter(id uint64, fn uintptr, after uint32) (*call, uintptr) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx.Err() != nil {
		return nil, unavailable
	}
	if b.multi && b.pending[id] != nil {
		return nil, duplicate
	}
	if len(b.pending) >= int(b.opts.MaxPending) {
		return nil, busy
	}
	if b.pending == nil {
		b.pending = make(map[uint64]*call)
	}
	ctx, cancel := context.WithCancel(b.ctx)
	c := &call{id: id, fn: fn, ctx: ctx, cancel: cancel}
	if s := b.save; s != nil {
		// A completion may submit the editor's next queued change. Only
		// that thread inherits its place, never a concurrent plugin worker.
		if (!s.sealed && after != s.number) || (s.thread != 0 && s.thread == app.ThreadID()) {
			s.left++
		} else {
			c.after = s.release
		}
	}
	b.pending[id] = c
	return c, ok
}

// request is callable from C. No Go address is retained by the plugin, and
// no borrowed plugin buffer crosses the goroutine boundary.
func request(owner, id uint64, function *byte, n uint32, params *byte, size uint32, complete uintptr) uintptr {
	v, found := bindings.Load(owner)
	if !found {
		return unavailable
	}
	b := v.(*bridge)
	if b.opts.Invoke == nil || b.ctx.Err() != nil {
		return unavailable
	}
	if function == nil || n == 0 || n > maxFunction || params == nil || size == 0 || size > maxParams || complete == 0 {
		return invalid
	}
	c, status := b.reserve(id, complete)
	if status != ok {
		return status
	}
	name := string(unsafe.Slice(function, n))
	data := bytes.Clone(unsafe.Slice(params, size))
	if !validCall(name, data) {
		b.mu.Lock()
		c.status, c.err = failed, errEditorCall
		b.editorCallEnded(c)
		delete(b.pending, id)
		b.mu.Unlock()
		c.cancel()
		return invalid
	}
	go b.run(c, name, data)
	return ok
}

func validCall(name string, data []byte) bool {
	return utf8.ValidString(name) && strings.TrimSpace(name) != "" && !strings.ContainsRune(name, 0) && utf8.Valid(data) && json.Valid(data)
}

func cancelRequest(owner, id uint64) uintptr {
	v, found := bindings.Load(owner)
	if !found {
		return unavailable
	}
	return v.(*bridge).cancelCall(id)
}

func (b *bridge) cancelCall(id uint64) uintptr {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.pending[id]
	if !b.multi || c == nil || c.ctx.Err() != nil {
		return unavailable
	}
	c.cancel()
	// A running worker keeps its reservation until it actually returns.
	// Otherwise cancel/resubmit could spawn unbounded backend work.
	if i := slices.Index(b.ready, c); i >= 0 {
		b.ready = slices.Delete(b.ready, i, i+1)
		b.editorCallEnded(c)
		delete(b.pending, id)
	}
	return ok
}

// run calls the backend on a worker and files its answer for the UI thread.
func (b *bridge) run(c *call, name string, data json.RawMessage) {
	b.perform(c, name, data)
	b.mu.Lock()
	if c.ctx.Err() != nil {
		b.editorCallEnded(c)
		delete(b.pending, c.id)
		b.mu.Unlock()
		return
	}
	first := len(b.ready) == 0
	b.ready = append(b.ready, c)
	b.mu.Unlock()
	if first {
		b.postEditorReply()
		b.wake()
	}
}

func (b *bridge) perform(c *call, name string, data json.RawMessage) {
	if c.after != nil {
		select {
		case <-c.after:
		case <-c.ctx.Done():
		}
	}
	var result json.RawMessage
	err := c.ctx.Err()
	if err == nil {
		result, err = b.opts.Invoke(c.ctx, name, data)
	}
	if err == nil && (len(result) > maxResult || !utf8.Valid(result) || !json.Valid(result)) {
		err = errors.New("nativeplugin: backend returned invalid or oversized JSON")
	}
	if err != nil {
		b.failCall(c, err)
	} else if c.ctx.Err() == nil {
		c.data = bytes.Clone(result)
	}
}

// The worker owns c until it publishes the reply. A completion may retry
// synchronously, so the editor must see the failure before that publication.
func (b *bridge) failCall(c *call, err error) {
	c.status, c.err = failed, errEditorCall
	if errors.Is(err, context.DeadlineExceeded) {
		c.err = context.DeadlineExceeded
	}
	if c.ctx.Err() != nil {
		return
	}
	if b.opts.EditorFailed != nil {
		b.opts.EditorFailed(c.err)
		c.err = nil
	}
	if b.opts.Failed != nil {
		b.opts.Failed(err)
	}
}

// Claim exactly one reply per View. Cancellation after this point is too late.
func (b *bridge) take() *call {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.takeLocked()
}

func (b *bridge) takeLocked() *call {
	if len(b.ready) == 0 || b.ctx.Err() != nil {
		return nil
	}
	c := b.ready[0]
	b.ready = slices.Delete(b.ready, 0, 1)
	delete(b.pending, c.id)
	if s := b.save; s != nil && c.after != s.release {
		s.thread = app.ThreadID()
	}
	return c
}

// Check after drawing: a producer either joined this batch or will see an
// empty queue and schedule its own frame. Do not rely on Viva's coalesced
// Invalidate (which may have been consumed by the current draw).
func (b *bridge) wakePending() {
	b.mu.Lock()
	more := len(b.ready) != 0
	b.mu.Unlock()
	if more {
		b.wake()
	}
}

func (b *bridge) complete(instance uintptr, reply *call) {
	defer reply.cancel()
	if b.ctx.Err() != nil {
		return
	}
	var pins runtime.Pinner
	defer pins.Unpin()
	if len(reply.data) != 0 {
		pins.Pin(&reply.data[0])
	}
	purego.SyscallN(reply.fn, instance, uintptr(reply.id), reply.status, uintptr(unsafe.Pointer(unsafe.SliceData(reply.data))), uintptr(len(reply.data)))
	b.mu.Lock()
	if s := b.save; s != nil {
		s.thread = 0
		b.editorCallEnded(reply)
	}
	b.mu.Unlock()
}
