//go:build cgo

package nativeplugin

/*
#include "terminal_process.h"
#include "process_viva.h"
*/
import "C"

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
)

// The messages are terminal_process.h's: cgo reads the numbers from there.
const (
	terminalLineBytes = C.sizeof_ProcLine
	terminalRunBytes  = C.sizeof_VGridRun

	procConfigure  = C.PROC_CONFIGURE
	procViewport   = C.PROC_VIEWPORT
	procPrefill    = C.PROC_PREFILL
	procStart      = C.PROC_START
	procOutput     = C.PROC_OUTPUT
	procOutputEnd  = C.PROC_OUTPUT_END
	procPassedOn   = C.PROC_PASSED_ON
	procShown      = C.PROC_SHOWN
	procCell       = C.PROC_CELL
	procLook       = C.PROC_LOOK
	procKey        = C.PROC_KEY
	procPointer    = C.PROC_POINTER
	procScroll     = C.PROC_SCROLL
	procText       = C.PROC_TEXT
	procCopy       = C.PROC_COPY
	procSnapshot   = C.PROC_SNAPSHOT
	procFind       = C.PROC_FIND
	procClear      = C.PROC_CLEAR
	procBeginClose = C.PROC_BEGIN_CLOSE
	procSync       = C.PROC_SYNC
	procReplay     = C.PROC_REPLAY

	procTaken     = C.PROC_TAKEN
	procInput     = C.PROC_INPUT
	procResize    = C.PROC_RESIZE
	procEvent     = C.PROC_EVENT
	procFrame     = C.PROC_FRAME
	procImage     = C.PROC_IMAGE
	procImageGone = C.PROC_IMAGE_GONE
	procMeasure   = C.PROC_MEASURE

	procPaintRect   = C.PROC_PAINT_RECT
	procPaintClip   = C.PROC_PAINT_CLIP
	procPaintUnclip = C.PROC_PAINT_UNCLIP
	procPaintImage  = C.PROC_PAINT_IMAGE
	procPaintGrid   = C.PROC_PAINT_GRID

	procReadWindow = C.PROC_READ_WINDOW

	terminalMaxImages = 256
)

type terminalLink = processLink[terminalInbox]

// terminalInbox is what arrived since the UI thread last looked.
type terminalInbox struct {
	frame  *terminalFrame
	input  []byte
	size   *[4]uint32
	cells  []terminalCell
	events []json.RawMessage
	taken  int
	parted *processAnswer // to the question that doze asked

	starved bool // the UI thread waits for room to send more output
}

type terminalCell struct {
	face          uint32
	size          float32
	width, height float32
}

var terminalSurface = processSurface[terminalInbox]{
	descriptor: terminalVivaSymbol,
	entry:      "lithe_native_terminal_bind_v1",
	refused:    terminalRefused(ErrTerminalEntry),
	receiver: func() func(*terminalLink, uint32, []byte) error {
		images := make(map[uint64]gfx.Bitmap)
		return func(l *terminalLink, kind uint32, body []byte) error { return receiveTerminal(l, images, kind, body) }
	},
}

func (o *TerminalOptions) startProcess(ctx context.Context, allowed TerminalFeatures, selection []byte) (*terminalLink, error) {
	return startProcess(ctx, Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256}, o.Execution.Executable, o.Wake,
		&terminalSurface, append(appendWords(nil, uint32(allowed), uint32(o.RequiredFeatures)), selection...))
}

func terminalRefused(noEntry error) func(int32) error {
	return func(status int32) error {
		switch status {
		case C.PROC_NO_ENTRY:
			return noEntry
		case C.PROC_OTHER_VIVA:
			return ErrTerminalViva
		case C.PROC_BAD_TABLE:
			return errors.New("nativeplugin: invalid terminal function table")
		}
		return &TerminalCallError{Operation: "bind", Status: TerminalFailed}
	}
}

func receiveTerminal(l *terminalLink, images map[uint64]gfx.Bitmap, kind uint32, body []byte) error {
	m := wireReader{data: body}
	switch kind {
	case procTaken:
		n := m.u32()
		l.arrive(func(box *terminalInbox) bool { box.taken += int(n); return box.starved })
	case procInput:
		l.arrive(func(box *terminalInbox) bool { box.input = append(box.input, body...); return true })
	case procResize:
		size := [4]uint32{m.u32(), m.u32(), m.u32(), m.u32()}
		l.arrive(func(box *terminalInbox) bool { box.size = &size; return true })
	case procEvent:
		if terminalObject(body) {
			event := bytes.Clone(body)
			l.arrive(func(box *terminalInbox) bool { box.events = append(box.events, event); return true })
		}
	case procFrame:
		frame, err := decodeTerminalFrame(body, images)
		if err != nil {
			return err
		}
		l.arrive(func(box *terminalInbox) bool { box.frame = frame; return true })
	case procImage:
		handle := m.u64()
		if m.bad || len(images) >= terminalMaxImages {
			return errProcessMessage
		}
		// log-exempt: 预期的缺失：a picture that cannot be decoded stays blank, as in the desktop's own process.
		if picture, err := capi.NewImage(m.rest()); err == nil {
			images[handle] = terminalBitmap(picture.Bitmap())
		}
	case procImageGone:
		delete(images, m.u64())
	case procMeasure:
		cell := terminalCell{face: m.u32(), size: m.f32()}
		if !validMonoFace(cell.face) || !(cell.size > 0 && cell.size <= 512) {
			return errProcessMessage
		}
		l.arrive(func(box *terminalInbox) bool { box.cells = append(box.cells, cell); return true })
	default:
		return errProcessMessage
	}
	if m.bad {
		return errProcessMessage
	}
	return nil
}
