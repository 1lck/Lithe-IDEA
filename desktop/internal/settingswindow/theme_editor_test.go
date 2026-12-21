package settingswindow

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func themeTestPublication(t *testing.T, input core.ThemeInput) *appearance.Publication {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	catalog, err := core.NewClient().ResolveTheme(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	pub := &appearance.Publication{Catalog: catalog, Saved: input.Config, Directory: "themes"}
	pub.Light, err = appearance.Compile(catalog.Light)
	if err != nil {
		t.Fatal(err)
	}
	pub.Dark, err = appearance.Compile(catalog.Dark)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func (d *windowDriver) hoverLabel(label string) {
	d.t.Helper()
	hit := d.hit(label)
	if err := d.driver.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		d.t.Fatal(err)
	}
	d.pump()
}

func TestThemePageHoverPreviewsAndClickApplies(t *testing.T) {
	pub := themeTestPublication(t, core.ThemeInput{Mode: "light"})
	var edits []appearance.Edit
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		Themes:         func() *appearance.Publication { return pub },
		EditTheme: func(edit appearance.Edit) {
			edits = append(edits, edit)
			if edit.Done != nil {
				edit.Done(true)
			}
		},
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageGeneral
	w.generalTab = generalTabAppearance
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	if len(edits) != 0 {
		t.Fatal("opening the settings wrote a theme")
	}
	label := w.themeEditor.names["mist"]
	d.hoverLabel(label)
	if len(edits) != 1 || edits[0].Command.Operation != "preview" || edits[0].Command.Slot != "light" || edits[0].Command.ID != "mist" || edits[0].Before != pub {
		t.Fatalf("hover preview not dispatched: %+v", edits)
	}
	if err := d.driver.Move(2, 2); err != nil {
		t.Fatal(err)
	}
	d.pump()
	if len(edits) != 2 || edits[1].Command.Operation != "cancel" {
		t.Fatalf("leaving the card did not cancel the preview: %+v", edits)
	}
	d.hoverLabel(label)
	if len(edits) != 3 || edits[2].Command.Operation != "preview" {
		t.Fatalf("second hover preview: %+v", edits)
	}
	d.click(label)
	d.pump()
	if len(edits) != 4 || edits[3].Command.Operation != "set" || edits[3].Command.Slot != "light" || edits[3].Command.ID != "mist" || edits[3].Before != pub {
		t.Fatalf("click did not apply the theme: %+v", edits)
	}
	if w.themeEditor.preview != nil || w.themeEditor.busy {
		t.Fatal("applying the theme left a preview open")
	}
}

// TestThemePageKeepsHoverPreviewWhileThePointerRests drives the page with publications that
// behave as the workbench's do: a preview resolves its Catalog from the previewed
// configuration while Saved keeps the disk configuration. The preview stays while the pointer
// rests on its card, a click saves the previewed theme, and leaving the card restores the
// saved one.
func TestThemePageKeepsHoverPreviewWhileThePointerRests(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := core.NewClient()
	revision := uint64(1)
	resolve := func(config core.ThemeConfig) *appearance.Publication {
		t.Helper()
		catalog, err := client.ResolveTheme(ctx, core.ThemeInput{Mode: "light", Config: config})
		if err != nil {
			t.Fatal(err)
		}
		pub := &appearance.Publication{Catalog: catalog, Saved: config, Directory: "themes", Revision: revision}
		revision++
		if pub.Light, err = appearance.Compile(catalog.Light); err != nil {
			t.Fatal(err)
		}
		if pub.Dark, err = appearance.Compile(catalog.Dark); err != nil {
			t.Fatal(err)
		}
		return pub
	}
	var disk core.ThemeConfig
	pub := resolve(disk)
	withChoice := func(cmd core.ThemeCommand) core.ThemeConfig {
		config := disk
		if cmd.Slot == "light" {
			config.LightTheme = cmd.ID
		} else {
			config.DarkTheme = cmd.ID
		}
		return config
	}
	var edits []appearance.Edit
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		Themes:         func() *appearance.Publication { return pub },
		EditTheme: func(edit appearance.Edit) {
			edits = append(edits, edit)
			switch edit.Command.Operation {
			case "preview":
				pub = resolve(withChoice(edit.Command))
				pub.Saved = disk
			case "cancel":
				pub = resolve(disk)
			case "set":
				disk = withChoice(edit.Command)
				pub = resolve(disk)
			}
			if edit.Done != nil {
				edit.Done(true)
			}
		},
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageGeneral
	w.generalTab = generalTabAppearance
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	label := w.themeEditor.names["mist"]
	d.hoverLabel(label)
	// The preview publication must not read as a saved choice: the pointer resting on the
	// card keeps the preview instead of cancelling and starting it again.
	for range 3 {
		d.pump()
	}
	if len(edits) != 1 || edits[0].Command.Operation != "preview" || edits[0].Command.Slot != "light" || edits[0].Command.ID != "mist" {
		t.Fatalf("the resting pointer did not keep one preview: %+v", edits)
	}
	if w.themeEditor.preview == nil {
		t.Fatal("the preview was dropped while the pointer rested on its card")
	}
	// Clicking the previewed card saves it over the saved theme.
	d.click(label)
	d.pump()
	if len(edits) != 2 || edits[1].Command.Operation != "set" || edits[1].Command.Slot != "light" || edits[1].Command.ID != "mist" {
		t.Fatalf("clicking the previewed card did not apply it: %+v", edits)
	}
	if disk.LightTheme != "mist" {
		t.Fatalf("the saved configuration is %+v, want mist", disk)
	}
	for range 3 {
		d.pump()
	}
	if len(edits) != 2 {
		t.Fatalf("applying the previewed card left edits behind: %+v", edits)
	}
	// Hovering another card previews it in its own slot, and leaving restores the saved theme.
	d.hoverLabel(w.themeEditor.names["motty-dark"])
	if len(edits) != 3 || edits[2].Command.Operation != "preview" || edits[2].Command.Slot != "dark" || edits[2].Command.ID != "motty-dark" {
		t.Fatalf("hovering a dark card did not preview it: %+v", edits)
	}
	if err := d.driver.Move(2, 2); err != nil {
		t.Fatal(err)
	}
	d.pump()
	if len(edits) != 4 || edits[3].Command.Operation != "cancel" {
		t.Fatalf("leaving the card did not restore the saved theme: %+v", edits)
	}
	if w.themeEditor.current.Saved.LightTheme != "mist" || w.themeEditor.preview != nil {
		t.Fatalf("leaving the card left saved %+v preview %v", w.themeEditor.current.Saved, w.themeEditor.preview)
	}
}

// TestAppearanceCardHasNoModeOrContrastControls: the Appearance card no longer offers the
// light/dark/follow-system choice or the high-contrast switch, which could disagree with
// the theme card the user applied.
func TestAppearanceCardHasNoModeOrContrastControls(t *testing.T) {
	pub := themeTestPublication(t, core.ThemeInput{Mode: "light"})
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		Themes:         func() *appearance.Publication { return pub },
		EditTheme:      func(appearance.Edit) {},
	}), Values{Language: "en", Theme: "light"})
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	for _, label := range []string{w.text.Settings.AppearanceMode, "Dark", i18n.Shared(i18n.English, "desktop.theme.highContrast")} {
		if d.has(label) {
			t.Fatalf("the Appearance card still shows %q", label)
		}
	}
	if label := w.themeEditor.names["mist"]; !d.has(label) {
		t.Fatalf("the Appearance & Theme tab lost the theme card %q", label)
	}
}

