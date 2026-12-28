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
	start := func() (*processLink[pageInbox], error) {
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
		go func() {
			<-link.dead
			calls.retire() // nobody is left to hear the answers
		}()
		return link, nil
	}
	link, err := start()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("nativeplugin: %s: %w", o.PluginID, err)
	}
	return &viewProcess{processPage: processPage{processInstance: processInstance[pageInbox]{plugin: o.PluginID, start: start, wake: wake, link: link}},
		ctx: ctx, cancel: cancel, canNotify: link.features&C.PROC_CAN_NOTIFY != 0}, nil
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
			id := m.u64()
			name, data := string(m.take(int(m.u32()))), bytes.Clone(m.rest())
			if m.bad || name == "" || len(name) > maxFunction || len(data) == 0 || len(data) > maxParams {
				return errProcessMessage
			}
			c, status := calls.reserve(id, 0)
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
		c.status = failed
		if b.opts.Failed != nil {
			b.opts.Failed(errors.New("nativeplugin: the plugin called its backend with invalid JSON"))
		}
	}
	b.mu.Lock()
	delete(b.pending, c.id)
	b.mu.Unlock()
	c.cancel()
	if b.ctx.Err() == nil {
		l.send(procComplete, 0, appendWords(binary.NativeEndian.AppendUint64(nil, c.id), uint32(c.status)), c.data)
	}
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
