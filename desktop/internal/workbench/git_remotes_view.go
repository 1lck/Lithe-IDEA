package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the Manage Remotes dialog: the list of remotes with the buttons that add,
// edit and remove one, and the form of each. The state and the actions are in git_remotes.go.

const (
	gitRemotesDialogWidth  = 560
	gitRemotesListHeight   = 220
	gitRemoteRowHeight     = 30
	gitRemoteNameWidth     = 140
	gitRemoteFormMaxHeight = 420
	// gitRemoteMaxURLs is the most URLs one list may hold, as Core allows.
	gitRemoteMaxURLs = 32
)

// drawGitRemotesDialog declares the list of remotes, or the form open over it.
func (a *App) drawGitRemotesDialog(p *project) {
	s := &p.remotes
	if s.form != gitRemoteNoForm {
		a.drawGitRemoteForm(p)
		return
	}
	lang := a.language()
	busy := s.loading || s.running
	open := true
	spec := ui.ModalSpec{Description: i18n.Shared(lang, "desktop.gitRemotes.description"), Width: gitRemotesDialogWidth}
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.gitRemotes.title"), spec, func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			if len(s.repos) > 1 {
				labelOf := func(i int) string { return s.repos[i].name }
				if busy {
					// Use a separate identity bound to a local copy so an open repository popup
					// closes immediately when loading or writing starts.
					shown := s.repo
					ui.Part("repo-disabled")
					ui.Select(&shown, pullChoices(len(s.repos)), labelOf).Label(a.text.Sync.Pull.Repository).FillWidth().Disabled(true)
				} else {
					repo := s.repo
					ui.Part("repo")
					ui.Select(&repo, pullChoices(len(s.repos)), labelOf).Label(a.text.Sync.Pull.Repository).FillWidth()
					if repo != s.repo {
						// Keyboard confirmation arrives on a normal repaint frame where ui.After is dropped.
						a.selectGitRemotesRepository(p, repo)
						// Refresh busy so Add and Branch Tracking reflect the synchronous load on this same frame.
						busy = s.loading || s.running
					}
				}
			}
			_, picked := s.selectedRemote()
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(2).Children(func() {
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.add"), icons.Plus, false, busy) && !busy {
					ui.After(func() { a.openGitRemoteForm(p, gitRemoteAddForm) })
				}
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.edit"), icons.Pencil, false, busy || !picked) && !busy {
					ui.After(func() { a.openGitRemoteForm(p, gitRemoteEditForm) })
				}
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.remove"), icons.Minus, false, busy || !picked) && !busy {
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
			if ui.Button(i18n.Shared(lang, "desktop.git.branchTracking")).Outline().Disabled(busy).Clicked() && !busy {
				repoRoot := s.root
				ui.After(func() {
					if s.loading || s.running {
						return
					}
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
	busy := s.loading || s.running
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
			if item.DoubleClicked() && !busy {
				ui.After(func() {
					if s.loading || s.running {
						return
					}
					s.selected = index
					a.openGitRemoteForm(p, gitRemoteEditForm)
				})
			} else if item.Clicked() && !busy {
				ui.After(func() {
					if !s.loading && !s.running {
						s.selected = index
					}
				})
			}
		}).Scrollbars().Pad(4).Fill().Label(i18n.Shared(lang, "desktop.gitRemotes.title"))
	})
}

