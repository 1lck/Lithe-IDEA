//go:build vivahead && cgo

package nativeplugin

import (
	"encoding/json"
	"errors"
	pixels "image"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// settingsPage shows a page as the settings window does: a change is applied after the
// page was drawn, and the page gets the new settings before it is drawn again.
type settingsPage struct {
	OpenedTerminalSettings
	t        *testing.T
	h        *headless.Session
	settings struct {
		Title string `json:"title"`
		Shape int    `json:"shape"`
		Lines int    `json:"lines"`
	}
	changed  bool
	patches  []string
	restarts int
	err      error
}

func openSettingsPage(t *testing.T, own bool, flags ...string) *settingsPage {
	t.Helper()
	p := &settingsPage{t: t, changed: true}
	p.settings.Title, p.settings.Shape, p.settings.Lines = "Terminal", 1, 50
	o := terminalSettingsFixture(t, "terminal_settings_process", flags...)
	if own {
		executable, err := os.Executable()
		checkTerminal(t, err)
		o.Execution = Execution{Mode: Isolated, Executable: executable}
	}
	o.Update = func(patch json.RawMessage) TerminalStatus {
		p.patches = append(p.patches, string(patch))
		p.changed = json.Unmarshal(patch, &p.settings) == nil && !strings.Contains(string(patch), "fixed")
		return TerminalOK
	}
	s, err := OpenTerminalSettings(t.Context(), o)
	checkTerminal(t, err)
	p.OpenedTerminalSettings = s
	t.Cleanup(func() { checkTerminal(t, s.Close()) })
	checkTerminal(t, s.Mount())
	page := ui.NewPage(ui.PageConfig{View: func() { ui.Column().Fill().Children(p.view) }})
	p.h, err = headless.Open(desktop.Configure(page, app.Config{Title: "Native", Width: 420, Height: 320}), nil, headless.Options{Strict: true})
	checkTerminal(t, err)
	t.Cleanup(p.h.Close)
	return p
}

func (p *settingsPage) view() {
	if p.err != nil {
		return
	}
	if p.changed {
		p.changed = false
		config, err := json.Marshal(p.settings)
		checkTerminal(p.t, err)
		if p.err = p.Configure(config); p.err != nil {
			return
		}
	}
	err := p.View()
	if _, ok := errors.AsType[*RestartedError](err); ok {
		p.restarts++
	} else {
		p.err = err
	}
}

func (p *settingsPage) process() *terminalSettingsProcess {
	return p.OpenedTerminalSettings.(*terminalSettingsProcess)
}

func (p *settingsPage) shows(text string) bool { return slices.Contains(p.h.Texts(), text) }

func (p *settingsPage) until(what string, done func() bool) {
	p.t.Helper()
	// test-stability: allow(go-real-sleep) reason: polls a real process and has a deadline.
	for limit := time.Now().Add(10 * time.Second); !done(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(limit) {
			p.t.Fatalf("no %s; %q, changes %q, restarts %d, %v, viva: %v", what, p.h.Texts(), p.patches, p.restarts, p.err, capi.LastError())
		}
		checkTerminal(p.t, p.h.Frame())
	}
}

func (p *settingsPage) click(label string) {
	p.t.Helper()
	checkTerminal(p.t, p.h.ClickLabel(label))
}

func lockSettingsTest(t *testing.T) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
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

// A page that answers late must not take back what the user did in the meantime.
func TestTerminalSettingsProcessSlow(t *testing.T) {
	lockSettingsTest(t)
	p := openSettingsPage(t, true)
	pid := p.process().link.command.Process.Pid
	p.click("Lines")
	checkTerminal(t, pauseProcess(pid))
	t.Cleanup(func() {
		// log-exempt: 预期的缺失：the process may have ended with the test.
		_ = continueProcess(pid)
	})
	field := func() string {
		hit, err := p.h.Locate("Lines")
		checkTerminal(t, err)
		return hit.Value
	}
	for i, key := range "123456" {
		checkTerminal(t, p.h.Type(string(key)))
		if i == 2 {
			checkTerminal(t, continueProcess(pid))
		}
		checkTerminal(t, p.h.Frame())
		if want := "50123456"[:3+i]; field() != want {
			t.Fatalf("typed %s, the field has %s", want, field())
		}
	}
	checkTerminal(t, p.h.Driver().Key(gfx.KeyEnter, 0))
	p.until("change", func() bool { return len(p.patches) > 0 })
	if p.patches[0] != `{"lines":50123456}` || field() != "50123456" {
		t.Fatalf("changed %q; the field has %s", p.patches, field())
	}

	// The page is slow to get new settings, and hears of the focus on the old page after them.
	p.click("Add")
	checkTerminal(t, pauseProcess(pid))
	p.settings.Lines, p.changed = 42, true
	checkTerminal(t, p.h.Frame())
	p.click("Lines")
	checkTerminal(t, continueProcess(pid))
	p.until("new value and focus", func() bool { return field() == "42" && p.shows("Typed 42") && p.shows("Focus 1") })

	p.click("Help")
	p.until("help", func() bool { return p.shows("About") && p.shows("Explained") })
	checkTerminal(t, p.h.Driver().Key(gfx.KeyEscape, 0))
	for range 10 {
		checkTerminal(t, p.h.Frame())
		if p.shows("About") {
			t.Fatal("the closed help opened again")
		}
	}

	p.click("Shape")
	checkTerminal(t, pauseProcess(pid))
	p.click("Underline")
	for range 10 {
		checkTerminal(t, p.h.Frame())
		if !p.shows("Underline") {
			t.Fatalf("the choice was taken back: %q", p.h.Texts())
		}
	}
	checkTerminal(t, continueProcess(pid))
	p.until("choice", func() bool {
		if !p.shows("Underline") {
			t.Fatalf("the choice was taken back: %q", p.h.Texts())
		}
		return slices.Contains(p.patches, `{"shape":2}`) && len(p.process().held) == 0
	})
	p.click("Fixed")
	p.until("switch to go back", func() bool {
		hit, err := p.h.Locate("Fixed")
		checkTerminal(t, err)
		return p.patches[len(p.patches)-1] == `{"fixed":0}` && len(p.process().held) == 0 && hit.Checked
	})
}

func TestTerminalSettingsProcessCrash(t *testing.T) {
	lockSettingsTest(t)
	t.Cleanup(func(limit time.Duration) func() { return func() { processHangLimit = limit } }(processHangLimit))
	processHangLimit = 2 * time.Second
	p := openSettingsPage(t, true)
	p.click("Add")
	p.until("click", func() bool { return p.shows("Clicks 1") })
	for i, order := range []string{"Crash", "Hang"} {
		link := p.process().link
		p.click(order)
		p.until("restart", func() bool {
			if !p.shows("Add") {
				t.Fatalf("the page went away: %q", p.h.Texts())
			}
			return p.restarts == i+1 && p.process().page != 0 && p.shows("Clicks 0")
		})
		waitClosed(t, "the process to end", link.dead)
		p.click("Add") // the new process has to work, and must not get the order again
		p.until("click", func() bool { return p.shows("Clicks 1") })
	}
	p.click("Lines")
	p.until("focus", func() bool { return p.shows("Focus 1") })
	p.process().crashes = processCrashes{}
	checkTerminal(t, p.process().link.command.Process.Kill())
	p.until("focus in the new process", func() bool { return p.restarts == 3 && p.process().page != 0 && p.shows("Focus 1") })

	p.process().crashes.count = processMaxCrashes - 1
	p.click("Crash")
	p.until("end", func() bool { return p.err != nil })
	if p.restarts != 3 || !strings.HasSuffix(p.err.Error(), segfaultEnd) || p.process().Mount() == nil {
		t.Fatal(p.restarts, p.err)
	}
}

func TestTerminalSettingsProcessErrors(t *testing.T) {
	lockSettingsTest(t)
	executable, err := os.Executable()
	checkTerminal(t, err)
	o := terminalSettingsFixture(t, "terminal_settings_process", "-DNO_SETTINGS")
	o.Execution = Execution{Mode: Isolated, Executable: executable}
	if s, err := OpenTerminalSettings(t.Context(), o); s != nil || !errors.Is(err, ErrTerminalSettingsEntry) {
		t.Fatal(err)
	}
	if p := openSettingsPage(t, true, "-DUNSUPPORTED"); p.err == nil || !strings.Contains(p.err.Error(), "not available to a settings page") {
		t.Fatal(p.err)
	}
	p := openSettingsPage(t, true)
	var refused *TerminalCallError
	if err := p.Configure(json.RawMessage(`{"reject":true}`)); !errors.As(err, &refused) || refused.Status != TerminalInvalid {
		t.Fatal(err)
	}
	if p.Configure(json.RawMessage(`[]`)) == nil || p.Mount() == nil {
		t.Fatal("accepted an invalid call")
	}
	link := p.process().link
	checkTerminal(t, p.Close())
	waitClosed(t, "the process to end", link.dead)
	if p.View() == nil || !link.command.ProcessState.Success() {
		t.Fatal("still open, or the library could not stop: ", link.command.ProcessState)
	}
}

// Anything can arrive from a process in which a library went wrong.
func TestTerminalSettingsProcessMalformedPage(t *testing.T) {
	lockSettingsTest(t)
	p := openSettingsPage(t, true)
	link := p.process().link
	link.ask(terminalTextWait, true, procConfigure, appendWords(nil, 9), []byte(`{"title":"Other"}`))
	var page *terminalPage
	checkTerminal(t, link.collect(func(box *terminalSettingsInbox) { page = box.page }))
	if page == nil || page.seen != 9 || len(page.nodes) < 1000 {
		t.Fatalf("no page: %+v", page)
	}
	body := append(appendWords(nil, page.id, page.seen), page.nodes...)
	if _, err := decodeTerminalPage(body); err != nil {
		t.Fatal(err)
	}
	first := wireReader{data: page.nodes, at: 4}
	whole := []int{8, 8 + procNodeSize + int(first.u32())} // an empty page, and one with only the first call
	for n := range body {
		if _, err := decodeTerminalPage(body[:n]); err == nil && !slices.Contains(whole, n) {
			t.Fatalf("accepted the first %d of %d bytes", n, len(body))
		}
		broken := slices.Clone(body)
		broken[n] ^= 0xff
		// log-exempt: 预期的缺失：most of these are still pages; only reading outside of them would be wrong.
		_, _ = decodeTerminalPage(broken)
	}
}
