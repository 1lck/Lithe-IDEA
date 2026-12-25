//go:build cgo

package nativeplugin

/*
#include "terminal_process_local.h"
*/
import "C"

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"time"
	"unsafe"

	"github.com/vivaui/viva/capi"
)

// terminalSettingsProcess is a settings page whose library runs in a process of its
// own. The library declares its controls there, and this side declares the same ones
// with Viva here and reports what the user does with them. What the user changed stays
// as it is until the library has seen the change, however slow it is.
type terminalSettingsProcess struct {
	processInstance[terminalSettingsInbox]

	mu      sync.Mutex
	options TerminalSettingsOptions
	ctx     context.Context
	slot    *capi.Instance
	closed  bool

	config  []byte
	widgets []byte // what was reported last
	number  uint32 // of the last configuration or report
	page    uint32 // the page of this process that is shown
	shown   bool

	// The widgets the user changed, with the number their page has to account for.
	// An accepted change of the settings comes back as a configuration, and only the
	// page after that has it.
	held      map[uint64]uint32
	returning bool
}

// terminalSettingsInbox is what arrived since the UI thread last looked.
type terminalSettingsInbox struct {
	patches []json.RawMessage
	page    *terminalPage
}

var terminalSettingsSurface = processSurface[terminalSettingsInbox]{
	descriptor: terminalVivaSymbol,
	entry:      "lithe_native_terminal_settings_bind_v1",
	refused:    terminalRefused(ErrTerminalSettingsEntry),
	receiver: func() func(*processLink[terminalSettingsInbox], uint32, []byte) error {
		return receiveTerminalSettings
	},
}

func receiveTerminalSettings(l *processLink[terminalSettingsInbox], kind uint32, body []byte) error {
	switch kind {
	case procEvent:
		if terminalObject(body) {
			patch := bytes.Clone(body)
			l.arrive(func(box *terminalSettingsInbox) bool { box.patches = append(box.patches, patch); return true })
		}
		return nil
	case procPage:
		page, err := decodeTerminalPage(body)
		if err != nil {
			return err
		}
		l.arrive(func(box *terminalSettingsInbox) bool {
			if box.page != nil && box.page.id == page.id {
				page.nodes = box.page.nodes // this one only accounts for more
			}
			box.page = page
			return true
		})
		return nil
	}
	return errProcessMessage
}

const (
	procNodeSize = C.sizeof_ProcNode

	terminalSettingsReturn = math.MaxUint32
)

type terminalPage struct {
	id, seen uint32
	nodes    []byte
}

func decodeTerminalPage(body []byte) (*terminalPage, error) {
	m := wireReader{data: body}
	page := &terminalPage{id: m.u32(), seen: m.u32(), nodes: m.rest()}
	if m.bad || !bool(C.proc_page_valid((*C.uint8_t)(unsafe.SliceData(page.nodes)), C.size_t(len(page.nodes)))) {
		return nil, errProcessMessage
	}
	page.nodes = bytes.Clone(page.nodes)
	return page, nil
}

func openTerminalSettingsProcess(ctx context.Context, o TerminalSettingsOptions) (OpenedTerminalSettings, error) {
	if o.Wake == nil {
		o.Wake = func() {}
	}
	start := func() (*processLink[terminalSettingsInbox], error) {
		return startProcess(ctx, Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256}, o.Execution.Executable, o.Wake, &terminalSettingsSurface, nil)
	}
	link, err := start()
	if err != nil {
		return nil, fmt.Errorf("nativeplugin: %s: %w", o.PluginID, err)
	}
	return &terminalSettingsProcess{processInstance: processInstance[terminalSettingsInbox]{plugin: o.PluginID, start: start, wake: o.Wake, link: link},
		options: o, ctx: ctx, held: make(map[uint64]uint32)}, nil
}

func (p *terminalSettingsProcess) Check() error {
	if p.options.Check != nil {
		return p.options.Check()
	}
	return nil
}

func (p *terminalSettingsProcess) Mount() error {
	if !p.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer p.mu.Unlock()
	if p.closed || p.slot != nil {
		return errTerminalState
	}
	err := errors.Join(p.ctx.Err(), p.Check())
	if err == nil {
		p.slot, err = capi.Mount(uintptr(unsafe.Pointer(C.proc_page_open)))
	}
	if err != nil {
		return errors.Join(err, p.closeLocked())
	}
	p.slot.Wake = p.options.Wake
	return nil
}

func (p *terminalSettingsProcess) enter() error {
	if !p.mu.TryLock() {
		return ErrTerminalBusy
	}
	if p.closed || p.slot == nil || !p.slot.Active() {
		p.mu.Unlock()
		return errTerminalState
	}
	if err := errors.Join(p.ctx.Err(), p.Check()); err != nil {
		p.mu.Unlock()
		return err
	}
	return nil
}

func (p *terminalSettingsProcess) Configure(config json.RawMessage) error {
	if err := p.enter(); err != nil {
		return err
	}
	defer p.mu.Unlock()
	if !terminalObject(config) {
		return errors.New("nativeplugin: invalid terminal settings configuration")
	}
	p.config = bytes.Clone(config)
	if err := p.settle(); err != nil {
		return errors.Join(err, p.closeLocked())
	}
	if p.link == nil {
		return nil
	}
	limit := terminalInputWait
	if !p.shown {
		limit = terminalTextWait // rather than an empty page
	}
	answer, ok := p.configure(limit)
	if err := p.settle(); err != nil {
		return errors.Join(err, p.closeLocked())
	}
	if ok && answer.status != 0 {
		return &TerminalCallError{Operation: "configure", Status: TerminalStatus(answer.status)}
	}
	return nil
}

