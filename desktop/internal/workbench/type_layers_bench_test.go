package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// frameProbe splits the time of an input into what comes before its first paint, the paints, and
// the rest, which is the driver publishing the frame. It wraps the configuration a window is
// opened with, so the window under it is the one the application has.
type frameProbe struct {
	canvas *gfx.Canvas
	start  time.Time
	// painted is how many paints the input being timed has had.
	painted int

	inputs, paints           int
	dispatch, paint, publish time.Duration
	// late and lateTime are the frames painted before a key for work the keys before it left, and
	// what they took.
	late     int
	lateTime time.Duration
	each     []time.Duration
}

func (p *frameProbe) wrap(config app.Config) app.Config {
	paint := config.Paint
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		p.canvas = canvas
		start := time.Now()
		if p.painted == 0 {
			p.dispatch += start.Sub(p.start)
		}
		paint(canvas, size)
		p.painted++
		p.paint += time.Since(start)
	}
	return config
}

// reset forgets what was measured, before the loop that counts.
func (p *frameProbe) reset() {
	*p = frameProbe{canvas: p.canvas, each: make([]time.Duration, 0, 1<<14)}
}

// input times one input and the frame it leads to. The driver first takes what background work
// posted since the last input, as a window does when it wakes, and paints a frame if there was
// any; that is counted apart from the input.
func (p *frameProbe) input(b *testing.B, pump, send func() error) {
	parts := [2]time.Duration{p.dispatch, p.paint}
	p.painted, p.start = 0, time.Now()
	if err := pump(); err != nil {
		b.Fatal(err)
	}
	p.lateTime += time.Since(p.start)
	p.late += p.painted
	p.dispatch, p.paint = parts[0], parts[1]

	before := p.dispatch + p.paint
	p.painted, p.start = 0, time.Now()
	if err := send(); err != nil {
		b.Fatal(err)
	}
	took := time.Since(p.start)
	if p.painted == 0 {
		b.Fatal("the input painted no frame")
	}
	p.publish += took - (p.dispatch + p.paint - before)
	p.paints += p.painted
	p.inputs++
	p.each = append(p.each, took)
}

// report gives the benchmark the mean of each part, the slow end of the inputs and what the last
// frame held.
func (p *frameProbe) report(b *testing.B) {
	n := float64(p.inputs)
	b.ReportMetric(float64(p.dispatch)/n, "dispatch-ns/op")
	b.ReportMetric(float64(p.paint)/n, "paint-ns/op")
	b.ReportMetric(float64(p.publish)/n, "publish-ns/op")
	b.ReportMetric(float64(p.paints)/n, "paints/op")
	b.ReportMetric(float64(p.late)/n, "late-paints/op")
	b.ReportMetric(float64(p.lateTime)/n, "late-ns/op")
	slices.Sort(p.each)
	b.ReportMetric(float64(p.each[(len(p.each)-1)*95/100]), "p95-ns")
	b.ReportMetric(float64(len(p.canvas.Rectangles())), "rects/frame")
	b.ReportMetric(float64(len(p.canvas.Texts())), "texts/frame")
	b.ReportMetric(float64(len(p.canvas.Hits())), "hits/frame")
}

// typeLayer is a window to type in: the driver of it, its probe, the editor and what happens
// before each key.
type typeLayer struct {
	driver *app.Driver
	probe  *frameProbe
	view   *editorview.View
	before func()
}

// typeInWindow is a window with the editor and nothing else, over the same Viva driver as the
// workbench's.
func typeInWindow(b *testing.B, text []byte) typeLayer {
	hit := gfx.Item(1)
	invalidator := new(app.Invalidator)
	view := editorview.New(editorview.Config{
		HitID: hit, Label: "bench", Content: editorview.Prepare(text),
		Syntax: syntax.NewRegistry().Syntax("go"), OnEdit: func(editorview.Edit) {},
		Notify: invalidator.Invalidate,
	})
	b.Cleanup(view.Close)
	probe := &frameProbe{}
	driver, err := app.NewDriver(probe.wrap(app.Config{
		Title: "bench", Width: 1200, Height: 800, Invalidator: invalidator,
		Paint: func(canvas *gfx.Canvas, size gfx.Size) {
			view.Paint(canvas, gfx.Rect{Width: size.Width, Height: size.Height}, editorview.Look{Dark: true})
		},
		TextInput: view.TextInput,
		OnKey: func(event gfx.KeyEvent) gfx.EventResult {
			result, _ := view.Key(event)
			return result
		},
	}), nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(driver.Close)
	if err := driver.Click(600, 400); err != nil {
		b.Fatal(err)
	}
	view.GoToLine(perfTypeLine)
	return typeLayer{driver: driver, probe: probe, view: view}
}

// typeInWorkbench is the workbench with the file open.
func typeInWorkbench(b *testing.B, text []byte) (*harness, typeLayer) {
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		b.Fatal(err)
	}
	probe := &frameProbe{}
	h := newHarnessWithDriver(b, Options{
		Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en-US"},
	}, func(config app.Config) (*app.Driver, func(), error) {
		driver, err := app.NewDriver(probe.wrap(config), nil)
		if err != nil {
			return nil, nil, err
		}
		return driver, driver.Close, nil
	})
	d := perfOpenForTyping(b, h, text)
	return h, typeLayer{driver: h.driver, probe: probe, view: d.view}
}

