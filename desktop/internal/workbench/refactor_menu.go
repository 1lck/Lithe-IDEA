package workbench

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

const (
	// pluginSemanticRefactorMenu identifies the codeActions request prefetched for the editor's
	// Refactor context submenu.
	pluginSemanticRefactorMenu semanticKind = "refactorMenuCodeActions"

	// refactorMenuTimeout bounds how long the editor Refactor submenu waits for document sync
	// and codeActions prefetch before showing the empty fallback.
	refactorMenuTimeout = 5 * time.Second
)

type refactorMenuStatus uint8

const (
	refactorMenuIdle refactorMenuStatus = iota
	refactorMenuLoading
	refactorMenuReady
	refactorMenuFailed
)

type refactorMenuState struct {
	project     *project
	documentID  int
	revision    int
	target      core.PluginDocumentRange
	server      *pluginServer
	pending     *semanticPending
	checking    *semanticPending
	status      refactorMenuStatus
	actions     []core.PluginSemanticCodeAction
	menuShown   bool
	wait        *time.Timer
	waitTimeout time.Duration
	deadline    time.Time
}

func (s *refactorMenuState) stopWait() {
	if s.wait != nil {
		s.wait.Stop()
		s.wait = nil
	}
}

// serverOffersRefactor reports whether server can supply refactoring code actions. Servers
// that explicitly advertise codeAction.* kinds only offer refactoring when codeAction.refactor
// is present; servers that only advertise generic codeActions without any codeAction.* kinds
// are also asked.
func serverOffersRefactor(server *pluginServer) bool {
	if server == nil || !server.features[featureCodeActions] {
		return false
	}
	if server.features["codeAction.refactor"] {
		return true
	}
	for _, kind := range []string{"quickfix", "source", "source.organizeImports"} {
		if server.features["codeAction."+kind] {
			return false
		}
	}
	return true
}

// editorCodeActionRange returns the current UTF-16 selection range of d, or a zero-width
// range at the caret when nothing is selected.
func editorCodeActionRange(d *document) core.PluginDocumentRange {
	if sLine, sCol, eLine, eCol, ok := d.caretView().SelectionUTF16(); ok {
		return core.PluginDocumentRange{
			Start: core.PluginDocumentPosition{Line: sLine, UTF16Column: sCol},
			End:   core.PluginDocumentPosition{Line: eLine, UTF16Column: eCol},
		}
	}
	line, col := d.caretView().CaretUTF16()
	pos := core.PluginDocumentPosition{Line: line, UTF16Column: col}
	return core.PluginDocumentRange{Start: pos, End: pos}
}

func (a *App) canPrefetchRefactorMenu(p *project, d *document) (*pluginServer, bool) {
	if a.plugins == nil || p == nil || d == nil || p.standalone || a.project != p || d.virtual || d.view.ReadOnly() || d.caretView().IsComposing() {
		return nil, false
	}
	server, offered := a.editorServer(d, featureCodeActions)
	if !offered || !serverOffersRefactor(server) {
		return nil, false
	}
	return server, true
}

func (a *App) clearRefactorMenu() {
	state := &a.semantics.refactorMenu
	state.stopWait()
	if state.pending != nil {
		pending := state.pending
		state.pending = nil
		a.cancelSemantic(pending)
	}
	waitTimeout := state.waitTimeout
	*state = refactorMenuState{waitTimeout: waitTimeout}
}

func (a *App) prefetchRefactorMenu(p *project, d *document) {
	server, ok := a.canPrefetchRefactorMenu(p, d)
	if !ok {
		if d != nil && a.semantics.refactorMenu.documentID == d.id {
			a.clearRefactorMenu()
		}
		return
	}
	rev := d.view.Revision()
	target := editorCodeActionRange(d)
	state := &a.semantics.refactorMenu
	if state.status != refactorMenuIdle &&
		state.project == p &&
		state.documentID == d.id &&
		state.revision == rev &&
		state.target == target &&
		state.server == server {
		return
	}
	wasShown := state.documentID == d.id && state.menuShown
	timeout := state.waitTimeout
	if timeout <= 0 {
		timeout = refactorMenuTimeout
	}
	a.clearRefactorMenu()
	*state = refactorMenuState{
		project:     p,
		documentID:  d.id,
		revision:    rev,
		target:      target,
		server:      server,
		status:      refactorMenuLoading,
		menuShown:   wasShown,
		waitTimeout: state.waitTimeout,
		deadline:    time.Now().Add(timeout),
	}
	if !a.semanticDocumentReady(d) {
		a.armRefactorMenuWait(p, d.id, rev, target, server, nil)
		a.startDocumentSync(p, d)
		return
	}
	a.submitRefactorMenuRequest(p, d, server, target)
}

