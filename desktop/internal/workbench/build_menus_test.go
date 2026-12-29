package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// The Build tool window's context menus run a target through the build system's run that
// applies to it, open a project's build file and run a task, as the earlier client's build
// tool window did.
func TestBuildRowMenusRunTargetsAndOpenTheBuildFile(t *testing.T) {
	root := t.TempDir()
	buildFile := filepath.Join(root, "app", "server", "engine.build")
	if err := os.MkdirAll(filepath.Dir(buildFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(buildFile, []byte("engine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gate := &captureBuildPlan{Kernel: &testKernel{Client: core.NewClient()}, requests: make(chan core.BuildPlanRequest, 1)}
	h := newHarness(t, gate)
	h.open(root)
	p := h.app.project
	// The build root is a directory of the workspace and the project's path is relative to it,
	// so the build file is found under both.
	instance := runConfigInstance("app")
	instance.System.Markers = []string{"engine.build"}
	instance.Manifest = buildTestManifest(&instance)
	h.app.post(func(a *App) {
		setDetected(p, []buildInstance{instance})
		// Every node opens, so the target shows in its project's Targets folder.
		p.setAllBuildGroups(true)
		a.reduceChrome(core.ToggleChrome(itemBuild))
	})
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	laidOutBuildRows(t, h, p)
	h.settle()
	h.settle()

	// A target runs through each run that applies to it.
	h.rightClickAt(h.labelBounds("Main"))
	h.click(center(h.popupHit(h.app.text.Build.RunTarget("Run"))))
	awaitStateWithin(t, h, 10*time.Second, "the provider run request", func() bool { return len(gate.requests) == 1 })
	if request := <-gate.requests; request.Run != "application" || request.Target == nil || request.Target.Name != "Main" {
		t.Fatalf("run request = %+v", request)
	}
	if p.build.targetID != "main" {
		t.Fatalf("the menu ran target %q without choosing it", p.build.targetID)
	}
	// What it prints shows in the Run window's tab for this execution, beside the Build window.
	if run := p.activeRun(); !h.app.chrome.isOpen(h.app.chrome.index[itemRun]) || !h.app.chrome.isOpen(h.app.chrome.index[itemBuild]) || run == nil || run.pluginID != "" {
		t.Fatalf("after a run the Run window is open %v, the Build window %v, and the Run window shows %q",
			h.app.chrome.isOpen(h.app.chrome.index[itemRun]), h.app.chrome.isOpen(h.app.chrome.index[itemBuild]), p.build.view)
	}
	awaitStateWithin(t, h, 10*time.Second, "the refused run to end", func() bool { return p.build.operation == nil })

	// A project opens the build file its build system detects in its directory; the only
	// project's menu is the menu of the group that stands for it.
	h.settle()
	h.rightClickAt(h.labelBounds("server"))
	h.click(center(h.popupHit(i18n.SharedFormat(h.app.language(), "native.open", map[string]string{"arg1": "engine.build"}))))
	awaitStateWithin(t, h, 10*time.Second, "the build file", func() bool { return p.docs.byPath(buildFile) != nil })
}
