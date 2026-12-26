package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

type gatedBuiltinHoverKernel struct {
	*testKernel
	mu       sync.Mutex
	calls    int
	started  chan struct{}
	release  chan struct{}
	canceled chan struct{}
	result   *core.PluginSemanticHover
	hasRes   bool
	err      error
	fn       func(context.Context, core.LspBuiltinHoverRequest) (*core.PluginSemanticHover, error)
}

func (k *gatedBuiltinHoverKernel) BuiltinHover(ctx context.Context, request core.LspBuiltinHoverRequest) (*core.PluginSemanticHover, error) {
	k.mu.Lock()
	k.calls++
	fn := k.fn
	started, release, canceled := k.started, k.release, k.canceled
	result, hasRes, err := k.result, k.hasRes, k.err
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, request)
	}
	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			if canceled != nil {
				select {
				case canceled <- struct{}{}:
				default:
				}
			}
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	if hasRes {
		return result, nil
	}
	return k.testKernel.BuiltinHover(ctx, request)
}

func (k *gatedBuiltinHoverKernel) callCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.calls
}

type providerWithBuiltinHoverKernel struct {
	*completionProviderKernel
	mu           sync.Mutex
	builtinCalls int
}

func (k *providerWithBuiltinHoverKernel) BuiltinHover(ctx context.Context, request core.LspBuiltinHoverRequest) (*core.PluginSemanticHover, error) {
	k.mu.Lock()
	k.builtinCalls++
	k.mu.Unlock()
	return k.completionProviderKernel.BuiltinHover(ctx, request)
}

func (k *providerWithBuiltinHoverKernel) builtinCallCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.builtinCalls
}

func TestBuiltinHoverManualFallbackShowsIdentifierAndDismissesWithEscape(t *testing.T) {
	for _, tc := range []struct {
		name      string
		language  string
		source    string
		line      int
		col       int
		wantStart int
		wantEnd   int
	}{
		{
			name:      "en-US",
			language:  "en-US",
			source:    "struct RocketShip {}\nfunc launch(ship: RocketShip) {}\n",
			line:      1,
			col:       22,
			wantStart: 18,
			wantEnd:   28,
		},
		{
			name:      "zh-Hans",
			language:  "zh-Hans",
			source:    "struct RocketShip {}\nfunc launch(ship: RocketShip) {}\n",
			line:      1,
			col:       22,
			wantStart: 18,
			wantEnd:   28,
		},
		{
			name:      "utf16-surrogate",
			language:  "en-US",
			source:    "struct RocketShip {}\n// 🚀 RocketShip\n",
			line:      1,
			col:       10,
			wantStart: 6,
			wantEnd:   16,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{tc.language})
			h.open(t.TempDir())
			p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", tc.source)
			d.languageID = "swift"
			h.settle()
			d.view.GoToNavigation(tc.line, tc.col, false)
			h.redraw()

			if err := h.driver.Key(gfx.KeyF1, 0); err != nil {
				t.Fatalf("press F1: %v", err)
			}
			awaitStateWithin(t, h, 3*time.Second, "built-in hover popup", func() bool {
				hover := h.app.semantics.hover
				return hover.open && hover.page != nil && strings.Contains(hover.page.label, "RocketShip")
			})
			hover := h.app.semantics.hover
			if hover.contents != "`RocketShip`" {
				t.Fatalf("hover contents = %q, want %q", hover.contents, "`RocketShip`")
			}
			if hover.start != tc.wantStart || hover.end != tc.wantEnd {
				t.Fatalf("hover span = %d..%d, want %d..%d", hover.start, hover.end, tc.wantStart, tc.wantEnd)
			}
			if hover.fromPointer {
				t.Fatal("manual F1 hover should not be marked fromPointer")
			}
			if h.app.project != p || hover.page == nil || !strings.Contains(hover.page.label, "RocketShip") || !h.shows("RocketShip") {
				t.Fatalf("hover popup did not render RocketShip: page=%v labels=%v", hover.page, h.driver.Snapshot().Labels)
			}
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatalf("press Escape: %v", err)
			}
			if h.app.semantics.hover.open {
				t.Fatal("Escape did not close built-in hover popup")
			}
		})
	}
}

