package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestDebugStepIntoOpensAnotherFileAndStepOutReturns checks that stepping into a function in an
// unopened file automatically opens that file, places the caret on the stopped location, highlights
// the execution line, and stepping out returns to the caller without opening a duplicate tab.
func TestDebugStepIntoOpensAnotherFileAndStepOutReturns(t *testing.T) {
	h := debugHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "tests", "debug_source.go")
	callee := filepath.Join(root, "tests", "debug_callee.go")
	if err := os.WriteFile(source, []byte("package tests\n\nfunc main() {\n\tformatGreeting()\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(callee, []byte("func formatGreeting() string {\n\treturn \"hi\"\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	p := openDebugPanel(t, h, root)
	h.app.openFileAtPosition(p, source, 0, 0)
	h.settle()
	if len(p.docs.list) != 1 {
		t.Fatalf("open docs before debug = %d, want 1", len(p.docs.list))
	}

	h.clickNamed(h.app.text.Debug.Start)
	defer releaseLaunchedDebug(h, p)
	awaitStateWithin(t, h, 30*time.Second, "the initial breakpoint stop", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("debug start failed: %s", p.debug.failure)
		}
		return p.debug.state == "paused" && len(p.debug.frames) == 2 && p.debug.frames[0].Name == "main"
	})
	h.settle()
	if got := p.selectedDocument(p.docs.group); got == nil || got.path != source {
		t.Fatalf("selected doc on initial stop = %v, want %s", got, source)
	} else if line, col := got.view.CaretUTF16(); line != 2 || col != 0 {
		t.Fatalf("initial stop caret = (%d,%d), want (2,0)", line, col)
	} else if got.debugGutter.execution != 2 {
		t.Fatalf("initial stop execution line = %d, want 2", got.debugGutter.execution)
	}

	h.clickNamed(h.app.text.Debug.StepInto)
	awaitStateWithin(t, h, 20*time.Second, "step into another file opens and selects it", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("stepIn failed: %s", p.debug.failure)
		}
		selected := p.selectedDocument(p.docs.group)
		return p.debug.state == "paused" &&
			len(p.debug.frames) == 2 &&
			p.debug.frames[0].Name == "formatGreeting" &&
			selected != nil &&
			selected.path == callee
	})
	h.settle()
	calleeDoc := p.selectedDocument(p.docs.group)
	if line, col := calleeDoc.view.CaretUTF16(); line != 1 || col != 4 {
		t.Fatalf("callee caret = (%d,%d), want (1,4)", line, col)
	}
	if calleeDoc.debugGutter.execution != 1 {
		t.Fatalf("callee execution line = %d, want 1", calleeDoc.debugGutter.execution)
	}
	if sourceDoc := p.docs.byPath(source); sourceDoc == nil || sourceDoc.debugGutter.execution != -1 {
		t.Fatalf("caller execution line = %v, want -1", sourceDoc)
	}

	h.clickNamed(h.app.text.Debug.StepOut)
	awaitStateWithin(t, h, 20*time.Second, "step out returns to caller file", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("stepOut failed: %s", p.debug.failure)
		}
		selected := p.selectedDocument(p.docs.group)
		return p.debug.state == "paused" &&
			len(p.debug.frames) == 2 &&
			p.debug.frames[0].Name == "main" &&
			selected != nil &&
			selected.path == source
	})
	h.settle()
	if len(p.docs.list) != 2 {
		t.Fatalf("open docs after step out = %d, want 2 (no duplicate tab)", len(p.docs.list))
	}
	sourceDoc := p.selectedDocument(p.docs.group)
	if line, col := sourceDoc.view.CaretUTF16(); line != 2 || col != 0 {
		t.Fatalf("caller caret after step out = (%d,%d), want (2,0)", line, col)
	}
	if sourceDoc.debugGutter.execution != 2 {
		t.Fatalf("caller execution line after step out = %d, want 2", sourceDoc.debugGutter.execution)
	}
}

