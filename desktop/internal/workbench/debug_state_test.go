package workbench

import (
	"context"
	"github.com/vivaui/viva/gfx"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// pausedDebugSession starts the fixture adapter and waits until the debuggee is
// paused with its frames and the first scope's variables loaded.
func pausedDebugSession(t *testing.T) (*harness, *project) {
	t.Helper()
	h := debugHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tests", "debug_source.go"), []byte("package tests\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := openDebugPanel(t, h, root)
	h.clickNamed(h.app.text.Debug.Start)
	awaitStateWithin(t, h, 30*time.Second, "the paused debuggee with its variables", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("debug start failed: %s", p.debug.failure)
		}
		v := &p.debug.vars
		return p.debug.state == "paused" && len(v.scopes) == 2 && v.scopes[0].container != nil && len(v.scopes[0].container.nodes) == 3
	})
	return h, p
}

func findDebugVariable(nodes []*debugVarNode, name string) *debugVarNode {
	for _, node := range nodes {
		if node.name == name {
			return node
		}
	}
	return nil
}

// TestDebugVariablesPageAndEditThroughCore drives the whole Variables section
// against the real adapter process and Core session: scopes load for the
// selected frame, a large container loads page by page by Core's cursor, the
// JSON view mirrors the loaded tree, and a variable can be given a new value.
func TestDebugVariablesPageAndEditThroughCore(t *testing.T) {
	h, p := pausedDebugSession(t)
	v := &p.debug.vars
	locals := v.scopes[0]
	if !locals.expanded || v.scopes[1].expanded || !v.scopes[1].expensive {
		t.Fatalf("the locals open by themselves and an expensive scope waits: %+v %+v", locals, v.scopes[1])
	}
	if caps := p.debug.capabilities; caps == nil || !caps.SupportsSetVariable || len(caps.ExceptionBreakpointFilters) != 2 {
		t.Fatalf("capabilities = %+v", caps)
	}

	items := findDebugVariable(locals.container.nodes, "items")
	h.app.expandDebugNode(p, items)
	awaitStateWithin(t, h, 20*time.Second, "the first page", func() bool {
		return items.container != nil && len(items.container.nodes) == debugVariablePageSize
	})
	if items.container.complete || items.container.page.Next == nil {
		t.Fatalf("a container of 250 is not exhausted after 100: %+v", items.container.page)
	}
	offered := false
	for _, row := range v.flatten() {
		offered = offered || row.moreFor == items
	}
	if !offered {
		t.Fatal("an unfinished container must offer its next page")
	}
	for !items.container.complete {
		before := len(items.container.nodes)
		h.app.loadDebugContainer(p, items)
		awaitStateWithin(t, h, 20*time.Second, "the next page", func() bool {
			return !items.container.loading && (len(items.container.nodes) > before || items.container.complete)
		})
	}
	if len(items.container.nodes) != 250 || items.container.nodes[249].value != "498" {
		t.Fatalf("loaded %d children, last %+v", len(items.container.nodes), items.container.nodes[len(items.container.nodes)-1])
	}

	v.json = true
	h.settle()
	if !strings.Contains(debugJSONText(v.scopes), `"count": 1`) {
		t.Fatalf("the JSON view does not mirror the tree:\n%s", debugJSONText(v.scopes)[:200])
	}
	v.json = false

	count := findDebugVariable(locals.container.nodes, "count")
	v.selected = count
	if !canEditDebugVariable(&p.debug, count) || canEditDebugVariable(&p.debug, locals) {
		t.Fatal("only a variable of a container is editable while paused")
	}
	h.app.setDebugVariable(p, count, " 99 ", false)
	awaitStateWithin(t, h, 20*time.Second, "the replaced value", func() bool { return count.value == "99" })
	if p.debug.failure != "" || v.failure != "" {
		t.Fatalf("failure = %q / %q", p.debug.failure, v.failure)
	}

	h.app.stopDebugByUser(p)
	awaitStateWithin(t, h, 20*time.Second, "the stopped session", func() bool { return p.debug.activeSession() == nil })
	if len(v.scopes) != 0 {
		// Stop leaves the stop's variables to the next reset; they are never
		// shown without a session. The window paints the stop before it is looked at.
		h.settle()
		if h.shows("count") {
			t.Fatal("variables are shown without a session")
		}
	}
}

