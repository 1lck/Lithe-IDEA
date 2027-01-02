//go:build cgo

package nativeplugin

/*
#include "process_view.h"
*/
import "C"

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

const (
	procComplete = C.PROC_COMPLETE
	procFindView = C.PROC_FIND_VIEW
	procNotify   = C.PROC_NOTIFY
	procInvoke   = C.PROC_INVOKE
	procCancel   = C.PROC_CANCEL
)

// viewProcess is a Session whose library runs in a process of its own.
type viewProcess struct {
	processPage

	mu        sync.Mutex
	ctx       context.Context
	cancel    context.CancelFunc // ends what the backend still does for the view
	calls     *bridge            // published with link, also on restart
	failCalls func()             // shared by draw failure and process death
	canNotify bool
	notices   notifyQueue
	closed    bool
	renewed   bool // the page that is shown is that of the last process
}

func openViewProcess(parent context.Context, o Options) (OpenedView, error) {
	if err := o.checkView(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	wake := func() {
		if o.Wake != nil && ctx.Err() == nil {
			o.Wake()
		}
	}
	limit := o.MaxPending
	if limit == 0 {
		limit = defaultMaxPending
	}
	if o.Invoke == nil {
		limit = 0
	}
	request := append(appendWords(nil, limit, uint32(len(o.Surface)), uint32(len(o.Locale)), uint32(len(o.EditorTitle)), uint32(len(o.EditorDocument))), o.Surface+o.Locale+o.EditorTitle+o.EditorDocument...)
	v := &viewProcess{ctx: ctx, cancel: cancel}
	var retired <-chan struct{}
	start := func() (*processLink[pageInbox], error) {
		// Only the replacement worker waits. Publish the old document's
		// rejection before a new helper can accept a save.
		if retired != nil {
			<-retired
		}
		calls := newBridge(ctx, o, true)
		link, err := startProcess(ctx, o, o.Execution.Executable, wake, &processSurface[pageInbox]{
			entry:    "viva_plugin_open",
			refused:  viewRefused,
			receiver: func() func(*processLink[pageInbox], uint32, []byte) error { return viewReceiver(calls) },
		}, request)
		if err != nil {
			calls.retire()
			return nil, err
		}
		done := make(chan struct{})
		retired = done
		failCalls := sync.OnceFunc(func() {
			// A page can acknowledge input before its callback finishes.
			// Seal an empty queue before another invoke can enter. Otherwise
			// publish the rejection before close or retirement cancels calls.
			calls.mu.Lock()
			lost := len(calls.pending) != 0 || calls.unacked != 0
			if !lost {
				calls.cancel()
			}
			calls.mu.Unlock()
			if lost && o.EditorFailed != nil {
				o.EditorFailed(errEditorCall)
			}
		})
		go func() {
			defer close(done)
			<-link.dead
			// The reader has stopped. Keep the queue visible to replacement
			// checks until the document has taken ownership of lost input.
			if ctx.Err() == nil {
				failCalls()
			}
			calls.retire() // nobody is left to hear the answers
		}()
		v.mu.Lock()
		v.calls, v.failCalls = calls, failCalls
		v.mu.Unlock()
		return link, nil
	}
	link, err := start()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("nativeplugin: %s: %w", o.PluginID, err)
	}
	v.processInstance = processInstance[pageInbox]{plugin: o.PluginID, start: start, wake: wake, link: link}
	v.canNotify = link.features&C.PROC_CAN_NOTIFY != 0
	return v, nil
}

func viewRefused(status int32) error {
	switch status {
	case C.PROC_NO_ENTRY:
		return ErrEntry
	case C.PROC_NOT_BOUND:
		return viewStep("bind")
	case C.PROC_NO_TITLE:
		return viewStep("editor title")
	case C.PROC_NO_DOCUMENT:
		return viewStep("editor document")
	}
	return viewStep("mount")
}

func viewReceiver(calls *bridge) func(*processLink[pageInbox], uint32, []byte) error {
	page := pageReceiver()
	return func(l *processLink[pageInbox], kind uint32, body []byte) error {
		m := wireReader{data: body}
		switch kind {
		case procInvoke:
			id, after := m.u64(), m.u32()
			name, data := string(m.take(int(m.u32()))), bytes.Clone(m.rest())
			if m.bad || name == "" || len(name) > maxFunction || len(data) == 0 || len(data) > maxParams {
				return errProcessMessage
			}
			c, status := calls.reserveAfter(id, 0, after)
			switch status {
			case ok:
				go calls.answer(l, c, name, data)
			case unavailable:
			default:
				return errProcessMessage // it knows its limits
			}
			return nil
		case procCancel:
			id := m.u64()
			if m.bad {
				return errProcessMessage
			}
			calls.cancelCall(id) // the answer may be on its way
			return nil
		case C.PROC_COMPLETED:
			calls.mu.Lock()
			defer calls.mu.Unlock()
			if len(body) != 0 || calls.unacked == 0 {
				return errProcessMessage
			}
			calls.unacked--
			return nil
		case C.PROC_EDITOR_READY:
			number, status := m.u32(), m.u32()
			if m.bad || number == 0 || len(m.rest()) != 0 {
				return errProcessMessage
			}
			// A hidden page won't collect errors from the preceding redraw.
			l.mu.Lock()
			failure := l.failure
			l.mu.Unlock()
			calls.mu.Lock()
			if s := calls.save; s != nil && s.number == number && !s.sealed {
				if s.err == nil {
					s.err = failure
				}
				if status != ok && s.err == nil {
					s.err = errEditorCall
				}
				s.seal()
			}
			calls.mu.Unlock()
			return nil
		}
		return page(l, kind, body)
	}
}

