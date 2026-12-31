package workbench

import (
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// A window has one workbench for each project open in it. The IDE's project tabs work the same
// way. This Window opens a project beside the open one instead of replacing it. The strip of
// project tabs over the main column switches between them, and the window shows the active
// workbench and gives it its input.
//
// Each workbench is a whole App, with its own page, plugin backends and language servers. A
// project in a hidden tab keeps its terminals, runs and Git watch going, and their results land
// in its own state. A hidden tab is not painted. What belongs to the window rather than to a
// project exists once: the window, its invalidator, the log window and the update check come
// from the first workbench (the one Run made), and the others borrow them. The process ledger
// belongs to the first workbench's plugin stack. The others open theirs without sweeping
// interrupted installs or offering leftover processes (pluginservice.OpenAnother).
//
// The web host and its readiness belong to the window; every project uses the same host,
// while plugin pages and editor previews keep their own project-scoped state and lifetime.

// windowWake asks the window for a repaint through the invalidator the window was opened with.
// Every workbench of the window holds the same one. The zero value, which a workbench made
// without New has, does nothing.
type windowWake struct{ invalidator *app.Invalidator }

// Invalidate requests one repaint of the window.
func (w windowWake) Invalidate() {
	if w.invalidator != nil {
		w.invalidator.Invalidate()
	}
}

// windowSessions are the workbenches of one window.
type windowSessions struct {
	// mu guards concurrent cross-window reads of list and retired via everyOne.
	mu sync.Mutex
	// list holds the workbenches of the open tabs, in the order of the strip. It always holds
	// at least one, which shows the welcome screen when it has no project.
	list []*App
	// active is the workbench the window shows.
	active *App
	// A plugin opening a new project waits for the tab to open or be dismissed.
	pluginOpens map[*App]*pluginFolderOpen
	// The pointer stays with the window when the active project tab changes.
	graphPointer logGraphPointer
	// retired are the workbenches whose tab closed. Run still waits for their work when the
	// window closes.
	retired []*App
	// configs are the page configurations of the workbenches, made once for each.
	configs map[*App]app.Config
	// web is bound once to the native window. It outlives individual project tabs.
	web app.WebHost
	// webReady is set by that host on the window thread, also for tabs opened afterward.
	webReady bool
	// options make the workbench of a new tab.
	options Options
	// meter times the window thread for the status bar's frame readout (frame_meter.go). Every
	// callback of the window starts in config, so that is where it is timed.
	meter frameMeter
	// display reads the rate of the display the window is on for the meter (display_rate.go).
	display displayRateReader
	// geometry tracks the window's floating size and maximized state so the next window opens
	// at the size the user left this one in (window_size.go).
	geometry         windowGeometryState
	closing          bool
	documentOnly     bool
	newWindow        bool
	restoreActive    *App
	workspaceSession workspaceSessionWriter
	// recentTabs holds the open project tabs the window used most recently, newest first.
	// It drives the Windows window title; closed and detached tabs are removed from it.
	recentTabs []*App
	// workspaceNumber is this window's stable number on Windows. It is allocated from a
	// session-local OS mutex shared by windows using the same user data directory.
	workspaceNumber        int
	workspaceNumberRelease func() error
	workspaceNumberErr     error
}

// Project tab metrics, as the earlier client drew them.
const (
	projectTabStripHeight = 36
	projectTabHeight      = 28
	projectTabMinWidth    = 120
	projectTabMaxWidth    = 360
	projectTabGap         = 6
	projectTabIcon        = 16
)

// newWindowSessions makes the sessions of the window whose first workbench is first.
func newWindowSessions(first *App, options Options) *windowSessions {
	options.OpenPath = ""
	options.OpenFile = ""
	options.Link = nil
	// The first workbench alone takes handed launches; a tab's workbench has no inbox.
	options.Launches = nil
	options.first = first
	dataDir := ""
	if options.Store != nil {
		dataDir = options.Store.Dir()
	}
	number, releaseNumber, numberErr := allocateWorkspaceNumber(dataDir)
	s := &windowSessions{
		list: []*App{first}, active: first, configs: map[*App]app.Config{}, options: options,
		meter:                  frameMeter{now: first.now},
		geometry:               newWindowGeometryState(first.settings),
		documentOnly:           first.documentOnly,
		newWindow:              first.newWindow,
		workspaceNumber:        number,
		workspaceNumberRelease: releaseNumber,
		workspaceNumberErr:     numberErr,
	}
	s.display = newDisplayRateReader()
	s.meter.reported = s.display.read != nil
	s.web.OnReady = func() {
		s.webReady = true
		s.active.invalidator.Invalidate()
	}
	return s
}

// config is the window's configuration. It takes the window's settings from the first
// workbench. Painting, typing, the pointer and the wheel go to the active workbench. Waking,
// focus loss, fullscreen and closing go to every workbench. The frame meter times each callback
// that runs the workbench's code.
func (s *windowSessions) config() app.Config {
	window := s.of(s.list[0])
	shown := func() app.Config { return s.of(s.active) }
	meter := &s.meter
	window.WindowControls = func() app.WindowControlsStyle { return shown().WindowControls() }
	window.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		meter.beginPaint()
		defer meter.endPaint(canvas)
		s.active.sampleDisplayRate(meter.clock())
		shown().Paint(canvas, size)
	}
	window.TextInput = func(context app.TextInputContext) *app.TextInput {
		if input := shown().TextInput; input != nil {
			return input(context)
		}
		return nil
	}
	window.OnPointer = func(event gfx.PointerEvent) gfx.EventResult {
		meter.begin(true)
		defer meter.end()
		active := s.active
		// Observe motion within a list row without replacing Viva's row hit,
		// which still owns selection, focus and the context menu.
		repaint := active.trackLogGraphPointer(event)
		result := s.of(active).OnPointer(event)
		result.Repaint = result.Repaint || repaint
		return result
	}
	window.OnKey = func(event gfx.KeyEvent) gfx.EventResult { return timedEvent(meter, shown().OnKey, event) }
	window.OnShortcut = func(event gfx.KeyEvent) gfx.EventResult {
		return timedEvent(meter, shown().OnShortcut, event)
	}
	window.OnModifierTap = func(event gfx.ModifierTapEvent) gfx.EventResult {
		return timedEvent(meter, shown().OnModifierTap, event)
	}
	window.OnScroll = func(event gfx.ScrollEvent) gfx.EventResult {
		return timedEvent(meter, shown().OnScroll, event)
	}
	window.OnFileDrop = func(event gfx.FileDropEvent) gfx.EventResult {
		return timedEvent(meter, shown().OnFileDrop, event)
	}
	window.OnAccess = func(request app.AccessRequest) gfx.EventResult {
		return timedEvent(meter, shown().OnAccess, request)
	}
	window.OnWake = func() {
		s.logDroppedFrames(false)
		meter.begin(false)
		defer meter.end()
		// A retired workbench still finishes work it began, such as stopping a debug session.
		for _, a := range s.everyOne() {
			a.drain()
		}
	}
	window.OnFocusLost = func() gfx.EventResult {
		meter.begin(true)
		defer meter.end()
		var result gfx.EventResult
		for _, a := range s.list {
			// Another window holds the keyboard: every list greys the row it keeps selected
			// until this window is activated again.
			a.windowInactive = true
			a.markdownEditing = nil
			a.applySelectionFocus()
			if lost := s.of(a).OnFocusLost; lost != nil {
				if answer := lost(); a == s.active {
					result = answer
				}
			}
			if a == s.active {
				result.Repaint = true
			}
		}
		return result
	}
	// OnActivate brings the selection color back when this window gets the keyboard again.
	window.OnActivate = func() {
		meter.begin(true)
		defer meter.end()
		for _, a := range s.list {
			if !a.windowInactive {
				continue
			}
			a.windowInactive = false
			a.applySelectionFocus()
			a.invalidator.Invalidate()
		}
		// An automatic update check that came due while the window was in the background
		// runs now.
		if s.active != nil {
			s.active.refreshRecent()
			s.active.resumeUpdateCheck()
			s.active.resumePluginAutoUpdates()
			// A file change no watch reported reaches the Changes of the Commit tool window.
			s.active.resumeGitObservation()
		}
		// A background fetch that came due while the window was in the background runs now.
		for _, a := range s.list {
			a.resumeAutoFetch()
		}
	}
	window.OnFrameChange = func(frame gfx.Rect) {
		meter.begin(true)
		defer meter.end()
		s.geometry.framed(frame)
		s.display.moved = true
	}
	window.OnMaximize = func(maximized bool) {
		meter.begin(true)
		defer meter.end()
		s.geometry.setMaximized(maximized)
		s.display.moved = true
	}
	window.OnFullscreen = func(fullscreen bool) {
		meter.begin(true)
		defer meter.end()
		s.display.moved = true
		for _, a := range s.list {
			a.fullscreen = fullscreen
		}
	}
	window.OnCloseRequest = func(allow func()) {
		meter.begin(true)
		defer meter.end()
		s.closeAll(allow)
	}
	window.OnClosed = func() {
		if !s.closing {
			s.saveWorkspaceSession()
		}
		s.saveWindowGeometry()
		for _, a := range s.list {
			if closed := s.of(a).OnClosed; closed != nil {
				closed()
			}
		}
		if err := s.releaseWorkspaceNumber(); err != nil {
			s.list[0].backgroundFailed("workspace_number_release", err)
		}
		s.logDroppedFrames(true)
		if logs := s.list[0].logs; logs != nil {
			logs.Close()
		}
		s.list[0].pluginWindows.Close()
	}
	return window
}

