package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
)

type blockingExceptionKernel struct {
	Kernel
	mu    sync.Mutex
	gate  *blockingGate
	err   error
	calls atomic.Int32
}

func (k *blockingExceptionKernel) InspectDebug(ctx context.Context, request core.DebugInspectRequest) (core.DebugUpdate, error) {
	if request.Kind == "exceptionInfo" {
		k.calls.Add(1)
		k.mu.Lock()
		gate := k.gate
		err := k.err
		k.mu.Unlock()
		if gate != nil {
			if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
				return core.DebugUpdate{}, waitErr
			}
		}
		if err != nil {
			return core.DebugUpdate{}, err
		}
		return core.DebugUpdate{
			State: "paused",
			Events: []core.DebugEvent{{
				Type:        "operationCompleted",
				OperationID: request.OperationID,
				Result: &core.DebugOperationResult{
					Kind: "exceptionInfo",
					ExceptionInfo: &core.DebugExceptionInfo{
						ExceptionID: "RuntimeError",
						Description: "boom",
					},
				},
			}},
		}, nil
	}
	return k.Kernel.InspectDebug(ctx, request)
}

func findDebugWatchInputLabel(t *testing.T, h *harness) string {
	t.Helper()
	return i18n.SharedFormat(h.app.language(), "desktop.debug.evaluatePlaceholder", map[string]string{
		"evaluate": shortcuts.Keycaps(debugEvaluateChord),
		"watch":    shortcuts.Keycaps(debugAddWatchChord),
	})
}

func focusByTabFrom(t *testing.T, h *harness, anchorLabel, targetLabel string, mods gfx.Modifiers) gfx.Hit {
	t.Helper()
	anchor := h.pageHit(anchorLabel)
	h.sendClick(center(anchor.Bounds))
	target := h.pageHit(targetLabel)
	if h.driver.Snapshot().Focused == target.ID {
		return target
	}
	for range 30 {
		if err := h.driver.Key(gfx.KeyTab, mods); err != nil {
			t.Fatal(err)
		}
		if h.driver.Snapshot().Focused == target.ID {
			return target
		}
	}
	t.Fatalf("Tab (mods=%v) from %q did not reach %q (id=%v focusable=%v); last focused=%v", mods, anchorLabel, targetLabel, target.ID, target.Focusable, h.driver.Snapshot().Focused)
	return gfx.Hit{}
}

func confirmSelectByKeyboard(t *testing.T, h *harness, anchorLabel, targetLabel string, tabMods gfx.Modifiers, arrowKey gfx.Key) {
	t.Helper()
	focusByTabFrom(t, h, anchorLabel, targetLabel, tabMods)
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(arrowKey, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
}

func TestDebugMemoryPickersRespondToKeyboardConfirmation(t *testing.T) {
	h, p := setupPausedDebugMemorySession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	m := &p.debug.memory
	p.debug.section = debugSectionMemory
	h.app.invalidator.Invalidate()
	awaitStateWithin(t, h, 20*time.Second, "initial memory load", func() bool {
		return !m.loading && len(m.bytes) == 4 && m.base == "0x1000"
	})

	h.typeInto(h.shared("desktop.debug.memoryAddress"), func() { m.input = "" }, "8208")
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 20*time.Second, "memory at typed address", func() bool {
		return !m.loading && m.base == "0x2000" && len(m.bytes) == int(m.window.Request.Count)
	})
	h.settle()

	// Keyboard confirmation on memoryColumns arrives on a normal repaint frame.
	confirmSelectByKeyboard(t, h, h.shared("desktop.debug.memoryAddress"), h.shared("desktop.debug.memoryBytesPerRow"), 0, gfx.KeyDown)
	h.settle()
	if m.columns != 32 {
		t.Fatalf("memoryColumns after keyboard Enter = %d, want 32", m.columns)
	}
	if line := m.lines[0]; len(m.lines) != len(m.bytes)/32 || line.text[line.cell[0]:line.cell[1]] != "10" {
		t.Fatalf("rows=%d first line=%q marks=%v, want 32-byte layout", len(m.lines), line.text, line.cell)
	}

	// Keyboard confirmation on memoryRadix arrives on a normal repaint frame.
	confirmSelectByKeyboard(t, h, h.shared("desktop.debug.memoryAddress"), h.shared("desktop.debug.memoryRadix"), 0, gfx.KeyDown)
	h.settle()
	if m.radix != 10 {
		t.Fatalf("memoryRadix after keyboard Enter = %d, want 10", m.radix)
	}
	if line := m.lines[0]; strings.TrimSpace(line.text[line.cell[0]:line.cell[1]]) != "16" {
		t.Fatalf("first line mark = %q, want decimal byte 16", line.text[line.cell[0]:line.cell[1]])
	}
}

