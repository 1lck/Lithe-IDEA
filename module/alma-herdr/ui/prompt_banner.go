package ui

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/prompt"
	"alma-herdr/theme"
)

const (
	// commandFold is how many rows of a command show before "Show all".
	commandFold = 12
	optionInset = 9.75
)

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
	ps.prompt = promptUIState{promptSig: sig, shownAt: time.Now(), kbIndex: kb, checks: checks, editingIndex: -1, chosen: -1}
}

// renderPromptBanner draws what the CLI asks, over the message box: the
// question, what it is about, and the choices.
func (a *App) renderPromptBanner(p theme.Palette, sess core.Session, ps *paneState, pr *core.PendingPrompt) {
	syncPromptUI(ps, pr)
	bg := p.Canvas
	if p.Dark {
		bg = p.Card
	}
	ui.Column().FillWidth().Radius(theme.RadiusComposer).Background(bg).Border(1, p.Border).Shadow(gfx.ShadowXS).
		PadSides(9.75, 4.875, 4.875, 4.875).Gap(6.5).Children(func() {
		ui.Row().FillWidth().PadSides(0, 4.875, 0, 9.75).Items(ui.Center).Gap(6.5).Children(func() {
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
				if pr.Header != nil && strings.TrimSpace(*pr.Header) != "" {
					ui.Text(*pr.Header).FontSize(12).Weight(gfx.WeightSemibold).Color(p.MutedForeground).Ellipsis()
				}
				q := i18n.T("herdr.prompt.waiting", "Waiting for you")
				if pr.Question != nil && strings.TrimSpace(*pr.Question) != "" {
					q = *pr.Question
				}
				ui.Wrap(q).FontSize(theme.FontProse).LineHeight(19).Weight(gfx.WeightMedium).Color(p.Foreground)
			})
			if pr.Cancel && promptButton(p, i18n.T("herdr.prompt.cancel", "Cancel (Esc)"), iconX).Clicked() {
				a.answerPrompt(sess.ID, ps, core.PromptAnswer{Cancel: true})
			}
			if promptButton(p, i18n.T("herdr.pane.showScreen", "Show terminal"), iconScanText).Clicked() {
				a.SetViewMode(ViewTerminal)
			}
		})
		room := max(156, ps.scroller.ViewportHeight()*.5)
		if pr.Context != nil {
			renderPromptContext(p, ps, a, pr.Context, room)
		}
		ui.Column().FillWidth().Children(func() {
			// A long list scrolls, with the next row peeking out to say so.
			rows := ui.Column()
			if most := min(room, theme.PromptOptionHeight*8.5); a.optionsHeight(pr) > most {
				rows = ui.Scroll().Height(most)
			}
			rows.FillWidth().MinWidth(0).Children(func() {
				if pr.MoreAbove > 0 {
					a.renderPromptMore(p, sess.ID, ps, pr, -pr.MoreAbove)
				}
				for i := range pr.Options {
					a.renderPromptOption(p, sess.ID, ps, pr, i)
				}
				if pr.MoreBelow > 0 {
					a.renderPromptMore(p, sess.ID, ps, pr, pr.MoreBelow)
				}
			})
			if (pr.Submit != nil && pr.Cursor >= 0) || pr.SubmitsByEnter() {
				a.renderPromptSubmit(p, sess.ID, ps, pr)
			}
		})
		// The line on the keys, as the terminal has it.
		if pr.Hints != nil && strings.TrimSpace(*pr.Hints) != "" {
			ui.Wrap(*pr.Hints).FontSize(11).LineHeight(15.4).Color(p.MutedForeground.WithAlpha(.75)).PadSides(0, optionInset, 3.25, optionInset)
		}
	})
}

// optionsHeight is about how high the rows of pr are.
func (a *App) optionsHeight(pr *core.PendingPrompt) float32 {
	h := float32(0)
	for _, o := range pr.Options {
		row := float32(theme.PromptOptionHeight)
		if _, detail := splitOption(o); detail != "" {
			row = 46
		}
		h += row
	}
	if pr.MoreAbove > 0 {
		h += theme.PromptOptionHeight
	}
	if pr.MoreBelow > 0 {
		h += theme.PromptOptionHeight
	}
	return h
}

