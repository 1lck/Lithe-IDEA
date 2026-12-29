package workbench

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func recordedPerformedActions(l *treeRecordingLog) [][2]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var actions [][2]string
	for _, event := range l.events {
		if event.Event == "app.action.performed" {
			action, _ := event.Fields["action"].(string)
			surface, _ := event.Fields["surface"].(string)
			actions = append(actions, [2]string{action, surface})
		}
	}
	return actions
}

func resetRecordedLog(l *treeRecordingLog) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = nil
}

// The Debug tool window's context menus copy what a stack frame, an instruction and a variable
// show, show a frame's disassembly and the memory at an instruction, and disable, enable and
// remove the line breakpoints, as the earlier client's debugger did.
func TestDebugMenusCopyFramesAndVariablesAndToggleBreakpoints(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	d := &p.debug
	// The variables tree sits under the watch editor; a tall window leaves the bottom panel room
	// for it.
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// A stack frame's menu ends with its thread's items, which copy the thread's name.
	awaitStateWithin(t, h, 20*time.Second, "the adapter's threads", func() bool { return len(d.threads) == 2 })
	h.settle()
	h.rightClickNamed("main")
	h.click(center(h.popupHit(h.shared("native.copyThreadName"))))
	if got := h.driver.Clipboard(); got != "main" {
		t.Fatalf("the clipboard holds %q, want the stopped thread's name", got)
	}

	// A stack frame copies its method name, its address and its location in its file.
	h.rightClickNamed("main")
	h.click(center(h.popupHit(h.shared("native.copyMethodName"))))
	if got := h.driver.Clipboard(); got != "main" {
		t.Fatalf("the clipboard holds %q, want the method name", got)
	}
	h.rightClickNamed("main")
	h.click(center(h.popupHit(h.shared("debugger.disassembly.copyAddress"))))
	if got := h.driver.Clipboard(); got != "0x1000" {
		t.Fatalf("the clipboard holds %q, want the frame's address", got)
	}
	h.rightClickNamed("main")
	h.click(center(h.popupHit(h.shared("native.copyRelativeLocation"))))
	if got, want := h.driver.Clipboard(), filepath.Base(d.frames[0].SourcePath)+":3:1"; got != want {
		t.Fatalf("the clipboard holds %q, want %q", got, want)
	}
	h.rightClickNamed("main")
	h.click(center(h.popupHit(h.shared("debugger.disassembly.showDisassembly"))))
	if d.section != debugSectionDisassembly {
		t.Fatalf("section = %q, want the disassembly", d.section)
	}

	// An instruction copies its address and has the memory at that address read.
	awaitStateWithin(t, h, 20*time.Second, "the instruction window", func() bool { return !d.disassembly.loading && len(d.disassembly.rows) > 1 })
	h.settle()
	// The window opens centred on the current instruction: the one after it is in view, the
	// first row of the window is scrolled away above, and nothing more was loaded for it.
	address := "0x1004"
	// The list measures its rows in the frames it asks for after the first layout; virtual
	// time runs them.
	if err := h.driver.Advance(200 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !h.shows(address) || h.shows("0xfa0") {
		t.Fatalf("the window did not open centred on the current instruction")
	}
	if rows := len(d.disassembly.rows); rows != 96 {
		t.Fatalf("the window holds %d instructions after it opened, want the 96 of the first window", rows)
	}
	h.rightClickAt(h.labelBounds(address))
	h.click(center(h.popupHit(h.shared("debugger.disassembly.copyAddress"))))
	if got := h.driver.Clipboard(); got != address {
		t.Fatalf("the clipboard holds %q, want the instruction's address %q", got, address)
	}
	h.rightClickAt(h.labelBounds(address))
	h.click(center(h.popupHit(h.shared("debugger.disassembly.readMemoryAtAddress"))))
	if d.section != debugSectionMemory || d.memory.at != address {
		t.Fatalf("section %q reads at %q, want the memory at %q", d.section, d.memory.at, address)
	}
	awaitStateWithin(t, h, 20*time.Second, "the memory read", func() bool { return !d.memory.loading && len(d.memory.bytes) > 0 })

	// A variable copies its value and its name, and Set Value shows the field for it.
	h.showDebugSection(h.shared("debugger.threadsAndVariables"))
	h.rightClickNamed("count = 1")
	h.click(center(h.popupHit(h.shared("native.copyValue"))))
	if got := h.driver.Clipboard(); got != "1" {
		t.Fatalf("the clipboard holds %q, want the variable's value", got)
	}
	h.rightClickNamed("count = 1")
	h.click(center(h.popupHit(h.shared("native.copyName"))))
	if got := h.driver.Clipboard(); got != "count" {
		t.Fatalf("the clipboard holds %q, want the variable's name", got)
	}
	h.rightClickNamed("count = 1")
	h.click(center(h.popupHit(h.shared("native.setValue"))))
	if selected := d.vars.selected; selected == nil || selected.name != "count" {
		t.Fatalf("Set Value selected %+v, want count", selected)
	}

	// The Breakpoints dialog lists the line breakpoints; one is removed with the others.
	source := d.frames[0].SourcePath
	d.breakpoints = map[string][]debugBreakpoint{source: {{line: 3}, {line: 5}}}
	h.app.sendDebugBreakpoints(p, source)
	h.clickNamed(h.shared("native.viewBreakpoints"))
	// A line breakpoint is disabled and enabled again; a disabled one keeps its line and is
	// sent as disabled, so Core leaves it out of what the adapter gets.
	h.rightClickNamed(filepath.Base(source) + ":3")
	h.click(center(h.popupHit(h.shared("debugger.disableBreakpoint"))))
	if points := sourceBreakpoints(d.breakpoints[source]); len(points) != 2 || points[0].Enabled || !points[1].Enabled {
		t.Fatalf("after Disable the file sends %+v, want line 3 disabled", points)
	}
	h.settle()
	h.rightClickNamed(filepath.Base(source) + ":3")
	h.click(center(h.popupHit(h.shared("debugger.enableBreakpoint"))))
	if d.breakpoints[source][0].disabled {
		t.Fatal("Enable left line 3 disabled")
	}
	h.settle()
	h.rightClickNamed(filepath.Base(source) + ":3")
	h.click(center(h.popupHit(h.shared("native.removeAll"))))
	if len(d.breakpoints) != 0 {
		t.Fatalf("breakpoints = %+v, want none", d.breakpoints)
	}
}

func TestDebugVariableMenuAddToWatchesPreservesDraftAndLogsOnce(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.showDebugSection(h.shared("debugger.threadsAndVariables"))
	h.settle()

	p.debug.watch.input = "keep_draft"
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	h.rightClickNamed("count = 1")
	h.click(center(h.popupHit(h.shared("native.addToWatches"))))
	awaitStateWithin(t, h, 20*time.Second, "the added watch from variable menu", func() bool {
		return len(p.debug.watch.entries) == 1 && p.debug.watch.entries[0].value == "42"
	})

	if got := p.debug.watch.entries[0]; got.expression != "count" || got.typeName != "int" || got.failure != "" {
		t.Fatalf("watch = %+v, want count=42 int", got)
	}
	if p.debug.watch.input != "keep_draft" {
		t.Errorf("watch input = %q, want preserved draft %q", p.debug.watch.input, "keep_draft")
	}
	want := [][2]string{{"debug.variable.addWatch", string(surfaceContextMenu)}}
	if got := recordedPerformedActions(logger); !slices.Equal(got, want) {
		t.Errorf("performed actions = %v, want %v", got, want)
	}
}

func TestDebugVariableMenuAddToWatchesGuardsStaleAfter(t *testing.T) {
	for _, tc := range []struct {
		name  string
		stale func(a *App, p *project, session *debugSession)
	}{
		{
			name:  "projectSwitched",
			stale: func(a *App, _ *project, _ *debugSession) { a.project = &project{} },
		},
		{
			name:  "sessionEnded",
			stale: func(_ *App, p *project, session *debugSession) { p.debug.removeSession(session) },
		},
		{
			name:  "resumed",
			stale: func(_ *App, p *project, _ *debugSession) { p.debug.state = "running" },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme, colors := lightLook()
			session := &debugSession{id: "session-1", generation: 1}
			p := &project{}
			p.debug.addSession(session)
			p.debug.state = "paused"
			p.debug.watch.input = "keep_draft"
			logger := &treeRecordingLog{}
			a := &App{
				theme:          theme,
				colors:         colors,
				project:        p,
				sessions:       &windowSessions{},
				systemLanguage: i18n.English,
				logSink:        logger,
			}
			node := &debugVarNode{name: "count", evaluateName: "count"}
			armStale := false
			page := ui.NewPage(ui.PageConfig{Theme: &a.theme, View: func() {
				if _, ok := ui.Canvas().ClickTarget(); ok && armStale {
					ui.After(func() {
						armStale = false
						tc.stale(a, p, session)
					})
				}
				ui.Key("var")
				row := ui.Row().Size(200, 24).Hit(ui.ID(), "count")
				a.debugVariableMenu(row, p, node)
			}})
			var invalidator app.Invalidator
			driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 640, Height: 480, Invalidator: &invalidator}), nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(driver.Close)
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			findHit := func(label string) gfx.Hit {
				t.Helper()
				var found *gfx.Hit
				hits := driver.Snapshot().Hits
				for i := range hits {
					if hits[i].Label == label && !hits[i].IsLabel && (found == nil || hits[i].Layer > found.Layer) {
						found = &hits[i]
					}
				}
				if found == nil {
					t.Fatalf("hit %q not found in %+v", label, hits)
				}
				return *found
			}

			rc := center(findHit("count").Bounds)
			if err := driver.ClickButton(rc.X, rc.Y, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}

			ic := center(findHit(i18n.Shared(a.language(), "native.addToWatches")).Bounds)
			armStale = true
			if err := driver.Click(ic.X, ic.Y); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}

			if len(p.debug.watch.entries) != 0 {
				t.Fatalf("stale callback added watches: %+v", p.debug.watch.entries)
			}
			if p.debug.watch.input != "keep_draft" {
				t.Fatalf("watch input = %q, want %q", p.debug.watch.input, "keep_draft")
			}
			if got := recordedPerformedActions(logger); len(got) != 0 {
				t.Fatalf("stale callback logged performed actions: %v", got)
			}
		})
	}
}