func TestBuiltinHoverWorksWithoutPluginServiceInScratchAndReadOnlyTabs(t *testing.T) {
	t.Run("scratch tab", func(t *testing.T) {
		kernel := &gatedBuiltinHoverKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		if h.app.plugins != nil {
			t.Fatal("expected nil plugin service in default workbench harness")
		}
		p, d := openSyncDocumentText(t, h, h.app.project.root, "scratch.txt", "class WidgetBox {}\nlet w = WidgetBox\n")
		d.path = ""
		d.name = "scratch.txt"
		d.scratch = true
		d.languageID = "plaintext"
		h.settle()
		d.view.GoToNavigation(1, 12, false)
		h.redraw()

		if err := h.driver.Key(gfx.KeyF1, 0); err != nil {
			t.Fatalf("press F1: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "scratch built-in hover popup", func() bool {
			return h.app.semantics.hover.open
		})
		if got := kernel.callCount(); got != 1 {
			t.Fatalf("BuiltinHover calls = %d, want 1", got)
		}
		if h.app.project != p || h.app.semantics.hover.contents != "`WidgetBox`" {
			t.Fatalf("scratch hover = %q, want `WidgetBox`", h.app.semantics.hover.contents)
		}
	})

	t.Run("read-only tab", func(t *testing.T) {
		kernel := &gatedBuiltinHoverKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "readonly.swift", "struct ShieldWall {}\n")
		d.languageID = "swift"
		d.view.SetReadOnly(true)
		h.settle()
		d.view.GoToNavigation(0, 10, false)
		h.redraw()

		if err := h.driver.Key(gfx.KeyF1, 0); err != nil {
			t.Fatalf("press F1 on read-only tab: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "read-only built-in hover popup", func() bool {
			return h.app.semantics.hover.open
		})
		if kernel.callCount() != 1 || h.app.semantics.hover.contents != "`ShieldWall`" {
			t.Fatalf("read-only hover calls=%d contents=%q", kernel.callCount(), h.app.semantics.hover.contents)
		}
	})

	t.Run("keyword and whitespace stay closed", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			col  int
		}{
			{"keyword", 2},
			{"whitespace", 20},
		} {
			t.Run(tc.name, func(t *testing.T) {
				kernel := &gatedBuiltinHoverKernel{testKernel: &testKernel{Client: core.NewClient()}}
				h := newHarness(t, kernel)
				h.open(t.TempDir())
				_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {  }\n")
				d.languageID = "swift"
				h.settle()
				d.view.GoToNavigation(0, tc.col, false)
				h.redraw()

				if err := h.driver.Key(gfx.KeyF1, 0); err != nil {
					t.Fatalf("press F1: %v", err)
				}
				awaitStateWithin(t, h, 3*time.Second, "built-in hover settled", func() bool {
					return kernel.callCount() == 1 && len(h.app.semantics.pending) == 0
				})
				if h.app.semantics.hover.open {
					t.Fatalf("hover opened unexpectedly for %s: %q", tc.name, h.app.semantics.hover.contents)
				}
			})
		}
	})
}

