package settingswindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// offersExecution reports whether there is a choice to show. A plugin that lost a mode the user
// chose keeps showing it, or its views would stay refused with no way to choose another. An
// in-process-only plugin whose global default requests isolation also keeps the choice so the
// user can override it back to in-process.
func (w *window) offersExecution(fact PluginFacts) bool {
	e := fact.Execution
	return w.ctrl.opts.SetNativeExecution != nil && (len(e.Modes) > 1 || lostExecution(fact) ||
		(len(e.Modes) == 1 && e.Automatic == core.NativeExecutionIsolated))
}

func lostExecution(fact PluginFacts) bool {
	e := fact.Execution
	return len(e.Modes) > 0 && e.Choice != core.NativeExecutionAuto && !slices.Contains(e.Modes, e.Choice)
}

// installedExecution is the choice of where the plugin's native code runs.
func (w *window) installedExecution(language i18n.Language, fact PluginFacts) {
	e := fact.Execution
	choices := append([]core.NativeExecutionMode{core.NativeExecutionAuto}, e.Modes...)
	if lostExecution(fact) {
		choices = append(choices, e.Choice)
	}
	label := func(mode core.NativeExecutionMode) string {
		switch {
		case mode != core.NativeExecutionAuto:
			return executionName(language, mode)
		case e.Automatic == "":
			return i18n.Shared(language, "desktop.nativeExecution.automaticMixed")
		}
		return i18n.SharedFormat(language, "desktop.nativeExecution.automatic", map[string]string{"mode": executionName(language, e.Automatic)})
	}
	title := i18n.Shared(language, "desktop.nativeExecution.title")
	w.settingsRow(title, i18n.Shared(language, "desktop.nativeExecution.help"), func() {
		ui.Part("native-execution")
		mode := e.Choice
		if e.Moved() {
			mode = core.NativeExecutionAuto // Lithe decided it, not a choice made before the crashes
		}
		if ui.Select(&mode, choices, label).Grow(1).MaxWidth(240).Label(title).Changed() {
			// Call directly because keyboard Select commits fire Changed() outside the pointer event pass.
			w.ctrl.opts.SetNativeExecution(fact.ID, mode)
		}
	})
}

// nativeExecutionModal edits the global default run mode for native plugins without a
// per-plugin choice.
func (w *window) nativeExecutionModal(language i18n.Language) {
	if !w.nativeExecutionOpen {
		return
	}
	title := i18n.Shared(language, "desktop.nativeExecution.defaultTitle")
	choices := []core.NativeExecutionMode{
		core.NativeExecutionAuto,
		core.NativeExecutionInProcess,
		core.NativeExecutionIsolated,
	}
	label := func(mode core.NativeExecutionMode) string {
		if mode == core.NativeExecutionAuto {
			return i18n.Shared(language, "desktop.nativeExecution.defaultAutomatic")
		}
		return executionName(language, mode)
	}
	body := func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			rowTitle := i18n.Shared(language, "desktop.nativeExecution.title")
			w.settingsRow(rowTitle, i18n.Shared(language, "desktop.nativeExecution.defaultHelp"), func() {
				ui.Part("default-native-execution")
				mode := core.NativeExecutionAuto
				if w.ctrl.opts.DefaultNativeExecution != nil {
					if current := w.ctrl.opts.DefaultNativeExecution(); current != "" {
						mode = current
					}
				}
				if ui.Select(&mode, choices, label).Grow(1).MaxWidth(380).Label(rowTitle).Changed() {
					// Call directly because keyboard Select commits fire Changed() outside the pointer event pass.
					w.ctrl.opts.SetDefaultNativeExecution(mode)
				}
			})
		})
	}
	footer := func() {
		if ui.Button(i18n.Shared(language, "ui.done")).Primary().Clicked() {
			w.nativeExecutionOpen = false
		}
	}
	ui.Part("native-execution-modal")
	ui.Modal(&w.nativeExecutionOpen, title, ui.ModalSpec{Width: 580}, body, footer)
}

func executionName(language i18n.Language, mode core.NativeExecutionMode) string {
	switch mode {
	case core.NativeExecutionIsolated:
		return i18n.Shared(language, "desktop.nativeExecution.isolated")
	case core.NativeExecutionPaused:
		return i18n.Shared(language, "desktop.nativeExecution.paused")
	}
	return i18n.Shared(language, "desktop.nativeExecution.inProcess")
}

// crashProtection says what Lithe did about a plugin that crashed it repeatedly. A plugin that
// runs in a process of its own now has its way back in the run mode; a paused one has it here.
func (w *window) crashProtection(language i18n.Language, fact PluginFacts) {
	text, color := i18n.Shared(language, "desktop.nativeCrash.moved"), w.pal.warning
	switch {
	case fact.Execution.Paused():
		text, color = i18n.Shared(language, "desktop.nativeCrash.paused"), w.pal.danger
	case !fact.Execution.Moved():
		return
	}
	ui.Part("crash-protection")
	ui.Column().FillWidth().Shrink(0).PadX(22).PadBottom(10).Children(func() {
		ui.Row().FillWidth().PadX(10).PadY(7).Gap(10).Items(ui.Center).Radius(6).Background(color.WithAlpha(0.08)).Children(func() {
			ui.Wrap(text).FontSize(12).Color(color).Grow(1).Shrink(1).MinWidth(0)
			if resume := w.ctrl.opts.ResumeNative; resume != nil && fact.Execution.Paused() &&
				ui.Button(i18n.Shared(language, "desktop.nativeCrash.resume")).Outline().XSmall().Shrink(0).Clicked() {
				resume(fact.ID)
			}
		})
	})
}

// inProcessOnlyMark marks a plugin whose native code has no other place to run than Lithe's own
// process, so that a crash it causes is not taken for one of Lithe's, and says when that code is
// paused. Its tip says more. The list has room for the sign alone; the detail adds the words.
func (w *window) inProcessOnlyMark(language i18n.Language, fact PluginFacts, words bool) {
	if !fact.Execution.Only(core.NativeExecutionInProcess) {
		return
	}
	ui.Part("in-process-only")
	label, help, color := i18n.Shared(language, "desktop.nativeExecution.inProcessOnly"), i18n.Shared(language, "desktop.nativeExecution.inProcessOnlyHelp"), w.pal.warning
	if fact.Execution.Paused() {
		label, help, color = i18n.Shared(language, "desktop.nativeExecution.paused"), i18n.Shared(language, "desktop.nativeCrash.paused"), w.pal.danger
	}
	mark := ui.Row().Shrink(0).Items(ui.Center).Gap(3).HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleStatus}).Tooltip(help)
	if words {
		mark.PadX(6).PadY(2).Radius(4).Stroke(1, color)
	}
	mark.Children(func() {
		if !words {
			ui.Icon(icons.CircleAlert).Size(14, 14).Color(color)
			return
		}
		ui.Icon(icons.CircleAlert).Size(10, 10).Color(color)
		ui.Text(label).FontSize(10).Weight(gfx.WeightSemibold).Color(color)
	})
}