func promptButton(p theme.Palette, label string, icon gfx.Icon) ui.Box {
	b := ui.ButtonBase(label).Tooltip(label).Size(19.5, 19.5).Radius(theme.RadiusControl).Center().Shrink(0)
	return b.Children(func() {
		ui.Icon(icon).Size(11.375, 11.375).Color(p.MutedForeground.WithAlpha(.7)).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	})
}

// renderPromptContext draws what the CLI asks about. A command is all there,
// folded when it is long.
func renderPromptContext(p theme.Palette, ps *paneState, a *App, ctx *core.PromptContext, room float32) {
	ui.Column().FillWidth().PadX(optionInset).Gap(4.875).Children(func() {
		title := ctx.Title
		if title == "" && ctx.Command != nil {
			title = i18n.T("herdr.prompt.command", "Command")
		}
		if title != "" {
			ui.Row().FillWidth().Items(ui.Center).Gap(6.5).Children(func() {
				ui.Text(title).FontSize(12).Color(p.MutedForeground).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				if ctx.Queue != "" {
					ui.Text(ctx.Queue).FontSize(12).Color(p.MutedForeground.WithAlpha(.75)).Shrink(0)
				}
			})
		}
		for _, d := range ctx.Detail {
			ui.Wrap(d).FontSize(12.5).LineHeight(17.5).Color(p.Foreground.WithAlpha(.8))
		}
		if ctx.Command != nil && strings.TrimSpace(*ctx.Command) != "" {
			a.renderPromptCommand(p, ps, ctx, room)
		}
		if ctx.Raw != nil && strings.TrimSpace(*ctx.Raw) != "" {
			raw := untab(*ctx.Raw)
			box := ui.Column()
			if most := min(room, 12*18); float32(commandRows(raw))*18 > most {
				box = ui.Scroll().Height(most)
			}
			box.FillWidth().MinWidth(0).Children(func() {
				ui.Wrap(raw).FontSize(12).LineHeight(18).Mono().Color(p.MutedForeground)
			})
		}
		for _, note := range ctx.Notes {
			ui.Row().FillWidth().Gap(4.875).Items(ui.Start).Children(func() {
				ui.Icon(iconAlertTriangle).Size(9.75, 9.75).Color(p.MutedForeground).MarginTop(3.5).Shrink(0)
				ui.Wrap(note).FontSize(12).LineHeight(16.8).Color(p.MutedForeground).Grow(1).Shrink(1).MinWidth(0)
			})
		}
	})
}

// commandRows is about how many rows text takes in the banner.
func commandRows(text string) int {
	n := 0
	for line := range strings.SplitSeq(text, "\n") {
		n += 1 + len([]rune(line))/88
	}
	return n
}

func (a *App) renderPromptCommand(p theme.Palette, ps *paneState, ctx *core.PromptContext, room float32) {
	shown := untab(strings.ReplaceAll(*ctx.Command, "\r\n", "\n"))
	if ctx.Clipped && !ctx.FromCall {
		shown = "⋯\n" + shown // its top is above the screen
	}
	rows := commandRows(shown)
	folds := rows > commandFold
	open := folds && ps.prompt.commandExpanded

	ui.Key("prompt-command")
	wrap := ui.Row().FillWidth().Items(ui.Start).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
	wrap.Children(func() {
		box := ui.Column()
		if open && float32(rows)*18.75 > room {
			box = ui.Scroll().Height(room)
		}
		box.Grow(1).Shrink(1).MinWidth(0).Children(func() {
			text := ui.Wrap(shown).FontSize(12.5).LineHeight(18.75).Mono().Color(p.Foreground.WithAlpha(.8)).FillWidth()
			if folds && !open {
				text.MaxLines(commandFold)
			}
		})
		a.renderCopy(p, ps, "prompt", *ctx.Command, wrap.StateWithin().Hovered)
	})
	if !folds {
		return
	}
	label, icon := i18n.T("herdr.prompt.showLess", "Show less"), iconChevronUp
	if !open {
		n := strings.Count(shown, "\n") + 1
		label, icon = i18n.T("herdr.prompt.showAll", "Show all {{count}} lines", "count", strconv.Itoa(n)), iconChevronDown
	}
	b := ui.ButtonBase(label).Self(ui.Start).Items(ui.Center).Gap(3.25).PadY(1.625)
	over := ui.Look{}.Color(p.Foreground)
	b.Children(func() {
		ui.Text(label).FontSize(12).Color(p.MutedForeground).StateFrom(b).Hover(over)
		ui.Icon(icon).Size(9.75, 9.75).Color(p.MutedForeground).StateFrom(b).Hover(over)
	})
	if b.Clicked() {
		ps.prompt.commandExpanded = !ps.prompt.commandExpanded
	}
}

