package workbench

import (
	"context"
	"runtime"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// Line operations: toggle comment, delete, move and copy lines.
//
// Core owns every rule of the edit (how a selection that ends at the start of a line is
// treated, CRLF, UTF-16 offsets) and knows no language: the comment token comes from the
// editor's language registry, where each bundled or plugin language declares its comments.
// This file only takes the lines an operation can touch from the editor, asks Core off the
// window thread and puts the answer back as one undoable edit while the document is still at
// the revision the window was taken at. A no-op answer (moving the first line up) leaves the
// document alone.

// editorKernel is what the editor features of this package need beyond the common Kernel. The
// application's kernel (core.Client) has all of it; keeping the list here keeps the editor
// features out of the shared interface.
type editorKernel interface {
	DecodeFileBytes(context.Context, []byte, string) (core.DecodedFile, error)
	EncodeFileText(context.Context, string, string, *bool) (core.EncodedText, error)
	ReduceNavigationHistory(context.Context, core.NavigationHistory, core.NavigationHistoryEvent) (core.NavigationHistory, *core.NavigationLocation, error)
	DeclarationOrUsages(context.Context, string, core.PluginDocumentPosition, []core.PluginSemanticLocation) (bool, error)
	ImplementationOrDeclaration(context.Context, string, core.PluginDocumentPosition, []core.PluginSemanticLocation) (bool, error)
	ClassifyNavigationTarget(context.Context, core.NavigationTargetClassificationRequest) (core.NavigationTargetClassificationResult, error)
}

type lineEditKernel interface {
	CanApplyLineEdit(context.Context, core.LineEditRequest) (bool, error)
	LineEdit(context.Context, core.LineEditRequest) (core.LineEditOutcome, error)
}

// lineOperationFor maps a chord to its line operation. Alt-Up and Alt-Down move, adding Shift
// copies, Primary-Shift-K deletes and Primary-slash toggles the comment, as the previous
// clients did.
func lineOperationFor(event gfx.KeyEvent, primary gfx.Modifiers) (core.LineEditOperation, bool) {
	if event.Release {
		return "", false
	}
	switch event.Key {
	case gfx.KeyUp, gfx.KeyDown:
		up := event.Key == gfx.KeyUp
		switch event.Modifiers {
		case gfx.ModifierAlt:
			if up {
				return core.MoveLineUp, true
			}
			return core.MoveLineDown, true
		case gfx.ModifierAlt | gfx.ModifierShift:
			if up {
				return core.CopyLineUp, true
			}
			return core.CopyLineDown, true
		}
	case gfx.KeyUnknown:
		switch {
		case event.Modifiers == primary && event.Text == "/":
			return core.ToggleLineComment, true
		case event.Modifiers == primary|gfx.ModifierShift && strings.EqualFold(event.Text, "k"):
			return core.DeleteLine, true
		}
	}
	return "", false
}

// lineEditKey handles a line-operation key of the focused document, or reports it unhandled.
func (a *App) lineEditKey(p *project, d *document, event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Target != d.hit && (d.lens == nil || !d.lens.Owns(event.Target)) {
		return gfx.EventResult{}, false
	}
	op, ok := lineOperationFor(event, primaryModifier())
	if !ok {
		return gfx.EventResult{}, false
	}
	result := a.startLineOperation(p, d, op, true)
	return result, result.Handled
}

// lineEditShortcut handles a line-operation chord for the editor that owns the keyboard.
func (a *App) lineEditShortcut(event gfx.KeyEvent) gfx.EventResult {
	op, ok := lineOperationFor(event, primaryModifier())
	if !ok {
		return gfx.EventResult{}
	}
	p, d := a.pluginSemanticHit(event.Target)
	if d == nil {
		return gfx.EventResult{}
	}
	return a.startLineOperation(p, d, op, true)
}

// runLineOperation runs an explicit menu action without preflighting a key.
func (a *App) runLineOperation(p *project, d *document, op core.LineEditOperation) {
	a.startLineOperation(p, d, op, false)
}

// Both key routes consult Core on the same immutable window the background
// edit will use. A no-op must fall through to the next shortcut handler.
func (a *App) startLineOperation(p *project, d *document, op core.LineEditOperation, shortcut bool) gfx.EventResult {
	kernel, ok := a.kernel.(lineEditKernel)
	if !ok || p == nil || d == nil || d.virtual {
		return gfx.EventResult{}
	}
	view := d.caretView()
	in, ok := view.LineEditInput()
	if !ok {
		return gfx.EventResult{}
	}
	handled := gfx.EventResult{Handled: true, Repaint: true}
	request := core.LineEditRequest{
		Operation: op, Source: in.Source,
		SelectionStart: in.SelectionStart, SelectionLength: in.SelectionLength,
	}
	if op == core.ToggleLineComment {
		// Use the resolved document language for an extensionless file. Path lookup
		// also preserves the bundled fallback and handles plugin virtual documents.
		registry := a.syntaxRegistry()
		var token string
		if d.languageID != "" {
			token = registry.CommentsForLanguage(d.languageID, d.name).Line
		} else {
			token = registry.CommentsForPath(d.name).Line
		}
		if token == "" {
			a.notifyInfo(i18n.Shared(a.language(), "desktop.editor.noLineComment"))
			return handled
		}
		request.CommentToken = &token
	}
	if shortcut {
		ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
		applicable, err := kernel.CanApplyLineEdit(ctx, request)
		cancel()
		if err != nil {
			a.lineEditFailed(err)
			return handled
		}
		if !applicable {
			return gfx.EventResult{}
		}
	}
	a.performed("editor.lineEdit."+string(op), surfaceShortcut)
	documentID := d.id
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		outcome, err := kernel.LineEdit(ctx, request)
		return func(a *App) {
			if err != nil {
				a.lineEditFailed(err)
				return
			}
			if !outcome.Applied {
				return
			}
			current := p.docs.find(documentID)
			if current == nil || a.project != p {
				return
			}
			// A document that changed while Core worked keeps its newer text, and a view that went
			// away takes nothing.
			if view == current.view || view == current.lens {
				view.ApplyLineEdit(in, outcome.ReplacedStart, outcome.ReplacedLength, outcome.Text, outcome.SelectionStart, outcome.SelectionLength)
			}
		}
	})
	return handled
}

func (a *App) lineEditFailed(err error) {
	a.operationFailed("editor_line_edit", err)
	a.notifyError(i18n.Shared(a.language(), "desktop.editor.lineEditFailed"))
}

// primaryModifier is the modifier of the platform's primary chords: Command on a Mac,
// Control elsewhere.
func primaryModifier() gfx.Modifiers {
	if runtime.GOOS == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}
