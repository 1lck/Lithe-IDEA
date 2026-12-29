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
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

type gatedBuiltinKernel struct {
	*testKernel
	mu       sync.Mutex
	calls    int
	started  chan struct{}
	release  chan struct{}
	canceled chan struct{}
	result   []core.PluginSemanticCompletionItem
	err      error
	fn       func(context.Context, core.LspBuiltinCompletionRequest) ([]core.PluginSemanticCompletionItem, error)
}

func (k *gatedBuiltinKernel) BuiltinCompletions(ctx context.Context, request core.LspBuiltinCompletionRequest) ([]core.PluginSemanticCompletionItem, error) {
	k.mu.Lock()
	k.calls++
	fn := k.fn
	started, release, canceled := k.started, k.release, k.canceled
	result, err := k.result, k.err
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
	if result != nil {
		return result, nil
	}
	return k.testKernel.BuiltinCompletions(ctx, request)
}

func (k *gatedBuiltinKernel) callCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.calls
}

type providerWithBuiltinKernel struct {
	*completionProviderKernel
	mu           sync.Mutex
	builtinCalls int
}

func (k *providerWithBuiltinKernel) BuiltinCompletions(ctx context.Context, request core.LspBuiltinCompletionRequest) ([]core.PluginSemanticCompletionItem, error) {
	k.mu.Lock()
	k.builtinCalls++
	k.mu.Unlock()
	return k.completionProviderKernel.BuiltinCompletions(ctx, request)
}

func (k *providerWithBuiltinKernel) builtinCallCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.builtinCalls
}

func TestBuiltinCompletionManualFallbackAcceptsCurrentFileSymbol(t *testing.T) {
	for _, tc := range []struct {
		name     string
		language string
		source   string
		line     int
		col      int
		wantText string
		wantCol  int
	}{
		{
			name:     "en-US",
			language: "en-US",
			source:   "struct RocketShip {}\nlet rocketSpeed = Roc\n",
			line:     1,
			col:      21,
			wantText: "struct RocketShip {}\nlet rocketSpeed = RocketShip\n",
			wantCol:  28,
		},
		{
			name:     "zh-Hans",
			language: "zh-Hans",
			source:   "struct RocketShip {}\nlet rocketSpeed = Roc\n",
			line:     1,
			col:      21,
			wantText: "struct RocketShip {}\nlet rocketSpeed = RocketShip\n",
			wantCol:  28,
		},
		{
			name:     "utf16-surrogate-prefix",
			language: "en-US",
			source:   "struct RocketShip {}\n// 🚀 = Roc\n",
			line:     1,
			col:      11,
			wantText: "struct RocketShip {}\n// 🚀 = RocketShip\n",
			wantCol:  18,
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

			if err := h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
				t.Fatalf("press Ctrl+Space: %v", err)
			}
			awaitStateWithin(t, h, 3*time.Second, "built-in completion popup", func() bool {
				return h.app.semantics.completion.open
			})
			wantDetail := i18n.Shared(h.app.language(), "desktop.semantics.builtinCompletionDetail")
			var found *core.PluginSemanticCompletionItem
			for i := range h.app.semantics.completion.items {
				item := &h.app.semantics.completion.items[i]
				if item.Label == "RocketShip" {
					found = item
					break
				}
			}
			if found == nil {
				t.Fatalf("built-in completion items = %+v, want RocketShip", h.app.semantics.completion.items)
			}
			if found.Detail != wantDetail {
				t.Fatalf("detail = %q, want localized %q", found.Detail, wantDetail)
			}
			if h.app.project != p || !h.shows("RocketShip") || !h.shows(wantDetail) {
				t.Fatalf("completion popup did not render RocketShip and %q", wantDetail)
			}

			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatalf("accept completion: %v", err)
			}
			awaitStateWithin(t, h, 3*time.Second, "accepted built-in completion edit", func() bool {
				return d.view.TextSnapshot().String() == tc.wantText
			})
			if line, col := d.view.CaretUTF16(); line != tc.line || col != tc.wantCol {
				t.Fatalf("caret after accept = %d:%d, want %d:%d", line, col, tc.line, tc.wantCol)
			}
		})
	}
}