func TestBuiltinHoverDoesNotTriggerOnPointerDwell(t *testing.T) {
	t.Run("without plugin service", func(t *testing.T) {
		kernel := &gatedBuiltinHoverKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\n")
		d.languageID = "swift"
		h.app.semantics.hoverDelay = -1
		d.view.GoToNavigation(0, 10, false)
		h.settle()
		rect, ok := d.view.CaretRect()
		if !ok {
			t.Fatal("the view has no caret rect")
		}
		if err := h.driver.Move(rect.X+2, rect.Y+2); err != nil {
			t.Fatal(err)
		}
		awaitStateWithin(t, h, 3*time.Second, "pointer hover candidate fired without plugin service", func() bool {
			return h.app.semantics.candidate.active && h.app.semantics.candidate.cancel == nil
		})
		h.settle()
		if kernel.callCount() != 0 || h.app.semantics.hover.open {
			t.Fatalf("pointer dwell triggered built-in hover: calls=%d open=%v", kernel.callCount(), h.app.semantics.hover.open)
		}
	})

	t.Run("with plugin service but no server or hover provider", func(t *testing.T) {
		f, _ := newRegisteredProviderFixture(t, json.RawMessage(`{"completion":{"function":"fixture.complete"}}`))
		kernel := &gatedBuiltinHoverKernel{testKernel: &testKernel{Client: core.NewClient()}}
		f.h.app.kernel = kernel
		f.h.app.pluginServerMu.Lock()
		delete(f.h.app.pluginServerLanguages, f.d.languageID)
		f.h.app.pluginServerMu.Unlock()
		f.h.app.semantics.hoverDelay = -1
		f.d.view.GoToNavigation(0, 1, false)
		f.h.settle()
		rect, ok := f.d.view.CaretRect()
		if !ok {
			t.Fatal("the view has no caret rect")
		}
		if err := f.h.driver.Move(rect.X+2, rect.Y+2); err != nil {
			t.Fatal(err)
		}
		awaitStateWithin(t, f.h, 3*time.Second, "pointer hover candidate fired without hover provider", func() bool {
			return f.h.app.semantics.candidate.active && f.h.app.semantics.candidate.cancel == nil
		})
		f.h.settle()
		if kernel.callCount() != 0 || f.h.app.semantics.hover.open {
			t.Fatalf("pointer dwell triggered built-in hover: calls=%d open=%v", kernel.callCount(), f.h.app.semantics.hover.open)
		}
	})
}

func TestBuiltinHoverSkipsVirtualTablessLargeAndOverLimitDocuments(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*document)
	}{
		{"virtual", func(d *document) { d.virtual = true }},
		{"tabless", func(d *document) { d.tabless = true }},
		{"large", func(d *document) { d.large = true }},
		{"over limit", func(d *document) {
			big := strings.Repeat("a", maxBuiltinHoverBytes+1)
			d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), big, 0))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kernel := &gatedBuiltinHoverKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h := newHarness(t, kernel)
			h.open(t.TempDir())
			p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\n")
			tc.setup(d)
			if h.app.startBuiltinHover(p, d, 0, 10, gfx.Rect{}, true) {
				t.Fatalf("startBuiltinHover unexpectedly started for %s document", tc.name)
			}
			h.settle()
			if kernel.callCount() != 0 {
				t.Fatalf("BuiltinHover calls = %d for %s document, want 0", kernel.callCount(), tc.name)
			}
		})
	}
}

