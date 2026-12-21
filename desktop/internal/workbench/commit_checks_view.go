package workbench

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (a *App) drawCommitCheckOptions(p *project, isBusy func() bool, caps preCommitCheckCapabilities) {
	lang := a.language()
	busy := isBusy != nil && isBusy()
	a.commitOptionHeading(i18n.Shared(lang, "desktop.commitChecks.optionsHeading"))
	checkRow := func(part string, value, block *bool, label, help string) bool {
		changed := false
		ui.Part(part)
		ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
			if busy {
				// Use a separate identity bound to a local copy so busy transitions
				// cannot mutate settings from an in-flight pointer or keyboard event.
				shown := *value
				ui.Part("check-disabled")
				ui.Checkbox(&shown, label).Disabled(true)
			} else {
				ui.Part("check")
				changed = ui.Checkbox(value, label).Changed()
			}
			a.commitOptionHelp(help)
			ui.Spacer()
			if *value {
				modeLabel := i18n.Shared(lang, "desktop.commitChecks.modeWarn")
				if *block {
					modeLabel = i18n.Shared(lang, "desktop.commitChecks.modeBlock")
				}
				ui.Part("mode")
				btn := ui.Button(modeLabel).Small().Shrink(0).Disabled(busy).
					Tooltip(i18n.Shared(lang, "desktop.commitChecks.blockToggleHelp"))
				if *block {
					btn = btn.Outline()
				} else {
					btn = btn.Ghost()
				}
				if btn.Clicked() && !busy {
					ui.After(func() {
						if isBusy != nil && isBusy() {
							return
						}
						*block = !*block
						a.saveSettings()
					})
				}
			}
		})
		return changed
	}
	s := &a.settings
	check := !s.SkipCommitMessageChecks
	if checkRow("message", &check, &s.CommitBlockMessage, i18n.Shared(lang, "desktop.commitChecks.checkMessage"), i18n.Shared(lang, "desktop.commitChecks.checkMessageHelp")) {
		s.SkipCommitMessageChecks = !check
		a.saveSettings()
	}
	if caps.allowTODO && checkRow("todo", &s.CommitCheckTODO, &s.CommitBlockTODO, i18n.Shared(lang, "desktop.commitChecks.checkTodo"), i18n.Shared(lang, "desktop.commitChecks.checkTodoHelp")) {
		a.saveSettings()
	}
	if caps.allowAnalyze && checkRow("analyze", &s.CommitAnalyzeCode, &s.CommitBlockAnalyze, i18n.Shared(lang, "desktop.commitChecks.analyzeCode"), i18n.Shared(lang, "desktop.commitChecks.analyzeCodeHelp")) {
		a.saveSettings()
	}
	if caps.allowCodeActions {
		if checkRow("reformat", &s.CommitReformatCode, &s.CommitBlockReformat, i18n.Shared(lang, "desktop.commitChecks.reformatCode"), i18n.Shared(lang, "desktop.commitChecks.reformatCodeHelp")) {
			a.saveSettings()
		}
		if checkRow("optimize-imports", &s.CommitOptimizeImports, &s.CommitBlockOptimizeImports, i18n.Shared(lang, "desktop.commitChecks.optimizeImports"), i18n.Shared(lang, "desktop.commitChecks.optimizeImportsHelp")) {
			a.saveSettings()
		}
		if checkRow("cleanup", &s.CommitCleanupCode, &s.CommitBlockCleanup, i18n.Shared(lang, "desktop.commitChecks.cleanupCode"), i18n.Shared(lang, "desktop.commitChecks.cleanupCodeHelp")) {
			a.saveSettings()
		}
	}
	if caps.allowRunConfig {
		if checkRow("run-tests", &s.CommitRunTests, &s.CommitBlockRunTests, i18n.Shared(lang, "desktop.commitChecks.runTests"), i18n.Shared(lang, "desktop.commitChecks.runTestsHelp")) {
			a.saveSettings()
		}
		if s.CommitRunTests {
			ui.Part("run-config")
			ui.Row().FillWidth().PadLeft(20).Items(ui.Center).Children(func() {
				if p == nil || len(p.runConfigs.list) == 0 {
					ui.Text(i18n.Shared(lang, "desktop.commitChecks.noRunConfigs")).
						FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().FillWidth()
					return
				}
				choices := make([]string, 0, 1+len(p.runConfigs.list))
				labels := make(map[string]string, 1+len(p.runConfigs.list))
				choices = append(choices, "")
				labels[""] = i18n.Shared(lang, "desktop.commitChecks.runConfigNoneSelected")
				for _, cfg := range p.runConfigs.list {
					choices = append(choices, cfg.ID)
					labels[cfg.ID] = cfg.Name
				}
				selected := s.CommitRunConfigID
				if _, ok := labels[selected]; !ok && selected != "" {
					choices = append(choices, selected)
					labels[selected] = selected
				}
				selectLabel := i18n.Shared(lang, "desktop.commitChecks.runConfigSelect")
				labelOf := func(id string) string { return labels[id] }
				if busy {
					// Use a separate identity bound to a local copy so an open run-config
					// popup closes immediately when commit or VCS work starts.
					shown := selected
					ui.Part("run-config-select-disabled")
					ui.Select(&shown, choices, labelOf).Label(selectLabel).Disabled(true).FillWidth()
				} else {
					ui.Part("run-config-select")
					if ui.Select(&selected, choices, labelOf).Label(selectLabel).FillWidth().Changed() {
						s.CommitRunConfigID = selected
						a.saveSettings()
					}
				}
			})
		}
	}
}

