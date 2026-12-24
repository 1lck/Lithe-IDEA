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
	return w.preferenceCache.Resolve(stored, func(err error) {
		w.reportEssentialsFailure("workbench_preferences", err)
	})
}

func (w *window) resetWorkbenchPreferences() {
	if w.sess.finished.Load() {
		return
	}
	prefs, ok := w.resolveWorkbenchPreferences(w.storedWorkbenchPreferences())
	if !ok {
		return
	}
	w.setTerminalScrollback(prefs.TerminalScrollback.Default, true)
	w.setTerminalCursor(prefs.TerminalCursorShape.Default, prefs.TerminalCursorThickness.Default, true)
	w.setGitLogLimits(prefs.GitLogLimit.Default, prefs.GitLogMergedLimit.Default, true)
	if loader := w.ctrl.opts.Agents; loader != nil {
		loader.SetAlertsMode(prefs.AgentAlertsMode.Default)
		loader.SetIdleMinutes(prefs.AgentIdleMinutes.Default)
	}
}
