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

// perfVcsChangeLists opens a populated provider window without starting a plugin.
// Two groups share 1000 modified files, half of them in the active list.
func perfVcsChangeLists(t testing.TB) (*harness, vcsTarget) {
	t.Helper()
	h := perfHarness(t)
	if err := h.driver.Resize(1280, 1450); err != nil {
		t.Fatal(err)
	}
	h.open(t.TempDir())
	h.settleChain()
	p := h.app.project
	window := vcsWindow{PluginID: "dev.lithe.test.vcs-lists", Vcs: "testvcs", DisplayName: "Test VCS"}
	h.app.setPluginTools(nil, []vcsWindow{window})
	root := core.VcsRoot{Vcs: window.Vcs, Path: p.root}
	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{root}
	id := vcsItemID(&window)
	target := p.vcsTargetForRoot(id, &window, root)
	state := target.state
	state.status = &core.VcsStatusReply{}
	state.lists.read = true
	state.lists.root = root.Path
	state.lists.state = defaultChangeLists()
	state.lists.state.Lists = append(state.lists.state.Lists, core.ChangeList{ID: "later", Name: "Later"})
	state.lists.members = make(map[string]string, perfChangedFiles)
	for i := range perfChangedFiles {
		path := fmt.Sprintf("src/item-%04d.txt", i)
		state.status.Changes = append(state.status.Changes, core.VcsChange{Path: path, Status: "modified"})
		if i%2 != 0 {
			state.lists.members[path] = "later"
		}
	}
	state.collectRows()
	h.chromeAction(core.SetChromeOpen(id, true))
	h.settleChain()
	if !h.shows("item-0000.txt") || !h.shows(h.app.text.Commit.ChangeList+h.shared("git.changelists.activeSuffix")) {
		t.Fatalf("the active list does not show its first change: rows=%d, visible=%v", len(state.rows), h.driver.Snapshot().Labels)
	}
	return h, target
}

func BenchmarkVcsChangeLists(b *testing.B) {
	h, _ := perfVcsChangeLists(b)
	b.Run("Paint/1000changes", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			perfPaint(b, h)
		}
	})
	b.Run("Scroll/1000changes", func(b *testing.B) {
		benchWheel(b, h, center(h.hitLabeled("src/item-0000.txt")))
	})
}
