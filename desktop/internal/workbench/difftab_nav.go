package workbench

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

// diffPendingSemantic holds a Definition/Implementation trigger queued while a read-only
// working-tree Diff tab lazily loads its backing tabless document and language server.
type diffPendingSemantic struct {
	path         string
	kind         semanticKind
	line         int
	column       int
	requireCaret bool
	editor       *diffEditor
	before       bool
	paneLine     int
	paneColumn   int
}

func (t *diffTab) canJumpToSide(p *project, before bool) bool {
	if t == nil || t.file == nil {
		return false
	}
	if t.saved != nil && t.saved.title != "" {
		return t.saved.jumpTarget(before) != ""
	}
	return t.canJumpToSource(p)
}

func (t *diffTab) canJumpToSource(p *project) bool {
	if t == nil || t.file == nil {
		return false
	}
	if t.saved != nil && t.saved.title != "" {
		_, before := t.activeSide()
		return t.saved.jumpTarget(before) != ""
	}
	if t.fileMenu != nil && !t.fileMenu.current(p, t.root) {
		return false
	}
	if strings.Contains(t.change.Status, "D") {
		return false
	}
	return t.documentPath(p) != ""
}

func (t *diffTab) canNavigateWorkingFile(p *project) bool {
	if !t.canJumpToSource(p) {
		return false
	}
	if t.commit != "" || t.saved != nil || t.staged {
		return false
	}
	if t.compare != nil && t.compare.target != nil {
		return false
	}
	return t.change.Path != "" && !strings.Contains(t.change.Status, "D")
}

func (t *diffTab) activeSide() (e *diffEditor, before bool) {
	if t == nil {
		return nil, false
	}
	if t.before != nil && t.before.focused {
		return t.before, true
	}
	if t.after != nil && t.after.focused {
		return t.after, false
	}
	if t.lastFocused != nil {
		if t.lastFocused == t.before && t.before != nil {
			return t.before, true
		}
		if t.lastFocused == t.after && t.after != nil {
			return t.after, false
		}
	}
	if t.after != nil {
		return t.after, false
	}
	return t.before, true
}

func (a *App) diffCursorSourceLocation(t *diffTab, e *diffEditor, before bool) (line, column int) {
	if e == nil || e.view == nil {
		return 0, 0
	}
	paneLine, col := e.view.CaretUTF16()
	if !before && a.diffDocument(t) != nil {
		return paneLine, col
	}
	if t.layout == nil {
		return paneLine, col
	}
	return t.layout.sourceLocationForJump(before, paneLine, col)
}

func (a *App) diffWorkingPosition(t *diffTab, e *diffEditor, before bool, paneLine, paneCol int) (line, column int, ok bool) {
	if t == nil || e == nil || e.view == nil {
		return 0, 0, false
	}
	if !before && a.diffDocument(t) != nil {
		return paneLine, max(0, paneCol), true
	}
	if t.layout == nil {
		return 0, 0, false
	}
	return t.layout.workingPosition(before, paneLine, paneCol)
}

func (a *App) diffSemanticDocument(p *project, t *diffTab) *document {
	if p == nil || t == nil || a.project != p || !t.canNavigateWorkingFile(p) {
		return nil
	}
	path := t.documentPath(p)
	if path == "" {
		return nil
	}
	return p.docs.byPath(filepath.Clean(path))
}

func (a *App) diffEditorHit(id gfx.ID) (*diffTab, *diffEditor, bool) {
	p := a.project
	if p == nil || id.IsZero() {
		return nil, nil, false
	}
	for _, t := range p.diffs.list {
		for _, side := range []struct {
			editor *diffEditor
			before bool
		}{{t.before, true}, {t.after, false}} {
			e := side.editor
			if e != nil && (e.hit == id || (e.view != nil && e.view.Owns(id))) {
				return t, e, side.before
			}
		}
	}
	return nil, nil, false
}

func (a *App) canNavigateDiffSymbol(p *project, t *diffTab) bool {
	if a.plugins == nil || p == nil || t == nil || a.project != p || !t.canNavigateWorkingFile(p) {
		return false
	}
	if d := a.diffSemanticDocument(p, t); d != nil {
		return a.canNavigateSymbol(p, d)
	}
	if t.hasLangServer || a.hasActiveLanguageServer(t.languageID) {
		return true
	}
	path := t.documentPath(p)
	return path != "" && a.plugins.HasDefinitionProvider(p.root, path, t.languageID)
}