// timedEvent gives event to handle, which may be nil, timed by meter as an event of the window.
func timedEvent[E any](meter *frameMeter, handle func(E) gfx.EventResult, event E) gfx.EventResult {
	meter.begin(true)
	defer meter.end()
	if handle == nil {
		return gfx.EventResult{}
	}
	return handle(event)
}

// of is the page configuration of workbench a.
func (s *windowSessions) of(a *App) app.Config {
	config, ok := s.configs[a]
	if !ok {
		config = a.sessionConfig()
		s.configs[a] = config
	}
	return config
}

// everyOne is every workbench the window made, open or retired.
func (s *windowSessions) everyOne() []*App {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append(append([]*App(nil), s.list...), s.retired...)
}

// showing is the workbench whose project is the folder at path, or nil.
func (s *windowSessions) showing(path string) *App {
	if s == nil {
		return nil
	}
	for _, a := range s.list {
		// An editor-only tab's root is only the folder of its file, not a project open there.
		if a.project != nil && !a.project.standalone && sameProjectRoot(path, a.project.root) {
			return a
		}
	}
	return nil
}

// opening finds a local project tab still reading, asking for or saving trust.
// Keep it separate from showing: callers of showing can use the project immediately.
func (s *windowSessions) opening(path string) *App {
	if s == nil {
		return nil
	}
	for _, tab := range s.list {
		if tab.openingRoot != "" && sameProjectRoot(path, tab.openingRoot) {
			return tab
		}
	}
	return nil
}

