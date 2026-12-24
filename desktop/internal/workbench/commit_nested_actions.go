package workbench

import (
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// A nested row must never enter the project's path-only ChangeList selection.
// The same Git path can be present in every repository in the list.
type nestedCommitFile struct {
	repoID, path string
}

func (a *App) openNestedChange(p *project, id string, change core.GitChange, surface actionSurface) {
	if strings.HasSuffix(change.Path, "/") {
		return
	}
	source := &fileMenuDiffSource{repoID: id, session: p.nested.discoveredSession, root: p.rootOf(id)}
	if source.root == "" || p.isOwnID(id) || !source.current(p, source.root) {
		return
	}
	// Use the same repository-scoped navigation and rollback restrictions as
	// the project tree. The Commit tree order is for the own checkout only.
	a.openWorkingDiff(p, source.root, change, diffFileChanges(p.changesOf(id)),
		diffOrigin{fileMenu: source, hideRollback: true}, surface)
}

// Only offer actions that can target a nested checkout. In particular, the
// project's rollback, ChangeList and untracked directory dialogs use its root.
func (a *App) nestedChangeMenuItems(p *project, id string, change core.GitChange) func(*ui.MenuItems) {
	return func(menu *ui.MenuItems) {
		repo, ok := p.nested.repo(id)
		session, trusted := p.gitSession()
		lang := a.language()
		if !ok || repo.err != nil || !trusted || session != p.nested.discoveredSession {
			// The popup may already be open when the repository becomes unavailable.
			menu.Item(i18n.Shared(lang, "native.unavailable")).Disabled(true)
			return
		}
		menu.WidthRange(220, 320)
		full := filepath.Join(repo.root, filepath.FromSlash(change.Path))
		if !strings.HasSuffix(change.Path, "/") {
			if !strings.ContainsRune(change.Status, 'D') && menu.Item(i18n.Shared(lang, "desktop.files.open")).Clicked() {
				ui.After(func() {
					a.performed("git.change.open", surfaceContextMenu)
					a.openFile(p, full)
				})
			}
			if _, review := a.reviewKernel(); review && menu.Item(i18n.Shared(lang, "git.showDiff")).Clicked() {
				ui.After(func() { a.openNestedChange(p, id, change, surfaceContextMenu) })
			}
			menu.Separator()
		}
		if _, review := a.reviewKernel(); review && menu.Item(i18n.Shared(lang, "vcs.commitFiles.commitFiles")).Icon(a.actionIcon(actionicons.Commit)).Disabled(!canOfferPrepareNestedCommitSelection(p, change)).Clicked() {
			target := *repo
			ui.After(func() { a.prepareCommitSelection(p, target.root, []core.GitChange{change}, true, surfaceContextMenu) })
		}
		if menu.Item(a.changeStagingLabel(change)).Disabled(p.commit.busy || !change.CanToggleStaging).Clicked() {
			target := *repo
			ui.After(func() { a.stageNestedChange(p, target, change) })
		}
		a.copyPathMenu(menu, full, true, "git.change")
	}
}
