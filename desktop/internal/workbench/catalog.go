package workbench

import (
	"context"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolicons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// zone is one place a rearrangeable button can sit in, in the order of the kernel's
// Zone constants. The tool stripes have six zones, the tool window anchors of the IDEA
// new UI: three on each stripe. The title bar and the status bar have one trailing zone
// each.
//
// Left Bottom and Bottom Left are two zones, and so are Right Bottom and Bottom Right.
// The first of each pair is the split group packed near the bottom of its stripe, directly
// above the bottom group, and opens in the lower half of the column beside the editor. The
// second is the bottom group packed at the stripe's end and opens in a half of the bottom
// area.
type zone uint8

const (
	// zoneLeftTop is the upper group of the left stripe.
	zoneLeftTop zone = iota
	// zoneLeftBottom is the left stripe's split group, above its bottom group.
	zoneLeftBottom
	// zoneBottomLeft is the group packed at the bottom of the left stripe.
	zoneBottomLeft
	// zoneRightTop is the upper group of the right stripe.
	zoneRightTop
	// zoneRightBottom is the right stripe's split group, above its bottom group.
	zoneRightBottom
	// zoneBottomRight is the group packed at the bottom of the right stripe.
	zoneBottomRight
	zoneTitle
	zoneStatus
	zoneCount
)

var zoneNames = [zoneCount]core.Zone{
	core.ZoneLeftTop, core.ZoneLeftBottom, core.ZoneBottomLeft,
	core.ZoneRightTop, core.ZoneRightBottom, core.ZoneBottomRight,
	core.ZoneTitleTrailing, core.ZoneStatusTrailing,
}

func zoneFromCore(name core.Zone) (zone, bool) {
	for z, candidate := range zoneNames {
		if candidate == name {
			return zone(z), true
		}
	}
	return 0, false
}

// surface is the bar a zone belongs to. A button never leaves its surface: a tool
// button moves among the six stripe zones, a title bar or status bar item only
// within its own bar.
type surface uint8

const (
	surfaceStripes surface = iota
	surfaceTitle
	surfaceStatus
)

func (z zone) surface() surface {
	switch z {
	case zoneTitle:
		return surfaceTitle
	case zoneStatus:
		return surfaceStatus
	}
	return surfaceStripes
}

// vertical reports whether the zone stacks its buttons top to bottom (the stripes)
// rather than left to right (the title bar and status bar).
func (z zone) vertical() bool { return z.surface() == surfaceStripes }

// slot is where the tool window of a stripe zone opens. Each stripe zone owns one
// slot, so the buttons of a zone share it and opening one closes the other.
type slot uint8

const (
	// slotLeftTop is the left column beside the editor, for zoneLeftTop; the top half of
	// the column while slotLeftBottom is open too.
	slotLeftTop slot = iota
	// slotLeftBottom is the lower half of the left column, for zoneLeftBottom; the whole
	// column while slotLeftTop is closed.
	slotLeftBottom
	// slotBottomLeft is the left half of the bottom area, for zoneBottomLeft; the whole
	// area while slotBottomRight is closed.
	slotBottomLeft
	// slotRightTop is the right column beside the editor, for zoneRightTop; the top half
	// of the column while slotRightBottom is open too.
	slotRightTop
	// slotRightBottom is the lower half of the right column, for zoneRightBottom; the
	// whole column while slotRightTop is closed.
	slotRightBottom
	// slotBottomRight is the right half of the bottom area, for zoneBottomRight; the
	// whole area while slotBottomLeft is closed.
	slotBottomRight
	slotCount
)

// slot returns the panel slot of a stripe zone.
func (z zone) slot() (slot, bool) {
	switch z {
	case zoneLeftTop:
		return slotLeftTop, true
	case zoneLeftBottom:
		return slotLeftBottom, true
	case zoneBottomLeft:
		return slotBottomLeft, true
	case zoneRightTop:
		return slotRightTop, true
	case zoneRightBottom:
		return slotRightBottom, true
	case zoneBottomRight:
		return slotBottomRight, true
	}
	return 0, false
}

// zone returns the stripe zone whose tool windows open in the slot.
func (s slot) zone() zone {
	switch s {
	case slotLeftBottom:
		return zoneLeftBottom
	case slotBottomLeft:
		return zoneBottomLeft
	case slotRightTop:
		return zoneRightTop
	case slotRightBottom:
		return zoneRightBottom
	case slotBottomRight:
		return zoneBottomRight
	}
	return zoneLeftTop
}

// Stable identifiers of the catalog items. They are persisted in the layout file, so
// a value never changes once released.
const (
	itemProject    = "project"
	itemCommit     = "commit"
	itemStructure  = "structure"
	itemFind       = "find"
	itemGit        = "git"
	itemGitHub     = "github"
	itemTerminal   = "terminal"
	itemProblems   = "problems"
	itemReferences = "references"
	itemRun        = "run"
	// "output" named the plugins' output channels, which the Run window's Output tab shows now
	// (runOutputTab); the kernel drops it from a saved layout, and the value is not reused.
	itemBuild = "build"
	// itemAgents is the Agent tool window: conversations with the agent CLIs plugins declare
	// and the sessions they recorded (agents.go).
	itemAgents        = "agents"
	itemTests         = "tests"
	itemDebug         = "debug"
	itemNotifications = "notifications"
	itemBackground    = "background"
	// itemPorts is the Ports tool window of a remote workspace (remote_ports.go). It is in the
	// catalog of every window so its place is kept, but it is shown only in a remote workspace
	// (chromeState.apply).
	itemPorts = "ports"
	// itemToolWindows is the "…" button that lists the stripe buttons the user hid. It is in
	// the catalog so it can be moved like any stripe button, but it is shown only while a
	// button is hidden (chromeState.apply).
	itemToolWindows = "toolWindows"

	itemRunConfig     = "title.runConfig"
	itemTitleRun      = "title.run"
	itemTitleDebug    = "title.debug"
	itemTitleSearch   = "title.search"
	itemTitleSettings = "title.settings"

	itemCaret    = "status.caret"
	itemLock     = "status.lock"
	itemLSP      = "status.lsp"
	itemVim      = "status.vim"
	itemEncoding = "status.encoding"
	itemIndent   = "status.indent"
	itemEOL      = "status.lineEnding"
	itemMemory   = "status.memory"
	itemFPS      = "status.fps"
	itemChanges  = "status.changes"
	itemHealth   = "status.health"
)

// item is one button the workbench can show in its rearrangeable chrome.
type item struct {
	id   string
	zone zone // the default zone; the item sits only in its surface's zones unless stripes is set
	// icon is the glyph of the button; nil for a status item that is text only.
	icon *gfx.Icon
	// label is the button's name, read by assistive technology and, on a button that is only
	// an icon, shown as its tooltip.
	label func(*i18n.Messages) string
	// shortcut is the shortcut catalog action (shortcuts.Catalog) that does what a click on
	// the button does, whose keys the tooltip shows after the name; empty for none.
	shortcut string
	// panel reports that the button opens a tool window in its zone's slot.
	panel bool
	// open reports that the tool window is open in the default layout.
	open bool
	// stripes lets a title bar item also sit in the six tool stripe zones. It does the same thing
	// there, opens no tool window and still cannot be hidden.
	stripes bool
	// tool is the plugin tool window the item shows; nil for a built-in item.
	tool *pluginservice.ToolWindow
	// vcs is the plugin version control provider whose window the item shows (vcs.go); nil for
	// any other item.
	vcs *vcsWindow
	// remote reports that the item exists only in a remote workspace: in any other window its
	// button is left out, its tool window does not open and no command shows it.
	remote bool
	// local reports that the item exists only in a local workspace, the other way round.
	local bool
	// hiddenByDefault starts the stripe button hidden, so a secondary tool window is reached
	// through the "…" list of hidden buttons until the user puts it back on the stripe. The
	// kernel keeps that choice (core.ChromeLayout.Shown). Its tool window still opens from a
	// command or a shortcut, as a hidden button's does.
	hiddenByDefault bool
}

// stripeLucideStroke is the stroke, in Lucide's 24 unit view box, of a Lucide icon drawn in a
// tool stripe: at the stripe's 20 point icon size it is the 1.5 points the IntelliJ tool window
// icons draw with, where Lucide's own 2 units would be 1.67.
const stripeLucideStroke = 1.8

// stripeLucide is a Lucide icon at the weight of the IntelliJ tool window icons, for a stripe
// button IntelliJ has no icon for.
func stripeLucide(icon gfx.Icon) *gfx.Icon {
	icon.Stroke = stripeLucideStroke
	return &icon
}

// catalog is every rearrangeable button, in the default order of each zone. The
// kernel owns the layout rules; this is only the host's list of what exists. A tool
// stripe button shows the IntelliJ New UI icon of its window (toolicons), or a Lucide icon
// at the same weight when IntelliJ has none.
var catalog = []item{
	{id: itemProject, zone: zoneLeftTop, icon: &toolicons.Project, label: func(m *i18n.Messages) string { return m.Tools.Project }, shortcut: "tool.project", panel: true, open: true},
	{id: itemCommit, zone: zoneLeftTop, icon: &toolicons.Commit, label: func(m *i18n.Messages) string { return m.Tools.Commit }, shortcut: "tool.commit", panel: true},
	{id: itemStructure, zone: zoneLeftTop, icon: &toolicons.Structure, label: func(m *i18n.Messages) string { return m.Tools.Structure }, shortcut: "tool.structure", panel: true},
	{id: itemFind, zone: zoneLeftTop, icon: &toolicons.Find, label: func(m *i18n.Messages) string { return m.Tools.Find }, shortcut: "tool.find", panel: true},
	{id: itemGitHub, zone: zoneLeftTop, icon: stripeLucide(icons.Github), label: func(m *i18n.Messages) string { return m.Tools.GitHub }, shortcut: "tool.github", panel: true, local: true},
	// The "…" button follows the top group, where the earlier client and IDEA put it; it lists
	// the hidden buttons rather than opening a tool window.
	{id: itemToolWindows, zone: zoneLeftTop, icon: stripeLucide(icons.Ellipsis), label: func(m *i18n.Messages) string { return m.Tools.ToolWindows }},

	{id: itemGit, zone: zoneBottomLeft, icon: &toolicons.Vcs, label: func(m *i18n.Messages) string { return m.Tools.Git }, shortcut: "tool.git", panel: true},
	{id: itemTerminal, zone: zoneBottomLeft, icon: &toolicons.Terminal, label: func(m *i18n.Messages) string { return m.Tools.Terminal }, shortcut: "tool.terminal", panel: true},
	{id: itemProblems, zone: zoneBottomLeft, icon: &toolicons.Problems, label: func(m *i18n.Messages) string { return m.Tools.Problems }, shortcut: "tool.problems", panel: true},
	// The References button starts in the "…" list. Finding usages
	// still opens the References window (references.go).
	{id: itemReferences, zone: zoneBottomLeft, icon: stripeLucide(icons.Locate), label: func(m *i18n.Messages) string { return m.Tools.References }, shortcut: "tool.references", panel: true, hiddenByDefault: true},
	{id: itemRun, zone: zoneBottomLeft, icon: &toolicons.Run, label: func(m *i18n.Messages) string { return m.Tools.Run }, shortcut: "tool.run", panel: true},
	{id: itemTests, zone: zoneBottomLeft, icon: stripeLucide(icons.CircleCheck), label: func(m *i18n.Messages) string { return m.Tools.Tests }, shortcut: "tool.tests", panel: true},
	{id: itemDebug, zone: zoneBottomLeft, icon: &toolicons.Debug, label: func(m *i18n.Messages) string { return m.Tools.Debug }, shortcut: "tool.debug", panel: true},
	{id: itemPorts, zone: zoneBottomLeft, icon: stripeLucide(icons.ArrowLeftRight), label: func(m *i18n.Messages) string { return m.Tools.Ports }, shortcut: "tool.ports", panel: true, remote: true},

	{id: itemBuild, zone: zoneRightTop, icon: &toolicons.Build, label: func(m *i18n.Messages) string { return m.Tools.Build }, shortcut: "tool.build", panel: true},
	{id: itemAgents, zone: zoneRightTop, icon: stripeLucide(icons.Bot), label: func(m *i18n.Messages) string { return m.Tools.Agents }, shortcut: "tool.agents", panel: true, local: true},
	{id: itemNotifications, zone: zoneRightTop, icon: &toolicons.Notifications, label: func(m *i18n.Messages) string { return m.Tools.Notifications }, shortcut: "tool.notifications", panel: true},

	{id: itemBackground, zone: zoneBottomRight, icon: stripeLucide(icons.Image), label: func(m *i18n.Messages) string { return m.Tools.Background }},

	{id: itemRunConfig, zone: zoneTitle, icon: &icons.FileCode, label: func(m *i18n.Messages) string { return m.Title.RunConfiguration }},
	{id: itemTitleRun, zone: zoneTitle, icon: &icons.Play, label: func(m *i18n.Messages) string { return m.Title.Run }},
	{id: itemTitleDebug, zone: zoneTitle, icon: &icons.Bug, label: func(m *i18n.Messages) string { return m.Title.Debug }, stripes: true},
	{id: itemTitleSearch, zone: zoneTitle, icon: &icons.Search, label: func(m *i18n.Messages) string { return m.Title.Search }, shortcut: "search.everywhere", stripes: true},
	{id: itemTitleSettings, zone: zoneTitle, icon: &icons.Settings, label: func(m *i18n.Messages) string { return m.Title.Settings }, stripes: true},

	{id: itemCaret, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.Caret }},
	{id: itemLock, zone: zoneStatus, icon: &icons.LockOpen, label: func(m *i18n.Messages) string { return m.Status.Writable }},
	{id: itemEncoding, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.Encoding }},
	{id: itemIndent, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.Indent }},
	{id: itemEOL, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.LineEnding }},
	{id: itemLSP, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.LSPNotStarted }},
	{id: itemVim, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.Vim }},
	{id: itemMemory, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.Memory }},
	{id: itemFPS, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.FPS }},
	{id: itemChanges, zone: zoneStatus, label: func(m *i18n.Messages) string { return m.Status.NoChanges }},
	{id: itemHealth, zone: zoneStatus, icon: &icons.CircleCheck, label: func(m *i18n.Messages) string { return m.Status.Healthy }},
}

