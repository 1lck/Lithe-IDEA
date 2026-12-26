package aiwindow

import (
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// focusRing is the ring a control wears while the keyboard focuses it.
func (w *window) focusRing() ui.Look {
	focused := components.ButtonRecipe(w.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	return ui.Look{}.Ring(focused.RingWidth, focused.Ring)
}

// iconButton is a quiet 26-point square button that shows icon and names itself label in its
// tooltip. It reports a click.
func (w *window) iconButton(icon gfx.Icon, label string, disabled bool) bool {
	p := &w.pal
	button := ui.ButtonBase(label).Size(26, 26).Shrink(0).Radius(7).Center().Disabled(disabled).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing()).
		Tooltip(label)
	color := p.ctlFg
	if disabled {
		color = p.faint
	}
	button.Children(func() {
		ui.Icon(icon).Size(15, 15).Color(color)
	})
	return button.Clicked()
}

// rowButton is an icon button at the end of a library row. It returns the button, so the row reads
// its click and its state, and hides it while neither the pointer nor the keyboard is on the row.
func (w *window) rowButton(icon gfx.Icon, label string, disabled bool) ui.Box {
	p := &w.pal
	button := ui.ButtonBase(label).Size(28, 28).Shrink(0).Radius(7).Center().Disabled(disabled).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing()).
		Tooltip(label)
	color := p.ctlFg
	if disabled {
		color = p.faint
	}
	button.Children(func() {
		ui.Icon(icon).Size(15, 15).Color(color)
	})
	return button
}

// hoverRow gives row an identity that only takes the pointer, with no tab stop, so what reveal
// declares in it can follow it: the row's state takes in what the row holds.
func hoverRow(row ui.Box) ui.Box {
	return row.HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
}

// reveal is the group of buttons at the end of row, which hoverRow gave an identity: it shows
// while the pointer or the keyboard is on the row or anything in it, and keeps its room otherwise,
// so the row does not move.
func reveal(row ui.Box) ui.Box {
	shown := ui.Look{}.Opacity(1)
	return ui.Row().Shrink(0).Gap(8).Items(ui.Center).Opacity(0).
		StateFrom(row).Hover(shown).Pressed(shown).Focused(shown)
}

// infoButton is the information glyph: resting the pointer on it shows help, so the explanation
// is there for whoever wants it and takes no room otherwise. The tip opens to the left of the
// glyph when there is no room on its right.
func (w *window) infoButton(help string) {
	ui.Row().Size(18, 18).Shrink(0).Center().Children(func() {
		ui.Button(i18n.Shared(w.lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
			Tooltip(help).TooltipOn(ui.TooltipRight)
	})
}

// buttonKind is how a text button looks.
type buttonKind uint8

const (
	// buttonAction is a bordered button on the card color, the common action.
	buttonAction buttonKind = iota
	// buttonPrimary is filled with the accent: the action a dialog or a bar leads to.
	buttonPrimary
	// buttonGhost is text alone until the pointer is on it.
	buttonGhost
	// buttonDanger is ghost text that turns red under the pointer: an action that removes.
	buttonDanger
	// buttonDangerFill is filled red: the confirmation of a removal.
	buttonDangerFill
	// buttonSoft is a borderless pill on the pill color: an action repeated down a list, such as
	// the resume of every session, which a border on each row would make busy.
	buttonSoft
)

// textButton is a button with words and, when icon is not empty, an icon before them. It
// reports a click.
func (w *window) textButton(label string, icon gfx.Icon, kind buttonKind, disabled bool) bool {
	p := &w.pal
	button := ui.ButtonBase(label).Shrink(0).Gap(5).Items(ui.Center).Disabled(disabled).Focus(w.focusRing())
	ink, weight := p.fg, float32(0)
	switch kind {
	case buttonAction:
		button = button.Height(27).PadX(10).Radius(7).Background(p.card).Border(1, p.line).
			Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover))
	case buttonSoft:
		weight = gfx.WeightMedium
		button = button.Height(27).PadX(14).Radius(7).Background(p.pill).
			Hover(ui.Look{}.Background(p.pillHover)).Pressed(ui.Look{}.Background(p.pillHover).Opacity(0.84))
	case buttonPrimary:
		ink, weight = p.accentFg, gfx.WeightMedium
		button = button.Height(27).PadX(12).Radius(7).Background(p.accent).
			Hover(ui.Look{}.Opacity(0.92)).Pressed(ui.Look{}.Opacity(0.84))
	case buttonDangerFill:
		ink, weight = p.accentFg, gfx.WeightMedium
		if !p.dark {
			ink = gfx.RGB24(0xffffff)
		}
		button = button.Height(27).PadX(12).Radius(7).Background(p.red).
			Hover(ui.Look{}.Opacity(0.92)).Pressed(ui.Look{}.Opacity(0.84))
	case buttonGhost:
		ink = p.ctlFg
		button = button.Height(24).PadX(7).Radius(6).
			Hover(ui.Look{}.Background(p.pill).Color(p.fg)).Pressed(ui.Look{}.Background(p.pillHover))
	case buttonDanger:
		ink = p.ctlFg
		button = button.Height(24).PadX(7).Radius(6).
			Hover(ui.Look{}.Background(p.redSoft).Color(p.red)).Pressed(ui.Look{}.Background(p.redSoft))
	}
	if disabled {
		button = button.Opacity(0.5)
	}
	button.Children(func() {
		if hasIcon(icon) {
			ui.Icon(icon).Size(13, 13).Color(ink).Shrink(0)
		}
		ui.Text(label).FontSize(12).Weight(weight).Color(ink)
	})
	return button.Clicked()
}

