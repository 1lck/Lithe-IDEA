package ui

import (
	"context"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/catalog"
	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/prompt"
	"alma-herdr/theme"
)

// modelPicker is the panel of the model or of the thinking level, of which one
// is open at a time.
type modelPicker struct {
	modelOpen, effortOpen bool

	query  string
	at     int  // the highlighted row; -1 as the panel opens
	reveal bool // that row has to come into view
	focus  bool // the search field has to take the keyboard
	goOn   bool // the model picked goes on with the turn a limit broke off
}

// running is what the CLI of sess is on, and what it can be switched to.
func (a *App) running(sess core.Session) (catalog.Running, bool) {
	launch := a.catalog.Launch(string(sess.Agent), sessionCwd(sess))
	model, effort := "", ""
	if sess.Agent == core.AgentCodex && sess.Attached && !sess.Connecting {
		// Codex says what it is on in its footer, by the name it shows, before its
		// transcript does.
		name, level := a.codexFooter(sess.ID)
		effort = level
		for _, m := range launch.Models {
			if strings.EqualFold(m.Name(), name) || strings.EqualFold(m.ID, name) {
				model = m.ID
			}
		}
		if model == "" {
			model = name
		}
	}
	return catalog.RunningOn(string(sess.Agent), launch, sess.Settings, model, effort)
}

func (a *App) codexFooter(sessionID string) (model, effort string) {
	if src, ok := a.backend.(interface{ CodexFooter(string) (string, string) }); ok {
		return src.CodexFooter(sessionID)
	}
	snap := a.backend.Terminal(sessionID)
	screen := snap.PlainText()
	if screen == "" {
		screen = snap.ANSI
	}
	return prompt.CodexFooter(screen)
}

// atWork reports whether the CLI of sess cannot take a command now.
func atWork(sess core.Session) bool {
	blocked := sess.PendingPrompt != nil || sess.Status == core.StatusBlocked && sess.BlockedKind != core.BlockedUsageLimit
	return sess.Connecting || sess.Attached && (sess.Status == core.StatusWorking || blocked)
}

// quickCommand is the CLI's own command by name, if it has it and can take it.
func (a *App) quickCommand(sess core.Session, name string) bool {
	if sess.External || atWork(sess) || sess.SessionID == "" && !sess.Attached {
		return false
	}
	for _, c := range a.catalog.Commands(string(sess.Agent), sessionCwd(sess)) {
		if c.Name == name {
			return true
		}
	}
	return false
}

// renderModelControls draws the chips of the model and the thinking level.
func (a *App) renderModelControls(p theme.Palette, sess core.Session) {
	run, ok := a.running(sess)
	if !ok {
		return
	}
	busy := sess.External || atWork(sess) || a.switching[sess.ID]
	name := run.Launch.ModelName(run.Model)
	if m := run.Launch.Model(run.Checked); m != nil && sess.Agent != core.AgentClaude {
		name = m.Name()
	}
	section := i18n.T("herdr.info.modelSection", "Model")
	tip := section
	if name == "" {
		name = section
	} else {
		tip = i18n.T("herdr.info.model", "Model: {{model}}", "model", run.Model)
	}
	pick := &a.picker
	model := a.renderPickerChip(p, "model", section+": "+name, name, tip, pick.modelOpen, busy, nil)
	if model.Clicked() && !busy {
		*pick = modelPicker{modelOpen: !pick.modelOpen, at: -1, reveal: true, focus: true}
	}
	ui.Popover(model, &pick.modelOpen, pickerPanel(340), func() { a.renderModelList(p, sess, run) })

	if len(run.Levels) == 0 {
		return
	}
	section = i18n.T("herdr.info.effortSection", "Thinking")
	level := effortName(run.Effort)
	if run.Effort == "" {
		level = section
	}
	effort := a.renderPickerChip(p, "effort", section+": "+level, level, section, pick.effortOpen, busy, func(ink gfx.Color) {
		renderEffortMeter(catalog.EffortBars(run.Levels, run.Effort), ink)
	})
	if effort.Clicked() && !busy {
		*pick = modelPicker{effortOpen: !pick.effortOpen}
	}
	ui.Popover(effort, &pick.effortOpen, pickerPanel(220), func() { a.renderEffortList(p, sess, run) })
}

func pickerPanel(width float32) ui.PopoverSpec {
	return ui.PopoverSpec{Side: style.PopoverTop, Align: ui.Start, Offset: 6, Width: width, Padding: .5, Radius: theme.RadiusPopup}
}