// catalogIndex finds a built-in item by its identifier. A window lists the built-in
// items first, at the indices of catalog, so the index is the same in every window.
var catalogIndex map[string]int

func init() {
	catalogIndex = make(map[string]int, len(catalog))
	for i, it := range catalog {
		catalogIndex[it.id] = i
	}
}

// chromeButton holds the reusable parts of a button for one window and catalog.
// The messages returned by i18n.For are immutable; plugin titles change via setItems.
type chromeButton struct {
	rectHook func(*ui.DrawContext)
	text     *i18n.Messages
	label    string
}

// chromeState is the current arrangement of the rearrangeable buttons, derived from
// the kernel's layout, plus where each button and zone was laid out in the last frame,
// which the drag gesture measures against.
type chromeState struct {
	layout core.ChromeLayout
	// catalog is the catalog of this window: the built-in items at the indices of the
	// package's catalog, then the tool windows of the enabled plugins. index finds an item
	// by its identifier, and coreItems is catalog in the kernel's terms, sent with every
	// layout call.
	catalog   []item
	index     map[string]int
	coreItems []core.ChromeItem
	// saved is the arrangement last read from or written to the layout file. It still
	// places the tool windows of plugins that are not enabled now, so they come back where
	// the user left them.
	saved core.ChromeLayout
	// items lists the catalog indices of the shown buttons of each zone in display order. The
	// "…" button (itemToolWindows) is among them only while a button is hidden, because it is
	// shown only then.
	items [zoneCount][]int
	// zones is the zone each catalog item sits in, by catalog index. A hidden stripe button
	// keeps its zone: its tool window still opens in that zone's slot, and showing the button
	// again puts it back there.
	zones []zone
	// hidden lists the catalog indices of the stripe buttons the user hid, in layout order,
	// and hiddenMark marks them by catalog index.
	hidden     []int
	hiddenMark []bool
	// open is the catalog index of the open tool window of each slot, -1 for none.
	open [slotCount]int
	// remote is set while the window's project is a remote workspace, whose items (item.remote)
	// are shown only then, and the items of a local one (item.local) only otherwise.
	remote bool

	// ids is the identity each button was declared with in the last paint, which the drag
	// maps its source back to a catalog index by.
	ids []gfx.ID
	// rects and zoneRects are where the buttons and zones were laid out in the last paint,
	// kept by draw hooks as the elements are painted; a zero rectangle means the button or
	// zone was not shown. The hooks are made once, because a closure made in each paint
	// allocates.
	rects     []gfx.Rect
	zoneRects [zoneCount]gfx.Rect
	buttons   []chromeButton
	zoneHooks [zoneCount]func(*ui.DrawContext)
}