// segment is one option of a segmented control: its words, and an icon and a count beside them
// when they are not empty.
type segment struct {
	label string
	icon  gfx.Icon
	count string
}

// segmented is a row of options on a sunken track with the chosen one raised on it. It reports
// the option clicked other than the chosen one.
func (w *window) segmented(options []segment, chosen int) (int, bool) {
	return w.segmentedDisabled(options, chosen, false)
}

// segmentedDisabled is segmented that disables every option when disabled is true.
func (w *window) segmentedDisabled(options []segment, chosen int, disabled bool) (int, bool) {
	p := &w.pal
	picked, changed := chosen, false
	ui.Row().Shrink(0).Pad(2).Radius(7).Background(p.segTrack).Items(ui.Center).Children(func() {
		for i, option := range options {
			on := i == chosen
			ui.KeyInt(i)
			button := ui.ButtonBase(option.label).Height(22).PadX(10).Radius(5).Gap(5).Items(ui.Center).
				Disabled(disabled).Focus(w.focusRing())
			ink := p.muted
			if on {
				ink = p.fg
				button = button.Background(p.segThumb).Shadow(gfx.ShadowXS)
			} else if !disabled {
				button = button.Hover(ui.Look{}.Color(p.fg))
			}
			if disabled {
				button = button.Opacity(0.5)
			}
			button.Children(func() {
				if hasIcon(option.icon) {
					ui.Icon(option.icon).Size(13, 13).Color(ink).Shrink(0)
				}
				weight := float32(0)
				if on {
					weight = gfx.WeightMedium
				}
				ui.Text(option.label).FontSize(12).Weight(weight).Color(ink)
				if option.count != "" {
					ui.Text(option.count).FontSize(10.5).Color(p.faint)
				}
			})
			if !disabled && button.Clicked() && !on {
				picked, changed = i, true
			}
		}
	})
	return picked, changed
}

// card is a white box with a hairline border and rounded corners that the page's lists and
// figures sit in.
func (w *window) card() ui.Box {
	return w.cardBox(ui.Column())
}

// cardBox applies card styling to a caller-supplied container box so viva vet sees the container.
func (w *window) cardBox(box ui.Box) ui.Box {
	return box.FillWidth().Background(w.pal.card).Border(1, w.pal.line).Radius(12).Clip()
}

// rule is the hairline between two rows of a card.
func (w *window) rule() {
	ui.Row().FillWidth().Height(1).Shrink(0).Background(w.pal.line2)
}

// tagTone is the color of a tag.
type tagTone uint8

const (
	tagPlain tagTone = iota
	tagWarn
	tagAccent
	tagGreen
	tagRed
	tagFaint
)

// tag is a small rounded label beside a name: a state, a kind or an origin.
func (w *window) tag(text string, tone tagTone) ui.Box { return w.tagged(text, tone, false) }

