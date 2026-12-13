package workbench

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

const (
	// debugVariablePageSize is how many children one variables request asks for.
	// Core plans the sequence of pages; the host only chooses their size.
	debugVariablePageSize = 100
)

// debugVarNode is one row of the variable tree: a scope, a variable or a child
// of one. Rows are the host's: Core keeps the page cursor and the adapter keeps
// the values.
type debugVarNode struct {
	name, value, typeName, evaluateName string
	// ref is the adapter's variablesReference; positive when the value has children.
	ref int64
	// named and indexed are the adapter-reported child counts.
	named, indexed int64
	// parentRef is the container the variable lives in, which setVariable needs;
	// zero for a scope.
	parentRef int64
	depth     int
	expanded  bool
	// editSuggestion wraps the user's input for an explicit expression preview.
	editSuggestion [2]string
	// A string slot can hold null, so its editor follows the parent array.
	stringElement bool
	// deferred means the first request resolves this value, not its children.
	deferred bool
	reopen   debugExpansion
	// A write outlives the inline editor, even if the user dismisses it.
	writing bool
	// container holds the children once the node was expanded.
	container *debugVarContainer
	// scope marks a top-level scope row.
	scope bool
	// moreFor marks the status row at the end of an expanded container: it
	// stands for the next page, or shows that one is loading or failed.
	moreFor *debugVarNode
	// id names the row to the Tree so it keeps its focus while rows open.
	id int
	// expensive scopes load only when the user opens them.
	expensive bool
	// registers marks the scope of the adapter's registers (DAP presentationHint "registers"), which the
	// Registers tab shows apart from the variables.
	registers bool
}

// debugExpansion keeps a bounded page count and expanded paths, never stale
// adapter references or page cursors. selected and edited name the child that
// had the selection or the inline editor, so a reload can give them back.
type debugExpansion struct {
	pages            int
	children         map[string]debugExpansion
	selected, edited string
	selectedID       int
}

func (node *debugVarNode) expandedChildren(v *debugVariables) debugExpansion {
	if !node.expanded || node.container == nil {
		return debugExpansion{}
	}
	saved := debugExpansion{pages: len(node.container.page.LoadedPages)}
	for _, child := range node.container.nodes {
		if child == v.selected {
			saved.selected, saved.selectedID = child.name, child.id
		}
		if child == v.edit.node {
			saved.edited = child.name
		}
		if child.expanded {
			if saved.children == nil {
				saved.children = make(map[string]debugExpansion)
			}
			saved.children[child.name] = child.expandedChildren(v)
		}
	}
	return saved
}

// debugArrayElement is the declared element type of an array type name without
// its package: "String" for both "String[]" and "java.lang.String[]". It
// reports false for a type that is not an array.
func debugArrayElement(typeName string) (string, bool) {
	element, ok := strings.CutSuffix(strings.TrimSpace(typeName), "[]")
	if !ok {
		return "", false
	}
	return element[strings.LastIndexByte(element, '.')+1:], true
}

// debugVarContainer is the children of one node and their page cursor.
type debugVarContainer struct {
	ref     int64
	planned bool
	page    core.DebugVariablePageState
	nodes   []*debugVarNode
	// Uncounted objects may return all fields at once. Materialize one window at a time.
	buffered []core.DebugVariable
	// seen fingerprints the children already shown, so Core can count the new
	// ones of a page and recognize an adapter that repeats one.
	seen map[string]struct{}
	// status is the row after the children while more pages exist.
	status   *debugVarNode
	loading  bool
	complete bool
	failure  string
}

// debugVariableEdit is the value being typed for the selected variable.
type debugVariableEdit struct {
	node    *debugVarNode
	field   ui.Field
	focus   bool
	failure string
}

// A single quoted value belongs to the adapter's text editor. Do not
// unescape paths or mistake a composite expression like "a" + "b" for text.
func (node *debugVarNode) useAdapterValue(input string) bool {
	if node.editSuggestion[0] == "" {
		return true
	}
	if !node.stringElement {
		return false
	}
	text := strings.TrimSpace(input)
	if text == "" {
		return true // Clearing a string element writes an empty string.
	}
	if len(text) < 2 || text[0] != '"' || text[len(text)-1] != '"' || strings.ContainsAny(text, "\r\n") {
		return false
	}
	// Skip escaped pairs only for locating the closing quote. The adapter
	// receives the original text, including every backslash.
	for i := 1; i < len(text)-1; i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return false // The first literal ends before the expression does.
		}
	}
	return true
}

