package pty

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"alma-herdr/core"
)

// ColorKind describes how a terminal Cell color should be resolved by a UI theme.
type ColorKind uint8

const (
	ColorDefault ColorKind = iota
	ColorANSI              // 0..15 standard/bright ANSI palette index in R
	ColorRGB               // 24-bit RGB in R, G, B
)

// Color represents a terminal foreground or background color.
type Color struct {
	Kind    ColorKind
	R, G, B uint8
}

// Style is the SGR attribute state attached to a terminal cell.
type Style struct {
	Fg        Color
	Bg        Color
	Bold      bool
	Dim       bool
	Italic    bool
	Underline bool
	Inverse   bool
}

// Cell is one character cell in the VT100 screen grid.
type Cell struct {
	Rune         rune
	Width        uint8 // 1 for normal, 2 for wide (CJK/emoji), 0 for trailing half of a wide cell
	Continuation bool  // true on the second cell of a double-width character
	Style        Style
}

// ScreenSnapshot is an immutable snapshot of the VT100 terminal grid suitable
// for both prompt screen-scraping and Viva's Terminal fallback view.
type ScreenSnapshot struct {
	Cols          int
	Rows          int
	CursorCol     int
	CursorRow     int
	CursorVisible bool
	AltScreen     bool
	Title         string
	Above         int // lines kept that scrolled off the top
	AboveFirst    int // the number of the first of them, see HistoryRows
	Grid          [][]Cell
	Lines         []string // plain text per row (trailing spaces trimmed)
	ANSILines     []string // SGR-styled text per row (preserves dim/bold/colors)
}

// PlainText returns the screen lines joined by newlines with trailing blank lines trimmed.
func (s ScreenSnapshot) PlainText() string {
	end := len(s.Lines)
	for end > 0 && strings.TrimSpace(s.Lines[end-1]) == "" {
		end--
	}
	return strings.Join(s.Lines[:end], "\n")
}

// ANSIText returns the SGR-styled screen lines joined by newlines with trailing blank lines trimmed.
func (s ScreenSnapshot) ANSIText() string {
	end := len(s.ANSILines)
	for end > 0 && strings.TrimSpace(s.Lines[end-1]) == "" {
		end--
	}
	return strings.Join(s.ANSILines[:end], "\n")
}

// ToTerminalSnapshot converts this VT100 snapshot into the shared core.TerminalSnapshot
// consumed by Viva's Terminal fallback view and prompt scraper.
func (s ScreenSnapshot) ToTerminalSnapshot() core.TerminalSnapshot {
	cells := make([][]core.TerminalCell, len(s.Grid))
	for r, row := range s.Grid {
		dst := make([]core.TerminalCell, len(row))
		for c, cell := range row {
			dst[c] = cell.terminal()
		}
		cells[r] = dst
	}
	lines := append([]string(nil), s.Lines...)
	return core.TerminalSnapshot{
		Cols:       s.Cols,
		Rows:       s.Rows,
		CursorRow:  s.CursorRow,
		CursorCol:  s.CursorCol,
		Above:      s.Above,
		AboveFirst: s.AboveFirst,
		Cells:      cells,
		Lines:      lines,
		ANSI:       s.ANSIText(),
		UpdatedAt:  time.Now(),
	}
}

func (c Cell) terminal() core.TerminalCell {
	w := c.Width
	if c.Continuation {
		w = 0
	}
	return core.TerminalCell{
		Rune:      c.Rune,
		Width:     w,
		FG:        encodeTerminalColor(c.Style.Fg),
		BG:        encodeTerminalColor(c.Style.Bg),
		Bold:      c.Style.Bold,
		Dim:       c.Style.Dim,
		Italic:    c.Style.Italic,
		Underline: c.Style.Underline,
		Inverse:   c.Style.Inverse,
	}
}

func encodeTerminalColor(c Color) uint32 {
	switch c.Kind {
	case ColorRGB:
		return core.EncodeCellRGB(c.R, c.G, c.B)
	case ColorANSI:
		return core.EncodeCellANSI(c.R)
	}
	return 0
}

type parseState uint8

const (
	stateGround parseState = iota
	stateEsc
	stateEscCharset
	stateCSI
	stateOSC
	stateOSCEsc
	stateString // DCS, APC, PM, SOS
	stateStringEsc
)

type savedCursor struct {
	row, col int
	style    Style
}

