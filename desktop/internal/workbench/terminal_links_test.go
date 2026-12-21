package workbench

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/vivaui/viva/gfx"
)

type syncLevelLog struct {
	opRecordingLog
	mu     sync.Mutex
	events []leveledEvent
}

func (l *syncLevelLog) Emit(level core.LogLevel, event, op string, fields map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, leveledEvent{level: level, event: event, fields: fields})
}

func (l *syncLevelLog) hasEvent(level core.LogLevel, event, operation, reason string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, ev := range l.events {
		if ev.level != level || ev.event != event {
			continue
		}
		if operation != "" && ev.fields["operation"] != operation {
			continue
		}
		if reason != "" && ev.fields["reason"] != reason {
			continue
		}
		return true
	}
	return false
}

func (l *syncLevelLog) count(event string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, ev := range l.events {
		if ev.event == event {
			n++
		}
	}
	return n
}

func (l *syncLevelLog) snapshot() []leveledEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]leveledEvent, len(l.events))
	copy(out, l.events)
	return out
}

type failingTerminalLinkKernel struct {
	*testKernel
	err error
}

func (k *failingTerminalLinkKernel) ParseTerminalLinkTargets(context.Context, core.TerminalLinkTargetRequest) ([]*core.TerminalLinkTarget, error) {
	return nil, k.err
}

type gatedTerminalLinkKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
	done    chan struct{}
	err     error
	once    sync.Once
}

func (k *gatedTerminalLinkKernel) ParseTerminalLinkTargets(ctx context.Context, req core.TerminalLinkTargetRequest) ([]*core.TerminalLinkTarget, error) {
	if k.done != nil {
		defer close(k.done)
	}
	k.once.Do(func() { close(k.entered) })
	select {
	case <-k.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if k.err != nil {
		return nil, k.err
	}
	return k.testKernel.ParseTerminalLinkTargets(ctx, req)
}

func openLocalTestTerminal(t *testing.T, h *harness, dir string) *terminal {
	t.Helper()
	p := h.app.project
	term := h.app.newTerminalWith(p, terminalOptions{dir: dir, activate: true})
	if term == nil {
		t.Fatal("failed to create terminal")
	}
	return term
}

func fileURIWithPath(path string) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return (&url.URL{Scheme: "file", Path: slash}).String()
}

func TestTerminalLinkOpensFileURIAndMailto(t *testing.T) {
	t.Run("file URI with percent-encoded space and line column", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		root := t.TempDir()
		dir := filepath.Join(root, "sub dir")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "hello world.txt")
		if err := os.WriteFile(file, []byte("one\ntwo three four\nthree\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		term := openLocalTestTerminal(t, h, root)
		uri := fileURIWithPath(file) + ":2:4"
		h.app.openTerminalLink(h.app.project, term, uri, true)
		awaitStateWithin(t, h, 5*time.Second, "file URI opened", func() bool {
			return len(h.app.project.docs.list) == 1
		})
		d := h.app.project.docs.list[0]
		if d.path != file {
			t.Fatalf("opened %q, want %q", d.path, file)
		}
		if line, col := d.view.Caret(); line != 1 || col != 3 {
			t.Fatalf("caret = (%d, %d), want (1, 3)", line, col)
		}
	})

	t.Run("mailto invokes openURL", func(t *testing.T) {
		prevOpen := openURL
		var mu sync.Mutex
		var opened string
		openURL = func(addr string) error {
			mu.Lock()
			opened = addr
			mu.Unlock()
			return nil
		}
		t.Cleanup(func() { openURL = prevOpen })

		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		term := openLocalTestTerminal(t, h, h.app.project.root)
		const mail = "mailto:user@example.test"
		h.app.openTerminalLink(h.app.project, term, mail, true)
		awaitStateWithin(t, h, 5*time.Second, "openURL called", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return opened != ""
		})
		mu.Lock()
		got := opened
		mu.Unlock()
		if got != mail {
			t.Fatalf("openURL got %q, want %q", got, mail)
		}
	})

	t.Run("https invokes openURL", func(t *testing.T) {
		prevOpen := openURL
		var mu sync.Mutex
		var opened string
		openURL = func(addr string) error {
			mu.Lock()
			opened = addr
			mu.Unlock()
			return nil
		}
		t.Cleanup(func() { openURL = prevOpen })

		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		term := openLocalTestTerminal(t, h, h.app.project.root)
		const web = "https://example.test/docs"
		h.app.openTerminalLink(h.app.project, term, web, true)
		awaitStateWithin(t, h, 5*time.Second, "openURL called", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return opened != ""
		})
		mu.Lock()
		got := opened
		mu.Unlock()
		if got != web {
			t.Fatalf("openURL got %q, want %q", got, web)
		}
	})
}

