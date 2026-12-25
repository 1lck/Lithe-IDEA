package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui/textview"
)

// The workbench performance baseline: what the window does around the editor, measured through
// the same headless driver and the real Core the behavioral tests use. Each benchmark is one
// thing the user does and the frame that shows it. The names are
// BenchmarkWorkbench<Scenario>/<variant>/<scale>; the scale is the last segment so the report
// can compare a small and a large input of one scenario (scripts/desktop/perf/workbench-bench.sh,
// budgets in desktop/benchmarks/workbench-budgets.json).
//
// What this does not measure: process start, loading the Core library and fonts, creating a
// native window, the GPU, and Git, which the harness answers from memory. Those need the
// packaged application.

// perfScale is one input size of a scenario and the name the benchmark gives it.
type perfScale struct {
	count int
	name  string
}

var (
	perfProjectScales = []perfScale{{1000, "1000files"}, {20000, "20000files"}}
	perfTreeScales    = []perfScale{{1000, "1000rows"}, {20000, "20000rows"}}
)

// perfHarness is an English window over the real Core.
func perfHarness(t testing.TB) *harness {
	t.Helper()
	return newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
}

// perfPaint paints one frame, as the window does after a change no input caused. The driver's
// input methods handle an event and repaint as a window does, so a benchmark that only sends
// input does not call it.
func perfPaint(t testing.TB, h *harness) {
	t.Helper()
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
}

// BenchmarkMarkdownEditing includes the frame that presents each result. Warm
// up the initial slash outside the loop so its intentional delay is not timed.
func BenchmarkMarkdownEditing(b *testing.B) {
	for _, scenario := range []string{"selection/5actions", "slashInput/6headings", "slashPaint/13items"} {
		b.Run(scenario, func(b *testing.B) {
			h := perfHarness(b)
			d := openMarkdown(b, h, "Notes\n\n")
			h.click(center(editorRect(h, d)))
			if scenario == "selection/5actions" {
				d.view.SetSelection(0, 2)
				perfPaint(b, h)
				h.await("selection toolbar", func() bool { return controlShown(h, h.app.markdownActionLabel("bold")) })
				b.ReportAllocs()
				key := gfx.KeyRight
				for b.Loop() {
					if err := h.driver.Key(key, gfx.ModifierShift); err != nil {
						b.Fatal(err)
					}
					h.await("updated selection actions", func() bool {
						s := h.app.markdownEditing
						return s.current(d) && len(s.items) == 5
					})
					if key == gfx.KeyRight {
						key = gfx.KeyLeft
					} else {
						key = gfx.KeyRight
					}
				}
				return
			}
			end := d.view.TextSnapshot().Len()
			d.view.SetSelection(end, end)
			h.typeText("/")
			h.await("slash menu", func() bool { return controlShown(h, h.app.markdownActionLabel("table")) })
			if scenario == "slashPaint/13items" {
				if len(h.app.markdownEditing.items) != 13 {
					b.Fatal("expected the full slash menu")
				}
				b.ReportAllocs()
				for b.Loop() {
					perfPaint(b, h)
				}
				return
			}
			h.typeText("heading")
			waitFor := func(count int) {
				h.await("filtered menu", func() bool {
					s := h.app.markdownEditing
					return s.current(d) && s.menuVisible && len(s.items) == count
				})
			}
			waitFor(6)
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				if i%2 == 0 {
					h.typeText("1")
					waitFor(1)
				} else {
					h.key(gfx.KeyBackspace)
					waitFor(6)
				}
			}
		})
	}
}

// perfSourceProject writes a project of files Go files, fifty to a folder under src. Every
// hundredth file has a line with alphaNeedle and the one after it a line with betaNeedle, so a
// search for either finds one file in a hundred whatever the size of the project.
func perfSourceProject(b *testing.B, files int) string {
	b.Helper()
	root := b.TempDir()
	var dir string
	for i := range files {
		if i%50 == 0 {
			dir = filepath.Join(root, "src", fmt.Sprintf("pkg%04d", i/50))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				b.Fatal(err)
			}
		}
		var text strings.Builder
		fmt.Fprintf(&text, "package pkg%04d\n\n// File%05d holds one generated function.\nfunc File%05d(input int) int {\n", i/50, i, i)
		for line := range 12 {
			fmt.Fprintf(&text, "\tinput = input*%d + %d\n", line+3, i)
		}
		switch i % 100 {
		case 0:
			text.WriteString("\t// alphaNeedle marks this file\n")
		case 1:
			text.WriteString("\t// betaNeedle marks this file\n")
		}
		text.WriteString("\treturn input\n}\n")
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%05d.go", i)), []byte(text.String()), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	return root
}