func (a *App) renderPickerChip(p theme.Palette, key, label, text, tip string, open, busy bool, lead func(ink gfx.Color)) ui.Box {
	ui.Key("chip-" + key)
	b := ui.ButtonBase(label).Tooltip(tip).Height(theme.SendButtonSize).PadX(6.5).Gap(4.875).Radius(theme.RadiusRow).
		Items(ui.Center).Shrink(1).MinWidth(0)
	ink, over := p.MutedForeground, ui.Look{}
	switch {
	case open:
		ink = p.Foreground
		b.Background(p.Hover)
	case !busy:
		over = over.Color(p.Foreground)
		b.Hover(ui.Look{}.Background(p.Hover))
	}
	return b.Children(func() {
		if lead != nil {
			lead(ink)
		}
		ui.Text(text).FontSize(theme.FontMeta).Color(ink).Ellipsis().MaxWidth(180).Shrink(1).MinWidth(0).StateFrom(b).Hover(over)
		ui.Icon(iconChevronDown).Size(10.5, 10.5).Color(ink.WithAlpha(ink.Alpha * .55)).Shrink(0)
	})
}

// renderEffortMeter draws a thinking level as four bars, filled of them lit.
func renderEffortMeter(filled int, ink gfx.Color) {
	ui.Row().Height(10).Gap(1.5).Items(ui.End).Shrink(0).Children(func() {
		for i := range 4 {
			c := ink
			if i >= filled {
				c = ink.WithAlpha(ink.Alpha * .22)
			}
			ui.Container().Size(2.5, 4+float32(i)*2).Radius(1).Background(c)
		}
	})
}

func effortName(level string) string {
	switch level {
	case "off":
		return i18n.T("herdr.launch.effort.off", "Off")
	case "none":
		return i18n.T("herdr.launch.effort.none", "None")
	case "minimal":
		return i18n.T("herdr.launch.effort.minimal", "Minimal")
	case "low":
		return i18n.T("herdr.launch.effort.low", "Low")
	case "medium":
		return i18n.T("herdr.launch.effort.medium", "Medium")
	case "high":
		return i18n.T("herdr.launch.effort.high", "High")
	case "xhigh":
		return i18n.T("herdr.launch.effort.xhigh", "Extra high")
	case "max":
		return i18n.T("herdr.launch.effort.max", "Max")
	case "ultra":
		return i18n.T("herdr.launch.effort.ultra", "Ultra")
	case "persistent":
		return i18n.T("herdr.launch.effort.persistent", "Persistent")
	case "auto":
		return i18n.T("herdr.launch.effort.auto", "Auto")
	}
	return level
}

func rowHeader(header string) string {
	switch header {
	case "Recent":
		return i18n.T("herdr.launch.recent", "Recent")
	case "Other":
		return i18n.T("herdr.launch.other", "Other")
	case "Custom":
		return i18n.T("herdr.launch.custom", "Custom")
	}
	return header // a provider's name
}

// renderModelList draws the models the CLI listed, under a search that also
// takes the ID of one it did not.
func (a *App) renderModelList(p theme.Palette, sess core.Session, run catalog.Running) {
	pick := &a.picker
	rows, more := run.Rows(pick.query, a.prefs.recent(string(sess.Agent)))
	var models []catalog.Row
	for _, r := range rows {
		if r.Header == "" {
			models = append(models, r)
		}
	}
	if pick.at < 0 {
		pick.at = 0
		for i, r := range models {
			if r.ID == run.Checked {
				pick.at = i
				break
			}
		}
	}
	pick.at = min(pick.at, max(len(models)-1, 0))
	choose := func(r catalog.Row) {
		pick.modelOpen = false
		if r.ID != run.Checked {
			a.prefs.pushRecent(string(sess.Agent), r.ID)
			a.switchModel(sess, r.ID, run.Launch.ModelName(r.ID))
		}
	}

	ui.Column().FillWidth().Children(func() {
		a.renderModelSearch(p, models, choose)
		ui.Container().FillWidth().Height(1).Background(p.Border.WithAlpha(.7))
		if len(models) == 0 {
			text := i18n.T("herdr.launch.noModels", "No models found")
			if run.Launch.Loading {
				text = i18n.T("lithe.models.loading", "Asking the CLI for its models…")
			}
			ui.Text(text).FontSize(theme.FontControl).Color(p.MutedForeground).PadY(16).Self(ui.Center)
		} else {
			a.renderModelRows(p, run, rows, more, choose)
		}
		a.renderModelActions(p, sess)
	})
}

