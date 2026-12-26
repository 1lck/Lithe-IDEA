package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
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

// closeWindow has the plugin close the window it draws on conn.
func closeWindow(t *testing.T, conn net.Conn) {
	t.Helper()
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
}

// hears waits for the next message of the given type that the workbench sends the plugin.
func hears(t *testing.T, conn net.Conn, kind string) map[string]any {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for {
		sent, data, _, err := remote.ReadMessage(conn, nil)
		if err != nil {
			t.Fatalf("no %s message: %v", kind, err)
		}
		if sent != remote.KindApplication {
			continue
		}
		var message map[string]any
		if err := json.Unmarshal(data, &message); err != nil {
			t.Fatal(err)
		}
		if message["type"] == kind {
			return message
		}
	}
}

func openView(h *harness, request pluginservice.PluginViewRequest) error {
	w, root := pluginWorkbench{app: h.app}, h.app.project.root
	return callOnWindowErr(h, "openView", func(ctx context.Context) error { return w.OpenPluginView(ctx, root, request) })
}

// A view the plugin draws has an editor tab for each key. A tab keeps its connection behind another
// one, the plugin knows which tab it draws and whether it is in sight, and either side closes it.
func TestAPluginDrawsInEditorTabs(t *testing.T) {
	h, kernel, drawn := processViewFixture(t)
	h.await("a theme", func() bool { return h.app.themes.rendered != nil })
	p := h.app.project
	open := func(key, title string) {
		t.Helper()
		if err := openView(h, pluginservice.PluginViewRequest{PluginID: declarativeUIPluginID, ViewID: declarativeUIWindowID, Key: key, Title: title}); err != nil {
			t.Fatal(err)
		}
		h.awaitWithin(10*time.Second, "the tab "+key, func() bool {
			tab := p.selectedPluginViewTab(p.docs.group)
			return tab != nil && tab.key == key && tab.process != nil && tab.process.visible
		})
	}
	connection := func(title string) net.Conn {
		t.Helper()
		h.awaitWithin(10*time.Second, "the plugin to draw "+title, func() bool { return len(drawn) > 0 && !h.shows("Starting "+title+"…") })
		return <-drawn
	}
	surfaceOf := func(at int) (tool any, tab map[string]any) {
		surface, _ := kernel.eventsOf("open")[at].params["surface"].(map[string]any)
		tab, _ = surface["editorTab"].(map[string]any)
		return surface["toolWindowID"], tab
	}

	open("chat:1", "First")
	first := connection("First")
	if tool, tab := surfaceOf(0); tool != declarativeUIWindowID || tab["key"] != "chat:1" {
		t.Fatalf("the plugin was asked for %v, %v", tool, tab)
	}
	hears(t, first, "theme")
	open("chat:2", "")
	second := connection("Explorer")
	if tabs := p.pluginViewTabs.list; len(tabs) != 2 || tabs[0].label() != "First" || tabs[1].label() != "Explorer" {
		t.Fatalf("tabs = %+v", tabs)
	}
	if message := hears(t, first, "visibility"); message["visible"] != false {
		t.Fatalf("the tab behind another one was told %v", message)
	}

	// The same key finds its tab, which keeps its connection and its title unless it is given one.
	open("chat:1", "")
	open("chat:2", "Second")
	open("chat:1", "")
	if tabs := p.pluginViewTabs.list; len(kernel.eventsOf("open")) != 2 || len(tabs) != 2 || tabs[0].label() != "First" || tabs[1].label() != "Second" {
		t.Fatalf("tabs = %+v", tabs)
	}
	if message := hears(t, first, "visibility"); message["visible"] != true {
		t.Fatalf("the tab in sight again was told %v", message)
	}

	// Without a key the view has a tab of its own, which the plugin can tell from the tool window.
	open("", "")
	plain := connection("Explorer")
	if _, tab := surfaceOf(2); tab == nil || tab["key"] != nil || len(p.pluginViewTabs.list) != 3 {
		t.Fatalf("a tab without a key was asked with %v", tab)
	}

	request := pluginservice.PluginViewRequest{PluginID: declarativeUIPluginID, ViewID: declarativeUIWindowID}
	if err := h.app.openPluginViewTab(&project{remote: &remoteProject{}}, request); hostErrorCode(err) != pluginservice.CodeUnavailable {
		t.Fatalf("a tab in a remote workspace = %v", err)
	}

	go func() { _, _ = io.Copy(io.Discard, plain) }()
	closeWindow(t, plain)
	h.awaitWithin(10*time.Second, "the tab its plugin closed to go", func() bool { return len(p.pluginViewTabs.list) == 2 })
	h.app.closeTab(shownTab{pluginView: p.pluginViewTabs.list[1]})
	disconnected(t, second)
	h.app.setPluginEnabled(declarativeUIPluginID, false)
	h.awaitWithin(10*time.Second, "the disabled plugin's tab to close", func() bool { return len(p.pluginViewTabs.list) == 0 })
	disconnected(t, first)
}

