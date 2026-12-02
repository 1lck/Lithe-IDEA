package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
)

// layoutFile keeps, in the client's store, how the last window was left: where it was, its
// size, the page it showed and the tabs of its pages. It is the window's own presentation
// state, not a setting.
const layoutFile = "ai-window.json"

// The operations a failure to read or write layoutFile is logged under.
const (
	opLayoutLoad = "ai_window_layout_load"
	opLayoutSave = "ai_window_layout_save"
)

// The names layoutFile writes the page, the tabs and the period with, so a reordered or added
// constant does not reopen the window on another one.
var (
	pageNames       = map[Page]string{PageSessions: "sessions", PageLibrary: "library", PageUsage: "usage", PageAgents: "agents", PageProviders: "providers"}
	libraryTabNames = map[libraryTab]string{libraryInstructions: "instructions", libraryServers: "servers", librarySkills: "skills", libraryHooks: "hooks"}
	usageTabNames   = map[usageTab]string{usageOverview: "overview", usageRequests: "requests", usageSessions: "sessions"}
	// The custom period is left out: its days are the user's to pick again.
	usagePeriodNames = map[usagePeriod]string{periodToday: "today", period24h: "24h", period7d: "7d", period30d: "30d", periodAll: "all"}
)

// windowLayout is what layoutFile holds.
type windowLayout struct {
	Window     windowplace.Placement `json:"window"`
	Page       string                `json:"page,omitempty"`
	LibraryTab string                `json:"libraryTab,omitempty"`
	UsageTab   string                `json:"usageTab,omitempty"`
	Period     string                `json:"period,omitempty"`
}

// named finds the constant name stands for in names.
func named[K comparable](names map[K]string, name string) (K, bool) {
	for key, n := range names {
		if n == name {
			return key, true
		}
	}
	var zero K
	return zero, false
}

// loadLayout reads how the last window was left. A file that is missing gives the defaults; one
// that cannot be read gives them too, and the failure is logged.
func (m *Model) loadLayout() windowLayout {
	var layout windowLayout
	store := m.opts.Store
	if store == nil {
		return layout
	}
	found, err := store.Load(layoutFile, &layout)
	if err == nil && found {
		err = store.Unread(layoutFile)
	}
	if err != nil {
		m.failed(opLayoutLoad, err)
		return windowLayout{}
	}
	layout.Window.Sanitize()
	return layout
}

// restoreLayout reopens the tabs and the period the last window was left on. The page is the
// one asked for unless the window was opened on PageLast.
func (m *Model) restoreLayout(layout windowLayout) {
	if m.page == PageLast {
		m.page = PageSessions
		if page, ok := named(pageNames, layout.Page); ok {
			m.page = page
		}
	}
	if tab, ok := named(libraryTabNames, layout.LibraryTab); ok {
		m.library.tab = tab
	}
	if tab, ok := named(usageTabNames, layout.UsageTab); ok {
		m.usage.tab = tab
	}
	if period, ok := named(usagePeriodNames, layout.Period); ok {
		m.usage.period = period
	}
}

// keptLayout is how the window is left now, with its placement.
func (m *Model) keptLayout(window windowplace.Placement) windowLayout {
	layout := windowLayout{
		Window:     window,
		Page:       pageNames[m.page],
		LibraryTab: libraryTabNames[m.library.tab],
		UsageTab:   usageTabNames[m.usage.tab],
		Period:     usagePeriodNames[m.usage.period],
	}
	if layout.Period == "" {
		// A custom period reopens on the period the window opens with by default.
		layout.Period = usagePeriodNames[period7d]
	}
	return layout
}

// saveLayout writes how the window is left, once, as it closes.
func (m *Model) saveLayout(window windowplace.Placement) {
	if m.opts.Store == nil {
		return
	}
	if err := m.opts.Store.Save(layoutFile, m.keptLayout(window)); err != nil {
		m.failed(opLayoutSave, err)
	}
}
