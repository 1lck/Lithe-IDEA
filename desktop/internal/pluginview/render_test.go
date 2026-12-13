package pluginview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// viewDriver draws a session's view as a tool window body in a headless window and
// addresses its controls by their accessible names, as a user would.
type viewDriver struct {
	t           *testing.T
	b           *backend
	s           *Session
	driver      *app.Driver
	invalidator *app.Invalidator
}

// drawView opens a session whose plugin answers every event with view, takes the open
// answer and draws it.
func drawView(t *testing.T, view string) *viewDriver {
	t.Helper()
	b := newBackend(t)
	b.answer = func(map[string]any) (json.RawMessage, bool, error) { return json.RawMessage(view), true, nil }
	s := b.session()
	show(s)
	b.answered(s)
	if !s.Drawn() {
		t.Fatalf("the open answer was not drawn: %v", s.Err())
	}
	return paintView(t, b, s)
}

// paintView draws the session as a tool window body in a headless window 480 points wide.
func paintView(t *testing.T, b *backend, s *Session) *viewDriver {
	t.Helper()
	theme := ui.LightTheme()
	background := theme.Background
	invalidator := &app.Invalidator{}
	host := &Host{Palette: testPalette(false), Language: i18n.English, Icon: HostIcon}
	page := ui.NewPage(ui.PageConfig{
		View:        func() { Draw(s, host, true) },
		Theme:       &theme,
		Background:  &background,
		Invalidator: invalidator,
		// Every client window the view is drawn in turns these on.
		EllipsisTooltips: true,
	})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 480, Height: 400, Invalidator: invalidator}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return &viewDriver{t: t, b: b, s: s, driver: driver, invalidator: invalidator}
}

// repaint paints the frame again after the session changed outside a paint, as the wake
// the window gets for an answer does.
func (d *viewDriver) repaint() {
	d.t.Helper()
	d.invalidator.Invalidate()
	if err := d.driver.Pump(); err != nil {
		d.t.Fatal(err)
	}
}

// click clicks the middle of the front-most control labeled label and paints again, so
// the work the click left for after the paint runs.
func (d *viewDriver) click(label string) {
	d.t.Helper()
	d.clickCount(label, 1)
}

func (d *viewDriver) clickCount(label string, clicks int) {
	d.t.Helper()
	hits := d.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if hit.Label != label || hit.IsLabel || hit.Backdrop || hit.ID.IsZero() {
			continue
		}
		if err := d.driver.ClickCount(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2, clicks); err != nil {
			d.t.Fatal(err)
		}
		if err := d.driver.Pump(); err != nil {
			d.t.Fatal(err)
		}
		return
	}
	d.t.Fatalf("no control labeled %q", label)
}

// shows reports whether a label of the frame reads exactly text.
func (d *viewDriver) shows(text string) bool {
	for _, label := range d.driver.Snapshot().Labels {
		if label.Value == text {
			return true
		}
	}
	return false
}

// sent runs the one call the clicks queued and is the event it carried.
func (d *viewDriver) sent() map[string]any {
	d.t.Helper()
	if len(d.b.pending) != 1 {
		d.t.Fatalf("%d calls waiting, want one", len(d.b.pending))
	}
	d.b.answered(d.s)
	return d.b.last()
}

func TestDrawSendsClickForAButtonAndDrawsItsText(t *testing.T) {
	d := drawView(t, `[
		{"type": "label", "id": "count", "text": "3 modules"},
		{"type": "row", "children": [
			{"type": "button", "id": "sync", "text": "Sync", "tone": "primary", "icon": "refresh"},
			{"type": "button", "id": "later", "text": "Later", "enabled": false}
		]}
	]`)
	if !d.shows("3 modules") {
		t.Fatal("the label is not drawn")
	}
	d.click("Later")
	if len(d.b.pending) != 0 {
		t.Fatal("a disabled button sent an event")
	}
	d.click("Sync")
	if event := d.sent(); event["event"] != "click" || event["node"] != "sync" {
		t.Fatalf("event = %v, want click on sync", event)
	}
}

func TestDrawSendsChangeForAToggleWithItsValue(t *testing.T) {
	d := drawView(t, `[{"type": "toggle", "id": "watch", "label": "Watch files", "value": false}]`)
	d.click("Watch files")
	if event := d.sent(); event["event"] != "change" || event["node"] != "watch" || event["value"] != true {
		t.Fatalf("event = %v, want change of watch to true", event)
	}
}

