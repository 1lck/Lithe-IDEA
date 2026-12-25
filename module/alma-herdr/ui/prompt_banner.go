package ui

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/theme"
)

const promptCommandFoldLines = 12

// Only the startup directory choice, never a tool approval or arbitrary menu.
func folderChoice(pr *core.PendingPrompt) bool {
	return pr.Agent == core.AgentCodex && len(pr.Options) == 2 && !pr.HasCheckboxes() &&
		strings.EqualFold(strings.TrimSpace(pr.Options[0].Label), "Trust and continue") &&
		strings.EqualFold(strings.TrimSpace(pr.Options[1].Label), "Back to Agent Command Center")
}

func promptSignature(pr *core.PendingPrompt) string {
	if pr == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(string(pr.Agent))
	b.WriteByte('|')
	if pr.Header != nil {
		b.WriteString(*pr.Header)
	}
	b.WriteByte('|')
	if pr.Question != nil {
		b.WriteString(*pr.Question)
	}
	b.WriteByte('|')
	if pr.Context != nil && pr.Context.Command != nil {
		b.WriteString(*pr.Context.Command)
	}
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(len(pr.Options)))
	for _, o := range pr.Options {
		b.WriteByte('|')
		b.WriteString(o.Label)
	}
	if pr.Context != nil && pr.Context.Raw != nil {
		b.WriteString(*pr.Context.Raw)
	}
	return b.String()
}

func syncPromptUI(ps *paneState, pr *core.PendingPrompt) {
	sig := promptSignature(pr)
	if ps.prompt.promptSig == sig {
		return
	}
	checks := make(map[int]bool, len(pr.Options))
	for i, o := range pr.Options {
		if o.Checked != nil {
			checks[i] = *o.Checked
		}
	}
	kb := pr.SelectedIndex()
	if kb < 0 && len(pr.Options) > 0 {
		kb = 0
	}
	ps.prompt = promptUIState{
		promptSig:    sig,
		kbIndex:      kb,
		kbSet:        kb >= 0,
		checks:       checks,
		editingIndex: -1,
	}
}

