package workbench

// chromeMetrics keeps the shell's reserved space, hit targets and painted controls
// in the same coordinate system. Font metrics and saved splitter positions are independent.
type chromeMetrics struct {
	titleHeight, titleButton, titleGap, gap, edge                  float32
	stripeWidth, stripeButton, stripeIcon, stripeGap, stripeInset  float32
	headerHeight, headerButton, headerGap, headerLeft, headerRight float32
}

func (a *App) chromeMetrics() chromeMetrics {
	return metricsForDensity(a.settings.CompactMode)
}

func metricsForDensity(compact bool) chromeMetrics {
	if compact {
		return chromeMetrics{
			titleHeight: 32, titleButton: 24, titleGap: 4, gap: 2, edge: 4,
			stripeWidth: 32, stripeButton: 26, stripeIcon: 18, stripeGap: 6, stripeInset: 3,
			headerHeight: 30, headerButton: 22, headerGap: 4, headerLeft: 8, headerRight: 4,
		}
	}
	return chromeMetrics{
		titleHeight: titleBarHeight, titleButton: chromeIconButton, titleGap: chromeTitleGap, gap: chromeGap, edge: chromeEdge,
		stripeWidth: stripeWidth, stripeButton: chromeToolButton, stripeIcon: chromeToolIcon, stripeGap: chromeToolGap, stripeInset: chromeToolInset,
		headerHeight: toolTitleHeight, headerButton: shellHideSize, headerGap: shellHeaderGap, headerLeft: 12, headerRight: 8,
	}
}

func (a *App) setCompactMode(compact bool) {
	if a.settings.CompactMode == compact {
		return
	}
	a.settings.CompactMode = compact
	if a.sessions != nil {
		for _, tab := range a.sessions.everyOne() {
			tab.settings.CompactMode = compact
		}
	}
	a.saveSettings()
	a.invalidator.Invalidate()
}
