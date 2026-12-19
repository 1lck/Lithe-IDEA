package workbench

// toolStripesShown reports whether the workbench shows the left and right tool window bars.
func (a *App) toolStripesShown() bool {
	return !a.settings.HideToolStripes
}

// setHideToolStripes hides or shows both tool window bars of the window. Every project tab
// of the window follows the same choice, which is stored with the other workbench settings.
func (a *App) setHideToolStripes(hide bool) {
	if a.settings.HideToolStripes == hide {
		return
	}
	a.settings.HideToolStripes = hide
	if a.sessions != nil {
		for _, tab := range a.sessions.everyOne() {
			if tab != a {
				tab.settings.HideToolStripes = hide
			}
		}
	}
	a.saveSettings()
	a.invalidator.Invalidate()
}
