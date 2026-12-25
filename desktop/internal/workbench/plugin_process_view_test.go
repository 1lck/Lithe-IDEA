package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processguesttest"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/remote"
)

const processManagerID = declarativeUIPluginID + ".manager"

// processViewFixture opens a project with a plugin that draws a tool window and a window of the
// application itself. drawn receives the plugin's end of each connection.
func processViewFixture(t *testing.T) (*harness, *workbenchPluginViewKernel, chan net.Conn) {
	t.Helper()
	kernel := newWorkbenchPluginViewKernel()
	drawn := make(chan net.Conn, 8)
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		endpoint, _ := call.params["endpoint"].(string)
		conn, err := net.Dial("unix", endpoint)
		if err != nil {
			t.Errorf("connect to the window: %v", err)
			return
		}
		t.Cleanup(func() { _ = conn.Close() })
		drawn <- conn
		kernel.complete(events, call.operation, json.RawMessage(`null`))
	}
	h := newHarnessWithOptions(t, processViewOptions(t, kernel, "dark", "en", "Explorer"))
	openUIPlugin(h)
	return h, kernel, drawn
}

// processViewOptions installs the plugin of processViewFixture, whose tool window has the given
// title.
func processViewOptions(t testing.TB, kernel *workbenchPluginViewKernel, theme, language, title string) Options {
	t.Helper()
	kernel.functions = []string{"explorer.open", "manager.open"}
	view := func(function string) map[string]any {
		return map[string]any{"function": function, "protocol": remote.Protocol}
	}
	activation := []string{"onView:" + declarativeUIWindowID, "onView:" + processManagerID, "onCommand:" + processManagerID + ".show"}
	return uiPluginOptions(t, kernel, theme, language, activation, map[string]any{
		"toolWindows": []map[string]any{{"id": declarativeUIWindowID, "title": title, "placement": "right", "processView": view("explorer.open")}},
		"windows":     []map[string]any{{"id": processManagerID, "title": "Manager", "processView": view("manager.open")}},
		"commands":    []map[string]any{{"id": processManagerID + ".show", "title": "Show Manager", "windowID": processManagerID, "placements": []string{"commandPalette"}}},
	})
}

// drawnByAProcess has the kernel start a real plugin process for each window, which draws a
// palette of rows colors. started receives what ends each process.
func drawnByAProcess(t testing.TB, kernel *workbenchPluginViewKernel, rows int) (started chan func()) {
	started = make(chan func(), 8)
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		endpoint, _ := call.params["endpoint"].(string)
		if end, err := processguesttest.Start(t, endpoint, rows); err != nil {
			t.Errorf("start the plugin's process: %v", err)
		} else {
			started <- end
		}
		kernel.complete(events, call.operation, json.RawMessage(`null`))
	}
	return started
}

func showProcessView(h *harness, open bool) {
	h.chromeAction(core.SetChromeOpen(declarativeUIItemID, open))
}

// connected waits for the plugin's next connection.
func connected(h *harness, drawn chan net.Conn) net.Conn {
	h.t.Helper()
	h.awaitWithin(10*time.Second, "the plugin's window", func() bool {
		for _, v := range h.app.project.processViews {
			return len(drawn) > 0 && v.visible && !h.shows("Starting Explorer…")
		}
		return false
	})
	return <-drawn
}

// disconnected waits until the window has closed its end.
func disconnected(t *testing.T, conn net.Conn) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Fatalf("the window kept its connection: %v", err)
	}
}

// A tool window the plugin draws keeps its connection while it is hidden, so what the user had
// there is still there, until it was hidden for long. Anything that changes what the plugin was
// told, or takes the plugin or the project away, closes it.
func TestAPluginDrawnToolWindowKeepsItsConnectionWhileHidden(t *testing.T) {
	h, kernel, drawn := processViewFixture(t)
	showProcessView(h, true)
	first := connected(h, drawn)
	call := kernel.eventsOf("open")[0]
	surface, _ := call.params["surface"].(map[string]any)
	if call.function != "explorer.open" || surface["toolWindowID"] != declarativeUIWindowID || surface["windowID"] != nil || call.params["language"] != "en" {
		t.Fatalf("the plugin was asked with %+v", call)
	}
	p := h.app.project
	key := declarativeUIPluginID + "\x00" + declarativeUIWindowID
	view := p.processViews[key]

	showProcessView(h, false)
	if view.visible || view.expiry == nil || p.processViews[key] != view {
		t.Fatal("hiding the window did not start its time out of sight")
	}
	showProcessView(h, true)
	p.expireProcessView(key, view)
	if p.processViews[key] != view || view.expiry != nil || len(kernel.eventsOf("open")) != 1 {
		t.Fatal("showing the window again did not keep its connection")
	}
	showProcessView(h, false)
	p.expireProcessView(key, view)
	disconnected(t, first)
	if len(p.processViews) != 0 {
		t.Fatal("a window hidden for long is still open")
	}

	showProcessView(h, true)
	english := connected(h, drawn)
	h.app.setLanguage("zh-Hans")
	h.app.invalidator.Invalidate()
	h.settle()
	disconnected(t, english)
	chinese := connected(h, drawn)
	if opens := kernel.eventsOf("open"); opens[len(opens)-1].params["language"] != h.app.language().Code() {
		t.Fatalf("reopened with %v", opens[len(opens)-1].params["language"])
	}

	h.app.setPluginEnabled(declarativeUIPluginID, false)
	h.awaitWithin(10*time.Second, "the disabled plugin's window to close", func() bool { return len(p.processViews) == 0 })
	disconnected(t, chinese)
}

