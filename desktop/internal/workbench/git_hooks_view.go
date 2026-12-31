package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the Git Hooks management modal: repository selector, resolved hooks
// directory and provenance, read-only banner when core.hooksPath or remote workspace applies,
// and the list of discovered hooks with status badges and enable/disable switches. State and
// actions live in git_hooks.go.

const (
	gitHooksDialogWidth = 760
	gitHooksListHeight  = 320
	gitHooksRowHeight   = 34
)

// drawGitHooksDialog declares the Git Hooks modal.
func (a *App) drawGitHooksDialog(p *project) {
	s, lang := &p.hooks, a.language()
	size := a.theme.Metrics.FontSizeS
	busy := s.busy()
	picked, hasPicked := s.selectedHook()
	open := true
	spec := ui.ModalSpec{
		Description: i18n.Shared(lang, "desktop.gitHooks.description"),
		Width:       gitHooksDialogWidth,
	}
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.gitHooks.title"), spec, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if len(s.repos) > 1 {
				labelOf := func(i int) string { return s.repos[i].name }
				if busy {
					shown := s.repo
					ui.Part("repo-disabled")
					ui.Select(&shown, pullChoices(len(s.repos)), labelOf).Label(a.text.Sync.Pull.Repository).FillWidth().Disabled(true)
				} else {
					repo := s.repo
					ui.Part("repo")
					ui.Select(&repo, pullChoices(len(s.repos)), labelOf).Label(a.text.Sync.Pull.Repository).FillWidth()
					if repo != s.repo {
						a.selectGitHooksRepository(p, repo)
					}
				}
			}
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				if s.hasSnap {
					ui.Column().Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
							ui.Text(gitHooksSourceLabel(lang, s.snapshot)).FontSize(size).Weight(gfx.WeightMedium).Ellipsis().Shrink(1)
							ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).Shrink(0).
								Tooltip(i18n.Shared(lang, "desktop.gitHooks.toggleHelp"))
						})
						ui.Text(i18n.SharedFormat(lang, "desktop.gitHooks.directory", map[string]string{"path": s.snapshot.Directory})).
							Mono().FontSize(size).Color(a.colors.Subtle).Ellipsis()
					})
				} else {
					ui.Spacer()
				}
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitHooks.refresh"), icons.RefreshCw, false, busy) && !busy {
					ui.After(func() { a.loadGitHooks(p) })
				}
			})
			if s.hasSnap && !s.snapshot.Editable {
				bannerText := i18n.Shared(lang, "desktop.gitHooks.readOnlyCustomPath")
				if s.snapshot.ReadOnlyReason == "remoteWorkspace" {
					bannerText = i18n.Shared(lang, "desktop.gitHooks.readOnlyRemote")
				}
				ui.Row().FillWidth().Pad(8).Radius(a.theme.Metrics.RadiusItem()).
					Border(1, a.colors.Line).Items(ui.Center).Gap(8).Children(func() {
					ui.Icon(icons.Info).Size(14, 14).Color(a.colors.Warning).Shrink(0)
					ui.Paragraph(bannerText, 3).FontSize(size).Color(a.colors.Warning).Grow(1)
				})
			}
			a.drawGitHooksList(p)
			if s.loadErr != "" {
				ui.Paragraph(i18n.SharedFormat(lang, "desktop.gitHooks.loadFailed", map[string]string{"reason": s.loadErr}), 3).
					FontSize(size).Color(a.theme.Danger)
			}
			if s.toggleErr != "" {
				ui.Paragraph(s.toggleErr, 3).FontSize(size).Color(a.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitHooks.openFile")).Outline().Disabled(!hasPicked || busy).Clicked() && hasPicked && !busy {
			hook := picked
			ui.After(func() { a.openGitHookFile(p, hook) })
		}
		if ui.Button(i18n.Shared(lang, "desktop.gitHooks.close")).Outline().Clicked() {
			ui.After(func() { a.closeGitHooks(p) })
		}
	})
	if closed {
		ui.After(func() { a.closeGitHooks(p) })
	}
}

