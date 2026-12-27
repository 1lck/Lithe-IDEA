package agentchat

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// AgentCLIStatus describes the managed CLI status of an agent in the new-conversation launcher.
type AgentCLIStatus struct {
	Managed   bool
	CanUpdate bool
	Checking  bool
	Updating  bool
	State     string // "", "ready", "outdated", "missing", "error"
	Current   string
	Latest    string
}

// AgentCLIProvider supplies managed CLI status and update actions for agents in the launcher.
type AgentCLIProvider interface {
	AgentCLIStatus(agent agents.CatalogAgent) AgentCLIStatus
	AutoCheckAgentCLIs()
	CheckAllAgentCLIs()
	CheckAgentCLI(agent agents.CatalogAgent)
	UpdateAgentCLI(agent agents.CatalogAgent)
}

const (
	launcherIconBoxSize   float32 = 32
	launcherIconGlyphSize float32 = 19
	launcherHeroBoxSize   float32 = 34
)

type launcherCopy struct {
	title              string
	subtitle           string
	availableHeading   string
	unavailableHeading string
	checkUpdates       string
	checking           string
	ready              string
	cliOutdated        string
	cliMissing         string
	cliUnavailable     string
	updating           string
	missingBadge       string
	updateTooltip      string
	reasonNotAllowed   string
	reasonNoNative     string
	settings           string
}

func launcherText(lang i18n.Language) launcherCopy {
	if strings.HasPrefix(lang.Code(), "zh") {
		return launcherCopy{
			title:              "新建对话",
			subtitle:           "选择一个 Agent 开始协作；有角标表示 CLI 可一键更新。",
			availableHeading:   "可用 Agent · %d",
			unavailableHeading: "不可在此对话 · %d",
			checkUpdates:       "检查更新",
			checking:           "检查中…",
			ready:              "已就绪",
			cliOutdated:        "CLI 可更新",
			cliMissing:         "CLI 未安装",
			cliUnavailable:     "状态未知",
			updating:           "更新中",
			missingBadge:       "未安装",
			updateTooltip:      "更新 %s CLI 至 %s",
			reasonNotAllowed:   "未获准运行程序",
			reasonNoNative:     "插件未提供原生对话",
			settings:           "去设置",
		}
	}
	return launcherCopy{
		title:              "New conversation",
		subtitle:           "Pick an agent to start; badges indicate available CLI updates.",
		availableHeading:   "Available · %d",
		unavailableHeading: "Unavailable here · %d",
		checkUpdates:       "Check updates",
		checking:           "Checking…",
		ready:              "Ready",
		cliOutdated:        "Update available",
		cliMissing:         "CLI missing",
		cliUnavailable:     "Status unknown",
		updating:           "Updating",
		missingBadge:       "Missing",
		updateTooltip:      "Update %s CLI to %s",
		reasonNotAllowed:   "Not allowed to run programs",
		reasonNoNative:     "Plugin offers no native conversation",
		settings:           "Settings",
	}
}

