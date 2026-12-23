//go:build darwin && cgo

package nativeplugin

import (
	"encoding/binary"
	"errors"
	"math"
	"sync/atomic"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var errTerminalMessage = errors.New("nativeplugin: the terminal process sent an invalid message")

// wireReader reads the numbers of a message. Reading past the end yields zeros and
// marks the message bad, so callers check once.
type wireReader struct {
	data []byte
	at   int
	bad  bool
}

func (r *wireReader) take(n int) []byte {
	if n < 0 || n > len(r.data)-r.at {
		r.bad, r.at = true, len(r.data)
		return nil
	}
	r.at += n
	return r.data[r.at-n : r.at]
}

func (r *wireReader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.NativeEndian.Uint32(b)
	}
	return 0
}

func (r *wireReader) u64() uint64 {
	if b := r.take(8); b != nil {
		return binary.NativeEndian.Uint64(b)
	}
	return 0
}

func (r *wireReader) f32() float32 {
	f := math.Float32frombits(r.u32())
	if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
		r.bad = true
		return 0
	}
	return f
}

func (r *wireReader) rest() []byte { return r.take(len(r.data) - r.at) }

func (r *wireReader) rect() gfx.Rect {
	rect := gfx.Rect{X: r.f32(), Y: r.f32(), Width: r.f32(), Height: r.f32()}
	if !(rect.Width >= 0 && rect.Width <= 1e6 && rect.Height >= 0 && rect.Height <= 1e6) {
		r.bad = true
	}
	return rect
}

func (r *wireReader) color() gfx.Color {
	b := r.take(4)
	if b == nil {
		return gfx.Color{}
	}
	return gfx.RGBA(b[0], b[1], b[2], float32(b[3])/255)
}

// terminalFrame is one finished picture of a terminal. It stays on screen until the
// next one, also while the process is slow, stuck or being replaced.
type terminalFrame struct {
	caret       gfx.Rect
	caretStatus TerminalStatus
	role        gfx.Role
	cursor      gfx.PointerCursor
	textFlags   uint32
	label       string
	paint       []terminalPaint
}

type terminalPaint struct {
	kind   uint32
	rect   gfx.Rect
	color  gfx.Color
	radius float32
	round  bool
	bitmap gfx.Bitmap
	style  gfx.TextStyle
	cell   float32
	lines  []terminalLine
}

type terminalLine struct {
	item uint64
	rect gfx.Rect
	text string
	runs []gfx.TextRun
}

func validMonoFace(face uint32) bool {
	return face <= uint32(gfx.MonoClassic) || int(face-2) < gfx.MonoFaceCount()
}

// decodeTerminalFrame applies the limits capi applies to the same paint calls in
// the desktop's process.
func decodeTerminalFrame(data []byte, images map[uint64]gfx.Bitmap) (*terminalFrame, error) {
	r := wireReader{data: data}
	text := string(data) // one allocation for the text of all lines
	str := func(n uint32) string {
		at := r.at
		if r.take(int(n)); r.bad {
			return ""
		}
		s := text[at : at+int(n)]
		r.take(int(-n & 3))
		if !utf8.ValidString(s) {
			r.bad = true
		}
		return s
	}
	f := &terminalFrame{caret: gfx.Rect{X: r.f32(), Y: r.f32(), Width: r.f32(), Height: r.f32()}, caretStatus: TerminalStatus(r.u32())}
	role, cursor := r.u32(), r.u32()
	f.textFlags = r.u32()
	label, count := r.u32(), r.u32()
	f.role, f.cursor = gfx.Role(role), gfx.PointerCursor(cursor)
	f.label = str(label)
	if r.bad || f.role != gfx.RoleTerminal || cursor > terminalMaxCursor || int(count) > len(data)/4 {
		return nil, errTerminalMessage
	}
	f.paint = make([]terminalPaint, 0, count)
	depth := 0
	items := make(map[uint64]bool)
	for range count {
		p := terminalPaint{kind: r.u32()}
		switch p.kind {
		case procPaintRect:
			p.rect, p.color = r.rect(), r.color()
		case procPaintClip:
			p.rect, p.radius, p.round = r.rect(), r.f32(), r.u32() != 0
			depth++
		case procPaintUnclip:
			depth--
		case procPaintImage:
			p.bitmap, p.rect = images[r.u64()], r.rect()
		case procPaintGrid:
			size, cell, face := r.f32(), r.f32(), r.u32()
			lines, runs := r.u32(), r.u32()
			if r.bad || !(size > 0 && size <= 512) || !(cell > 0 && cell <= 1e6) || !validMonoFace(face) || lines > 4096 || runs > 32768 {
				return nil, errTerminalMessage
			}
			p.style, p.cell = gfx.TextStyle{Size: size, Mono: true, MonoFace: gfx.MonoFace(face)}, cell
			p.lines = make([]terminalLine, lines)
			all := make([]gfx.TextRun, runs)
			for i := range p.lines {
				line := &p.lines[i]
				line.item, line.rect = r.u64(), r.rect()
				length, n := r.u32(), r.u32()
				line.text = str(length)
				if r.bad || int(n) > len(all) {
					return nil, errTerminalMessage
				}
				if items[line.item] {
					line.item = 0 // an identity names one line of a frame
				}
				items[line.item] = true
				line.runs, all = all[:n:n], all[n:]
				if !r.runs(line, cell) {
					return nil, errTerminalMessage
				}
			}
			if len(all) != 0 {
				return nil, errTerminalMessage
			}
		default:
			return nil, errTerminalMessage
		}
		if r.bad || depth < 0 {
			return nil, errTerminalMessage
		}
		f.paint = append(f.paint, p)
	}
	if depth != 0 || r.at != len(data) {
		return nil, errTerminalMessage
	}
	return f, nil
}

