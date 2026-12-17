package workbench

import (
	"maps"

	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// inboxColor returns the status color the user chose in Settings, or "" for the default.
// The settings window reads it on its own thread, so the map is guarded by the account's lock.
func (g *githubAccount) inboxColor(status string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inboxColors[status]
}

// setInboxColors replaces the cached choices with a copy of colors.
func (g *githubAccount) setInboxColors(colors map[string]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.inboxColors = maps.Clone(colors)
}

// updateInboxColor stores one status color, or clears every choice when status is empty, and
// returns the choices to keep in the settings.
func (g *githubAccount) updateInboxColor(status, hex string) map[string]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if status == "" {
		g.inboxColors = nil
	} else {
		if g.inboxColors == nil {
			g.inboxColors = map[string]string{}
		}
		if hex == "" {
			delete(g.inboxColors, status)
		} else {
			g.inboxColors[status] = hex
		}
	}
	return maps.Clone(g.inboxColors)
}

// setGitHubInboxColor stores a status color chosen in Settings and repaints the windows.
func (a *App) setGitHubInboxColor(status, hex string) {
	if a.github == nil {
		return
	}
	if _, ok := githubInboxHexColor(hex); hex != "" && !ok {
		return
	}
	a.settings.GitHubInboxColors = a.github.updateInboxColor(status, hex)
	a.saveSettings()
	a.invalidator.Invalidate()
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
}

// githubInboxColorSettings is the inbox status color preference the GitHub page of the
// settings window shows and edits.
func (a *App) githubInboxColorSettings() *settingswindow.GitHubInboxColors {
	return &settingswindow.GitHubInboxColors{
		Snapshot: func() []settingswindow.GitHubStatusColor {
			colors := make([]settingswindow.GitHubStatusColor, 0, len(githubInboxStatusKeys))
			for _, status := range githubInboxStatusKeys {
				chosen := ""
				if a.github != nil {
					chosen = a.github.inboxColor(status)
				}
				colors = append(colors, settingswindow.GitHubStatusColor{Status: status, Hex: chosen, DefaultHex: githubInboxDefaultColors[status]})
			}
			return colors
		},
		Set: func(status, hex string) {
			a.post(func(a *App) { a.setGitHubInboxColor(status, hex) })
		},
		Reset: func() {
			a.post(func(a *App) { a.setGitHubInboxColor("", "") })
		},
	}
}