// Claim the draft before the asynchronous template read can replace an edit, even
// when the user has deleted the last character or is composing with an IME.
func (a *App) bindCommitHistory(p *project, target commitTarget, message ui.Box) {
	cs := target.state
	h := &cs.history
	_, composing := cs.editor.Composition()
	if !h.prefilled && (message.Changed() || message.State().Focused || composing || cs.editor.RuneCount() != 0 || cs.busy) {
		h.prefilled = true
	}
	if !h.loaded && !h.loading {
		a.loadCommitHistory(p, target)
	}
	if message.Shortcut(ui.Ctrl, "m") && !cs.busy && !composing {
		ui.After(func() {
			h.open = true
			a.loadCommitHistory(p, target)
		})
	}
}

func (a *App) drawCommitHistory(p *project, target commitTarget) {
	cs, lang := target.state, a.language()
	h := &cs.history
	label := i18n.Shared(lang, "desktop.commitHistory.button")
	button, clicked := a.gitToolButton(label, icons.History, h.open, cs.busy)
	if clicked {
		h.open = !h.open
		if h.open {
			a.loadCommitHistory(p, target)
		}
	}
	ui.Popover(button, &h.open, ui.PopoverSpec{Side: components.PopoverRight, Align: ui.End, Width: 340}, func() {
		ui.Column().FillWidth().Gap(4).Children(func() {
			switch {
			case h.loading:
				ui.Text(i18n.Shared(lang, "desktop.commitHistory.loading"))
			case h.err != nil:
				ui.Paragraph(i18n.SharedFormat(lang, "desktop.commitHistory.failed", map[string]string{"reason": h.err.Error()}), 3).Color(a.colors.Warning)
			case h.template == "" && len(h.recent) == 0:
				ui.Text(i18n.Shared(lang, "desktop.commitHistory.empty"))
			default:
				if h.template != "" {
					a.commitHistoryItem(cs, i18n.Shared(lang, "desktop.commitHistory.template"), h.template)
				}
				if len(h.recent) > 0 {
					a.commitOptionHeading(i18n.Shared(lang, "desktop.commitHistory.recent"))
					list := ui.State[ui.ListState]("recent")
					ui.List(list, len(h.recent), func(row ui.ListRow) {
						value := h.recent[row.Index]
						row.Element.FillWidth().Height(32).Children(func() { a.commitHistoryItem(cs, firstLine(value), value) })
					}).Scrollbars().FillWidth().Height(float32(min(len(h.recent), 8)) * 32)
				}
			}
		})
	})
}

func (a *App) commitHistoryItem(cs *commitState, label, value string) {
	if ui.Button(label).Ghost().FillWidth().Disabled(cs.busy).Tooltip(value).Clicked() {
		ui.After(func() { a.useCommitMessage(cs, value) })
	}
}

func (a *App) commitFindingText(f core.GitCommitFinding) string {
	lang := a.language()
	switch f.Kind {
	case core.CommitFindingSubjectTooLong:
		return i18n.SharedFormat(lang, "desktop.commitChecks.subjectTooLong", map[string]string{
			"length": strconv.Itoa(f.Length), "limit": strconv.Itoa(f.Limit),
		})
	case core.CommitFindingMissingBlank:
		return i18n.Shared(lang, "desktop.commitChecks.missingBlankLine")
	case core.CommitFindingBodyLineTooLong:
		return i18n.SharedFormat(lang, "desktop.commitChecks.bodyLineTooLong", map[string]string{
			"line": strconv.Itoa(f.Line), "length": strconv.Itoa(f.Length), "limit": strconv.Itoa(f.Limit),
		})
	}
	return f.Kind
}

