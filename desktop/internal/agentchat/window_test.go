package agentchat

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// window is the Host the tests show conversations in: a window as wide and tall as a workbench,
// with the Agent tool window at its right, a panel standing for the project tree at its left, and
// one group of editor tabs, which holds files and conversations, between them. What the
// conversations ask of the rest of a workbench is kept for the test to read. It runs no Git, no
// plugin and no terminal; the comparisons and file searches are Core's.
type window struct {
	chat *Chat
	// kernel answers for the workspace: files, comparisons, URIs.
	kernel *core.Client
	root   *ui.Page
	wakes  *app.Invalidator
	lang   i18n.Language
	theme  gfx.Theme
	look   Look

	project   *Project
	workspace *workspace
	close     context.CancelFunc

	// toolOpen says the Agent tool window shows, toolWidth is the width the user gave it and
	// toolShown the one it has; treeOpen says the panel at the left does.
	toolOpen, treeOpen   bool
	toolWidth, toolShown float32

	// tabs are the editor's tabs in their order: a conversation by its tab number, a file by its
	// path. shown is the selected one.
	tabs  []tab
	shown tab

	op Operation
	// performed are the actions recorded, oldest first.
	performed []string
	// failures and rejections are what operations and background work ran into, by operation.
	failures, rejections []string
	// notices are the notifications told, latest first.
	notices []Notice

	// alerts and idle are the user's settings, others the conversations of the window's other
	// project tabs, and backends what starts the plugins' backends.
	alerts   Alerts
	idle     time.Duration
	others   []*Chat
	backends Backends
	// tool resolves an agent's CLI; without it none is installed.
	tool func(ctx context.Context, root, pluginID, tool string) (Tool, error)
	// writable says a file is open that code can be inserted into, and inserted is that code.
	writable bool
	inserted []string
	// worktrees are the worktrees of the project's repository, and sizes the sizes kept.
	worktrees []string
	sizes     map[string]float32
	// The rest of a workbench the conversations led to.
	urls      []string
	programs  []Program
	diffs     []Diff
	changes   []core.GitChange
	settings  []SettingsPage
	plugins   []string
	resumed   []aiwindow.Resume
	recovered []agents.CLIRecovery
	aiOpened  int

	mu      sync.Mutex
	pending []func()
	running int
	// idleness is closed while nothing runs.
	idleness chan struct{}
}

var _ Host = (*window)(nil)

// tab is an editor tab: a conversation's, by its tab number, or a file's.
type tab struct {
	agent int
	path  string
	line  int
}

// workspace is what the window knows of its project.
type workspace struct {
	unsafe     bool
	repository string
	branch     string
	changes    []core.GitChange
}

func (w *workspace) SafeMode() bool            { return w.unsafe }
func (w *workspace) Repository() string        { return w.repository }
func (w *workspace) Branch() string            { return w.branch }
func (w *workspace) Changes() []core.GitChange { return w.changes }

// The sizes of a workbench around its editor and tool windows.
const (
	windowTitleHeight  = 40
	windowStatusHeight = 24
	windowStripeWidth  = 40
	windowTreeWidth    = 360
	windowToolWidth    = 320
	windowPanelMin     = 160
	windowEditorMin    = 240
	windowHeaderHeight = 41
	windowStripHeight  = 32
	windowToolButton   = 24
	windowRadius       = 10
)

func newWindow(lang i18n.Language, dark bool) *window {
	w := &window{
		kernel: core.NewClient(), wakes: new(app.Invalidator), lang: lang,
		treeOpen: true, toolWidth: windowToolWidth, toolShown: windowToolWidth,
		alerts: AlertsIndicators, idle: 15 * time.Minute, sizes: map[string]float32{}, idleness: make(chan struct{}),
	}
	close(w.idleness)
	w.setDark(dark)
	return w
}

// newChat is a chat of a window that is not drawn.
func newChat() *Chat {
	w := newWindow(i18n.English, true)
	w.chat = &Chat{host: w}
	return w.chat
}