func TestDebugThreadPickerRespondsToKeyboardConfirmation(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 20*time.Second, "the adapter's threads", func() bool {
		return len(p.debug.threads) == 2 && p.debug.selectedThread == 7
	})
	h.settle()

	watchHit := findDebugWatchInputLabel(t, h)
	confirmSelectByKeyboard(t, h, watchHit, h.app.text.Debug.Threads, gfx.ModifierShift, gfx.KeyDown)
	awaitStateWithin(t, h, 10*time.Second, "keyboard thread selection", func() bool {
		return p.debug.selectedThread == 8 && len(p.debug.frames) == 2
	})
}

func TestDebugSessionPickerRespondsToKeyboardConfirmation(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.py")
	bPath := filepath.Join(root, "b.py")
	if err := os.WriteFile(aPath, []byte("a1\na2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte("b1\nb2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	h.app.reduceChrome(core.ToggleChrome(itemDebug))
	p := h.app.project
	h.app.openFileAtPosition(p, aPath, 0, 0)
	h.settle()

	bg := &debugSession{id: "bg", generation: 1}
	bg.adapter.Declaration.DisplayName = "Background"
	shown := &debugSession{id: "shown", generation: 1}
	shown.adapter.Declaration.DisplayName = "Shown"
	p.debug.generation = 1
	p.debug.loaded = true
	p.debug.adapters = []debugAdapter{bg.adapter}
	p.debug.addSession(bg)
	p.debug.addSession(shown)
	defer func() {
		p.debug.removeSession(shown)
		p.debug.removeSession(bg)
	}()

	h.app.post(func(a *App) {
		a.applyDebugUpdate(p, bg, core.DebugUpdate{
			State: "paused",
			Events: []core.DebugEvent{{
				Type: "operationCompleted",
				Result: &core.DebugOperationResult{
					Kind: "stackTrace",
					StackFrames: []core.DebugStackFrame{{
						ID: 1, Name: "bgFunc", SourcePath: bPath, Line: 2, Column: 1,
					}},
				},
			}},
		}, nil)
	})
	h.settle()

	watchHit := findDebugWatchInputLabel(t, h)
	confirmSelectByKeyboard(t, h, watchHit, h.shared("desktop.debug.session"), gfx.ModifierShift, gfx.KeyUp)
	awaitStateWithin(t, h, 10*time.Second, "keyboard session switch reveals background frame", func() bool {
		selected := p.selectedDocument(p.docs.group)
		return p.debug.activeSession() == bg && selected != nil && selected.path == bPath
	})
}

func TestDebugWatchEditCommitsOnTabBlur(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	p.debug.watch.input = "count"
	h.app.addDebugWatch(p, surfaceShortcut)
	awaitStateWithin(t, h, 20*time.Second, "initial watch value", func() bool {
		return len(p.debug.watch.entries) == 1 && p.debug.watch.entries[0].value == "42"
	})
	p.debug.section = debugSectionThreads
	h.app.invalidator.Invalidate()
	h.settle()

	row, ok := h.findPageHit("count")
	if !ok {
		t.Fatal("watch row count not shown")
	}
	at := center(row.Bounds)
	if err := h.driver.DoubleClick(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.settle()
	if !p.debug.watch.editOpen || !p.debug.watch.editFocused {
		t.Fatalf("watch edit not focused after double-click: open=%v focused=%v", p.debug.watch.editOpen, p.debug.watch.editFocused)
	}
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("missing"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 10*time.Second, "Tab blur commits edited watch", func() bool {
		e := p.debug.watch.entries[0]
		return !p.debug.watch.editOpen && e.expression == "missing" && e.failure != ""
	})
}

func TestDebugStartAndRerunGuardedWhilePreparingOrRemotePending(t *testing.T) {
	h := debugPluginHarness(t, "dev.lithe.test.debug-attach", debugAttachManifest, true)
	root, _ := fixtureWorkspace(t)
	h.open(root)
	h.app.reduceChrome(core.ToggleChrome(itemDebug))
	for range 4 {
		h.settle()
	}
	p := h.app.project
	rerunCalls := 0
	p.debug.rerun = func() { rerunCalls++ }
	h.app.debugAttach.host.SetText("debug.example.test")
	h.app.debugAttach.port.SetText("9000")

	startLabel := h.app.text.Debug.Start
	rerunLabel := i18n.Shared(h.app.language(), "native.rerun")

	// While preparing, both buttons are disabled and direct calls are no-ops.
	h.app.post(func(*App) { p.debug.preparing = true })
	pumpBusyFrame(t, h)
	if hit := h.pageHit(startLabel); !hit.Disabled {
		t.Fatalf("start button should be disabled while preparing: %+v", hit)
	}
	if hit := h.pageHit(rerunLabel); !hit.Disabled {
		t.Fatalf("rerun button should be disabled while preparing: %+v", hit)
	}
	h.app.post(func(a *App) {
		a.startDebug(p)
		a.rerunDebug(p)
	})
	pumpBusyFrame(t, h)
	if p.debug.remote != nil || p.debug.activeSession() != nil || rerunCalls != 0 {
		t.Fatalf("preparing guard bypassed: remote=%v session=%v rerunCalls=%d", p.debug.remote, p.debug.activeSession(), rerunCalls)
	}

	// While a remote attach confirmation is pending, both buttons stay disabled and direct calls cannot clear remote.
	h.app.post(func(*App) { p.debug.preparing = false })
	pumpBusyFrame(t, h)
	h.clickNamed(startLabel)
	awaitRemotePrompt(t, h, p)
	pumpBusyFrame(t, h)
	prompt := p.debug.remote
	if hit := h.pageHit(startLabel); !hit.Disabled {
		t.Fatalf("start button should be disabled while remote confirmation is open: %+v", hit)
	}
	if hit := h.pageHit(rerunLabel); !hit.Disabled {
		t.Fatalf("rerun button should be disabled while remote confirmation is open: %+v", hit)
	}
	h.app.post(func(a *App) {
		a.startDebug(p)
		a.rerunDebug(p)
	})
	pumpBusyFrame(t, h)
	if p.debug.remote != prompt || p.debug.activeSession() != nil || rerunCalls != 0 {
		t.Fatalf("remote guard bypassed: remote=%p want=%p session=%v rerunCalls=%d", p.debug.remote, prompt, p.debug.activeSession(), rerunCalls)
	}

	h.clickNamed(h.app.text.Debug.RemoteCancel)
	awaitStateWithin(t, h, 10*time.Second, "remote prompt cancelled", func() bool {
		return p.debug.remote == nil
	})
	pumpBusyFrame(t, h)
	if hit := h.pageHit(startLabel); hit.Disabled {
		t.Fatalf("start button stayed disabled after cancel: %+v", hit)
	}
	if hit := h.pageHit(rerunLabel); hit.Disabled {
		t.Fatalf("rerun button stayed disabled after cancel: %+v", hit)
	}
}

func TestDebugExceptionInfoDisablesWhileInFlightAndResets(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(*App) {
		if p.debug.capabilities == nil {
			p.debug.capabilities = &core.DebugCapabilities{}
		}
		p.debug.capabilities.SupportsExceptionInfoRequest = true
		p.debug.section = debugSectionThreads
	})
	h.settle()

	kernel := &blockingExceptionKernel{Kernel: h.app.kernel}
	h.app.kernel = kernel
	label := h.shared("desktop.debug.exceptionInfo")

	// Phase 1: in-flight disables button and ignores reentry; failure resets loading and preserves error text.
	failGate := newBlockingGate(t)
	defer failGate.Release()
	kernel.mu.Lock()
	kernel.gate = failGate
	kernel.err = errors.New("exception info refused")
	kernel.mu.Unlock()

	h.sendClick(center(h.pageHit(label).Bounds))
	failGate.AwaitStarted(t, "failing exceptionInfo")
	pumpBusyFrame(t, h)
	if hit := h.pageHit(label); !hit.Disabled {
		t.Fatalf("exception info button should be disabled while in flight: %+v", hit)
	}
	h.app.post(func(a *App) { a.requestExceptionInfo(p) })
	pumpBusyFrame(t, h)
	if got := kernel.calls.Load(); got != 1 {
		t.Fatalf("exceptionInfo calls while in flight = %d, want 1", got)
	}
	failGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "exception info failure resets state", func() bool {
		return p.debug.vars.failure == "exception info refused"
	})
	pumpBusyFrame(t, h)
	if hit := h.pageHit(label); hit.Disabled {
		t.Fatalf("exception info button stayed disabled after failure: %+v", hit)
	}

	// Phase 2: frame switch resets loading even while the prior request is still blocked.
	frameGate := newBlockingGate(t)
	defer frameGate.Release()
	kernel.mu.Lock()
	kernel.gate = frameGate
	kernel.err = nil
	kernel.mu.Unlock()

	h.sendClick(center(h.pageHit(label).Bounds))
	frameGate.AwaitStarted(t, "frame-switch exceptionInfo")
	pumpBusyFrame(t, h)
	if hit := h.pageHit(label); !hit.Disabled {
		t.Fatalf("exception info button should be disabled while second request is blocked: %+v", hit)
	}
	h.app.post(func(a *App) { a.selectDebugFrame(p, 1) })
	awaitStateWithin(t, h, 10*time.Second, "frame switch selects frame 1", func() bool {
		return p.debug.vars.frame == 1
	})
	pumpBusyFrame(t, h)
	if hit := h.pageHit(label); hit.Disabled {
		t.Fatalf("exception info button stayed disabled after frame switch: %+v", hit)
	}
	frameGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "frame-switch scopes loaded", func() bool {
		return !p.debug.vars.loading
	})

	// Phase 3: success populates exception details and re-enables button.
	kernel.mu.Lock()
	kernel.gate = nil
	kernel.err = nil
	kernel.mu.Unlock()
	h.clickNamed(label)
	awaitStateWithin(t, h, 10*time.Second, "exception info populated", func() bool {
		return p.debug.exception != nil && p.debug.exception.ExceptionID == "RuntimeError"
	})
	h.settle()
	if !h.shows("RuntimeError") {
		t.Fatal("exception info ID not rendered after fetch")
	}
	if hit := h.pageHit(label); hit.Disabled {
		t.Fatalf("exception info button stayed disabled after success: %+v", hit)
	}
}

func TestDebugAdapterPickerKeyboardUpdatesStatusWithoutUnrelatedRedraw(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	d := &p.debug
	other := d.adapters[0]
	other.PluginID = "dev.lithe.test.other"
	other.Declaration.DisplayName = "Other Adapter"
	h.app.post(func(*App) {
		d.adapters = append(d.adapters, other)
	})
	h.settle()

	named := h.app.debugSessionLabel(d.activeSession()) + " · " + h.app.text.Debug.Paused
	if h.shows(named) {
		t.Fatalf("status unexpectedly repeated active adapter before switch: %q", named)
	}

	watchHit := findDebugWatchInputLabel(t, h)
	confirmSelectByKeyboard(t, h, watchHit, h.shared("desktop.debug.adapter"), gfx.ModifierShift, gfx.KeyDown)
	h.settle()
	if d.selectedAdapter != 1 {
		t.Fatalf("selectedAdapter = %d, want 1", d.selectedAdapter)
	}
	if !h.shows(named) {
		t.Fatalf("toolbar status %q did not appear immediately after keyboard adapter switch", named)
	}
}
