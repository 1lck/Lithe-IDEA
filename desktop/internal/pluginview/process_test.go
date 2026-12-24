package pluginview

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
	"github.com/vivaui/viva/ui/remoteview"
)

// processFixture shows a Process whose plugin is played by the test: open answers each opening,
// and posted holds what the view wants to run on the window's thread.
type processFixture struct {
	*viewDriver
	view     *Process
	posted   chan func()
	failures chan error
	opens    int
	restarts int
	closes   int
	// drawn says the page declares the view: the window paints once before the test is ready.
	drawn bool
	open  func(ctx context.Context) (io.ReadWriteCloser, error)
}

func newProcessFixture(t *testing.T, protocol uint32, open func(context.Context) (io.ReadWriteCloser, error)) *processFixture {
	t.Helper()
	inv := &app.Invalidator{}
	f := &processFixture{posted: make(chan func(), 16), failures: make(chan error, 16), open: open}
	f.view = NewProcess(ProcessOptions{
		Title: "Palette", Protocol: protocol, Language: i18n.English, Wake: inv.Invalidate,
		Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
			f.opens++
			return f.open(ctx)
		},
		Restart: func() { f.restarts++ },
		Post:    func(fn func()) { f.posted <- fn },
		Go:      func(work func()) { work() },
		Dark:    func() bool { return false },
		Failed:  func(err error) { f.failures <- err },
		Closed:  func() { f.closes++ },
	})
	theme := ui.LightTheme()
	page := ui.NewPage(ui.PageConfig{View: func() {
		if f.drawn {
			f.view.Draw(testPalette(false), gfx.Size{Width: 800, Height: 500})
		}
	}, Theme: &theme, Invalidator: inv})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 800, Height: 500, Invalidator: inv}), nil)
	if err != nil {
		t.Fatal(err)
	}
	f.viewDriver = &viewDriver{t: t, driver: driver, invalidator: inv}
	t.Cleanup(func() { f.view.Close(); driver.Close() })
	return f
}

func (f *processFixture) repaint() {
	f.t.Helper()
	f.drawn = true
	f.viewDriver.repaint()
}

// next runs what the view posted next and paints.
func (f *processFixture) next() {
	f.t.Helper()
	select {
	case fn := <-f.posted:
		fn()
	case <-time.After(10 * time.Second):
		f.t.Fatal("the view posted nothing")
	}
	f.repaint()
}

func (f *processFixture) mustShow(text string) {
	f.t.Helper()
	if !f.shows(text) {
		f.t.Fatalf("no %q on screen", text)
	}
}

// guest is the plugin's end of one connection. It reads whatever the host says.
type guest struct {
	t    *testing.T
	conn net.Conn
	gone chan struct{}
	once sync.Once
}

func newGuest(t *testing.T) (*guest, net.Conn) {
	host, conn := net.Pipe()
	g := &guest{t: t, conn: conn, gone: make(chan struct{})}
	go func() {
		defer close(g.gone)
		for {
			if _, _, _, err := remote.ReadMessage(conn, nil); err != nil {
				return
			}
		}
	}()
	t.Cleanup(g.die)
	return g, host
}

func (g *guest) die() { g.once.Do(func() { _ = g.conn.Close() }) }

func (g *guest) say(kind remote.Kind, value any) {
	g.t.Helper()
	data, err := json.Marshal(value)
	if err == nil {
		_, err = remote.WriteMessage(g.conn, nil, kind, data)
	}
	if err != nil {
		g.t.Fatal(err)
	}
}

// left waits until the host has closed the connection.
func (g *guest) left() {
	g.t.Helper()
	select {
	case <-g.gone:
	case <-time.After(10 * time.Second):
		g.t.Fatal("the host kept the connection")
	}
}

// A plugin whose process goes away leaves the window saying so, and only the user starts it again.
func TestAProcessViewThatDiesWaitsForTheUser(t *testing.T) {
	var guests []*guest
	f := newProcessFixture(t, remote.Protocol, nil)
	f.open = func(context.Context) (io.ReadWriteCloser, error) {
		g, host := newGuest(t)
		guests = append(guests, g)
		return host, nil
	}
	f.repaint()
	f.repaint()
	if f.opens != 1 || f.shows("Palette has stopped.") {
		t.Fatalf("opened %d times", f.opens)
	}
	guests[0].say(remote.KindHello, remote.Hello{Protocol: remote.Protocol})
	guests[0].die()
	f.next()
	f.mustShow("Palette has stopped.")
	f.repaint()
	f.repaint()
	if f.opens != 1 || f.closes != 0 {
		t.Fatalf("opened %d times and closed %d without the user", f.opens, f.closes)
	}
	if err := <-f.failures; err == nil {
		t.Fatal("a view that died is not recorded")
	}
	f.click("Start again")
	f.repaint()
	if f.opens != 2 || f.shows("Palette has stopped.") {
		t.Fatalf("opened %d times after the user asked", f.opens)
	}
	f.view.Close()
	guests[1].left()
}