// perfFlatProject writes a project with a folder "big" of rows empty files and a folder "pkg" of
// a hundred, so the tree can hold rows loaded nodes while a small folder opens and closes.
func perfFlatProject(t testing.TB, rows int) string {
	t.Helper()
	root := t.TempDir()
	for _, folder := range []struct {
		name  string
		files int
	}{{"big", rows}, {"pkg", 100}} {
		dir := filepath.Join(root, folder.name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for i := range folder.files {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%05d.txt", i)), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

// perfTreeReady reports whether the project's tree has listed everything it was asked to.
func perfTreeReady(p *project) bool {
	tree := &p.tree
	return tree.root != nil && tree.root.listed && treeIdle(p) && !tree.rowsDirty &&
		(!treeUsesRecursiveWatch() || p.search.watchReady)
}

// perfOpenTree opens the flat project with "big" expanded and returns its "pkg" folder.
func perfOpenTree(t testing.TB, h *harness, rows int) (*project, *treeNode) {
	t.Helper()
	h.open(perfFlatProject(t, rows))
	p := h.app.project
	h.await("root listing", func() bool { return perfTreeReady(p) })
	find := func(name string) *treeNode {
		for _, child := range p.tree.root.children {
			if child.name == name {
				return child
			}
		}
		t.Fatalf("the tree has no %q", name)
		return nil
	}
	big := find("big")
	h.app.toggleFolder(p, big)
	h.await("big listing", func() bool {
		perfPaint(t, h)
		return big.listed && perfTreeReady(p)
	})
	if got := len(p.tree.rows); got < rows {
		t.Fatalf("the tree shows %d rows, want at least %d", got, rows)
	}
	return p, find("pkg")
}

// BenchmarkWorkbenchStartup is the window's own share of a start: New, which reads the settings
// and asks Core for the layout, and the first frame of the welcome screen.
func BenchmarkWorkbenchStartup(b *testing.B) {
	b.Run("welcome", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			dir := b.TempDir()
			if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
				b.Fatal(err)
			}
			options := Options{
				Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en-US"},
				DisablePluginRecommendations: true, trustEveryWorkspace: true,
				Now: func() time.Time { return time.Unix(1_700_000_000, 0) },
			}
			b.StartTimer()
			window := New(options)
			driver, err := app.NewDriver(window.Config(), nil)
			b.StopTimer()
			if err != nil {
				b.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			if err := window.tasks.running.WaitContext(ctx); err != nil {
				b.Fatalf("startup tasks: %v", err)
			}
			driver.Close()
			if idle := window.settingsPublication.settingsSaveIdle(); idle != nil {
				select {
				case <-idle:
				case <-ctx.Done():
					b.Fatal("the settings save did not finish")
				}
			}
			cancel()
			b.StartTimer()
		}
	})
}

// BenchmarkWorkbenchOpenProject is from choosing a folder to the frame that shows its listed
// root. The size of the project must not matter: nothing below the root is read to show it.
func BenchmarkWorkbenchOpenProject(b *testing.B) {
	for _, scale := range perfProjectScales {
		b.Run("tree/"+scale.name, func(b *testing.B) {
			root := perfSourceProject(b, scale.count)
			h := perfHarness(b)
			b.ReportAllocs()
			for b.Loop() {
				h.app.openProject(root)
				h.await("root listing", func() bool { return h.app.project != nil && perfTreeReady(h.app.project) })
				perfPaint(b, h)
				b.StopTimer()
				h.app.closeProject()
				h.await("project closed", func() bool { return h.app.project == nil })
				h.settle()
				b.StartTimer()
			}
		})
	}
}

// BenchmarkWorkbenchTreeExpand opens and closes a folder of a hundred files while the tree holds
// many loaded rows: two user actions, each with the listing it waits for and its frame.
func BenchmarkWorkbenchTreeExpand(b *testing.B) {
	for _, scale := range perfTreeScales {
		b.Run("folder100/"+scale.name, func(b *testing.B) {
			h := perfHarness(b)
			p, pkg := perfOpenTree(b, h, scale.count)
			b.ReportAllocs()
			for b.Loop() {
				h.app.toggleFolder(p, pkg)
				h.await("pkg listing", func() bool {
					perfPaint(b, h)
					return pkg.listed && perfTreeReady(p)
				})
				h.app.toggleFolder(p, pkg)
				perfPaint(b, h)
			}
		})
	}
}

// BenchmarkWorkbenchTreeSelect is a click on a file row and its frame, while the tree holds many
// loaded rows.
func BenchmarkWorkbenchTreeSelect(b *testing.B) {
	for _, scale := range perfTreeScales {
		b.Run("click/"+scale.name, func(b *testing.B) {
			h := perfHarness(b)
			p, _ := perfOpenTree(b, h, scale.count)
			points := [2]gfx.Point{center(h.treeRowHit("file00001.txt").Bounds), center(h.treeRowHit("file00003.txt").Bounds)}
			b.ReportAllocs()
			i := 0
			for ; b.Loop(); i++ {
				h.sendClick(points[i%2])
			}
			if p.tree.selected == nil || !strings.HasPrefix(p.tree.selected.name, "file0000") {
				b.Fatalf("the clicks selected %+v, want one of the clicked files", p.tree.selected)
			}
		})
	}
}

// perfTreeScrollDelta cycles down 100 steps and back up 100 steps so the view keeps moving
// without resting against either end.
func perfTreeScrollDelta(step int) float32 {
	if step%200 >= 100 {
		return -66
	}
	return 66
}

// perfTreeRowY returns the current top Y coordinate of the named tree row, if visible.
func perfTreeRowY(h *harness, name string) (float32, bool) {
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel && hit.Bounds.Width > 100 && h.treeRowOwned(hit.ID) {
			return hit.Bounds.Y, true
		}
	}
	return 0, false
}

// perfTreeScrolled verifies that wheel scrolling actually moved the tree. Because Viva's
// ListState subtracts listOverscan (2 rows) from rowAt(offset), a net scroll of one 66px step
// (at step%200 == 1 or 199) leaves Visible()'s first index at 0 even though rows moved up;
// checking the maximum first row seen across steps (and the row's Y delta for a single step)
// distinguishes round-trip scrolling from a wheel that never scrolled at all.
func perfTreeScrolled(p *project, h *harness, steps, maxFirst int, startY float32) bool {
	if steps <= 0 {
		return true
	}
	if maxFirst > 0 {
		return true
	}
	if steps == 1 {
		first, last := p.tree.view.Visible()
		endY, ok := perfTreeRowY(h, "file00003.txt")
		return last >= first && (!ok || endY < startY)
	}
	return false
}

// BenchmarkWorkbenchTreeScroll is one wheel step over the tree and its frame.
func BenchmarkWorkbenchTreeScroll(b *testing.B) {
	for _, scale := range perfTreeScales {
		b.Run("wheel/"+scale.name, func(b *testing.B) {
			h := perfHarness(b)
			p, _ := perfOpenTree(b, h, scale.count)
			row := h.treeRowHit("file00003.txt").Bounds
			at := center(row)
			b.ReportAllocs()
			i := 0
			maxFirst := 0
			for ; b.Loop(); i++ {
				if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: perfTreeScrollDelta(i), Precise: true}); err != nil {
					b.Fatal(err)
				}
				if first, _ := p.tree.view.Visible(); first > maxFirst {
					maxFirst = first
				}
			}
			if !perfTreeScrolled(p, h, i, maxFirst, row.Y) {
				b.Fatal("the wheel did not scroll the tree")
			}
		})
	}
}

