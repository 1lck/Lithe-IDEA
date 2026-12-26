//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteserver"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func openVisualRemotePortsHarness(t *testing.T, look visualDialogLook, allowReverse bool, listening ...core.RemoteListeningPort) (*harness, *remoteHostKernel, *project, *headless.Session) {
	t.Helper()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{
		Theme:           themeChoice(look.theme),
		Language:        look.language,
		DisableAutoSave: true,
	}); err != nil {
		t.Fatal(err)
	}
	var session *headless.Session
	kernel := &remoteHostKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernel.git.trust = map[string]string{remoteTestFolder: core.WorkspaceDistrusted}
	kernel.ports.listening = listening
	kernel.ports.rules.allowReverse = allowReverse
	h := newHarnessWithDriver(t, Options{
		Kernel:    kernel,
		Store:     prefs,
		Languages: []string{look.language},
	}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1200, 760
		var err error
		session, err = headless.Open(config, nil, headless.Options{Scale: 1})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	timers := &remoteTimers{}
	anchor := filepath.Join(t.TempDir(), remoteplaceholder.AnchorName)
	h.app.remoteBundle = func() (remoteserver.Bundle, error) {
		return remoteserver.Bundle{Version: "0.0.0-visual", Builds: []remoteserver.Build{{
			Target: "x86_64-unknown-linux-musl", Path: "/bundle/lithe-server", SHA256: strings.Repeat("0", 64),
		}}}, nil
	}
	h.app.remoteAnchor = func() (string, error) { return anchor, nil }
	h.app.remoteAfter = timers.start
	h.app.openRemote(surfaceMenu)
	h.settleChain()
	r := &h.app.remote
	r.selectNew()
	r.form.name.SetText("Build box")
	r.form.host.SetText(remoteTestHost)
	r.form.user.SetText("dev")
	h.app.saveRemote()
	h.settleChain()
	if r.err != "" || r.fieldErr.field != "" {
		t.Fatalf("saving the connection: %q %+v", r.err, r.fieldErr)
	}
	p := h.openRemoteTestProject(t)
	h.app.openToolWindow(itemPorts)
	h.redraw()
	ports := &p.remote.ports
	h.await("the Ports window's first reading", func() bool { return ports.listed || ports.readFailed != "" })
	if !ports.listed {
		t.Fatalf("reading the ports failed: %s", ports.readFailed)
	}
	h.settleChain()
	return h, kernel, p, session
}

// TestVisualRemotePortsDisabledInputs captures paired idle and busy states for the Ports tool
// window's Add Port field, Stop All Forwards state, the Add Forwarding Rule dialog, and the Change
// Local Port dialog in both dark zh-Hans and light en.
func TestVisualRemotePortsDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	listening := []core.RemoteListeningPort{
		{Address: "127.0.0.1", Port: 8080, PID: 41, Process: "node"},
		{Address: "127.0.0.1", Port: 5432, PID: 7, Process: "postgres"},
	}

	for _, look := range visualDialogLooks {
		t.Run("remote-ports-add-"+look.theme, func(t *testing.T) {
			h, kernel, p, session := openVisualRemotePortsHarness(t, look, false, listening...)
			lang := h.app.language()
			ports := &p.remote.ports
			bk := &blockingRemotePortsKernel{remoteHostKernel: kernel}
			h.app.kernel = bk

			h.app.post(func(*App) { ports.add.SetText("http://localhost:5173/app") })
			pumpBusyFrame(t, h)

			gate := newBlockingGate(t)
			defer gate.Release()
			captureDialogPair(t, out, "remote-ports-add", look.theme, session, func() {
				bk.mu.Lock()
				bk.parseGate = gate
				bk.mu.Unlock()
				h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.remote.ports.add")).Bounds))
				gate.AwaitStarted(t, "RemoteParseForwardAddress")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				awaitStateWithin(t, h, 10*time.Second, "add port finished", func() bool {
					return !ports.adding && len(ports.forwards) == 1 && len(ports.busy) == 0
				})
			})
		})

		t.Run("remote-ports-stopping-all-"+look.theme, func(t *testing.T) {
			h, _, p, session := openVisualRemotePortsHarness(t, look, false, listening...)
			ports := &p.remote.ports
			key := remotePortKey{port: 8080}
			h.app.post(func(a *App) {
				ports.add.SetText("http://localhost:5173/app")
				a.forwardRemotePort(p, key, "127.0.0.1", false, surfaceButton)
			})
			awaitStateWithin(t, h, 10*time.Second, "forward 8080 active", func() bool {
				return len(ports.forwards) == 1 && len(ports.busy) == 0
			})
			pumpBusyFrame(t, h)

			captureDialogPair(t, out, "remote-ports-stopping-all", look.theme, session, func() {
				h.app.post(func(*App) {
					ports.stoppingAll = true
					ports.setBusy(key, remotePortStopping)
				})
				pumpBusyFrame(t, h)
			}, func() {
				h.app.post(func(*App) {
					ports.stoppingAll = false
					ports.setBusy(key, 0)
				})
				pumpBusyFrame(t, h)
			})
		})

		t.Run("remote-port-rule-dialog-"+look.theme, func(t *testing.T) {
			h, kernel, p, session := openVisualRemotePortsHarness(t, look, true, listening...)
			lang := h.app.language()
			ports := &p.remote.ports
			bk := &blockingRemotePortsKernel{remoteHostKernel: kernel}
			h.app.kernel = bk

			draft := h.openRemotePortRule(t, p)
			h.app.post(func(*App) {
				draft.listen.SetText("15432")
				draft.target.SetText("127.0.0.1:5432")
			})
			pumpBusyFrame(t, h)

			gate := newBlockingGate(t)
			defer gate.Release()
			captureDialogPair(t, out, "remote-port-rule-dialog", look.theme, session, func() {
				bk.mu.Lock()
				bk.hostRuleGate = gate
				bk.mu.Unlock()
				h.sendClick(center(h.popupHit(i18n.Shared(lang, "desktop.remote.ports.ruleSubmit"))))
				awaitValueWithin(t, h, 5*time.Second, gate.started, "RemoteStartHostForward")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				awaitStateWithin(t, h, 10*time.Second, "host rule finished", func() bool {
					return ports.rule == nil && len(ports.rules()) == 1
				})
			})
		})

		t.Run("remote-ports-local-dialog-"+look.theme, func(t *testing.T) {
			h, _, p, session := openVisualRemotePortsHarness(t, look, false, listening...)
			ports := &p.remote.ports
			key := remotePortKey{port: 8080}

			h.app.post(func(a *App) {
				a.chooseRemoteLocalPort(p, key, surfaceContextMenu)
				ports.localField.SetText("18080")
			})
			pumpBusyFrame(t, h)

			captureDialogPair(t, out, "remote-ports-local-dialog", look.theme, session, func() {
				h.app.post(func(*App) { ports.setBusy(key, remotePortForwarding) })
				pumpBusyFrame(t, h)
			}, func() {
				h.app.post(func(*App) {
					ports.setBusy(key, 0)
					ports.local, ports.localOpen = nil, false
				})
				pumpBusyFrame(t, h)
			})
		})
	}
}
