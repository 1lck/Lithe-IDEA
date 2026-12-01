package workbench

import (
	"context"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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

// agentQuestions shows one bounded form. All answer eligibility is checked again by Core.
func (a *App) agentQuestions(c ui.C, p *project, conversation *agentConversation) {
	state := conversation.transcript.Interaction
	if state == nil || len(state.Questions) == 0 {
		return
	}
	request := state.Questions[0]
	lang, tones := a.language(), a.agentTones()
	disabled := state.Stopping || conversation.questionAnswering != "" || slices.Contains(state.Answering, request.Request)
	ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 4, 12).Children(func() {
		ui.Column(c).FillWidth().Radius(agentPermissionRadius).Border(1, tones.lineStrong).Background(tones.surface1).Pad(10).Gap(8).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.question.ask", map[string]string{"agent": conversation.agent.DisplayName})).Grow(1).Shrink(1)
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.question.count", map[string]string{"count": strconv.Itoa(len(state.Questions))})).FontSize(agentMetaFontSize).Color(a.colors.Subtle)
			})
			// A request has at most eight questions with sixteen options each.
			ui.Scroll(c.Part(request.Request)).Scrollbars().FillWidth().MaxHeight(230).Children(func() {
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					for _, question := range request.Questions {
						ui.Column(c.Part(question.ID)).FillWidth().Gap(5).Children(func() {
							draft := conversation.questionDraft(request.Request, question.ID)
							ui.Text(c, question.Title).FillWidth()
							ui.Wrap(c, question.Text).FillWidth().Color(a.colors.Subtle)
							for _, option := range question.Options {
								selected := slices.Contains(draft.Options, option.ID)
								if ui.Checkbox(c.Key(option.ID), &selected, option.Label).Tooltip(option.Description).Disabled(disabled).Changed() {
									if selected {
										if !question.Multiple {
											draft.Options = nil
										}
										draft.Options = append(draft.Options, option.ID)
									} else {
										draft.Options = slices.DeleteFunc(draft.Options, func(id string) bool { return id == option.ID })
									}
								}
							}
							if question.AllowText {
								ui.TextArea(c.Key("answer"), &draft.Text, question.Title, i18n.Shared(lang, "desktop.agents.question.text")).FillWidth().AutoGrow(3).Disabled(disabled)
							}
						})
					}
				})
			})
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				ui.Spacer(c)
				if ui.Button(c.Key("cancel"), i18n.Shared(lang, "desktop.agents.question.cancel")).Outline().Disabled(disabled).Clicked() {
					c.After(func() { a.answerAgentQuestion(p, conversation, request, true) })
				}
				if ui.Button(c.Key("submit"), i18n.Shared(lang, "desktop.agents.question.submit")).Disabled(disabled).Clicked() {
					c.After(func() { a.answerAgentQuestion(p, conversation, request, false) })
				}
			})
		})
	})
}

func (a *App) agentQueue(c ui.C, p *project, conversation *agentConversation) {
	state := conversation.transcript.Interaction
	if state == nil || len(state.Queue) == 0 {
		return
	}
	lang, tones := a.language(), a.agentTones()
	ui.Column(c).FillWidth().Shrink(0).PadSides(4, 12, 2, 12).Children(func() {
		ui.Column(c).FillWidth().Radius(8).Border(1, tones.line).Background(tones.surface1).Pad(8).Gap(5).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(c, i18n.SharedFormat(lang, "desktop.agents.queue.count", map[string]string{"count": strconv.Itoa(len(state.Queue))})).Grow(1).Shrink(1)
				if state.Paused {
					ui.Text(c, i18n.Shared(lang, "desktop.agents.queue.paused")).FontSize(agentMetaFontSize).Color(a.colors.Subtle)
					if ui.Button(c.Key("resume"), i18n.Shared(lang, "desktop.agents.queue.resume")).Outline().Disabled(conversation.queueBusy || state.Stopping).Clicked() {
						c.After(func() { a.updateAgentQueue(p, conversation, "", true) })
					}
				}
			})
			ui.Scroll(c.Part("items")).Scrollbars().FillWidth().MaxHeight(96).Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					for _, input := range state.Queue {
						ui.Row(c.Part(input.ID)).FillWidth().Items(ui.Center).Gap(6).Children(func() {
							preview := agentFirstLine(input.Text)
							if preview == "" {
								count := strconv.Itoa(len(input.Attachments))
								if len(input.Attachments) == 1 {
									preview = i18n.SharedFormat(lang, "desktop.agents.queue.attachmentsOne", map[string]string{"count": count})
								} else {
									preview = i18n.SharedFormat(lang, "desktop.agents.queue.attachments", map[string]string{"count": count})
								}
							}
							ui.Text(c, preview).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
							if ui.Button(c.Key("remove"), i18n.Shared(lang, "desktop.agents.queue.remove")).Ghost().Disabled(conversation.queueBusy).Clicked() {
								c.After(func() { a.updateAgentQueue(p, conversation, input.ID, false) })
							}
						})
					}
				})
			})
		})
	})
}