// indexedExpression inserts only the entered text into the indexed write
// supplied by Core. The adapter's displayed value can be an object summary.
func (node *debugVarNode) indexedExpression(input string) string {
	if node == nil || node.useAdapterValue(input) || strings.TrimSpace(input) == "" || strings.ContainsAny(input, "\r\n") {
		return ""
	}
	return node.editSuggestion[0] + strings.TrimSpace(input) + node.editSuggestion[1]
}

// debugVariables is the Variables section of the Debug tool window.
type debugVariables struct {
	// frame is the selected index into debugState.frames.
	frame   int
	scopes  []*debugVarNode
	loading bool
	failure string
	// rows is the flattened visible tree, rebuilt before each paint.
	rows []*debugVarNode
	tree ui.TreeState
	// selected is the variable row the edit field acts on.
	selected *debugVarNode
	edit     debugVariableEdit
	// json shows the loaded tree as JSON instead.
	json bool
	// registersView shows the registers scope alone, as the Registers tab does; the Variables tab lists
	// every other scope. It stays on Variables when the adapter reports no registers scope.
	registersView bool
	// jsonLines and jsonList render that text; version rises with every change
	// of the tree so the text is rebuilt only when it changed.
	jsonLines   []string
	jsonList    ui.ListState
	version     uint64
	jsonVersion uint64
	// pending maps an operation ID to the handlers of its result.
	pending map[string]debugOperationHandlers
	// writes counts the Set Value requests still in flight. A reload waits for
	// them (refreshAfterWrites), so an answer never lands on a dropped row.
	writes             int
	refreshAfterWrites bool
	// draft is the inline editor of a row a reload replaced, until the row is back.
	draft debugVariableEdit
	// sequence numbers the operations of this stop.
	sequence uint64
	// nextID hands out row ids; it only grows, so an id is never reused.
	nextID int
}

// reset forgets everything tied to one stop: a reference is only valid while the
// debuggee stays suspended.
func (v *debugVariables) reset() {
	json, pending, nextID, tree := v.json, v.pending, v.nextID, v.tree
	*v = debugVariables{json: json, pending: pending, nextID: nextID, tree: tree}
	for id := range v.pending {
		delete(v.pending, id)
	}
}

// debugVariableKey fingerprints a child by what identifies it on screen.
func debugVariableKey(name, value, typeName, evaluateName string, ref int64) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%d", name, value, typeName, evaluateName, ref)
}

// flatten lists the visible rows in tree order.
func (v *debugVariables) flatten() []*debugVarNode {
	rows := v.rows[:0]
	var walk func(nodes []*debugVarNode)
	walk = func(nodes []*debugVarNode) {
		for _, node := range nodes {
			rows = append(rows, node)
			if node.expanded && node.container != nil {
				walk(node.container.nodes)
				container := node.container
				if container.loading || container.failure != "" || (container.planned && !container.complete) {
					if container.status == nil {
						container.status = &debugVarNode{moreFor: node}
					}
					container.status.depth = node.depth + 1
					rows = append(rows, container.status)
				}
			}
		}
	}
	walk(v.visibleScopes())
	v.rows = rows
	return rows
}

// visibleScopes are the scopes the current tab lists: the registers on the Registers tab, every other scope
// on the Variables tab.
func (v *debugVariables) visibleScopes() []*debugVarNode {
	shown := make([]*debugVarNode, 0, len(v.scopes))
	for _, scope := range v.scopes {
		if scope.registers == v.registersView {
			shown = append(shown, scope)
		}
	}
	return shown
}

// registersScope is the adapter's registers scope, nil when it reports none.
func (v *debugVariables) registersScope() *debugVarNode {
	i := slices.IndexFunc(v.scopes, func(scope *debugVarNode) bool { return scope.registers })
	if i < 0 {
		return nil
	}
	return v.scopes[i]
}

// debugOperationHandlers are what happens to one operation's answer. failed is
// optional: without it a refused request is shown as the Variables section's
// failure and nothing else changes.
type debugOperationHandlers struct {
	done   func(*App, core.DebugOperationResult)
	failed func(a *App, message string, transport bool)
}

