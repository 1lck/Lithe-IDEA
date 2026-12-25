//go:build vivahead && cgo

package nativeplugin

import (
	pixels "image"
	"image/png"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
)

// Whatever the user does, the view in its own process has to end up looking the same,
// down to the pixel.
func TestViewProcessMatches(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t)
	o.Execution = Execution{Mode: InProcess}
	inside := openViewPage(t, o)
	o.Execution = isolated(t)
	loaded := Stats()
	own := openViewPage(t, o)
	primary := gfx.ModifierControl
	if runtime.GOOS == "darwin" {
		primary = gfx.ModifierMeta
	}
	key := func(key gfx.Key, modifiers gfx.Modifiers) func(p *viewPage) {
		return func(p *viewPage) { checkTerminal(p.t, p.h.Driver().Key(key, modifiers)) }
	}
	click := func(label string) func(p *viewPage) { return func(p *viewPage) { p.click(label) } }
	move := func(x, y float32) func(p *viewPage) {
		return func(p *viewPage) { checkTerminal(p.t, p.h.Move(x, y)) }
	}
	scroll := func(x, y, delta float32) func(p *viewPage) {
		return func(p *viewPage) { checkTerminal(p.t, p.h.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: delta})) }
	}
	kind := func(text string) func(p *viewPage) {
		return func(p *viewPage) { checkTerminal(p.t, p.h.Type(text)) }
	}
	for _, step := range []struct {
		name string
		do   func(p *viewPage)
		want string
	}{
		{"opened", func(*viewPage) {}, "toolWindow:test, zh-CN, 64 calls, Tab 标题"},
		{"pointer on a painted button", move(18, 40), ""},
		{"called the backend", click("Reload"), `answer 1 to 1: 0 {"function":"list","params":{"page":1}}`},
		{"pointer on a row", move(100, 200), ""},
		{"selected a row", click("Package 3"), ""},
		{"scrolled the list", scroll(100, 250, 500), "Package 25"},
		{"scrolled the list far", scroll(100, 250, 30000), "Package 1273"},
		{"selected another", click("Package 1273"), ""},
		{"scrolled the list back", scroll(100, 250, -31000), "Package 3"},
		{"scrolled the notes", scroll(400, 250, 100), ""},
		{"told to scroll", click("Jump"), ""},
		{"scrolled the notes back", scroll(400, 250, -900), ""},
		{"clicked a link", click("a link"), "https://example.com/a"},
		{"focused", click("Focus"), "|"},
		{"typed", kind("ab中"), "ab中|"},
		{"entered", key(gfx.KeyEnter, 0), "submitted ab中"},
		{"cancelled", key(gfx.KeyEscape, 0), "|"},
		{"typed again", kind("xyz"), "xyz|"},
		{"found", func(p *viewPage) {
			p.click("Copy")
			if !p.Find() {
				t.Error("no find")
			}
		}, "xyz|"},
		{"shortcut", func(p *viewPage) { checkTerminal(t, p.h.Driver().Chord(primary, "s")) }, "shortcut 1"},
		{"dialog", click("Dialog"), "Really remove it?"},
		{"typed in the dialog", func(p *viewPage) { p.click("Reason"); kind("because")(p) }, ""},
		{"answered the dialog", click("Remove"), "removed"},
		{"dialog again", click("Dialog"), "Really remove it?"},
		{"dismissed", key(gfx.KeyEscape, 0), ""},
		{"moved", click("Spin"), ""},
		{"dark", func(p *viewPage) { p.h.SetSystemAppearance(app.AppearanceDark) }, ""},
		{"narrow", func(p *viewPage) { checkTerminal(t, p.h.Resize(400, 300)) }, "narrow"},
	} {
		step.do(inside)
		step.do(own)
		for range 4 {
			inside.image()
		}
		want := inside.image()
		if step.want != "" && !slices.Contains(inside.h.Texts(), step.want) {
			t.Fatalf("%s: shows %q; %v", step.name, inside.h.Texts(), inside.err)
		}
		for limit := time.Now().Add(5 * time.Second); ; {
			got := own.image()
			if slices.Equal(got.Pix, want.Pix) && slices.Equal(own.h.Texts(), inside.h.Texts()) {
				break
			}
			if own.err != nil || inside.err != nil || time.Now().After(limit) {
				savePair(t, want, got)
				t.Fatalf("%s: shows %q, want %q; %v, %v, viva: %v", step.name, own.h.Texts(), inside.h.Texts(), own.err, inside.err, capi.LastError())
			}
		}
	}
	if text := own.h.Driver().Clipboard(); text != "copied 中文" || text != inside.h.Driver().Clipboard() {
		t.Fatalf("copied %q", text)
	}
	if after := Stats(); after != loaded {
		t.Fatalf("the desktop loaded the library: %+v, %+v", loaded, after)
	}
}

func savePair(t testing.TB, want, got *pixels.RGBA) {
	dir := os.Getenv("LITHE_TEST_IMAGES")
	if dir == "" {
		return
	}
	for name, image := range map[string]*pixels.RGBA{"want": want, "got": got} {
		file, err := os.Create(dir + "/" + strings.ReplaceAll(t.Name(), "/", "-") + "-" + name + ".png")
		checkTerminal(t, err)
		checkTerminal(t, png.Encode(file, image))
		checkTerminal(t, file.Close())
	}
}

