package settingswindow

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The native window owns one draft. Opening, leaving or dismissing a
// preview never writes a file. Edits carry the original source identities.
type themeEditor struct {
	current                   *appearance.Publication
	baseline                  *appearance.Publication
	preview                   *core.ThemeCommand
	pending                   *core.ThemeCommand
	busy                      bool
	outcome                   atomic.Uint32
	names                     map[string]string
	hover                     string
	applied                   string
	appliedRevision           uint64
	cardTargets               map[gfx.ID]string
	currentMode, otherProblem string
	modeLoaded                bool
	language                  i18n.Language
	syntax                    roleEditor
}

// Only the workbench writes this completion signal. The settings window
// consumes it on its next frame, keeping mutable draft state thread-local.
const (
	themePreviewed uint32 = iota + 1
	themeCommitted
	themeRejected
)

type roleEditor struct {
	key      string
	swatch   rainbowSwatch
	baseline *appearance.Publication
}

func (w *window) takeThemePublication(p *appearance.Publication) {
	e := &w.themeEditor
	switch e.outcome.Swap(0) {
	case themePreviewed:
		e.busy = false
	case themeCommitted:
		e.busy = false
		e.preview = nil
		e.baseline = nil
	case themeRejected:
		e.busy = false
		e.applied = ""
		e.syntax.baseline = nil
	}
	// A click while another edit was still in flight is applied as soon as the
	// previous command settles, so a fast hover-then-click never drops the choice.
	if !e.busy && e.pending != nil {
		pending := *e.pending
		e.pending = nil
		w.applyThemeCommand(pending)
	}
	if p == nil || e.current == p && e.language == w.marketLanguage() {
		return
	}
	if e.applied != "" && e.appliedRevision != p.Revision {
		e.applied = ""
	}
	e.current = p
	e.language = w.marketLanguage()
	if p.Failure == nil && (!e.modeLoaded || e.currentMode != p.Catalog.Mode) {
		e.currentMode = p.Catalog.Mode
		e.modeLoaded = true
		w.sess.values.Theme = p.Catalog.Mode
	}
	// Inactive invalid documents cannot be selected. Explain the first
	// skipped candidate as well, so authors can find it without a CLI.
	e.otherProblem = ""
	for id := range p.Catalog.Errors {
		if id != p.Catalog.Light.Requested && id != p.Catalog.Dark.Requested && (e.otherProblem == "" || id < e.otherProblem) {
			e.otherProblem = id
		}
	}
	e.names = make(map[string]string, len(p.Catalog.Choices))
	for _, item := range p.Catalog.Choices {
		name := themeTitle(w.marketLanguage(), item.ID, item.Name)
		label := name
		if item.ID != name && !isBuiltInTheme(item.ID) {
			label = i18n.SharedFormat(w.marketLanguage(), "desktop.theme.named", map[string]string{"name": name, "id": item.ID})
		}
		e.names[item.ID] = label
	}
}

func (w *window) sendThemeEdit(command core.ThemeCommand, base *appearance.Publication) {
	e := &w.themeEditor
	if e.busy || w.ctrl.opts.EditTheme == nil {
		return
	}
	e.busy = true
	w.ctrl.opts.EditTheme(appearance.Edit{Command: command, Before: base, Done: func(ok bool) {
		outcome := themeRejected
		if ok {
			outcome = themeCommitted
			if command.Operation == "preview" {
				outcome = themePreviewed
			}
		}
		e.outcome.Store(outcome)
		w.inv.Invalidate()
	}})
}

func (w *window) previewTheme(cmd core.ThemeCommand) {
	e := &w.themeEditor
	if e.busy || w.ctrl.opts.EditTheme == nil {
		return
	}
	cmd.Operation = "preview"
	if e.preview != nil && e.preview.Slot == cmd.Slot && e.preview.ID == cmd.ID && e.preview.HighContrast == nil && cmd.HighContrast == nil {
		return
	}
	if e.preview == nil {
		// The baseline is the publication before the first preview: the one whose saved
		// configuration the workbench checks every edit against.
		e.baseline = e.current
	}
	e.preview = &cmd
	w.sendThemeEdit(cmd, e.baseline)
}

func (w *window) applyThemeCommand(cmd core.ThemeCommand) {
	e := &w.themeEditor
	if w.ctrl.opts.EditTheme == nil {
		return
	}
	if e.busy {
		e.pending = &cmd
		return
	}
	cmd.Operation = "set"
	base := e.current
	if e.preview != nil && e.baseline != nil {
		base = e.baseline
	}
	if cmd.Slot != "" && cmd.ID != "" {
		e.applied = cmd.Slot + ":" + cmd.ID
		e.appliedRevision = e.current.Revision
	} else {
		e.applied = ""
	}
	w.sendThemeEdit(cmd, base)
}

