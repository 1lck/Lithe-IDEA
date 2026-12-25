package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
	"github.com/vivaui/viva/ui/messagescroller"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// ViewMode switches the main pane between the beautified chat stream and the
// raw VT100 terminal fallback view.
type ViewMode uint8

const (
	ViewChat ViewMode = iota
	ViewTerminal
)

// Options configures an App.
type Options struct {
	Backend core.Backend // defaults to NewDemoStore() when nil
	Mode    theme.Mode   // defaults to theme.ModeLight
	Width   int          // defaults to 1240
	Height  int          // defaults to 780
	Title   string       // defaults to "alma-herdr"
	// Host is the editor the views are part of. Without one, Config is a window of
	// the app's own that has the parts of an editor the views need.
	Host Host
	// Workspace is the folder whose conversations are listed first.
	Workspace string
}

// promptUIState tracks interactive PromptBanner state for one session.
type promptUIState struct {
	promptSig       string
	kbIndex         int
	kbSet           bool
	moved           bool // the arrow keys were used on this dialog
	checks          map[int]bool
	editingIndex    int // -1 when not editing a free-text option
	freeText        string
	commandExpanded bool
	showTerminal    bool
}

// paneState holds per-session view state (scroll position, expanded groups/tools,
// markdown layout caches, draft text, and terminal handlers).
type paneState struct {
	scroller        messagescroller.State
	scrollToEnd     bool    // keep the newest message in view; off once the reader scrolls away
	settleFrames    int     // paints left until the layout of new content is known
	revealY         float32 // offset that puts a just unfolded row at the top; 0 for none
	anchorHeight    float32 // content height before older messages were put above it
	chatLimit       int
	expandedSteps   map[string]bool
	expandedTools   map[string]bool
	expandedThinks  map[string]bool
	expandedMates   map[string]bool
	markdownCache   map[string]*uimarkdown.State
	prompt          promptUIState
	draft           string
	attachedFiles   []string
	compIndex       int
	compQuery       string
	compDismissed   string
	rowID           gfx.ID
	archID          gfx.ID
	delID           gfx.ID
	termHandlers    ui.Handlers
	termBound       bool
	termSessionID   string
	lastMessageSeen string
	termCols        int
	termRows        int
	termPan         float32 // how far a terminal wider than its panel is scrolled
	termPanned      bool    // by the user, so it does not follow the cursor
}

func newPaneState(sessionID string) *paneState {
	ps := &paneState{
		chatLimit:      80,
		scrollToEnd:    true,
		expandedSteps:  make(map[string]bool),
		expandedTools:  make(map[string]bool),
		expandedThinks: make(map[string]bool),
		expandedMates:  make(map[string]bool),
		markdownCache:  make(map[string]*uimarkdown.State),
		prompt:         promptUIState{editingIndex: -1, checks: make(map[int]bool)},
		termSessionID:  sessionID,
	}
	ps.scroller.OnScroll = func(offset float32) {
		ps.scroller.Offset = offset
		ps.scrollToEnd = offset >= ps.scroller.ContentHeight()-ps.scroller.ViewportHeight()-4
	}
	return ps
}

// App is what the views share: which conversation is open, and for each one its
// draft, scroll position and unfolded rows. The history and the chat may be in
// one window or in two; both run on the same thread.
type App struct {
	backend core.Backend
	opts    Options
	host    Host
	shell   *shell // the host of the app's own window; nil in an editor

	mode      theme.Mode
	palette   theme.Palette
	vivaTheme gfx.Theme

	place     Place   // where the one chat is, or was last
	chatWidth float32 // of the chat as it is painted

	selectedWorkspace string // "" means All
	activeSessionID   string
	viewMode          ViewMode

	// Collapsible sidebar section flags
	needsFolded    bool
	workingFolded  bool
	settledFolded  bool
	archivedFolded bool

	// Sidebar session management & launch error state
	confirmDeleteID string
	launchErr       *launchFailure

	// Popover/menu open flags
	launcherOpen  bool
	permMenuOpen  bool
	modelMenuOpen bool
	themeMenuOpen bool

	// Lightweight transient status feedback
	toastText string
	toastAt   time.Time

	panes    map[string]*paneState
	fieldID  gfx.ID
	chatPage *ui.Page // of the window the chat is in

	mu    sync.Mutex
	wakes []*app.Invalidator // one for each window the views are in
	unsub func()
}

