// Package uistyle holds the few shared metrics the client's windows paint with, so one
// number describes the same surface everywhere instead of each window choosing its own.
package uistyle

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Bars is the geometry every scrollbar of the client draws with: IDEA's eleven point track
// with a five point thumb, a one point gap from the track's edge, and a twenty point least
// thumb. A window hands it to ui.PageConfig.BarStyle, so its lists, trees and areas agree
// without each one asking for it.
var Bars = components.ScrollBarStyle{Size: 11, HoverSize: 5, Inset: 1, MinThumb: 20}

// Tooltip is the hover tip every window of the client draws, set on each window's theme so
// the workbench, the settings window and the log window show the same tip. Both looks give
// it a dark body with light text and no border: over a white panel a dark tip reads as a
// layer above it without an outline, and IDEA's light look draws its tooltips the same way
// (ToolTip.background #27282E under white text, the border in the body's color). The dark
// look keeps the gray its tips have had. Twelve point text, a four point corner and Viva's
// six point vertical padding keep the tip compact.
func Tooltip(dark bool) gfx.TooltipStyle {
	style := gfx.TooltipStyle{
		Radius: 4, PadX: 12, PadY: 6, FontSize: 12,
		Background: gfx.RGB24(0x27282E), Text: gfx.RGB24(0xFFFFFF),
	}
	if dark {
		style.Background, style.Text = gfx.RGB24(0x33353B), gfx.RGB24(0xD1D3D9)
	}
	return style
}

// ExperimentalTag is the one label for anything still being tested: a whole plugin on the plugin
// page, or a single feature beside its title in a module's own window. It is filled rather than
// outlined, so it does not read as a second source badge. color is the window's warning color.
// With tip, resting the pointer on it says what to expect; leave it out inside a row or button
// that is pressed as a whole, because a label with a tip takes the press.
func ExperimentalTag(language i18n.Language, color gfx.Color, tip bool) {
	ui.Part("experimental")
	label := i18n.Shared(language, "desktop.experimental.label")
	tag := ui.Row().Shrink(0).PadX(6).PadY(2).Radius(4).Background(color.WithAlpha(0.14))
	if tip {
		tag.HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleStatus}).Tooltip(i18n.Shared(language, "desktop.experimental.help"))
	}
	tag.Children(func() {
		ui.Text(label).FontSize(10).Weight(gfx.WeightSemibold).Color(color)
	})
}

// SettingsRow is the vertical spacing for an individual settings form entry.
func SettingsRow() ui.Box {
	return ui.Column().FillWidth().Shrink(0).Gap(4).PadY(6)
}

// SettingsLine wraps the title and its control together on narrow pages.
func SettingsLine() ui.Box {
	return ui.Flow().FillWidth().MinHeight(30).Items(ui.Center).Gap(8).LineGap(6)
}

// SettingsTitle aligns labels and their host-provided information buttons.
func SettingsTitle() ui.Box {
	ui.Part("title")
	return ui.Row().Basis(0).Grow(2).Shrink(1).MinWidth(120).Items(ui.Center).Gap(8)
}