// activate shows workbench a. The workbench left behind saves its changed files, as it would
// when the window lost focus.
func (s *windowSessions) activate(a *App) {
	left := s.active
	if left == a {
		return
	}
	s.active = a
	s.noteProjectUsed(a)
	left.markdownEditing = nil
	left.clearFileGitMenu()
	left.clearFileVcsMenu()
	// The old workbench no longer receives a declaration, but still drains
	// its terminal streams on each wake.
	if p := left.project; p != nil {
		for _, t := range p.terms.list {
			if t.declared {
				t.declared = false
				_ = t.view.Hide()
			}
		}
	}
	left.endProcessViews()
	if lost := s.of(left).OnFocusLost; lost != nil {
		lost()
	}
	// The window takes the title of the project it shows at the next paint.
	a.shownTitle = ""
	a.drainSettings()
	a.invalidator.Invalidate()
	if !s.closing {
		s.saveWorkspaceSession()
	}
}

// openTab opens path in a new workbench of the window, in a tab after the others, and shows it.
func (s *windowSessions) openTab(path string) { s.openTabWith(path, nil) }

// initAutoFetchChoices seeds a newly created tab's auto-fetch interval choices from another tab
// in the window, or loads them from Core if none have been loaded yet.
func (s *windowSessions) initAutoFetchChoices(a *App) {
	for _, tab := range s.list {
		if len(tab.autoFetchChoices.Choices) > 0 {
			a.autoFetchChoices = tab.autoFetchChoices
			return
		}
	}
	a.loadAutoFetchChoices()
}