func (a *App) renderModelSearch(p theme.Palette, models []catalog.Row, choose func(catalog.Row)) {
	pick := &a.picker
	ui.Row().FillWidth().Height(34).PadX(9.75).Gap(6.5).Items(ui.Center).Children(func() {
		label := i18n.T("herdr.launch.search", "Search models")
		ui.Icon(iconSearch).Size(13, 13).Color(p.Foreground.WithAlpha(.45)).Shrink(0)
		before := pick.query
		ui.Key("model-search")
		field := ui.TextFieldBase(&pick.query, label, label).Grow(1).MinWidth(0).FontSize(theme.FontControl).OnKey(func(ev gfx.KeyEvent) gfx.EventResult {
			switch ev.Key {
			case gfx.KeyDown:
				pick.at, pick.reveal = min(pick.at+1, len(models)-1), true
			case gfx.KeyUp:
				pick.at, pick.reveal = max(pick.at-1, 0), true
			case gfx.KeyEnter:
				if pick.at < len(models) {
					choose(models[pick.at])
				}
			case gfx.KeyEscape:
				pick.modelOpen = false
			default:
				return gfx.EventResult{}
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		})
		if field.Submitted() && pick.at < len(models) {
			choose(models[pick.at])
		}
		if pick.query != before {
			pick.at, pick.reveal = 0, true
			ui.Canvas().RequestFrame()
		}
		if pick.focus {
			pick.focus = false
			field.RequestFocus()
		}
	})
}

func (a *App) renderModelRows(p theme.Palette, run catalog.Running, rows []catalog.Row, more int, choose func(catalog.Row)) {
	pick := &a.picker
	ui.Key("model-list")
	area := ui.Scroll().FillWidth().MaxHeight(340)
	var on ui.Box
	area.Children(func() {
		ui.Column().FillWidth().Pad(4).Children(func() {
			at := -1
			for i, r := range rows {
				if r.Header != "" {
					ui.Text(rowHeader(r.Header)).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground).
						PadSides(7, 8, 3.25, 8).Ellipsis()
					continue
				}
				at++
				ui.Key("model-" + strconv.Itoa(i) + r.ID)
				row := renderModelRow(p, run, r, at == pick.at)
				if at == pick.at {
					on = row
				}
				if row.Clicked() {
					choose(r)
				}
			}
			if more > 0 {
				ui.Text(i18n.T("herdr.launch.more", "{{count}} more — search to find them", "count", strconv.Itoa(more))).
					FontSize(theme.FontMeta).Color(p.MutedForeground.WithAlpha(.8)).Pad(8)
			}
		})
	})
	if pick.reveal && on.Valid() {
		revealIn(area, on, func() { pick.reveal = false })
	}
}

func renderModelRow(p theme.Palette, run catalog.Running, r catalog.Row, on bool) ui.Box {
	name := run.Name(r)
	if r.Typed {
		name = i18n.T("herdr.launch.useTyped", "Use “{{model}}”", "model", r.ID)
	}
	b := ui.ButtonBase(name).FillWidth().PadSides(5.5, 8, 5.5, 8).Gap(7).Radius(theme.RadiusRow).Items(ui.Start).Hover(ui.Look{}.Background(p.Hover))
	if on {
		b.Background(p.Hover)
	}
	return b.Children(func() {
		renderTick(p, r.ID == run.Checked, 1.5)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(name).FontSize(theme.FontControl).Color(p.Foreground).Ellipsis().Shrink(1).MinWidth(0)
				if m := r.Model; m != nil && m.Label != "" {
					ui.Spacer()
					ui.Text(m.ID).FontSize(10).Mono().Color(p.MutedForeground.WithAlpha(.6)).Ellipsis().Shrink(2).MinWidth(0)
				}
			})
			if m := r.Model; m != nil && m.Description != "" {
				ui.Wrap(m.Description).FontSize(theme.FontMeta).LineHeight(15).MaxLines(2).Color(p.MutedForeground)
			}
		})
	})
}

// renderTick marks the choice in use, and keeps its place in the other rows.
func renderTick(p theme.Palette, on bool, top float32) {
	ink := p.Foreground
	if !on {
		ink = ink.WithAlpha(0)
	}
	ui.Icon(iconCheck).Size(13, 13).Color(ink).Shrink(0).MarginTop(top)
}