func TestAPluginDrawnToolWindowClosesWithItsProject(t *testing.T) {
	h, _, drawn := processViewFixture(t)
	showProcessView(h, true)
	conn := connected(h, drawn)
	h.app.closeProject()
	disconnected(t, conn)
}

// A plugin that closes its own window puts the tool window away; opening it starts another one.
func TestAPluginPutsItsOwnToolWindowAway(t *testing.T) {
	h, kernel, drawn := processViewFixture(t)
	showProcessView(h, true)
	conn := connected(h, drawn)
	go func() { _, _ = io.Copy(io.Discard, conn) }()
	for _, message := range []struct {
		kind  remote.Kind
		value any
	}{{remote.KindHello, remote.Hello{Protocol: remote.Protocol}}, {remote.KindClosed, remote.Closed{}}} {
		data, err := json.Marshal(message.value)
		if err == nil {
			_, err = remote.WriteMessage(conn, nil, message.kind, data)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	index := h.app.chrome.index[declarativeUIItemID]
	h.awaitWithin(10*time.Second, "the tool window to close", func() bool { return !h.app.chrome.isOpen(index) })
	if len(h.app.project.processViews) != 0 || len(kernel.eventsOf("open")) != 1 {
		t.Fatal("the closed window is still there or opened again")
	}
	showProcessView(h, true)
	connected(h, drawn)
}

// window/showView opens the plugin's tool window in its workspace, and a window of the application
// from the tab that asked; the command palette opens the latter too.
func TestAPluginShowsItsWindows(t *testing.T) {
	h, _, drawn := processViewFixture(t)
	w, root := pluginWorkbench{app: h.app}, h.app.project.root
	var opened []pluginservice.ApplicationWindow
	h.app.pluginWindowOpen = func(declared pluginservice.ApplicationWindow) error {
		opened = append(opened, declared)
		return nil
	}
	tool := func(root, id string) error {
		return callOnWindowErr(h, "showView", func(ctx context.Context) error {
			return w.ShowPluginToolWindow(ctx, root, declarativeUIPluginID, id)
		})
	}
	if err := tool(root, declarativeUIWindowID); err != nil {
		t.Fatal(err)
	}
	connected(h, drawn)
	// Asking for a window that is open leaves it open.
	if err := tool(root, declarativeUIWindowID); err != nil || !h.app.chrome.isOpen(h.app.chrome.index[declarativeUIItemID]) {
		t.Fatalf("raising an open tool window: %v", err)
	}
	if err := tool(root, processManagerID); hostErrorCode(err) != pluginservice.CodeNotFound {
		t.Fatalf("a window that is no tool window = %v", err)
	}
	if err := tool(t.TempDir(), declarativeUIWindowID); hostErrorCode(err) != pluginservice.CodeContextExpired {
		t.Fatalf("another workspace = %v", err)
	}

	show := func(id string) error {
		return callOnWindowErr(h, "showView", func(ctx context.Context) error { return w.ShowPluginWindow(ctx, declarativeUIPluginID, id) })
	}
	if err := show(processManagerID); err != nil {
		t.Fatal(err)
	}
	if err := show(declarativeUIWindowID); hostErrorCode(err) != pluginservice.CodeNotFound {
		t.Fatalf("a tool window as a window of the application = %v", err)
	}
	commands := h.app.commands()
	at := slices.IndexFunc(commands, func(c command) bool { return c.title == "Show Manager" })
	if at < 0 {
		t.Fatal("the command palette does not offer the window")
	}
	commands[at].run()
	h.settle()
	if len(opened) != 2 || opened[0] != opened[1] || opened[0].ID != processManagerID {
		t.Fatalf("opened %+v", opened)
	}
}

// The plugin's picture is on screen, what the user types there reaches its process, and a chord the
// plugin has no use for is still the workbench's.
func TestAPluginProcessDrawsAndTakesInput(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	drawnByAProcess(t, kernel, 24)
	h := newHarnessWithOptions(t, processViewOptions(t, kernel, "dark", "en", "Palette"))
	openUIPlugin(h)
	showProcessView(h, true)
	h.awaitWithin(20*time.Second, "the plugin's picture", func() bool { return h.shows("Amber 100") && h.shows("Teal 100") })
	h.click(center(h.pageHit("Filter").Bounds))
	// The field has the keyboard once the plugin's process got the click and has answered.
	h.awaitWithin(20*time.Second, "the field to take the keyboard", func() bool {
		err := h.driver.Type("teal")
		if err != nil && !errors.Is(err, app.ErrNoTextInput) {
			t.Fatal(err)
		}
		return err == nil
	})
	h.awaitWithin(20*time.Second, "the filtered palette", func() bool { return h.shows("Teal 100") && !h.shows("Amber 100") })
}

// BenchmarkPluginProcessView measures a frame of the workbench with a tool window whose picture a
// plugin's process drew. Drawing and scrolling the thousand rows is that process's work and is not
// in the numbers.
func BenchmarkPluginProcessView(b *testing.B) {
	kernel := newWorkbenchPluginViewKernel()
	drawnByAProcess(b, kernel, 1000)
	h := newHarnessWithOptions(b, processViewOptions(b, kernel, "dark", "en-US", "Palette"))
	openUIPlugin(h)
	showProcessView(h, true)
	h.awaitWithin(20*time.Second, "the plugin's picture", func() bool { return h.shows("Amber 100") })
	b.Run("Paint/1000rows", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			perfPaint(b, h)
		}
	})
}