// codeTag is a tag whose text is typed as code, such as a hook's matcher: it is set in the
// fixed-pitch face. Mono goes to the Text inside, as the tag itself is a Row.
func (w *window) codeTag(text string, tone tagTone) ui.Box {
	return w.tagged(text, tone, true)
}

func (w *window) tagged(text string, tone tagTone, mono bool) ui.Box {
	return w.taggedAt(text, tone, mono, 20, 11)
}

// taggedAt is a tag of the given height whose text has the given size: the rows of the Library's
// items set theirs smaller than a page's.
func (w *window) taggedAt(text string, tone tagTone, mono bool, height, size float32) ui.Box {
	p := &w.pal
	ink, fill, dot := p.fg2, p.pill, false
	switch tone {
	case tagWarn:
		ink, fill, dot = p.amber, p.amberSoft, true
	case tagAccent:
		ink, fill = p.accent, p.accentSoft
	case tagGreen:
		ink, fill, dot = p.green, p.greenSoft, true
	case tagRed:
		ink, fill, dot = p.red, p.redSoft, true
	case tagFaint:
		ink = p.faint
	}
	box := ui.Row().Height(height).Shrink(0).PadX(7).Gap(5).Radius(6).Background(fill).Items(ui.Center)
	box.Children(func() {
		if dot {
			ui.Row().Size(5, 5).Radius(2.5).Background(ink).Shrink(0)
		}
		label := ui.Text(text).FontSize(size).Color(ink)
		if mono {
			label.Mono()
		}
	})
	return box
}

// toggle is the switch of a row, bound to *value, which may be a copy the caller writes back: c
// names the switch with a Part, which Viva keeps whatever value it is bound to. On, its track is
// the accent with the knob at its end. A click flips *value as the switch is declared, and toggle
// reports it.
func (w *window) toggle(value *bool, label string, disabled bool) bool {
	p := &w.pal
	on := *value
	track := p.line
	if on {
		track = p.accent
	}
	knob := gfx.RGB24(0xffffff)
	align := ui.Start
	if on {
		align = ui.End
	}
	box := ui.SwitchBase(value, label).Size(32, 19).Shrink(0).Pad(2).Radius(10).Background(track).
		Items(ui.Center).Justify(align).Focus(w.focusRing()).Disabled(disabled)
	if disabled {
		box = box.Opacity(0.4)
	}
	box.Children(func() {
		ui.Row().Size(15, 15).Radius(7.5).Background(knob).Shadow(gfx.ShadowXS)
	})
	return box.Changed()
}

// empty is the dashed box a list shows when it has nothing: a title, a sentence under it and,
// when action is not nil, what the user can do.
func (w *window) empty(title, text string, action func()) {
	p := &w.pal
	ui.Column().FillWidth().PadSides(34, 20, 30, 20).Gap(6).Items(ui.Center).Background(p.card).
		Border(1, p.line).Dashed().Radius(12).Children(func() {
		ui.Text(title).FontSize(13).Weight(gfx.WeightSemibold).Color(p.fg).TextCenter()
		if text != "" {
			ui.Wrap(text).FontSize(12).Color(p.muted).MaxWidth(380).LineHeight(18).TextCenter()
		}
		if action != nil {
			ui.Row().PadTop(6).Children(action)
		}
	})
}

// errorBanner says a read failed, by the code of the failure, with a button that reads again.
func (w *window) errorBanner(code string, retry func()) {
	p := &w.pal
	ui.Row().FillWidth().PadSides(8, 8, 8, 12).Gap(8).Radius(10).Background(p.redSoft).Items(ui.Center).Children(func() {
		ui.Icon(icons.CircleAlert).Size(14, 14).Color(p.red).Shrink(0)
		ui.Wrap(w.failureText(code)).FontSize(12).Color(p.fg).Grow(1).Shrink(1).MinWidth(0)
		if retry != nil {
			ui.Part("retry")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.retry"), gfx.Icon{}, buttonGhost, false) {
				ui.After(retry)
			}
		}
	})
}

// failureText says in words why a call failed, from its code.
func (w *window) failureText(code string) string { return failureTextIn(w.lang, code) }

