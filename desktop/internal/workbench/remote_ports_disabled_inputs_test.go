package workbench

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type blockingRemotePortsKernel struct {
	*remoteHostKernel
	mu            sync.Mutex
	parseGate     *blockingGate
	hostRuleGate  *blockingGate
	hostRuleErr   error
	parseCalls    atomic.Int32
	parseDone     atomic.Int32
	hostRuleCalls atomic.Int32
}

func (k *blockingRemotePortsKernel) RemoteParseForwardAddress(ctx context.Context, text string) (core.RemoteForwardAddress, error) {
	k.parseCalls.Add(1)
	defer k.parseDone.Add(1)
	k.mu.Lock()
	gate := k.parseGate
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.RemoteForwardAddress{}, err
		}
	}
	return k.remoteHostKernel.RemoteParseForwardAddress(ctx, text)
}

func (k *blockingRemotePortsKernel) RemoteStartHostForward(ctx context.Context, session string, rule core.RemoteHostForwardRule) (core.RemoteForward, bool, error) {
	k.hostRuleCalls.Add(1)
	k.mu.Lock()
	gate := k.hostRuleGate
	errOverride := k.hostRuleErr
	k.mu.Unlock()
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.RemoteForward{}, false, err
		}
	}
	if errOverride != nil {
		return core.RemoteForward{}, false, errOverride
	}
	return k.remoteHostKernel.RemoteStartHostForward(ctx, session, rule)
}

func TestRemotePortsAddFieldDisabledWhileAddingAndDisconnected(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	lang := h.app.language()
	p := h.openRemotePortsWindow(t, k)
	ports := &p.remote.ports

	bk := &blockingRemotePortsKernel{remoteHostKernel: k}
	h.app.kernel = bk

	addLabel := i18n.Shared(lang, "desktop.remote.ports.addLabel")
	addBtnLabel := i18n.Shared(lang, "desktop.remote.ports.add")

	addHit := h.pageHit(addLabel)
	h.sendClick(center(addHit.Bounds))
	if err := h.driver.Type("3000"); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	priorFocus := h.driver.Snapshot().Focused
	if priorFocus != addHit.ID {
		t.Fatalf("add field did not hold focus before submit: focused=%v want=%v", priorFocus, addHit.ID)
	}

	parseGate := newBlockingGate(t)
	defer parseGate.Release()
	bk.mu.Lock()
	bk.parseGate = parseGate
	bk.mu.Unlock()

	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	parseGate.AwaitStarted(t, "RemoteParseForwardAddress")
	pumpBusyFrame(t, h)

	if !ports.adding {
		t.Fatal("expected ports.adding=true while RemoteParseForwardAddress is blocked")
	}
	if hit := h.pageHit(addBtnLabel); !hit.Disabled {
		t.Fatalf("Add button should be disabled while adding: %+v", hit)
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, addLabel, priorFocus, ports.add.Text, "3000")

	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if got := bk.parseCalls.Load(); got != 1 {
		t.Fatalf("RemoteParseForwardAddress calls while adding = %d, want 1", got)
	}

	parseGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "add port finished", func() bool {
		return !ports.adding && len(ports.forwards) == 1 && len(ports.busy) == 0
	})
	pumpBusyFrame(t, h)
	if hit := h.pageHit(addLabel); hit.Disabled {
		t.Fatalf("add field stayed disabled after adding completed: %+v", hit)
	}
	if got := ports.add.Text(); got != "" {
		t.Fatalf("add field text after adding = %q, want empty", got)
	}

	// Disconnected state: add field and button must be disabled, and direct call must be ignored.
	h.app.post(func(*App) { p.remote.session = "" })
	pumpBusyFrame(t, h)
	if hit := h.pageHit(addBtnLabel); !hit.Disabled {
		t.Fatalf("Add button should be disabled while disconnected: %+v", hit)
	}
	assertClickedDisabledInputRejectsEdits(t, h, addLabel, ports.add.Text, "")

	h.app.post(func(a *App) {
		ports.add.SetText("4000")
		a.addRemotePort(p, surfaceButton)
	})
	pumpBusyFrame(t, h)
	if ports.adding {
		t.Fatal("addRemotePort started while disconnected")
	}
	if got := bk.parseCalls.Load(); got != 1 {
		t.Fatalf("RemoteParseForwardAddress calls while disconnected = %d, want 1", got)
	}

	// Session loss mid-adding: reset clears adding and drops stale parse callback.
	h.app.post(func(*App) {
		p.remote.session = "session-2"
		ports.add.SetText("5000")
	})
	pumpBusyFrame(t, h)
	staleGate := newBlockingGate(t)
	defer staleGate.Release()
	bk.mu.Lock()
	bk.parseGate = staleGate
	bk.mu.Unlock()
	h.app.post(func(a *App) { a.addRemotePort(p, surfaceButton) })
	pumpBusyFrame(t, h)
	staleGate.AwaitStarted(t, "stale RemoteParseForwardAddress")
	pumpBusyFrame(t, h)
	if !ports.adding {
		t.Fatal("expected ports.adding=true during second parse")
	}
	manualBefore := len(ports.manual)
	h.app.post(func(*App) {
		ports.reset()
		p.remote.session = "session-3"
	})
	pumpBusyFrame(t, h)
	if ports.adding {
		t.Fatal("ports.reset() did not clear ports.adding")
	}
	staleGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "stale RemoteParseForwardAddress return", func() bool {
		return bk.parseDone.Load() == 2
	})
	h.settle()
	if ports.adding {
		t.Fatal("stale parse callback re-entered adding state")
	}
	if got := len(ports.manual); got != manualBefore {
		t.Fatalf("stale parse callback mutated manual ports: got %d, want %d", got, manualBefore)
	}
}

