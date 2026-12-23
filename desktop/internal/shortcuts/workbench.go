package shortcuts

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/keymap"
)

const (
	Declaration        = "navigate.declaration"
	Implementation     = "navigate.implementation"
	SuperDeclaration   = "navigate.super"
	References         = "navigate.references"
	Rename             = "editor.rename"
	QuickDocumentation = "editor.quickDocumentation"
	NavigateBack       = "navigate.back"
	NavigateForward    = "navigate.forward"
	StepOver           = "debug.stepOver"
	StepInto           = "debug.stepInto"
	StepOut            = "debug.stepOut"
	Continue           = "debug.continue"
	Pause              = "debug.pause"
	Stop               = "debug.stop"
)

var workbenchKeymap = sync.OnceValue(func() core.WorkbenchKeymap {
	value, err := core.NewClient().WorkbenchKeymap(context.Background(), core.KeymapPlatform(), core.KeymapDebugState{})
	if err != nil {
		// The static catalog and its consumer are shipped as one pinned build.
		panic("shortcuts: linked Core cannot supply workbench actions: " + err.Error())
	}
	return value
})

// IDEAAction maps the source identity using the same Core catalog as the bindable actions.
func IDEAAction(id string) string {
	return workbenchKeymap().IDEAActions[id]
}

// WorkbenchActions are the navigation and debug catalog entries, in presentation order.
var WorkbenchActions = loadWorkbenchActions()

func loadWorkbenchActions() []Action {
	actions := []Action{
		{ID: Declaration, Group: GroupEditor, Title: func(m *i18n.Messages) string { return m.Keymap.Declaration }},
		{ID: Implementation, Group: GroupEditor, Title: func(m *i18n.Messages) string { return m.Keymap.Implementation }},
		{ID: SuperDeclaration, Group: GroupEditor, Title: func(m *i18n.Messages) string { return m.Keymap.SuperDeclaration }},
		{ID: References, Group: GroupEditor, Title: func(m *i18n.Messages) string { return m.Keymap.References }},
		{ID: Rename, Group: GroupEditor, Title: func(m *i18n.Messages) string { return m.Keymap.Rename }},
		{ID: QuickDocumentation, Group: GroupEditor, Title: func(m *i18n.Messages) string { return m.Keymap.QuickDocumentation }},
		{ID: NavigateBack, Group: GroupEditor, Title: func(m *i18n.Messages) string { return m.Keymap.NavigateBack }, Gesture: func(m *i18n.Messages) string { return m.Keymap.MouseBack }},
		{ID: NavigateForward, Group: GroupEditor, Title: func(m *i18n.Messages) string { return m.Keymap.NavigateForward }, Gesture: func(m *i18n.Messages) string { return m.Keymap.MouseForward }},
		{ID: StepOver, Group: GroupRun, Title: func(m *i18n.Messages) string { return m.Debug.StepOver }},
		{ID: StepInto, Group: GroupRun, Title: func(m *i18n.Messages) string { return m.Debug.StepInto }},
		{ID: StepOut, Group: GroupRun, Title: func(m *i18n.Messages) string { return m.Debug.StepOut }},
		{ID: Continue, Group: GroupRun, Title: func(m *i18n.Messages) string { return m.Debug.Continue }},
		{ID: Pause, Group: GroupRun, Title: func(m *i18n.Messages) string { return m.Debug.Pause }},
		{ID: Stop, Group: GroupRun, Title: func(m *i18n.Messages) string { return m.Debug.Stop }},
	}
	for index := range actions {
		for _, encoded := range workbenchKeymap().Defaults[actions[index].ID] {
			value, ok := Decode(encoded)
			if !ok {
				panic("shortcuts: invalid Core default " + encoded)
			}
			actions[index].Defaults = append(actions[index].Defaults, value)
		}
	}
	return actions
}

// IsEditorAction identifies the actions that operate at an editor caret.
func IsEditorAction(id string) bool {
	switch id {
	case Declaration, Implementation, SuperDeclaration, References, Rename, QuickDocumentation:
		return true
	}
	return false
}

// IsDebugControl identifies controls that require an active debug session.
func IsDebugControl(id string) bool {
	switch id {
	case StepOver, StepInto, StepOut, Continue, Pause, Stop:
		return true
	}
	return false
}

// WorkbenchAction matches a navigation or debug chord delivered to an editor control.
func (o Overrides) WorkbenchAction(pressed keymap.Chord) string {
	if !Bindable(pressed) {
		return ""
	}
	for _, action := range WorkbenchActions {
		if slices.Contains(o.Effective(action), pressed) {
			return action.ID
		}
	}
	return ""
}

// Older schemes may already use a new default. Project the active catalog at
// lookup time so unregistering a plugin releases its keys without editing the scheme.
func (o Overrides) availableWorkbenchDefaults(action Action) []keymap.Chord {
	available := action.Defaults
	for _, chord := range action.Defaults {
		if o.claimedByActiveAction(chord) {
			available = slices.DeleteFunc(slices.Clone(available), func(c keymap.Chord) bool { return c == chord })
		}
	}
	return available
}

func (o Overrides) claimedByActiveAction(chord keymap.Chord) bool {
	name := encodedKeyName(chord)
	legacy := chord.Name()
	for id, keys := range o {
		for _, encoded := range keys {
			matches := len(encoded) >= len(name) && strings.EqualFold(encoded[len(encoded)-len(name):], name)
			if !matches && legacy != name {
				matches = len(encoded) >= len(legacy) && strings.EqualFold(encoded[len(encoded)-len(legacy):], legacy)
			}
			if !matches {
				continue
			}
			if stored, ok := Decode(encoded); ok && stored == chord {
				if _, active := Find(id); active {
					return true
				}
			}
		}
	}
	return false
}
