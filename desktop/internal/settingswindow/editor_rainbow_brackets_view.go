package settingswindow

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The Core editor preference accepts up to eight colors per theme.
const rainbowPaletteCapacity = 8

type rainbowSwatch struct {
	picker ui.ColorPickerState
	color  gfx.Color
}

type rainbowPaletteEditor struct {
	swatches []*rainbowSwatch
	add      rainbowSwatch
}

func (p *rainbowPaletteEditor) load(colors []string) {
	if len(p.swatches) != len(colors) {
		p.swatches = make([]*rainbowSwatch, len(colors))
		for i := range p.swatches {
			p.swatches[i] = &rainbowSwatch{}
		}
	}
	for i, hex := range colors {
		color, _ := syntax.ParseColor(hex)
		p.swatches[i].color = gfx.RGB24(uint32(color))
	}
}

func (p *rainbowPaletteEditor) changed(colors []string) ([]string, bool) {
	for i, swatch := range p.swatches {
		if !swatch.picker.Applied() {
			continue
		}
		if swatch.color.Alpha == 0 {
			if len(colors) == 1 {
				return nil, true
			}
			return slices.Delete(slices.Clone(colors), i, i+1), true
		}
		hex := rainbowHex(swatch.color)
		if hex == colors[i] {
			return nil, false
		}
		result := slices.Clone(colors)
		result[i] = hex
		return result, true
	}
	if p.add.picker.Applied() && p.add.color.Alpha != 0 && len(colors) < rainbowPaletteCapacity {
		return append(slices.Clone(colors), rainbowHex(p.add.color)), true
	}
	return nil, false
}

func rainbowHex(color gfx.Color) string {
	return fmt.Sprintf("#%02X%02X%02X", uint8(color.Red*255+.5), uint8(color.Green*255+.5), uint8(color.Blue*255+.5))
}

func (w *window) loadRainbowPalettes(value core.EditorPreferences) {
	w.rainbowLight.load(value.RainbowLightColors)
	w.rainbowDark.load(value.RainbowDarkColors)
}

func (w *window) editorRainbowCard() {
	w.card(i18n.Shared(w.marketLanguage(), "desktop.editorPrefs.rainbowBrackets"), "", func() {
		w.rainbowControls(w.sess.values.EditorPreferences)
	})
}

func (w *window) rainbowControls(current core.EditorPreferences) {
	lang := w.marketLanguage()
	ui.Row().FillWidth().Items(ui.Center).Gap(20).Children(func() {
		ui.Part("rainbow-brackets")
		ui.Row().Items(ui.Center).Gap(6).Children(func() {
			if ui.Switch(&current.RainbowBrackets, i18n.Shared(lang, "desktop.editorPrefs.rainbowBrackets")).Changed() {
				w.setEditorPresentation(current)
			}
			ui.Part("brackets-info")
			w.infoButton(i18n.Shared(lang, "desktop.editorPrefs.rainbowBracketsHelp"))
		})
		ui.Part("rainbow-variables")
		ui.Row().Items(ui.Center).Gap(6).Children(func() {
			if ui.Switch(&current.RainbowVariables, i18n.Shared(lang, "desktop.editorPrefs.rainbowVariables")).Changed() {
				w.setEditorPresentation(current)
			}
			ui.Part("variables-info")
			w.infoButton(i18n.Shared(lang, "desktop.editorPrefs.rainbowVariablesHelp"))
		})
	})
	ui.Part("rainbow-indent-guides-row")
	ui.Row().Items(ui.Center).Gap(6).Children(func() {
		ui.Part("rainbow-indent-guides")
		if ui.Switch(&current.RainbowIndentGuides, i18n.Shared(lang, "desktop.editorPrefs.rainbowIndentGuides")).
			Disabled(!current.IndentGuides).Changed() {
			w.setEditorPresentation(current)
		}
		ui.Part("rainbow-indent-guides-info")
		w.infoButton(i18n.Shared(lang, "desktop.editorPrefs.rainbowIndentGuidesHelp"))
	})
	if !current.RainbowBrackets && !current.RainbowVariables && !current.RainbowIndentGuidesEffective {
		return
	}
	stored := w.sess.values.EditorStoredPreferences
	light, lightChanged := w.rainbowLight.changed(current.RainbowLightColors)
	dark, darkChanged := w.rainbowDark.changed(current.RainbowDarkColors)
	if lightChanged || darkChanged {
		if lightChanged {
			stored.RainbowLightColors = light
		}
		if darkChanged {
			stored.RainbowDarkColors = dark
		}
		if value, ok := w.resolveEditorPresentation(stored); ok {
			w.publishEditorPresentation(stored, value)
			current = value
		}
		w.loadRainbowPalettes(current)
	}
	ui.Part("rainbow-light")
	w.rainbowPaletteRow(&w.rainbowLight, i18n.Shared(lang, "desktop.editorPrefs.rainbowLightColors"), false, current)
	ui.Part("rainbow-dark")
	w.rainbowPaletteRow(&w.rainbowDark, i18n.Shared(lang, "desktop.editorPrefs.rainbowDarkColors"), true, current)
}