// A tab whose text the interface language changed is drawn anew, and its project takes it along.
func TestAPluginDrawnTabFollowsTheLanguageAndClosesWithItsProject(t *testing.T) {
	h, kernel, drawn := processViewFixture(t)
	if err := openView(h, pluginservice.PluginViewRequest{PluginID: declarativeUIPluginID, ViewID: declarativeUIWindowID, Key: "a"}); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(10*time.Second, "the tab", func() bool { return len(drawn) == 1 })
	english := <-drawn
	h.app.setLanguage("zh-Hans")
	h.app.invalidator.Invalidate()
	h.awaitWithin(10*time.Second, "the Chinese tab", func() bool { return len(drawn) == 1 })
	disconnected(t, english)
	if opens := kernel.eventsOf("open"); opens[1].params["language"] != h.app.language().Code() {
		t.Fatalf("reopened in %v", opens[1].params["language"])
	}
	h.app.closeProject()
	disconnected(t, <-drawn)
}

// The plugins' processes are told the family the user chose for the editor, not the one Lithe
// brings along, and windows of the application follow a change as tool windows do.
func TestAPluginIsToldTheFonts(t *testing.T) {
	h, _, drawn := processViewFixture(t)
	h.await("a theme", func() bool { return h.app.themes.rendered != nil })
	look := h.app.pluginWindowLook()
	showProcessView(h, true)
	conn := connected(h, drawn)
	message := hears(t, conn, "theme")
	theme, _ := message["theme"].(map[string]any)
	colors, _ := theme["colors"].(map[string]any)
	font, _ := message["editorFont"].(map[string]any)
	if theme["dark"] != true || colors["ui.text"] == nil || colors["syntax.keyword"] == nil || font["family"] != nil || font["size"] != float64(fontprefs.For(nil, fontprefs.Editor).Size) {
		t.Fatalf("the plugin was told %v, %v, %v", theme["dark"], colors["ui.text"], font)
	}
	before := look()
	if before != look() || before.Plugin.Colors == nil {
		t.Fatal("a window of the application has no look to tell its plugin")
	}
	h.app.setFonts([]fontprefs.Font{{Family: "Menlo", Size: 17, Scopes: []fontprefs.Scope{fontprefs.Editor}}})
	h.app.invalidator.Invalidate()
	h.settle()
	font, _ = hears(t, conn, "theme")["editorFont"].(map[string]any)
	want := pluginview.ProcessFont{Family: "Menlo", Size: 17}
	if font["family"] != want.Family || font["size"] != float64(want.Size) || look().Plugin.EditorFont != want {
		t.Fatalf("after the user chose a font: %v, %+v", font, look().Plugin.EditorFont)
	}

	// This process draws the plugin's text, so the plugin measures it in the interface's font.
	t.Cleanup(func() { pluginInterfaceFont.Store(nil) })
	tellInterfaceFont(func(font *pluginview.ProcessInterfaceFont) { font.Family, font.Files = "Inter", []string{"/Inter.otf"} })
	told := pluginInterfaceFont.Load()
	tellInterfaceFont(func(font *pluginview.ProcessInterfaceFont) { font.Family = "Inter" })
	if pluginInterfaceFont.Load() != told {
		t.Error("the plugins are told the same font again")
	}
	h.app.invalidator.Invalidate()
	h.settle()
	font, _ = hears(t, conn, "theme")["interfaceFont"].(map[string]any)
	if font["family"] != "Inter" || !reflect.DeepEqual(font["files"], []any{"/Inter.otf"}) || look().Plugin.InterfaceFont != told {
		t.Fatalf("with a font of Lithe's own: %v, %+v", font, look().Plugin.InterfaceFont)
	}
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
	closeWindow(t, conn)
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
// plugin has no use for is still the workbench's. An editor tab has the title the plugin's window has.
func TestAPluginProcessDrawsAndTakesInput(t *testing.T) {
	for _, place := range []struct {
		name string
		open func(h *harness) error
	}{
		{"tool window", func(h *harness) error { showProcessView(h, true); return nil }},
		{"editor tab", func(h *harness) error {
			return openView(h, pluginservice.PluginViewRequest{PluginID: declarativeUIPluginID, ViewID: declarativeUIWindowID, Key: "colors", Title: "Colors"})
		}},
	} {
		t.Run(place.name, func(t *testing.T) {
			kernel := newWorkbenchPluginViewKernel()
			drawnByAProcess(t, kernel, 24)
			h := newHarnessWithOptions(t, processViewOptions(t, kernel, "dark", "en", "Explorer"))
			openUIPlugin(h)
			if err := place.open(h); err != nil {
				t.Fatal(err)
			}
			h.awaitWithin(20*time.Second, "the plugin's picture", func() bool { return h.shows("Amber 100") && h.shows("Teal 100") })
			for _, tab := range h.app.project.pluginViewTabs.list {
				if tab.label() != "Palette" {
					t.Fatalf("the tab is called %q", tab.label())
				}
			}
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
		})
	}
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
