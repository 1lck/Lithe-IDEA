package aiwindow

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The tests of the window's shell, the sidebar and its divider, drive the page the way a person
// does through the headless driver and read what the frame declares, finding controls by the
// names the page gives them, never by a pixel offset.

// shellHit is the hit of the current frame with the label; ok is false when there is none.
func shellHit(driver *app.Driver, label string) (gfx.Hit, bool) {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

// mustHit is shellHit for a control the frame has to have.
func mustHit(t *testing.T, driver *app.Driver, label string) gfx.Hit {
	t.Helper()
	hit, ok := shellHit(driver, label)
	if !ok {
		t.Fatalf("no control named %q in the frame", label)
	}
	return hit
}

func dividerLabel() string { return i18n.Shared(i18n.English, "desktop.aiWindow.sidebarResize") }

func hideLabel() string {
	return i18n.SharedFormat(i18n.English, "desktop.aiWindow.sidebarHide", map[string]string{"shortcut": shortcuts.Keycaps(sidebarChord())})
}

func showLabel() string {
	return i18n.SharedFormat(i18n.English, "desktop.aiWindow.sidebarShow", map[string]string{"shortcut": shortcuts.Keycaps(sidebarChord())})
}

// dragDivider presses the divider, moves the pointer dx across, and lets go, painting between
// the moves as a window does.
func dragDivider(t *testing.T, driver *app.Driver, dx float32) {
	t.Helper()
	hit := mustHit(t, driver, dividerLabel())
	x, y := hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	for _, step := range []float32{dx / 2, dx} {
		if err := driver.Move(x+step, y); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
	}
	if err := driver.Release(x+dx, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
}

// sidebarEdge is where the sidebar ends and its divider begins in the current frame.
func sidebarEdge(t *testing.T, driver *app.Driver) float32 {
	t.Helper()
	hit := mustHit(t, driver, dividerLabel())
	return hit.Bounds.X + hit.Bounds.Width/2
}

// A window opens its sidebar 212 wide and the divider beside it moves it between 168 and 320:
// the page gives up the room, each page's row follows the sidebar's width, and a drag past a
// limit stops at it.
func TestSidebarDividerResizesWithinItsLimits(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	if w.side.split.Pos != sidebarWidth || sidebarWidth != 212 {
		t.Fatalf("the sidebar opens %v wide, want 212", w.side.split.Pos)
	}
	if edge := sidebarEdge(t, driver); math.Abs(float64(edge-sidebarWidth)) > 1 {
		t.Fatalf("the divider is at %v, want the sidebar's edge at %v", edge, float32(sidebarWidth))
	}
	row := mustHit(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.agents"))
	if row.Bounds.Height != navRowHeight || navRowHeight != 30 {
		t.Fatalf("a page's row is %v high, want 30", row.Bounds.Height)
	}
	if row.Bounds.Width != sidebarWidth-20 {
		t.Fatalf("a page's row is %v wide, want the sidebar less its 10 point sides, %v", row.Bounds.Width, float32(sidebarWidth-20))
	}

	dragDivider(t, driver, 60)
	if got := w.side.split.Pos; math.Abs(float64(got-(sidebarWidth+60))) > 1 {
		t.Fatalf("the sidebar is %v wide after dragging 60 to the right, want %v", got, float32(sidebarWidth+60))
	}
	widened := w.side.split.Pos
	row = mustHit(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.agents"))
	if row.Bounds.Width != widened-20 {
		t.Fatalf("a page's row is %v wide after the drag, want %v", row.Bounds.Width, widened-20)
	}
	refresh := mustHit(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.refresh"))
	if refresh.Bounds.X < widened {
		t.Fatalf("the header's button starts at %v, under the widened sidebar (%v)", refresh.Bounds.X, widened)
	}

	dragDivider(t, driver, 1000)
	if got := w.side.split.Pos; got != sidebarMaxWidth {
		t.Fatalf("the sidebar is %v wide after dragging far to the right, want %v", got, float32(sidebarMaxWidth))
	}
	dragDivider(t, driver, -1000)
	if got := w.side.split.Pos; got != sidebarMinWidth {
		t.Fatalf("the sidebar is %v wide after dragging far to the left, want %v", got, float32(sidebarMinWidth))
	}
	if sidebarMinWidth != 168 || sidebarMaxWidth != 320 {
		t.Fatalf("the limits are %v and %v, want 168 and 320", float32(sidebarMinWidth), float32(sidebarMaxWidth))
	}
}

// The divider is a strip wider than its hairline, so it is easy to grab, centered on the
// sidebar's edge.
func TestSidebarDividerIsAHairlineWithAWideStrip(t *testing.T) {
	_, driver, _ := paintedWindow(t, PageSessions)
	hit := mustHit(t, driver, dividerLabel())
	if hit.Bounds.Width != 8 {
		t.Fatalf("the divider's strip is %v wide, want 8", hit.Bounds.Width)
	}
	if hit.Role != gfx.RoleSlider {
		t.Fatalf("the divider has role %v, want a slider", hit.Role)
	}
}

// The button in the sidebar's bar folds it away and the one in the header brings it back, at the
// width it had; the shortcut does the same.
func TestSidebarFoldsAwayAndComesBackWhereItWas(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	dragDivider(t, driver, 40)
	kept := w.side.split.Pos
	barButton := mustHit(t, driver, hideLabel())

	if err := driver.Click(barButton.Bounds.X+barButton.Bounds.Width/2, barButton.Bounds.Y+barButton.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if !w.side.hidden {
		t.Fatal("the button did not fold the sidebar away")
	}
	if _, ok := shellHit(driver, dividerLabel()); ok {
		t.Fatal("the divider is still there with the sidebar folded away")
	}
	if _, ok := shellHit(driver, i18n.Shared(i18n.English, "desktop.aiWindow.agents")); ok {
		t.Fatal("a page's row of the sidebar is still there")
	}
	// The button is in the same place in both: the window's leading end.
	headerButton := mustHit(t, driver, showLabel())
	if headerButton.Bounds.X != barButton.Bounds.X || headerButton.Bounds.Y != barButton.Bounds.Y {
		t.Fatalf("the button moved from %v to %v when the sidebar folded away", barButton.Bounds, headerButton.Bounds)
	}
	if err := driver.Click(headerButton.Bounds.X+headerButton.Bounds.Width/2, headerButton.Bounds.Y+headerButton.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if w.side.hidden || w.side.split.Pos != kept {
		t.Fatalf("the sidebar came back %v wide (hidden %v), want the %v it had", w.side.split.Pos, w.side.hidden, kept)
	}
	if edge := sidebarEdge(t, driver); math.Abs(float64(edge-kept)) > 1 {
		t.Fatalf("the sidebar's edge is at %v, want %v", edge, kept)
	}

	chord := sidebarChord()
	if err := driver.Chord(chord.Modifiers, chord.Name()); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if !w.side.hidden {
		t.Fatal("the shortcut did not fold the sidebar away")
	}
	if err := driver.Chord(chord.Modifiers, chord.Name()); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if w.side.hidden || w.side.split.Pos != kept {
		t.Fatalf("the shortcut brought the sidebar back %v wide (hidden %v), want %v", w.side.split.Pos, w.side.hidden, kept)
	}
}

// With the sidebar folded away the page takes the whole window: its first control moves left by
// the sidebar's width and the header's last button stays at the window's trailing edge.
func TestFoldedSidebarGivesThePageTheWindow(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	refresh := i18n.Shared(i18n.English, "desktop.aiWindow.refresh")
	// The first folder of the synthetic sessions starts at the page's leading edge.
	folder := "atlas"
	refreshBefore := mustHit(t, driver, refresh)
	folderBefore := mustHit(t, driver, folder)
	width := w.side.split.Pos
	w.toggleSidebar()
	paint(t, driver)
	paint(t, driver)
	refreshAfter := mustHit(t, driver, refresh)
	folderAfter := mustHit(t, driver, folder)
	if refreshAfter.Bounds.X != refreshBefore.Bounds.X {
		t.Fatalf("the header's last button moved from %v to %v: it sits at the window's trailing edge either way", refreshBefore.Bounds.X, refreshAfter.Bounds.X)
	}
	if moved := folderBefore.Bounds.X - folderAfter.Bounds.X; math.Abs(float64(moved-width)) > 1 {
		t.Fatalf("the first folder moved %v to the left when the sidebar folded away, want the sidebar's %v", moved, width)
	}
}

// The host draws the window buttons above a plugin view. Viva draws its own buttons
// on Windows and Linux at a layer that cannot travel in a remote frame.
func TestWindowControlsBelongToTheTitleBarOwner(t *testing.T) {
	own, _ := openScenario(t, i18n.English, false, PageSessions)
	if config := own.config(); config.WindowMode != app.WindowCustomTitlebar || config.TitlebarHeight != barHeight || config.WindowControls == nil {
		t.Fatal("the standalone window lost its title bar or buttons")
	}

	guest, _ := openScenario(t, i18n.English, false, PageSessions)
	const top = 28
	guest.ctrl.opts.Region = func() gfx.Rect { return gfx.Rect{Y: top, Width: windowWidth, Height: windowHeight - top} }
	config := guest.config()
	if config.WindowMode != app.WindowTitled || config.TitlebarHeight != 0 || config.WindowControls != nil {
		t.Fatal("the hosted view still draws its own title bar or buttons")
	}
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, guest.model)
	paint(t, driver)
	if hit := mustHit(t, driver, hideLabel()); hit.Bounds.Y < top {
		t.Fatalf("sidebar button at %v overlaps the host title bar", hit.Bounds)
	}
}

// In a window whose title bar another process draws, the pages stay in the part below it, with no
// room for the window buttons and without the name that bar already shows.
func TestPagesStayInTheRegionTheyAreGiven(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	// Wide enough for the name beside the window buttons.
	w.side.split.Pos = 300
	paint(t, driver)
	paint(t, driver)
	name := i18n.Shared(i18n.English, "desktop.aiWindow.title")
	button := mustHit(t, driver, hideLabel())
	if !paints(driver, name) {
		t.Fatal("a window of its own does not show its name")
	}
	const top = 28
	bounds := gfx.Rect{Y: top, Width: windowWidth, Height: windowHeight - top}
	w.ctrl.opts.Region = func() gfx.Rect { return bounds }
	paint(t, driver)
	paint(t, driver)
	if paints(driver, name) {
		t.Fatal("the pages repeat the name of the title bar")
	}
	if moved := mustHit(t, driver, hideLabel()).Bounds; moved.Y != button.Bounds.Y+top || moved.X > button.Bounds.X {
		t.Fatalf("the sidebar's button is at %v, want %v lower than %v and no further in", moved, top, button.Bounds)
	}
	for _, label := range driver.Snapshot().Labels {
		if label.Bounds.Y < top {
			t.Fatalf("%q is at %v, above the region", label.Value, label.Bounds)
		}
	}
}

// A window opened over a layout that held the sidebar's width opens it that wide, and one folded
// away opens folded; a window nobody saved a width for opens the default one.
func TestSidebarWidthAndFoldReopenAsTheyWereLeft(t *testing.T) {
	dir := t.TempDir()
	first := openRemembering(t, dir, PageLast)
	first.side.split.Pos = 250
	first.side.hidden = true
	first.closed()
	first.model.running.Wait()

	second := openRemembering(t, dir, PageLast)
	if second.side.split.Pos != 250 || !second.side.hidden {
		t.Fatalf("the next window has its sidebar %v wide, folded %v; want 250 and folded", second.side.split.Pos, second.side.hidden)
	}
	// A window closed with the sidebar folded away keeps the width it comes back to.
	second.closed()
	second.model.running.Wait()
	third := openRemembering(t, dir, PageLast)
	got, hidden := third.side.split.Pos, third.side.hidden
	third.model.close()
	third.model.running.Wait()
	if got != 250 || !hidden {
		t.Fatalf("the window after that has its sidebar %v wide, folded %v; want 250 and folded", got, hidden)
	}
}

// A width that was never saved, one that cannot be, and one beyond the limits of a drag open the
// sidebar at the default width, at the nearest limit, and at the nearest limit.
func TestSidebarWidthFromTheFileIsKeptInsideTheLimits(t *testing.T) {
	for _, test := range []struct {
		name  string
		saved float32
		want  float32
	}{
		{"never saved", 0, sidebarWidth},
		{"too narrow", 10, sidebarMinWidth},
		{"negative", -300, sidebarMinWidth},
		{"too wide", 5000, sidebarMaxWidth},
		{"huge", 1e30, sidebarMaxWidth},
		{"inside", 240, 240},
		{"at the narrowest", sidebarMinWidth, sidebarMinWidth},
		{"at the widest", sidebarMaxWidth, sidebarMaxWidth},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			seed := openRemembering(t, dir, PageLast)
			if err := seed.model.opts.Store.Save(layoutFile, windowLayout{SidebarWidth: test.saved}); err != nil {
				t.Fatal(err)
			}
			seed.model.close()
			seed.model.running.Wait()

			w := openRemembering(t, dir, PageLast)
			t.Cleanup(func() {
				w.model.close()
				w.model.running.Wait()
			})
			driver, err := app.NewDriver(w.config(), nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(driver.Close)
			settle(t, w.model)
			paint(t, driver)
			if got := w.side.split.Pos; got != test.want {
				t.Fatalf("a saved width of %v opens the sidebar %v wide, want %v", test.saved, got, test.want)
			}
		})
	}
	if got := sidebarWidthKept(float32(math.NaN())); got != 0 {
		t.Fatalf("a width that is not a number is kept as %v, want the default (0)", got)
	}
	if got := sidebarWidthKept(float32(math.Inf(1))); got != 0 {
		t.Fatalf("an infinite width is kept as %v, want the default (0)", got)
	}
}

// A window whose sidebar was never moved saves no width, so the default of the release that opens
// it next is what it gets; a width the user chose is saved.
func TestSidebarDefaultWidthIsNotSaved(t *testing.T) {
	dir := t.TempDir()
	first := openRemembering(t, dir, PageLast)
	first.side.split.Pos = sidebarWidth
	first.closed()
	first.model.running.Wait()
	var saved windowLayout
	if found, err := first.model.opts.Store.Load(layoutFile, &saved); err != nil || !found {
		t.Fatalf("the layout was not saved (found %v, error %v)", found, err)
	}
	if saved.SidebarWidth != 0 {
		t.Fatalf("a sidebar at the default width saved %v, want nothing", saved.SidebarWidth)
	}

	second := openRemembering(t, dir, PageLast)
	second.side.split.Pos = 260
	second.closed()
	second.model.running.Wait()
	if found, err := second.model.opts.Store.Load(layoutFile, &saved); err != nil || !found || saved.SidebarWidth != 260 {
		t.Fatalf("a sidebar dragged to 260 saved %v (found %v, error %v), want 260", saved.SidebarWidth, found, err)
	}
}

// The primary key and S is the Library's own save and takes nothing from the sidebar, whose
// shortcut is another chord.
func TestSidebarShortcutLeavesTheSaveChordAlone(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageSessions)
	// A chord no shortcut takes is reported as one that reached no terminal.
	if err := driver.Chord(ui.Primary, "s"); !errors.Is(err, app.ErrNoTerminal) {
		t.Fatalf("the primary key and S was taken by a shortcut of the sessions page (error %v)", err)
	}
	paint(t, driver)
	paint(t, driver)
	if w.side.hidden {
		t.Fatal("the primary key and S folded the sidebar away")
	}
}

// shellStates are the states of the sidebar the window is painted in: as it opens, at the narrowest
// and the widest a drag allows, and folded away. A zero width is the default one.
var shellStates = []struct {
	id     string
	width  float32
	hidden bool
}{
	{"shell-default", 0, false},
	{"shell-narrow", sidebarMinWidth, false},
	{"shell-wide", sidebarMaxWidth, false},
	{"shell-folded", 0, true},
}

// Every state of the sidebar paints in both appearances, on the page that gives the sidebar the
// most to show (the Library, with its categories and their counts). Run with -tags dev, Viva's
// attribute checks stop the paint at an attribute an element does not support.
func TestShellPaintsInEveryState(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, state := range shellStates {
			t.Run(fmt.Sprintf("%s-dark-%v", state.id, dark), func(t *testing.T) {
				w, log := openScenario(t, i18n.English, dark, PageLibrary)
				w.side.split.Pos, w.side.hidden = state.width, state.hidden
				driver, err := app.NewDriver(w.config(), nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(driver.Close)
				settle(t, w.model)
				w.model.showLibraryTab(librarySkills)
				settle(t, w.model)
				paint(t, driver)
				paint(t, driver)
				if len(log.failures) != 0 {
					t.Fatalf("calls failed: %v", log.failures)
				}
				_, divider := shellHit(driver, dividerLabel())
				if divider == state.hidden {
					t.Fatalf("the divider is shown: %v, with the sidebar folded away: %v", divider, state.hidden)
				}
			})
		}
	}
}
