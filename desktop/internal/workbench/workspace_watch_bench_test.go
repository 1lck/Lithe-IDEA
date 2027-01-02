package workbench

import (
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
)

// BenchmarkWorkbenchWatch is what the window thread spends on one read of the workspace watch:
// while a build writes its output, and after a checkout changed thousands of sources.
func BenchmarkWorkbenchWatch(b *testing.B) {
	for _, bench := range []struct {
		name  string
		names []string
	}{
		{"build20000files", numbered("crates/app/target/debug/deps/unit-%d.o", 20000)},
		{"checkout4000files", numbered("crates/app/src/module/file_%d.rs", 4000)},
	} {
		b.Run(bench.name, func(b *testing.B) {
			hideDirectories(b, "target", "node_modules", "build", "dist")
			h := newHarness(b, &testKernel{Client: core.NewClient()})
			h.open(b.TempDir())
			p := h.app.project
			h.app.wait()
			h.app.closeTree(p)
			slot := &documentWatch{}
			replaceSearchWatchForTest(p, slot)
			watch := newWorkspaceWatch(func() {})
			watch.native = &scriptedWatch{}
			slot.finish(watch, nil)
			p.tree.recursiveWatch = true
			p.build.watchAttached = true
			p.build.loaded = true
			p.build.markerNames = map[string]struct{}{"Cargo.toml": {}, "pom.xml": {}}
			for i := range 13 {
				p.build.instances = append(p.build.instances, buildInstance{ID: fmt.Sprint(i), Root: fmt.Sprintf("crates/build-%d", i)})
			}
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				watch.add(app.DirectoryChanges{Names: bench.names})
				p.search.pending, p.search.fullResync = nil, false
				b.StartTimer()
				h.app.drainProjectSearchWatch(p, slot)
				b.StopTimer()
				h.app.wait()
				if err := h.driver.Pump(); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}
