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
// updateAgentQueue sends the user's remove, move, steer or resume action. Core schedules the
// turns and checks the queue and the turn again, so an input that left the queue meanwhile
// fails there rather than here. done, when set, runs once Core took the update.
func (a *App) updateAgentQueue(p *project, conversation *agentConversation, update agents.QueueUpdate, surface actionSurface, done func()) {
	if conversation.queueBusy || !conversation.transcript.Live() || a.refuseAgent(p, "agents_queue", nil) {
		return
	}
	a.performed("agents.updateQueue", surface)
	conversation.queueBusy = true
	kernel, session := a.agentKernel, conversation.transcript.Session
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		err := kernel.UpdateQueue(ctx, session, update)
		return func(a *App) {
			conversation.queueBusy = false
			if err != nil {
				a.agentInteractionFailed("agents_queue", err)
				return
			}
			if done != nil {
				done()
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
	lang, tokens := a.language(), a.agentTokens()
	disabled := state.Stopping || conversation.questionAnswering != "" || slices.Contains(state.Answering, request.Request)
	ui.Column(c).FillWidth().Shrink(0).Radius(agentRadiusLG).Border(1, tokens.accentBorder).
		Background(tokens.elevated).Clip().Shadow(gfx.ShadowSM).Children(func() {
		ui.Row(c).FillWidth().MinHeight(34).PadX(11).PadY(8).Gap(8).Items(ui.Center).Background(tokens.accentSoft).Children(func() {
			ui.Wrap(c, i18n.SharedFormat(lang, "desktop.agents.dock.questionAsk", map[string]string{"agent": conversation.agent.DisplayName})).
				FontSize(12).LineHeight(18).Weight(gfx.WeightSemibold).Color(tokens.accentText).Grow(1).Shrink(1).MinWidth(0)
			count := strconv.Itoa(len(state.Questions))
			countTip := i18n.SharedFormat(lang, "desktop.agents.question.count", map[string]string{"count": count})
			ui.Row(c.Part("count")).Shrink(0).Hit(ui.ID(c.Part("count")), countTip).Tooltip(countTip).Children(func() {
				a.agentCountPill(c, "1/"+count, tokens.accentBorder, tokens.accentText)
			})
		})
		ui.Divider(c).Background(tokens.accentBorder)
		// A request has at most eight questions with sixteen options each.
		scrollBox := ui.Scroll(c.Part(request.Request)).Scrollbars().FillWidth().MaxHeight(240)
		scrollBox.Children(func() {
			rightInset := float32(11)
			if conversation.questionGutter {
				rightInset += 7
			}
			ui.Column(c).FillWidth().PadSides(10, rightInset, 10, 11).Gap(10).Children(func() {
				for _, question := range request.Questions {
					qc := c.Part(question.ID)
					draft := conversation.questionDraft(request.Request, question.ID)
					if question.Title != "" || question.Text != "" || len(question.Options) > 0 {
						ui.Column(qc).FillWidth().Radius(agentRadiusMD).Border(1, tokens.borderSubtle).Background(a.colors.Editor).
							PadSides(9, 10, 9, 10).Gap(6).Children(func() {
							if question.Title != "" {
								ui.Wrap(qc, question.Title).FontSize(12).LineHeight(18).Weight(gfx.WeightSemibold).Color(tokens.textPrimary).FillWidth()
							}
							if question.Text != "" {
								ui.Wrap(qc, question.Text).FontSize(12).LineHeight(18).Color(tokens.textSecondary).FillWidth()
							}
							for _, option := range question.Options {
								selected := slices.Contains(draft.Options, option.ID)
								if a.agentDockQuestionOption(qc.Key(option.ID), option, question.Multiple, selected, disabled, tokens) {
									c.After(func() {
										if selected && !question.Multiple {
											draft.Options = nil
										} else if selected {
											draft.Options = slices.DeleteFunc(draft.Options, func(id string) bool { return id == option.ID })
										} else if question.Multiple {
											draft.Options = append(draft.Options, option.ID)
										} else {
											draft.Options = []string{option.ID}
										}
									})
								}
							}
						})
					}
					if question.AllowText {
						ui.TextArea(qc.Key("answer"), &draft.Text, question.Title, i18n.Shared(lang, "desktop.agents.dock.questionText")).
							FillWidth().AutoGrow(3).MinHeight(34).PadX(8).PadY(6).FontSize(12).Color(tokens.textPrimary).
							Radius(agentRadiusSM).Border(1, tokens.border).Background(tokens.elevated).Shadow(gfx.ShadowNone).Disabled(disabled).
							Focus(ui.Look{}.Border(tokens.accent))
					}
				}
			})
		})
		scroll := scrollBox.ScrollState()
		overflow := scroll.Content > scroll.Viewport
		if conversation.questionGutter != overflow {
			conversation.questionGutter = overflow
			a.invalidator.Invalidate()
		}
		ui.Divider(c).Background(tokens.borderSubtle)
		ui.Row(c).FillWidth().PadX(11).PadY(8).Gap(6).Items(ui.Center).Justify(ui.End).Children(func() {
			style := agentButtonStyle{disabled: disabled}
			if a.agentButton(c.Key("cancel"), agentButtonSecondary, i18n.Shared(lang, "desktop.agents.dock.questionSkip"), style) {
				c.After(func() { a.answerAgentQuestion(p, conversation, request, true) })
			}
			if a.agentButton(c.Key("submit"), agentButtonPrimary, i18n.Shared(lang, "desktop.agents.dock.questionSubmit"), style) {
				c.After(func() { a.answerAgentQuestion(p, conversation, request, false) })
			}
		})
	})
}

// agentDockQuestionOption keeps native checkbox semantics while applying the same row
// layout to single-choice and multiple-choice answers.
func (a *App) agentDockQuestionOption(c ui.C, option agents.QuestionOption, multiple, selected, disabled bool, tokens agentTokens) bool {
	var row ui.Box
	checked := selected
	if multiple {
		row = ui.CheckboxBase(c, &checked, option.Label)
	} else {
		row = ui.ButtonBase(c, option.Label)
	}
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	row = row.FillWidth().PadSides(6, 8, 6, 8).Gap(8).Radius(agentRadiusSM).Border(1, gfx.Color{}).Items(ui.Start).
		Disabled(disabled).Tooltip(option.Description).Hover(ui.Look{}.Background(tokens.surfaceHover)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if selected {
		row = row.Background(tokens.accentSoft).Border(1, tokens.accentBorder).
			Hover(ui.Look{}.Background(tokens.accentSoft).Border(tokens.accentBorder))
	}
	row.Children(func() {
		ring, radius := tokens.borderStrong, float32(7)
		if selected {
			ring = tokens.accent
		}
		if multiple {
			radius = 3
		}
		indicator := ui.Row(c).Size(14, 14).Radius(radius).Border(1.5, ring).Items(ui.Center).Justify(ui.Center).Shrink(0).MarginTop(2)
		if selected {
			if multiple {
				indicator.Background(tokens.accent).Children(func() {
					ui.Text(c, i18n.Shared(a.language(), "desktop.agents.dock.questionChecked")).FontSize(10).Color(agentOnAccent)
				})
			} else {
				indicator.Children(func() { ui.Row(c).Size(7, 7).Radius(3.5).Background(tokens.accent) })
			}
		}
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Wrap(c, option.Label).FontSize(12).LineHeight(16.5).Weight(gfx.WeightMedium).Color(tokens.textPrimary).FillWidth()
			if option.Description != "" {
				ui.Wrap(c, option.Description).FontSize(11).LineHeight(15).Color(tokens.textSecondary).FillWidth()
			}
		})
	})
	if multiple {
		return !disabled && row.Changed()
	}
	return !disabled && row.Clicked()
}

// agentQueueRowHeight is the height of one queued input; agentQueueRows how many the card
// shows before its list scrolls.
const (
	agentQueueRowHeight = 35
	agentQueueRows      = 4
)

// agentQueue declares the queued inputs card above the prompt card, styled in the same
// surface/hairline language as agentPlanCap. The header folds the rows away; each row is
// dragged (or moved with Alt and the arrows) to another place, edited back into the prompt
// field, deleted, or sent now. Every change goes to Core, which owns the order, and shows when
// Core's next interaction state arrives.
func (a *App) agentQueue(c ui.C, p *project, conversation *agentConversation) {
	state := conversation.transcript.Interaction
	if state == nil || len(state.Queue) == 0 {
		return
	}
	queue := state.Queue
	lang, tones := a.language(), a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	count := i18n.SharedFormat(lang, "desktop.agents.queue.count", map[string]string{"count": strconv.Itoa(len(queue))})
	queuedHint := i18n.Shared(lang, "desktop.agents.queue.afterCurrent")
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		ui.Column(c).FillWidth().Radius(agentRadiusLG).Border(1, tones.lineStrong).Background(tones.surface1).Clip().Children(func() {
			ui.Row(c).FillWidth().Height(30).PadSides(0, 10, 0, 10).Gap(8).Items(ui.Center).Background(tones.surface2).Children(func() {
				foldLabel := i18n.Shared(lang, "desktop.agents.queue.collapse")
				chevron := icons.ChevronDown
				if conversation.queueFolded {
					foldLabel, chevron = i18n.Shared(lang, "desktop.agents.queue.expand"), icons.ChevronRight
				}
				fold := ui.ButtonBase(c.Key("fold"), foldLabel).Height(24).PadX(6).Gap(4).Radius(6).Items(ui.Center).
					Shrink(1).MinWidth(0).Tooltip(foldLabel).
					Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
					Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
				fold.Children(func() {
					ui.Text(c, count).FontSize(11.5).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
					if !state.Paused {
						ui.Text(c, queuedHint).FontSize(11).Color(tones.muted).Ellipsis().Shrink(1).MinWidth(0)
					}
					ui.Icon(c, chevron).Size(12, 12).Color(a.colors.Subtle).Shrink(0)
				})
				if fold.Clicked() {
					c.After(func() { conversation.queueFolded = !conversation.queueFolded })
				}
				ui.Spacer(c)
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
						c.After(func() { a.updateAgentQueue(p, conversation, agents.QueueUpdate{Resume: true}, surfaceButton, nil) })
					}
				}
			})
			if conversation.queueFolded {
				return
			}
			ui.Divider(c).Background(tones.line)
			a.agentQueueList(c, p, conversation, state, count)
		})
	})
}

