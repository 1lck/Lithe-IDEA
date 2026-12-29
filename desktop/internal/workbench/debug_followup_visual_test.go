//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualDebugFollowupDisabledStates captures paired idle and disabled screenshots for the
// Debug toolbar's start/rerun controls while a remote attach prompt is pending and for the
// exception info fetch button while a request is in flight, in dark zh-Hans and light en.
func TestVisualDebugFollowupDisabledStates(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("debug-toolbar-remote-pending-"+look.theme, func(t *testing.T) {
			opt := debugPluginOptions(t, "dev.lithe.test.debug-attach", debugAttachManifest, true, &testKernel{Client: core.NewClient()}, look.theme)
			h, session := newVisualDebugHarness(t, opt, look)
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
			h.app.post(func(a *App) {
				p.debug.rerun = func() {}
				a.debugAttach.host.SetText("debug.example.test")
				a.debugAttach.port.SetText("9000")
			})
			pumpBusyFrame(t, h)

			captureDialogPair(t, out, "debug-toolbar-remote-pending", look.theme, session, func() {
				h.clickNamed(h.app.text.Debug.Start)
				awaitRemotePrompt(t, h, p)
				pumpBusyFrame(t, h)
			}, func() {
				h.clickNamed(h.app.text.Debug.RemoteCancel)
				awaitStateWithin(t, h, 10*time.Second, "remote prompt cancelled", func() bool {
					return p.debug.remote == nil
				})
				pumpBusyFrame(t, h)
			})
		})

		t.Run("debug-exception-info-loading-"+look.theme, func(t *testing.T) {
			opt := debugFixtureOptions(t, debugFixtureManifest)
			h, session := newVisualDebugHarness(t, opt, look)
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "tests", "debug_source.go"), []byte("package tests\n\nfunc main() {}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			p := openDebugPanel(t, h, root)
			h.clickNamed(h.app.text.Debug.Start)
			awaitStateWithin(t, h, 30*time.Second, "paused debuggee with variables", func() bool {
				v := &p.debug.vars
				return p.debug.state == "paused" && len(v.scopes) == 2 && v.scopes[0].container != nil && len(v.scopes[0].container.nodes) == 3
			})
			defer releaseLaunchedDebug(h, p)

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
			gate := newBlockingGate(t)
			defer gate.Release()
			label := h.shared("desktop.debug.exceptionInfo")

			captureDialogPair(t, out, "debug-exception-info-loading", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.gate = gate
				kernel.mu.Unlock()
				h.sendClick(center(h.pageHit(label).Bounds))
				gate.AwaitStarted(t, "exceptionInfo")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				awaitStateWithin(t, h, 10*time.Second, "exception info populated", func() bool {
					return p.debug.exception != nil && p.debug.exception.ExceptionID == "RuntimeError"
				})
				pumpBusyFrame(t, h)
			})
		})
	}
}