func TestRemotePortRuleDialogDisabledInputsAndNoCloseWhileStarting(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	lang := h.app.language()
	k.set(func(k *remoteHostKernel) { k.ports.rules.allowReverse = true })
	p := h.openRemotePortsWindow(t, k)
	ports := &p.remote.ports

	bk := &blockingRemotePortsKernel{remoteHostKernel: k}
	h.app.kernel = bk

	draft := h.openRemotePortRule(t, p)

	kindLabel := i18n.Shared(lang, "desktop.remote.ports.ruleKind")
	listenLabel := i18n.Shared(lang, "desktop.remote.ports.ruleListen")
	targetLabel := i18n.Shared(lang, "desktop.remote.ports.ruleTarget")
	allLabel := i18n.Shared(lang, "desktop.remote.ports.ruleAllInterfaces")
	cancelLabel := i18n.Shared(lang, "desktop.remote.ports.ruleCancel")
	submitLabel := i18n.Shared(lang, "desktop.remote.ports.ruleSubmit")
	confirmLabel := i18n.Shared(lang, "desktop.remote.ports.ruleConfirm")

	listenHit := h.pageHit(listenLabel)
	h.sendClick(center(listenHit.Bounds))
	if err := h.driver.Type("15432"); err != nil {
		t.Fatal(err)
	}
	targetHit := h.pageHit(targetLabel)
	h.sendClick(center(targetHit.Bounds))
	if err := h.driver.Type("127.0.0.1:5432"); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	priorFocus := h.driver.Snapshot().Focused
	if priorFocus != targetHit.ID {
		t.Fatalf("target field did not hold focus before submit: focused=%v want=%v", priorFocus, targetHit.ID)
	}

	assertRuleControlsDisabled := func(phase string, want bool) {
		t.Helper()
		for _, label := range []string{kindLabel, allLabel, cancelLabel, submitLabel} {
			hit, ok := h.popupHitEntry(label)
			if !ok {
				t.Fatalf("%s: missing control %q", phase, label)
			}
			if hit.Disabled != want {
				t.Fatalf("%s: %q disabled=%v, want %v (%+v)", phase, label, hit.Disabled, want, hit)
			}
		}
	}

	// Phase A: RemoteParseForwardAddress in flight.
	parseGate := newBlockingGate(t)
	defer parseGate.Release()
	bk.mu.Lock()
	bk.parseGate = parseGate
	bk.mu.Unlock()

	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	parseGate.AwaitStarted(t, "rule RemoteParseForwardAddress")
	pumpBusyFrame(t, h)

	if !draft.starting {
		t.Fatal("expected draft.starting=true while parsing rule target")
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, targetLabel, priorFocus, draft.target.Text, "127.0.0.1:5432")
	assertClickedDisabledInputRejectsEdits(t, h, listenLabel, draft.listen.Text, "15432")
	assertRuleControlsDisabled("parse", true)

	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if ports.rule != draft || !ports.ruleOpen {
		t.Fatal("Escape closed Add Forwarding Rule dialog while parsing target")
	}
	h.sendClick(center(h.popupHit(cancelLabel)))
	pumpBusyFrame(t, h)
	if ports.rule != draft || !ports.ruleOpen {
		t.Fatal("Cancel click closed Add Forwarding Rule dialog while parsing target")
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if got := bk.parseCalls.Load(); got != 1 {
		t.Fatalf("parse calls while busy = %d, want 1", got)
	}

	// Phase B: RemoteStartHostForward in flight, then fail and verify recovery.
	hostRuleGate := newBlockingGate(t)
	defer hostRuleGate.Release()
	bk.mu.Lock()
	bk.hostRuleGate = hostRuleGate
	bk.hostRuleErr = remoteRuleError(core.CodeForwardHostPortInUse, "")
	bk.mu.Unlock()

	parseGate.Release()
	awaitValueWithin(t, h, 5*time.Second, hostRuleGate.started, "RemoteStartHostForward (fail)")
	pumpBusyFrame(t, h)

	if !draft.starting {
		t.Fatal("expected draft.starting=true while starting host rule")
	}
	assertClickedDisabledInputRejectsEdits(t, h, targetLabel, draft.target.Text, "127.0.0.1:5432")
	assertClickedDisabledInputRejectsEdits(t, h, listenLabel, draft.listen.Text, "15432")
	assertRuleControlsDisabled("start-fail", true)

	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if ports.rule != draft || !ports.ruleOpen {
		t.Fatal("Escape closed Add Forwarding Rule dialog while starting host rule")
	}

	hostRuleGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "host rule failure recovery", func() bool {
		return !draft.starting && draft.message != ""
	})
	pumpBusyFrame(t, h)

	if ports.rule != draft || !ports.ruleOpen {
		t.Fatal("dialog closed after failed host rule start")
	}
	if hit := h.pageHit(listenLabel); hit.Disabled {
		t.Fatalf("listen field stayed disabled after failure: %+v", hit)
	}
	if hit := h.pageHit(targetLabel); hit.Disabled {
		t.Fatalf("target field stayed disabled after failure: %+v", hit)
	}
	if hit, ok := h.popupHitEntry(cancelLabel); !ok || hit.Disabled {
		t.Fatalf("Cancel stayed disabled after failure: %+v ok=%v", hit, ok)
	}
	h.sendClick(center(h.pageHit(listenLabel).Bounds))
	if err := h.driver.Type("9"); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if got := draft.listen.Text(); got != "154329" {
		t.Fatalf("listen field did not accept typing after failure recovery: got %q, want %q", got, "154329")
	}
	h.sendClick(center(h.popupHit(cancelLabel)))
	pumpBusyFrame(t, h)
	if ports.rule != nil || ports.ruleOpen {
		t.Fatal("Cancel did not close Add Forwarding Rule dialog once idle")
	}

	// Phase C: confirm step busy, reentry, and disconnected guards.
	bk.mu.Lock()
	bk.parseGate = nil
	bk.hostRuleGate = nil
	bk.hostRuleErr = nil
	bk.mu.Unlock()

	draft = h.openRemotePortRule(t, p)
	h.clickLabeled(allLabel)
	h.settle()
	h.sendClick(center(h.pageHit(targetLabel).Bounds))
	if err := h.driver.Type("5432"); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	h.click(center(h.popupHit(submitLabel)))
	awaitStateWithin(t, h, 10*time.Second, "confirm-all dialog", func() bool {
		return !draft.starting && draft.confirm == remotePortRuleConfirmAll
	})
	pumpBusyFrame(t, h)

	beforeHostCalls := bk.hostRuleCalls.Load()
	savedSession := p.remote.session
	h.app.post(func(a *App) {
		p.remote.session = ""
		a.confirmRemotePortRule(p, surfaceButton)
	})
	pumpBusyFrame(t, h)
	if draft.confirm != remotePortRuleConfirmAll {
		t.Fatal("confirmRemotePortRule cleared confirm state while disconnected")
	}
	if got := bk.hostRuleCalls.Load(); got != beforeHostCalls {
		t.Fatalf("host rule calls while disconnected = %d, want %d", got, beforeHostCalls)
	}

	h.app.post(func(*App) { p.remote.session = savedSession })
	pumpBusyFrame(t, h)

	confirmGate := newBlockingGate(t)
	defer confirmGate.Release()
	bk.mu.Lock()
	bk.hostRuleGate = confirmGate
	bk.mu.Unlock()

	h.sendClick(center(h.popupHit(confirmLabel)))
	confirmGate.AwaitStarted(t, "RemoteStartHostForward (confirm)")
	pumpBusyFrame(t, h)

	if !draft.starting {
		t.Fatal("expected draft.starting=true after clicking Confirm")
	}
	if draft.confirm != remotePortRuleNoConfirm {
		t.Fatalf("expected confirm state cleared when confirmed start begins, got %v", draft.confirm)
	}
	assertClickedDisabledInputRejectsEdits(t, h, targetLabel, draft.target.Text, "5432")
	assertClickedDisabledInputRejectsEdits(t, h, listenLabel, draft.listen.Text, "")
	assertRuleControlsDisabled("confirm-start", true)
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	if ports.rule != draft || !ports.ruleOpen {
		t.Fatal("Escape closed Add Forwarding Rule dialog during confirmed start")
	}
	h.app.post(func(a *App) { a.startRemotePortRule(p) })
	pumpBusyFrame(t, h)
	if got := bk.hostRuleCalls.Load(); got != beforeHostCalls+1 {
		t.Fatalf("startRemotePortRule re-entered while starting: calls=%d want=%d", got, beforeHostCalls+1)
	}

	confirmGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "confirmed rule started", func() bool {
		return ports.rule == nil && len(ports.rules()) == 1
	})
}