// numberWidth is that of the longest number of pr: more than nine choices have
// two digits.
func numberWidth(pr *core.PendingPrompt) float32 {
	if n := len(pr.Options); n > 0 && len(pr.Options[n-1].Number) > 1 {
		return 11.375 + 6.5*float32(len(pr.Options[n-1].Number)-1)
	}
	return 11.375
}

func (a *App) renderPromptOption(p theme.Palette, sessionID string, ps *paneState, pr *core.PendingPrompt, index int) {
	o := pr.Options[index]
	active := ps.prompt.kbIndex == index
	ink, bg := p.Foreground.WithAlpha(.8), gfx.Color{}
	if active {
		ink, bg = p.Foreground, p.ActiveOption
	}
	ui.Key("option-" + strconv.Itoa(index) + "-" + o.Number)
	number := func() {
		if !pr.Bare {
			ui.Text(o.Number).FontSize(12).Color(p.MutedForeground.WithAlpha(.6)).Width(numberWidth(pr)).Shrink(0)
		}
	}
	switch {
	case o.Value != "":
		a.renderPromptField(p, sessionID, ps, pr, index, ink, bg)
		return
	case ps.prompt.editingIndex == index:
		ui.Row().FillWidth().MinHeight(theme.PromptOptionHeight).PadSides(4.875, optionInset, 4.875, optionInset).Gap(9.75).Items(ui.Center).
			Radius(6.5).Background(p.ActiveOption).Children(func() {
			number()
			label := i18n.T("herdr.prompt.typeSomething", "Type something")
			if !strings.HasPrefix(o.Label, "Type something") {
				label = o.Label
			}
			send := func() {
				if text := strings.TrimSpace(ps.prompt.freeText); text != "" {
					ps.prompt.editingIndex, ps.prompt.chosen = -1, index
					a.answerPrompt(sessionID, ps, core.PromptAnswer{OptionIndex: index, FreeText: text})
				}
			}
			field := ui.TextFieldBase(&ps.prompt.freeText, label, label).AutoFocus().Grow(1).FontSize(theme.FontProse).
				OnKey(func(ev gfx.KeyEvent) gfx.EventResult {
					switch ev.Key {
					case gfx.KeyEscape:
						ps.prompt.editingIndex = -1
					case gfx.KeyEnter:
						send()
					default:
						return gfx.EventResult{}
					}
					return gfx.EventResult{Handled: true, Repaint: true}
				})
			if field.Submitted() {
				send()
			}
		})
		return
	}

	label, detail := splitOption(o)
	row := ui.ButtonBase(o.Label).FillWidth().MinHeight(theme.PromptOptionHeight).PadSides(4.875, optionInset, 4.875, optionInset).Gap(9.75).
		Items(ui.Center).Radius(6.5).Background(bg)
	if !active {
		row.Hover(ui.Look{}.Background(p.Foreground.WithAlpha(.03)))
	}
	row.Children(func() {
		number()
		if o.Checked != nil {
			icon, tint := iconSquare, p.MutedForeground
			if ps.prompt.checks[index] {
				icon, tint = iconSquareCheck, p.Primary
			}
			ui.Icon(icon).Size(11.375, 11.375).Color(tint).Shrink(0)
		}
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
			ui.Wrap(label).FontSize(theme.FontProse).LineHeight(18.9).Color(ink)
			if detail != "" {
				ui.Wrap(detail).FontSize(12).LineHeight(16.8).MaxLines(4).Color(p.MutedForeground)
			}
		})
		if ps.prompt.chosen == index {
			ui.Icon(iconCheck).Size(11.375, 11.375).Color(p.Foreground).Shrink(0)
		}
	})
	if active && folderChoice(pr) && ui.Canvas().Focused().IsZero() && ps.draft == "" {
		row.AutoFocus()
	}
	if row.Clicked() {
		ps.prompt.kbIndex = index
		a.choose(sessionID, ps, pr, index)
	}
}

