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

type gatedBuiltinNavigationKernel struct {
	*testKernel
	mu       sync.Mutex
	calls    int
	release  chan struct{}
	canceled chan struct{}
	result   []core.PluginSemanticLocation
	hasRes   bool
	err      error
	fn       func(context.Context, core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error)
}

func (k *gatedBuiltinNavigationKernel) BuiltinNavigation(ctx context.Context, request core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error) {
	k.mu.Lock()
	k.calls++
	fn := k.fn
	release, canceled := k.release, k.canceled
	result, hasRes, err := k.result, k.hasRes, k.err
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, request)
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
	return k.testKernel.BuiltinNavigation(ctx, request)
}

func (k *gatedBuiltinNavigationKernel) callCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.calls
}

type providerWithBuiltinNavigationKernel struct {
	*completionProviderKernel
	mu           sync.Mutex
	builtinCalls int
}

func (k *providerWithBuiltinNavigationKernel) BuiltinNavigation(ctx context.Context, request core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error) {
	k.mu.Lock()
	k.builtinCalls++
	k.mu.Unlock()
	return k.completionProviderKernel.BuiltinNavigation(ctx, request)
}

func (k *providerWithBuiltinNavigationKernel) builtinCallCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.builtinCalls
}

func TestBuiltinNavigationDefinitionJumpsAndShowsMultiTargetPopup(t *testing.T) {
	t.Run("single declaration via F12 and Cmd+Click jumps and records back history", func(t *testing.T) {
		const source = "struct RocketShip {}\nfunc launch(ship: RocketShip) {}\nlet x = RocketShip\n"
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
		d.languageID = "swift"
		// Unsaved edit moves the declaration line so jumping proves the live snapshot is used.
		edited := "// header\nstruct RocketShip {}\nfunc launch(ship: RocketShip) {}\nlet next = RocketShip\n"
		if !d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), edited, 0)) {
			t.Fatal("failed to apply unsaved edit")
		}
		d.view.GoToNavigation(3, 15, false)
		h.redraw()

		if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
			t.Fatalf("press F12: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "built-in F12 jumped to declaration", func() bool {
			line, col := d.view.CaretUTF16()
			return line == 1 && col == 7
		})
		if h.app.semantics.definition.open {
			t.Fatal("single declaration should jump directly instead of opening chooser")
		}
		h.app.stepNavigation(p, false)
		line, col := d.view.CaretUTF16()
		if line != 3 || col != 15 {
			t.Fatalf("navigate back caret = %d:%d, want 3:15", line, col)
		}

		// Primary+Click uses requireCaret=false and still jumps to the clicked symbol.
		d.view.GoToNavigation(0, 0, false)
		h.redraw()
		d.view.GoToNavigation(2, 22, false)
		cell, ok := d.view.CaretRect()
		if !ok {
			t.Fatal("caret rect unavailable")
		}
		d.view.GoToNavigation(0, 0, false)
		h.app.documentPointer(p, d, gfx.PointerEvent{
			Kind:      gfx.PointerDown,
			Button:    gfx.PointerButtonPrimary,
			X:         cell.X + 1,
			Y:         cell.Y + cell.Height/2,
			Modifiers: primaryModifier(),
		})
		awaitStateWithin(t, h, 3*time.Second, "built-in Cmd+Click jumped to declaration", func() bool {
			gotLine, gotCol := d.view.CaretUTF16()
			return gotLine == 1 && gotCol == 7
		})
	})

	t.Run("read-only tab allows definition jump", func(t *testing.T) {
		const source = "let rocketFuel = 1\nlet next = rocketFuel\n"
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
		d.languageID = "swift"
		d.view.SetReadOnly(true)
		d.view.GoToNavigation(1, 14, false)
		h.redraw()

		if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
			t.Fatalf("press F12: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "read-only F12 jumped to declaration", func() bool {
			line, col := d.view.CaretUTF16()
			return line == 0 && col == 4
		})
	})

	t.Run("multiple declarations open chooser with Down+Enter and Escape", func(t *testing.T) {
		const source = "let rocketFuel = 1\nlet rocketFuel = 2\nlet total = rocketFuel\n"
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"zh-Hans"})
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
		d.languageID = "swift"
		d.view.GoToNavigation(2, 15, false)
		h.redraw()

		if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
			t.Fatalf("press F12: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "multi-target definition chooser open", func() bool {
			return h.app.semantics.definition.open && len(h.app.semantics.definition.targets) == 2
		})
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("press Escape: %v", err)
		}
		if h.app.semantics.definition.open {
			t.Fatal("Escape did not dismiss built-in definition chooser")
		}

		if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
			t.Fatalf("press F12 second time: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "multi-target definition chooser reopened", func() bool {
			return h.app.semantics.definition.open && len(h.app.semantics.definition.targets) == 2
		})
		if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
			t.Fatalf("press Down: %v", err)
		}
		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("press Enter: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "second declaration selected", func() bool {
			line, col := d.view.CaretUTF16()
			return !h.app.semantics.definition.open && line == 1 && col == 4
		})
	})

	t.Run("keyword and whitespace show noDefinition notice", func(t *testing.T) {
		const source = "let rocketFuel = 1\n"
		for _, tc := range []struct {
			name string
			col  int
		}{
			{"keyword", 1},
			{"whitespace", 3},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
				h.open(t.TempDir())
				_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
				d.languageID = "swift"
				d.view.GoToNavigation(0, tc.col, false)
				h.redraw()
				if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
					t.Fatalf("press F12: %v", err)
				}
				awaitStateWithin(t, h, 3*time.Second, "noDefinition notice shown", func() bool {
					return h.shows(h.shared("desktop.semantics.noDefinition"))
				})
				if h.app.semantics.definition.open {
					t.Fatal("definition chooser opened for keyword or whitespace")
				}
			})
		}
	})
}