func (a *App) submitRefactorMenuRequest(p *project, d *document, server *pluginServer, target core.PluginDocumentRange) {
	diags := a.diagnosticsOverlapping(server.session.PluginID, d.path, target)
	if len(diags) == 0 && target.Start == target.End {
		diags = a.diagnosticsOnLine(server.session.PluginID, d.path, target.Start.Line)
	}
	rawCtx := json.RawMessage(`{"triggerKind":1,"only":["refactor"]}`)
	pending := a.submitEditorRequest(pluginSemanticRefactorMenu, p, d, server, core.PluginSemanticRequest{
		Range:             &target,
		Diagnostics:       diags,
		CodeActionContext: rawCtx,
	})
	state := &a.semantics.refactorMenu
	state.pending = pending
	state.status = refactorMenuLoading
	a.armRefactorMenuWait(p, d.id, pending.revision, target, server, pending)
}

func (a *App) expireRefactorMenu(p *project, documentID, revision int, target core.PluginDocumentRange, server *pluginServer, pending *semanticPending) {
	s := &a.semantics.refactorMenu
	if s.status != refactorMenuLoading ||
		s.checking != nil ||
		s.project != p ||
		s.documentID != documentID ||
		s.revision != revision ||
		s.target != target ||
		s.server != server ||
		s.pending != pending {
		return
	}
	if !s.menuShown {
		a.clearRefactorMenu()
		return
	}
	s.wait = nil
	s.status = refactorMenuFailed
	s.actions = nil
	a.backgroundFailed("editor_refactor_menu", context.DeadlineExceeded)
	if pending != nil {
		s.pending = nil
		a.cancelSemantic(pending)
	}
	a.invalidator.Invalidate()
}

func (a *App) armRefactorMenuWait(p *project, documentID, revision int, target core.PluginDocumentRange, server *pluginServer, pending *semanticPending) {
	state := &a.semantics.refactorMenu
	state.stopWait()
	wait := time.Until(state.deadline)
	if wait <= 0 {
		a.expireRefactorMenu(p, documentID, revision, target, server, pending)
		return
	}
	state.wait = time.AfterFunc(wait, func() {
		a.post(func(a *App) {
			a.expireRefactorMenu(p, documentID, revision, target, server, pending)
		})
	})
}

func (a *App) resumeRefactorMenuPrefetch() {
	state := &a.semantics.refactorMenu
	if state.status != refactorMenuLoading || state.pending != nil || state.checking != nil {
		return
	}
	p, d := a.currentSemanticDocument(state.documentID)
	if p == nil || p != state.project || d == nil || d.view.Revision() != state.revision || editorCodeActionRange(d) != state.target {
		a.clearRefactorMenu()
		return
	}
	server, ok := a.canPrefetchRefactorMenu(p, d)
	if !ok || server != state.server {
		a.clearRefactorMenu()
		return
	}
	if !a.semanticDocumentReady(d) {
		return
	}
	state.stopWait()
	if time.Until(state.deadline) <= 0 {
		a.expireRefactorMenu(p, d.id, state.revision, state.target, server, nil)
		return
	}
	a.submitRefactorMenuRequest(p, d, server, state.target)
}

func (a *App) failRefactorMenuSync(d *document) {
	if d == nil {
		return
	}
	state := &a.semantics.refactorMenu
	if state.documentID != d.id || state.status != refactorMenuLoading || state.pending != nil || state.checking != nil {
		return
	}
	state.stopWait()
	state.status = refactorMenuFailed
	state.actions = nil
	a.invalidator.Invalidate()
}

func (a *App) refactorMenuPainted(p *project, d *document, shown bool) {
	state := &a.semantics.refactorMenu
	if shown {
		if d.gutterMenu != nil {
			if state.documentID == d.id {
				a.clearRefactorMenu()
			}
			return
		}
		// Keyboard invocations (such as Shift+F10) open the menu without PointerDown.
		a.prefetchRefactorMenu(p, d)
		if state.documentID == d.id && state.status != refactorMenuIdle {
			state.menuShown = true
		}
		return
	}
	if state.documentID == d.id && state.menuShown {
		a.clearRefactorMenu()
	}
}