func (w *window) rainbowPaletteRow(draft *rainbowPaletteEditor, title string, dark bool, current core.EditorPreferences) {
	lang := w.marketLanguage()
	labels := base.ColorPickerLabels{
		Saturation:   i18n.Shared(lang, "desktop.editorPrefs.rainbowSaturation"),
		Hue:          i18n.Shared(lang, "desktop.editorPrefs.rainbowHue"),
		Hex:          i18n.Shared(lang, "desktop.editorPrefs.rainbowHex"),
		InvalidColor: i18n.Shared(lang, "desktop.editorPrefs.rainbowInvalidHex"),
		Clear:        i18n.Shared(lang, "ui.remove"),
		Cancel:       w.text.Settings.Cancel,
		Apply:        i18n.Shared(lang, "ui.save"),
	}
	if len(draft.swatches) == 1 {
		labels.Clear = i18n.Shared(lang, "desktop.editorPrefs.rainbowResetPalette")
	}
	w.settingsRow(title, "", func() {
		ui.Part("swatches")
		ui.Row().Items(ui.Center).Gap(5).Children(func() {
			for i, swatch := range draft.swatches {
				label := i18n.SharedFormat(lang, "desktop.editorPrefs.rainbowPaletteColor", map[string]string{
					"palette": title, "number": strconv.Itoa(i + 1),
				})
				ui.KeyInt(i)
				ui.ColorPicker(&swatch.picker, &swatch.color, label).
					Size(22, 22).RoundTrigger().PanelLabels(labels)
			}
			if len(draft.swatches) < rainbowPaletteCapacity {
				addLabels := labels
				addLabels.Clear = i18n.Shared(lang, "ui.clear")
				label := i18n.SharedFormat(lang, "desktop.editorPrefs.rainbowAddColor", map[string]string{"palette": title})
				ui.Part("add")
				ui.ColorPicker(&draft.add.picker, &draft.add.color, label).
					Size(22, 22).RoundTrigger().NoColor(true).TriggerIcon(&icons.Plus).PanelLabels(addLabels)
			}
		})
		ui.Part("preview")
		rainbowPreview(draft, dark, current.RainbowBrackets, current.RainbowVariables)
	})
}

func rainbowPreview(draft *rainbowPaletteEditor, dark, brackets, variables bool) {
	look := paletteFor(dark)
	const opening = "([{"
	const closing = ")]}"
	previewColor := func(i int) gfx.Color {
		swatch := draft.swatches[i]
		if pending, ok := swatch.picker.Draft(); ok {
			return pending
		}
		return swatch.color
	}
	ui.Row().Items(ui.Center).Height(22).MarginLeft(12).PadX(5).Radius(4).Background(look.window).
		Stroke(0.5, look.border).Children(func() {
		if !brackets && !variables {
			for i := range draft.swatches {
				ui.Text("│").Mono().Color(previewColor(i)).FontSize(12)
			}
			return
		}
		paint := func(samples string, i int) {
			index := i % len(samples)
			ui.Text(samples[index : index+1]).Mono().Color(previewColor(i)).FontSize(12)
		}
		if brackets {
			for i := range draft.swatches {
				paint(opening, i)
			}
		}
		if variables && len(draft.swatches) > 0 {
			color := previewColor(0)
			// i18n-exempt: identifier: code preview variable identifier
			ui.Text("x").Mono().Color(color).FontSize(12)
			ui.Text("+").Mono().Color(look.text).FontSize(12)
			// i18n-exempt: identifier: code preview variable identifier
			ui.Text("x").Mono().Color(color).FontSize(12)
		} else {
			// i18n-exempt: identifier: code preview variable identifier
			ui.Text("x").Mono().Color(look.text).FontSize(12)
		}
		if brackets {
			for i := len(draft.swatches) - 1; i >= 0; i-- {
				paint(closing, i)
			}
		}
	})
}
