package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
)

// Exercise both placements: Search can also be moved from the title bar to a stripe.
func TestChromeTooltipSteadyPaint(t *testing.T) {
	a := &App{chrome: newChromeState(), text: i18n.For(i18n.English)}
	search, project := catalogIndex[itemTitleSearch], catalogIndex[itemProject]
	if a.chromeTooltip(search, a.text.Title.Search) == a.text.Title.Search ||
		a.chromeTooltip(project, a.text.Tools.Project) == a.text.Tools.Project {
		t.Fatal("expected both buttons to advertise their bindings")
	}
	if n := testing.AllocsPerRun(100, func() {
		a.chromeTooltip(search, a.text.Title.Search)
		a.chromeTooltip(project, a.text.Tools.Project)
	}); n != 0 {
		t.Fatalf("unchanged title and stripe tooltips allocated %g times per paint", n)
	}
}

// Keep the real title bar and both stripes visible. Check every displacement so
// an off-target scroll or an editor stuck at an edge cannot look like a speedup.
func BenchmarkChromeEditorScroll(b *testing.B) {
	for _, variant := range []string{"default", "rebound"} {
		b.Run(variant, func(b *testing.B) {
			text := editorperf.Text(editorperf.Go, 100<<10)
			root := b.TempDir()
			path := filepath.Join(root, "main.go")
			if err := os.WriteFile(path, text, 0o600); err != nil {
				b.Fatal(err)
			}
			h := perfHarness(b)
			if err := h.driver.Resize(1600, 1000); err != nil {
				b.Fatal(err)
			}
			h.open(root)
			if variant == "rebound" {
				h.app.settings.Keymap = shortcuts.Overrides{"search.everywhere": {"f7"}, "tool.project": {"f8"}}
			}
			p := h.app.project
			h.app.openFileAt(p, path, 1)
			h.awaitWithin(time.Minute, "source loaded", func() bool {
				d := p.docs.byPath(path)
				return d != nil && d.view != nil && d.view.TextSnapshot().Len() == len(text)
			})
			// Loading the bytes can finish before the first document's workers.
			// Drain their results before measuring the steady scroll frames.
			h.settle()
			d := p.docs.byPath(path)
			perfPaint(b, h)
			var at gfx.Point
			for _, hit := range h.driver.Snapshot().Hits {
				if d.view.Owns(hit.ID) && hit.Bounds.Width > 300 && hit.Bounds.Height > 300 {
					at = center(hit.Bounds)
					break
				}
			}
			if at == (gfx.Point{}) {
				b.Fatal("editor not visible")
			}
			b.ReportAllocs()
			step := 0
			for b.Loop() {
				delta := float32(40)
				if step/150%2 != 0 {
					delta = -delta
				}
				_, before := d.view.ScrollOffset()
				if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: delta, Precise: true}); err != nil {
					b.Fatal(err)
				}
				if _, after := d.view.ScrollOffset(); after-before != delta {
					b.Fatalf("scroll step %d moved %v, want %v", step, after-before, delta)
				}
				step++
			}
		})
	}
}

func BenchmarkChromeTooltips(b *testing.B) {
	a := &App{chrome: newChromeState(), text: i18n.For(i18n.English)}
	search, project := catalogIndex[itemTitleSearch], catalogIndex[itemProject]
	b.ReportAllocs()
	for b.Loop() {
		a.chromeTooltip(search, a.text.Title.Search)
		a.chromeTooltip(project, a.text.Tools.Project)
		a.actionTooltip(a.text.Debug.StepOver, shortcuts.StepOver)
	}
}