// A view that could not open says why in the plugin's words, and tries again when asked.
func TestAProcessViewThatCannotOpenSaysWhy(t *testing.T) {
	failure := error(&pluginservice.FunctionError{Code: "boom", Message: " No palette is installed. "})
	f := newProcessFixture(t, remote.Protocol, func(context.Context) (io.ReadWriteCloser, error) { return nil, failure })
	f.repaint()
	f.repaint()
	f.mustShow("Palette could not open: No palette is installed.")
	if err := <-f.failures; !errors.Is(err, failure) {
		t.Fatalf("recorded %v", err)
	}
	failure = pluginservice.ErrProcessViewNotConnected
	f.click("Try again")
	f.repaint()
	f.mustShow("Palette could not open: the plugin did not open its window")
	if f.opens != 2 {
		t.Fatalf("opened %d times", f.opens)
	}
}

// A plugin that speaks another picture protocol is not started, or not shown when only its
// process says so.
func TestAProcessViewOfAnotherProtocolIsNotShown(t *testing.T) {
	const message = "Palette needs another version of Lithe. Update Lithe and the plugin."
	declared := newProcessFixture(t, remote.Protocol+1, func(context.Context) (io.ReadWriteCloser, error) {
		return nil, errors.New("opened")
	})
	declared.repaint()
	declared.mustShow(message)
	if declared.opens != 0 {
		t.Fatal("started a plugin whose window cannot be shown")
	}
	g, host := newGuest(t)
	spoken := newProcessFixture(t, remote.Protocol, func(context.Context) (io.ReadWriteCloser, error) { return host, nil })
	spoken.repaint()
	spoken.repaint()
	g.say(remote.KindHello, remote.Hello{Protocol: remote.Protocol + 1})
	spoken.next()
	spoken.mustShow(message)
	if spoken.shows("Start again") {
		t.Fatal("offers to start a plugin that cannot be shown")
	}
}

// A plugin that closes its own window tells the owner, which puts the window away.
func TestAPluginClosesItsOwnProcessView(t *testing.T) {
	g, host := newGuest(t)
	f := newProcessFixture(t, remote.Protocol, func(context.Context) (io.ReadWriteCloser, error) { return host, nil })
	f.repaint()
	f.repaint()
	g.say(remote.KindHello, remote.Hello{Protocol: remote.Protocol})
	g.say(remote.KindClosed, remote.Closed{})
	f.next()
	if f.closes != 1 || len(f.failures) != 0 {
		t.Fatalf("closed %d times, %d failures", f.closes, len(f.failures))
	}
}

// A connection that arrives after the window was given up is closed, not shown.
func TestAProcessViewClosedWhileOpeningDropsTheConnection(t *testing.T) {
	g, host := newGuest(t)
	f := newProcessFixture(t, remote.Protocol, nil)
	f.open = func(ctx context.Context) (io.ReadWriteCloser, error) {
		f.view.Close()
		if ctx.Err() == nil {
			t.Error("the opening goes on after the window closed")
		}
		return host, nil
	}
	f.repaint()
	f.repaint()
	g.left()
	if f.opens != 1 || f.view.view != nil {
		t.Fatalf("opened %d times", f.opens)
	}
}

// A plugin that hangs can be ended: its process goes before the view opens again.
func TestAHungProcessViewCanBeRestarted(t *testing.T) {
	var guests []*guest
	f := newProcessFixture(t, remote.Protocol, nil)
	f.open = func(context.Context) (io.ReadWriteCloser, error) {
		if f.restarts != len(guests) {
			t.Errorf("opening %d after %d restarts", len(guests)+1, f.restarts)
		}
		g, host := newGuest(t)
		guests = append(guests, g)
		return host, nil
	}
	hung := true
	f.view.stalled = func(*remoteview.View) bool { return hung }
	f.repaint()
	f.repaint()
	f.mustShow("Palette is not responding.")
	f.click("Restart")
	hung = false
	f.repaint()
	guests[0].left()
	if f.opens != 2 || f.restarts != 1 || f.shows("Palette is not responding.") {
		t.Fatalf("opened %d times after %d restarts", f.opens, f.restarts)
	}
}
