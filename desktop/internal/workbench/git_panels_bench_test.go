package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

const (
	perfChangedFiles = 1000
	perfDiffLines    = 5000
)

// perfChangedRepository is a repository whose working tree changes every tenth line of
// long.txt and one line of each of perfChangedFiles small files.
func perfChangedRepository(b *testing.B) string {
	b.Helper()
	dir := newTestRepository(b)
	write := func(round int) {
		for i := range perfChangedFiles {
			folder := filepath.Join(dir, "src", fmt.Sprintf("pkg%02d", i/50))
			if err := os.MkdirAll(folder, 0o700); err != nil {
				b.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("file%04d.txt", i)), fmt.Appendf(nil, "round %d\n", round), 0o600); err != nil {
				b.Fatal(err)
			}
		}
		var text []byte
		for line := range perfDiffLines {
			if line%10 == 0 {
				text = fmt.Appendf(text, "line %d of round %d\n", line, round)
			} else {
				text = fmt.Appendf(text, "line %d stays the same\n", line)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "long.txt"), text, 0o600); err != nil {
			b.Fatal(err)
		}
	}
	write(0)
	gitRun(b, dir, "add", ".")
	gitRun(b, dir, "commit", "-m", "base")
	write(1)
	return dir
}

// benchWheel scrolls the point down and up again, a frame each time, and ends where it began.
func benchWheel(b *testing.B, h *harness, at gfx.Point) {
	b.Helper()
	wheel := func(delta float32) {
		if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: delta, Precise: true}); err != nil {
			b.Fatal(err)
		}
	}
	before := h.driver.Snapshot()
	wheel(240)
	if after := h.driver.Snapshot(); len(before.Texts) == 0 || fmt.Sprint(before.Texts) == fmt.Sprint(after.Texts) {
		b.Fatal("the wheel scrolled nothing")
	}
	b.ReportAllocs()
	b.ResetTimer()
	down := true
	for b.Loop() {
		if down {
			wheel(-240)
		} else {
			wheel(240)
		}
		down = !down
	}
	b.StopTimer()
	if down {
		wheel(-240)
	}
}

// BenchmarkGitPanels measures frames of the Commit tool window and the Diff tab over a large
// change. Reading the status and the diff is Core's work and is not in the numbers.
func BenchmarkGitPanels(b *testing.B) {
	h := newHarnessWithLanguages(b, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openCommit(perfChangedRepository(b))
	if got := len(p.git.status.Changes); got < perfChangedFiles {
		b.Fatalf("the status has %d changes, want at least %d", got, perfChangedFiles)
	}
	b.Run("CommitPaint/1000changes", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			perfPaint(b, h)
		}
	})
	b.Run("CommitScroll/1000changes", func(b *testing.B) {
		benchWheel(b, h, center(h.hitLabeled("long.txt")))
	})
	d := openDiffTab(b, h, p, "long.txt")
	if d.err != "" || diffBlocks(d) == 0 {
		b.Fatalf("the diff shows %d blocks: %s", diffBlocks(d), d.err)
	}
	b.Run("DiffPaint/5000lines", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			perfPaint(b, h)
		}
	})
	b.Run("DiffScroll/5000lines", func(b *testing.B) {
		benchWheel(b, h, h.diffPoint())
	})
}

// diffPoint is a point over the text of the Diff tab in front.
func (h *harness) diffPoint() gfx.Point {
	h.t.Helper()
	for _, text := range h.driver.Snapshot().Texts {
		if text.Value == "line 5 stays the same" {
			return center(text.Bounds)
		}
	}
	h.t.Fatal("the Diff tab does not show line 5")
	return gfx.Point{}
}