// agentQueueList declares the rows of the queued inputs, in Core's order.
func (a *App) agentQueueList(c ui.C, p *project, conversation *agentConversation, state *agents.InteractionState, label string) {
	queue := state.Queue
	lang, tones := a.language(), a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	list := &conversation.queueList
	list.Key = func(i int) int { return conversation.queueKey(queue[i].ID) }
	list.Label = func(i int) string { return agentQueuedPreview(lang, queue[i]) }
	// A row's label is a sentence, not a first letter to jump by.
	list.NoTypeahead = true
	list.Glide = a.theme.Transition
	list.Reorder = func(rows []int, to int) {
		if len(rows) != 1 || conversation.queueBusy {
			return
		}
		// The list names the row the input goes before, counted with the input still in place;
		// Core reinserts it at that place once it is taken out.
		if to > rows[0] {
			to--
		}
		// The list calls Reorder outside the paint, after a drop or on Alt with Up or Down.
		a.updateAgentQueue(p, conversation, agents.QueueUpdate{Move: queue[rows[0]].ID, To: to}, surfaceDragDrop, nil)
	}
	editLabel := i18n.Shared(lang, "desktop.agents.queue.edit")
	removeLabel := i18n.Shared(lang, "desktop.agents.queue.remove")
	sendLabel := i18n.Shared(lang, "desktop.agents.queue.sendNow")
	busy := conversation.queueBusy
	height := float32(min(len(queue), agentQueueRows)) * agentQueueRowHeight
	ui.List(c.Part("items"), list, len(queue), func(row ui.ListRow) {
		input := queue[row.Index]
		rc := row.C
		item := row.Element.FillWidth().Height(agentQueueRowHeight).PadSides(6, 8, 6, 8).Gap(6).Items(ui.Center).
			Hover(ui.Look{}.Background(tones.hover))
		if row.Focused() {
			item.Background(tones.hover)
		}
		item.Children(func() {
			ui.Icon(rc, icons.GripVertical).Size(11, 11).Color(tones.muted).Shrink(0)
			if row.Index > 0 {
				if a.agentQueueMoveButton(rc.Key("up"), "↑", busy) {
					c.After(func() {
						a.updateAgentQueue(p, conversation, agents.QueueUpdate{Move: input.ID, To: row.Index - 1}, surfaceButton, nil)
					})
				}
			}
			if row.Index < len(queue)-1 {
				if a.agentQueueMoveButton(rc.Key("down"), "↓", busy) {
					c.After(func() {
						a.updateAgentQueue(p, conversation, agents.QueueUpdate{Move: input.ID, To: row.Index + 1}, surfaceButton, nil)
					})
				}
			}
			ui.Text(rc, agentQueuedPreview(lang, input)).FontSize(agentCommandFontSize).Color(a.colors.Text).
				Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			if a.agentQueueIconButton(rc.Key("edit"), icons.Pencil, editLabel, i18n.Shared(lang, "desktop.agents.queue.editHelp"), busy) {
				id, text := input.ID, input.Text
				attachments, references := slices.Clone(input.Attachments), slices.Clone(input.References)
				canvas := rc.Canvas()
				c.After(func() {
					a.updateAgentQueue(p, conversation, agents.QueueUpdate{Remove: id}, surfaceButton, func() {
						conversation.restoreInput(text, attachments, references...)
						canvas.RequestFocusOnce(conversation.composer.fieldID)
					})
				})
			}
			if a.agentQueueIconButton(rc.Key("remove"), icons.Trash2, removeLabel, removeLabel, busy) {
				id := input.ID
				c.After(func() { a.updateAgentQueue(p, conversation, agents.QueueUpdate{Remove: id}, surfaceButton, nil) })
			}
			send, sendHelp, canSend := agentQueueSendNow(lang, state, input.ID)
			disabled := busy || !canSend
			now := ui.ButtonBase(rc.Key("sendNow"), sendLabel).Height(22).PadX(6).Gap(3).Radius(6).Items(ui.Center).Shrink(0).
				Disabled(disabled).Tooltip(sendHelp).
				Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
				Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
			now.Children(func() {
				color := a.colors.Subtle
				if disabled {
					color = tones.muted
				}
				ui.Icon(rc, icons.CornerDownRight).Size(11, 11).Color(color).Shrink(0)
				ui.Text(rc, sendLabel).FontSize(11).Weight(gfx.WeightMedium).Color(color)
			})
			if !disabled && now.Clicked() {
				c.After(func() { a.updateAgentQueue(p, conversation, send, surfaceButton, nil) })
			}
		})
	}).Label(label).Scrollbars().FillWidth().Height(height)
}

