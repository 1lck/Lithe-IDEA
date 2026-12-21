package settingswindow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// themeCardWidth is the fixed width of a preview card in the sideways-scrolling
	// row; the row scrolls instead of wrapping when the page is too narrow.
	themeCardWidth  = 176
	themeCardHeight = 124
	themeCardGap    = 12
	themePreviewH   = 78
)

// themePage is the Theme page: one sideways-scrolling row mixing the light and dark themes,
// ending with a card that creates a new theme file, and the details of the theme in use. A
// card previews its theme while the pointer rests on it and applies it to the slot its own
// light or dark type belongs to when clicked. The appearance mode, the high contrast switch
// and the workbench background are the Appearance card of the General page.
func (w *window) themePage() {
	lang := w.marketLanguage()
	e := &w.themeEditor
	// The pointer's card is looked up among the cards declared last paint. Reading
	// the hover makes the page declare again whenever the pointer moves, so a card
	// under the pointer previews its theme and leaving it restores the saved one.
	hovered := e.cardTargets[ui.Canvas().Hovered()]
	if hovered != e.hover {
		e.hover = hovered
	}
	e.cardTargets = make(map[gfx.ID]string)
	w.pageScroll(pageTheme, func() {
		w.reconcileThemePreview()
		if e.current != nil && w.ctrl.opts.EditTheme != nil {
			w.themeCards(lang)
			w.themeDetails(lang)
		}
	})
}

func (w *window) themeCards(lang i18n.Language) {
	e := &w.themeEditor
	cat := &e.current.Catalog
	choices := make(map[string]core.ThemeChoice, len(cat.Choices))
	for _, choice := range cat.Choices {
		choices[choice.ID] = choice
	}
	// One row mixes both slots; each card knows its own light or dark type, and the light
	// slot's choices come first so built-in pairs sit next to each other after the sort.
	var items []core.ThemeChoice
	seen := make(map[string]bool, len(cat.Choices))
	for _, slot := range []*core.ThemeSlot{&cat.Light, &cat.Dark} {
		for _, id := range slot.Selectable {
			if seen[id] {
				continue
			}
			seen[id] = true
			item, ok := choices[id]
			if !ok {
				item = core.ThemeChoice{ID: id, Name: id, Dark: slot.Dark}
			}
			items = append(items, item)
		}
	}
	slices.SortStableFunc(items, func(a, b core.ThemeChoice) int {
		return themeChoiceRank(a.ID) - themeChoiceRank(b.ID)
	})
	help := i18n.Shared(lang, "desktop.theme.cardsHelp")
	w.card(i18n.Shared(lang, "desktop.theme.cardsTitle"), help, func() {
		ui.Part("theme-row")
		count := len(items) + 1
		rowWidth := float32(count)*themeCardWidth + float32(count-1)*themeCardGap
		ui.Scroll().Sideways().Scrollbars().ScrollbarSize(6).FillWidth().Height(themeCardHeight + 8).Children(func() {
			ui.Row().Width(rowWidth).Height(themeCardHeight).Gap(themeCardGap).Shrink(0).Children(func() {
				for _, item := range items {
					slotName, slot := "light", &cat.Light
					if item.Dark {
						slotName, slot = "dark", &cat.Dark
					}
					selected := savedSlotTheme(e.current.Saved, cat, slot, item.Dark)
					w.themeCard(slotName, item, item.ID == selected, e.busy)
				}
				// The new file takes the appearance the window is showing now.
				slotName := "light"
				if w.dark {
					slotName = "dark"
				}
				w.themeNewCard(slotName)
			})
		})
	})
}

func themeChoiceRank(id string) int {
	switch id {
	case "default-light", "default-dark":
		return 0
	case "alma-light", "motty-dark":
		return 1
	case "mist", "midnight":
		return 2
	case "contrast-light", "contrast-dark":
		return 3
	default:
		return 10
	}
}

func (w *window) themeCard(slot string, item core.ThemeChoice, selected, disabled bool) {
	e := &w.themeEditor
	lang := w.marketLanguage()
	p := &w.pal
	label := e.names[item.ID]
	if label == "" {
		label = themeTitle(lang, item.ID, item.Name)
	}
	target := slot + ":" + item.ID
	colors := themeCardColors(item)
	stroke := float32(1)
	border := p.line
	if selected {
		stroke = 2
		border = p.accent
	}
	ui.Key("theme-card:" + slot + ":" + item.ID)
	card := ui.ButtonBase(label).Width(themeCardWidth).Height(themeCardHeight).Shrink(0).Pad(6).Radius(10).
		Items(ui.Start).Justify(ui.Start).Background(p.card).Stroke(stroke, border).
		Hover(ui.Look{}.Background(p.hover).Border(p.accent)).Children(func() {
		ui.Column().FillWidth().Gap(6).Items(ui.Start).Children(func() {
			ui.Row().FillWidth().Height(themePreviewH).Radius(7).Clip().
				DrawOver(func(d *ui.DrawContext) { drawThemeThumbnail(d, colors) })
			ui.Row().FillWidth().Gap(4).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(p.text).Ellipsis().Shrink(1)
				if selected {
					ui.Icon(icons.Check).Size(12, 12).Color(p.accent).Shrink(0)
				}
			})
		})
	})
	e.cardTargets[card.N().ID] = target
	if card.Clicked() && !selected && !disabled {
		w.applyThemeCommand(core.ThemeCommand{Slot: slot, ID: item.ID})
	}
}

