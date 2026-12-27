package settingswindow

import (
	"math"
	"testing"
)

func TestSidebarTitleIndentation(t *testing.T) {
	w := newWindow(NewController(Options{}), Values{Language: "en"})
	d := openWindow(t, w)
	snapshot := d.driver.Snapshot()

	titleX := func(page pageID) float32 {
		t.Helper()
		title := titleOf(english(), page)
		for _, text := range snapshot.Texts {
			if text.Value == title && text.Bounds.X < sidebarWidth {
				return text.Bounds.X
			}
		}
		t.Fatalf("the sidebar does not show %q", title)
		return 0
	}
	group := titleX(pageAppearance)
	if x := titleX(pageGeneral); math.Abs(float64(x-group-levelIndent)) > 0.5 {
		t.Fatalf("child label at %v, parent at %v", x, group)
	}
	for _, page := range []pageID{pageEditor, pageKeymap, pagePlugins, pageTools, pageAbout} {
		if x := titleX(page); math.Abs(float64(x-group)) > 0.5 {
			t.Fatalf("%q starts at %v, the group's title at %v", titleOf(english(), page), x, group)
		}
	}
}
