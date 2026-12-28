package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// A process view (plan API-13) is a window body the plugin draws in its own backend process. The
// two processes find each other here: the host listens on a socket only the user can reach, calls
// the declared function with its path, and takes the one connection the backend opens. What travels
// on the connection is the picture protocol of the toolkit both sides draw with, which this
// package does not read. The connection is the window: it keeps the backend from counting as idle,
// and closing it closes the window.

const (
	// processViewTimeout bounds the call that opens a view. The function connects and returns, so
	// only one that hangs gets near it.
	processViewTimeout = 30 * time.Second
	// processViewQueueWait is how long a connection may still take to come out of the listener's
	// queue once the function has returned. One the backend opened is there already.
	processViewQueueWait = time.Second
	// maxSocketPath is the longest path a socket address holds on every platform.
	maxSocketPath = 100
)

// ErrProcessViewNotConnected is a process view whose function returned without connecting.
var ErrProcessViewNotConnected = errors.New("the plugin did not open its window")

// ProcessViewSurface names the declaration a process view shows: exactly one of the three IDs.
type ProcessViewSurface struct {
	ToolWindowID string `json:"toolWindowID,omitempty"`
	WindowID     string `json:"windowID,omitempty"`
	// CustomEditorID is the ui.customEditors entry, and Document what it edits.
	CustomEditorID string          `json:"customEditorID,omitempty"`
	Document       *EditedDocument `json:"document,omitempty"`
	// EditorTab says that an editor tab shows the tool window's view; nil in its own place.
	EditorTab *ProcessViewTab `json:"editorTab,omitempty"`
}

// EditedDocument is the open document a custom editor shows.
type EditedDocument struct {
	DocumentID string `json:"documentID"`
	// Path is relative to the workspace, nil for a file outside it.
	Path *string `json:"path"`
}

// ProcessViewTab is the editor tab a process view is in.
type ProcessViewTab struct {
	// Key is the plugin's name for what the tab shows, empty when it gave none.
	Key string `json:"key,omitempty"`
}

// ProcessViewRequest is one showing of a process view.
type ProcessViewRequest struct {
	PluginID string
	// Function is the declared processView.function.
	Function string
	Surface  ProcessViewSurface
	// Workspace is the root of the workspace a tool window is shown in; empty for a window of the
	// application, whose backend is told no workspace.
	Workspace string
	// Language is the interface language tag.
	Language string
}

var processViewInstances atomic.Uint64

// OpenProcessView has the plugin's backend open the view, starting the backend first when it is
// not running, and returns the connection its picture arrives on. The backend does not stop for
// being idle until the connection is closed. ctx bounds the opening only.
func (s *Service) OpenProcessView(ctx context.Context, request ProcessViewRequest) (io.ReadWriteCloser, error) {
	if s == nil || s.Host == nil {
		return nil, ErrBackendUnavailable
	}
	var reference json.RawMessage
	if request.Workspace != "" {
		workspace, ok := s.Contexts.ByPath(request.Workspace)
		if !ok {
			return nil, ErrContextExpired
		}
		reference = mustMarshal(workspace.ContextRef)
	}
	listener, remove, err := listenForProcessView()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := remove(); err != nil && s.BackendIssue != nil {
			s.BackendIssue(ctx, fmt.Errorf("remove the socket of a plugin window: %w", err))
		}
	}()
	session, err := s.Host.EnsureBackend(ctx, request.PluginID)
	if err != nil {
		return nil, err
	}
	accepted := make(chan net.Conn, 1)
	go func() {
		// The listener is closed or runs into its deadline when nobody connects.
		conn, err := listener.Accept()
		if err != nil {
			conn = nil
		}
		accepted <- conn
	}()
	params := mustMarshal(map[string]any{
		"event": "open", "instance": "process-view-" + strconv.FormatUint(processViewInstances.Add(1), 10),
		"surface": request.Surface, "language": request.Language, "endpoint": listener.Addr().String(),
	})
	_, err = session.Call(ctx, request.Function, params, reference, processViewTimeout)
	wait := processViewQueueWait
	if err != nil {
		wait = 0
	}
	if deadline := listener.SetDeadline(time.Now().Add(wait)); deadline != nil {
		err = errors.Join(err, deadline, listener.Close())
	}
	conn := <-accepted
	switch {
	case err != nil:
		if conn != nil {
			err = errors.Join(err, conn.Close())
		}
		return nil, err
	case conn == nil:
		return nil, ErrProcessViewNotConnected
	}
	return &processViewConn{Conn: conn, release: session.holdView()}, nil
}

// listenForProcessView listens on a fresh socket in a directory only the user can enter. remove
// ends the listening and deletes both.
func listenForProcessView() (listener *net.UnixListener, remove func() error, err error) {
	roots := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		// A socket's path is short, and the user's temporary directory may not be.
		roots = append(roots, "/tmp")
	}
	for _, root := range roots {
		directory, failure := os.MkdirTemp(root, "lithe-view-")
		if failure != nil {
			err = errors.Join(err, failure)
			continue
		}
		path := filepath.Join(directory, "s")
		if len(path) > maxSocketPath {
			failure = errors.New("the temporary directory's path is too long for a socket")
		} else if listener, failure = net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"}); failure == nil {
			return listener, func() error { return errors.Join(listener.Close(), os.RemoveAll(directory)) }, nil
		}
		err = errors.Join(err, failure, os.RemoveAll(directory))
	}
	return nil, nil, err
}

// processViewConn is the connection of an open view, which holds the backend while it is open.
type processViewConn struct {
	net.Conn
	release func()
}

func (c *processViewConn) Close() error {
	c.release()
	return c.Conn.Close()
}

// holdView keeps the backend from counting as idle until release, which may be called again.
func (b *BackendSession) holdView() (release func()) {
	b.mu.Lock()
	b.openViews++
	b.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			b.openViews--
			b.mu.Unlock()
			// The idle time starts with the end of the last view.
			b.touch()
		})
	}
}
