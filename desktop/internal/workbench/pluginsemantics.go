package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowncode"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pacing"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// Language semantics for the editor: definition, hover and explicit completion.
//
// Core owns the language-server protocol and normalises every answer
// (locations, hover contents and completion items). This file only decides when
// to ask, how to present the normalised answer, and which answers are stale. It
// never parses a raw LSP Location and never derives completion rules: the
// completion list keeps Core's order and Core applies the accepted text edits.

const (
	// pluginSemanticCompleted is the Core runtime event carrying a finished
	// semantic operation.
	pluginSemanticCompleted = "requestCompleted"
	// pluginFeaturesChanged is the Core runtime event carrying the session's offered
	// features and, with completion, its completionOptions.
	pluginFeaturesChanged = "featuresChanged"
	// The semantic operations the editor asks for.
	pluginSemanticDefinition             = "definition"
	pluginSemanticImplementation         = "implementation"
	pluginSemanticHover                  = "hover"
	pluginSemanticCompletion             = "completion"
	pluginSemanticResolveCompletion      = "resolveCompletion"
	pluginSemanticReferences             = "references"
	pluginSemanticFormatting             = "formatting"
	pluginSemanticRangeFormatting        = "rangeFormatting"
	pluginSemanticRename                 = "rename"
	pluginSemanticPreCommitFormat        = "preCommitFormatting"
	pluginSemanticPreCommitCodeActions   = "preCommitCodeActions"
	pluginSemanticPreCommitResolveAction = "preCommitResolveCodeAction"
	// The LSP methods Core reports on a completed event. They are matched only
	// against the host's own pending operation, never used to derive a rule.
	pluginMethodDefinition      = "textDocument/definition"
	pluginMethodImplementation  = "textDocument/implementation"
	pluginMethodHover           = "textDocument/hover"
	pluginMethodCompletion      = "textDocument/completion"
	pluginMethodReferences      = "textDocument/references"
	pluginMethodFormatting      = "textDocument/formatting"
	pluginMethodRangeFormatting = "textDocument/rangeFormatting"
	pluginMethodRename          = "textDocument/rename"
	featureImplementation       = "implementation"

	// semanticStartTimeout bounds one asynchronous request submission. The
	// request only enters Core's queue, so this is a failure bound, not a wait.
	semanticStartTimeout = 10 * time.Second
	// builtinCompletionTimeout bounds Core's in-memory current-file completion fallback.
	builtinCompletionTimeout = 5 * time.Second
	// maxBuiltinCompletionBytes caps document snapshot copies sent to lsp.builtinCompletions.
	maxBuiltinCompletionBytes = 2 << 20
	// builtinHoverTimeout bounds Core's in-memory current-file hover fallback.
	builtinHoverTimeout = 5 * time.Second
	// maxBuiltinHoverBytes caps document snapshot copies sent to lsp.builtinHover.
	maxBuiltinHoverBytes = 2 << 20
	// builtinNavigationTimeout bounds Core's in-memory current-file navigation fallback.
	builtinNavigationTimeout = 5 * time.Second
	// maxBuiltinNavigationBytes caps document snapshot copies sent to lsp.builtinNavigation.
	maxBuiltinNavigationBytes = 2 << 20
	// semanticEditTimeout bounds snippet conversion and Core's edit validation
	// when a completion is accepted.
	semanticEditTimeout = 10 * time.Second
	// semanticCancelTimeout bounds one cancellation write.
	semanticCancelTimeout = 5 * time.Second
	// maxCompletionItems bounds the completion list the window keeps. Core's
	// answer is already normalised; excess candidates are dropped instead of
	// growing an unbounded popup.
	maxCompletionItems = 500
	// maxDefinitionTargets bounds a multi-target list the same way.
	maxDefinitionTargets = 50
	// maxReferenceTargets bounds a find-references list. The popup lays out
	// only visibleSemanticRows of them, so the bound limits memory, not views.
	maxReferenceTargets = 500
	// visibleSemanticRows is how many rows of a list are laid out, whatever the
	// candidate count, so a large answer never declares one view per item.
	visibleSemanticRows = 10
	// maxHoverBytes bounds the hover text the window keeps and paints.
	maxHoverBytes = 8 * 1024

	semanticDefinitionWidth = float32(480)
	semanticRowHeight       = float32(24)
	semanticPopupPad        = float32(4)
	// semanticHoverDelay is how long the pointer rests on a symbol before the
	// hover request starts. 300 ms matches the default of Zed and VS Code
	// (editor.hover.delay); the delay is most of what the user waits, since a
	// warm language server answers within a few milliseconds and Core keeps
	// repeated answers (#1995). Negative lets tests exercise it without a
	// clock wait.
	semanticHoverDelay = 300 * time.Millisecond
	// semanticAutoCompletionDelay is the longest typing pause before automatic
	// completion asks; a server that answers sooner is asked sooner
	// (typingPace).
	semanticAutoCompletionDelay = 120 * time.Millisecond
)

// semanticKind is one editor semantic operation.
type semanticKind string

func (k semanticKind) method() string {
	switch k {
	case pluginSemanticResolveCompletion:
		return "completionItem/resolve"
	case pluginSemanticCodeActions, pluginSemanticRefactorMenu, pluginSemanticPreCommitCodeActions:
		return pluginMethodCodeActions
	case pluginSemanticResolveCodeAction, pluginSemanticPreCommitResolveAction:
		return pluginMethodResolveCodeAction
	case pluginSemanticExecuteCommand:
		return pluginMethodExecuteCommand
	case pluginSemanticSignatureHelp:
		return pluginMethodSignatureHelp
	case pluginSemanticFoldingRanges:
		return "textDocument/foldingRange"
	case pluginSemanticInlayHints:
		return pluginMethodInlayHints
	case pluginSemanticResolveInlayHint:
		return pluginMethodResolveInlayHint
	case pluginSemanticDefinition:
		return pluginMethodDefinition
	case pluginSemanticImplementation:
		return pluginMethodImplementation
	case pluginSemanticHover:
		return pluginMethodHover
	case pluginSemanticReferences:
		return pluginMethodReferences
	case pluginSemanticFormatting, pluginSemanticPreCommitFormat:
		return pluginMethodFormatting
	case pluginSemanticRangeFormatting:
		return pluginMethodRangeFormatting
	case pluginSemanticRename:
		return pluginMethodRename
	case pluginSemanticDocumentSymbols, pluginSemanticCopyReference, pluginSemanticDefaultFoldSymbols:
		return pluginMethodDocumentSymbols
	case pluginSemanticTokens:
		return pluginMethodSemanticTokens
	case pluginSemanticDocumentLinks:
		return pluginMethodDocumentLinks
	case pluginSemanticDocumentHighlight:
		return pluginMethodDocumentHighlight
	case pluginSemanticWorkspaceSymbols:
		return pluginMethodWorkspaceSymbols
	default:
		return pluginMethodCompletion
	}
}

// semanticPending is one submitted request whose answer has not arrived. The
// generation is checked on every hand-off so a result from a replaced document,
// session or trigger cannot change the window.
type semanticPending struct {
	// started is when the request was made.
	started      time.Time
	kind         semanticKind
	generation   uint64
	project      *project
	server       *pluginServer
	documentID   int
	path         string
	uri          string
	revision     int
	line, column int
	// requireCaret says the request was placed at the caret, so a caret move
	// makes the answer stale. A modifier-click request uses the pointer instead.
	requireCaret bool
	// fromPointer marks a hover started by pointer movement; its anchor is the
	// row under the pointer rather than the caret cell.
	fromPointer bool
	// automatic marks a completion the editor asked for while the user typed.
	automatic bool
	anchor    gfx.Rect
	operation string
	// cancelProvider stops a standalone provider call, which has no LSP operation ID.
	cancelProvider context.CancelFunc
	// join is set on the language-server side of an explicit completion that also asks a
	// plugin completion provider; the answer feeds the join instead of opening the popup.
	join *completionMergeJoin
	// Original accepted candidate while the server resolves additional edits.
	completion *core.PluginSemanticCompletionItem
	// usages marks the references request of a go-to-declaration gesture made on the
	// declaration itself: its answer, without the declaration, opens a single usage or lists
	// several, as IntelliJ IDEA's Go to Declaration or Usages does, instead of filling the
	// References tool window.
	usages bool
	// implementations is set on the definition request a go-to-implementation gesture falls
	// back to. It keeps the implementation answer, which is presented after all when the
	// gesture turns out to be on the declaration itself or the definition request fails.
	implementations *implementationAnswer
	// diffOrigin identifies the Diff editor that originated a definition or implementation
	// request so caret staleness and chooser popups stay anchored to the Diff pane without
	// exposing d.lens to unrelated editor shortcuts.
	diffOrigin    *diffSemanticOrigin
	actionSurface actionSurface
	onPreCommit   func(core.BackendEvent, bool)
}

type diffSemanticOrigin struct {
	tab    *diffTab
	editor *diffEditor
	before bool
}

func diffOriginAnchor(origin *diffSemanticOrigin) *gfx.Rect {
	if origin == nil || origin.editor == nil || origin.editor.view == nil {
		return nil
	}
	if rect, ok := origin.editor.view.CaretRect(); ok {
		return &rect
	}
	return nil
}

// implementationAnswer is an implementation answer as it would have been presented.
type implementationAnswer struct {
	targets  []core.PluginSemanticLocation
	answered int
}

// maxImplementationDecisionLocations is the most locations lsp.implementationOrDeclaration
// accepts. A longer answer is a list to choose from and needs no decision.
const maxImplementationDecisionLocations = 100

type earlySemanticResult struct {
	server *pluginServer
	event  core.BackendEvent
}

const maxEarlySemanticResults = 32

// completionState is the editor's completion popup.
type completionState struct {
	server       *pluginServer
	open         bool
	automatic    bool
	items        []core.PluginSemanticCompletionItem
	selected     int
	offset       int
	documentID   int
	revision     int
	line, column int
	// incomplete says the server's list was cut short: what the user types next is asked again
	// rather than filtered from these items.
	incomplete bool
}

// definitionState is the multi-target definition or implementation popup.
type definitionState struct {
	open             bool
	kind             semanticKind
	targets          []core.PluginSemanticLocation
	selected         int
	offset           int
	documentID       int
	revision         int
	sourceLanguageID string
	anchor           *gfx.Rect
}

// hoverState is the hover popup (pluginsemantics_hover.go).
type hoverState struct {
	open     bool
	contents string
	// anchor is the row (pointer) or caret (keyboard) the popup is placed under; rect is where
	// the popup was declared last.
	anchor gfx.Rect
	rect   gfx.Rect
	// documentID, line, start and end are the hovered symbol, as UTF-16 columns: while the
	// pointer stays on it no new hover is asked for.
	documentID int
	line       int
	start, end int
	// fromPointer marks a hover the pointer opened, which closes once the pointer has left
	// the symbol and the popup.
	fromPointer bool
	page        *hoverPage
	quickFix    *core.PluginDocumentRange
}

// hoverCandidate is the symbol under the resting pointer. It stays after its hover was asked for,
// so moving within the character does not ask again, and is cleared once the pointer leaves the
// text (leaveSemanticHover).
type hoverCandidate struct {
	active       bool
	documentID   int
	line, column int
	anchor       gfx.Rect
	// cancel ends the delay before the request. It is replaced or called when
	// the pointer moves or leaves the text, the document changes or the window closes.
	cancel context.CancelFunc
}

// pluginSemantics is the window's semantic state. It is touched only on the
// window thread; background work only reports back through post.
type pluginSemantics struct {
	project    *project
	documentID int
	generation uint64
	pending    []*semanticPending
	// A result may reach the window before the submission acknowledgement.
	// IDs keep those answers apart from requests for the same document and method.
	early []earlySemanticResult
	// deferred starts the user's request once the document's pending changes
	// have reached Core, so a definition never asks about stale text.
	deferred   func(*App)
	completion completionState
	// startingCompletion is the manual request waiting for language-server discovery to finish.
	startingCompletion *semanticPending
	startingHover      *semanticPending
	startingNavigation *semanticPending
	// merge is the explicit completion whose language-server and provider answers are pending.
	merge         *completionMergeJoin
	definition    definitionState
	hover         hoverState
	codeActions   codeActionsState
	refactorMenu  refactorMenuState
	signatureHelp signatureHelpState
	sigCancel     context.CancelFunc
	sigDelay      time.Duration
	sigGeneration uint64
	sigDeferred   func(*App)
	inlayHover    inlayHintHoverState
	inlayDelay    time.Duration
	rename        renameState
	candidate     hoverCandidate
	hoverDelay    time.Duration
	// hoverHideDelay overrides semanticHoverHideDelay; hideCancel ends the pending close of a
	// pointer hover and hideToken names the newest one, so an older wait that fired is ignored.
	hoverHideDelay time.Duration
	hideCancel     context.CancelFunc
	hideToken      uint64
	// hoverColors turns code tokens into the hover popup's code colors.
	hoverColors markdowncode.Palette
	// autoDelay and autoCancel debounce automatic completion while typing.
	autoDelay  time.Duration
	autoCancel context.CancelFunc
	// autoGeneration guards automatic work even after the debounce has fired.
	autoGeneration       uint64
	symbolHighlights     symbolHighlightState
	symbolHighlightDelay time.Duration
}

// pluginSemanticHit is the open document whose text, or editable preview, is id.
func (a *App) pluginSemanticHit(id gfx.ID) (*project, *document) {
	p := a.project
	if p == nil || id.IsZero() {
		return nil, nil
	}
	for _, d := range p.docs.list {
		if d.hit == id {
			return p, d
		}
	}
	return a.previewDocumentHit(id)
}

