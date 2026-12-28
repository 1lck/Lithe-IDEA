package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/vivaui/viva/gfx"
)

// A failed view call, a deadline among them, is logged as a failure the user sees; a call
// the view's closing cancelled is not a failure and writes nothing.
func TestViewCallFailedLogsAFailureButNotACancelledCall(t *testing.T) {
	log := &opRecordingLog{}
	a := &App{logSink: log}
	ctx := context.Background()
	a.viewCallFailed(ctx, pluginViewOperation, nil)
	a.viewCallFailed(ctx, pluginViewOperation, context.Canceled)
	a.viewCallFailed(ctx, pluginViewOperation, fmt.Errorf("plugin view: %w", context.Canceled))
	if len(log.records) != 0 {
		t.Fatalf("a call that did not fail was logged: %v", log.records)
	}
	a.viewCallFailed(ctx, pluginViewOperation, errors.New("the backend exited"))
	a.viewCallFailed(ctx, pluginViewOperation, context.DeadlineExceeded)
	if got := log.ops(operationFailedEvent); len(got) != 2 {
		t.Fatalf("failed calls wrote %d %s records, want two: %v", len(got), operationFailedEvent, log.records)
	}
	if got := log.ops(backgroundFailedEvent); len(got) != 0 {
		t.Fatalf("a failure the view draws was logged as background work: %v", got)
	}
}

const (
	declarativeUIPluginID = "dev.lithe.test.declarative-ui"
	declarativeUIWindowID = declarativeUIPluginID + ".explorer"
	declarativeUIItemID   = pluginItemPrefix + declarativeUIWindowID
)

type recordedViewCall struct {
	session   string
	operation string
	function  string
	params    map[string]any
}

type workbenchPluginViewKernel struct {
	*testKernel

	mu       sync.Mutex
	sessions map[string]chan core.BackendEvent
	starts   int
	stops    int
	cancels  []string
	calls    []recordedViewCall
	handler  func(call recordedViewCall, events chan core.BackendEvent)
	// functions are the functions a started backend registers.
	functions []string
}

func newWorkbenchPluginViewKernel() *workbenchPluginViewKernel {
	return &workbenchPluginViewKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		sessions:   make(map[string]chan core.BackendEvent),
		functions:  []string{"explorer.draw"},
	}
}

func (k *workbenchPluginViewKernel) StartPluginBackend(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.starts++
	sessionID := "session-" + request.PluginID + "-" + strconv.Itoa(k.starts)
	events := make(chan core.BackendEvent, 32)
	registered, _ := json.Marshal(map[string][]string{"functions": k.functions})
	events <- core.BackendEvent{Type: "functionsChanged", Result: registered}
	events <- core.BackendEvent{Type: "stateChanged", State: "ready"}
	k.sessions[sessionID] = events
	return core.PluginBackendStarted{SessionID: sessionID}, nil
}