func TestThemeSettingsPaletteDefaultsAndWindowOverride(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, input := range []string{"{}", `{"ui.primary":"#8800FF","settings.accent":"#123456"}`} {
		cat, err := core.NewClient().ResolveTheme(ctx, core.ThemeInput{Overrides: &input})
		if err != nil {
			t.Fatal(err)
		}
		for _, slot := range []core.ThemeSlot{cat.Light, cat.Dark} {
			s, err := appearance.Compile(slot)
			if err != nil {
				t.Fatal(err)
			}
			original := paletteFor(slot.Dark)
			got := themedPalette(original, s)
			before := buildPaletteFor(slot.Dark)
			controls := themedControls(before, s)
			if input == "{}" && controls != before {
				t.Fatalf("original control palette changed, dark=%v", slot.Dark)
			}
			if input != "{}" && controls.accent != gfx.RGB24(0x123456) {
				t.Fatal("settings button did not inherit accent")
			}
			if input == "{}" && !reflect.DeepEqual(original, got) {
				t.Fatal("default settings palette changed")
			}
			if input != "{}" && got.accent != gfx.RGB24(0x123456) {
				t.Fatal("explicit accent lost")
			}
		}
	}
}

func TestThemePickerHoldsSourceIdentityWhilePreviewingAlpha(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	catalog, err := core.NewClient().ResolveTheme(ctx, core.ThemeInput{Mode: "light"})
	if err != nil {
		t.Fatal(err)
	}
	light, err := appearance.Compile(catalog.Light)
	if err != nil {
		t.Fatal(err)
	}
	first := &appearance.Publication{Catalog: catalog, Light: light, Revision: 1}
	current := first
	var saved []appearance.Edit
	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English }, SystemLanguage: i18n.English,
		Themes:    func() *appearance.Publication { return current },
		EditTheme: func(edit appearance.Edit) { saved = append(saved, edit); edit.Done(false) },
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageEditor
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	d.pump()
	d.click(i18n.SharedFormat(i18n.English, "desktop.theme.editRole", map[string]string{"id": "syntax.keyword"}))
	d.pump()
	picker := &w.themeEditor.syntax.swatch.picker
	if !picker.Open() || !picker.ShowsAlpha() {
		t.Fatal("expected an alpha-aware picker")
	}
	picker.SetHexText("#1155aa80")
	current = &appearance.Publication{Catalog: catalog, Light: light, Revision: 2}
	d.pump()
	if len(saved) != 0 {
		t.Fatal("picker changed the source before Apply")
	}
	d.click(i18n.Shared(i18n.English, "ui.save"))
	d.pump()
	if len(saved) != 1 || saved[0].Before != first || saved[0].Command.Key != "syntax.keyword" || saved[0].Command.Value != "#1155AA80" || saved[0].Command.Operation != "override" {
		t.Fatalf("original revision or alpha lost: %+v", saved)
	}
}

