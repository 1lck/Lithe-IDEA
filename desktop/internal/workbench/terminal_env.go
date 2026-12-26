package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
)

// inheritedColorVariables are variables the window may have inherited (from a CI runner,
// a launcher or a parent terminal) that make command-line tools drop color. A terminal
// starts without them, so an Agent CLI run in it is not reduced to black and white; an
// environment a caller sets explicitly still wins.
var inheritedColorVariables = []string{"NO_COLOR", "FORCE_COLOR", "CLICOLOR_FORCE", "CI", "GITHUB_ACTIONS", "CONTINUOUS_INTEGRATION"}

// terminalEnvironment is what every terminal adds to its environment before the caller's
// own variables: who the terminal is (TERM_PROGRAM, TERM_PROGRAM_VERSION when the
// version is known), the look as COLORFGBG (light 0;15, dark 15;0) so a TUI picks its
// colors without asking, and CLICOLOR. The terminal is the one its provider says it is,
// since programs choose image and keyboard protocols by that name, and Lithe otherwise.
func (a *App) terminalEnvironment(program termview.Program) []string {
	if program.Name == "" {
		program = termview.Program{Name: "Lithe", Version: a.version}
	}
	env := []string{"TERM_PROGRAM=" + program.Name, "CLICOLOR=1"}
	if program.Version != "" {
		env = append(env, "TERM_PROGRAM_VERSION="+program.Version)
	}
	if a.colors.Dark {
		env = append(env, "COLORFGBG=15;0")
	} else {
		env = append(env, "COLORFGBG=0;15")
	}
	return env
}

// terminalScrollback is the history a new terminal keeps, from the Terminal settings page.
func (a *App) terminalScrollback() int {
	return a.workbenchPreferences().TerminalScrollback.Value
}

// setTerminalScrollback stores the history new terminals keep; open ones keep theirs.
func (a *App) setTerminalScrollback(lines int) {
	stored := a.storedWorkbenchPreferences()
	stored.TerminalScrollback = lines
	resolved, ok := a.resolveWorkbenchPreferences(stored)
	if !ok {
		return
	}
	lines = storedLimit(resolved.TerminalScrollback)
	if a.settings.TerminalScrollback == lines {
		return
	}
	a.settings.TerminalScrollback = lines
	a.saveSettings()
}

// terminalCursor is the cursor the Terminal settings page chose, handed to every terminal at
// each paint (matrix id terminal-interaction). A value the page does not offer is the default.
func (a *App) terminalCursor() termview.Cursor {
	var cursor termview.Cursor
	prefs := a.workbenchPreferences()
	switch prefs.TerminalCursorShape.Value {
	case settingswindow.CursorShapeBar:
		cursor.Shape = termview.CursorBar
	case settingswindow.CursorShapeUnderline:
		cursor.Shape = termview.CursorUnderline
	}
	switch prefs.TerminalCursorThickness.Value {
	case settingswindow.CursorThicknessThin:
		cursor.Thickness = termview.CursorThin
	case settingswindow.CursorThicknessThick:
		cursor.Thickness = termview.CursorThick
	}
	return cursor
}

// setTerminalCursor stores the terminal cursor; open terminals take it at their next paint.
func (a *App) setTerminalCursor(shape, thickness string) {
	stored := a.storedWorkbenchPreferences()
	stored.TerminalCursorShape, stored.TerminalCursorThickness = shape, thickness
	resolved, ok := a.resolveWorkbenchPreferences(stored)
	if !ok {
		return
	}
	shape, thickness = resolved.TerminalCursorShape.Value, resolved.TerminalCursorThickness.Value
	if a.settings.TerminalCursorShape == shape && a.settings.TerminalCursorThickness == thickness {
		return
	}
	a.settings.TerminalCursorShape, a.settings.TerminalCursorThickness = shape, thickness
	a.saveSettings()
}

// terminalOptions are the Terminal page's switches as every terminal takes them at each paint
// (matrix ids terminal-shell-integration and terminal-interaction).
func (a *App) terminalOptions() termview.Options {
	behavior := a.settings.TerminalBehavior
	return termview.Options{
		PlainShell:          behavior.DisableShellIntegration,
		NoClickMove:         behavior.DisableClickMove,
		OptionAsMeta:        behavior.OptionAsMeta,
		CtrlVSendsToProgram: behavior.CtrlVSendsToProgram,
		WordWrapOff:         behavior.DisableWordWrap,
	}
}

// setTerminalBehavior stores the Terminal page's switches. Open terminals take the input
// switches at their next paint, and the shell integration with the next shell they start.
func (a *App) setTerminalBehavior(behavior settingswindow.TerminalBehavior) {
	if a.settings.TerminalBehavior == behavior {
		return
	}
	a.settings.TerminalBehavior = behavior
	a.saveSettings()
}

// toggleTerminalWordWrap flips the word-wrap switch from the button in the
// terminal's top-right corner and persists it like the settings page does.
func (a *App) toggleTerminalWordWrap() {
	behavior := a.settings.TerminalBehavior
	behavior.DisableWordWrap = !behavior.DisableWordWrap
	a.setTerminalBehavior(behavior)
}