// TestWorkbenchTreeScrollVerification verifies that perfTreeScrolled accepts round-trip wheel
// runs ending at net offset 0 or 66px (where overscan keeps Visible() at 0) and rejects runs
// whose wheel events never scrolled the tree.
func TestWorkbenchTreeScrollVerification(t *testing.T) {
	runWheel := func(t *testing.T, h *harness, p *project, at gfx.Point, steps int) (int, float32) {
		t.Helper()
		maxFirst := 0
		for i := range steps {
			if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: perfTreeScrollDelta(i), Precise: true}); err != nil {
				t.Fatal(err)
			}
			if first, _ := p.tree.view.Visible(); first > maxFirst {
				maxFirst = first
			}
		}
		first, _ := p.tree.view.Visible()
		return maxFirst, float32(first)
	}

	for _, steps := range []int{1, 2, 199, 200, 201} {
		t.Run(fmt.Sprintf("scrolled/%d", steps), func(t *testing.T) {
			h := perfHarness(t)
			p, _ := perfOpenTree(t, h, 400)
			row := h.treeRowHit("file00003.txt").Bounds
			maxFirst, endFirst := runWheel(t, h, p, center(row), steps)
			if steps >= 199 && endFirst != 0 {
				t.Fatalf("steps=%d ended at first=%v, want 0 due to overscan/round-trip", steps, endFirst)
			}
			if !perfTreeScrolled(p, h, steps, maxFirst, row.Y) {
				t.Fatalf("steps=%d: perfTreeScrolled = false (maxFirst=%d), want true", steps, maxFirst)
			}
		})
		t.Run(fmt.Sprintf("not_scrolled/%d", steps), func(t *testing.T) {
			h := perfHarness(t)
			p, _ := perfOpenTree(t, h, 400)
			row := h.treeRowHit("file00003.txt").Bounds
			maxFirst, _ := runWheel(t, h, p, gfx.Point{X: 0, Y: 0}, steps)
			if perfTreeScrolled(p, h, steps, maxFirst, row.Y) {
				t.Fatalf("steps=%d: perfTreeScrolled = true (maxFirst=%d), want false when tree did not scroll", steps, maxFirst)
			}
		})
	}
}

