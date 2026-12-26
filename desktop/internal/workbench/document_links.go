package workbench

import (
	"context"
	"net/url"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type linkHoverState struct {
	view   *editorview.View
	tokens []syntax.Token
}

// annotateDocumentLinks gives the view the document's links, each with its index as its ID.
func (a *App) annotateDocumentLinks(d *document) {
	links := make([]editorview.Link, 0, len(d.links))
	for index, link := range d.links {
		links = append(links, editorview.Link{
			ID:          index,
			StartLine:   link.StartLine,
			StartColumn: link.StartColumn,
			EndLine:     link.EndLine,
			EndColumn:   link.EndColumn,
		})
	}
	d.view.SetLinks(links)
}

// documentLinkPointer underlines the document link or navigable symbol under a pointer held with
// the link modifier, and opens a document link on a modifier click. It reports handled only for a
// click that opened a document link; a hover never takes the pointer from the editor.
func (a *App) documentLinkPointer(event gfx.PointerEvent, p *project, d *document, view *editorview.View) (gfx.EventResult, bool) {
	if d == nil || view == nil {
		return gfx.EventResult{}, false
	}
	switch event.Kind {
	case gfx.PointerMove:
		if !linkModifierHeld(event.Modifiers) || view.IsComposing() {
			return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
		}
		if view == d.view {
			if link, ok := d.view.LinkAt(event.X, event.Y); ok {
				return gfx.EventResult{Repaint: a.applyHoveredLink(view, &link)}, false
			}
		}
		if link, ok := a.navigableSymbolLinkAt(p, d, view, event.X, event.Y); ok {
			return gfx.EventResult{Repaint: a.applyHoveredLink(view, &link)}, false
		}
		return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
	case gfx.PointerExit:
		return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
	case gfx.PointerDown:
		if event.Button == gfx.PointerButtonPrimary && linkModifierHeld(event.Modifiers) && view == d.view {
			if link, ok := d.view.LinkAt(event.X, event.Y); ok && link.ID >= 0 && link.ID < len(d.links) {
				a.clearHoveredLink()
				a.openDocumentLink(d, d.links[link.ID])
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
		return gfx.EventResult{Repaint: a.clearHoveredLink()}, false
	}
	return gfx.EventResult{}, false
}

// applyHoveredLink sets the hovered link underline on view, clearing any previous view first,
// and reports whether any view's underline changed.
func (a *App) applyHoveredLink(view *editorview.View, link *editorview.Link) bool {
	changed := false
	if a.linkHover.view != nil && a.linkHover.view != view {
		if a.linkHover.view.SetHoveredLink(nil) {
			changed = true
		}
		a.linkHover.view = nil
	}
	if view == nil {
		if changed {
			a.invalidator.Invalidate()
		}
		return changed
	}
	if link == nil {
		return a.clearHoveredLink() || changed
	}
	a.linkHover.view = view
	if view.SetHoveredLink(link) {
		changed = true
	}
	if changed {
		a.invalidator.Invalidate()
	}
	return changed
}

// clearHoveredLink removes any active hovered link or symbol underline and reports whether it changed.
func (a *App) clearHoveredLink() bool {
	if a.linkHover.view == nil {
		return false
	}
	changed := a.linkHover.view.SetHoveredLink(nil)
	if changed {
		a.invalidator.Invalidate()
	}
	a.linkHover.view = nil
	return changed
}

func (a *App) isLinkHoverTarget(id gfx.ID) bool {
	if _, d := a.pluginSemanticHit(id); d != nil {
		return true
	}
	t, _, _ := a.diffEditorHit(id)
	return t != nil
}

// trackLinkHoverPointer clears any hovered link underline when the pointer moves onto a
// non-editor element or leaves the window, and reports whether any underline changed.
func (a *App) trackLinkHoverPointer(event gfx.PointerEvent) bool {
	switch event.Kind {
	case gfx.PointerMove:
		if !a.isLinkHoverTarget(event.Target) {
			return a.clearHoveredLink()
		}
	case gfx.PointerExit:
		return a.clearHoveredLink()
	}
	return false
}

func (a *App) canNavigateSymbol(p *project, d *document) bool {
	if a.plugins == nil || p == nil || d == nil || a.project != p {
		return false
	}
	if _, ok := a.semanticServer(d); ok {
		return true
	}
	return !d.virtual && d.path != "" && a.plugins.HasDefinitionProvider(p.root, d.path, d.languageID)
}

func (a *App) navigableSymbolLinkAt(p *project, d *document, view *editorview.View, x, y float32) (editorview.Link, bool) {
	if !a.canNavigateSymbol(p, d) {
		return editorview.Link{}, false
	}
	if _, _, _, hit := view.LineIconAt(x, y); hit {
		return editorview.Link{}, false
	}
	line, column, ok := view.CharAt(x, y)
	if !ok {
		return editorview.Link{}, false
	}
	link, tokens, ok := symbolLinkInView(view, a.linkHover.tokens[:0], line, column, x, y)
	a.linkHover.tokens = tokens
	return link, ok
}

func symbolLinkInView(view *editorview.View, scratch []syntax.Token, line, column int, x, y float32) (editorview.Link, []syntax.Token, bool) {
	text := view.TextSnapshot()
	if line < 0 || line >= text.LineCount() {
		return editorview.Link{}, scratch, false
	}
	start, end, ok := navigableWordSpan(text.Line(line), column)
	if !ok {
		return editorview.Link{}, scratch, false
	}
	byteOffset, ok := view.ByteOffset(line, column)
	if !ok {
		return editorview.Link{}, scratch, false
	}
	colBytes := byteOffset - text.LineStart(line)
	tokens := view.SyntaxLine(scratch, line)
	if isNonNavigableToken(tokens, colBytes) {
		return editorview.Link{}, tokens, false
	}
	return editorview.Link{ID: -1, StartLine: line, StartColumn: start, EndLine: line, EndColumn: end}, tokens, true
}

func navigableWordSpan(text string, column int) (int, int, bool) {
	offset, start := 0, -1
	var first rune
	for _, r := range text {
		if isHoverWordRune(r) {
			if start < 0 {
				start = offset
				first = r
			}
		} else if start >= 0 {
			if start <= column && column < offset {
				return start, offset, !unicode.IsDigit(first)
			}
			start = -1
		}
		offset++
		if r >= 0x10000 {
			offset++
		}
	}
	if start >= 0 && start <= column && column < offset {
		return start, offset, !unicode.IsDigit(first)
	}
	return 0, 0, false
}

func isNonNavigableToken(tokens []syntax.Token, colBytes int) bool {
	var name syntax.Name
	for _, tok := range tokens {
		if int(tok.Start) > colBytes {
			break
		}
		name = tok.Name
	}
	if name == 0 {
		return false
	}
	s := name.String()
	return s == "comment" || strings.HasPrefix(s, "comment.") ||
		s == "string" || strings.HasPrefix(s, "string.") ||
		s == "regexp" || strings.HasPrefix(s, "regexp.")
}

// linkModifierHeld is the modifier that asks for a link: Command on macOS, Control elsewhere.
func linkModifierHeld(modifiers gfx.Modifiers) bool {
	modifier := gfx.ModifierControl
	if runtime.GOOS == "darwin" {
		modifier = gfx.ModifierMeta
	}
	return modifiers&modifier != 0
}

func linkModifierKey(key gfx.Key) bool {
	if runtime.GOOS == "darwin" {
		return key == gfx.KeyMetaLeft || key == gfx.KeyMetaRight
	}
	return key == gfx.KeyControlLeft || key == gfx.KeyControlRight
}

// openDocumentLink follows one link: a file:// target opens in the editor, and http, https or mailto
// go to the system. Any other scheme is not followed. Core resolves a file target's path off the
// window thread, because the host keeps no file URI rule of its own.
func (a *App) openDocumentLink(d *document, link pluginservice.EditorLink) {
	target, err := url.Parse(link.Target)
	if err != nil {
		return
	}
	switch strings.ToLower(target.Scheme) {
	case "file":
		p := a.project
		if p == nil {
			return
		}
		a.performed("editor.documentLink.open", surfaceButton)
		sourceLanguageID := d.languageID
		a.semantics.navGen++
		gen := a.semantics.navGen
		a.background(p, documentPathTimeout, func(ctx context.Context) func(*App) {
			paths, err := a.documentPaths(ctx, []string{link.Target})
			return func(a *App) {
				if a.semantics.navGen != gen {
					return
				}
				if err != nil {
					a.backgroundFailed("document_link_open", err)
					return
				}
				if len(paths) == 0 || paths[0] == "" {
					return
				}
				a.openNavigationTargetWith(core.PluginSemanticLocation{URI: link.Target, FilePath: paths[0]}, sourceLanguageID, false)
			}
		})
	case "http", "https", "mailto":
		a.performed("editor.documentLink.open", surfaceButton)
		if err := app.OpenURL(link.Target); err != nil {
			a.notify(i18n.SharedFormat(a.language(), "desktop.editor.linkOpenFailed", map[string]string{"reason": err.Error()}))
		}
	}
}

// Links from the language server. A server that declares documentLinks is asked for them when the
// text has settled, as the folding ranges are; an answer for a text that changed since is dropped.
// The plugin providers' links (collectEditorActions) join them, and the editor shows both.

const (
	// pluginSemanticDocumentLinks is the operation, featureDocumentLinks the feature a server
	// declares for it, and pluginMethodDocumentLinks the method Core reports the answer under.
	pluginSemanticDocumentLinks = "documentLinks"
	featureDocumentLinks        = "documentLinks"
	pluginMethodDocumentLinks   = "textDocument/documentLink"
	// documentLinkDelay is how long the text stays unchanged before the links are asked for.
	documentLinkDelay = 500 * time.Millisecond
)

// documentServerLinks is a document's language-server link requests and their answer.
type documentServerLinks struct {
	// revision is the text the links were last asked for; links is the answer for it.
	revision int
	links    []pluginservice.EditorLink
	pending  *semanticPending
	// changedAt is when the text was first seen at its current revision.
	changedAt time.Time
	seen      int
}

// linkSync asks for a shown document's server links when its text has settled since they were last
// asked for, or when its language server became able to answer.
func (a *App) linkSync(p *project, d *document) {
	s := &d.serverLinks
	if a.editorRequestWaiting(s.pending) {
		return
	}
	s.pending = nil
	revision := d.view.Revision()
	now := a.now()
	if s.seen != revision {
		s.seen, s.changedAt = revision, now
	}
	server, offered := a.editorServer(d, featureDocumentLinks)
	if server == nil || !offered || d.virtual || !a.semanticDocumentReady(d) || s.revision == revision {
		return
	}
	if s.revision >= 0 {
		if wait := s.changedAt.Add(documentLinkDelay).Sub(now); wait > 0 {
			ui.Canvas().RequestFrameIn(wait)
			return
		}
	}
	s.revision = revision
	s.pending = a.submitEditorRequest(pluginSemanticDocumentLinks, p, d, server, core.PluginSemanticRequest{})
}

// applyServerDocumentLinks takes a server's documentLinks answer. A failed request or an answer for
// a text that has since changed leaves the links as they are.
func (a *App) applyServerDocumentLinks(pending *semanticPending, event core.BackendEvent, failed bool) {
	p, d := a.currentSemanticDocument(pending.documentID)
	if p != pending.project || d == nil || d.serverLinks.pending != pending {
		return
	}
	d.serverLinks.pending = nil
	if failed {
		d.serverLinks.links = nil
		a.refreshDocumentLinks(d)
		return
	}
	if d.view.Revision() != pending.revision {
		return
	}
	links, err := core.PluginServerDocumentLinks(event)
	if err != nil {
		a.backgroundFailed("server_document_links", err)
		return
	}
	converted := make([]pluginservice.EditorLink, 0, len(links))
	for _, link := range links {
		// A link without a target has nothing to open until it is resolved, so it is not shown.
		if link.Target == nil || *link.Target == "" {
			continue
		}
		converted = append(converted, pluginservice.EditorLink{
			StartLine: link.StartLine, StartColumn: link.StartColumn, EndLine: link.EndLine, EndColumn: link.EndColumn,
			Target: *link.Target, Tooltip: derefString(link.Tooltip),
		})
	}
	d.serverLinks.links = converted
	a.refreshDocumentLinks(d)
}

// refreshDocumentLinks shows the plugin providers' links and the server's together.
func (a *App) refreshDocumentLinks(d *document) {
	links := make([]pluginservice.EditorLink, 0, len(d.pluginLinks)+len(d.serverLinks.links))
	links = append(links, d.pluginLinks...)
	links = append(links, d.serverLinks.links...)
	d.links = links
	a.annotateDocumentLinks(d)
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
