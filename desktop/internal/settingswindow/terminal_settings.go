package settingswindow

import (
	"context"
	"runtime"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/vivaui/viva/ui"
)

// TerminalBehavior is the Terminal page's switches (matrix ids terminal-shell-integration and
// terminal-interaction). Each field names the change from the default, so the zero value is
// the default of every switch and a setting stored before a switch existed keeps its default.
// It is Lithe's own preference: no shell's configuration is read or written for it.
type TerminalBehavior struct {
	// DisableShellIntegration starts the user's shell as it is, without the integration that
	// has it report its prompts, its commands and its folder. A terminal takes it when its
	// shell starts, so the shells already running keep what they started with.
	DisableShellIntegration bool `json:"disableShellIntegration,omitempty"`
	// DisableClickMove keeps a click on the line being typed from moving the shell's cursor
	// there. Open terminals take it at their next paint.
	DisableClickMove bool `json:"disableClickMove,omitempty"`
	// OptionAsMeta makes Option the Meta key on macOS: an Option chord reaches the program as
	// Escape and the key, instead of the character Option types. Open terminals take it at
	// their next paint; other platforms ignore it, as their Alt already is the Meta key.
	OptionAsMeta bool `json:"optionAsMeta,omitempty"`
	// CtrlVSendsToProgram keeps Control+V for the program on Windows and Linux instead of
	// pasting; Control+Shift+V and Shift+Insert still paste. Open terminals change at once.
	CtrlVSendsToProgram bool `json:"ctrlVSendsToProgram,omitempty"`
	// DisableWordWrap keeps a long logical line on one horizontal row instead of wrapping it.
	// Open terminals change at once.
	DisableWordWrap bool `json:"disableWordWrap,omitempty"`
}

// optionAsMetaOffered is whether the page offers the Option switch: only macOS has an Option
// key that types characters. Tests set it to see the page of the other platforms.
var optionAsMetaOffered = runtime.GOOS == "darwin"

// ctrlVOffered is whether the page offers the Control+V switch: the plain Control chords
// belong to the programs on Windows and Linux, while macOS pastes with Command. Tests set
// it to see the page of the other platforms.
var ctrlVOffered = runtime.GOOS != "darwin"

// The terminal cursor shapes Values.TerminalCursorShape holds. The empty string is the block a
// terminal starts with.
const (
	CursorShapeBlock     = ""
	CursorShapeBar       = "bar"
	CursorShapeUnderline = "underline"
)

// The terminal cursor thicknesses Values.TerminalCursorThickness holds. The empty string is
// the normal thickness.
const (
	CursorThicknessThin   = "thin"
	CursorThicknessNormal = ""
	CursorThicknessThick  = "thick"
)

const scrollbackStep = 500

// terminalShellResult is what one load of the installed shells found.
type terminalShellResult struct {
	shells []localshell.Choice
	// automatic is the program a new terminal runs when no shell is chosen; empty when the
	// system names none.
	automatic string
}

// terminalShellState is the Terminal page's list of installed shells. Only the window
// thread reads or writes the fields. The load is a page Effect: it starts the first time
// the page is drawn, the window takes its result with take at the start of a paint, and
// closing the window cancels it.
type terminalShellState struct {
	load   func() ([]localshell.Choice, string)
	effect *ui.EffectState[terminalShellResult, int]
	// key is zero until the Terminal page asks for the load.
	key int

	loaded bool
	shells []localshell.Choice
	// automatic is the program automatic runs, as the loader named it.
	automatic string

	// labels are the words of shells in the language of labelsFor, built when the page first
	// needs them and again when the language or the list changes.
	labels    []string
	labelsFor *i18n.SettingsMessages
}

func newTerminalShellState(load func() ([]localshell.Choice, string)) terminalShellState {
	s := terminalShellState{load: load}
	if load != nil {
		s.effect = ui.NewEffect[terminalShellResult, int](func(context.Context) (terminalShellResult, error) {
			shells, automatic := load()
			return terminalShellResult{shells: shells, automatic: automatic}, nil
		})
	}
	return s
}

// begin asks for the one load a window makes the first time the page is drawn. It does
// nothing again afterwards or with no loader. The load reads the machine and writes nothing.
func (s *terminalShellState) begin() {
	if s.load == nil || s.key != 0 {
		return
	}
	s.key = 1
}