// leaveThemeCards clears the hover tracking and drops any preview when the theme cards
// stop being shown, by switching tabs or opening another page.
func (w *window) leaveThemeCards() {
	e := &w.themeEditor
	if e.hover == "" && e.cardTargets == nil && e.preview == nil && e.pending == nil {
		return
	}
	e.hover = ""
	e.cardTargets = nil
	e.pending = nil
	if e.preview != nil {
		w.cancelThemePreview()
	}
}

func (w *window) cancelThemePreview() {
	e := &w.themeEditor
	if e.preview != nil && w.ctrl.opts.EditTheme != nil {
		w.ctrl.opts.EditTheme(appearance.Edit{Command: core.ThemeCommand{Operation: "cancel"}})
	}
	e.preview = nil
	e.baseline = nil
}

// savedThemeID is the theme the saved configuration selects for a slot. The publication of a
// preview keeps the disk configuration in Saved while its Catalog resolves the previewed
// theme, so the catalog's own request cannot tell a preview from a saved choice.
func savedThemeID(saved core.ThemeConfig, cat *core.ThemeCatalog, dark bool) string {
	id := saved.LightTheme
	if dark {
		id = saved.DarkTheme
	}
	if saved.HighContrast {
		id = saved.HighContrastLightTheme
		if dark {
			id = saved.HighContrastDarkTheme
		}
	}
	if id == "" && !saved.HighContrast && strings.HasPrefix(saved.PluginThemeID, "plugin:") {
		for _, choice := range cat.Choices {
			if choice.ID == saved.PluginThemeID && choice.Dark == dark {
				return saved.PluginThemeID
			}
		}
	}
	if id == "" || id == "default" {
		prefix := "default"
		if saved.HighContrast {
			prefix = "contrast"
		}
		if dark {
			return prefix + "-dark"
		}
		return prefix + "-light"
	}
	return id
}

// savedSlotTheme is the card of a slot that is marked selected and that a click on another
// card applies over: the saved theme when the slot offers it, else the theme the slot fell
// back to.
func savedSlotTheme(saved core.ThemeConfig, cat *core.ThemeCatalog, slot *core.ThemeSlot, dark bool) string {
	id := savedThemeID(saved, cat, dark)
	if !slot.Valid || !slices.Contains(slot.Selectable, id) {
		return slot.ID
	}
	return id
}

// reconcileThemePreview previews the theme card under the pointer, or cancels the
// preview when the pointer is over the saved theme or no card at all. The saved theme is
// read from the publication's Saved configuration, so the preview it resolves stays on
// screen while the pointer rests on its card.
func (w *window) reconcileThemePreview() {
	e := &w.themeEditor
	if e.current == nil || w.ctrl.opts.EditTheme == nil {
		return
	}
	target := e.hover
	if target == "" {
		if e.preview != nil {
			w.cancelThemePreview()
		}
		return
	}
	slotName, id, ok := strings.Cut(target, ":")
	if !ok || slotName != "light" && slotName != "dark" {
		if e.preview != nil {
			w.cancelThemePreview()
		}
		return
	}
	slot, dark := &e.current.Catalog.Light, false
	if slotName == "dark" {
		slot, dark = &e.current.Catalog.Dark, true
	}
	selected := savedSlotTheme(e.current.Saved, &e.current.Catalog, slot, dark)
	if selected == id {
		if e.preview != nil {
			w.cancelThemePreview()
		}
		return
	}
	// The card just applied keeps its preview on screen until the commit clears it;
	// cancelling it here would race the queued set for the same card.
	if target == e.applied {
		return
	}
	if e.busy {
		return
	}
	if e.preview != nil && e.preview.Slot == slotName && e.preview.ID == id {
		return
	}
	w.previewTheme(core.ThemeCommand{Slot: slotName, ID: id})
}

func (w *window) syntaxThemeCard() {
	e := &w.themeEditor
	if e.current == nil || w.ctrl.opts.EditTheme == nil {
		return
	}
	snapshot := e.current.Look(w.dark)
	if snapshot == nil {
		return
	}
	lang := w.marketLanguage()
	ui.Part("syntax-theme")
	w.card(i18n.Shared(lang, "desktop.theme.syntax"), i18n.Shared(lang, "desktop.theme.syntaxHelp"), func() {
		w.themeRole(&e.syntax, e.current.Catalog.SyntaxIDs, snapshot)
	})
}