// debugOperation queues one session operation and registers the handlers of its
// result. The operation ID is how Core correlates the answer, so the handlers
// are stored before the request is sent.
func (a *App) debugOperation(p *project, label string, call func(ctx context.Context, session *debugSession, operationID string) (core.DebugUpdate, error), handlers debugOperationHandlers) {
	if p == nil || p.debug.activeSession() == nil {
		return
	}
	session := p.debug.activeSession()
	vars := &p.debug.vars
	vars.sequence++
	operationID := fmt.Sprintf("%s-%s-%d", session.id, label, vars.sequence)
	if vars.pending == nil {
		vars.pending = make(map[string]debugOperationHandlers)
	}
	vars.pending[operationID] = handlers
	a.background(p, debugOperationTimeout, func(ctx context.Context) func(*App) {
		session.operationMu.Lock()
		defer session.operationMu.Unlock()
		if session.stopped.Load() {
			return nil
		}
		update, err := call(ctx, session, operationID)
		if err != nil {
			return func(a *App) {
				delete(p.debug.vars.pending, operationID)
				a.finishDebugOperationError(p, session, handlers, err)
			}
		}
		if err := session.writeFrames(update.OutboundFrames); err != nil {
			return func(a *App) { a.finishDebugError(p, session, err) }
		}
		a.postDebugUpdate(p, session, update)
		return nil
	})
}

// finishDebugOperationError shows a failed inspect or edit without ending the
// session: the adapter is still there, only this request was refused.
func (a *App) finishDebugOperationError(p *project, session *debugSession, handlers debugOperationHandlers, err error) {
	if a.project != p || !p.debug.hasSession(session) || errors.Is(err, context.Canceled) {
		return
	}
	defer p.debug.bindSession(session)()
	if handlers.failed != nil {
		handlers.failed(a, err.Error(), true)
		return
	}
	p.debug.vars.failure = err.Error()
}

// completeDebugOperation hands a finished operation's result to its handler and
// reports whether the operation was one of these (the rest are the stack's).
func (a *App) completeDebugOperation(p *project, event core.DebugEvent) bool {
	vars := &p.debug.vars
	handlers, ok := vars.pending[event.OperationID]
	if !ok {
		return false
	}
	delete(vars.pending, event.OperationID)
	switch event.Type {
	case "operationCompleted":
		if event.Result != nil && handlers.done != nil {
			handlers.done(a, *event.Result)
		}
	case "operationFailed":
		if handlers.failed != nil {
			handlers.failed(a, event.Message, false)
			return true
		}
		vars.failure = event.Message
		vars.loading = false
		if p.debug.activeSession() != nil {
			markDebugContainersFailed(vars, event.Message)
		}
	}
	return true
}

// markDebugContainersFailed stops the spinner of every container whose page was
// in flight, so a refused request does not leave a row loading forever.
func markDebugContainersFailed(v *debugVariables, message string) {
	var walk func(nodes []*debugVarNode)
	walk = func(nodes []*debugVarNode) {
		for _, node := range nodes {
			if node.container != nil {
				if node.container.loading {
					node.container.loading = false
					node.container.failure = message
				}
				walk(node.container.nodes)
			}
		}
	}
	walk(v.scopes)
}

// selectDebugFrame makes one stack frame current and loads its scopes.
func (a *App) selectDebugFrame(p *project, index int) {
	d := &p.debug
	if d.activeSession() == nil || index < 0 || index >= len(d.frames) {
		return
	}
	d.vars.reset()
	// The disassembly and memory belong to the frame shown before; the tab that shows them
	// loads them again for this one.
	d.disassembly.reset()
	d.memory.reset()
	d.vars.frame = index
	d.vars.loading = true
	frameID := d.frames[index].ID
	a.debugOperation(p, "scopes", func(ctx context.Context, session *debugSession, operationID string) (core.DebugUpdate, error) {
		return a.kernel.InspectDebug(ctx, core.DebugInspectRequest{SessionID: session.id, OperationID: operationID, Kind: "scopes", FrameID: &frameID})
	}, debugOperationHandlers{done: func(a *App, result core.DebugOperationResult) {
		if p.debug.vars.frame != index || result.Kind != "scopes" {
			return
		}
		p.debug.vars.loading = false
		scopes := make([]*debugVarNode, 0, len(result.Scopes))
		for _, scope := range result.Scopes {
			scopes = append(scopes, &debugVarNode{
				name: scope.Name, ref: scope.VariablesReference, named: scope.NamedVariables, indexed: scope.IndexedVariables,
				scope: true, expensive: scope.Expensive, registers: scope.PresentationHint == "registers",
			})
		}
		p.debug.vars.scopes = scopes
		p.debug.vars.version++
		// The locals open by themselves; an expensive scope waits for the user.
		for _, scope := range scopes {
			if !scope.expensive {
				a.expandDebugNode(p, scope)
				break
			}
		}
	}})
}