func newChromeState() *chromeState {
	c := &chromeState{}
	c.setItems(catalog)
	for z := range c.zoneHooks {
		c.zoneHooks[z] = func(d *ui.DrawContext) { c.zoneRects[z] = d.Rect }
	}
	c.apply(defaultLayout())
	return c
}

// setItems makes items the catalog of the window. The arrangement still names the old
// items until the kernel repairs it against the new catalog and it is applied again.
func (c *chromeState) setItems(items []item) {
	c.catalog = items
	c.index = make(map[string]int, len(items))
	c.coreItems = make([]core.ChromeItem, len(items))
	for i, it := range items {
		c.coreItems[i] = core.ChromeItem{ID: it.id, DefaultZone: zoneNames[it.zone], Panel: it.panel, OpenByDefault: it.open, AlsoOnToolStripes: it.stripes, HiddenByDefault: it.hiddenByDefault}
		c.index[it.id] = i
	}
	c.zones = make([]zone, len(items))
	for i, it := range items {
		c.zones[i] = it.zone
	}
	c.hidden = c.hidden[:0]
	c.hiddenMark = make([]bool, len(items))
	c.ids = make([]gfx.ID, len(items))
	c.rects = make([]gfx.Rect, len(items))
	c.buttons = make([]chromeButton, len(items))
	for i := range c.buttons {
		c.buttons[i].rectHook = func(d *ui.DrawContext) { c.rects[i] = d.Rect }
	}
}

