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
				prev := pull.repo
				ui.Select(&pull.repo, pullChoices(len(pull.repos)), func(i int) string { return pull.repos[i].name }).Label(t.Repository).FillWidth()
				if pull.repo != prev {
					pull.preselectUpstream(pull.repos[pull.repo].root)
				}
			}
			remotes := pull.pickedRemotes()
			if len(remotes) == 0 {
				ui.Paragraph(t.NoRemote, 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
			prevRemote := pull.remote
			ui.Select(&pull.remote, pullChoices(len(remotes)), func(i int) string { return remotes[i].Name }).Label(t.Remote).FillWidth()
			if pull.remote != prevRemote {
				// A new remote has a different list. Its first entry is not a user choice.
				pull.branch = -1
			}
			branches := pull.pickedBranches()
			if len(remotes) > 0 && len(branches) == 0 {
				ui.Paragraph(t.NoBranch, 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
			ui.Select(&pull.branch, pullChoices(len(branches)), func(i int) string { return branches[i].ShortName }).Label(t.RemoteBranch).Placeholder(t.RemoteBranch).FillWidth()
			strategies := []string{t.Merge, t.Rebase, t.FastForward}
			ui.Select(&pull.strategy, pullChoices(len(strategies)), func(i int) string { return strategies[i] }).Label(t.Strategy).FillWidth()
		})
	}, func() {
		if ui.Button(a.text.Branch.Cancel).Outline().Clicked() {
			ui.After(func() { s.dialog = syncDialogNone })
		}
		_, _, _, picked := pull.selection()
		if ui.Button(t.Button).Primary().Disabled(!picked || s.busy).Clicked() {
			ui.After(func() { a.submitPull(p) })
		}
	})
}