// currentSemanticDocument is the document a popup belongs to, and nil when the
// project, tab or session was replaced.
func (a *App) currentSemanticDocument(id int) (*project, *document) {
	p := a.project
	if p == nil || id <= 0 {
		return nil, nil
	}
	return p, p.docs.find(id)
}

// pluginSemanticsKey handles the keys an open semantic popup consumes. It is
// called before the editor, so a completion list can own Up, Down, Enter, Tab
// and Escape without changing how the text editor treats them.
func (a *App) pluginSemanticsKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape {
		if a.semantics.codeActions.checking != nil {
			a.closeSemanticCodeActions()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		for _, pending := range a.semantics.pending {
			if pending.kind == pluginSemanticResolveCompletion || pending.kind == pluginSemanticResolveCodeAction {
				a.cancelSemantic(pending)
				if a.semantics.codeActions.open {
					a.closeSemanticCodeActions()
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	}
	if a.semantics.codeActions.open {
		return a.codeActionsKey(event)
	}
	if a.semantics.completion.open {
		return a.completionKey(event)
	}
	if a.semantics.definition.open {
		return a.definitionKey(event)
	}
	if result := a.signatureHelpKey(event); result.Handled {
		return result
	}
	if a.semantics.inlayHover.open && event.Key == gfx.KeyEscape {
		a.semantics.inlayHover = inlayHintHoverState{}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if a.semantics.hover.open && event.Key == gfx.KeyEscape {
		a.leaveSemanticHover()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (a *App) completionKey(event gfx.KeyEvent) gfx.EventResult {
	state := &a.semantics.completion
	switch event.Key {
	case gfx.KeyEscape:
		a.closeSemanticCompletion()
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyUp:
		if state.selected > 0 {
			state.selected--
			a.scrollCompletionWindow()
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyDown:
		if state.selected+1 < len(state.items) {
			state.selected++
			a.scrollCompletionWindow()
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyPageUp:
		state.selected = max(state.selected-visibleSemanticRows, 0)
		a.scrollCompletionWindow()
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyPageDown:
		state.selected = min(state.selected+visibleSemanticRows, max(len(state.items)-1, 0))
		a.scrollCompletionWindow()
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyEnter, gfx.KeyTab:
		if len(state.items) > 0 {
			a.acceptPluginCompletion(state.selected)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		a.closeSemanticCompletion()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	// Any other key ends the list and belongs to the editor.
	a.closeSemanticCompletion()
	return gfx.EventResult{}
}

func (a *App) definitionKey(event gfx.KeyEvent) gfx.EventResult {
	state := &a.semantics.definition
	switch event.Key {
	case gfx.KeyEscape:
		a.closeSemanticDefinition()
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyUp:
		if state.selected > 0 {
			state.selected--
			a.scrollDefinitionWindow()
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyDown:
		if state.selected+1 < len(state.targets) {
			state.selected++
			a.scrollDefinitionWindow()
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyPageUp:
		state.selected = max(state.selected-visibleSemanticRows, 0)
		a.scrollDefinitionWindow()
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyPageDown:
		state.selected = min(state.selected+visibleSemanticRows, max(len(state.targets)-1, 0))
		a.scrollDefinitionWindow()
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyEnter, gfx.KeyTab:
		if len(state.targets) > 0 {
			a.choosePluginDefinition(state.selected)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		a.closeSemanticDefinition()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// pluginSemanticsTrigger handles the effective semantic bindings before the editor
// consumes named keys. The window shortcut path uses the same catalog and execution.
func (a *App) pluginSemanticsTrigger(event gfx.KeyEvent, p *project, d *document) (gfx.EventResult, bool) {
	if event.Release || d == nil || d.caretView().IsComposing() {
		return gfx.EventResult{}, false
	}
	chord, ok := keymap.FromEvent(event)
	if !ok || a.editorVimOwnsChord(chord.Modifiers, chord.Name()) {
		return gfx.EventResult{}, false
	}
	id := a.settings.Keymap.WorkbenchAction(chord)
	if id == "" {
		return a.editorFunctionKeyShortcut(event, chord, p, d.caretView())
	}
	if shortcuts.IsDebugControl(id) {
		if !slices.Contains(a.debugShortcutActions(p), id) {
			return gfx.EventResult{}, false
		}
		a.runDebugShortcut(id, p)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	a.runEditorSemanticShortcut(id, p, d)
	return gfx.EventResult{Handled: true, Repaint: true}, true
}

// editorFunctionKeyShortcut routes plain and Shift function keys bound to Run
// actions or Find Action while a text editor or diff editor holds focus, because
// Viva delivers those chords to the focused text control before window shortcuts.
func (a *App) editorFunctionKeyShortcut(event gfx.KeyEvent, chord keymap.Chord, p *project, view *editorview.View) (gfx.EventResult, bool) {
	if p == nil || event.Key < gfx.KeyF1 || event.Key > gfx.KeyF12 {
		return gfx.EventResult{}, false
	}
	action, found := a.settings.Keymap.Owner(chord, "")
	if !found || (action.Group != shortcuts.GroupRun && action.ID != shortcuts.FindAction) {
		return gfx.EventResult{}, false
	}
	if action.Group == shortcuts.GroupRun && p.standalone {
		return gfx.EventResult{}, false
	}
	a.runShortcut(action.ID, view, nil)
	return gfx.EventResult{Handled: true, Repaint: true}, true
}

func (a *App) runEditorSemanticShortcut(id string, p *project, d *document) {
	if p == nil || d == nil || d.caretView().IsComposing() {
		return
	}
	line, column := d.caretView().CaretUTF16()
	switch id {
	case shortcuts.NavigateBack, shortcuts.NavigateForward:
		a.stepNavigation(p, id == shortcuts.NavigateForward)
	case shortcuts.Declaration:
		a.startPluginDefinition(p, d, line, column, true)
	case shortcuts.Implementation:
		a.startPluginImplementation(p, d, line, column, true)
	case shortcuts.SuperDeclaration:
		a.triggerGoToSuper(p, d)
	case shortcuts.References:
		a.startPluginReferences(p, d, line, column)
	case shortcuts.Rename:
		a.openPluginRename(p, d)
	case shortcuts.QuickDocumentation:
		rect, _ := d.caretView().CaretRect()
		a.startPluginHover(p, d, line, column, rect, false, true)
	}
}

// pluginSemanticsShortcut handles Control+Space, the explicit completion
// trigger. A platform may deliver it as a shortcut text without the key code,
// so the space text is accepted as well as KeySpace.
func (a *App) pluginSemanticsShortcut(event gfx.KeyEvent) gfx.EventResult {
	p, d := a.pluginSemanticHit(event.Target)
	if result, handled := a.pluginSemanticsTrigger(event, p, d); handled {
		return result
	}
	if result := a.codeActionsShortcut(event); result.Handled {
		return result
	}
	if result := a.signatureHelpShortcut(event); result.Handled {
		return result
	}
	if result := a.pluginEditShortcut(event); result.Handled {
		return result
	}
	if event.Release || (event.Key != gfx.KeySpace && event.Text != " ") {
		return gfx.EventResult{}
	}
	if event.Modifiers != gfx.ModifierControl {
		return gfx.EventResult{}
	}
	if d == nil || d.caretView().IsComposing() {
		return gfx.EventResult{}
	}
	line, column := d.caretView().CaretUTF16()
	a.markdownEditing = nil
	a.startPluginCompletion(p, d, line, column)
	return gfx.EventResult{Handled: true, Repaint: true}
}

// pluginSemanticsPointer handles modifier-click definition, modifier+alt-click implementation, and
// pointer hover over view, the document's own editor or its editable preview. It runs before the
// view's own pointer handling.
func (a *App) pluginSemanticsPointer(event gfx.PointerEvent, p *project, d *document, view *editorview.View) (gfx.EventResult, bool) {
	switch event.Kind {
	case gfx.PointerDown:
		a.leaveSemanticHover()
		if a.semantics.codeActions.open || a.semantics.completion.open || a.semantics.definition.open || a.semantics.hover.open {
			a.closePluginSemantics()
		}
		if d == nil || event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}, false
		}
		modifier := gfx.ModifierControl
		if runtime.GOOS == "darwin" {
			modifier = gfx.ModifierMeta
		}
		if event.Modifiers&modifier == 0 {
			return gfx.EventResult{}, false
		}
		line, column, ok := view.PositionAt(event.X, event.Y)
		if !ok {
			return gfx.EventResult{}, false
		}
		if event.Modifiers&gfx.ModifierAlt != 0 {
			a.startPluginImplementation(p, d, line, column, false)
		} else {
			a.startPluginDefinition(p, d, line, column, false)
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.PointerMove:
		if a.semantics.codeActions.open || a.semantics.completion.open || a.semantics.definition.open {
			return gfx.EventResult{}, false
		}
		if d == nil {
			a.leaveSemanticHover()
			return gfx.EventResult{}, false
		}
		if _, _, _, hit := view.LineIconAt(event.X, event.Y); hit {
			a.leaveSemanticHover()
			return gfx.EventResult{}, false
		}
		line, column, ok := view.PositionAt(event.X, event.Y)
		if !ok {
			a.leaveSemanticHover()
			return gfx.EventResult{}, false
		}
		// The pointer moving along the hovered symbol keeps the popup where it is instead of
		// asking again for every character; leaving it starts the popup's close.
		if a.hoverCovers(d, line, column) {
			a.holdSemanticHover()
			return gfx.EventResult{}, false
		}
		a.releaseSemanticHover()
		a.pointPluginHover(p, d, line, column, hoverRowAnchor(view, event.X, event.Y))
		return gfx.EventResult{}, false
	case gfx.PointerExit:
		a.leaveSemanticHover()
	}
	return gfx.EventResult{}, false
}

// scrollCompletionWindow keeps the selected row inside the virtualised window.
func (a *App) scrollCompletionWindow() {
	a.semantics.completion.offset = choiceOffset(a.semantics.completion.selected, len(a.semantics.completion.items), a.semantics.completion.offset)
}

func (a *App) scrollDefinitionWindow() {
	a.semantics.definition.offset = choiceOffset(a.semantics.definition.selected, len(a.semantics.definition.targets), a.semantics.definition.offset)
}

// choiceOffset is the first visible row for selected among total rows.
func choiceOffset(selected, total, current int) int {
	if total <= visibleSemanticRows {
		return 0
	}
	first := min(max(current, 0), total-visibleSemanticRows)
	if selected < first {
		first = selected
	} else if selected >= first+visibleSemanticRows {
		first = selected - visibleSemanticRows + 1
	}
	return min(max(first, 0), max(total-visibleSemanticRows, 0))
}

// startPluginDefinition asks for the definition at a position. A request that
// would race the document's pending changes waits for them first.
func (a *App) startPluginDefinition(p *project, d *document, line, column int, requireCaret bool) {
	a.startPluginLocationsWithOrigin(pluginSemanticDefinition, p, d, line, column, requireCaret, false, nil)
}

func (a *App) startPluginDefinitionFromDiff(p *project, d *document, line, column int, requireCaret bool, origin *diffSemanticOrigin) {
	a.startPluginLocationsWithOrigin(pluginSemanticDefinition, p, d, line, column, requireCaret, false, origin)
}

// startPluginImplementation asks the language server for implementations at a position, or falls
// back to the gutter's downward navigation actions when the server offers none.
func (a *App) startPluginImplementation(p *project, d *document, line, column int, requireCaret bool) {
	a.startPluginImplementationWithOrigin(p, d, line, column, requireCaret, nil)
}

func (a *App) startPluginImplementationFromDiff(p *project, d *document, line, column int, requireCaret bool, origin *diffSemanticOrigin) {
	a.startPluginImplementationWithOrigin(p, d, line, column, requireCaret, origin)
}

func (a *App) startPluginImplementationWithOrigin(p *project, d *document, line, column int, requireCaret bool, origin *diffSemanticOrigin) {
	a.cancelContentOpen()
	if a.plugins == nil || p == nil || d == nil || a.project != p {
		return
	}
	if origin == nil && d.caretView().IsComposing() {
		return
	}
	if origin != nil && (origin.editor == nil || origin.editor.view == nil || origin.editor.view.IsComposing()) {
		return
	}
	a.closeSemanticHover()
	a.closeSemanticCompletion()
	a.closeSemanticDefinition()
	a.cancelSemanticKind(pluginSemanticDefinition)
	server, ok := a.semanticServer(d)
	if !ok {
		a.triggerNavigationLaneActionAt(p, d, line, "navigate-down", diffOriginAnchor(origin))
		return
	}
	if !a.semanticDocumentReady(d) {
		a.deferSemantic(p, d, func(a *App) { a.startPluginImplementationWithOrigin(p, d, line, column, requireCaret, origin) })
		a.startDocumentSync(p, d)
		return
	}
	if !server.isReady() {
		a.deferSemantic(p, d, func(a *App) { a.startPluginImplementationWithOrigin(p, d, line, column, requireCaret, origin) })
		return
	}
	if !server.features[featureImplementation] {
		a.triggerNavigationLaneActionAt(p, d, line, "navigate-down", diffOriginAnchor(origin))
		return
	}
	a.submitSemanticLocationsWithOrigin(pluginSemanticImplementation, p, d, server, line, column, requireCaret, false, origin)
}

// triggerGoToSuper jumps to the super declaration or interface of the caret line using the
// gutter's upward navigation actions.
func (a *App) triggerGoToSuper(p *project, d *document) {
	if p == nil || d == nil || a.project != p || d.caretView().IsComposing() {
		return
	}
	a.closeSemanticHover()
	a.closeSemanticCompletion()
	a.closeSemanticDefinition()
	line, _ := d.caretView().CaretUTF16()
	a.triggerNavigationLaneAction(p, d, line, "navigate-up")
}

func (a *App) triggerNavigationLaneAction(p *project, d *document, line int, lane string) {
	var anchor *gfx.Rect
	if rect, ok := d.caretView().CaretRect(); ok {
		anchor = &rect
	}
	a.triggerNavigationLaneActionAt(p, d, line, lane, anchor)
}

func (a *App) triggerNavigationLaneActionAt(p *project, d *document, line int, lane string, anchor *gfx.Rect) {
	choices := editorActionChoices(d.actions, line, lane)
	switch len(choices) {
	case 0:
		if lane == "navigate-up" {
			a.notifyInfo(i18n.Shared(a.language(), "desktop.semantics.noSuperDeclaration"))
		} else {
			a.notifyInfo(i18n.Shared(a.language(), "desktop.semantics.noImplementations"))
		}
	case 1:
		a.runEditorActionAt(p, d, choices[0].action, choices[0].alternative, anchor)
	default:
		a.clearEditorActionHover(d)
		d.actionPanel.menuLine, d.actionPanel.menuLane, d.actionPanel.menuOpen = line, lane, true
		if anchor != nil {
			d.actionPanel.menuAt = *anchor
		} else {
			d.actionPanel.menuAt = d.lastArea
		}
	}
}

// startPluginReferences asks for every reference to the symbol at the caret.
func (a *App) startPluginReferences(p *project, d *document, line, column int) {
	a.startPluginLocations(pluginSemanticReferences, p, d, line, column, true, false)
}

// startPluginLocations asks for a location list (definition, implementation or references); usages
// marks the references of a declaration a go-to-declaration gesture was made on.
func (a *App) startPluginLocations(kind semanticKind, p *project, d *document, line, column int, requireCaret, usages bool) {
	a.startPluginLocationsWithOrigin(kind, p, d, line, column, requireCaret, usages, nil)
}

func (a *App) startPluginLocationsWithOrigin(kind semanticKind, p *project, d *document, line, column int, requireCaret, usages bool, origin *diffSemanticOrigin) {
	a.cancelContentOpen()
	if p == nil || d == nil || a.project != p {
		return
	}
	if origin == nil && d.caretView().IsComposing() {
		return
	}
	if origin != nil && (origin.editor == nil || origin.editor.view == nil || origin.editor.view.IsComposing()) {
		return
	}
	a.closeSemanticHover()
	a.cancelSemanticKind(pluginSemanticHover)
	a.closeSemanticCompletion()
	a.closeSemanticDefinition()
	server, ok := a.semanticServer(d)
	if !ok {
		a.cancelSemanticKind(kind)
		a.semantics.startingNavigation = nil
		if a.languageServerStarting(d.languageID) {
			waiting := a.newSemanticPending(kind, p, d, nil, line, column, requireCaret, false)
			waiting.usages = usages
			waiting.diffOrigin = origin
			a.semantics.startingNavigation = waiting
			return
		}
		if kind == pluginSemanticDefinition && a.startProviderDefinition(p, d, line, column) {
			return
		}
		a.startBuiltinNavigation(kind, p, d, line, column, requireCaret, usages, origin)
		return
	}
	a.semantics.startingNavigation = nil
	if !a.semanticDocumentReady(d) {
		a.deferSemantic(p, d, func(a *App) { a.startPluginLocationsWithOrigin(kind, p, d, line, column, requireCaret, usages, origin) })
		a.startDocumentSync(p, d)
		return
	}
	if !server.isReady() {
		a.deferSemantic(p, d, func(a *App) { a.startPluginLocationsWithOrigin(kind, p, d, line, column, requireCaret, usages, origin) })
		return
	}
	a.submitSemanticLocationsWithOrigin(kind, p, d, server, line, column, requireCaret, usages, origin)
}

func (a *App) submitSemanticLocations(kind semanticKind, p *project, d *document, server *pluginServer, line, column int, requireCaret, usages bool) {
	a.submitSemanticLocationsWithOrigin(kind, p, d, server, line, column, requireCaret, usages, nil)
}

func (a *App) submitSemanticLocationsWithOrigin(kind semanticKind, p *project, d *document, server *pluginServer, line, column int, requireCaret, usages bool, origin *diffSemanticOrigin) {
	position := core.PluginDocumentPosition{Line: line, UTF16Column: column}
	a.cancelSemanticKind(kind)
	if kind == pluginSemanticImplementation {
		a.cancelDeclarationFallback()
	}
	pending := a.newSemanticPending(kind, p, d, server, line, column, requireCaret, false)
	pending.usages = usages
	pending.diffOrigin = origin
	a.semantics.pending = append(a.semantics.pending, pending)
	request := core.PluginSemanticRequest{
		Operation: string(kind),
		URI:       d.sync.uri,
		Position:  &position,
	}
	if usages {
		includeDeclaration := false
		request.IncludeDeclaration = &includeDeclaration
	}
	a.submitSemantic(pending, request)
}

// startPluginHover asks for hover contents at a caret position.
func (a *App) startPluginHover(p *project, d *document, line, column int, anchor gfx.Rect, fromPointer, requireCaret bool) {
	if p == nil || d == nil || a.project != p {
		return
	}
	if fromPointer && a.plugins == nil {
		return
	}
	if d.caretView().IsComposing() {
		return
	}
	if fromPointer && (a.semantics.codeActions.open || a.semantics.completion.open || a.semantics.definition.open) {
		return
	}
	a.closeSemanticCompletion()
	a.closeSemanticDefinition()
	if diag, ok := a.diagnosticAt(d, line, column); ok && !d.view.ReadOnly() {
		span := core.PluginDocumentRange{
			Start: core.PluginDocumentPosition{Line: diag.Range.Start.Line, UTF16Column: diag.Range.Start.UTF16Column},
			End:   core.PluginDocumentPosition{Line: diag.Range.End.Line, UTF16Column: diag.Range.End.UTF16Column},
		}
		a.cancelSemanticKind(pluginSemanticHover)
		a.semantics.project, a.semantics.documentID = p, d.id
		a.showSemanticHover(p, d, diag.Message, false, line, column, &span, anchor, fromPointer)
		a.semantics.hover.quickFix = &span
		return
	}
	a.cancelSemanticKind(pluginSemanticHover)
	server, ok := a.semanticServer(d)
	if !ok && !a.languageServerStarting(d.languageID) {
		if a.startProviderHover(p, d, line, column, anchor, fromPointer, requireCaret) {
			return
		}
		if !fromPointer {
			a.startBuiltinHover(p, d, line, column, anchor, requireCaret)
		}
		return
	}
	if !ok || !server.isReady() || !a.semanticDocumentReady(d) {
		waiting := a.newSemanticPending(pluginSemanticHover, p, d, server, line, column, requireCaret, fromPointer)
		waiting.anchor = anchor
		a.semantics.startingHover = waiting
		if ok && !a.semanticDocumentReady(d) {
			a.startDocumentSync(p, d)
		}
		return
	}
	position := core.PluginDocumentPosition{Line: line, UTF16Column: column}
	pending := a.newSemanticPending(pluginSemanticHover, p, d, server, line, column, requireCaret, fromPointer)
	pending.anchor = anchor
	a.semantics.pending = append(a.semantics.pending, pending)
	request := core.PluginSemanticRequest{
		Operation: pluginSemanticHover,
		URI:       d.sync.uri,
		Position:  &position,
	}
	a.submitSemantic(pending, request)
}

// startProviderHover shows a plugin hover provider's text when no language server serves the document.
// A language server that is ready keeps its own hover, since a plugin's text would show twice.
func (a *App) startProviderHover(p *project, d *document, line, column int, anchor gfx.Rect, fromPointer, requireCaret bool) bool {
	if a.plugins == nil || d == nil || d.virtual || d.path == "" {
		return false
	}
	if !a.plugins.HasHoverProvider(p.root, d.path, d.languageID) {
		return false
	}
	revision, id, path, language, root, plugins := d.view.Revision(), documentPublicID(d), d.path, d.languageID, p.root, a.plugins
	if !fromPointer {
		a.performed("editor.semantics.hover", surfaceShortcut)
	}
	pending := a.newSemanticPending(pluginSemanticHover, p, d, nil, line, column, requireCaret, fromPointer)
	a.semantics.pending = append(a.semantics.pending, pending)
	pending.cancelProvider = a.background(p, 15*time.Second, func(ctx context.Context) func(*App) {
		parts, err := plugins.PluginHover(ctx, root, path, language, id, revision, line, column)
		return func(a *App) {
			if !a.removePending(pending) || p.docs.find(d.id) != d || d.view.Revision() != revision || !a.semanticPositionCurrent(pending, d) {
				return
			}
			if err != nil {
				// log-exempt: 用户取消：新请求、关闭弹窗、光标移动、切换标签或关闭项目取消了过期的插件悬停。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("plugin_provider", err)
				}
				return
			}
			if len(parts) == 0 {
				a.closeSemanticHover()
				return
			}
			contents, markdown := parts[0].Value, parts[0].Kind == "markdown"
			if len(parts) > 1 {
				blocks := make([]string, 0, len(parts))
				for _, part := range parts {
					if part.Value != "" {
						blocks = append(blocks, hoverMarkdown(part.Value, part.Kind == "markdown"))
					}
				}
				contents, markdown = strings.Join(blocks, "\n\n"), true
			}
			if contents == "" {
				a.closeSemanticHover()
				return
			}
			a.showSemanticHover(p, d, contents, markdown, line, column, nil, anchor, fromPointer)
		}
	})
	return true
}

// startPluginCompletion asks for an explicit completion list.
func (a *App) startPluginCompletion(p *project, d *document, line, column int) {
	a.stopAutoCompletion()
	a.semantics.deferred = nil
	a.requestPluginCompletion(p, d, line, column, completionTriggerContext(), false)
}

// requestPluginCompletion asks for a completion list with the given LSP trigger
// context. An automatic request (typing) is dropped instead of deferred when
// the caret has moved on, so a slow synchronization never opens a stale list.
func (a *App) requestPluginCompletion(p *project, d *document, line, column int, triggerContext json.RawMessage, automatic bool) {
	if p == nil || d == nil || a.project != p {
		return
	}
	if automatic && a.plugins == nil {
		return
	}
	if d.caretView().IsComposing() {
		return
	}
	if automatic {
		if a.settings.DisableAutoCompletion {
			return
		}
		if caretLine, caretColumn := d.caretView().CaretUTF16(); caretLine != line || caretColumn != column {
			return
		}
	}
	a.closeSemanticHover()
	a.cancelSemanticKind(pluginSemanticHover)
	a.closeSemanticDefinition()
	a.closeSemanticCompletion()
	server, ok := a.semanticServer(d)
	if !ok && !automatic {
		if a.languageServerStarting(d.languageID) {
			a.semantics.startingCompletion = a.newSemanticPending(pluginSemanticCompletion, p, d, nil, line, column, true, false)
			return
		}
		// A standalone provider reads the editor document directly.
		if a.startProviderCompletion(p, d, line, column, false, nil) {
			return
		}
		a.startBuiltinCompletion(p, d, line, column)
		return
	}
	generation := a.semantics.autoGeneration
	revision := d.view.Revision()
	retry := func(a *App) {
		if (!automatic || a.semantics.autoGeneration == generation) && completionPositionCurrent(d, revision, line, column) {
			a.requestPluginCompletion(p, d, line, column, triggerContext, automatic)
		}
	}
	if !a.semanticDocumentReady(d) {
		a.deferSemantic(p, d, retry)
		a.startDocumentSync(p, d)
		return
	}
	if !ok {
		return
	}
	if !server.isReady() {
		a.deferSemantic(p, d, retry)
		return
	}
	position := core.PluginDocumentPosition{Line: line, UTF16Column: column}
	a.cancelSemanticKind(pluginSemanticCompletion)
	a.cancelSemanticKind(pluginSemanticResolveCompletion)
	pending := a.newSemanticPending(pluginSemanticCompletion, p, d, server, line, column, true, false)
	pending.automatic = automatic
	if join := a.newCompletionMergeJoin(p, d, line, column, automatic); join != nil {
		pending.join = join
		a.startProviderCompletion(p, d, line, column, false, join)
	}
	a.semantics.pending = append(a.semantics.pending, pending)
	request := core.PluginSemanticRequest{
		Operation:         pluginSemanticCompletion,
		URI:               d.sync.uri,
		Position:          &position,
		CompletionContext: triggerContext,
	}
	a.submitSemantic(pending, request)
}

// autoCompletionContext decides whether one edit is typing that should open
// completion. A character the server declared as a trigger asks as a trigger
// character; otherwise a single inserted identifier character asks for the
// invoked list. A server that declared no trigger characters is therefore asked
// only while an identifier is typed.
func autoCompletionContext(edit editorview.Edit, triggers []string) (json.RawMessage, bool) {
	if edit.StartLine != edit.EndLine || edit.StartColumn != edit.EndColumn {
		return nil, false
	}
	runes := []rune(edit.Text)
	if len(runes) != 1 {
		return nil, false
	}
	r := runes[0]
	for _, trigger := range triggers {
		if trigger == edit.Text {
			quoted, err := json.Marshal(trigger)
			if err != nil {
				return nil, false
			}
			return json.RawMessage(`{"triggerKind":2,"triggerCharacter":` + string(quoted) + `}`), true
		}
	}
	if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
		return completionTriggerContext(), true
	}
	return nil, false
}

// applyServerFeatures records the completion trigger characters one session
// declared. Core re-sends the event when dynamic registrations change them, and
// leaves completionOptions out when completion is no longer offered.
func (a *App) applyServerFeatures(server *pluginServer, event core.BackendEvent) {
	if server == nil || server.session == nil || !a.isCurrentPluginServer(server.session.PluginID, server) {
		return
	}
	server.features = make(map[string]bool, len(event.Capabilities))
	for _, feature := range event.Capabilities {
		server.features[feature] = true
	}
	server.completionTriggers = nil
	if event.CompletionOptions != nil {
		server.completionTriggers = event.CompletionOptions.TriggerCharacters
	}
	server.signatureHelpTriggers = nil
	server.signatureHelpRetriggers = nil
	if options := event.SignatureHelpOptions; options != nil {
		server.signatureHelpTriggers = options.TriggerCharacters
		server.signatureHelpRetriggers = options.RetriggerCharacters
	}
	// The features arrive after the documents opened: ask for the colors now.
	a.semanticTokensResume()
	a.resumeSymbolHighlights()
	if a.semantics.refactorMenu.server == server && !serverOffersRefactor(server) {
		a.clearRefactorMenu()
	}
	if server.features[featureWorkspaceSymbols] {
		a.resumeEverywhereSymbols(server.project)
	}
}

// scheduleAutoCompletion starts the debounce for one typed character. Each new
// edit cancels the previous wait, and the request is placed only if the caret
// is still where typing left it.
func (a *App) scheduleAutoCompletion(p *project, d *document, edit editorview.Edit) {
	if s := a.markdownEditing; s != nil && s.doc == d && s.slash && len(s.items) > 0 {
		return
	}
	if a.settings.DisableAutoCompletion {
		return
	}
	a.stopAutoCompletion()
	if a.plugins == nil || a.project != p || d.caretView().IsComposing() {
		return
	}
	// An incomplete list is asked again on every word character typed while it is open.
	if completion := a.semantics.completion; completion.open && completion.incomplete && completion.documentID == d.id && isWordInsert(edit) {
		line, column := d.caretView().CaretUTF16()
		a.requestPluginCompletion(p, d, line, column, completionTriggerContext(), true)
		return
	}
	server, ok := a.semanticServer(d)
	providerOnly := !ok
	var triggers []string
	if providerOnly {
		// Without a language server, a plugin's completion provider asks on the characters it declared.
		triggers = a.plugins.CompletionTriggers(p.root, d.path, d.languageID)
		if len(triggers) == 0 {
			return
		}
	} else {
		triggers = server.completionTriggers
	}
	trigger, ok := autoCompletionContext(edit, triggers)
	if !ok {
		return
	}
	line, column := d.caretView().CaretUTF16()
	delay := a.semantics.autoDelay
	if delay == 0 {
		delay = semanticAutoCompletionDelay
		if pace := server.typingPace(pluginSemanticCompletion); !providerOnly && pace != nil {
			delay = pace.Wait(delay)
		}
	}
	ctx, cancel := context.WithCancel(p.ctx)
	a.semantics.autoCancel = cancel
	generation := a.semantics.autoGeneration
	a.background(p, 0, func(context.Context) func(*App) {
		defer cancel()
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				// log-exempt: 用户取消：继续输入、切换文档或关闭项目会取消防抖等待。
				return nil
			}
		}
		return func(a *App) {
			if a.semantics.autoGeneration != generation {
				return
			}
			if providerOnly {
				a.startProviderCompletion(p, d, line, column, true, nil)
				return
			}
			a.requestPluginCompletion(p, d, line, column, trigger, true)
		}
	})
}

func (a *App) setDisableAutoCompletion(disabled bool) {
	if a.settings.DisableAutoCompletion == disabled {
		return
	}
	a.settings.DisableAutoCompletion = disabled
	a.applyDisableAutoCompletion(disabled)
	a.saveSettings()
}

func (a *App) applyDisableAutoCompletion(disabled bool) {
	if !disabled {
		return
	}
	a.stopAutoCompletion()
	if a.semantics.completion.automatic {
		a.closeSemanticCompletion()
	}
	for _, pending := range slices.Clone(a.semantics.pending) {
		if pending.kind == pluginSemanticCompletion && pending.automatic {
			a.cancelSemantic(pending)
		}
	}
}

// completionTriggerContext asks the server for an explicit invocation. Core
// validates the context; the host does not decide which server feature answers.
func completionTriggerContext() json.RawMessage {
	return json.RawMessage(`{"triggerKind":1}`)
}

func (a *App) newSemanticPending(kind semanticKind, p *project, d *document, server *pluginServer, line, column int, requireCaret, fromPointer bool) *semanticPending {
	a.semantics.generation++
	a.semantics.project = p
	a.semantics.documentID = d.id
	return &semanticPending{
		started:      time.Now(),
		kind:         kind,
		generation:   a.semantics.generation,
		project:      p,
		server:       server,
		documentID:   d.id,
		path:         d.path,
		uri:          d.sync.uri,
		revision:     d.view.Revision(),
		line:         line,
		column:       column,
		requireCaret: requireCaret,
		fromPointer:  fromPointer,
	}
}

// submitSemantic sends one request to the language server. A request the user asked for is an
// action of its own; a hover under the moving pointer and a completion while typing are the
// editor's, and stay part of whatever action is current.
func (a *App) submitSemantic(pending *semanticPending, request core.PluginSemanticRequest) {
	// The definition request a go-to-implementation gesture falls back to belongs to that
	// gesture's action.
	if !pending.fromPointer && !pending.automatic && pending.implementations == nil {
		a.performed("editor.semantics."+string(pending.kind), surfaceShortcut)
	}
	a.background(pending.project, semanticStartTimeout, func(ctx context.Context) func(*App) {
		operation, err := a.plugins.RequestLanguageSession(ctx, pending.server.session, request)
		ctxErr := ctx.Err()
		return func(a *App) { a.semanticRequestStarted(pending, operation, err, ctxErr) }
	})
}

// semanticRequestStarted binds Core's operation ID to the submitted request.
// If an answer arrived first, only this ID's result can settle the request.
func (a *App) semanticRequestStarted(pending *semanticPending, operation string, err, ctxErr error) {
	result, received := a.takeEarlySemanticResult(pending.server, operation)
	if !a.hasPending(pending) {
		if operation != "" {
			a.cancelSemanticOperation(pending, operation)
		}
		return
	}
	pending.operation = operation
	if err != nil {
		a.removePending(pending)
		if pending.kind == pluginSemanticWorkspaceSymbols {
			pending.project.everywhereSymbols.pending = removePendingEntry(pending.project.everywhereSymbols.pending, pending)
		}
		a.settleMergeSide(pending.join, true, nil, false)
		switch pending.kind {
		case pluginSemanticCopyReference:
			a.applyReferenceSymbols(pending, core.BackendEvent{}, true)
		case pluginSemanticDefaultFoldSymbols:
			a.applyDefaultFoldSymbols(pending, core.BackendEvent{}, true)
		case pluginSemanticRefactorMenu:
			a.applyRefactorMenuCodeActions(pending, core.BackendEvent{}, true)
		case pluginSemanticPreCommitFormat, pluginSemanticPreCommitCodeActions, pluginSemanticPreCommitResolveAction:
			if pending.onPreCommit != nil {
				pending.onPreCommit(core.BackendEvent{}, true)
			}
		}
		if errors.Is(err, context.Canceled) || errors.Is(ctxErr, context.Canceled) {
			return
		}
		if pending.implementations != nil {
			a.backgroundFailed("plugin_semantics", err)
			a.presentImplementationAnswer(pending)
			return
		}
		// A request the server never received fails like one it refused: formatting and rename
		// tell the user, the others go without.
		if pending.kind.toldToUser() {
			a.operationFailed("plugin_semantics", err)
			if !a.applyEditorEvent(pending, core.BackendEvent{}, true) {
				a.semanticOperationFailed(pending.kind)
			}
		} else {
			a.backgroundFailed("plugin_semantics", err)
			if pending.kind == pluginSemanticResolveCompletion || pending.kind == pluginSemanticInlayHints || pending.kind == pluginSemanticResolveInlayHint || pending.kind == pluginSemanticDocumentHighlight {
				a.applyEditorEvent(pending, core.BackendEvent{}, true)
			}
		}
		return
	}
	if received {
		a.applyPluginSemanticEvent(pending.server, result)
	}
}

// applyPluginSemanticEvent takes one completed request from a language server.
func (a *App) applyPluginSemanticEvent(server *pluginServer, event core.BackendEvent) {
	if a.project == nil || server == nil || server.session == nil {
		return
	}
	pending := a.matchPending(server, event)
	if pending == nil {
		a.queueEarlySemanticResult(server, event)
		return
	}
	a.removePending(pending)
	pending.recordPace(len(event.Error) == 0 || string(event.Error) == "null")
	if pending.project != a.project || !a.isCurrentPluginServer(server.session.PluginID, server) {
		a.settleMergeSide(pending.join, true, nil, false)
		return
	}
	if len(event.Error) != 0 && string(event.Error) != "null" {
		a.logSemanticError(pending.kind, event.Error)
		a.settleMergeSide(pending.join, true, nil, false)
		if pending.implementations != nil {
			a.presentImplementationAnswer(pending)
			return
		}
		if !a.applyEditorEvent(pending, event, true) {
			a.semanticOperationFailed(pending.kind)
		}
		return
	}
	if a.applyEditorEvent(pending, event, false) {
		return
	}
	switch pending.kind {
	case pluginSemanticDefinition, pluginSemanticImplementation, pluginSemanticReferences:
		a.applySemanticDefinition(pending, event)
	case pluginSemanticHover:
		a.applySemanticHover(pending, event)
	case pluginSemanticCompletion:
		a.applySemanticCompletion(pending, event)
	case pluginSemanticFormatting, pluginSemanticRangeFormatting:
		a.applySemanticFormatting(pending, event)
	case pluginSemanticRename:
		a.applySemanticRename(pending, event)
	}
}

func (a *App) matchPending(server *pluginServer, event core.BackendEvent) *semanticPending {
	for _, pending := range a.semantics.pending {
		if pending.server == server && pending.operation != "" && pending.operation == event.OperationID {
			return pending
		}
	}
	return nil
}

func (a *App) queueEarlySemanticResult(server *pluginServer, event core.BackendEvent) {
	if event.OperationID == "" {
		return
	}
	for _, pending := range a.semantics.pending {
		if pending.server != server || pending.operation != "" || pending.kind.method() != event.Method ||
			(event.URI != "" && event.URI != pending.uri) {
			continue
		}
		early := &a.semantics.early
		if len(*early) == maxEarlySemanticResults {
			*early = slices.Delete(*early, 0, 1)
		}
		*early = append(*early, earlySemanticResult{server: server, event: event})
		return
	}
}

func (a *App) takeEarlySemanticResult(server *pluginServer, operation string) (core.BackendEvent, bool) {
	early := &a.semantics.early
	for i, result := range *early {
		if result.server == server && result.event.OperationID == operation {
			*early = slices.Delete(*early, i, i+1)
			return result.event, true
		}
	}
	return core.BackendEvent{}, false
}

func (a *App) applySemanticDefinition(pending *semanticPending, event core.BackendEvent) {
	p, d := a.currentSemanticDocument(pending.documentID)
	if p != pending.project || d == nil || d.view.Revision() != pending.revision || !a.semanticPositionCurrent(pending, d) {
		return
	}
	locations, err := core.PluginSemanticLocations(event)
	if err != nil {
		a.backgroundFailed("plugin_semantics", err)
		return
	}
	if pending.usages {
		a.presentUsagesAt(p, d, a.usableDefinitionTargets(locations, maxReferenceTargets), len(locations), pending.revision, diffOriginAnchor(pending.diffOrigin))
		return
	}
	if pending.kind == pluginSemanticReferences {
		targets := a.usableDefinitionTargets(locations, maxReferenceTargets)
		if len(targets) == 0 {
			a.presentDefinitionTargetsAt(p, d, pending.kind, targets, len(locations), pending.revision, diffOriginAnchor(pending.diffOrigin))
			return
		}
		// Find Usages fills the References tool window, which keeps the answer while the
		// user works through it, instead of a popup that closes on the first click. The
		// window's tab names what was searched for, and Rerun asks at the same place again.
		query := referenceQuery{documentID: d.id, line: pending.line, column: pending.column, sourceLanguageID: d.languageID}
		a.showReferences(p, targets, query, identifierAt(d.view.TextSnapshot(), d.view, pending.line, pending.column))
		return
	}
	if pending.implementations != nil {
		targets := a.usableDefinitionTargets(locations, maxDefinitionTargets)
		if len(targets) != 0 && !a.gestureOnDeclaration(d, pending.line, pending.column, targets) {
			a.presentDefinitionTargetsAt(p, d, pluginSemanticDefinition, targets, len(locations), pending.revision, diffOriginAnchor(pending.diffOrigin))
			return
		}
		a.presentImplementationAnswer(pending)
		return
	}
	if pending.kind == pluginSemanticImplementation {
		answer := &implementationAnswer{targets: a.usableDefinitionTargets(locations, maxDefinitionTargets), answered: len(locations)}
		if !a.definitionRequested() && a.implementationFallsBackToDeclaration(d, pending.line, pending.column, locations) {
			a.submitDeclarationFallback(p, d, pending, answer)
			return
		}
		a.presentDefinitionTargetsAt(p, d, pluginSemanticImplementation, answer.targets, answer.answered, pending.revision, diffOriginAnchor(pending.diffOrigin))
		return
	}
	if a.plugins != nil && a.plugins.HasDefinitionProvider(p.root, d.path, d.languageID) {
		a.mergeProviderDefinitions(p, d, pending, locations)
		return
	}
	targets := a.usableDefinitionTargets(locations, maxDefinitionTargets)
	a.presentDefinitionOrUsagesAt(p, d, pending.line, pending.column, pending.requireCaret, targets, len(locations), pending.revision, pending.diffOrigin)
}

// implementationFallsBackToDeclaration asks Core whether a go-to-implementation gesture whose
// answer is locations should open the symbol's declaration instead: the symbol has no
// implementations, or the only one is the declaration whose header the gesture was made in. A
// failed decision is logged and the implementation answer is presented as before.
func (a *App) implementationFallsBackToDeclaration(d *document, line, column int, locations []core.PluginSemanticLocation) bool {
	kernel, ok := a.kernel.(editorKernel)
	if !ok || len(locations) > maxImplementationDecisionLocations {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	position := core.PluginDocumentPosition{Line: line, UTF16Column: column}
	declaration, err := kernel.ImplementationOrDeclaration(ctx, d.sync.uri, position, locations)
	if err != nil {
		a.backgroundFailed("editor_implementation_or_declaration", err)
		return false
	}
	return declaration
}

// submitDeclarationFallback asks for the definition at the place of an implementation request
// whose answer would leave the caret where it was, keeping that answer for the case where the
// gesture is on the declaration itself.
func (a *App) submitDeclarationFallback(p *project, d *document, implementation *semanticPending, answer *implementationAnswer) {
	a.cancelSemanticKind(pluginSemanticDefinition)
	position := core.PluginDocumentPosition{Line: implementation.line, UTF16Column: implementation.column}
	pending := a.newSemanticPending(pluginSemanticDefinition, p, d, implementation.server, implementation.line, implementation.column, implementation.requireCaret, false)
	pending.implementations = answer
	pending.diffOrigin = implementation.diffOrigin
	a.semantics.pending = append(a.semantics.pending, pending)
	a.submitSemantic(pending, core.PluginSemanticRequest{
		Operation: string(pluginSemanticDefinition),
		URI:       d.sync.uri,
		Position:  &position,
	})
}

// presentImplementationAnswer shows the implementation answer a declaration fallback kept:
// the definition request found no other place to open, or failed.
func (a *App) presentImplementationAnswer(pending *semanticPending) {
	p, d := a.currentSemanticDocument(pending.documentID)
	if p != pending.project || d == nil || d.view.Revision() != pending.revision || !a.semanticPositionCurrent(pending, d) {
		return
	}
	answer := pending.implementations
	a.presentDefinitionTargetsAt(p, d, pluginSemanticImplementation, answer.targets, answer.answered, pending.revision, diffOriginAnchor(pending.diffOrigin))
}

// definitionRequested reports whether a go-to-declaration gesture of the user's own is still
// waiting for its answer. A declaration fallback would replace it, so the implementation answer
// is presented as it came instead.
func (a *App) definitionRequested() bool {
	for _, pending := range a.semantics.pending {
		if pending.kind == pluginSemanticDefinition && pending.implementations == nil {
			return true
		}
	}
	return false
}

// cancelDeclarationFallback drops the definition request of an earlier go-to-implementation
// gesture, so a new gesture is not answered twice.
func (a *App) cancelDeclarationFallback() {
	for _, pending := range append([]*semanticPending(nil), a.semantics.pending...) {
		if pending.implementations != nil {
			a.cancelSemantic(pending)
		}
	}
}

// presentDefinitionOrUsages finishes a go-to-declaration gesture (Command+B, modifier-click,
// F12, the editor menu) the way IntelliJ IDEA's Go to Declaration or Usages does. From a use it
// opens the declaration; when Core finds the answer is the declaration the gesture was made on,
// it asks for that declaration's usages instead of jumping to where the caret already is.
func (a *App) presentDefinitionOrUsages(p *project, d *document, line, column int, requireCaret bool, targets []core.PluginSemanticLocation, answered, revision int) {
	a.presentDefinitionOrUsagesAt(p, d, line, column, requireCaret, targets, answered, revision, nil)
}

func (a *App) presentDefinitionOrUsagesAt(p *project, d *document, line, column int, requireCaret bool, targets []core.PluginSemanticLocation, answered, revision int, origin *diffSemanticOrigin) {
	if a.gestureOnDeclaration(d, line, column, targets) {
		a.startPluginLocationsWithOrigin(pluginSemanticReferences, p, d, line, column, requireCaret, true, origin)
		return
	}
	a.presentDefinitionTargetsAt(p, d, pluginSemanticDefinition, targets, answered, revision, diffOriginAnchor(origin))
}

// gestureOnDeclaration asks Core whether every definition target is the place the gesture was
// made at. A failed decision is logged and the definition answer is presented as before.
func (a *App) gestureOnDeclaration(d *document, line, column int, targets []core.PluginSemanticLocation) bool {
	kernel, ok := a.kernel.(editorKernel)
	if !ok || len(targets) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	position := core.PluginDocumentPosition{Line: line, UTF16Column: column}
	usages, err := kernel.DeclarationOrUsages(ctx, d.sync.uri, position, targets)
	if err != nil {
		a.backgroundFailed("editor_declaration_or_usages", err)
		return false
	}
	return usages
}

// presentUsages shows the usages of a declaration a go-to-declaration gesture was made on: a
// single usage opens, several wait in the list, and none says so.
func (a *App) presentUsages(p *project, d *document, targets []core.PluginSemanticLocation, answered, revision int) {
	a.presentUsagesAt(p, d, targets, answered, revision, nil)
}

func (a *App) presentUsagesAt(p *project, d *document, targets []core.PluginSemanticLocation, answered, revision int, anchor *gfx.Rect) {
	if len(targets) == 0 && answered == 0 {
		a.notifyInfo(i18n.Shared(a.language(), "desktop.semantics.noReferences"))
		return
	}
	a.presentDefinitionTargetsAt(p, d, pluginSemanticDefinition, targets, answered, revision, anchor)
}

// mergeProviderDefinitions asks the definition provider for its locations and lets Core merge them with
// the language server's, the server's first. The merged list is presented as one answer.
func (a *App) mergeProviderDefinitions(p *project, d *document, pending *semanticPending, server []core.PluginSemanticLocation) {
	revision, id, path, language, root, plugins := pending.revision, documentPublicID(d), d.path, d.languageID, p.root, a.plugins
	line, column, uri, requireCaret, origin := pending.line, pending.column, d.sync.uri, pending.requireCaret, pending.diffOrigin
	a.background(p, 25*time.Second, func(ctx context.Context) func(*App) {
		provided, err := plugins.PluginDefinitions(ctx, root, path, language, id, revision, line, column)
		var merged []core.PluginSemanticLocation
		if err == nil {
			merged, err = plugins.MergeDefinitions(ctx, uri, line, column, server, provided)
		}
		return func(a *App) {
			if p.docs.find(d.id) != d || d.view.Revision() != revision {
				return
			}
			if err != nil {
				a.backgroundFailed("plugin_provider", err)
				merged = server
			}
			a.presentDefinitionOrUsagesAt(p, d, line, column, requireCaret, a.usableDefinitionTargets(merged, maxDefinitionTargets), len(merged), revision, origin)
		}
	})
}

// presentDefinitionTargets shows the locations of a definition or implementation answer, from a
// language server or a plugin provider: one target opens, several wait in the list anchored at the
// caret, and nothing found says so.
func (a *App) presentDefinitionTargets(p *project, d *document, kind semanticKind, targets []core.PluginSemanticLocation, answered int, revision int) {
	a.presentDefinitionTargetsAt(p, d, kind, targets, answered, revision, nil)
}

func (a *App) presentDefinitionTargetsAt(p *project, d *document, kind semanticKind, targets []core.PluginSemanticLocation, answered int, revision int, anchor *gfx.Rect) {
	if len(targets) == 0 {
		switch {
		case answered > 0:
			// Every target is outside the file system (a class in a jar):
			// say so instead of looking like an empty answer.
			a.operationRejected("plugin_navigation", "target_outside_file_system")
			a.notifyError(i18n.Shared(a.language(), "desktop.semantics.targetUnavailable"))
		case kind == pluginSemanticReferences:
			a.notifyInfo(i18n.Shared(a.language(), "desktop.semantics.noReferences"))
		case kind == pluginSemanticImplementation:
			a.notifyInfo(i18n.Shared(a.language(), "desktop.semantics.noImplementations"))
		default:
			a.notifyInfo(i18n.Shared(a.language(), "desktop.semantics.noDefinition"))
		}
		return
	}
	if len(targets) == 1 {
		a.openNavigationTargetWith(targets[0], d.languageID, false)
		return
	}
	var anchorCopy *gfx.Rect
	if anchor != nil {
		rect := *anchor
		anchorCopy = &rect
	}
	a.leaveSemanticHover()
	a.closeSemanticHover()
	a.semantics.project = p
	a.semantics.documentID = d.id
	a.semantics.definition = definitionState{
		open:             true,
		kind:             kind,
		targets:          targets,
		documentID:       d.id,
		revision:         revision,
		sourceLanguageID: d.languageID,
		anchor:           anchorCopy,
	}
}

// startProviderDefinition asks a plugin's definition provider when no language server serves the
// document. It reports whether a provider took the request; when a server serves the document,
// applySemanticDefinition merges provider locations with the server's answer via mergeProviderDefinitions.
func (a *App) startProviderDefinition(p *project, d *document, line, column int) bool {
	if a.plugins == nil || p == nil || d == nil || d.virtual || d.path == "" {
		return false
	}
	if _, serverOK := a.semanticServer(d); serverOK {
		return false
	}
	if !a.plugins.HasDefinitionProvider(p.root, d.path, d.languageID) {
		return false
	}
	revision, id, path, language, root, plugins := d.view.Revision(), documentPublicID(d), d.path, d.languageID, p.root, a.plugins
	a.background(p, 20*time.Second, func(ctx context.Context) func(*App) {
		locations, err := plugins.PluginDefinitions(ctx, root, path, language, id, revision, line, column)
		return func(a *App) {
			if p.docs.find(d.id) != d || d.view.Revision() != revision {
				return
			}
			if err != nil {
				a.backgroundFailed("plugin_provider", err)
				return
			}
			targets := a.usableDefinitionTargets(locations, maxDefinitionTargets)
			a.presentDefinitionTargets(p, d, pluginSemanticDefinition, targets, len(locations), revision)
		}
	})
	return true
}

func (a *App) applySemanticHover(pending *semanticPending, event core.BackendEvent) {
	p, d := a.currentSemanticDocument(pending.documentID)
	if p != pending.project || d == nil || d.view.Revision() != pending.revision || !a.semanticPositionCurrent(pending, d) {
		return
	}
	hover, err := core.PluginSemanticHoverFromEvent(event)
	if err != nil {
		a.backgroundFailed("plugin_semantics", err)
		return
	}
	if hover == nil || hover.Contents == "" {
		a.closeSemanticHover()
		return
	}
	a.showSemanticHover(p, d, hover.Contents, hover.IsMarkdown, pending.line, pending.column, hover.Range, pending.anchor, pending.fromPointer)
}

func (a *App) applySemanticCompletion(pending *semanticPending, event core.BackendEvent) {
	p, d := a.currentSemanticDocument(pending.documentID)
	stale := p != pending.project || d == nil || d.view.Revision() != pending.revision || !a.semanticPositionCurrent(pending, d)
	if pending.join != nil {
		a.settleServerCompletion(pending, event, stale)
		return
	}
	if stale {
		return
	}
	items, incomplete, err := core.PluginSemanticCompletions(event)
	if err != nil {
		a.backgroundFailed("plugin_semantics", err)
		return
	}
	if len(items) > maxCompletionItems {
		items = items[:maxCompletionItems]
	}
	if len(items) == 0 {
		a.closeSemanticCompletion()
		return
	}
	a.semantics.completion = completionState{
		open:       true,
		automatic:  pending.automatic,
		server:     pending.server,
		items:      items,
		documentID: d.id,
		revision:   pending.revision,
		line:       pending.line,
		column:     pending.column,
		incomplete: incomplete,
	}
}

// startProviderCompletion asks the plugin completion provider. A join receives the answer as
// one of its two sides instead of opening the popup itself. It reports whether a call was started.
func (a *App) startProviderCompletion(p *project, d *document, line, column int, automatic bool, join *completionMergeJoin) bool {
	if a.plugins == nil || d == nil || d.virtual || d.path == "" || !a.plugins.HasCompletionProvider(p.root, d.path, d.languageID) {
		a.settleMergeSide(join, false, nil, false)
		return false
	}
	var standalone *semanticPending
	if join == nil {
		if !automatic && d.view.ReadOnly() {
			return false
		}
		a.closeSemanticCompletion()
		a.cancelSemanticKind(pluginSemanticCompletion)
		if !automatic {
			a.performed("editor.semantics.completion", surfaceShortcut)
		}
		standalone = a.newSemanticPending(pluginSemanticCompletion, p, d, nil, line, column, true, false)
		standalone.automatic = automatic
		a.semantics.pending = append(a.semantics.pending, standalone)
	}
	generation := a.semantics.autoGeneration
	revision, id, path, language, root, plugins := d.view.Revision(), documentPublicID(d), d.path, d.languageID, p.root, a.plugins
	prefix := linePrefix(d, line, column)
	cancel := a.background(p, 15*time.Second, func(ctx context.Context) func(*App) {
		items, err := plugins.PluginCompletions(ctx, root, path, language, id, revision, line, column, prefix)
		return func(a *App) {
			if standalone != nil {
				// log-exempt: 用户取消：光标移动、切换标签或新请求会取消旧候选。
				if !a.removePending(standalone) || (automatic && a.semantics.autoGeneration != generation) ||
					!completionPositionCurrent(d, revision, line, column) {
					return
				}
			}
			if join != nil {
				join.cancelProvider = nil
				if join.closed {
					// log-exempt: 用户取消：新请求、关闭弹窗、光标移动或关闭项目已关闭合并请求。
					return
				}
			}
			if p.docs.find(d.id) != d || d.view.Revision() != revision {
				a.settleMergeSide(join, false, nil, false)
				return
			}
			if err != nil {
				// log-exempt: 用户取消：新请求、关闭弹窗或关闭项目取消了过期的插件补全。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("plugin_provider", err)
				}
				// Declared snippets come without the provider, so they survive its failure.
				if len(items) == 0 {
					a.settleMergeSide(join, false, nil, false)
					return
				}
			}
			// Provider data is not owned by this document's server.
			for i := range items {
				items[i].ResolvePayload = nil
			}
			if join != nil {
				a.settleMergeSide(join, false, items, false)
				return
			}
			if !automatic && d.view.ReadOnly() {
				return
			}
			if len(items) > maxCompletionItems {
				items = items[:maxCompletionItems]
			}
			if len(items) == 0 {
				a.closeSemanticCompletion()
				if !automatic && !plugins.HasRunningCompletionProvider(root, path, language) {
					// Only declared snippets serve the file and none fits here.
					a.startBuiltinCompletion(p, d, line, column)
				}
				return
			}
			a.semantics.completion = completionState{
				open: true, automatic: automatic, items: items, documentID: d.id,
				revision: revision, line: line, column: column,
			}
		}
	})
	if standalone != nil {
		standalone.cancelProvider = cancel
	} else if join != nil {
		join.cancelProvider = cancel
	}
	return true
}

// maxLinePrefixBytes bounds the text before the caret that snippets are matched with.
const maxLinePrefixBytes = 64 << 10

// linePrefix is the text of the line before a zero-based UTF-16 position, or the end of it on a
// line too long to read on the window thread.
func linePrefix(d *document, line, column int) string {
	start, startOK := d.view.ByteOffset(line, 0)
	end, endOK := d.view.ByteOffset(line, column)
	if !startOK || !endOK {
		return ""
	}
	tail := d.view.TextSnapshot().AppendRange(nil, max(start, end-maxLinePrefixBytes), end)
	return strings.ToValidUTF8(string(tail), "")
}

func builtinSemanticPath(d *document) string {
	if d == nil || d.virtual || d.tabless {
		return ""
	}
	if strings.TrimSpace(d.path) != "" {
		return d.path
	}
	if strings.TrimSpace(d.name) != "" {
		return d.name
	}
	return ""
}

// startBuiltinCompletion asks Core's lsp.builtinCompletions command for prefix-matching
// identifiers from the current document snapshot when no language server or plugin
// completion provider serves the file. It runs only on explicit manual invocation.
func (a *App) startBuiltinCompletion(p *project, d *document, line, column int) bool {
	if p == nil || d == nil || a.project != p || a.kernel == nil || p.docs.find(d.id) != d ||
		d.virtual || d.tabless || d.large || d.view.ReadOnly() || d.caretView().IsComposing() {
		return false
	}
	filePath := builtinSemanticPath(d)
	if filePath == "" {
		return false
	}
	snapshot := d.view.TextSnapshot()
	if snapshot.Len() > maxBuiltinCompletionBytes {
		return false
	}
	a.closeSemanticCompletion()
	a.cancelSemanticKind(pluginSemanticCompletion)
	a.performed("editor.semantics.completion", surfaceShortcut)
	pending := a.newSemanticPending(pluginSemanticCompletion, p, d, nil, line, column, true, false)
	a.semantics.pending = append(a.semantics.pending, pending)
	revision := d.view.Revision()
	kernel := a.kernel
	cancel := a.background(p, builtinCompletionTimeout, func(ctx context.Context) func(*App) {
		items, err := kernel.BuiltinCompletions(ctx, core.LspBuiltinCompletionRequest{
			FilePath: filePath,
			Text:     snapshot.String(),
			Position: core.PluginDocumentPosition{Line: line, UTF16Column: column},
		})
		return func(a *App) {
			if !a.removePending(pending) {
				// log-exempt: 用户取消：请求已被新请求、光标移动或关闭流程移除，过期结果直接丢弃。
				return
			}
			stale := a.project != p || p.docs.find(d.id) != d ||
				!d.view.TextSnapshot().Same(snapshot) || !completionPositionCurrent(d, revision, line, column) || d.view.ReadOnly()
			if err != nil {
				// log-exempt: 用户取消：光标移动、切换标签、关闭项目或新请求取消了过期的内置补全。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("builtin_completion", err)
				}
				if !stale {
					a.closeSemanticCompletion()
				}
				return
			}
			if stale {
				return
			}
			if len(items) > maxCompletionItems {
				items = items[:maxCompletionItems]
			}
			localizedDetail := i18n.Shared(a.language(), "desktop.semantics.builtinCompletionDetail")
			for i := range items {
				items[i].ResolvePayload = nil
				if items[i].Detail == core.BuiltinCompletionDefaultDetail {
					items[i].Detail = localizedDetail
				}
			}
			if len(items) == 0 {
				a.closeSemanticCompletion()
				return
			}
			a.semantics.completion = completionState{
				open: true, automatic: false, items: items, documentID: d.id,
				revision: revision, line: line, column: column,
			}
		}
	})
	pending.cancelProvider = cancel
	return true
}

// startBuiltinHover asks Core's lsp.builtinHover command for a minimal Markdown
// hover of the identifier at the caret when no language server or plugin hover
// provider serves the file. It runs only on explicit Quick Documentation.
func (a *App) startBuiltinHover(p *project, d *document, line, column int, anchor gfx.Rect, requireCaret bool) bool {
	if p == nil || d == nil || a.project != p || a.kernel == nil || p.docs.find(d.id) != d ||
		d.virtual || d.tabless || d.large || d.caretView().IsComposing() {
		return false
	}
	filePath := builtinSemanticPath(d)
	if filePath == "" {
		return false
	}
	snapshot := d.view.TextSnapshot()
	if snapshot.Len() > maxBuiltinHoverBytes {
		return false
	}
	a.closeSemanticHover()
	a.cancelSemanticKind(pluginSemanticHover)
	a.performed("editor.semantics.hover", surfaceShortcut)
	pending := a.newSemanticPending(pluginSemanticHover, p, d, nil, line, column, requireCaret, false)
	pending.anchor = anchor
	a.semantics.pending = append(a.semantics.pending, pending)
	revision := d.view.Revision()
	kernel := a.kernel
	cancel := a.background(p, builtinHoverTimeout, func(ctx context.Context) func(*App) {
		hover, err := kernel.BuiltinHover(ctx, core.LspBuiltinHoverRequest{
			FilePath: filePath,
			Text:     snapshot.String(),
			Position: core.PluginDocumentPosition{Line: line, UTF16Column: column},
		})
		return func(a *App) {
			if !a.removePending(pending) {
				// log-exempt: 用户取消：请求已被新请求、光标移动、编辑或关闭流程移除，过期结果直接丢弃。
				return
			}
			stale := a.project != p || p.docs.find(d.id) != d ||
				!d.view.TextSnapshot().Same(snapshot) || d.view.Revision() != revision ||
				!a.semanticPositionCurrent(pending, d) || d.caretView().IsComposing()
			if err != nil {
				// log-exempt: 用户取消：光标移动、切换标签、关闭项目或新请求取消了过期的内置悬停。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("builtin_hover", err)
				}
				if !stale {
					a.closeSemanticHover()
				}
				return
			}
			if stale {
				return
			}
			if hover == nil || hover.Contents == "" {
				a.closeSemanticHover()
				return
			}
			a.showSemanticHover(p, d, hover.Contents, hover.IsMarkdown, line, column, hover.Range, anchor, false)
		}
	})
	pending.cancelProvider = cancel
	return true
}

// startBuiltinNavigation asks Core's lsp.builtinNavigation command for current-file
// definition or reference locations when no language server (or definition provider)
// serves the file. Unlike hover and completion, it requires an absolute document path
// because navigation targets, openFileAtPosition, and References preview resolve files
// by absolute path. It presents targets directly instead of calling DeclarationOrUsages,
// because no-server responses carry empty URIs.
func (a *App) startBuiltinNavigation(kind semanticKind, p *project, d *document, line, column int, requireCaret, usages bool, origin *diffSemanticOrigin) bool {
	// lsp.builtinNavigation has no includeDeclaration=false mode, so avoid falling back
	// for a declaration's usages lookup when an active language server exits mid-flight.
	if usages || p == nil || d == nil || a.project != p || a.kernel == nil || p.docs.find(d.id) != d ||
		d.virtual || d.scratch || d.large || (d.tabless && origin == nil) {
		return false
	}
	if origin == nil && d.caretView().IsComposing() {
		return false
	}
	if origin != nil && (origin.editor == nil || origin.editor.view == nil || origin.editor.view.IsComposing()) {
		return false
	}
	filePath := strings.TrimSpace(d.path)
	if filePath == "" || !filepath.IsAbs(filePath) {
		return false
	}
	snapshot := d.view.TextSnapshot()
	if snapshot.Len() > maxBuiltinNavigationBytes {
		return false
	}
	a.cancelSemanticKind(kind)
	a.performed("editor.semantics."+string(kind), surfaceShortcut)
	pending := a.newSemanticPending(kind, p, d, nil, line, column, requireCaret, false)
	pending.usages = usages
	pending.diffOrigin = origin
	a.semantics.pending = append(a.semantics.pending, pending)
	revision := d.view.Revision()
	method := kind.method()
	kernel := a.kernel
	cancel := a.background(p, builtinNavigationTimeout, func(ctx context.Context) func(*App) {
		locations, err := kernel.BuiltinNavigation(ctx, core.LspBuiltinNavigationRequest{
			FilePath: filePath,
			Text:     snapshot.String(),
			Position: core.PluginDocumentPosition{Line: line, UTF16Column: column},
			Method:   method,
		})
		return func(a *App) {
			if !a.removePending(pending) {
				// log-exempt: 用户取消：请求已被新请求、光标移动、编辑或关闭流程移除，过期结果直接丢弃。
				return
			}
			stale := a.project != p || p.docs.find(d.id) != d ||
				!d.view.TextSnapshot().Same(snapshot) || d.view.Revision() != revision ||
				!a.semanticPositionCurrent(pending, d) ||
				(origin == nil && d.caretView().IsComposing()) ||
				(origin != nil && (origin.editor == nil || origin.editor.view == nil || origin.editor.view.IsComposing()))
			if err != nil {
				// log-exempt: 用户取消：光标移动、切换标签、关闭项目或新请求取消了过期的内置导航。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("builtin_navigation", err)
				}
				return
			}
			if stale {
				return
			}
			if kind == pluginSemanticReferences {
				targets := a.usableDefinitionTargets(locations, maxReferenceTargets)
				if len(targets) == 0 {
					a.presentDefinitionTargetsAt(p, d, kind, targets, len(locations), revision, diffOriginAnchor(origin))
					return
				}
				query := referenceQuery{documentID: d.id, line: line, column: column}
				a.showReferences(p, targets, query, identifierAt(d.view.TextSnapshot(), d.view, line, column))
				return
			}
			targets := a.usableDefinitionTargets(locations, maxDefinitionTargets)
			a.presentDefinitionTargetsAt(p, d, pluginSemanticDefinition, targets, len(locations), revision, diffOriginAnchor(origin))
		}
	})
	pending.cancelProvider = cancel
	return true
}

func completionPositionCurrent(d *document, revision, line, column int) bool {
	if d == nil || d.view.Revision() != revision || d.caretView().IsComposing() {
		return false
	}
	caretLine, caretColumn := d.caretView().CaretUTF16()
	return line == caretLine && column == caretColumn
}

// semanticPositionCurrent says the trigger position still names the same place.
func (a *App) semanticPositionCurrent(pending *semanticPending, d *document) bool {
	if !pending.requireCaret {
		return true
	}
	if origin := pending.diffOrigin; origin != nil {
		if origin.tab == nil || origin.editor == nil || origin.editor.view == nil || pending.project == nil ||
			pending.project.diffs.find(origin.tab.id) != origin.tab ||
			(origin.editor != origin.tab.before && origin.editor != origin.tab.after) ||
			!origin.tab.canNavigateWorkingFile(pending.project) {
			return false
		}
		paneLine, paneCol := origin.editor.view.CaretUTF16()
		line, column, ok := a.diffWorkingPosition(origin.tab, origin.editor, origin.before, paneLine, paneCol)
		return ok && line == pending.line && column == pending.column
	}
	line, column := d.caretView().CaretUTF16()
	return line == pending.line && column == pending.column
}

// usableDefinitionTargets drops targets this editor cannot open and collapses
// exact duplicates. A non-file URI (a class inside a jar) has no FilePath and
// is kept when a plugin registered a content provider for its scheme.
func (a *App) usableDefinitionTargets(locations []core.PluginSemanticLocation, limit int) []core.PluginSemanticLocation {
	targets := make([]core.PluginSemanticLocation, 0, min(len(locations), limit))
	seen := make(map[string]struct{}, len(locations))
	for _, location := range locations {
		if location.FilePath == "" && a.servedByContentProvider(location.URI) {
			// A class inside a jar: a plugin provides its text, shown read-only.
			key := location.URI + "\x00" + strconv.FormatInt(int64(location.Range.Start.Line), 10) + "\x00" + strconv.FormatInt(int64(location.Range.Start.UTF16Column), 10)
			if _, duplicate := seen[key]; !duplicate {
				seen[key] = struct{}{}
				targets = append(targets, location)
			}
			if len(targets) >= limit {
				break
			}
			continue
		}
		if location.FilePath == "" || !filepath.IsAbs(location.FilePath) {
			continue
		}
		key := location.FilePath + "\x00" + strconv.FormatInt(int64(location.Range.Start.Line), 10) + "\x00" + strconv.FormatInt(int64(location.Range.Start.UTF16Column), 10)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		targets = append(targets, location)
		if len(targets) >= limit {
			break
		}
	}
	return targets
}

func (a *App) choosePluginDefinition(index int) {
	state := &a.semantics.definition
	if index < 0 || index >= len(state.targets) {
		a.closeSemanticDefinition()
		return
	}
	a.openNavigationTargetWith(state.targets[index], state.sourceLanguageID, false)
}

// acceptPluginCompletion applies the selected completion through Core and
// closes the list. The submission runs off the window thread; the answer is
// applied only while the same document revision is still showing.
func (a *App) acceptPluginCompletion(index int) {
	state := &a.semantics.completion
	if index < 0 || index >= len(state.items) {
		a.closeSemanticCompletion()
		return
	}
	p, d := a.currentSemanticDocument(state.documentID)
	if a.project != p || !completionPositionCurrent(d, state.revision, state.line, state.column) || d.view.ReadOnly() {
		a.closeSemanticCompletion()
		return
	}
	item := state.items[index]
	line, column, server := state.line, state.column, state.server
	a.closeSemanticCompletion()
	if len(item.ResolvePayload) != 0 && server != nil {
		current, offered := a.editorServer(d, "completionResolve")
		if current != server || !offered {
			a.notifyInfo(i18n.Shared(a.language(), "desktop.semantics.completionFailed"))
			return
		}
		pending := a.submitEditorRequest(pluginSemanticResolveCompletion, p, d, server, core.PluginSemanticRequest{CompletionItem: item.ResolvePayload})
		pending.line, pending.column, pending.requireCaret = line, column, true
		pending.completion = &item
		return
	}
	a.commitCompletion(p, d, item, line, column)
}

// A failed optional resolve must not swallow an otherwise usable completion.
func (a *App) applyResolvedCompletion(pending *semanticPending, event core.BackendEvent, failed bool) {
	p, d := a.currentSemanticDocument(pending.documentID)
	if p != pending.project || !completionPositionCurrent(d, pending.revision, pending.line, pending.column) || d.view.ReadOnly() {
		return
	}
	item := pending.completion
	if !failed {
		resolved, err := core.PluginSemanticResolvedCompletion(event)
		if err != nil {
			a.backgroundFailed("plugin_semantics", err)
		} else if resolved != nil {
			item = resolved
		}
	}
	a.commitCompletion(p, d, *item, pending.line, pending.column)
}

func (a *App) commitCompletion(p *project, d *document, item core.PluginSemanticCompletionItem, line, column int) {
	documentID, revision := d.id, d.view.Revision()
	snapshot := d.view.TextSnapshot()
	edits := a.prepareCompletionEdits(d, item, line, column)
	if len(edits) == 0 {
		return
	}
	a.background(p, semanticEditTimeout, func(ctx context.Context) func(*App) {
		applied, caret, stops, err := a.applyCompletionEdits(ctx, snapshot.String(), edits)
		var change editorview.TextChange
		if err == nil {
			change = editorview.PrepareTextChange(snapshot, applied, caret).WithStops(stops)
		}
		return func(a *App) {
			current, document := a.currentSemanticDocument(documentID)
			if err != nil {
				a.operationFailed("plugin_completion_apply", err)
				a.notifyError(i18n.Shared(a.language(), "desktop.semantics.completionFailed"))
				return
			}
			if current != p || a.project != p || !completionPositionCurrent(document, revision, line, column) || document.view.ReadOnly() {
				return
			}
			document.caretView().ApplyTextChange(change)
		}
	})
}

// preparedEdit is one completion edit with its original byte range, so the
// final caret survives edits that land before the primary edit (imports).
type preparedEdit struct {
	start, end int
	editRange  core.PluginDocumentRange
	text       string
	snippet    bool
	primary    bool
}

func (a *App) prepareCompletionEdits(d *document, item core.PluginSemanticCompletionItem, line, column int) []preparedEdit {
	snippet := item.InsertTextFormat == 2
	edits := make([]preparedEdit, 0, len(item.AdditionalTextEdits)+1)
	if item.TextEdit != nil {
		edit := item.TextEdit
		start, okStart := d.view.ByteOffset(int(edit.Range.Start.Line), int(edit.Range.Start.UTF16Column))
		end, okEnd := d.view.ByteOffset(int(edit.Range.End.Line), int(edit.Range.End.UTF16Column))
		if !okStart || !okEnd {
			return nil
		}
		edits = append(edits, preparedEdit{start: start, end: end, editRange: edit.Range, text: edit.NewText, snippet: snippet, primary: true})
	} else {
		at, ok := d.view.ByteOffset(line, column)
		if !ok {
			return nil
		}
		text := item.InsertText
		if text == "" {
			text = item.Label
		}
		position := core.PluginDocumentPosition{Line: line, UTF16Column: column}
		edits = append(edits, preparedEdit{
			start: at, end: at,
			editRange: core.PluginDocumentRange{Start: position, End: position},
			text:      text, snippet: snippet, primary: true,
		})
	}
	for _, additional := range item.AdditionalTextEdits {
		start, okStart := d.view.ByteOffset(int(additional.Range.Start.Line), int(additional.Range.Start.UTF16Column))
		end, okEnd := d.view.ByteOffset(int(additional.Range.End.Line), int(additional.Range.End.UTF16Column))
		if !okStart || !okEnd {
			return nil
		}
		edits = append(edits, preparedEdit{start: start, end: end, editRange: additional.Range, text: additional.NewText})
	}
	return edits
}

// applyCompletionEdits converts snippets and applies the batch through Core.
// The caret is the primary edit's start shifted by every edit before it and the
// primary replacement itself; stops are the tab stops of a snippet, in the applied text.
func (a *App) applyCompletionEdits(ctx context.Context, text string, prepared []preparedEdit) (applied string, caret int, stops []editorview.TextSpan, err error) {
	edits := make([]core.PluginTextEdit, 0, len(prepared))
	replacements := make([]string, len(prepared))
	primaryStart := -1
	for i := range prepared {
		edit := &prepared[i]
		replacement := edit.text
		if edit.snippet {
			converted, err := a.kernel.PlainPluginSnippet(ctx, replacement)
			if err != nil {
				return "", 0, nil, err
			}
			replacement = converted.Text
			for _, stop := range converted.Stops {
				stops = append(stops, editorview.TextSpan{Start: stop.Start, End: stop.End})
			}
		}
		replacements[i] = replacement
		if edit.primary {
			primaryStart = edit.start
		}
		edits = append(edits, core.PluginTextEdit{Range: edit.editRange, NewText: replacement})
	}
	if primaryStart < 0 {
		return "", 0, nil, errors.New("completion has no primary edit")
	}
	applied, err = a.kernel.ApplyPluginTextEdits(ctx, text, edits)
	if err != nil {
		return "", 0, nil, err
	}
	caret = primaryStart
	inserted := 0
	for i := range prepared {
		if prepared[i].primary {
			inserted = len(replacements[i])
			caret = primaryStart + inserted
			break
		}
	}
	for i := range prepared {
		if prepared[i].primary {
			continue
		}
		if prepared[i].start == primaryStart && prepared[i].end == primaryStart {
			// A zero-length insertion at the primary start, such as an import
			// completion's additional edit, lands before the replacement and
			// shifts the caret with it.
			caret += len(replacements[i])
			continue
		}
		if prepared[i].start >= primaryStart {
			continue
		}
		caret += len(replacements[i]) - (prepared[i].end - prepared[i].start)
	}
	caret = min(max(caret, 0), len(applied))
	for i := range stops {
		stops[i].Start += caret - inserted
		stops[i].End += caret - inserted
	}
	return applied, caret, stops, nil
}

func (a *App) semanticDocumentReady(d *document) bool {
	if d == nil || !d.sync.opened || d.sync.uri == "" {
		return false
	}
	return !d.sync.running && !d.sync.full && len(d.sync.pending) == 0
}

func (a *App) semanticServer(d *document) (*pluginServer, bool) {
	if a.plugins == nil || d == nil {
		return nil, false
	}
	server, _ := a.documentSyncServer(d)
	if server == nil || server.session == nil || server.session.Documents == nil {
		return nil, false
	}
	return server, true
}

// resumeStartingHover delivers only the gesture still waiting for this language.
func (a *App) resumeStartingHover(p *project, languageID string) {
	waiting := a.semantics.startingHover
	if waiting == nil || waiting.project != p || a.project != p || a.languageServerStarting(languageID) {
		return
	}
	d := p.docs.find(waiting.documentID)
	if d != nil && d.languageID != languageID {
		return
	}
	a.semantics.startingHover = nil
	if d != nil && d.view.Revision() == waiting.revision && a.semanticPositionCurrent(waiting, d) {
		a.startPluginHover(p, d, waiting.line, waiting.column, waiting.anchor, waiting.fromPointer, waiting.requireCaret)
	}
}

// resumeStartingNavigation runs at document sync or when discovery ends without a server.
func (a *App) resumeStartingNavigation(p *project, languageID string) {
	waiting := a.semantics.startingNavigation
	if waiting == nil || waiting.project != p || a.project != p || a.languageServerStarting(languageID) {
		return
	}
	d := p.docs.find(waiting.documentID)
	if d != nil && d.languageID != languageID {
		return
	}
	a.semantics.startingNavigation = nil
	if d != nil && d.view.Revision() == waiting.revision && a.semanticPositionCurrent(waiting, d) {
		a.startPluginLocationsWithOrigin(waiting.kind, p, d, waiting.line, waiting.column, waiting.requireCaret, waiting.usages, waiting.diffOrigin)
	}
}

// resumeStartingCompletion runs at document sync or when discovery ends without a server.
func (a *App) resumeStartingCompletion(p *project, languageID string) {
	waiting := a.semantics.startingCompletion
	if waiting == nil || waiting.project != p || a.project != p || a.languageServerStarting(languageID) {
		return
	}
	d := p.docs.find(waiting.documentID)
	if d != nil && d.languageID != languageID {
		return
	}
	a.semantics.startingCompletion = nil
	if completionPositionCurrent(d, waiting.revision, waiting.line, waiting.column) {
		a.requestPluginCompletion(p, d, waiting.line, waiting.column, completionTriggerContext(), false)
	}
}

// deferSemantic runs one request after the document's pending changes reach
// Core. Only the newest request is kept; an older one is included in the newer
// request anyway.
func (a *App) deferSemantic(p *project, d *document, run func(*App)) {
	if p == nil || d == nil {
		return
	}
	a.semantics.project = p
	a.semantics.documentID = d.id
	a.semantics.deferred = run
}

// resumeDeferredSemantics is called when a document synchronization finishes.
func (a *App) resumeDeferredSemantics() {
	// The outline waits for the synchronization too, and asks again on the next frame.
	a.invalidator.Invalidate()
	a.semanticTokensResume()
	a.resumeSymbolHighlights()
	a.resumeRefactorMenuPrefetch()
	if waiting := a.semantics.startingHover; waiting != nil {
		if p, d := a.currentSemanticDocument(waiting.documentID); p == waiting.project && d != nil && a.semanticDocumentReady(d) {
			a.resumeStartingHover(p, d.languageID)
		}
	}
	if waiting := a.semantics.startingNavigation; waiting != nil {
		if p, d := a.currentSemanticDocument(waiting.documentID); p == waiting.project && d != nil && a.semanticDocumentReady(d) {
			a.resumeStartingNavigation(p, d.languageID)
		}
	}
	if waiting := a.semantics.startingCompletion; waiting != nil {
		p, d := a.currentSemanticDocument(waiting.documentID)
		if p == waiting.project && a.semanticDocumentReady(d) {
			a.resumeStartingCompletion(p, d.languageID)
		}
	}
	if a.semantics.deferred == nil && a.semantics.sigDeferred == nil {
		return
	}
	p, d := a.currentSemanticDocument(a.semantics.documentID)
	if p == nil || d == nil || !a.semanticDocumentReady(d) {
		return
	}
	server, ok := a.semanticServer(d)
	if !ok || !server.isReady() {
		return
	}
	run, sigRun := a.semantics.deferred, a.semantics.sigDeferred
	a.semantics.deferred, a.semantics.sigDeferred = nil, nil
	if run != nil {
		run(a)
	}
	if sigRun != nil {
		sigRun(a)
	}
}

func (a *App) pointPluginHover(p *project, d *document, line, column int, anchor gfx.Rect) {
	candidate := &a.semantics.candidate
	if candidate.active && candidate.documentID == d.id && candidate.line == line && candidate.column == column {
		return
	}
	a.cancelSemanticKind(pluginSemanticHover)
	if candidate.cancel != nil {
		candidate.cancel()
	}
	*candidate = hoverCandidate{active: true, documentID: d.id, line: line, column: column, anchor: anchor}
	delay := a.semantics.hoverDelay
	if delay == 0 {
		delay = semanticHoverDelay
	}
	ctx, cancel := context.WithCancel(p.ctx)
	candidate.cancel = cancel
	a.background(p, 0, func(context.Context) func(*App) {
		defer cancel()
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				// log-exempt: 用户取消：指针移动、切换文档或关闭项目会取消等待。
				return nil
			}
		}
		return func(a *App) {
			candidate := &a.semantics.candidate
			if !candidate.active || candidate.documentID != d.id || candidate.line != line || candidate.column != column {
				return
			}
			candidate.cancel = nil
			a.startPluginHover(p, d, line, column, anchor, true, false)
		}
	})
}

// pluginSemanticsCaretSync runs after keyboard and pointer work. A popup or
// request belongs to the caret it was opened at; moving the caret makes it
// stale and closes it.
func (a *App) pluginSemanticsCaretSync() {
	if a.contentOpen != nil && !a.contentOpen.current(a) {
		a.cancelContentOpen()
	}
	state := &a.semantics
	if state.refactorMenu.status != refactorMenuIdle {
		p := state.refactorMenu.project
		var d *document
		if p != nil && p == a.project {
			d = p.docs.find(state.refactorMenu.documentID)
		}
		if p == nil || p != a.project || d == nil ||
			d.view.Revision() != state.refactorMenu.revision ||
			editorCodeActionRange(d) != state.refactorMenu.target ||
			d.caretView().IsComposing() || d.view.ReadOnly() {
			a.clearRefactorMenu()
		}
	}
	if state.project == nil || a.project != state.project {
		return
	}
	a.syncSignatureHelpCaret()
	if state.codeActions.open {
		p, d := a.currentSemanticDocument(state.codeActions.documentID)
		if d == nil || p != a.project || d.view.Revision() != state.codeActions.revision || d.caretView().IsComposing() {
			a.closeSemanticCodeActions()
			a.cancelSemanticKind(pluginSemanticResolveCodeAction)
		}
	}
	if state.completion.open {
		p, d := a.currentSemanticDocument(state.completion.documentID)
		if p != a.project || !completionPositionCurrent(d, state.completion.revision, state.completion.line, state.completion.column) {
			a.closeSemanticCompletion()
		}
	}
	if waiting := state.startingCompletion; waiting != nil {
		p, d := a.currentSemanticDocument(waiting.documentID)
		if p != waiting.project || !completionPositionCurrent(d, waiting.revision, waiting.line, waiting.column) {
			state.startingCompletion = nil
		}
	}
	if waiting := state.startingNavigation; waiting != nil {
		p, d := a.currentSemanticDocument(waiting.documentID)
		if d == nil || p != waiting.project || d.view.Revision() != waiting.revision || !a.semanticPositionCurrent(waiting, d) {
			state.startingNavigation = nil
		}
	}
	if waiting := state.startingHover; waiting != nil {
		p, d := a.currentSemanticDocument(waiting.documentID)
		if d == nil || p != waiting.project || d.view.Revision() != waiting.revision || !a.semanticPositionCurrent(waiting, d) {
			state.startingHover = nil
		}
	}
	if state.definition.open {
		p, d := a.currentSemanticDocument(state.definition.documentID)
		if d == nil || p != a.project || d.view.Revision() != state.definition.revision {
			a.closeSemanticDefinition()
		}
	}
	for _, pending := range append([]*semanticPending(nil), state.pending...) {
		if !pending.requireCaret {
			continue
		}
		p, d := a.currentSemanticDocument(pending.documentID)
		if d == nil || p != pending.project {
			a.cancelSemantic(pending)
			continue
		}
		if d.view.Revision() != pending.revision || !a.semanticPositionCurrent(pending, d) {
			a.cancelSemantic(pending)
		}
	}
}

// pluginSemanticsScrolled closes popups whose screen position the scroll moved. A hover still
// waiting would open at the place its character scrolled away from.
func (a *App) pluginSemanticsScrolled(d *document) {
	a.clearEditorActionHover(d)
	a.clearHoveredLink()
	a.semantics.inlayHover = inlayHintHoverState{}
	a.closeSemanticCodeActions()
	a.cancelSemanticKind(pluginSemanticResolveCodeAction)
	a.leaveSemanticHover()
	a.closeSemanticCompletion()
	a.closeSemanticDefinition()
}

// pluginSemanticsEdited closes popups and requests when one document's text
// changes. The request's original positions no longer describe the document.
func (a *App) pluginSemanticsEdited(d *document) {
	a.clearHoveredLink()
	if d != nil && a.semantics.symbolHighlights.key.document == d {
		a.clearSymbolHighlights()
	}
	if p := a.project; p != nil && d != nil {
		a.semanticTokensEdited(p, d)
		a.dropInlayHintWork(d)
	}
	if d != nil && a.semantics.refactorMenu.documentID == d.id {
		a.clearRefactorMenu()
	}
	if d != nil {
		a.preCommitDocumentClosed(d)
	}
	if d != nil && a.semantics.startingNavigation != nil && a.semantics.startingNavigation.documentID == d.id {
		a.semantics.startingNavigation = nil
	}
	if d == nil || a.semantics.documentID != d.id {
		return
	}
	// Keep the previous signature answer while the typing hook refreshes it.
	a.closePositionSemantics()
}

// pluginSemanticsDocumentClosed drops state that belonged to a closed tab.
func (a *App) pluginSemanticsDocumentClosed(d *document) {
	if d != nil && a.semantics.symbolHighlights.key.document == d {
		a.clearSymbolHighlights()
	}
	if a.contentOpen != nil && a.contentOpen.source == d {
		a.cancelContentOpen()
	}
	if d != nil && a.semantics.refactorMenu.documentID == d.id {
		a.clearRefactorMenu()
	}
	if d != nil {
		a.preCommitDocumentClosed(d)
	}
	if d != nil && a.semantics.startingNavigation != nil && a.semantics.startingNavigation.documentID == d.id {
		a.semantics.startingNavigation = nil
	}
	if d == nil || a.semantics.documentID != d.id {
		return
	}
	a.closePluginSemantics()
}

// pluginSemanticsReset drops transient popups and their deferred work. Callers
// separately release server-owned editor requests or the entire project's work.
func (a *App) pluginSemanticsReset() {
	a.closePluginSemantics()
	a.cancelSemanticKind(pluginSemanticRename)
	a.semantics.rename = renameState{}
	// A single server's release can leave other editor requests alive. Keep
	// their replies when Core answered before the operation ID was bound.
	early := a.semantics.early
	a.semantics.early = nil
	for _, result := range early {
		a.queueEarlySemanticResult(result.server, result.event)
	}
	a.semantics.deferred = nil
	a.semantics.project = nil
	a.semantics.documentID = 0
	a.semantics.hoverDelay = 0
	a.semantics.hoverHideDelay = 0
	a.semantics.autoDelay = 0
}

func (a *App) closePluginSemantics() {
	a.closeSemanticSignatureHelp()
	a.cancelSemanticKind(pluginSemanticExecuteCommand)
	a.closePositionSemantics()
}

func (a *App) closePositionSemantics() {
	a.closeSemanticCodeActions()
	a.clearRefactorMenu()
	a.semantics.inlayHover = inlayHintHoverState{}
	a.cancelSemanticKind(pluginSemanticCodeActions)
	a.cancelSemanticKind(pluginSemanticResolveCodeAction)
	a.cancelContentOpen()
	a.closeSemanticCompletion()
	a.closeSemanticDefinition()
	a.closeSemanticHover()
	a.cancelSemanticKind(pluginSemanticDefinition)
	a.cancelSemanticKind(pluginSemanticImplementation)
	a.cancelSemanticKind(pluginSemanticHover)
	a.cancelSemanticKind(pluginSemanticCompletion)
	a.cancelSemanticKind(pluginSemanticResolveCompletion)
	a.cancelSemanticKind(pluginSemanticReferences)
	a.cancelSemanticKind(pluginSemanticFormatting)
	a.cancelSemanticKind(pluginSemanticRangeFormatting)
	a.dropHoverCandidate()
	a.stopAutoCompletion()
}

func (a *App) stopAutoCompletion() {
	if a.semantics.autoCancel != nil {
		a.semantics.autoCancel()
		a.semantics.autoCancel = nil
	}
	a.semantics.autoGeneration++
}

func (a *App) closeSemanticCompletion() {
	a.semantics.completion = completionState{}
	a.semantics.startingCompletion = nil
	if a.semantics.merge != nil {
		a.semantics.merge.close()
		a.semantics.merge = nil
	}
}

func (a *App) closeSemanticDefinition() {
	a.semantics.definition = definitionState{}
}

func (a *App) closeSemanticHover() {
	a.stopSemanticHoverHide()
	a.semantics.hover = hoverState{}
}

// cancelSemanticKind drops pending operations of one kind and asks Core to
// cancel the ones that already have an operation ID.
func (a *App) cancelSemanticKind(kind semanticKind) {
	if kind == pluginSemanticHover {
		a.semantics.startingHover = nil
	}
	if a.semantics.startingNavigation != nil && a.semantics.startingNavigation.kind == kind {
		a.semantics.startingNavigation = nil
	}
	for _, pending := range append([]*semanticPending(nil), a.semantics.pending...) {
		if pending.kind == kind {
			a.cancelSemantic(pending)
		}
	}
}

func (a *App) cancelSemantic(pending *semanticPending) {
	if pending == nil || !a.removePending(pending) {
		return
	}
	pending.recordPace(false)
	if pending.cancelProvider != nil {
		pending.cancelProvider()
	}
	if pending.join != nil {
		pending.join.close()
		if a.semantics.merge == pending.join {
			a.semantics.merge = nil
		}
	}
	if pending.operation != "" {
		a.cancelSemanticOperation(pending, pending.operation)
	}
}

func (a *App) cancelSemanticOperation(pending *semanticPending, operation string) {
	if a.plugins == nil || pending == nil || pending.server == nil || pending.server.session == nil {
		return
	}
	session := pending.server.session
	a.background(pending.project, semanticCancelTimeout, func(ctx context.Context) func(*App) {
		// log-exempt: 预期的缺失：取消只在会话已经结束时失败；过期结果已由 generation 丢弃。
		_ = a.plugins.CancelLanguageOperation(ctx, session, operation)
		return nil
	})
}

func (a *App) hasPending(pending *semanticPending) bool {
	for _, candidate := range a.semantics.pending {
		if candidate == pending {
			return true
		}
	}
	return false
}

// typingPace is how long s takes to answer a request that typing makes, nil for any other kind.
func (s *pluginServer) typingPace(kind semanticKind) *pacing.Pace {
	switch {
	case s == nil:
		return nil
	case kind == pluginSemanticCompletion:
		return &s.completionPace
	case kind == pluginSemanticSignatureHelp:
		return &s.signaturePace
	}
	return nil
}

// recordPace notes how long the request took once it was answered, or was given up.
func (p *semanticPending) recordPace(answered bool) {
	if pace := p.server.typingPace(p.kind); pace != nil {
		pace.Took(time.Since(p.started), answered)
	}
}

func (a *App) removePending(pending *semanticPending) bool {
	for i, candidate := range a.semantics.pending {
		if candidate == pending {
			a.semantics.pending = append(a.semantics.pending[:i], a.semantics.pending[i+1:]...)
			return true
		}
	}
	return false
}

// logSemanticError records that the language server failed a request, with the error's stable
// code and never its message, which can quote the user's code. The code is the JSON-RPC
// number or the plugin's token; anything else is recorded as unknown.
func (a *App) logSemanticError(kind semanticKind, raw json.RawMessage) {
	var failure struct {
		Code json.RawMessage `json:"code"`
	}
	code := any("unknown")
	if json.Unmarshal(raw, &failure) == nil {
		var number int64
		var token string
		switch {
		case json.Unmarshal(failure.Code, &number) == nil:
			code = number
		case json.Unmarshal(failure.Code, &token) == nil && logToken.MatchString(token):
			code = token
		}
	}
	fields := map[string]any{
		"operation":    "plugin_semantics." + string(kind),
		"error":        "the language server failed the " + kind.method() + " request",
		"error_code":   code,
		"error_domain": "lsp",
	}
	if kind.toldToUser() {
		a.emit(operationFailedLevel, operationFailedEvent, fields)
	} else {
		a.emit(backgroundFailedLevel, backgroundFailedEvent, fields)
	}
}

// toldToUser says a failed request of this kind is told to the user (semanticOperationFailed),
// so it is a notification failure. The other requests fail quietly: the editor goes without the
// hover, completion or location, and the failure is a background one.
func (k semanticKind) toldToUser() bool {
	switch k {
	case pluginSemanticFormatting, pluginSemanticRangeFormatting, pluginSemanticRename,
		pluginSemanticCodeActions, pluginSemanticResolveCodeAction, pluginSemanticExecuteCommand:
		return true
	}
	return false
}

// logToken is the catalog's token type: what a token field accepts.
var logToken = regexp.MustCompile(`^[A-Za-z0-9._:/$-]{1,64}$`)

func truncateHover(contents string) string {
	if len(contents) <= maxHoverBytes {
		return contents
	}
	cut := maxHoverBytes
	for cut > 0 && (contents[cut]&0xc0) == 0x80 {
		cut--
	}
	return contents[:cut]
}

func (a *App) definitionLabel(target core.PluginSemanticLocation) string {
	path := target.FilePath
	if a.project != nil {
		if relative, err := filepath.Rel(a.project.root, path); err == nil && relative != ".." && !filepath.IsAbs(relative) {
			path = relative
		}
	}
	return path + ":" + strconv.FormatInt(int64(target.Range.Start.Line)+1, 10) + ":" + strconv.FormatInt(int64(target.Range.Start.UTF16Column)+1, 10)
}

func semanticWindow(selected, total int) (int, int) {
	if total <= visibleSemanticRows {
		return 0, total
	}
	first := choiceOffset(selected, total, selected-visibleSemanticRows/2)
	return first, min(first+visibleSemanticRows, total)
}

func popupOrigin(x, y, width float32, bounds gfx.Rect) (float32, float32) {
	if width > bounds.Width-8 {
		width = bounds.Width - 8
	}
	x = min(max(x, bounds.X+4), max(bounds.X+bounds.Width-width-4, bounds.X+4))
	y = min(max(y, bounds.Y+4), max(bounds.Y+bounds.Height-8, bounds.Y+4))
	return x, y
}

// definitionPopupTitle is the accessibility title of the open location list.
func (a *App) definitionPopupTitle() string {
	if a.semantics.definition.kind == pluginSemanticImplementation {
		return i18n.Shared(a.language(), "desktop.semantics.implementations")
	}
	return i18n.Shared(a.language(), "desktop.semantics.definitions")
}

// isWordInsert reports whether an edit types one identifier character at the caret.
func isWordInsert(edit editorview.Edit) bool {
	if edit.StartLine != edit.EndLine || edit.StartColumn != edit.EndColumn {
		return false
	}
	runes := []rune(edit.Text)
	if len(runes) != 1 {
		return false
	}
	r := runes[0]
	return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}
