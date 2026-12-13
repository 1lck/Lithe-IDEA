package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the Manage Remotes dialog: the list of remotes with the buttons that add,
// edit and remove one, and the form of each. The state and the actions are in git_remotes.go.

const (
	gitRemotesDialogWidth = 560
	gitRemotesListHeight  = 220
	gitRemoteRowHeight    = 30
	gitRemoteNameWidth    = 140
)

// drawGitRemotesDialog declares the list of remotes, or the form open over it.
func (a *App) drawGitRemotesDialog(p *project) {
	s := &p.remotes
	if s.form != gitRemoteNoForm {
		a.drawGitRemoteForm(p)
		return
	}
	lang := a.language()
	open := true
	spec := ui.ModalSpec{Description: i18n.Shared(lang, "desktop.gitRemotes.description"), Width: gitRemotesDialogWidth}
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.gitRemotes.title"), spec, func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			if len(s.repos) > 1 {
				previous := s.repo
				ui.Select(&s.repo, pullChoices(len(s.repos)), func(i int) string { return s.repos[i].name }).Label(a.text.Sync.Pull.Repository).FillWidth()
				if s.repo != previous {
					s.gen++
					s.root = s.repos[s.repo].root
					s.remotes, s.selected, s.loadErr, s.list = nil, 0, "", ui.ListState{}
					a.loadGitRemotes(p, "")
				}
			}
			_, picked := s.selectedRemote()
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(2).Children(func() {
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.add"), icons.Plus, false, s.loading) {
					ui.After(func() { a.openGitRemoteForm(p, gitRemoteAddForm) })
				}
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.edit"), icons.Pencil, false, s.loading || !picked) {
					ui.After(func() { a.openGitRemoteForm(p, gitRemoteEditForm) })
				}
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.remove"), icons.Minus, false, s.loading || !picked) {
					ui.After(func() { a.openGitRemoteForm(p, gitRemoteRemoveForm) })
				}
			})
			a.drawGitRemotesList(p)
			if s.loadErr != "" {
				ui.Paragraph(i18n.SharedFormat(lang, "desktop.gitRemotes.loadFailed", map[string]string{"reason": s.loadErr}), 3).
					FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
		})
	}, func() {
		if a.canManageGitTracking(p) {
			if ui.Button(i18n.Shared(lang, "desktop.git.branchTracking")).Outline().Disabled(s.loading).Clicked() {
				repoRoot := s.root
				ui.After(func() {
					a.closeGitRemotes(p)
					a.openGitTrackingAt(p, repoRoot, surfaceButton, "")
				})
			}
		}
		if ui.Button(i18n.Shared(lang, "desktop.gitRemotes.close")).Primary().Clicked() {
			ui.After(func() { a.closeGitRemotes(p) })
		}
	})
	if closed {
		ui.After(func() { a.closeGitRemotes(p) })
	}
}

// drawGitRemotesList declares the remotes, each with its URL under its name; a click selects
// one and a double click edits it. Each row is the remote's name, then its URL, as IDEA's
// table shows them.
func (a *App) drawGitRemotesList(p *project) {
	s, lang := &p.remotes, a.language()
	frame := ui.Column().FillWidth().Height(gitRemotesListHeight).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line)
	if len(s.remotes) == 0 {
		frame.Center().Children(func() {
			message := i18n.Shared(lang, "desktop.gitRemotes.empty")
			if s.loading {
				message = i18n.Shared(lang, "desktop.gitRemotes.loading")
			}
			a.gitEmpty(message)
		})
		return
	}
	frame.Children(func() {
		ui.List(&s.list, len(s.remotes), func(row ui.ListRow) {
			remote := s.remotes[row.Index]
			item := row.Element.FillWidth().Height(gitRemoteRowHeight).PadX(10).Gap(12).Radius(4).Items(ui.Center).
				Hover(ui.Look{}.Background(a.colors.Hover))
			if row.Index == s.selected {
				item = item.Background(a.colors.Active)
			}
			item.Children(func() {
				ui.Text(remote.Name).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Width(gitRemoteNameWidth).Shrink(0)
				ui.Text(remote.URL).Color(a.colors.Subtle).Ellipsis().Grow(1).Shrink(1)
			})
			index := row.Index
			if item.DoubleClicked() {
				ui.After(func() {
					s.selected = index
					a.openGitRemoteForm(p, gitRemoteEditForm)
				})
			} else if item.Clicked() {
				ui.After(func() { s.selected = index })
			}
		}).Scrollbars().Pad(4).Fill().Label(i18n.Shared(lang, "desktop.gitRemotes.title"))
	})
}

