package workbench

import "github.com/1lck/Lithe-IDEA/desktop/internal/core"

// This file holds the Git actions of the project tree's context menu (matrix id
// git-explorer-context-actions): staging a changed file and opening the Commit tool window
// in the same step, and opening the Commit tool window from a folder, which shows the
// repository the project's tree belongs to. The menu itself is declared in filetree_menu.go.

// stageFileChange dispatches staging to the file's checkout and optionally shows its Commit group.
func (a *App) stageFileChange(p *project, repoID, root string, change core.GitChange, showCommit bool) {
	if p.commit.busy || !change.CanToggleStaging {
		return
	}
	a.writeRepositoryStaging(p, repoID, root, stagesChange(change), change.StagingPaths())
	if showCommit {
		p.nested.focus = ""
		if !p.isOwnID(repoID) {
			p.nested.focus = repoID
		}
		a.showChanges()
	}
}
