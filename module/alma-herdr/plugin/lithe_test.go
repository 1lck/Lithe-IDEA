package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
	"github.com/vivaui/viva/ui/remoteview"

	"alma-herdr/core"
	"alma-herdr/pty"
	"alma-herdr/runtime"
	"alma-herdr/transcript"
)

const patience = 15 * time.Second

// homeVariable has this program be the plugin, for the conversations in that home:
// a process can paint for one side only.
const homeVariable = "ALMA_HERDR_PLUGIN_HOME"

func init() {
	if os.Getenv(homeVariable) != "" {
		goruntime.LockOSThread()
	}
}

func TestMain(m *testing.M) {
	home := os.Getenv(homeVariable)
	if home == "" {
		os.Exit(m.Run())
	}
	if err := Run(os.Args[1], runtime.Config{
		PollInterval: 20 * time.Millisecond, DiscoverOptions: transcript.DiscoverOptions{HomeDir: home},
		DriverFactory: func(_ context.Context, id string, spec core.LaunchSpec) (pty.Driver, error) {
			term := pty.NewMockPTY(spec.Agent, spec.Cols, spec.Rows).WithID(id)
			term.SetScreen(question)
			return term, nil
		},
	}); err != nil {
		log.Fatal(err)
	}
}

// question is what a CLI that was started here shows.
const question = `────────────────────────────────────────────────────
 Bash command
 │ go test ./...
Do you want to proceed?
❯ 1. Yes
  2. No
Esc to cancel`

// fakeLithe speaks the plugin protocol to the plugin, and shows the windows it
// draws in windows without a screen.
type fakeLithe struct {
	t     *testing.T
	in    io.WriteCloser
	panes []*pane

	end func()

	mu      sync.Mutex
	folder  string
	trusted bool
	asked   []string // what the plugin asked of Lithe
	answers map[string]chan json.RawMessage
	calls   int
}

type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

// startLithe runs the plugin for one trusted folder.
func startLithe(t *testing.T, p project) *fakeLithe {
	t.Helper()
	command := exec.Command(os.Args[0], p.state)
	command.Env, command.Stderr = append(os.Environ(), homeVariable+"="+p.home), os.Stderr
	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	l := &fakeLithe{t: t, in: in, folder: p.folder, trusted: true, answers: map[string]chan json.RawMessage{}}
	heard := make(chan struct{})
	go func() {
		l.listen(bufio.NewReader(out))
		close(heard)
	}()
	l.end = sync.OnceFunc(func() {
		for _, shown := range l.panes {
			shown.close()
		}
		_ = in.Close()
		late := time.AfterFunc(patience, func() { _ = command.Process.Kill() })
		<-heard
		_ = command.Wait()
		if !late.Stop() {
			t.Error("the plugin did not end with Lithe")
		}
	})
	t.Cleanup(l.end)
	l.call("initialize", map[string]any{
		"rootUri": "file:///state/",
		"capabilities": map[string]any{"experimental": map[string]any{
			"litheLogging": map[string]any{"versions": []int{0}}, "litheFunctions": map[string]any{"versions": []int{0}},
		}},
	})
	return l
}

func (l *fakeLithe) send(m map[string]any) {
	m["jsonrpc"] = "2.0"
	body, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = fmt.Fprintf(l.in, "Content-Length: %d\r\n\r\n%s", len(body), body)
}

// call has the plugin answer a request.
func (l *fakeLithe) call(method string, params any) json.RawMessage {
	l.t.Helper()
	l.mu.Lock()
	l.calls++
	id, answer := strconv.Itoa(l.calls), make(chan json.RawMessage, 1)
	l.answers[id] = answer
	l.mu.Unlock()
	l.send(map[string]any{"id": l.calls, "method": method, "params": params})
	select {
	case result := <-answer:
		return result
	case <-time.After(patience):
		l.t.Fatalf("%s was not answered", method)
		return nil
	}
}

func (l *fakeLithe) listen(from *bufio.Reader) {
	headers := textproto.NewReader(from)
	for {
		header, err := headers.ReadMIMEHeader()
		if err != nil {
			return
		}
		size, _ := strconv.Atoi(header.Get("Content-Length"))
		body := make([]byte, size)
		if _, err := io.ReadFull(from, body); err != nil {
			return
		}
		var m message
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		switch {
		case m.Method == "":
			l.mu.Lock()
			answer := l.answers[string(m.ID)]
			l.mu.Unlock()
			if answer != nil {
				if m.Result == nil {
					m.Result = m.Error
				}
				answer <- m.Result
			}
		case m.ID != nil:
			l.send(map[string]any{"id": m.ID, "result": l.serve(m)})
		}
	}
}

// serve does what the plugin asks of Lithe.
func (l *fakeLithe) serve(m message) any {
	var params struct {
		ViewID, Target, Title, Name string
		Visible                     bool
	}
	_ = json.Unmarshal(m.Params, &params)
	l.mu.Lock()
	defer l.mu.Unlock()
	note := func(text string) { l.asked = append(l.asked, text) }
	switch m.Method {
	case "lithe/host/workspace/listContexts":
		return map[string]any{"revision": 1, "contexts": []any{map[string]any{
			"contextID": "w1", "generation": 1, "trusted": l.trusted, "authority": map[string]any{"kind": "local"},
			"folders": []any{map[string]any{"rootID": "r1", "name": "project", "path": l.folder}},
		}}}
	case "lithe/host/workspace/requestTrust":
		note("trust")
		return map[string]any{"trusted": false}
	case "lithe/host/editor/openView":
		note("tab " + params.ViewID + " " + params.Title)
	case "lithe/host/window/showView":
		note("tool window " + params.ViewID)
	case "lithe/host/window/setViewBadge":
		note(fmt.Sprintf("badge %s %s %v", params.Target, params.ViewID, params.Visible))
		return nil
	case "lithe/host/output/create":
		note("output " + params.Name)
		return map[string]any{"channelID": "c1"}
	case "lithe/host/output/dispose":
		note("no output")
		return nil
	}
	return map[string]any{}
}

