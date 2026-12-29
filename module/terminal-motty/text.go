//go:build mottyplugin && vivatext

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"lithe.local/mottyterminal/internal/term"
)

//export mottyText
func mottyText(m *C.Motty, e *C.VivaTextEvent, state *C.VivaTextState) C.int32_t {
	p := instance(m)
	text, valid := vivaString(e.text)
	if !valid || !p.canInput() {
		return C.VIVA_ERR_INVALID_ARG
	}
	next := C.VivaTextState{size: state.size}
	marked := ""
	if e.kind == C.VIVA_TEXT_EVENT_SET_MARKED {
		marked = text
	}
	p.compose(marked)
	switch e.kind {
	case C.VIVA_TEXT_EVENT_SET_MARKED:
		n := C.uint32_t(utf8.RuneCountInString(text))
		if e.marked_start > n || e.marked_end > n {
			return C.VIVA_ERR_INVALID_ARG
		}
		if n != 0 {
			// Viva copies the returned span after this callback. Never leave
			// an address into a Go string (or the borrowed event) in state.
			C.free(p.marked)
			p.marked = C.CBytes([]byte(text))
			next.value.data = (*C.char)(p.marked)
			next.value.len = e.text.len
			next.flags = C.VIVA_TEXT_STATE_COMPOSING
			next.composition_end = n
			next.selection_start, next.selection_end = e.marked_start, e.marked_end
		}
	case C.VIVA_TEXT_EVENT_INSERT:
		if !p.input([]byte(text)) {
			return C.VIVA_ERR_INTERNAL
		}
	case C.VIVA_TEXT_EVENT_PASTE, C.VIVA_TEXT_EVENT_PASTE_NO_TEXT:
		if !p.input(term.EncodePaste(text, p.screen.Modes().BracketedPaste)) {
			return C.VIVA_ERR_INTERNAL
		}
	case C.VIVA_TEXT_EVENT_COMMAND:
		var key gfx.Key
		switch e.command {
		case C.VIVA_TEXT_COMMAND_INSERT_NEWLINE, C.VIVA_TEXT_COMMAND_INSERT_LINE_BREAK:
			key = gfx.KeyEnter
		case C.VIVA_TEXT_COMMAND_INSERT_TAB:
			key = gfx.KeyTab
		case C.VIVA_TEXT_COMMAND_DELETE_BACKWARD:
			key = gfx.KeyBackspace
		case C.VIVA_TEXT_COMMAND_DELETE_FORWARD:
			key = gfx.KeyDelete
		default:
			return C.VIVA_ERR_INVALID_ARG
		}
		if !p.key(gfx.KeyEvent{Key: key}) {
			return C.VIVA_ERR_INTERNAL
		}
	case C.VIVA_TEXT_EVENT_UNMARK, C.VIVA_TEXT_EVENT_CANCEL_COMPOSITION:
		// Discard preedit; only insert events commit bytes to the stream.
	default:
		return C.VIVA_ERR_INVALID_ARG
	}
	*state = next
	return C.VIVA_OK
}