func TestBuiltinNavigationReferencesOpensToolWindowAndReruns(t *testing.T) {
	t.Run("Shift+F12 fills References pane, loads lines, and reruns after edit", func(t *testing.T) {
		const source = "let rocketFuel = 1\nlet reserve = rocketFuel\nreturn rocketFuel\n"
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
		d.languageID = "swift"
		d.view.GoToNavigation(1, 17, false)
		h.redraw()

		if err := h.driver.Key(gfx.KeyF12, gfx.ModifierShift); err != nil {
			t.Fatalf("press Shift+F12: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "references pane filled with 3 occurrences", func() bool {
			return h.app.chrome.isOpen(catalogIndex[itemReferences]) &&
				len(h.app.editor.refs.targets) == 3 &&
				h.app.editor.refs.linesLoaded
		})
		if h.app.editor.refs.symbol != "rocketFuel" {
			t.Fatalf("refs symbol = %q, want %q", h.app.editor.refs.symbol, "rocketFuel")
		}
		if len(h.app.editor.refs.lines) != 3 || !strings.Contains(h.app.editor.refs.lines[1].Text, "reserve") {
			t.Fatalf("refs lines = %+v, want line 1 containing reserve", h.app.editor.refs.lines)
		}
		h.app.openReference(h.app.editor.refs.targets[2])
		awaitStateWithin(t, h, 3*time.Second, "jumped to third reference", func() bool {
			line, col := d.view.CaretUTF16()
			return line == 2 && col == 7
		})

		updated := "let rocketFuel = 1\nlet reserve = rocketFuel\nlet extra = rocketFuel\nreturn rocketFuel\n"
		if !d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), updated, 0)) {
			t.Fatal("failed to edit document before rerun")
		}
		h.app.rerunReferences(p)
		awaitStateWithin(t, h, 3*time.Second, "references rerun updated count to 4", func() bool {
			return len(h.app.editor.refs.targets) == 4 && h.app.editor.refs.linesLoaded
		})
	})

	t.Run("keyword and whitespace show noReferences and keep pane closed", func(t *testing.T) {
		const source = "let rocketFuel = 1\n"
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
		d.languageID = "swift"
		d.view.GoToNavigation(0, 1, false)
		h.redraw()

		if err := h.driver.Key(gfx.KeyF12, gfx.ModifierShift); err != nil {
			t.Fatalf("press Shift+F12: %v", err)
		}
		awaitStateWithin(t, h, 3*time.Second, "noReferences notice shown", func() bool {
			return h.shows(h.shared("desktop.semantics.noReferences"))
		})
		if h.app.chrome.isOpen(catalogIndex[itemReferences]) {
			t.Fatal("References tool window opened for keyword")
		}
	})
}

