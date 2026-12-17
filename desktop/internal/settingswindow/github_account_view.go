package settingswindow

import (
	"strings"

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
	// InboxColors is the inbox status color preference; nil hides its card.
	InboxColors *GitHubInboxColors
}

// GitHubStatusColor is one inbox status in the settings page's color list. Hex is the color
// the user chose, empty for the default; DefaultHex is the color the inbox shows without one.
type GitHubStatusColor struct {
	Status, Hex, DefaultHex string
}

// GitHubInboxColors is the inbox status color preference the GitHub page shows and edits.
type GitHubInboxColors struct {
	Snapshot func() []GitHubStatusColor
	Set      func(status, hex string)
	Reset    func()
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
func (w *window) gitHubCard(language i18n.Language, account *GitHubAccount) {
	state := GitHubState{}
	if account.Snapshot != nil {
		state = account.Snapshot()
	}
	if !state.Waiting || w.gitHubCopyCode != state.UserCode {
		w.gitHubCopyError, w.gitHubCopyCode = "", state.UserCode
	}
	title := i18n.Shared(language, "desktop.github.settingsTitle")
	help := i18n.Shared(language, "desktop.github.settingsHelp")
	w.card(title, help, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			switch {
			case state.Connected:
				ui.Part("connected")
				ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
					ui.Row().Size(32, 32).Shrink(0).Center().Radius(8).Background(w.pal.success.WithAlpha(0.14)).Children(func() {
						ui.Icon(icons.Github).Size(18, 18).Color(w.pal.success)
					})
					ui.Column().Gap(2).Grow(1).MinWidth(0).Children(func() {
						ui.Row().Items(ui.Center).Gap(8).Children(func() {
							ui.Text(state.Login).Weight(gfx.WeightSemibold).Ellipsis()
							ui.Part("badge")
							w.dirBadge(i18n.Shared(language, "desktop.github.connectedBadge"), w.pal.success, w.pal.success.WithAlpha(0.14))
						})
					})
					ui.Part("signOut")
					if ui.Button(i18n.Shared(language, "desktop.github.signOut")).Outline().Disabled(account.SignOut == nil).Clicked() {
						ui.After(account.SignOut)
					}
				})
			case state.Waiting:
				ui.Text(i18n.Shared(language, "desktop.github.enterCode")).Color(w.pal.text).Weight(gfx.WeightMedium)
				ui.Part("code")
				ui.Row().FillWidth().Items(ui.Center).Gap(12).PadSides(10, 14, 10, 14).Radius(6).Background(w.pal.sidebar).Stroke(1, w.pal.line).Children(func() {
					ui.Text(state.UserCode).Mono().FontSize(w.theme.Metrics.FontSizeL).Weight(gfx.WeightBold).Color(w.pal.text)
					ui.Spacer()
					ui.Part("copy")
					if ui.Button(i18n.Shared(language, "desktop.github.copyCode")).Outline().Disabled(state.UserCode == "").Clicked() {
						ui.After(func() { w.copyGitHubCode(language, state.UserCode) })
					}
				})
				ui.Text(state.VerificationURI).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
				ui.Part("deviceActions")
				ui.Row().Items(ui.Center).Gap(8).Children(func() {
					ui.Part("open")
					if ui.Button(i18n.Shared(language, "desktop.github.openInBrowser")).Primary().Disabled(state.VerificationURI == "" || w.ctrl.opts.OpenURL == nil).Clicked() {
						ui.After(func() { w.ctrl.opts.OpenURL(state.VerificationURI) })
					}
					ui.Part("cancel")
					w.gitHubCancelButton(language, account)
				})
			case state.Starting, state.Validating:
				ui.Part("working")
				ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
					ui.Row().Size(32, 32).Shrink(0).Center().Radius(8).Background(w.pal.accent.WithAlpha(0.12)).Children(func() {
						ui.Icon(icons.Github).Size(18, 18).Color(w.pal.accent)
					})
					ui.Text(i18n.Shared(language, "desktop.github.working")).Color(w.pal.muted).Grow(1)
					ui.Part("cancel")
					w.gitHubCancelButton(language, account)
				})
			default:
				if !state.Available {
					ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
						ui.Row().Size(32, 32).Shrink(0).Center().Radius(8).Background(w.pal.sidebar).Children(func() {
							ui.Icon(icons.Github).Size(18, 18).Color(w.pal.subtle)
						})
						ui.Text(i18n.Shared(language, "desktop.github.unavailable")).Color(w.pal.muted).Grow(1)
					})
				} else {
					ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
						ui.Row().Size(32, 32).Shrink(0).Center().Radius(8).Background(w.pal.sidebar).Children(func() {
							ui.Icon(icons.Github).Size(18, 18).Color(w.pal.text)
						})
						ui.Text(i18n.Shared(language, "desktop.github.disconnected")).Color(w.pal.muted).Grow(1)
						ui.Part("signIn")
						if ui.Button(i18n.Shared(language, "desktop.github.signIn")).Primary().Disabled(account.SignIn == nil).Clicked() {
							ui.After(account.SignIn)
						}
					})
				}
			}
			if state.Error != "" {
				ui.Row().FillWidth().PadSides(8, 12, 8, 12).Radius(6).Background(w.pal.danger.WithAlpha(0.08)).Stroke(1, w.pal.danger.WithAlpha(0.30)).Children(func() {
					ui.Paragraph(state.Error, 3).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.danger).Grow(1)
				})
			}
			if w.gitHubCopyError != "" {
				ui.Row().FillWidth().PadSides(8, 12, 8, 12).Radius(6).Background(w.pal.danger.WithAlpha(0.08)).Stroke(1, w.pal.danger.WithAlpha(0.30)).Children(func() {
					ui.Paragraph(w.gitHubCopyError, 3).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.danger).Grow(1)
				})
			}
		})
	})
}

