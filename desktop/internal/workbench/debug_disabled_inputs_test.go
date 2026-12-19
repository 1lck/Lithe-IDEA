package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

type blockingDebugKernel struct {
	Kernel
	mu           sync.Mutex
	setVarGate   *blockingGate
	setVarErr    error
	setVarCalls  atomic.Int32
	readMemGate  *blockingGate
	readMemCalls atomic.Int32
}

func (k *blockingDebugKernel) SetDebugVariable(ctx context.Context, sessionID, operationID string, variablesReference int64, name, value string) (core.DebugUpdate, error) {
	k.setVarCalls.Add(1)
	k.mu.Lock()
	gate := k.setVarGate
	err := k.setVarErr
	k.mu.Unlock()
	if gate != nil {
		if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
			return core.DebugUpdate{}, waitErr
		}
	}
	if err != nil {
		return core.DebugUpdate{}, err
	}
	return k.Kernel.SetDebugVariable(ctx, sessionID, operationID, variablesReference, name, value)
}

func (k *blockingDebugKernel) InspectDebug(ctx context.Context, request core.DebugInspectRequest) (core.DebugUpdate, error) {
	if request.Kind == "readMemory" {
		k.readMemCalls.Add(1)
		k.mu.Lock()
		gate := k.readMemGate
		k.mu.Unlock()
		if gate != nil {
			if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
				return core.DebugUpdate{}, waitErr
			}
		}
	}
	return k.Kernel.InspectDebug(ctx, request)
}

