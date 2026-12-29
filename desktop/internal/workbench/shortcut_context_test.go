package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/vivaui/viva/gfx"
)

type spyKeymapContextKernel struct {
	Kernel
	delegate keymapContextKernel
	mu       sync.Mutex
	calls    []string
	parseFn  func(context.Context, string) (core.KeymapParseContextResponse, error)
}

func (s *spyKeymapContextKernel) ParseKeymapContext(ctx context.Context, expression string) (core.KeymapParseContextResponse, error) {
	s.mu.Lock()
	s.calls = append(s.calls, expression)
	s.mu.Unlock()
	if s.parseFn != nil {
		return s.parseFn(ctx, expression)
	}
	return s.delegate.ParseKeymapContext(ctx, expression)
}

func (s *spyKeymapContextKernel) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

type shortcutContextLogSink struct {
	logwindow.Source
	mu     sync.Mutex
	events []string
	ops    []string
}

func (l *shortcutContextLogSink) Emit(_ core.LogLevel, event, _ string, fields map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
	if op, _ := fields["operation"].(string); op != "" {
		l.ops = append(l.ops, op)
	}
}

func (l *shortcutContextLogSink) failureCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	count := 0
	for i, event := range l.events {
		if event == operationFailedEvent && i < len(l.ops) && l.ops[i] == "keymap_context" {
			count++
		}
	}
	return count
}

func focusIDsForShortcutContextTest(t *testing.T, h *harness) (editorID, termID gfx.ID) {
	t.Helper()
	p := h.app.project
	path := filepath.Join(p.root, "main.go")
	if err := os.WriteFile(path, []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		h.app.reduceChrome(core.SetChromeOpen(itemTerminal, true))
		h.settle()
	}
	h.await("terminal created", func() bool { return len(p.terms.list) > 0 })
	term := p.terms.list[0]
	h.app.focusTerminal(term.id)
	h.settle()
	h.await("terminal focused", func() bool { return term.view.Owns(h.driver.Snapshot().Focused) })
	termID = h.driver.Snapshot().Focused

	h.app.openFileAt(p, path, 1)
	h.await("document loaded", func() bool {
		d := p.docs.byPath(path)
		return d != nil && d.view != nil
	})
	d := p.docs.byPath(path)
	h.app.focusDocument(d.id)
	h.settle()
	h.await("editor focused", func() bool { return d.view.Owns(h.driver.Snapshot().Focused) })
	editorID = h.driver.Snapshot().Focused
	if h.app.shortcutAppliesWith(shortcuts.InlineEdit, editorID, nil) {
		t.Fatal("unconfigured inline edit consumed its shortcut")
	}
	blockInlineExport(t, h)
	return editorID, termID
}