// agentQueueMoveButton draws one reorder arrow in a queued row.
func (a *App) agentQueueMoveButton(c ui.C, label string, disabled bool) bool {
	tones := a.agentTones()
	button := ui.ButtonBase(c, label).Size(19, 22).Radius(4).Items(ui.Center).Justify(ui.Center).
		Disabled(disabled).Tooltip(label).Hover(ui.Look{}.Background(tones.active))
	button.Children(func() { ui.Text(c, label).FontSize(11).Color(a.colors.Subtle) })
	return !disabled && button.Clicked()
}

// agentQueueIconButton declares one of a queued row's icon buttons and reports its click.
func (a *App) agentQueueIconButton(c ui.C, icon gfx.Icon, label, help string, disabled bool) bool {
	tones := a.agentTones()
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Size(22, 22).Radius(6).Items(ui.Center).Justify(ui.Center).Shrink(0).
		Disabled(disabled).Tooltip(help).
		Hover(ui.Look{}.Background(tones.hover)).Pressed(ui.Look{}.Background(tones.active)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	button.Children(func() {
		ui.Icon(c, icon).Size(12, 12).Color(a.colors.Subtle).StateFrom(button).Hover(ui.Look{}.Color(a.colors.Text))
	})
	return !disabled && button.Clicked()
}

// agentQueueSendNow is what sending queued input id now asks of Core: an agent that takes input
// during a turn gets it in the turn in progress (Core refuses it if that turn ended meanwhile);
// a queue paused between turns moves it first and resumes, so it opens the next turn. ok is
// false when neither applies, and help is the button's tooltip, which says why.
func agentQueueSendNow(lang i18n.Language, state *agents.InteractionState, id string) (update agents.QueueUpdate, help string, ok bool) {
	switch {
	case state.CanSteer && state.ActiveTurn != 0:
		return agents.QueueUpdate{Steer: id, ExpectedTurn: state.ActiveTurn}, i18n.Shared(lang, "desktop.agents.queue.sendNowHelp"), true
	case state.Paused && state.ActiveTurn == 0 && !state.Stopping:
		return agents.QueueUpdate{Move: id, To: 0, Resume: true}, i18n.Shared(lang, "desktop.agents.queue.sendNextHelp"), true
	}
	return agents.QueueUpdate{}, i18n.Shared(lang, "desktop.agents.queue.sendNowUnavailable"), false
}

// agentQueuedPreview is the line a queued input shows: its first line, or how many files it
// attaches when it has no words.
func agentQueuedPreview(lang i18n.Language, input agents.QueuedInput) string {
	if preview := agentFirstLine(input.Text); preview != "" {
		return preview
	}
	count := strconv.Itoa(len(input.Attachments))
	if len(input.Attachments) == 1 {
		return i18n.SharedFormat(lang, "desktop.agents.queue.attachmentsOne", map[string]string{"count": count})
	}
	return i18n.SharedFormat(lang, "desktop.agents.queue.attachments", map[string]string{"count": count})
}

// queueKey numbers a queued input's opaque Core ID for the queue list's row key, the same
// number for as long as the conversation is open.
func (conversation *agentConversation) queueKey(id string) int {
	if key, ok := conversation.queueKeys[id]; ok {
		return key
	}
	if conversation.queueKeys == nil {
		conversation.queueKeys = map[string]int{}
	}
	key := len(conversation.queueKeys)
	conversation.queueKeys[id] = key
	return key
}