func (p *viewPage) image() *pixels.RGBA {
	p.t.Helper()
	checkTerminal(p.t, p.h.Advance(50*time.Millisecond))
	checkTerminal(p.t, p.h.Frame())
	shown, err := p.h.Image()
	checkTerminal(p.t, err)
	return &pixels.RGBA{Pix: slices.Clone(shown.Pix), Stride: shown.Stride, Rect: shown.Rect}
}

// A view that is not on the screen gets no frames, and no answers either: a library must
// not go on asking its backend for something nobody sees.
func TestViewHidden(t *testing.T) {
	lockSettingsTest(t)
	o := viewOptions(t)
	for _, execution := range []Execution{{Mode: InProcess}, isolated(t)} {
		o.Execution = execution
		p := openViewPage(t, o)
		p.click("Watch")
		p.click("Follow")
		p.until("calls", func() bool { return p.followed.Load() > 3 })
		if p.ticks.Load() != 0 {
			t.Fatal("too early")
		}
		later := func() { checkTerminal(t, p.h.Advance(10*time.Second)) }
		later()
		p.until("the first tick", func() bool { return p.ticks.Load() == 1 })
		later()
		p.until("the second tick", func() bool { return p.ticks.Load() == 2 })

		p.hidden = true
		checkTerminal(t, p.h.Frame())
		followed := p.followed.Load()
		for range 5 {
			later()
			time.Sleep(20 * time.Millisecond) // test-stability: allow(go-real-sleep) reason: the process gets the time to do what it must not do.
			checkTerminal(t, p.h.Frame())
		}
		if ticks, more := p.ticks.Load(), p.followed.Load()-followed; ticks != 2 || more > 1 { // one may have been under way
			t.Fatalf("%v: went on while it was hidden: %d ticks, %d calls", execution.Mode, ticks-2, more)
		}
		p.hidden = false
		p.until("the next tick", func() bool { return p.ticks.Load() == 3 && p.followed.Load() > followed+3 })
	}
}

// Whatever the user does, the page in its own process has to end up looking the same,
// down to the pixel, and to have changed the same settings.
func TestTerminalSettingsProcessMatches(t *testing.T) {
	lockSettingsTest(t)
	inside, own := openSettingsPage(t, false), openSettingsPage(t, true)
	for _, step := range []struct {
		name string
		do   func(p *settingsPage)
	}{
		{"opened", func(*settingsPage) {}},
		{"clicked twice", func(p *settingsPage) { p.click("Add"); p.click("Add") }},
		{"help", func(p *settingsPage) { p.click("Help") }},
		{"help dismissed", func(p *settingsPage) { checkTerminal(p.t, p.h.Driver().Key(gfx.KeyEscape, 0)) }},
		{"help again", func(p *settingsPage) { p.click("Help") }},
		{"clicked outside of the help", func(p *settingsPage) { checkTerminal(p.t, p.h.Click(400, 300)) }},
		{"choices open", func(p *settingsPage) { p.click("Shape") }},
		{"chosen", func(p *settingsPage) { p.click("Underline") }},
		{"switched what cannot be", func(p *settingsPage) { p.click("Fixed") }},
		{"field focused", func(p *settingsPage) { p.click("Lines") }},
		{"typed", func(p *settingsPage) { checkTerminal(p.t, p.h.Type("12")) }},
		{"entered", func(p *settingsPage) { checkTerminal(p.t, p.h.Driver().Key(gfx.KeyEnter, 0)) }},
		{"typed and left", func(p *settingsPage) { checkTerminal(p.t, p.h.Type("7")); p.click("Add") }},
		{"scrolled", func(p *settingsPage) { checkTerminal(p.t, p.h.Scroll(gfx.ScrollEvent{X: 200, Y: 200, DeltaY: 90})) }},
		{"other settings", func(p *settingsPage) { p.settings.Title, p.settings.Lines, p.changed = "Nächstes 中文", 77, true }},
	} {
		var want, got *pixels.RGBA
		image := func(p *settingsPage) *pixels.RGBA {
			t.Helper()
			for range 4 { // what an edit changes shows in the frames after it
				checkTerminal(t, p.h.Frame())
			}
			shown, err := p.h.Image()
			checkTerminal(t, err)
			return &pixels.RGBA{Pix: slices.Clone(shown.Pix), Stride: shown.Stride, Rect: shown.Rect}
		}
		step.do(inside)
		step.do(own)
		want = image(inside)
		for limit := time.Now().Add(5 * time.Second); ; {
			got = image(own)
			if slices.Equal(got.Pix, want.Pix) && slices.Equal(own.patches, inside.patches) {
				break
			}
			if own.err != nil || inside.err != nil || time.Now().After(limit) {
				t.Fatalf("%s: shows %q and changed %q, want %q and %q; %v, %v", step.name, own.h.Texts(), own.patches, inside.h.Texts(), inside.patches, own.err, inside.err)
			}
		}
	}
	if want := []string{`{"clicks":1}`, `{"clicks":2}`, `{"shape":2}`, `{"fixed":0}`}; !slices.Equal(own.patches[:4], want) || !own.shows("Nächstes 中文") {
		t.Fatalf("changed %q, shows %q", own.patches, own.h.Texts())
	}
}
