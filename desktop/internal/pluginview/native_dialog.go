package pluginview

import (
	"errors"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The consent dialog is the one surface that asks to run native code, whether it is
// shown on a tool window or inside a settings region. Its parts follow the dialog's
// content width, so the same layout holds for every plugin and language.
const (
	consentDialogWidth = 540
	consentLabelWidth  = 128
	consentScrollStep  = 32
)

// The two value lines of the details card, each with its own drag state.
const (
	consentLibrary = iota
	consentDigest
)

// consentScroll is the drag state of one value line. The line itself scrolls
// sideways with the wheel and the arrow keys; a pointer press on it pans the line,
// so dragging the clipped value reaches the part that is out of view.
type consentScroll struct {
	state        *ui.ScrollState
	dragging     bool
	originX      float32
	originOffset float32
}

// copyText puts a consent value on the clipboard; a test replaces it.
var copyText = app.SetClipboardText

// WarningNotice draws the amber callout shown before native code runs. It is shared
// by the consent dialog and the install review so both speak in the same voice.
func WarningNotice(p Palette, title, body string) ui.Box {
	return notice(p, p.Warning, title, body, p.Text)
}

// ErrorNotice draws the red callout shown above the warning after a native view failed.
func ErrorNotice(p Palette, text string) ui.Box {
	return notice(p, p.Error, "", text, p.Error)
}

func notice(p Palette, tone gfx.Color, title, body string, bodyColor gfx.Color) ui.Box {
	return ui.Row().FillWidth().Items(ui.Start).Gap(10).Pad(12).Radius(10).
		Background(tone.WithAlpha(0.10)).Border(1, tone.WithAlpha(0.34)).Children(func() {
		ui.Icon(icons.CircleAlert).Size(15, 15).Shrink(0).Color(tone)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			if title != "" {
				ui.Wrap(title).FillWidth().FontSize(12.5).Bold().Color(tone)
			}
			if body != "" {
				ui.Wrap(body).FillWidth().FontSize(12.5).LineHeight(19).Color(bodyColor)
			}
		})
	})
}

// consentDialog declares the modal that asks for consent. It reports whether the
// user dismissed it without authorizing: Escape, the close button, the scrim or Cancel.
func (v *Native) consentDialog(p Palette) bool {
	language, source := v.opts.Language, v.opts.Source
	library := filepath.Join(source.Package, filepath.FromSlash(source.View.Library))
	subtitle := source.PluginID
	if source.Version != "" {
		subtitle += " · " + source.Version
	}
	cancelled := false
	closed := ui.Modal(&v.consentOpen, i18n.Shared(language, "desktop.nativeView.title"),
		ui.ModalSpec{Description: subtitle, Width: consentDialogWidth}, func() {
			ui.Column().FillWidth().Gap(10).Children(func() {
				switch v.failed {
				case "desktop.nativeView.isolated":
					ErrorNotice(p, i18n.Shared(language, "desktop.nativeView.isolated"))
				case "desktop.nativeView.unsupported":
					ErrorNotice(p, i18n.Shared(language, "desktop.nativeView.unsupported"))
				case "desktop.nativeView.crashing":
					ErrorNotice(p, i18n.Shared(language, "desktop.nativeView.crashing"))
				case "desktop.nativeView.failed":
					ErrorNotice(p, i18n.Shared(language, "desktop.nativeView.failed"))
				}
				WarningNotice(p,
					i18n.Shared(language, "desktop.nativeView.riskTitle"),
					i18n.Shared(language, "desktop.nativeView.risk"))
				v.consentDetails(p, language, source, library)
				ui.Row().FillWidth().Items(ui.Start).Gap(6).Children(func() {
					ui.Icon(icons.Info).Size(13, 13).Shrink(0).Color(p.TextMuted)
					ui.Wrap(i18n.Shared(language, "desktop.nativeView.sessionNote")).FontSize(11.5).Color(p.TextMuted).Grow(1).Shrink(1)
				})
			})
		}, func() {
			if ui.Button(i18n.Shared(language, "ui.cancel")).Ghost().Clicked() {
				cancelled = true
			}
			ui.Spacer()
			if ui.Button(i18n.Shared(language, "desktop.nativeView.always")).Outline().
				Tooltip(i18n.Shared(language, "desktop.nativeView.alwaysNote")).Clicked() {
				v.authorize(pluginservice.NativeAlways)
			}
			if ui.Button(i18n.Shared(language, "desktop.nativeView.session")).Outline().Clicked() {
				v.authorize(pluginservice.NativeSession)
			}
			if ui.Button(i18n.Shared(language, "desktop.nativeView.allow")).Primary().AutoFocus().Clicked() {
				v.authorize(pluginservice.NativeOnce)
			}
		})
	return closed || cancelled
}

