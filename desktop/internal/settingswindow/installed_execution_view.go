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
// chose keeps showing it, or its views would stay refused with no way to choose another.
func (w *window) offersExecution(fact PluginFacts) bool {
	e := fact.Execution
	return w.ctrl.opts.SetNativeExecution != nil && (len(e.Modes) > 1 || lostExecution(fact))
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
		if ui.Select(&mode, choices, label).Grow(1).MaxWidth(240).Label(title).Changed() {
			// Call directly because keyboard Select commits fire Changed() outside the pointer event pass.
			w.ctrl.opts.SetNativeExecution(fact.ID, mode)
		}
	})
}

func executionName(language i18n.Language, mode core.NativeExecutionMode) string {
	if mode == core.NativeExecutionIsolated {
		return i18n.Shared(language, "desktop.nativeExecution.isolated")
	}
	return i18n.Shared(language, "desktop.nativeExecution.inProcess")
}

// inProcessOnlyMark marks a plugin whose native code has no other place to run than Lithe's own
// process, so that a crash it causes is not taken for one of Lithe's. Its tip says so. The list
// has room for the sign alone; the detail adds the words.
func (w *window) inProcessOnlyMark(language i18n.Language, fact PluginFacts, words bool) {
	if !fact.Execution.Only(core.NativeExecutionInProcess) {
		return
	}
	ui.Part("in-process-only")
	label, help := i18n.Shared(language, "desktop.nativeExecution.inProcessOnly"), i18n.Shared(language, "desktop.nativeExecution.inProcessOnlyHelp")
	mark := ui.Row().Shrink(0).Items(ui.Center).Gap(3).HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleStatus}).Tooltip(help)
	if words {
		mark.PadX(6).PadY(2).Radius(4).Stroke(1, w.pal.warning)
	}
	mark.Children(func() {
		if !words {
			ui.Icon(icons.CircleAlert).Size(14, 14).Color(w.pal.warning)
			return
		}
		ui.Icon(icons.CircleAlert).Size(10, 10).Color(w.pal.warning)
		ui.Text(label).FontSize(10).Weight(gfx.WeightSemibold).Color(w.pal.warning)
	})
}
