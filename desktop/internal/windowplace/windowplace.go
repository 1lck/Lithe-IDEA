// Package windowplace keeps where a window was on screen, its size and whether it was
// maximized, so the next window of the same kind opens the way the user left the last one.
//
// It is view presentation state (the skill's third kind of logic the platform layer keeps):
// nothing here is shared with Core. The rectangle comes from Viva's OnFrameChange, which
// reports the content area in the same screen coordinates app.Config.Origin takes, and
// which Viva stops reporting while a window is maximized, full screen or minimized, so the
// floating geometry survives those states.
package windowplace

import (
	"math"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// maxCoordinate bounds a coordinate read from disk: a screen is never this far from the
// origin, so a larger value is a damaged file and the system places the window instead.
const maxCoordinate = 1 << 20

// Origin is the top-left corner of a window's content area on screen, in Window.Frame's
// coordinates.
type Origin struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

// valid says the origin is a point a screen can have.
func (o Origin) valid() bool {
	return finite(o.X) && finite(o.Y) && math.Abs(float64(o.X)) < maxCoordinate && math.Abs(float64(o.Y)) < maxCoordinate
}

// Point is the origin as app.Config.Origin takes it; nil, leaving the placement to the
// system, when o is nil or not a point a screen can have. The system keeps a window that
// would open off every screen on one (Viva's Origin contract).
func (o *Origin) Point() *gfx.Point {
	if o == nil || !o.valid() {
		return nil
	}
	return &gfx.Point{X: o.X, Y: o.Y}
}

// FromFrame is where the content area of frame starts.
func FromFrame(frame gfx.Rect) Origin {
	return Origin{X: frame.X, Y: frame.Y}
}

// Placement is a window's floating size and position and whether it was maximized. A zero
// Placement is a window the user never moved or resized: it opens at the default size where
// the system puts it.
type Placement struct {
	// Width and Height are the content size in logical pixels; zero is the default.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	// Origin is where the content area was; nil lets the system place the window.
	Origin *Origin `json:"origin,omitempty"`
	// Maximized reopens the window maximized on Windows and Linux, with Width, Height and
	// Origin kept as its restored bounds (app.Config.Maximized; macOS has no such state).
	Maximized bool `json:"maximized,omitempty"`
}

// Apply sets the size, position and maximized state config opens with: the saved size,
// raised to config's minimum, or width × height when none was saved; the saved origin, or
// the system's placement. config.MinWidth and config.MinHeight must already be set.
func (p Placement) Apply(config *app.Config, width, height int) {
	if p.Width > 0 && p.Height > 0 {
		width, height = p.Width, p.Height
	}
	config.Width = max(width, config.MinWidth)
	config.Height = max(height, config.MinHeight)
	config.Origin = p.Origin.Point()
	config.Maximized = p.Maximized
}

// Framed takes the size and position the system reports for the window's content area. A
// live drag or resize reports every step; it only updates memory, and the caller saves the
// placement once, when the window closes.
func (p *Placement) Framed(frame gfx.Rect) {
	width := int(math.Round(float64(frame.Width)))
	height := int(math.Round(float64(frame.Height)))
	if width <= 0 || height <= 0 {
		return
	}
	p.Width, p.Height = width, height
	origin := FromFrame(frame)
	if origin.valid() {
		p.Origin = &origin
	}
}

// Sanitize drops what a damaged file could hold that no window can have.
func (p *Placement) Sanitize() {
	if p.Width <= 0 || p.Height <= 0 || p.Width > maxCoordinate || p.Height > maxCoordinate {
		p.Width, p.Height = 0, 0
	}
	if p.Origin != nil && !p.Origin.valid() {
		p.Origin = nil
	}
}

func finite(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
}
