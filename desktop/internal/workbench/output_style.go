package workbench

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ring"
)

const (
	// outputDecodePiece bounds the text of one Core decode, well under Core's 1 MiB chunk limit.
	outputDecodePiece = 256 << 10
	// outputDecodeTimeout bounds one Core decode.
	outputDecodeTimeout = 10 * time.Second
)

// styledLine is one line of console output with its escapes removed: plain text, which copying,
// search, output links and the workspace service read, and the ranges Core styled (UTF-16 offsets).
type styledLine struct {
	text  string
	spans []core.OutputSpan
}

// outputChunk is what one piece of output adds to a console: the lines it finished, the first
// continuing the previous open line, and the line still being written.
type outputChunk struct {
	lines []styledLine
	open  styledLine
}

// outputDecoder turns one console's output into styled lines through Core's outputStyle.decode,
// carrying Core's state from chunk to chunk. The output is the bytes the process wrote, which Core
// decodes line by line with the encoding the policy picks for each line, so a chunk may end inside
// a character. It runs on the goroutines that read the output, never on the window thread: deliver
// decodes and hands the result to post while holding the decoder, so the chunks of a console that
// two streams write reach the window in the order they were decoded.
type outputDecoder struct {
	kernel Kernel
	mu     sync.Mutex
	// policy is the console encoding setting and platform when the console began, and the
	// encoding its process declared.
	policy core.OutputEncodingPolicy
	state  json.RawMessage
	// open is the line still being written, kept for the plain fallback.
	open styledLine
	// plain is set once Core failed: the rest of the console is split into lines as it is, with
	// bytes that are not UTF-8 replaced.
	plain bool
}

func newOutputDecoder(kernel Kernel, policy core.OutputEncodingPolicy) *outputDecoder {
	return &outputDecoder{kernel: kernel, policy: policy}
}

// declare records the encoding the console's process says it writes, tried before the others in
// automatic mode; empty is none. Call it before the process writes.
func (d *outputDecoder) declare(encoding string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.policy.Declared = encoding
}

// deliver decodes the bytes text holds and passes the result to post, with failure set the first
// time Core could not decode this console's output; the window thread logs it once.
func (d *outputDecoder) deliver(text string, post func(chunk outputChunk, failure error)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	chunk, failure := d.decode(text)
	post(chunk, failure)
}

// decode is deliver without the lock and the hand-off; d.mu is held.
func (d *outputDecoder) decode(text string) (outputChunk, error) {
	chunk := outputChunk{open: d.open}
	var failure error
	for len(text) > 0 {
		piece := text[:min(len(text), outputDecodePiece)]
		text = text[len(piece):]
		if !d.plain {
			ctx, cancel := context.WithTimeout(context.Background(), outputDecodeTimeout)
			decoded, err := d.kernel.DecodeOutputStyle(ctx, []byte(piece), d.policy, d.state)
			cancel()
			if err == nil {
				d.state = decoded.State
				chunk.lines = slices.Grow(chunk.lines, len(decoded.Lines))
				for _, line := range decoded.Lines {
					chunk.lines = append(chunk.lines, styledLine{text: line.Text, spans: line.Spans})
				}
				chunk.open = styledLine{text: decoded.Open.Text, spans: decoded.Open.Spans}
				continue
			}
			d.plain, d.state, failure = true, nil, err
		}
		chunk.lines, chunk.open = splitPlainOutput(chunk.lines, chunk.open, strings.ToValidUTF8(piece, string(utf8.RuneError)))
	}
	d.open = chunk.open
	return chunk, failure
}

// splitPlainOutput appends the lines text ends to lines, continuing open, without decoding escapes.
func splitPlainOutput(lines []styledLine, open styledLine, text string) ([]styledLine, styledLine) {
	for {
		index := strings.IndexByte(text, '\n')
		if index < 0 {
			open.text += text
			return lines, open
		}
		open.text += strings.TrimSuffix(text[:index], "\r")
		lines = append(lines, open)
		open, text = styledLine{}, text[index+1:]
	}
}

// outputBuffer is one console's bounded output: finished lines, oldest first, and the line still
// being written. The oldest lines go first when it holds more than maxLines lines or maxBytes
// bytes. start is the sequence number of the first line and sequence counts all finished lines, so
// a reader that remembers a sequence notices lines that were dropped. revision counts the changes
// to what it shows, so a view that wraps the lines breaks them again only when they changed; it
// is zero only before the first. Window thread only.
type outputBuffer struct {
	lines              ring.Buffer[styledLine]
	open               styledLine
	bytes              int
	start, sequence    int
	maxLines, maxBytes int
	revision           uint64
	// widest tells how wide the widest finished line is, for horizontal scrolling, without
	// measuring the lines again when one is added or dropped: a console at its limit drops a
	// line with every line it gains. It holds, oldest first, each finished line that is wider
	// than every line after it, so its first entry is the widest line and, once that line is
	// dropped, the next entry is the widest of what remains. openCells is the width of the
	// line still being written.
	widest    ring.Buffer[outputLineWidth]
	openCells int
}

