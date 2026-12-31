package pluginwindow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
)

var manager = pluginservice.ApplicationWindow{
	PluginID: "dev.lithe.test.manager", PluginName: "Manager", Package: "/plugins/1", ID: "dev.lithe.test.manager.main", Title: "Manager",
	ProcessView: core.PluginProcessView{Function: "manager.open", Protocol: remote.Protocol},
	Size:        core.ContributedWindowSize{Width: 700, Height: 500}, MinimumSize: core.ContributedWindowSize{Width: 400, Height: 300},
}

// tab is the backend side of one project tab: it hands out one end of a pipe for each opening and
// drains the other, which is the plugin's.
type tab struct {
	requests chan pluginservice.ProcessViewRequest
	plugins  chan net.Conn
}

func newTab() *tab {
	return &tab{requests: make(chan pluginservice.ProcessViewRequest, 8), plugins: make(chan net.Conn, 8)}
}

func (b *tab) OpenProcessView(_ context.Context, request pluginservice.ProcessViewRequest) (io.ReadWriteCloser, error) {
	host, plugin := net.Pipe()
	b.requests <- request
	b.plugins <- plugin
	return host, nil
}

func (*tab) Restart(string) {}

// fixture is one window without a native one, driven by the test.
type fixture struct {
	t        *testing.T
	ctrl     *Controller
	w        *window
	config   app.Config
	driver   *app.Driver
	language i18n.Language
	look     *Look
	failures chan error
}

func newFixture(t *testing.T, places *store.Store, backend Backend) *fixture {
	t.Helper()
	f := &fixture{t: t, language: i18n.English, failures: make(chan error, 8)}
	f.look = &Look{Theme: ui.LightTheme(), Palette: pluginview.Palette{Text: gfx.RGB24(0x111111)}, TitleBar: gfx.RGB24(0xEEEEEE)}
	f.ctrl = NewController(Options{
		Language: func() i18n.Language { return f.language }, Look: func() *Look { return f.look }, Store: places,
		ViewFailed: func(_ context.Context, err error) { f.failures <- err },
		Failed:     func(operation string, err error) { t.Errorf("%s: %v", operation, err) },
	})
	f.w = newWindow(f.ctrl, manager, backend)
	f.ctrl.open[windowKey(manager)] = f.w
	f.config = f.w.config()
	driver, err := app.NewDriver(f.config, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.driver = driver
	t.Cleanup(func() {
		driver.Close()
		f.w.end()
		f.ctrl.Wait()
	})
	return f
}

// await pumps the window until done reports true.
func (f *fixture) await(what string, done func() bool) {
	f.t.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for !done() {
		select {
		case <-f.driver.Wakes():
			if err := f.driver.Pump(); err != nil {
				f.t.Fatal(err)
			}
		case <-deadline.C:
			f.t.Fatalf("no %s", what)
		}
	}
}

func (f *fixture) shows(text string) bool {
	for _, label := range f.driver.Snapshot().Labels {
		if strings.Contains(label.Value, text) {
			return true
		}
	}
	return false
}

// opened is the plugin's end of the next connection.
func (f *fixture) opened(b *tab) (pluginservice.ProcessViewRequest, net.Conn) {
	f.t.Helper()
	select {
	case request := <-b.requests:
		return request, <-b.plugins
	case <-time.After(10 * time.Second):
		f.t.Fatal("the plugin was not asked for the window")
		return pluginservice.ProcessViewRequest{}, nil
	}
}

// gone waits until the host closed the connection.
func (f *fixture) gone(plugin net.Conn) {
	f.t.Helper()
	// A pipe whose other end is closed takes no deadline any more.
	if err := plugin.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		f.t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, plugin); err != nil {
		f.t.Fatalf("the window kept the connection: %v", err)
	}
}

// A window opens at the size its plugin declares, names no workspace, follows the language, and
// goes on through another tab when the one its backend ran in closes its project.
func TestAPluginWindowOutlivesTheTabItWasOpenedFrom(t *testing.T) {
	first, second := newTab(), newTab()
	f := newFixture(t, nil, first)
	config := f.config
	if config.Width != 700 || config.Height != 500+titleHeight || config.MinWidth != 400 || config.MinHeight != 300+titleHeight {
		t.Fatalf("size %dx%d, at least %dx%d", config.Width, config.Height, config.MinWidth, config.MinHeight)
	}
	request, plugin := f.opened(first)
	want := pluginservice.ProcessViewRequest{
		PluginID: manager.PluginID, Function: "manager.open", Language: "en",
		Surface: pluginservice.ProcessViewSurface{WindowID: manager.ID},
	}
	if request != want {
		t.Fatalf("request = %+v", request)
	}
	if !f.shows("Manager") {
		t.Fatal("the title bar does not name the window")
	}

	f.language = i18n.Chinese
	f.ctrl.Invalidate()
	f.await("opening in Chinese", func() bool { return len(first.requests) > 0 })
	f.gone(plugin)
	if request, plugin = f.opened(first); request.Language != i18n.Chinese.Code() {
		t.Fatalf("language = %q", request.Language)
	}

	// Only a window of the tab that closed moves.
	f.ctrl.Move(newTab(), newTab())
	f.ctrl.Move(first, second)
	f.await("connection through the other tab", func() bool { return len(second.requests) > 0 })
	f.gone(plugin)
	if len(first.requests) != 0 {
		t.Fatal("asked the tab whose project closed")
	}
	f.opened(second)
}

