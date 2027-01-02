// Package nativeplugin manages the lifetime of native plugin views in the desktop host.
package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/vivaui/viva/capi"
)

// Dependency is one package library the entry library imports, pinned by the
// digest the manifest declared for it. Only declared dependencies are ever
// staged. Windows can still resolve imports from System32 and already
// mapped modules. On Unix the system loader
// still resolves an undeclared import from its own search path, by SONAME or
// by an absolute install name.
type Dependency struct {
	Library, SHA256 string
}

// Options identifies one explicitly approved library and one surface. Invoke
// must already be scoped to PluginID, honor cancellation and support concurrent
// calls for v2. Wake, Failed and EditorFailed must be worker-safe;
// Wake schedules a frame, never synchronously entering View or Close.
type Options struct {
	EditorTitle                                         string // Visible document title, empty outside an editor tab.
	EditorDocument                                      string // JSON for lithe_native_editor_document, set for a customEditor surface only.
	Package, Library, SHA256, PluginID, Surface, Locale string
	Version                                             string // of the plugin, for Mapping
	MaxPending                                          uint32 // v2: 1..256; zero means unspecified. v1 always permits one.
	Dependencies                                        []Dependency
	Wake                                                func()
	// Post schedules a callback on the window thread even for a hidden editor.
	// It must enqueue the callback without invoking it synchronously.
	Post   func(func())
	Invoke func(context.Context, string, json.RawMessage) (json.RawMessage, error)
	Failed func(error)
	// EditorFailed takes ownership of each backend failure before the plugin
	// receives its completion, even outside a save. Only the category is sent.
	EditorFailed func(error)
	Execution    Execution
}

// Session owns one Viva instance, not the process-lifetime library mapping.
type Session struct {
	mu      sync.Mutex
	module  module
	bridge  *bridge
	wake    func()
	notices notifyQueue
	slot    *capi.Instance
	closed  bool
}

// OpenedView is one view of a plugin, wherever its library runs. After the first View only
// the UI thread uses it.
type OpenedView interface {
	// View shows the view. A RestartedError is a notice, after which it goes on; any other
	// error is the end of the view.
	View() error
	Find() bool
	// Notify queues a backend notification for delivery on the UI thread before the next
	// draw. It reports false when closed or when the library exports no lithe_native_notify.
	Notify(topic string, payload []byte) bool
	Close() error
}