// take applies the finished load on the window thread at the start of a paint.
func (s *terminalShellState) take() {
	if s.effect == nil {
		return
	}
	if result, _, ok := s.effect.Take(); ok {
		s.shells, s.automatic, s.loaded = result.shells, result.automatic, true
		s.labels, s.labelsFor = nil, nil
	}
}

// declare keeps the load alive until the page ends. It is declared from every paint, so
// leaving the page does not cancel a load that is out.
func (s *terminalShellState) declare() {
	if s.effect != nil && s.key != 0 {
		ui.Effect(s.effect, s.key)
	}
}

// shellLabels are the words of the installed shells: a name that only one shell has stands
// alone, and shells that share a name are told apart by their path.
func (s *terminalShellState) shellLabels(settings *i18n.SettingsMessages) []string {
	if s.labels == nil || s.labelsFor != settings {
		s.labels = localshell.Labels(s.shells, settings.ShellWithPath)
		s.labelsFor = settings
	}
	return s.labels
}

// effective is what automatic is shown to run: the words of the installed shell it runs,
// else the program itself, and while the load is out or when the system names no program,
// the reason there is nothing to show yet.
func (s *terminalShellState) effective(settings *i18n.SettingsMessages) string {
	if !s.loaded {
		return settings.DetectingShells
	}
	if s.automatic == "" {
		return settings.NoShells
	}
	labels := s.shellLabels(settings)
	for index, choice := range s.shells {
		if choice.Default || sameShell(choice.Path, s.automatic) {
			return labels[index]
		}
	}
	return s.automatic
}

// sameShell says whether two paths name the same shell program. Windows compares paths
// without regard to case.
func sameShell(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// setTerminalBehavior stores the switches and hands them to the settings owner when they
// changed, or when force asks for it.
func (w *window) setTerminalBehavior(value TerminalBehavior, force bool) {
	if w.sess.finished.Load() || (!force && w.sess.values.TerminalBehavior == value) {
		return
	}
	w.sess.values.TerminalBehavior = value
	if w.ctrl.opts.SetTerminalBehavior != nil {
		w.ctrl.opts.SetTerminalBehavior(value)
	}
}

// setTerminalScrollback stores the clamped history limit and hands it to the settings owner.
// An explicit reset forces the callback even when the displayed value already is the default.
func (w *window) setTerminalScrollback(lines int, force bool) {
	if w.sess.finished.Load() {
		return
	}
	stored := w.storedWorkbenchPreferences()
	current, ok := w.resolveWorkbenchPreferences(stored)
	if !ok {
		return
	}
	stored.TerminalScrollback = lines
	next, ok := w.resolveWorkbenchPreferences(stored)
	if !ok || (!force && current.TerminalScrollback == next.TerminalScrollback) {
		return
	}
	lines = next.TerminalScrollback.Value
	w.sess.values.TerminalScrollback = lines
	if w.ctrl.opts.SetTerminalScrollback != nil {
		w.ctrl.opts.SetTerminalScrollback(lines)
	}
}

// setTerminalCursor stores the cursor chosen and hands it to the settings owner.
// A forced reset clears unknown stored values that already display as the default.
func (w *window) setTerminalCursor(shape, thickness string, force bool) {
	if w.sess.finished.Load() {
		return
	}
	stored := w.storedWorkbenchPreferences()
	current, ok := w.resolveWorkbenchPreferences(stored)
	if !ok {
		return
	}
	stored.TerminalCursorShape, stored.TerminalCursorThickness = shape, thickness
	next, ok := w.resolveWorkbenchPreferences(stored)
	if !ok || (!force && current.TerminalCursorShape == next.TerminalCursorShape && current.TerminalCursorThickness == next.TerminalCursorThickness) {
		return
	}
	shape, thickness = next.TerminalCursorShape.Value, next.TerminalCursorThickness.Value
	w.sess.values.TerminalCursorShape, w.sess.values.TerminalCursorThickness = shape, thickness
	if w.ctrl.opts.SetTerminalCursor != nil {
		w.ctrl.opts.SetTerminalCursor(shape, thickness)
	}
}