// renderModelActions draws what else can be done about the model: the CLI's own
// picker, and making room in the context.
func (a *App) renderModelActions(p theme.Palette, sess core.Session) {
	own := "model"
	if sess.Agent == core.AgentOmp {
		own = "switch"
	}
	spec, _ := catalog.AgentModelSwitch(string(sess.Agent))
	more := spec.MoreInAgent && sess.Attached && a.quickCommand(sess, own)
	compact := a.quickCommand(sess, "compact")
	if !more && !compact {
		return
	}
	ui.Container().FillWidth().Height(1).Background(p.Border.WithAlpha(.7))
	action := func(label string, icon gfx.Icon) bool {
		ui.Key("action-" + label)
		return ui.ButtonBase(label).FillWidth().Height(30).PadX(8).Gap(7).Radius(theme.RadiusRow).Items(ui.Center).Hover(ui.Look{}.Background(p.Hover)).Children(func() {
			ui.Icon(icon).Size(13, 13).Color(p.MutedForeground).Shrink(0)
			ui.Text(label).FontSize(theme.FontControl).Color(p.Foreground).Ellipsis().Grow(1).MinWidth(0)
		}).Clicked()
	}
	ui.Column().FillWidth().Pad(4).Gap(1).Children(func() {
		if more && action(i18n.T("herdr.info.moreModelsAgent", "More in {{name}}…", "name", sess.Agent.DisplayName()), iconTerminal) {
			a.picker.modelOpen = false
			if a.report(a.backend.SendMessage(context.Background(), sess.ID, "/"+own)) {
				a.SetViewMode(ViewTerminal) // where the picker shows
			}
		}
		if compact && action(i18n.T("herdr.info.compactLabel", "Compact context"), iconLayers) {
			a.picker.modelOpen = false
			a.report(a.backend.SendMessage(context.Background(), sess.ID, "/compact"))
		}
	})
}

func (a *App) renderEffortList(p theme.Palette, sess core.Session, run catalog.Running) {
	ui.Column().FillWidth().Pad(4).Gap(1).Children(func() {
		for _, level := range run.Levels {
			name := effortName(level)
			ui.Key("effort-" + level)
			if ui.ButtonBase(name).FillWidth().Height(30).PadX(8).Gap(8).Radius(theme.RadiusRow).Items(ui.Center).Hover(ui.Look{}.Background(p.Hover)).Children(func() {
				renderEffortMeter(catalog.EffortBars(run.Levels, level), p.Foreground)
				ui.Text(name).FontSize(theme.FontControl).Color(p.Foreground).Grow(1)
				renderTick(p, level == run.Effort, 0)
			}).Clicked() {
				a.picker.effortOpen = false
				if level != run.Effort {
					model := ""
					if sess.Agent == core.AgentCodex {
						model = run.Model // /model takes both
					}
					a.setModel(sess.ID, model, level, i18n.T("herdr.info.effortSwitched", "Thinking: {{level}}", "level", name), nil)
				}
			}
		}
	})
}

// switchModel puts the CLI of sess on another model. The usage limit of the one it
// was on is then of no matter.
func (a *App) switchModel(sess core.Session, model, name string) {
	goOn, done := a.picker.goOn, i18n.T("herdr.info.model", "Model: {{model}}", "model", name)
	l, r := limitOf(sess, a.clock()), a.resumer(sess)
	if l == nil || r == nil {
		a.setModel(sess.ID, model, "", done, nil)
		return
	}
	if goOn {
		done = i18n.T("herdr.health.switchedAndContinuing", "Switched to {{model}} — continuing…", "model", name)
	}
	a.setModel(sess.ID, model, "", done, func() {
		a.pane(sess.ID).dismissedLimit = l.Incident()
		if goOn {
			a.resumeNow(sess)
		} else if sess.Resume != nil {
			a.report(r.CancelResume(sess.ID))
		}
	})
}

// setModel switches the CLI, which can take it some seconds, and says done. What is
// to follow then is in then.
func (a *App) setModel(sessionID, model, effort, done string, then func()) {
	a.switching[sessionID] = true
	a.background(func(ctx context.Context) error { return a.backend.SetModel(ctx, sessionID, model, effort) }, func(err error) {
		delete(a.switching, sessionID)
		if a.report(err) {
			a.showNotice(done)
			if then != nil {
				then()
			}
		}
	})
}
