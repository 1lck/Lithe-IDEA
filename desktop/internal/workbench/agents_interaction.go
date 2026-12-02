package workbench

import (
	"context"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Note: .agents/notes/implemented/architecture/2026-11-30-agent-turn-interaction-and-delivery.md
// updateAgentQueue sends the user's remove or resume action. Core schedules the turns.
func (a *App) updateAgentQueue(p *project, conversation *agentConversation, remove string, resume bool) {
	if conversation.queueBusy || !conversation.transcript.Live() || a.refuseAgent(p, "agents_queue", nil) {
		return
	}
	a.performed("agents.updateQueue", surfaceButton)
	conversation.queueBusy = true
	kernel, session := a.agentKernel, conversation.transcript.Session
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		err := kernel.UpdateQueue(ctx, session, remove, resume)
		return func(a *App) {
			conversation.queueBusy = false
			if err != nil {
				a.agentInteractionFailed("agents_queue", err)
			}
		}
	})
}

func (a *App) agentInteractionFailed(operation string, err error) {
	a.operationFailed(operation, err)
	a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.requestFailed", map[string]string{"reason": a.agentFailure(err)}))
}

func (conversation *agentConversation) questionDraft(request, question string) *agents.QuestionAnswer {
	if conversation.questionDrafts == nil {
		conversation.questionDrafts = map[string]map[string]*agents.QuestionAnswer{}
	}
	if conversation.questionDrafts[request] == nil {
		conversation.questionDrafts[request] = map[string]*agents.QuestionAnswer{}
	}
	if conversation.questionDrafts[request][question] == nil {
		conversation.questionDrafts[request][question] = &agents.QuestionAnswer{Question: question}
	}
	return conversation.questionDrafts[request][question]
}

func (a *App) answerAgentQuestion(p *project, conversation *agentConversation, request agents.QuestionRequest, cancelled bool) {
	if conversation.questionAnswering != "" || !conversation.transcript.Live() || a.refuseAgent(p, "agents_question", nil) {
		return
	}
	a.performed("agents.respondQuestion", surfaceButton)
	var answers []agents.QuestionAnswer
	if !cancelled {
		for _, question := range request.Questions {
			draft := *conversation.questionDraft(request.Request, question.ID)
			draft.Options = slices.Clone(draft.Options)
			answers = append(answers, draft)
		}
	}
	conversation.questionAnswering = request.Request
	kernel, session := a.agentKernel, conversation.transcript.Session
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		err := kernel.RespondQuestion(ctx, session, request.Request, answers, cancelled)
		return func(a *App) {
			conversation.questionAnswering = ""
			if err != nil {
				a.agentInteractionFailed("agents_question", err)
			}
		}
	})
}