// wants waits for the plugin to ask for something, once.
func (l *fakeLithe) wants(what string) {
	l.t.Helper()
	l.until(fmt.Sprintf("the plugin to ask for %q", what), func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		at := slices.Index(l.asked, what)
		if at >= 0 {
			l.asked = slices.Delete(l.asked, at, at+1)
		}
		return at >= 0
	})
}

func (l *fakeLithe) trust(yes bool) {
	l.mu.Lock()
	l.trusted = yes
	l.mu.Unlock()
	l.send(map[string]any{"method": "lithe/host/workspace/didChangeContexts", "params": map[string]any{"revision": 2}})
}

// until waits for something the windows or the plugin do.
func (l *fakeLithe) until(what string, done func() bool) {
	l.t.Helper()
	for deadline := time.Now().Add(patience); ; time.Sleep(5 * time.Millisecond) {
		for _, shown := range l.panes {
			if !shown.away {
				if err := shown.window.Frame(); err != nil {
					l.t.Fatal(err)
				}
			}
		}
		if done() {
			return
		}
		if time.Now().After(deadline) {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.t.Errorf("waited in vain for %s; the plugin asked for %q", what, l.asked)
			for i, shown := range l.panes {
				l.t.Errorf("window %d (closed: %v) shows %q", i, shown.closed(), shown.window.Texts())
			}
			l.t.FailNow()
		}
	}
}

// pane is a window of Lithe with a window of the plugin in a part of it.
type pane struct {
	l      *fakeLithe
	window *headless.Session
	view   *remoteview.View
	ended  chan error
	away   bool // it is out of sight, so it does not paint
}

var paneArea = gfx.Rect{X: 60, Y: 70, Width: 700, Height: 600}

// open shows what function draws, in a tab of the editor or in a tool window.
func (l *fakeLithe) open(function string, tab bool, language string) *pane {
	l.t.Helper()
	// The path of a socket has to be short.
	folder, err := os.MkdirTemp("", "ah")
	if err != nil {
		l.t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	endpoint := filepath.Join(folder, "s")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: endpoint, Net: "unix"})
	if err != nil {
		l.t.Fatal(err)
	}
	defer listener.Close()
	surface := map[string]any{"toolWindowID": ChatWindow}
	if tab {
		surface["editorTab"] = map[string]any{}
	}
	answer := l.call("lithe/function/invoke", map[string]any{
		"functionID": function, "operationID": "op", "context": map[string]any{"contextID": "w1", "generation": 1},
		"params": map[string]any{"event": "open", "instance": "i", "surface": surface, "language": language, "endpoint": endpoint},
	})
	_ = listener.SetDeadline(time.Now().Add(patience))
	conn, err := listener.Accept()
	if err != nil {
		l.t.Fatalf("the plugin did not connect: %v; it answered %s", err, answer)
	}

	shown := &pane{l: l, ended: make(chan error, 1)}
	wakes := new(app.Invalidator)
	shown.view = remoteview.New(conn, "Alma", remoteview.Options{Invalidate: wakes.Invalidate, Ended: func(err error) { shown.ended <- err }})
	size := gfx.Size{Width: 820, Height: 700}
	shown.view.SetWindow(size)
	page := ui.NewPage(ui.PageConfig{Invalidator: wakes, View: func() {
		ui.Column().Fill().PadSides(paneArea.Y, size.Width-paneArea.X-paneArea.Width, size.Height-paneArea.Y-paneArea.Height, paneArea.X).
			Children(func() { shown.view.Box().Fill() })
	}})
	shown.window, err = headless.Open(desktop.Configure(page, app.Config{Width: int(size.Width), Height: int(size.Height), Invalidator: wakes}), nil, headless.Options{Scale: 1})
	if err != nil {
		l.t.Fatal(err)
	}
	l.panes = append(l.panes, shown)
	return shown
}

func (s *pane) close() {
	if s.window != nil {
		s.view.Close()
		s.window.Close()
		s.window, s.away = nil, true
	}
}

// closed reports whether the plugin closed the window.
func (s *pane) closed() bool {
	select {
	case err := <-s.ended:
		s.ended <- err
		return err == nil
	default:
		return false
	}
}

func (s *pane) tell(message any) {
	data, err := json.Marshal(message)
	if err != nil {
		s.l.t.Fatal(err)
	}
	s.view.Send(data)
}

func (s *pane) shows(text string) bool { return s.window.HasText(text) }

func (s *pane) awaits(text string) {
	s.l.t.Helper()
	s.l.until(fmt.Sprintf("%q", text), func() bool { return s.shows(text) })
}

func (s *pane) click(label string) {
	s.l.t.Helper()
	s.l.until(fmt.Sprintf("a control %q", label), func() bool {
		_, ok := s.window.Hit(label)
		return ok
	})
	if err := s.window.ClickLabel(label); err != nil {
		s.l.t.Fatal(err)
	}
}