func TestBuiltinNavigationSkipsVirtualScratchTablessLargeAndOverLimitDocuments(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T, *harness) (*project, *document)
	}{
		{
			name: "virtual document",
			setup: func(t *testing.T, h *harness) (*project, *document) {
				p, d := openSyncDocumentText(t, h, h.app.project.root, "virtual.swift", "let x = 1\n")
				d.virtual = true
				return p, d
			},
		},
		{
			name: "scratch tab",
			setup: func(t *testing.T, h *harness) (*project, *document) {
				p := h.app.project
				h.app.newScratch(p)
				d := p.selectedDocument(p.docs.group)
				if d == nil || !d.scratch {
					t.Fatalf("expected scratch tab, got %+v", d)
				}
				if !d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), "let x = 1\nlet y = x\n", 0)) {
					t.Fatal("failed to edit scratch tab")
				}
				return p, d
			},
		},
		{
			name: "tabless document without diff origin",
			setup: func(t *testing.T, h *harness) (*project, *document) {
				p, d := openSyncDocumentText(t, h, h.app.project.root, "tabless.swift", "let x = 1\nlet y = x\n")
				d.tabless = true
				return p, d
			},
		},
		{
			name: "large document",
			setup: func(t *testing.T, h *harness) (*project, *document) {
				p, d := openSyncDocumentText(t, h, h.app.project.root, "large.swift", "let x = 1\nlet y = x\n")
				d.large = true
				return p, d
			},
		},
		{
			name: "over byte limit",
			setup: func(t *testing.T, h *harness) (*project, *document) {
				body := "let rocketFuel = 1\n" + strings.Repeat("// padding\n", (2<<20)/11+5)
				return openSyncDocumentText(t, h, h.app.project.root, "huge.swift", body)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kernel := &gatedBuiltinNavigationKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h := newHarness(t, kernel)
			h.open(t.TempDir())
			p, d := tc.setup(t, h)
			d.languageID = "swift"
			d.view.GoToNavigation(0, 4, false)
			h.redraw()
			if h.app.startBuiltinNavigation(pluginSemanticDefinition, p, d, 0, 4, true, false, nil) {
				t.Fatalf("startBuiltinNavigation accepted %s", tc.name)
			}
			if got := kernel.callCount(); got != 0 {
				t.Fatalf("BuiltinNavigation called %d times for %s", got, tc.name)
			}
		})
	}
}

