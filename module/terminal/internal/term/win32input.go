package term

import (
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
)

// EncodeWin32Key turns a key event into one win32-input-mode packet:
//
//	CSI Vk ; Sc ; Uc ; Kd ; Cs ; Rc _
//
// Vk and Sc are the Windows virtual-key and scan codes, Uc the UTF-16 code
// unit (zero for a key that types nothing), Kd 1 for a press and 0 for a
// release, Cs the console control-key bitset and Rc the repeat count. It
// returns nil when the event carries no console identity, which is every key
// on a platform without one.
func EncodeWin32Key(event gfx.KeyEvent) []byte {
	key := event.Win32
	if key.VirtualKey == 0 && key.Unicode == 0 {
		virtualKey, scanCode, ok := win32NamedKey(event.Key)
		if !ok {
			return nil
		}
		key.VirtualKey = virtualKey
		key.ScanCode = scanCode
		key.ControlState = win32ControlState(event.Modifiers)
	}
	down := 1
	if event.Release {
		down = 0
	}
	repeat := key.Repeat
	if repeat == 0 {
		repeat = 1
	}
	b := make([]byte, 0, 32)
	b = append(b, "\x1b["...)
	b = strconv.AppendUint(b, uint64(key.VirtualKey), 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(key.ScanCode), 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(key.Unicode), 10)
	b = append(b, ';')
	b = strconv.AppendInt(b, int64(down), 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(key.ControlState), 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(repeat), 10)
	return append(b, '_')
}

func win32NamedKey(key gfx.Key) (virtualKey uint16, scanCode uint16, ok bool) {
	switch key {
	case gfx.KeyEscape:
		return 27, 0x01, true
	case gfx.KeyEnter:
		return 13, 0x1c, true
	case gfx.KeyTab:
		return 9, 0x0f, true
	case gfx.KeyBackspace:
		return 8, 0x0e, true
	case gfx.KeyInsert:
		return 45, 0x52, true
	case gfx.KeyDelete:
		return 46, 0x53, true
	case gfx.KeyLeft:
		return 37, 0x4b, true
	case gfx.KeyRight:
		return 39, 0x4d, true
	case gfx.KeyUp:
		return 38, 0x48, true
	case gfx.KeyDown:
		return 40, 0x50, true
	case gfx.KeyPageUp:
		return 33, 0x49, true
	case gfx.KeyPageDown:
		return 34, 0x51, true
	case gfx.KeyHome:
		return 36, 0x47, true
	case gfx.KeyEnd:
		return 35, 0x4f, true
	}
	return 0, 0, false
}

func win32ControlState(modifiers gfx.Modifiers) uint16 {
	var state uint16
	if modifiers&gfx.ModifierShift != 0 {
		state |= 0x10
	}
	if modifiers&gfx.ModifierControl != 0 {
		state |= 0x08
	}
	if modifiers&gfx.ModifierAlt != 0 {
		state |= 0x02
	}
	return state
}

func Win32LogicalKey(event gfx.KeyEvent) []byte {
	if event.Release || event.Key.IsModifier() {
		return nil
	}
	uc, vk := event.Win32.Unicode, event.Win32.VirtualKey
	rc := int(event.Win32.Repeat)
	if rc == 0 {
		rc = 1
	}
	var dst []byte
	if uc > 0 {
		if utf16.IsSurrogate(rune(uc)) {
			return nil
		}
		var buf [utf8.UTFMax]byte
		var b []byte
		switch uc {
		case 13:
			b = []byte("\r")
		case 8:
			b = []byte{0x7f}
		case 9:
			b = []byte("\t")
		case 27:
			b = []byte("\x1b")
		default:
			if uc < 32 {
				b = []byte{byte(uc)}
			} else {
				n := utf8.EncodeRune(buf[:], rune(uc))
				b = buf[:n]
			}
		}
		for i := 0; i < rc; i++ {
			dst = append(dst, b...)
		}
		return dst
	}
	var seq string
	switch vk {
	case 38: // Up
		seq = "\x1b[A"
	case 40: // Down
		seq = "\x1b[B"
	case 39: // Right
		seq = "\x1b[C"
	case 37: // Left
		seq = "\x1b[D"
	case 36: // Home
		seq = "\x1b[H"
	case 35: // End
		seq = "\x1b[F"
	case 33: // PageUp
		seq = "\x1b[5~"
	case 34: // PageDown
		seq = "\x1b[6~"
	case 45: // Insert
		seq = "\x1b[2~"
	case 46: // Delete
		seq = "\x1b[3~"
	case 27: // Escape
		seq = "\x1b"
	}
	if seq == "" {
		seq = string(EncodeKeyEvent(event, 0, false, DeleteByte))
	}
	if seq != "" {
		for i := 0; i < rc; i++ {
			dst = append(dst, seq...)
		}
	}
	return dst
}
