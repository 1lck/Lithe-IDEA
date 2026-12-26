package i18n

// KeymapMessages are the words of the Keymap settings page and the actions only the
// keymap names.
type KeymapMessages struct {
	Declaration, Implementation, SuperDeclaration, References string
	Rename, QuickDocumentation, NavigateBack, NavigateForward string
	DebugStartOrContinue                                      string
	GroupEditor, GoToLine, InlineEdit                         string
	// OpenSelected is the action that opens the selected file of the project tree or search results.
	OpenSelected                                            string
	Search, SearchPlaceholder, Add, Remove, Reset, ResetAll string
	// RestoreDefault is the row menu's item that drops the user's keys of one action.
	RestoreDefault                                            string
	Recording, RecordingHint, Cancel, None, Modified, NoMatch string
	// Conflict says the pressed chord already runs another action.
	Conflict func(keys, action string) string
	// Unbindable says the pressed chord would take plain typing.
	Unbindable string
	// MouseNeedsModifier says a middle or side mouse button was pressed alone, which stays
	// with the built-in tab closing and navigation.
	MouseNeedsModifier string
	// MouseMiddle, MouseBack and MouseForward are the keycaps of the mouse buttons a shortcut
	// may use; GestureMiddleClickTab is Close Tab's fixed gesture.
	MouseMiddle, MouseBack, MouseForward, GestureMiddleClickTab string
	Help                                                        string
	// ToggleFullscreen is the View action; FullscreenFailed says the window refused it.
	ToggleFullscreen string
	FullscreenFailed func(reason string) string
}

func keymapMessages(language Language) KeymapMessages {
	return KeymapMessages{
		Declaration:          Shared(language, "desktop.keymap.declaration"),
		Implementation:       Shared(language, "desktop.editorMenu.goToImplementation"),
		SuperDeclaration:     Shared(language, "desktop.editorMenu.goToSuper"),
		References:           Shared(language, "desktop.editorMenu.findUsages"),
		Rename:               Shared(language, "desktop.editorMenu.rename"),
		QuickDocumentation:   Shared(language, "desktop.keymap.quickDocumentation"),
		DebugStartOrContinue: Shared(language, "desktop.keymap.debugStartOrContinue"),
		NavigateBack:         Shared(language, "desktop.editorMenu.back"),
		NavigateForward:      Shared(language, "desktop.editorMenu.forward"),
		GroupEditor:          Shared(language, "desktop.keymap.groupEditor"),
		GoToLine:             Shared(language, "desktop.keymap.goToLine"),
		InlineEdit:           Shared(language, "desktop.keymap.inlineEdit"),
		OpenSelected:         Shared(language, "keybindings.commands.file.openSelected.title"),
		Search:               Shared(language, "desktop.keymap.search"),
		SearchPlaceholder:    Shared(language, "desktop.keymap.searchPlaceholder"),
		Add:                  Shared(language, "desktop.keymap.add"),
		Remove:               Shared(language, "desktop.keymap.remove"),
		Reset:                Shared(language, "desktop.keymap.reset"),
		ResetAll:             Shared(language, "desktop.keymap.resetAll"),
		RestoreDefault:       Shared(language, "native.restoreDefault"),
		Recording:            Shared(language, "desktop.keymap.recording"),
		RecordingHint:        Shared(language, "desktop.keymap.recordingHint"),
		Cancel:               Shared(language, "desktop.keymap.cancel"),
		None:                 Shared(language, "desktop.keymap.none"),
		Modified:             Shared(language, "desktop.keymap.modified"),
		NoMatch:              Shared(language, "desktop.keymap.noMatch"),
		Conflict: func(keys, action string) string {
			return SharedFormat(language, "desktop.keymap.conflict", map[string]string{"keys": keys, "action": action})
		},
		Unbindable:            Shared(language, "desktop.keymap.unbindable"),
		MouseNeedsModifier:    Shared(language, "desktop.keymap.mouseNeedsModifier"),
		MouseMiddle:           Shared(language, "desktop.keymap.mouseMiddle"),
		MouseBack:             Shared(language, "desktop.keymap.mouseBack"),
		MouseForward:          Shared(language, "desktop.keymap.mouseForward"),
		GestureMiddleClickTab: Shared(language, "desktop.keymap.gestureMiddleClickTab"),
		Help:                  Shared(language, "desktop.keymap.help"),
		ToggleFullscreen:      Shared(language, "desktop.keymap.toggleFullscreen"),
		FullscreenFailed: func(reason string) string {
			return SharedFormat(language, "desktop.keymap.fullscreenFailed", map[string]string{"reason": reason})
		},
	}
}
