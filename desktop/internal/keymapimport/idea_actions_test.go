package keymapimport

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

func TestIDEANavigationAndDebugActionsImport(t *testing.T) {
	mapping := map[string]string{
		"GotoDeclaration": shortcuts.Declaration, "GotoImplementation": shortcuts.Implementation,
		"GotoSuperMethod": shortcuts.SuperDeclaration, "FindUsages": shortcuts.References,
		"RenameElement": shortcuts.Rename, "QuickJavaDoc": shortcuts.QuickDocumentation,
		"Back": shortcuts.NavigateBack, "Forward": shortcuts.NavigateForward,
		"StepOver": shortcuts.StepOver, "StepInto": shortcuts.StepInto, "StepOut": shortcuts.StepOut,
		"Resume": shortcuts.Continue, "Pause": shortcuts.Pause, "Stop": shortcuts.Stop,
		"GotoFile": "search.everywhere",
	}
	for source, target := range mapping {
		t.Run(source, func(t *testing.T) {
			if _, ok := shortcuts.Find(target); !ok {
				t.Fatalf("mapped action %s is absent from Keymap", target)
			}
			content := fmt.Sprintf(`<keymap><action id="%s"><keyboard-shortcut first-keystroke="ctrl alt J"/></action></keymap>`, source)
			p, err := Parse(t.Context(), "idea", content, []Action{{ID: target}})
			if err != nil || !reflect.DeepEqual(p.Proposal[target], []string{"ctrl+alt+j"}) || len(p.Skipped) != 0 {
				t.Fatalf("proposal=%+v error=%v", p, err)
			}
		})
	}
}

func TestIDEASearchAliasesMergeDistinctKeys(t *testing.T) {
	for _, actions := range []string{
		`<action id="GotoFile"><keyboard-shortcut first-keystroke="ctrl N"/></action><action id="SearchEverywhere"><keyboard-shortcut first-keystroke="ctrl alt G"/></action>`,
		`<action id="GotoFile"/><action id="SearchEverywhere"><keyboard-shortcut first-keystroke="ctrl alt G"/></action>`,
	} {
		p, err := Parse(t.Context(), "idea", "<keymap>"+actions+"</keymap>", []Action{{ID: "search.everywhere"}})
		want := 1
		if strings.Contains(actions, "ctrl N") {
			want = 2
		}
		if err != nil || len(p.Proposal["search.everywhere"]) != want || len(p.Conflicts) != 0 {
			t.Fatalf("proposal=%+v error=%v", p, err)
		}
	}
}

func TestIDEAMixedMouseAndKeyboardBindings(t *testing.T) {
	content := `<keymap><action id="GotoImplementation"><mouse-shortcut keystroke="meta alt button1"/><keyboard-shortcut first-keystroke="meta T"/></action></keymap>`
	p, err := Parse(t.Context(), "idea", content, []Action{{ID: shortcuts.Implementation}, {ID: "git.updateBranch", Keys: []string{"meta+t"}}})
	if err != nil || !reflect.DeepEqual(p.Proposal[shortcuts.Implementation], []string{"meta+t"}) || len(p.Displaced) != 1 || p.Displaced[0].ID != "git.updateBranch" || len(p.Skipped) != 1 || p.Skipped[0].Reason != "binding_unsupported_key" {
		t.Fatalf("proposal=%+v error=%v", p, err)
	}
}

func TestIDEAMouseOnlyActionSkipsWholeAction(t *testing.T) {
	content := `<keymap><action id="GotoImplementation"><mouse-shortcut keystroke="meta alt button1"/></action></keymap>`
	p, err := Parse(t.Context(), "idea", content, []Action{{ID: shortcuts.Implementation, Keys: []string{"alt+meta+b"}}})
	if err != nil || len(p.Imported) != 0 || len(p.Proposal) != 0 || len(p.Skipped) != 1 || p.Skipped[0].Reason != "unsupported_key" {
		t.Fatalf("proposal=%+v error=%v", p, err)
	}
}

// IDEA's middle button (button2) and side buttons (button4, button5) import with their
// modifiers. A button alone stays with the built-in gestures, and the primary and
// secondary buttons and a double click are not taken.
func TestIDEAMouseButtonsImportWithAModifier(t *testing.T) {
	for _, test := range []struct {
		keystroke string
		want      string
	}{
		{"meta alt button2", "alt+meta+mouse_middle"},
		{"ctrl button4", "ctrl+mouse_back"},
		{"shift button5", "shift+mouse_forward"},
		{"button2", ""},
		{"button4", ""},
		{"ctrl button1", ""},
		{"ctrl button3", ""},
		{"ctrl button2 doubleClick", ""},
		{"ctrl button6", ""},
	} {
		content := `<keymap><action id="GotoImplementation"><mouse-shortcut keystroke="` + test.keystroke + `"/></action></keymap>`
		p, err := Parse(t.Context(), "idea", content, []Action{{ID: shortcuts.Implementation}})
		if err != nil {
			t.Fatalf("%q: %v", test.keystroke, err)
		}
		if test.want == "" {
			if len(p.Proposal) != 0 || len(p.Skipped) != 1 || p.Skipped[0].Reason != "unsupported_key" {
				t.Errorf("%q: proposal=%+v skipped=%+v", test.keystroke, p.Proposal, p.Skipped)
			}
			continue
		}
		if got := p.Proposal[shortcuts.Implementation]; !reflect.DeepEqual(got, []string{test.want}) {
			t.Errorf("%q: proposal %v, want %q (skipped %+v)", test.keystroke, got, test.want, p.Skipped)
		}
	}
}
