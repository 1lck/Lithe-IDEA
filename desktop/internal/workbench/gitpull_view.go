package workbench

import "github.com/vivaui/viva/ui"

// This file declares the Pull dialog of the log tab (gitpull.go): the repository select when the
// project has nested repositories, the remote and its branch, and the strategy.

// pullChoices numbers the choices of a select of n options.
func pullChoices(n int) []int {
	choices := make([]int, n)
	for i := range choices {
		choices[i] = i
	}
	return choices
}

// drawPullDialog declares the Pull dialog. A change of repository or remote resets the picks
// below it, so the branch list always belongs to the remote shown above it.
func (a *App) drawPullDialog(p *project) {
	s := &p.log.sync
	pull, t := &s.pull, a.text.Sync.Pull
	a.syncDialogOf(p, t.Title, t.Prompt, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if pull.loading {
				ui.Text(t.Loading).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
				return
			}
			if pull.err != "" {
				ui.Paragraph(pull.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
			}
			if len(pull.repos) > 1 {
				repo := pull.repo
				ui.Select(&repo, pullChoices(len(pull.repos)), func(i int) string { return pull.repos[i].name }).Label(t.Repository).FillWidth()
				if repo != pull.repo {
					pull.repo = repo
					pull.preselectUpstream(pull.repos[pull.repo].root)
				}
			}
			remotes := pull.pickedRemotes()
			if len(remotes) == 0 {
				ui.Paragraph(t.NoRemote, 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
			remote := pull.remote
			ui.Select(&remote, pullChoices(len(remotes)), func(i int) string { return remotes[i].Name }).Label(t.Remote).FillWidth()
			if remote != pull.remote {
				pull.remote = remote
				// A new remote has a different list. Its first entry is not a user choice.
				pull.branch = -1
			}
			branches := pull.pickedBranches()
			if len(remotes) > 0 && len(branches) == 0 {
				ui.Paragraph(t.NoBranch, 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
			branch := pull.branch
			ui.Select(&branch, pullChoices(len(branches)), func(i int) string { return branches[i].ShortName }).Label(t.RemoteBranch).Placeholder(t.RemoteBranch).FillWidth()
			if branch != pull.branch {
				pull.branch = branch
			}
			strategies := []string{t.Merge, t.Rebase, t.FastForward}
			strategy := pull.strategy
			ui.Select(&strategy, pullChoices(len(strategies)), func(i int) string { return strategies[i] }).Label(t.Strategy).FillWidth()
			if strategy != pull.strategy {
				pull.strategy = strategy
			}
		})
	}, func() {
		if ui.Button(a.text.Branch.Cancel).Outline().Clicked() {
			ui.After(func() { s.closeDialog() })
		}
		// Only the same pull already running keeps this one from starting; Core queues it behind
		// anything else that changes the same checkout.
		repo, source, _, picked := pull.selection()
		ready := picked && !a.syncPulling(p, repo.root, source.ShortName)
		if ui.Button(t.Button).Primary().Disabled(!ready).Clicked() && ready {
			ui.After(func() { a.submitPull(p) })
		}
	})
}