// initBranchProtectionDefaults seeds a newly created tab's default branch protection rules from
// another tab in the window, or loads them from Core if none have been loaded yet.
func (s *windowSessions) initBranchProtectionDefaults(a *App) {
	for _, tab := range s.list {
		if len(tab.branchProtectionDefaults) > 0 {
			a.branchProtectionDefaults = slices.Clone(tab.branchProtectionDefaults)
			return
		}
	}
	a.loadBranchProtectionDefaults()
}

// openTabWith opens path in a new tab as openTab does; prepare, when not nil, runs on the new
// workbench before its project opens, so what it sets is there when the project is.
func (s *windowSessions) openTabWith(path string, prepare func(*App)) {
	a := New(s.options)
	s.mu.Lock()
	s.list = append(s.list, a)
	s.mu.Unlock()
	s.activate(a)
	s.initAutoFetchChoices(a)
	s.initBranchProtectionDefaults(a)
	a.reloadPluginLanguages()
	if prepare != nil {
		prepare(a)
	}
	a.openProjectHere(path)
}

// openRemoteTab opens the remote workspace target in a new workbench of the window, in a tab after
// the others, and shows it. from is the workbench whose Remote Development window connected it:
// every tab shares the kernel, so the new tab takes over the session from opened, and what tests
// replaced in from.
func (s *windowSessions) openRemoteTab(from *App, target remoteTarget) {
	a := New(s.options)
	a.remoteBundle, a.remoteAnchor, a.remoteAfter = from.remoteBundle, from.remoteAnchor, from.remoteAfter
	a.remoteSecretStore = from.remoteSecretStore
	s.mu.Lock()
	s.list = append(s.list, a)
	s.mu.Unlock()
	s.activate(a)
	s.initAutoFetchChoices(a)
	s.initBranchProtectionDefaults(a)
	a.reloadPluginLanguages()
	a.openRemoteProject(target)
}

// leave takes workbench a out of the strip once its project has closed, when the window has
// other tabs. The tab beside it is then shown. The last workbench stays and shows the welcome
// screen.
func (s *windowSessions) leave(a *App) {
	if s == nil {
		return
	}
	s.finishPluginOpen(a, false)
	s.mu.Lock()
	if len(s.list) < 2 {
		s.mu.Unlock()
		return
	}
	at := -1
	for i, open := range s.list {
		if open == a {
			at = i
		}
	}
	if at < 0 {
		s.mu.Unlock()
		return
	}
	s.list = append(s.list[:at:at], s.list[at+1:]...)
	s.retired = append(s.retired, a)
	var activateFallback *App
	if s.active == a {
		activateFallback = s.list[min(at, len(s.list)-1)]
	}
	// The removed workbench is no longer an open project of the window.
	s.forgetProjectLocked(a)
	s.mu.Unlock()
	if activateFallback != nil {
		s.activate(activateFallback)
	}
	a.unsubscribeSettings()
	a.stopWatchingDiagnostics()
	a.stopLSPLog()
	a.closeClone()
	a.closeNewProject()
	a.closeSettingsWindow()
	if a.root != nil {
		a.root.Close()
	}
	delete(s.configs, a)
}

// noteProjectOpened records a project opened in tab a. The shown tab becomes the most recently
// used project; a project opened in a restored background tab joins the end until the user
// visits it.
func (s *windowSessions) noteProjectOpened(a *App) {
	if s == nil || a == nil || a.project == nil {
		return
	}
	s.finishPluginOpen(a, true)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == a {
		s.recentTabs = moveToFront(s.recentTabs, a)
		return
	}
	for _, recent := range s.recentTabs {
		if recent == a {
			return
		}
	}
	s.recentTabs = append(s.recentTabs, a)
}