// drawGitHooksList renders the hooks list or its loading/empty state.
func (a *App) drawGitHooksList(p *project) {
	s, lang := &p.hooks, a.language()
	size := a.theme.Metrics.FontSizeS
	busy := s.busy()
	frame := ui.Column().FillWidth().Height(gitHooksListHeight).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line)
	if len(s.snapshot.Hooks) == 0 {
		frame.Center().Children(func() {
			message := i18n.Shared(lang, "desktop.gitHooks.empty")
			switch {
			case s.loading && !s.hasSnap:
				message = i18n.Shared(lang, "desktop.gitHooks.loading")
			case s.hasSnap && !s.snapshot.DirectoryExists:
				message = i18n.Shared(lang, "desktop.gitHooks.directoryMissing")
			}
			a.gitEmpty(message)
		})
		return
	}
	frame.Children(func() {
		ui.List(&s.list, len(s.snapshot.Hooks), func(row ui.ListRow) {
			i := row.Index
			hook := s.snapshot.Hooks[i]
			item := row.Element.FillWidth().Height(gitHooksRowHeight).PadX(10).Gap(10).Radius(4).Items(ui.Center).
				Hover(ui.Look{}.Background(a.colors.Hover))
			if i == s.selected {
				item = item.Background(a.colors.Active)
			}
			item.Children(func() {
				ui.Text(hook.Name).Mono().Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Grow(1)
				statusText, statusColor := a.gitHookStatusDisplay(lang, hook.Status)
				ui.Text(statusText).FontSize(size).Color(statusColor).Shrink(0)
				enabled := hook.Enabled
				toggleDisabled := busy || !hook.Toggleable
				if toggleDisabled {
					shown := enabled
					ui.Part("toggle-disabled")
					ui.Switch(&shown, "").Label(hook.Name).Disabled(true)
				} else {
					ui.Part("toggle")
					if ui.Switch(&enabled, "").Label(hook.Name).Changed() {
						next := enabled
						target := hook
						ui.After(func() { a.toggleGitHook(p, target, next) })
					}
				}
			})
			if item.Clicked() && !busy {
				s.selected = i
			}
		}).Scrollbars().Pad(4).Fill().Label(i18n.Shared(lang, "desktop.gitHooks.title"))
	})
}

func gitHooksSourceLabel(lang i18n.Language, snap core.GitHooksSnapshot) string {
	switch snap.Source {
	case core.GitHooksSourceDefault:
		return i18n.Shared(lang, "desktop.gitHooks.sourceDefault")
	case core.GitHooksSourceRepositoryConfig:
		return i18n.SharedFormat(lang, "desktop.gitHooks.sourceRepositoryConfig", map[string]string{"path": snap.ConfiguredPath})
	case core.GitHooksSourceGlobalConfig:
		return i18n.SharedFormat(lang, "desktop.gitHooks.sourceGlobalConfig", map[string]string{"path": snap.ConfiguredPath})
	case core.GitHooksSourceSystemConfig:
		return i18n.SharedFormat(lang, "desktop.gitHooks.sourceSystemConfig", map[string]string{"path": snap.ConfiguredPath})
	case core.GitHooksSourceWorktreeConfig:
		return i18n.SharedFormat(lang, "desktop.gitHooks.sourceWorktreeConfig", map[string]string{"path": snap.ConfiguredPath})
	default:
		return i18n.SharedFormat(lang, "desktop.gitHooks.sourceUnknown", map[string]string{"path": snap.ConfiguredPath})
	}
}

func (a *App) gitHookStatusDisplay(lang i18n.Language, status core.GitHookStatus) (string, gfx.Color) {
	switch status {
	case core.GitHookStatusActive:
		return i18n.Shared(lang, "desktop.gitHooks.statusActive"), a.colors.Success
	case core.GitHookStatusDisabledByPermission:
		return i18n.Shared(lang, "desktop.gitHooks.statusDisabledPermission"), a.colors.Warning
	case core.GitHookStatusDisabledBySuffix:
		return i18n.Shared(lang, "desktop.gitHooks.statusDisabledSuffix"), a.colors.Warning
	default:
		return i18n.Shared(lang, "desktop.gitHooks.statusSample"), a.colors.Subtle
	}
}