func (v *Native) consentDetails(p Palette, language i18n.Language, source pluginservice.NativeSource, library string) {
	ui.Column().FillWidth().Background(p.Background).Radius(10).Border(1, p.Line).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(12).PadX(12).MinHeight(34).Children(func() {
			ui.Wrap(i18n.Shared(language, "desktop.nativeView.plugin")).Width(consentLabelWidth).Shrink(0).FontSize(12).Color(p.TextSecondary)
			ui.Text(source.PluginID).Mono().FontSize(11.5).Color(p.Text).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
			if source.Version != "" {
				ui.Text(source.Version).Mono().FontSize(11).Color(p.TextSecondary).Background(p.Line).Radius(4).PadSides(1, 6, 1, 6).Shrink(0)
			}
		})
		consentDivider(p)
		v.consentValueRow(p, language, consentLibrary, i18n.Shared(language, "desktop.nativeView.library"), library)
		consentDivider(p)
		v.consentValueRow(p, language, consentDigest, i18n.Shared(language, "desktop.nativeView.digest"), source.View.SHA256)
	})
}

func consentDivider(p Palette) {
	ui.Column().FillWidth().Height(1).Background(p.Line)
}

// consentValueRow keeps a long path or digest on one line that scrolls sideways, so
// the dialog never grows taller with the length of a path. A control over the line
// pans it on a pointer drag, beside the wheel and the arrow keys; the icon-only
// copy button copies the whole value, not only the visible part.
func (v *Native) consentValueRow(p Palette, language i18n.Language, index int, label, value string) {
	kind := "library"
	if index == consentDigest {
		kind = "digest"
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(12).PadX(12).MinHeight(34).Children(func() {
		ui.Wrap(label).Width(consentLabelWidth).Shrink(0).FontSize(12).Color(p.TextSecondary)
		ui.Stack().Height(20).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			area := ui.Scroll().Sideways().Scrollbars().ScrollbarSize(4).Fill().Children(func() {
				ui.Text(value).Mono().FontSize(11.5).Color(p.Text)
			})
			v.consentScrolls[index].state = area.ScrollState()
			ui.Control(value, &v.consentScrollHandlers[index]).Fill().Draw(func(d *ui.DrawContext) {
				if d.State.FocusVisible {
					d.Canvas.RoundedOutline(d.Rect.Inset(gfx.All(1)), 4, 1, d.Fade(p.Accent))
				}
			})
		})
		text, glyph := i18n.Shared(language, "desktop.nativeView.copy"), icons.Copy
		if v.copied == kind {
			text, glyph = i18n.Shared(language, "desktop.nativeView.copied"), icons.Check
		}
		if ui.Button(text).Icon(glyph).IconOnly().Ghost().Size(26, 26).Shrink(0).Tooltip(text).Clicked() {
			if err := copyText(value); err != nil {
				if v.opts.Failed != nil {
					v.opts.Failed(errors.New("native consent copy failed"))
				}
			} else {
				v.copied = kind
			}
		}
	})
}

