package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestDebugPreparingCanStopTheRightService(t *testing.T) {
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, twoEngines())
	a := h.app
	var service, other *buildOperation
	a.post(func(a *App) {
		p.debug.loaded = true
		service = a.beginRunOperation(p, "Catalog", "svc", "svc", nil)
		service.debug = &connectionDebug{}
		other = a.beginRunOperation(p, "Other", "other", "other", nil)
		a.openToolWindow(itemDebug)
	})
	h.settle()
	phase := func(key string) {
		t.Helper()
		want := i18n.SharedFormat(a.language(), key, map[string]string{"name": "Catalog"})
		if !h.shows(want) {
			t.Fatalf("Debug window did not show %q", want)
		}
	}
	phase("desktop.launch.preparingDebug")
	a.post(func(*App) { service.session.processRunning = true })
	h.settle()
	phase("desktop.launch.attachDebug")
	h.clickNamed(a.text.Debug.Stop)
	h.settle()
	if !service.cancelled || other.cancelled {
		t.Fatal("Stop did not target just the service awaiting its debugger")
	}
}
