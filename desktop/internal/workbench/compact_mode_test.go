package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestCompactModeReclaimsSpaceAndPersists(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	set := h.app.settingsWindowOptions().SetCompactMode
	regular := h.app.layout.mainRect
	font := h.app.theme.Metrics.FontSizeS
	check := func(width, height, title, stripe, header float32) {
		t.Helper()
		main := h.app.layout.mainRect
		if main.Width != width || main.Height != height || h.app.theme.Metrics.FontSizeS != font {
			t.Fatalf("main = %v, want %vx%v with unchanged font", main, width, height)
		}
		if got := h.button(itemTitleSearch); got.Height != title {
			t.Fatalf("title button = %v, want height %v", got, title)
		}
		for _, id := range []string{itemProject, itemBuild} {
			if got := h.button(id); got.Width != stripe || got.Height != stripe {
				t.Fatalf("%s = %v, want side %v", id, got, stripe)
			}
		}
		if got := h.pageHit(h.shared("desktop.panel.header")).Bounds; got.Height != header {
			t.Fatalf("header = %v, want height %v", got, header)
		}
	}
	check(regular.Width, regular.Height, 28, 30, 41)
	for _, compact := range []bool{true, false} {
		set(compact)
		h.await("compact mode applied", func() bool { return h.app.settings.CompactMode == compact })
		if idle := h.app.settingsPublication.settingsSaveIdle(); idle != nil {
			awaitSettingsSave(t, idle, "compact mode saved")
		}
		if compact {
			check(regular.Width+20, regular.Height+10, 24, 26, 28)
		} else {
			check(regular.Width, regular.Height, 28, 30, 41)
		}
		var saved settings
		if found, err := h.store.Load(settingsFile, &saved); err != nil || !found || saved.CompactMode != compact {
			t.Fatalf("saved compact = %v, want %v (found=%v, err=%v)", saved.CompactMode, compact, found, err)
		}
		reloaded := New(Options{Kernel: &testKernel{Client: core.NewClient()}, Store: h.store})
		if reloaded.settings.CompactMode != compact {
			t.Fatalf("compact after reload = %v, want %v", reloaded.settings.CompactMode, compact)
		}
	}
}

func TestCompactModeFollowsWindowTabs(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.setCompactMode(true)
	h.app.openProject(beta)
	h.settleTabs()
	tabs := h.app.sessions.everyOne()
	if len(tabs) != 2 || !tabs[1].settings.CompactMode {
		t.Fatal("second project did not inherit compact mode")
	}
	tabs[1].setCompactMode(false)
	if tabs[0].settings.CompactMode {
		t.Fatal("inactive project did not restore regular density")
	}
}