// consentScrollPointer pans a value line while the pointer drags across it. The
// control over the line takes the press, so the moves keep coming to it even where
// the pointer leaves the value while the button is held.
func (v *Native) consentScrollPointer(index int, event gfx.PointerEvent) gfx.EventResult {
	sc := &v.consentScrolls[index]
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary || sc.state == nil {
			return gfx.EventResult{}
		}
		sc.dragging = true
		sc.originX, sc.originOffset = event.X, sc.state.OffsetX
		return gfx.EventResult{Handled: true}
	case gfx.PointerMove:
		if !sc.dragging || sc.state == nil {
			return gfx.EventResult{}
		}
		target := sc.originOffset - (event.X - sc.originX)
		sc.state.ScrollToX(min(max(target, 0), sc.state.MaxX()))
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.PointerUp:
		if !sc.dragging {
			return gfx.EventResult{}
		}
		sc.dragging = false
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// consentScrollKey scrolls a value line with the left and right arrows while it has
// the focus; every other key goes on to the dialog.
func (v *Native) consentScrollKey(index int, event gfx.KeyEvent) gfx.EventResult {
	sc := &v.consentScrolls[index]
	if sc.state == nil || event.Release || event.Modifiers&^gfx.ModifierShift != 0 {
		return gfx.EventResult{}
	}
	step := float32(0)
	switch event.Key {
	case gfx.KeyLeft:
		step = -consentScrollStep
	case gfx.KeyRight:
		step = consentScrollStep
	default:
		return gfx.EventResult{}
	}
	before := sc.state.OffsetX
	sc.state.ScrollToX(min(max(before+step, 0), sc.state.MaxX()))
	return gfx.EventResult{Handled: true, Repaint: sc.state.OffsetX != before}
}

// resetConsentScrolls drops any drag that was held when the dialog closed, so the
// next paint does not treat a hover as a drag.
func (v *Native) resetConsentScrolls() {
	for i := range v.consentScrolls {
		v.consentScrolls[i].dragging = false
	}
}

// dismissedView is what the surface shows after consent was cancelled without
// authorizing: nothing runs, and the dialog can be reopened for the same view.
func (v *Native) dismissedView(p Palette, fill bool) {
	language := v.opts.Language
	placeholder(p, fill, icons.Shield, i18n.Shared(language, "desktop.nativeView.dismissed"), func() {
		if ui.Button(i18n.Shared(language, "desktop.nativeView.authorize")).Outline().Clicked() {
			v.dismissed, v.consentOpen, v.copied = false, true, ""
		}
	})
}

// pausedView is what the surface shows of a plugin that crashed Lithe repeatedly and can run
// nowhere else than in Lithe's process: nothing runs until the user lifts that.
func (v *Native) pausedView(p Palette, fill bool) {
	language := v.opts.Language
	placeholder(p, fill, icons.CircleAlert, i18n.Shared(language, "desktop.nativeCrash.paused"), func() {
		resume := v.opts.Resume
		if resume == nil {
			return
		}
		if ui.Button(i18n.Shared(language, "desktop.nativeCrash.resume")).Outline().Clicked() {
			v.start(pluginservice.NativeCheck, func() error {
				if err := resume(); err != nil {
					return errors.Join(pluginservice.ErrNativePaused, err)
				}
				return nil
			})
		}
	})
}

// placeholder stands in for a view that does not run: why, and what can be done about it.
func placeholder(p Palette, fill bool, icon gfx.Icon, text string, action func()) {
	if fill {
		ui.Column().Fill().Center().Gap(10).Pad(24).Children(func() {
			ui.Icon(icon).Size(26, 26).Color(p.TextMuted)
			ui.Wrap(text).FontSize(12.5).Color(p.TextSecondary).MaxWidth(420).TextCenter()
			action()
		})
		return
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(10).Pad(12).Children(func() {
		ui.Icon(icon).Size(16, 16).Shrink(0).Color(p.TextMuted)
		ui.Wrap(text).FontSize(12.5).Color(p.TextSecondary).Grow(1).Shrink(1)
		action()
	})
}
