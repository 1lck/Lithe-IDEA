//go:build darwin && vivahead && cgo

package nativeplugin

import (
	"bytes"
	pixels "image"
	"image/color"
	"runtime"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// The same library has to look the same in the desktop's process and in its own,
// down to the pixel, with its text shaped, clipped and placed alike.
func TestTerminalProcessPicture(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	view := testViewport(true)
	view.OriginX, view.OriginY = 0, 0
	const line = "word 中文 é =>"
	picture := func(s OpenedTerminal, pump func(h *headless.Session)) *pixels.RGBA {
		t.Helper()
		checkTerminal(t, s.Mount())
		checkTerminal(t, s.Viewport(view))
		checkTerminal(t, s.Start(nil))
		page := ui.NewPage(ui.PageConfig{View: func() {
			ui.Column().Fill().Children(func() {
				if err := s.View(); err != nil {
					t.Error(err)
				}
			})
		}})
		h, err := headless.Open(desktop.Configure(page, app.Config{Title: "Native", Width: 640, Height: 240}), nil, headless.Options{Strict: true})
		checkTerminal(t, err)
		t.Cleanup(h.Close)
		pump(h)
		checkTerminal(t, h.Frame())
		shown, err := h.Image()
		checkTerminal(t, err)
		return &pixels.RGBA{Pix: bytes.Clone(shown.Pix), Stride: shown.Stride, Rect: shown.Rect}
	}

	output := []byte(line)
	o := terminalFixture(t, "terminal_process")
	o.Selection.Session = "stream"
	o.SelectedFeatures, o.GrantedFeatures = TerminalRetainedText, TerminalRetainedText
	o.Stream = &TerminalStream{
		Read: func(dst []byte) (int, TerminalStatus) {
			n := copy(dst, output)
			if output = output[n:]; n == 0 {
				return 0, TerminalLater
			}
			return n, TerminalOK
		},
		Write:  func(src []byte) (int, TerminalStatus) { return len(src), TerminalOK },
		Resize: func(uint32, uint32, uint32, uint32) TerminalStatus { return TerminalOK },
	}
	inside := openTestTerminal(t, o)
	want := picture(inside, func(*headless.Session) { checkTerminal(t, inside.Pump(TerminalReadable, 2000)) })

	s, err := openProcessTerminal(t)
	checkTerminal(t, err)
	s.output, s.canvas = []byte(line), true
	got := picture(s, func(h *headless.Session) {
		s.until("the text", func() bool {
			checkTerminal(t, h.Frame()) // measures the font
			return s.shown() == line
		})
	})
	if got.Rect != want.Rect {
		t.Fatalf("%v, want %v", got.Rect, want.Rect)
	}
	differ, colors := pixels.Rectangle{}, map[color.RGBA]bool{}
	for y := want.Rect.Min.Y; y < want.Rect.Max.Y; y++ {
		for x := want.Rect.Min.X; x < want.Rect.Max.X; x++ {
			colors[want.RGBAAt(x, y)] = true
			if got.RGBAAt(x, y) != want.RGBAAt(x, y) {
				differ = differ.Union(pixels.Rect(x, y, x+1, y+1))
			}
		}
	}
	if !differ.Empty() || len(colors) < 3 {
		at := differ.Min
		t.Fatalf("%v differs, first %v instead of %v; %d colors", differ, got.RGBAAt(at.X, at.Y), want.RGBAAt(at.X, at.Y), len(colors))
	}
}