func (a *App) drawCommitChecks(p *project, target commitTarget) {
	cs := target.state
	a.drawCommitChecksModal(p, cs.checks, target.root, cs.busy,
		func() { a.cancelCommitChecks(cs) },
		func() { a.commitAnyway(p, target) },
	)
}

func (a *App) commitActionLabel(lang i18n.Language, kind commitActionKind) string {
	switch kind {
	case commitActionOptimizeImports:
		return i18n.Shared(lang, "desktop.commitChecks.actionOptimizeImports")
	case commitActionCleanup:
		return i18n.Shared(lang, "desktop.commitChecks.actionCleanup")
	case commitActionReformat:
		return i18n.Shared(lang, "desktop.commitChecks.actionReformat")
	default:
		return i18n.Shared(lang, "desktop.commitChecks.actionSave")
	}
}

func (a *App) commitActionReason(lang i18n.Language, f commitActionFailure) string {
	switch f.reasonKind {
	case actionReasonStale:
		return i18n.Shared(lang, "desktop.commitChecks.actionStale")
	case actionReasonCancelled:
		return i18n.Shared(lang, "desktop.commitChecks.actionCancelled")
	case actionReasonTimedOut:
		return i18n.Shared(lang, "desktop.commitChecks.actionTimedOut")
	case actionReasonFailed:
		return i18n.Shared(lang, "desktop.semantics.operationFailed")
	case actionReasonCodeActionFailed:
		return i18n.Shared(lang, "desktop.semantics.codeActionFailed")
	default:
		return f.reason
	}
}

func (a *App) commitRunFailureText(lang i18n.Language, f *commitRunFailure) string {
	name := f.configName
	if name == "" {
		name = f.configID
	}
	switch f.state {
	case "missing":
		return i18n.Shared(lang, "desktop.commitChecks.runConfigMissing")
	case "unavailable":
		return i18n.SharedFormat(lang, "desktop.commitChecks.runConfigUnavailable", map[string]string{"name": name})
	case "cancelled":
		return i18n.SharedFormat(lang, "desktop.commitChecks.runCancelled", map[string]string{"name": name})
	default:
		if f.exitCode != nil {
			return i18n.SharedFormat(lang, "desktop.commitChecks.runExited", map[string]string{
				"name": name, "code": strconv.Itoa(*f.exitCode),
			})
		}
		reason := f.reason
		if reason == "" {
			reason = i18n.Shared(lang, "desktop.semantics.operationFailed")
		}
		return i18n.SharedFormat(lang, "desktop.commitChecks.runFailed", map[string]string{
			"name": name, "reason": reason,
		})
	}
}