// BenchmarkWorkbenchSearch is Find in Files from the query to its first page of results. "warm"
// searches an index that is ready, as every query after the first does; "cold" builds the index
// first, as the first query in a project and a refresh do.
func BenchmarkWorkbenchSearch(b *testing.B) {
	queries := [2]searchQuery{{text: "alphaNeedle"}, {text: "betaNeedle"}}
	for _, scale := range perfProjectScales {
		open := func(b *testing.B) (*harness, *project) {
			h := perfHarness(b)
			h.app.searchView.delay = 0
			h.open(perfSourceProject(b, scale.count))
			p := h.app.project
			h.app.updateProjectSearch(p, queries[1])
			h.awaitWithin(60*time.Second, "first search", func() bool { return !p.search.loading && len(p.search.matches) > 0 })
			return h, p
		}
		found := func(h *harness, p *project) {
			h.awaitWithin(60*time.Second, "search results", func() bool { return !p.search.loading && len(p.search.matches) > 0 })
		}
		b.Run("warm/"+scale.name, func(b *testing.B) {
			h, p := open(b)
			b.ReportAllocs()
			i := 0
			for ; b.Loop(); i++ {
				h.app.updateProjectSearch(p, queries[i%2])
				found(h, p)
				perfPaint(b, h)
			}
		})
		b.Run("cold/"+scale.name, func(b *testing.B) {
			h, p := open(b)
			b.ReportAllocs()
			for b.Loop() {
				h.app.refreshProjectSearch(p)
				found(h, p)
				perfPaint(b, h)
			}
		})
	}
}

// perfLogText is n bytes of log lines with colour escapes, as a build or a server prints them.
func perfLogText(n int) string {
	var text strings.Builder
	for i := 0; text.Len() < n; i++ {
		fmt.Fprintf(&text, "2026-12-04 10:%02d:%02d.%03d \x1b[32mINFO\x1b[0m [worker-%d] request %d handled by service.handler in %d ms\n",
			i/60%60, i%60, i%1000, i%8, i, i%97)
	}
	return text.String()
}

// perfRunConsole shows a run in the Run window whose console already holds lines lines.
func perfRunConsole(t testing.TB, lines int) (*harness, *runEntry, *outputDecoder) {
	t.Helper()
	h := perfHarness(t)
	h.open(t.TempDir())
	run, decoder := perfShowConsole(t, h, lines)
	return h, run, decoder
}

// perfShowConsole shows a run in the Run window of h's project, whose console holds lines lines.
func perfShowConsole(t testing.TB, h *harness, lines int) (*runEntry, *outputDecoder) {
	t.Helper()
	p := h.app.project
	run := &runEntry{id: "run-1", label: "Serve", running: true, processRunning: true, output: newOutputBuffer(runOutputMaxLines, runOutputBytes)}
	decoder := newOutputDecoder(h.app.kernel, h.app.outputEncodingPolicy())
	for run.output.count() < lines {
		chunk, err := decoder.decode(perfLogText(64 << 10))
		if err != nil {
			t.Fatal(err)
		}
		run.output.apply(chunk)
	}
	p.build.runs = append(p.build.runs, run)
	p.build.view = run.id
	if !h.app.chrome.isOpen(catalogIndex[itemRun]) {
		h.app.reduceChrome(core.SetChromeOpen(itemRun, true))
	}
	h.settle()
	perfPaint(t, h)
	return run, decoder
}

// BenchmarkWorkbenchOutputAppend is a running program printing: one chunk decoded by Core, added
// to the console and painted. "line" is one line, the size an interactive program prints at a
// time; "64KiB" is a full pipe read of a program that prints as fast as it can, and reports the
// throughput. The console is empty or already at its line limit, where each new line drops one.
func BenchmarkWorkbenchOutputAppend(b *testing.B) {
	line := "2026-12-04 10:00:00.000 \x1b[32mINFO\x1b[0m [worker-1] request handled in 12 ms\n"
	for _, chunk := range []struct{ name, text string }{{"line", line}, {"64KiB", perfLogText(64 << 10)}} {
		for _, scale := range []perfScale{{0, "0lines"}, {runOutputMaxLines, fmt.Sprintf("%dlines", runOutputMaxLines)}} {
			b.Run(chunk.name+"/"+scale.name, func(b *testing.B) {
				h, run, decoder := perfRunConsole(b, scale.count)
				b.ReportAllocs()
				b.SetBytes(int64(len(chunk.text)))
				for b.Loop() {
					decoded, err := decoder.decode(chunk.text)
					if err != nil {
						b.Fatal(err)
					}
					h.app.applyRunOutput(run.id, decoded)
					perfPaint(b, h)
					if scale.count == 0 {
						b.StopTimer()
						run.output.clear()
						b.StartTimer()
					}
				}
			})
		}
	}
}

// perfOutputScrollDelta cycles up 100 steps and back down 100 steps so the console keeps moving
// without resting against either end.
func perfOutputScrollDelta(step int) float32 {
	if step%200 >= 100 {
		return 66
	}
	return -66
}

// perfOutputScrolled verifies that wheel scrolling actually moved the console. A 200-step
// round trip returns Visible() to startFirst at the end, so tracking the minimum first line
// seen across steps (and targetLine's Y delta for a single step) distinguishes round-trip
// scrolling from a wheel that never scrolled at all.
func perfOutputScrolled(run *runEntry, steps, startFirst, minFirst, targetLine int, startY float32) bool {
	if steps <= 0 {
		return true
	}
	if minFirst < startFirst {
		return true
	}
	if steps == 1 {
		first, last := run.console.Visible()
		endAt, ok := run.console.PointOf(textview.Point{Line: targetLine})
		return last > first && (!ok || endAt.Y > startY)
	}
	return false
}

