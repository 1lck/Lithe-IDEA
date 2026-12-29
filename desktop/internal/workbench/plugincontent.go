package workbench

import (
	"context"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// Documents without a file: a plugin provides the text of a URI such as a class
// inside a jar, and the editor shows it read-only. The host keeps no copy of the
// text once the tab closes and asks the plugin again on reopening.

// contentOpenTimeout bounds asking the plugin and preparing the tab: the provider's
// own 30 second wait plus room to start its backend.
const contentOpenTimeout = 2 * time.Minute

var _ pluginservice.VirtualDocumentHost = pluginWorkbench{}

// Physical and virtual navigation share ownership of the visible source caret. The token stays on the native
// context; it is never part of the plugin protocol or a language-specific rule.
type contentOpenKey struct{}
type contentOpenRequest struct {
	project                   *project
	source                    *document
	origin                    *pluginservice.ToolWindow
	sourceGroup, sourceMember string
	revision, line, column    int
	rightSplit                bool
	anchorGroup               string
	cancel                    context.CancelFunc
}

// A reference or a Diff may be opened without a selected source document.
// Keep the original member in that case so another selection still cancels it.
func newContentOpenRequest(p *project, rightSplit bool, anchor string) *contentOpenRequest {
	r := &contentOpenRequest{project: p, rightSplit: rightSplit, anchorGroup: anchor, sourceGroup: p.docs.group}
	r.source = p.selectedDocument(r.sourceGroup)
	if r.source != nil {
		r.line, r.column = r.source.view.CaretUTF16()
		r.revision = r.source.view.Revision()
	} else if group := p.terms.bench.Group(r.sourceGroup); group != nil {
		r.sourceMember = group.Selected
	}
	return r
}

func (r *contentOpenRequest) current(a *App) bool {
	if r.project != a.project || r.project.ctx.Err() != nil {
		return false
	}
	if r.origin != nil {
		current := a.pluginToolWindow(r.origin.PluginID, r.origin.ID)
		return current != nil && sameToolWindow(r.origin, current)
	}
	if r.project.docs.group != r.sourceGroup {
		return false
	}
	if r.source == nil {
		group := r.project.terms.bench.Group(r.sourceGroup)
		return group == nil && r.sourceMember == "" || group != nil && group.Selected == r.sourceMember
	}
	if r.project.docs.find(r.source.id) != r.source || r.project.selectedDocument(r.sourceGroup) != r.source {
		return false
	}
	line, column := r.source.view.CaretUTF16()
	return r.source.view.Revision() == r.revision && line == r.line && column == r.column
}

func (a *App) cancelContentOpen() {
	if a.contentOpen != nil {
		a.contentOpen.cancel()
		a.contentOpen = nil
	}
}

func contentOpenAllowed(a *App, ctx context.Context) bool {
	request, _ := ctx.Value(contentOpenKey{}).(*contentOpenRequest)
	return request == nil || (a.contentOpen == request && request.current(a))
}

// servedByContentProvider reports whether a plugin serves the URI's scheme.
func (a *App) servedByContentProvider(uri string) bool {
	p := a.project
	return a.plugins != nil && p != nil && a.plugins.HasContentProvider(p.root, uri)
}

// openContentTargetWith asks the provider for a URI and shows the answer, placing or moving the
// opened document into the right split relative to anchor when rightSplit is set. A failure
// opens nothing and tells the user once.
func (a *App) openContentTargetWith(p *project, uri string, line, column int, rightSplit bool, anchor string) {
	a.openReadOnlyContent(p, nil, uri, line, column, rightSplit, anchor)
}

// Project activations have no source caret and can open the first tab.
// Reuse the same cancellation, editor and host error path as Go to Definition.
func (a *App) openReadOnlyContent(p *project, origin *pluginservice.ToolWindow, uri string, line, column int, rightSplit bool, anchor string) {
	a.cancelContentOpen()
	if a.plugins == nil {
		return
	}
	if d := p.docs.byPath(uri); origin == nil && d != nil {
		if rightSplit {
			a.openExistingDocumentInRightSplit(p, d, anchor)
		} else {
			a.selectDocument(p, d.id)
		}
		d.view.GoToNavigation(line, column, false)
		return
	}
	request := newContentOpenRequest(p, rightSplit, anchor)
	request.origin = origin
	if origin == nil && request.source == nil {
		return
	}
	readContext, cancel := context.WithCancel(context.Background())
	request.cancel = cancel
	a.contentOpen = request
	readContext = context.WithValue(readContext, contentOpenKey{}, request)
	a.background(p, contentOpenTimeout, func(ctx context.Context) func(*App) {
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		defer cancel()
		var err error
		if origin != nil {
			err = a.plugins.OpenProjectContent(readContext, p.root, origin.PluginID, uri)
		} else {
			err = a.plugins.OpenContentURI(readContext, p.root, uri, line, column)
		}
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			err = ctx.Err()
		}
		return func(a *App) {
			if a.contentOpen == request {
				a.contentOpen = nil
			}
			// log-exempt: 用户取消：放弃的导航不打开标签页。
			if err == nil || errors.Is(err, context.Canceled) {
				return
			}
			a.operationFailed("plugin_content", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.pluginHost.contentFailed", map[string]string{"uri": uri}))
		}
	})
}

// OpenVirtualDocument shows provider text in a read-only tab.
func (w pluginWorkbench) OpenVirtualDocument(ctx context.Context, root string, document pluginservice.VirtualDocument) error {
	registry, err := onWindow(w.app, ctx, func(a *App) (*syntax.Registry, error) {
		if !contentOpenAllowed(a, ctx) {
			return nil, context.Canceled
		}
		return a.syntaxRegistry(), nil
	})
	if err != nil {
		return err
	}
	// Laying the text out takes time in proportion to it, so it is done here and
	// the window thread only shows it. Grammar loading follows the same path as
	// disk documents and must also stay off the window thread.
	content := editorview.Prepare([]byte(document.Text))
	grammar := registry.SyntaxForPath(document.Name)
	languageID := ""
	if language, ok := registry.ForPath(document.Name); ok {
		languageID = language.ID
	}
	_, err = onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		if !contentOpenAllowed(a, ctx) {
			return struct{}{}, context.Canceled
		}
		p, err := a.projectAt(root)
		if err != nil {
			return struct{}{}, err
		}
		// The UI commit is synchronous. Clear the read owner before selecting
		// its destination, so ordinary focus cleanup cannot cancel this commit.
		rightSplit, anchorGroup := false, ""
		if request, _ := ctx.Value(contentOpenKey{}).(*contentOpenRequest); request != nil {
			rightSplit, anchorGroup = request.rightSplit, request.anchorGroup
			if a.contentOpen == request {
				a.contentOpen = nil
			}
		}
		if d := p.docs.byPath(document.URI); d != nil {
			if rightSplit {
				a.openExistingDocumentInRightSplit(p, d, anchorGroup)
			} else {
				a.selectDocument(p, d.id)
			}
			d.view.GoToNavigation(document.Line, document.Column, false)
			return struct{}{}, nil
		}
		a.placeDocumentWith(p, document.URI, document.Name, content, grammar, languageID, documentKind{virtual: true}, rightSplit, anchorGroup)
		if d := p.docs.byPath(document.URI); d != nil {
			d.view.GoToNavigation(document.Line, document.Column, false)
		}
		return struct{}{}, nil
	})
	return err
}
