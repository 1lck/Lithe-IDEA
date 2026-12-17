package settingswindow

import "github.com/1lck/Lithe-IDEA/desktop/internal/core"

// The window edits its own copy. Agent state arrives separately through its loader.
func (w *window) storedWorkbenchPreferences() core.StoredWorkbenchPreferences {
	v := &w.sess.values
	return core.StoredWorkbenchPreferences{
		GitLogLimit: v.GitLogLimit, GitLogMergedLimit: v.GitLogMergedLimit,
		TerminalScrollback: v.TerminalScrollback, TerminalCursorShape: v.TerminalCursorShape,
		TerminalCursorThickness: v.TerminalCursorThickness,
	}
}

func (w *window) resolveWorkbenchPreferences(stored core.StoredWorkbenchPreferences) (core.WorkbenchPreferences, bool) {
	result, err := w.preferenceCache.Resolve(stored)
	if err != nil {
		w.reportEssentialsFailure("workbench_preferences", err)
	}
	return result, err == nil
}

func (w *window) resetWorkbenchPreferences() {
	prefs, ok := w.resolveWorkbenchPreferences(w.storedWorkbenchPreferences())
	if !ok {
		return
	}
	w.setTerminalScrollback(prefs.TerminalScrollback.Default, true)
	w.setTerminalCursor(prefs.TerminalCursorShape.Default, prefs.TerminalCursorThickness.Default, true)
	w.setGitLogLimits(prefs.GitLogLimit.Default, prefs.GitLogMergedLimit.Default)
	if loader := w.ctrl.opts.Agents; loader != nil && loader.State().AlertsMode != prefs.AgentAlertsMode.Default {
		loader.SetAlertsMode(prefs.AgentAlertsMode.Default)
	}
}
