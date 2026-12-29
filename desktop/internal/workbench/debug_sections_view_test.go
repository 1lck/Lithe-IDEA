package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// The exception filters are what the debug adapter reports, and nothing makes it report each
// filter once. A filter the adapter repeats gets a second checkbox instead of stopping the window.
func TestDebugBreakpointsDialogListsAFilterTheAdapterRepeats(t *testing.T) {
	h := debugHarness(t)
	p := openDebugPanel(t, h, t.TempDir())
	repeated := core.DebugExceptionFilter{Filter: "fixture-raised", Label: "Fixture raised exceptions"}
	p.debug.capabilities = &core.DebugCapabilities{ExceptionBreakpointFilters: []core.DebugExceptionFilter{
		repeated,
		{Filter: "fixture-uncaught", Label: "Fixture uncaught exceptions"},
		repeated,
	}}
	p.panels.breakpointsOpen = true
	h.app.invalidator.Invalidate()
	h.settle()

	boxes := 0
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == repeated.Label && !hit.IsLabel {
			boxes++
		}
	}
	if boxes != 2 {
		t.Fatalf("checkboxes of the repeated filter = %d, want one for each time the adapter listed it", boxes)
	}
}