// drawGitRemoteForm declares the form open over the list: the name and URL of a remote being
// added, the name, fetch URLs and push URLs of one being edited, or the confirmation that
// removes one.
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
			name := i18n.Shared(lang, "desktop.gitRemotes.name")
			a.gitRemoteFieldLabel(name)
			nameField := ui.TextField(&s.name, name, name).FillWidth().Disabled(s.running)
			if s.form == gitRemoteEditForm {
				nameField = nameField.AutoFocus()
			}
			if nameField.Submitted() {
				submitted = true
			}
			if s.form == gitRemoteAddForm {
				a.gitRemoteFieldLabel(i18n.Shared(lang, "desktop.gitRemotes.url"))
				if a.drawGitRemoteURLs(p, false) {
					submitted = true
				}
				return
			}
			a.gitRemoteSectionLabel(i18n.Shared(lang, "desktop.gitRemotes.fetchUrls"), i18n.Shared(lang, "desktop.gitRemotes.fetchUrlsHelp"))
			if a.drawGitRemoteURLs(p, false) {
				submitted = true
			}
			a.gitRemoteSectionLabel(i18n.Shared(lang, "desktop.gitRemotes.pushUrls"), i18n.Shared(lang, "desktop.gitRemotes.pushUrlsHelp"))
			if len(s.pushURLs) == 0 {
				ui.Text(i18n.Shared(lang, "desktop.gitRemotes.pushUrlsEmpty")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
			if a.drawGitRemoteURLs(p, true) {
				submitted = true
			}
			if !s.urlsEditable() {
				ui.Paragraph(i18n.Shared(lang, "desktop.gitRemotes.urlsOutside"), 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
			}
		}
	}
	closed := ui.Modal(&open, title, spec, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if s.form == gitRemoteRemoveForm {
				body()
			} else {
				ui.Scroll().Scrollbars().FillWidth().MaxHeight(gitRemoteFormMaxHeight).Children(func() {
					ui.Column().FillWidth().Gap(8).Children(body)
				})
			}
			if s.formErr != "" {
				ui.Paragraph(s.formErr, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(cancel).Outline().Disabled(s.running).Clicked() && !s.running {
			ui.After(func() { a.closeGitRemoteForm(p) })
		}
		// The button is declared here, in the footer, so it is laid out there.
		confirm := ui.Button(confirmLabel)
		if danger {
			confirm = confirm.Danger()
		} else {
			confirm = confirm.Primary()
		}
		if confirm.Disabled(!ready).Clicked() && ready {
			ui.After(func() { a.submitGitRemoteForm(p) })
		}
	})
	if submitted && ready {
		ui.After(func() { a.submitGitRemoteForm(p) })
	}
	if closed && !s.running {
		ui.After(func() { a.closeGitRemoteForm(p) })
	}
}

// drawGitRemoteURLs declares the fetch URL rows of the remote form, or its push URL rows when
// push is set: each a field with the button that tests its connection and, in the edit form,
// the buttons that move and remove it, then the button that adds a row. It reports whether
// Return was pressed in one of the fields.
func (a *App) drawGitRemoteURLs(p *project, push bool) (submitted bool) {
	s, lang := &p.remotes, a.language()
	rows, editing := s.urls, s.form == gitRemoteEditForm
	if push {
		rows = s.pushURLs
	}
	locked := s.running || !s.urlsEditable()
	url := i18n.Shared(lang, "desktop.gitRemotes.url")
	for index, row := range rows {
		ui.Key("url-" + strconv.Itoa(row.id))
		ui.Column().FillWidth().Gap(2).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(2).Children(func() {
				field := ui.TextField(&row.field, url, i18n.Shared(lang, "desktop.gitRemotes.urlPlaceholder")).Grow(1).Shrink(1).MinWidth(0).Disabled(locked)
				if s.form == gitRemoteAddForm {
					field = field.AutoFocus()
				}
				if field.Submitted() {
					submitted = true
				}
				empty := strings.TrimSpace(row.field.Text()) == ""
				testDisabled := empty || row.testing || s.running
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.test"), icons.Zap, false, testDisabled) && !testDisabled {
					ui.After(func() { a.testGitRemoteURL(p, row) })
				}
				if !editing {
					return
				}
				upDisabled := locked || index == 0
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.moveUp"), icons.ArrowUp, false, upDisabled) && !upDisabled {
					ui.After(func() { s.moveGitRemoteURL(push, index, -1) })
				}
				downDisabled := locked || index == len(rows)-1
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.moveDown"), icons.ArrowDown, false, downDisabled) && !downDisabled {
					ui.After(func() { s.moveGitRemoteURL(push, index, 1) })
				}
				// A remote keeps at least one fetch URL; its push URLs can all go.
				removeDisabled := locked || (!push && len(rows) == 1)
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitRemotes.removeUrl"), icons.Minus, false, removeDisabled) && !removeDisabled {
					ui.After(func() { s.moveGitRemoteURL(push, index, 0) })
				}
			})
			a.drawGitRemoteTest(row)
		})
	}
	if editing {
		label := i18n.Shared(lang, "desktop.gitRemotes.addUrl")
		if push {
			label = i18n.Shared(lang, "desktop.gitRemotes.addPushUrl")
		}
		addDisabled := locked || len(rows) >= gitRemoteMaxURLs
		if ui.Button(label).Icon(icons.Plus).Ghost().Small().Disabled(addDisabled).Clicked() && !addDisabled {
			ui.After(func() { s.addGitRemoteURL(push) })
		}
	}
	return submitted
}

// drawGitRemoteTest declares the last connection test of row under its field, while the field
// still holds the URL tested.
func (a *App) drawGitRemoteTest(row *gitRemoteURL) {
	lang := a.language()
	text, color := "", a.colors.Subtle
	switch {
	case row.testing:
		text = i18n.Shared(lang, "desktop.gitRemotes.testing")
	case !row.testShown():
		return
	case row.testErr != "":
		text, color = i18n.SharedFormat(lang, "desktop.gitRemotes.testFailed", map[string]string{"reason": row.testErr}), a.theme.Danger
	case row.result.Reachable:
		branches := 0
		if row.result.Branches != nil {
			branches = *row.result.Branches
		}
		if branches == 1 {
			text = i18n.Shared(lang, "desktop.gitRemotes.testReachableOne")
		} else {
			text = i18n.SharedFormat(lang, "desktop.gitRemotes.testReachable", map[string]string{"count": strconv.Itoa(branches)})
		}
		color = a.colors.Success
	default:
		reason := ""
		if row.result.Message != nil {
			reason = *row.result.Message
		}
		text, color = i18n.SharedFormat(lang, "desktop.gitRemotes.testUnreachable", map[string]string{"reason": reason}), a.theme.Danger
		if row.result.AuthenticationFailed {
			text = i18n.SharedFormat(lang, "desktop.gitRemotes.testAuthenticationFailed", map[string]string{"reason": reason})
		}
	}
	ui.Paragraph(text, 3).FontSize(a.theme.Metrics.FontSizeS).Color(color)
}

// gitRemoteSectionLabel declares the label over a URL list of the edit form, with an ⓘ whose
// hint says how Git uses the list.
func (a *App) gitRemoteSectionLabel(label, help string) {
	ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
		ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		ui.Button(i18n.Shared(a.language(), "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
			Tooltip(help).TooltipOn(ui.TooltipRight)
	})
}

// gitRemoteFieldLabel declares the visible label over a field of the remote form, which keeps
// telling the name from the URL once both are filled.
func (a *App) gitRemoteFieldLabel(label string) {
	ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
}
