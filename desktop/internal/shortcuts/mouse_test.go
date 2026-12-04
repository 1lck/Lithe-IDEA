package shortcuts

import (
	"runtime"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// The middle and side buttons bind only with a modifier: alone they are the built-in gestures,
// a middle click closing a tab and the side buttons going back and forward. The primary and
// secondary buttons never bind, and a settings file cannot slip a reserved chord in.
func TestMouseChordsBindOnlyWithAModifier(t *testing.T) {
	for _, test := range []struct {
		chord    keymap.Chord
		bindable bool
		reserved bool
	}{
		{keymap.Chord{Button: gfx.PointerButtonMiddle}, false, true},
		{keymap.Chord{Button: gfx.PointerButtonBack}, false, true},
		{keymap.Chord{Button: gfx.PointerButtonForward}, false, true},
		{keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonMiddle}, true, false},
		{keymap.Chord{Modifiers: gfx.ModifierShift, Button: gfx.PointerButtonBack}, true, false},
		{keymap.Chord{Modifiers: gfx.ModifierMeta | gfx.ModifierAlt, Button: gfx.PointerButtonForward}, true, false},
		{keymap.Chord{Button: gfx.PointerButtonPrimary}, false, false},
		{keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonSecondary}, false, false},
	} {
		if got := Bindable(test.chord); got != test.bindable {
			t.Errorf("Bindable(%+v) = %v, want %v", test.chord, got, test.bindable)
		}
		if got := ReservedMouse(test.chord); got != test.reserved {
			t.Errorf("ReservedMouse(%+v) = %v, want %v", test.chord, got, test.reserved)
		}
	}

	for text, want := range map[string]bool{
		"ctrl+mouse_middle":       true,
		"alt+shift+mouse_back":    true,
		"meta+mouse_forward":      true,
		"mouse_middle":            false,
		"mouse_back":              false,
		"mouse_forward":           false,
		"ctrl+mouse_primary":      false,
		"ctrl+mouse_left":         false,
		"ctrl+mouse_right":        false,
		"ctrl+mouse_secondary":    false,
		"ctrl+mouse_middle+extra": false,
	} {
		chord, ok := Decode(text)
		if ok != want {
			t.Errorf("Decode(%q) ok = %v, want %v", text, ok, want)
			continue
		}
		if ok && Encode(chord) != text {
			t.Errorf("Encode(Decode(%q)) = %q", text, Encode(chord))
		}
	}

	// A stored reserved chord is dropped like any other unreadable entry; the rest stay.
	action, _ := Find(CloseTab)
	got := Overrides{CloseTab: {"mouse_middle", "ctrl+mouse_middle"}}.Effective(action)
	if want := []keymap.Chord{{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonMiddle}}; !slices.Equal(got, want) {
		t.Fatalf("Effective = %+v, want %+v", got, want)
	}
}

// A mouse chord is named in the window's language, after the modifiers' keycaps.
func TestTextNamesMouseButtonsInTheLanguage(t *testing.T) {
	join := "+"
	if runtime.GOOS == "darwin" {
		join = ""
	}
	control := keymap.Chord{Modifiers: gfx.ModifierControl, Key: gfx.KeyF1}.Keycaps(nil)[0]
	for _, test := range []struct {
		language i18n.Language
		chord    keymap.Chord
		want     string
	}{
		{i18n.English, keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonMiddle}, control + join + "Middle Click"},
		{i18n.Chinese, keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonBack}, control + join + "鼠标后退键"},
		{i18n.Chinese, keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonForward}, control + join + "鼠标前进键"},
		{i18n.Chinese, chord(keymap.Primary, "o"), Keycaps(chord(keymap.Primary, "o"))},
	} {
		if got := Text(i18n.For(test.language), test.chord); got != test.want {
			t.Errorf("Text(%+v) = %q, want %q", test.chord, got, test.want)
		}
	}

	back := keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonBack}
	keys := Overrides{}.With(NavigateBack, []keymap.Chord{back})
	if got, want := keys.Label(i18n.For(i18n.Chinese), NavigateBack), control+join+"鼠标后退键"; got != want {
		t.Fatalf("Label = %q, want %q", got, want)
	}
}

// A menu names keys, so the chords it shows leave the mouse out.
func TestKeyChordsLeaveTheMouseOut(t *testing.T) {
	key := chord(keymap.Primary, "w")
	mouse := keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonMiddle}
	if got := KeyChords([]keymap.Chord{mouse, key, mouse}); !slices.Equal(got, []keymap.Chord{key}) {
		t.Fatalf("KeyChords = %+v", got)
	}
	list := []keymap.Chord{key}
	if got := KeyChords(list); &got[0] != &list[0] {
		t.Fatal("KeyChords copied a list without mouse chords")
	}
}

// Close Tab, Back and Forward show their built-in mouse gestures, which the keymap does not
// bind, in the language of the window.
func TestBuiltInMouseGesturesShowInTheLanguage(t *testing.T) {
	zh := i18n.For(i18n.Chinese)
	for id, want := range map[string]string{
		CloseTab:        "在标签页上按鼠标中键",
		NavigateBack:    "鼠标后退键",
		NavigateForward: "鼠标前进键",
	} {
		action, ok := Find(id)
		if !ok {
			t.Fatalf("%s is not registered", id)
		}
		if got := action.GestureText(zh); got != want {
			t.Errorf("%s gesture = %q, want %q", id, got, want)
		}
		for _, c := range action.Defaults {
			if c.IsMouse() {
				t.Errorf("%s binds the mouse by default: %+v", id, c)
			}
		}
	}
	if action, _ := Find("search.files"); action.GestureText(zh) != "" {
		t.Fatal("an action without a gesture shows one")
	}
}