func (a *App) hasActiveLanguageServer(languageID string) bool {
	if languageID == "" {
		return false
	}
	a.pluginServerMu.Lock()
	pluginID := a.pluginServerLanguages[languageID]
	server := a.pluginServers[pluginID]
	starting := a.pluginServerStarting[languageID]
	a.pluginServerMu.Unlock()
	return starting || (server != nil && server.session != nil && server.session.Documents != nil)
}

func (a *App) navigableDiffSymbolLinkAt(p *project, t *diffTab, e *diffEditor, before bool, x, y float32) (editorview.Link, bool) {
	if e == nil || e.view == nil || !a.canNavigateDiffSymbol(p, t) {
		return editorview.Link{}, false
	}
	if _, _, _, hit := e.view.LineIconAt(x, y); hit {
		return editorview.Link{}, false
	}
	line, col, ok := e.view.CharAt(x, y)
	if !ok {
		return editorview.Link{}, false
	}
	if _, _, workingOK := a.diffWorkingPosition(t, e, before, line, col); !workingOK {
		return editorview.Link{}, false
	}
	link, tokens, ok := symbolLinkInView(e.view, a.linkHover.tokens[:0], line, col, x, y)
	a.linkHover.tokens = tokens
	return link, ok
}

func (a *App) diffLinkPointer(event gfx.PointerEvent, p *project, t *diffTab, e *diffEditor, before bool) (gfx.EventResult, bool) {
	if e == nil || e.view == nil {
		return gfx.EventResult{}, false
	}
	switch event.Kind {
	case gfx.PointerDown:
		a.leaveSemanticHover()
		if a.semantics.codeActions.open || a.semantics.completion.open || a.semantics.definition.open || a.semantics.hover.open {
			a.closePluginSemantics()
		}
		if event.Button != gfx.PointerButtonPrimary || !linkModifierHeld(event.Modifiers) || !t.canNavigateWorkingFile(p) {
			return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
		}
		paneLine, paneCol, ok := e.view.PositionAt(event.X, event.Y)
		if !ok {
			return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
		}
		if _, _, valid := a.diffWorkingPosition(t, e, before, paneLine, paneCol); !valid {
			return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
		}
		a.clearHoveredLink()
		var kind semanticKind = pluginSemanticDefinition
		if event.Modifiers&gfx.ModifierAlt != 0 {
			kind = pluginSemanticImplementation
		}
		a.triggerDiffSemanticNavigation(p, t, e, before, kind, paneLine, paneCol, false)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.PointerMove:
		if !linkModifierHeld(event.Modifiers) || e.view.IsComposing() || !t.canNavigateWorkingFile(p) {
			return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
		}
		if link, ok := a.navigableDiffSymbolLinkAt(p, t, e, before, event.X, event.Y); ok {
			return gfx.EventResult{Repaint: a.applyHoveredLink(e.view, &link)}, false
		}
		return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
	case gfx.PointerExit:
		return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
	}
	return gfx.EventResult{}, false
}

func (a *App) triggerDiffSemanticNavigation(p *project, t *diffTab, e *diffEditor, before bool, kind semanticKind, paneLine, paneCol int, requireCaret bool) bool {
	if (kind == pluginSemanticImplementation && a.plugins == nil) || p == nil || t == nil || e == nil || e.view == nil || a.project != p || !t.canNavigateWorkingFile(p) || e.view.IsComposing() {
		return false
	}
	line, column, ok := a.diffWorkingPosition(t, e, before, paneLine, paneCol)
	if !ok {
		return false
	}
	path := t.documentPath(p)
	if path == "" {
		return false
	}
	path = filepath.Clean(path)
	t.semanticDocPath = path
	if d := p.docs.byPath(path); d != nil {
		if d.languageID != "" && p.remote == nil {
			a.startPluginServer(d.languageID)
		}
		a.startDiffSemanticKind(p, d, kind, line, column, requireCaret, &diffSemanticOrigin{tab: t, editor: e, before: before})
		return true
	}
	t.pendingSemantic = &diffPendingSemantic{
		path:         path,
		kind:         kind,
		line:         line,
		column:       column,
		requireCaret: requireCaret,
		editor:       e,
		before:       before,
		paneLine:     paneLine,
		paneColumn:   paneCol,
	}
	a.openTablessDocument(p, path)
	return true
}