func TestBuiltinHoverYieldsToLanguageServerAndProvider(t *testing.T) {
	t.Run("active language server", func(t *testing.T) {
		f, base := newRegisteredProviderFixture(t, json.RawMessage(`{"hover":{"function":"fixture.complete"}}`))
		kernel := &providerWithBuiltinHoverKernel{completionProviderKernel: base}
		f.h.app.kernel = kernel
		f.d.view.GoToNavigation(0, 1, false)
		if err := f.h.driver.Key(gfx.KeyF1, 0); err != nil {
			t.Fatal(err)
		}
		f.waitForRequests(t, 1)
		f.deliver(t, "op-1", pluginMethodHover, hoverResult(t, "server hover"))
		awaitStateWithin(t, f.h, 3*time.Second, "server hover popup", func() bool {
			return f.h.app.semantics.hover.open && f.h.shows("server hover")
		})
		if got := kernel.builtinCallCount(); got != 0 {
			t.Fatalf("BuiltinHover called %d times with active server", got)
		}
	})

	t.Run("starting language server falls back only after discovery finds none", func(t *testing.T) {
		f := newSemanticFixture(t)
		kernel := &gatedBuiltinHoverKernel{testKernel: &testKernel{Client: core.NewClient()}}
		f.h.app.kernel = kernel
		if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "struct RocketShip {}\n", 0)) {
			t.Fatal("failed to update fixture text")
		}
		language := f.d.languageID
		preparation := beginCompletionLanguageDiscovery(f)
		f.d.view.GoToNavigation(0, 10, false)
		f.h.redraw()
		if err := f.h.driver.Key(gfx.KeyF1, 0); err != nil {
			t.Fatal(err)
		}
		f.h.settle()
		if got := kernel.callCount(); got != 0 {
			t.Fatalf("BuiltinHover called %d times while language server discovery was active", got)
		}
		f.h.app.finishPluginServerPreparation(preparation, language, "", "", nil, nil)
		awaitStateWithin(t, f.h, 3*time.Second, "built-in hover after discovery found no server", func() bool {
			return f.h.app.semantics.hover.open
		})
		if got := kernel.callCount(); got != 1 {
			t.Fatalf("BuiltinHover calls after discovery = %d, want 1", got)
		}
	})

	t.Run("registered plugin hover provider returning null", func(t *testing.T) {
		f, base := newRegisteredProviderFixture(t, json.RawMessage(`{"hover":{"function":"fixture.complete"}}`))
		kernel := &providerWithBuiltinHoverKernel{completionProviderKernel: base}
		f.h.app.kernel = kernel
		f.h.app.pluginServerMu.Lock()
		delete(f.h.app.pluginServerLanguages, f.d.languageID)
		f.h.app.pluginServerMu.Unlock()
		f.d.view.GoToNavigation(0, 1, false)
		if err := f.h.driver.Key(gfx.KeyF1, 0); err != nil {
			t.Fatal(err)
		}
		call := awaitValueWithin(t, f.h, 3*time.Second, base.requests, "hover provider request")
		base.replyValue(call, json.RawMessage(`null`))
		awaitStateWithin(t, f.h, 3*time.Second, "hover provider settled", func() bool {
			return len(f.h.app.semantics.pending) == 0
		})
		if f.h.app.semantics.hover.open {
			t.Fatal("hover opened when provider returned null")
		}
		if got := kernel.builtinCallCount(); got != 0 {
			t.Fatalf("BuiltinHover called %d times with registered hover provider", got)
		}
	})
}

