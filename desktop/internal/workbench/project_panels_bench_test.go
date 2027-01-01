package workbench

import (
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/draftstore"
)

// BenchmarkProjectPanels exercises the actual window after the model or
// recovery headers have arrived. The regular tree baseline covers files.
func BenchmarkProjectPanels(b *testing.B) {
	measure := func(b *testing.B, h *harness, first string, size int) {
		b.Helper()
		h.await("visible first row "+first, func() bool { _, ok := h.findPageHit(first); return ok })
		at := center(h.pageHit(first).Bounds)
		b.Run(fmt.Sprintf("Paint/%drows", size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				perfPaint(b, h)
			}
		})
		b.Run(fmt.Sprintf("Scroll/%drows", size), func(b *testing.B) { benchWheel(b, h, at) })
	}
	b.Run("Build", func(b *testing.B) {
		instance := nestedEngine("alpha")
		instance.System.Icon = core.ContributedIcon{Path: "icons/tool.svg"}
		task := instance.Model.Tasks[0]
		instance.Model.Tasks = make([]core.BuildTask, 1000)
		for i := range instance.Model.Tasks {
			task.ID = fmt.Sprintf("core:task%04d", i)
			task.Name = fmt.Sprintf("goal%04d", i)
			instance.Model.Tasks[i] = task
		}
		h, p := openBuildTree(b, &testKernel{Client: core.NewClient()}, []buildInstance{instance})
		a := h.app
		a.reconcileBuildTools(p)
		window := a.chrome.catalog[len(catalog)]
		a.post(func(a *App) {
			a.activate(a.chrome.index[window.id])
			p.foldBuildTools(window.build, true)
		})
		h.settle()
		h.await("expanded build tasks", func() bool { return len(window.build.rows) >= 1000 })
		measure(b, h, "goal0000", len(instance.Model.Tasks))
	})
	b.Run("Services", func(b *testing.B) {
		// Same viewport, different totals: repainting must not regroup offscreen services.
		for _, size := range []int{1000, 10000} {
			h := perfHarness(b)
			h.open(b.TempDir())
			p := h.app.project
			configs := make([]core.RunConfiguration, size)
			for i := range configs {
				id := fmt.Sprintf("service%04d", i)
				configs[i] = core.RunConfiguration{ID: id, Name: id, Execution: "service", Provider: "process.program"}
			}
			h.app.post(func(a *App) {
				a.finishRunConfigurations(p, p.runConfigs.generation, core.RunConfigResolution{Configurations: configs}, nil)
				// Oversized groups start collapsed. Measure the expanded service rows
				// at both sizes, with the initial expansion outside the timed loop.
				browser := &p.panels.services.browser
				browser.opened = map[string]bool{p.runConfigs.treeGroup(&configs[0]): true}
				browser.rowsDirty = true
				a.openToolWindow("services")
			})
			h.settle()
			measure(b, h, configs[0].Name, size)
		}
	})
	b.Run("Scratches", func(b *testing.B) {
		h := perfHarness(b)
		h.open(b.TempDir())
		h.chromeAction(core.SetChromeOpen(itemProject, true))
		v := &h.app.project.tree.views
		h.await("scratch root after initial directory listing", func() bool { return v.scratch != nil })
		entries := make([]draftstore.Entry, 1000)
		for i := range entries {
			entries[i] = draftstore.Entry{Path: fmt.Sprintf("scratch:%032x", i), Name: fmt.Sprintf("Note %04d", i), Scratch: true}
		}
		v.scratch.expanded, v.scratch.files, v.dirty = true, &scratchListing{entries: entries}, true
		h.redraw()
		measure(b, h, entries[0].Name, len(entries))
	})
}