// TestDebugAutoRevealDoesNotPolluteNavigationHistory checks that automatic stops do not overwrite
// the user's Back/Forward editor navigation history.
func TestDebugAutoRevealDoesNotPolluteNavigationHistory(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.py")
	bPath := filepath.Join(root, "b.py")
	cPath := filepath.Join(root, "c.py")
	for _, item := range [][2]string{
		{aPath, "line1\nline2\nline3\n"},
		{bPath, "b1\nb2\nb3\n"},
		{cPath, "c1\nc2\nc3\n"},
	} {
		if err := os.WriteFile(item[0], []byte(item[1]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project

	h.app.openFileAtPosition(p, aPath, 0, 0)
	h.settle()
	h.app.openFileAtPosition(p, bPath, 1, 0)
	h.settle()

	session := &debugSession{id: "nav-hist", generation: 1}
	p.debug.addSession(session)
	p.debug.generation = 1
	defer p.debug.removeSession(session)

	h.app.post(func(a *App) {
		a.applyDebugUpdate(p, session, core.DebugUpdate{
			State: "paused",
			Events: []core.DebugEvent{{
				Type: "operationCompleted",
				Result: &core.DebugOperationResult{
					Kind: "stackTrace",
					StackFrames: []core.DebugStackFrame{{
						ID: 1, Name: "callee", SourcePath: cPath, Line: 2, Column: 1,
					}},
				},
			}},
		}, nil)
	})
	awaitStateWithin(t, h, 10*time.Second, "auto-reveal opens c.py", func() bool {
		selected := p.selectedDocument(p.docs.group)
		return selected != nil && selected.path == cPath
	})

	h.app.stepNavigation(p, false)
	h.settle()
	if selected := p.selectedDocument(p.docs.group); selected == nil || selected.path != aPath {
		t.Fatalf("Navigate Back landed on %v, want %s (pre-debug jump origin)", selected, aPath)
	}
}

// TestDebugBackgroundSessionStopDoesNotHijackEditor checks that a non-shown session stopping does
// not steal the editor, and switching to that session reveals its paused frame.
func TestDebugBackgroundSessionStopDoesNotHijackEditor(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.py")
	bPath := filepath.Join(root, "b.py")
	for _, item := range [][2]string{
		{aPath, "a1\na2\n"},
		{bPath, "b1\nb2\nb3\n"},
	} {
		if err := os.WriteFile(item[0], []byte(item[1]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	h.app.openFileAtPosition(p, aPath, 0, 0)
	h.settle()

	bg := &debugSession{id: "bg", generation: 1}
	shown := &debugSession{id: "shown", generation: 1}
	p.debug.addSession(bg)
	p.debug.addSession(shown)
	p.debug.generation = 1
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
	if p.docs.byPath(bPath) != nil {
		t.Fatal("background session stop unexpectedly opened b.py")
	}
	if selected := p.selectedDocument(p.docs.group); selected == nil || selected.path != aPath {
		t.Fatalf("selected doc = %v, want %s", selected, aPath)
	}

	h.app.post(func(a *App) { a.selectDebugSession(p, 0) })
	awaitStateWithin(t, h, 10*time.Second, "selecting paused session reveals its frame", func() bool {
		selected := p.selectedDocument(p.docs.group)
		return selected != nil && selected.path == bPath
	})
}

// TestDebugAutoRevealSkipsSourceReferenceAndMissingFilesQuietly checks that virtual adapter sources
// (sourceReference > 0) and missing disk paths are ignored without error notifications or open_failed logs.
func TestDebugAutoRevealSkipsSourceReferenceAndMissingFilesQuietly(t *testing.T) {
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
	p := h.app.project
	h.app.openFileAtPosition(p, aPath, 0, 0)
	h.settle()

	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	session := &debugSession{id: "quiet", generation: 1}
	p.debug.addSession(session)
	p.debug.generation = 1
	defer p.debug.removeSession(session)

	ref := int64(42)
	h.app.post(func(a *App) {
		a.applyDebugUpdate(p, session, core.DebugUpdate{
			State: "paused",
			Events: []core.DebugEvent{{
				Type: "operationCompleted",
				Result: &core.DebugOperationResult{
					Kind: "stackTrace",
					StackFrames: []core.DebugStackFrame{{
						ID: 1, Name: "virtual", SourcePath: bPath, SourceReference: &ref, Line: 2, Column: 1,
					}},
				},
			}},
		}, nil)
	})
	h.settle()
	if p.docs.byPath(bPath) != nil {
		t.Fatal("frame with sourceReference > 0 should not open disk file")
	}
	if got := debugExecutionLine(p, bPath); got != -1 {
		t.Fatalf("debugExecutionLine for sourceReference > 0 = %d, want -1", got)
	}

	missing := filepath.Join(root, "missing_stdlib.py")
	h.app.post(func(a *App) {
		a.applyDebugUpdate(p, session, core.DebugUpdate{
			State: "paused",
			Events: []core.DebugEvent{{
				Type: "operationCompleted",
				Result: &core.DebugOperationResult{
					Kind: "stackTrace",
					StackFrames: []core.DebugStackFrame{{
						ID: 2, Name: "missing", SourcePath: missing, Line: 3, Column: 1,
					}},
				},
			}},
		}, nil)
	})
	awaitStateWithin(t, h, 10*time.Second, "missing-file background read settles", func() bool {
		return !p.docs.opening[missing]
	})
	h.settle()
	if selected := p.selectedDocument(p.docs.group); selected == nil || selected.path != aPath {
		t.Fatalf("selected doc = %v, want %s", selected, aPath)
	}
	if len(h.app.notifications.list) != 0 {
		t.Fatalf("missing stopped source created unexpected notifications: %+v", h.app.notifications.list)
	}
	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, ev := range logger.events {
		if ev.Event == documentEventOpenFailed {
			t.Fatalf("missing stopped source logged %s: %+v", ev.Event, ev)
		}
	}
}

// gatedDecodeKernel pauses DecodeFileBytes for a target file content marker so a test can
// deterministically verify stale async auto-reveals are discarded.
type gatedDecodeKernel struct {
	*testKernel
	marker  string
	wake    func()
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (k *gatedDecodeKernel) DecodeFileBytes(ctx context.Context, data []byte, encoding string) (core.DecodedFile, error) {
	if strings.Contains(string(data), k.marker) {
		k.once.Do(func() {
			close(k.entered)
			if k.wake != nil {
				k.wake()
			}
		})
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.DecodedFile{}, ctx.Err()
		}
	}
	return k.testKernel.DecodeFileBytes(ctx, data, encoding)
}

// TestDebugRapidStepDiscardsStaleFileOpen verifies that if a slow auto-reveal file read finishes
// after the debugger stepped onward (or resumed), the stale file does not hijack the active tab.
func TestDebugRapidStepDiscardsStaleFileOpen(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.py")
	slowPath := filepath.Join(root, "slow.py")
	fastPath := filepath.Join(root, "fast.py")
	if err := os.WriteFile(aPath, []byte("a1\na2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(slowPath, []byte("\xef\xbb\xbfSLOW_MARKER\nline2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fastPath, []byte("fast1\nfast2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	gate := &gatedDecodeKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		marker:     "SLOW_MARKER",
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate.release) }) }
	defer release()

	h := newHarness(t, gate)
	gate.wake = func() { h.app.post(func(*App) {}) }
	h.open(root)
	p := h.app.project
	h.app.openFileAtPosition(p, aPath, 0, 0)
	h.settle()

	session := &debugSession{id: "rapid", generation: 1}
	p.debug.addSession(session)
	p.debug.generation = 1
	defer p.debug.removeSession(session)

	// Step 1 stops in slow.py (unopened) and blocks inside DecodeFileBytes.
	h.app.post(func(a *App) {
		a.applyDebugUpdate(p, session, core.DebugUpdate{
			State: "paused",
			Events: []core.DebugEvent{{
				Type: "operationCompleted",
				Result: &core.DebugOperationResult{
					Kind: "stackTrace",
					StackFrames: []core.DebugStackFrame{{
						ID: 1, Name: "slow", SourcePath: slowPath, Line: 2, Column: 1,
					}},
				},
			}},
		}, nil)
	})
	awaitStateWithin(t, h, 10*time.Second, "slow.py enters decode", func() bool {
		select {
		case <-gate.entered:
			return true
		default:
			return false
		}
	})

	// Step 2 stops in fast.py before slow.py finishes reading.
	h.app.post(func(a *App) {
		a.applyDebugUpdate(p, session, core.DebugUpdate{
			State: "paused",
			Events: []core.DebugEvent{{
				Type: "operationCompleted",
				Result: &core.DebugOperationResult{
					Kind: "stackTrace",
					StackFrames: []core.DebugStackFrame{{
						ID: 2, Name: "fast", SourcePath: fastPath, Line: 2, Column: 1,
					}},
				},
			}},
		}, nil)
	})
	awaitStateWithin(t, h, 10*time.Second, "fast.py opens and becomes selected", func() bool {
		selected := p.selectedDocument(p.docs.group)
		return selected != nil && selected.path == fastPath
	})

	// Release slow.py: its stale read must not replace fast.py or open a stale tab.
	release()
	awaitStateWithin(t, h, 10*time.Second, "slow.py background read finishes", func() bool {
		return !p.docs.opening[slowPath]
	})
	h.settle()
	if selected := p.selectedDocument(p.docs.group); selected == nil || selected.path != fastPath {
		t.Fatalf("stale slow.py hijacked active document: got %v, want %s", selected, fastPath)
	}
	if p.docs.byPath(slowPath) != nil {
		t.Fatal("stale slow.py should not have opened a tab")
	}
}

// TestDebugRevealAndGutterNormalizePathAndSymlinkAlias checks uncleaned paths and symlinked
// workspace roots (such as macOS /var -> /private/var) reuse the existing tab and highlight the line.
func TestDebugRevealAndGutterNormalizePathAndSymlinkAlias(t *testing.T) {
	for _, opened := range []string{"alias", "canonical"} {
		t.Run(opened, func(t *testing.T) { checkDebugAlias(t, opened) })
	}
}

func checkDebugAlias(t *testing.T, opened string) {
	t.Helper()
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	linkDir := filepath.Join(base, "link")
	if err := os.MkdirAll(filepath.Join(realDir, "pkg"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "pkg", "mod.py"), []byte("def f():\n    return 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(linkDir)
	p := h.app.project

	realResolved, err := filepath.EvalSymlinks(realDir)
	if err != nil {
		t.Fatal(err)
	}
	openRoot, adapterRoot := linkDir, realResolved
	if opened == "canonical" {
		openRoot, adapterRoot = realResolved, linkDir
	}
	openFile := filepath.Join(openRoot, "pkg", "mod.py")
	h.app.openFileAtPosition(p, openFile, 0, 0)
	h.settle()
	if opened == "alias" {
		h.app.post(func(a *App) { a.ensureDebugCanonicalRoot(p) })
		awaitStateWithin(t, h, 10*time.Second, "canonical root alias resolved", func() bool {
			return p.debug.canonicalRoot != ""
		})
	}

	session := &debugSession{id: "alias", generation: 1}
	p.debug.addSession(session)
	p.debug.generation = 1
	defer p.debug.removeSession(session)

	// Preserve the uncleaned segment; filepath.Join would remove it.
	adapterPath := adapterRoot + filepath.FromSlash("/pkg/../pkg/mod.py")
	h.app.post(func(a *App) {
		a.applyDebugUpdate(p, session, core.DebugUpdate{
			State: "paused",
			Events: []core.DebugEvent{{
				Type: "operationCompleted",
				Result: &core.DebugOperationResult{
					Kind: "stackTrace",
					StackFrames: []core.DebugStackFrame{{
						ID: 1, Name: "f", SourcePath: adapterPath, Line: 2, Column: 5,
					}},
				},
			}},
		}, nil)
	})
	h.settle()

	awaitStateWithin(t, h, 10*time.Second, "first stop and canonical lookup complete", func() bool {
		return p.debug.canonicalRootDone && len(p.docs.opening) == 0
	})
	h.settle()
	if len(p.docs.list) != 1 {
		t.Fatalf("open docs = %d, want 1 (canonical alias must not open duplicate tab)", len(p.docs.list))
	}
	d := p.docs.byPath(openFile)
	if d == nil {
		t.Fatalf("missing document for %s", openFile)
	}
	if line, col := d.view.CaretUTF16(); line != 1 || col != 4 {
		t.Fatalf("caret = (%d,%d), want (1,4)", line, col)
	}
	if d.debugGutter.execution != 1 {
		t.Fatalf("execution line = %d, want 1", d.debugGutter.execution)
	}
	if allocs := testing.AllocsPerRun(100, func() { debugExecutionLine(p, d.path) }); allocs != 0 {
		t.Fatalf("execution-line paint allocated %v times per call", allocs)
	}
}
