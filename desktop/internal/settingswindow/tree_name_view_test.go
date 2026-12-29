package settingswindow

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

func TestTreeNameDurationSetting(t *testing.T) {
	for _, tc := range []struct{ stored, want int }{{-1, 0}, {0, 0}, {1, 1}, {1000, 1000}, {1001, 1000}} {
		if got := TreeNameDurationMS(&tc.stored); got != tc.want {
			t.Errorf("stored %d ms: got %d, want %d", tc.stored, got, tc.want)
		}
	}
	var changes []int
	ctrl := NewController(Options{
		SetTreeNameDurationMS: func(ms int) { changes = append(changes, ms) },
	})
	one := 1
	w := newWindow(ctrl, Values{TreeNameDurationMS: &one})
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1100 })
	d.selectTab(i18n.Shared(i18n.English, "desktop.settings.tabs.workbench"))
	d.click(i18n.Shared(i18n.English, "desktop.settings.treeNameFaster"))
	d.pump()
	if !d.text("0") || !slices.Equal(changes, []int{0}) || one != 1 {
		t.Fatalf("instant reveal: changes %v, original value %d", changes, one)
	}
	reopened := openWindow(t, newWindow(ctrl, w.sess.values), func(c *app.Config) { c.Height = 1100 })
	reopened.selectTab(i18n.Shared(i18n.English, "desktop.settings.tabs.workbench"))
	if !reopened.text("0") || !slices.Equal(changes, []int{0}) {
		t.Fatalf("reopening must preserve zero without writing: %v", changes)
	}
	reopened.click("Restore Defaults")
	reopened.pump()
	if !reopened.text("220") || !slices.Equal(changes, []int{0, 220}) {
		t.Fatalf("restore duration: %v", changes)
	}
}

func TestTreeNamePreviewSetting(t *testing.T) {
	var changes []int
	w := newWindow(NewController(Options{
		SetTreeNameDurationMS: func(ms int) { changes = append(changes, ms) },
		SetTreeNameLimit:      func(n int) { changes = append(changes, n) },
	}), Values{})
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1100 })
	d.selectTab(i18n.Shared(i18n.English, "desktop.settings.tabs.workbench"))
	if !d.text("50") || !d.text("220") || len(changes) != 0 {
		t.Fatalf("opening old preferences must show 50 and 220 without writing: %v", changes)
	}
	d.click(i18n.Shared(i18n.English, "desktop.settings.treeNameMore"))
	d.pump()
	if !d.text("51") || !slices.Equal(changes, []int{51}) {
		t.Fatalf("stepper changes: %v", changes)
	}
	d.click("Restore Defaults")
	d.pump()
	if !d.text("50") || !slices.Equal(changes, []int{51, 50}) {
		t.Fatalf("restore changes: %v", changes)
	}
}