func (a *App) startDiffSemanticKind(p *project, d *document, kind semanticKind, line, column int, requireCaret bool, origin *diffSemanticOrigin) {
	if kind == pluginSemanticImplementation {
		a.startPluginImplementationFromDiff(p, d, line, column, requireCaret, origin)
		return
	}
	a.startPluginDefinitionFromDiff(p, d, line, column, requireCaret, origin)
}

func (a *App) resumeDiffSemantics(p *project, path string) {
	if p == nil || path == "" || a.project != p {
		return
	}
	path = filepath.Clean(path)
	d := p.docs.byPath(path)
	for _, t := range p.diffs.list {
		pending := t.pendingSemantic
		if pending == nil || pending.path != path {
			continue
		}
		t.pendingSemantic = nil
		if d == nil || !t.canNavigateWorkingFile(p) {
			continue
		}
		e := pending.editor
		if e == nil || (e != t.before && e != t.after) || e.view == nil || e.view.IsComposing() {
			continue
		}
		if pending.requireCaret {
			paneLine, paneCol := e.view.CaretUTF16()
			if paneLine != pending.paneLine || paneCol != pending.paneColumn {
				continue
			}
		}
		if d.languageID != "" && p.remote == nil {
			a.startPluginServer(d.languageID)
		}
		a.startDiffSemanticKind(p, d, pending.kind, pending.line, pending.column, pending.requireCaret, &diffSemanticOrigin{tab: t, editor: e, before: pending.before})
	}
}