func TestThemeSlotCardsPreviewTheOtherAppearanceAndApplyOnlyThatSelection(t *testing.T) {
	input := core.ThemeInput{Mode: "light", Config: core.ThemeConfig{LightTheme: "mist"}}
	pub := themeTestPublication(t, input)
	var edits []appearance.Edit
	var modes []string
	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English }, SystemLanguage: i18n.English,
		Themes: func() *appearance.Publication { return pub },
		SetTheme: func(value string) {
			modes = append(modes, value)
		},
		EditTheme: func(edit appearance.Edit) {
			edits = append(edits, edit)
			if edit.Done != nil {
				edit.Done(true)
			}
		},
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageGeneral
	w.generalTab = generalTabAppearance
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	label := w.themeEditor.names["motty-dark"]
	d.hoverLabel(label)
	if len(edits) != 1 || edits[0].Command.Operation != "preview" || edits[0].Command.Slot != "dark" || edits[0].Command.ID != "motty-dark" || edits[0].Before != pub {
		t.Fatalf("inactive slot preview not dispatched: %+v", edits)
	}
	d.click(label)
	d.pump()
	if len(edits) != 2 || edits[1].Command.Operation != "set" || edits[1].Command.ID != "motty-dark" || edits[1].Command.Slot != "dark" || edits[1].Before != pub || edits[1].Command.HighContrast != nil {
		t.Fatalf("selection changed another field or lost its baseline: %+v", edits)
	}
	if len(modes) != 1 || modes[0] != themeDark {
		t.Fatalf("choosing a dark theme did not switch the appearance: %v", modes)
	}
}

