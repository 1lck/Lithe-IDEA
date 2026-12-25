package pty

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// TerminalInput represents either named keys or raw text to send to a PTY.
type TerminalInput struct {
	Keys []string
	Text string
}

// KeyPress models a UI key event (DOM/desktop key + physical code + modifiers).
type KeyPress struct {
	Key, Code              string
	Meta, Ctrl, Alt, Shift bool
}

var namedDOMKeys = map[string]string{
	"Enter":      "enter",
	"Tab":        "tab",
	"Escape":     "esc",
	"Backspace":  "backspace",
	"ArrowUp":    "up",
	"ArrowDown":  "down",
	"ArrowLeft":  "left",
	"ArrowRight": "right",
}

var xtermFinal = map[string]string{"Home": "H", "End": "F"}
var xtermNum = map[string]int{"Insert": 2, "Delete": 3, "PageUp": 5, "PageDown": 6}

var codeChars = map[string]string{
	"Space":        "space",
	"Minus":        "-",
	"Equal":        "=",
	"BracketLeft":  "[",
	"BracketRight": "]",
	"Backslash":    "\\",
	"Semicolon":    ";",
	"Quote":        "'",
	"Comma":        ",",
	"Period":       ".",
	"Slash":        "/",
	"Backquote":    "`",
}

var (
	reFKey    = regexp.MustCompile(`^F([1-9]|1[0-2])$`)
	reCodeKey = regexp.MustCompile(`^(?:Key([A-Z])|Digit([0-9]))$`)
)

// TerminalKeyInput translates a desktop/DOM key press into PTY keys or xterm
// escape bytes, returning nil when plain text input should handle it.
func TerminalKeyInput(e KeyPress) *TerminalInput {
	if e.Meta {
		if e.Ctrl || e.Alt {
			return nil
		}
		switch e.Key {
		case "ArrowLeft":
			return &TerminalInput{Keys: []string{"ctrl+a"}}
		case "ArrowRight":
			return &TerminalInput{Keys: []string{"ctrl+e"}}
		case "Backspace":
			return &TerminalInput{Keys: []string{"ctrl+u"}}
		}
		return nil
	}
	m := 1
	if e.Shift {
		m++
	}
	if e.Alt {
		m += 2
	}
	if e.Ctrl {
		m += 4
	}
	if f, ok := xtermFinal[e.Key]; ok {
		if m > 1 {
			return &TerminalInput{Text: "\x1b[1;" + strconv.Itoa(m) + f}
		}
		return &TerminalInput{Text: "\x1b[" + f}
	}
	if n, ok := xtermNum[e.Key]; ok {
		if m > 1 {
			return &TerminalInput{Text: "\x1b[" + strconv.Itoa(n) + ";" + strconv.Itoa(m) + "~"}
		}
		return &TerminalInput{Text: "\x1b[" + strconv.Itoa(n) + "~"}
	}
	var ms []string
	if e.Ctrl {
		ms = append(ms, "ctrl")
	}
	if e.Alt {
		ms = append(ms, "alt")
	}
	if e.Shift {
		ms = append(ms, "shift")
	}
	mods := strings.Join(ms, "+")
	named, ok := namedDOMKeys[e.Key]
	if !ok && reFKey.MatchString(e.Key) {
		named, ok = strings.ToLower(e.Key), true
	}
	if ok {
		if mods != "" {
			return &TerminalInput{Keys: []string{mods + "+" + named}}
		}
		return &TerminalInput{Keys: []string{named}}
	}
	if !e.Ctrl && !e.Alt {
		return nil
	}
	key := ""
	if sm := reCodeKey.FindStringSubmatch(e.Code); sm != nil {
		key = strings.ToLower(sm[1] + sm[2])
	} else {
		key = codeChars[e.Code]
	}
	if key == "" {
		return nil
	}
	return &TerminalInput{Keys: []string{mods + "+" + key}}
}

