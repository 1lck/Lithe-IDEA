package workbench

import (
	"context"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Only lightweight path identities cross Core again when a page or collapse changes.
func (a *App) projectSearchPresentation(p *project) {
	a.projectSearchPresentationFor(p, p.search.currentMatches(), p.search.pendingMatches != nil)
}

func (a *App) projectSearchPresentationFor(p *project, matches []core.WorkspaceSearchMatch, replaceMatches bool) {
	s := &p.search
	s.presentationGeneration++
	presentationGen := s.presentationGeneration
	searchGen := s.generation
	paths := make([]string, len(matches))
	for i := range matches {
		paths[i] = matches[i].Path
	}
	var collapsed []string
	for path, value := range s.collapsed {
		if value {
			collapsed = append(collapsed, path)
		}
	}
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		projection, err := core.NewClient().SearchPresentation(ctx, paths, collapsed)
		return func(a *App) {
			if presentationGen != s.presentationGeneration || searchGen != s.generation {
				return
			}
			if err != nil {
				a.operationFailed("workspace_search_presentation", err)
				s.failed = true
				return
			}
			if replaceMatches {
				s.matches = matches
				s.pendingMatches = nil
			}
			s.presentation = projection
		}
	})
}