func TestBuiltinNavigationYieldsToLanguageServerAndProvider(t *testing.T) {
	t.Run("active language server handles F12 and Shift+F12", func(t *testing.T) {
		f, base := newRegisteredProviderFixture(t, json.RawMessage(`{"definition":{"function":"fixture.complete"}}`))
		kernel := &providerWithBuiltinNavigationKernel{completionProviderKernel: base}
		f.h.app.kernel = kernel
		f.d.view.GoToNavigation(0, 1, false)

		if err := f.h.driver.Key(gfx.KeyF12, 0); err != nil {
			t.Fatal(err)
		}
		f.waitForRequests(t, 1)
		if got := f.kernel.request(0).Operation; got != pluginSemanticDefinition {
			t.Fatalf("first op = %q, want %q", got, pluginSemanticDefinition)
		}
		f.deliver(t, "op-1", pluginMethodDefinition, locationsResult(t))
		call := awaitValueWithin(t, f.h, 3*time.Second, base.requests, "merged definition provider request")
		base.replyValue(call, json.RawMessage(`[]`))
		awaitStateWithin(t, f.h, 3*time.Second, "merged definition settled", func() bool {
			return f.h.shows(f.h.shared("desktop.semantics.noDefinition"))
		})

		if err := f.h.driver.Key(gfx.KeyF12, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
		f.waitForRequests(t, 2)
		if got := f.kernel.request(1).Operation; got != pluginSemanticReferences {
			t.Fatalf("second op = %q, want %q", got, pluginSemanticReferences)
		}
		f.deliver(t, "op-2", pluginMethodReferences, locationsResult(t))
		awaitStateWithin(t, f.h, 3*time.Second, "references settled", func() bool {
			return f.h.shows(f.h.shared("desktop.semantics.noReferences"))
		})
		if got := kernel.builtinCallCount(); got != 0 {
			t.Fatalf("BuiltinNavigation called %d times with active server", got)
		}
	})

	t.Run("starting language server falls back only after discovery finds none", func(t *testing.T) {
		for _, changed := range []bool{false, true} {
			name := "unchanged"
			if changed {
				name = "changed"
			}
			t.Run(name, func(t *testing.T) {
				f := newSemanticFixture(t)
				kernel := &gatedBuiltinNavigationKernel{testKernel: &testKernel{Client: core.NewClient()}}
				f.h.app.kernel = kernel
				const source = "let rocketFuel = 1\nlet next = rocketFuel\n"
				if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), source, 0)) {
					t.Fatal("failed to update fixture text")
				}
				language := f.d.languageID
				preparation := beginCompletionLanguageDiscovery(f)
				f.d.view.GoToNavigation(1, 14, false)
				f.h.redraw()
				if err := f.h.driver.Key(gfx.KeyF12, 0); err != nil {
					t.Fatal(err)
				}
				f.h.settle()
				if got := kernel.callCount(); got != 0 {
					t.Fatalf("BuiltinNavigation called %d times while discovery was active", got)
				}
				if changed {
					f.h.app.pluginServerMu.Lock()
					if f.h.app.pluginServerChanges == nil {
						f.h.app.pluginServerChanges = make(map[string]uint64)
					}
					f.h.app.pluginServerChanges["dev.lithe.test.lsp"] = preparation.revision + 1
					f.h.app.pluginServerMu.Unlock()
				}
				f.h.app.finishPluginServerPreparation(preparation, language, "", "", nil, nil)
				awaitStateWithin(t, f.h, 3*time.Second, "built-in F12 jumped after discovery found no server", func() bool {
					line, col := f.d.view.CaretUTF16()
					return line == 0 && col == 4
				})
				if got := kernel.callCount(); got != 1 {
					t.Fatalf("BuiltinNavigation calls after discovery = %d, want 1", got)
				}
				if f.h.app.semantics.startingNavigation != nil {
					t.Fatal("startingNavigation remained set after discovery finished")
				}
			})
		}
	})

	t.Run("finishPluginServerStart preserves navigation caret-sync ownership", func(t *testing.T) {
		f := newSemanticFixture(t)
		f.d.view.GoToNavigation(0, 1, false)
		waiting := f.h.app.newSemanticPending(pluginSemanticDefinition, f.p, f.d, nil, 0, 1, true, false)
		f.h.app.semantics.startingNavigation = waiting
		f.h.app.semantics.startingCompletion = nil
		f.h.app.pluginServerMu.Lock()
		delete(f.h.app.pluginServers, f.server.session.PluginID)
		delete(f.h.app.pluginServerLanguages, f.d.languageID)
		f.h.app.pluginServerMu.Unlock()
		f.h.app.finishPluginServerStart(f.p, f.d.languageID, "", "", f.server.session, nil)
		t.Cleanup(f.h.app.stopAllPluginServers)
		if f.h.app.semantics.project != f.p || f.h.app.semantics.documentID != f.d.id {
			t.Fatalf("semantics owner = (%v, %d), want (%v, %d)", f.h.app.semantics.project, f.h.app.semantics.documentID, f.p, f.d.id)
		}
		f.d.view.GoToNavigation(0, 2, false)
		f.h.app.pluginSemanticsCaretSync()
		if f.h.app.semantics.startingNavigation != nil {
			t.Fatal("startingNavigation survived caret move after finishPluginServerStart")
		}
	})

	t.Run("finishPluginServerStart preserves hover caret-sync ownership", func(t *testing.T) {
		f := newSemanticFixture(t)
		f.d.view.GoToNavigation(0, 1, false)
		waiting := f.h.app.newSemanticPending(pluginSemanticHover, f.p, f.d, nil, 0, 1, true, false)
		f.h.app.semantics.startingHover = waiting
		f.h.app.semantics.startingCompletion = nil
		f.h.app.semantics.startingNavigation = nil
		f.h.app.pluginServerMu.Lock()
		delete(f.h.app.pluginServers, f.server.session.PluginID)
		delete(f.h.app.pluginServerLanguages, f.d.languageID)
		f.h.app.pluginServerMu.Unlock()
		f.h.app.finishPluginServerStart(f.p, f.d.languageID, "", "", f.server.session, nil)
		t.Cleanup(f.h.app.stopAllPluginServers)
		if f.h.app.semantics.project != f.p || f.h.app.semantics.documentID != f.d.id {
			t.Fatalf("semantics owner = (%v, %d), want (%v, %d)", f.h.app.semantics.project, f.h.app.semantics.documentID, f.p, f.d.id)
		}
		f.d.view.GoToNavigation(0, 2, false)
		f.h.app.pluginSemanticsCaretSync()
		if f.h.app.semantics.startingHover != nil {
			t.Fatal("startingHover survived caret move after finishPluginServerStart")
		}

		// A pointer hover does not require the caret to stay put, but a document edit invalidates it.
		f.h.app.semantics.startingHover = f.h.app.newSemanticPending(pluginSemanticHover, f.p, f.d, nil, 0, 2, false, true)
		f.d.view.GoToNavigation(0, 3, false)
		f.h.app.pluginSemanticsCaretSync()
		if f.h.app.semantics.startingHover == nil {
			t.Fatal("pointer startingHover was cleared by caret move")
		}
		if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "edited", 0)) {
			t.Fatal("failed to edit document")
		}
		f.h.app.pluginSemanticsCaretSync()
		if f.h.app.semantics.startingHover != nil {
			t.Fatal("pointer startingHover survived document edit")
		}
	})

	t.Run("registered plugin definition provider returning empty owns F12", func(t *testing.T) {
		f, base := newRegisteredProviderFixture(t, json.RawMessage(`{"definition":{"function":"fixture.complete"}}`))
		kernel := &providerWithBuiltinNavigationKernel{completionProviderKernel: base}
		f.h.app.kernel = kernel
		f.h.app.pluginServerMu.Lock()
		delete(f.h.app.pluginServerLanguages, f.d.languageID)
		f.h.app.pluginServerMu.Unlock()
		f.d.view.GoToNavigation(0, 1, false)
		if err := f.h.driver.Key(gfx.KeyF12, 0); err != nil {
			t.Fatal(err)
		}
		call := awaitValueWithin(t, f.h, 3*time.Second, base.requests, "definition provider request")
		base.replyValue(call, json.RawMessage(`[]`))
		awaitStateWithin(t, f.h, 3*time.Second, "definition provider settled", func() bool {
			return f.h.shows(f.h.shared("desktop.semantics.noDefinition"))
		})
		if got := kernel.builtinCallCount(); got != 0 {
			t.Fatalf("BuiltinNavigation called %d times with registered definition provider", got)
		}
	})
	t.Run("usages lookup does not fall back to builtin navigation", func(t *testing.T) {
		kernel := &gatedBuiltinNavigationKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "let rocketFuel = 1\nlet reserve = rocketFuel\n")
		d.languageID = "swift"
		d.view.GoToNavigation(0, 4, false)
		h.redraw()
		if h.app.startBuiltinNavigation(pluginSemanticReferences, p, d, 0, 4, true, true, nil) {
			t.Fatal("startBuiltinNavigation accepted usages=true")
		}
		if got := kernel.callCount(); got != 0 {
			t.Fatalf("BuiltinNavigation called %d times for usages=true", got)
		}
	})
}