// BenchmarkWorkbenchOutputScroll is one wheel step over a console at its line limit and its frame.
func BenchmarkWorkbenchOutputScroll(b *testing.B) {
	scale := fmt.Sprintf("%dlines", runOutputMaxLines)
	b.Run("wheel/"+scale, func(b *testing.B) {
		h, run, _ := perfRunConsole(b, runOutputMaxLines)
		targetLine := run.output.start + run.output.count() - 2
		at, ok := run.console.PointOf(textview.Point{Line: targetLine})
		if !ok {
			b.Fatal("the end of the console is not on screen")
		}
		startFirst, _ := run.console.Visible()
		minFirst := startFirst
		b.ReportAllocs()
		i := 0
		for ; b.Loop(); i++ {
			if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: perfOutputScrollDelta(i), Precise: true}); err != nil {
				b.Fatal(err)
			}
			if first, _ := run.console.Visible(); first < minFirst {
				minFirst = first
			}
		}
		if !perfOutputScrolled(run, i, startFirst, minFirst, targetLine, at.Y) {
			b.Fatal("the wheel did not scroll the console")
		}
	})
}

// TestWorkbenchOutputScrollVerification verifies that perfOutputScrolled accepts round-trip
// wheel runs (including 200 steps that return Visible() to startFirst) and 1-step sub-line
// scrolls, and rejects runs whose wheel events never scrolled the console.
func TestWorkbenchOutputScrollVerification(t *testing.T) {
	runWheel := func(t *testing.T, h *harness, run *runEntry, at gfx.Point, steps int) (int, int, int) {
		t.Helper()
		startFirst, _ := run.console.Visible()
		minFirst := startFirst
		for i := range steps {
			if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: perfOutputScrollDelta(i), Precise: true}); err != nil {
				t.Fatal(err)
			}
			if first, _ := run.console.Visible(); first < minFirst {
				minFirst = first
			}
		}
		endFirst, _ := run.console.Visible()
		return startFirst, minFirst, endFirst
	}

	for _, steps := range []int{1, 2, 199, 200, 201} {
		t.Run(fmt.Sprintf("scrolled/%d", steps), func(t *testing.T) {
			h, run, _ := perfRunConsole(t, runOutputMaxLines)
			targetLine := run.output.start + run.output.count() - 2
			at, ok := run.console.PointOf(textview.Point{Line: targetLine})
			if !ok {
				t.Fatal("the end of the console is not on screen")
			}
			startFirst, minFirst, endFirst := runWheel(t, h, run, at, steps)
			if steps == 200 && endFirst != startFirst {
				t.Fatalf("steps=%d ended at first=%d, want %d after round-trip", steps, endFirst, startFirst)
			}
			if steps != 200 && endFirst >= startFirst {
				t.Fatalf("steps=%d ended at first=%d, want < %d", steps, endFirst, startFirst)
			}
			if !perfOutputScrolled(run, steps, startFirst, minFirst, targetLine, at.Y) {
				t.Fatalf("steps=%d: perfOutputScrolled = false (startFirst=%d minFirst=%d), want true", steps, startFirst, minFirst)
			}
		})
		t.Run(fmt.Sprintf("not_scrolled/%d", steps), func(t *testing.T) {
			h, run, _ := perfRunConsole(t, runOutputMaxLines)
			targetLine := run.output.start + run.output.count() - 2
			at, ok := run.console.PointOf(textview.Point{Line: targetLine})
			if !ok {
				t.Fatal("the end of the console is not on screen")
			}
			startFirst, minFirst, endFirst := runWheel(t, h, run, gfx.Point{X: 0, Y: 0}, steps)
			if endFirst != startFirst || minFirst != startFirst {
				t.Fatalf("steps=%d unexpectedly scrolled console: startFirst=%d minFirst=%d endFirst=%d", steps, startFirst, minFirst, endFirst)
			}
			if perfOutputScrolled(run, steps, startFirst, minFirst, targetLine, at.Y) {
				t.Fatalf("steps=%d: perfOutputScrolled = true (startFirst=%d minFirst=%d), want false when console did not scroll", steps, startFirst, minFirst)
			}
		})
	}

	t.Run("subline/1", func(t *testing.T) {
		h, run, _ := perfRunConsole(t, runOutputMaxLines)
		targetLine := run.output.start + run.output.count() - 2
		at, ok := run.console.PointOf(textview.Point{Line: targetLine})
		if !ok {
			t.Fatal("the end of the console is not on screen")
		}
		startFirst, _ := run.console.Visible()
		if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: -1, Precise: true}); err != nil {
			t.Fatal(err)
		}
		endFirst, _ := run.console.Visible()
		if !perfOutputScrolled(run, 1, startFirst, min(startFirst, endFirst), targetLine, at.Y) {
			t.Fatalf("1px scroll did not satisfy perfOutputScrolled (startFirst=%d endFirst=%d)", startFirst, endFirst)
		}
	})
}