func setupPausedDebugMemorySession(t *testing.T) (*harness, *project) {
	t.Helper()
	h := debugHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "tests", "debug_source.go")
	if err := os.WriteFile(source, []byte("package tests\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := openDebugPanel(t, h, root)
	h.app.openFileAtPosition(p, source, 2, 0)
	h.settle()
	pauseDebugFixture(t, h, p)
	return h, p
}

func TestDebugVariableEditDisabledFieldAndEscapeGuardWhileWriting(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	h.settle()

	kernel := &blockingDebugKernel{Kernel: h.app.kernel}
	h.app.kernel = kernel
	v := &p.debug.vars
	row := findDebugVariable(v.scopes[0].container.nodes, "count")
	if row == nil {
		t.Fatal("count variable not found")
	}

	h.clickNamed(debugVariableLabel(row))
	h.rightClickNamed(debugVariableLabel(row))
	h.click(center(h.popupHit(h.shared("native.setValue"))))
	h.settle()

	editLabel := h.app.text.Debug.EditValue
	setLabel := h.app.text.Debug.SetValue
	idleHit := h.pageHit(editLabel)
	if idleHit.Disabled {
		t.Fatalf("variable editor hit unexpectedly disabled while idle: %+v", idleHit)
	}
	priorFocus := h.driver.Snapshot().Focused
	if priorFocus != idleHit.ID {
		t.Fatalf("Set Value did not focus the editor: focused=%v want=%v", priorFocus, idleHit.ID)
	}

	gate := newBlockingGate(t)
	defer gate.Release()
	kernel.mu.Lock()
	kernel.setVarGate = gate
	kernel.mu.Unlock()

	if err := h.driver.Type("99"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	gate.AwaitStarted(t, "SetDebugVariable")
	pumpBusyFrame(t, h)

	if !row.writing {
		t.Fatal("expected row.writing=true while SetDebugVariable is blocked")
	}
	if hit := h.pageHit(setLabel); !hit.Disabled {
		t.Fatalf("Set button should be disabled while writing: %+v", hit)
	}
	assertDisabledControlRejectsEdits(t, h, editLabel, priorFocus, func() string {
		return v.edit.field.Text()
	}, "99")

	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if v.edit.node != row {
		t.Fatalf("Escape cleared inline variable editor while write was in flight: edit.node=%v", v.edit.node)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if got := kernel.setVarCalls.Load(); got != 1 {
		t.Fatalf("SetDebugVariable calls while writing = %d, want 1", got)
	}

	gate.Release()
	awaitStateWithin(t, h, 10*time.Second, "variable write completion", func() bool {
		return !row.writing && row.value == "99" && v.edit.node == nil
	})

	// Failure recovery: Escape must remain blocked during a failing write, then
	// discard the draft once the field returns to enabled state with the error shown.
	h.redraw()
	h.rightClickNamed(debugVariableLabel(row))
	h.click(center(h.popupHit(h.shared("native.setValue"))))
	h.settle()

	failGate := newBlockingGate(t)
	defer failGate.Release()
	kernel.mu.Lock()
	kernel.setVarGate = failGate
	kernel.setVarErr = errors.New("write refused")
	kernel.mu.Unlock()

	if err := h.driver.Type("100"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	failGate.AwaitStarted(t, "failing SetDebugVariable")
	pumpBusyFrame(t, h)

	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if v.edit.node != row {
		t.Fatalf("Escape cleared inline variable editor during failing in-flight write")
	}

	failGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "failing variable write completion", func() bool {
		return !row.writing && v.edit.failure != ""
	})
	pumpBusyFrame(t, h)

	recoveredHit := h.pageHit(editLabel)
	if recoveredHit.Disabled {
		t.Fatalf("variable editor remained disabled after failed write: %+v", recoveredHit)
	}
	h.sendClick(center(recoveredHit.Bounds))
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if v.edit.node != nil {
		t.Fatalf("Escape did not dismiss inline variable editor after write failed: edit.node=%v", v.edit.node)
	}
}

func TestDebugMemoryAddressFieldDisabledAndNoReentryWhileLoading(t *testing.T) {
	h, p := setupPausedDebugMemorySession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	h.settle()

	p.debug.section = debugSectionMemory
	h.app.invalidator.Invalidate()
	awaitStateWithin(t, h, 20*time.Second, "initial memory load", func() bool {
		return !p.debug.memory.loading && len(p.debug.memory.bytes) == 4 && p.debug.memory.base == "0x1000"
	})
	h.settle()

	addrLabel := h.shared("desktop.debug.memoryAddress")
	goLabel := h.shared("desktop.debug.memoryGoToAddress")
	currentLabel := h.app.text.Debug.Reload
	idleHit := h.pageHit(addrLabel)
	if idleHit.Disabled {
		t.Fatalf("memory address field unexpectedly disabled while idle: %+v", idleHit)
	}

	kernel := &blockingDebugKernel{Kernel: h.app.kernel}
	h.app.kernel = kernel
	gate := newBlockingGate(t)
	defer gate.Release()
	kernel.mu.Lock()
	kernel.readMemGate = gate
	kernel.mu.Unlock()

	h.sendClick(center(idleHit.Bounds))
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("0x1004"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	gate.AwaitStarted(t, "readMemory")
	pumpBusyFrame(t, h)

	if !p.debug.memory.loading {
		t.Fatal("expected p.debug.memory.loading=true while readMemory is blocked")
	}
	if hit := h.pageHit(goLabel); !hit.Disabled {
		t.Fatalf("memory go button should be disabled while loading: %+v", hit)
	}
	if hit := h.pageHit(currentLabel); !hit.Disabled {
		t.Fatalf("memory current-instruction button should be disabled while loading: %+v", hit)
	}
	beforeInput := p.debug.memory.input
	beforeCalls := kernel.readMemCalls.Load()
	assertDisabledControlRejectsEdits(t, h, addrLabel, idleHit.ID, func() string {
		return p.debug.memory.input
	}, beforeInput)

	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if got := kernel.readMemCalls.Load(); got != beforeCalls {
		t.Fatalf("readMemory calls while loading = %d, want %d", got, beforeCalls)
	}
	if got := p.debug.memory.input; got != beforeInput {
		t.Fatalf("memory input changed while loading: got %q, want %q", got, beforeInput)
	}

	gate.Release()
	awaitStateWithin(t, h, 20*time.Second, "memory reload completion", func() bool {
		return !p.debug.memory.loading
	})
	pumpBusyFrame(t, h)

	afterHit := h.pageHit(addrLabel)
	if afterHit.Disabled {
		t.Fatalf("memory address field stayed disabled after load completed: %+v", afterHit)
	}
	h.sendClick(center(afterHit.Bounds))
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("0x1008"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.debug.memory.input != "0x1008" {
		t.Fatalf("memory address field did not accept typing after load: got %q, want %q", p.debug.memory.input, "0x1008")
	}
}

func TestDebugAttachFormAndAdapterPickerDisabledWhilePreparingOrConfirmingRemote(t *testing.T) {
	h := debugPluginHarness(t, "dev.lithe.test.debug-attach", debugAttachManifest, true)
	root, _ := fixtureWorkspace(t)
	h.open(root)
	h.app.reduceChrome(core.ToggleChrome(itemDebug))
	for range 4 {
		h.settle()
	}
	p := h.app.project
	if p == nil || len(p.debug.adapters) != 1 || !debugAttachOnly(p.debug.adapters[0]) {
		t.Fatalf("adapters = %+v, want the attach-only adapter", p.debug.adapters)
	}

	hostLabel := h.app.text.Debug.AttachHost
	portLabel := h.app.text.Debug.AttachPort
	adapterLabel := h.shared("desktop.debug.adapter")

	for _, label := range []string{hostLabel, portLabel, adapterLabel} {
		if hit := h.pageHit(label); hit.Disabled {
			t.Fatalf("%q unexpectedly disabled while idle: %+v", label, hit)
		}
	}

	hostHit := h.pageHit(hostLabel)
	h.sendClick(center(hostHit.Bounds))
	if err := h.driver.Type("debug.example.test"); err != nil {
		t.Fatal(err)
	}
	portHit := h.pageHit(portLabel)
	h.sendClick(center(portHit.Bounds))
	if err := h.driver.Type("9000"); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if h.app.debugAttach.host.Text() != "debug.example.test" || h.app.debugAttach.port.Text() != "9000" {
		t.Fatalf("attach fields = %q:%q, want debug.example.test:9000", h.app.debugAttach.host.Text(), h.app.debugAttach.port.Text())
	}

	// Phase 1: preparing a debug start locks attach fields and adapter picker.
	h.app.post(func(*App) { p.debug.preparing = true })
	pumpBusyFrame(t, h)
	if hit := h.pageHit(adapterLabel); !hit.Disabled {
		t.Fatalf("adapter picker should be disabled while preparing: %+v", hit)
	}
	assertDisabledControlRejectsEdits(t, h, hostLabel, gfx.ID{}, func() string {
		return h.app.debugAttach.host.Text()
	}, "debug.example.test")
	assertDisabledControlRejectsEdits(t, h, portLabel, portHit.ID, func() string {
		return h.app.debugAttach.port.Text()
	}, "9000")

	h.app.post(func(*App) { p.debug.preparing = false })
	pumpBusyFrame(t, h)
	for _, label := range []string{hostLabel, portLabel, adapterLabel} {
		if hit := h.pageHit(label); hit.Disabled {
			t.Fatalf("%q remained disabled after preparing cleared: %+v", label, hit)
		}
	}

	// Phase 2: pending remote-attach confirmation locks attach fields and adapter picker.
	h.clickNamed(h.app.text.Debug.Start)
	awaitRemotePrompt(t, h, p)
	pumpBusyFrame(t, h)
	for _, label := range []string{hostLabel, portLabel, adapterLabel} {
		if hit := h.pageHit(label); !hit.Disabled {
			t.Fatalf("%q should be disabled while remote confirmation is open: %+v", label, hit)
		}
	}

	h.clickNamed(h.app.text.Debug.RemoteCancel)
	awaitStateWithin(t, h, 10*time.Second, "remote confirmation closed", func() bool {
		return p.debug.remote == nil
	})
	pumpBusyFrame(t, h)
	for _, label := range []string{hostLabel, portLabel, adapterLabel} {
		if hit := h.pageHit(label); hit.Disabled {
			t.Fatalf("%q remained disabled after cancelling remote confirmation: %+v", label, hit)
		}
	}

	afterHost := h.pageHit(hostLabel)
	h.sendClick(center(afterHost.Bounds))
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("other.example.test"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.debugAttach.host.Text() != "other.example.test" {
		t.Fatalf("attach host did not accept typing after cancel: got %q, want %q", h.app.debugAttach.host.Text(), "other.example.test")
	}
}