// OpenView is Open for a library that may run in a process of its own.
func OpenView(ctx context.Context, o Options) (OpenedView, error) {
	if o.Execution.Mode == Isolated {
		return openViewProcess(ctx, o)
	}
	s, err := Open(ctx, o)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (o *Options) checkView() error {
	kind, id, _ := strings.Cut(o.Surface, ":")
	known := kind == "toolWindow" || kind == "settingRegion" || kind == "customEditor"
	if !known || (kind == "customEditor") != (o.EditorDocument != "") || strings.TrimSpace(id) == "" || strings.TrimSpace(o.PluginID) == "" ||
		strings.ContainsAny(o.Surface+o.Locale+o.EditorTitle+o.EditorDocument, "\x00") {
		return errors.New("nativeplugin: invalid plugin or surface")
	}
	if o.MaxPending > maxPendingLimit {
		return fmt.Errorf("nativeplugin: maxPending exceeds %d", maxPendingLimit)
	}
	return nil
}

// Open verifies and loads the approved library off the UI thread. The caller
// must Close even if the surface disappears before the first frame.
func Open(ctx context.Context, o Options) (*Session, error) {
	if err := o.checkView(); err != nil {
		return nil, err
	}
	m, err := load(ctx, o)
	if err != nil {
		return nil, fmt.Errorf("nativeplugin: %s: %w", o.PluginID, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := newBridge(ctx, o, m.multi)
	return &Session{module: m, bridge: b, wake: b.wake}, nil
}

var errSessionClosed = errors.New("nativeplugin: session closed")

// Keep the local error chain for callers, but only expose host-owned steps
// to diagnostics. Viva's LastError is process-wide, not per instance.
type viewStep string

func (s viewStep) Error() string { return "nativeplugin: " + string(s) }

// IsInitialization reports whether a library was loaded but did not become a view.
func IsInitialization(err error) bool {
	var step viewStep
	return errors.Is(err, ErrEntry) || errors.As(err, &step)
}

// InitializationStep never returns loader, plugin or cleanup error text.
func InitializationStep(err error) string {
	if errors.Is(err, ErrEntry) {
		return "entry"
	}
	var step viewStep
	if errors.As(err, &step) {
		return string(step)
	}
	return "initialize"
}

// View mounts on the first frame. All calls into an instance, including
// completion delivery, run on the UI thread, never on backend workers.
func (s *Session) View() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errSessionClosed
	}
	b := s.bridge
	if err := b.ctx.Err(); err != nil {
		return errors.Join(err, s.closeLocked())
	}
	if s.slot == nil {
		slot, err := mount(s.module.open)
		if err != nil {
			return errors.Join(viewStep("mount"), err, s.closeLocked())
		}
		s.slot = slot
		slot.Wake = b.wake
		if s.module.bind != 0 {
			bindings.Store(slot.Owner(), b)
			if err := b.bind(s.module.bind, slot.InstancePointer(), slot.Owner()); err != nil {
				return errors.Join(viewStep("bind"), err, s.closeLocked())
			}
		}
		if title := b.opts.EditorTitle; title != "" && s.module.editorTitle != 0 {
			var present func(uintptr, string) int32
			purego.RegisterFunc(&present, s.module.editorTitle)
			if status := present(slot.InstancePointer(), title); status != 0 {
				return errors.Join(fmt.Errorf("%w rejected (%d)", viewStep("editor title"), status), s.closeLocked())
			}
		}
		if document := b.opts.EditorDocument; document != "" {
			// A library that cannot be told which document it edits is no editor.
			if s.module.editorDocument == 0 {
				return errors.Join(fmt.Errorf("%w: no lithe_native_editor_document", viewStep("editor document")), s.closeLocked())
			}
			var accept func(uintptr, string) int32
			purego.RegisterFunc(&accept, s.module.editorDocument)
			if status := accept(slot.InstancePointer(), document); status != 0 {
				return errors.Join(fmt.Errorf("%w rejected (%d)", viewStep("editor document"), status), s.closeLocked())
			}
		}
	}
	if !s.slot.Active() {
		return s.drawFailedLocked("inactive instance")
	}
	if reply := b.take(); reply != nil {
		b.complete(s.slot.InstancePointer(), reply)
		s.slot.Invalidate()
	}
	if s.module.notify != 0 {
		if notices := s.notices.drain(); len(notices) != 0 {
			for _, n := range notices {
				deliverNotify(s.module.notify, s.slot.InstancePointer(), n)
			}
			s.slot.Invalidate()
		}
	}
	s.slot.View()
	if !s.slot.Active() {
		return s.drawFailedLocked("draw failed")
	}
	b.wakePending()
	return nil
}

// mount makes the first call into a library, after which its runtime, if it has
// one, is initialized and the host can take its signal handler back.
func mount(open uintptr) (*capi.Instance, error) {
	slot, err := capi.Mount(open)
	if restoreErr := restorePreemption(); restoreErr != nil {
		err = errors.Join(err, restoreErr)
		if slot != nil {
			err = errors.Join(err, slot.Close())
		}
		return nil, err
	}
	return slot, err
}

// Find asks the mounted view to show its own find field. It reports false when
// the view is closed, unmounted, or exports no lithe_native_find hook.
func (s *Session) Find() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.slot == nil || s.module.find == 0 || !s.slot.Active() {
		return false
	}
	var find func(uintptr) int32
	purego.RegisterFunc(&find, s.module.find)
	return find(s.slot.InstancePointer()) == 0
}

// Notify queues a backend notification for delivery before the next draw. It
// is safe to call from backend goroutines without blocking on UI frames.
func (s *Session) Notify(topic string, payload []byte) bool {
	if s.module.notify == 0 {
		return false
	}
	accepted, wake := s.notices.push(topic, payload)
	if wake && s.wake != nil {
		s.wake()
	}
	return accepted
}

// Close retires the bridge before stopping the plugin. Call on the UI thread
// after mounting; an unmounted session can be discarded on any thread.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) drawFailedLocked(step string) error {
	b := s.bridge
	// Stop admission and sample before cancelled workers can remove their
	// calls. Normal Close deliberately discards the queue without rejection.
	b.mu.Lock()
	lost := len(b.pending) != 0
	b.cancel()
	b.mu.Unlock()
	if lost && b.opts.EditorFailed != nil {
		b.opts.EditorFailed(errEditorCall)
	}
	return errors.Join(viewStep(step), s.closeLocked())
}

func (s *Session) closeLocked() error {
	if !s.closed {
		s.closed = true
		s.notices.close()
		s.bridge.retire()
		s.bridge = nil
	}
	if s.slot == nil {
		return nil
	}
	bindings.Delete(s.slot.Owner())
	if err := s.slot.Close(); err != nil {
		return err // Viva may need a retry if draining timed out.
	}
	s.slot = nil
	return nil
}