// setDark gives the window the look of Lithe's dark or light theme.
func (w *window) setDark(dark bool) {
	p := Palette{
		Panel: gfx.RGB24(0xFFFFFF), Editor: gfx.RGB24(0xFFFFFF), Line: gfx.RGB24(0xEBECF0),
		Hover: gfx.RGB24(0xEBECF0), Active: gfx.RGB24(0xDFE1E5), Selection: gfx.RGB24(0xD5E1FF),
		Text: gfx.RGB24(0x1E1F22), Subtle: gfx.RGB24(0x6C707E), Accent: gfx.RGB24(0x3574F0),
		Success: gfx.RGB24(0x208A3C), Warning: gfx.RGB24(0xC27D04),
	}
	theme := gfx.LightTheme()
	border, input := gfx.RGB24(0xDFE1E5), gfx.RGB24(0xC9CCD6)
	if dark {
		p = Palette{
			Dark: true, Panel: gfx.RGB24(0x191A1C), Editor: gfx.RGB24(0x191A1C), Line: gfx.RGB24(0x2E3036),
			Hover: gfx.RGB24(0x393B40), Active: gfx.RGB24(0x43454A), Selection: gfx.RGB24(0x2E436E),
			Text: gfx.RGB24(0xDFE1E5), Subtle: gfx.RGB24(0x868A91), Accent: gfx.RGB24(0x548AF7),
			Success: gfx.RGB24(0x5FB865), Warning: gfx.RGB24(0xE0A33B),
		}
		theme = gfx.DarkTheme()
		theme.Popover = gfx.RGB24(0x28292C)
		border, input = gfx.RGB24(0x393B40), gfx.RGB24(0x4E5157)
	}
	theme.Background, theme.Foreground = p.Editor, p.Text
	theme.Card, theme.CardForeground, theme.PopoverForeground = p.Panel, p.Text, p.Text
	theme.MutedForeground, theme.Border, theme.Hover, theme.Input = p.Subtle, border, p.Hover, input
	theme.Primary, theme.PrimaryForeground = gfx.RGB24(0x3574F0), gfx.RGB24(0xFFFFFF)
	theme.Selection, theme.Accent, theme.Ring, theme.Success = p.Selection, p.Selection, p.Accent, p.Success
	theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	theme.Metrics.FontSizeS = 12
	theme.Transition.Duration = 0
	theme.Tooltip = uistyle.Tooltip(dark)
	w.theme = theme
	w.look = Look{Theme: theme, Colors: p, ToolButton: windowToolButton}
}

// open shows the folder root as the project, in place of the one before.
func (w *window) open(root string) {
	w.closeProject()
	ctx, cancel := context.WithCancel(context.Background())
	w.workspace, w.close = &workspace{}, cancel
	w.project = &Project{Root: root, Context: ctx, Workspace: w.workspace}
	w.wakes.Invalidate()
}

func (w *window) closeProject() {
	if w.project == nil {
		return
	}
	w.chat.CloseProject()
	w.close()
	w.project, w.tabs, w.shown = nil, nil, tab{}
}

// config is the configuration of the window. An action started in a callback ends with it, as a
// workbench has it.
func (w *window) config() app.Config {
	var tree gfx.Tree
	w.root = ui.NewPage(ui.PageConfig{
		View: w.view, Tree: &tree, Root: "window", Theme: &w.theme, Background: &w.look.Colors.Line,
		Invalidator: w.wakes, BarStyle: uistyle.Bars, EllipsisTooltips: true,
	})
	config := desktop.Configure(w.root, app.Config{
		Title: "Agents", Width: 1280, Height: 800, Tree: &tree, Invalidator: w.wakes, OnWake: w.drain,
	})
	key, shortcut, text, paint := config.OnKey, config.OnShortcut, config.TextInput, config.Paint
	pointer, scroll, drop := config.OnPointer, config.OnScroll, config.OnFileDrop
	config.OnKey = func(event gfx.KeyEvent) gfx.EventResult {
		defer w.endOperation()
		if result := w.chat.ComposerKey(event); result.Handled {
			return result
		}
		split, adopt, tracked := w.chat.InspectorSplitter(event.Target)
		var before float32
		if tracked {
			before = split.Pos
		}
		result := key(event)
		if tracked && split.Pos != before {
			w.sizes[InspectorSize] = *adopt()
		}
		return result
	}
	config.OnShortcut = func(event gfx.KeyEvent) gfx.EventResult {
		defer w.endOperation()
		if result := w.chat.ComposerKey(event); result.Handled {
			return result
		}
		return shortcut(event)
	}
	config.TextInput = func(context app.TextInputContext) *app.TextInput {
		return w.chat.ComposerInput(context.ID, text(context))
	}
	config.OnPointer = func(event gfx.PointerEvent) gfx.EventResult {
		defer w.endOperation()
		return pointer(event)
	}
	config.OnScroll = func(event gfx.ScrollEvent) gfx.EventResult {
		defer w.endOperation()
		return scroll(event)
	}
	if drop != nil {
		config.OnFileDrop = func(event gfx.FileDropEvent) gfx.EventResult {
			defer w.endOperation()
			return drop(event)
		}
	}
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		defer w.endOperation()
		w.chat.SetLook(w.look)
		paint(canvas, size)
		w.chat.EndFrame()
	}
	return config
}

