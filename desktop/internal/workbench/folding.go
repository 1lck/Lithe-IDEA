package workbench

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

// Code folding of the editor: the ranges come from the document's language server when it offers
// foldingRange (Core's foldingRanges operation), then a matching plugin provider, then indentation. Every file
// folds. They are asked for again a moment after the text stops changing; an answer for a text
// that changed since is dropped, since the view has already moved the ranges it holds.

const (
	// pluginSemanticFoldingRanges is the operation, and featureFoldingRanges the feature a server
	// declares for it.
	pluginSemanticFoldingRanges = "foldingRanges"
	featureFoldingRanges        = "foldingRanges"
	// foldDelay is how long the text stays unchanged before the ranges are asked for again.
	foldDelay = 500 * time.Millisecond
	// foldIndentLimit is the largest text whose ranges are worked out from indentation.
	foldIndentLimit = 4 << 20
	// foldTabWidth is the columns a tab stands for when indentation is measured.
	foldTabWidth = 4
)

// foldSource is where a document's ranges came from.
type foldSource int

const (
	foldNone foldSource = iota
	foldIndent
	foldProvider
	foldServer
)

// documentFolds is a document's folding requests.
type documentFolds struct {
	// revision and source identify the last routing decision, including an empty or failed answer.
	revision int
	source   foldSource
	server   *pluginServer
	// pending tracks the server call, cancel the background provider or indentation work.
	pending    *semanticPending
	cancel     context.CancelFunc
	generation uint64
	// changedAt is when the text was first seen at its current revision.
	changedAt time.Time
	seen      int
	// defaults is the document's default folding (folding_defaults.go).
	defaults defaultFolds
}

// setupFolding gives a new document's view its gutter arrows and keeps the default-folding
// choices in force when it opened: a later preference change leaves an open document as it is,
// even when its first ranges arrive afterwards.
func setupFolding(d *document, prefs core.EditorPreferences) {
	d.view.SetFoldIcons(icons.ChevronDown, icons.ChevronRight)
	d.folds.revision = -1
	d.folds.defaults.opened = d.view.Revision()
	d.folds.defaults.prefs = core.DefaultFoldingPreferencesOf(prefs)
}

// foldSync asks for a shown document's ranges when its text has settled since they were last
// asked for, or when its language server became able to answer.
func (a *App) foldSync(c ui.C, p *project, d *document) {
	f := &d.folds
	revision := d.view.Revision()
	now := a.now()
	if f.seen != revision {
		f.seen, f.changedAt = revision, now
	}
	source, server := a.foldSource(d)
	if f.revision == revision && f.source == source && f.server == server {
		return
	}
	if f.revision >= 0 && f.revision != revision {
		if wait := f.changedAt.Add(foldDelay).Sub(now); wait > 0 {
			c.Canvas().RequestFrameIn(wait)
			return
		}
	}
	f.reset(a)
	f.revision, f.source, f.server = revision, source, server
	switch source {
	case foldServer:
		f.pending = a.submitEditorRequest(pluginSemanticFoldingRanges, p, d, server, core.PluginSemanticRequest{})
	case foldProvider:
		// Registrations invalidate this decision. Resolve the selector once, outside the frame loop's fast path.
		if a.plugins.HasFoldingProvider(p.root, d.path, d.languageID) {
			a.foldFromProvider(p, d, revision)
			return
		}
		fallthrough
	default:
		a.foldFromIndent(p, d, revision)
	}
}

// foldSource selects the highest priority source that can be queried now.
func (a *App) foldSource(d *document) (foldSource, *pluginServer) {
	if d.virtual || d.path == "" || a.plugins == nil {
		return foldIndent, nil
	}
	if server, ok := a.semanticServer(d); ok {
		if !server.isReady() || !a.semanticDocumentReady(d) {
			return foldIndent, nil
		}
		if server.features[featureFoldingRanges] {
			return foldServer, server
		}
	} else if a.languageServerStarting(d.languageID) {
		return foldIndent, nil
	}
	return foldProvider, nil
}

func (f *documentFolds) reset(a *App) {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.pending != nil {
		a.cancelSemantic(f.pending)
		f.pending = nil
	}
	f.generation++
	f.revision = -1
}

func (a *App) foldFromProvider(p *project, d *document, revision int) {
	f := &d.folds
	generation, id, path, language, plugins := f.generation, documentPublicID(d), d.path, d.languageID, a.plugins
	f.cancel = a.background(p, 15*time.Second, func(ctx context.Context) func(*App) {
		ranges, err := plugins.PluginFoldingRanges(ctx, p.root, path, language, id, revision)
		return func(a *App) {
			source, _ := a.foldSource(d)
			if p.docs.find(d.id) != d || d.view.Revision() != revision || f.generation != generation || source != foldProvider {
				return
			}
			f.cancel = nil
			if err != nil {
				a.backgroundFailed("plugin_folding_ranges", err)
				a.foldFromIndent(p, d, revision)
				return
			}
			setDocumentFoldRanges(d, ranges)
			a.startDefaultFolds(p, d, ranges, revision)
		}
	})
}

// foldFromIndent works the ranges out from indentation in the background.
func (a *App) foldFromIndent(p *project, d *document, revision int) {
	f := &d.folds
	generation := f.generation
	text := d.view.TextSnapshot()
	if text.Len() > foldIndentLimit {
		d.view.SetFoldRanges(nil)
		return
	}
	f.cancel = a.background(p, 10*time.Second, func(context.Context) func(*App) {
		ranges := editorview.IndentFoldRanges(text.Bytes(), foldTabWidth)
		return func(a *App) {
			if f.generation == generation && p.docs.find(d.id) == d && d.view.Revision() == revision {
				f.cancel = nil
				d.view.SetFoldRanges(ranges)
			}
		}
	})
}

// applyFoldRanges handles a server answer. Failed requests keep indentation folding available.
func (a *App) applyFoldRanges(pending *semanticPending, event core.BackendEvent, failed bool) {
	p, d := a.currentSemanticDocument(pending.documentID)
	if p != pending.project || d == nil || d.folds.pending != pending {
		return
	}
	d.folds.pending = nil
	defer a.invalidator.Invalidate()
	if source, server := a.foldSource(d); d.view.Revision() != pending.revision || source != foldServer || server != pending.server {
		return
	}
	var ranges []core.FoldingRange
	var err error
	if !failed {
		ranges, err = core.PluginFoldingRanges(event)
	}
	if failed || err != nil {
		if err != nil {
			a.backgroundFailed("plugin_folding_ranges", err)
		}
		a.foldFromIndent(p, d, pending.revision)
		return
	}
	setDocumentFoldRanges(d, ranges)
	a.startDefaultFolds(p, d, ranges, pending.revision)
}

func setDocumentFoldRanges(d *document, ranges []core.FoldingRange) {
	folds := make([]editorview.FoldRange, 0, len(ranges))
	for _, r := range ranges {
		folds = append(folds, editorview.FoldRange{StartLine: r.StartLine, EndLine: r.EndLine})
	}
	d.view.SetFoldRanges(folds)
}

// foldCommand runs a folding action on the selected document.
func (a *App) foldCommand(d *document, action func(*editorview.View)) {
	if d == nil {
		return
	}
	action(d.view)
	a.invalidator.Invalidate()
}