// TestDebugExceptionFiltersAndDisassembly covers the adapter-declared exception
// filters kept by the project and the Core-paged instruction window.
func TestDebugExceptionFiltersAndDisassembly(t *testing.T) {
	h, p := pausedDebugSession(t)
	d := &p.debug
	uncaught, caught := d.capabilities.ExceptionBreakpointFilters[0], d.capabilities.ExceptionBreakpointFilters[1]
	if !d.exceptions.exceptionEnabled(uncaught) || d.exceptions.exceptionEnabled(caught) {
		t.Fatal("until the user chooses, the adapter's declared defaults show")
	}
	h.app.setDebugException(p, "caught", true)
	h.settle()
	if !d.exceptions.exceptionEnabled(caught) || d.failure != "" {
		t.Fatalf("exception choice not kept: %+v, failure %q", d.exceptions, d.failure)
	}

	if !canDisassemble(d) {
		t.Fatal("the fixture frame carries an instruction pointer and the adapter disassembles")
	}
	h.app.loadDisassembly(p)
	awaitStateWithin(t, h, 20*time.Second, "the instruction window", func() bool { return !d.disassembly.loading && len(d.disassembly.rows) > 0 })
	rows := d.disassembly.rows
	if len(rows) != debugDisassemblyFirstWindow || rows[debugDisassemblyBefore].Address != "0x1000" {
		t.Fatalf("window = %d rows, current %q", len(rows), rows[min(debugDisassemblyBefore, len(rows)-1)].Address)
	}
	first := rows[0].Address
	h.app.loadDisassemblyEdge(p, "before")
	awaitStateWithin(t, h, 20*time.Second, "earlier instructions", func() bool { return !d.disassembly.loading })
	if d.disassembly.rows[0].Address == first || len(d.disassembly.rows) <= len(rows) {
		t.Fatalf("no earlier instructions were added: %d rows", len(d.disassembly.rows))
	}
	h.app.stopDebugByUser(p)
	awaitStateWithin(t, h, 20*time.Second, "the stopped session", func() bool { return p.debug.activeSession() == nil })
}

// TestBackendStartedDebugSessionRunsAndStopsBySessionID drives the window side
// of lithe/host/debug/start: the plugin's own adapter starts with the backend's
// configuration over the real adapter process, and the backend's stop ends it.
func TestBackendStartedDebugSessionRunsAndStopsBySessionID(t *testing.T) {
	h := debugHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tests", "debug_source.go"), []byte("package tests\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := openDebugPanel(t, h, root)
	adapter := p.debug.adapters[0]
	request := pluginservice.DebugSessionRequest{
		PluginID: adapter.PluginID, WorkspaceRoot: root, Label: "Debug from backend",
		AdapterID: adapter.PluginID + "/" + adapter.Declaration.ID, Request: "launch",
		Configuration: map[string]any{"program": "main.script"},
	}
	type outcome struct {
		id  string
		err error
	}
	started := make(chan outcome, 1)
	go func() {
		id, err := h.app.startDebugForBackend(context.Background(), request)
		started <- outcome{id, err}
	}()
	var result outcome
	awaitStateWithin(t, h, 30*time.Second, "the backend's session to start", func() bool {
		select {
		case result = <-started:
			return true
		default:
			return false
		}
	})
	if result.err != nil || result.id == "" || p.debug.activeSession() == nil || p.debug.activeSession().id != result.id {
		t.Fatalf("start = %+v, session %v", result, p.debug.activeSession())
	}
	awaitStateWithin(t, h, 30*time.Second, "the paused backend session", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("backend session failed: %s", p.debug.failure)
		}
		return p.debug.state == "paused"
	})

	// A second start while one runs is refused instead of replacing it.
	refused := make(chan error, 1)
	go func() {
		_, err := h.app.startDebugForBackend(context.Background(), request)
		refused <- err
	}()
	var refusal error
	awaitStateWithin(t, h, 20*time.Second, "the second start's answer", func() bool {
		select {
		case refusal = <-refused:
			return true
		default:
			return false
		}
	})
	if refusal == nil {
		t.Fatal("a second session was started over the running one")
	}

	h.app.stopDebugForBackend(result.id)
	awaitStateWithin(t, h, 20*time.Second, "the session to stop", func() bool { return p.debug.activeSession() == nil })
}

// A lazy object has a summary response before its actual fields.
func TestDebugDeferredObject(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	parent := &debugVarNode{ref: 309, indexed: 1}
	h.app.expandDebugNode(p, parent)
	awaitStateWithin(t, h, 10*time.Second, "object row", func() bool { return len(parent.container.nodes) == 1 })
	obj := parent.container.nodes[0]
	h.app.expandDebugNode(p, obj)
	awaitStateWithin(t, h, 10*time.Second, "object fields", func() bool { return obj.container != nil && !obj.container.loading })
	if obj.value != "Box(8)" || obj.name != "item" || obj.parentRef != 309 || obj.typeName != "Box" || len(obj.container.nodes) != 1 || obj.container.nodes[0].name != "size" || obj.container.nodes[0].parentRef != 311 {
		t.Fatalf("unresolved object %+v, children %+v", obj, obj.container)
	}
}