func (p *terminalSettingsProcess) configure(limit time.Duration) (processAnswer, bool) {
	p.number++
	p.release(p.number)
	return p.link.ask(limit, !p.shown, procConfigure, appendWords(nil, p.number), p.config)
}

// release lets the widgets that waited for a configuration wait for its page.
func (p *terminalSettingsProcess) release(number uint32) {
	p.returning = false
	for id, waits := range p.held {
		if waits == terminalSettingsReturn {
			p.held[id] = number
		}
	}
}

func (p *terminalSettingsProcess) View() error {
	if err := p.enter(); err != nil {
		return err
	}
	defer p.mu.Unlock()
	if p.returning {
		// The change made no difference to the settings, so there is nothing to wait for.
		p.release(0)
		p.show(nil)
	}
	err := p.settle()
	if err == nil {
		p.slot.View()
		if !p.slot.Active() {
			err = errors.New("nativeplugin: terminal settings draw failed")
		}
	}
	if err == nil {
		err = p.report()
	}
	if err != nil {
		return errors.Join(err, p.closeLocked())
	}
	return p.told()
}

// report passes on what Viva said about the controls if any of it is new.
func (p *terminalSettingsProcess) report() error {
	var size C.size_t
	seen := C.proc_page_widgets(C.uintptr_t(p.slot.InstancePointer()), &size)
	if seen == nil {
		return nil // Viva had no reason to declare the page again
	}
	widgets := bytes.Clone(unsafe.Slice((*byte)(seen), int(size)))
	acted := slices.Clone(widgets)
	changed := false
	for m := (wireReader{data: widgets}); m.at < len(widgets); {
		id, size, text := m.u64(), m.u32(), m.u32()
		if edges := m.take(8); binary.NativeEndian.Uint32(edges) != 0 {
			changed = true
			p.held[id] = p.number + 1
			clear(edges)
		}
		m.take(int(size + text))
	}
	if !changed && bytes.Equal(widgets, p.widgets) {
		return nil
	}
	p.widgets = widgets
	if p.link == nil {
		return nil
	}
	p.number++
	limit := time.Duration(0)
	if changed {
		p.hold()
		limit = terminalInputWait
	}
	p.link.ask(limit, false, procWidgets, appendWords(nil, p.number, p.page), acted)
	return p.settle()
}

func (p *terminalSettingsProcess) hold() {
	ids := slices.Collect(maps.Keys(p.held))
	C.proc_page_hold(C.uintptr_t(p.slot.InstancePointer()), (*C.uint64_t)(unsafe.SliceData(ids)), C.size_t(len(ids)))
}

// show makes the next declaration use the page and what it accounts for.
func (p *terminalSettingsProcess) show(page *terminalPage) {
	held := len(p.held)
	maps.DeleteFunc(p.held, func(_ uint64, number uint32) bool { return number == 0 || page != nil && number <= page.seen })
	fresh := page != nil && page.id != p.page
	if fresh {
		p.page, p.shown = page.id, true
		C.proc_page_set(C.uintptr_t(p.slot.InstancePointer()), (*C.uint8_t)(unsafe.SliceData(page.nodes)), C.size_t(len(page.nodes)))
	}
	if fresh || len(p.held) != held {
		p.hold()
		p.slot.Invalidate()
	}
}

// settle takes everything the process sent since the last time.
func (p *terminalSettingsProcess) settle() error {
	if resumed, err := p.resumed(); err != nil {
		return err
	} else if resumed {
		p.resume()
	}
	if p.link == nil {
		return nil
	}
	var box terminalSettingsInbox
	if p.fault = p.link.collect(func(arrived *terminalSettingsInbox) { box, *arrived = *arrived, terminalSettingsInbox{} }); p.fault != nil {
		return p.fault
	}
	for _, patch := range box.patches {
		if p.options.Update(patch) == TerminalOK {
			p.returning = true
			for id := range p.held {
				p.held[id] = terminalSettingsReturn
			}
		}
	}
	if box.page != nil {
		p.show(box.page)
	}
	if p.gone() {
		// The page stays and can be used meanwhile, but what the user does until the
		// next process is there has no effect.
		p.page = 0
		return p.restart(p.shown)
	}
	return nil
}

// resume gives a new process the settings and what the controls show, but not the
// click that the last one may have ended with.
func (p *terminalSettingsProcess) resume() {
	for id := range p.held {
		p.held[id] = terminalSettingsReturn
	}
	p.configure(0)
	p.number++
	p.link.ask(0, false, procWidgets, appendWords(nil, p.number, 0), p.widgets)
}

func (p *terminalSettingsProcess) Close() error {
	if !p.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer p.mu.Unlock()
	return p.closeLocked()
}

func (p *terminalSettingsProcess) closeLocked() error {
	p.closed = true
	p.end()
	if p.slot == nil {
		return nil
	}
	err := p.slot.Close()
	if err == nil {
		p.slot = nil
	}
	return err
}
