package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestProjectTreePluginPackagesKeepPaths(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/dev/tools/Widget.src")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.click(center(h.treeChevronHit("src").Bounds))
	plain := []string{"/@0", "src/dev/tools@1", "Widget.src@2"}
	awaitTreeRows(t, h, p, plain)
	h.await("indexing loaded", func() bool { return p.indexing.loaded })
	mark := func(role string) {
		t.Helper()
		h.app.post(func(a *App) {
			p.indexing.pluginMarksByKey = nil
			if role != "" {
				p.indexing.pluginMarksByKey = map[string][]core.PluginDirectoryMark{"lang": {{PluginID: "dev.lang", Path: "src", Role: role}}}
			}
			a.refreshDirectoryPresentation(p)
		})
	}
	mark("sources")
	compact := []string{"/@0", "src@1", "dev.tools@2", "Widget.src@3"}
	awaitTreeRows(t, h, p, compact)
	if got := p.tree.rows[2].path; got != "src/dev/tools" {
		t.Fatalf("package path=%q", got)
	}
	if got := markedSourceRoot(p, p.tree.rows[2].path); got == nil || *got != "src" {
		t.Fatalf("source root=%v", got)
	}
	// Build providers can enumerate each package as well as the source
	// root. Those explicit package icons must still share one row.
	h.app.post(func(a *App) {
		p.indexing.pluginMarksByKey["build"] = []core.PluginDirectoryMark{
			{PluginID: "dev.build", Path: "src", Role: "sources"},
			{PluginID: "dev.build", Path: "src/dev", Role: "package"},
			{PluginID: "dev.build", Path: "src/dev/tools", Role: "package"},
		}
		a.refreshDirectoryPresentation(p)
	})
	h.await("explicit package icons", func() bool { return p.indexing.presentation["src/dev/tools"].Role == "package" })
	awaitTreeRows(t, h, p, compact)
	h.app.post(func(a *App) { a.setCompactFolders(false) })
	awaitTreeRows(t, h, p, []string{"/@0", "src@1", "dev@2", "tools@3", "Widget.src@4"})
	h.app.post(func(a *App) { a.setCompactFolders(true) })
	awaitTreeRows(t, h, p, compact)
	mark("resources")
	awaitTreeRows(t, h, p, []string{"/@0", "src@1", "dev/tools@2", "Widget.src@3"})
	mark("tests")
	awaitTreeRows(t, h, p, compact)
	mark("")
	awaitTreeRows(t, h, p, plain)
}