func (a *App) applyRefactorMenuCodeActions(pending *semanticPending, event core.BackendEvent, failed bool) {
	state := &a.semantics.refactorMenu
	if state.pending != pending {
		return
	}
	state.stopWait()
	state.pending = nil
	p, d := a.currentSemanticDocument(pending.documentID)
	if p == nil || p != pending.project || d == nil ||
		d.view.Revision() != pending.revision ||
		editorCodeActionRange(d) != state.target ||
		d.caretView().IsComposing() ||
		d.view.ReadOnly() ||
		!a.isCurrentPluginServer(pending.server.session.PluginID, pending.server) {
		a.clearRefactorMenu()
		return
	}
	if failed {
		state.status = refactorMenuFailed
		state.actions = nil
		a.invalidator.Invalidate()
		return
	}
	actions, err := core.PluginSemanticCodeActions(event)
	if err != nil {
		a.backgroundFailed("editor_refactor_menu", err)
		state.status = refactorMenuFailed
		state.actions = nil
		a.invalidator.Invalidate()
		return
	}
	var refactors []core.PluginSemanticCodeAction
	for _, action := range actions {
		if action.Group != "refactor" || strings.TrimSpace(action.Title) == "" {
			continue
		}
		refactors = append(refactors, action)
	}
	opens := make(map[string]bool, len(p.docs.list))
	for _, doc := range p.docs.list {
		opens[doc.path] = !doc.view.ReadOnly() && !doc.caretView().IsComposing()
	}
	for _, action := range refactors {
		if action.Edit == nil {
			continue
		}
		for path := range action.Edit.Changes {
			if opens[path] {
				continue
			}
			state.checking = pending
			target := state.target
			a.background(p, semanticApplyTimeout, func(ctx context.Context) func(*App) {
				available := make([]core.PluginSemanticCodeAction, 0, len(refactors))
				for _, candidate := range refactors {
					if candidate.Edit != nil && !codeActionTargetsAvailable(ctx, candidate.Edit, opens) {
						continue
					}
					available = append(available, candidate)
				}
				return func(a *App) {
					s := &a.semantics.refactorMenu
					if s.checking != pending {
						return
					}
					s.checking = nil
					curP, curD := a.currentSemanticDocument(pending.documentID)
					if curP == nil || curP != pending.project || curD == nil ||
						curD.view.Revision() != pending.revision ||
						editorCodeActionRange(curD) != target ||
						curD.caretView().IsComposing() ||
						curD.view.ReadOnly() ||
						!a.isCurrentPluginServer(pending.server.session.PluginID, pending.server) {
						a.clearRefactorMenu()
						return
					}
					s.status = refactorMenuReady
					s.actions = available
					a.invalidator.Invalidate()
				}
			})
			return
		}
	}
	state.status = refactorMenuReady
	state.actions = refactors
	a.invalidator.Invalidate()
}

func (a *App) editorRefactorMenu(p *project, d *document, menu *ui.MenuItems, readOnly bool) {
	language := a.language()
	server, offered := a.editorServer(d, featureCodeActions)
	canRefactor := !readOnly && !d.caretView().IsComposing() && offered && serverOffersRefactor(server)
	if !canRefactor {
		menu.Sub(i18n.Shared(language, "desktop.contextMenu.refactor"), func(*ui.MenuItems) {}).Disabled(true)
		return
	}
	rev := d.view.Revision()
	target := editorCodeActionRange(d)
	state := &a.semantics.refactorMenu
	menu.Sub(i18n.Shared(language, "desktop.contextMenu.refactor"), func(sub *ui.MenuItems) {
		sub.WidthRange(220, 340)
		matches := state.project == p &&
			state.documentID == d.id &&
			state.revision == rev &&
			state.target == target &&
			state.server == server
		if !matches || state.status == refactorMenuIdle || state.status == refactorMenuLoading {
			sub.Item(i18n.Shared(language, "desktop.contextMenu.refactorFetching")).Disabled(true)
			return
		}
		if len(state.actions) == 0 {
			sub.Item(i18n.Shared(language, "desktop.contextMenu.refactorEmpty")).Disabled(true)
			return
		}
		for _, action := range state.actions {
			chosen := action
			if sub.Item(chosen.Title).Clicked() {
				ui.After(func() { a.invokePluginCodeAction(p, d, server, rev, chosen, surfaceContextMenu) })
			}
		}
	})
}
