package settingswindow

import (
	"encoding/json"
	"strconv"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This synthetic provider consumes only the public configuration and sends
// patches through the opener. It lets the host interaction tests exercise Viva
// input, including focus and footer routing, without a concrete plugin.
func (f *fakeTerminalSettingsSession) controls(cfg terminalSettingsConfig) error {
	var patch terminalSettingsPatch
	ui.Column().Fill().Pad(16).Gap(6).Children(func() {
		ui.Text(cfg.Badge)
		l := cfg.Labels
		ui.Row().FillWidth().Gap(14).Items(ui.Center).Children(func() {
			shell := cfg.Shell
			paths := []string{""}
			labels := map[string]string{"": cfg.ShellAutoLabel}
			for _, choice := range cfg.Shells {
				paths = append(paths, choice.Path)
				labels[choice.Path] = choice.Label
			}
			if _, ok := labels[shell]; !ok {
				paths = append(paths, shell)
				labels[shell] = cfg.ShellMissingLabel
			}
			ui.Text(l.DefaultShellTitle)
			ui.Part("shell")
			if ui.Select(&shell, paths, func(s string) string { return labels[s] }).Width(selectWidth).Label(l.DefaultShellLabel).Disabled(!cfg.ShellsLoaded).Changed() {
				patch.Shell = &shell
			}
		})
		ui.Text(l.BehaviorTitle)
		b := cfg.Behavior
		for _, sw := range []struct {
			label            string
			value            *bool
			inverse, offered bool
		}{
			{l.ShellIntegration, &b.DisableShellIntegration, true, true},
			{l.ClickMove, &b.DisableClickMove, true, true},
			{l.OptionAsMeta, &b.OptionAsMeta, false, cfg.OptionAsMetaOffered},
			{l.CtrlVPaste, &b.CtrlVSendsToProgram, true, cfg.CtrlVOffered},
			{l.WordWrap, &b.DisableWordWrap, true, true},
		} {
			if !sw.offered {
				continue
			}
			on := *sw.value != sw.inverse
			ui.Key(sw.label)
			if ui.Switch(&on, sw.label).Changed() {
				*sw.value = on != sw.inverse
				patch.Behavior = &b
			}
		}
		ui.Row().FillWidth().Gap(14).Items(ui.Center).Children(func() {
			ui.Text(l.ScrollbackTitle)
			ui.Part("history")
			history := gfx.Item(3)
			box := ui.TextField(&f.field, l.ScrollbackTitle, "", ui.WithID(history)).Width(100)
			if box.Changed() {
				f.editing = true
			}
			if box.Submitted() || (f.editing && ui.Canvas().Focused() != history) {
				if n, err := strconv.Atoi(f.field.Text()); err == nil {
					patch.Scrollback = &n
				}
				f.editing = false
			}
			ui.Part("less")
			if ui.Button(l.ScrollbackLess).Clicked() {
				n := max(cfg.Scrollback.Value-cfg.Scrollback.Step, cfg.Scrollback.Min)
				patch.Scrollback = &n
			}
		})
		ui.Text(l.CursorTitle)
		ui.Row().FillWidth().Gap(14).Items(ui.Center).Children(func() {
			cursor := cfg.Cursor
			selectValue := func(label string, value *string, values []string, names map[string]string) {
				ui.Text(label)
				ui.Key(label)
				if ui.Select(value, values, func(s string) string { return names[s] }).Width(selectWidth).Label(label).Changed() {
					patch.Cursor = &cursor
				}
			}
			selectValue(l.CursorShape, &cursor.Shape, []string{"", "bar", "underline"}, map[string]string{"": l.CursorShapeBlock, "bar": l.CursorShapeBar, "underline": l.CursorShapeUnderline})
			selectValue(l.CursorThickness, &cursor.Thickness, []string{"thin", "", "thick"}, map[string]string{"thin": l.CursorThin, "": l.CursorNormal, "thick": l.CursorThick})
		})
	})
	if patch == (terminalSettingsPatch{}) {
		return nil
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	return f.onUpdate(raw)
}