// renderPromptField draws a setting of a dialog: its name, then its value,
// ‹ Mixed › with both ways to turn it, or a plain one that a click turns.
func (a *App) renderPromptField(p theme.Palette, sessionID string, ps *paneState, pr *core.PendingPrompt, index int, ink, bg gfx.Color) {
	o := pr.Options[index]
	turn := func(way string) {
		ps.prompt.kbIndex = index
		a.answerPrompt(sessionID, ps, core.PromptAnswer{OptionIndex: index, Turn: way})
	}
	ui.Row().FillWidth().MinHeight(theme.PromptOptionHeight).PadRight(4.875).Gap(6.5).Items(ui.Center).Radius(6.5).Background(bg).Children(func() {
		name := ui.ButtonBase(o.Label).Grow(1).Shrink(1).MinWidth(0).MinHeight(theme.PromptOptionHeight).Items(ui.Center).PadX(optionInset)
		name.Children(func() {
			ui.Text(o.Label).FontSize(theme.FontProse).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
		})
		if name.Clicked() {
			turn("right")
		}
		if o.Cycles && promptButton(p, o.Label+" ←", iconChevronLeft).Clicked() {
			turn("left")
		}
		ui.Text(o.Value).FontSize(12.5).Color(p.MutedForeground).Shrink(0)
		if o.Cycles && promptButton(p, o.Label+" →", iconChevronRight).Clicked() {
			turn("right")
		}
	})
}

// renderPromptMore stands for the choices the terminal scrolled out of sight:
// by rows past the end of the list, or above its top when negative. A click
// moves the CLI's own cursor there, so that it draws them.
func (a *App) renderPromptMore(p theme.Palette, sessionID string, ps *paneState, pr *core.PendingPrompt, by int) {
	label := i18n.T("herdr.prompt.more", "{{count}} more", "count", strconv.Itoa(max(by, -by)))
	ui.Key("options-more-" + strconv.FormatBool(by > 0))
	row := ui.ButtonBase(label).FillWidth().MinHeight(theme.PromptOptionHeight).PadSides(4.875, optionInset, 4.875, optionInset).Gap(9.75).
		Items(ui.Center).Radius(6.5).Hover(ui.Look{}.Background(p.Foreground.WithAlpha(.03)))
	row.Children(func() {
		ui.Text("⋯").FontSize(12).Color(p.MutedForeground.WithAlpha(.6)).Width(numberWidth(pr)).Shrink(0)
		ui.Text(label).FontSize(theme.FontProse).Color(p.MutedForeground)
	})
	if row.Clicked() && pr.Cursor >= 0 {
		a.answerPrompt(sessionID, ps, core.PromptAnswer{Reveal: by})
	}
}