// outputLineWidth is the display cell width of the finished line with one sequence number.
type outputLineWidth struct{ sequence, cells int }

func newOutputBuffer(maxLines, maxBytes int) outputBuffer {
	return outputBuffer{maxLines: maxLines, maxBytes: maxBytes}
}

// apply adds a decoded chunk.
func (b *outputBuffer) apply(chunk outputChunk) {
	b.revision++
	// Keep only the suffix that fits. A large burst can replace the entire
	// history, in which case there is no need to measure the discarded lines.
	first, added := len(chunk.lines), 0
	for first > 0 && len(chunk.lines)-first < b.maxLines {
		size := len(chunk.lines[first-1].text) + 1
		if added+size > b.maxBytes {
			break
		}
		added += size
		first--
	}
	for b.lines.Len() > 0 && (first > 0 || b.lines.Len()+len(chunk.lines) > b.maxLines || b.bytes+added > b.maxBytes) {
		if b.widest.At(0).sequence == b.start {
			b.widest.PopFront()
		}
		b.bytes -= len(b.lines.PopFront().text) + 1
		b.start++
	}
	b.start += first
	b.sequence += first
	b.bytes += added
	for _, line := range chunk.lines[first:] {
		b.lines.Push(line)
		// A line no wider than the new one is never the widest again: the new one outlasts it.
		cells := outputLineCells(line.text)
		for b.widest.Len() > 0 && b.widest.At(b.widest.Len()-1).cells <= cells {
			b.widest.PopBack()
		}
		b.widest.Push(outputLineWidth{sequence: b.sequence, cells: cells})
		b.sequence++
	}
	if chunk.open.text != b.open.text {
		b.openCells = outputLineCells(chunk.open.text)
	}
	b.open = chunk.open
}

// seal finishes the open line of a console whose writer ended.
func (b *outputBuffer) seal() {
	if b.open.text == "" {
		return
	}
	b.apply(outputChunk{lines: []styledLine{b.open}})
}

// clear drops the finished lines. The line still being written stays, since its writer continues
// it; the sequence keeps counting.
func (b *outputBuffer) clear() {
	b.lines, b.bytes, b.start = ring.Buffer[styledLine]{}, 0, b.sequence
	b.widest = ring.Buffer[outputLineWidth]{}
	b.revision++
}

// widestCells returns the display cell width of the widest line currently in the buffer.
func (b *outputBuffer) widestCells() int {
	if b.widest.Len() == 0 {
		return b.openCells
	}
	return max(b.widest.At(0).cells, b.openCells)
}

// outputLineCells approximates the fixed-pitch cell width of one output line, accounting for
// tabs and wide CJK/fullwidth runes so horizontal scrolling covers the full line.
func outputLineCells(s string) int {
	cells := 0
	for _, r := range s {
		switch {
		case r == '\t':
			cells += 4 - cells%4
		case r >= 0x1100 && (r <= 0x115f || r == 0x2329 || r == 0x232a ||
			(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
			(r >= 0xac00 && r <= 0xd7a3) ||
			(r >= 0xf900 && r <= 0xfaff) ||
			(r >= 0xfe10 && r <= 0xfe19) ||
			(r >= 0xfe30 && r <= 0xfe6f) ||
			(r >= 0xff00 && r <= 0xff60) ||
			(r >= 0xffe0 && r <= 0xffe6) ||
			r >= 0x1f300):
			cells += 2
		default:
			cells++
		}
	}
	return cells
}

// count is the number of rows the console shows: the finished lines and an open line with text.
func (b *outputBuffer) count() int {
	if b.open.text != "" {
		return b.lines.Len() + 1
	}
	return b.lines.Len()
}

// row is the row index of the console.
func (b *outputBuffer) row(index int) styledLine {
	if index < b.lines.Len() {
		return b.lines.At(index)
	}
	return b.open
}

// empty reports whether the console shows nothing.
func (b *outputBuffer) empty() bool {
	return b.count() == 0
}

// text joins the finished lines from sequence from up to sequence to that the buffer still holds,
// each with its line ending.
func (b *outputBuffer) text(from, to int) string {
	return b.join(max(from, b.start), min(to, b.sequence), "")
}

func (b *outputBuffer) join(from, to int, tail string) string {
	if from >= to {
		return tail
	}
	var out strings.Builder
	if from == b.start && to == b.sequence {
		out.Grow(b.bytes + len(tail))
	}
	for i := from; i < to; i++ {
		out.WriteString(b.lines.At(i - b.start).text)
		out.WriteByte('\n')
	}
	out.WriteString(tail)
	return out.String()
}

// all is everything the console shows, for copying and snapshots.
func (b *outputBuffer) all() string {
	return b.join(b.start, b.sequence, b.open.text)
}

// reportOutputStyleFailure logs that Core could not decode a console's escapes; that console
// shows the rest of its output as it came, so the colors are what is lost, not the output. Each
// decoder reports its failure once; nil is none.
func (a *App) reportOutputStyleFailure(failure error) {
	if failure != nil {
		a.backgroundFailed("output_style", failure)
	}
}