// perfAgentConversation is a conversation of turns completed turns, each a prompt, a thought,
// two tool calls and a reply, and a turn in progress whose reply is being written. It returns
// the index of that reply.
func perfAgentConversation(turns int) (*agentConversation, int) {
	conversation := sampleAgentConversation()
	t := conversation.transcript
	reply := strings.Repeat("The total is summed per line item and rounded once at the end. ", 6)
	for turn := uint64(1); turn <= uint64(turns)+1; turn++ {
		fixturePrompt(t, fmt.Sprintf("Fix the cart total, part %d", turn))
		fixtureAccepted(t, turn)
		for _, event := range []agents.Event{
			{Kind: "message", Turn: turn, Role: "thought", MessageID: fmt.Sprintf("think-%d", turn), Text: "Look at the sum"},
			{Kind: "toolCall", Turn: turn, ToolCallID: fmt.Sprintf("read-%d", turn), ToolKind: "read", Status: "completed", Title: "Read cart.go"},
			{Kind: "toolCall", Turn: turn, ToolCallID: fmt.Sprintf("test-%d", turn), ToolKind: "execute", Status: "completed", Title: "go test"},
			{Kind: "message", Turn: turn, Role: "assistant", MessageID: fmt.Sprintf("reply-%d", turn), Text: reply},
		} {
			fixtureEvent(t, event)
		}
		if turn <= uint64(turns) {
			fixtureEvent(t, agents.Event{Kind: "turnEnded", Turn: turn, Reason: "completed"})
		}
	}
	return conversation, len(t.Entries) - 1
}

const (
	perfAgentStreamPiece      = "and the tests cover it. "
	perfAgentStreamResetBytes = 4096
)

// perfAgentAppendBatch builds the projection delta used to append piece to reply entry at.
func perfAgentAppendBatch(t testing.TB, at int, piece string) agents.ProjectionBatch {
	t.Helper()
	var batch agents.ProjectionBatch
	template := fmt.Sprintf(`{"Pages":[{"Room":true,"Edits":[{"At":%d,"Append":%q}]}]}`, at, piece)
	if err := json.Unmarshal([]byte(template), &batch); err != nil {
		t.Fatal(err)
	}
	return batch
}

// perfAgentStreamTracker verifies every step of BenchmarkWorkbenchAgentStream so periodic
// resets back to base cannot cause false failures when the iteration count lands on a reset
// boundary, while still failing if any step drops an append or corrupts the reply prefix.
type perfAgentStreamTracker struct {
	base    string
	prevLen int
	steps   int
	resets  int
	broken  bool
}

func newPerfAgentStreamTracker(base string) perfAgentStreamTracker {
	return perfAgentStreamTracker{base: base, prevLen: len(base)}
}

// step checks that text preserved base and grew since the previous step, and reports whether
// it crossed the benchmark reset threshold.
func (s *perfAgentStreamTracker) step(text string) bool {
	s.steps++
	if len(text) <= s.prevLen || !strings.HasPrefix(text, s.base) {
		s.broken = true
		return false
	}
	s.prevLen = len(text)
	return len(text) > len(s.base)+perfAgentStreamResetBytes
}

// reset records that the caller restored the reply to base and verifies the reset text.
func (s *perfAgentStreamTracker) reset(text string) {
	s.resets++
	if text != s.base {
		s.broken = true
	}
	s.prevLen = len(text)
}

// ok reports whether every observed step appended to base without corrupting its prefix.
func (s *perfAgentStreamTracker) ok(text string) bool {
	if s.steps <= 0 {
		return true
	}
	if s.broken || !strings.HasPrefix(text, s.base) {
		return false
	}
	return s.resets > 0 || len(text) > len(s.base)
}

// BenchmarkWorkbenchAgentStream is one piece of a reply arriving and its frame, in a conversation
// that follows its end: what repeats many times a second while an agent answers. The scale is
// the number of earlier turns the conversation holds.
func BenchmarkWorkbenchAgentStream(b *testing.B) {
	for _, scale := range []perfScale{{10, "10turns"}, {400, "400turns"}} {
		b.Run("delta/"+scale.name, func(b *testing.B) {
			conversation, last := perfAgentConversation(scale.count)
			h := showAgentConversation(b, conversation)
			v := &h.app.agentsView
			t := conversation.transcript
			base := t.Entries[last].Text
			batch := perfAgentAppendBatch(b, last, perfAgentStreamPiece)
			perfPaint(b, h)
			b.ReportAllocs()
			tracker := newPerfAgentStreamTracker(base)
			for b.Loop() {
				batch.Base = t.Revision
				batch.Pages[0].Revision = t.Revision + 1
				applyAgentBatch(v, agents.EventBatch{Projections: map[string]agents.ProjectionBatch{t.Session: batch}}, h.app.now())
				perfPaint(b, h)
				if tracker.step(t.Entries[last].Text) {
					// A reply that grew for the whole run would measure a different text every time.
					b.StopTimer()
					t.Entries[last].Text = base
					tracker.reset(t.Entries[last].Text)
					b.StartTimer()
				}
			}
			if !tracker.ok(t.Entries[last].Text) {
				b.Fatal("the pieces did not reach the reply")
			}
		})
	}
}