// TestThemeCardClickWhilePreviewIsInFlightAppliesAfterItSettles keeps a quick hover-then-click
// from being dropped while the hover preview's edit is still running.
func TestThemeCardClickWhilePreviewIsInFlightAppliesAfterItSettles(t *testing.T) {
	pub := themeTestPublication(t, core.ThemeInput{Mode: "light"})
	var edits []appearance.Edit
	var modes []string
	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English }, SystemLanguage: i18n.English,
		Themes:   func() *appearance.Publication { return pub },
		SetTheme: func(value string) { modes = append(modes, value) },
		EditTheme: func(edit appearance.Edit) {
			edits = append(edits, edit)
			if edit.Command.Operation == "set" && edit.Done != nil {
				edit.Done(true)
			}
		},
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageGeneral
	w.generalTab = generalTabAppearance
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	label := w.themeEditor.names["motty-dark"]
	d.hoverLabel(label)
	if len(edits) != 1 || edits[0].Command.Operation != "preview" || !w.themeEditor.busy {
		t.Fatalf("hover did not start a preview: %+v", edits)
	}
	d.click(label)
	if len(edits) != 1 || w.themeEditor.pending == nil {
		t.Fatalf("click while previewing was not queued: edits=%+v pending=%v", edits, w.themeEditor.pending)
	}
	if len(modes) != 1 || modes[0] != themeDark {
		t.Fatalf("queued click did not switch the appearance at once: %v", modes)
	}
	edits[0].Done(true)
	d.pump()
	if len(edits) != 2 || edits[1].Command.Operation != "set" || edits[1].Command.Slot != "dark" || edits[1].Command.ID != "motty-dark" {
		t.Fatalf("queued click did not apply after the preview settled: %+v", edits)
	}
	if w.themeEditor.pending != nil {
		t.Fatal("the applied click left a pending command")
	}
}

// TestThemeCardSelectionIsSingle checks that only the saved theme of the active appearance
// slot reads as selected, even when both slots name a saved theme.
func TestThemeCardSelectionIsSingle(t *testing.T) {
	pub := themeTestPublication(t, core.ThemeInput{Mode: "light", Config: core.ThemeConfig{LightTheme: "mist", DarkTheme: "motty-dark"}})
	selected := func(activeDark bool) []string {
		var ids []string
		for _, item := range pub.Catalog.Choices {
			if themeCardSelected(pub.Saved, &pub.Catalog, activeDark, item) {
				ids = append(ids, item.ID)
			}
		}
		return ids
	}
	if got := selected(false); len(got) != 1 || got[0] != "mist" {
		t.Fatalf("selected light cards = %v, want [mist]", got)
	}
	if got := selected(true); len(got) != 1 || got[0] != "motty-dark" {
		t.Fatalf("selected dark cards = %v, want [motty-dark]", got)
	}
}

