//go:build cgo

package nativeplugin

/*
#include "process_page.h"
*/
import "C"

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"maps"
	"runtime/cgo"
	"slices"
	"time"
	"unsafe"

	"github.com/vivaui/viva/capi"
)

const (
	procSeen        = C.PROC_SEEN
	procPage        = C.PROC_PAGE
	procUnsupported = C.PROC_UNSUPPORTED
	procPageImage   = C.PROC_PAGE_IMAGE

	procNodeSize = C.sizeof_ProcNode
)

// processPage is a page whose library runs in a process of its own. The library declares
// its controls there, and this side declares the same ones with Viva here and reports what
// the user does with them. What the user changed stays as it is until the library has seen
// the change, however slow it is.
type processPage struct {
	processInstance[pageInbox]
	slot *capi.Instance
	asks cgo.Handle // this page, for the slot's callbacks

	widgets []byte // what Viva reported last, without what the user did
	number  uint32 // of the last message the process accounts for in its pages
	edit    uint32 // newest value change or submit not yet acknowledged by a page
	page    uint32 // the page of this process that is shown
	shown   bool
	held    map[uint64]uint32 // the widgets the user changed, with the number their page has to account for
}

// pageInbox is what arrived since the UI thread last looked. The newest page counts, but
// everything it wants done once has to be done.
type pageInbox struct {
	page, seen      uint32
	calls, drawings *[]byte // nil if they are those of the last page
	orders          []byte
	images          []pageImage       // which the orders register
	patches         []json.RawMessage // only a terminal's settings page has them
}

type pageImage struct {
	number uint64
	data   []byte
}

// pageReceiver reads the pages of one process.
func pageReceiver() func(l *processLink[pageInbox], kind uint32, body []byte) error {
	var page, picture uint32
	var images []pageImage // since the last page
	var imageBytes int
	return func(l *processLink[pageInbox], kind uint32, body []byte) error {
		m := wireReader{data: body}
		switch kind {
		case procPage:
			next, nextPicture, seen := m.u32(), m.u32(), m.u32()
			ordered, called := int(m.u32()), int(m.u32())
			orders, calls, drawings := m.take(ordered), m.take(called), m.rest()
			if m.bad || next == 0 || !bool(C.proc_page_valid(wireBytes(orders), C.size_t(len(orders)), wireBytes(calls), C.size_t(len(calls)), wireBytes(drawings), C.size_t(len(drawings)))) {
				return errProcessMessage
			}
			var box pageInbox
			if next != page {
				calls = bytes.Clone(calls)
				box.calls = &calls
			}
			if nextPicture != picture {
				drawings = bytes.Clone(drawings)
				box.drawings = &drawings
			}
			page, picture = next, nextPicture
			box.images, images, imageBytes = images, nil, 0
			l.arrive(func(inbox *pageInbox) bool {
				inbox.page, inbox.seen = next, seen
				if box.calls != nil {
					inbox.calls = box.calls
				}
				if box.drawings != nil {
					inbox.drawings = box.drawings
				}
				inbox.orders = append(inbox.orders, orders...)
				inbox.images = append(inbox.images, box.images...)
				return true
			})
			return nil
		case procPageImage:
			image := pageImage{number: m.u64(), data: bytes.Clone(m.rest())}
			images, imageBytes = append(images, image), imageBytes+len(image.data)
			if m.bad || len(image.data) == 0 || imageBytes > C.PROC_MAX_NEW_IMAGES {
				return errProcessMessage
			}
			return nil
		case procUnsupported:
			operation := m.u32()
			if m.bad {
				return errProcessMessage
			}
			l.fail(&UnsupportedError{Operation: operation})
			return nil
		}
		return errProcessMessage
	}
}

func wireBytes(b []byte) *C.uint8_t { return (*C.uint8_t)(unsafe.SliceData(b)) }

func (p *processPage) instance() C.uintptr_t { return C.uintptr_t(p.slot.InstancePointer()) }

// mount gives the page an instance of Viva, which knows nothing of an earlier one.
func (p *processPage) mount() error {
	slot, err := capi.Mount(uintptr(unsafe.Pointer(C.proc_page_open)))
	if err != nil {
		return err
	}
	slot.Wake = p.wake
	p.asks = cgo.NewHandle(p)
	C.proc_page_asks(C.uintptr_t(slot.InstancePointer()), C.uintptr_t(p.asks))
	p.slot, p.widgets, p.page, p.shown, p.held = slot, nil, 0, false, make(map[uint64]uint32)
	return nil
}

// unmount has to be called again if it fails: Viva could not end the instance yet.
func (p *processPage) unmount() error {
	if p.slot == nil {
		return nil
	}
	err := p.slot.Close()
	if err == nil {
		p.slot = nil
		p.asks.Delete()
	}
	return err
}

// arrived takes what the process sent since the last time.
func (p *processPage) arrived() (box pageInbox, err error) {
	p.fault = p.link.collect(func(arrived *pageInbox) { box, *arrived = *arrived, pageInbox{} })
	if p.edit <= box.seen {
		p.edit = 0
	}
	return box, p.fault
}

// draw declares the page. settle hears what the process sent and shows it: before, with
// what the process made of the last frame, and after, with what it makes of this one.
func (p *processPage) draw(settle func() error) error {
	err := settle()
	if err == nil && p.news() {
		err = settle()
	}
	if err != nil {
		return err
	}
	p.slot.View()
	if !p.slot.Active() {
		return viewStep("draw failed")
	}
	if p.report() {
		return settle()
	}
	return nil
}