func TestDrawSendsChangeForASegmentedChoice(t *testing.T) {
	d := drawView(t, `[{"type":"segmented","id":"mode","label":"Mode","value":"first","options":[
		{"value":"first","label":"First"},{"value":"second","label":"Second"}
	]}]`)
	d.click("Second")
	if event := d.sent(); event["event"] != "change" || event["node"] != "mode" || event["value"] != "second" {
		t.Fatalf("event = %v, want change of mode to second", event)
	}
}

func TestDrawSendsSelectOnceAndActivateForATreeItem(t *testing.T) {
	d := drawView(t, `[{"type": "tree", "id": "modules", "label": "Modules", "items": [
		{"id": "core", "label": "core", "detail": "3 files", "icon": "plugin"},
		{"id": "app", "label": "app"}
	]}]`)
	if !d.shows("3 files") {
		t.Fatal("the item's detail is not drawn")
	}
	d.click("core")
	if event := d.sent(); event["event"] != "select" || event["node"] != "modules" || event["item"] != "core" {
		t.Fatalf("event = %v, want select of core", event)
	}
	d.repaint()
	d.click("core")
	if len(d.b.pending) != 0 {
		t.Fatal("selecting the selected item sent select again")
	}
	d.repaint()
	d.clickCount("app", 2)
	if event := d.sent(); event["event"] != "select" || event["item"] != "app" {
		t.Fatalf("a double click first sent %v, want select of app", event)
	}
	if event := d.sent(); event["event"] != "activate" || event["node"] != "modules" || event["item"] != "app" {
		t.Fatalf("a double click then sent %v, want activate of app", event)
	}
}

// hitOf finds the front-most visible control. Viva retains offscreen rows for Tab navigation.
func (d *viewDriver) hitOf(label string) (gfx.Rect, bool) {
	hits := d.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		if hit := hits[i]; hit.Label == label && !hit.Offscreen && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			return hit.Bounds, true
		}
	}
	return gfx.Rect{}, false
}

// nestedTreeView is a section holding a tree of count items and a toggle under it.
func nestedTreeView(count int) string {
	items := make([]map[string]any, count)
	for i := range items {
		items[i] = map[string]any{"id": "m" + strconv.Itoa(i), "label": "module " + strconv.Itoa(i)}
	}
	view, _ := json.Marshal([]map[string]any{{"type": "section", "title": "Modules", "children": []map[string]any{
		{"type": "tree", "id": "modules", "label": "Modules", "items": items},
		{"type": "toggle", "id": "watch", "label": "Watch", "value": true},
	}}})
	return string(view)
}

// A tree in a section sits in the scrolling body: it takes the height of its rows, so every
// row shows and what follows it sits right under it, up to treeRows rows, past which it
// scrolls by itself.
func TestDrawGivesANestedTreeTheHeightOfItsRows(t *testing.T) {
	d := drawView(t, nestedTreeView(4))
	last, ok := d.hitOf("module 3")
	if !ok {
		t.Fatal("the last row of a short nested tree is not shown")
	}
	toggle, ok := d.hitOf("Watch")
	if !ok {
		t.Fatal("the toggle under the tree is not shown")
	}
	if gap := toggle.Y - (last.Y + last.Height); gap < 0 || gap > 20 {
		t.Fatalf("the toggle is %v under the last row, want right under it", gap)
	}

	d = drawView(t, nestedTreeView(treeRows+8))
	if _, ok := d.hitOf("module " + strconv.Itoa(treeRows-1)); !ok {
		t.Fatalf("a long nested tree does not show %d rows", treeRows)
	}
	if _, ok := d.hitOf("module " + strconv.Itoa(treeRows+1)); ok {
		t.Fatalf("a long nested tree shows more than %d rows instead of scrolling", treeRows)
	}
	if _, ok := d.hitOf("Watch"); !ok {
		t.Fatal("the toggle under a long tree is not shown")
	}
}