// renderPromptBanner draws the interactive PromptBanner above the composer:
//   - Radius 14, 1px hairline border, subtle XS shadow
//   - Question header + optional Cancel (Esc) + "Show terminal" toggle
//   - Command preview folding >12 lines with "Show all" + Copy button
//   - 34px option rows with tabular numbers, subtle 4.5% active highlight,
//     checkbox multi-select, inline free-text input, and keyboard shortcuts.
func (a *App) renderPromptBanner(p theme.Palette, sess core.Session, ps *paneState, pr *core.PendingPrompt) {
	syncPromptUI(ps, pr)

	bg := p.Canvas
	if p.Dark {
		bg = p.Card
	}

	ui.Column().
		FillWidth().
		Radius(theme.RadiusComposer).
		Background(bg).
		Border(1, p.Border).
		Shadow(gfx.ShadowXS).
		PadSides(12, 8, 8, 8).
		Gap(6).
		Children(func() {
			// Header row: optional tag + Question + Cancel + Show terminal
			ui.Row().
				FillWidth().
				PadSides(0, 6, 0, 10).
				Items(ui.Center).
				Gap(8).
				Children(func() {
					q := "Waiting for you"
					if pr.Question != nil && strings.TrimSpace(*pr.Question) != "" {
						q = *pr.Question
					}
					ui.Column().Grow(1).Gap(2).Children(func() {
						if pr.Header != nil && strings.TrimSpace(*pr.Header) != "" {
							ui.Text(*pr.Header).
								FontSize(12).
								Weight(gfx.WeightSemibold).
								Color(p.MutedForeground)
						}
						ui.Wrap(q).
							FontSize(14).
							Weight(gfx.WeightMedium).
							LineHeight(20).
							Color(p.Foreground)
					})

					if pr.Cancel {
						cancelBtn := ui.ButtonBase("Cancel prompt").
							Size(24, 24).
							Radius(theme.RadiusControl).
							Center().
							Hover(ui.Look{}.Background(p.Hover)).
							Children(func() {
								ui.Icon(iconX).Size(12, 12).Color(p.MutedForeground)
							})
						if cancelBtn.Clicked() {
							a.submitPromptAnswer(sess.ID, core.PromptAnswer{Cancel: true})
						}
					}

					showTermBtn := ui.ButtonBase("Show terminal").
						Size(24, 24).
						Radius(theme.RadiusControl).
						Center().
						Hover(ui.Look{}.Background(p.Hover)).
						Children(func() {
							col := p.MutedForeground
							if ps.prompt.showTerminal {
								col = p.Foreground
							}
							ui.Icon(iconScanText).Size(12.5, 12.5).Color(col)
						})
					if showTermBtn.Clicked() {
						ps.prompt.showTerminal = !ps.prompt.showTerminal
					}
				})

			// Optional inline terminal peek toggled by "Show terminal"
			if ps.prompt.showTerminal {
				snap := a.backend.Terminal(sess.ID)
				raw := strings.TrimSpace(snap.PlainText())
				if raw == "" {
					raw = "(terminal output empty)"
				}
				ui.Column().
					FillWidth().
					MarginSides(2, 10, 4, 10).
					PadSides(8, 10, 8, 10).
					Radius(theme.RadiusControl).
					Background(p.CodeBlockBg).
					Border(1, p.CodeBlockEdge).
					Gap(6).
					Children(func() {
						ui.Row().FillWidth().Items(ui.Center).Children(func() {
							ui.Text("Terminal preview").FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground)
							ui.Spacer()
							openFull := ui.ButtonBase("Open full terminal").
								Height(20).
								PadX(6).
								Radius(theme.RadiusCode).
								Hover(ui.Look{}.Background(p.Hover)).
								Children(func() {
									ui.Text("Open full terminal").FontSize(theme.FontMeta).Color(p.ControlForeground)
								})
							if openFull.Clicked() {
								a.SetViewMode(ViewTerminal)
							}
						})
						ui.Wrap(truncateLines(raw, 10)).
							FontSize(11.5).
							LineHeight(17).
							Mono().
							Color(p.Code.Text)
					})
			}

			// Context & Command preview (folds >12 lines with "Show all" + Copy)
			if pr.Context != nil {
				a.renderPromptContext(p, ps, pr.Context)
			}

			// 34px Option rows
			ui.Column().FillWidth().Gap(2).Children(func() {
				for i, opt := range pr.Options {
					a.renderPromptOptionRow(p, sess, ps, pr, i, opt)
				}
			})

			// Multi-select Submit row
			if pr.HasCheckboxes() {
				checkedCount := 0
				for _, v := range ps.prompt.checks {
					if v {
						checkedCount++
					}
				}
				submitLabel := "Submit"
				if pr.Submit != nil && pr.Submit.Label != "" {
					submitLabel = pr.Submit.Label
				}
				ui.Row().FillWidth().PadSides(4, 10, 2, 10).Items(ui.Center).Gap(8).Children(func() {
					subBtn := ui.ButtonBase(submitLabel).
						Height(28).
						PadX(12).
						Radius(theme.RadiusControl).
						Background(p.Primary).
						Hover(ui.Look{}.Background(p.Primary.WithAlpha(0.88))).
						Disabled(checkedCount == 0).
						Children(func() {
							ui.Text(submitLabel).
								FontSize(theme.FontControl).
								Weight(gfx.WeightMedium).
								Color(p.PrimaryForeground)
						})
					if subBtn.Clicked() && checkedCount > 0 {
						a.submitCheckedPrompt(sess.ID, ps, pr)
					}
					ui.Text(fmt.Sprintf("%d selected", checkedCount)).
						FontSize(theme.FontMeta).
						Mono().
						Color(p.MutedForeground)
				})
			}

			// Keyboard hints footer
			if pr.Hints != nil && strings.TrimSpace(*pr.Hints) != "" {
				ui.Text(*pr.Hints).
					FontSize(theme.FontMeta).
					Color(p.MutedForeground.WithAlpha(0.8)).
					PadSides(2, 10, 2, 10)
			}
		})
}