// New constructs an App wired to opts.Backend (or NewDemoStore() if nil).
func New(opts Options) *App {
	if opts.Backend == nil {
		opts.Backend = NewDemoStore()
	}
	if opts.Mode == "" {
		opts.Mode = theme.ModeLight
	}
	if opts.Width <= 0 {
		opts.Width = 1240
	}
	if opts.Height <= 0 {
		opts.Height = 780
	}
	if opts.Title == "" {
		opts.Title = "alma-herdr"
	}

	a := &App{
		backend:        opts.Backend,
		opts:           opts,
		mode:           opts.Mode,
		panes:          make(map[string]*paneState),
		host:           opts.Host,
		archivedFolded: true,
	}
	if a.host == nil {
		a.shell = &shell{app: a, historyOpen: true, chatOpen: true}
		a.host = a.shell
	}
	a.selectWorkspaceFolder(opts.Workspace)
	a.SetPalette(theme.ForMode(opts.Mode))

	// Pick initial active session: first NeedsAttention session, else first session.
	sessions := a.listedSessions()
	for _, s := range sessions {
		if s.NeedsAttention() {
			a.activeSessionID = s.ID
			break
		}
	}
	if a.activeSessionID == "" && len(sessions) > 0 {
		a.activeSessionID = sessions[0].ID
	}

	a.unsub = a.backend.Subscribe(func(core.SnapshotEvent) { a.wake() })
	return a
}

// wake asks for another paint of every window. Any goroutine may call it.
func (a *App) wake() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, w := range a.wakes {
		w.Invalidate()
	}
}

// Close detaches backend subscriptions.
func (a *App) Close() {
	if a.unsub != nil {
		a.unsub()
		a.unsub = nil
	}
}

// Backend returns the underlying core.Backend.
func (a *App) Backend() core.Backend { return a.backend }

// Mode returns the current theme mode (Light / Dark / SoftDark).
func (a *App) Mode() theme.Mode { return a.mode }

// SetMode switches the active theme palette and updates the bound Viva theme.
func (a *App) SetMode(mode theme.Mode) {
	a.mode = mode
	a.SetPalette(theme.ForMode(mode))
}

// SetPalette dresses the views in p, such as the theme of the editor around them.
func (a *App) SetPalette(p theme.Palette) {
	a.palette = p
	a.vivaTheme = p.Theme()
	a.backend.SetTerminalColors(p.Terminal.Colors())
	a.wake()
}

// Palette returns the active Herdr/Magpie design palette.
func (a *App) Palette() theme.Palette { return a.palette }

// ActiveSessionID returns the currently selected session ID.
func (a *App) ActiveSessionID() string { return a.activeSessionID }

// SelectSession activates the given session ID.
func (a *App) SelectSession(id string) {
	if id == "" {
		return
	}
	a.activeSessionID = id
	a.permMenuOpen = false
	a.modelMenuOpen = false
	a.wake()
}

// ViewMode returns whether Chat or Terminal view is active.
func (a *App) ViewMode() ViewMode { return a.viewMode }

// SetViewMode switches between ViewChat and ViewTerminal.
func (a *App) SetViewMode(mode ViewMode) {
	a.viewMode = mode
}

// SelectedWorkspace returns the active workspace filter ID ("" = All).
func (a *App) SelectedWorkspace() string { return a.selectedWorkspace }

// SetSelectedWorkspace filters sidebar sessions to workspaceID ("" = All).
func (a *App) SetSelectedWorkspace(workspaceID string) {
	a.selectedWorkspace = workspaceID
}

// ExpandStepGroup programmatically expands or collapses a StepsGroup by first item ID.
func (a *App) ExpandStepGroup(sessionID, firstItemID string, open bool) {
	ps := a.pane(sessionID)
	ps.expandedSteps[firstItemID] = open
}

// ExpandToolCall programmatically expands or collapses a tool row by tool ID.
func (a *App) ExpandToolCall(sessionID, toolID string, open bool) {
	ps := a.pane(sessionID)
	ps.expandedTools[toolID] = open
}

func (a *App) pane(sessionID string) *paneState {
	ps := a.panes[sessionID]
	if ps == nil {
		ps = newPaneState(sessionID)
		a.panes[sessionID] = ps
	}
	return ps
}

// toastFor is how long a notice stays beside the composer.
const toastFor = 7 * time.Second

func (a *App) showNotice(msg string) {
	a.toastText = msg
	a.toastAt = time.Now()
	time.AfterFunc(toastFor+50*time.Millisecond, a.wake)
}

// report shows err, if there is one, and tells whether there was none.
func (a *App) report(err error) bool {
	if err == nil {
		return true
	}
	msg := err.Error()
	a.showNotice(strings.ToUpper(msg[:1]) + msg[1:])
	return false
}

func (a *App) activeSession() (core.Session, bool) {
	if a.activeSessionID != "" {
		if s, ok := a.backend.Session(a.activeSessionID); ok {
			return s, true
		}
	}
	sessions := a.listedSessions()
	if len(sessions) == 0 {
		return core.Session{}, false
	}
	a.activeSessionID = sessions[0].ID
	return sessions[0], true
}

func (a *App) workspaceLabel(wsID string) string {
	for _, ws := range a.backend.Workspaces() {
		if ws.ID == wsID {
			return ws.Title()
		}
	}
	return ""
}