func TestShortcutContextCompilesOnceAndMatchesEveryRule(t *testing.T) {
	spy := &spyKeymapContextKernel{Kernel: &testKernel{}, delegate: core.NewClient()}
	h := newHarness(t, spy)
	h.open(t.TempDir())
	editorID, termID := focusIDsForShortcutContextTest(t, h)
	a := h.app
	p := a.project

	// Reset cache so the test measures compilation triggered directly by shortcutAppliesWith.
	a.shortcutContexts = shortcutContextCache{}
	spy.mu.Lock()
	spy.calls = nil
	spy.mu.Unlock()
	enabled := []string{shortcuts.StepOver}
	toolID := toolCommandPrefix + "project"
	var noFocus gfx.ID

	// 1. tool.* rule: projectOpen && (!documentOnly || documentCommandAllowed)
	a.project = nil
	if a.shortcutAppliesWith(toolID, noFocus, nil) {
		t.Fatal("tool shortcut applied without open project")
	}
	a.project = p
	a.documentOnly = false
	if !a.shortcutAppliesWith(toolID, noFocus, nil) {
		t.Fatal("tool shortcut denied in normal project window")
	}
	a.documentOnly = true
	a.documentCommands = nil
	if a.shortcutAppliesWith(toolID, noFocus, nil) {
		t.Fatal("disallowed tool shortcut applied in document-only window")
	}
	a.documentCommands = map[string]bool{toolID: true}
	if !a.shortcutAppliesWith(toolID, noFocus, nil) {
		t.Fatal("allowed tool shortcut denied in document-only window")
	}
	a.documentOnly = false
	a.documentCommands = nil

	// 2. debug control rule: debugActionEnabled && !terminalFocus
	if a.shortcutAppliesWith(shortcuts.StepInto, editorID, enabled) {
		t.Fatal("disabled debug action applied")
	}
	if a.shortcutAppliesWith(shortcuts.StepOver, termID, enabled) {
		t.Fatal("debug action applied while terminal focused")
	}
	if !a.shortcutAppliesWith(shortcuts.StepOver, editorID, enabled) {
		t.Fatal("enabled debug action denied outside terminal")
	}

	// 3. StartOrContinue: projectOpen && !standalone && !terminalFocus
	a.project = nil
	if a.shortcutAppliesWith(shortcuts.StartOrContinue, noFocus, nil) {
		t.Fatal("StartOrContinue applied without project")
	}
	a.project = p
	p.standalone = true
	if a.shortcutAppliesWith(shortcuts.StartOrContinue, editorID, nil) {
		t.Fatal("StartOrContinue applied in standalone window")
	}
	p.standalone = false
	if a.shortcutAppliesWith(shortcuts.StartOrContinue, termID, nil) {
		t.Fatal("StartOrContinue applied while terminal focused")
	}
	if !a.shortcutAppliesWith(shortcuts.StartOrContinue, editorID, nil) {
		t.Fatal("StartOrContinue denied in project editor")
	}

	// 4. InlineEdit: projectOpen && !standalone && editorFocus
	p.standalone = true
	if a.shortcutAppliesWith(shortcuts.InlineEdit, editorID, nil) {
		t.Fatal("InlineEdit applied in standalone window")
	}
	p.standalone = false
	if a.shortcutAppliesWith(shortcuts.InlineEdit, termID, nil) {
		t.Fatal("InlineEdit applied outside editor")
	}
	if !a.shortcutAppliesWith(shortcuts.InlineEdit, editorID, nil) {
		t.Fatal("InlineEdit denied in focused editor")
	}

	// 5. GoToLine: projectOpen && !terminalFocus && (macos || editorFocus)
	if a.shortcutAppliesWith(shortcuts.GoToLine, termID, nil) {
		t.Fatal("GoToLine applied while terminal focused")
	}
	if !a.shortcutAppliesWith(shortcuts.GoToLine, editorID, nil) {
		t.Fatal("GoToLine denied in focused editor")
	}
	wantOtherFocus := runtime.GOOS == "darwin"
	if got := a.shortcutAppliesWith(shortcuts.GoToLine, noFocus, nil); got != wantOtherFocus {
		t.Fatalf("GoToLine with non-editor focus = %v, want %v (GOOS=%s)", got, wantOtherFocus, runtime.GOOS)
	}

	// 6. Unconditional action bypasses guards.
	if !a.shortcutAppliesWith(shortcuts.FindAction, noFocus, nil) {
		t.Fatal("unconditional FindAction denied")
	}

	if got := spy.callCount(); got != 5 {
		t.Fatalf("ParseKeymapContext called %d times, want 5 (once per rule)", got)
	}
}