// expandDebugNode opens a row and loads its first page of children.
func (a *App) expandDebugNode(p *project, node *debugVarNode) {
	if node.ref <= 0 {
		return
	}
	node.expanded = true
	p.debug.vars.version++
	if node.container == nil {
		node.container = &debugVarContainer{ref: node.ref, seen: make(map[string]struct{})}
	}
	a.loadDebugContainer(p, node)
}

// collapseDebugNode closes a row; its loaded children are kept for the next open.
func (a *App) collapseDebugNode(p *project, node *debugVarNode) {
	node.expanded = false
	p.debug.vars.version++
}

// loadDebugContainer asks for the next page of a node's children: the first call
// plans the cursor through Core, every later one follows the cursor's next window.
func (a *App) loadDebugContainer(p *project, node *debugVarNode) {
	container := node.container
	if container == nil || container.loading || container.complete || p.debug.activeSession() == nil {
		return
	}
	container.loading, container.failure = true, ""
	session := p.debug.activeSession()
	if !container.planned {
		named, indexed := node.named, node.indexed
		if node.deferred {
			named, indexed = 0, 0
		}
		a.background(p, debugOperationTimeout, func(ctx context.Context) func(*App) {
			state, err := a.kernel.PlanDebugVariablePage(ctx, container.ref, named, indexed, debugVariablePageSize)
			return func(a *App) {
				if a.project != p || !p.debug.hasSession(session) || node.container != container {
					return
				}
				defer p.debug.bindSession(session)()
				container.loading = false
				if err != nil {
					container.failure = err.Error()
					return
				}
				container.page, container.planned = state, true
				a.loadDebugContainer(p, node)
			}
		})
		return
	}
	if container.page.Next == nil {
		container.loading, container.complete = false, true
		return
	}
	requested := *container.page.Next
	if len(container.buffered) > 0 {
		a.reduceDebugVariablePage(p, node, requested, container.buffered)
		return
	}
	start, count, reference := int64(requested.Start), int64(requested.Count), container.ref
	// A count can select array-only paging in Java adapters. A lazy
	// reference also needs an unfiltered request for the value itself.
	var offset, limit *int64
	if node.deferred {
		requested.Filter = ""
	} else if node.scope || node.indexed > 0 || node.named > 0 {
		offset, limit = &start, &count
	}
	a.debugOperation(p, "variables", func(ctx context.Context, session *debugSession, operationID string) (core.DebugUpdate, error) {
		return a.kernel.InspectDebug(ctx, core.DebugInspectRequest{
			SessionID: session.id, OperationID: operationID, Kind: "variables",
			VariablesReference: &reference, VariableFilter: requested.Filter, Start: offset, Count: limit,
		})
	}, debugOperationHandlers{done: func(a *App, result core.DebugOperationResult) {
		if node.container != container || result.Kind != "variables" {
			container.loading = false
			return
		}
		if node.deferred && len(result.Variables) == 1 {
			value := result.Variables[0]
			// Java Debug answers a lazy reference with one unnamed row that
			// holds the value. A named row is a real child and stays below.
			if value.Name == "" && !value.Lazy && value.VariablesReference != node.ref {
				// Preserve the row identity and parent for setVariable.
				node.value, node.ref = value.Value, value.VariablesReference
				if value.Type != "" {
					node.typeName = value.Type
				}
				node.named, node.indexed = value.NamedVariables, value.IndexedVariables
				node.container, node.deferred = nil, false
				node.expanded = node.expanded && node.ref > 0
				p.debug.vars.version++
				if node.expanded {
					a.expandDebugNode(p, node)
				}
				return
			}
		}
		if limit == nil {
			// A non-summary lazy response is already the full list of children.
			node.deferred = false
			container.buffered = result.Variables
		}
		a.reduceDebugVariablePage(p, node, requested, result.Variables)
	}, failed: func(a *App, message string, _ bool) {
		container.loading, container.failure = false, message
	}})
}

