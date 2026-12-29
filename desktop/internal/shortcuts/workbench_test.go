package shortcuts

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func TestWorkbenchActionsRebindAndExplicitUnbind(t *testing.T) {
	for _, action := range WorkbenchActions {
		t.Run(action.ID, func(t *testing.T) {
			for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
				if action.Title(i18n.For(language)) == "" {
					t.Fatal("missing translated title")
				}
			}
			chord, ok := Decode("ctrl+alt+j")
			if !ok {
				t.Fatal("invalid test chord")
			}
			overrides := Overrides(nil).With(action.ID, []keymap.Chord{chord})
			if !slices.Equal(overrides.Effective(action), []keymap.Chord{chord}) {
				t.Fatal("user binding was ignored")
			}
			for _, old := range action.Defaults {
				if slices.Contains(overrides.Effective(action), old) {
					t.Fatalf("old binding %v still matched", old)
				}
			}
			overrides = overrides.With(action.ID, nil)
			if len(overrides.Effective(action)) != 0 {
				t.Fatal("explicitly unbound action still has a key")
			}
		})
	}
}

func TestSavedBindingsKeepNewWorkbenchDefaultsFromTakingTheirKeys(t *testing.T) {
	stop, _ := Find(Stop)
	declaration, _ := Find(Declaration)
	o := Overrides{"settings.open": {Encode(stop.Defaults[0]), "f12"}}
	if owner, ok := o.Owner(stop.Defaults[0], ""); !ok || owner.ID != "settings.open" || len(o.Effective(stop)) != 0 {
		t.Fatalf("saved shortcut lost ownership: %v", o)
	}
	if got := o.Effective(declaration); !slices.Equal(got, declaration.Defaults[:1]) {
		t.Fatalf("effective declaration shortcuts %v, want only %v", got, declaration.Defaults[0])
	}
}

func TestUnregisteringPluginReleasesNewDefault(t *testing.T) {
	const pluginID = "plugin.test-command"
	SetPluginActions([]Action{{ID: pluginID}})
	t.Cleanup(func() { SetPluginActions(nil) })
	o := Overrides{pluginID: {"f12"}}
	f12, _ := Decode("f12")
	if got := o.WorkbenchAction(f12); got != "" {
		t.Fatalf("plugin's saved F12 dispatched %s", got)
	}
	SetPluginActions(nil)
	if got := o.WorkbenchAction(f12); got != Declaration {
		t.Fatalf("F12 after unregistering the plugin = %s", got)
	}
}

func TestBuiltinKeymapsUseBindableCatalogKeys(t *testing.T) {
	for _, platform := range []string{"macos", "windows", "linux"} {
		for _, id := range []string{"builtin:idea", "builtin:vscode"} {
			t.Run(platform+"/"+id, func(t *testing.T) {
				result, err := core.NewClient().ReduceKeymapSchemes(t.Context(), core.KeymapSchemeRequest{Platform: platform, Operation: "select", ID: id})
				if err != nil {
					t.Fatal(err)
				}
				keys := Overrides(result.Bindings)
				for action, bindings := range keys {
					if _, ok := Find(action); !ok {
						t.Errorf("unknown action %s", action)
					}
					for _, raw := range bindings {
						if _, ok := Decode(raw); !ok {
							t.Errorf("%s cannot bind %q", action, raw)
						}
					}
				}
				if platform != core.KeymapPlatform() {
					return
				}
				seen := map[keymap.Chord]string{}
				for _, action := range Catalog {
					for _, key := range keys.Effective(action) {
						if other, ok := seen[key]; ok {
							t.Errorf("%s and %s share %s", action.ID, other, Encode(key))
						}
						seen[key] = action.ID
					}
				}
			})
		}
	}
}

func TestClaimedByActiveActionMatchesCanonicalAndLegacySpace(t *testing.T) {
	space := keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: ' '}
	for _, encoded := range []string{"ctrl+alt+space", "ctrl+alt+ "} {
		o := Overrides{"settings.open": {encoded}}
		if !o.claimedByActiveAction(space) {
			t.Fatalf("claimedByActiveAction missed %q", encoded)
		}
	}
}