func (a *App) diffNavigationShortcut(p *project, t *diffTab, e *diffEditor, before bool, event gfx.KeyEvent) (gfx.EventResult, bool) {
	if p == nil || t == nil || e == nil || e.view == nil || event.Release || e.view.IsComposing() {
		return gfx.EventResult{}, false
	}
	chord, ok := keymap.FromEvent(event)
	if !ok || a.editorVimOwnsChord(chord.Modifiers, chord.Name()) {
		return gfx.EventResult{}, false
	}
	if action, found := shortcuts.Find(shortcuts.OpenSelected); found && containsChord(a.settings.Keymap.Effective(action), chord) {
		if !t.canJumpToSource(p) {
			return gfx.EventResult{}, false
		}
		a.jumpToDiffSource(p, t, surfaceShortcut)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	id := a.settings.Keymap.WorkbenchAction(chord)
	switch id {
	case shortcuts.Declaration:
		if !t.canNavigateWorkingFile(p) {
			return gfx.EventResult{}, false
		}
		paneLine, paneCol := e.view.CaretUTF16()
		a.triggerDiffSemanticNavigation(p, t, e, before, pluginSemanticDefinition, paneLine, paneCol, true)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case shortcuts.Implementation:
		if !t.canNavigateWorkingFile(p) {
			return gfx.EventResult{}, false
		}
		paneLine, paneCol := e.view.CaretUTF16()
		a.triggerDiffSemanticNavigation(p, t, e, before, pluginSemanticImplementation, paneLine, paneCol, true)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case shortcuts.NavigateBack, shortcuts.NavigateForward:
		a.stepNavigation(p, id == shortcuts.NavigateForward)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	default:
		if shortcuts.IsDebugControl(id) {
			if !slices.Contains(a.debugShortcutActions(p), id) {
				return gfx.EventResult{}, false
			}
			a.runDebugShortcut(id, p)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		if id == "" {
			return a.editorFunctionKeyShortcut(event, chord, p, e.view)
		}
	}
	return gfx.EventResult{}, false
}

func containsChord(chords []keymap.Chord, target keymap.Chord) bool {
	for _, chord := range chords {
		if chord == target {
			return true
		}
	}
	return false
}

// jumpToDiffSource opens the working-tree file of t in a regular editor tab at the diff
// editor's active line and column.
func (a *App) jumpToDiffSource(p *project, t *diffTab, surface actionSurface) {
	e, before := t.activeSide()
	a.jumpToDiffSideSource(p, t, e, before, surface)
}

func (a *App) jumpToDiffSideSource(p *project, t *diffTab, e *diffEditor, before bool, surface actionSurface) {
	if !t.canJumpToSide(p, before) {
		return
	}
	a.performed("diff.jumpToSource", surface)
	if t.saved != nil && t.saved.title != "" {
		target := t.saved.jumpTarget(before)
		if target == "" {
			return
		}
		var paneLine, paneCol int
		if e != nil && e.view != nil {
			paneLine, paneCol = e.view.CaretUTF16()
		}
		if t.saved.kind == diffSourceFiles {
			if before {
				line, column := 0, 0
				if t.layout != nil {
					line, column = t.layout.beforeLocationForJump(paneLine, paneCol)
				}
				a.openFileAtPosition(p, target, line, column)
				return
			}
			line, column := a.diffCursorSourceLocation(t, e, before)
			a.openFileAtPosition(p, target, line, column)
			return
		}
		line, column := a.diffCursorSourceLocation(t, e, before)
		if line == 0 {
			column += t.saved.rightStartColumn
		}
		line += t.saved.rightLineOffset
		a.openFileAtPosition(p, target, line, column)
		return
	}
	line, column := a.diffCursorSourceLocation(t, e, before)
	a.openDiffWorkingFile(p, t, line, column, true, false)
}

func (a *App) diffCursorNavigable(p *project, t *diffTab, e *diffEditor, before bool) bool {
	if a.plugins == nil || p == nil || t == nil || e == nil || e.view == nil || a.project != p || !t.canNavigateWorkingFile(p) {
		return false
	}
	paneLine, paneCol := e.view.CaretUTF16()
	_, _, ok := a.diffWorkingPosition(t, e, before, paneLine, paneCol)
	return ok
}

func (a *App) diffEditorMenuItems(p *project, t *diffTab, e *diffEditor, before bool) func(*ui.MenuItems) {
	language := a.language()
	primary := primaryModifier()
	return func(menu *ui.MenuItems) {
		menu.WidthRange(220, 300)
		hasView := e != nil && e.view != nil
		hasSelection := false
		if hasView {
			start, end := e.view.Selection()
			hasSelection = start != end || e.view.HasExtraCarets()
		}
		if menu.Item(i18n.Shared(language, "menu.copy")).Icon(a.actionIcon(actionicons.Copy)).Keys(primary, "c").Disabled(!hasSelection).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("diff.contextMenu.copy", surfaceContextMenu)
				a.diffEditorChord(e, "c")
			})
		}
		if menu.Item(i18n.Shared(language, "menu.selectAll")).Keys(primary, "a").Disabled(!hasView).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("diff.contextMenu.selectAll", surfaceContextMenu)
				a.diffEditorChord(e, "a")
			})
		}
		menu.Separator()
		canJump := t.canJumpToSide(p, before)
		if a.withCommandKeys(menu.Item(i18n.Shared(language, "git.jumpToSource")), shortcuts.OpenSelected).Disabled(!canJump).Clicked() {
			ui.After(func() { a.jumpToDiffSideSource(p, t, e, before, surfaceContextMenu) })
		}
		if p != nil && !p.standalone && t.canNavigateWorkingFile(p) {
			menu.Separator()
			canNav := a.diffCursorNavigable(p, t, e, before)
			implDisabled := !canNav
			if canNav {
				if d := a.diffSemanticDocument(p, t); d != nil {
					if server, ok := a.semanticServer(d); ok && server.isReady() && !server.features[featureImplementation] {
						paneLine, paneCol := e.view.CaretUTF16()
						if line, _, ok := a.diffWorkingPosition(t, e, before, paneLine, paneCol); ok && len(editorActionChoices(d.actions, line, "navigate-down")) == 0 {
							implDisabled = true
						}
					}
				}
			}
			if a.withCommandKeys(menu.Item(i18n.Shared(language, "desktop.contextMenu.goToDefinition")), shortcuts.Declaration).Disabled(!canNav).Clicked() {
				ui.After(func() {
					paneLine, paneCol := e.view.CaretUTF16()
					a.triggerDiffSemanticNavigation(p, t, e, before, pluginSemanticDefinition, paneLine, paneCol, false)
				})
			}
			if a.withCommandKeys(menu.Item(i18n.Shared(language, "desktop.contextMenu.goToImplementation")), shortcuts.Implementation).Disabled(implDisabled).Clicked() {
				ui.After(func() {
					paneLine, paneCol := e.view.CaretUTF16()
					a.triggerDiffSemanticNavigation(p, t, e, before, pluginSemanticImplementation, paneLine, paneCol, false)
				})
			}
		}
	}
}