// agentsLauncher declares the empty-state new-conversation view with agent icons, managed CLI
// version/update badges, inline unavailability reasons, and quick links to History and AI settings.
func (a *Chat) agentsLauncher(p *Project) {
	v := &a.agentsView
	lang := a.language()
	tokens := a.agentTokens()
	copyText := launcherText(lang)
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})

	if v.starting() {
		ui.Column().Fill().Center().Gap(8).PadX(contentPad).Children(func() {
			ui.Spinner().Size(16, 16)
			ui.Paragraph(i18n.Shared(lang, "desktop.agents.starting"), 3).FillWidth().TextCenter().Color(tokens.textMuted)
		})
		return
	}

	if a.cli != nil && p != nil && !p.Remote && !p.SafeMode() {
		a.wantAutoCheckCLI = true
	}

	var available, unavailable []agents.CatalogAgent
	hasManaged := false
	anyChecking := false
	for _, agent := range v.catalog {
		if a.canStartConversation(agent) {
			available = append(available, agent)
			if a.cli != nil {
				st := a.cli.AgentCLIStatus(agent)
				if st.Managed {
					hasManaged = true
				}
				if st.Checking {
					anyChecking = true
				}
			}
		} else {
			unavailable = append(unavailable, agent)
		}
	}

	ui.Part("launcher")
	ui.Column().Fill().Children(func() {
		ui.Scroll().Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Items(ui.Center).
			PadSides(14, 14, 14, 14).Children(func() {
			ui.Column().FillWidth().MaxWidth(420).Gap(14).Children(func() {
				// Hero header
				ui.Part("launcher-hero")
				ui.Column().FillWidth().Gap(6).PadSides(6, 2, 0, 2).Children(func() {
					ui.Row().Size(launcherHeroBoxSize, launcherHeroBoxSize).Radius(agentRadiusMD).
						Background(tokens.accentSoft).Border(1, tokens.accentBorder).
						Items(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
						ui.Icon(icons.Bot).Size(18, 18).Color(tokens.accentText)
					})
					ui.Text(copyText.title).FontSize(15).Weight(gfx.WeightSemibold).Color(tokens.textPrimary)
					ui.Wrap(copyText.subtitle).FillWidth().FontSize(12).Color(tokens.textSecondary).LineHeight(17.5)
				})

				// Available agents
				if len(available) > 0 {
					ui.Part("launcher-available")
					ui.Column().FillWidth().Gap(7).Children(func() {
						ui.Row().FillWidth().Items(ui.Center).Justify(ui.Between).Gap(6).PadSides(0, 2, 0, 2).Children(func() {
							ui.Text(fmt.Sprintf(copyText.availableHeading, len(available))).
								FontSize(11).Weight(gfx.WeightSemibold).Color(tokens.textMuted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
							if hasManaged && a.cli != nil {
								checkLabel := copyText.checkUpdates
								if anyChecking {
									checkLabel = copyText.checking
								}
								ui.Part("check-updates")
								btn := ui.ButtonBase(copyText.checkUpdates).Height(22).PadX(6).Gap(4).Radius(agentRadiusXS).
									Items(ui.Center).Shrink(0).Disabled(anyChecking).
									Hover(ui.Look{}.Background(tokens.surfaceHover)).
									Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
								btn.Children(func() {
									if anyChecking {
										ui.Spinner().Size(10, 10)
									} else {
										ui.Icon(icons.RefreshCw).Size(11, 11).Color(tokens.textMuted)
									}
									ui.Text(checkLabel).FontSize(11).Weight(gfx.WeightMedium).Color(tokens.textMuted).Shrink(0)
								})
								if btn.Clicked() {
									ui.After(a.cli.CheckAllAgentCLIs)
								}
							}
						})

						ui.Column().FillWidth().Gap(6).Children(func() {
							for i, agent := range available {
								ui.Key("ready-" + strconv.Itoa(i))
								a.launcherAgentCard(p, agent, tokens, copyText, focused.RingWidth, focused.Ring)
							}
						})

						if len(v.catalog) == 1 && a.canStartConversation(v.catalog[0]) {
							ui.Key("new-editor")
							if ui.Button(i18n.Shared(lang, "desktop.agents.newInEditor")).Ghost().Clicked() {
								agent := v.catalog[0]
								ui.After(func() { a.startConversationIn(p, agent, "", true) })
							}
						}
					})
				}

				// Unavailable agents
				if len(unavailable) > 0 {
					ui.Part("launcher-unavailable")
					ui.Column().FillWidth().Gap(7).Children(func() {
						ui.Row().FillWidth().Items(ui.Center).PadSides(0, 2, 0, 2).Children(func() {
							ui.Text(fmt.Sprintf(copyText.unavailableHeading, len(unavailable))).
								FontSize(11).Weight(gfx.WeightSemibold).Color(tokens.textMuted)
						})
						ui.Column().FillWidth().Gap(6).Children(func() {
							for i, agent := range unavailable {
								ui.Key("unavail-" + strconv.Itoa(i))
								a.launcherUnavailableCard(agent, tokens, copyText, focused.RingWidth, focused.Ring)
							}
						})
					})
				}
			})
		})

		// Footer strip
		ui.Part("launcher-footer")
		ui.Row().FillWidth().Height(1).Shrink(0).Background(tokens.borderSubtle)
		ui.Row().FillWidth().Shrink(0).
			PadSides(8, 12, 8, 12).Items(ui.Center).Justify(ui.Between).Gap(8).Children(func() {
			historyLabel := i18n.Shared(lang, "desktop.agents.history")
			historyBtn := ui.ButtonBase(historyLabel).Height(26).PadX(7).Gap(5).Radius(agentRadiusSM).
				Items(ui.Center).Hover(ui.Look{}.Background(tokens.surfaceHover)).
				Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
			historyBtn.Children(func() {
				ui.Icon(icons.AgentHistory).Size(13, 13).Color(tokens.textSecondary)
				ui.Text(historyLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(tokens.textSecondary)
			})
			if historyBtn.Clicked() {
				ui.After(func() { a.chooseAgentsTab(p, agentsTabHistory) })
			}

			if a.aiWindow != nil {
				manageLabel := i18n.Shared(lang, "desktop.agents.manage")
				manageBtn := ui.ButtonBase(manageLabel).Height(26).PadX(7).Gap(5).Radius(agentRadiusSM).
					Items(ui.Center).Hover(ui.Look{}.Background(tokens.surfaceHover)).
					Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
				manageBtn.Children(func() {
					ui.Icon(icons.Settings).Size(12.5, 12.5).Color(tokens.textSecondary)
					ui.Text(manageLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(tokens.textSecondary)
				})
				if manageBtn.Clicked() {
					ui.After(func() {
						a.performed("agents.manage", SurfaceButton)
						a.host.OpenAIWindow(nil)
					})
				}
			}
		})
	})
}

func (a *Chat) launcherAgentCard(p *Project, agent agents.CatalogAgent, tokens agentTokens, copyText launcherCopy, ringWidth float32, ringColor gfx.Color) {
	lang := a.language()
	var cli AgentCLIStatus
	if a.cli != nil {
		cli = a.cli.AgentCLIStatus(agent)
	}

	startLabel := i18n.SharedFormat(lang, "desktop.agents.newSession", map[string]string{"agent": agent.DisplayName})
	card := ui.ButtonBase(startLabel).FillWidth().Radius(agentRadiusMD).
		Border(1, tokens.borderSubtle).Background(tokens.elevated).
		PadSides(9, 10, 9, 10).Gap(10).Items(ui.Center).Justify(ui.Between).Clip().
		Hover(ui.Look{}.Background(tokens.surface).Border(tokens.borderStrong)).
		Focus(ui.Look{}.Ring(ringWidth, ringColor))

	updateClicked := false
	checkClicked := false

	card.Children(func() {
		// Left: icon + name + status
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(10).Items(ui.Center).Clip().Children(func() {
			// Agent icon badge + optional update indicator dot
			tint := a.agentBadgeTintOf(agent.Key())
			iconWrap := ui.Row().Size(launcherIconBoxSize, launcherIconBoxSize).Radius(agentRadiusMD).
				Background(tint.background).Shrink(0).Items(ui.Center).Justify(ui.Center)
			if cli.State == "outdated" {
				iconWrap = iconWrap.Draw(func(dc *ui.DrawContext) {
					dot := float32(7.5)
					ring := float32(10.5)
					cx := dc.Rect.X + dc.Rect.Width - 2.5
					cy := dc.Rect.Y + 2.5
					dc.Canvas.Rounded(gfx.Rect{X: cx - ring/2, Y: cy - ring/2, Width: ring, Height: ring}, ring/2, tokens.elevated)
					dc.Canvas.Rounded(gfx.Rect{X: cx - dot/2, Y: cy - dot/2, Width: dot, Height: dot}, dot/2, tokens.warning)
				})
			}
			iconWrap.Children(func() {
				ui.Icon(a.Icon(agent.Key())).Size(launcherIconGlyphSize, launcherIconGlyphSize).Color(tint.ink)
			})

			// Name + version/status subtitle
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Clip().Children(func() {
				ui.Text(agent.DisplayName).FillWidth().FontSize(13).Weight(gfx.WeightSemibold).
					Color(tokens.textPrimary).Ellipsis()

				dotColor, versionText, statusText := launcherStatusLine(cli, tokens, copyText)
				sub := statusText
				if versionText != "" {
					sub = versionText + " · " + statusText
				}
				ui.Row().FillWidth().MinWidth(0).Gap(5).Items(ui.Center).Children(func() {
					ui.Row().Size(6, 6).Radius(3).Background(dotColor).Shrink(0)
					ui.Text(sub).FillWidth().FontSize(11).Color(tokens.textMuted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				})
			})
		})

		// Right action slot: updating / update badge / missing badge + chevron
		ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(func() {
			switch {
			case cli.Updating:
				ui.Row().Height(22).PadX(7).Gap(4).Radius(11).
					Background(tokens.warningSoft).Border(1, tokens.warningBorder).
					Items(ui.Center).Shrink(0).Children(func() {
					ui.Spinner().Size(10, 10)
					ui.Text(copyText.updating).FontSize(10.5).Weight(gfx.WeightSemibold).Color(tokens.warningText).Shrink(0)
				})
			case cli.State == "outdated" && cli.CanUpdate && a.cli != nil:
				badgeLabel := i18n.SharedFormat(lang, "desktop.agents.updateCli", map[string]string{"agent": agent.DisplayName})
				tip := fmt.Sprintf(copyText.updateTooltip, agent.DisplayName, cli.Latest)
				badge := ui.ButtonBase(badgeLabel).Height(22).PadX(7).Gap(3).Radius(11).
					Background(tokens.warningSoft).Border(1, tokens.warningBorder).
					Items(ui.Center).Shrink(0).Tooltip(tip).
					Hover(ui.Look{}.Background(tokens.warningBorder)).
					Focus(ui.Look{}.Ring(ringWidth, ringColor))
				badge.Children(func() {
					ui.Icon(icons.ArrowUp).Size(10, 10).Color(tokens.warningText).Shrink(0)
					ui.Text(cli.Latest).Mono().FontSize(10.5).Weight(gfx.WeightSemibold).Color(tokens.warningText).Shrink(0)
				})
				updateClicked = badge.Clicked()
			case cli.State == "missing" && a.cli != nil:
				badge := ui.ButtonBase(copyText.missingBadge + " " + agent.DisplayName).Height(21).PadX(7).Radius(agentRadiusSM).
					Background(tokens.warningSoft).Items(ui.Center).Shrink(0).
					Hover(ui.Look{}.Background(tokens.warningBorder))
				badge.Children(func() {
					ui.Text(copyText.missingBadge).FontSize(10.5).Weight(gfx.WeightMedium).Color(tokens.warningText).Shrink(0)
				})
				checkClicked = badge.Clicked()
			}
			ui.Icon(icons.ChevronRight).Size(13, 13).Color(tokens.textMuted).Shrink(0)
		})
	})

	switch {
	case updateClicked:
		ui.After(func() { a.cli.UpdateAgentCLI(agent) })
	case checkClicked:
		ui.After(func() { a.cli.CheckAgentCLI(agent) })
	case card.Clicked():
		ui.After(func() { a.startConversation(p, agent, "") })
	}
}

func (a *Chat) launcherUnavailableCard(agent agents.CatalogAgent, tokens agentTokens, copyText launcherCopy, ringWidth float32, ringColor gfx.Color) {
	reason := copyText.reasonNoNative
	if !agent.MayRun {
		reason = copyText.reasonNotAllowed
	}
	tint := a.agentBadgeTintOf(agent.Key())

	ui.Row().FillWidth().Radius(agentRadiusMD).Border(1, tokens.borderSubtle).
		Background(tokens.surface).PadSides(9, 10, 9, 10).Gap(10).Items(ui.Center).Children(func() {
		ui.Row().Size(launcherIconBoxSize, launcherIconBoxSize).Radius(agentRadiusMD).
			Background(tint.background).Opacity(0.48).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(a.Icon(agent.Key())).Size(launcherIconGlyphSize, launcherIconGlyphSize).Color(tint.ink)
		})
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(agent.DisplayName).FillWidth().FontSize(13).Weight(gfx.WeightMedium).Color(tokens.textMuted).Ellipsis()
			ui.Text(reason).FillWidth().FontSize(11).Color(tokens.textMuted).Ellipsis()
		})
		if agent.PluginID != "" {
			settingsBtn := ui.ButtonBase(copyText.settings+" "+agent.DisplayName).Height(24).PadX(8).Radius(agentRadiusSM).
				Border(1, tokens.border).Items(ui.Center).Shrink(0).
				Hover(ui.Look{}.Background(tokens.surfaceHover)).
				Focus(ui.Look{}.Ring(ringWidth, ringColor))
			settingsBtn.Children(func() {
				ui.Text(copyText.settings).FontSize(11).Weight(gfx.WeightMedium).Color(tokens.textSecondary)
			})
			if settingsBtn.Clicked() {
				pluginID := agent.PluginID
				ui.After(func() { a.host.OpenPluginSettings(pluginID) })
			}
		}
	})
}

func launcherStatusLine(cli AgentCLIStatus, tokens agentTokens, copyText launcherCopy) (dot gfx.Color, version, label string) {
	if cli.Current != "" {
		if strings.HasPrefix(cli.Current, "v") || strings.HasPrefix(cli.Current, "V") {
			version = cli.Current
		} else {
			version = "v" + cli.Current
		}
	}
	switch {
	case cli.Updating:
		return tokens.warning, version, copyText.updating
	case cli.Checking:
		return tokens.textMuted, version, copyText.checking
	case cli.State == "outdated":
		return tokens.warning, version, copyText.cliOutdated
	case cli.State == "missing":
		return tokens.warning, "", copyText.cliMissing
	case cli.State == "error":
		return tokens.textMuted, version, copyText.cliUnavailable
	default:
		return tokens.success, version, copyText.ready
	}
}