const (
	terminalMaxColumns = 65536
	terminalMaxCursor  = 12
)

func (r *wireReader) runs(line *terminalLine, cell float32) bool {
	var column, offset uint32
	for i := range line.runs {
		at, bytes, cells, flags := r.u32(), r.u32(), r.u32(), r.u32()
		color, token, weight := r.color(), r.u32(), r.f32()
		if r.bad || at < column || at >= terminalMaxColumns || cells == 0 || cells > terminalMaxColumns-at || bytes == 0 ||
			bytes > uint32(len(line.text))-offset || flags > 15 || token != 0 || !(weight >= 0 && weight <= 1) {
			return false
		}
		column, offset = at+cells, offset+bytes
		if float32(column)*cell > 1e6 || int(offset) < len(line.text) && !utf8.RuneStart(line.text[offset]) {
			return false
		}
		line.runs[i] = gfx.TextRun{Column: int32(at), Bytes: int32(bytes), Cells: int32(cells), Color: color, Weight: weight,
			Italic: flags&1 != 0, Underline: flags&2 != 0, Strike: flags&4 != 0, Ligatures: flags&8 != 0}
	}
	return int(offset) == len(line.text)
}

// Identities let the renderer keep rasterized lines. capi numbers its instances
// upward from bit 31, so count from the other end of the same range.
var terminalOwner atomic.Uint32

func nextTerminalOwner() uint32 { return ^terminalOwner.Add(1) }

// Bitmap IDs need a range of their own too; see pluginicons and editorview.
const terminalBitmapBase uint64 = 0x5465726d00000000 // "Term"

var terminalBitmaps atomic.Uint64

func terminalBitmap(b gfx.Bitmap) gfx.Bitmap {
	b.ID, b.Version = terminalBitmapBase|terminalBitmaps.Add(1)&0xffffffff, 1
	return b
}

func (f *terminalFrame) draw(owner uint32, dc *ui.DrawContext) {
	canvas := dc.Canvas
	at := func(r gfx.Rect) gfx.Rect {
		r.X += dc.Rect.X
		r.Y += dc.Rect.Y
		return r
	}
	for i := range f.paint {
		switch p := &f.paint[i]; p.kind {
		case procPaintRect:
			color := p.color
			color.Alpha *= dc.Opacity
			canvas.Fill(at(p.rect), color)
		case procPaintClip:
			if p.round {
				canvas.ClipRounded(at(p.rect), p.radius)
			} else {
				canvas.Clip(at(p.rect))
			}
		case procPaintUnclip:
			canvas.Unclip()
		case procPaintImage:
			if p.bitmap.ID != 0 {
				canvas.DrawBitmap(p.bitmap, at(p.rect))
			}
		case procPaintGrid:
			style := p.style
			style.Color = dc.Theme.Foreground
			for _, line := range p.lines {
				runs := line.runs
				if dc.Opacity != 1 {
					runs = append([]gfx.TextRun(nil), runs...)
					for j := range runs {
						runs[j].Color.Alpha *= dc.Opacity
					}
				}
				var identity gfx.TextIdentity
				if line.item != 0 {
					identity = gfx.TextIdentity{Owner: owner, Item: line.item}
				}
				canvas.LabelRunsWithIdentity(identity, line.text, at(line.rect), style, p.cell, runs)
			}
		}
	}
}
