package workbench

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestProjectTreeNameDuration(t *testing.T) {
	root := t.TempDir()
	name := strings.Repeat("宽", 40) + ".go"
	writeTreeFiles(t, root, name)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	row := h.treeRowHit(name).Bounds
	edge := func() float32 {
		t.Helper()
		for _, label := range h.driver.Snapshot().Texts {
			if label.Layer == uint16(ui.LayerPaneChrome) && label.Value == name {
				return label.ClipOf.Right()
			}
		}
		t.Fatal("missing hover preview")
		return 0
	}
	advance := func(elapsed time.Duration) float32 {
		t.Helper()
		if err := h.driver.Advance(elapsed); err != nil {
			t.Fatal(err)
		}
		return edge()
	}
	opts := h.app.settingsWindowOptions()
	var left, right float32
	// At 100 ms a quadratic ease-out has revealed 70% of a 220 ms
	// animation and 19% of a 1000 ms animation. Allow one frame of slack.
	for i, tc := range []struct {
		ms       int
		min, max float32
	}{{220, .60, .73}, {80, 1, 1}, {1000, .15, .21}, {0, 1, 1}, {220, .60, .73}} {
		if i > 0 { // First hover uses the old preferences, with no duration key.
			opts.SetTreeNameDurationMS(tc.ms)
			h.await("tree reveal duration", func() bool {
				v := h.app.settings.TreeNameDurationMS
				return v != nil && *v == tc.ms
			})
			if saved := savedSettings(t, h).TreeNameDurationMS; saved == nil || *saved != tc.ms {
				t.Fatalf("duration %d ms did not survive reload", tc.ms)
			}
		}
		if err := h.driver.Move(row.X+85, row.Y+row.Height/2); err != nil {
			t.Fatal(err)
		}
		start := edge()
		mid := advance(100 * time.Millisecond)
		end := advance(time.Duration(tc.ms) * time.Millisecond)
		if i == 0 {
			left, right = start, end
			if right <= left || right <= p.tree.area.Right() {
				t.Fatalf("default reveal did not extend the clip: %v -> %v", left, right)
			}
		}
		progress := (mid - left) / (right - left)
		t.Logf("%d ms: edges %v / %v / %v, progress at 100 ms %.1f%%", tc.ms, start, mid, end, 100*progress)
		wantStart := left
		if tc.ms == 0 {
			wantStart = right
		}
		if start != wantStart || end != right || progress < tc.min || progress > tc.max {
			t.Fatalf("want edges %v -> %v and progress in [%v, %v]", wantStart, right, tc.min, tc.max)
		}
		if err := h.driver.Move(p.tree.area.Right()+8, row.Y); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjectTreeNamePreview(t *testing.T) {
	root := t.TempDir()
	names := []string{"main.go"}
	for i := range 40 {
		names = append(names, fmt.Sprintf("%02d%s.go", i, strings.Repeat("宽", 58)))
	}
	writeTreeFiles(t, root, names...)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	area := p.tree.area
	move := func(name string) gfx.Point {
		t.Helper()
		r := h.treeRowHit(name).Bounds
		pt := gfx.Point{X: r.X + 85, Y: r.Y + r.Height/2}
		if err := h.driver.Move(pt.X, pt.Y); err != nil {
			t.Fatal(err)
		}
		edge := func() float32 {
			for _, label := range h.driver.Snapshot().Texts {
				if label.Layer == uint16(ui.LayerPaneChrome) && strings.Contains(label.Value, "宽") {
					return label.ClipOf.Right()
				}
			}
			return 0
		}
		start := edge()
		if err := h.driver.Advance(90 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		mid := edge()
		if err := h.driver.Advance(180 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		end := edge()
		if end != 0 && !(start < mid && mid < end) {
			t.Fatalf("expected progressive reveal, edges: %v %v %v", start, mid, end)
		}
		return pt
	}
	check := func(name, want string) {
		t.Helper()
		var base, overlay gfx.Text
		count := 0
		for _, label := range h.driver.Snapshot().Texts {
			if label.Layer == uint16(ui.LayerPaneChrome) && strings.Contains(label.Value, "宽") {
				overlay = label
				count++
			} else if label.Layer == 0 && label.Value == name {
				base = label
			}
		}
		if area != p.tree.area || count > 1 || overlay.Value != want {
			t.Fatalf("area %v -> %v, previews %d, got %q, want %q", area, p.tree.area, count, overlay.Value, want)
		}
		if want != "" && (overlay.Bounds.X != base.Bounds.X || overlay.Bounds.Y != base.Bounds.Y || overlay.Style != base.Style || overlay.ClipOf.Right() <= area.Right()) {
			t.Fatalf("preview does not extend the original line: base %+v, overlay %+v", base, overlay)
		}
	}
	check("", "")
	var pt gfx.Point
	for _, i := range []int{1, 2, 3, 2, 1} {
		pt = move(names[i])
		check(names[i], names[i][:2]+strings.Repeat("宽", 44)+"….go")
	}
	if err := h.driver.Move(area.Right()+8, pt.Y); err != nil {
		t.Fatal(err)
	}
	check("", "")
	move(names[1])
	if err := h.driver.Scroll(gfx.ScrollEvent{X: pt.X, Y: pt.Y, DeltaY: 24, Precise: true}); err != nil {
		t.Fatal(err)
	}
	check("", "")
	move(names[4])
	check(names[4], "03"+strings.Repeat("宽", 44)+"….go")
	opts := h.app.settingsWindowOptions()
	opts.SetTreeNameLimit(8)
	h.await("tree preview preference", func() bool { return h.app.settings.TreeNameLimit == 8 })
	if got := savedSettings(t, h).TreeNameLimit; got != 8 {
		t.Fatalf("saved limit = %d", got)
	}
	move(names[5])
	check("", "") // Do not shorten a prefix already visible inside the pane.
}