// handleGlobalScroll routes wheel events inside the chat stream to messagescroller.State.
func (a *App) handleGlobalScroll(ev gfx.ScrollEvent) gfx.EventResult {
	if a.viewMode != ViewChat {
		return gfx.EventResult{}
	}
	sess, ok := a.activeSession()
	if !ok {
		return gfx.EventResult{}
	}
	ps := a.pane(sess.ID)
	if ps.scroller.Contains(ev.X, ev.Y) {
		return ps.scroller.Wheel(ev)
	}
	return gfx.EventResult{}
}

func (a *App) renderEmptyMain(p theme.Palette) {
	ui.Column().Fill().Center().Gap(10).Pad(32).Children(func() {
		ui.Text("No active agent sessions").
			FontSize(theme.FontProse).
			Weight(gfx.WeightMedium).
			Color(p.Foreground)
		ui.Text("Launch Claude, Codex, Antigravity, pi, or omp from the sidebar.").
			FontSize(theme.FontBody).
			Color(p.MutedForeground)
		if a.toastText != "" && time.Since(a.toastAt) < toastFor {
			ui.Text(a.toastText).FontSize(theme.FontMeta).Color(p.Destructive)
		}
	})
}

type historyStore interface {
	ArchivedSessions() []core.Session
	SetArchived(id string, archive bool) error
	DeleteSession(id string) error
}

type launchFailure struct {
	agent  core.AgentKind
	title  string
	detail string
}

func formatLaunchFailure(agent core.AgentKind, err error) *launchFailure {
	raw := strings.TrimSpace(err.Error())
	lower := strings.ToLower(raw)
	if errors.Is(err, os.ErrNotExist) ||
		strings.Contains(lower, "no such file or directory") ||
		strings.Contains(lower, "executable file not found") ||
		strings.Contains(lower, "enoent") ||
		strings.Contains(lower, "not found") {
		return &launchFailure{
			agent:  agent,
			title:  fmt.Sprintf("%s CLI not found", agent.DisplayName()),
			detail: fmt.Sprintf("Command %q is not installed or not in PATH. Install it and retry, or choose another CLI.", agent.Command()),
		}
	}
	return &launchFailure{
		agent:  agent,
		title:  fmt.Sprintf("Could not start %s", agent.DisplayName()),
		detail: raw,
	}
}

func (a *App) archivedSessions() []core.Session {
	store, ok := a.backend.(historyStore)
	if !ok {
		return nil
	}
	all := store.ArchivedSessions()
	if a.selectedWorkspace == "" {
		return all
	}
	out := make([]core.Session, 0, len(all))
	for _, s := range all {
		if s.WorkspaceID == a.selectedWorkspace {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) archiveSession(id string, archive bool) {
	store, ok := a.backend.(historyStore)
	if !ok {
		return
	}
	if err := store.SetArchived(id, archive); err != nil {
		a.report(err)
		return
	}
	if a.confirmDeleteID == id {
		a.confirmDeleteID = ""
	}
	if archive && a.activeSessionID == id {
		a.activeSessionID = ""
		if sessions := a.listedSessions(); len(sessions) > 0 {
			a.activeSessionID = sessions[0].ID
		}
	} else if !archive {
		a.activeSessionID = id
	}
	a.wake()
}

func (a *App) deleteSession(id string) {
	store, ok := a.backend.(historyStore)
	if !ok {
		return
	}
	if err := store.DeleteSession(id); err != nil {
		a.report(err)
		return
	}
	a.confirmDeleteID = ""
	if a.activeSessionID == id {
		a.activeSessionID = ""
		if sessions := a.listedSessions(); len(sessions) > 0 {
			a.activeSessionID = sessions[0].ID
		}
	}
	a.wake()
}

func (a *App) launchSession(agent core.AgentKind) {
	wsID := a.selectedWorkspace
	if wsID == "" {
		if sess, ok := a.activeSession(); ok {
			wsID = sess.WorkspaceID
		} else if workspaces := a.backend.Workspaces(); len(workspaces) > 0 {
			wsID = workspaces[0].ID
		}
	}
	sess, err := a.backend.CreateSession(context.Background(), core.LaunchSpec{
		Agent:       agent,
		WorkspaceID: wsID,
		Cwd:         a.opts.Workspace,
	})
	a.launcherOpen = false
	if err != nil {
		a.launchErr = formatLaunchFailure(agent, err)
		a.wake()
		return
	}
	a.launchErr = nil
	a.viewMode = ViewChat
	a.openSession(sess.ID)
}

// formatShortTime renders a calm tabular sidebar timestamp ("10:33 PM", "Yesterday", "Apr 12").
func formatShortTime(t time.Time, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	tl := t.Local()
	nl := now.Local()
	y1, m1, d1 := tl.Date()
	y2, m2, d2 := nl.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return tl.Format("3:04 PM")
	}
	yest := nl.AddDate(0, 0, -1)
	if yy, ym, yd := yest.Date(); y1 == yy && m1 == ym && d1 == yd {
		return "Yesterday"
	}
	return tl.Format("Jan 2")
}

// cleanSingleLine collapses newlines and excess spaces for compact single-line previews.
func cleanSingleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
