package agentchat

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentStreamRegion declares the conversation's stream, the prototype's .agent-stream: the
// transcript with the prompt navigator, growing into the room the dock under it leaves.
// The navigator floats over the stream's left padding so it does not narrow the transcript.
func (a *Chat) agentStreamRegion(p *Project, conversation *Conversation, layout agentLayout) {
	ui.Stack().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		if len(conversation.rows) == 0 {
			ui.Part("empty")
			a.agentEmptyStream(p, conversation)
		} else {
			ui.Part("transcript")
			a.agentTranscriptView(p, conversation, layout)
			if len(conversation.prompts) >= 2 {
				ui.Part("navigator")
				a.agentPromptNavigator(conversation, true)
			}
		}
	})
}

// agentEmptyStream identifies the configured agent when a new or draft conversation has no
// transcript yet, and quietly surfaces managed CLI status/update controls on trusted workspaces.
func (a *Chat) agentEmptyStream(p *Project, conversation *Conversation) {
	tokens := a.agentTokens()
	lang := a.language()
	trusted := p != nil && !p.Remote && !p.SafeMode()
	if a.cli != nil && trusted {
		a.wantAutoCheckCLI = true
	}
	var cli AgentCLIStatus
	if a.cli != nil && trusted {
		cli = a.cli.AgentCLIStatus(conversation.agent)
	}
	ui.Column().FillWidth().MaxWidth(680).MarginSides(12.5, 14, 28, 22).PadSides(28, 6, 28, 6).Gap(16).Children(func() {
		ui.Part("identity")
		ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
			tint := a.agentBadgeTintOf(conversation.agent.Key())
			ui.Part("badge")
			ui.Row().Size(28, 28).Radius(7).Background(tint.background).Shrink(0).
				Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(a.Icon(conversation.agent.Key())).Size(16, 16).Color(tint.ink)
			})
			ui.Part("details")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(conversation.agent.DisplayName).FontSize(15).Weight(gfx.WeightSemibold).Color(tokens.textPrimary).Ellipsis()
				if cli.Managed {
					copyText := launcherText(lang)
					dotColor, versionText, statusText := launcherStatusLine(cli, tokens, copyText)
					sub := statusText
					if versionText != "" {
						sub = versionText + " · " + statusText
					}
					ui.Part("cli-status")
					ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
						ui.Row().Size(6, 6).Radius(3).Background(dotColor).Shrink(0)
						ui.Text(sub).FontSize(11).Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
						focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
						switch {
						case cli.Updating:
							ui.Part("updating")
							ui.Row().Height(20).PadX(6).Gap(4).Radius(10).Background(tokens.warningSoft).Border(1, tokens.warningBorder).
								Items(ui.Center).Shrink(0).Children(func() {
								ui.Spinner().Size(10, 10)
								ui.Text(copyText.updating).FontSize(10.5).Weight(gfx.WeightSemibold).Color(tokens.warningText).Shrink(0)
							})
						case cli.State == "outdated" && cli.CanUpdate:
							badgeLabel := i18n.SharedFormat(lang, "desktop.agents.updateCli", map[string]string{"agent": conversation.agent.DisplayName})
							tip := i18n.SharedFormat(lang, "desktop.agents.launcher.updateTooltip", map[string]string{"agent": conversation.agent.DisplayName, "version": cli.Latest})
							ui.Part("update-cli")
							badge := ui.ButtonBase(badgeLabel).Height(20).PadX(7).Gap(3).Radius(10).
								Background(tokens.warningSoft).Border(1, tokens.warningBorder).
								Items(ui.Center).Shrink(0).Tooltip(tip).
								Hover(ui.Look{}.Background(tokens.warningBorder)).
								Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
							badge.Children(func() {
								ui.Icon(icons.ArrowUp).Size(10, 10).Color(tokens.warningText).Shrink(0)
								ui.Text(cli.Latest).Mono().FontSize(10.5).Weight(gfx.WeightSemibold).Color(tokens.warningText).Shrink(0)
							})
							if badge.Clicked() {
								agent := conversation.agent
								ui.After(func() { a.cli.UpdateAgentCLI(agent) })
							}
						default:
							ui.Part("check-cli")
							btn := ui.ButtonBase(copyText.checkUpdates).Height(20).PadX(6).Gap(4).Radius(agentRadiusXS).
								Items(ui.Center).Shrink(0).Disabled(cli.Checking).
								Hover(ui.Look{}.Background(tokens.surfaceHover)).
								Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
							btn.Children(func() {
								if cli.Checking {
									ui.Spinner().Size(10, 10)
								} else {
									ui.Icon(icons.RefreshCw).Size(10, 10).Color(tokens.textMuted)
								}
								ui.Text(copyText.checkUpdates).FontSize(10.5).Color(tokens.textMuted).Shrink(0)
							})
							if btn.Clicked() {
								ui.After(a.cli.CheckAllAgentCLIs)
							}
						}
					})
				}
			})
		})
	})
}
