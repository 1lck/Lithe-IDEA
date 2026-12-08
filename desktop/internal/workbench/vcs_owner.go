package workbench

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type vcsOwnerKernel interface {
	VcsOwnerOf(context.Context, []string, []string, []string) ([]core.VcsFileOwner, error)
}

// locateVcsOwner selects the current file's working copy without host-side nesting
// rules. Every detected VCS and ambiguous directory participates in Core's answer,
// so a nested provider or an unmapped root cannot be claimed by an enclosing one.
func (a *App) locateVcsOwner(p *project, t vcsTarget) {
	kernel, ok := a.kernel.(vcsOwnerKernel)
	d := p.selectedDocument(p.docs.group)
	if !ok || a.project != p || d == nil || d.virtual || d.scratch || t.view.locating || !p.vcs.detected {
		return
	}
	a.performed("vcs.locateOwner", surfaceButton)
	if p.vcs.detection.Truncated {
		a.vcsOwnerMissing()
		return
	}
	documentPath := d.path
	path, inside := cleanRelativeSlash(p.root, d.path)
	if !inside {
		a.vcsOwnerMissing()
		return
	}
	var roots, ambiguous []string
	for _, root := range p.vcs.detection.Roots {
		roots = append(roots, root.ID)
	}
	for _, directory := range p.vcs.detection.Ambiguous {
		ambiguous = append(ambiguous, directory.ID)
	}
	generation, previousRoot := p.vcs.generation, t.view.root
	t.view.locating = true
	a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		owners, err := kernel.VcsOwnerOf(ctx, roots, ambiguous, []string{path})
		return func(a *App) {
			t.view.locating = false
			if p.vcs.generation != generation || p.vcs.views[t.id] != t.view || t.view.root != previousRoot || p.selectedDocument(p.docs.group) != d || d.path != documentPath {
				return
			}
			if err != nil {
				a.operationFailed("vcs_owner_of", err)
				a.notifyError(i18n.Shared(a.language(), "desktop.vcsOwner.failed"))
				return
			}
			if len(owners) != 1 || owners[0].Root == nil {
				a.vcsOwnerMissing()
				return
			}
			index := slices.IndexFunc(p.vcs.detection.Roots, func(root core.VcsRoot) bool { return root.ID == *owners[0].Root && root.Vcs == t.window.Vcs })
			if index < 0 {
				a.vcsOwnerMissing()
				return
			}
			root := p.vcs.detection.Roots[index]
			relative, err := filepath.Rel(root.Path, d.path)
			if err != nil {
				a.operationFailed("vcs_owner_of", err)
				a.notifyError(i18n.Shared(a.language(), "desktop.vcsOwner.failed"))
				return
			}
			t.view.root = root.ID
			t.view.rootView(root.ID).selected = filepath.ToSlash(relative)
		}
	})
}

func (a *App) vcsOwnerMissing() {
	a.operationRejected("vcs_owner_of", "no_owner_for_provider")
	a.notifyInfo(i18n.Shared(a.language(), "desktop.vcsOwner.unowned"))
}