func TestRemotePortsLocalAndConfirmDialogsDisabledWhileBusy(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	lang := h.app.language()
	p := h.openRemotePortsWindow(t, k,
		core.RemoteListeningPort{Address: "127.0.0.1", Port: 8080},
		core.RemoteListeningPort{Address: "10.0.0.5", Port: 9000},
	)
	ports := &p.remote.ports

	localLabel := i18n.Shared(lang, "desktop.remote.ports.localLabel")
	localApply := i18n.Shared(lang, "desktop.remote.ports.localApply")
	localCancel := i18n.Shared(lang, "desktop.remote.ports.localCancel")
	confirmForward := i18n.Shared(lang, "desktop.remote.ports.confirmForward")
	confirmCancel := i18n.Shared(lang, "desktop.remote.ports.confirmCancel")

	// Local port dialog: busy row and stoppingAll disable input and submit.
	h.app.post(func(a *App) {
		a.chooseRemoteLocalPort(p, remotePortKey{port: 8080}, surfaceContextMenu)
	})
	pumpBusyFrame(t, h)
	localHit := h.pageHit(localLabel)
	h.sendClick(center(localHit.Bounds))
	pumpBusyFrame(t, h)
	priorFocus := h.driver.Snapshot().Focused
	if priorFocus != localHit.ID {
		t.Fatalf("local port field did not gain focus: focused=%v want=%v", priorFocus, localHit.ID)
	}

	h.app.post(func(*App) {
		ports.setBusy(remotePortKey{port: 8080}, remotePortForwarding)
	})
	pumpBusyFrame(t, h)
	assertFocusedInputDisabledAndRejectsEdits(t, h, localLabel, priorFocus, ports.localField.Text, "8080")
	if hit, ok := h.popupHitEntry(localApply); !ok || !hit.Disabled {
		t.Fatalf("local Apply should be disabled while row is busy: %+v ok=%v", hit, ok)
	} else {
		h.sendClick(center(hit.Bounds))
		pumpBusyFrame(t, h)
	}
	h.app.post(func(a *App) {
		a.applyRemoteLocalPort(p)
	})
	pumpBusyFrame(t, h)
	if ports.local == nil || !ports.localOpen {
		t.Fatal("disabled Apply click or direct applyRemoteLocalPort closed local port dialog while row was busy")
	}
	if len(ports.localPorts) != 0 {
		t.Fatalf("localPorts mutated while row was busy: %+v", ports.localPorts)
	}

	h.app.post(func(*App) {
		ports.setBusy(remotePortKey{port: 8080}, 0)
		ports.stoppingAll = true
	})
	pumpBusyFrame(t, h)
	assertClickedDisabledInputRejectsEdits(t, h, localLabel, ports.localField.Text, "8080")
	if hit, ok := h.popupHitEntry(localApply); !ok || !hit.Disabled {
		t.Fatalf("local Apply should be disabled while stoppingAll: %+v ok=%v", hit, ok)
	}
	h.app.post(func(a *App) {
		a.applyRemoteLocalPort(p)
	})
	pumpBusyFrame(t, h)
	if ports.local == nil || !ports.localOpen {
		t.Fatal("applyRemoteLocalPort closed local port dialog while stoppingAll")
	}

	savedSession := p.remote.session
	h.app.post(func(*App) {
		ports.stoppingAll = false
		p.remote.session = ""
	})
	pumpBusyFrame(t, h)
	if hit, ok := h.popupHitEntry(localApply); !ok || !hit.Disabled {
		t.Fatalf("local Apply should be disabled while disconnected: %+v ok=%v", hit, ok)
	}
	h.app.post(func(a *App) {
		a.applyRemoteLocalPort(p)
	})
	pumpBusyFrame(t, h)
	if ports.local == nil || !ports.localOpen {
		t.Fatal("applyRemoteLocalPort closed local port dialog while disconnected")
	}

	h.app.post(func(*App) {
		p.remote.session = savedSession
	})
	pumpBusyFrame(t, h)
	if hit := h.pageHit(localLabel); hit.Disabled {
		t.Fatalf("local port field stayed disabled after busy cleared: %+v", hit)
	}
	if hit, ok := h.popupHitEntry(localApply); !ok || hit.Disabled {
		t.Fatalf("local Apply stayed disabled after busy cleared: %+v ok=%v", hit, ok)
	}
	h.sendClick(center(h.popupHit(localCancel)))
	pumpBusyFrame(t, h)
	if ports.local != nil || ports.localOpen {
		t.Fatal("local Cancel did not close local port dialog")
	}

	// Non-loopback confirm dialog: stoppingAll and disconnected disable Forward and block confirmRemotePort.
	key := remotePortKey{host: "10.0.0.5", port: 9000}
	h.app.post(func(*App) {
		ports.confirm, ports.confirmOpen = &remotePortConfirm{key: key, host: "10.0.0.5"}, true
		ports.stoppingAll = true
	})
	pumpBusyFrame(t, h)
	if hit, ok := h.popupHitEntry(confirmForward); !ok || !hit.Disabled {
		t.Fatalf("confirm Forward should be disabled while stoppingAll: %+v ok=%v", hit, ok)
	}
	h.app.post(func(a *App) {
		a.confirmRemotePort(p)
	})
	pumpBusyFrame(t, h)
	if ports.confirm == nil || !ports.confirmOpen {
		t.Fatal("confirmRemotePort consumed pending confirmation while stoppingAll")
	}

	h.app.post(func(*App) {
		ports.stoppingAll = false
		p.remote.session = ""
	})
	pumpBusyFrame(t, h)
	if hit, ok := h.popupHitEntry(confirmForward); !ok || !hit.Disabled {
		t.Fatalf("confirm Forward should be disabled while disconnected: %+v ok=%v", hit, ok)
	}
	h.app.post(func(a *App) {
		a.confirmRemotePort(p)
	})
	pumpBusyFrame(t, h)
	if ports.confirm == nil || !ports.confirmOpen {
		t.Fatal("confirmRemotePort consumed pending confirmation while disconnected")
	}

	h.app.post(func(*App) {
		p.remote.session = savedSession
	})
	pumpBusyFrame(t, h)
	if hit, ok := h.popupHitEntry(confirmForward); !ok || hit.Disabled {
		t.Fatalf("confirm Forward stayed disabled after busy/disconnect cleared: %+v ok=%v", hit, ok)
	}
	h.sendClick(center(h.popupHit(confirmCancel)))
	pumpBusyFrame(t, h)
	if ports.confirm != nil || ports.confirmOpen {
		t.Fatal("confirm Cancel did not close confirmation dialog")
	}
}