func TestAlmaBuiltInThemesAreAvailable(t *testing.T) {
	pub := themeTestPublication(t, core.ThemeInput{Mode: "light"})
	choices := make(map[string]core.ThemeChoice, len(pub.Catalog.Choices))
	for _, choice := range pub.Catalog.Choices {
		choices[choice.ID] = choice
	}
	for _, tc := range []struct {
		id, name, background string
		dark                 bool
	}{
		{"alma-light", "Alma Dawn", "#FFFFFF", false},
		{"motty-dark", "Motty Dark", "#282C34", true},
		{"solarized-light", "Solarized Light", "#FDF6E3", false},
		{"solarized-dark", "Solarized Dark", "#002B36", true},
		{"catppuccin-mocha", "Catppuccin Mocha", "#1E1E2E", true},
		{"dracula", "Dracula", "#282A36", true},
	} {
		choice, ok := choices[tc.id]
		if !ok {
			t.Fatalf("catalog is missing built-in theme %s", tc.id)
		}
		if choice.Name != tc.name || choice.Dark != tc.dark || choice.Preview["ui.background"] != tc.background {
			t.Fatalf("%s = %+v", tc.id, choice)
		}
	}
}

func TestAlmaThemeNamesAreLocalized(t *testing.T) {
	for _, tc := range []struct {
		lang i18n.Language
		id   string
		want string
	}{
		{i18n.English, "alma-light", "Alma Dawn"},
		{i18n.English, "motty-dark", "Motty Dark"},
		{i18n.Chinese, "alma-light", "Alma 晨光"},
		{i18n.Chinese, "motty-dark", "Motty 夜岚"},
	} {
		if got := themeTitle(tc.lang, tc.id, "ignored"); got != tc.want {
			t.Errorf("themeTitle(%s, %s) = %q, want %q", tc.lang.Code(), tc.id, got, tc.want)
		}
	}
}

// TestThemeRowMixesLightAndDarkAndNewCardCreatesTheme checks that light and dark cards sit
// in one sideways-scrolling row, a dark card previews its own slot, and the trailing + card
// creates the next unused theme-<n> file for the appearance the window is showing.
func TestThemeRowMixesLightAndDarkAndNewCardCreatesTheme(t *testing.T) {
	pub := themeTestPublication(t, core.ThemeInput{
		Mode: "light",
		Files: map[string]string{
			"theme-1": `{"version":1,"id":"theme-1","type":"light","name":"My Theme","colors":{"ui.primary":"#123456"}}`,
		},
	})
	var edits []appearance.Edit
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		Themes:         func() *appearance.Publication { return pub },
		EditTheme: func(edit appearance.Edit) {
			edits = append(edits, edit)
			if edit.Done != nil {
				edit.Done(true)
			}
		},
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageGeneral
	w.generalTab = generalTabAppearance
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1100; c.Height = 940 })
	lightCard := d.hit(w.themeEditor.names["default-light"])
	darkCard := d.hit(w.themeEditor.names["default-dark"])
	if lightCard.Bounds.Y != darkCard.Bounds.Y {
		t.Fatalf("light and dark cards are not in one row: %+v %+v", lightCard.Bounds, darkCard.Bounds)
	}
	newLabel := i18n.Shared(i18n.English, "desktop.theme.newTheme")
	if d.has(newLabel) {
		t.Fatal("the new-theme card was visible before scrolling a narrow row")
	}
	at := func() gfx.ScrollEvent {
		return gfx.ScrollEvent{X: lightCard.Bounds.X + lightCard.Bounds.Width/2, Y: lightCard.Bounds.Y + lightCard.Bounds.Height/2, Precise: true}
	}
	scroll := func(dx float32) {
		t.Helper()
		ev := at()
		ev.DeltaX = dx
		if err := d.driver.Scroll(ev); err != nil {
			t.Fatal(err)
		}
		d.pump()
	}
	scroll(4000)
	if !d.has(newLabel) {
		t.Fatal("scrolling the row sideways did not reveal the new-theme card")
	}
	d.click(newLabel)
	d.pump()
	if len(edits) != 1 {
		t.Fatalf("clicking the new-theme card dispatched %d edits: %+v", len(edits), edits)
	}
	cmd := edits[0].Command
	if cmd.Operation != "create" || cmd.Slot != "light" || cmd.ID != "theme-2" || cmd.Name != "New theme 2" {
		t.Fatalf("new-theme command = %+v", cmd)
	}
	scroll(-4000)
	d.hoverLabel(w.themeEditor.names["motty-dark"])
	if len(edits) != 2 || edits[1].Command.Operation != "preview" || edits[1].Command.Slot != "dark" || edits[1].Command.ID != "motty-dark" {
		t.Fatalf("hovering a dark card did not preview the dark slot: %+v", edits)
	}
}