// EncodeKey encodes a symbolic key name (such as "enter", "esc", "up", "down",
// "space", "ctrl+k", "alt+j", "shift+tab", "1", "y") into VT100/xterm bytes.
func EncodeKey(key string, appCursor bool) []byte {
	k := strings.TrimSpace(key)
	if k == "" {
		return nil
	}
	low := strings.ToLower(k)

	// Parse modifier prefixes (ctrl+, alt+, shift+).
	var ctrl, alt, shift bool
	base := low
	for {
		if rest, ok := strings.CutPrefix(base, "ctrl+"); ok {
			ctrl = true
			base = rest
		} else if rest, ok := strings.CutPrefix(base, "alt+"); ok {
			alt = true
			base = rest
		} else if rest, ok := strings.CutPrefix(base, "shift+"); ok {
			shift = true
			base = rest
		} else {
			break
		}
	}

	modCode := 1
	if shift {
		modCode += 1
	}
	if alt {
		modCode += 2
	}
	if ctrl {
		modCode += 4
	}

	switch base {
	case "enter", "return":
		if ctrl || shift || alt {
			return []byte(fmt.Sprintf("\x1b[13;%du", modCode))
		}
		return []byte{'\r'}
	case "tab":
		if shift && !ctrl && !alt {
			return []byte("\x1b[Z")
		}
		return []byte{'\t'}
	case "esc", "escape":
		return []byte{0x1b}
	case "backspace":
		if alt {
			return []byte{0x1b, 0x7f}
		}
		return []byte{0x7f}
	case "space":
		if ctrl {
			return []byte{0x00}
		}
		if alt {
			return []byte{0x1b, ' '}
		}
		return []byte{' '}
	case "up":
		return encodeArrow('A', modCode, appCursor)
	case "down":
		return encodeArrow('B', modCode, appCursor)
	case "right":
		return encodeArrow('C', modCode, appCursor)
	case "left":
		return encodeArrow('D', modCode, appCursor)
	case "home":
		if modCode > 1 {
			return []byte(fmt.Sprintf("\x1b[1;%dH", modCode))
		}
		return []byte("\x1b[H")
	case "end":
		if modCode > 1 {
			return []byte(fmt.Sprintf("\x1b[1;%dF", modCode))
		}
		return []byte("\x1b[F")
	case "insert":
		return encodeTildeKey(2, modCode)
	case "delete":
		return encodeTildeKey(3, modCode)
	case "pgup", "pageup":
		return encodeTildeKey(5, modCode)
	case "pgdn", "pagedown":
		return encodeTildeKey(6, modCode)
	}

	// Function keys f1..f12
	if strings.HasPrefix(base, "f") && len(base) >= 2 && len(base) <= 3 {
		if n, err := strconv.Atoi(base[1:]); err == nil && n >= 1 && n <= 12 {
			return encodeFKey(n, modCode)
		}
	}

	// Single ASCII character with optional ctrl/alt.
	if len(base) == 1 {
		ch := base[0]
		if !ctrl && !alt && !shift && len(k) == 1 {
			// Preserve original case for plain single-char keys.
			return []byte{k[0]}
		}
		if shift && !ctrl && !alt && ch >= 'a' && ch <= 'z' {
			ch = ch - 'a' + 'A'
		}
		var out []byte
		if alt {
			out = append(out, 0x1b)
		}
		if ctrl {
			switch {
			case ch >= 'a' && ch <= 'z':
				out = append(out, ch-'a'+1)
			case ch == '[':
				out = append(out, 0x1b)
			case ch == '\\':
				out = append(out, 0x1c)
			case ch == ']':
				out = append(out, 0x1d)
			default:
				out = append(out, ch&0x1f)
			}
			return out
		}
		out = append(out, ch)
		return out
	}

	// Fallback: literal bytes.
	return []byte(k)
}

func encodeArrow(dir byte, modCode int, appCursor bool) []byte {
	if modCode > 1 {
		return []byte(fmt.Sprintf("\x1b[1;%d%c", modCode, dir))
	}
	if appCursor {
		return []byte{0x1b, 'O', dir}
	}
	return []byte{0x1b, '[', dir}
}

func encodeTildeKey(num, modCode int) []byte {
	if modCode > 1 {
		return []byte(fmt.Sprintf("\x1b[%d;%d~", num, modCode))
	}
	return []byte(fmt.Sprintf("\x1b[%d~", num))
}

func encodeFKey(n, modCode int) []byte {
	if n <= 4 {
		letter := byte('P' + n - 1)
		if modCode > 1 {
			return []byte(fmt.Sprintf("\x1b[1;%d%c", modCode, letter))
		}
		return []byte{0x1b, 'O', letter}
	}
	codes := map[int]int{
		5: 15, 6: 17, 7: 18, 8: 19,
		9: 20, 10: 21, 11: 23, 12: 24,
	}
	return encodeTildeKey(codes[n], modCode)
}

// EncodePaste normalizes line endings to CR and optionally wraps text in
// xterm bracketed-paste escapes (always for multiline text, or when bracketed
// paste mode is enabled).
func EncodePaste(text string, bracketed bool) []byte {
	t := strings.ReplaceAll(text, "\r\n", "\r")
	t = strings.ReplaceAll(t, "\n", "\r")
	if bracketed || strings.Contains(t, "\r") {
		return []byte("\x1b[200~" + t + "\x1b[201~")
	}
	return []byte(t)
}

// WheelInput encodes mouse wheel notches in SGR format (negative = scroll up).
func WheelInput(notches int) string {
	one := "\x1b[<65;1;1M"
	if notches < 0 {
		one = "\x1b[<64;1;1M"
	}
	n := notches
	if n < 0 {
		n = -n
	}
	return strings.Repeat(one, min(n, 10))
}