// withAbsent is layout with the saved places of plugin tool windows the catalog does not
// list now, which the kernel leaves out of every layout it returns, and whether they are open
// or hidden. Plugin tool windows are never hidden by default, so none of them is in Shown.
func (c *chromeState) withAbsent(layout core.ChromeLayout) core.ChromeLayout {
	merged := core.ChromeLayout{
		Placements: append([]core.Placement(nil), layout.Placements...),
		Open:       append([]string(nil), layout.Open...),
		Hidden:     append([]string(nil), layout.Hidden...),
		Shown:      append([]string(nil), layout.Shown...),
	}
	for _, placement := range c.saved.Placements {
		if _, known := c.index[placement.ID]; !known && isPluginItem(placement.ID) {
			merged.Placements = append(merged.Placements, placement)
		}
	}
	for _, id := range c.saved.Open {
		if _, known := c.index[id]; !known && isPluginItem(id) {
			merged.Open = append(merged.Open, id)
		}
	}
	for _, id := range c.saved.Hidden {
		if _, known := c.index[id]; !known && isPluginItem(id) {
			merged.Hidden = append(merged.Hidden, id)
		}
	}
	return merged
}

// restated is the arrangement to repair against a changed catalog: the saved one, which
// places the plugin tool windows the old catalog lacked where the user left them,
// completed with the places of the current one that were never saved.
func (c *chromeState) restated() core.ChromeLayout {
	if len(c.saved.Placements) == 0 {
		return c.layout
	}
	restated := core.ChromeLayout{
		Placements: append([]core.Placement(nil), c.saved.Placements...),
		Open:       append([]string(nil), c.saved.Open...),
		Hidden:     append([]string(nil), c.saved.Hidden...),
		Shown:      append([]string(nil), c.saved.Shown...),
	}
	saved := make(map[string]bool, len(c.saved.Placements))
	for _, placement := range c.saved.Placements {
		saved[placement.ID] = true
	}
	for _, placement := range c.layout.Placements {
		if !saved[placement.ID] {
			restated.Placements = append(restated.Placements, placement)
		}
	}
	for _, id := range c.layout.Hidden {
		if !saved[id] {
			restated.Hidden = append(restated.Hidden, id)
		}
	}
	for _, id := range c.layout.Shown {
		if !saved[id] {
			restated.Shown = append(restated.Shown, id)
		}
	}
	return restated
}

