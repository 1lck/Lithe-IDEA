package prompt

import (
	"math/bits"
	"strings"
	"unicode"
	"unicode/utf8"
)

// StripAnsi removes CSI, OSC, DCS, APC, PM, SOS, and lone ESC sequences from s.
// Carriage returns are removed as well so terminal rows parse cleanly, and the
// specks of an animation behind the text become spaces.
func StripAnsi(s string) string {
	return dropSpecks(stripEscapes(s))
}

// dropSpecks blanks out braille characters of one or two dots. Codex lets them
// drift across its whole screen, input box included; the spinners of the CLIs
// have three dots or more.
func dropSpecks(s string) string {
	const first, last = '\u2800', '\u28ff'
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= first && r <= last }) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r >= first && r <= last && bits.OnesCount32(uint32(r-first)) <= 2 {
			return ' '
		}
		return r
	}, s)
}

func stripEscapes(s string) string {
	if !strings.ContainsAny(s, "\x1b\r") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\r' {
			continue
		}
		if c != 0x1b {
			b.WriteByte(c)
			continue
		}
		if i+1 >= len(s) {
			break
		}
		switch s[i+1] {
		case '[':
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
		case ']', 'P', '_', '^', 'X':
			j := i + 2
			for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
				j++
			}
			if j < len(s) && s[j] == 0x1b {
				j++
			}
			i = j
		default:
			_, n := utf8.DecodeRuneInString(s[i+1:])
			i += n
		}
	}
	return b.String()
}

// Graphemes splits s into rough grapheme clusters: a base rune with following
// combining marks, variation selectors, skin tones, and ZWJ sequences.
func Graphemes(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		_, n := utf8.DecodeRuneInString(s[i:])
		j := i + n
		for j < len(s) {
			r, m := utf8.DecodeRuneInString(s[j:])
			if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) ||
				(r >= 0xFE00 && r <= 0xFE0F) || (r >= 0x1F3FB && r <= 0x1F3FF) {
				j += m
				continue
			}
			if r == 0x200D && j+m < len(s) {
				_, k := utf8.DecodeRuneInString(s[j+m:])
				j += m + k
				continue
			}
			break
		}
		out = append(out, s[i:j])
		i = j
	}
	return out
}

var wideRanges = [][2]rune{
	{0x1100, 0x115f},
	{0x2e80, 0x303e},
	{0x3041, 0x33ff},
	{0x3400, 0x4dbf},
	{0x4e00, 0x9fff},
	{0xa000, 0xa4cf},
	{0xac00, 0xd7a3},
	{0xf900, 0xfaff},
	{0xfe30, 0xfe4f},
	{0xff00, 0xff60},
	{0xffe0, 0xffe6},
	{0x20000, 0x3fffd},
}

// CellWidth returns 2 for East Asian wide characters and emoji, otherwise 1.
func CellWidth(ch string) int {
	r, _ := utf8.DecodeRuneInString(ch)
	if r < 0x80 && len(ch) == 1 {
		return 1
	}
	if strings.ContainsRune(ch, 0xFE0F) ||
		(r >= 0x1F300 && r <= 0x1FAFF) ||
		(r >= 0x2600 && r <= 0x27BF && strings.ContainsRune(ch, 0xFE0F)) {
		return 2
	}
	for _, w := range wideRanges {
		if r >= w[0] && r <= w[1] {
			return 2
		}
	}
	return 1
}

// CellsOf returns how many terminal cells s occupies.
func CellsOf(s string) int {
	n := 0
	for _, g := range Graphemes(s) {
		n += CellWidth(g)
	}
	return n
}

func firstWordCells(s string) int {
	n := 0
	for _, g := range Graphemes(s) {
		if strings.TrimSpace(g) == "" {
			break
		}
		n += CellWidth(g)
	}
	return n
}

func firstGrapheme(s string) string {
	if g := Graphemes(s); len(g) > 0 {
		return g[0]
	}
	return ""
}

func lastWordCells(s string) int {
	g := Graphemes(s)
	n := 0
	for k := len(g) - 1; k >= 0 && strings.TrimSpace(g[k]) != ""; k-- {
		n += CellWidth(g[k])
	}
	return n
}

func prefixColumns(line string, columns int) string {
	col := 0
	var b strings.Builder
	for _, ch := range Graphemes(line) {
		col += CellWidth(ch)
		if col > columns {
			break
		}
		b.WriteString(ch)
	}
	return b.String()
}

func screenWidth(raw []string) int {
	w := 0
	for _, l := range raw {
		w = max(w, CellsOf(strings.TrimRight(l, " ")))
	}
	return w
}