func TestTerminalLinkRelativeTildeAndCaretPreservation(t *testing.T) {
	t.Run("relative path resolves against terminal dir", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		root := t.TempDir()
		termDir := filepath.Join(root, "pkg")
		subDir := filepath.Join(termDir, "sub")
		if err := os.MkdirAll(subDir, 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(subDir, "foo.go")
		content := "line1\nline2\n0123456789\nline4\n"
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		term := openLocalTestTerminal(t, h, termDir)
		h.app.openTerminalLink(h.app.project, term, "sub/foo.go:3:5", false)
		awaitStateWithin(t, h, 5*time.Second, "relative file opened", func() bool {
			return len(h.app.project.docs.list) == 1
		})
		d := h.app.project.docs.list[0]
		if d.path != file {
			t.Fatalf("opened %q, want %q", d.path, file)
		}
		if line, col := d.view.Caret(); line != 2 || col != 4 {
			t.Fatalf("caret = (%d, %d), want (2, 4)", line, col)
		}

		// Re-opening without :line preserves existing caret position.
		h.app.openTerminalLink(h.app.project, term, "sub/foo.go", false)
		h.settle()
		if line, col := d.view.Caret(); line != 2 || col != 4 {
			t.Fatalf("caret after line-less open = (%d, %d), want preserved (2, 4)", line, col)
		}
	})

	t.Run("tilde expands via terminalUserHomeDir", func(t *testing.T) {
		prevHome := terminalUserHomeDir
		fakeHome := t.TempDir()
		terminalUserHomeDir = func() (string, error) { return fakeHome, nil }
		t.Cleanup(func() { terminalUserHomeDir = prevHome })

		notesDir := filepath.Join(fakeHome, "notes")
		if err := os.MkdirAll(notesDir, 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(notesDir, "todo.md")
		if err := os.WriteFile(file, []byte("first\nsecond\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		term := openLocalTestTerminal(t, h, h.app.project.root)
		h.app.openTerminalLink(h.app.project, term, "~/notes/todo.md:2", false)
		awaitStateWithin(t, h, 5*time.Second, "tilde file opened", func() bool {
			return len(h.app.project.docs.list) == 1
		})
		d := h.app.project.docs.list[0]
		if d.path != file {
			t.Fatalf("opened %q, want %q", d.path, file)
		}
		if line, col := d.view.Caret(); line != 1 || col != 0 {
			t.Fatalf("caret = (%d, %d), want (1, 0)", line, col)
		}
	})
}

func TestTerminalLinkRejectsUnsafeAndInvalidTargets(t *testing.T) {
	t.Run("disallowed schemes never invoke openURL", func(t *testing.T) {
		prevOpen := openURL
		called := false
		openURL = func(string) error {
			called = true
			return nil
		}
		t.Cleanup(func() { openURL = prevOpen })

		for _, target := range []string{
			"ssh://evil.example/host",
			"javascript://alert(1)",
			"ftp://example.test/a",
			"mailto:",
			"mailto://host",
			"http:///path",
		} {
			t.Run(target, func(t *testing.T) {
				logger := &syncLevelLog{}
				h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
				h.app.logSink = logger
				h.open(t.TempDir())
				term := openLocalTestTerminal(t, h, h.app.project.root)
				h.app.openTerminalLink(h.app.project, term, target, true)
				awaitStateWithin(t, h, 5*time.Second, "rejection logged", func() bool {
					return logger.hasEvent(core.LevelWarn, operationRejectedEvent, "terminal_link_open", "unsupported_scheme")
				})
				if called {
					t.Fatalf("openURL was called for disallowed target %q", target)
				}
			})
		}
	})

	t.Run("explicit missing path notifies and logs", func(t *testing.T) {
		logger := &syncLevelLog{}
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.app.logSink = logger
		h.open(t.TempDir())
		term := openLocalTestTerminal(t, h, h.app.project.root)
		wantMsg := i18n.Shared(h.app.language(), "desktop.terminal.linkMissing")
		h.app.openTerminalLink(h.app.project, term, "missing/file.go:10", false)
		awaitStateWithin(t, h, 5*time.Second, "missing link notified", func() bool {
			return h.notified(wantMsg) && logger.hasEvent(core.LevelWarn, operationRejectedEvent, "terminal_link_open", "target_missing")
		})
	})

	t.Run("bare non-file word silently ignored", func(t *testing.T) {
		logger := &syncLevelLog{}
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.app.logSink = logger
		h.open(t.TempDir())
		term := openLocalTestTerminal(t, h, h.app.project.root)
		h.app.openTerminalLink(h.app.project, term, "hello", false)
		awaitStateWithin(t, h, 5*time.Second, "action logged", func() bool {
			return logger.count("app.action.performed") == 1
		})
		h.settle()
		if len(h.app.notifications.list) != 0 {
			t.Fatalf("unexpected notifications: %d", len(h.app.notifications.list))
		}
		if logger.count(operationRejectedEvent) != 0 || logger.count(operationFailedEvent) != 0 {
			t.Fatalf("unexpected failure/rejection events: %+v", logger.snapshot())
		}
	})

	t.Run("directory notifies not a file", func(t *testing.T) {
		logger := &syncLevelLog{}
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.app.logSink = logger
		root := t.TempDir()
		sub := filepath.Join(root, "folder")
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		term := openLocalTestTerminal(t, h, root)
		wantMsg := i18n.Shared(h.app.language(), "desktop.terminal.linkNotFile")
		h.app.openTerminalLink(h.app.project, term, "folder/", false)
		awaitStateWithin(t, h, 5*time.Second, "not-a-file notified", func() bool {
			return h.notified(wantMsg) && logger.hasEvent(core.LevelWarn, operationRejectedEvent, "terminal_link_open", "not_a_file")
		})
	})
}

func TestTerminalLinkRemoteWorkspace(t *testing.T) {
	t.Run("relative workspace file and outside host file", func(t *testing.T) {
		h, k, _, _ := remoteWorkspaceHarness(t)
		k.files = map[string][]byte{
			remoteTestHome + "/project/sub/main.go": []byte("package main\nfunc main() {\n\tprintln(1)\n}\n"),
			"/etc/hosts":                            []byte("127.0.0.1 localhost\n"),
		}
		p := h.openRemoteTestProject(t)
		term := openLocalTestTerminal(t, h, filepath.Join(p.root, "sub"))

		// Relative path resolves against remoteTerminalDir(term.dir) = /home/dev/project/sub.
		h.app.openTerminalLink(p, term, "main.go:3:2", false)
		wantWorkspace := filepath.Join(p.root, "sub", "main.go")
		awaitStateWithin(t, h, 5*time.Second, "remote workspace file opened", func() bool {
			return p.docs.byPath(wantWorkspace) != nil
		})
		d := p.docs.byPath(wantWorkspace)
		if line, col := d.view.Caret(); line != 2 || col != 1 {
			t.Fatalf("remote caret = (%d, %d), want (2, 1)", line, col)
		}

		// Host path outside workspace maps to HostNamedPath.
		h.app.openTerminalLink(p, term, "/etc/hosts", false)
		wantOutside, ok := remoteplaceholder.HostNamedPath(p.root, "/etc/hosts")
		if !ok {
			t.Fatal("HostNamedPath failed for /etc/hosts")
		}
		awaitStateWithin(t, h, 5*time.Second, "remote outside host file opened", func() bool {
			return p.docs.byPath(wantOutside) != nil
		})
	})

	t.Run("missing file and stat error logged without path leak", func(t *testing.T) {
		h, k, _, _ := remoteWorkspaceHarness(t)
		logger := &syncLevelLog{}
		h.app.logSink = logger
		p := h.openRemoteTestProject(t)
		term := openLocalTestTerminal(t, h, p.root)
		wantMissing := i18n.Shared(h.app.language(), "desktop.terminal.linkMissing")

		h.app.openTerminalLink(p, term, "does/not-exist.go:1", false)
		awaitStateWithin(t, h, 5*time.Second, "remote missing notified", func() bool {
			return h.notified(wantMissing) && logger.hasEvent(core.LevelWarn, operationRejectedEvent, "terminal_link_open", "target_missing")
		})

		k.mu.Lock()
		k.fileErr = &core.Error{Command: "remote.stat", Code: core.CodePermissionDenied, Message: "denied /secret/host/path"}
		k.mu.Unlock()
		h.app.openTerminalLink(p, term, "sub/secret.go:1", false)
		awaitStateWithin(t, h, 5*time.Second, "remote stat failure logged", func() bool {
			return logger.hasEvent(core.LevelError, operationFailedEvent, "terminal_link_open", "")
		})
		for _, ev := range logger.snapshot() {
			if ev.event == operationFailedEvent {
				if msg, _ := ev.fields["error"].(string); strings.Contains(msg, "/secret/host/path") {
					t.Fatalf("remote stat error leaked host path: %q", msg)
				}
			}
		}
	})

	t.Run("NOT_A_DIRECTORY treated as missing target", func(t *testing.T) {
		h, k, _, _ := remoteWorkspaceHarness(t)
		logger := &syncLevelLog{}
		h.app.logSink = logger
		p := h.openRemoteTestProject(t)
		term := openLocalTestTerminal(t, h, p.root)
		wantMissing := i18n.Shared(h.app.language(), "desktop.terminal.linkMissing")

		notDirErr := &core.Error{
			Command: "remote.hostRequest",
			Code:    core.CodeProcessFailed,
			Message: "not a directory",
			Details: `{"remoteCode":"NOT_A_DIRECTORY"}`,
		}
		k.mu.Lock()
		k.fileErr = notDirErr
		k.mu.Unlock()
		h.app.openTerminalLink(p, term, "README.md/sub", false)
		awaitStateWithin(t, h, 5*time.Second, "remote NOT_A_DIRECTORY notified as missing", func() bool {
			return h.notified(wantMissing) && logger.hasEvent(core.LevelWarn, operationRejectedEvent, "terminal_link_open", "target_missing")
		})
		if logger.count(operationFailedEvent) != 0 {
			t.Fatalf("unexpected operationFailed for NOT_A_DIRECTORY: %+v", logger.snapshot())
		}

		// Bare non-explicit token (no separator or line suffix) is silently ignored.
		nonExplicitLogger := &syncLevelLog{}
		h.app.logSink = nonExplicitLogger
		h.app.notifications.list = nil
		k.mu.Lock()
		k.fileErr = notDirErr
		k.mu.Unlock()
		h.app.openTerminalLink(p, term, "README.md", false)
		awaitStateWithin(t, h, 5*time.Second, "non-explicit action logged", func() bool {
			return nonExplicitLogger.count("app.action.performed") == 1
		})
		h.settle()
		if len(h.app.notifications.list) != 0 || nonExplicitLogger.count(operationRejectedEvent) != 0 || nonExplicitLogger.count(operationFailedEvent) != 0 {
			t.Fatalf("unexpected feedback for non-explicit NOT_A_DIRECTORY: notices=%d events=%+v", len(h.app.notifications.list), nonExplicitLogger.snapshot())
		}
	})

	t.Run("disconnected remote keeps web URLs working and rejects files", func(t *testing.T) {
		prevOpen := openURL
		var mu sync.Mutex
		var opened string
		openURL = func(addr string) error {
			mu.Lock()
			opened = addr
			mu.Unlock()
			return nil
		}
		t.Cleanup(func() { openURL = prevOpen })

		h, _, _, _ := remoteWorkspaceHarness(t)
		logger := &syncLevelLog{}
		h.app.logSink = logger
		p := h.openRemoteTestProject(t)
		term := openLocalTestTerminal(t, h, p.root)
		p.remote.binding.Detach()

		h.app.openTerminalLink(p, term, "https://example.test/offline", true)
		awaitStateWithin(t, h, 5*time.Second, "web URL opened while detached", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return opened == "https://example.test/offline"
		})

		wantDisconnected := i18n.Shared(h.app.language(), "desktop.remote.terminal.notConnected")
		h.app.openTerminalLink(p, term, "src/main.go:2", false)
		awaitStateWithin(t, h, 5*time.Second, "detached file rejected", func() bool {
			return h.notified(wantDisconnected) && logger.hasEvent(core.LevelWarn, operationRejectedEvent, "terminal_link_open", "remote_disconnected")
		})
	})
}

func TestTerminalLinkClosedTerminalAndCoreFailure(t *testing.T) {
	t.Run("closing terminal drops in-flight result", func(t *testing.T) {
		kernel := &gatedTerminalLinkKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			entered:    make(chan struct{}),
			release:    make(chan struct{}),
			done:       make(chan struct{}),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		root := t.TempDir()
		file := filepath.Join(root, "late.txt")
		if err := os.WriteFile(file, []byte("hello\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		term := openLocalTestTerminal(t, h, root)
		h.app.openTerminalLink(h.app.project, term, "late.txt:1", false)

		awaitStateWithin(t, h, 5*time.Second, "ParseTerminalLinkTargets to start", func() bool {
			select {
			case <-kernel.entered:
				return true
			default:
				return false
			}
		})
		h.app.closeTerminal(h.app.project, term.id)
		close(kernel.release)
		awaitStateWithin(t, h, 5*time.Second, "ParseTerminalLinkTargets to return", func() bool {
			select {
			case <-kernel.done:
				return true
			default:
				return false
			}
		})
		h.settle()
		if len(h.app.project.docs.list) != 0 {
			t.Fatalf("closed terminal opened %d documents, want 0", len(h.app.project.docs.list))
		}
	})

	t.Run("closing terminal drops in-flight error and rejection", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			target string
			err    error
		}{
			{name: "parse error", target: "https://example.test", err: errors.New("late failure")},
			{name: "missing file rejection", target: "missing/late.txt:1"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				logger := &syncLevelLog{}
				kernel := &gatedTerminalLinkKernel{
					testKernel: &testKernel{Client: core.NewClient()},
					entered:    make(chan struct{}),
					release:    make(chan struct{}),
					done:       make(chan struct{}),
					err:        tc.err,
				}
				h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
				h.app.logSink = logger
				h.open(t.TempDir())
				term := openLocalTestTerminal(t, h, h.app.project.root)
				h.app.openTerminalLink(h.app.project, term, tc.target, true)

				awaitStateWithin(t, h, 5*time.Second, "ParseTerminalLinkTargets to start", func() bool {
					select {
					case <-kernel.entered:
						return true
					default:
						return false
					}
				})
				h.app.closeTerminal(h.app.project, term.id)
				close(kernel.release)
				awaitStateWithin(t, h, 5*time.Second, "ParseTerminalLinkTargets to return", func() bool {
					select {
					case <-kernel.done:
						return true
					default:
						return false
					}
				})
				h.settle()
				if len(h.app.notifications.list) != 0 {
					t.Fatalf("closed terminal showed %d notifications, want 0", len(h.app.notifications.list))
				}
				if logger.count(operationFailedEvent) != 0 || logger.count(operationRejectedEvent) != 0 {
					t.Fatalf("closed terminal logged unexpected failure/rejection: %+v", logger.snapshot())
				}
			})
		}
	})

	t.Run("core parse error logs and notifies on explicit link", func(t *testing.T) {
		logger := &syncLevelLog{}
		kernel := &failingTerminalLinkKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			err:        errors.New("core link parser boom"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		h.app.logSink = logger
		h.open(t.TempDir())
		term := openLocalTestTerminal(t, h, h.app.project.root)
		wantMsg := h.app.text.Terminal.OpenLinkFailed("core link parser boom")

		h.app.openTerminalLink(h.app.project, term, "https://example.test", true)
		awaitStateWithin(t, h, 5*time.Second, "core failure notified", func() bool {
			return h.notified(wantMsg) && logger.hasEvent(core.LevelError, operationFailedEvent, "terminal_link_open", "")
		})
	})
}

func TestTerminalLinkOpensFromPointerClick(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	t.Run("plain text path click", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		root := t.TempDir()
		file := filepath.Join(root, "clicked.txt")
		if err := os.WriteFile(file, []byte("alpha\nbeta\ngamma\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		term := h.app.newTerminalWith(p, terminalOptions{
			shell:        "/bin/sh",
			args:         []string{"-c", "printf 'clicked.txt:2:3\\r\\n'; exec cat"},
			dir:          root,
			activate:     true,
			runImmediate: true,
		})
		if term == nil {
			t.Fatal("terminal was not created")
		}
		if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
			h.click(center(h.button(itemTerminal)))
		}
		h.awaitTerminal(term, "clicked.txt:2:3")
		h.settle()
		var hitRect gfx.Rect
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.ID == term.hit {
				hitRect = hit.Bounds
				break
			}
		}
		if hitRect.Width <= 0 || hitRect.Height <= 0 {
			t.Fatal("terminal grid hit rect not found")
		}
		ev := gfx.PointerEvent{
			Kind:      gfx.PointerDown,
			Button:    gfx.PointerButtonPrimary,
			Modifiers: primaryModifier(),
			Target:    term.hit,
			X:         hitRect.X + 18,
			Y:         hitRect.Y + 14,
		}
		if _, handled := term.view.Pointer(ev); !handled {
			t.Fatal("modified pointer click on plain-text path was not handled")
		}
		awaitStateWithin(t, h, 5*time.Second, "clicked file opened", func() bool {
			return p.docs.byPath(file) != nil
		})
		if line, col := p.docs.byPath(file).view.Caret(); line != 1 || col != 2 {
			t.Fatalf("caret = (%d, %d), want (1, 2)", line, col)
		}
	})

	t.Run("OSC 8 file URI click", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		root := t.TempDir()
		file := filepath.Join(root, "osc.txt")
		if err := os.WriteFile(file, []byte("one\ntwo\nthree\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		uri := fileURIWithPath(file) + ":3:2"
		cmd := fmt.Sprintf("printf '\\033]8;;%s\\007OPENME\\033]8;;\\007\\r\\n'; exec cat", uri)
		h.open(root)
		p := h.app.project
		term := h.app.newTerminalWith(p, terminalOptions{
			shell:        "/bin/sh",
			args:         []string{"-c", cmd},
			dir:          root,
			activate:     true,
			runImmediate: true,
		})
		if term == nil {
			t.Fatal("terminal was not created")
		}
		if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
			h.click(center(h.button(itemTerminal)))
		}
		h.awaitTerminal(term, "OPENME")
		h.settle()
		var hitRect gfx.Rect
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.ID == term.hit {
				hitRect = hit.Bounds
				break
			}
		}
		if hitRect.Width <= 0 || hitRect.Height <= 0 {
			t.Fatal("terminal grid hit rect not found")
		}
		ev := gfx.PointerEvent{
			Kind:      gfx.PointerDown,
			Button:    gfx.PointerButtonPrimary,
			Modifiers: primaryModifier(),
			Target:    term.hit,
			X:         hitRect.X + 18,
			Y:         hitRect.Y + 14,
		}
		if _, handled := term.view.Pointer(ev); !handled {
			t.Fatal("modified pointer click on OSC 8 link was not handled")
		}
		awaitStateWithin(t, h, 5*time.Second, "OSC 8 file opened", func() bool {
			return p.docs.byPath(file) != nil
		})
		if line, col := p.docs.byPath(file).view.Caret(); line != 2 || col != 1 {
			t.Fatalf("caret = (%d, %d), want (2, 1)", line, col)
		}
	})
}