func TestDrawShowsTheFailureWithRetry(t *testing.T) {
	d := drawView(t, `[{"type": "button", "id": "sync", "text": "Sync"}]`)
	d.b.answer = func(map[string]any) (json.RawMessage, bool, error) {
		return nil, false, errPluginFailed
	}
	d.click("Sync")
	d.sent()
	d.repaint()
	if !d.shows(i18n.Shared(i18n.English, "desktop.pluginView.failed")) || !d.shows(errPluginFailed.Error()) {
		t.Fatal("the failure and the plugin's own message are not drawn")
	}
	if !d.shows("Sync") {
		t.Fatal("the drawn view went away under the failure")
	}
	d.b.answer = nil
	d.click(i18n.Shared(i18n.English, "desktop.everywhere.retry"))
	if event := d.sent(); event["event"] != "click" || event["node"] != "sync" {
		t.Fatalf("retry sent %v, want the failed click again", event)
	}
}

// errPluginFailed is a backend's own failure, shown untranslated under the host's words.
var errPluginFailed = errors.New("the index is locked")

func TestDrawSendsOpenAndResizeWithTheWidthItsNodesAreLaidOutIn(t *testing.T) {
	b := newBackend(t)
	b.answer = func(map[string]any) (json.RawMessage, bool, error) { return resizeView(), true, nil }
	s := b.session()
	s.Open()
	d := paintView(t, b, s)
	// The window is 480 points wide, and the body pads the nodes by 10 on each side.
	if open := d.sent(); open["event"] != "open" || open["width"] != 460.0 {
		t.Fatalf("event = %v, want open at the width the first paint measured", open)
	}
	d.repaint()
	if err := d.driver.Resize(400, 400); err != nil {
		t.Fatal(err)
	}
	if len(b.pending) != 0 {
		t.Fatal("resize went out before the width settled")
	}
	b.now = b.now.Add(settleDelay)
	d.repaint()
	if resize := d.sent(); resize["event"] != "resize" || resize["width"] != 380.0 {
		t.Fatalf("event = %v, want resize at the new width", resize)
	}
}