type screenBuf struct {
	cells        [][]Cell
	curRow       int
	curCol       int
	wrapNext     bool
	scrollTop    int
	scrollBottom int
	saved        savedCursor
}

func newScreenBuf(cols, rows int) screenBuf {
	b := screenBuf{
		cells:        makeGrid(cols, rows),
		scrollTop:    0,
		scrollBottom: rows - 1,
	}
	return b
}

func makeGrid(cols, rows int) [][]Cell {
	grid := make([][]Cell, rows)
	for r := 0; r < rows; r++ {
		grid[r] = makeRow(cols)
	}
	return grid
}

func makeRow(cols int) []Cell {
	row := make([]Cell, cols)
	for c := 0; c < cols; c++ {
		row[c] = Cell{Rune: ' ', Width: 1}
	}
	return row
}

// Screen is a minimal thread-safe VT100/ANSI terminal screen emulator.
// It supports CSI cursor movement, erase, scroll regions, SGR attributes
// (basic, 256-color, truecolor, dim/bold/italic/underline/inverse), OSC titles,
// alternate screen buffer (?1049h/?1049l), bracketed paste (?2004h), and
// application cursor keys (?1h).
type Screen struct {
	mu sync.Mutex

	cols int
	rows int

	primary   screenBuf
	alternate screenBuf
	altActive bool
	history   history

	style         Style
	cursorVisible bool
	bracketed     bool
	appCursor     bool
	title         string

	mouse           int  // the mode the program asked for the mouse with, 0 for none
	mouseSGR        bool // it wants the reports that can name any cell
	alternateScroll bool // the wheel presses arrow keys on the alternate screen

	state   parseState
	csiBuf  []byte
	oscBuf  []byte
	utf8Buf [utf8.UTFMax]byte
	utf8Len int

	replies []byte // answers to the program's questions, not written back yet
	colors  core.TerminalColors
}

// NewScreen creates a VT100 screen buffer of the given dimensions.
func NewScreen(cols, rows int) *Screen {
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	return &Screen{
		cols:          cols,
		rows:          rows,
		primary:       newScreenBuf(cols, rows),
		alternate:     newScreenBuf(cols, rows),
		cursorVisible: true,
		colors:        darkTerminal,
	}
}

func (s *Screen) active() *screenBuf {
	if s.altActive {
		return &s.alternate
	}
	return &s.primary
}

// Write processes raw terminal output bytes into the screen buffer.
func (s *Screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, b := range p {
		s.feedByte(b)
	}
	return len(p), nil
}

// WriteString is a convenience wrapper around Write.
func (s *Screen) WriteString(str string) {
	_, _ = s.Write([]byte(str))
}

// Resize changes the screen dimensions, preserving visible content.
func (s *Screen) Resize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if cols == s.cols && rows == s.rows {
		return
	}
	for _, row := range s.primary.cells[:shrunkRows(s.primary, s.rows, rows)] {
		s.history.add(renderANSIRow(row))
	}
	s.primary = resizeBuf(s.primary, s.cols, s.rows, cols, rows)
	s.alternate = resizeBuf(s.alternate, s.cols, s.rows, cols, rows)
	s.cols = cols
	s.rows = rows
}

// shrunkRows is how many rows leave at the top when the screen gets less high:
// the bottom ones are kept if the cursor is there.
func shrunkRows(old screenBuf, oldRows, newRows int) int {
	if oldRows <= newRows || old.curRow < newRows {
		return 0
	}
	return min(old.curRow-newRows+1, oldRows-newRows)
}

func resizeBuf(old screenBuf, oldCols, oldRows, newCols, newRows int) screenBuf {
	nb := newScreenBuf(newCols, newRows)
	copyRows := min(oldRows, newRows)
	copyCols := min(oldCols, newCols)
	srcStart := shrunkRows(old, oldRows, newRows)
	for r := 0; r < copyRows; r++ {
		copy(nb.cells[r][:copyCols], old.cells[srcStart+r][:copyCols])
		// Do not leave a dangling wide character split at the new right edge.
		if copyCols > 0 && nb.cells[r][copyCols-1].Width == 2 {
			nb.cells[r][copyCols-1] = Cell{Rune: ' ', Width: 1}
		}
	}
	nb.curRow = clampInt(old.curRow-srcStart, 0, newRows-1)
	nb.curCol = clampInt(old.curCol, 0, newCols-1)
	nb.saved = savedCursor{
		row:   clampInt(old.saved.row-srcStart, 0, newRows-1),
		col:   clampInt(old.saved.col, 0, newCols-1),
		style: old.saved.style,
	}
	return nb
}