func (a *App) renderPromptContext(p theme.Palette, ps *paneState, ctx *core.PromptContext) {
	ui.Column().FillWidth().PadSides(2, 10, 4, 10).Gap(5).Children(func() {
		title := ctx.Title
		if title == "" && ctx.Command != nil {
			title = "Command"
		}
		if title != "" {
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(title).FontSize(12).Color(p.MutedForeground).Grow(1)
				if ctx.Queue != "" {
					ui.Text(ctx.Queue).FontSize(theme.FontMeta).Mono().Color(p.MutedForeground)
				}
			})
		}
		for _, d := range ctx.Detail {
			ui.Wrap(d).FontSize(theme.FontControl).LineHeight(18).Color(p.Foreground.WithAlpha(0.84))
		}
		if ctx.Command != nil && strings.TrimSpace(*ctx.Command) != "" {
			cmd := strings.ReplaceAll(*ctx.Command, "\t", "    ")
			lines := strings.Split(strings.ReplaceAll(cmd, "\r\n", "\n"), "\n")
			foldable := len(lines) > promptCommandFoldLines
			shown := cmd
			if foldable && !ps.prompt.commandExpanded {
				shown = strings.Join(lines[:promptCommandFoldLines], "\n") + "\n…"
			}

			ui.Row().
				FillWidth().
				PadSides(8, 8, 8, 12).
				Gap(8).
				Items(ui.Start).
				Radius(theme.RadiusControl).
				Background(p.CodeBlockBg).
				Children(func() {
					ui.Wrap(shown).
						FontSize(12.5).
						LineHeight(19).
						Mono().
						Color(p.Foreground.WithAlpha(0.84)).
						Grow(1)

					copyBtn := ui.ButtonBase("Copy command").
						Size(22, 22).
						Radius(theme.RadiusCode).
						Center().
						Shrink(0).
						Hover(ui.Look{}.Background(p.Hover)).
						Children(func() {
							ui.Icon(iconCopy).Size(11.5, 11.5).Color(p.MutedForeground)
						})
					if copyBtn.Clicked() {
						if a.chatPage != nil && a.chatPage.Clipboard() != nil {
							_ = a.chatPage.Clipboard().SetClipboardText(cmd)
						}
						a.showNotice("Copied command")
					}
				})

			if foldable {
				toggleLabel := fmt.Sprintf("Show all %d lines", len(lines))
				chev := iconChevronDown
				if ps.prompt.commandExpanded {
					toggleLabel = "Show less"
					chev = iconChevronUp
				}
				foldBtn := ui.ButtonBase(toggleLabel).
					Self(ui.Start).
					Height(22).
					PadX(4).
					Radius(theme.RadiusCode).
					Items(ui.Center).
					Gap(4).
					Hover(ui.Look{}.Background(p.Hover)).
					Children(func() {
						ui.Text(toggleLabel).FontSize(12).Color(p.MutedForeground)
						ui.Icon(chev).Size(10.5, 10.5).Color(p.MutedForeground)
					})
				if foldBtn.Clicked() {
					ps.prompt.commandExpanded = !ps.prompt.commandExpanded
				}
			}
		}
		if ctx.Raw != nil && strings.TrimSpace(*ctx.Raw) != "" {
			ui.Column().
				FillWidth().
				PadSides(6, 10, 6, 10).
				Radius(theme.RadiusControl).
				Background(p.CodeBlockBg).
				Children(func() {
					ui.Wrap(truncateLines(*ctx.Raw, 10)).FontSize(11.5).LineHeight(17).Mono().Color(p.MutedForeground)
				})
		}
		for _, note := range ctx.Notes {
			ui.Row().FillWidth().Gap(5).Items(ui.Center).Children(func() {
				ui.Icon(iconAlertCircle).Size(11, 11).Color(p.StatusBlocked).Shrink(0)
				ui.Wrap(note).FontSize(12).Color(p.MutedForeground).Grow(1)
			})
		}
	})
}