func TestBuiltinCompletionWorksWithoutPluginServiceAndInScratchTab(t *testing.T) {
	kernel := &gatedBuiltinKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.open(t.TempDir())
	if h.app.plugins != nil {
		t.Fatal("expected nil plugin service in default workbench harness")
	}
	p, d := openSyncDocumentText(t, h, h.app.project.root, "scratch.txt", "class WidgetBox {}\nlet w = Wid\n")
	d.path = ""
	d.name = "scratch.txt"
	d.scratch = true
	d.languageID = "plaintext"
	h.settle()
	d.view.GoToNavigation(1, 11, false)
	h.redraw()

	if err := h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
		t.Fatalf("press Ctrl+Space: %v", err)
	}
	awaitStateWithin(t, h, 3*time.Second, "scratch built-in completion popup", func() bool {
		return h.app.semantics.completion.open
	})
	if got := kernel.callCount(); got != 1 {
		t.Fatalf("BuiltinCompletions calls = %d, want 1", got)
	}
	if h.app.project != p || h.app.semantics.completion.items[0].Label != "WidgetBox" {
		t.Fatalf("scratch items = %+v, want WidgetBox", h.app.semantics.completion.items)
	}
}

func TestBuiltinCompletionDoesNotTriggerOnAutomaticTyping(t *testing.T) {
	kernel := &gatedBuiltinKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.open(t.TempDir())
	_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\nlet x = Ro\n")
	d.languageID = "swift"
	h.app.semantics.autoDelay = -1
	h.settle()
	d.view.GoToNavigation(1, 10, false)
	h.redraw()
	if err := h.driver.Type("c"); err != nil {
		t.Fatalf("type identifier char: %v", err)
	}
	h.settle()
	if kernel.callCount() != 0 || h.app.semantics.completion.open {
		t.Fatalf("automatic typing triggered built-in completion: calls=%d open=%v", kernel.callCount(), h.app.semantics.completion.open)
	}
}

func TestBuiltinCompletionYieldsToLanguageServerAndProvider(t *testing.T) {
	t.Run("active language server", func(t *testing.T) {
		f, base := newCompletionProviderFixture(t)
		kernel := &providerWithBuiltinKernel{completionProviderKernel: base}
		f.h.app.kernel = kernel
		f.d.view.GoToNavigation(0, 0, false)
		if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
			t.Fatal(err)
		}
		f.waitForRequests(t, 1)
		f.deliver(t, "op-1", pluginMethodCompletion, completionResult(t, core.PluginSemanticCompletionItem{Label: "serverItem"}))
		call := awaitValueWithin(t, f.h, 3*time.Second, base.requests, "provider completion request")
		base.reply(call)
		awaitStateWithin(t, f.h, 3*time.Second, "merged completion popup", func() bool {
			return f.h.app.semantics.completion.open && f.h.shows("serverItem")
		})
		if got := kernel.builtinCallCount(); got != 0 {
			t.Fatalf("BuiltinCompletions called %d times with active server", got)
		}
	})

	t.Run("starting language server falls back only after discovery finds none", func(t *testing.T) {
		f := newSemanticFixture(t)
		kernel := &gatedBuiltinKernel{testKernel: &testKernel{Client: core.NewClient()}}
		f.h.app.kernel = kernel
		if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "struct RocketShip {}\nlet r = Roc\n", 0)) {
			t.Fatal("failed to update fixture text")
		}
		// No completion provider is registered; fall back only after server discovery finds none.
		language := f.d.languageID
		preparation := beginCompletionLanguageDiscovery(f)
		f.d.view.GoToNavigation(1, 11, false)
		f.h.redraw()
		if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
			t.Fatal(err)
		}
		f.h.settle()
		if got := kernel.callCount(); got != 0 || f.h.app.semantics.startingCompletion == nil {
			t.Fatalf("while server starting: calls=%d waiting=%v, want 0 and non-nil", got, f.h.app.semantics.startingCompletion != nil)
		}
		f.h.app.finishPluginServerPreparation(preparation, language, "", "", nil, nil)
		awaitStateWithin(t, f.h, 3*time.Second, "built-in completion after discovery found no server", func() bool {
			return f.h.app.semantics.completion.open
		})
		if got := kernel.callCount(); got != 1 {
			t.Fatalf("BuiltinCompletions calls after discovery = %d, want 1", got)
		}
	})

	t.Run("registered plugin completion provider returning empty", func(t *testing.T) {
		f, base := newCompletionProviderFixture(t)
		kernel := &providerWithBuiltinKernel{completionProviderKernel: base}
		f.h.app.kernel = kernel
		f.h.app.pluginServerMu.Lock()
		delete(f.h.app.pluginServerLanguages, f.d.languageID)
		f.h.app.pluginServerMu.Unlock()
		f.d.view.GoToNavigation(0, 0, false)
		if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
			t.Fatal(err)
		}
		call := awaitValueWithin(t, f.h, 3*time.Second, base.requests, "standalone completion provider request")
		base.replyValue(call, json.RawMessage(`[]`))
		awaitStateWithin(t, f.h, 3*time.Second, "provider completion settled", func() bool {
			return len(f.h.app.semantics.pending) == 0
		})
		if got := kernel.builtinCallCount(); got != 0 || f.h.app.semantics.completion.open {
			t.Fatalf("expected provider to own request without fallback: builtinCalls=%d open=%v", got, f.h.app.semantics.completion.open)
		}
	})
}

