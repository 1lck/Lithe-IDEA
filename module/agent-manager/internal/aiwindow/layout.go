package aiwindow

import (
	"math"

	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/vivaui/viva/ui"
)

// layoutFile keeps, in the client's store, how the last window was left: where it was, its
// size, the page it showed, the tabs of its pages and the sidebar's width. It is the window's
// own presentation state, not a setting.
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
	libraryTabNames = map[libraryTab]string{
		libraryInstructions: "instructions", libraryServers: "servers", librarySkills: "skills", libraryHooks: "hooks",
		librarySubagents: "subagents", libraryCommands: "commands", libraryRules: "rules", libraryEnvironment: "environment",
	}
	usageTabNames = map[usageTab]string{usageOverview: "overview", usageRequests: "requests", usageSessions: "sessions"}
	// The custom period is left out: its days are the user's to pick again.
	usagePeriodNames = map[usagePeriod]string{periodToday: "today", period24h: "24h", period7d: "7d", period30d: "30d", periodAll: "all", periodHours: "hours"}
)

// windowLayout is what layoutFile holds.
type windowLayout struct {
	Window     windowplace.Placement `json:"window"`
	Page       string                `json:"page,omitempty"`
	LibraryTab string                `json:"libraryTab,omitempty"`
	UsageTab   string                `json:"usageTab,omitempty"`
	Period     string                `json:"period,omitempty"`
	// SidebarWidth is how wide the user left the sidebar, and SidebarHidden whether they folded
	// it away. A width of zero is the default one.
	SidebarWidth  float32 `json:"sidebarWidth,omitempty"`
	SidebarHidden bool    `json:"sidebarHidden,omitempty"`
	// AgentOrder is the keys of the agents in the order the user left the Agents page, and
	// AgentsHidden the keys of those they hid from it. Both are empty until the user arranges them.
	AgentOrder   []string `json:"agentOrder,omitempty"`
	AgentsHidden []string `json:"agentsHidden,omitempty"`
	// usageLayout is the Usage page's own choices, see usage_layout.go.
	usageLayout
	// MaskAccounts says the user turned on the Providers page's switch that shows only the first
	// and last characters of an account. It is a preference of what the window shows: off is the
	// default and is not written.
	MaskAccounts bool `json:"maskAccounts,omitempty"`
}

// sidebarWidthKept is a sidebar width read from the file as the window may use it: one beyond
// the limits of a drag is taken to the nearest, and a width that is not a number or is not set
// is the default one, which is zero here.
func sidebarWidthKept(width float32) float32 {
	if width == 0 || math.IsNaN(float64(width)) || math.IsInf(float64(width), 0) {
		return 0
	}
	return min(max(width, sidebarMinWidth), sidebarMaxWidth)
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
	layout.SidebarWidth = sidebarWidthKept(layout.SidebarWidth)
	// What the page keeps of the arrangement is sanitized as it is taken in (see arrangementOf).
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
	m.agentsUI.arranged = arrangementOf(layout.AgentOrder, layout.AgentsHidden)
	m.restoreUsageLayout(layout.usageLayout)
	m.maskAccounts = layout.MaskAccounts
}

// keptLayout is how the window is left now, with its placement.
func (m *Model) keptLayout(window windowplace.Placement) windowLayout {
	layout := windowLayout{
		Window:     window,
		Page:       pageNames[m.page],
		LibraryTab: libraryTabNames[m.library.tab],
		UsageTab:   usageTabNames[m.usage.tab],
		Period:     usagePeriodNames[m.usage.period],
		// MaskAccounts is false, and so left out of the file, until the user turns the switch on.
		MaskAccounts: m.maskAccounts,
		usageLayout:  m.keptUsageLayout(),
	}
	if layout.Period == "" {
		// A custom period reopens on the period the window opens with by default.
		layout.Period = usagePeriodNames[period7d]
	}
	layout.AgentOrder, layout.AgentsHidden = m.agentsUI.arranged.kept()
	return layout
}

// saveLayout writes how the window is left, once, as it closes.
func (m *Model) saveLayout(layout windowLayout) {
	if m.opts.Store == nil {
		return
	}
	if err := m.opts.Store.Save(layoutFile, layout); err != nil {
		m.failed(opLayoutSave, err)
	}
}

// restore gives a window the way the last one was left: the page and tabs, the place and size,
// and the sidebar.
func (w *window) restore(layout windowLayout) {
	w.model.restoreLayout(layout)
	w.placement = layout.Window
	w.side = sidebarState{split: ui.SplitterState{Pos: layout.SidebarWidth}, hidden: layout.SidebarHidden}
}

// keep puts the sidebar into the layout the window is saving. The width is the one the sidebar
// has, or comes back to, so a window closed with the sidebar folded away reopens with the width
// the user had chosen. The default width is left out, so a window whose sidebar was never moved
// follows the default of the release that opens it.
func (s *sidebarState) keep(layout *windowLayout) {
	layout.SidebarWidth = sidebarWidthKept(s.split.Pos)
	if layout.SidebarWidth == sidebarWidth {
		layout.SidebarWidth = 0
	}
	layout.SidebarHidden = s.hidden
}