func (w *window) themeRole(edit *roleEditor, keys []string, s *appearance.Snapshot) {
	if len(keys) == 0 {
		return
	}
	lang := w.marketLanguage()
	e := &w.themeEditor
	if edit.key == "" {
		edit.key = "ui.primary"
		if edit == &e.syntax {
			edit.key = "syntax.keyword"
		}
	}
	if _, ok := s.Slot.Colors[edit.key]; !ok {
		edit.key = keys[0]
	}
	slot := &e.current.Catalog.Light
	if s.Slot.Dark {
		slot = &e.current.Catalog.Dark
	}
	disabled := e.busy || e.preview != nil || !slot.Valid || e.current.Failure != nil
	ui.Part("theme-role")
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		label := i18n.Shared(lang, "desktop.theme.role")
		if ui.Select(&edit.key, keys, func(s string) string { return s }).Grow(1).Shrink(1).MinWidth(0).Label(label).Disabled(e.busy).Changed() {
			edit.baseline = nil
		}
		swatch := &edit.swatch
		// Keep the original revision for a picker that just closed on Apply,
		// including when an external save arrived while its panel was open.
		applied := swatch.picker.Applied()
		if !applied && edit.baseline != e.current && !edit.swatch.picker.Open() {
			swatch.color = s.DisplayColor(edit.key)
			edit.baseline = e.current
		}
		pickerLabel := i18n.SharedFormat(lang, "desktop.theme.editRole", map[string]string{"id": edit.key})
		labels := base.ColorPickerLabels{
			Color:        pickerLabel,
			Alpha:        i18n.Shared(lang, "desktop.theme.alpha"),
			Saturation:   i18n.Shared(lang, "desktop.editorPrefs.rainbowSaturation"),
			Hue:          i18n.Shared(lang, "desktop.editorPrefs.rainbowHue"),
			Hex:          i18n.Shared(lang, "desktop.editorPrefs.rainbowHex"),
			InvalidColor: i18n.Shared(lang, "desktop.theme.invalidHex"),
			Clear:        i18n.Shared(lang, "desktop.theme.transparent"),
			Cancel:       w.text.Settings.Cancel,
			Apply:        i18n.Shared(lang, "ui.save"),
		}
		ui.ColorPicker(&swatch.picker, &swatch.color, pickerLabel).Size(22, 22).RoundTrigger().ShowAlpha(true).PanelLabels(labels).Disabled(disabled)
		origin := s.Slot.Origins[edit.key]
		reset := ui.Button(i18n.Shared(lang, "desktop.theme.reset")).Outline().Disabled(disabled || origin != "global" && origin != "scoped" && origin != "editor").Clicked()
		if !disabled && (applied || reset) {
			cmd := core.ThemeCommand{Operation: "override", ID: s.Slot.ID, Key: edit.key, Value: themeHex(swatch.color)}
			if reset {
				cmd.Operation = "reset"
			}
			w.sendThemeEdit(cmd, edit.baseline)
		}
	})
	ui.Text(i18n.SharedFormat(lang, "desktop.theme.value", map[string]string{
		"value": s.Slot.Colors[edit.key], "source": themeOrigin(lang, s.Slot.Origins[edit.key]),
	})).FontSize(12).Ellipsis().Color(w.pal.muted)
}

func isBuiltInTheme(id string) bool { return !strings.Contains(id, ":") }

func themeTitle(lang i18n.Language, id, name string) string {
	switch id {
	case "mist":
		return i18n.Shared(lang, "desktop.theme.mist")
	case "midnight":
		return i18n.Shared(lang, "desktop.theme.midnight")
	case "default-light":
		return i18n.Shared(lang, "desktop.theme.builtinLight")
	case "default-dark":
		return i18n.Shared(lang, "desktop.theme.builtinDark")
	case "contrast-light":
		return i18n.Shared(lang, "desktop.theme.contrastLight")
	case "contrast-dark":
		return i18n.Shared(lang, "desktop.theme.contrastDark")
	case "alma-light":
		return i18n.Shared(lang, "desktop.theme.almaLight")
	case "motty-dark":
		return i18n.Shared(lang, "desktop.theme.mottyDark")
	default:
		return name
	}
}

func themeHex(c gfx.Color) string {
	value := rainbowHex(c)
	if c.Alpha < 1 {
		return fmt.Sprintf("%s%02X", value, uint8(c.Alpha*255+.5))
	}
	return value
}

func themeOrigin(lang i18n.Language, source string) string {
	switch source {
	case "derived":
		return i18n.Shared(lang, "desktop.theme.sourceDerived")
	case "inherited":
		return i18n.Shared(lang, "desktop.theme.sourceInherited")
	case "theme":
		return i18n.Shared(lang, "desktop.theme.sourceTheme")
	case "global":
		return i18n.Shared(lang, "desktop.theme.sourceGlobal")
	case "scoped":
		return i18n.Shared(lang, "desktop.theme.sourceScoped")
	case "native":
		return i18n.Shared(lang, "desktop.theme.sourceNative")
	case "editor":
		return i18n.Shared(lang, "desktop.theme.sourceEditor")
	default:
		return i18n.Shared(lang, "desktop.theme.sourceDefault")
	}
}
