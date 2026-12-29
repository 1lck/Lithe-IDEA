//go:build cgo

package nativeplugin

import (
	pictures "image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
)

// controlPages are the same page of testdata/process_controls.c in the desktop's process and
// in one of its own.
type controlPages struct {
	t         testing.TB
	here, own *viewPage
}

func openControls(t testing.TB, name string) *controlPages {
	t.Helper()
	o := compileNative(t, t.TempDir(), "process_controls")
	picture := filepath.Join(t.TempDir(), "picture.png")
	file, err := os.Create(picture)
	checkTerminal(t, err)
	img := pictures.NewRGBA(pictures.Rect(0, 0, 8, 8))
	for i := range 64 {
		img.Set(i%8, i/8, color.RGBA{uint8(i * 4), uint8(255 - i*4), 128, 255})
	}
	checkTerminal(t, png.Encode(file, img))
	checkTerminal(t, file.Close())
	o.Surface, o.Locale = "toolWindow:"+name, picture
	p := &controlPages{t: t, here: openViewPage(t, o)}
	o.Execution = isolated(t)
	p.own = openViewPage(t, o)
	p.same("opening")
	return p
}

func (p *controlPages) both(do func(*viewPage) error) {
	p.t.Helper()
	checkTerminal(p.t, do(p.here))
	checkTerminal(p.t, do(p.own))
}

// same waits until both show the same.
func (p *controlPages) same(after string) {
	p.t.Helper()
	var texts [2][]string
	var drawn [2]app.Snapshot
	var images [2]*pictures.RGBA
	// test-stability: allow(go-real-sleep) reason: polls a real process and has a deadline.
	for limit := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		for i, page := range []*viewPage{p.here, p.own} {
			page.pass()
			if page.err != nil {
				p.t.Fatalf("%T after %s: %v, viva: %v", page.OpenedView, after, page.err, capi.LastError())
			}
			texts[i], drawn[i] = page.h.Texts(), page.h.Snapshot()
			for j := range drawn[i].Labels {
				l := &drawn[i].Labels[j]
				l.Identity, l.BitmapID, l.BitmapVersion, l.BitmapUpload = gfx.TextIdentity{}, 0, 0, false
			}
		}
		late := time.Now().After(limit)
		if !slices.Equal(texts[0], texts[1]) {
			if !late {
				continue
			}
			p.t.Fatalf("after %s\nin the desktop:  %q\nin its process: %q", after, texts[0], texts[1])
		}
		same := reflect.DeepEqual(drawn[0].Primitives, drawn[1].Primitives) && reflect.DeepEqual(drawn[0].Labels, drawn[1].Labels)
		if !same && !late {
			continue
		}
		for i, page := range []*viewPage{p.here, p.own} {
			var err error
			if images[i], err = page.h.Image(); err != nil && same {
				return // Viva has no renderer here
			}
			checkTerminal(p.t, err)
		}
		if same && slices.Equal(images[0].Pix, images[1].Pix) {
			return
		}
		if late {
			for i, name := range []string{"desktop.png", "process.png"} {
				file, err := os.Create(filepath.Join(p.t.ArtifactDir(), name))
				checkTerminal(p.t, err)
				checkTerminal(p.t, png.Encode(file, images[i]))
				checkTerminal(p.t, file.Close())
			}
			p.t.Fatalf("after %s they look different (as drawn: %t); see %s", after, !same, p.t.ArtifactDir())
		}
	}
}

// step does the same in both, and waits for the text that comes of it in the desktop's
// process and then for the other to show the same.
func (p *controlPages) step(name, text string, do func(*viewPage) error) {
	p.t.Helper()
	p.both(do)
	if text != "" {
		p.here.until(text, func() bool {
			p.here.pass()
			return slices.Contains(p.here.h.Texts(), text)
		})
	}
	p.same(name)
}

// pass lets a little time pass, in which an animation moves on.
func (p *viewPage) pass() {
	p.t.Helper()
	checkTerminal(p.t, p.h.Frame())
	checkTerminal(p.t, p.h.Advance(10*time.Millisecond))
	checkTerminal(p.t, p.h.Rest())
}

func click(label string) func(*viewPage) error {
	return func(p *viewPage) error { return p.h.ClickLabel(label) }
}

func keys(spec string) func(*viewPage) error {
	return func(p *viewPage) error { return p.h.Keys(spec) }
}

func center(t testing.TB, p *viewPage, label string) (x, y float32) {
	t.Helper()
	hit, ok := p.h.Hit(label)
	if !ok {
		t.Fatalf("no %s; %q", label, p.h.Texts())
	}
	return hit.Bounds.X + hit.Bounds.Width/2, hit.Bounds.Y + hit.Bounds.Height/2
}

