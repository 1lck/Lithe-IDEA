package aiwindow

import (
	"maps"
	"math"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// usageTableKind distinguishes the two resizable Usage tables so their column widths stay separate
// in both drag state and persisted layout.
type usageTableKind uint8

const (
	usageTableRequests usageTableKind = iota + 1
	usageTableBreakdown
)

const (
	minUsageColumnWidth float32 = 44
	maxUsageColumnWidth float32 = 480
	columnHandleWidth   float32 = 8
	breakdownNameColKey         = "name"
)

// Stable layout keys for the requests table columns so persisted widths survive enum reordering.
var requestColumnKeys = [...]string{
	colTime:       "time",
	colAgent:      "agent",
	colPrompt:     "prompt",
	colRequested:  "requested",
	colProvider:   "provider",
	colServed:     "served",
	colEffort:     "effort",
	colInput:      "input",
	colCacheWrite: "cacheWrite",
	colCacheRead:  "cacheRead",
	colOutput:     "output",
	colHitRate:    "hitRate",
	colCost:       "cost",
	colFirstToken: "firstToken",
	colDuration:   "duration",
	colSpeed:      "speed",
	colStatus:     "status",
}

// Stable layout keys for the overview breakdown table columns.
var breakdownColumnKeys = [...]string{
	groupTokens:     "tokens",
	groupInput:      "input",
	groupCacheWrite: "cacheWrite",
	groupCacheRead:  "cacheRead",
	groupOutput:     "output",
	groupRequests:   "requests",
	groupFailed:     "failed",
	groupCost:       "cost",
	groupSpeed:      "speed",
	groupHitRate:    "hitRate",
	groupShare:      "share",
}

// usageColumnDrag is the window-local pointer drag state for resizing one column divider.
type usageColumnDrag struct {
	active     bool
	kind       usageTableKind
	key        string
	startX     float32
	startWidth float32
	width      float32
}

// clampUsageColumnWidth bounds a column width to a safe range, returning 0 for invalid values so
// callers fall back to the default width.
func clampUsageColumnWidth(width float32) float32 {
	if width <= 0 || math.IsNaN(float64(width)) || math.IsInf(float64(width), 0) {
		return 0
	}
	return min(max(width, minUsageColumnWidth), maxUsageColumnWidth)
}

// sanitizeColumnWidths filters loaded widths to known keys and clamps them into range.
func sanitizeColumnWidths(raw map[string]float32, allowed []string) map[string]float32 {
	if len(raw) == 0 {
		return nil
	}
	valid := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		if key != "" {
			valid[key] = struct{}{}
		}
	}
	var out map[string]float32
	for key, width := range raw {
		if _, ok := valid[key]; !ok {
			continue
		}
		clamped := clampUsageColumnWidth(width)
		if clamped == 0 {
			continue
		}
		if out == nil {
			out = make(map[string]float32)
		}
		out[key] = clamped
	}
	return out
}

func allowedBreakdownColumnKeys() []string {
	keys := make([]string, 0, len(breakdownColumnKeys)+1)
	keys = append(keys, breakdownNameColKey)
	keys = append(keys, breakdownColumnKeys[:]...)
	return keys
}

func (w *window) requestColumnWidth(column requestColumn) float32 {
	key := requestColumnKeys[column]
	if w.colDrag.active && w.colDrag.kind == usageTableRequests && w.colDrag.key == key {
		return w.colDrag.width
	}
	if width := w.model.usage.requestColWidths[key]; width > 0 {
		return width
	}
	return columnSpecs[column].width
}

func (w *window) breakdownNameWidth() float32 {
	if w.colDrag.active && w.colDrag.kind == usageTableBreakdown && w.colDrag.key == breakdownNameColKey {
		return w.colDrag.width
	}
	if width := w.model.usage.breakdownColWidths[breakdownNameColKey]; width > 0 {
		return width
	}
	return groupNameWidth
}

func (w *window) breakdownColumnWidth(column groupColumn) float32 {
	key := breakdownColumnKeys[column]
	if w.colDrag.active && w.colDrag.kind == usageTableBreakdown && w.colDrag.key == key {
		return w.colDrag.width
	}
	if width := w.model.usage.breakdownColWidths[key]; width > 0 {
		return width
	}
	return groupSpecs[column].width
}

// setUsageColumnWidth stores a resized column width on the model, dropping entries that match the
// default width so layoutFile stays minimal.
func (m *Model) setUsageColumnWidth(kind usageTableKind, key string, width, defaultWidth float32) {
	clamped := clampUsageColumnWidth(width)
	if clamped == 0 {
		return
	}
	var target *map[string]float32
	switch kind {
	case usageTableRequests:
		target = &m.usage.requestColWidths
	case usageTableBreakdown:
		target = &m.usage.breakdownColWidths
	default:
		return
	}
	if math.Abs(float64(clamped-defaultWidth)) < 0.5 {
		delete(*target, key)
		return
	}
	if *target == nil {
		*target = make(map[string]float32)
	}
	(*target)[key] = clamped
}

// columnResizeHandle draws the trailing divider line and interactive resize handle for a table
// header cell. Dragging updates the live width on the window; releasing commits and persists it.
func (w *window) columnResizeHandle(kind usageTableKind, key, columnTitle string, currentWidth, defaultWidth float32) {
	p := &w.pal
	dragging := w.colDrag.active && w.colDrag.kind == kind && w.colDrag.key == key
	dividerColor := p.line
	if dragging {
		dividerColor = p.accent
	}
	ui.Row().Absolute().Top(5).Bottom(5).Right(0).Width(1).Background(dividerColor)

	id := ui.ID()
	label := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.resizeColumn", map[string]string{"column": columnTitle})
	ui.Row().Absolute().Top(0).Bottom(0).Right(0).Width(columnHandleWidth).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleSeparator, Cursor: gfx.PointerCursorResizeHorizontal, SkipFocus: true})

	canvas := ui.Canvas()
	ev, ok := canvas.PointerOn(id)
	if !ok {
		return
	}
	switch ev.Kind {
	case gfx.PointerDown:
		if ev.Button != gfx.PointerButtonPrimary {
			return
		}
		w.colDrag = usageColumnDrag{
			active:     true,
			kind:       kind,
			key:        key,
			startX:     ev.X,
			startWidth: currentWidth,
			width:      currentWidth,
		}
		canvas.Consume()
	case gfx.PointerMove:
		if dragging {
			w.colDrag.width = clampUsageColumnWidth(w.colDrag.startWidth + ev.X - w.colDrag.startX)
			if w.colDrag.width == 0 {
				w.colDrag.width = minUsageColumnWidth
			}
			canvas.Consume()
		}
	case gfx.PointerUp:
		if !dragging {
			return
		}
		finalWidth := w.colDrag.width
		changed := finalWidth != w.colDrag.startWidth
		w.colDrag = usageColumnDrag{}
		if changed {
			w.model.setUsageColumnWidth(kind, key, finalWidth, defaultWidth)
			w.persistLayout()
		}
		canvas.Consume()
	}
}

func cloneColumnWidths(src map[string]float32) map[string]float32 {
	if len(src) == 0 {
		return nil
	}
	return maps.Clone(src)
}
