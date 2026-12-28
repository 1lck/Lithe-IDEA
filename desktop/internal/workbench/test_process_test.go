package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestRunnerOutputStaysInItsTestSession(t *testing.T) {
	h, p := titleRunHarness(t, &testKernel{Client: core.NewClient()}, pluginservice.BuildRunDeclaration{ID: "app", Name: "Run", Tags: []string{"app"}})
	a := h.app
	p.tests.runID, p.tests.running = "session", true
	p.tests.output = newOutputBuffer(100, 8192)
	a.openToolWindow(itemTests)
	a.applyRunEvent(pluginservice.RunEvent{Type: pluginservice.RunStarted, PluginID: "org.example.test", Workspace: p.root, Label: "Example", RunID: "one", TestRunID: "session"})
	if a.chrome.isOpen(a.chrome.index[itemRun]) || !a.chrome.isOpen(a.chrome.index[itemTests]) {
		t.Fatal("the process stole focus from Tests")
	}
	chunk := func(s string) outputChunk { return outputChunk{lines: []styledLine{{text: s}}} }
	a.applyRunOutput("one", chunk("first"))
	p.tests.runID = "new"
	a.applyRunOutput("one", chunk("stale"))
	if got := p.tests.output.all(); got != "first\n" {
		t.Fatalf("test output %q", got)
	}
	if got := p.runEntry("one").output.all(); got != "first\nstale\n" {
		t.Fatalf("process console %q", got)
	}
	a.applyRunEvent(pluginservice.RunEvent{Type: pluginservice.RunExited, RunID: "one"})
	p.tests.running = false
}
