package settingswindow

import (
	"math"

	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// WindowState is how the user left a settings window, which the next one opens with: its
// size, where it was on screen, whether it was maximized and the page it showed. It is a
// layout preference of the window, not a draft setting, kept by the owner (Values.Window,
// Options.WindowLeft).
type WindowState struct {
	// Width and Height are the content size in logical pixels; zero is the default size.
	Width, Height int
	// Origin is where the content area was; nil lets the system place the window.
	Origin *windowplace.Origin
	// Maximized reopens the window maximized on Windows and Linux.
	Maximized bool
	// Page is the page it showed, by pageNames; empty, or a name this build does not know,
	// opens on initialPage. PluginPage is the key of the plugin page it showed under Page,
	// empty for Page's own.
	Page, PluginPage string
}

// Same says s and o leave the window the same way.
func (s WindowState) Same(o WindowState) bool {
	origin := s.Origin == o.Origin || (s.Origin != nil && o.Origin != nil && *s.Origin == *o.Origin)
	return origin && s.Width == o.Width && s.Height == o.Height && s.Maximized == o.Maximized && s.Page == o.Page && s.PluginPage == o.PluginPage
}

// pageNames are the names WindowState keeps a page by, so a page added or moved in the
// sidebar does not reopen the window on another one. A group without a page of its own has
// none: the window never shows it.
var pageNames = map[pageID]string{
	pageGeneral:            "general",
	pageTheme:              "theme",
	pageNetwork:            "network",
	pageEditor:             "editor",
	pageFileTypeMappings:   "fileTypeMappings",
	pageDirectoryMarks:     "directoryMarks",
	pageFonts:              "fonts",
	pageKeymap:             "keymap",
	pageProcessTermination: "processTermination",
	pagePlugins:            "plugins",
	pageVersionControl:     "versionControl",
	pageGit:                "git",
	pageGitHub:             "github",
	pageBuild:              "build",
	pageToolchains:         "toolchains",
	pageDebuggers:          "debuggers",
	pageLanguages:          "languages",
	pageTerminal:           "terminal",
	pageSearch:             "search",
	pageConsole:            "console",
	pageTrustedLocations:   "trustedLocations",
	pageRemoteWorkspace:    "remoteWorkspace",
	pageAIGeneration:       "aiGeneration",
	pageIDEAPI:             "ideAPI",
	pageAgents:             "agents",
	pageAbout:              "about",
}

// pageNamed is the page name stands for, noPage when none does.
func pageNamed(name string) pageID {
	for page, n := range pageNames {
		if n == name {
			return page
		}
	}
	return noPage
}

// openingSize is the size a window opens at: the one the user last gave it, or the default
// when none is kept, and never under the smallest.
func openingSize(width, height int) windowSize {
	if width <= 0 || height <= 0 {
		width, height = windowWidth, windowHeight
	}
	return windowSize{width: max(width, windowMinWidth), height: max(height, windowMinHeight)}
}

// restoreState takes the state the last window was left in: the size and the place it opens
// at, and the page it opens on. A plugin page is shown once the catalog lists it, and the
// page it sits under when the catalog no longer does (checkRestoredPluginPage).
func (w *window) restoreState(kept WindowState) {
	placement := windowplace.Placement{Width: kept.Width, Height: kept.Height, Origin: kept.Origin, Maximized: kept.Maximized}
	placement.Sanitize()
	size := openingSize(placement.Width, placement.Height)
	w.left = WindowState{Width: size.width, Height: size.height, Origin: placement.Origin, Maximized: placement.Maximized}
	if page := pageNamed(kept.Page); page != noPage {
		w.sess.show(page)
		if kept.PluginPage != "" && w.sess.page == page {
			w.sess.open[page] = true
			w.dynamicPage = kept.PluginPage
			w.restoredPluginPage = true
		}
	}
	w.left.Page, w.left.PluginPage = pageNames[w.sess.page], w.dynamicPage
	w.kept = w.left
	w.notedPage, w.notedPluginPage = w.left.Page, w.left.PluginPage
}

// applyState sets the size, the place and the maximized state config opens with.
func (w *window) applyState(config *app.Config) {
	w.ctrl.mu.Lock()
	left := w.left
	w.ctrl.mu.Unlock()
	placement := windowplace.Placement{Width: left.Width, Height: left.Height, Origin: left.Origin, Maximized: left.Maximized}
	placement.Apply(config, windowWidth, windowHeight)
}

// framed takes the size and the place of the window's content from a frame the system
// reports. It is the window's own geometry: Viva reports no frame while the window is full
// screen, maximized or minimized. A live resize or move reports every step, so the geometry
// is only noted here and kept when the window closes, never written per frame.
func (w *window) framed(frame gfx.Rect) {
	width, height := int(math.Round(float64(frame.Width))), int(math.Round(float64(frame.Height)))
	if width <= 0 || height <= 0 {
		return
	}
	origin := windowplace.FromFrame(frame)
	w.ctrl.mu.Lock()
	w.left.Width, w.left.Height = width, height
	if origin.Point() != nil {
		w.left.Origin = &origin
	}
	w.ctrl.mu.Unlock()
}

// maximized notes whether the window is maximized.
func (w *window) maximized(maximized bool) {
	w.ctrl.mu.Lock()
	w.left.Maximized = maximized
	w.ctrl.mu.Unlock()
}

// notePage notes the page the window shows, on its thread, each paint; it only takes the lock
// when the page changed.
func (w *window) notePage() {
	page, plugin := pageNames[w.sess.page], w.dynamicPage
	if page == w.notedPage && plugin == w.notedPluginPage {
		return
	}
	w.notedPage, w.notedPluginPage = page, plugin
	w.ctrl.mu.Lock()
	w.left.Page, w.left.PluginPage = page, plugin
	w.ctrl.mu.Unlock()
}

// checkRestoredPluginPage leaves a plugin page the window reopened on for the page it sits
// under once the catalog has loaded without it, as when its plugin was removed.
func (w *window) checkRestoredPluginPage() {
	if !w.restoredPluginPage || !w.dynamic.loaded {
		return
	}
	w.restoredPluginPage = false
	if w.dynamic.failed == nil && w.dynamic.selected(w.dynamicPage) == nil {
		w.dynamicPage = ""
	}
}

// changedState is how the user left the window when it differs from the state it opened
// with. The caller holds ctrl.mu.
func (w *window) changedState() (WindowState, bool) {
	return w.left, !w.left.Same(w.kept)
}