func TestViewProcessImages(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "images")
	p.here.untilText("refused 1 1 1")
	p.step("another picture", "released, then 2", click("Swap"))
	p.step("another picture again", "", click("Swap"))
}

func TestViewProcessMenus(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "menus")
	p.step("opening the menu", "Not now", click("Open"))
	p.step("a choice", "chose Checked", click("Checked"))
	p.step("opening the menu again", "Not now", click("Open"))
	p.step("leaving", "", keys("escape"))
	p.step("the submenu", "", click("Open"))
	p.step("the submenu's rows", "Deep one", click("More"))
	p.step("a choice in the submenu", "chose Deep two", click("Deep two"))
	p.step("the context menu", "Not now", func(p *viewPage) error { return p.h.RightClickLabel("Target") })
	p.step("a choice there", "chose Checked", click("Checked"))
}

func TestViewProcessScrolling(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "scrolls")
	p.step("another version", "version 1", click("Next"))
	p.step("scrolling", "at 250", click("Down"))
	p.step("a row in view", "accepted 1", click("Reveal"))
	p.step("the wheel", "", func(p *viewPage) error {
		return p.h.Scroll(gfx.ScrollEvent{X: 40, Y: 260, DeltaY: -100})
	})
}

func TestViewProcessEvents(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "events")
	p.step("focus", "focus 2: 1", click("Focus two"))
	p.step("the next focus", "", keys("shift+tab"))
	p.step("three calls after a draw", "later 3", click("After"))
	p.step("a cancelled one", "cancelled 0 0", click("Cancel"))
	p.step("an animation", "moved 100", click("Move"))
}

func TestViewProcessControls(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "controls")
	p.step("a press", "", click("Pad"))
	p.step("the other button", "", func(v *viewPage) error { return v.h.RightClickLabel("Pad") })
	p.step("asking for focus", "focused", click("Focus pad"))
	p.step("a key", "", keys("a"))
	p.step("a named key", "", keys("down"))
	p.step("a key that it leaves", "passed on 1", keys("x"))
	p.step("the wheel", "", func(v *viewPage) error {
		x, y := center(t, v, "Pad")
		return v.h.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: -30})
	})
}

func TestViewProcessDragAndDrop(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "drags")
	drag := func(from string) func(*viewPage) error {
		return func(v *viewPage) error {
			x, y := center(t, v, from)
			toX, toY := center(t, v, "Bin")
			checkTerminal(t, v.h.Press(x, y))
			for i := range 5 {
				part := float32(i+1) / 5
				checkTerminal(t, v.h.Move(x+(toX-x)*part, y+(toY-y)*part))
				checkTerminal(t, v.h.Frame())
			}
			return v.h.Release(toX, toY)
		}
	}
	p.step("one that is not accepted", "ready", drag("Bad"))
	p.step("one that is", "dropped 7 on 9: payload", drag("Good"))
}

func TestViewProcessTree(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "tree")
	p.step("a click on a row", "", click("Folder 0"))
	p.step("opening a branch", "", click("Expand"))
	p.step("its rows", "File 1", keys("down"))
	p.step("more nodes", "File 7", click("Add"))
	p.step("another name", "Renamed", click("Rename"))
	p.step("a selection", "", click("Pick"))
	p.step("the focus", "", click("Focus row"))
	p.step("the keyboard", "", keys("right"))
	p.step("the next row", "", keys("down"))
	p.step("the row's choice", "", keys("enter"))
}

func TestViewProcessTable(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "table")
	p.step("a row", "clicked 102 in row 2", click("Row 2"))
	p.step("the other order", "", click("Reverse"))
	p.step("the library's choice", "", click("Pick"))
	p.step("none", "", click("Clear"))
	p.step("the library's sort", "", click("Sort"))
	p.step("the user's sort", "", click("Size"))
	p.step("several", "", click("Several"))
	p.step("one of them", "", click("Row 1"))
	p.step("another", "", click("Row 3"))
	p.step("choices in the other order", "", click("Reverse"))
}

func TestViewProcessHalfTable(t *testing.T) {
	lockSettingsTest(t)
	p := openControls(t, "halfTable")
	p.step("a control after it", "", click("After it"))
}

// What the desktop holds for a process goes with it, and the next one has a page like the
// first.
func TestViewProcessControlsRestart(t *testing.T) {
	lockSettingsTest(t)
	for _, name := range []string{"images", "menus", "tree", "table"} {
		p := openControls(t, name)
		for n := range 2 {
			checkTerminal(t, p.own.process().link.command.Process.Kill())
			p.own.until("another process", func() bool {
				process := p.own.process()
				return p.own.restarts == n+1 && process.link != nil && process.page != 0
			})
			p.same(name + " in another process")
		}
	}
}