// tell passes on what happened on the page. The library gets a moment to show the effect
// in the same frame, but only after the user or the window did something.
func (p *processPage) tell(limit time.Duration, page uint32, sizes [4]uint32, news, widgets []byte) (processAnswer, bool) {
	p.number++
	return p.link.ask(limit, false, procSeen, appendWords(nil, p.number, page, sizes[0], sizes[1], sizes[2], sizes[3]), news, widgets)
}

// news passes on what the last frame painted and what was typed, if any of it is new.
func (p *processPage) news() bool {
	if p.link == nil {
		return false
	}
	_, _, told := p.pass(processInputWait)
	return told
}

func (p *processPage) pass(limit time.Duration) (answer processAnswer, answered, told bool) {
	var sizes [4]uint32
	var size C.size_t
	var submitted C.bool
	news := C.proc_page_news(p.instance(), (*C.uint32_t)(&sizes[0]), &size, &submitted)
	if news == nil {
		return answer, false, false
	}
	if submitted {
		p.edit = p.number + 1
	}
	answer, answered = p.tell(limit, p.page, sizes, unsafe.Slice((*byte)(news), int(size)), nil)
	return answer, answered, true
}

// litheProcessPageAsk is called by Viva's callbacks, on the UI thread, and may be so while
// the page is drawn. What the library makes of the event is shown by the next drawing.
//
//export litheProcessPageAsk
func litheProcessPageAsk(handle C.uintptr_t) C.int32_t {
	p, ok := cgo.Handle(handle).Value().(*processPage)
	if !ok || p.link == nil {
		return 0
	}
	answer, answered, _ := p.pass(processInputWait)
	if !answered {
		return -1
	}
	return C.int32_t(answer.status)
}

// report passes on what Viva said about the controls, if any of it is new.
func (p *processPage) report() bool {
	var size C.size_t
	var edited C.bool
	seen := C.proc_page_widgets(p.instance(), &size, &edited)
	if seen == nil {
		return false // Viva had no reason to declare the page again
	}
	if edited {
		p.edit = p.number + 1
	}
	return p.reportWidgets(unsafe.Slice((*byte)(seen), int(size)), bool(C.proc_page_moved(p.instance())))
}

// seen belongs to the mounted page until its next declaration. The saved
// copy has zero edges, so an exact match cannot contain a new user action.
func (p *processPage) reportWidgets(seen []byte, moved bool) bool {
	if !moved && bytes.Equal(seen, p.widgets) {
		return false
	}
	if cap(p.widgets) > 256<<10 && len(seen) < 64<<10 {
		p.widgets = nil
	}
	p.widgets = append(p.widgets[:0], seen...)
	changed := false
	for m := (wireReader{data: p.widgets}); m.at < len(p.widgets); {
		id, size, text := m.u64(), m.u32(), m.u32() // a ProcWidget
		if edges := m.take(8)[:4]; binary.NativeEndian.Uint32(edges) != 0 {
			changed = true
			p.held[id] = p.number + 1
			clear(edges)
		}
		m.take(int(size + text))
	}
	if p.link == nil {
		return false
	}
	limit := time.Duration(0)
	if changed {
		p.hold()
		limit = processInputWait
	}
	// send copies the original report, including its edges, before returning.
	p.tell(limit, p.page, [4]uint32{}, nil, seen)
	return true
}

// renew goes on with the page in a new process, before that hears anything.
func (p *processPage) renew() { C.proc_page_renew(p.instance()) }

// recall tells a new process what the controls show, but not the click that the last one
// may have ended with.
func (p *processPage) recall() { p.tell(0, 0, [4]uint32{}, nil, p.widgets) }

func (p *processPage) hold() {
	ids := slices.Collect(maps.Keys(p.held))
	C.proc_page_hold(p.instance(), (*C.uint64_t)(unsafe.SliceData(ids)), C.size_t(len(ids)))
}

// show makes the next declaration use what arrived and what it accounts for.
func (p *processPage) show(box pageInbox) {
	if box.page != 0 && p.link != nil {
		p.link.send(procSeen, 0, make([]byte, C.sizeof_ProcSeen)) // it may go on by itself
	}
	held := len(p.held)
	maps.DeleteFunc(p.held, func(_ uint64, number uint32) bool { return number <= box.seen })
	released := len(p.held) != held
	if released {
		p.hold()
	}
	if box.calls != nil {
		p.page, p.shown = box.page, true
		C.proc_page_set(p.instance(), wireBytes(*box.calls), C.size_t(len(*box.calls)))
	}
	if box.drawings != nil {
		C.proc_page_paint(p.instance(), wireBytes(*box.drawings), C.size_t(len(*box.drawings)))
	}
	for _, image := range box.images {
		C.proc_page_image(p.instance(), C.uint64_t(image.number), wireBytes(image.data), C.size_t(len(image.data)))
	}
	if len(box.orders) != 0 {
		C.proc_page_order(p.instance(), wireBytes(box.orders), C.size_t(len(box.orders)))
	}
	if released || box.calls != nil || box.drawings != nil || len(box.orders) != 0 {
		p.slot.Invalidate()
	}
}
