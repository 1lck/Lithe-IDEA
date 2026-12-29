package workbench

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestLaunchShortcutUsesSelectedRunConfiguration(t *testing.T) {
	for _, id := range []string{"run.selected", "debug.start"} {
		t.Run(id, func(t *testing.T) {
			requests := make(chan core.BuildPlanRequest, 1)
			var kernel Kernel = &testKernel{Client: core.NewClient()}
			if id == "debug.start" {
				kernel = &captureBuildDebug{Kernel: kernel, requests: requests}
			} else {
				kernel = &captureBuildPlan{Kernel: kernel, requests: requests}
			}
			h, _ := titleRunHarness(t, kernel, pluginservice.BuildRunDeclaration{ID: "application", Name: "Run", Tags: []string{"app"}, DebugAdapter: "native"})
			h.app.post(func(a *App) { a.runShortcut(id, nil, nil) })
			request := awaitValueWithin(t, h, 10*time.Second, requests, "the launch request")
			if request.Run != "application" || request.Target == nil || request.Target.Name != "Main" {
				t.Fatalf("shortcut chose %+v", request)
			}
		})
	}
}

func TestLaunchStopSelectsOneRunningSession(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	var first, second *buildOperation
	h.app.post(func(a *App) {
		first = a.beginRunOperation(p, "First", "", "first", nil)
		second = a.beginRunOperation(p, "Second", "", "second", nil)
	})
	h.settle()
	h.clickNamed(i18n.Shared(h.app.language(), "desktop.launch.stopMenu"))
	stopFirst := h.app.titleStopLabel(titleStopTarget{run: first.session})
	h.await("run picker", func() bool { _, ok := h.findPageHit(stopFirst); return ok })
	h.clickNamed(stopFirst)
	h.await("only first run stopped", func() bool { return first.cancelled })
	if second.cancelled {
		t.Fatal("second run also stopped")
	}
	// Stale target with the same public ID must not stop the new session.
	old := &runEntry{id: second.session.id, running: true, operation: second}
	h.app.stopTitleTarget(p, titleStopTarget{run: old})
	if second.cancelled {
		t.Fatal("stop targeted a replacement run")
	}
}

func TestLaunchStopSingleRunAndRerun(t *testing.T) {
	h, p := titleRunHarness(t, &testKernel{Client: core.NewClient()}, pluginservice.BuildRunDeclaration{ID: "application", Name: "Run", Tags: []string{"app"}})
	c := p.titleConfiguration()
	initial := h.app.titleLaunchHint(itemTitleRun, "")
	debug := h.app.titleLaunchHint(itemTitleDebug, "")
	var op *buildOperation
	h.app.post(func(a *App) { op = a.beginRunOperation(p, c.Name, c.ID, configurationRunKey(c.ID), nil) })
	h.settle()
	if !h.app.titleReruns() {
		t.Fatal("running singleton does not show rerun")
	}
	if h.app.titleLaunchHint(itemTitleRun, "") == initial || h.app.titleLaunchHint(itemTitleDebug, "") != debug {
		t.Fatal("rerun should change only the Run tooltip")
	}
	h.clickNamed(h.app.titleStopLabel(titleStopTarget{run: op.session}))
	h.await("stop", func() bool { return op.cancelled })
}