// agentQuestions shows one bounded form aligned with agentPending's card craft: agent icon/title
// header, 1/N count badge, framed question blocks with single-select radio rows or multi-select
// checkboxes (both surfacing option descriptions), framed text area, and primary/quiet footer
// buttons. All answer eligibility is checked again by Core.
func (a *App) agentQuestions(c ui.C, p *project, conversation *agentConversation) {
	state := conversation.transcript.Interaction
	if state == nil || len(state.Questions) == 0 {
		return
	}
	request := state.Questions[0]
	lang, tones := a.language(), a.agentTones()
	disabled := state.Stopping || conversation.questionAnswering != "" || slices.Contains(state.Answering, request.Request)
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 6, 12).Children(func() {
		ui.Column(c).FillWidth().Radius(agentPermissionRadius).Border(1, tones.lineStrong).Background(tones.surface1).
			Shadow(gfx.ShadowSM).PadX(12).PadY(10).Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.MessageSquare).Size(14, 14).Color(tones.accentText).Shrink(0)
				ui.Wrap(c, i18n.SharedFormat(lang, "desktop.agents.question.ask", map[string]string{"agent": conversation.agent.DisplayName})).
					FontSize(agentPermissionFontSize).Weight(gfx.WeightSemibold).Color(a.colors.Text).Grow(1).Shrink(1).MinWidth(0)
				countTip := i18n.SharedFormat(lang, "desktop.agents.question.count", map[string]string{"count": strconv.Itoa(len(state.Questions))})
				ui.Row(c.Part("count")).Shrink(0).Hit(ui.ID(c.Part("count")), countTip).Tooltip(countTip).Children(func() {
					ui.Text(c, "1/"+strconv.Itoa(len(state.Questions))).FontSize(agentMetaFontSize).Color(a.colors.Subtle)
				})
			})
			// A request has at most eight questions with sixteen options each.
			ui.Scroll(c.Part(request.Request)).Scrollbars().FillWidth().MaxHeight(230).Children(func() {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					for _, question := range request.Questions {
						ui.Column(c.Part(question.ID)).FillWidth().Radius(8).Border(1, tones.line).Background(a.colors.Editor).
							PadX(9).PadY(8).Gap(6).Children(func() {
							draft := conversation.questionDraft(request.Request, question.ID)
							if question.Title != "" {
								ui.Text(c, question.Title).FontSize(agentPlanFontSize).Weight(gfx.WeightSemibold).Color(a.colors.Text).FillWidth()
							}
							if question.Text != "" {
								ui.Wrap(c, question.Text).FontSize(agentCommandFontSize).Color(a.colors.Subtle).FillWidth()
							}
							if len(question.Options) > 0 {
								ui.Column(c.Part("options")).FillWidth().Gap(4).Children(func() {
									for _, option := range question.Options {
										selected := slices.Contains(draft.Options, option.ID)
										if !question.Multiple {
											a.agentQuestionRadioOption(c.Key(option.ID), option, selected, disabled, func() {
												if selected {
													draft.Options = nil
												} else {
													draft.Options = []string{option.ID}
												}
											})
											continue
										}
										ui.Column(c.Part(option.ID)).FillWidth().Gap(2).Children(func() {
											if ui.Checkbox(c.Key(option.ID), &selected, option.Label).Tooltip(option.Description).Disabled(disabled).Changed() {
												if selected {
													draft.Options = append(draft.Options, option.ID)
												} else {
													draft.Options = slices.DeleteFunc(draft.Options, func(id string) bool { return id == option.ID })
												}
											}
											if option.Description != "" {
												ui.Wrap(c, option.Description).FontSize(agentMetaFontSize).Color(a.colors.Subtle).PadSides(0, 4, 0, 22).FillWidth()
											}
										})
									}
								})
							}
							if question.AllowText {
								ui.Column(c.Part("text-wrap")).FillWidth().Radius(7).Border(1, tones.line).Background(tones.surface1).
									PadSides(2, 4, 2, 4).Children(func() {
									ui.TextArea(c.Key("answer"), &draft.Text, question.Title, i18n.Shared(lang, "desktop.agents.question.text")).
										FillWidth().AutoGrow(3).Border(0, gfx.Color{}).Background(gfx.Color{}).Shadow(gfx.ShadowNone).Disabled(disabled)
								})
							}
						})
					}
				})
			})
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Spacer(c)
				cancelLabel := i18n.Shared(lang, "desktop.agents.question.cancel")
				cancelBtn := ui.ButtonBase(c.Key("cancel"), cancelLabel).Height(agentPermissionButtonHeight).PadX(11).Radius(7).
					Items(ui.Center).Justify(ui.Center).Background(a.colors.Editor).Border(1, tones.lineStrong).Disabled(disabled).
					Hover(ui.Look{}.Background(tones.surface2)).Pressed(ui.Look{}.Background(tones.active)).
					Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
				cancelBtn.Children(func() {
					ui.Text(c, cancelLabel).FontSize(agentPlanFontSize).Weight(gfx.WeightMedium).Color(a.colors.Text)
				})
				if !disabled && cancelBtn.Clicked() {
					c.After(func() { a.answerAgentQuestion(p, conversation, request, true) })
				}
				submitLabel := i18n.Shared(lang, "desktop.agents.question.submit")
				rest := components.ButtonRecipe(a.theme, components.ButtonDefault, gfx.State{})
				hover := components.ButtonRecipe(a.theme, components.ButtonDefault, gfx.State{Hovered: true})
				pressed := components.ButtonRecipe(a.theme, components.ButtonDefault, gfx.State{Pressed: true})
				submitBtn := ui.ButtonBase(c.Key("submit"), submitLabel).Height(agentPermissionButtonHeight).PadX(12).Gap(5).Radius(7).
					Items(ui.Center).Justify(ui.Center).Background(rest.Background).Border(1, rest.Background).Disabled(disabled).
					Hover(ui.Look{}.Background(hover.Background).Border(hover.Background)).
					Pressed(ui.Look{}.Background(pressed.Background).Border(pressed.Background)).
					Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
				submitBtn.Children(func() {
					ui.Icon(c, icons.Check).Size(13, 13).Color(rest.Foreground).Shrink(0)
					ui.Text(c, submitLabel).FontSize(agentPlanFontSize).Weight(gfx.WeightMedium).Color(rest.Foreground)
				})
				if !disabled && submitBtn.Clicked() {
					c.After(func() { a.answerAgentQuestion(p, conversation, request, false) })
				}
			})
		})
	})
}

