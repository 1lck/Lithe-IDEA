package shortcuts

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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
