package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui"
)

// This file declares what the log tab's sync operations show: the status line of a running
// fetch or update, in the log page, and the dialogs they open, in the overlay page. The
// operations themselves are in gitsync.go.

// syncStatusHeight is the height of the status line under the log's filter bar.
const syncStatusHeight = 28

// syncProgressWidth is the width of the progress bar of the running operation's phase.
const syncProgressWidth = 120

// syncChoiceIndexes number the choices of the fetch dialog's selects, which hold an index
// into syncSubmoduleChoices and syncTagChoices.
var syncChoiceIndexes = []int{0, 1, 2, 3}

// syncProgressWords names the Git phase run is in, empty before Git has printed one.
func (a *App) syncProgressWords(run *syncRun) string {
	if !run.hasProgress {
		return ""
	}
	percent := -1
	if run.progress.Percent != nil {
		percent = *run.progress.Percent
	}
	return a.text.Sync.Progress(run.progress.Stage, percent)
}

// drawSyncStatus declares one line for each running fetch, update, pull or push, with its
// Cancel button. It declares nothing while no operation runs.
func (a *App) drawSyncStatus(p *project) {
	for _, run := range p.log.sync.runs {
		ui.Row().Height(syncStatusHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(8).Background(a.colors.Hover).Children(func() {
			ui.Text(run.label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis().Shrink(1)
			ui.Spacer()
			if words := a.syncProgressWords(run); words != "" {
				ui.Text(words).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1)
			}
			if run.hasProgress && run.progress.Percent != nil {
				ui.Progress(float32(*run.progress.Percent) / 100).Width(syncProgressWidth)
			}
			if ui.Button(a.text.Sync.Cancel).Outline().Clicked() {
				ui.After(func() { a.cancelSync(p, run) })
			}
		})
	}
}

// drawSyncDialog declares the dialog of the log tab's sync operations that is open.
func (a *App) drawSyncDialog(p *project) {
	switch p.log.sync.dialog {
	case syncDialogFetch:
		a.drawFetchDialog(p)
	case syncDialogDiverged:
		a.drawDivergedDialog(p)
	case syncDialogPull:
		a.drawPullDialog(p)
	case syncDialogPushRejected:
		a.drawPushRejectedDialog(p)
	}
}

// syncDialogOf shows one dialog of the sync operations with its words, and closes it when
// the user dismisses it.
func (a *App) syncDialogOf(p *project, title, description string, body, footer func()) {
	open := true
	if ui.Modal(&open, title, ui.ModalSpec{Description: description, Width: branchDialogWidth}, body, footer) {
		ui.After(func() { p.log.sync.closeDialog() })
	}
}

// drawFetchDialog declares the options of one fetch.
func (a *App) drawFetchDialog(p *project) {
	s, t := &p.log.sync, a.text.Sync
	busy := p.fetching()
	submitted := false
	ready := s.fetchReady() && !busy
	a.syncDialogOf(p, t.FetchTitle, t.FetchPrompt, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if s.settingsLoading {
				// No control is offered before the repository's own choices are known, so
				// nothing typed here can be overwritten by the answer.
				ui.Text(t.SettingsLoading).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
				return
			}
			ui.Paragraph(t.SettingsHint, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			if s.settingsNote != "" {
				ui.Paragraph(s.settingsNote, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
			}
			if s.tagBehavior != "" {
				ui.Text(s.tagBehavior).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
			all := !s.onlyRemote
			if ui.Checkbox(&all, t.AllRemotes).Disabled(busy).Clicked() && !busy {
				s.onlyRemote = !all
				s.fetchPlanErr = ""
			}
			if s.onlyRemote {
				field := ui.TextField(&s.remote, t.RemoteName, t.RemoteName).FillWidth().Disabled(busy)
				if !busy && field.Changed() {
					s.fetchPlanErr = ""
				}
				submitted = field.Submitted()
			}
			prune := !s.keepStale
			if ui.Checkbox(&prune, t.Prune).Disabled(busy).Clicked() && !busy {
				s.keepStale = !prune
				s.fetchPlanErr = ""
			}
			submodules := []string{t.Inherit, t.No, t.OnDemand, t.Yes}
			subChoice := s.submodules
			ui.Select(&subChoice, syncChoiceIndexes, func(i int) string { return submodules[i] }).Label(t.Submodules).FillWidth().Disabled(busy)
			if !busy && subChoice != s.submodules {
				s.submodules = subChoice
				s.fetchPlanErr = ""
			}
			tags := []string{t.Inherit, t.TagsAll, t.TagsNone, t.TagsPrune}
			tagChoice := s.tags
			ui.Select(&tagChoice, syncChoiceIndexes, func(i int) string { return tags[i] }).Label(t.Tags).FillWidth().Disabled(busy)
			if !busy && tagChoice != s.tags {
				s.tags = tagChoice
				s.fetchPlanErr = ""
			}
			if s.fetchPlanErr != "" {
				ui.Paragraph(s.fetchPlanErr, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(a.text.Branch.Cancel).Outline().Clicked() {
			ui.After(func() { s.closeDialog() })
		}
		if ui.Button(t.FetchButton).Primary().Disabled(!ready).Clicked() && ready {
			ui.After(func() { a.submitFetchOptions(p) })
		}
	})
	if submitted && ready {
		ui.After(func() { a.submitFetchOptions(p) })
	}
}

// drawDivergedDialog declares the choice between merging and rebasing a diverged branch.
func (a *App) drawDivergedDialog(p *project) {
	s, t := &p.log.sync, a.text.Sync
	busy := a.syncPulling(p, s.root, s.branch)
	pre := s.preflight
	a.syncDialogOf(p, t.DivergeTitle, t.DivergePrompt(s.branch, pre.Upstream, pre.Ahead, pre.Behind), nil, func() {
		if ui.Button(a.text.Branch.Cancel).Outline().Clicked() {
			ui.After(func() { s.closeDialog() })
		}
		if ui.Button(t.Merge).Outline().Disabled(busy).Clicked() && !busy {
			ui.After(func() { a.resolveDiverged(p, core.GitPullMerge) })
		}
		if ui.Button(t.Rebase).Primary().Disabled(busy).Clicked() && !busy {
			ui.After(func() { a.resolveDiverged(p, core.GitPullRebase) })
		}
	})
}
