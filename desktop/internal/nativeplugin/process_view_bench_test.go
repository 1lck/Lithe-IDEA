//go:build cgo

package nativeplugin

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"
)

// BenchmarkPluginNativeView measures what a plugin's panel costs the UI thread, in Lithe
// and in a process of its own. The panel has a list of 2000 rows that it paints itself, a
// field and some text.
func BenchmarkPluginNativeView(b *testing.B) {
	lockSettingsTest(b)
	o := viewOptions(b)
	primary := gfx.ModifierControl
	if runtime.GOOS == "darwin" {
		primary = gfx.ModifierMeta
	}
	const ready = "- package 0, 298 wide"
	for _, mode := range []struct {
		name string
		Execution
	}{{"inside", Execution{Mode: InProcess}}, {"process", isolated(b)}} {
		o.Execution = mode.Execution
		run := func(name string, f func(b *testing.B, p *viewPage)) {
			b.Run(name+"/"+mode.name+"/2000rows", func(b *testing.B) {
				p := openViewPage(b, o)
				p.untilText(ready)
				b.ReportAllocs()
				f(b, p)
			})
		}
		// From opening the panel in a window that is there until its rows are shown.
		run("Open", func(b *testing.B, p *viewPage) {
			for b.Loop() {
				checkTerminal(b, p.Close())
				p.hidden = true
				checkTerminal(b, p.h.Frame())
				v, err := OpenView(b.Context(), o)
				checkTerminal(b, err)
				p.OpenedView, p.hidden = v, false
				p.untilText(ready)
			}
		})
		// The panel is declared and painted again, though nothing changed.
		run("Paint", func(b *testing.B, p *viewPage) {
			invalidate := func() { p.OpenedView.(*Session).slot.Invalidate() }
			if v, ok := p.OpenedView.(*viewProcess); ok {
				invalidate = v.slot.Invalidate
			}
			for b.Loop() {
				invalidate()
				checkTerminal(b, p.h.Frame())
			}
		})
		// A frame of scrolling. The rows of another process may come a frame later.
		run("Scroll", func(b *testing.B, p *viewPage) {
			scroll := func(delta float32) {
				checkTerminal(b, p.h.Scroll(gfx.ScrollEvent{X: 100, Y: 250, DeltaY: delta}))
				checkTerminal(b, p.h.Frame())
			}
			scroll(500)
			p.untilText("- package 25, 298 wide")
			delta, frames := float32(48), 0
			for b.Loop() {
				if frames++; frames%600 == 0 {
					delta = -delta
				}
				scroll(delta)
			}
		})
		// From a key to the frame that shows what the panel made of it.
		run("Key", func(b *testing.B, p *viewPage) {
			for pressed := 1; b.Loop(); pressed++ {
				checkTerminal(b, p.h.Driver().Chord(primary, "s"))
				p.untilText(fmt.Sprintf("shortcut %d", pressed))
				if slices.Contains(p.h.Texts(), fmt.Sprintf("shortcut %d", pressed-1)) {
					b.Fatal("it shows the last one too")
				}
			}
		})
	}
}