func (a *App) drawCommitChecksModal(p *project, r *commitCheckReport, fallbackRoot string, busy bool, cancel, anyway func()) {
	lang := a.language()
	blocked := r.blocked()
	title := i18n.Shared(lang, "desktop.commitChecks.title")
	description := i18n.Shared(lang, "desktop.commitChecks.description")
	if blocked {
		title = i18n.Shared(lang, "desktop.commitChecks.blockedTitle")
		description = i18n.Shared(lang, "desktop.commitChecks.blockedDescription")
	}
	sectionHeading := func(label string, sectionBlocking bool) {
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			a.commitOptionHeading(label)
			if sectionBlocking {
				ui.Text(i18n.Shared(lang, "desktop.commitChecks.blockingBadge")).
					FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(a.colors.Warning).Shrink(0)
			}
		})
	}
	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Description: description, Width: 560}, func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			if len(r.message) > 0 || r.messageErr != "" {
				ui.Part("message-section")
				sectionHeading(i18n.Shared(lang, "desktop.commitChecks.messageSection"), r.messageBlocking)
				if r.messageErr != "" {
					ui.Text(i18n.SharedFormat(lang, "desktop.commitChecks.checkFailed", map[string]string{"reason": r.messageErr})).
						Color(a.colors.Warning).FillWidth()
				}
				if len(r.message) > 0 {
					a.commitFindingList("message", len(r.message), func(i int) { ui.Text(a.commitFindingText(r.message[i])).FillWidth() })
				}
			}
			location := func(name, path string, line int, detail string) {
				label := name
				if line > 0 {
					label = name + ":" + strconv.Itoa(line)
				}
				if ui.Button(label).Ghost().Tooltip(label + "\n" + detail).Clicked() {
					ui.After(func() { cancel(); a.openFileAt(p, path, max(line, 1)) })
				}
				ui.Text(detail).Color(a.colors.Subtle).Grow(1).MinWidth(0).Ellipsis()
			}
			if len(r.todos) > 0 || r.todoErr != "" {
				ui.Part("todos-section")
				sectionHeading(i18n.Shared(lang, "desktop.commitChecks.todoSection"), r.todoBlocking)
				if r.todoErr != "" {
					ui.Text(i18n.SharedFormat(lang, "desktop.commitChecks.checkFailed", map[string]string{"reason": r.todoErr})).
						Color(a.colors.Warning).FillWidth()
				}
				if len(r.todos) > 0 {
					a.commitFindingList("todos", len(r.todos), func(i int) {
						f := r.todos[i]
						root := r.defaultRoot
						if root == "" {
							root = fallbackRoot
						}
						if i < len(r.todoRoots) && r.todoRoots[i] != "" {
							root = r.todoRoots[i]
						}
						name := f.Path
						if i < len(r.todoLabels) && r.todoLabels[i] != "" {
							name = r.todoLabels[i] + "/" + name
						}
						location(name, filepath.Join(root, filepath.FromSlash(f.Path)), f.Line, strings.TrimSpace(f.Text))
					})
				}
				if r.truncated {
					ui.Text(i18n.Shared(lang, "desktop.commitChecks.todoTruncated")).Color(a.colors.Warning)
				}
			}
			if len(r.problems) > 0 || r.problemsErr != "" {
				ui.Part("problems-section")
				sectionHeading(i18n.Shared(lang, "desktop.commitChecks.problemsSection"), r.problemsBlocking)
				if r.problemsErr != "" {
					ui.Text(i18n.SharedFormat(lang, "desktop.commitChecks.checkFailed", map[string]string{"reason": r.problemsErr})).
						Color(a.colors.Warning).FillWidth()
				}
				if len(r.problems) > 0 {
					a.commitFindingList("problems", len(r.problems), func(i int) {
						f := r.problems[i]
						location(f.name, f.path, f.line, i18n.SharedFormat(lang, "desktop.commitChecks.problemCounts", map[string]string{"errors": strconv.Itoa(f.errors), "warnings": strconv.Itoa(f.warnings)}))
					})
				}
			}
			if len(r.actions) > 0 {
				ui.Part("actions-section")
				sectionHeading(i18n.Shared(lang, "desktop.commitChecks.actionsSection"), r.actionsBlocking())
				a.commitFindingList("actions", len(r.actions), func(i int) {
					f := r.actions[i]
					detail := i18n.SharedFormat(lang, "desktop.commitChecks.actionLine", map[string]string{
						"action": a.commitActionLabel(lang, f.kind),
						"reason": a.commitActionReason(lang, f),
					})
					if f.path == "" {
						label := detail
						if f.name != "" {
							label = f.name + "  " + detail
						}
						ui.Text(label).Color(a.colors.Subtle).Grow(1).MinWidth(0).Ellipsis()
						return
					}
					location(f.name, f.path, 0, detail)
				})
			}
			if r.run != nil {
				ui.Part("run-section")
				sectionHeading(i18n.Shared(lang, "desktop.commitChecks.runSection"), r.runBlocking())
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(a.commitRunFailureText(lang, r.run)).Color(a.colors.Warning).Grow(1).MinWidth(0).Ellipsis()
					if r.run.sessionID != "" {
						sessionID := r.run.sessionID
						if ui.Button(i18n.Shared(lang, "desktop.commitChecks.openRunWindow")).Outline().Small().Shrink(0).Clicked() {
							ui.After(func() {
								cancel()
								p.selectRun(sessionID)
								a.openToolWindow(itemRun)
							})
						}
					}
				})
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.commitChecks.cancel")).Outline().Clicked() {
			ui.After(cancel)
		}
		commitAnywayBtn := ui.Button(i18n.Shared(lang, "desktop.commitChecks.commitAnyway")).Primary().Disabled(busy || blocked)
		if blocked {
			commitAnywayBtn = commitAnywayBtn.Tooltip(i18n.Shared(lang, "desktop.commitChecks.blockedCommitTooltip"))
		}
		if commitAnywayBtn.Clicked() {
			ui.After(anyway)
		}
	})
	if closed {
		ui.After(cancel)
	}
}

func (a *App) commitFindingList(name string, n int, draw func(int)) {
	list := ui.State[ui.ListState](name)
	ui.List(list, n, func(row ui.ListRow) {
		row.Element.Height(32).FillWidth().Gap(6).Items(ui.Center).Children(func() { draw(row.Index) })
	}).Scrollbars().FillWidth().Height(float32(min(n, 3)) * 32)
}