func TestBuiltinCompletionSkipsReadOnlyLargeAndVirtualDocuments(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testing.T, *document)
	}{
		{"readOnly", func(_ *testing.T, d *document) { d.view.SetReadOnly(true) }},
		{"large", func(_ *testing.T, d *document) { d.large = true }},
		{"virtual", func(_ *testing.T, d *document) { d.virtual = true }},
		{"tabless", func(_ *testing.T, d *document) { d.tabless = true }},
		{"emptyIdentity", func(_ *testing.T, d *document) { d.path = "   "; d.name = "" }},
		{"oversizedSnapshot", func(t *testing.T, d *document) {
			t.Helper()
			if !d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), strings.Repeat("a", maxBuiltinCompletionBytes+1), 0)) {
				t.Fatal("failed to prepare oversized snapshot")
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kernel := &gatedBuiltinKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h := newHarness(t, kernel)
			h.open(t.TempDir())
			p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\nlet r = Roc\n")
			tc.setup(t, d)
			if h.app.startBuiltinCompletion(p, d, 1, 11) {
				t.Fatalf("startBuiltinCompletion unexpectedly ran for %s", tc.name)
			}
			h.settle()
			if kernel.callCount() != 0 || h.app.semantics.completion.open {
				t.Fatalf("%s triggered built-in completion: calls=%d open=%v", tc.name, kernel.callCount(), h.app.semantics.completion.open)
			}
		})
	}
}

