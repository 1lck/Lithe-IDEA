package workbench

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

type workbenchKeymapKernel interface {
	WorkbenchKeymap(context.Context, string, core.KeymapDebugState) (core.WorkbenchKeymap, error)
}

type debugKeymapProjection struct {
	known   bool
	state   core.KeymapDebugState
	enabled []string
}

// debugShortcutActions projects the shown session through Core's availability rules.
// It is queried when building commands, never for each key in the catalog.
func (a *App) debugShortcutActions(p *project) []string {
	kernel, ok := a.kernel.(workbenchKeymapKernel)
	if !ok || p == nil || p.debug.activeSession() == nil {
		return nil
	}
	d := &p.debug
	state := core.KeymapDebugState{Active: true, State: d.state}
	if d.pausedThread != nil {
		state.ThreadResumed = d.resumedThreads[*d.pausedThread]
	}
	if d.keymap.known && d.keymap.state == state {
		return d.keymap.enabled
	}
	result, err := kernel.WorkbenchKeymap(context.Background(), shortcuts.CorePlatform(), state)
	if err != nil {
		a.operationFailed("keymap_workbench_actions", err)
		return nil
	}
	d.keymap = debugKeymapProjection{known: true, state: state, enabled: result.EnabledDebugActions}
	return result.EnabledDebugActions
}

// keymapCommands are also Find Action entries, with current keys and availability.
func (a *App) keymapCommands(p *project) []command {
	var list []command
	d := p.selectedDocument(p.docs.group)
	diff := p.selectedDiff(p.docs.group)
	enabledDebug := a.debugShortcutActions(p)
	for _, action := range shortcuts.WorkbenchActions {
		id := action.ID
		entry := command{id: id, title: action.Title(a.text), shortcut: a.settings.Keymap.Label(a.text, id)}
		switch {
		case shortcuts.IsEditorAction(id):
			entry.group = a.text.Commands.GroupEditor
			switch {
			case d != nil:
				entry.enabled = !d.caretView().IsComposing() && (id != shortcuts.Rename || !d.view.ReadOnly())
				entry.run = func() { a.runEditorSemanticShortcut(id, p, d) }
			case diff != nil && (id == shortcuts.Declaration || id == shortcuts.Implementation):
				e, before := diff.activeSide()
				entry.enabled = a.diffCursorNavigable(p, diff, e, before)
				entry.run = func() {
					if e == nil || e.view == nil {
						return
					}
					paneLine, paneCol := e.view.CaretUTF16()
					var kind semanticKind = pluginSemanticDefinition
					if id == shortcuts.Implementation {
						kind = pluginSemanticImplementation
					}
					a.triggerDiffSemanticNavigation(p, diff, e, before, kind, paneLine, paneCol, true)
				}
			}
		case id == shortcuts.NavigateBack || id == shortcuts.NavigateForward:
			entry.group = a.text.Commands.GroupEditor
			entry.enabled = d != nil || diff != nil
			entry.run = func() { a.stepNavigation(p, id == shortcuts.NavigateForward) }
		case shortcuts.IsDebugControl(id):
			entry.group = a.text.Commands.GroupRun
			entry.enabled = slices.Contains(enabledDebug, id)
			entry.run = func() { a.runDebugShortcut(id, p) }
		default:
			continue
		}
		list = append(list, entry)
	}
	return list
}

func (a *App) runDebugShortcut(id string, p *project) {
	switch id {
	case shortcuts.StepOver:
		a.executeDebugWithGranularity(p, "next", debugStepGranularity(&p.debug))
	case shortcuts.StepInto:
		a.executeDebugWithGranularity(p, "stepIn", debugStepGranularity(&p.debug))
	case shortcuts.StepOut:
		a.executeDebugWithGranularity(p, "stepOut", debugStepGranularity(&p.debug))
	case shortcuts.Continue:
		a.continueDebug(p)
	case shortcuts.Pause:
		a.pauseDebug(p)
	case shortcuts.Stop:
		a.stopDebugByUser(p)
	}
}
