package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The Version Control page is the group's own page, which its sidebar row and the breadcrumb
// above its subpages open. Like Languages & Frameworks it holds no setting: it is a directory
// of Git configuration and the separate GitHub account page.

// versionControlPage is the title, a line on what the page lists and the directory of the
// version control systems' pages.
func (w *window) versionControlPage() {
	b := &w.bp
	language := w.marketLanguage()
	ui.Scroll().Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Background(b.surface).Children(func() {
		ui.Column().FillWidth().MaxWidth(buildPageWidth).PadSides(buildPagePadTop, buildPagePadX, buildPagePadEnd, buildPagePadX).Children(func() {
			ui.Text(titleOf(&w.text.Settings, pageVersionControl)).FontSize(buildHeading).Weight(gfx.WeightBold).Color(b.text).Ellipsis()
			ui.Row().Height(4).Shrink(0)
			ui.Wrap(i18n.Shared(language, "desktop.versionControlSettings.intro")).FontSize(buildSmall).Color(b.sub)
			ui.Row().Height(12).Shrink(0)
			w.directory([]directoryEntry{{
				key: "git", tile: gitTile, icon: icons.GitBranch, title: titleOf(&w.text.Settings, pageGit),
				desc: i18n.Shared(language, "desktop.versionControlSettings.directoryGit"),
				open: func() { w.selectSettingsPage(pageGit, "") },
			}, {
				key: "github", tile: gitTile, icon: icons.Github, title: titleOf(&w.text.Settings, pageGitHub),
				desc: i18n.Shared(language, "desktop.versionControlSettings.directoryGitHub"),
				open: func() { w.selectSettingsPage(pageGitHub, "") },
			}})
		})
	})
}

// gitPage holds source-backed Git configuration and Lithe's Git presentation preferences.
// Opening it writes nothing; config edits require Save/Reset while UI switches apply at once.
func (w *window) gitPage() {
	language := w.marketLanguage()
	gutterTitle := i18n.Shared(language, "desktop.git.settings.gutter")
	blameTitle := i18n.Shared(language, "desktop.git.settings.blame")
	gutter := !w.sess.values.HideGitGutter
	blame := w.sess.values.InlineGitBlame
	changeLists := !w.sess.values.HideChangeLists
	parents := !w.sess.values.HideParentReferences
	changeListsTitle := i18n.Shared(language, "desktop.git.settings.changeLists")
	parentsTitle := i18n.Shared(language, "desktop.git.settings.parentReferences")
	autoUpdate := w.sess.values.AutoUpdateRejectedPush
	autoUpdateTitle := i18n.Shared(language, "desktop.git.settings.autoUpdateRejectedPush")
	w.pageScroll(pageGit, func() {
		w.gitExecutableCard(language)
		w.gitExecutionCard(language)
		w.gitIdentityCard(language)
		w.gitSigningCard(language)
		w.card(i18n.Shared(language, "desktop.git.settings.workspaceSection"), i18n.Shared(language, "desktop.git.settings.workspaceSectionHelp"), func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				w.settingsRow(gutterTitle, i18n.Shared(language, "desktop.git.settings.gutterHelp"), func() {
					ui.Part("gutter")
					if ui.Switch(&gutter, "").Label(gutterTitle).Changed() {
						w.setHideGitGutter(!gutter, false)
					}
				})
				w.settingsRow(blameTitle, i18n.Shared(language, "desktop.git.settings.blameHelp"), func() {
					ui.Part("blame")
					if ui.Switch(&blame, "").Label(blameTitle).Changed() {
						w.setInlineGitBlame(blame, false)
					}
				})
				w.settingsRow(changeListsTitle, i18n.Shared(language, "desktop.git.settings.changeListsHelp"), func() {
					ui.Part("changeLists")
					if ui.Switch(&changeLists, "").Label(changeListsTitle).Changed() {
						w.setHideChangeLists(!changeLists, false)
					}
				})
				w.settingsRow(parentsTitle, i18n.Shared(language, "desktop.git.settings.parentReferencesHelp"), func() {
					ui.Part("parentReferences")
					if ui.Switch(&parents, "").Label(parentsTitle).Changed() {
						w.setHideParentReferences(!parents, false)
					}
				})
				w.settingsRow(autoUpdateTitle, i18n.Shared(language, "desktop.git.settings.autoUpdateRejectedPushHelp"), func() {
					ui.Part("autoUpdateRejectedPush")
					if ui.Switch(&autoUpdate, "").Label(autoUpdateTitle).Changed() {
						w.setAutoUpdateRejectedPush(autoUpdate)
					}
				})
			})
		})
		w.gitAutoFetchCard(language)
		w.gitLogLimitsCard(language)
		w.gitConsoleCards(language)
	})
}

func (w *window) gitHubPage() {
	w.pageScroll(pageGitHub, func() {
		account := w.ctrl.opts.GitHub
		if account == nil {
			account = &GitHubAccount{}
		}
		w.gitHubCard(w.marketLanguage(), account)
		w.gitHubInboxColorsCard(w.marketLanguage(), account.InboxColors)
	})
}