// failureTextIn is failureText in lang, for the notes the model shows.
func failureTextIn(lang i18n.Language, code string) string {
	switch code {
	case "timeout":
		return i18n.Shared(lang, "desktop.aiWindow.error.timeout")
	case "changed":
		return i18n.Shared(lang, "desktop.aiWindow.error.exportChanged")
	case "agentLibrary.revisionChanged":
		return i18n.Shared(lang, "desktop.aiWindow.error.revisionChanged")
	case "agentLibrary.notGranted":
		return i18n.Shared(lang, "desktop.aiWindow.error.notGranted")
	case "agentLibrary.notEditable":
		return i18n.Shared(lang, "desktop.aiWindow.error.notEditable")
	case "agentLibrary.unsupportedEvent":
		return i18n.Shared(lang, "desktop.aiWindow.error.unsupportedEvent")
	case "agentLibrary.hooksNotDeclared":
		return i18n.Shared(lang, "desktop.aiWindow.error.hooksNotDeclared")
	case "agentLibrary.unsupportedMatcher":
		return i18n.Shared(lang, "desktop.aiWindow.error.unsupportedMatcher")
	case "agentLibrary.invalidLibrary":
		return i18n.Shared(lang, "desktop.aiWindow.error.invalidLibrary")
	case "agentLibrary.instructionsOff":
		return i18n.Shared(lang, "desktop.aiWindow.error.instructionsOff")
	case "agentLibrary.noInstructions":
		return i18n.Shared(lang, "desktop.aiWindow.error.noInstructions")
	case "agentLibrary.notSkill":
		return i18n.Shared(lang, "desktop.aiWindow.error.notSkill")
	case "agentLibrary.notInAgent":
		return i18n.Shared(lang, "desktop.aiWindow.error.notInAgent")
	case "agentLibrary.itemExists":
		return i18n.Shared(lang, "desktop.aiWindow.error.itemExists")
	case "agentLibrary.fileTaken":
		return i18n.Shared(lang, "desktop.aiWindow.error.fileTaken")
	case "agentLibrary.agentSkillExists":
		return i18n.Shared(lang, "desktop.aiWindow.error.agentSkillExists")
	case "agentLibrary.noTarget":
		return i18n.Shared(lang, "desktop.aiWindow.error.noTarget")
	case "agentLibrary.linkFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.linkFailed")
	case "agentLibrary.notLibraryLink":
		return i18n.Shared(lang, "desktop.aiWindow.error.notLibraryLink")
	case "agentLibrary.unknownItem":
		return i18n.Shared(lang, "desktop.aiWindow.error.unknownItem")
	case "agentLibrary.otherInstructions":
		return i18n.Shared(lang, "desktop.aiWindow.error.otherInstructions")
	case "agentLibrary.setExists":
		return i18n.Shared(lang, "desktop.aiWindow.error.setExists")
	case "agentLibrary.invalidChange":
		return i18n.Shared(lang, "desktop.aiWindow.error.invalidChange")
	case "agentLibrary.skillExists":
		return i18n.Shared(lang, "desktop.aiWindow.error.skillExists")
	case "agentLibrary.notOwnSkill":
		return i18n.Shared(lang, "desktop.aiWindow.error.notOwnSkill")
	case "agentLibrary.invalidSkillName":
		return i18n.Shared(lang, "desktop.aiWindow.error.invalidSkillName")
	case "agentLibrary.skillTooLarge":
		return i18n.Shared(lang, "desktop.aiWindow.error.skillTooLarge")
	case "agentLibrary.skillNameTaken":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.skillNameTaken")
	case "agentLibrary.invalidSkillDescription":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.invalidSkillDescription")
	case "agentLibrary.invalidSkillFile":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.invalidSkillFile")
	case "agentLibrary.skillNameMismatch":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.skillNameMismatch")
	case "agentLibrary.skillEdited":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.skillEdited")
	case "agentLibrary.noSource":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.noSource")
	case "agentLibrary.sourceMissing":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.sourceMissing")
	case "agentLibrary.specialFile":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.specialFile")
	case "agentLibrary.backupFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.backupFailed")
	case "agentLibrary.invalidImport":
		return i18n.Shared(lang, "desktop.aiWindow.error.skills.invalidImport")
	case "agentLibrary.brokenLink":
		return i18n.Shared(lang, "desktop.aiWindow.error.brokenLink")
	case "agentLibrary.fileChanged":
		return i18n.Shared(lang, "desktop.aiWindow.error.fileChanged")
	case "agentLibrary.noSkills":
		return i18n.Shared(lang, "desktop.aiWindow.error.noSkills")
	case "agentLibrary.editNotApplied":
		return i18n.Shared(lang, "desktop.aiWindow.error.editNotApplied")
	case "agentLibrary.invalidSkillDirectory":
		return i18n.Shared(lang, "desktop.aiWindow.error.invalidSkillDirectory")
	case "agentLibrary.unreadable":
		return i18n.Shared(lang, "desktop.aiWindow.error.unreadable")
	case "agentProviders.notDeclared":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.notDeclared")
	case "agentProviders.invalidChange":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.invalidChange")
	case "agentProviders.unsupportedOperation":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unsupportedOperation")
	case "agentProviders.invalidEndpoint":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.invalidEndpoint")
	case "agentProviders.unknownProvider":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unknownProvider")
	case "agentProviders.builtInProvider":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.builtInProvider")
	case "agentProviders.overridden":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.overridden")
	case "agentProviders.providerExists":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.providerExists")
	case "agentProviders.noEnabledState":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.noEnabledState")
	case "agentProviders.unknownProfile":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unknownProfile")
	case "agentProviders.unknownModel":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unknownModel")
	case "agentProviders.unknownEffort":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unknownEffort")
	case "agentProviders.unknownSpeed":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unknownSpeed")
	case "agentProviders.unsupportedCombination":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unsupportedCombination")
	case "agentProviders.readFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.readFailed")
	case "agentProviders.invalidSnapshot":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.invalidSnapshot")
	case "agentProviders.editFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.editFailed")
	case "agentProviders.invalidEdit":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.invalidEdit")
	case "agentProviders.backupFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.backupFailed")
	case "agentProviders.noBackup":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.noBackup")
	case "agentProviders.changedSinceApply":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.changedSinceApply")
	case "agentProviders.restoreFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.restoreFailed")
	case "agentProviders.invalidKey":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.invalidKey")
	case "agentProviders.activeProvider":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.activeProvider")
	case "agentProviders.endpointExists":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.endpointExists")
	case "agentProviders.invalidHeaders":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.invalidHeaders")
	case "agentProviders.unknownHeader":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unknownHeader")
	case "agentProviders.unsupportedProbe":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.unsupportedProbe")
	case "agentProviders.invalidProbe":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.invalidProbe")
	case "agentProviders.noEndpoint":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.noEndpoint")
	case "agentProviders.probeFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.probeFailed")
	case "agentProviders.invalidProbeAnswer":
		return i18n.Shared(lang, "desktop.aiWindow.error.providers.invalidProbeAnswer")
	case "agentProviders.noTarget":
		return i18n.Shared(lang, "desktop.aiWindow.error.noTarget")
	case "agentProviders.incompatibleProtocol":
		return i18n.Shared(lang, "desktop.aiWindow.globalProviders.error.incompatibleProtocol")
	case "agentProviders.unknownSetting":
		return i18n.Shared(lang, "desktop.aiWindow.globalProviders.error.unknownSetting")
	case "agentProviders.editNotApplied":
		return i18n.Shared(lang, "desktop.aiWindow.error.editNotApplied")
	case "agentLibrary.invalidFilter":
		return i18n.Shared(lang, "desktop.aiWindow.error.invalidFilter")
	case "agentLibrary.backendUnavailable":
		return i18n.Shared(lang, "desktop.aiWindow.error.backendUnavailable")
	case "agentLibrary.unknownAgent":
		return i18n.Shared(lang, "desktop.aiWindow.error.unknownAgent")
	case "agentLibrary.userActionRequired":
		return i18n.Shared(lang, "desktop.aiWindow.error.userActionRequired")
	case "agentLibrary.fileTooLarge":
		return i18n.Shared(lang, "desktop.aiWindow.error.fileTooLarge")
	case "agentLibrary.writeFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.writeFailed")
	case "agentLibrary.transportUnsupported":
		return i18n.Shared(lang, "desktop.aiWindow.error.transportUnsupported")
	case "agentLibrary.fieldUnsupported":
		return i18n.Shared(lang, "desktop.aiWindow.error.fieldUnsupported")
	case "agentLibrary.valueMissing":
		return i18n.Shared(lang, "desktop.aiWindow.error.valueMissing")
	case "agentLibrary.checkBusy":
		return i18n.Shared(lang, "desktop.aiWindow.error.servers.checkBusy")
	case "agentLibrary.invalidServerEnvironment":
		return i18n.Shared(lang, "desktop.aiWindow.error.servers.invalidServerEnvironment")
	case "agentLibrary.processesUnsupported":
		return i18n.Shared(lang, "desktop.aiWindow.error.servers.processesUnsupported")
	case "agentLibrary.processTableUnreadable":
		return i18n.Shared(lang, "desktop.aiWindow.error.servers.processTableUnreadable")
	case "agentLibrary.processGone":
		return i18n.Shared(lang, "desktop.aiWindow.error.servers.processGone")
	case "agentLibrary.notServerProcess":
		return i18n.Shared(lang, "desktop.aiWindow.error.servers.notServerProcess")
	case "agentLibrary.processEndRefused":
		return i18n.Shared(lang, "desktop.aiWindow.error.servers.processEndRefused")
	case "agentLibrary.processEndTimedOut":
		return i18n.Shared(lang, "desktop.aiWindow.error.servers.processEndTimedOut")
	case "agentLibrary.serverOff":
		return i18n.Shared(lang, "desktop.aiWindow.error.serverOff")
	case "agentLibrary.serverExists":
		return i18n.Shared(lang, "desktop.aiWindow.error.serverExists")
	case "agentLibrary.libraryFull":
		return i18n.Shared(lang, "desktop.aiWindow.error.libraryFull")
	case "agentLibrary.libraryTooLarge":
		return i18n.Shared(lang, "desktop.aiWindow.error.libraryTooLarge")
	case agents.CodeInvalidVersionQuery:
		return i18n.Shared(lang, "desktop.aiWindow.error.cli.invalidVersionQuery")
	case agents.CodeUserActionRequired:
		return i18n.Shared(lang, "desktop.aiWindow.error.cli.userActionRequired")
	case agents.CodeUnknownAgent:
		return i18n.Shared(lang, "desktop.aiWindow.error.cli.unknownAgent")
	case agents.CodeRunNotGranted:
		return i18n.Shared(lang, "desktop.aiWindow.error.cli.runNotGranted")
	case agents.CodeBackendUnavailable:
		return i18n.Shared(lang, "desktop.aiWindow.error.cli.backendUnavailable")
	case agents.CodeLatestVersionFailed:
		return i18n.Shared(lang, "desktop.aiWindow.error.cli.latestVersionFailed")
	case agents.CodeInvalidLatest:
		return i18n.Shared(lang, "desktop.aiWindow.error.cli.invalidLatestVersion")
	case "agentPlans.unknownPlan":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.unknownPlan")
	case "agentPlans.revisionChanged":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.revisionChanged")
	case "agentPlans.invalidPlansFile":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.invalidPlansFile")
	case "agentPlans.invalidName":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.invalidName")
	case "agentPlans.secretLikeName":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.secretLikeName")
	case "agentPlans.nameExists":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.nameExists")
	case "agentPlans.tooManyPlans":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.tooManyPlans")
	case "agentPlans.planTooLarge":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.planTooLarge")
	case "agentPlans.nothingToCapture":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.nothingToCapture")
	case "agentPlans.stateChanged":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.stateChanged")
	case "agentPlans.ownItem":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.ownItem")
	case "agentPlans.secretLike":
		return i18n.Shared(lang, "desktop.aiWindow.error.plans.secretLike")
	case "agentLibrary.readFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.readFailed")
	case "agentLibrary.applyFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.applyFailed")
	case "agentUsage.notDeclared":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.notDeclared")
	case "agentUsage.notConfigured":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.notConfigured")
	case "agentUsage.unknownAgent":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.unknownAgent")
	case "agentUsage.notGranted":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.notGranted")
	case "agentUsage.userActionRequired":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.userActionRequired")
	case "agentUsage.backendUnavailable":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.backendUnavailable")
	case "agentUsage.pluginFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.pluginFailed")
	case "agentUsage.invalidAnswer":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.invalidAnswer")
	case "agentUsage.invalidAlert":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.invalidAlert")
	case "agentUsage.invalidRange":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.invalidRange")
	case "agentUsage.saveFailed":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.saveFailed")
	case "agentUsage.invalidPrice":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.invalidPrice")
	case "agentUsage.invalidCurrency":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.invalidCurrency")
	case "agentUsage.noExchangeRate":
		return i18n.Shared(lang, "desktop.aiWindow.error.usage.noExchangeRate")
	}
	return i18n.SharedFormat(lang, "desktop.aiWindow.error.failed", map[string]string{"code": code})
}

