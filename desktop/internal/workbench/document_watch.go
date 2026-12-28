package workbench

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// A plugin follows an open document (lithe/host/documents/watch, plan API-28), such as the one its
// custom editor shows. A document changes in many ways, by typing, undo, a save, a reload from
// disk or another plugin's edit, and none of them reports to the watches: each turn of the window
// that may have changed one ends with a comparison of the few values a plugin is told.

// documentFollower is one watch of a document.
type documentFollower struct {
	d       *document
	seen    documentFacts
	changed func(*pluginservice.DocumentSummary)
}

// documentFacts are what a watch reports a change of.
type documentFacts struct {
	revision                     int
	dirty, readOnly              bool
	path, languageID, lineEnding string
}

func factsOf(d *document) documentFacts {
	return documentFacts{d.view.Revision(), d.dirty(), d.view.ReadOnly(), d.path, d.languageID, d.view.LineEnding()}
}

var _ pluginservice.DocumentWatchHost = pluginWorkbench{}

// WatchDocument calls changed on the window's thread. A project that closes takes its watches with
// it: the plugin's workspace ends then, and the watch with it.
func (w pluginWorkbench) WatchDocument(ctx context.Context, root, id string, changed func(*pluginservice.DocumentSummary)) (func(), error) {
	watch := &documentFollower{changed: changed}
	stop := func() {
		w.app.post(func(a *App) {
			if p := a.project; p != nil {
				p.docs.followers = slices.DeleteFunc(p.docs.followers, func(other *documentFollower) bool { return other == watch })
			}
		})
	}
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return struct{}{}, err
		}
		if watch.d = p.publicDocument(id); watch.d == nil {
			return struct{}{}, hostError(pluginservice.CodeNotFound, "The document is not open.")
		}
		watch.seen = factsOf(watch.d)
		p.docs.followers = append(p.docs.followers, watch)
		return struct{}{}, nil
	})
	if err != nil {
		// The request may have ended while the window took it.
		stop()
		return nil, err
	}
	return stop, nil
}

// reportDocuments tells the watches what changed in their documents.
func (a *App) reportDocuments() {
	p := a.project
	if p == nil || len(p.docs.followers) == 0 {
		return
	}
	p.docs.followers = slices.DeleteFunc(p.docs.followers, func(watch *documentFollower) bool {
		if p.docs.find(watch.d.id) != watch.d {
			watch.changed(nil)
			return true
		}
		if facts := factsOf(watch.d); facts != watch.seen {
			watch.seen = facts
			summary := summarize(p, watch.d)
			watch.changed(&summary)
		}
		return false
	})
}