// reduceDebugVariablePage lets Core decide whether a returned page is kept and
// whether the container is exhausted.
func (a *App) reduceDebugVariablePage(p *project, node *debugVarNode, requested core.DebugVariablePageRequest, page []core.DebugVariable) {
	container, session := node.container, p.debug.activeSession()
	if len(container.buffered) > 0 {
		page = page[:min(len(page), int(requested.Count))]
	}
	items := make([]core.DebugVariablePageItem, 0, len(page))
	fresh := uint64(0)
	for _, variable := range page {
		items = append(items, core.DebugVariablePageItem{
			Name: variable.Name, Value: variable.Value, Type: variable.Type,
			EvaluateName: variable.EvaluateName, VariablesReference: variable.VariablesReference,
		})
		key := debugVariableKey(variable.Name, variable.Value, variable.Type, variable.EvaluateName, variable.VariablesReference)
		if _, known := container.seen[key]; !known {
			fresh++
		}
	}
	state := container.page
	element, array := debugArrayElement(node.typeName)
	a.background(p, debugOperationTimeout, func(ctx context.Context) func(*App) {
		accept, next, err := a.kernel.ReduceDebugVariablePage(ctx, state, requested, items, fresh)
		return func(a *App) {
			if a.project != p || !p.debug.hasSession(session) || node.container != container {
				return
			}
			defer p.debug.bindSession(session)()
			container.loading = false
			if err != nil {
				container.failure = err.Error()
				return
			}
			container.page = next
			v := &p.debug.vars
			if accept {
				for _, variable := range page {
					key := debugVariableKey(variable.Name, variable.Value, variable.Type, variable.EvaluateName, variable.VariablesReference)
					if _, known := container.seen[key]; known {
						continue
					}
					container.seen[key] = struct{}{}
					suggestion := variable.EditSuggestion
					// Primitive arrays use adapter text. String slots keep both
					// options until the editor has the user's input. The array's
					// declared type decides: an Object[] slot holding a String
					// still takes an expression.
					switch element {
					case "bool", "boolean", "byte", "char", "short", "int", "long", "float", "double":
						if array {
							suggestion = [2]string{}
						}
					}
					child := &debugVarNode{
						name: variable.Name, value: variable.Value, typeName: variable.Type, evaluateName: variable.EvaluateName,
						editSuggestion: suggestion, stringElement: array && (element == "String" || element == "string"),
						deferred: variable.Lazy, ref: variable.VariablesReference, named: variable.NamedVariables, indexed: variable.IndexedVariables,
						parentRef: container.ref, depth: node.depth + 1,
					}
					container.nodes = append(container.nodes, child)
					if node.reopen.selected == variable.Name && v.selected == nil {
						v.selected, child.id = child, node.reopen.selectedID
					}
					if node.reopen.edited == variable.Name && v.draft.node != nil && v.edit.node == nil {
						v.edit, v.draft = v.draft, debugVariableEdit{}
						v.edit.node, v.edit.focus = child, false
					}
					if paths, reopen := node.reopen.children[variable.Name]; reopen && !variable.Lazy && node.expanded {
						child.reopen = paths
						a.expandDebugNode(p, child)
					}
				}
				v.version++
			}
			finishedBuffer := false
			if len(container.buffered) > 0 {
				clear(container.buffered[:len(page)])
				container.buffered = container.buffered[len(page):]
				finishedBuffer = len(container.buffered) == 0
			}
			if next.Next == nil || finishedBuffer {
				container.buffered = nil
				node.reopen = debugExpansion{}
				container.complete = true
			} else if accept && node.expanded && len(next.LoadedPages) < node.reopen.pages {
				// Replay only previously visible pages through the new cursor.
				a.loadDebugContainer(p, node)
			}
		}
	})
}

// canEditDebugVariable reports whether the selected row can be given a new
// value: Core allows setVariable only while paused and when the adapter
// advertised it, so the host only mirrors that rule to enable the control.
func canEditDebugVariable(d *debugState, node *debugVarNode) bool {
	return node != nil && node.name != "" && !node.scope && node.parentRef > 0 && d.state == "paused" &&
		d.capabilities != nil && d.capabilities.SupportsSetVariable
}

