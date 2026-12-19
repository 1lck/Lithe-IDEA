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

func TestThemeWindowPreviewRequiresExplicitSave(t *testing.T) {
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
	pub := &appearance.Publication{Light: light, Catalog: catalog, Directory: "themes"}
	var commands []core.ThemeCommand
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		Themes:         func() *appearance.Publication { return pub },
		EditTheme: func(edit appearance.Edit) {
			commands = append(commands, edit.Command)
			if edit.Done != nil {
				edit.Done(true)
			}
		},
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	if len(commands) != 0 {
		t.Fatal("opening the settings wrote a theme")
	}
	title := i18n.Shared(i18n.English, "desktop.theme.highContrast")
	d.click(title)
	d.pump()
	if len(commands) != 1 || w.themeEditor.busy {
		t.Fatal("preview")
	}
	if commands[0].Operation != "preview" || commands[0].HighContrast == nil || !*commands[0].HighContrast {
		t.Fatalf("expected contrast preview: %v", commands)
	}
	d.click(i18n.Shared(i18n.English, "desktop.theme.discardPreview"))
	d.pump()
	if len(commands) != 2 {
		t.Fatal("preview cancellation")
	}
	if commands[1].Operation != "cancel" {
		t.Fatalf("cancel saved a preference: %v", commands)
	}
	d.click(title)
	d.pump()
	if len(commands) != 3 || w.themeEditor.busy {
		t.Fatal("second preview")
	}
	d.click(i18n.Shared(i18n.English, "desktop.theme.savePreview"))
	d.pump()
	if len(commands) != 4 {
		t.Fatal("save")
	}
	if commands[3].Operation != "set" {
		t.Fatalf("missing explicit save: %v", commands)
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
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	d.pump()
	d.click(i18n.SharedFormat(i18n.English, "desktop.theme.editRole", map[string]string{"id": "ui.primary"}))
	d.pump()
	picker := &w.themeEditor.surface.swatch.picker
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
	if len(saved) != 1 || saved[0].Before != first || saved[0].Command.Value != "#1155AA80" || saved[0].Command.Operation != "override" {
		t.Fatalf("original revision or alpha lost: %+v", saved)
	}
}

func TestThemeSlotMenuPreviewsTheOtherAppearanceAndConfirmsOnlyThatSelection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	input := core.ThemeInput{Mode: "light", Config: core.ThemeConfig{LightTheme: "mist"}}
	resolved, err := core.NewClient().ResolveTheme(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	pub := &appearance.Publication{Catalog: resolved, Saved: input.Config}
	pub.Light, err = appearance.Compile(resolved.Light)
	if err != nil {
		t.Fatal(err)
	}
	pub.Dark, err = appearance.Compile(resolved.Dark)
	if err != nil {
		t.Fatal(err)
	}
	var edits []appearance.Edit
	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English }, SystemLanguage: i18n.English,
		Themes: func() *appearance.Publication { return pub },
		EditTheme: func(edit appearance.Edit) {
			edits = append(edits, edit)
			if edit.Done != nil {
				edit.Done(true)
			}
		},
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Width = 1080; c.Height = 940 })
	d.click(i18n.Shared(i18n.English, "desktop.theme.dark"))
	d.pump()
	d.click(w.themeEditor.names["midnight"])
	d.pump()
	if len(edits) != 1 || edits[0].Command.Operation != "preview" || edits[0].Command.Slot != "dark" || edits[0].Command.ID != "midnight" || edits[0].Before != pub {
		t.Fatalf("inactive slot preview not dispatched: %+v", edits)
	}
	d.click(i18n.Shared(i18n.English, "desktop.theme.savePreview"))
	d.pump()
	if len(edits) != 2 || edits[1].Command.Operation != "set" || edits[1].Command.ID != "midnight" || edits[1].Command.Slot != "dark" || edits[1].Before != pub || edits[1].Command.HighContrast != nil {
		t.Fatalf("selection changed another field or lost its baseline: %+v", edits)
	}
}