// noteProjectUsed records a tab activation: its project becomes the window's most recently used
// project and moves to the front of the Windows window title.
func (s *windowSessions) noteProjectUsed(a *App) {
	if s == nil || a == nil || a.project == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recentTabs = moveToFront(s.recentTabs, a)
}

// forgetProject removes a closed project from the window's recent-project order.
func (s *windowSessions) forgetProject(a *App) {
	if s == nil || a == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgetProjectLocked(a)
}

func (s *windowSessions) forgetProjectLocked(a *App) {
	for i, recent := range s.recentTabs {
		if recent == a {
			s.recentTabs = append(s.recentTabs[:i:i], s.recentTabs[i+1:]...)
			return
		}
	}
}

func moveToFront(list []*App, target *App) []*App {
	for i, item := range list {
		if item == target {
			if i == 0 {
				return list
			}
			copy(list[1:i+1], list[0:i])
			list[0] = target
			return list
		}
	}
	return append([]*App{target}, list...)
}

// recentProjectTabs fills buf with the window's open non-standalone project tabs, most recently
// used first, and returns that slice. Projects opened before this window began tracking them,
// or restored concurrently, are included after the recorded order in strip order so no open
// project is missed. buf is caller-owned so reading the title allocates nothing.
func (s *windowSessions) recentProjectTabs(buf []*App) []*App {
	if s == nil || len(buf) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	add := func(tab *App) bool {
		if tab == nil || tab.project == nil || tab.project.standalone {
			return true
		}
		for _, listed := range s.list {
			if listed == tab {
				for _, seen := range buf[:n] {
					if seen == tab {
						return true
					}
				}
				buf[n] = tab
				n++
				return n < len(buf)
			}
		}
		return true
	}
	for _, tab := range s.recentTabs {
		if !add(tab) {
			return buf[:n]
		}
	}
	for _, tab := range s.list {
		if !add(tab) {
			break
		}
	}
	return buf[:n]
}

// releaseWorkspaceNumber frees the window's stable number. It is idempotent because both
// OnClosed and Run's shutdown path may reach it.
func (s *windowSessions) releaseWorkspaceNumber() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	release := s.workspaceNumberRelease
	s.workspaceNumberRelease = nil
	s.mu.Unlock()
	if release == nil {
		return nil
	}
	return release()
}

// closeAll closes the project of every tab before the window closes or the application quits.
// It closes them one at a time, starting with the one shown. Each tab is shown while it closes,
// so its save failures and its question about running processes are on screen. A tab whose
// closing is refused keeps the window open.
func (s *windowSessions) closeAll(allow func()) {
	s.closeAllWithCancel(allow, nil)
}

// closeAllWithCancel is closeAll, and calls cancelled instead of allow when the user keeps a
// project from closing: the window stays open and allow does not run.
func (s *windowSessions) closeAllWithCancel(allow, cancelled func()) {
	if !s.closing {
		s.saveWorkspaceSession()
		s.closing = true
	}
	keep := func() {
		s.closing = false
		s.saveWorkspaceSession()
		if cancelled != nil {
			cancelled()
		}
	}
	a := s.active
	a.requestCloseProjectWithCancel(func() {
		if len(s.list) < 2 {
			// Closing the settings window can itself enqueue its final size.
			a.closeSettingsWindow()
			s.saveWindowGeometry()
			s.workspaceSession.flush(a, settingsFlushTimeout, func() {
				a.flushSettings(settingsFlushTimeout, allow)
			})
			return
		}
		s.leave(a)
		s.closeAllWithCancel(allow, cancelled)
	}, keep)
}

// visibleTabCount returns the number of workbenches in the window that currently
// have an open project (or standalone document session) to show in the tab strip.
func (s *windowSessions) visibleTabCount() int {
	if s == nil {
		return 0
	}
	count := 0
	for _, tab := range s.list {
		if tab.project != nil {
			count++
		}
	}
	return count
}

