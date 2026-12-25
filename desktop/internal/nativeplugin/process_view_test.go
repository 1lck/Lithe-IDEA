//go:build vivahead && cgo

package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	pixels "image"
	"image/png"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// viewPage shows a view as the workbench does.
type viewPage struct {
	OpenedView
	t        *testing.T
	h        *headless.Session
	restarts int
	err      error
	failed   chan error // the backend's
	release  chan struct{}
	stopped  chan struct{}
	hidden   bool
	ticks    atomic.Int32
	followed atomic.Int32
}

func isolated(t testing.TB) Execution {
	t.Helper()
	executable, err := os.Executable()
	checkTerminal(t, err)
	return Execution{Mode: Isolated, Executable: executable}
}

func viewOptions(t testing.TB, flags ...string) Options {
	o := compileNative(t, t.TempDir(), "process_view", flags...)
	o.Surface, o.Locale, o.EditorTitle = "toolWindow:test", "zh-CN", "Tab 标题"
	return o
}

func openViewPage(t *testing.T, o Options) *viewPage {
	t.Helper()
	p := &viewPage{t: t, failed: make(chan error, 100), release: make(chan struct{}, 1), stopped: make(chan struct{}, 100)}
	o.Failed = func(err error) { p.failed <- err }
	o.Invoke = func(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error) {
		switch function {
		case "slow":
			select {
			case <-p.release:
				return json.RawMessage(`"slow"`), nil
			case <-ctx.Done():
				p.stopped <- struct{}{}
				return nil, ctx.Err()
			}
		case "fail":
			return nil, errors.New("backend failed")
		case "tick":
			p.ticks.Add(1)
		case "follow":
			p.followed.Add(1)
		}
		return json.RawMessage(`{"function":"` + function + `","params":` + string(params) + `}`), nil
	}
	v, err := OpenView(t.Context(), o)
	checkTerminal(t, err)
	p.OpenedView = v
	t.Cleanup(func() { checkTerminal(t, v.Close()) })
	page := ui.NewPage(ui.PageConfig{View: func() { ui.Column().Fill().Children(p.view) }})
	p.h, err = headless.Open(desktop.Configure(page, app.Config{Title: "Native", Width: 480, Height: 360}), nil, headless.Options{Strict: true})
	checkTerminal(t, err)
	t.Cleanup(p.h.Close)
	return p
}

func (p *viewPage) view() {
	if p.err != nil || p.hidden {
		return
	}
	err := p.View()
	if _, ok := errors.AsType[*RestartedError](err); ok {
		p.restarts++
	} else {
		p.err = err
	}
}

func (p *viewPage) process() *viewProcess { return p.OpenedView.(*viewProcess) }

func (p *viewPage) click(label string) {
	p.t.Helper()
	if err := p.h.ClickLabel(label); err != nil {
		savePair(p.t, p.image(), p.image())
		p.t.Fatalf("%T: %v; %q", p.OpenedView, err, p.h.Texts())
	}
}

func (p *viewPage) until(what string, done func() bool) {
	p.t.Helper()
	// test-stability: allow(go-real-sleep) reason: polls a real process and has a deadline.
	for limit := time.Now().Add(10 * time.Second); !done(); time.Sleep(2 * time.Millisecond) {
		if p.err != nil || time.Now().After(limit) {
			p.t.Fatalf("no %s; %q, restarts %d, %v, viva: %v", what, p.h.Texts(), p.restarts, p.err, capi.LastError())
		}
		checkTerminal(p.t, p.h.Frame())
	}
}

func (p *viewPage) untilError() {
	p.t.Helper()
	for limit := time.Now().Add(5 * time.Second); p.err == nil; {
		if time.Now().After(limit) {
			p.t.Fatal("it went on")
		}
		checkTerminal(p.t, p.h.Frame())
	}
}

func (p *viewPage) untilText(text string) {
	p.t.Helper()
	p.until(text, func() bool { return slices.Contains(p.h.Texts(), text) })
}

func (p *viewPage) image() *pixels.RGBA {
	p.t.Helper()
	checkTerminal(p.t, p.h.Advance(50*time.Millisecond))
	checkTerminal(p.t, p.h.Frame())
	shown, err := p.h.Image()
	checkTerminal(p.t, err)
	return &pixels.RGBA{Pix: slices.Clone(shown.Pix), Stride: shown.Stride, Rect: shown.Rect}
}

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