func (w *window) gitHubCancelButton(language i18n.Language, account *GitHubAccount) {
	if ui.Button(i18n.Shared(language, "desktop.github.cancelSignIn")).Outline().Disabled(account.Cancel == nil).Clicked() {
		ui.After(account.Cancel)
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

// githubInboxColorOptions are the swatches the GitHub page offers for an inbox status.
var githubInboxColorOptions = []struct{ key, hex string }{
	{"blue", "#3574f0"},
	{"green", "#2e9e4f"},
	{"orange", "#e8710a"},
	{"yellow", "#c99a00"},
	{"red", "#e5484d"},
	{"purple", "#8b5cf6"},
	{"gray", "#7a7f8a"},
}

func githubInboxStatusLabel(language i18n.Language, status string) string {
	switch status {
	case "reviewRequested":
		return i18n.Shared(language, "desktop.github.inbox.reviewRequested")
	case "reReviewRequested":
		return i18n.Shared(language, "desktop.github.inbox.reReviewRequested")
	case "waitingForAuthor":
		return i18n.Shared(language, "desktop.github.inbox.waitingForAuthor")
	case "updatedSinceReview":
		return i18n.Shared(language, "desktop.github.inbox.updatedSinceReview")
	case "reviewed":
		return i18n.Shared(language, "desktop.github.inbox.reviewed")
	case "draft":
		return i18n.Shared(language, "desktop.github.inbox.draft")
	case "open":
		return i18n.Shared(language, "desktop.github.inbox.statusOpen")
	}
	return i18n.Shared(language, "desktop.github.inbox.unknown")
}

func githubInboxColorLabel(language i18n.Language, key string) string {
	switch key {
	case "blue":
		return i18n.Shared(language, "desktop.github.inbox.color.blue")
	case "green":
		return i18n.Shared(language, "desktop.github.inbox.color.green")
	case "orange":
		return i18n.Shared(language, "desktop.github.inbox.color.orange")
	case "yellow":
		return i18n.Shared(language, "desktop.github.inbox.color.yellow")
	case "red":
		return i18n.Shared(language, "desktop.github.inbox.color.red")
	case "purple":
		return i18n.Shared(language, "desktop.github.inbox.color.purple")
	}
	return i18n.Shared(language, "desktop.github.inbox.color.gray")
}

// gitHubInboxColorsCard declares the inbox status colors card: one row per status with the
// swatches to pick its color, and a reset action back to the defaults.
func (w *window) gitHubInboxColorsCard(language i18n.Language, colors *GitHubInboxColors) {
	if colors == nil || colors.Snapshot == nil {
		return
	}
	w.card(i18n.Shared(language, "desktop.github.inbox.colorsTitle"), i18n.Shared(language, "desktop.github.inbox.colorsHelp"), func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			for _, item := range colors.Snapshot() {
				status, chosen := item.Status, item.Hex
				if chosen == "" {
					chosen = item.DefaultHex
				}
				ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
					ui.Text(githubInboxStatusLabel(language, status)).FontSize(w.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Grow(1).MinWidth(0).Ellipsis()
					ui.Row().Gap(6).Items(ui.Center).Shrink(0).Children(func() {
						for _, sw := range githubInboxColorOptions {
							hex := sw.hex
							active := strings.EqualFold(chosen, hex)
							swatch, _ := parseDirHexColor(hex, 1)
							btn := ui.ButtonBase(githubInboxColorLabel(language, sw.key)).Size(18, 18).Radius(9).Background(swatch).Disabled(colors.Set == nil)
							if active {
								btn = btn.Stroke(2, w.pal.text)
							}
							if btn.Clicked() && colors.Set != nil {
								ui.After(func() { colors.Set(status, hex) })
							}
						}
					})
				})
			}
			if colors.Reset != nil {
				ui.Row().FillWidth().Children(func() {
					if ui.Button(i18n.Shared(language, "desktop.github.inbox.colorsReset")).Outline().Clicked() {
						ui.After(colors.Reset)
					}
				})
			}
		})
	})
}