// stripHeight is the height the strip of project tabs takes over the main column, with the gap
// under it. It is zero while the window has fewer than two visible project tabs.
func (s *windowSessions) stripHeight() float32 {
	if s == nil || len(s.list) < 2 || s.visibleTabCount() < 2 {
		return 0
	}
	return projectTabStripHeight + shellSplitter
}

// projectTabs declares the strip of project tabs while the window has more than one visible project.
func (a *App) projectTabs() {
	s := a.sessions
	visible := s.visibleTabCount()
	if visible < 2 {
		return
	}
	ui.Part("projecttabs")
	ui.Column().FillWidth().Height(projectTabStripHeight + shellSplitter).Shrink(0).Children(func() {
		ui.Row().FillWidth().Height(projectTabStripHeight).Shrink(0).Items(ui.Center).Gap(projectTabGap).PadX(projectTabGap).
			Background(a.colors.Panel).Clip().Children(func() {
			pos := 0
			for i, tab := range s.list {
				if tab.project == nil {
					continue
				}
				a.projectTab(tab, i, pos, visible)
				pos++
			}
		})
	})
}

// projectTab declares the tab of workbench tab: the folder, the project's name and the file its
// focused group shows, and the button that closes the project. The tab of a hidden workbench
// shows it, and closing it shows it first so its questions are on screen.
func (a *App) projectTab(tab *App, slot, pos, size int) {
	p := tab.project
	if p == nil {
		return
	}
	shown := tab == a.sessions.active
	key := p.root
	if p.standalone {
		// An editor-only tab's root is only the folder of its file, which a project tab or
		// another editor-only tab can share; its place in the strip is its own.
		key = "document:" + strconv.Itoa(slot)
	}
	ui.Key(key)
	chip := ui.Row().Height(projectTabHeight).MinWidth(projectTabMinWidth).MaxWidth(projectTabMaxWidth).Shrink(0).
		Items(ui.Center).Gap(7).PadSides(0, 3, 0, 12).Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), p.name, gfx.HitOptions{
			Role: gfx.RoleTab, Cursor: gfx.PointerCursorHand, Selected: shown,
			PosInSet: int32(pos + 1), SetSize: int32(size),
		}).
		Pressed(ui.Look{}.Background(a.colors.Active))
	if shown {
		chip = chip.Background(a.colors.Active)
	} else {
		chip = chip.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	var closeButton ui.Box
	chip.Children(func() {
		ui.Icon(icons.Folder).Size(projectTabIcon, projectTabIcon).Shrink(0).Color(a.colors.Subtle)
		name := ui.Text(p.name).Ellipsis().Shrink(0)
		if shown {
			name.Color(a.colors.Text)
		} else {
			name.Color(a.colors.Subtle).StateFrom(chip).Hover(ui.Look{}.Color(a.colors.Text))
		}
		if d := p.selectedDocument(p.terms.bench.FocusedGroup); d != nil && d.path != "" {
			ui.Text("· " + filepath.Base(d.path)).Color(a.colors.Subtle).Ellipsis()
		}
		ui.Spacer()
		ui.Part("close")
		closeButton = ui.Row().Size(terminalCloseSize, terminalCloseSize).Shrink(0).Center().
			Radius(a.theme.Metrics.RadiusItem()).
			HitWith(ui.ID(), a.text.Title.CloseProject, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand}).
			Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
		closeButton.Children(func() {
			ui.Icon(icons.X).Size(terminalCloseIcon, terminalCloseIcon).Color(a.colors.Subtle).
				StateFrom(closeButton).Hover(ui.Look{}.Color(a.colors.Text))
		})
	})
	switch {
	case closeButton.Clicked():
		ui.After(func() {
			a.performed("workspace.tab.close", surfaceButton)
			a.sessions.activate(tab)
			// The tab closes as part of the action, whichever workbench shows the bar.
			tab.within(a.op, (*App).closeProject)
		})
	case chip.Clicked():
		ui.After(func() {
			a.performed("workspace.tab.show", surfaceButton)
			a.sessions.restoreActive = nil
			a.sessions.activate(tab)
		})
	}
}