// await pumps frames until condition is true, or fails before the local deadline.
func (d *viewDriver) await(what string, condition func() bool) {
	d.t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		if condition() {
			return
		}
		select {
		case <-d.driver.Wakes():
			if err := d.driver.Pump(); err != nil {
				d.t.Fatalf("pump while waiting for %s: %v", what, err)
			}
		case <-deadline.C:
			d.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestDrawTextFieldCommitsOnEnterOrBlurAndSkipsDisabled(t *testing.T) {
	d := drawView(t, `[
		{"type": "textField", "id": "query", "label": "Query", "value": ""},
		{"type": "button", "id": "other", "text": "Other"},
		{"type": "textField", "id": "locked", "label": "Locked", "value": "fixed", "enabled": false}
	]`)
	d.click("Query")
	if err := d.driver.Type("abc"); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(d.b.pending) != 0 {
		t.Fatalf("typing emitted %d calls per keystroke, want 0", len(d.b.pending))
	}
	if err := d.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if event := d.sent(); event["event"] != "change" || event["node"] != "query" || event["value"] != "abc" {
		t.Fatalf("Enter sent %v, want change on query with abc", event)
	}
	d.repaint()
	if err := d.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(d.b.pending) != 0 {
		t.Fatalf("re-submitting unchanged text sent %d calls, want 0", len(d.b.pending))
	}

	if err := d.driver.Type("d"); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(d.b.pending) != 0 {
		t.Fatalf("typing before blur emitted %d calls, want 0", len(d.b.pending))
	}
	d.click("Other")
	if event := d.sent(); event["event"] != "change" || event["node"] != "query" || event["value"] != "abcd" {
		t.Fatalf("blur sent %v, want change on query with abcd", event)
	}
	if event := d.sent(); event["event"] != "click" || event["node"] != "other" {
		t.Fatalf("button click after blur sent %v, want click on other", event)
	}

	d.click("Locked")
	if err := d.driver.Type("z"); err == nil {
		t.Fatal("clicking a disabled field focused a text input")
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(d.b.pending) != 0 {
		t.Fatalf("typing into disabled field sent %d calls, want 0", len(d.b.pending))
	}
}

func pagedTreeView(count int, cursor string) json.RawMessage {
	items := make([]map[string]any, count)
	items[0] = map[string]any{"id": "branch", "label": "Branch", "hasChildren": true}
	for i := 1; i < count; i++ {
		items[i] = map[string]any{"id": fmt.Sprintf("i%d", i), "label": fmt.Sprintf("item %d", i)}
	}
	view, _ := json.Marshal([]map[string]any{{
		"type":   "tree",
		"id":     "entries",
		"label":  "Entries",
		"cursor": cursor,
		"items":  items,
	}})
	return view
}

func TestDrawTreeExpandAndCorePagedLoadMore(t *testing.T) {
	b := newBackend(t)
	b.answer = func(params map[string]any) (json.RawMessage, bool, error) {
		switch params["cursor"] {
		case "page-2":
			return pagedTreeView(12, "page-3"), true, nil
		case "page-3":
			return pagedTreeView(14, ""), true, nil
		}
		if params["event"] == "open" {
			return pagedTreeView(10, "page-2"), true, nil
		}
		return nil, false, nil
	}
	var pageCalls atomic.Int32
	client := core.NewClient()
	s := b.session(func(o *Options) {
		o.Page = func(ctx context.Context, request, target any) error {
			err := client.PluginWorkflow(ctx, request, target)
			pageCalls.Add(1)
			return err
		}
	})
	show(s)
	b.answered(s)
	d := paintView(t, b, s)

	d.await("first loadMore", func() bool { return len(d.b.pending) > 0 })
	if event := d.sent(); event["event"] != "loadMore" || event["node"] != "entries" || event["cursor"] != "page-2" {
		t.Fatalf("first page event = %v, want loadMore page-2", event)
	}
	d.repaint()

	d.await("second loadMore", func() bool { return len(d.b.pending) > 0 })
	if event := d.sent(); event["event"] != "loadMore" || event["node"] != "entries" || event["cursor"] != "page-3" {
		t.Fatalf("second page event = %v, want loadMore page-3", event)
	}
	beforeExhausted := pageCalls.Load()
	d.repaint()
	d.await("exhausted treePage check", func() bool { return pageCalls.Load() > beforeExhausted })
	d.repaint()
	if !d.shows("item 13") {
		t.Fatal("loaded page item 13 is not shown")
	}
	if len(d.b.pending) != 0 {
		t.Fatalf("exhausted cursor queued %d extra calls", len(d.b.pending))
	}

	d.clickCount("Branch", 2)
	if event := d.sent(); event["event"] != "select" || event["node"] != "entries" || event["item"] != "branch" {
		t.Fatalf("double-click select = %v", event)
	}
	if event := d.sent(); event["event"] != "expand" || event["node"] != "entries" || event["item"] != "branch" || event["value"] != true {
		t.Fatalf("double-click expand(true) = %v", event)
	}
	if event := d.sent(); event["event"] != "activate" || event["node"] != "entries" || event["item"] != "branch" {
		t.Fatalf("double-click activate = %v", event)
	}
	d.repaint()

	d.clickCount("Branch", 2)
	if event := d.sent(); event["event"] != "expand" || event["node"] != "entries" || event["item"] != "branch" || event["value"] != false {
		t.Fatalf("second double-click expand(false) = %v", event)
	}
	if event := d.sent(); event["event"] != "activate" || event["node"] != "entries" || event["item"] != "branch" {
		t.Fatalf("second double-click activate = %v", event)
	}
}

func TestDrawTableKeyValueBannerAndCanvasZoomButtons(t *testing.T) {
	d := drawView(t, `[
		{"type": "banner", "tone": "warning", "text": "Degraded index"},
		{"type": "keyValue", "items": [{"label": "Root", "value": "/workspace"}]},
		{"type": "table", "id": "metrics", "columns": [{"title": "Module"}, {"title": "Files", "align": "end"}], "rows": [["core", "12"], ["ui", "8"]]},
		{"type": "canvas", "id": "graph", "label": "Graph", "height": 140, "viewBox": [0, 0, 320, 140], "zoom": [0.5, 4], "pan": true, "on": ["viewport"], "nodes": [
			{"type": "rect", "x": 0, "y": 0, "w": 320, "h": 140, "fill": "$surface"}
		]}
	]`)
	for _, want := range []string{"Degraded index", "Root", "/workspace", "Module", "Files", "core", "12", "ui", "8", "100%"} {
		if !d.shows(want) {
			t.Fatalf("expected %q to be drawn", want)
		}
	}

	d.click(i18n.Shared(i18n.English, "desktop.viewer.zoomIn"))
	d.repaint()
	if !d.shows("125%") {
		t.Fatalf("zoom label did not update to 125%%")
	}
	d.b.now = d.b.now.Add(settleDelay)
	d.repaint()
	zoomedIn := d.sent()
	viewportIn, _ := zoomedIn["viewport"].(map[string]any)
	widthIn, _ := viewportIn["width"].(float64)
	if zoomedIn["event"] != "viewport" || zoomedIn["canvas"] != "graph" || widthIn <= 0 || widthIn >= 320 {
		t.Fatalf("zoom-in viewport = %v, want width < 320", zoomedIn)
	}

	d.click(i18n.Shared(i18n.English, "desktop.pluginView.zoom"))
	d.repaint()
	if !d.shows("100%") {
		t.Fatalf("zoom reset did not restore 100%%")
	}
	d.b.now = d.b.now.Add(settleDelay)
	d.repaint()
	reset := d.sent()
	viewportReset, _ := reset["viewport"].(map[string]any)
	widthReset, _ := viewportReset["width"].(float64)
	if reset["event"] != "viewport" || widthReset <= widthIn {
		t.Fatalf("zoom-reset viewport = %v, want width > %v", reset, widthIn)
	}

	d.click(i18n.Shared(i18n.English, "desktop.viewer.zoomOut"))
	d.repaint()
	if !d.shows("80%") {
		t.Fatalf("zoom-out label did not update to 80%%")
	}
	d.b.now = d.b.now.Add(settleDelay)
	d.repaint()
	if zoomedOut := d.sent(); zoomedOut["event"] != "viewport" || zoomedOut["canvas"] != "graph" {
		t.Fatalf("zoom-out viewport = %v", zoomedOut)
	}
}

func TestFooterControlsOnlyChooseAnUnambiguousDraft(t *testing.T) {
	field := Node{Type: "textField", ID: "body"}
	preview := Node{Type: "button", ID: "preview", Tone: "primary", AgentPreview: "draft"}
	disabled, off := preview, false
	disabled.Enabled = &off
	for _, test := range []struct {
		name                 string
		actions              []Node
		wantField, wantDraft bool
	}{
		{"one draft", []Node{preview}, true, true},
		{"disabled", []Node{disabled}, true, false},
		{"no implicit click", []Node{{Type: "button", Tone: "primary"}}, true, false},
		{"no relay", []Node{{Type: "button", Tone: "primary", AgentPreview: "relay"}}, true, false},
		{"two drafts", []Node{preview, preview}, true, false},
		{"multiple fields", []Node{field, preview}, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			nodes := []Node{field, {Type: "row", Children: test.actions}}
			input, action := footerControls(nodes)
			if (input != nil) != test.wantField || (action != nil) != test.wantDraft || input != nil && input != &nodes[0] || action != nil && action != &test.actions[0] {
				t.Fatalf("wrong keyboard targets: field=%v draft=%v", input != nil, action != nil)
			}
		})
	}
}

func TestParticipantChangeCommitsTheOutgoingComposerBeforeSwitching(t *testing.T) {
	d := drawView(t, `[
		{"type":"agentTarget","id":"recipient","text":"Shared","value":"room"},
		{"type":"section","style":"footer","children":[
			{"type":"textField","id":"outgoing","label":"Note","value":""}
		]}
	]`)
	d.click("Note")
	if err := d.driver.Type("still editing"); err != nil {
		t.Fatal(err)
	}
	if len(d.b.pending) != 0 {
		t.Fatal("typing sent the note before switching")
	}
	// A native activation can deliver the selection before the next
	// paint reports blur on the old field. Keep that ordering explicit.
	revoked, cancel := context.WithCancel(t.Context())
	cancel()
	d.s.ChangeParticipant("recipient", "first.0123456789abcdef00000000", revoked)
	if len(d.b.pending) != 0 {
		t.Fatal("revoked selection flushed a pending message")
	}
	d.s.ChangeParticipant("recipient", "first.0123456789abcdef00000000", t.Context())
	if e := d.sent(); e["node"] != "outgoing" || e["value"] != "still editing" {
		t.Fatalf("first event = %v, want the outgoing input", e)
	}
	if e := d.sent(); e["node"] != "recipient" || e["value"] != "first.0123456789abcdef00000000" {
		t.Fatalf("second event = %v, want the new recipient", e)
	}
	if err := d.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	d.repaint()
	if len(d.b.pending) != 0 {
		t.Fatal("the same text was submitted twice")
	}
}
