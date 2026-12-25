package ui

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/prompt"
	"alma-herdr/theme"
)

const cliDefault = "CLI default"

// The footer is a display name, not a launch flag. In particular, do not
// invent a slug by replacing spaces in a Codex name with hyphens.
func (a *App) modelLabels(sess core.Session) (model, effort string) {
	if sess.Agent == core.AgentCodex && sess.Attached && !sess.Connecting {
		if src, ok := a.backend.(interface{ CodexFooter(string) (string, string) }); ok {
			model, effort = src.CodexFooter(sess.ID)
		} else {
			snap := a.backend.Terminal(sess.ID)
			screen := snap.PlainText()
			if screen == "" {
				screen = snap.ANSI
			}
			model, effort = prompt.CodexFooter(screen)
		}
	}
	if model == "" {
		model = core.ModelDisplayName(sess.Settings.Model)
	}
	if model == "" {
		model = core.ModelDisplayName(sess.StatusLine.Model)
	}
	if model == "" {
		model = core.ModelDisplayName(sess.Settings.DefaultModel)
	}
	if model == "" {
		model = cliDefault
	}
	if effort == "" {
		effort = strings.ToLower(strings.TrimSpace(sess.Settings.Effort))
	}
	if effort == "" {
		effort = cliDefault
	}
	return model, effort
}

// knownModels offers only launch IDs from this CLI, current and configured
// models first, then recent sessions. Never sort the backend's slice in place.
func (a *App) knownModels(sess core.Session) []string {
	const limit = 8
	var models []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" && len(models) < limit && !slices.Contains(models, id) {
			models = append(models, id)
		}
	}
	add(sess.Settings.Model)
	add(sess.Settings.DefaultModel)
	for _, id := range sess.Settings.Configured {
		add(id)
	}
	if sess.Agent == core.AgentClaude {
		// These are supported CLI aliases, not guessed version numbers.
		add("opus")
		add("sonnet")
		add("haiku")
	}
	sessions := slices.Clone(a.backend.Sessions())
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastActive.After(sessions[j].LastActive) })
	for _, s := range sessions {
		if s.Agent == sess.Agent {
			add(s.Settings.Model)
		}
	}
	return models
}

func (a *App) renderModelControls(p theme.Palette, sess core.Session) {
	model, effort := a.modelLabels(sess)
	efforts := sess.Agent.Efforts()
	// Share dismissal and session-switch handling, but anchor each menu to
	// its own button. The effort control stays visible in narrow panes.
	showEffort := ui.State[bool]("show-effort")
	chip := func(kind, value string, reasoning bool) ui.Box {
		label := kind + ": " + value
		ui.Key("composer-" + kind)
		btn := ui.ButtonBase(label).Tooltip(label).
			Height(theme.SendButtonSize).PadX(5).Gap(4).Items(ui.Center).
			Radius(theme.RadiusControl).Hover(ui.Look{}.Background(p.Hover)).
			Shrink(1).MinWidth(0).Children(func() {
			if reasoning {
				ui.Icon(iconSparkles).Size(11, 11).Color(p.ControlForeground).Shrink(0)
			}
			text := value
			if value == cliDefault && ui.AtLeast(ui.Width(420)) {
				text = label
			}
			ui.Text(text).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).
				Color(p.ControlForeground).Ellipsis().Shrink(1).MinWidth(0)
			if ui.AtLeast(ui.Width(290)) {
				ui.Icon(iconChevronDown).Size(10, 10).Color(p.MutedForeground).Shrink(0)
			}
		})
		if btn.Clicked() {
			a.modelMenuOpen = !a.modelMenuOpen || *showEffort != reasoning
			*showEffort = reasoning
			a.permMenuOpen = false
		}
		return btn
	}
	modelBtn := chip("Model", model, false)
	var effortBtn ui.Box
	if len(efforts) != 0 {
		effortBtn = chip("Effort", effort, true)
	}
	if *showEffort && effortBtn.Valid() {
		ui.Popover(effortBtn, &a.modelMenuOpen, composerMenu(172), func() {
			ui.Column().FillWidth().Gap(2).Children(func() {
				a.renderMenuTitle(p, "Reasoning effort")
				if !slices.Contains(efforts, effort) {
					a.renderMenuRow(p, "Effort ", effort, effort, true)
				}
				for _, level := range efforts {
					if a.renderMenuRow(p, "Effort ", level, level, effort == level) {
						if effort != level {
							a.report(a.backend.SetModel(context.Background(), sess.ID, "", level))
						}
						a.modelMenuOpen = false
					}
				}
			})
		})
		return
	}
	ui.Popover(modelBtn, &a.modelMenuOpen, composerMenu(240), func() {
		ui.Column().FillWidth().Gap(2).Children(func() {
			a.renderMenuTitle(p, "Model")
			if a.renderMenuRow(p, "Model ", "current", model, true) {
				a.modelMenuOpen = false
			}
			pick := func(id string) {
				a.report(a.backend.SetModel(context.Background(), sess.ID, id, ""))
				a.modelMenuOpen = false
			}
			for _, id := range a.knownModels(sess) {
				name := core.ModelDisplayName(id)
				if name != model && a.renderMenuRow(p, "Model ", id, name, false) {
					pick(id)
				}
			}
			// A fresh CLI may not have any history yet. Let the user supply
			// an actual model ID instead of filling the list with guesses.
			custom := ui.State[string]("model-id-" + sess.ID)
			ui.Row().FillWidth().Gap(4).Pad(4).Items(ui.Center).Children(func() {
				field := ui.TextField(custom, "Model ID", "Model ID").Basis(0).Grow(1).MinWidth(0).Height(28)
				id := strings.TrimSpace(*custom)
				apply := ui.Button("Apply").Height(28).Shrink(0).Disabled(id == "")
				if id != "" && (field.Submitted() || apply.Clicked()) {
					pick(id)
				}
			})
		})
	})
}