func TestRemotePortsResetClearsAddRefusedAndStoppingAllGuards(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	lang := h.app.language()
	p := h.openRemotePortsWindow(t, k,
		core.RemoteListeningPort{Address: "127.0.0.1", Port: 8080},
		core.RemoteListeningPort{Address: "127.0.0.1", Port: 9000},
	)
	ports := &p.remote.ports

	bk := &blockingRemotePortsKernel{remoteHostKernel: k}
	h.app.kernel = bk

	addLabel := i18n.Shared(lang, "desktop.remote.ports.addLabel")
	addBtnLabel := i18n.Shared(lang, "desktop.remote.ports.add")
	addInvalid := i18n.Shared(lang, "desktop.remote.ports.addInvalid")
	ruleAddLabel := i18n.Shared(lang, "desktop.remote.ports.ruleAdd")

	// (a) ports.reset() clears ports.addRefused so a stale refusal message does not linger after reset.
	h.app.post(func(a *App) {
		ports.add.SetText("not-a-port")
		a.addRemotePort(p, surfaceButton)
	})
	awaitStateWithin(t, h, 10*time.Second, "add port refusal", func() bool {
		return !ports.adding && ports.addRefused != ""
	})
	pumpBusyFrame(t, h)
	if !h.shows(addInvalid) {
		t.Fatalf("expected refusal message %q to be shown before reset", addInvalid)
	}
	savedSession := p.remote.session
	h.app.post(func(*App) {
		ports.reset()
		p.remote.session = ""
	})
	pumpBusyFrame(t, h)
	if ports.addRefused != "" {
		t.Fatalf("ports.reset() left addRefused=%q, want empty", ports.addRefused)
	}
	if h.shows(addInvalid) {
		t.Fatalf("stale refusal message %q remained visible after ports.reset()", addInvalid)
	}

	// Reconnect and wait for the first post-reset listing so readRemotePorts cannot race
	// forwardRemotePort and overwrite ports.forwards back to empty.
	h.app.post(func(*App) {
		p.remote.session = savedSession
		ports.add.SetText("")
	})
	pumpBusyFrame(t, h)
	awaitStateWithin(t, h, 10*time.Second, "reconnected first port reading", func() bool {
		return ports.listed || ports.readFailed != ""
	})
	if !ports.listed {
		t.Fatalf("reconnected port reading failed: %s", ports.readFailed)
	}
	h.app.post(func(a *App) {
		a.forwardRemotePort(p, remotePortKey{port: 8080}, "127.0.0.1", false, surfaceButton)
	})
	awaitStateWithin(t, h, 10*time.Second, "initial forward 8080", func() bool {
		return len(ports.forwards) == 1 && len(ports.busy) == 0
	})
	fwd := ports.forwards[0]
	pumpBusyFrame(t, h)

	// Focus the add field with a draft before stoppingAll begins.
	addHit := h.pageHit(addLabel)
	h.sendClick(center(addHit.Bounds))
	if err := h.driver.Type("3000"); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	priorFocus := h.driver.Snapshot().Focused
	if priorFocus != addHit.ID {
		t.Fatalf("add field did not hold focus before stoppingAll: focused=%v want=%v", priorFocus, addHit.ID)
	}

	// Snapshot kernel counters before activating stoppingAll.
	k.mu.Lock()
	startsBefore := len(k.ports.starts)
	stopsBefore := len(k.ports.stops)
	k.mu.Unlock()
	parsesBefore := bk.parseCalls.Load()

	// (b) stoppingAll disables add / add-rule controls and blocks mutating handlers.
	h.app.post(func(*App) { ports.stoppingAll = true })
	pumpBusyFrame(t, h)

	assertFocusedInputDisabledAndRejectsEdits(t, h, addLabel, priorFocus, ports.add.Text, "3000")
	if hit := h.pageHit(addBtnLabel); !hit.Disabled {
		t.Fatalf("Add button should be disabled while stoppingAll: %+v", hit)
	}
	if hit := h.pageHit(ruleAddLabel); !hit.Disabled {
		t.Fatalf("Add Forwarding Rule button should be disabled while stoppingAll: %+v", hit)
	}

	h.app.post(func(a *App) {
		a.addRemotePort(p, surfaceButton)
		a.forwardRemotePort(p, remotePortKey{port: 9000}, "127.0.0.1", false, surfaceButton)
		a.chooseRemoteLocalPort(p, remotePortKey{port: 9000}, surfaceContextMenu)
		a.moveRemotePort(p, remotePortKey{port: 8080}, fwd, 18080)
		a.stopRemotePort(p, remotePortKey{port: 8080}, fwd.ID, surfaceButton)
		a.openRemotePortRule(p, nil, surfaceToolbar)
	})
	pumpBusyFrame(t, h)

	if ports.adding {
		t.Fatal("addRemotePort started while stoppingAll")
	}
	if ports.busy[remotePortKey{port: 9000}] != 0 || ports.busy[remotePortKey{port: 8080}] != 0 {
		t.Fatalf("busy map mutated while stoppingAll: %+v", ports.busy)
	}
	if ports.local != nil || ports.localOpen {
		t.Fatal("chooseRemoteLocalPort opened local port dialog while stoppingAll")
	}
	if ports.rule != nil || ports.ruleOpen {
		t.Fatal("openRemotePortRule opened forwarding rule dialog while stoppingAll")
	}
	if got := bk.parseCalls.Load(); got != parsesBefore {
		t.Fatalf("RemoteParseForwardAddress calls while stoppingAll = %d, want %d", got, parsesBefore)
	}
	k.mu.Lock()
	startsAfter := len(k.ports.starts)
	stopsAfter := len(k.ports.stops)
	k.mu.Unlock()
	if startsAfter != startsBefore {
		t.Fatalf("RemoteStartForward calls while stoppingAll = %d, want %d", startsAfter, startsBefore)
	}
	if stopsAfter != stopsBefore {
		t.Fatalf("RemoteStopForward calls while stoppingAll = %d, want %d", stopsAfter, stopsBefore)
	}

	// Clearing stoppingAll re-enables the controls and keeps the unsent draft.
	h.app.post(func(*App) { ports.stoppingAll = false })
	pumpBusyFrame(t, h)
	if hit := h.pageHit(addLabel); hit.Disabled {
		t.Fatalf("add field stayed disabled after stoppingAll cleared: %+v", hit)
	}
	if hit := h.pageHit(addBtnLabel); hit.Disabled {
		t.Fatalf("Add button stayed disabled after stoppingAll cleared: %+v", hit)
	}
	if hit := h.pageHit(ruleAddLabel); hit.Disabled {
		t.Fatalf("Add Forwarding Rule button stayed disabled after stoppingAll cleared: %+v", hit)
	}
	if got := ports.add.Text(); got != "3000" {
		t.Fatalf("add field draft changed across stoppingAll disable/re-enable: got %q, want %q", got, "3000")
	}
}