// defaultLayout is the catalog's default arrangement, with the buttons hidden by default
// hidden. It is what the window shows when the kernel cannot be asked; every change still goes
// through the kernel.
func defaultLayout() core.ChromeLayout {
	var layout core.ChromeLayout
	for z := range zoneCount {
		for _, it := range catalog {
			if it.zone == z {
				layout.Placements = append(layout.Placements, core.Placement{ID: it.id, Zone: zoneNames[z]})
				if it.open {
					layout.Open = append(layout.Open, it.id)
				}
				if it.hiddenByDefault {
					layout.Hidden = append(layout.Hidden, it.id)
				}
			}
		}
	}
	return layout
}

// apply makes layout the current arrangement. Placements of unknown items or zones are
// skipped; the kernel never returns them. A hidden button keeps its zone but is left out of
// the zone's shown buttons, and so is the "…" button while no button is hidden: it would list
// nothing. An open item that is not a tool window, such as the background button an earlier
// layout saved as open, takes no slot. An item of a remote workspace keeps its zone outside
// one but is neither shown, listed as hidden nor open.
func (c *chromeState) apply(layout core.ChromeLayout) {
	c.layout = layout
	for z := range c.items {
		c.items[z] = c.items[z][:0]
	}
	for s := range c.open {
		c.open[s] = -1
	}
	for i := range c.catalog {
		c.zones[i] = c.catalog[i].zone
	}
	clear(c.hiddenMark)
	c.hidden = c.hidden[:0]
	for _, id := range layout.Hidden {
		// The "…" button cannot be hidden: it is the way back to the hidden buttons. A layout
		// that hides it anyway, edited by hand, leaves it shown.
		if index, known := c.index[id]; known && id != itemToolWindows {
			c.hiddenMark[index] = true
		}
	}
	for _, placement := range layout.Placements {
		index, known := c.index[placement.ID]
		z, valid := zoneFromCore(placement.Zone)
		if !known || !valid {
			continue
		}
		c.zones[index] = z
		if !c.present(index) {
			continue
		}
		if c.hiddenMark[index] {
			c.hidden = append(c.hidden, index)
			continue
		}
		c.items[z] = append(c.items[z], index)
	}
	if more, known := c.index[itemToolWindows]; known && len(c.hidden) == 0 {
		z := c.zones[more]
		if at := slices.Index(c.items[z], more); at >= 0 {
			c.items[z] = slices.Delete(c.items[z], at, at+1)
		}
	}
	for _, id := range layout.Open {
		index, known := c.index[id]
		if !known || !c.catalog[index].panel || !c.present(index) {
			continue
		}
		if s, ok := c.zoneOf(index).slot(); ok {
			c.open[s] = index
		}
	}
}

