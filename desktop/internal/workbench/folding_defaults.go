package workbench

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// Default folding: when a document first gets folding ranges from its language server or a
// plugin, the categories chosen in the editor preferences (imports, methods, nested types, types
// inside methods) collapse once. Core picks the ranges from the LSP range kinds and the document
// symbols (editor.folding.defaultCollapsed); the host gathers them, names the caret lines that
// must stay shown and collapses Core's answer. Ranges worked out from indentation carry no kinds
// and start nothing. It never runs again for the document, so a range the user opened stays open
// through edits and later answers, and it is skipped once the user has edited the text.

const (
	// pluginSemanticDefaultFoldSymbols is the documentSymbols request default folding makes when
	// the Structure tool window holds no symbols for the text; its answer goes to
	// applyDefaultFoldSymbols.
	pluginSemanticDefaultFoldSymbols = "defaultFoldSymbols"
	// defaultFoldSymbolsTimeout bounds the wait for the symbols. Submitting the request is
	// bounded by semanticStartTimeout but nothing bounds the answer; past this wait the request
	// is cancelled and only the import ranges are considered, as without symbols.
	defaultFoldSymbolsTimeout = 10 * time.Second
	// defaultFoldOperation names a failure of default folding in the log.
	defaultFoldOperation = "editor_default_folding"
)

// defaultFoldPhase is how far a document's default folding has gone.
type defaultFoldPhase uint8

const (
	// defaultFoldWaiting: no language server or plugin ranges yet.
	defaultFoldWaiting defaultFoldPhase = iota
	// defaultFoldRunning: the symbols or Core's answer are on their way.
	defaultFoldRunning
	// defaultFoldDone: applied or skipped, never again for this document.
	defaultFoldDone
)

// defaultFolds is a document's default folding.
type defaultFolds struct {
	phase defaultFoldPhase
	// opened is the view's revision when the document opened; a later revision means the text
	// was edited and default folding is skipped.
	opened int
	// prefs are the choices in force when the document opened.
	prefs core.DefaultFoldingPreferences
	// ranges are the ranges the run started with, held only until Core is asked.
	ranges []core.FoldingRange
	// pending is the symbols request under way and wait the timer that gives up on it.
	pending *semanticPending
	wait    *time.Timer
	// cancel stops Core's work.
	cancel context.CancelFunc
}

// defaultFoldsState is the App's part of default folding.
type defaultFoldsState struct {
	// symbolsWait overrides defaultFoldSymbolsTimeout for tests.
	symbolsWait time.Duration
}

type defaultFoldKernel interface {
	DefaultCollapsedFolds(context.Context, core.DefaultFoldingRequest) ([]core.DefaultFold, error)
}

// stop ends the run: nothing it waits for is applied any more.
func (df *defaultFolds) stop(a *App) {
	df.phase, df.ranges = defaultFoldDone, nil
	if df.wait != nil {
		df.wait.Stop()
		df.wait = nil
	}
	if df.pending != nil {
		a.cancelSemantic(df.pending)
		df.pending = nil
	}
	if df.cancel != nil {
		df.cancel()
		df.cancel = nil
	}
}

// release cancels all of a closing document's folding work.
func (f *documentFolds) release(a *App) {
	f.reset(a)
	f.defaults.stop(a)
}

// startDefaultFolds runs the default folding of d with the first ranges its language server or a
// plugin gave for revision, which the view still shows.
func (a *App) startDefaultFolds(p *project, d *document, ranges []core.FoldingRange, revision int) {
	df := &d.folds.defaults
	// An empty answer may come before the server has read the file: wait for ranges.
	if df.phase != defaultFoldWaiting || len(ranges) == 0 {
		return
	}
	prefs := df.prefs
	_, supported := a.kernel.(defaultFoldKernel)
	if !supported || d.virtual || d.tabless || revision != df.opened || !prefs.Any() {
		df.stop(a)
		return
	}
	df.phase, df.ranges = defaultFoldRunning, ranges
	if !prefs.WantsSymbols() {
		a.finishDefaultFolds(p, d, nil)
		return
	}
	// The Structure tool window's symbols serve when they describe this very text.
	if outline := &a.editor.outline; outline.project == p && outline.documentID == d.id && outline.loaded &&
		outline.revision == revision {
		a.finishDefaultFolds(p, d, outline.symbols)
		return
	}
	server, offered := a.editorServer(d, featureDocumentSymbols)
	if !offered || server == nil || !a.semanticDocumentReady(d) {
		a.finishDefaultFolds(p, d, nil)
		return
	}
	pending := a.submitEditorRequest(pluginSemanticDefaultFoldSymbols, p, d, server, core.PluginSemanticRequest{})
	df.pending = pending
	wait := a.editor.defaultFolds.symbolsWait
	if wait <= 0 {
		wait = defaultFoldSymbolsTimeout
	}
	df.wait = time.AfterFunc(wait, func() {
		a.post(func(a *App) {
			if df.pending != pending {
				return
			}
			a.backgroundFailed(defaultFoldOperation, context.DeadlineExceeded)
			a.cancelSemantic(pending)
			a.applyDefaultFoldSymbols(pending, core.BackendEvent{}, true)
		})
	})
}

// applyDefaultFoldSymbols takes the answer of a default folding's symbols request. Without
// symbols, failed or timed out, the run goes on with the import ranges alone; the semantic
// request already logged a failed answer.
func (a *App) applyDefaultFoldSymbols(pending *semanticPending, event core.BackendEvent, failed bool) {
	p, d := a.currentSemanticDocument(pending.documentID)
	if p != pending.project || d == nil || d.folds.defaults.pending != pending {
		return
	}
	df := &d.folds.defaults
	df.pending = nil
	if df.wait != nil {
		df.wait.Stop()
		df.wait = nil
	}
	var symbols []core.DocumentSymbol
	if !failed {
		var err error
		if symbols, err = core.PluginDocumentSymbols(event); err != nil {
			a.backgroundFailed(defaultFoldOperation, err)
		}
	}
	a.finishDefaultFolds(p, d, symbols)
}

// finishDefaultFolds asks Core which ranges to collapse and collapses them, unless the text
// changed meanwhile.
func (a *App) finishDefaultFolds(p *project, d *document, symbols []core.DocumentSymbol) {
	df := &d.folds.defaults
	kernel, ok := a.kernel.(defaultFoldKernel)
	revision := d.view.Revision()
	if !ok || revision != df.opened {
		df.stop(a)
		return
	}
	request := core.DefaultFoldingRequest{
		Ranges:       df.ranges,
		Symbols:      symbols,
		Preferences:  df.prefs,
		VisibleLines: d.view.CaretLines(),
	}
	df.ranges = nil
	df.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		folds, err := kernel.DefaultCollapsedFolds(ctx, request)
		return func(a *App) {
			if p.docs.find(d.id) != d || df.phase != defaultFoldRunning {
				return
			}
			df.cancel = nil
			df.stop(a)
			if err != nil {
				a.backgroundFailed(defaultFoldOperation, err)
				return
			}
			if d.view.Revision() != revision || len(folds) == 0 {
				return
			}
			ranges := make([]editorview.FoldRange, len(folds))
			for i, fold := range folds {
				ranges[i] = editorview.FoldRange{StartLine: fold.StartLine, EndLine: fold.EndLine}
			}
			if d.view.CollapseFolds(ranges) {
				a.invalidator.Invalidate()
			}
		}
	})
}
