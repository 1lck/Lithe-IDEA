package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// GitHubAccount is the GitHub account the GitHub settings page shows. The window reads a snapshot
// on every paint and asks the owner to act; the owner keeps the token and the sign-in.
type GitHubAccount struct {
	// Snapshot reads the account; it must not block.
	Snapshot func() GitHubState
	// SignIn starts the device authorization; Cancel stops one; SignOut forgets the account.
	SignIn  func()
	Cancel  func()
	SignOut func()
}

// GitHubState is what the card shows: whether this build can reach GitHub, whether an account is
// connected and as whom, and the device authorization in progress with its user code.
type GitHubState struct {
	// Available is whether the kernel plans GitHub requests; without it the card offers no sign-in.
	Available       bool
	Connected       bool
	Login           string
	Starting        bool
	Waiting         bool
	Validating      bool
	UserCode        string
	VerificationURI string
	Error           string
}

// gitHubCard declares the GitHub account card: the account or the sign-in in progress, with the
// button that signs in, cancels, or signs out.
func (w *window) gitHubCard(c ui.C, language i18n.Language, account *GitHubAccount) {
	state := GitHubState{}
	if account.Snapshot != nil {
		state = account.Snapshot()
	}
	if !state.Waiting || w.gitHubCopyCode != state.UserCode {
		w.gitHubCopyError, w.gitHubCopyCode = "", state.UserCode
	}
	title := i18n.Shared(language, "desktop.github.settingsTitle")
	help := i18n.Shared(language, "desktop.github.settingsHelp")
	w.card(c, title, help, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			switch {
			case state.Connected:
				ui.Row(c.Part("connected")).FillWidth().Items(ui.Center).Gap(10).Children(func() {
					ui.Row(c).Size(32, 32).Shrink(0).Center().Radius(8).Background(w.pal.success.WithAlpha(0.14)).Children(func() {
						ui.Icon(c, icons.Github).Size(18, 18).Color(w.pal.success)
					})
					ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
						ui.Row(c).Items(ui.Center).Gap(8).Children(func() {
							ui.Text(c, state.Login).Weight(gfx.WeightSemibold).Ellipsis()
							w.dirBadge(c.Part("badge"), i18n.Shared(language, "desktop.github.connectedBadge"), w.pal.success, w.pal.success.WithAlpha(0.14))
						})
					})
					if ui.Button(c.Part("signOut"), i18n.Shared(language, "desktop.github.signOut")).Outline().Disabled(account.SignOut == nil).Clicked() {
						c.After(account.SignOut)
					}
				})
			case state.Waiting:
				ui.Text(c, i18n.Shared(language, "desktop.github.enterCode")).Color(w.pal.text).Weight(gfx.WeightMedium)
				ui.Row(c.Part("code")).FillWidth().Items(ui.Center).Gap(12).PadSides(10, 14, 10, 14).Radius(6).Background(w.pal.sidebar).Stroke(1, w.pal.line).Children(func() {
					ui.Text(c, state.UserCode).Mono().FontSize(w.theme.Metrics.FontSizeL).Weight(gfx.WeightBold).Color(w.pal.text)
					ui.Spacer(c)
					if ui.Button(c.Part("copy"), i18n.Shared(language, "desktop.github.copyCode")).Outline().Disabled(state.UserCode == "").Clicked() {
						c.After(func() { w.copyGitHubCode(language, state.UserCode) })
					}
				})
				ui.Text(c, state.VerificationURI).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
				ui.Row(c.Part("deviceActions")).Items(ui.Center).Gap(8).Children(func() {
					if ui.Button(c.Part("open"), i18n.Shared(language, "desktop.github.openInBrowser")).Disabled(state.VerificationURI == "" || w.ctrl.opts.OpenURL == nil).Clicked() {
						c.After(func() { w.ctrl.opts.OpenURL(state.VerificationURI) })
					}
					w.gitHubCancelButton(c.Part("cancel"), language, account)
				})
			case state.Starting, state.Validating:
				ui.Row(c.Part("working")).FillWidth().Items(ui.Center).Gap(10).Children(func() {
					ui.Row(c).Size(32, 32).Shrink(0).Center().Radius(8).Background(w.pal.accent.WithAlpha(0.12)).Children(func() {
						ui.Icon(c, icons.Github).Size(18, 18).Color(w.pal.accent)
					})
					ui.Text(c, i18n.Shared(language, "desktop.github.working")).Color(w.pal.muted).Grow(1)
					w.gitHubCancelButton(c.Part("cancel"), language, account)
				})
			default:
				if !state.Available {
					ui.Row(c).FillWidth().Items(ui.Center).Gap(10).Children(func() {
						ui.Row(c).Size(32, 32).Shrink(0).Center().Radius(8).Background(w.pal.sidebar).Children(func() {
							ui.Icon(c, icons.Github).Size(18, 18).Color(w.pal.subtle)
						})
						ui.Text(c, i18n.Shared(language, "desktop.github.unavailable")).Color(w.pal.muted).Grow(1)
					})
				} else {
					ui.Row(c).FillWidth().Items(ui.Center).Gap(10).Children(func() {
						ui.Row(c).Size(32, 32).Shrink(0).Center().Radius(8).Background(w.pal.sidebar).Children(func() {
							ui.Icon(c, icons.Github).Size(18, 18).Color(w.pal.text)
						})
						ui.Text(c, i18n.Shared(language, "desktop.github.disconnected")).Color(w.pal.muted).Grow(1)
						if ui.Button(c.Part("signIn"), i18n.Shared(language, "desktop.github.signIn")).Disabled(account.SignIn == nil).Clicked() {
							c.After(account.SignIn)
						}
					})
				}
			}
			if state.Error != "" {
				ui.Row(c).FillWidth().PadSides(8, 12, 8, 12).Radius(6).Background(w.pal.danger.WithAlpha(0.08)).Stroke(1, w.pal.danger.WithAlpha(0.30)).Children(func() {
					ui.Paragraph(c, state.Error, 3).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.danger).Grow(1)
				})
			}
			if w.gitHubCopyError != "" {
				ui.Row(c).FillWidth().PadSides(8, 12, 8, 12).Radius(6).Background(w.pal.danger.WithAlpha(0.08)).Stroke(1, w.pal.danger.WithAlpha(0.30)).Children(func() {
					ui.Paragraph(c, w.gitHubCopyError, 3).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.danger).Grow(1)
				})
			}
		})
	})
}

func (w *window) gitHubCancelButton(c ui.C, language i18n.Language, account *GitHubAccount) {
	if ui.Button(c, i18n.Shared(language, "desktop.github.cancelSignIn")).Outline().Disabled(account.Cancel == nil).Clicked() {
		c.After(account.Cancel)
	}
}

func (w *window) copyGitHubCode(language i18n.Language, code string) {
	w.gitHubCopyError = ""
	if err := copyText(code); err != nil {
		w.gitHubCopyError = i18n.SharedFormat(language, "desktop.github.copyCodeFailed", map[string]string{"reason": err.Error()})
		w.reportEssentialsFailure("settings_github_copy", err)
	}
	w.inv.Invalidate()
}