// present reports whether catalog item index exists in the window now: an item of a remote
// workspace exists only while the project is one, an item of a local workspace only while it
// is not.
func (c *chromeState) present(index int) bool {
	it := c.catalog[index]
	if c.remote {
		return !it.local
	}
	return !it.remote
}

// setRemote shows the items of a remote workspace while remote is set, and those of a local
// one otherwise, keeping the arrangement.
func (c *chromeState) setRemote(remote bool) {
	if c.remote == remote {
		return
	}
	c.remote = remote
	c.apply(c.layout)
}

// zoneOf returns the zone catalog item index sits in now, whether its button is shown or
// hidden.
func (c *chromeState) zoneOf(index int) zone { return c.zones[index] }

// allowed reports whether catalog item index may sit in zone z: a zone of the surface of its
// default zone, or a stripe zone for a title bar item that may also sit on the stripes. The
// kernel enforces the same rule; the drag asks it where the button may land.
func (c *chromeState) allowed(index int, z zone) bool {
	it := c.catalog[index]
	return z.surface() == it.zone.surface() || it.stripes && z.surface() == surfaceStripes
}

// isHidden reports whether the stripe button of catalog item index is hidden, by the user or
// by default.
func (c *chromeState) isHidden(index int) bool { return c.hiddenMark[index] }

// hiddenOpen reports whether the tool window of a hidden stripe button is open.
func (c *chromeState) hiddenOpen() bool {
	for _, index := range c.hidden {
		if c.isOpen(index) {
			return true
		}
	}
	return false
}

// isOpen reports whether the tool window of catalog item index is open.
func (c *chromeState) isOpen(index int) bool {
	for _, open := range c.open {
		if open == index {
			return true
		}
	}
	return false
}

// beginFrame forgets where the previous paint laid the buttons and zones out, before a new
// one declares them afresh.
func (c *chromeState) beginFrame() {
	clear(c.rects)
	c.zoneRects = [zoneCount]gfx.Rect{}
}

// buttonLabel resolves only the static name, not the status reading or shortcut.
func (c *chromeState) buttonLabel(index int, text *i18n.Messages) string {
	button := &c.buttons[index]
	if button.text != text {
		button.label = c.catalog[index].label(text)
		button.text = text
	}
	return button.label
}

// place records where the element declared for the button of catalog item index is laid out.
func (c *chromeState) place(index int, box ui.Box) ui.Box { return box.Draw(c.buttons[index].rectHook) }