func savePair(t *testing.T, want, got *pixels.RGBA) {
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

func setHangLimit(t *testing.T, limit time.Duration) {
	last := processHangLimit
	t.Cleanup(func() { processHangLimit = last })
	processHangLimit = limit
}

// The process keeps the rules of lithe_native.h itself, as the library must learn at once
// whether its call was taken.
func TestViewProcessCalls(t *testing.T) {
	lockSettingsTest(t)
	setHangLimit(t, 2*time.Second)
	o := viewOptions(t)
	o.Execution = isolated(t)
	p := openViewPage(t, o)
	p.click("Slow")
	p.click("Again")
	p.untilText("refused 100: 5") // duplicate
	time.Sleep(processHangLimit + 100*time.Millisecond)
	if p.click("Fail"); p.restarts != 0 { // a slow backend is not a stuck library
		t.Fatal("the process was replaced")
	}
	p.untilText("answer 1 to 101: 4 ")
	if err := receive(t, p.failed); !strings.Contains(err.Error(), "backend failed") {
		t.Fatal(err)
	}
	p.click("Stop")
	p.untilText("cancelled: 0")
	receive(t, p.stopped)
	p.click("Stop")
	p.untilText("cancelled: 3") // unavailable
	p.until("its place", func() bool {
		p.click("Again")
		p.release <- struct{}{}
		return !slices.Contains(p.h.Texts(), "refused 100: 5")
	})
	p.untilText(`answer 2 to 100: 0 "slow"`)

	p.click("Slow")
	link := p.process().link
	p.until("call", func() bool { return len(p.release) == 0 })
	checkTerminal(t, p.Close())
	waitClosed(t, "the process to end", link.dead)
	if p.View() == nil || p.Find() || !link.command.ProcessState.Success() {
		t.Fatal("still open, or the library could not stop: ", link.command.ProcessState)
	}

	o.MaxPending = 1
	p = openViewPage(t, o)
	p.untilText("toolWindow:test, zh-CN, 1 calls, Tab 标题")
	p.click("Slow")
	p.click("Reload")
	p.untilText("refused 1: 2") // busy
	checkTerminal(t, p.Close())
	receive(t, p.stopped)

	old := viewOptions(t, "-DONE_CALL", "-DNO_FIND")
	old.Execution = o.Execution
	p = openViewPage(t, old)
	p.untilText("toolWindow:test, zh-CN, Tab 标题")
	p.click("Slow")
	p.click("Again")
	p.untilText("refused 100: 2")
	if p.Find() {
		t.Fatal("found without a hook")
	}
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

func TestViewProcessCrash(t *testing.T) {
	lockSettingsTest(t)
	setHangLimit(t, 2*time.Second)
	o := viewOptions(t)
	o.Execution = isolated(t)
	p := openViewPage(t, o)
	for i, order := range []string{"Crash", "Hang"} {
		p.click("Focus")
		p.untilText("|")
		checkTerminal(t, p.h.Type("abc"))
		p.untilText("abc|")
		p.click("Slow")
		link := p.process().link
		p.click(order)
		p.until("restart", func() bool {
			if !slices.Contains(p.h.Texts(), "Package 0") {
				t.Fatalf("the view went away: %q", p.h.Texts())
			}
			return p.restarts == i+1 && !slices.Contains(p.h.Texts(), "abc")
		})
		waitClosed(t, "the process to end", link.dead)
		receive(t, p.stopped) // nobody would hear the answer
		p.click("Reload")     // the new process has to work, and must not get the order again
		p.untilText(`answer 1 to 1: 0 {"function":"list","params":{"page":1}}`)
	}
	p.click("Crash")
	p.untilError()
	if p.restarts != 2 || !strings.HasSuffix(p.err.Error(), segfaultEnd) || p.View() == nil {
		t.Fatal(p.restarts, p.err)
	}
}

func TestViewProcessErrors(t *testing.T) {
	lockSettingsTest(t)
	for _, tc := range []struct{ name, flag, surface, title, step, cause string }{
		{name: "entry", flag: "-DNO_ENTRY", step: "entry"},
		{name: "crash", flag: "-DCRASH_OPEN", step: "initialize", cause: segfaultEnd},
		{name: "open", flag: "-DREFUSE_OPEN", step: "mount"},
		{name: "bind", surface: "toolWindow:refused", step: "bind"},
		{name: "title", title: "refused", step: "editor title"},
		{name: "kind", surface: "terminalProvider:test", step: "initialize", cause: "invalid plugin or surface"},
	} {
		o := viewOptions(t, "-DTEST_NAME="+tc.name, tc.flag)
		o.Execution = isolated(t)
		if tc.surface != "" {
			o.Surface = tc.surface
		}
		if tc.title != "" {
			o.EditorTitle = tc.title
		}
		v, err := OpenView(t.Context(), o)
		if v != nil || err == nil || InitializationStep(err) != tc.step || !strings.Contains(err.Error(), tc.cause) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}

	o := viewOptions(t, "-DUNSUPPORTED")
	o.Execution = isolated(t)
	p := openViewPage(t, o)
	p.click("Reload")
	p.untilError()
	if e, ok := errors.AsType[*UnsupportedError](p.err); !ok || e.Operation != vivaMenu {
		t.Fatal(p.err)
	}

	o = viewOptions(t)
	o.Execution = isolated(t)
	ctx, cancel := context.WithCancel(t.Context())
	v, err := OpenView(ctx, o)
	checkTerminal(t, err)
	cancel()
	if err := v.View(); !errors.Is(err, context.Canceled) || !errors.Is(v.View(), errSessionClosed) || v.Close() != nil {
		t.Fatal(err)
	}
}