func (a *App) renderPromptOptionRow(p theme.Palette, sess core.Session, ps *paneState, pr *core.PendingPrompt, index int, opt core.PromptOption) {
	active := ps.prompt.kbSet && ps.prompt.kbIndex == index
	editing := ps.prompt.editingIndex == index
	isCheck := opt.Checked != nil
	checked := ps.prompt.checks[index]

	ui.Key(fmt.Sprintf("popt-%d-%s", index, opt.Number))
	if editing {
		ui.Row().
			FillWidth().
			MinHeight(theme.PromptOptionHeight).
			PadSides(4, 10, 4, 10).
			Gap(9).
			Items(ui.Center).
			Radius(theme.RadiusControl).
			Background(p.ActiveOption).
			Children(func() {
				if !pr.Bare {
					ui.Text(opt.Number).FontSize(12).Mono().Color(p.MutedForeground.WithAlpha(0.65)).Width(14).Shrink(0)
				}
				tf := ui.TextField(&ps.prompt.freeText, "Custom response", "Type something…").
					AutoFocus().
					Grow(1).
					Height(26).
					FontSize(13).
					OnKey(func(ev gfx.KeyEvent) gfx.EventResult {
						if ev.Key == gfx.KeyEscape {
							ps.prompt.editingIndex = -1
							return gfx.EventResult{Handled: true}
						}
						if ev.Key == gfx.KeyEnter {
							if txt := strings.TrimSpace(ps.prompt.freeText); txt != "" {
								ps.prompt.editingIndex = -1
								a.submitPromptAnswer(sess.ID, core.PromptAnswer{
									OptionIndex: index,
									FreeText:    txt,
								})
							}
							return gfx.EventResult{Handled: true}
						}
						return gfx.EventResult{}
					})
				if tf.Submitted() {
					if txt := strings.TrimSpace(ps.prompt.freeText); txt != "" {
						ps.prompt.editingIndex = -1
						a.submitPromptAnswer(sess.ID, core.PromptAnswer{
							OptionIndex: index,
							FreeText:    txt,
						})
					}
				}
				sendBtn := ui.ButtonBase("Send custom answer").
					Height(24).
					PadX(8).
					Radius(theme.RadiusControl).
					Background(p.Primary).
					Children(func() {
						ui.Text("Send").FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.PrimaryForeground)
					})
				if sendBtn.Clicked() && strings.TrimSpace(ps.prompt.freeText) != "" {
					txt := strings.TrimSpace(ps.prompt.freeText)
					ps.prompt.editingIndex = -1
					a.submitPromptAnswer(sess.ID, core.PromptAnswer{
						OptionIndex: index,
						FreeText:    txt,
					})
				}
			})
		return
	}

	label, detail := splitOption(opt)
	row := ui.ButtonBase(opt.Label).
		FillWidth().
		MinHeight(theme.PromptOptionHeight).
		PadSides(5, 10, 5, 10).
		Gap(10).
		Items(ui.Center).
		Radius(theme.RadiusControl)

	fg := p.Foreground.WithAlpha(0.84)
	if active {
		fg = p.Foreground
		row = row.Background(p.ActiveOption)
	} else {
		row = row.Hover(ui.Look{}.Background(p.Foreground.WithAlpha(0.03)))
	}
	row = row.Pressed(ui.Look{}.Background(p.Foreground.WithAlpha(0.065)))

	row.Children(func() {
		if !pr.Bare {
			ui.Text(opt.Number).
				FontSize(12).
				Mono().
				Color(p.MutedForeground.WithAlpha(0.62)).
				Width(14).
				Shrink(0)
		}
		if isCheck {
			cbIcon := iconSquare
			cbCol := p.MutedForeground
			if checked {
				cbIcon = iconSquareCheck
				cbCol = p.Primary
			}
			ui.Icon(cbIcon).Size(13, 13).Color(cbCol).Shrink(0)
		}
		ui.Column().Grow(1).Gap(2).Children(func() {
			weight := gfx.WeightRegular
			if active {
				weight = gfx.WeightMedium
			}
			ui.Wrap(label).
				FontSize(13.5).
				LineHeight(19).
				Weight(weight).
				Color(fg)
			if detail != "" {
				ui.Wrap(detail).
					FontSize(12).
					LineHeight(16.5).
					Color(p.MutedForeground)
			}
		})
	})

	if active && folderChoice(pr) && ui.Canvas().Focused().IsZero() && ps.draft == "" {
		row.AutoFocus()
	}
	if row.Clicked() {
		ps.prompt.kbIndex = index
		ps.prompt.kbSet = true
		a.activatePromptOption(sess.ID, ps, pr, index)
	}
}

var reColumnGap = regexp.MustCompile(`\s{2,}`)

// splitOption returns an option's name and what is said about it. A menu drawn
// in columns has both in one row: "Opus ✔       For complex work".
func splitOption(opt core.PromptOption) (label, detail string) {
	if opt.Detail != "" {
		return opt.Label, opt.Detail
	}
	if at := reColumnGap.FindStringIndex(opt.Label); at != nil && at[0] > 0 {
		return opt.Label[:at[0]], opt.Label[at[1]:]
	}
	return opt.Label, ""
}