// themeNewCard is the trailing + card of the theme row: clicking it creates a new theme file
// seeded from the slot's current colors and opens that file for editing.
func (w *window) themeNewCard(slot string) {
	lang := w.marketLanguage()
	p := &w.pal
	label := i18n.Shared(lang, "desktop.theme.newTheme")
	ui.Key("theme-new:" + slot)
	card := ui.ButtonBase(label).Width(themeCardWidth).Height(themeCardHeight).Shrink(0).Pad(6).Radius(10).
		Items(ui.Center).Justify(ui.Center).Background(p.card).Stroke(1, p.line).
		Hover(ui.Look{}.Background(p.hover).Border(p.accent)).Children(func() {
		ui.Column().Gap(6).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(icons.Plus).Size(22, 22).Color(p.subtle)
			ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(p.text).Ellipsis()
		})
	})
	if card.Clicked() && !w.themeEditor.busy {
		w.createTheme(slot)
	}
}

func (w *window) createTheme(slot string) {
	e := &w.themeEditor
	if e.busy || e.current == nil || w.ctrl.opts.EditTheme == nil {
		return
	}
	id, name := w.nextCustomTheme()
	w.sendThemeEdit(core.ThemeCommand{Operation: "create", Slot: slot, ID: id, Name: name}, e.current)
}

// nextCustomTheme picks the first unused theme-<n> file id and a matching display name.
func (w *window) nextCustomTheme() (string, string) {
	lang := w.marketLanguage()
	used := make(map[string]bool)
	if e := &w.themeEditor; e.current != nil {
		for _, choice := range e.current.Catalog.Choices {
			used[strings.TrimPrefix(choice.ID, "custom:")] = true
		}
		for id := range e.current.Catalog.Errors {
			used[strings.TrimPrefix(id, "custom:")] = true
		}
	}
	for n := 1; ; n++ {
		id := fmt.Sprintf("theme-%d", n)
		if !used[id] {
			return id, fmt.Sprintf("%s %d", i18n.Shared(lang, "desktop.theme.newTheme"), n)
		}
	}
}

func (w *window) themeDetails(lang i18n.Language) {
	e := &w.themeEditor
	cat := &e.current.Catalog
	help := i18n.SharedFormat(lang, "desktop.theme.help", map[string]string{"folder": e.current.Directory})
	w.card(i18n.Shared(lang, "desktop.theme.currentTheme"), help, func() {
		if e.current.Failure != nil {
			ui.Text(i18n.Shared(lang, "desktop.theme.readFailure")).FontSize(12).Color(w.pal.danger)
		}
		if snapshot := e.current.Look(w.dark); snapshot != nil {
			ui.Part("active-theme")
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(i18n.SharedFormat(lang, "desktop.theme.effective", map[string]string{"name": themeTitle(lang, snapshot.Slot.ID, snapshot.Slot.Name)})).FontSize(12).Color(w.pal.text).Ellipsis().Shrink(1)
			})
			w.themeRole(&e.surface, cat.ColorIDs, snapshot)
		}
		if id := e.otherProblem; id != "" {
			ui.Paragraph(themeDiagnostic(lang, id, cat.Errors[id]), 3).FillWidth().FontSize(12).Color(w.pal.warning)
		}
		for _, slot := range []*core.ThemeSlot{&cat.Light, &cat.Dark} {
			for _, d := range slot.Diagnostics {
				if d.Code == "default_contrast" {
					continue
				}
				ui.Paragraph(themeDiagnostic(lang, slot.Requested, d), 3).FillWidth().FontSize(12).Color(w.pal.warning)
				break
			}
		}
	})
}

// themeCardPalette is the colors a preview card draws with, taken from the theme's own
// resolved preview when Core provides it and from the built-in defaults otherwise.
type themeCardPalette struct {
	background, panel, editor, text, subtle gfx.Color
	primary, primaryForeground, line        gfx.Color
	selection, accent                       gfx.Color
	keyword, stringColor, comment           gfx.Color
	number, function, typeName, boolean     gfx.Color
}