// setDebugVariable replaces the selected variable's value in its container.
func (a *App) setDebugVariable(p *project, node *debugVarNode, text string) {
	if !canEditDebugVariable(&p.debug, node) {
		return
	}
	v := &p.debug.vars
	e := &v.edit
	if node.writing {
		return
	}
	// As in VS Code, the shown value submitted unchanged is no edit. For an
	// element written by expression, the shown value may be an object summary.
	if strings.TrimSpace(text) == node.value {
		if e.node == node {
			v.edit = debugVariableEdit{}
		}
		return
	}
	// Select one operation before sending anything. A failed operation may
	// already have changed the debuggee and must never be retried implicitly.
	if !node.useAdapterValue(text) {
		expr := node.indexedExpression(text)
		if expr == "" {
			if e.node == node {
				e.failure, e.focus = i18n.Shared(a.language(), "native.enterAValue"), true
			}
			return
		}
		if len(p.debug.frames) == 0 {
			return
		}
		node.writing = true
		v.writes++
		if e.node == node {
			e.failure = ""
		}
		frame := v.frame
		a.evaluateDebugExpression(p, expr, "repl", func(_, _, failure string) {
			current := p.debug.state == "paused" && v.frame == frame
			if current && failure == "" {
				if e.node == node {
					v.edit = debugVariableEdit{}
				}
				// A setter may return the previous value. Reload instead of
				// displaying it, once no other write is in flight.
				v.refreshAfterWrites = true
			}
			a.finishDebugWrite(p, node)
			if current && failure != "" && e.node == node {
				e.failure, e.focus = failure, true
			}
		})
		return
	}
	node.writing = true
	v.writes++
	if e.node == node {
		e.failure = ""
	}
	text = strings.TrimSpace(text)
	parent, name := node.parentRef, node.name
	a.debugOperation(p, "setVariable", func(ctx context.Context, session *debugSession, operationID string) (core.DebugUpdate, error) {
		return a.kernel.SetDebugVariable(ctx, session.id, operationID, parent, name, text)
	}, debugOperationHandlers{done: func(a *App, result core.DebugOperationResult) {
		defer a.finishDebugWrite(p, node)
		if result.Kind != "setVariable" || result.Variable == nil {
			return
		}
		if p.debug.vars.edit.node == node {
			p.debug.vars.edit = debugVariableEdit{}
		}
		replaced := result.Variable
		node.deferred = replaced.Lazy
		node.value, node.typeName, node.ref = replaced.Value, replaced.Type, replaced.VariablesReference
		node.named, node.indexed = replaced.NamedVariables, replaced.IndexedVariables
		// The old children described the old value.
		node.expanded, node.container = false, nil
		p.debug.vars.version++
	}, failed: func(a *App, message string, _ bool) {
		a.finishDebugWrite(p, node)
		if e := &p.debug.vars.edit; e.node == node {
			e.failure, e.focus = message, true
		}
	}})
}

// finishDebugWrite ends one write of this stop and runs the reload that waited
// for it. Handlers of an earlier stop never run, so the count is this stop's.
func (a *App) finishDebugWrite(p *project, node *debugVarNode) {
	v := &p.debug.vars
	node.writing = false
	v.writes = max(v.writes-1, 0)
	if v.writes == 0 && v.refreshAfterWrites {
		v.refreshAfterWrites = false
		a.refreshDebugLocals(p)
	}
}

// refreshDebugLocals drops cached values after a potentially mutating REPL
// expression, as VS Code does. It reopens the loaded pages and expanded rows
// without evaluating lazy values, and gives back the selection and the draft.
func (a *App) refreshDebugLocals(p *project) {
	v := &p.debug.vars
	if v.writes > 0 {
		v.refreshAfterWrites = true
		return
	}
	for _, scope := range v.scopes {
		scope.reopen = scope.expandedChildren(v)
	}
	if v.selected != nil && !v.selected.scope {
		v.selected = nil
	}
	if v.edit.node != nil {
		v.draft, v.edit = v.edit, debugVariableEdit{}
	}
	for _, scope := range v.scopes {
		scope.container = nil
		if scope.expanded {
			a.expandDebugNode(p, scope)
		}
	}
	v.version++
}
