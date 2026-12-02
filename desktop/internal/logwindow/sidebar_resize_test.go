package logwindow

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// sideDivider is the divider between the channel list and the table: the slider the
// window declares where the list ends.
func sideDivider(t *testing.T, w *window, driver *app.Driver) gfx.Hit {
	t.Helper()
	hits := hitsWhere(driver, func(h gfx.Hit) bool {
		return h.Role == gfx.RoleSlider && h.Bounds.Height > h.Bounds.Width &&
			h.Bounds.X >= w.sideSplit.Pos-1 && h.Bounds.X <= w.sideSplit.Pos+1
	})
	if len(hits) != 1 {
		t.Fatalf("found %d dividers beside the channel list, want 1", len(hits))
	}
	return hits[0]
}

// The divider beside the channel list is dragged like the one above the details: a drag
// widens the list and the table gives up the room, and the list never gets narrower than
// sidebarMin.
func TestSidebarDividerDragResizesTheChannelList(t *testing.T) {
	_, w, driver := bigFixture(t, 40)
	drag := func(dx float32) {
		t.Helper()
		x, y := centerOf(sideDivider(t, w, driver))
		if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if err := driver.Move(x+dx/2, y); err != nil {
			t.Fatal(err)
		}
		if err := driver.Move(x+dx, y); err != nil {
			t.Fatal(err)
		}
		if err := driver.Release(x+dx, y, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		settleWindow(t, driver)
	}

	drag(100)
	if got := w.sideSplit.Pos; got < sidebarWidth+90 || got > sidebarWidth+110 {
		t.Fatalf("the channel list is %v wide after dragging 100 to the right, want about %v", got, sidebarWidth+100)
	}
	for _, row := range sidebarRowHits(driver) {
		if right := row.Bounds.X + row.Bounds.Width; right > w.sideSplit.Pos+1 {
			t.Fatalf("a channel row ends at %v, past the list's new width %v", right, w.sideSplit.Pos)
		}
	}
	for _, row := range tableRowHits(driver) {
		if row.Bounds.X < w.sideSplit.Pos {
			t.Fatalf("a table row starts at %v, under the widened list (%v)", row.Bounds.X, w.sideSplit.Pos)
		}
	}

	drag(-1000)
	if got := w.sideSplit.Pos; got != sidebarMin {
		t.Fatalf("the channel list is %v wide after dragging far to the left, want sidebarMin %v", got, sidebarMin)
	}
}
