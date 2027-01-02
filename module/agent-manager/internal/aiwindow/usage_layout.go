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
	// ShowModelID shows canonical standard model IDs instead of official display names.
	ShowModelID bool `json:"usageShowModelID,omitempty"`
	// RangeFromMinute and RangeToMinute are the minutes of the day a custom range starts and ends
	// at.
	RangeFromMinute *int `json:"usageRangeFromMinute,omitempty"`
	RangeToMinute   *int `json:"usageRangeToMinute,omitempty"`
	// QuotaGroup and QuotaSort are how the allowance cards are laid out and ordered, and
	// BreakdownView is how the list of groups beside the chart is shown. Each is left out for the
	// default, and a name this release does not know is read as the default.
	QuotaGroup    string `json:"usageQuotaGroup,omitempty"`
	QuotaSort     string `json:"usageQuotaSort,omitempty"`
	BreakdownView string `json:"usageBreakdownView,omitempty"`
	// RequestColumnWidths and BreakdownColumnWidths remember user-resized column widths for the
	// Requests table and the Overview breakdown table.
	RequestColumnWidths   map[string]float32 `json:"usageRequestColumnWidths,omitempty"`
	BreakdownColumnWidths map[string]float32 `json:"usageBreakdownColumnWidths,omitempty"`
}

// The names layoutFile writes the allowance cards' arrangement and the breakdown's view with, so a
// reordered or added constant does not reopen the page on another one. The defaults are not in the
// maps: they are never written.
var (
	quotaGroupNames    = map[quotaGroup]string{quotaByWindow: "window"}
	quotaSortNames     = map[quotaSort]string{quotaSortUsed: "used", quotaSortReset: "reset"}
	breakdownModeNames = map[breakdownMode]string{breakdownTable: "table"}
)

// restoreUsageLayout gives the Usage page the choices the last window was left with. A value the
// page does not offer is left at its default.
func (m *Model) restoreUsageLayout(layout usageLayout) {
	u := &m.usage
	if layout.Hours >= minHours && layout.Hours <= maxHours {
		u.hours = layout.Hours
	}
	u.excludeCache = layout.ExcludeCache
	u.showModelID = layout.ShowModelID
	if layout.RangeFromMinute != nil {
		u.custom.fromMin = clampMinute(*layout.RangeFromMinute)
	}
	if layout.RangeToMinute != nil {
		u.custom.toMin = clampMinute(*layout.RangeToMinute)
	}
	u.quota = quotaOptions{}
	if group, ok := named(quotaGroupNames, layout.QuotaGroup); ok {
		u.quota.group = group
	}
	if by, ok := named(quotaSortNames, layout.QuotaSort); ok {
		u.quota.sort = by
	}
	u.breakdown = breakdownCards
	if mode, ok := named(breakdownModeNames, layout.BreakdownView); ok {
		u.breakdown = mode
	}
	u.requestColWidths = sanitizeColumnWidths(layout.RequestColumnWidths, requestColumnKeys[:])
	u.breakdownColWidths = sanitizeColumnWidths(layout.BreakdownColumnWidths, allowedBreakdownColumnKeys())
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
	layout := usageLayout{
		ExcludeCache: u.excludeCache, ShowModelID: u.showModelID, RefreshSeconds: int(u.refreshEvery / time.Second),
		QuotaGroup: quotaGroupNames[u.quota.group], QuotaSort: quotaSortNames[u.quota.sort],
		BreakdownView:         breakdownModeNames[u.breakdown],
		RequestColumnWidths:   cloneColumnWidths(u.requestColWidths),
		BreakdownColumnWidths: cloneColumnWidths(u.breakdownColWidths),
	}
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