func themeCardColors(item core.ThemeChoice) themeCardPalette {
	pick := func(key, light, dark string) gfx.Color {
		if value, ok := item.Preview[key]; ok {
			if color, ok := parseThemePreviewColor(value); ok {
				return color
			}
		}
		if item.Dark {
			light = dark
		}
		color, _ := parseThemePreviewColor(light)
		return color
	}
	return themeCardPalette{
		background:        pick("ui.background", "#FFFFFF", "#191A1C"),
		panel:             pick("ui.panel", "#F2F4F7", "#28292C"),
		editor:            pick("ui.editor", "#FFFFFF", "#191A1C"),
		text:              pick("ui.text", "#1E1F22", "#DFE1E5"),
		subtle:            pick("ui.subtle", "#8C919C", "#868A91"),
		primary:           pick("ui.primary", "#3574F0", "#3574F0"),
		primaryForeground: pick("ui.primaryForeground", "#FFFFFF", "#FFFFFF"),
		line:              pick("ui.line", "#E3E5E8", "#2E3036"),
		selection:         pick("ui.selection", "#D5E1FF", "#2E436E"),
		accent:            pick("ui.accent", "#3574F0", "#548AF7"),
		keyword:           pick("syntax.keyword", "#7D3159", "#F09ABA"),
		stringColor:       pick("syntax.string", "#17604F", "#99DDB0"),
		comment:           pick("syntax.comment", "#7A808C", "#868A91"),
		number:            pick("syntax.number", "#B07A2A", "#E5C07B"),
		function:          pick("syntax.functionDeclaration", "#2F6BB0", "#70AEFF"),
		typeName:          pick("syntax.type", "#A84747", "#E5C07B"),
		boolean:           pick("syntax.boolean", "#7D3159", "#F09ABA"),
	}
}

func parseThemePreviewColor(value string) (gfx.Color, bool) {
	value = strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(value) != 6 && len(value) != 8 {
		return gfx.Color{}, false
	}
	hex := func(s string) (uint64, bool) {
		var out uint64
		for i := 0; i < len(s); i++ {
			c := s[i]
			var digit uint64
			switch {
			case c >= '0' && c <= '9':
				digit = uint64(c - '0')
			case c >= 'a' && c <= 'f':
				digit = uint64(c-'a') + 10
			case c >= 'A' && c <= 'F':
				digit = uint64(c-'A') + 10
			default:
				return 0, false
			}
			out = out<<4 | digit
		}
		return out, true
	}
	rgb, ok := hex(value[:6])
	if !ok {
		return gfx.Color{}, false
	}
	alpha := float32(1)
	if len(value) == 8 {
		a, ok := hex(value[6:])
		if !ok {
			return gfx.Color{}, false
		}
		alpha = float32(a) / 255
	}
	return gfx.RGBA(uint8(rgb>>16), uint8(rgb>>8), uint8(rgb), alpha), true
}

func drawThemeThumbnail(d *ui.DrawContext, c themeCardPalette) {
	r := d.Rect
	if r.Width <= 0 || r.Height <= 0 {
		return
	}
	const radius = 7
	d.Canvas.Rounded(r, radius, c.background)
	barH := float32(13)
	d.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: barH}, c.panel)
	dot := float32(2.4)
	for i := 0; i < 3; i++ {
		color := c.subtle
		if i == 0 {
			color = c.primary
		}
		d.Canvas.Rounded(gfx.Rect{X: r.X + 6 + float32(i)*7, Y: r.Y + barH/2 - dot, Width: dot * 2, Height: dot * 2}, dot, color)
	}
	top := r.Y + barH
	bodyH := r.Height - barH
	sideW := max(r.Width*0.24, 24)
	d.Canvas.Fill(gfx.Rect{X: r.X, Y: top, Width: sideW, Height: bodyH}, c.panel)
	lineH := float32(2.6)
	for i := 0; i < 4; i++ {
		width := sideW - 14
		color := c.line
		if i == 1 {
			width = sideW * 0.46
			color = c.primary
		}
		if i == 0 {
			width = sideW * 0.62
		}
		d.Canvas.Rounded(gfx.Rect{X: r.X + 7, Y: top + 9 + float32(i)*8, Width: width, Height: lineH}, 1.3, color)
	}
	ex := r.X + sideW + 8
	ey := top + 8
	right := r.X + r.Width - 8
	avail := right - ex
	if avail <= 4 {
		d.Canvas.RoundedBorder(r, radius, 0.75, c.line, gfx.Color{})
		return
	}
	d.Canvas.Rounded(gfx.Rect{X: ex, Y: ey, Width: min(avail*0.38, 46), Height: lineH}, 1.3, c.primary)
	segments := [][]struct {
		width float32
		color gfx.Color
	}{
		{{0.16, c.keyword}, {0.24, c.function}, {0.12, c.primary}},
		{{0.08, c.text}, {0.18, c.stringColor}, {0.20, c.text}},
		{{0.34, c.comment}},
		{{0.10, c.typeName}, {0.14, c.keyword}, {0.10, c.number}, {0.16, c.text}},
		{{0.12, c.primary}, {0.26, c.text}},
		{{0.20, c.comment}},
	}
	ly := ey + 10
	for _, line := range segments {
		if ly+lineH > r.Y+r.Height-6 {
			break
		}
		lx := ex
		for _, seg := range line {
			width := avail * seg.width
			if lx+width > right {
				width = right - lx
			}
			if width <= 0 {
				break
			}
			d.Canvas.Rounded(gfx.Rect{X: lx, Y: ly, Width: width, Height: lineH}, 1.3, seg.color)
			lx += width + 4
		}
		ly += 8
	}
	d.Canvas.RoundedBorder(r, radius, 0.75, c.line, gfx.Color{})
}
