//go:build cgo

package nativeplugin

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Exercise the host side of the picture protocol, from a reusable input
// buffer through the inbox to the commands that Viva submits for drawing.
func gridMessage(rows, runs int) []byte {
	data := appendFloats(nil, 0, 0, 8, 18)
	data = appendWords(data, 0, uint32(gfx.RoleTerminal), 1, 0, 4, 1)
	data = append(data, "Term"...)
	data = appendWords(appendFloats(appendWords(data, procPaintGrid), 13, 8), 0, uint32(rows), uint32(rows*runs))
	text := strings.Repeat("abc界12", runs)
	for row := range rows {
		data = binary.NativeEndian.AppendUint64(data, uint64(row+1))
		data = appendFloats(data, 0, float32(18*row), float32(8*7*runs), 18)
		data = appendWords(data, uint32(len(text)), uint32(runs))
		data = append(data, text...)
		for j := range runs {
			data = appendWords(data, uint32(j*7), 8, 7, uint32(j%4))
			data = append(data, byte(j), 80, 200, 255)
			data = appendFloats(appendWords(data, 0), 0.5)
		}
	}
	return data
}

func TestProcessFrameSurvivesReadBufferReuse(t *testing.T) {
	msg := gridMessage(3, 48)
	frame, err := decodeTerminalFrame(msg, nil)
	if err != nil {
		t.Fatal(err)
	}
	clear(msg)
	dc := &ui.DrawContext{Canvas: new(gfx.Canvas), Theme: new(ui.Theme)}
	for _, alpha := range []float32{0.5, 1} {
		dc.Opacity = alpha
		dc.Canvas.Reset()
		frame.draw(1, dc)
		lines := dc.Canvas.Texts()
		if frame.label != "Term" || len(lines) != 3 || lines[2].Value != strings.Repeat("abc界12", 48) {
			t.Fatalf("frame was overwritten, label %q, text %+v", frame.label, lines)
		}
		runs := dc.Canvas.TextRuns(lines[1])
		if len(runs) != 48 || runs[31].Color.Alpha != alpha || !runs[31].Italic || !runs[31].Underline || runs[31].Column != 217 {
			t.Fatalf("unexpected style at opacity %v: %+v", alpha, runs)
		}
	}
}

func BenchmarkProcessGrid(b *testing.B) {
	data := gridMessage(80, 24)
	link := &terminalLink{wake: func() {}, receive: terminalSurface.receiver()}
	dc := &ui.DrawContext{Canvas: new(gfx.Canvas), Theme: new(ui.Theme), Opacity: 1}
	var frame *terminalFrame
	for _, tc := range []struct {
		name    string
		opacity float32
	}{{"opaque", 1}, {"fading", 0.6}} {
		b.Run(tc.name, func(b *testing.B) {
			dc.Opacity = tc.opacity
			b.ReportAllocs()
			for b.Loop() {
				if err := link.dispatch(procFrame, 0, 0, data); err != nil {
					b.Fatal(err)
				}
				if err := link.collect(func(box *terminalInbox) { frame, box.frame = box.frame, nil }); err != nil {
					b.Fatal(err)
				}
				dc.Canvas.Reset()
				frame.draw(1, dc)
			}
			if len(dc.Canvas.Texts()) != 80 || len(dc.Canvas.AllTextRuns()) != 80*24 {
				b.Fatal("missing grid content")
			}
		})
	}
}

func widgetMessage(n int) []byte {
	var data []byte
	for i := range n {
		data = binary.NativeEndian.AppendUint64(data, uint64(i+1))
		data = appendWords(data, 8, 8, 0, 0, 1, 2)
		data = append(data, "contents"...)
	}
	return data
}