// view declares the window.
func (w *window) view() {
	ui.Stack().Fill().Children(func() {
		// The tree gives way first, then the tool window, and the editor keeps its least width
		// while both are above theirs.
		room := ui.PageBounds().Width - 2*windowStripeWidth
		if w.toolOpen {
			room -= splitterWidth
		}
		tree := float32(0)
		if w.treeOpen {
			room -= splitterWidth
			keep := float32(windowEditorMin)
			if w.toolOpen {
				keep += windowPanelMin
			}
			tree = max(min(windowTreeWidth, room-keep), windowPanelMin)
		}
		if w.toolOpen {
			w.toolShown = max(min(w.toolWidth, room-windowEditorMin-tree), windowPanelMin)
		}
		ui.Row().Fill().PadSides(windowTitleHeight, windowStripeWidth, windowStatusHeight, windowStripeWidth).Children(func() {
			if w.treeOpen {
				ui.Column().Width(tree).Shrink(0)
				ui.Column().Width(splitterWidth).Shrink(0)
			}
			ui.Part("editor")
			ui.Column().Fill().Background(w.look.Colors.Editor).Radius(windowRadius).Clip().Children(w.editor)
			if w.toolOpen {
				ui.Column().Width(splitterWidth).Shrink(0)
				ui.Part("tool")
				ui.Column().Width(w.toolShown).Shrink(0).Background(w.look.Colors.Panel).Radius(windowRadius).Clip().
					EllipsisTooltipOn(ui.TooltipLeft).Children(w.toolWindow)
			}
		})
		if w.project != nil {
			w.chat.RemovalDialog(w.project)
		}
	})
}

// editor declares the strip of the editor's tabs and what the selected one shows.
func (w *window) editor() {
	if len(w.tabs) == 0 {
		return
	}
	ui.Row().FillWidth().Height(windowStripHeight).Shrink(0).Items(ui.Center).Gap(4).Background(w.look.Colors.Panel).Children(func() {
		for _, t := range w.tabs {
			title := filepath.Base(t.path)
			if conversation := w.chat.TabConversation(t.agent); conversation != nil {
				title = conversation.Title()
			}
			ui.Key(t.path + "#" + strconv.Itoa(t.agent))
			if ui.Button(title).Ghost().Clicked() {
				ui.After(func() { w.shown = t })
			}
		}
	})
	if conversation := w.chat.TabConversation(w.shown.agent); conversation != nil {
		ui.Column().Fill().Children(func() { w.chat.Body(w.project, conversation, true) })
	}
}

// toolWindow declares the header of the Agent tool window and what it shows.
func (w *window) toolWindow() {
	p := w.project
	header := float32(windowHeaderHeight - 1)
	if w.chat.WideHeader() {
		header = TabHeaderHeight
	}
	ui.Part("header")
	ui.Row().FillWidth().Height(header).Shrink(0).Items(ui.Center).Gap(8).PadSides(0, 8, 0, 12).
		HitWith(ui.ID(), i18n.Shared(w.lang, "desktop.panel.header"), gfx.HitOptions{SkipFocus: true}).Children(func() {
		if w.chat.SwitcherShown(p) {
			ui.Part("switcher")
			w.chat.Switcher(p, w.chat.SidebarConversation())
		} else {
			ui.Text(i18n.For(w.lang).Tools.Agents).Color(w.look.Colors.Text).Weight(gfx.WeightBold).Ellipsis()
		}
		ui.Spacer()
		if w.chat.HeaderShown(p) {
			w.chat.Actions(p)
		}
		hide := i18n.For(w.lang).Panel.Hide
		if ui.Button(hide).Icon(icons.Minus).IconOnly().Ghost().Size(windowToolButton, windowToolButton).Shrink(0).Tooltip(hide).Clicked() {
			ui.After(func() { w.setToolOpen(false) })
		}
	})
	if p != nil {
		ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Clip().Children(func() { w.chat.Panel(p) })
	}
}