func (a *App) renderPromptSubmit(p theme.Palette, sessionID string, ps *paneState, pr *core.PendingPrompt) {
	label := i18n.T("herdr.prompt.submit", "Submit")
	if pr.Submit != nil && pr.Submit.Label != "" {
		label = pr.Submit.Label
	}
	ready := false
	for _, on := range ps.prompt.checks {
		ready = ready || on
	}
	b := ui.ButtonBase(label).Self(ui.Start).Height(26).PadX(11.375).Radius(theme.RadiusControl).Center().
		MarginTop(4.875).MarginLeft(4.875).MarginBottom(1.625).Background(p.Primary).
		Hover(ui.Look{}.Background(p.Primary.WithAlpha(.88))).Disabled(!ready || ps.prompt.answering)
	if !ready {
		b.Opacity(.5)
	}
	b.Children(func() {
		ui.Text(label).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(p.PrimaryForeground)
	})
	if b.Clicked() {
		a.submitChecks(sessionID, ps, pr)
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

// choose answers with an option, ticks it, or opens it to be written in.
func (a *App) choose(sessionID string, ps *paneState, pr *core.PendingPrompt, index int) {
	if index < 0 || index >= len(pr.Options) || ps.prompt.answering {
		return
	}
	switch o := pr.Options[index]; {
	case pr.IsFreeText(index):
		ps.prompt.editingIndex, ps.prompt.freeText = index, ""
	case o.Checked != nil:
		ps.prompt.checks[index] = !ps.prompt.checks[index]
	case o.Value != "":
		a.answerPrompt(sessionID, ps, core.PromptAnswer{OptionIndex: index, Turn: "right"})
	default:
		ps.prompt.chosen = index
		a.answerPrompt(sessionID, ps, core.PromptAnswer{OptionIndex: index})
	}
}

func (a *App) submitChecks(sessionID string, ps *paneState, pr *core.PendingPrompt) {
	var chosen []int
	for i := range pr.Options {
		if ps.prompt.checks[i] {
			chosen = append(chosen, i)
		}
	}
	a.answerPrompt(sessionID, ps, core.PromptAnswer{OptionIndex: ps.prompt.kbIndex, Checked: chosen, SubmitOnly: true})
}

// answerPrompt gives the CLI an answer, one at a time: it takes a moment to
// press the keys and to see what became of them.
func (a *App) answerPrompt(sessionID string, ps *paneState, answer core.PromptAnswer) {
	if ps.prompt.answering {
		return
	}
	ps.prompt.answering = true
	sig := ps.prompt.promptSig
	a.background(func(ctx context.Context) error { return a.backend.AnswerPrompt(ctx, sessionID, answer) }, func(err error) {
		if ps.prompt.promptSig == sig {
			ps.prompt.answering = false
			if err != nil {
				ps.prompt.chosen = -1
			}
		}
		if errors.Is(err, prompt.ErrPromptChanged) || errors.Is(err, prompt.ErrNoPrompt) {
			a.showError(i18n.T("herdr.prompt.changed", "The question on the computer has changed; nothing was sent."))
			return
		}
		a.report(err)
	})
}

// handlePromptKey is the keyboard on the dialog: a digit takes the choice of
// that number, the arrows move along them, Enter takes the one they are on and
// Escape cancels.
func (a *App) handlePromptKey(sess core.Session, ps *paneState, ev gfx.KeyEvent) gfx.EventResult {
	pr := sess.PendingPrompt
	if pr == nil || ps.prompt.editingIndex >= 0 || ev.Modifiers != 0 {
		return gfx.EventResult{}
	}
	syncPromptUI(ps, pr)
	if time.Since(ps.prompt.shownAt) < a.opts.PromptGuard {
		return gfx.EventResult{}
	}
	taken := gfx.EventResult{Handled: true, Repaint: true}
	at := ps.prompt.kbIndex
	on := at >= 0 && at < len(pr.Options)
	switch ev.Key {
	case gfx.KeyUp, gfx.KeyDown:
		if len(pr.Options) == 0 {
			return gfx.EventResult{}
		}
		by := 1
		if ev.Key == gfx.KeyUp {
			by = -1
		}
		ps.prompt.kbIndex, ps.prompt.moved = min(max(at+by, 0), len(pr.Options)-1), true
		return taken
	case gfx.KeySpace:
		if on && pr.Options[at].Checked != nil && !pr.IsFreeText(at) {
			ps.prompt.checks[at] = !ps.prompt.checks[at]
			return taken
		}
	case gfx.KeyEnter:
		if !on {
			return gfx.EventResult{}
		}
		if pr.HasCheckboxes() && !pr.IsFreeText(at) {
			a.submitChecks(sess.ID, ps, pr)
		} else {
			a.choose(sess.ID, ps, pr, at)
		}
		return taken
	case gfx.KeyEscape:
		if pr.Cancel {
			a.answerPrompt(sess.ID, ps, core.PromptAnswer{Cancel: true})
			return taken
		}
	}
	if len(ev.Text) == 1 && ev.Text >= "1" && ev.Text <= "9" {
		for i, o := range pr.Options {
			if o.Number == ev.Text {
				ps.prompt.kbIndex = i
				a.choose(sess.ID, ps, pr, i)
				return taken
			}
		}
	}
	return gfx.EventResult{}
}
