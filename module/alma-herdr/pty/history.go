package pty

import (
	"slices"
	"strings"
	"unicode/utf8"

	"alma-herdr/core"
)

// HistoryLimit is how many lines that scrolled off the screen are kept.
const HistoryLimit = 2000

// history is what scrolled off the top of the main screen. A line is kept as
// text with its styles: its cells would take many times the room.
type history struct {
	lines []string
	first int // the number of lines[0]; numbers are never used again
}

func (h *history) add(line string) {
	h.lines = append(h.lines, line)
	// In batches, as every line behind the dropped ones is moved.
	if extra := len(h.lines) - HistoryLimit; extra >= HistoryLimit/8 {
		h.drop(extra)
	}
}

func (h *history) drop(n int) {
	h.lines = slices.Delete(h.lines, 0, n)
	h.first += n
}

func (h *history) clear() {
	h.first += len(h.lines)
	h.lines = nil
}

// keepScrolled saves the top n lines of the scroll region, which are about to
// leave the screen. Only the main screen has lines above it, and a region that
// starts further down loses its lines, as in any terminal.
func (s *Screen) keepScrolled(n int) {
	if s.altActive || s.primary.scrollTop != 0 {
		return
	}
	for _, row := range s.primary.cells[:min(n, s.primary.scrollBottom+1)] {
		s.history.add(renderANSIRow(row))
	}
}

// HistoryRows returns up to count lines from the one numbered from on. The
// snapshot says which numbers there are; a line dropped since then is nil.
func (s *Screen) HistoryRows(from, count int) [][]core.TerminalCell {
	if count <= 0 {
		return nil
	}
	lines := make([]string, count)
	s.mu.Lock()
	for i := range lines {
		if at := from + i - s.history.first; at >= 0 && at < len(s.history.lines) {
			lines[i] = s.history.lines[at]
		}
	}
	s.mu.Unlock()
	rows := make([][]core.TerminalCell, count)
	for i, line := range lines {
		rows[i] = parseANSIRow(line)
	}
	return rows
}

// parseANSIRow reads back what renderANSIRow wrote.
func parseANSIRow(line string) []core.TerminalCell {
	if line == "" {
		return nil
	}
	var pen Screen // for its style alone
	cells := make([]core.TerminalCell, 0, utf8.RuneCountInString(line))
	for line != "" {
		if codes, ok := strings.CutPrefix(line, "\x1b["); ok {
			end := strings.IndexByte(codes, 'm')
			if end < 0 {
				break
			}
			pen.applySGR(codes[:end])
			line = codes[end+1:]
			continue
		}
		r, size := utf8.DecodeRuneInString(line)
		line = line[size:]
		cell := Cell{Rune: r, Width: uint8(runeCellWidth(r)), Style: pen.style}
		cells = append(cells, cell.terminal())
		if cell.Width == 2 {
			cells = append(cells, Cell{Continuation: true, Style: pen.style}.terminal())
		}
	}
	return cells
}