// sectionHead is the line over a list: its title, a note after it and, at its end, what trailing
// declares.
func (w *window) sectionHead(title, note string, trailing func()) {
	p := &w.pal
	ui.Row().FillWidth().Height(30).Shrink(0).PadTop(6).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(title).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
		if note != "" {
			ui.Text(note).FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
		}
		ui.Spacer()
		if trailing != nil {
			trailing()
		}
	})
}

// intro is the sentence under a page's tabs that says what the page is for.
func (w *window) intro(text string) {
	ui.Wrap(text).FontSize(12).Color(w.pal.muted).LineHeight(18).FillWidth().PadSides(2, 2, 4, 2)
}

// skeleton stands in for rows that are still loading: count bars of the given height.
func (w *window) skeleton(count int, height float32) {
	ui.Column().FillWidth().Gap(6).Children(func() {
		for i := range count {
			ui.KeyInt(i)
			ui.Row().FillWidth().Height(height).Radius(8).Background(w.pal.pill).Opacity(0.7)
		}
	})
}

// agentName is the name of the agent of key, as Model.agentName finds it.
func (w *window) agentName(key string) string { return w.model.agentName(key) }

// agentIcon draws the icon of the agent of key at size, or the generic agent icon.
func (w *window) agentIcon(key string, size float32) {
	icon := icons.Bot
	if agent, ok := w.model.agent(key); ok {
		switch {
		case w.pal.dark && hasIcon(agent.DarkIcon):
			icon = agent.DarkIcon
		case hasIcon(agent.Icon):
			icon = agent.Icon
		}
	}
	ui.Icon(icon).Size(size, size).Color(w.pal.muted).Shrink(0)
}