// TestWorkbenchAgentStreamVerification verifies that perfAgentStreamTracker accepts runs
// across reset boundaries (1, 170, 171, 172 steps) while rejecting dropped appends and
// corrupted prefixes before, at, or after a reset.
func TestWorkbenchAgentStreamVerification(t *testing.T) {
	setup := func(t *testing.T) (*harness, *agentsState, *agents.Transcript, int, string, agents.ProjectionBatch) {
		t.Helper()
		conversation, last := perfAgentConversation(10)
		h := showAgentConversation(t, conversation)
		v := &h.app.agentsView
		tr := conversation.transcript
		base := tr.Entries[last].Text
		batch := perfAgentAppendBatch(t, last, perfAgentStreamPiece)
		perfPaint(t, h)
		return h, v, tr, last, base, batch
	}
	applyStep := func(h *harness, v *agentsState, tr *agents.Transcript, last int, base string, batch agents.ProjectionBatch, tracker *perfAgentStreamTracker) {
		batch.Base = tr.Revision
		batch.Pages[0].Revision = tr.Revision + 1
		applyAgentBatch(v, agents.EventBatch{Projections: map[string]agents.ProjectionBatch{tr.Session: batch}}, h.app.now())
		perfPaint(h.t, h)
		if tracker.step(tr.Entries[last].Text) {
			tr.Entries[last].Text = base
			tracker.reset(tr.Entries[last].Text)
		}
	}

	for _, tc := range []struct {
		steps      int
		wantResets int
		wantTail   int
	}{
		{steps: 1, wantResets: 0, wantTail: len(perfAgentStreamPiece)},
		{steps: 170, wantResets: 0, wantTail: 170 * len(perfAgentStreamPiece)},
		{steps: 171, wantResets: 1, wantTail: 0},
		{steps: 172, wantResets: 1, wantTail: len(perfAgentStreamPiece)},
	} {
		t.Run(fmt.Sprintf("stream/%d", tc.steps), func(t *testing.T) {
			h, v, tr, last, base, batch := setup(t)
			tracker := newPerfAgentStreamTracker(base)
			for range tc.steps {
				applyStep(h, v, tr, last, base, batch, &tracker)
			}
			if tracker.resets != tc.wantResets {
				t.Fatalf("steps=%d: resets=%d, want %d", tc.steps, tracker.resets, tc.wantResets)
			}
			if got := len(tr.Entries[last].Text) - len(base); got != tc.wantTail {
				t.Fatalf("steps=%d: tail len=%d, want %d", tc.steps, got, tc.wantTail)
			}
			if !tracker.ok(tr.Entries[last].Text) {
				t.Fatalf("steps=%d: tracker.ok = false, want true", tc.steps)
			}
		})
	}

	t.Run("no_append/1", func(t *testing.T) {
		h, v, tr, last, base, batch := setup(t)
		tracker := newPerfAgentStreamTracker(base)
		batch.Base = tr.Revision + 99
		batch.Pages[0].Revision = batch.Base + 1
		applyAgentBatch(v, agents.EventBatch{Projections: map[string]agents.ProjectionBatch{tr.Session: batch}}, h.app.now())
		perfPaint(t, h)
		if tracker.step(tr.Entries[last].Text) {
			t.Fatal("stale batch should not trigger reset")
		}
		if tracker.ok(tr.Entries[last].Text) {
			t.Fatal("tracker.ok = true, want false when no piece was appended")
		}
	})

	t.Run("no_append_before_reset/171", func(t *testing.T) {
		h, v, tr, last, base, batch := setup(t)
		tracker := newPerfAgentStreamTracker(base)
		for range 170 {
			applyStep(h, v, tr, last, base, batch, &tracker)
		}
		batch.Base = tr.Revision + 99
		batch.Pages[0].Revision = batch.Base + 1
		applyAgentBatch(v, agents.EventBatch{Projections: map[string]agents.ProjectionBatch{tr.Session: batch}}, h.app.now())
		perfPaint(t, h)
		if tracker.step(tr.Entries[last].Text) {
			t.Fatal("stale step 171 should not trigger reset")
		}
		if tracker.ok(tr.Entries[last].Text) {
			t.Fatal("tracker.ok = true, want false when step 171 did not append")
		}
	})

	t.Run("no_append_after_reset/172", func(t *testing.T) {
		h, v, tr, last, base, batch := setup(t)
		tracker := newPerfAgentStreamTracker(base)
		for range 171 {
			applyStep(h, v, tr, last, base, batch, &tracker)
		}
		batch.Base = tr.Revision + 99
		batch.Pages[0].Revision = batch.Base + 1
		applyAgentBatch(v, agents.EventBatch{Projections: map[string]agents.ProjectionBatch{tr.Session: batch}}, h.app.now())
		perfPaint(t, h)
		if tracker.step(tr.Entries[last].Text) {
			t.Fatal("stale step 172 should not trigger reset")
		}
		if tracker.ok(tr.Entries[last].Text) {
			t.Fatal("tracker.ok = true, want false when post-reset step did not append")
		}
	})

	t.Run("prefix_corrupted", func(t *testing.T) {
		base := "reply-base"
		// Corrupted before reset threshold even while length grows.
		tracker := newPerfAgentStreamTracker(base)
		if tracker.step("corrupted-" + perfAgentStreamPiece) {
			t.Fatal("corrupted prefix should not trigger reset")
		}
		if tracker.ok("corrupted-" + perfAgentStreamPiece) {
			t.Fatal("tracker.ok = true, want false when prefix was corrupted")
		}

		// Corrupted right at the reset threshold.
		tracker = newPerfAgentStreamTracker(base)
		bigCorrupt := "corrupted-" + strings.Repeat("x", perfAgentStreamResetBytes+100)
		if tracker.step(bigCorrupt) {
			t.Fatal("corrupted oversize text should not trigger reset")
		}
		if tracker.ok(base) {
			t.Fatal("tracker.ok = true, want false when an earlier step had a corrupted prefix")
		}

		// Corrupted after reset (caller restored wrong text).
		tracker = newPerfAgentStreamTracker(base)
		oversize := base + strings.Repeat("x", perfAgentStreamResetBytes+1)
		if !tracker.step(oversize) {
			t.Fatal("valid oversize step should trigger reset")
		}
		tracker.reset("wrong-reset")
		if tracker.ok(base) {
			t.Fatal("tracker.ok = true, want false when reset did not restore base")
		}

		// Corrupted after loop exits even if steps passed.
		tracker = newPerfAgentStreamTracker(base)
		if tracker.step(base + perfAgentStreamPiece) {
			t.Fatal("single piece should not trigger reset")
		}
		if tracker.ok("wrong-final") {
			t.Fatal("tracker.ok = true, want false when final text lacks base prefix")
		}
	})
}

