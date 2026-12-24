package workbench

import "github.com/1lck/Lithe-IDEA/desktop/internal/core"

func (a *App) storedWorkbenchPreferences() core.StoredWorkbenchPreferences {
	s := &a.settings
	return core.StoredWorkbenchPreferences{
		GitLogLimit: s.GitLogLimit, GitLogMergedLimit: s.GitLogMergedLimit,
		TerminalScrollback: s.TerminalScrollback, TerminalCursorShape: s.TerminalCursorShape,
		TerminalCursorThickness: s.TerminalCursorThickness, AgentAlertsMode: s.AgentAlertsMode,
		AgentIdleMinutes: s.AgentIdleMinutes,
	}
}

// workbenchPreferences is the projection used both at runtime and when opening Settings.
func (a *App) workbenchPreferences() core.WorkbenchPreferences {
	result, _ := a.resolveWorkbenchPreferences(a.storedWorkbenchPreferences())
	return result
}

func (a *App) resolveWorkbenchPreferences(stored core.StoredWorkbenchPreferences) (core.WorkbenchPreferences, bool) {
	return a.preferenceCache.Resolve(stored, func(err error) {
		a.backgroundFailed("workbench_preferences", err)
	})
}

// storedLimit keeps the existing on-disk zero sentinel for a default.
func storedLimit(limit core.PreferenceLimit) int {
	if limit.Value == limit.Default {
		return 0
	}
	return limit.Value
}