// count is a whole number grouped in thousands.
func count(n uint64) string {
	s := strconv.FormatUint(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	lead := len(s) % 3
	if lead > 0 {
		b.WriteString(s[:lead])
	}
	for i := lead; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// plural is one when n is one, else many: the caller looks both texts up by their literal keys.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// requestsText is how many requests n is.
func (w *window) requestsText(n uint64) string {
	if n == 1 {
		return i18n.Shared(w.lang, "desktop.aiWindow.agents.requestsOne")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.requests", map[string]string{"count": count(n)})
}

// compact is a count shortened to three figures with k, M or B after it: 12.3k, 4.56M.
func compact(n uint64) string {
	f := float64(n)
	switch {
	case n < 1000:
		return strconv.FormatUint(n, 10)
	case f < 1e6:
		return figures(f/1e3) + "k"
	case f < 1e9:
		return figures(f/1e6) + "M"
	}
	return figures(f/1e9) + "B"
}

// figures is v with three significant figures and no trailing zeros.
func figures(v float64) string {
	decimals := 2
	switch {
	case v >= 100:
		decimals = 0
	case v >= 10:
		decimals = 1
	}
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// percent is a share between 0 and 1 as a percentage, with a decimal under ten percent.
func percent(share float64) string {
	v := share * 100
	if v > 0 && v < 10 {
		return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) + "%"
	}
	return strconv.FormatFloat(math.Round(v), 'f', 0, 64) + "%"
}

// tokenSums are the token counts the window adds up.
type tokenSums struct {
	input, output, cacheRead, cacheWrite, reasoning uint64
}

// total is the tokens sent and received, the cache included; reasoning is left out, since an
// agent may count it in the output too.
func (t tokenSums) total() uint64 { return t.input + t.output + t.cacheRead + t.cacheWrite }

// prompt is the tokens sent, the cache included.
func (t tokenSums) prompt() uint64 { return t.input + t.cacheRead + t.cacheWrite }

// relativeTime says how long ago at was, in the words the agent history uses: just now, minutes,
// hours, days, then the date.
func (w *window) relativeTime(atMs int64) string {
	if atMs <= 0 {
		return ""
	}
	at := time.UnixMilli(atMs)
	ago := w.model.now().Sub(at)
	switch {
	case ago < time.Minute:
		return i18n.Shared(w.lang, "desktop.agents.history.justNow")
	case ago < time.Hour:
		n := int(ago / time.Minute)
		if n == 1 {
			return i18n.SharedFormat(w.lang, "desktop.agents.history.minutesAgoOne", map[string]string{"count": "1"})
		}
		return i18n.SharedFormat(w.lang, "desktop.agents.history.minutesAgo", map[string]string{"count": strconv.Itoa(n)})
	case ago < 24*time.Hour:
		n := int(ago / time.Hour)
		if n == 1 {
			return i18n.SharedFormat(w.lang, "desktop.agents.history.hoursAgoOne", map[string]string{"count": "1"})
		}
		return i18n.SharedFormat(w.lang, "desktop.agents.history.hoursAgo", map[string]string{"count": strconv.Itoa(n)})
	case ago < 30*24*time.Hour:
		n := int(ago / (24 * time.Hour))
		if n == 1 {
			return i18n.SharedFormat(w.lang, "desktop.agents.history.daysAgoOne", map[string]string{"count": "1"})
		}
		return i18n.SharedFormat(w.lang, "desktop.agents.history.daysAgo", map[string]string{"count": strconv.Itoa(n)})
	}
	return at.Format("2006-01-02")
}

// clock is the time of at for a row: the time alone today, the day and time this year, and the
// date and time before.
func (w *window) clock(atMs int64) string {
	at := time.UnixMilli(atMs)
	now := w.model.now()
	switch {
	case sameDay(at, now):
		return at.Format("15:04:05")
	case at.Year() == now.Year():
		return at.Format("01-02 15:04")
	}
	return at.Format("2006-01-02 15:04")
}

// sameDay says a and b fall on the same local calendar day.
func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// duration is a length of time in milliseconds, seconds or minutes and seconds.
func (w *window) duration(ms uint64) string {
	switch {
	case ms < 1000:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.unit.milliseconds", map[string]string{"value": strconv.FormatUint(ms, 10)})
	case ms < 60_000:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.unit.seconds", map[string]string{"value": strconv.FormatFloat(float64(ms)/1000, 'f', 1, 64)})
	}
	minutes, seconds := ms/60_000, (ms%60_000)/1000
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.unit.minutes", map[string]string{
		"minutes": strconv.FormatUint(minutes, 10), "seconds": strconv.FormatUint(seconds, 10),
	})
}

// speed is an output speed in tokens a second; atLeast marks a lower bound.
func (w *window) speed(tokensPerSecond float64, atLeast bool) string {
	value := strconv.FormatFloat(math.Round(tokensPerSecond), 'f', 0, 64)
	if atLeast {
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.unit.tokensPerSecondAtLeast", map[string]string{"value": value})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.unit.tokensPerSecond", map[string]string{"value": value})
}

// homePath shows path with the user's home directory as ~, so the window never shows the
// user's name in a path. On Windows, plugins and session records may report either native
// backslashes or forward slashes, so both forms are shortened when home uses backslashes.
func (w *window) homePath(path string) string { return homePathOf(w.ctrl.opts.Home, path) }

// homePathOf shows path with the directory home as ~, as homePath does.
func homePathOf(home, path string) string {
	if home == "" || path == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if strings.Contains(home, `\`) {
		if rest, ok := strings.CutPrefix(path, home+`\`); ok {
			return `~\` + rest
		}
		slashHome := strings.ReplaceAll(home, `\`, "/")
		if path == slashHome {
			return "~"
		}
		if rest, ok := strings.CutPrefix(path, slashHome+"/"); ok {
			return "~/" + rest
		}
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}

// folderName is the last part of a directory, ~ for the home directory.
func (w *window) folderName(path string) string {
	shown := w.homePath(path)
	if shown == "~" || shown == "" {
		return shown
	}
	return filepath.Base(shown)
}

// hasIcon says icon draws something: vector commands or layers, or the bitmap of a plugin's
// original-color PNG icon.
func hasIcon(icon gfx.Icon) bool {
	return len(icon.Commands) > 0 || len(icon.Layers) > 0 ||
		(icon.Bitmap != nil && icon.Bitmap.Width > 0 && icon.Bitmap.Height > 0)
}