// BenchmarkWorkbenchTypeLayers is the keystroke of BenchmarkWorkbenchType in one more part of the
// application at a time, to show where its time goes:
//
//   - window: the editor alone in a window of the same driver, with the previous key's
//     color wait and repaint counted in late-ns/op.
//   - workbench: the whole workbench, as BenchmarkWorkbenchType/plain.
//   - console: the workbench with the Run window open on a console at its line limit, and still.
//   - output: the same, with a line of output arriving before every key.
//
// "dispatch-ns/op" is the time from the key to the first paint, "paint-ns/op" that of declaring,
// laying out and painting the window, and "publish-ns/op" the rest. "paints/op" is the frames of
// the key itself. "late-paints/op" and "late-ns/op" are the frames that background work of the
// keys before led to, which ns/op has too. "p95-ns" is of single keys without them. The frame of
// the workbench is headless: nothing here is the time to the screen.
//
// The editor of the window layer fills it, so it shows more text than the workbench's does.
func BenchmarkWorkbenchTypeLayers(b *testing.B) {
	for _, layer := range []string{"window", "workbench", "console", "output"} {
		for _, size := range editorperf.Sizes() {
			b.Run(layer+"/"+size.Name, func(b *testing.B) {
				text := editorperf.Text(editorperf.Go, size.Bytes)
				var l typeLayer
				if layer == "window" {
					l = typeInWindow(b, text)
				} else {
					var h *harness
					h, l = typeInWorkbench(b, text)
					if layer != "workbench" {
						run, decoder := perfShowConsole(b, h, runOutputMaxLines)
						h.app.focusDocument(h.app.project.docs.list[0].id)
						if layer == "output" {
							line := perfLogText(1)
							l.before = func() {
								chunk, err := decoder.decode(line)
								if err != nil {
									b.Fatal(err)
								}
								h.app.applyRunOutput(run.id, chunk)
							}
						}
					}
				}
				if err := l.driver.Paint(); err != nil {
					b.Fatal(err)
				}
				if err := l.driver.Key(gfx.KeyEnd, 0); err != nil {
					b.Fatal(err)
				}
				// One key that is not counted grows what the first edit of a document grows.
				for _, send := range []func() error{
					func() error { return l.driver.Type("x") },
					func() error { return l.driver.Key(gfx.KeyBackspace, 0) },
				} {
					if err := send(); err != nil {
						b.Fatal(err)
					}
				}
				pump := l.driver.Pump
				if layer == "window" {
					// The editor alone can take the next key before the previous key's colors
					// are ready. Count that work and its repaint in late-ns/op instead of
					// cancelling a varying amount of it with the next edit.
					// Bound each wait without allocating a new timer per key or limiting -benchtime.
					const timeout = 30 * time.Second
					ctx, cancel := context.WithCancel(b.Context())
					defer cancel()
					timer := time.AfterFunc(timeout, cancel)
					defer timer.Stop()
					pump = func() error {
						timer.Reset(timeout)
						if err := l.view.WaitColors(ctx); err != nil {
							b.Fatalf("waiting for window syntax colors: %v", err)
						}
						return l.driver.Pump()
					}
					if err := pump(); err != nil {
						b.Fatal(err)
					}
				}
				l.probe.reset()
				b.ReportAllocs()
				i := 0
				for ; b.Loop(); i++ {
					if l.before != nil {
						l.before()
					}
					l.probe.input(b, pump, func() error {
						if i%2 == 0 {
							return l.driver.Type("x")
						}
						return l.driver.Key(gfx.KeyBackspace, 0)
					})
				}
				if got, want := l.view.TextSnapshot().Len(), len(text)+i%2; got != want {
					b.Fatalf("the document is %d bytes after typing, want %d", got, want)
				}
				l.probe.report(b)
			})
		}
	}
}
