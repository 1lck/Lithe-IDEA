package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// A control request can return before its continued/stopped event arrives.
func (k *gatedDecodeKernel) ExecuteDebug(context.Context, string, string, string, *int64, string) (core.DebugUpdate, error) {
	return core.DebugUpdate{State: "paused"}, nil
}

func (k *gatedDecodeKernel) ExecuteDebugThread(context.Context, string, string, string, int64) (core.DebugUpdate, error) {
	return core.DebugUpdate{State: "paused"}, nil
}

func TestDebugInFlightSourcePriority(t *testing.T) {
	for _, action := range []string{"continue", "stepIn", "resume selected thread", "continued", "terminated", "stop", "switch tab", "open another file", "explicit first", "explicit upgrade"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			slow, other := filepath.Join(root, "slow.py"), filepath.Join(root, "other.py")
			if err := os.WriteFile(slow, []byte("\xef\xbb\xbfHELD_SOURCE\nsecond\nthird\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(other, []byte("elsewhere"), 0o600); err != nil {
				t.Fatal(err)
			}
			gate := &gatedDecodeKernel{testKernel: &testKernel{Client: core.NewClient()}, marker: "HELD_SOURCE", entered: make(chan struct{}), release: make(chan struct{})}
			release := sync.OnceFunc(func() { close(gate.release) })
			defer release()
			h := newHarness(t, gate)
			gate.wake = func() { h.app.post(func(*App) {}) }
			h.open(root)
			p := h.app.project
			if action == "switch tab" {
				h.app.openFile(p, other)
				h.settle()
				first := filepath.Join(root, "first.py")
				if err := os.WriteFile(first, []byte("first"), 0o600); err != nil {
					t.Fatal(err)
				}
				h.app.openFile(p, first)
				h.settle()
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			session := &debugSession{id: "priority", generation: 1, ctx: ctx, cancel: cancel, startupDone: make(chan struct{})}
			close(session.startupDone)
			p.debug.addSession(session)
			defer p.debug.removeSession(session)
			p.debug.generation, p.debug.state = 1, "paused"
			frame := core.DebugStackFrame{SourcePath: slow, Line: 2, Column: 1}
			if action == "explicit first" {
				h.app.openFileAtPosition(p, slow, 2, 2)
			} else {
				h.app.revealDebugFrame(p, session, frame)
			}
			awaitStateWithin(t, h, 10*time.Second, "source read is in flight", func() bool {
				select {
				case <-gate.entered:
					return true
				default:
					return false
				}
			})
			switch action {
			case "continue", "stepIn":
				h.app.executeDebug(p, action)
			case "resume selected thread":
				p.debug.selectedThread = 1
				p.debug.capabilities = &core.DebugCapabilities{SupportsSingleThreadExecutionRequests: true}
				h.app.executeDebugThread(p, 1)
			case "continued", "terminated":
				h.app.applyDebugUpdate(p, session, core.DebugUpdate{State: "running", Events: []core.DebugEvent{{Type: action}}}, nil)
			case "stop":
				h.app.stopDebug(p)
			case "switch tab":
				h.app.selectDocument(p, p.docs.byPath(other).id)
			case "open another file":
				h.app.openFile(p, other)
			case "explicit first":
				h.app.revealDebugFrame(p, session, frame)
			case "explicit upgrade":
				h.app.openFileAtPosition(p, slow, 2, 2)
				h.app.applyDebugUpdate(p, session, core.DebugUpdate{State: "running", Events: []core.DebugEvent{{Type: "continued"}}}, nil)
			}
			release()
			awaitStateWithin(t, h, 10*time.Second, "source read completes", func() bool { return !p.docs.opening[slow] })
			h.settle()
			doc := p.docs.byPath(slow)
			if action == "explicit first" || action == "explicit upgrade" {
				if doc == nil || p.selectedDocument(p.docs.group) != doc {
					t.Fatal("the explicit request was discarded")
				}
				if line, col := doc.view.CaretUTF16(); line != 2 || col != 2 {
					t.Fatalf("caret = (%d,%d), want explicit (2,2)", line, col)
				}
			} else if doc != nil {
				t.Fatal("late debugger read opened a stale tab")
			}
			if action == "switch tab" || action == "open another file" {
				if selected := p.selectedDocument(p.docs.group); selected == nil || selected.path != other {
					t.Fatal("explicitly selected tab did not retain focus")
				}
			}
		})
	}
}

func TestDebugNoWorkspaceRefusesRelativeSource(t *testing.T) {
	for _, p := range []*project{nil, {}} {
		if path, ok := debugFramePath(p, "relative.py"); ok {
			t.Fatalf("resolved relative path %q without a workspace", path)
		}
	}
}

func TestDebugUnknownLineOpensOnlyOnClick(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "unknown.py")
	if err := os.WriteFile(source, []byte("first\nsecond\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := debugHarness(t)
	p := openDebugPanel(t, h, root)
	frame := core.DebugStackFrame{ID: 1, Name: "unknownLine", SourcePath: source}
	session := &debugSession{id: "unknown-line"}
	p.debug.addSession(session)
	defer p.debug.removeSession(session)
	p.debug.state = "paused"
	p.debug.frames = []core.DebugStackFrame{frame}
	p.debug.section = debugSectionThreads
	h.app.revealDebugFrame(p, session, frame)
	h.redraw()
	if p.docs.byPath(source) != nil {
		t.Fatal("unknown line triggered an automatic reveal")
	}
	h.press(h.hitLabeled(frame.Name))
	h.settle()
	doc := p.docs.byPath(source)
	if doc == nil {
		t.Fatal("click did not open the source")
	}
	if line, col := doc.view.CaretUTF16(); line != 0 || col != 0 || doc.debugGutter.execution != -1 {
		t.Fatalf("unknown line: caret=(%d,%d), execution=%d", line, col, doc.debugGutter.execution)
	}
}

func TestDebugRemoteMissingExternalSourceIsQuiet(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	p := h.openRemoteTestProject(t)
	session := &debugSession{id: "remote-source"}
	p.debug.addSession(session)
	defer p.debug.removeSession(session)
	p.debug.state = "paused"
	missing := remoteTestHome + "/outside/missing.py"
	k.mu.Lock()
	before := len(k.fileSessions)
	k.mu.Unlock()
	notifications := len(h.app.notifications.list)
	h.app.revealDebugFrame(p, session, core.DebugStackFrame{SourcePath: missing, Line: 3})
	h.settle()
	k.mu.Lock()
	reads := len(k.fileSessions) - before
	k.mu.Unlock()
	if reads == 0 || len(h.app.notifications.list) != notifications || len(p.docs.list) != 0 {
		t.Fatalf("host reads=%d, new notifications=%d, open documents=%d", reads, len(h.app.notifications.list)-notifications, len(p.docs.list))
	}
	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, ev := range logger.events {
		if ev.Event == documentEventOpenFailed {
			t.Fatal("missing host source logged an open failure")
		}
	}
}
