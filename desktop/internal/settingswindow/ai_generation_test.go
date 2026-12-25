package settingswindow

import (
	"context"
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

func TestGenerationChoicesRoundTrip(t *testing.T) {
	for i, value := range generationProviderChoices {
		if got := generationIndex(generationProviderChoices[:], value); got != i {
			t.Fatalf("provider %q index %d, want %d", value, got, i)
		}
	}
	for i, value := range generationLanguageChoices {
		if got := generationIndex(generationLanguageChoices[:], value); got != i {
			t.Fatalf("language %q index %d, want %d", value, got, i)
		}
	}
	if got := generationIndex(generationProviderChoices[:], "unknown"); got != 0 {
		t.Fatalf("unknown provider index %d, want the automatic choice", got)
	}
}

func TestGenerationSourceLineNeverShowsAKey(t *testing.T) {
	line := (&window{}).generationSourceLine(i18n.English, "codex", []AIProviderStatus{{Source: "codex", Name: "Relay", Model: "m", Path: "/x/config.toml", Usable: true}}, true)
	if line == "" || containsSecretMarker(line) {
		t.Fatalf("line = %q", line)
	}
	if got := (&window{}).generationSourceLine(i18n.English, "claude", nil, false); got == "" {
		t.Fatal("loading line is empty")
	}
}

func containsSecretMarker(s string) bool {
	for _, marker := range []string{"sk-", "Bearer"} {
		for i := 0; i+len(marker) <= len(s); i++ {
			if s[i:i+len(marker)] == marker {
				return true
			}
		}
	}
	return false
}

// TestGenerationInstructionsSync follows the text of the instructions field through the
// cases the store can show it in: the first paint, a change by someone else, the keystrokes
// whose saves the store has not shown yet, and the store catching up with them.
func TestGenerationInstructionsSync(t *testing.T) {
	var g generationInstructions
	g.sync("a")
	if g.text != "a" || g.waiting {
		t.Fatalf("the first paint must show the stored value, got %+v", g)
	}
	g.sync("b")
	if g.text != "b" {
		t.Fatalf("a change by someone else must replace the text, got %q", g.text)
	}
	g.text = "bc"
	g.send()
	g.sync("b")
	if g.text != "bc" || !g.waiting {
		t.Fatalf("a store that has not shown the save yet must not erase the typing, got %+v", g)
	}
	g.text = "bcd"
	g.send()
	g.sync("bc")
	if g.text != "bcd" || !g.waiting {
		t.Fatalf("the echo of an earlier keystroke must not erase the typing, got %+v", g)
	}
	g.sync("bcd")
	if g.text != "bcd" || g.waiting {
		t.Fatalf("the store showing the last save must end the wait, got %+v", g)
	}
	g.sync("x")
	if g.text != "x" {
		t.Fatalf("a change by someone else after the wait must replace the text, got %q", g.text)
	}
	// Typing the text away and back again leaves the store where it was, which must still
	// end the wait.
	g.text = "xy"
	g.send()
	g.text = "x"
	g.send()
	g.sync("x")
	if g.waiting || g.text != "x" {
		t.Fatalf("a save that matches the store must end the wait, got %+v", g)
	}
}

// generationInstructionsWindow opens Settings > AI with the published choices,
// tall enough that the whole generation card is on screen.
func generationInstructionsWindow(t *testing.T, initial AIGenerationSettings, write func(AIGenerationSettings)) *windowDriver {
	t.Helper()
	w := newWindow(NewController(Options{
		SetAIGeneration: write,
	}), Values{AIGeneration: initial})
	w.ctrl.current = w
	w.sess.page = pageAIGeneration
	return openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
}

// appendToInstructions puts the caret at the end of the instructions field and types text.
func appendToInstructions(t *testing.T, d *windowDriver, label, current, text string) {
	t.Helper()
	d.click(label)
	end := utf8.RuneCountInString(current)
	if err := d.driver.SelectText(end, end); err != nil {
		t.Fatal(err)
	}
	d.typeText(text)
}

// repaint paints the window again as a wake from another thread would.
func repaint(d *windowDriver) {
	d.t.Helper()
	d.w.inv.Invalidate()
	d.pump()
}

// TestGenerationInstructionsFieldSavesWhatIsTyped opens the page, checks that reading writes
// nothing, types into the field and checks the saved choices: the new instructions as typed,
// everything else as stored.
func TestGenerationInstructionsFieldSavesWhatIsTyped(t *testing.T) {
	stored := AIGenerationSettings{Provider: "claude", Language: "english", IncludeBody: true, CustomInstructions: "keep it short"}
	var saves []AIGenerationSettings
	d := generationInstructionsWindow(t, stored, func(value AIGenerationSettings) {
		saves = append(saves, value)
	})
	label := i18n.Shared(i18n.English, "desktop.commit.instructions")
	d.until("the stored instructions in the field", func() bool { return d.has(label) && d.hit(label).Value == "keep it short" })
	for range 3 {
		repaint(d)
	}
	if len(saves) != 0 {
		t.Fatalf("opening the page saved %+v", saves)
	}

	appendToInstructions(t, d, label, "keep it short", ", no emoji")
	d.until("the typed instructions saved", func() bool { return len(saves) > 0 })
	want := AIGenerationSettings{Provider: "claude", Language: "english", IncludeBody: true, CustomInstructions: "keep it short, no emoji"}
	if len(saves) != 1 || saves[0] != want {
		t.Fatalf("saves = %+v, want one save of %+v", saves, want)
	}
	for range 3 {
		repaint(d)
	}
	if got := d.hit(label).Value; got != want.CustomInstructions {
		t.Fatalf("the field shows %q after the save, want %q", got, want.CustomInstructions)
	}
	if len(saves) != 1 {
		t.Fatalf("repainting saved again: %+v", saves)
	}
}

// TestGenerationInstructionsSurviveTheStoreLagging keeps the owner's store behind the typing,
// as it is until the owner's window drains the save it was handed, and checks that the field keeps
// the typed text, that it takes in a change made elsewhere afterwards, and that none of this
// writes anything beyond the user's own edits.
func TestGenerationInstructionsSurviveTheStoreLagging(t *testing.T) {
	stored := AIGenerationSettings{CustomInstructions: "keep it short"}
	var saves []AIGenerationSettings
	d := generationInstructionsWindow(t, stored, func(value AIGenerationSettings) {
		saves = append(saves, value)
	})
	label := i18n.Shared(i18n.English, "desktop.commit.instructions")
	d.until("the stored instructions in the field", func() bool { return d.has(label) && d.hit(label).Value == "keep it short" })

	appendToInstructions(t, d, label, "keep it short", ", no emoji")
	d.until("the first save", func() bool { return len(saves) == 1 })
	for range 3 {
		repaint(d)
	}
	typed := "keep it short, no emoji"
	if got := d.hit(label).Value; got != typed {
		t.Fatalf("a paint that still reads the old store replaced the typing with %q", got)
	}

	appendToInstructions(t, d, label, typed, "!")
	d.until("the second save", func() bool { return len(saves) == 2 })
	if saves[1].CustomInstructions != typed+"!" {
		t.Fatalf("second save = %+v", saves[1])
	}
	d.w.ctrl.ValuesChanged(Values{AIGeneration: saves[0]})
	repaint(d)
	if got := d.hit(label).Value; got != typed+"!" {
		t.Fatalf("an older publication replaced the typing with %q", got)
	}
	d.w.ctrl.ValuesChanged(Values{AIGeneration: saves[1]})
	repaint(d)
	if got := d.hit(label).Value; got != typed+"!" {
		t.Fatalf("the store catching up changed the field to %q", got)
	}

	stored.CustomInstructions = "from the commit panel"
	d.w.ctrl.ValuesChanged(Values{AIGeneration: stored})
	d.until("the change made elsewhere in the field", func() bool { return d.hit(label).Value == "from the commit panel" })
	if len(saves) != 2 {
		t.Fatalf("taking in a change made elsewhere saved %+v", saves[2:])
	}
}

// TestGenerationOffersAIManagementProviders opens the page with providers of AI management's
// global list and checks switching between Local CLI and AI Management: the usable global
// providers, a model picker only for a global provider, its default model shown as
// "Automatic (model)", and the button that leads to AI management.
func TestGenerationOffersAIManagementProviders(t *testing.T) {
	stored := AIGenerationSettings{Provider: "codex"}
	var saves []AIGenerationSettings
	opened := 0
	global := []AIGlobalProvider{
		{ID: "relay", Name: "Relay", Usable: true, DefaultModel: "fast", Models: []AIGlobalModel{{ID: "fast"}, {ID: "smart", Name: "Smart"}}},
		{ID: "gemini", Name: "Gemini Only"},
	}
	w := newWindow(NewController(Options{
		SetAIGeneration: func(value AIGenerationSettings) { saves = append(saves, value); stored = value },
		AIProviders:     func(context.Context) []AIProviderStatus { return nil },
		AIGlobalProviders: func(context.Context) ([]AIGlobalProvider, error) {
			return global, nil
		},
		OpenAIProviders: func() { opened++ },
	}), Values{AIGeneration: stored})
	w.ctrl.current = w
	w.sess.page = pageAIGeneration
	d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
	provider, model := en("desktop.settings.aiGeneration.provider"), en("desktop.settings.aiGeneration.model")
	d.until("the providers read", func() bool {
		return d.has(provider) && d.hit(provider).Value == en("desktop.settings.aiGeneration.providerCodex")
	})
	if d.has(model) {
		t.Fatal("an AI CLI choice shows a model picker")
	}
	if len(saves) != 0 {
		t.Fatalf("reading the page saved %+v", saves)
	}
	if got, want := generationGlobalProviderOptions(stored.Provider, global), []string{"global:relay"}; !slices.Equal(got, want) {
		t.Fatalf("choices = %v, want %v", got, want)
	}

	d.click(en("desktop.settings.aiGeneration.sourceGlobal"))
	d.until("the global provider and its default model", func() bool {
		return d.hit(provider).Value == "Relay" && d.has(model) && d.hit(model).Value == "Automatic (fast)"
	})
	if len(saves) != 1 || saves[0].Provider != "global:relay" || saves[0].Model != "" {
		t.Fatalf("switching to AI Management saved %+v", saves)
	}
	stored.Model = "smart"
	w.ctrl.ValuesChanged(Values{AIGeneration: stored})
	d.until("the chosen model", func() bool { return d.hit(model).Value == "Smart (smart)" })

	d.click(en("desktop.settings.aiGeneration.manageProviders"))
	d.pump()
	if opened != 1 {
		t.Fatalf("AI management opened %d times, want once", opened)
	}

	d.click(en("desktop.settings.aiGeneration.sourceCLI"))
	d.until("back on local CLI", func() bool {
		return !d.has(model) && d.hit(provider).Value == en("desktop.settings.aiGeneration.providerAuto")
	})
	if len(saves) != 2 || saves[1].Provider != "" || saves[1].Model != "" {
		t.Fatalf("switching back to Local CLI saved %+v", saves)
	}

	if got := generationModelOptions("", global[0]); !slices.Equal(got, []string{"", "fast", "smart"}) {
		t.Fatalf("models = %v", got)
	}
	if got := generationModelOptions("retired", global[0]); got[len(got)-1] != "retired" {
		t.Fatalf("models = %v, want the stored model kept", got)
	}
}

// TestGenerationGlobalNotes checks switching to AI Management when it offers no usable provider:
// the empty-state note appears and nothing is written to settings.
func TestGenerationGlobalNotes(t *testing.T) {
	var saves []AIGenerationSettings
	w := newWindow(NewController(Options{
		SetAIGeneration:   func(value AIGenerationSettings) { saves = append(saves, value) },
		AIProviders:       func(context.Context) []AIProviderStatus { return nil },
		AIGlobalProviders: func(context.Context) ([]AIGlobalProvider, error) { return nil, nil },
	}), Values{})
	w.sess.page = pageAIGeneration
	d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
	d.until("the source switcher", func() bool { return d.has(en("desktop.settings.aiGeneration.sourceGlobal")) })
	d.click(en("desktop.settings.aiGeneration.sourceGlobal"))
	d.until("the note that AI management has no provider", func() bool { return d.wrapped(en("desktop.settings.aiGeneration.globalNone")) })
	if len(saves) != 0 {
		t.Fatalf("viewing empty AI Management tab saved %+v", saves)
	}
}

func TestGenerationKeepsAnUnavailableStoredProvider(t *testing.T) {
	global := []AIGlobalProvider{{ID: "relay", Name: "Relay"}}
	choices := generationGlobalProviderOptions("global:relay", global)
	if len(choices) != 1 || choices[0] != "global:relay" {
		t.Fatalf("choices = %v, want the stored provider kept", choices)
	}
	w := newWindow(NewController(Options{}), Values{})
	if got := w.generationProviderLabel("global:relay", global); got != "Relay (unavailable)" {
		t.Fatalf("label = %q", got)
	}
	if got := w.generationProviderLabel("global:gone", nil); got != "gone (unavailable)" {
		t.Fatalf("label = %q", got)
	}
	if _, ok := generationGlobalProvider("global:relay", global); ok {
		t.Fatal("an unusable provider offers a model picker")
	}
}