// drawGitRemoteForm declares the form open over the list: the name and URL of a remote being
// added or edited, or the confirmation that removes one.
func (a *App) drawGitRemoteForm(p *project) {
	s, lang := &p.remotes, a.language()
	cancel := i18n.Shared(lang, "desktop.git.cancel")
	ready := s.gitRemoteFormReady()
	open, submitted := true, false
	var title string
	spec := ui.ModalSpec{Width: gitRemotesDialogWidth, NoClose: s.running}
	var body func()
	confirmLabel, danger := i18n.Shared(lang, "ui.save"), false
	switch s.form {
	case gitRemoteRemoveForm:
		title = i18n.Shared(lang, "desktop.gitRemotes.removeTitle")
		spec.Description = i18n.Shared(lang, "desktop.gitRemotes.removeDescription")
		confirmLabel, danger = i18n.Shared(lang, "desktop.gitRemotes.remove"), true
		body = func() {
			ui.Column().FillWidth().Gap(2).Children(func() {
				ui.Text(s.target.Name).Weight(gfx.WeightMedium)
				ui.Text(s.target.URL).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().FillWidth()
			})
		}
	default:
		title = i18n.Shared(lang, "desktop.gitRemotes.addTitle")
		if s.form == gitRemoteEditForm {
			title = i18n.Shared(lang, "desktop.gitRemotes.editTitle")
		}
		body = func() {
			name, url := i18n.Shared(lang, "desktop.gitRemotes.name"), i18n.Shared(lang, "desktop.gitRemotes.url")
			a.gitRemoteFieldLabel(name)
			nameField := ui.TextField(&s.name, name, name).FillWidth().Disabled(s.running)
			if s.form == gitRemoteEditForm {
				nameField = nameField.AutoFocus()
			}
			if nameField.Submitted() {
				submitted = true
			}
			a.gitRemoteFieldLabel(url)
			urlField := ui.TextField(&s.url, url, i18n.Shared(lang, "desktop.gitRemotes.urlPlaceholder")).FillWidth().Disabled(s.running)
			if s.form == gitRemoteAddForm {
				urlField = urlField.AutoFocus()
			}
			if urlField.Submitted() {
				submitted = true
			}
		}
	}
	closed := ui.Modal(&open, title, spec, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			body()
			if s.formErr != "" {
				ui.Paragraph(s.formErr, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(cancel).Outline().Disabled(s.running).Clicked() {
			ui.After(func() { a.closeGitRemoteForm(p) })
		}
		// The button is declared here, in the footer, so it is laid out there.
		confirm := ui.Button(confirmLabel)
		if danger {
			confirm = confirm.Danger()
		} else {
			confirm = confirm.Primary()
		}
		if confirm.Disabled(!ready).Clicked() {
			ui.After(func() { a.submitGitRemoteForm(p) })
		}
	})
	if submitted && ready {
		ui.After(func() { a.submitGitRemoteForm(p) })
	}
	if closed {
		ui.After(func() { a.closeGitRemoteForm(p) })
	}
}

// gitRemoteFieldLabel declares the visible label over a field of the remote form, which keeps
// telling the name from the URL once both are filled.
func (a *App) gitRemoteFieldLabel(label string) {
	ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
}