// perfTypeLine is the one-based line BenchmarkWorkbenchType types on.
const perfTypeLine = 2000

// perfOpenForTyping opens a project of one Go file holding text in h, with the caret on
// perfTypeLine.
func perfOpenForTyping(b *testing.B, h *harness, text []byte) *document {
	b.Helper()
	root := b.TempDir()
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, text, 0o600); err != nil {
		b.Fatal(err)
	}
	// Auto-save writes the file a while after an edit, which would land in a later iteration at
	// random.
	h.app.settings.DisableAutoSave = true
	h.open(root)
	p := h.app.project
	// The same line at every size: the small document is the start of the large one. It is far
	// enough down that the text before it spans rope leaves, as in any file longer than a screen
	// or two.
	h.app.openFileAt(p, path, perfTypeLine)
	h.awaitWithin(60*time.Second, "the file", func() bool {
		d := p.docs.byPath(path)
		return d != nil && d.view != nil && d.view.TextSnapshot().Len() == len(text)
	})
	return p.docs.byPath(path)
}

// BenchmarkWorkbenchType is a keystroke and its frame in a file opened through the window, so it
// includes what the window does on every edit and the editor's own baseline leaves out. "plain"
// is a file without breakpoints. The others have one breakpoint, which every edit moves with the
// text: "breakpoint" has it above the line typed on, where no edit reaches it; "breakpointBelow"
// ten lines below, as when editing the code around a breakpoint; and "breakpointEnd" on the last
// line of the file, the farthest a breakpoint can be from the edit.
func BenchmarkWorkbenchType(b *testing.B) {
	for _, variant := range []string{"plain", "breakpoint", "breakpointBelow", "breakpointEnd"} {
		for _, size := range editorperf.Sizes() {
			b.Run(variant+"/"+size.Name, func(b *testing.B) {
				text := editorperf.Text(editorperf.Go, size.Bytes)
				h := perfHarness(b)
				d := perfOpenForTyping(b, h, text)
				p := h.app.project
				switch variant {
				case "breakpoint":
					h.app.toggleBreakpointAt(p, d.path, 10)
				case "breakpointBelow":
					h.app.toggleBreakpointAt(p, d.path, perfTypeLine+10)
				case "breakpointEnd":
					// The text ends with a line break, so its last line with text is the
					// one before the empty line that follows the break.
					h.app.toggleBreakpointAt(p, d.path, int64(d.view.TextSnapshot().LineCount()-1))
				}
				before := slices.Clone(p.debug.breakpoints[d.path])
				if err := h.driver.Key(gfx.KeyEnd, 0); err != nil {
					b.Fatal(err)
				}
				perfPaint(b, h)
				b.ReportAllocs()
				i := 0
				for ; b.Loop(); i++ {
					var err error
					if i%2 == 0 {
						err = h.driver.Type("x")
					} else {
						err = h.driver.Key(gfx.KeyBackspace, 0)
					}
					if err != nil {
						b.Fatal(err)
					}
				}
				if got, want := d.view.TextSnapshot().Len(), len(text)+i%2; got != want {
					b.Fatalf("the document is %d bytes after typing, want %d", got, want)
				}
				if got := p.debug.breakpoints[d.path]; i%2 == 0 && !slices.Equal(got, before) {
					b.Fatalf("the file's breakpoints are %+v after typing, want %+v as before", got, before)
				}
			})
		}
	}
}