// agentQuestionRadioOption declares one single-choice row inside a question block: a radio
// indicator, the option's label, and its description when the agent supplied one.
func (a *App) agentQuestionRadioOption(c ui.C, option agents.QuestionOption, selected, disabled bool, onClick func()) {
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	row := ui.ButtonBase(c, option.Label).FillWidth().PadSides(6, 9, 6, 9).Gap(8).Radius(7).Items(ui.Start).
		Border(1, tones.line).Background(tones.surface1).Disabled(disabled).
		Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if option.Description != "" {
		row = row.Tooltip(option.Description)
	}
	if selected {
		row = row.Background(tones.accentSoft).Border(1, a.colors.Accent).
			Hover(ui.Look{}.Background(tones.accentHover).Border(a.colors.Accent))
	}
	row.Children(func() {
		ringColor := tones.lineStrong
		if selected {
			ringColor = a.colors.Accent
		}
		ui.Row(c).Size(14, 14).Radius(7).Border(1.5, ringColor).Items(ui.Center).Justify(ui.Center).Shrink(0).MarginTop(1).Children(func() {
			if selected {
				ui.Row(c).Size(6, 6).Radius(3).Background(a.colors.Accent)
			}
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			weight := gfx.WeightRegular
			if selected {
				weight = gfx.WeightMedium
			}
			ui.Text(c, option.Label).FontSize(agentCommandFontSize).Weight(weight).Color(a.colors.Text).FillWidth()
			if option.Description != "" {
				ui.Wrap(c, option.Description).FontSize(agentMetaFontSize).Color(a.colors.Subtle).FillWidth()
			}
		})
	})
	if !disabled && row.Clicked() {
		c.After(onClick)
	}
}

// agentQueue declares the queued follow-up prompts card above the prompt card, styled in the
// same surface/hairline language as agentPlanCap.
func (a *App) agentQueue(c ui.C, p *project, conversation *agentConversation) {
	state := conversation.transcript.Interaction
	if state == nil || len(state.Queue) == 0 {
		return
	}
	lang, tones := a.language(), a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 4, 12).Children(func() {
		ui.Column(c).FillWidth().Radius(agentChangedRadius).Border(1, tones.line).Background(tones.surface1).Pad(1).Clip().Children(func() {
			ui.Row(c).FillWidth().Height(30).PadX(10).Gap(6).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.ListChecks).Size(13, 13).Color(a.colors.Subtle).Shrink(0)
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.queue.count", map[string]string{"count": strconv.Itoa(len(state.Queue))})).
					FontSize(agentPlanFontSize).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				if state.Paused {
					ui.Row(c).PadSides(2, 6, 2, 6).Radius(99).Background(tones.surface2).Shrink(0).Children(func() {
						ui.Text(c, i18n.Shared(lang, "desktop.agents.queue.paused")).FontSize(10).Weight(gfx.WeightSemibold).Color(a.colors.Warning)
					})
					resumeLabel := i18n.Shared(lang, "desktop.agents.queue.resume")
					resumeDisabled := conversation.queueBusy || state.Stopping
					resume := ui.ButtonBase(c.Key("resume"), resumeLabel).Height(22).PadX(8).Gap(4).Radius(6).Items(ui.Center).
						Background(tones.accentSoft).Disabled(resumeDisabled).Tooltip(resumeLabel).
						Hover(ui.Look{}.Background(tones.accentHover)).Pressed(ui.Look{}.Background(tones.accentHover)).
						Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
					resume.Children(func() {
						ui.Icon(c, icons.Play).Size(10, 10).Color(tones.accentText).Shrink(0)
						ui.Text(c, resumeLabel).FontSize(11).Weight(gfx.WeightMedium).Color(tones.accentText)
					})
					if !resumeDisabled && resume.Clicked() {
						c.After(func() { a.updateAgentQueue(p, conversation, "", true) })
					}
				}
			})
			ui.Divider(c).Background(tones.line)
			ui.Scroll(c.Part("items")).Scrollbars().FillWidth().MaxHeight(96).Children(func() {
				ui.Column(c).FillWidth().PadY(3).Gap(1).Children(func() {
					removeLabel := i18n.Shared(lang, "desktop.agents.queue.remove")
					for i, input := range state.Queue {
						ui.Row(c.Part(input.ID)).FillWidth().Height(26).PadSides(0, 6, 0, 10).Gap(6).Items(ui.Center).Children(func() {
							ui.Text(c, strconv.Itoa(i+1)+".").FontSize(agentMetaFontSize).Mono().Color(tones.muted).Shrink(0)
							preview := agentFirstLine(input.Text)
							if preview == "" {
								count := strconv.Itoa(len(input.Attachments))
								if len(input.Attachments) == 1 {
									preview = i18n.SharedFormat(lang, "desktop.agents.queue.attachmentsOne", map[string]string{"count": count})
								} else {
									preview = i18n.SharedFormat(lang, "desktop.agents.queue.attachments", map[string]string{"count": count})
								}
							}
							ui.Text(c, preview).FontSize(agentCommandFontSize).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
							remove := ui.ButtonBase(c.Key("remove"), removeLabel).Size(22, 22).Radius(6).Items(ui.Center).Justify(ui.Center).
								Shrink(0).Disabled(conversation.queueBusy).Tooltip(removeLabel).
								Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
								Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
							remove.Children(func() {
								ui.Icon(c, icons.X).Size(12, 12).Color(a.colors.Subtle).StateFrom(remove).Hover(ui.Look{}.Color(a.colors.Text))
							})
							if !conversation.queueBusy && remove.Clicked() {
								id := input.ID
								c.After(func() { a.updateAgentQueue(p, conversation, id, false) })
							}
						})
					}
				})
			})
		})
	})
}