// placeZone records where the element declared for a zone is laid out: the container its
// buttons are in, which is also where a dragged button can be dropped.
func (c *chromeState) placeZone(z zone, box ui.Box) { box.Draw(c.zoneHooks[z]) }

// layoutFile is the saved arrangement of the rearrangeable buttons. The "v2" is there
// because the first version had four zones and its "leftBottom" and "rightBottom" meant
// what zoneBottomLeft and zoneBottomRight mean now; reading such a file with the six
// zones would silently move the buttons to the wrong anchors, so the old file is left
// alone and the default layout applies.
const layoutFile = "workbench-layout-v2.json"

// kernelCallTimeout bounds the kernel's pure computations, which answer in well under a
// millisecond; it only guards against a wedged kernel.
const kernelCallTimeout = 2 * time.Second

// applyChromeLayout applies a layout from Core and marks notification history read when the
// docked Notifications tool window transitions into view.
func (a *App) applyChromeLayout(layout core.ChromeLayout) {
	wasNotificationsVisible := a.notificationsToolVisible()
	a.chrome.apply(layout)
	if !wasNotificationsVisible && a.notificationsToolVisible() {
		a.markNotificationsRead()
	}
}

// loadChrome reads the saved layout and repairs it against the catalog through the
// kernel. A missing file is the default layout; an unreadable one is reported and
// replaced by the default layout on the next change.
func (a *App) loadChrome() {
	if a.documentOnly {
		// A standalone window never restores project panels or changes their saved layout.
		layout := defaultLayout()
		layout.Open = nil
		a.applyChromeLayout(layout)
		return
	}
	var saved core.ChromeLayout
	found, err := a.store.Load(layoutFile, &saved)
	if err != nil {
		a.storedStateFailed("chrome_layout", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		saved, found = core.ChromeLayout{}, false
	} else if unread := a.store.Unread(layoutFile); unread != nil {
		// A part a newer version stored in another shape runs on its default and is kept.
		a.storedStateFailed("chrome_layout", unread)
	}
	a.chrome.saved = saved
	// Normalizing keeps the saved open list, and an empty one means every tool window
	// is closed. With nothing saved the kernel's defaults apply, open windows included.
	action := core.NormalizeChrome()
	if !found {
		action = core.ResetChrome()
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	layout, _, err := a.kernel.ReduceChromeLayout(ctx, a.chrome.coreItems, saved, action)
	if err != nil {
		a.operationFailed("chrome_layout_load", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		return
	}
	a.applyChromeLayout(layout)
	a.ensurePullRequests(a.project)
}

// reduceChrome sends one layout action to the kernel, shows the result and saves it
// when it changed. A failure leaves the arrangement as it was and is reported.
func (a *App) reduceChrome(action core.ChromeAction) {
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	layout, changed, err := a.kernel.ReduceChromeLayout(ctx, a.chrome.coreItems, a.chrome.layout, action)
	if err != nil {
		a.operationFailed("chrome_layout_reduce", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		return
	}
	wasAgentsOpen := a.chrome.isOpen(catalogIndex[itemAgents])
	wasFindOpen := a.chrome.isOpen(catalogIndex[itemFind])
	a.applyChromeLayout(layout)
	if !wasAgentsOpen && a.chrome.isOpen(catalogIndex[itemAgents]) && a.agentsView.tab == agentsTabHistory && a.project != nil {
		a.wantAgentHistory(a.project)
	}
	if a.project != nil {
		if !a.chrome.isOpen(catalogIndex[itemFind]) {
			a.cancelProjectSearch(a.project)
		} else if !wasFindOpen {
			a.prepareProjectSearchWarm(a.project)
		}
	}
	if !a.chrome.isOpen(catalogIndex[itemGitHub]) {
		a.closePullRequests()
	} else {
		a.ensurePullRequests(a.project)
	}
	// The Problems list copies the diagnostics it submits to Core. Drop that copy
	// when the tool window closes; opening it again asks Core for a fresh answer.
	if !a.chrome.isOpen(catalogIndex[itemProblems]) {
		a.resetProblems()
	}
	if !changed || a.documentOnly {
		return
	}
	saved := a.chrome.withAbsent(layout)
	if err := a.store.Save(layoutFile, saved); err != nil {
		a.operationFailed("chrome_layout_save", documentLogError(err))
		a.notifyError(a.text.Errors.SaveFailed(err.Error()))
		return
	}
	a.chrome.saved = saved
}