// setToolOpen shows or hides the Agent tool window.
func (w *window) setToolOpen(open bool) {
	opened := open && !w.toolOpen
	w.toolOpen = open
	if opened {
		w.chat.ToolWindowOpened()
	}
	w.wakes.Invalidate()
}

// post runs apply on the window thread at the next wake.
func (w *window) post(apply func()) {
	w.mu.Lock()
	w.pending = append(w.pending, apply)
	w.mu.Unlock()
	w.wakes.Invalidate()
}

func (w *window) drain() {
	w.mu.Lock()
	pending := w.pending
	w.pending = nil
	w.mu.Unlock()
	for _, apply := range pending {
		w.Within(Operation{}, apply)
	}
	if len(pending) > 0 {
		w.Within(Operation{}, w.chat.SendReady)
	}
}

// wait returns once no background work runs, or ctx ends.
func (w *window) wait(ctx context.Context) error {
	w.mu.Lock()
	idle := w.idleness
	w.mu.Unlock()
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *window) endOperation() { w.op = Operation{} }

// file reports whether the file at path is open in the editor.
func (w *window) file(path string) bool {
	return slices.ContainsFunc(w.tabs, func(t tab) bool { return t.path == path })
}

func (w *window) Backends() Backends      { return w.backends }
func (w *window) Language() i18n.Language { return w.lang }
func (w *window) Invalidate()             { w.wakes.Invalidate() }

func (w *window) TextInput(id gfx.ID) *app.TextInput {
	return w.root.TextInput(app.TextInputContext{ID: id})
}

func (w *window) ChosenSize(key string, v *float32, dragging bool) {
	if saved, ok := w.sizes[key]; !ok {
		w.sizes[key] = *v
	} else if !dragging && saved != *v {
		w.sizes[key] = *v
	}
}

func (w *window) Background(parent context.Context, timeout time.Duration, work func(context.Context) func()) context.CancelFunc {
	op := w.op
	ctx, cancel := core.WithOrigin(parent, core.Origin{Operation: op.ID, Trigger: op.Trigger}), context.CancelFunc(func() {})
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	w.mu.Lock()
	if w.running == 0 {
		w.idleness = make(chan struct{})
	}
	w.running++
	w.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.running--; w.running == 0 {
				close(w.idleness)
			}
		}()
		if apply := work(ctx); apply != nil {
			w.post(func() { w.Within(op, apply) })
		}
	}()
	return cancel
}

func (w *window) Operation() Operation { return w.op }

func (w *window) Within(op Operation, apply func()) {
	previous := w.op
	w.op = op
	defer func() { w.op = previous }()
	apply()
}

func (w *window) Performed(action string, surface Surface) {
	w.op = Operation{ID: core.NewOperation(), Trigger: action}
	w.performed = append(w.performed, action)
}

func (w *window) OperationFailed(operation string, _ error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.failures = append(w.failures, operation)
}

func (w *window) OperationRejected(operation, _ string) {
	w.rejections = append(w.rejections, operation)
}

func (w *window) BackgroundFailed(operation string, err error) { w.OperationFailed(operation, err) }

func (w *window) BackgroundFailedIn(_ context.Context, operation string, err error) {
	w.OperationFailed(operation, err)
}

func (w *window) Notify(message string) {
	w.NotifyActions(Notice{Title: message, Kind: ui.ToastWarning})
}

func (w *window) NotifyError(message string) {
	w.NotifyActions(Notice{Title: message, Kind: ui.ToastError})
}

func (w *window) NotifyActions(notice Notice) { w.notices = slices.Insert(w.notices, 0, notice) }

func (w *window) Project() *Project { return w.project }

func (w *window) RefuseRemote(p *Project, _ string) bool { return p.Remote }

func (w *window) AskToTrust(_ *Project, proceed func()) {
	w.workspace.unsafe = false
	proceed()
}

func (w *window) ToolWindowOpen() bool     { return w.toolOpen }
func (w *window) OpenToolWindow()          { w.setToolOpen(true) }
func (w *window) ToolWindowWidth() float32 { return w.toolShown }

func (w *window) OpenTab(_ *Project, id int) bool {
	w.tabs = append(w.tabs, tab{agent: id})
	return true
}

func (w *window) SelectTab(_ *Project, id int) { w.shown = tab{agent: id} }