// Invoking Set Value on a selected row must move keyboard focus to its editor.
func TestDebugInlineValueKeys(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.clickNamed("count = 1")
	for _, key := range []gfx.Key{gfx.KeyEscape, gfx.KeyEnter} {
		h.rightClickNamed("count = 1")
		h.click(center(h.popupHit(h.shared("native.setValue"))))
		input := h.pageHit(h.app.text.Debug.EditValue)
		if h.driver.Snapshot().Focused != input.ID {
			t.Fatal("Set Value did not focus the editor")
		}
		if err := h.driver.Type("87"); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Key(key, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if key == gfx.KeyEscape && (p.debug.vars.edit.node != nil || p.debug.vars.selected.value != "1") {
			t.Fatal("Escape did not discard the edit")
		}
	}
	awaitStateWithin(t, h, 10*time.Second, "changed count", func() bool { return p.debug.vars.selected.value == "87" && p.debug.vars.edit.node == nil })
}

// A user evaluation can modify even variables not named in its result.
func TestDebugEvaluationReloadsLocals(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	scope := p.debug.vars.scopes[0]
	old := scope.container
	findDebugVariable(old.nodes, "count").value = "stale"
	p.debug.watch.input = "count"
	h.app.evaluateDebugInput(p, surfaceButton)
	awaitStateWithin(t, h, 10*time.Second, "refreshed locals", func() bool {
		if scope.container == nil || scope.container == old {
			return false
		}
		n := findDebugVariable(scope.container.nodes, "count")
		return n != nil && n.value == "1"
	})
}

// Set Value as Expression issues just the indexed expression, then reloads the
// container. The fixture rejects a malformed edit, which must keep the input.
// Set Value on the same row stays the adapter's setVariable.
func TestDebugDirectIndexedEdit(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	if err := h.driver.Resize(1280, 1100); err != nil {
		t.Fatal(err)
	}
	h.settle()
	row := v.scopes[0].container.nodes[0]
	row.editSuggestion = [2]string{"items.set(0, ", ")"}
	prior := v.scopes[0].container
	h.redraw()
	h.rightClickNamed("count = 1")
	h.click(center(h.popupHit(h.shared("native.setValue"))))
	if v.edit.node != row || v.edit.expression {
		t.Fatal("Set Value opened the expression editor")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.rightClickNamed("count = 1")
	h.click(center(h.popupHit(h.shared("native.setValueAsExpression"))))
	if v.edit.node != row || !v.edit.expression {
		t.Fatal("Set Value as Expression did not open the expression editor")
	}
	enter := func(input string) {
		t.Helper()
		if err := h.driver.Type(input); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if v.edit.node != row || v.edit.failure != h.shared("native.enterAValue") || row.writing || prior != v.scopes[0].container {
		t.Fatal("empty indexed expression should keep the editor and explain why it cannot be submitted")
	}
	enter("missing")
	awaitStateWithin(t, h, 10*time.Second, "indexed edit response", func() bool { return v.edit.node == nil || v.edit.failure != "" })
	if v.edit.node != row || v.edit.field.Text() != "missing" || row.value != "1" || prior != v.scopes[0].container {
		t.Fatal("failed indexed assignment must keep input and the old value")
	}
	v.edit.field.Select(0, len("missing"))
	h.settle()
	enter("42")
	awaitStateWithin(t, h, 10*time.Second, "refresh on Enter", func() bool {
		c := v.scopes[0].container
		return c != nil && c != prior && !c.loading && len(c.nodes) == 3
	})
	if v.edit.node != nil || v.draft.node != nil {
		t.Fatal("the reload after a successful write reopened the editor")
	}
}

// Unpaged responses should only materialize the requested window of rows.
func TestDebugLargeUncountedObject(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	obj := &debugVarNode{ref: 312}
	h.app.expandDebugNode(p, obj)
	for page := 1; page <= 2; page++ {
		awaitStateWithin(t, h, 10*time.Second, "local page", func() bool { return !obj.container.loading })
		c := obj.container
		if len(c.nodes) != page*debugVariablePageSize || c.complete || c.failure != "" {
			t.Fatalf("page %d: rows=%d complete=%t failure=%s", page, len(c.nodes), c.complete, c.failure)
		}
		if page == 1 {
			if got := c.nodes[0].indexedExpression("3"); got != "os[0] = 3" {
				t.Fatalf("array edit %q", got)
			}
			h.app.loadDebugContainer(p, obj)
		} else if c.nodes[100].name != "100" {
			t.Fatal("second page lost its offset")
		}
	}
}

// Exercise the adapter to Core to host path, including a lazy row that returns children directly.
func TestDebugNestedReloadAndLazyFallback(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	scope := &debugVarNode{ref: 313, scope: true}
	p.debug.vars.scopes = []*debugVarNode{scope}
	open := func(n *debugVarNode) {
		t.Helper()
		h.app.expandDebugNode(p, n)
		awaitStateWithin(t, h, 10*time.Second, "children", func() bool { return n.container != nil && !n.container.loading })
		if len(n.container.nodes) == 0 {
			t.Fatalf("no children for %s: %s", n.name, n.container.failure)
		}
	}
	open(scope)
	if len(scope.container.nodes) != 2 {
		t.Fatal("missing fixture rows")
	}
	outer, lazy := scope.container.nodes[0], scope.container.nodes[1]
	if !lazy.deferred {
		t.Fatal("lost lazy flag")
	}
	open(lazy)
	if len(lazy.container.nodes) != 2 || lazy.container.nodes[0].indexedExpression("7") != "xs.set(0, 7)" {
		t.Fatal("lost list suggestion or fallback children")
	}
	open(outer)
	open(outer.container.nodes[0])
	h.app.refreshDebugLocals(p)
	awaitStateWithin(t, h, 10*time.Second, "restored nested fields", func() bool {
		n := scope
		for _, name := range []string{"outer", "inner", "size"} {
			if !n.expanded || n.container == nil || n.container.loading {
				return false
			}
			n = findDebugVariable(n.container.nodes, name)
			if n == nil {
				return false
			}
		}
		return n.value == "8"
	})
	if n := findDebugVariable(scope.container.nodes, "lazy"); n == nil || n.expanded || n.container != nil {
		t.Fatal("refresh must not evaluate a lazy row")
	}
}

// Closing the editor must not let a second submission race the first response.
func TestDebugPendingWriteSurvivesEditorReset(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	row := findDebugVariable(v.scopes[0].container.nodes, "count")
	v.edit = debugVariableEdit{node: row}
	h.app.setDebugVariable(p, row, "2", false)
	session := p.debug.activeSession()
	seq := session.opSeq.Load()
	v.edit = debugVariableEdit{node: row}
	h.app.setDebugVariable(p, row, "3", false)
	if session.opSeq.Load() != seq {
		t.Fatal("sent a duplicate write")
	}
	awaitStateWithin(t, h, 10*time.Second, "first edit", func() bool { return row.value == "2" })
	h.app.setDebugVariable(p, row, "4", false)
	awaitStateWithin(t, h, 10*time.Second, "second edit", func() bool { return row.value == "4" })
}

// Matching display types do not mean the adapter can parse an object constructor.
func TestDebugObjectArrayEdit(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	array := &debugVarNode{ref: 320, typeName: "Box[]", indexed: 2}
	v.scopes = []*debugVarNode{array}
	h.app.expandDebugNode(p, array)
	awaitStateWithin(t, h, 10*time.Second, "object elements", func() bool { return len(array.container.nodes) == 2 })
	before := array.container
	if got := before.nodes[1].indexedExpression("other"); got != "boxes[1] = other" {
		t.Errorf("missing element type lost the edit suggestion: %q", got)
	}
	row := before.nodes[0]
	v.edit = debugVariableEdit{node: row}
	h.app.setDebugVariable(p, row, "new Box(3)", true)
	awaitStateWithin(t, h, 10*time.Second, "object edit", func() bool { return !row.writing })
	if v.edit.failure != "" {
		t.Fatal(v.edit.failure)
	}
	awaitStateWithin(t, h, 10*time.Second, "reloaded object", func() bool {
		return array.container != nil && array.container != before && len(array.container.nodes) == 2
	})
	if got := array.container.nodes[0].value; got != "Box(3)" {
		t.Fatalf("reloaded %q, want Box(3)", got)
	}
}

// A null slot and a populated one use the same editor. As an expression, the
// preview must match the assignment that the adapter evaluates before locals
// reload; as Set Value, the same text is the adapter's value text.
func TestDebugStringArrayExpressions(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	array := &debugVarNode{ref: 321, typeName: "String[]", indexed: 2}
	v.scopes = []*debugVarNode{array}
	h.app.expandDebugNode(p, array)
	awaitStateWithin(t, h, 10*time.Second, "string elements", func() bool { return len(array.container.nodes) == 2 })
	for i, tc := range []struct{ input, expression, want string }{
		{"replacement", "texts[0] = replacement", `"ready"`},
		{`"a" + "b"`, `texts[1] = "a" + "b"`, `"ab"`},
	} {
		before := array.container
		row := before.nodes[i]
		if got := row.indexedExpression(tc.input); got != tc.expression {
			t.Errorf("preview %q, want %q", got, tc.expression)
		}
		h.app.setDebugVariable(p, row, tc.input, true)
		awaitStateWithin(t, h, 10*time.Second, "string write", func() bool { return !row.writing })
		if array.container == before {
			t.Errorf("wrote %q as raw text instead of evaluating %q", row.value, tc.expression)
			continue
		}
		awaitStateWithin(t, h, 10*time.Second, "refreshed strings", func() bool { return array.container != nil && len(array.container.nodes) == 2 })
		if got := array.container.nodes[i].value; got != tc.want {
			t.Fatalf("stored %q, want %q", got, tc.want)
		}
	}
}

// Deleting the selection is a valid edit for a string element.
func TestDebugClearStringArrayElement(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	array := &debugVarNode{name: "texts", ref: 321, typeName: "String[]", indexed: 2}
	v.scopes = []*debugVarNode{array}
	h.app.expandDebugNode(p, array)
	awaitStateWithin(t, h, 10*time.Second, "string elements", func() bool { return len(array.container.nodes) == 2 })
	row := array.container.nodes[1]
	h.redraw()
	h.rightClickNamed(debugVariableLabel(row))
	h.click(center(h.popupHit(h.shared("native.setValue"))))
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if v.edit.node != row || v.edit.field.Text() != "" {
		t.Fatal("expected an empty draft")
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if v.edit.node == row && !row.writing {
		t.Fatalf("clear was ignored: value=%q failure=%q", row.value, v.edit.failure)
	}
	awaitStateWithin(t, h, 10*time.Second, "cleared string", func() bool { return v.edit.node == nil && row.value == "" })
}

// Set Value hands a string element's text to the adapter unchanged. Only an
// explicit expression would reinterpret backslashes.
func TestDebugArrayValueText(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	scope := &debugVarNode{scope: true, ref: 316}
	h.app.expandDebugNode(p, scope)
	awaitStateWithin(t, h, 10*time.Second, "arrays", func() bool { return len(scope.container.nodes) == 3 })
	element := func(name string) *debugVarNode {
		t.Helper()
		array := findDebugVariable(scope.container.nodes, name)
		if array == nil {
			t.Fatalf("missing %s", name)
		}
		h.app.expandDebugNode(p, array)
		awaitStateWithin(t, h, 10*time.Second, name, func() bool { return len(array.container.nodes) == 1 })
		return array.container.nodes[0]
	}
	const path = `"C:\temp"`
	if got := element("mixed").indexedExpression("other"); got != "mixed[0] = other" {
		t.Fatalf("mixed array expression: %q", got)
	}
	row := element("paths")
	for _, text := range []string{path, `"C:\temp\"draft"`, `"odd\\\"quote"`} {
		h.app.setDebugVariable(p, row, text, false)
		awaitStateWithin(t, h, 10*time.Second, "literal write", func() bool { return !row.writing })
		if row.value != text {
			t.Fatalf("stored %q, want %q", row.value, text)
		}
	}
	for _, expr := range []string{`"a" + "b"`, `"a\\" + "b"`, `"a\"b" + "c"`} {
		if got := row.indexedExpression(expr); got != "paths[0] = "+expr {
			t.Errorf("expression %q became %q", expr, got)
		}
	}
}

// Restore the loaded range with fresh references, stopping before unseen pages.
func TestDebugRefreshRestoresSecondPage(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	scope := &debugVarNode{scope: true, ref: 316}
	p.debug.vars.scopes = []*debugVarNode{scope}
	h.app.expandDebugNode(p, scope)
	awaitStateWithin(t, h, 10*time.Second, "arrays", func() bool { return len(scope.container.nodes) == 3 })
	array := findDebugVariable(scope.container.nodes, "boxes")
	if array == nil {
		t.Fatal("missing boxes")
	}
	h.app.expandDebugNode(p, array)
	awaitStateWithin(t, h, 10*time.Second, "page one", func() bool { return len(array.container.nodes) == 100 })
	h.app.loadDebugContainer(p, array)
	awaitStateWithin(t, h, 10*time.Second, "page two", func() bool { return len(array.container.nodes) == 200 })
	row := array.container.nodes[105]
	h.app.expandDebugNode(p, row)
	awaitStateWithin(t, h, 10*time.Second, "original fields", func() bool { return len(row.container.nodes) == 1 })
	h.app.refreshDebugLocals(p)
	awaitStateWithin(t, h, 10*time.Second, "restored pages", func() bool {
		fresh := findDebugVariable(scope.container.nodes, "boxes")
		if fresh == nil || fresh == array || fresh.container == nil || fresh.container.loading || len(fresh.container.nodes) != 200 {
			return false
		}
		child := fresh.container.nodes[105]
		return !fresh.container.complete && child != row && child.expanded && child.container != nil && len(child.container.nodes) == 1 && child.container.nodes[0].name == "size"
	})
}

// debugEvaluate evaluates expression in the watch context, which reloads nothing,
// and returns its value or the adapter's reason.
func debugEvaluate(t *testing.T, h *harness, p *project, expression string) string {
	t.Helper()
	var got *string
	h.app.evaluateDebugExpression(p, expression, "watch", func(value, _, failure string) {
		if failure != "" {
			value = failure
		}
		got = &value
	})
	awaitStateWithin(t, h, 10*time.Second, "evaluating "+expression, func() bool { return got != nil })
	return *got
}

// expandDebugChildren opens n and waits for its first children.
func expandDebugChildren(t *testing.T, h *harness, p *project, n *debugVarNode) {
	t.Helper()
	h.app.expandDebugNode(p, n)
	awaitStateWithin(t, h, 10*time.Second, "children of "+n.name, func() bool {
		return n.container != nil && !n.container.loading && len(n.container.nodes) > 0
	})
}

// DAP: a lazy variable's reference returns the one variable that holds its
// value. The row keeps its own name and container and takes that variable's
// value, type and reference, whatever the returned variable is named.
func TestDebugDeferredValueIgnoresName(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	scope := &debugVarNode{scope: true, ref: 330}
	p.debug.vars.scopes = []*debugVarNode{scope}
	expandDebugChildren(t, h, p, scope)
	for _, tc := range []struct {
		name, value, typeName string
		ref                   int64
	}{{"pair", "Box", "Box", 311}, {"scalar", "7", "int", 0}} {
		row := findDebugVariable(scope.container.nodes, tc.name)
		if row == nil || !row.deferred {
			t.Fatalf("missing lazy row %s", tc.name)
		}
		h.app.expandDebugNode(p, row)
		awaitStateWithin(t, h, 10*time.Second, "the value of "+tc.name, func() bool {
			return !row.deferred && (row.container == nil || !row.container.loading)
		})
		if row.name != tc.name || row.parentRef != 330 || row.value != tc.value || row.typeName != tc.typeName || row.ref != tc.ref {
			t.Fatalf("%s: name=%q parent=%d value=%q type=%q ref=%d", tc.name, row.name, row.parentRef, row.value, row.typeName, row.ref)
		}
		if tc.ref == 0 {
			if row.expanded || row.container != nil {
				t.Fatalf("%s stayed open without children", tc.name)
			}
			continue
		}
		awaitStateWithin(t, h, 10*time.Second, "fields of "+tc.name, func() bool {
			return row.container != nil && !row.container.loading && len(row.container.nodes) > 0
		})
		if findDebugVariable(row.container.nodes, "size") == nil {
			t.Fatalf("%s did not show the value's fields", tc.name)
		}
	}
}

// The host never reads a type name to choose the write. Set Value is the
// adapter's setVariable for every element type, and Set Value as Expression
// is offered wherever Core suggests an indexed assignment.
func TestDebugSetValueIgnoresTypeNames(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	scope := &debugVarNode{scope: true, ref: 323}
	p.debug.vars.scopes = []*debugVarNode{scope}
	expandDebugChildren(t, h, p, scope)
	array := findDebugVariable(scope.container.nodes, "qualified")
	expandDebugChildren(t, h, p, array)
	grid := findDebugVariable(scope.container.nodes, "grid")
	expandDebugChildren(t, h, p, grid)
	rows := append(append([]*debugVarNode{}, array.container.nodes...), grid.container.nodes...)
	if len(rows) != 3 {
		t.Fatalf("got %d elements", len(rows))
	}
	for _, row := range rows {
		for _, input := range []string{`"C:\temp"`, "replacement", `"a" + "b"`} {
			if got, want := row.indexedExpression(input), row.evaluateName+" = "+input; got != want {
				t.Errorf("%s: %q became %q, want %q", row.evaluateName, input, got, want)
			}
		}
	}
	row := array.container.nodes[0]
	for _, text := range []string{`"C:\temp\"draft"`, "replacement", ""} {
		h.app.setDebugVariable(p, row, text, false)
		awaitStateWithin(t, h, 10*time.Second, "value text write", func() bool { return !row.writing })
		if row.value != text {
			t.Fatalf("stored %q, want the adapter to receive %q", row.value, text)
		}
	}
}

// Like VS Code, submitting the shown value unchanged closes the editor
// without a write, for a variable and for an element written by expression.
func TestDebugUnchangedValueSkipsWrite(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	array := &debugVarNode{ref: 320, typeName: "Box[]", indexed: 2}
	expandDebugChildren(t, h, p, array)
	session := p.debug.activeSession()
	for i, row := range []*debugVarNode{findDebugVariable(v.scopes[0].container.nodes, "count"), array.container.nodes[0]} {
		v.edit = debugVariableEdit{node: row}
		seq := session.opSeq.Load()
		h.app.setDebugVariable(p, row, " "+row.value+" ", i == 1)
		if session.opSeq.Load() != seq || row.writing || v.edit.node != nil {
			t.Fatalf("unchanged %q sent a request or kept the editor", row.value)
		}
	}
}

// A reload waits for a write in flight. Otherwise the answer lands on a row the
// tree no longer shows, and the fresh row accepts a second write.
func TestDebugWriteOutlivesRefresh(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	scope := &debugVarNode{scope: true, ref: 340}
	v.scopes = []*debugVarNode{scope}
	expandDebugChildren(t, h, p, scope)
	row := scope.container.nodes[0]
	h.app.setDebugVariable(p, row, "5", false)
	if !row.writing {
		t.Fatal("the write did not start")
	}
	p.debug.watch.input = "count"
	h.app.evaluateDebugInput(p, surfaceButton)
	awaitStateWithin(t, h, 10*time.Second, "an evaluation while the write waits", func() bool {
		return p.debug.watch.evaluated != nil && p.debug.watch.evaluated.value == "42"
	})
	awaitStateWithin(t, h, 10*time.Second, "the rows shown after the evaluation", func() bool {
		return scope.container != nil && !scope.container.loading && len(scope.container.nodes) == 1
	})
	h.app.setDebugVariable(p, scope.container.nodes[0], "6", false)
	debugEvaluate(t, h, p, "release")
	awaitStateWithin(t, h, 10*time.Second, "the written value in the current tree", func() bool {
		if scope.container == nil || scope.container.loading {
			return false
		}
		n := findDebugVariable(scope.container.nodes, "held")
		return n != nil && n.value == "5" && !n.writing
	})
	if got := debugEvaluate(t, h, p, "heldWrites"); got != "1" {
		t.Fatalf("the adapter received %s writes", got)
	}
}

// A write answered after the user picked another frame changes nothing there.
func TestDebugWriteAnsweredAfterFrameSwitch(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	scope := &debugVarNode{scope: true, ref: 340}
	v.scopes = []*debugVarNode{scope}
	expandDebugChildren(t, h, p, scope)
	row := scope.container.nodes[0]
	v.edit = debugVariableEdit{node: row}
	h.app.setDebugVariable(p, row, "5", false)
	h.app.selectDebugFrame(p, 1)
	awaitStateWithin(t, h, 10*time.Second, "the other frame", func() bool {
		return v.frame == 1 && len(v.scopes) == 2 && v.scopes[0].container != nil && len(v.scopes[0].container.nodes) == 3
	})
	debugEvaluate(t, h, p, "release")
	h.settle()
	if row.value != "1" || v.edit.node != nil || v.selected != nil || findDebugVariable(v.scopes[0].container.nodes, "count").value != "1" {
		t.Fatalf("a stale write changed the new frame: row=%q edit=%v", row.value, v.edit.node)
	}
}

// A reload after an evaluation keeps the selected row, an open draft and every
// loaded page, and asks again only for what was shown.
func TestDebugRefreshKeepsSelectionAndDraft(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	scope := &debugVarNode{scope: true, ref: 316}
	v.scopes = []*debugVarNode{scope}
	expandDebugChildren(t, h, p, scope)
	boxes := findDebugVariable(scope.container.nodes, "boxes")
	expandDebugChildren(t, h, p, boxes)
	for _, rows := range []int{200, 250} {
		h.app.loadDebugContainer(p, boxes)
		awaitStateWithin(t, h, 10*time.Second, "page "+strconv.Itoa(rows), func() bool {
			return !boxes.container.loading && len(boxes.container.nodes) == rows
		})
	}
	row := boxes.container.nodes[105]
	expandDebugChildren(t, h, p, row)
	paths := findDebugVariable(scope.container.nodes, "paths")
	expandDebugChildren(t, h, p, paths)
	v.selected = row
	v.edit = debugVariableEdit{node: paths.container.nodes[0]}
	v.edit.field.SetText("draft")
	h.redraw()
	h.settle()
	selectedID := row.id
	count := func() int {
		t.Helper()
		n, err := strconv.Atoi(debugEvaluate(t, h, p, "variablesRequests"))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	for _, expression := range []string{"count", "boxes[0] = new Box(3)"} {
		old := scope.container
		start := time.Now()
		p.debug.watch.input = expression
		h.app.evaluateDebugInput(p, surfaceButton)
		var fresh, freshPath *debugVarNode
		awaitStateWithin(t, h, 10*time.Second, "reloaded tree after "+expression, func() bool {
			if scope.container == nil || scope.container == old || scope.container.loading {
				return false
			}
			fresh = findDebugVariable(scope.container.nodes, "boxes")
			freshPaths := findDebugVariable(scope.container.nodes, "paths")
			if fresh == nil || fresh.container == nil || !fresh.container.complete || len(fresh.container.nodes) != 250 || freshPaths == nil || freshPaths.container == nil || len(freshPaths.container.nodes) != 1 {
				return false
			}
			freshPath = freshPaths.container.nodes[0]
			child := fresh.container.nodes[105]
			return child.container != nil && !child.container.loading && len(child.container.nodes) == 1
		})
		elapsed := time.Since(start)
		after := count()
		t.Logf("%s: %d variables requests, reloaded in %s", expression, after-before, elapsed.Round(time.Millisecond))
		// The scope, three pages of boxes, boxes[105] and paths; nothing unseen.
		if after-before != 6 {
			t.Errorf("%s: %d variables requests, want 6", expression, after-before)
		}
		before = after
		if row = fresh.container.nodes[105]; v.selected != row || row.id != selectedID {
			t.Fatalf("%s lost the selected row", expression)
		}
		if v.edit.node != freshPath || v.edit.field.Text() != "draft" {
			t.Fatalf("%s lost the draft", expression)
		}
	}
}

// The expression fallback must not consume the draft's space after a rejected
// write at the splitter limit, two levels below the scope.
func TestDebugRefusedSetValueNarrowPane(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	h.app.setLanguage("en")
	showNarrowRefusedWrite(t, h, p)
	v := &p.debug.vars
	// Row hits start after indentation and disclosure, not at the pane's left edge.
	row := h.hit(v.tree.RowID(2))
	width := v.tree.Scroll.ViewportWidth
	right := row.X + row.Width
	field, shown := h.findPageHit(h.app.text.Debug.EditValue)
	submit := h.pageHit(h.app.text.Debug.SetValue)
	retry := h.pageHit(h.shared("native.setValueAsExpression"))
	t.Logf("pane=%v row=%+v draft=%q field=%+v submit=%+v expression=%+v", width, row, v.edit.field.Text(), field.Bounds, submit.Bounds, retry.Bounds)
	if width != 220 || v.edit.node.depth != 2 {
		t.Fatalf("expected a 220px pane and a nested element, got width %v depth %d", width, v.edit.node.depth)
	}
	if !shown || field.Bounds.Width < 36 || v.edit.field.Text() != "42" {
		t.Fatalf("rejected draft must have room for both digits and padding: %+v", field.Bounds)
	}
	for _, hit := range []gfx.Hit{field, submit, retry} {
		b := hit.Bounds
		if hit.Disabled || b.Width <= 0 || b.Height <= 0 || b.X < right-width || b.X+b.Width > right {
			t.Fatalf("%q unreachable within [%v, %v]: %+v", hit.Label, right-width, right, b)
		}
	}
	session := p.debug.activeSession()
	seq := session.opSeq.Load()
	h.sendClick(center(submit.Bounds))
	awaitStateWithin(t, h, 10*time.Second, "the second rejected Set Value", func() bool {
		return session.opSeq.Load() > seq && v.edit.failure != "" && v.writes == 0
	})
	seq = session.opSeq.Load()
	h.clickNamed(h.shared("native.setValueAsExpression"))
	if !v.edit.expression || v.edit.field.Text() != "42" || v.edit.failure != "" || session.opSeq.Load() != seq || h.driver.Snapshot().Focused != h.pageHit(h.app.text.Debug.EditValue).ID {
		t.Fatal("switching to expression must refocus the retained draft without submitting it")
	}
}

func showNarrowRefusedWrite(t *testing.T, h *harness, p *project) {
	t.Helper()
	p.panels.debugSplit.Ratio = 1
	v := &p.debug.vars
	array := &debugVarNode{name: "boxes", ref: 320, indexed: 2, depth: 1}
	v.scopes = []*debugVarNode{{name: "Locals", scope: true, ref: 1, expanded: true, container: &debugVarContainer{nodes: []*debugVarNode{array}}}}
	expandDebugChildren(t, h, p, array)
	row := array.container.nodes[0]
	h.redraw()
	h.settle()
	h.rightClickNamed(debugVariableLabel(row))
	h.click(center(h.popupHit(h.shared("native.setValue"))))
	if err := h.driver.Type("42"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 10*time.Second, "the refused nested write", func() bool {
		return v.edit.node == row && v.edit.failure != "" && !row.writing
	})
	h.redraw()
	h.settle()
}

// When the adapter refuses Set Value on an element Core can assign, the editor
// offers Set Value as Expression. The typed text stays and runs only on Enter.
func TestDebugRefusedSetValueOffersExpression(t *testing.T) {
	h, p := pausedDebugSession(t)
	defer releaseLaunchedDebug(h, p)
	v := &p.debug.vars
	if err := h.driver.Resize(1280, 1100); err != nil {
		t.Fatal(err)
	}
	array := &debugVarNode{name: "boxes", ref: 320, typeName: "Box[]", indexed: 2}
	v.scopes = []*debugVarNode{array}
	expandDebugChildren(t, h, p, array)
	row := array.container.nodes[0]
	before := array.container
	h.redraw()
	h.settle()
	h.rightClickNamed(debugVariableLabel(row))
	h.click(center(h.popupHit(h.shared("native.setValue"))))
	if err := h.driver.Type("new Box(3)"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 10*time.Second, "the refused write", func() bool { return v.edit.failure != "" && !row.writing })
	if v.edit.expression || array.container != before || row.value != "Box(1)" {
		t.Fatal("a refused Set Value changed the row or the mode")
	}
	session := p.debug.activeSession()
	seq := session.opSeq.Load()
	h.clickNamed(h.shared("native.setValueAsExpression"))
	h.settle()
	if !v.edit.expression || v.edit.field.Text() != "new Box(3)" || v.edit.failure != "" || session.opSeq.Load() != seq {
		t.Fatalf("switching kept text %q, expression=%t, and must not send anything", v.edit.field.Text(), v.edit.expression)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 10*time.Second, "the evaluated assignment", func() bool {
		c := array.container
		return c != nil && c != before && !c.loading && len(c.nodes) == 2 && c.nodes[0].value == "Box(3)"
	})
}