// A window's plugin is told the look around it, as a tool window's is.
func TestAPluginWindowIsToldItsLook(t *testing.T) {
	backend := newTab()
	f := newFixture(t, nil, backend)
	_, plugin := f.opened(backend)
	defer plugin.Close()
	// A connection can be ready on the very first frame. Finish opening it
	// before changing the look, then paint the invalidation independently.
	f.await("connection", func() bool { return !f.shows("Starting Manager") })
	look := *f.look
	look.Plugin.Colors = &core.ThemeSlot{Name: "Dusk"}
	f.look = &look
	f.ctrl.Invalidate()
	if err := f.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := plugin.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for {
		kind, data, _, err := remote.ReadMessage(plugin, nil)
		if err != nil {
			t.Fatalf("reading plugin theme: %v", err)
		}
		if kind == remote.KindApplication {
			if !strings.Contains(string(data), `"name":"Dusk"`) {
				t.Fatalf("the plugin was told %q", data)
			}
			return
		}
	}
}

// A plugin's process that ends leaves its window open and says so.
func TestAPluginWindowStaysWhenItsProcessEnds(t *testing.T) {
	backend := newTab()
	f := newFixture(t, nil, backend)
	_, plugin := f.opened(backend)
	f.await("connection", func() bool { return !f.shows("Starting Manager") })
	hello, err := json.Marshal(remote.Hello{Protocol: remote.Protocol})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, plugin) }()
	if _, err := remote.WriteMessage(plugin, nil, remote.KindHello, hello); err != nil {
		t.Fatal(err)
	}
	if err := plugin.Close(); err != nil {
		t.Fatal(err)
	}
	f.await("notice", func() bool { return f.shows("Manager has stopped.") })
	if len(f.failures) != 1 || len(backend.requests) != 0 {
		t.Fatalf("%d failures recorded, %d new openings", len(f.failures), len(backend.requests))
	}
}

// The close button leaves the decision to the plugin while there is one, which may have unsaved
// changes, and closes the window when there is none.
func TestAPluginDecidesAboutTheCloseButton(t *testing.T) {
	backend := newTab()
	f := newFixture(t, nil, backend)
	closed := func() (closed bool) {
		f.config.OnCloseRequest(func() { closed = true })
		return closed
	}
	if !closed() {
		t.Fatal("a window whose plugin has not answered yet does not close")
	}
	_, plugin := f.opened(backend)
	f.await("connection", func() bool { return !f.shows("Starting Manager") })
	asked := make(chan error, 1)
	go func() {
		for {
			kind, _, _, err := remote.ReadMessage(plugin, nil)
			if err != nil || kind == remote.KindClose {
				asked <- err
				return
			}
		}
	}()
	if closed() {
		t.Fatal("the window closed without the plugin")
	}
	select {
	case err := <-asked:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the plugin was not asked")
	}
}

// The next window opens where the user left the last one, and nothing else is kept for it.
func TestAPluginWindowReopensWhereItWasLeft(t *testing.T) {
	places := store.At(t.TempDir())
	f := newFixture(t, places, newTab())
	f.config.OnFrameChange(gfx.Rect{X: 40, Y: 50, Width: 820, Height: 610})
	f.config.OnClosed()
	if len(f.ctrl.open) != 0 {
		t.Fatal("the controller still holds the closed window")
	}
	again := newFixture(t, places, newTab()).config
	if again.Width != 820 || again.Height != 610 || again.Origin == nil || *again.Origin != (gfx.Point{X: 40, Y: 50}) {
		t.Fatalf("reopened at %dx%d, %v", again.Width, again.Height, again.Origin)
	}
	data, err := os.ReadFile(places.Path(placesFile))
	if err != nil || !strings.Contains(string(data), windowKey(manager)) {
		t.Fatalf("saved %s, %v", data, err)
	}
}
