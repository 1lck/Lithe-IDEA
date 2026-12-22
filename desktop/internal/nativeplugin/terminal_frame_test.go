//go:build vivahead && cgo

package nativeplugin

import (
	"bytes"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func paint(t *testing.T, s interface{ View() error }, want string) *headless.Session {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: func() {
		ui.Column().Fill().Children(func() {
			if err := s.View(); err != nil {
				t.Error(err)
			}
		})
	}})
	h, err := headless.Open(desktop.Configure(page, app.Config{Title: "Native", Width: 320, Height: 160}), nil, headless.Options{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	if !slices.Contains(h.Texts(), want) {
		t.Fatalf("want %s, got %v (Viva: %v)", want, h.Texts(), capi.LastError())
	}
	return h
}

func TestTerminalPumpFrame(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalFixture(t, "terminal")
	o.Selection.Session, o.Selection.Variant = "stream", "ops-frame"
	o.SelectedFeatures, o.GrantedFeatures = terminalOps, terminalOps
	var wakes atomic.Int32
	o.Wake = func() { wakes.Add(1) }
	var next byte
	o.Stream = &TerminalStream{
		Read: func(dst []byte) (int, TerminalStatus) {
			if next == 0 {
				return 0, TerminalLater
			}
			dst[0], next = next, 0
			return 1, TerminalOK
		},
		Write:  func([]byte) (int, TerminalStatus) { return 0, TerminalLater },
		Resize: func(uint32, uint32, uint32, uint32) TerminalStatus { return TerminalOK },
	}
	s := openTestTerminal(t, o)
	checkTerminal(t, s.Mount())
	checkTerminal(t, s.Start(nil))
	checkTerminal(t, s.Viewport(testViewport(true)))
	h := paint(t, s, "0")
	image, err := h.Image()
	checkTerminal(t, err)
	before := bytes.Clone(image.Pix)
	frame := func(want string) {
		t.Helper()
		checkTerminal(t, h.Frame())
		image, err := h.Image()
		checkTerminal(t, err)
		if next != 0 || !slices.Contains(h.Texts(), want) || bytes.Equal(before, image.Pix) {
			t.Fatalf("want %s after Frame: consumed=%t, texts=%v, pixels changed=%t", want, next == 0, h.Texts(), !bytes.Equal(before, image.Pix))
		}
		copy(before, image.Pix)
	}
	for _, glyph := range []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") {
		next = glyph
		checkTerminal(t, s.Pump(TerminalReadable, 2000))
		frame(string(glyph))
	}
	next = 'T'
	checkTerminal(t, s.Pump(TerminalTick, 2000)) // continuation without another readable
	frame("T")
	checkTerminal(t, s.Find())
	frame("F")
	checkTerminal(t, s.Clear())
	frame("C")

	draws, notifications := capi.Stats().PluginDraw, wakes.Load()
	_, err = s.Copy(8)
	checkTerminal(t, err)
	_, err = s.Snapshot(8)
	checkTerminal(t, err)
	for _, events := range []uint32{TerminalTick, TerminalReadable, TerminalWritable} {
		checkTerminal(t, s.Viewport(testViewport(true)))
		checkTerminal(t, s.Pump(events, 2000))
		checkTerminal(t, h.Frame())
	}
	if capi.Stats().PluginDraw != draws || wakes.Load() != notifications {
		t.Fatal("idle pump, unchanged viewport or read-only action triggered redraw")
	}
	checkTerminal(t, s.Viewport(testViewport(false)))
	next = 'H'
	checkTerminal(t, s.Pump(TerminalReadable, 2000))
	checkTerminal(t, s.View())
	if capi.Stats().PluginDraw != draws || wakes.Load() != notifications {
		t.Fatal("hidden output triggered redraw")
	}
	// No intervening page frame to evict the memo.
	checkTerminal(t, s.Viewport(testViewport(true)))
	frame("H")
}

func TestTerminalWakeFrame(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalFixture(t, "terminal")
	o.Selection.Variant = "ops-frame"
	var wakes atomic.Int32
	o.Wake = func() { wakes.Add(1) }
	open := func() *Terminal {
		s := openTestTerminal(t, o)
		checkTerminal(t, s.Mount())
		checkTerminal(t, s.Start([]byte(`{"argv":["a b"]}`)))
		checkTerminal(t, s.Viewport(testViewport(true)))
		return s
	}
	s := open()
	owner := s.slot.Owner()
	h := paint(t, s, "0")
	burst := func() {
		t.Helper()
		done := make(chan uintptr, 8)
		for range cap(done) {
			go func() { done <- terminalWake(owner) }()
		}
		for range cap(done) {
			if receive(t, done) != TerminalOK.word() {
				t.Fatal("live owner rejected wake")
			}
		}
	}
	for _, pump := range []bool{true, false} {
		draws, notifications := capi.Stats().PluginDraw, wakes.Load()
		burst()
		if pump {
			checkTerminal(t, s.Pump(TerminalTick, 2000))
		}
		checkTerminal(t, h.Frame())
		checkTerminal(t, h.Frame())
		if capi.Stats().PluginDraw != draws+1 || wakes.Load() != notifications+1 {
			t.Fatalf("pump=%t: draws=%d wakes=%d, want one each", pump, capi.Stats().PluginDraw-draws, wakes.Load()-notifications)
		}
	}
	burst() // retire the owner with an unconsumed notification
	checkTerminal(t, s.Close())
	next := open()
	other := paint(t, next, "0")
	draws, notifications := capi.Stats().PluginDraw, wakes.Load()
	if terminalWake(owner) != TerminalGone.word() || s.View() == nil {
		t.Fatal("stale owner accepted work")
	}
	checkTerminal(t, other.Frame())
	if capi.Stats().PluginDraw != draws || wakes.Load() != notifications {
		t.Fatal("retired wake reached new mount")
	}
}
