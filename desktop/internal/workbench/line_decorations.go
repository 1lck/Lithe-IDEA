package workbench

import (
	"context"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// lineDecorationsState owns each open document's line backgrounds and gutter bars from plugins.
type lineDecorationsState struct {
	docs map[int]*documentLineDecorations
}

// documentLineDecorations is one document's pipeline. A keystroke only restarts the pause: the
// view keeps the bands it moved with the edit until the answer for the new text replaces them.
type documentLineDecorations struct {
	// provided is whether a provider serves the document at path in language. known is false until
	// it is looked up, and again when a provider registers or withdraws.
	path, language  string
	known, provided bool
	// timer starts the request once typing pauses, and cancel ends the request in flight.
	timer  *time.Timer
	cancel context.CancelFunc
	// generation counts the requests planned and revoked, so that a timer or an answer overtaken
	// by a newer edit, request or withdrawal changes nothing.
	generation uint64
}

// revoke stops the pending request and the one in flight.
func (s *documentLineDecorations) revoke() {
	s.generation++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// schedulePluginDecorations asks for the colors and the line decorations of the document's text
// after delay, replacing the requests already pending or running.
func (a *App) schedulePluginDecorations(p *project, d *document, delay time.Duration) {
	a.scheduleColorDecorations(p, d, delay)
	a.scheduleLineDecorations(p, d, delay)
}

// dropPluginDecorations revokes every decoration request of a document that closes.
func (a *App) dropPluginDecorations(d *document) {
	a.dropColorDecorations(d)
	a.dropLineDecorations(d)
}

func (a *App) scheduleLineDecorations(p *project, d *document, delay time.Duration) {
	if p == nil || d == nil || d.view == nil || a.project != p {
		return
	}
	docs := a.editor.lineDecorations.docs
	if docs == nil {
		docs = make(map[int]*documentLineDecorations)
		a.editor.lineDecorations.docs = docs
	}
	state := docs[d.id]
	if state == nil {
		state = &documentLineDecorations{}
		docs[d.id] = state
	}
	state.revoke()
	if !a.lineDecorationsServed(p, d, state) {
		a.clearLineDecorations(d)
		return
	}
	if delay <= 0 {
		a.requestLineDecorations(p, d, state)
		return
	}
	generation := state.generation
	state.timer = time.AfterFunc(delay, func() {
		a.post(func(a *App) {
			if a.currentLineDecorationsRequest(p, d, state, generation) {
				state.timer = nil
				a.requestLineDecorations(p, d, state)
			}
		})
	})
}

// lineDecorationsServed reports whether a provider serves the document as it is now. Providers
// are looked up once per path, language and change of the providers, not on every keystroke.
func (a *App) lineDecorationsServed(p *project, d *document, state *documentLineDecorations) bool {
	if d.virtual || d.view.TextSnapshot().Len() > pluginservice.DocumentSnapshotMaxBytes {
		return false
	}
	if !state.known || state.path != d.path || state.language != d.languageID {
		if state.path != d.path || state.language != d.languageID {
			a.clearLineDecorations(d) // They were chosen for another file or language.
		}
		state.path, state.language, state.known = d.path, d.languageID, true
		state.provided = a.plugins != nil && a.plugins.HasLineDecorationsProvider(p.root, d.path, d.languageID)
	}
	return state.provided
}

// requestLineDecorations asks the providers about the current text on a worker, which also
// prepares the answer for the document's view and the preview that mirrors it.
func (a *App) requestLineDecorations(p *project, d *document, state *documentLineDecorations) {
	generation, view, text, revision := state.generation, d.view, d.view.TextSnapshot(), d.view.Revision()
	preview := a.colorDecorationsPreview(d)
	plugins, root, path, language, id := a.plugins, p.root, d.path, d.languageID, documentPublicID(d)
	state.cancel = a.background(p, colorDecorationsTimeout, func(ctx context.Context) func(*App) {
		answer, err := plugins.PluginLineDecorations(ctx, root, path, language, id, revision)
		if errors.Is(ctx.Err(), context.Canceled) {
			// log-exempt: 用户取消：新的编辑、提供者变化、关闭文档会结束过期请求。
			return nil
		}
		prepared := editorview.PrepareLineDecorations(text, lineDecorations(answer.Backgrounds), lineDecorations(answer.Gutters))
		var mirrored editorview.PreparedLineDecorations
		if preview.view != nil {
			mirrored = prepared.CloneFor(preview.text)
		}
		return func(a *App) {
			if !a.finishLineDecorations(p, d, state, generation, view, revision, prepared, err) {
				return
			}
			if preview.view != nil && a.documentPreviewView(d) == preview.view && preview.view.Revision() == preview.revision {
				preview.view.SetPreparedLineDecorations(mirrored)
			}
		}
	})
}

func lineDecorations(answer []core.PluginLineDecoration) []editorview.LineDecoration {
	decorations := make([]editorview.LineDecoration, len(answer))
	for i, d := range answer {
		decorations[i] = editorview.LineDecoration(d)
	}
	return decorations
}

// finishLineDecorations applies an answer, and reports that it did, when it is still the
// document's latest request and the text is still the one it was computed for.
func (a *App) finishLineDecorations(p *project, d *document, state *documentLineDecorations, generation uint64, view *editorview.View, revision int, prepared editorview.PreparedLineDecorations, err error) bool {
	if !a.currentLineDecorationsRequest(p, d, state, generation) || view != d.view {
		return false
	}
	state.cancel = nil
	if view.Revision() != revision {
		return false
	}
	if err != nil {
		a.backgroundFailed("plugin_line_decorations", err)
	}
	return view.SetPreparedLineDecorations(prepared)
}

func (a *App) currentLineDecorationsRequest(p *project, d *document, state *documentLineDecorations, generation uint64) bool {
	return a.project == p && p.docs.find(d.id) == d && a.editor.lineDecorations.docs[d.id] == state && state.generation == generation
}

// lineProvidersChanged looks up the providers of every open document again and asks them. The
// bands on show stay until the answer, so a provider that registers again with new data does not
// make them flicker.
func (a *App) lineProvidersChanged(p *project) {
	for _, d := range p.docs.list {
		if state := a.editor.lineDecorations.docs[d.id]; state != nil {
			state.known = false
		}
		a.scheduleLineDecorations(p, d, 0)
	}
}

func (a *App) clearLineDecorations(d *document) {
	d.view.ClearLineDecorations()
	if preview := a.documentPreviewView(d); preview != nil {
		preview.ClearLineDecorations()
	}
}

func (a *App) dropLineDecorations(d *document) {
	if d == nil {
		return
	}
	if state := a.editor.lineDecorations.docs[d.id]; state != nil {
		state.revoke()
		delete(a.editor.lineDecorations.docs, d.id)
	}
	if d.view != nil {
		a.clearLineDecorations(d)
	}
}