func TestShortcutContextFailsClosedOnCoreErrorWithoutSpamming(t *testing.T) {
	cases := []struct {
		name    string
		parseFn func(context.Context, string) (core.KeymapParseContextResponse, error)
	}{
		{
			name: "transport error",
			parseFn: func(context.Context, string) (core.KeymapParseContextResponse, error) {
				return core.KeymapParseContextResponse{}, errors.New("core unavailable")
			},
		},
		{
			name: "diagnostic error",
			parseFn: func(context.Context, string) (core.KeymapParseContextResponse, error) {
				return core.KeymapParseContextResponse{
					Error: &core.KeymapContextError{Code: "invalid_character", ByteOffset: 0},
				}, nil
			},
		},
		{
			name: "invalid truth table",
			parseFn: func(context.Context, string) (core.KeymapParseContextResponse, error) {
				return core.KeymapParseContextResponse{
					Parsed: &core.KeymapParsedContext{Keys: []string{"a"}, Values: []bool{true}},
				}, nil
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			failing := &spyKeymapContextKernel{Kernel: &testKernel{}, parseFn: tc.parseFn}
			h := newHarness(t, failing)
			h.open(t.TempDir())
			editorID, _ := focusIDsForShortcutContextTest(t, h)
			sink := &shortcutContextLogSink{}
			h.app.logSink = sink
			t.Cleanup(func() { h.app.logSink = nil })
			h.app.shortcutContexts = shortcutContextCache{}

			enabled := []string{shortcuts.StepOver}
			guarded := []string{
				toolCommandPrefix + "project",
				shortcuts.StepOver,
				shortcuts.StartOrContinue,
				shortcuts.InlineEdit,
				shortcuts.GoToLine,
			}
			for range 3 {
				for _, id := range guarded {
					if h.app.shortcutAppliesWith(id, editorID, enabled) {
						t.Fatalf("%s applied despite ParseKeymapContext failure", id)
					}
				}
				if !h.app.shortcutAppliesWith(shortcuts.FindAction, editorID, enabled) {
					t.Fatal("unguarded action blocked by context compilation failure")
				}
			}
			if got := sink.failureCount(); got != 1 {
				t.Fatalf("keymap_context failure logged %d times, want 1", got)
			}

			// Swapping to a working kernel recompiles and restores guarded shortcuts.
			h.app.kernel = &spyKeymapContextKernel{Kernel: &testKernel{}, delegate: core.NewClient()}
			if !h.app.shortcutAppliesWith(shortcuts.InlineEdit, editorID, enabled) {
				t.Fatal("InlineEdit did not recover after swapping to working kernel")
			}
		})
	}
}

func TestShortcutContextSteadyEvaluationZeroAllocations(t *testing.T) {
	// AllocsPerRun counts allocations across the process. Exercise the real
	// focus checks and compiled plans without starting a project scan, shell
	// or plugin. The integration tests above drive actual window focus.
	var tree gfx.Tree
	editorScope, termScope := tree.Feature("editor"), tree.Feature("terminal")
	editorID, termID := tree.ID(editorScope, "text"), tree.ID(termScope, "grid")
	editor := editorview.New(editorview.Config{})
	t.Cleanup(editor.Close)
	editor.Bind(editorID, editorScope)
	term := termview.New(termview.Config{})
	t.Cleanup(func() { term.Close() })
	term.Bind(termID, termScope)
	a := &App{kernel: core.NewClient(), project: &project{}, plugins: &pluginservice.Service{}}
	a.project.docs.list = []*document{{view: editor}}
	a.project.terms.list = []*terminal{{view: term}}
	const generator = "dev.lithe.test.inline"
	a.inlineGenerators = map[string]bool{generator: true}
	a.settings.AIGeneration.InlineEditPluginID = generator
	enabled := []string{shortcuts.StepOver}
	toolID := toolCommandPrefix + "project"

	// Warm compilation before measuring steady-state evaluation.
	if !a.shortcutAppliesWith(toolID, editorID, enabled) ||
		!a.shortcutAppliesWith(shortcuts.StepOver, editorID, enabled) ||
		a.shortcutAppliesWith(shortcuts.StartOrContinue, termID, enabled) ||
		!a.shortcutAppliesWith(shortcuts.InlineEdit, editorID, enabled) ||
		!a.shortcutAppliesWith(shortcuts.GoToLine, editorID, enabled) {
		t.Fatal("unexpected shortcut decisions during warmup")
	}
	allocs := testing.AllocsPerRun(100, func() {
		_ = a.shortcutAppliesWith(toolID, editorID, enabled)
		_ = a.shortcutAppliesWith(shortcuts.StepOver, editorID, enabled)
		_ = a.shortcutAppliesWith(shortcuts.StartOrContinue, termID, enabled)
		_ = a.shortcutAppliesWith(shortcuts.InlineEdit, editorID, enabled)
		_ = a.shortcutAppliesWith(shortcuts.GoToLine, editorID, enabled)
	})
	if allocs != 0 {
		t.Fatalf("steady shortcut context evaluation allocated %g times per run, want 0", allocs)
	}
}

func TestShortcutContextWorksWithRealCoreClient(t *testing.T) {
	client := core.NewClient()
	h := newHarness(t, client)
	h.open(t.TempDir())
	editorID, _ := focusIDsForShortcutContextTest(t, h)
	h.app.shortcutContexts = shortcutContextCache{}
	if !h.app.shortcutAppliesWith(shortcuts.InlineEdit, editorID, nil) {
		t.Fatal("InlineEdit failed with real Core client")
	}
}