func TestProcessWidgetReportReusesStorage(t *testing.T) {
	p := &processPage{held: make(map[uint64]uint32)}
	data := widgetMessage(1500)
	p.reportWidgets(data, false)
	if got := testing.AllocsPerRun(16, func() { p.reportWidgets(data, false) }); got != 0 {
		t.Fatalf("unchanged controls allocated %v times", got)
	}
	original := bytes.Clone(data)
	// The same input can be clicked again. Remember its value, never its
	// one-shot edges, and leave the outgoing report intact for the process.
	binary.NativeEndian.PutUint32(data[16:], 1)
	p.reportWidgets(data, false)
	if p.held[1] != 1 || binary.NativeEndian.Uint32(data[16:]) != 1 || !bytes.Equal(p.widgets, original) {
		t.Fatal("lost a click or saved it for replay")
	}
	data[len(data)-1]++
	if !bytes.Equal(original, p.widgets) {
		t.Fatal("the remembered widget values alias the process memory")
	}
}

func TestProcessWriteQueueKeepsMessageOrder(t *testing.T) {
	link := &terminalLink{queued: make(chan struct{}, 1)}
	data := []byte("output")
	link.send(procOutput, 0, data)
	link.send(procSync, 7)
	clear(data)
	m := wireReader{data: link.out}
	if m.u32() != procOutput || m.u32() != 6 || m.u32() != 0 || m.u32() != 0 || string(m.take(6)) != "output" {
		t.Fatal("first message lost its header or borrowed the input buffer")
	}
	if m.u32() != procSync || m.u32() != 0 || m.u32() != 7 || m.u32() != 0 || m.bad || len(m.rest()) != 0 || len(link.queued) != 1 {
		t.Fatal("second message did not follow the first in one batch")
	}
}

func TestProcessLogStreamsAreIndependent(t *testing.T) {
	first := bytes.Repeat([]byte("bytes from one terminal\n"), 8192)
	second := []byte("another terminal")
	packed := packTerminalBytes(first)
	other := packTerminalBytes(second)
	check := func(data, want []byte) {
		t.Helper()
		r := flate.NewReader(bytes.NewReader(data))
		got, err := io.ReadAll(r)
		checkTerminal(t, r.Close())
		checkTerminal(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("terminal replay changed after reusing the compressor")
		}
	}
	check(packed, first)
	check(other, second)
}

func BenchmarkProcessWidgets(b *testing.B) {
	p := &processPage{}
	data := widgetMessage(1500)
	p.reportWidgets(data, false)
	b.ReportAllocs()
	for b.Loop() {
		p.reportWidgets(data, false)
	}
	if !bytes.Equal(p.widgets, data) {
		b.Fatal("the last report is missing")
	}
}

// Use the real asynchronous writer with a bounded in-memory pipe. Each read
// drains the complete message before the next send, including its header.
func BenchmarkProcessOutput(b *testing.B) {
	writer, reader := net.Pipe()
	link := &terminalLink{channel: writer, dead: make(chan struct{}), queued: make(chan struct{}, 1)}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		link.write()
	}()
	b.Cleanup(func() {
		close(link.dead)
		checkTerminal(b, reader.Close())
		checkTerminal(b, writer.Close())
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			b.Fatal("the writer did not stop")
		}
	})
	data := bytes.Repeat([]byte("build: finished\n"), 8192)
	message := make([]byte, procHeaderSize+len(data))
	b.ReportAllocs()
	for b.Loop() {
		checkTerminal(b, reader.SetReadDeadline(time.Now().Add(5*time.Second)))
		link.send(procOutput, 0, data)
		_, err := io.ReadFull(reader, message)
		checkTerminal(b, err)
	}
	if binary.NativeEndian.Uint32(message) != procOutput || !bytes.Equal(message[procHeaderSize:], data) {
		b.Fatal("the wire message did not match the submitted output")
	}
}

func BenchmarkProcessLogPack(b *testing.B) {
	data := bytes.Repeat([]byte("build: finished\n"), terminalChunkBytes/16)
	b.ReportAllocs()
	for b.Loop() {
		if len(packTerminalBytes(data)) == 0 {
			b.Fatal("empty packed log")
		}
	}
}
