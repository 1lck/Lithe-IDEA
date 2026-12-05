package editorview

import (
	"context"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
)

// HighlightAnalysisRevision identifies the view's current bounded analysis request.
func (v *View) HighlightAnalysisRevision() uint64 { return v.hl.AnalysisRevision() }

// RainbowCandidates reads the editor's existing incremental grammar worker. Waiting and
// aggregation belong on a cancellable worker; this method never tokenizes a second time.
func (v *View) RainbowCandidates(ctx context.Context, text rope.Rope) (syntax.CandidateSnapshot, error) {
	return v.hl.Candidates(ctx, text)
}

// WaitColors blocks until the syntax colors the view asked for are ready, or ctx is done. It is
// for a consumer off the window thread that needs a frame with its colors, as a test that saves
// a picture of the view; the view itself paints the colors it has and is told of the rest.
func (v *View) WaitColors(ctx context.Context) error { return v.hl.Wait(ctx) }
