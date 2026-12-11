package settingswindow

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/vivaui/viva/app"
)

func TestEditorPreferencesPublicationRefreshesOpenSettings(t *testing.T) {
	var saved core.EditorStoredPreferences
	ctrl := NewController(Options{SetEditorPreferences: func(stored core.EditorStoredPreferences, _ core.EditorPreferences) { saved = stored }})
	w := newWindow(ctrl, Values{Language: "en"})
	ctrl.current = w
	w.sess.page = pageEditor
	d := openWindow(t, w)
	d.pump()
	on := true
	stored := core.EditorStoredPreferences{
		RainbowBrackets: &on, RainbowVariables: &on,
		RainbowLightColors: []string{"#112233", "#445566"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resolved, err := core.NewClient().ResolveEditorPreferences(ctx, stored)
	if err != nil {
		t.Fatal(err)
	}
	ctrl.EditorPreferencesChanged(core.EditorStoredPreferences{}, core.EditorPreferences{})
	ctrl.EditorPreferencesChanged(stored, resolved)
	d.pump()
	if !reflect.DeepEqual(w.sess.values.EditorStoredPreferences, stored) || !reflect.DeepEqual(w.sess.values.EditorPreferences, resolved) {
		t.Fatal("open settings did not display the newest published preferences")
	}
	d.click(i18n.Shared(i18n.English, "desktop.editorPrefs.lineNumbers"))
	d.pump()
	if saved.RainbowVariables == nil || !*saved.RainbowVariables || !reflect.DeepEqual(saved.RainbowLightColors, stored.RainbowLightColors) {
		t.Fatalf("editing another setting reverted the published rainbow preferences: %+v", saved)
	}
}

func TestSettingsWindowValuesChangedUpdatesOpenWindow(t *testing.T) {
	ctrl := NewController(Options{
		MarketplaceSources: []string{"https://initial.example/plugins.json"},
		TerminalShells:     func() ([]localshell.Choice, string) { return nil, "" },
		StopTime:           func() (StopTime, bool) { return StopTime{Default: 5, Min: 1, Max: 30}, true },
	})
	lineNumbers := false
	initialStored := core.EditorStoredPreferences{LineNumbers: &lineNumbers}
	initialWindow := WindowState{Width: 920, Height: 640}
	w := newWindow(ctrl, Values{
		Language:                "en",
		Theme:                   "light",
		Window:                  initialWindow,
		EditorStoredPreferences: initialStored,
		TerminalScrollback:      5000,
	})
	ctrl.current = w
	w.sess.page = pageTerminal
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1000 })
	d.pump()

	// Unfocused terminal scrollback follows published changes, while active drafts are preserved.
	nextFonts := []fontprefs.Font{{Family: "Menlo", Size: 16, LineSpacing: 1.4, Ligatures: true, Scopes: []fontprefs.Scope{fontprefs.Editor}}}
	nextSources := []string{"https://updated.example/plugins.json"}
	ctrl.ValuesChanged(Values{
		Language:           "zh-Hans",
		Theme:              "dark",
		Fonts:              nextFonts,
		VimMode:            true,
		TerminalScrollback: 8000,
		MarketplaceSources: nextSources,
	})
	d.pump()

	if w.sess.values.Language != "zh-Hans" || w.sess.values.Theme != "dark" || !w.sess.values.VimMode {
		t.Fatalf("basic published values not applied: %+v", w.sess.values)
	}
	if !reflect.DeepEqual(w.sess.values.Fonts, nextFonts) {
		t.Fatalf("fonts = %+v, want %+v", w.sess.values.Fonts, nextFonts)
	}
	if w.scrollbackField.Text() != "8000" {
		t.Fatalf("idle scrollback field = %q, want 8000", w.scrollbackField.Text())
	}
	if !slices.Equal(w.market.custom, nextSources) {
		t.Fatalf("marketplace custom sources = %v, want %v", w.market.custom, nextSources)
	}
	if !reflect.DeepEqual(w.sess.values.EditorStoredPreferences, initialStored) || w.sess.values.Window != initialWindow {
		t.Fatalf("ValuesChanged overwrote preserved fields: stored=%+v window=%+v", w.sess.values.EditorStoredPreferences, w.sess.values.Window)
	}

	// Simulate an active focused editing draft on TerminalScrollback.
	d.click(i18n.Shared(i18n.English, "desktop.settings.terminal.scrollback"))
	w.scrollbackEditing = true
	w.scrollbackField.SetText("45000")
	ctrl.ValuesChanged(Values{
		Language:           "en",
		Theme:              "dark",
		TerminalScrollback: 12000,
		MarketplaceSources: []string{},
	})
	d.pump()
	if w.scrollbackField.Text() != "45000" {
		t.Fatalf("published update clobbered active scrollback draft: %q", w.scrollbackField.Text())
	}
	if w.sess.values.TerminalScrollback != 12000 {
		t.Fatalf("underlying scrollback not updated during active draft: %d", w.sess.values.TerminalScrollback)
	}
	if len(w.market.custom) != 0 {
		t.Fatalf("clearing marketplace sources left %v", w.market.custom)
	}

	// Simulate an active focused editing draft on ProcessTermination GracefulStopSeconds.
	w.requestPage(pageProcessTermination)
	d.pump()
	d.click(i18n.Shared(i18n.English, "native.timeToExit"))
	w.stopTimeEditing = true
	w.stopTimeField.SetText("12")
	stopSeconds := uint32(9)
	ctrl.ValuesChanged(Values{
		Language:           "en",
		Theme:              "dark",
		TerminalScrollback: 12000,
		ProcessTermination: ProcessTermination{GracefulStopSeconds: &stopSeconds},
	})
	d.pump()
	if w.stopTimeField.Text() != "12" {
		t.Fatalf("published update clobbered active stop time draft: %q", w.stopTimeField.Text())
	}
	if w.sess.values.ProcessTermination.GracefulStopSeconds == nil || *w.sess.values.ProcessTermination.GracefulStopSeconds != 9 {
		t.Fatalf("underlying stop time not updated during active draft: %v", w.sess.values.ProcessTermination.GracefulStopSeconds)
	}
}
