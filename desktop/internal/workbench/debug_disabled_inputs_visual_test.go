//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func newVisualDebugHarness(t *testing.T, opt Options, look visualDialogLook) (*harness, *headless.Session) {
	t.Helper()
	opt.Languages = []string{look.language}
	if err := opt.Store.Save(settingsFile, settings{
		Theme:           themeChoice(look.theme),
		Language:        look.language,
		DisableAutoSave: true,
	}); err != nil {
		t.Fatal(err)
	}
	var session *headless.Session
	h := newHarnessWithDriver(t, opt, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1200, 760
		var err error
		session, err = headless.Open(config, nil, headless.Options{Scale: 1})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	return h, session
}

// TestVisualDebugDisabledInputs captures paired idle and busy screenshots for the Debug tool
// window's inline variable editor, memory address toolbar, and attach host/port + adapter picker
// in both dark zh-Hans and light en.
func TestVisualDebugDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("debug-variable-edit-"+look.theme, func(t *testing.T) {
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

			kernel := &blockingDebugKernel{Kernel: h.app.kernel}
			h.app.kernel = kernel
			row := findDebugVariable(p.debug.vars.scopes[0].container.nodes, "count")
			if row == nil {
				t.Fatal("count variable not found")
			}
			h.rightClickNamed(debugVariableLabel(row))
			h.click(center(h.popupHit(h.shared("native.setValue"))))
			h.settle()
			if err := h.driver.Type("99"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			gate := newBlockingGate(t)
			defer gate.Release()
			captureDialogPair(t, out, "debug-variable-edit", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.setVarGate = gate
				kernel.mu.Unlock()
				if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
				gate.AwaitStarted(t, "SetDebugVariable")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				awaitStateWithin(t, h, 10*time.Second, "variable write finished", func() bool {
					return !row.writing && p.debug.vars.edit.node == nil
				})
			})
		})

		t.Run("debug-memory-address-"+look.theme, func(t *testing.T) {
			opt := debugFixtureOptions(t, debugFixtureManifest)
			h, session := newVisualDebugHarness(t, opt, look)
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
			defer releaseLaunchedDebug(h, p)

			p.debug.section = debugSectionMemory
			h.app.invalidator.Invalidate()
			awaitStateWithin(t, h, 20*time.Second, "initial memory load", func() bool {
				return !p.debug.memory.loading && len(p.debug.memory.bytes) == 4 && p.debug.memory.base == "0x1000"
			})
			h.settle()

			kernel := &blockingDebugKernel{Kernel: h.app.kernel}
			h.app.kernel = kernel
			gate := newBlockingGate(t)
			defer gate.Release()
			captureDialogPair(t, out, "debug-memory-address", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.readMemGate = gate
				kernel.mu.Unlock()
				addrHit := h.pageHit(h.shared("desktop.debug.memoryAddress"))
				h.sendClick(center(addrHit.Bounds))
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
			}, func() {
				gate.Release()
				awaitStateWithin(t, h, 20*time.Second, "memory reload finished", func() bool {
					return !p.debug.memory.loading
				})
			})
		})

		t.Run("debug-attach-form-"+look.theme, func(t *testing.T) {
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
				a.debugAttach.host.SetText("debug.example.test")
				a.debugAttach.port.SetText("9000")
			})
			pumpBusyFrame(t, h)

			captureDialogPair(t, out, "debug-attach-form", look.theme, session, func() {
				h.app.post(func(*App) { p.debug.preparing = true })
				pumpBusyFrame(t, h)
			}, func() {
				h.app.post(func(*App) { p.debug.preparing = false })
				pumpBusyFrame(t, h)
			})
		})
	}
}