// Reset clears both buffers and resets parser state.
func (s *Screen) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked()
}

func (s *Screen) resetLocked() {
	s.primary = newScreenBuf(s.cols, s.rows)
	s.alternate = newScreenBuf(s.cols, s.rows)
	s.altActive = false
	s.history.clear()
	s.mouse, s.mouseSGR, s.alternateScroll = 0, false, false
	s.style = Style{}
	s.cursorVisible = true
	s.bracketed = false
	s.appCursor = false
	s.state = stateGround
	s.csiBuf = s.csiBuf[:0]
	s.oscBuf = s.oscBuf[:0]
	s.utf8Len = 0
}

// BracketedPaste reports whether the terminal requested bracketed paste mode (?2004h).
func (s *Screen) BracketedPaste() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bracketed
}

// AppCursorKeys reports whether application cursor keys mode (?1h) is active.
func (s *Screen) AppCursorKeys() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appCursor
}

// Title returns the latest OSC 0/2 window title.
func (s *Screen) Title() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.title
}

// PlainText returns the current screen as trimmed plain text.
func (s *Screen) PlainText() string {
	return s.Snapshot().PlainText()
}

// ANSIText returns the current screen with SGR escape sequences preserved.
func (s *Screen) ANSIText() string {
	return s.Snapshot().ANSIText()
}

// Snapshot captures an immutable copy of the current terminal screen.
func (s *Screen) Snapshot() ScreenSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	buf := s.active()
	grid := make([][]Cell, s.rows)
	lines := make([]string, s.rows)
	ansiLines := make([]string, s.rows)

	for r := 0; r < s.rows; r++ {
		row := make([]Cell, s.cols)
		copy(row, buf.cells[r])
		grid[r] = row
		lines[r] = renderPlainRow(row)
		ansiLines[r] = renderANSIRow(row)
	}
	above := len(s.history.lines)
	if s.altActive {
		above = 0
	}
	return ScreenSnapshot{
		Above:         above,
		AboveFirst:    s.history.first,
		Cols:          s.cols,
		Rows:          s.rows,
		CursorCol:     buf.curCol,
		CursorRow:     buf.curRow,
		CursorVisible: s.cursorVisible,
		AltScreen:     s.altActive,
		Title:         s.title,
		Grid:          grid,
		Lines:         lines,
		ANSILines:     ansiLines,
	}
}

