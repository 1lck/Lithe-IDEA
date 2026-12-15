package workbench

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
)

func (a *App) drawCommitCheckOptions(busy bool, caps preCommitCheckCapabilities) {
	lang := a.language()
	a.commitOptionHeading(i18n.Shared(lang, "desktop.commitChecks.optionsHeading"))
	option := func(value *bool, label, help string) bool {
		changed := false
		ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
			changed = ui.Checkbox(value, label).Disabled(busy).Changed()
			a.commitOptionHelp(help)
		})
		return changed
	}
	s := &a.settings
	check := !s.SkipCommitMessageChecks
	if option(&check, i18n.Shared(lang, "desktop.commitChecks.checkMessage"), i18n.Shared(lang, "desktop.commitChecks.checkMessageHelp")) {
		s.SkipCommitMessageChecks = !check
		a.saveSettings()
	}
	if caps.allowTODO && option(&s.CommitCheckTODO, i18n.Shared(lang, "desktop.commitChecks.checkTodo"), i18n.Shared(lang, "desktop.commitChecks.checkTodoHelp")) {
		a.saveSettings()
	}
	if caps.allowAnalyze && option(&s.CommitAnalyzeCode, i18n.Shared(lang, "desktop.commitChecks.analyzeCode"), i18n.Shared(lang, "desktop.commitChecks.analyzeCodeHelp")) {
		a.saveSettings()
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

func (a *App) drawCommitChecksModal(p *project, r *commitCheckReport, fallbackRoot string, busy bool, cancel, anyway func()) {
	lang := a.language()
	open := true
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.commitChecks.title"), ui.ModalSpec{Description: i18n.Shared(lang, "desktop.commitChecks.description"), Width: 560}, func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			if len(r.message) > 0 {
				a.commitOptionHeading(i18n.Shared(lang, "desktop.commitChecks.messageSection"))
				a.commitFindingList("message", len(r.message), func(i int) { ui.Text(a.commitFindingText(r.message[i])).FillWidth() })
			}
			location := func(name, path string, line int, detail string) {
				label := name + ":" + strconv.Itoa(line)
				if ui.Button(label).Ghost().Tooltip(label + "\n" + detail).Clicked() {
					ui.After(func() { cancel(); a.openFileAt(p, path, line) })
				}
				ui.Text(detail).Color(a.colors.Subtle).Grow(1).MinWidth(0).Ellipsis()
			}
			if len(r.todos) > 0 {
				a.commitOptionHeading(i18n.Shared(lang, "desktop.commitChecks.todoSection"))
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
				if r.truncated {
					ui.Text(i18n.Shared(lang, "desktop.commitChecks.todoTruncated")).Color(a.colors.Warning)
				}
			}
			if len(r.problems) > 0 {
				a.commitOptionHeading(i18n.Shared(lang, "desktop.commitChecks.problemsSection"))
				a.commitFindingList("problems", len(r.problems), func(i int) {
					f := r.problems[i]
					location(f.name, f.path, f.line, i18n.SharedFormat(lang, "desktop.commitChecks.problemCounts", map[string]string{"errors": strconv.Itoa(f.errors), "warnings": strconv.Itoa(f.warnings)}))
				})
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.commitChecks.cancel")).Outline().Clicked() {
			ui.After(cancel)
		}
		if ui.Button(i18n.Shared(lang, "desktop.commitChecks.commitAnyway")).Primary().Disabled(busy).Clicked() {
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