func TestBuiltinNavigationDropsStaleResultsAndCancelsInFlight(t *testing.T) {
	t.Run("caret moved before reply drops result", func(t *testing.T) {
		release := make(chan struct{})
		var releaseOnce sync.Once
		closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
		defer closeRelease()
		done := make(chan struct{}, 1)
		kernel := &gatedBuiltinNavigationKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			fn: func(_ context.Context, _ core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error) {
				<-release
				select {
				case done <- struct{}{}:
				default:
				}
				return []core.PluginSemanticLocation{{
					FilePath: "/unused.swift",
					Range: core.PluginDocumentRange{
						Start: core.PluginDocumentPosition{Line: 0, UTF16Column: 4},
						End:   core.PluginDocumentPosition{Line: 0, UTF16Column: 14},
					},
				}}, nil
			},
		}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "let rocketFuel = 1\nlet next = rocketFuel\n")
		d.languageID = "swift"
		d.view.GoToNavigation(1, 14, false)
		h.redraw()
		if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
			t.Fatal(err)
		}
		awaitStateWithin(t, h, 3*time.Second, "built-in navigation started", func() bool {
			return kernel.callCount() == 1
		})
		d.view.GoToNavigation(1, 4, false)
		h.app.pluginSemanticsCaretSync()
		closeRelease()
		awaitValueWithin(t, h, 3*time.Second, done, "stale built-in navigation returned")
		h.settle()
		line, col := d.view.CaretUTF16()
		if line != 1 || col != 4 {
			t.Fatalf("stale navigation moved caret to %d:%d, want 1:4", line, col)
		}
		if h.app.semantics.definition.open {
			t.Fatal("stale navigation opened chooser after caret move")
		}
	})

	t.Run("document edited before reply drops result", func(t *testing.T) {
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		done := make(chan struct{}, 1)
		var releaseOnce sync.Once
		closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
		defer closeRelease()
		kernel := &gatedBuiltinNavigationKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			fn: func(_ context.Context, _ core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error) {
				select {
				case started <- struct{}{}:
				default:
				}
				<-release
				select {
				case done <- struct{}{}:
				default:
				}
				return []core.PluginSemanticLocation{{
					FilePath: "/unused.swift",
					Range: core.PluginDocumentRange{
						Start: core.PluginDocumentPosition{Line: 0, UTF16Column: 4},
						End:   core.PluginDocumentPosition{Line: 0, UTF16Column: 14},
					},
				}}, nil
			},
		}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "let rocketFuel = 1\nlet next = rocketFuel\n")
		d.languageID = "swift"
		d.view.GoToNavigation(1, 14, false)
		h.redraw()
		if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
			t.Fatal(err)
		}
		awaitValueWithin(t, h, 3*time.Second, started, "built-in navigation started")
		if !d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), "let changed = 2\nlet next = changed\n", 0)) {
			t.Fatal("failed to edit document")
		}
		h.app.pluginSemanticsEdited(d)
		closeRelease()
		awaitValueWithin(t, h, 3*time.Second, done, "stale built-in navigation returned after edit")
		h.settle()
		if h.app.semantics.definition.open {
			t.Fatal("stale navigation opened chooser after edit")
		}
		if len(h.app.semantics.pending) != 0 {
			t.Fatalf("pending = %d, want 0", len(h.app.semantics.pending))
		}
	})

	t.Run("new request, tab close, and project close cancel in-flight call", func(t *testing.T) {
		for _, mode := range []string{"replace", "tabClose", "projectClose"} {
			t.Run(mode, func(t *testing.T) {
				started := make(chan struct{}, 2)
				canceled := make(chan struct{}, 1)
				kernel := &gatedBuiltinNavigationKernel{
					testKernel: &testKernel{Client: core.NewClient()},
					fn: func(ctx context.Context, _ core.LspBuiltinNavigationRequest) ([]core.PluginSemanticLocation, error) {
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
				p, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "let rocketFuel = 1\nlet next = rocketFuel\n")
				d.languageID = "swift"
				d.view.GoToNavigation(1, 14, false)
				h.redraw()
				if !h.app.startBuiltinNavigation(pluginSemanticDefinition, p, d, 1, 14, true, false, nil) {
					t.Fatal("first startBuiltinNavigation failed")
				}
				awaitValueWithin(t, h, 3*time.Second, started, "first built-in navigation started")
				switch mode {
				case "replace":
					if !h.app.startBuiltinNavigation(pluginSemanticDefinition, p, d, 1, 14, true, false, nil) {
						t.Fatal("second startBuiltinNavigation failed")
					}
					defer h.app.cancelSemanticKind(pluginSemanticDefinition)
				case "tabClose":
					h.app.pluginSemanticsDocumentClosed(d)
				case "projectClose":
					h.app.closeProject()
				}
				awaitValueWithin(t, h, 3*time.Second, canceled, "in-flight built-in navigation canceled")
			})
		}
	})
}

