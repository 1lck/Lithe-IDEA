package nativeplugin

import (
	"context"
	"errors"
)

// EditorView orders a snapshot after the current calls and any calls made
// synchronously by their completion callbacks. The window releases even
// on cancellation or a failed save. Hidden tabs deliver replies via Post.
type EditorView interface {
	BeginEditorSave() (ready <-chan error, release func())
}

// A bridge has at most one save. Calls after the boundary keep their normal
// admission slots, but do not enter the backend until the window releases them.
type editorSave struct {
	ready   chan error
	release chan struct{}
	number  uint32   // helper's boundary, zero for in-process delivery
	view    *Session // in-process only
	posted  bool     // a delivery for this boundary is already queued
	thread  int64    // only while delivering an in-process completion
	sealed  bool
	left    int
	err     error
}

func (s *Session) BeginEditorSave() (<-chan error, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bridge == nil {
		return editorUnavailable()
	}
	return s.bridge.beginEditorSave(nil, s)
}

func editorUnavailable() (<-chan error, func()) {
	ready := make(chan error, 1)
	ready <- context.Canceled
	return ready, func() {}
}

// The helper owns its own UI queue. It seals the batch after delivering
// the last callback, including those for calls still in transit at Save.
func (b *bridge) beginEditorSave(flush func(uint32), view *Session) (<-chan error, func()) {
	s := &editorSave{view: view, ready: make(chan error, 1), release: make(chan struct{})}
	b.mu.Lock()
	if b.ctx.Err() != nil || b.save != nil {
		b.mu.Unlock()
		return editorUnavailable()
	}
	b.save = s
	s.left = len(b.pending) // includes replies still waiting for the UI
	wake := len(b.ready) != 0
	if flush == nil {
		s.seal()
	} else {
		b.saveNumber++
		if b.saveNumber == 0 {
			b.saveNumber++
		}
		s.number = b.saveNumber
	}
	b.mu.Unlock()
	if flush != nil {
		flush(s.number)
	} else if wake {
		b.postEditorReply()
		b.wake()
	}
	return s.ready, func() {
		b.mu.Lock()
		if b.save == s {
			if flush != nil {
				flush(0) // stop draining before the next save can start
			}
			b.save = nil
			close(s.release)
		}
		b.mu.Unlock()
	}
}

func (s *editorSave) seal() {
	s.sealed = true
	if s.left == 0 {
		s.ready <- s.err
	}
}

var errEditorCall = errors.New("native editor backend call failed")

// Called with b.mu held. A cancelled call has no completion to wait for.
func (b *bridge) editorCallEnded(c *call) {
	s := b.save
	if s == nil || c.after == s.release {
		return
	}
	if c.err != nil && (s.err == nil || c.err == context.DeadlineExceeded) {
		s.err = c.err
	} else if s.err == nil && c.ctx.Err() != nil {
		s.err = errEditorCall
	}
	s.left--
	if s.sealed && s.left == 0 {
		s.ready <- s.err
	}
}

// A hidden tab never calls View. Post at most one completion at a time
// so the window can still process edits dispatched by the callback.
func (b *bridge) postEditorReply() {
	if b.opts.Post == nil {
		return
	}
	b.mu.Lock()
	save := b.save
	if save == nil || save.view == nil || save.posted || len(b.ready) == 0 {
		b.mu.Unlock()
		return
	}
	save.posted = true
	b.mu.Unlock()
	b.opts.Post(func() {
		s := save.view
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.bridge != b || s.slot == nil || !s.slot.Active() {
			return
		}
		b.mu.Lock()
		if b.save != save {
			b.mu.Unlock()
			return
		}
		save.posted = false
		reply := b.takeLocked()
		b.mu.Unlock()
		if reply != nil {
			b.complete(s.slot.InstancePointer(), reply)
			s.slot.Invalidate()
			b.postEditorReply()
		}
	})
}