func (k *workbenchPluginViewKernel) WaitBackendEvents(ctx context.Context, sessionID string, _ int) ([]core.BackendEvent, error) {
	k.mu.Lock()
	events := k.sessions[sessionID]
	k.mu.Unlock()
	if events == nil {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	select {
	case event := <-events:
		return []core.BackendEvent{event}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (k *workbenchPluginViewKernel) InvokePluginFunctionInContext(_ context.Context, sessionID, operation, _, function string, params, _ json.RawMessage, _ int) (string, error) {
	var decoded map[string]any
	_ = json.Unmarshal(params, &decoded)
	call := recordedViewCall{
		session:   sessionID,
		operation: operation,
		function:  function,
		params:    decoded,
	}
	k.mu.Lock()
	events := k.sessions[sessionID]
	handler := k.handler
	k.calls = append(k.calls, call)
	k.mu.Unlock()
	if handler != nil && events != nil {
		handler(call, events)
	}
	return operation, nil
}

func (k *workbenchPluginViewKernel) CancelPluginOperation(_ context.Context, sessionID, operation string) error {
	k.mu.Lock()
	k.cancels = append(k.cancels, sessionID+":"+operation)
	k.mu.Unlock()
	return nil
}

func (k *workbenchPluginViewKernel) StopPluginBackend(_ context.Context, sessionID string, _ int) (core.PluginBackendStopReceipt, error) {
	k.mu.Lock()
	k.stops++
	events := k.sessions[sessionID]
	k.mu.Unlock()
	if events != nil {
		select {
		case events <- core.BackendEvent{Type: "stateChanged", State: "stopped"}:
		default:
		}
	}
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *workbenchPluginViewKernel) DestroyPluginBackend(_ context.Context, _ string) (core.PluginBackendDestroyReceipt, error) {
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func (k *workbenchPluginViewKernel) SendPluginHostNotification(context.Context, string, string, json.RawMessage) (bool, error) {
	return true, nil
}

func (k *workbenchPluginViewKernel) complete(events chan core.BackendEvent, operation string, value json.RawMessage) {
	result, _ := json.Marshal(map[string]json.RawMessage{"value": value})
	events <- core.BackendEvent{Type: "requestCompleted", OperationID: operation, Result: result}
}

func (k *workbenchPluginViewKernel) eventsOf(name string) []recordedViewCall {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []recordedViewCall
	for _, call := range k.calls {
		if call.params["event"] == name {
			out = append(out, call)
		}
	}
	return out
}

func (k *workbenchPluginViewKernel) hasCancel(sessionID, operation string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Contains(k.cancels, sessionID+":"+operation)
}

func installDeclarativeUIPlugin(t *testing.T, kernel *workbenchPluginViewKernel) (*harness, string) {
	t.Helper()
	return installUIPlugin(t, kernel, []string{"onView:" + declarativeUIWindowID}, map[string]any{
		"toolWindows": []map[string]any{{
			"id":        declarativeUIWindowID,
			"title":     "Explorer",
			"placement": "right",
			"order":     300,
			"view":      map[string]string{"function": "explorer.draw"},
			"icon":      map[string]string{"host": "plugin"},
		}},
	})
}

// installUIPlugin opens a project with the fixture plugin enabled, whose manifest has the given
// activation events and ui section.
func installUIPlugin(t *testing.T, kernel *workbenchPluginViewKernel, activation []string, ui map[string]any) (*harness, string) {
	t.Helper()
	options := uiPluginOptions(t, kernel, "dark", "en", activation, ui)
	h := newHarnessWithOptions(t, options)
	openUIPlugin(h)
	return h, options.PluginRoot
}

// openUIPlugin opens an empty project and waits for the fixture plugin's contributions.
func openUIPlugin(h *harness) {
	h.t.Helper()
	h.t.Cleanup(func() {
		if h.app.plugins != nil {
			h.app.plugins.DetachWorkspaces()()
		}
	})
	h.open(h.t.TempDir())
	h.app.reloadPluginLanguages()
	h.settle()
}

// uiPluginOptions installs and enables the fixture plugin of installUIPlugin for a window with the
// given theme and language.
func uiPluginOptions(t testing.TB, kernel *workbenchPluginViewKernel, theme, language string, activation []string, ui map[string]any, extraPermissions ...string) Options {
	t.Helper()
	pluginRoot := t.TempDir()
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion":    0,
		"id":               declarativeUIPluginID,
		"displayName":      "Declarative UI Fixture",
		"version":          "1.0.0",
		"pluginAPIVersion": 0,
		"requires":         map[string]int{"backend": 0, "ui": 0},
		"vendor":           map[string]string{"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions":      append([]string{"backend.launch", "ui.contribute", "workspace.metadata"}, extraPermissions...),
		"activationEvents": activation,
		"ui":               ui,
		"backend": map[string]any{
			"launch": map[string]string{"kind": "packaged", "path": "bin/backend"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(pluginRoot, declarativeUIPluginID, "1.0.0")
	writeFixture(t, dir, map[string]string{pluginpkg.ManifestFile: string(manifest), "bin/.keep": ""})
	copyTestBinary(t, filepath.Join(dir, "bin", "backend"))

	preferences := themedTestStore(t, theme)
	if err := pluginstate.New(preferences).SetEnabled(declarativeUIPluginID, true); err != nil {
		t.Fatal(err)
	}
	return Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{language},
	}
}

func declarativeTestView(status, cursor string, expanded bool) json.RawMessage {
	dirItem := map[string]any{
		"id":          "dir",
		"label":       "Directory",
		"hasChildren": true,
	}
	if expanded {
		dirItem["expanded"] = true
		dirItem["children"] = []map[string]any{
			{"id": "child", "label": "Child file"},
		}
	}
	items := []map[string]any{
		dirItem,
		{"id": "i1", "label": "Item 1"},
		{"id": "i2", "label": "Item 2"},
	}
	if cursor == "" {
		items = append(items, map[string]any{"id": "i3", "label": "Page 2 Item"})
	}
	treeNode := map[string]any{"type": "tree", "id": "entries", "label": "Entries", "items": items}
	if cursor != "" {
		treeNode["cursor"] = cursor
	}
	view, _ := json.Marshal([]map[string]any{
		{"type": "label", "id": "status", "text": status},
		{"type": "row", "children": []map[string]any{
			{"type": "button", "id": "sync", "text": "Sync"},
			{"type": "button", "id": "slow", "text": "Slow"},
			{"type": "textField", "id": "filter", "label": "Filter", "value": ""},
		}},
		{"type": "table", "id": "metrics", "columns": []map[string]string{{"title": "Metric"}, {"title": "Value", "align": "end"}}, "rows": [][]string{{"Items", "4"}}},
		treeNode,
		{
			"type":    "canvas",
			"id":      "graph",
			"label":   "Graph",
			"height":  110,
			"viewBox": []int{0, 0, 320, 110},
			"zoom":    []float64{0.5, 4},
			"pan":     true,
			"nodes": []map[string]any{
				{"type": "rect", "x": 0, "y": 0, "w": 320, "h": 110, "fill": "$surface"},
				{
					"type": "group", "id": "node.core", "x": 16, "y": 16, "w": 120, "h": 48,
					"on": []string{"click"}, "label": "Core node",
					"children": []map[string]any{
						{"type": "rect", "x": 0, "y": 0, "w": 120, "h": 48, "stroke": "$line"},
						{"type": "text", "x": 60, "y": 28, "text": "core", "align": "center"},
					},
				},
			},
		},
	})
	return view
}

func TestPluginViewToolWindowControlsPaginationCanvasRefreshAndLanguage(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	var expanded bool
	var mu sync.Mutex
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		mu.Lock()
		defer mu.Unlock()
		statusFor := func(params map[string]any) string {
			if lang, _ := params["language"].(string); lang != "en" && lang != "" {
				return "Ready (" + lang + ")"
			}
			return "Ready"
		}
		var answer map[string]any
		switch call.params["event"] {
		case "open":
			answer = map[string]any{"view": json.RawMessage(declarativeTestView(statusFor(call.params), "page-2", false))}
		case "loadMore":
			answer = map[string]any{"view": json.RawMessage(declarativeTestView(statusFor(call.params), "", expanded))}
		case "click":
			switch call.params["node"] {
			case "sync":
				answer = map[string]any{"patches": []map[string]any{{"op": "set", "id": "status", "fields": map[string]string{"text": "Synced"}}}}
			case "node.core":
				answer = map[string]any{"patches": []map[string]any{{"op": "set", "id": "status", "fields": map[string]string{"text": "Canvas node"}}}}
			default:
				answer = map[string]any{}
			}
		case "change":
			val, _ := call.params["value"].(string)
			answer = map[string]any{"patches": []map[string]any{{"op": "set", "id": "status", "fields": map[string]string{"text": "Filtered: " + val}}}}
		case "expand":
			expanded, _ = call.params["value"].(bool)
			answer = map[string]any{"view": json.RawMessage(declarativeTestView("Expanded", "", expanded))}
		case "refresh":
			answer = map[string]any{"patches": []map[string]any{{"op": "set", "id": "status", "fields": map[string]string{"text": "Refreshed"}}}}
		default:
			answer = map[string]any{}
		}
		raw, _ := json.Marshal(answer)
		kernel.complete(events, call.operation, raw)
	}

	h, _ := installDeclarativeUIPlugin(t, kernel)
	if !slices.Contains(h.zoneItems(zoneRightTop), declarativeUIItemID) {
		t.Fatalf("right zone = %v, want %s", h.zoneItems(zoneRightTop), declarativeUIItemID)
	}
	if kernel.starts != 0 {
		t.Fatalf("backend started before opening tool window: starts=%d", kernel.starts)
	}

	h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
	h.awaitWithin(5*time.Second, "initial paged plugin view", func() bool {
		return h.shows("Page 2 Item") && h.shows("100%") && h.shows("Metric")
	})

	opens := kernel.eventsOf("open")
	if len(opens) != 1 || opens[0].params["language"] != "en" || opens[0].params["instance"] == "" {
		t.Fatalf("open calls = %+v", opens)
	}
	surface, _ := opens[0].params["surface"].(map[string]any)
	if surface["toolWindowID"] != declarativeUIWindowID {
		t.Fatalf("open surface = %v, want %s", surface, declarativeUIWindowID)
	}
	width, _ := opens[0].params["width"].(float64)
	if width <= 0 {
		t.Fatalf("open width = %v, want > 0", width)
	}
	if loadMore := kernel.eventsOf("loadMore"); len(loadMore) != 1 || loadMore[0].params["cursor"] != "page-2" {
		t.Fatalf("loadMore calls = %+v", loadMore)
	}

	// Button click -> patch.
	h.sendNamed("Sync")
	h.awaitWithin(5*time.Second, "Synced", func() bool { return h.shows("Synced") })

	// Text field edit -> Enter commits change.
	h.sendNamed("Filter")
	if err := h.driver.Type("alpha"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(5*time.Second, "Filtered: alpha", func() bool { return h.shows("Filtered: alpha") })

	// Lazy tree expand on double click.
	dirPt := center(h.pageHit("Directory").Bounds)
	if err := h.driver.ClickCount(dirPt.X, dirPt.Y, 2); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(5*time.Second, "Child file", func() bool { return h.shows("Child file") })
	if expandCalls := kernel.eventsOf("expand"); len(expandCalls) != 1 || expandCalls[0].params["item"] != "dir" || expandCalls[0].params["value"] != true {
		t.Fatalf("expand calls = %+v", expandCalls)
	}

	// Canvas zoom button and group click.
	h.sendNamed(i18n.Shared(i18n.English, "desktop.viewer.zoomIn"))
	h.awaitWithin(5*time.Second, "125%", func() bool { return h.shows("125%") })
	h.sendNamed("Core node")
	h.awaitWithin(5*time.Second, "Canvas node", func() bool { return h.shows("Canvas node") })

	// Host-initiated refresh via lithe/host/views/refresh.
	viewState := h.app.project.pluginViews[declarativeUIPluginID+"\x00"+declarativeUIWindowID]
	if viewState == nil {
		t.Fatal("plugin view state is missing")
	}
	instance := viewState.session.Instance()
	ws, ok := h.app.plugins.Contexts.ByPath(h.app.project.root)
	if !ok {
		t.Fatal("workspace context is missing")
	}
	session := h.app.plugins.Host.Running(declarativeUIPluginID)
	if session == nil {
		t.Fatal("running backend session is missing")
	}
	refreshCtx, cancelRefresh := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelRefresh()
	callerCtx := pluginhost.WithCaller(refreshCtx, pluginhost.Caller{PluginID: declarativeUIPluginID, SessionID: session.Session.ID})
	refreshParams, _ := json.Marshal(map[string]any{"context": ws.ContextRef, "instance": instance})
	if _, refusal := h.app.plugins.HostServices.Respond(callerCtx, pluginhost.MethodPrefix+"views/refresh", refreshParams); refusal != nil {
		t.Fatalf("views/refresh refused: %+v", refusal)
	}
	h.awaitWithin(5*time.Second, "Refreshed", func() bool { return h.shows("Refreshed") })

	// Switching interface language closes the old view and opens a new instance with the new locale.
	h.app.setLanguage("zh-Hans")
	h.app.invalidator.Invalidate()
	h.awaitWithin(5*time.Second, "zh-Hans reopen", func() bool {
		return h.shows("Ready (zh-Hans)") && len(kernel.eventsOf("close")) >= 1 && len(kernel.eventsOf("open")) == 2
	})
	reopens := kernel.eventsOf("open")
	if reopens[1].params["language"] != "zh-Hans" || reopens[1].params["instance"] == opens[0].params["instance"] {
		t.Fatalf("reopen = %+v, want new instance with zh-Hans", reopens[1])
	}
}

func TestPluginViewCloseDisableAndProjectCloseCancelInFlightAndDropLateResult(t *testing.T) {
	setupBlockedCall := func(t *testing.T) (*harness, *workbenchPluginViewKernel, chan recordedViewCall, chan chan core.BackendEvent) {
		t.Helper()
		kernel := newWorkbenchPluginViewKernel()
		slowStarted := make(chan recordedViewCall, 4)
		slowEvents := make(chan chan core.BackendEvent, 4)
		kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
			switch call.params["event"] {
			case "open":
				raw, _ := json.Marshal(map[string]any{"view": json.RawMessage(declarativeTestView("Ready", "", false))})
				kernel.complete(events, call.operation, raw)
			case "click":
				if call.params["node"] == "slow" {
					slowStarted <- call
					slowEvents <- events
					return
				}
				kernel.complete(events, call.operation, json.RawMessage(`{}`))
			default:
				kernel.complete(events, call.operation, json.RawMessage(`{}`))
			}
		}
		h, _ := installDeclarativeUIPlugin(t, kernel)
		h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
		h.awaitWithin(5*time.Second, "Ready", func() bool { return h.shows("Ready") })
		return h, kernel, slowStarted, slowEvents
	}

	awaitCall := func(t *testing.T, started chan recordedViewCall, eventsCh chan chan core.BackendEvent) (recordedViewCall, chan core.BackendEvent) {
		t.Helper()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		select {
		case call := <-started:
			select {
			case ev := <-eventsCh:
				return call, ev
			case <-deadline.C:
				t.Fatal("timed out waiting for backend event channel")
			}
		case <-deadline.C:
			t.Fatal("timed out waiting for slow click invocation")
		}
		return recordedViewCall{}, nil
	}

	t.Run("closing tool window cancels in-flight call and ignores late result", func(t *testing.T) {
		h, kernel, slowStarted, slowEvents := setupBlockedCall(t)
		h.sendNamed("Slow")
		inFlight, events := awaitCall(t, slowStarted, slowEvents)

		h.app.post(func(a *App) { a.reduceChrome(core.SetChromeOpen(declarativeUIItemID, false)) })
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h.awaitWithin(5*time.Second, "close cancellation", func() bool {
			return len(h.app.project.pluginViews) == 0 &&
				kernel.hasCancel(inFlight.session, inFlight.operation) &&
				len(kernel.eventsOf("close")) >= 1
		})

		// Late response arriving after close must not appear when the window opens again.
		stale, _ := json.Marshal(map[string]any{"patches": []map[string]any{{"op": "set", "id": "status", "fields": map[string]string{"text": "Stale after close"}}}})
		kernel.complete(events, inFlight.operation, stale)

		h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
		h.awaitWithin(5*time.Second, "reopened Ready", func() bool {
			return h.shows("Ready") && len(kernel.eventsOf("open")) == 2
		})
		if h.shows("Stale after close") {
			t.Fatal("late response after close leaked into reopened view")
		}
		if len(h.app.notifications.list) != 0 {
			t.Fatalf("unexpected error notifications on close cancellation: %+v", h.app.notifications.list)
		}
	})

	t.Run("disabling plugin closes view and stops in-flight backend", func(t *testing.T) {
		h, kernel, slowStarted, slowEvents := setupBlockedCall(t)
		h.sendNamed("Slow")
		inFlight, events := awaitCall(t, slowStarted, slowEvents)

		h.app.setPluginEnabled(declarativeUIPluginID, false)
		h.awaitWithin(5*time.Second, "plugin disabled cleanup", func() bool {
			_, known := h.app.chrome.index[declarativeUIItemID]
			kernel.mu.Lock()
			stops := kernel.stops
			kernel.mu.Unlock()
			// Disabling tears down the plugin backend directly, which rejects pending calls immediately without emitting CancelPluginOperation.
			return !known && len(h.app.project.pluginViews) == 0 && stops >= 1
		})

		stale, _ := json.Marshal(map[string]any{"patches": []map[string]any{{"op": "set", "id": "status", "fields": map[string]string{"text": "Stale after disable"}}}})
		kernel.complete(events, inFlight.operation, stale)
		h.settle()
		if h.shows("Stale after disable") {
			t.Fatal("late response after plugin disable was drawn")
		}
		if len(h.app.notifications.list) != 0 {
			t.Fatalf("unexpected error notifications on disable cancellation: %+v", h.app.notifications.list)
		}
	})

	t.Run("closing project cancels in-flight call", func(t *testing.T) {
		h, kernel, slowStarted, slowEvents := setupBlockedCall(t)
		h.sendNamed("Slow")
		inFlight, events := awaitCall(t, slowStarted, slowEvents)

		h.app.closeProject()
		h.awaitWithin(5*time.Second, "project close cancellation", func() bool {
			return h.app.project == nil && kernel.hasCancel(inFlight.session, inFlight.operation)
		})

		kernel.complete(events, inFlight.operation, json.RawMessage(`{"view":[]}`))
		h.settle()
		if len(h.app.notifications.list) != 0 {
			t.Fatalf("unexpected error notifications on project close cancellation: %+v", h.app.notifications.list)
		}
	})
}