// TestThemeCardColorsUseChromeForLitheDark checks that Lithe Dark's card takes the chrome
// color for its sidebar and top bar instead of the editor background's ui.panel value.
func TestThemeCardColorsUseChromeForLitheDark(t *testing.T) {
	pub := themeTestPublication(t, core.ThemeInput{Mode: "dark", Config: core.ThemeConfig{DarkTheme: "default-dark"}})
	wantChrome, _ := parseThemePreviewColor("#28292C")
	wantBackground, _ := parseThemePreviewColor("#191A1C")
	wantString, _ := parseThemePreviewColor("#6AAB73")
	for _, item := range pub.Catalog.Choices {
		if item.ID != "default-dark" {
			continue
		}
		got := themeCardColors(item)
		if got.chrome != wantChrome || got.background != wantBackground || got.stringColor != wantString {
			t.Fatalf("Lithe Dark card colors = %+v", got)
		}
		return
	}
	t.Fatal("catalog is missing default-dark")
}

func TestThemeCardColorsFallbackMatchesBuiltInDefaults(t *testing.T) {
	for _, dark := range []bool{false, true} {
		got := themeCardColors(core.ThemeChoice{Dark: dark})
		chrome, background, keyword := "#E8EBEF", "#FFFFFF", "#B83280"
		if dark {
			chrome, background, keyword = "#28292C", "#191A1C", "#CF8E6D"
		}
		wantChrome, _ := parseThemePreviewColor(chrome)
		wantBackground, _ := parseThemePreviewColor(background)
		wantKeyword, _ := parseThemePreviewColor(keyword)
		if got.chrome != wantChrome || got.background != wantBackground || got.keyword != wantKeyword {
			t.Fatalf("fallback dark=%v = %+v", dark, got)
		}
	}
}

func TestThemeBrokenSelectionCanBeReplacedByRenderedFallback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		config   core.ThemeConfig
		fallback string
	}{
		{"normal", core.ThemeConfig{LightTheme: "custom:gone"}, "default-light"},
		{"contrast", core.ThemeConfig{HighContrast: true, HighContrastLightTheme: "custom:gone"}, "contrast-light"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pub := themeTestPublication(t, core.ThemeInput{Mode: "light", Config: tc.config})
			if pub.Catalog.Light.Valid || pub.Catalog.Light.ID != tc.fallback || pub.Catalog.Light.Requested != "custom:gone" {
				t.Fatal("missing theme did not fall back")
			}
			var edits []appearance.Edit
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
				Language:       func() i18n.Language { return i18n.English },
				SystemLanguage: i18n.English,
				Themes:         func() *appearance.Publication { return pub },
				EditTheme: func(edit appearance.Edit) {
					edits = append(edits, edit)
					if edit.Done != nil {
						edit.Done(true)
					}
				},
			}), Values{Language: "en", Theme: "light"})
			w.sess.page = pageGeneral
			w.generalTab = generalTabAppearance
			d := openWindow(t, w, func(c *app.Config) { c.Width = 1860; c.Height = 940 })
			label := w.themeEditor.names[tc.fallback]
			d.hoverLabel(label)
			d.click(label)
			d.pump()
			if len(edits) != 2 || edits[0].Command.Operation != "preview" || edits[1].Command.Operation != "set" || edits[1].Command.ID != tc.fallback || edits[1].Command.Slot != "light" || edits[1].Before != pub {
				t.Fatalf("expected explicit fallback preview and save, got %+v", edits)
			}
		})
	}
}