func TestBuiltinNavigationLogsNonCancelErrorAndExemptsCancel(t *testing.T) {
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
			kernel := &gatedBuiltinNavigationKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				err:        tc.err,
			}
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
				t.Fatal(err)
			}
			h := newHarnessWithOptions(t, Options{Kernel: kernel, Logs: recorder, Store: prefs})
			h.open(t.TempDir())
			_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", "let rocketFuel = 1\nlet next = rocketFuel\n")
			d.languageID = "swift"
			d.view.GoToNavigation(1, 14, false)
			h.redraw()
			if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
				t.Fatal(err)
			}
			awaitStateWithin(t, h, 3*time.Second, "built-in navigation error settled", func() bool {
				return len(h.app.semantics.pending) == 0
			})
			if h.app.semantics.definition.open {
				t.Fatal("failed navigation opened chooser")
			}
			if got := countPerformedAction(recorder, "editor.semantics.definition"); got != 1 {
				t.Fatalf("performed count for editor.semantics.definition = %d, want 1", got)
			}
			got := recorder.matching("app.background.operation_failed", "builtin_navigation")
			if len(got) != tc.wantCount {
				t.Fatalf("logs for %v = %+v (len=%d), want %d", tc.err, got, len(got), tc.wantCount)
			}
		})
	}
}