// answer calls the backend on a worker for a library in another process. That hears of
// every call how it ended, also of a cancelled one, which takes a place until then.
func (b *bridge) answer(l *processLink[pageInbox], c *call, name string, data []byte) {
	if validCall(name, data) {
		b.perform(c, name, data)
	} else {
		b.failCall(c, errors.New("nativeplugin: the plugin called its backend with invalid JSON"))
	}
	b.mu.Lock()
	b.editorCallEnded(c)
	delete(b.pending, c.id)
	// A callback can reuse its ID before returning. Track it separately
	// until the reader has seen all its synchronous invokes.
	if b.opts.EditorDocument != "" && b.ctx.Err() == nil {
		b.unacked++
	}
	b.mu.Unlock()
	c.cancel()
	if b.ctx.Err() == nil {
		// A save can start after removal here but before helper delivery.
		// A failed reply carries only Go's decision for that queued interval.
		payload := c.data
		if c.err != nil {
			payload = []byte{1}
		}
		l.send(procComplete, 0, appendWords(binary.NativeEndian.AppendUint64(nil, c.id), uint32(c.status)), payload)
	}
}

func (v *viewProcess) EditorInputPending() bool {
	if !v.mu.TryLock() {
		return true
	}
	defer v.mu.Unlock()
	return v.editPending() || v.calls.editorInputPending()
}

// A hidden page can already have acknowledged the edit in the reader's
// inbox. The reply to PROC_SEEN alone only confirms receipt, before draw.
func (v *viewProcess) editPending() bool {
	// Enter can hide a tab before the next pass assigns a message number.
	// Leave the event on the page for BeginEditorSave to deliver.
	if v.slot != nil && C.proc_page_has_submit(v.instance()) {
		return true
	}
	if v.edit == 0 || v.link == nil || v.renewed {
		return v.edit != 0
	}
	v.link.mu.Lock()
	defer v.link.mu.Unlock()
	return v.edit > v.link.inbox.seen
}

func (v *viewProcess) rejectLostEdit() {
	if v.editPending() && v.calls.opts.EditorFailed != nil {
		v.calls.opts.EditorFailed(errEditorCall)
	}
	v.edit = 0
}

func (v *viewProcess) BeginEditorSave() (<-chan error, func()) {
	v.mu.Lock()
	defer v.mu.Unlock()
	// A replacement publishes its bridge before resumed installs its link.
	if v.closed || v.link == nil || v.renewed || v.gone() {
		return editorUnavailable()
	}
	link := v.link
	return v.calls.beginEditorSave(func(number uint32) {
		if number == 0 {
			link.send(C.PROC_EDITOR_SAVE, 0, appendWords(nil, 0))
			return
		}
		// Submit and focus callbacks can arrive after news(), even inside
		// slot.View. Queue them ahead of Save without waiting for a frame.
		if v.slot != nil {
			v.pass(0)
		}
		// Only receipt is subject to the process watchdog. The separate
		// ready message can outlive this question or an abandoned save.
		link.ask(0, false, C.PROC_EDITOR_SAVE, appendWords(nil, number))
	}, nil)
}

func (v *viewProcess) View() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return errSessionClosed
	}
	err := v.ctx.Err()
	if err == nil && v.slot == nil {
		if err = v.mount(); err != nil {
			err = errors.Join(viewStep("mount"), err)
		}
	}
	if err == nil {
		err = v.draw(v.settle)
	}
	if err != nil {
		v.rejectLostEdit()
		v.failCalls()
		return errors.Join(err, v.closeLocked())
	}
	return v.told()
}

// settle takes everything the process sent since the last time.
func (v *viewProcess) settle() error {
	if resumed, err := v.resumed(); err != nil {
		return err
	} else if resumed {
		v.renewed = true
	}
	if v.link == nil {
		return nil
	}
	if v.canNotify {
		if notices := v.notices.drain(); len(notices) != 0 {
			// A single message prevents the helper from drawing a partial batch.
			size := 0
			for _, n := range notices {
				size += 8 + len(n.topic) + len(n.payload)
			}
			batch := make([]byte, 0, size)
			for _, n := range notices {
				batch = appendWords(batch, uint32(len(n.topic)), uint32(len(n.payload)))
				batch = append(batch, n.topic...)
				batch = append(batch, n.payload...)
			}
			v.link.ask(processInputWait, false, procNotify, batch)
		}
	}
	box, err := v.arrived()
	if err != nil {
		return err
	}
	if v.renewed && box.calls != nil {
		// The old controls could still receive input during restart.
		v.rejectLostEdit()
		// The library starts over, and so do its controls: nothing of what the user did
		// in the last process is done again.
		if err := v.unmount(); err != nil {
			return err
		}
		if err := v.mount(); err != nil {
			return err
		}
		v.renewed = false
	}
	v.show(box)
	if v.gone() {
		v.rejectLostEdit()
		return v.restart(v.shown)
	}
	return nil
}

func (v *viewProcess) Find() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed || v.slot == nil || v.link == nil || v.link.features&C.PROC_CAN_FIND == 0 {
		return false
	}
	answer, ok := v.link.ask(processInputWait, false, procFindView)
	// log-exempt: 同因收尾失败：the error stays with the view, and the next View reports it.
	_ = v.settle()
	return !ok || answer.status == 0 // it is asked, however long it takes
}

func (v *viewProcess) Notify(topic string, payload []byte) bool {
	if !v.canNotify {
		return false
	}
	accepted, wake := v.notices.push(topic, payload)
	if wake && v.wake != nil {
		v.wake()
	}
	return accepted
}

func (v *viewProcess) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.closeLocked()
}

func (v *viewProcess) closeLocked() error {
	v.closed = true
	v.notices.close()
	v.cancel()
	v.end()
	return v.unmount()
}