func TestBuiltinCompletionDropsStaleAndCancelsOnCaretMoveOrClose(t *testing.T) {
	t.Run("caret move drops stale reply", func(t *testing.T) {
		kernel := &gatedBuiltinKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			started:    make(chan struct{}, 1),
			release:    make(chan struct{}),
			result:     []core.PluginSemanticCompletionItem{{Label: "RocketShip", InsertText: "RocketShip", Detail: core.BuiltinCompletionDefaultDetail}},
		}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\nlet r = Roc\n")
		d.view.GoToNavigation(1, 11, false)
		h.redraw()
		if err := h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
			t.Fatal(err)
		}
		awaitValueWithin(t, h, 3*time.Second, kernel.started, "built-in completion started")
		d.view.GoToNavigation(0, 0, false)
		close(kernel.release)
		awaitStateWithin(t, h, 3*time.Second, "stale completion settled", func() bool {
			return len(h.app.semantics.pending) == 0
		})
		if h.app.semantics.completion.open {
			t.Fatal("stale completion reopened popup after caret move")
		}
	})

	t.Run("edit drops stale reply", func(t *testing.T) {
		kernel := &gatedBuiltinKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			started:    make(chan struct{}, 1),
			release:    make(chan struct{}),
			result:     []core.PluginSemanticCompletionItem{{Label: "RocketShip", InsertText: "RocketShip", Detail: core.BuiltinCompletionDefaultDetail}},
		}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\nlet r = Roc\n")
		d.view.GoToNavigation(1, 11, false)
		h.redraw()
		if err := h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
			t.Fatal(err)
		}
		awaitValueWithin(t, h, 3*time.Second, kernel.started, "built-in completion started")
		if !d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), "struct RocketShip {}\nlet r = Rock\n", 33)) {
			t.Fatal("failed to edit document while completion was pending")
		}
		close(kernel.release)
		awaitStateWithin(t, h, 3*time.Second, "edited completion settled", func() bool {
			return len(h.app.semantics.pending) == 0
		})
		if h.app.semantics.completion.open {
			t.Fatal("stale completion reopened popup after document edit")
		}
	})

	t.Run("new request and project close cancel in-flight call", func(t *testing.T) {
		for _, mode := range []string{"replace", "close"} {
			t.Run(mode, func(t *testing.T) {
				started := make(chan struct{}, 2)
				canceled := make(chan struct{}, 1)
				kernel := &gatedBuiltinKernel{
					testKernel: &testKernel{Client: core.NewClient()},
					fn: func(ctx context.Context, _ core.LspBuiltinCompletionRequest) ([]core.PluginSemanticCompletionItem, error) {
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
				p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\nlet r = Roc\n")
				d.view.GoToNavigation(1, 11, false)
				h.redraw()
				if !h.app.startBuiltinCompletion(p, d, 1, 11) {
					t.Fatal("first startBuiltinCompletion failed")
				}
				awaitValueWithin(t, h, 3*time.Second, started, "first built-in completion started")
				if mode == "replace" {
					if !h.app.startBuiltinCompletion(p, d, 1, 11) {
						t.Fatal("second startBuiltinCompletion failed")
					}
					defer h.app.cancelSemanticKind(pluginSemanticCompletion)
				} else {
					h.app.closeProject()
				}
				awaitValueWithin(t, h, 3*time.Second, canceled, "in-flight built-in completion canceled")
			})
		}
	})
}

func TestBuiltinCompletionLogsNonCancelErrorAndExemptsCancel(t *testing.T) {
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
			kernel := &gatedBuiltinKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				err:        tc.err,
			}
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
				t.Fatal(err)
			}
			h := newHarnessWithOptions(t, Options{Kernel: kernel, Logs: recorder, Store: prefs})
			h.open(t.TempDir())
			_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\nlet r = Roc\n")
			d.view.GoToNavigation(1, 11, false)
			h.redraw()
			if err := h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
				t.Fatal(err)
			}
			awaitStateWithin(t, h, 3*time.Second, "built-in completion error settled", func() bool {
				return len(h.app.semantics.pending) == 0
			})
			if h.app.semantics.completion.open {
				t.Fatal("failed completion left popup open")
			}
			got := recorder.matching("app.background.operation_failed", "builtin_completion")
			if len(got) != tc.wantCount {
				t.Fatalf("logs for %v = %+v (len=%d), want %d", tc.err, got, len(got), tc.wantCount)
			}
		})
	}
}

func TestBuiltinCompletionErrorKeepsStateWhenStale(t *testing.T) {
	recorder := newBuildOptionLogRecorder()
	kernel := &gatedBuiltinKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		started:    make(chan struct{}, 1),
		release:    make(chan struct{}),
		err:        errors.New("boom"),
	}
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{Kernel: kernel, Logs: recorder, Store: prefs})
	h.open(t.TempDir())
	p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "struct RocketShip {}\nlet r = Roc\n")
	_, other := openSyncDocumentText(t, h, h.app.project.root, "other.swift", "let x = 1\n")
	d.view.GoToNavigation(1, 11, false)
	h.redraw()
	if !h.app.startBuiltinCompletion(p, d, 1, 11) {
		t.Fatal("startBuiltinCompletion failed")
	}
	released := false
	release := func() {
		if !released {
			released = true
			close(kernel.release)
		}
	}
	defer release()
	awaitValueWithin(t, h, 3*time.Second, kernel.started, "built-in completion started")
	d.view.SetReadOnly(true)
	h.app.semantics.completion = completionState{open: true, documentID: other.id}
	h.app.semantics.startingCompletion = &semanticPending{kind: pluginSemanticCompletion, project: p, documentID: other.id}
	release()
	awaitStateWithin(t, h, 3*time.Second, "stale built-in completion error settled", func() bool {
		return len(h.app.semantics.pending) == 0
	})
	if !h.app.semantics.completion.open || h.app.semantics.completion.documentID != other.id {
		t.Fatalf("stale built-in completion error closed newer completion state: %+v", h.app.semantics.completion)
	}
	if h.app.semantics.startingCompletion == nil || h.app.semantics.startingCompletion.documentID != other.id {
		t.Fatalf("stale built-in completion error cleared newer startingCompletion: %+v", h.app.semantics.startingCompletion)
	}
	if got := recorder.matching("app.background.operation_failed", "builtin_completion"); len(got) != 1 {
		t.Fatalf("builtin_completion error logs = %+v, want 1", got)
	}
}
