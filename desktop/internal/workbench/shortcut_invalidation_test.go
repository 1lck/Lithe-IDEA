package workbench

import (
	"slices"
	"strconv"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

func TestShortcutHintTracksChanges(t *testing.T) {
	const id = "search.everywhere"
	a := &App{text: i18n.For(i18n.English)}
	a.settings.Keymap = shortcuts.Overrides{id: {"ctrl+mouse_back", "f7"}}
	check := func(label string) {
		t.Helper()
		keys := a.settings.Keymap.Label(a.text, id)
		want := label
		if keys != "" {
			want = i18n.SharedFormat(a.language(), "desktop.tools.withShortcut", map[string]string{"name": label, "keys": keys})
		}
		if got := a.actionTooltip(label, id); got != want {
			t.Fatalf("tooltip = %q, want %q", got, want)
		}
		if h := a.shortcutHint(id); h.keys != keys || h.withGesture != shortcuts.DoubleShiftLabel()+"  "+keys {
			t.Fatalf("incorrect bare or gesture-prefixed keys: %+v", h)
		}
	}
	check(a.text.Title.Search)
	check(a.text.Commands.SearchEverywhere)
	a.settings.Language, a.text = "zh-Hans", i18n.For(i18n.Chinese)
	check(a.text.Title.Search)
	a.settings.Keymap[id][1] = "f8"
	check(a.text.Title.Search)
	a.settings.Keymap[id] = nil
	check(a.text.Title.Search)
	delete(a.settings.Keymap, id)
	check(a.text.Title.Search)
}

func TestShortcutHintTracksPluginClaim(t *testing.T) {
	const plugin = "dev.lithe.test.chrome.claim"
	previous := shortcuts.All()[len(shortcuts.Catalog):]
	t.Cleanup(func() { shortcuts.SetPluginActions(previous) })
	a := &App{text: i18n.For(i18n.English)}
	step, ok := shortcuts.Find(shortcuts.StepOver)
	if !ok || len(step.Defaults) == 0 {
		t.Fatal("Step Over needs a default key")
	}
	chord := step.Defaults[0]
	a.settings.Keymap = shortcuts.Overrides{plugin: {shortcuts.Encode(chord)}}
	check := func(owner string) {
		t.Helper()
		a.prepareShortcutUI()
		got := ""
		for key := range a.windowKeys {
			if (key.id == plugin || key.id == step.ID) && key.name == chord.Name() && key.modifiers == chord.Modifiers {
				if got != "" {
					t.Fatal("both commands claimed the same key")
				}
				got = key.id
			}
		}
		if got != owner {
			t.Fatalf("registered %q, want %q", got, owner)
		}
		for _, id := range []string{step.ID, plugin} {
			if have, want := a.shortcutHint(id).keys, a.settings.Keymap.Label(a.text, id); have != want {
				t.Fatalf("%s shows %q, want %q", id, have, want)
			}
		}
	}
	check(step.ID)
	shortcuts.SetPluginActions([]shortcuts.Action{{ID: plugin}})
	check(plugin)
	shortcuts.SetPluginActions(nil)
	check(step.ID)
}

func TestShortcutWindowKeysReuseAndOverflow(t *testing.T) {
	const id = "search.everywhere"
	a := &App{text: i18n.For(i18n.English)}
	a.settings.Keymap = shortcuts.Overrides{id: {"f7", "f8"}}
	collect := func(out []string) []string {
		a.prepareShortcutUI()
		for key := range a.windowKeys {
			if key.id == id {
				out = append(out, key.name)
			}
		}
		return out
	}
	buf := make([]string, 0, 2)
	if got := collect(buf); !slices.Equal(got, []string{"f7", "f8"}) {
		t.Fatalf("unexpected bindings %v", got)
	}
	if n := testing.AllocsPerRun(100, func() { collect(buf) }); n != 0 {
		t.Fatalf("unchanged window bindings allocated %g times", n)
	}
	a.settings.Keymap[id][0] = "f9"
	if got := collect(buf); !slices.Equal(got, []string{"f9", "f8"}) {
		t.Fatalf("in-place replacement not reflected: %v", got)
	}
	for i := range maxWindowKeys + 1 {
		a.settings.Keymap["dev.lithe.test.chrome."+strconv.Itoa(i)] = nil
	}
	for range 2 {
		if got := collect(buf); !slices.Equal(got, []string{"f9", "f8"}) {
			t.Fatalf("oversized keymap lost bindings: %v", got)
		}
	}
}