func renderPlainRow(row []Cell) string {
	var b strings.Builder
	for _, c := range row {
		if c.Continuation {
			continue
		}
		if c.Rune == 0 {
			b.WriteByte(' ')
		} else {
			b.WriteRune(c.Rune)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func renderANSIRow(row []Cell) string {
	// Trim trailing default-style spaces.
	end := len(row)
	for end > 0 {
		c := row[end-1]
		if !c.Continuation && (c.Rune == 0 || c.Rune == ' ') && c.Style == (Style{}) {
			end--
		} else {
			break
		}
	}
	if end == 0 {
		return ""
	}
	var b strings.Builder
	var cur Style
	for i := 0; i < end; i++ {
		c := row[i]
		if c.Continuation {
			continue
		}
		if c.Style != cur {
			writeSGRTransition(&b, cur, c.Style)
			cur = c.Style
		}
		if c.Rune == 0 {
			b.WriteByte(' ')
		} else {
			b.WriteRune(c.Rune)
		}
	}
	if cur != (Style{}) {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

func writeSGRTransition(b *strings.Builder, prev, next Style) {
	if next == (Style{}) {
		b.WriteString("\x1b[0m")
		return
	}
	var codes []string
	if prev != (Style{}) {
		codes = append(codes, "0")
	}
	if next.Bold {
		codes = append(codes, "1")
	}
	if next.Dim {
		codes = append(codes, "2")
	}
	if next.Italic {
		codes = append(codes, "3")
	}
	if next.Underline {
		codes = append(codes, "4")
	}
	if next.Inverse {
		codes = append(codes, "7")
	}
	codes = appendColorSGR(codes, next.Fg, true)
	codes = appendColorSGR(codes, next.Bg, false)
	if len(codes) == 0 {
		b.WriteString("\x1b[0m")
		return
	}
	b.WriteString("\x1b[")
	b.WriteString(strings.Join(codes, ";"))
	b.WriteByte('m')
}

func appendColorSGR(codes []string, col Color, fg bool) []string {
	switch col.Kind {
	case ColorANSI:
		idx := int(col.R)
		if idx < 8 {
			base := 30
			if !fg {
				base = 40
			}
			codes = append(codes, fmt.Sprintf("%d", base+idx))
		} else {
			base := 90
			if !fg {
				base = 100
			}
			codes = append(codes, fmt.Sprintf("%d", base+idx-8))
		}
	case ColorRGB:
		p := "38"
		if !fg {
			p = "48"
		}
		codes = append(codes, fmt.Sprintf("%s;2;%d;%d;%d", p, col.R, col.G, col.B))
	}
	return codes
}

func (s *Screen) feedByte(b byte) {
	switch s.state {
	case stateGround:
		s.feedGround(b)
	case stateEsc:
		s.feedEsc(b)
	case stateEscCharset:
		s.state = stateGround
	case stateCSI:
		s.feedCSI(b)
	case stateOSC:
		s.feedOSC(b)
	case stateOSCEsc:
		if b == '\\' {
			s.handleOSC(string(s.oscBuf))
			s.oscBuf = s.oscBuf[:0]
			s.state = stateGround
		} else {
			s.oscBuf = append(s.oscBuf, 0x1b, b)
			s.state = stateOSC
		}
	case stateString:
		if b == 0x07 {
			s.state = stateGround
		} else if b == 0x1b {
			s.state = stateStringEsc
		}
	case stateStringEsc:
		if b == '\\' {
			s.state = stateGround
		} else if b != 0x1b {
			s.state = stateString
		}
	}
}

func (s *Screen) feedGround(b byte) {
	// If we are in the middle of a multi-byte UTF-8 sequence, continue it unless
	// a control byte interrupts.
	if s.utf8Len > 0 {
		if b&0xC0 == 0x80 && s.utf8Len < utf8.UTFMax {
			s.utf8Buf[s.utf8Len] = b
			s.utf8Len++
			if utf8.FullRune(s.utf8Buf[:s.utf8Len]) {
				r, _ := utf8.DecodeRune(s.utf8Buf[:s.utf8Len])
				s.utf8Len = 0
				s.putRune(r)
			}
			return
		}
		// Invalid continuation: flush replacement and process current byte normally.
		s.utf8Len = 0
	}

	switch b {
	case 0x1b:
		s.state = stateEsc
	case '\r':
		buf := s.active()
		buf.curCol = 0
		buf.wrapNext = false
	case '\n', '\v', '\f':
		s.lineFeed()
	case '\b':
		buf := s.active()
		buf.wrapNext = false
		if buf.curCol > 0 {
			buf.curCol--
		}
	case '\t':
		buf := s.active()
		buf.wrapNext = false
		nextTab := ((buf.curCol / 8) + 1) * 8
		if nextTab >= s.cols {
			nextTab = s.cols - 1
		}
		buf.curCol = nextTab
	case 0x07, 0x00, 0x0e, 0x0f:
		// BEL, NUL, SO, SI: ignore.
	default:
		if b < 0x20 || b == 0x7f {
			return
		}
		if b < 0x80 {
			s.putRune(rune(b))
			return
		}
		if b&0xC0 == 0xC0 {
			s.utf8Buf[0] = b
			s.utf8Len = 1
		}
	}
}

func (s *Screen) feedEsc(b byte) {
	switch b {
	case '[':
		s.csiBuf = s.csiBuf[:0]
		s.state = stateCSI
	case ']':
		s.oscBuf = s.oscBuf[:0]
		s.state = stateOSC
	case 'P', '_', '^', 'X':
		s.state = stateString
	case '(', ')', '*', '+':
		s.state = stateEscCharset
	case '7':
		buf := s.active()
		buf.saved = savedCursor{row: buf.curRow, col: buf.curCol, style: s.style}
		s.state = stateGround
	case '8':
		buf := s.active()
		buf.curRow = clampInt(buf.saved.row, 0, s.rows-1)
		buf.curCol = clampInt(buf.saved.col, 0, s.cols-1)
		buf.wrapNext = false
		s.style = buf.saved.style
		s.state = stateGround
	case 'D': // IND
		s.lineFeed()
		s.state = stateGround
	case 'E': // NEL
		buf := s.active()
		buf.curCol = 0
		s.lineFeed()
		s.state = stateGround
	case 'M': // RI (reverse index)
		s.reverseIndex()
		s.state = stateGround
	case 'c': // RIS (full reset)
		s.resetLocked()
	default:
		s.state = stateGround
	}
}

func (s *Screen) feedCSI(b byte) {
	if b == 0x1b {
		s.state = stateEsc
		return
	}
	if b >= 0x40 && b <= 0x7e {
		s.handleCSI(string(s.csiBuf), b)
		s.csiBuf = s.csiBuf[:0]
		s.state = stateGround
		return
	}
	if len(s.csiBuf) < 256 {
		s.csiBuf = append(s.csiBuf, b)
	}
}

func (s *Screen) feedOSC(b byte) {
	if b == 0x07 {
		s.handleOSC(string(s.oscBuf))
		s.oscBuf = s.oscBuf[:0]
		s.state = stateGround
		return
	}
	if b == 0x1b {
		s.state = stateOSCEsc
		return
	}
	if len(s.oscBuf) < 4096 {
		s.oscBuf = append(s.oscBuf, b)
	}
}

func (s *Screen) handleOSC(body string) {
	semi := strings.IndexByte(body, ';')
	if semi < 0 {
		return
	}
	code := body[:semi]
	if code == "0" || code == "2" {
		s.title = body[semi+1:]
	}
	s.answerOSC(code, body[semi+1:])
}

func (s *Screen) handleCSI(raw string, final byte) {
	buf := s.active()

	// Private modes (?...)
	if strings.HasPrefix(raw, "?") {
		params := parseCSIInts(raw[1:])
		if final == 'h' || final == 'l' {
			enable := final == 'h'
			for _, p := range params {
				s.handlePrivateMode(p, enable)
			}
		}
		return
	}
	// Ignore other private/intermediate prefixes like '>', '=', '<', '!'
	if len(raw) > 0 && (raw[0] == '>' || raw[0] == '<' || raw[0] == '=' || raw[0] == '!') {
		return
	}

	if final == 'm' {
		s.applySGR(raw)
		return
	}
	if final == 'c' || final == 'n' {
		s.answerCSI(raw, final)
		return
	}

	params := parseCSIInts(raw)
	arg := func(i, def int) int {
		if i < len(params) && params[i] > 0 {
			return params[i]
		}
		return def
	}
	arg0 := func(i, def int) int {
		if i < len(params) {
			return params[i]
		}
		return def
	}

	switch final {
	case 'A': // CUU
		buf.wrapNext = false
		buf.curRow = max(0, buf.curRow-arg(0, 1))
	case 'B': // CUD
		buf.wrapNext = false
		buf.curRow = min(s.rows-1, buf.curRow+arg(0, 1))
	case 'C': // CUF
		buf.wrapNext = false
		buf.curCol = min(s.cols-1, buf.curCol+arg(0, 1))
	case 'D': // CUB
		buf.wrapNext = false
		buf.curCol = max(0, buf.curCol-arg(0, 1))
	case 'E': // CNL
		buf.wrapNext = false
		buf.curRow = min(s.rows-1, buf.curRow+arg(0, 1))
		buf.curCol = 0
	case 'F': // CPL
		buf.wrapNext = false
		buf.curRow = max(0, buf.curRow-arg(0, 1))
		buf.curCol = 0
	case 'G': // CHA
		buf.wrapNext = false
		buf.curCol = clampInt(arg(0, 1)-1, 0, s.cols-1)
	case 'd': // VPA
		buf.wrapNext = false
		buf.curRow = clampInt(arg(0, 1)-1, 0, s.rows-1)
	case 'H', 'f': // CUP
		buf.wrapNext = false
		buf.curRow = clampInt(arg(0, 1)-1, 0, s.rows-1)
		buf.curCol = clampInt(arg(1, 1)-1, 0, s.cols-1)
	case 'J': // ED
		s.eraseDisplay(arg0(0, 0))
	case 'K': // EL
		s.eraseLine(arg0(0, 0))
	case 'L': // IL
		s.insertLines(arg(0, 1))
	case 'M': // DL
		s.deleteLines(arg(0, 1))
	case '@': // ICH
		s.insertChars(arg(0, 1))
	case 'P': // DCH
		s.deleteChars(arg(0, 1))
	case 'X': // ECH
		n := arg(0, 1)
		for c := buf.curCol; c < min(s.cols, buf.curCol+n); c++ {
			buf.cells[buf.curRow][c] = Cell{Rune: ' ', Width: 1, Style: s.style}
		}
	case 'S': // SU
		s.scrollUp(arg(0, 1))
	case 'T': // SD
		s.scrollDown(arg(0, 1))
	case 'r': // DECSTBM
		top := arg(0, 1) - 1
		bot := s.rows - 1
		if len(params) >= 2 && params[1] > 0 {
			bot = params[1] - 1
		}
		top = clampInt(top, 0, s.rows-1)
		bot = clampInt(bot, 0, s.rows-1)
		if top < bot {
			buf.scrollTop = top
			buf.scrollBottom = bot
		} else {
			buf.scrollTop = 0
			buf.scrollBottom = s.rows - 1
		}
		buf.curRow = 0
		buf.curCol = 0
		buf.wrapNext = false
	case 's':
		buf.saved = savedCursor{row: buf.curRow, col: buf.curCol, style: s.style}
	case 'u':
		buf.curRow = clampInt(buf.saved.row, 0, s.rows-1)
		buf.curCol = clampInt(buf.saved.col, 0, s.cols-1)
		buf.wrapNext = false
		s.style = buf.saved.style
	}
}

func (s *Screen) handlePrivateMode(mode int, enable bool) {
	switch mode {
	case 1:
		s.appCursor = enable
	case 9, 1000, 1002, 1003:
		s.mouse = 0
		if enable {
			s.mouse = mode
		}
	case 1006:
		s.mouseSGR = enable
	case 1007:
		s.alternateScroll = enable
	case 25:
		s.cursorVisible = enable
	case 2004:
		s.bracketed = enable
	case 47, 1047:
		s.altActive = enable
	case 1049:
		if enable {
			s.primary.saved = savedCursor{row: s.primary.curRow, col: s.primary.curCol, style: s.style}
			s.alternate = newScreenBuf(s.cols, s.rows)
			s.altActive = true
		} else {
			s.altActive = false
			s.primary.curRow = clampInt(s.primary.saved.row, 0, s.rows-1)
			s.primary.curCol = clampInt(s.primary.saved.col, 0, s.cols-1)
			s.primary.wrapNext = false
			s.style = s.primary.saved.style
		}
	}
}

func (s *Screen) putRune(r rune) {
	if r == unicode.ReplacementChar {
		return
	}
	w := runeCellWidth(r)
	if w == 0 {
		// Combining mark / zero-width: skip cell advance.
		return
	}

	buf := s.active()
	if buf.wrapNext {
		buf.curCol = 0
		s.lineFeed()
		buf.wrapNext = false
	}
	if w == 2 && buf.curCol == s.cols-1 {
		// Wide rune does not fit in the last column: pad and wrap.
		buf.cells[buf.curRow][buf.curCol] = Cell{Rune: ' ', Width: 1, Style: s.style}
		buf.curCol = 0
		s.lineFeed()
	}

	// If overwriting the trailing half of a wide rune, blank its leading half.
	if buf.cells[buf.curRow][buf.curCol].Continuation && buf.curCol > 0 {
		buf.cells[buf.curRow][buf.curCol-1] = Cell{Rune: ' ', Width: 1}
	}
	// If overwriting the leading half of a wide rune with a 1-cell rune, blank its trailing half.
	if w == 1 && buf.cells[buf.curRow][buf.curCol].Width == 2 && buf.curCol+1 < s.cols {
		buf.cells[buf.curRow][buf.curCol+1] = Cell{Rune: ' ', Width: 1}
	}

	buf.cells[buf.curRow][buf.curCol] = Cell{Rune: r, Width: uint8(w), Style: s.style}
	if w == 2 && buf.curCol+1 < s.cols {
		buf.cells[buf.curRow][buf.curCol+1] = Cell{Rune: 0, Width: 0, Continuation: true, Style: s.style}
	}

	if buf.curCol+w >= s.cols {
		buf.curCol = s.cols - 1
		buf.wrapNext = true
	} else {
		buf.curCol += w
	}
}

func (s *Screen) lineFeed() {
	buf := s.active()
	buf.wrapNext = false
	if buf.curRow == buf.scrollBottom {
		s.scrollUp(1)
	} else if buf.curRow < s.rows-1 {
		buf.curRow++
	}
}

func (s *Screen) reverseIndex() {
	buf := s.active()
	buf.wrapNext = false
	if buf.curRow == buf.scrollTop {
		s.scrollDown(1)
	} else if buf.curRow > 0 {
		buf.curRow--
	}
}

// scrollUp moves the scroll region up by n lines, as output at its end does.
func (s *Screen) scrollUp(n int) {
	s.keepScrolled(n)
	s.shiftUp(n)
}

func (s *Screen) shiftUp(n int) {
	buf := s.active()
	top, bot := buf.scrollTop, buf.scrollBottom
	if n <= 0 || top > bot {
		return
	}
	height := bot - top + 1
	if n >= height {
		for r := top; r <= bot; r++ {
			buf.cells[r] = makeRow(s.cols)
		}
		return
	}
	for r := top; r <= bot-n; r++ {
		buf.cells[r] = buf.cells[r+n]
	}
	for r := bot - n + 1; r <= bot; r++ {
		buf.cells[r] = makeRow(s.cols)
	}
}

func (s *Screen) scrollDown(n int) {
	buf := s.active()
	top, bot := buf.scrollTop, buf.scrollBottom
	if n <= 0 || top > bot {
		return
	}
	height := bot - top + 1
	if n >= height {
		for r := top; r <= bot; r++ {
			buf.cells[r] = makeRow(s.cols)
		}
		return
	}
	for r := bot; r >= top+n; r-- {
		buf.cells[r] = buf.cells[r-n]
	}
	for r := top; r < top+n; r++ {
		buf.cells[r] = makeRow(s.cols)
	}
}

func (s *Screen) insertLines(n int) {
	buf := s.active()
	if buf.curRow < buf.scrollTop || buf.curRow > buf.scrollBottom {
		return
	}
	oldTop := buf.scrollTop
	buf.scrollTop = buf.curRow
	s.scrollDown(n)
	buf.scrollTop = oldTop
}

func (s *Screen) deleteLines(n int) {
	buf := s.active()
	if buf.curRow < buf.scrollTop || buf.curRow > buf.scrollBottom {
		return
	}
	oldTop := buf.scrollTop
	buf.scrollTop = buf.curRow
	s.shiftUp(n)
	buf.scrollTop = oldTop
}

func (s *Screen) insertChars(n int) {
	buf := s.active()
	row := buf.cells[buf.curRow]
	if n >= s.cols-buf.curCol {
		for c := buf.curCol; c < s.cols; c++ {
			row[c] = Cell{Rune: ' ', Width: 1}
		}
		return
	}
	copy(row[buf.curCol+n:], row[buf.curCol:s.cols-n])
	for c := buf.curCol; c < buf.curCol+n; c++ {
		row[c] = Cell{Rune: ' ', Width: 1}
	}
}

func (s *Screen) deleteChars(n int) {
	buf := s.active()
	row := buf.cells[buf.curRow]
	if n >= s.cols-buf.curCol {
		for c := buf.curCol; c < s.cols; c++ {
			row[c] = Cell{Rune: ' ', Width: 1}
		}
		return
	}
	copy(row[buf.curCol:], row[buf.curCol+n:])
	for c := s.cols - n; c < s.cols; c++ {
		row[c] = Cell{Rune: ' ', Width: 1}
	}
}

func (s *Screen) eraseDisplay(mode int) {
	buf := s.active()
	switch mode {
	case 0: // cursor to end
		s.eraseLine(0)
		for r := buf.curRow + 1; r < s.rows; r++ {
			buf.cells[r] = makeRow(s.cols)
		}
	case 1: // start to cursor
		for r := 0; r < buf.curRow; r++ {
			buf.cells[r] = makeRow(s.cols)
		}
		s.eraseLine(1)
	case 3: // the lines above it
		s.history.clear()
	case 2: // entire screen
		for r := 0; r < s.rows; r++ {
			buf.cells[r] = makeRow(s.cols)
		}
	}
}

func (s *Screen) eraseLine(mode int) {
	buf := s.active()
	row := buf.cells[buf.curRow]
	switch mode {
	case 0:
		for c := buf.curCol; c < s.cols; c++ {
			row[c] = Cell{Rune: ' ', Width: 1}
		}
	case 1:
		for c := 0; c <= buf.curCol && c < s.cols; c++ {
			row[c] = Cell{Rune: ' ', Width: 1}
		}
	case 2:
		buf.cells[buf.curRow] = makeRow(s.cols)
	}
}

func (s *Screen) applySGR(raw string) {
	codes := parseSGRCodes(raw)
	for i := 0; i < len(codes); i++ {
		c := codes[i]
		switch {
		case c == 0:
			s.style = Style{}
		case c == 1:
			s.style.Bold = true
		case c == 2:
			s.style.Dim = true
		case c == 3:
			s.style.Italic = true
		case c == 4:
			s.style.Underline = true
		case c == 7:
			s.style.Inverse = true
		case c == 22:
			s.style.Bold, s.style.Dim = false, false
		case c == 23:
			s.style.Italic = false
		case c == 24:
			s.style.Underline = false
		case c == 27:
			s.style.Inverse = false
		case c >= 30 && c <= 37:
			s.style.Fg = Color{Kind: ColorANSI, R: uint8(c - 30)}
		case c >= 90 && c <= 97:
			s.style.Fg = Color{Kind: ColorANSI, R: uint8(c - 90 + 8)}
		case c == 39:
			s.style.Fg = Color{}
		case c >= 40 && c <= 47:
			s.style.Bg = Color{Kind: ColorANSI, R: uint8(c - 40)}
		case c >= 100 && c <= 107:
			s.style.Bg = Color{Kind: ColorANSI, R: uint8(c - 100 + 8)}
		case c == 49:
			s.style.Bg = Color{}
		case c == 38 || c == 48:
			var col Color
			if i+2 < len(codes) && codes[i+1] == 5 {
				col = indexedColor(codes[i+2])
				i += 2
			} else if i+4 < len(codes) && codes[i+1] == 2 {
				col = Color{
					Kind: ColorRGB,
					R:    uint8(clampInt(codes[i+2], 0, 255)),
					G:    uint8(clampInt(codes[i+3], 0, 255)),
					B:    uint8(clampInt(codes[i+4], 0, 255)),
				}
				i += 4
			}
			if c == 38 {
				s.style.Fg = col
			} else {
				s.style.Bg = col
			}
		}
	}
}

func indexedColor(n int) Color {
	switch {
	case n >= 0 && n < 16:
		return Color{Kind: ColorANSI, R: uint8(n)}
	case n >= 16 && n < 232:
		v := n - 16
		steps := [6]uint8{0, 95, 135, 175, 215, 255}
		return Color{Kind: ColorRGB, R: steps[v/36], G: steps[v/6%6], B: steps[v%6]}
	case n >= 232 && n < 256:
		w := uint8(8 + (n-232)*10)
		return Color{Kind: ColorRGB, R: w, G: w, B: w}
	}
	return Color{}
}

func parseSGRCodes(raw string) []int {
	if raw == "" {
		return []int{0}
	}
	var out []int
	for _, part := range strings.Split(raw, ";") {
		if strings.ContainsRune(part, ':') {
			sub := strings.Split(part, ":")
			c0 := parseIntSimple(sub[0])
			if (c0 == 38 || c0 == 48) && len(sub) >= 2 {
				mode := parseIntSimple(sub[1])
				if mode == 5 && len(sub) >= 3 {
					out = append(out, c0, 5, parseIntSimple(sub[2]))
				} else if mode == 2 && len(sub) >= 6 {
					out = append(out, c0, 2, parseIntSimple(sub[3]), parseIntSimple(sub[4]), parseIntSimple(sub[5]))
				} else if mode == 2 && len(sub) == 5 {
					out = append(out, c0, 2, parseIntSimple(sub[2]), parseIntSimple(sub[3]), parseIntSimple(sub[4]))
				}
			} else if c0 == 4 && len(sub) >= 2 {
				if parseIntSimple(sub[1]) == 0 {
					out = append(out, 24)
				} else {
					out = append(out, 4)
				}
			} else {
				out = append(out, c0)
			}
			continue
		}
		out = append(out, parseIntSimple(part))
	}
	return out
}

func parseCSIInts(raw string) []int {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ";")
	out := make([]int, len(parts))
	for i, p := range parts {
		out[i] = parseIntSimple(p)
	}
	return out
}

func parseIntSimple(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			n = n*10 + int(s[i]-'0')
			if n > 1<<20 {
				return 1 << 20
			}
		}
	}
	return n
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

var wideRuneRanges = [][2]rune{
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
	{0x1f300, 0x1faff},
	{0x20000, 0x3fffd},
}

func runeCellWidth(r rune) int {
	if r < 0x20 || (r >= 0x7f && r < 0xa0) {
		return 0
	}
	if r < 0x80 {
		return 1
	}
	if unicode.In(r, unicode.Mn, unicode.Me) || (r >= 0xfe00 && r <= 0xfe0f) || r == 0x200d {
		return 0
	}
	for _, rg := range wideRuneRanges {
		if r >= rg[0] && r <= rg[1] {
			return 2
		}
	}
	return 1
}
