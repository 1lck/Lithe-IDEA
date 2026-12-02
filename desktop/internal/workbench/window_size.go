package workbench

import (
	"math"

	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/vivaui/viva/gfx"
)

const (
	// Default and smallest workbench window dimensions in logical pixels.
	defaultWindowWidth  = 1280
	defaultWindowHeight = 800
	minWindowWidth      = 900
	minWindowHeight     = 600
)

// windowGeometry is the floating content size (in logical pixels), the place on screen and the
// maximized state of the workbench window. When maximized is true, width, height and origin
// stay the restored floating bounds. origin counts only when placed is set; it is kept by value
// so geometries compare with ==.
type windowGeometry struct {
	width     int
	height    int
	origin    windowplace.Origin
	placed    bool
	maximized bool
}

// savedOrigin is the origin as settings keep it: nil while the window has none.
func (g windowGeometry) savedOrigin() *windowplace.Origin {
	if !g.placed {
		return nil
	}
	origin := g.origin
	return &origin
}

// point is where the window opens, nil for where the system puts it.
func (g windowGeometry) point() *gfx.Point {
	if !g.placed {
		return nil
	}
	return g.origin.Point()
}

// openingWindowGeometry resolves the size, place and maximized state a workbench window opens
// with from saved settings: an origin no screen can have is dropped for the system's placement; missing or non-positive dimensions fall back to the default size, and
// dimensions below the minimum are raised to minWindowWidth × minWindowHeight.
func openingWindowGeometry(saved settings) windowGeometry {
	width, height := saved.WindowWidth, saved.WindowHeight
	if width <= 0 || height <= 0 {
		width, height = defaultWindowWidth, defaultWindowHeight
	}
	geo := windowGeometry{
		width:     max(width, minWindowWidth),
		height:    max(height, minWindowHeight),
		maximized: saved.WindowMaximized,
	}
	if saved.WindowOrigin.Point() != nil {
		geo.origin, geo.placed = *saved.WindowOrigin, true
	}
	return geo
}

// windowGeometryState tracks the live geometry of one workbench window across its project
// tabs. Live resize and maximize callbacks only update current in memory; nothing is written
// per frame. Changes from saved are persisted when settings are saved or when the window
// closes.
type windowGeometryState struct {
	current   windowGeometry
	saved     windowGeometry
	persisted bool
	requested bool
	lastSave  windowGeometry
}

func newWindowGeometryState(saved settings) windowGeometryState {
	initial := openingWindowGeometry(saved)
	return windowGeometryState{
		current:   initial,
		saved:     initial,
		persisted: (saved.WindowWidth > 0 && saved.WindowHeight > 0) || saved.WindowMaximized || saved.WindowOrigin != nil,
	}
}

// framed records the floating content size and place reported by Viva's OnFrameChange. Viva
// suppresses frame reports while the window is fullscreen, maximized, or minimized.
func (g *windowGeometryState) framed(frame gfx.Rect) {
	width := int(math.Round(float64(frame.Width)))
	height := int(math.Round(float64(frame.Height)))
	if width <= 0 || height <= 0 {
		return
	}
	g.current.width = width
	g.current.height = height
	if origin := windowplace.FromFrame(frame); origin.Point() != nil {
		g.current.origin, g.current.placed = origin, true
	}
}

// setMaximized records the maximized state reported by Viva's OnMaximize.
func (g *windowGeometryState) setMaximized(maximized bool) {
	g.current.maximized = maximized
}

// applyWindowGeometry writes the window's current geometry into dst when the user changed it
// since the last save or a geometry was already persisted.
func (s *windowSessions) applyWindowGeometry(dst *settings) (windowGeometry, bool) {
	if s == nil {
		return windowGeometry{}, false
	}
	if !s.geometry.persisted && !s.geometry.requested && s.geometry.current == s.geometry.saved {
		return windowGeometry{}, false
	}
	geo := s.geometry.current
	dst.WindowWidth = geo.width
	dst.WindowHeight = geo.height
	dst.WindowMaximized = geo.maximized
	dst.WindowOrigin = geo.savedOrigin()
	s.geometry.requested = true
	s.geometry.lastSave = geo
	return geo, true
}

// noteSavedWindowGeometry records that geo was persisted and mirrors it onto every project tab
// so no tab writes an older geometry back later.
func (s *windowSessions) noteSavedWindowGeometry(geo windowGeometry) {
	if s == nil {
		return
	}
	s.geometry.saved = geo
	s.geometry.persisted = true
	for _, tab := range s.everyOne() {
		tab.settings.WindowWidth = geo.width
		tab.settings.WindowHeight = geo.height
		tab.settings.WindowMaximized = geo.maximized
		tab.settings.WindowOrigin = geo.savedOrigin()
	}
}

// saveWindowGeometry persists the window's final size, place and maximized state when they changed
// since the last save.
func (s *windowSessions) saveWindowGeometry() {
	if s == nil {
		return
	}
	g := &s.geometry
	// A write that has not yet acknowledged a resize can still land, even if
	// the window already returned to its last persisted size.
	if g.current == g.saved && (!g.requested || g.current == g.lastSave) {
		return
	}
	target := s.active
	if target == nil && len(s.list) > 0 {
		target = s.list[0]
	}
	if target == nil {
		return
	}
	target.enqueueSettingsSave(true, nil)
}
