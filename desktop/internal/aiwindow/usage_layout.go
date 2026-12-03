package aiwindow

import "time"

// usageLayout is what the Usage page adds to layoutFile: the choices the user made that outlive the
// window. Each is left out while it is the default, so a window whose choice was never changed follows
// the default of the release that opens it. The days of a custom range and the narrowing by a click
// are not kept: they are the user's to pick again.
type usageLayout struct {
	// Hours is how far back the last-hours period reaches.
	Hours int `json:"usageHours,omitempty"`
	// RefreshSeconds is how often the page reads again by itself.
	RefreshSeconds int `json:"usageRefreshSeconds,omitempty"`
	// ExcludeCache counts the tokens without the cache's.
	ExcludeCache bool `json:"usageExcludeCache,omitempty"`
	// RangeFromMinute and RangeToMinute are the minutes of the day a custom range starts and ends
	// at.
	RangeFromMinute *int `json:"usageRangeFromMinute,omitempty"`
	RangeToMinute   *int `json:"usageRangeToMinute,omitempty"`
}

// restoreUsageLayout gives the Usage page the choices the last window was left with. A value the
// page does not offer is left at its default.
func (m *Model) restoreUsageLayout(layout usageLayout) {
	u := &m.usage
	if layout.Hours >= minHours && layout.Hours <= maxHours {
		u.hours = layout.Hours
	}
	u.excludeCache = layout.ExcludeCache
	if layout.RangeFromMinute != nil {
		u.custom.fromMin = clampMinute(*layout.RangeFromMinute)
	}
	if layout.RangeToMinute != nil {
		u.custom.toMin = clampMinute(*layout.RangeToMinute)
	}
	every := time.Duration(layout.RefreshSeconds) * time.Second
	for _, choice := range refreshIntervals {
		if choice > 0 && choice == every {
			m.setRefreshInterval(every)
		}
	}
}

// keptUsageLayout is the choices of the Usage page now.
func (m *Model) keptUsageLayout() usageLayout {
	u := &m.usage
	layout := usageLayout{ExcludeCache: u.excludeCache, RefreshSeconds: int(u.refreshEvery / time.Second)}
	if u.hours != defaultHours {
		layout.Hours = u.hours
	}
	if u.custom.fromMin != 0 {
		minute := u.custom.fromMin
		layout.RangeFromMinute = &minute
	}
	if u.custom.toMin != lastMinute {
		minute := u.custom.toMin
		layout.RangeToMinute = &minute
	}
	return layout
}