func TestBuiltinHoverDropsStaleResultsAndCancelsInFlight(t *testing.T) {
	t.Run("caret moved before reply", func(t *testing.T) {
		kernel := &gatedBuiltinHoverKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			started:    make(chan struct{}, 1),
			release:    make(chan struct{}),
			hasRes:     true,
			result:     &core.PluginSemanticHover{Contents: "`RocketShip`", IsMarkdown: true},
		}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\nlet x = 1\n")
		d.view.GoToNavigation(0, 10, false)
		h.redraw()
		if err := h.driver.Key(gfx.KeyF1, 0); err != nil {
			t.Fatal(err)
		}
		released := false
		release := func() {
			if !released {
				released = true
				close(kernel.release)
			}
		}
		defer release()
		awaitValueWithin(t, h, 3*time.Second, kernel.started, "built-in hover started")
		d.view.GoToNavigation(1, 0, false)
		release()
		awaitStateWithin(t, h, 3*time.Second, "moved-caret hover settled", func() bool {
			return len(h.app.semantics.pending) == 0
		})
		if h.app.semantics.hover.open {
			t.Fatal("stale hover opened after caret moved")
		}
	})

	t.Run("document edited before reply", func(t *testing.T) {
		kernel := &gatedBuiltinHoverKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			started:    make(chan struct{}, 1),
			release:    make(chan struct{}),
			hasRes:     true,
			result:     &core.PluginSemanticHover{Contents: "`RocketShip`", IsMarkdown: true},
		}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\n")
		d.view.GoToNavigation(0, 10, false)
		h.redraw()
		if err := h.driver.Key(gfx.KeyF1, 0); err != nil {
			t.Fatal(err)
		}
		released := false
		release := func() {
			if !released {
				released = true
				close(kernel.release)
			}
		}
		defer release()
		awaitValueWithin(t, h, 3*time.Second, kernel.started, "built-in hover started")
		if !d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), "struct RocketShipX {}\n", 10)) {
			t.Fatal("failed to edit document while hover was pending")
		}
		release()
		awaitStateWithin(t, h, 3*time.Second, "edited hover settled", func() bool {
			return len(h.app.semantics.pending) == 0
		})
		if h.app.semantics.hover.open {
			t.Fatal("stale hover opened after document edit")
		}
	})

	t.Run("new request and project close cancel in-flight call", func(t *testing.T) {
		for _, mode := range []string{"replace", "close"} {
			t.Run(mode, func(t *testing.T) {
				started := make(chan struct{}, 2)
				canceled := make(chan struct{}, 1)
				kernel := &gatedBuiltinHoverKernel{
					testKernel: &testKernel{Client: core.NewClient()},
					fn: func(ctx context.Context, _ core.LspBuiltinHoverRequest) (*core.PluginSemanticHover, error) {
						select {
						case started <- struct{}{}:
						default:
						}
						<-ctx.Done()
						select {
						case canceled <- struct{}{}:
						default:
						}
						return nil, ctx.Err()
					},
				}
				h := newHarness(t, kernel)
				h.open(t.TempDir())
				p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\n")
				d.view.GoToNavigation(0, 10, false)
				h.redraw()
				if !h.app.startBuiltinHover(p, d, 0, 10, gfx.Rect{}, true) {
					t.Fatal("first startBuiltinHover failed")
				}
				awaitValueWithin(t, h, 3*time.Second, started, "first built-in hover started")
				if mode == "replace" {
					if !h.app.startBuiltinHover(p, d, 0, 10, gfx.Rect{}, true) {
						t.Fatal("second startBuiltinHover failed")
					}
					defer h.app.cancelSemanticKind(pluginSemanticHover)
				} else {
					h.app.closeProject()
				}
				awaitValueWithin(t, h, 3*time.Second, canceled, "in-flight built-in hover canceled")
			})
		}
	})
}

func TestBuiltinHoverLogsNonCancelErrorAndExemptsCancel(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantCount int
	}{
		{"canceled is exempt", context.Canceled, 0},
		{"deadline exceeded logs warning", context.DeadlineExceeded, 1},
		{"core failure logs warning", errors.New("boom"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := newBuildOptionLogRecorder()
			kernel := &gatedBuiltinHoverKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				err:        tc.err,
			}
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
				t.Fatal(err)
			}
			h := newHarnessWithOptions(t, Options{Kernel: kernel, Logs: recorder, Store: prefs})
			h.open(t.TempDir())
			_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\n")
			d.view.GoToNavigation(0, 10, false)
			h.redraw()
			if err := h.driver.Key(gfx.KeyF1, 0); err != nil {
				t.Fatal(err)
			}
			awaitStateWithin(t, h, 3*time.Second, "built-in hover error settled", func() bool {
				return len(h.app.semantics.pending) == 0
			})
			if h.app.semantics.hover.open {
				t.Fatal("failed hover left popup open")
			}
			if got := countPerformedAction(recorder, "editor.semantics.hover"); got != 1 {
				t.Fatalf("performed count for editor.semantics.hover = %d, want 1", got)
			}
			got := recorder.matching("app.background.operation_failed", "builtin_hover")
			if len(got) != tc.wantCount {
				t.Fatalf("logs for %v = %+v (len=%d), want %d", tc.err, got, len(got), tc.wantCount)
			}
		})
	}
}