func (w *window) CloseTab(_ *Project, id int) bool {
	closed := tab{agent: id}
	at := slices.Index(w.tabs, closed)
	if at < 0 {
		return true
	}
	w.tabs = slices.Delete(w.tabs, at, at+1)
	if w.shown == closed {
		w.shown = tab{}
		if len(w.tabs) > 0 {
			w.shown = w.tabs[min(at, len(w.tabs)-1)]
		}
	}
	return true
}

func (w *window) HasTab(_ *Project, id int) bool      { return slices.Contains(w.tabs, tab{agent: id}) }
func (w *window) TabSelected(_ *Project, id int) bool { return id != 0 && w.shown.agent == id }
func (w *window) SelectedTab(*Project) int            { return w.shown.agent }

func (w *window) Chats() []*Chat { return append([]*Chat{w.chat}, w.others...) }

func (w *window) OpenFile(_ *Project, path string, line int) {
	opened := tab{path: path, line: line}
	if !w.file(path) {
		w.tabs = append(w.tabs, opened)
	}
	w.shown = opened
	w.Invalidate()
}

func (w *window) OpenFiles(*Project) []string {
	var paths []string
	for _, t := range w.tabs {
		if t.path != "" {
			paths = append(paths, t.path)
		}
	}
	return paths
}

func (w *window) CanInsertCode(*Project) bool { return w.writable }

func (w *window) InsertCode(_ *Project, code string) { w.inserted = append(w.inserted, code) }

func (w *window) OpenURL(url string) error {
	w.urls = append(w.urls, url)
	return nil
}

func (w *window) OpenTerminal(_ *Project, program Program) { w.programs = append(w.programs, program) }

func (w *window) TerminalEnvironment() []string { return []string{"LITHE_TEST_TERMINAL=1"} }

func (w *window) ShowsDiffs() bool { return true }

func (w *window) OpenWorkingDiff(_ *Project, _ string, change core.GitChange, _ []core.GitChange) bool {
	w.changes = append(w.changes, change)
	return true
}

func (w *window) ShowDiff(_ *Project, diff Diff) bool {
	w.diffs = append(w.diffs, diff)
	return true
}

func (w *window) OpenSettings(page SettingsPage)     { w.settings = append(w.settings, page) }
func (w *window) OpenPluginSettings(pluginID string) { w.plugins = append(w.plugins, pluginID) }

func (w *window) OpenAIWindow(recovery *agents.CLIRecovery) {
	w.aiOpened++
	if recovery != nil {
		w.recovered = append(w.recovered, *recovery)
	}
}

func (w *window) ResumeElsewhere(resume aiwindow.Resume) { w.resumed = append(w.resumed, resume) }

func (w *window) Alerts() Alerts           { return w.alerts }
func (w *window) IdleAfter() time.Duration { return w.idle }

func (w *window) Icon(agents.CatalogAgent) (light, dark gfx.Icon) { return icons.Bot, icons.Bot }

func (w *window) Grammars() *syntax.Registry { return grammars() }

// grammars are shared by the windows of the tests, which parse each grammar once.
var grammars = sync.OnceValue(syntax.NewRegistry)

func (w *window) ResolveTool(ctx context.Context, root, pluginID, tool string) (Tool, error) {
	if w.tool == nil {
		return Tool{}, &toolchain.UnavailableError{Tool: tool, Code: "toolchain.unavailable"}
	}
	return w.tool(ctx, root, pluginID, tool)
}

func (w *window) DocumentURI(ctx context.Context, path string) (string, error) {
	return w.kernel.PluginDocumentURI(ctx, path, "auto")
}

func (w *window) CompareTexts(ctx context.Context, before, after string) (core.GitDiffFile, error) {
	return w.kernel.CompareTexts(ctx, before, after)
}

func (w *window) FindFiles(ctx context.Context, root, query string, limit int) ([]string, error) {
	page, err := w.kernel.FindWorkspaceFiles(ctx, core.WorkspaceFindRequest{Root: root, Query: query, Limit: &limit})
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(page.Matches))
	for at, match := range page.Matches {
		paths[at] = match.Path
	}
	return paths, nil
}

func (w *window) Worktrees(context.Context, string) ([]string, error) { return w.worktrees, nil }

func (w *window) MoveToTrash(context.Context, string) error { return errors.ErrUnsupported }

// keptSizes are the sizes the window would restore.
func (w *window) keptSizes() map[string]float32 { return maps.Clone(w.sizes) }