func (a *App) activatePromptOption(sessionID string, ps *paneState, pr *core.PendingPrompt, index int) {
	if pr == nil || index < 0 || index >= len(pr.Options) {
		return
	}
	if pr.IsFreeText(index) {
		ps.prompt.editingIndex = index
		ps.prompt.freeText = ""
		return
	}
	if pr.Options[index].Checked != nil {
		ps.prompt.checks[index] = !ps.prompt.checks[index]
		return
	}
	a.submitPromptAnswer(sessionID, core.PromptAnswer{OptionIndex: index})
}

func (a *App) submitCheckedPrompt(sessionID string, ps *paneState, pr *core.PendingPrompt) {
	var chosen []int
	for i := range pr.Options {
		if ps.prompt.checks[i] {
			chosen = append(chosen, i)
		}
	}
	a.submitPromptAnswer(sessionID, core.PromptAnswer{
		OptionIndex: ps.prompt.kbIndex,
		Checked:     chosen,
		SubmitOnly:  true,
	})
}

func (a *App) submitPromptAnswer(sessionID string, ans core.PromptAnswer) {
	if err := a.backend.AnswerPrompt(context.Background(), sessionID, ans); err != nil {
		a.showNotice("Prompt error: " + err.Error())
	}
}

// handlePromptKey handles Up/Down/1-9/Space/Enter/Esc keyboard shortcuts on the PromptBanner.
func (a *App) handlePromptKey(sess core.Session, ps *paneState, ev gfx.KeyEvent) gfx.EventResult {
	pr := sess.PendingPrompt
	if pr == nil || ps.prompt.editingIndex >= 0 {
		return gfx.EventResult{}
	}
	syncPromptUI(ps, pr)

	switch ev.Key {
	case gfx.KeyUp:
		if len(pr.Options) == 0 {
			return gfx.EventResult{}
		}
		if ps.prompt.kbIndex > 0 {
			ps.prompt.kbIndex--
		}
		ps.prompt.kbSet, ps.prompt.moved = true, true
		return gfx.EventResult{Handled: true}

	case gfx.KeyDown:
		if len(pr.Options) == 0 {
			return gfx.EventResult{}
		}
		if ps.prompt.kbIndex < len(pr.Options)-1 {
			ps.prompt.kbIndex++
		}
		ps.prompt.kbSet, ps.prompt.moved = true, true
		return gfx.EventResult{Handled: true}

	case gfx.KeySpace:
		if pr.HasCheckboxes() && ps.prompt.kbIndex >= 0 && ps.prompt.kbIndex < len(pr.Options) {
			if pr.Options[ps.prompt.kbIndex].Checked != nil && !pr.IsFreeText(ps.prompt.kbIndex) {
				ps.prompt.checks[ps.prompt.kbIndex] = !ps.prompt.checks[ps.prompt.kbIndex]
				return gfx.EventResult{Handled: true}
			}
		}

	case gfx.KeyEnter:
		if pr.HasCheckboxes() {
			if ps.prompt.kbIndex >= 0 && pr.IsFreeText(ps.prompt.kbIndex) {
				a.activatePromptOption(sess.ID, ps, pr, ps.prompt.kbIndex)
			} else {
				a.submitCheckedPrompt(sess.ID, ps, pr)
			}
			return gfx.EventResult{Handled: true}
		}
		if ps.prompt.kbIndex >= 0 && ps.prompt.kbIndex < len(pr.Options) {
			a.activatePromptOption(sess.ID, ps, pr, ps.prompt.kbIndex)
			return gfx.EventResult{Handled: true}
		}

	case gfx.KeyEscape:
		if pr.Cancel {
			a.submitPromptAnswer(sess.ID, core.PromptAnswer{Cancel: true})
			return gfx.EventResult{Handled: true}
		}
	}

	// Digit shortcuts 1-9 (when no modifiers and text is a single digit)
	if ev.Modifiers == 0 && len(ev.Text) == 1 && ev.Text[0] >= '1' && ev.Text[0] <= '9' {
		digit := ev.Text
		for i, o := range pr.Options {
			if o.Number == digit {
				ps.prompt.kbIndex = i
				ps.prompt.kbSet = true
				a.activatePromptOption(sess.ID, ps, pr, i)
				return gfx.EventResult{Handled: true}
			}
		}
	}

	return gfx.EventResult{}
}
