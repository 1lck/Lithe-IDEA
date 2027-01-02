// Package agentchat is the conversations with coding agents of one window: the Agent tool
// window, the editor tabs a conversation moves to, the recorded sessions, and the state behind
// them. The window hands it a Host and draws what it declares; Core, reached through the agents
// package, runs the CLIs and keeps the records.
package agentchat

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/markdowncode"
	"github.com/1lck/Lithe-IDEA/desktop/internal/wslpath"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/aiwindow"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Chat is the conversations of a window. It belongs to the window thread.
type Chat struct {
	host Host
	// agentKernel runs the sessions and keeps their records, nil in a window without agents.
	agentKernel *agents.Client
	// aiWindow is the AI management window, nil in a window without one.
	aiWindow AIWindow
	// cli supplies managed CLI status and update actions for the launcher, nil when unavailable.
	cli              AgentCLIProvider
	wantAutoCheckCLI bool
	now              func() time.Time

	theme  gfx.Theme
	colors Palette
	look   Look
	code   markdowncode.Palette

	agentsView agentsState

	// clipboardImage and pasteDirectory replace the clipboard and where a pasted picture is
	// saved, for tests; nil for the real ones.
	clipboardImage func() ([]byte, error)
	pasteDirectory func() (string, error)
}

// Options makes the conversations of a window. Host is required; without Kernel the window has
// no agents, and the rest may be left out.
type Options struct {
	Host     Host
	Kernel   *agents.Client
	AIWindow AIWindow
	CLI      AgentCLIProvider
	// Now is the window's clock, time.Now when nil.
	Now func() time.Time
}

// New makes the conversations of a window.
func New(options Options) *Chat {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return &Chat{
		host: options.Host, agentKernel: options.Kernel, aiWindow: options.AIWindow, cli: options.CLI, now: now,
	}
}

// SetLook takes the look the window paints with, before it declares anything of the
// conversations.
func (a *Chat) SetLook(look Look) {
	a.look, a.theme, a.colors = look, look.Theme, look.Colors
}

// EndFrame starts the work the paint asked for. The window calls it once a paint is done.
func (a *Chat) EndFrame() {
	a.endAgentHistoryFrame()
	a.endAgentRecordFrame()
	a.endAgentChatFrame()
	if a.wantAutoCheckCLI {
		a.wantAutoCheckCLI = false
		if a.cli != nil {
			a.cli.AutoCheckAgentCLIs()
		}
	}
}

// Catalog is the agents Core knows, and Configured whether it answered a configuration yet.
func (a *Chat) Catalog() []agents.CatalogAgent { return a.agentsView.catalog }

func (a *Chat) Configured() bool { return a.agentsView.configured }

// ToolWindowOpened reads what the History tab lists when the Agent tool window opens on it.
func (a *Chat) ToolWindowOpened() {
	if p := a.project(); p != nil && a.agentsView.tab == agentsTabHistory {
		a.wantAgentHistory(p)
	}
}

// WideHeader reports whether the tool window is wide enough that its header is as tall as an
// editor tab's, TabHeaderHeight, and names its buttons.
func (a *Chat) WideHeader() bool { return a.agentShellLayout() >= agentLayoutTab }

// TabConversation is the conversation editor tab number id shows, nil when none does.
func (a *Chat) TabConversation(id int) *Conversation { return a.agentsView.tabConversation(id) }

// InspectorSplitter is the splitter with the handle target when that sizes the plan and changes
// beside a conversation. adopt takes the splitter's position after a key moved it, and answers
// the width it gives the panel.
func (a *Chat) InspectorSplitter(target gfx.ID) (state *ui.SplitterState, adopt func() *float32, ok bool) {
	found := func(in *agentInspector) bool { return in.bodyWidth > 0 && in.split.ID == target }
	in := &a.agentsView.inspector
	if !found(in) {
		at := slices.IndexFunc(a.agentsView.conversations, func(c *Conversation) bool { return found(&c.inspector) })
		if at < 0 {
			return nil, nil, false
		}
		in = &a.agentsView.conversations[at].inspector
	}
	return &in.split, func() *float32 { in.adopt(); return &in.width }, true
}

// ComposerInput is the native text input of the prompt field with id, which keeps the files a
// prompt mentions in one piece; input itself for another field.
func (a *Chat) ComposerInput(id gfx.ID, input *app.TextInput) *app.TextInput {
	if conversation := a.agentComposerConversation(id); conversation != nil {
		return a.composerInput(conversation, input)
	}
	return input
}

// CanStart reports whether some agent can start a new conversation now.
func (a *Chat) CanStart() bool {
	return slices.ContainsFunc(a.agentsView.catalog, a.canStartConversation)
}

// StartNew starts a conversation with the first agent that can, in the Agent tool window, which
// it opens, or in an editor tab.
func (a *Chat) StartNew(p *Project, inEditor bool) {
	at := slices.IndexFunc(a.agentsView.catalog, a.canStartConversation)
	if at < 0 {
		return
	}
	if !inEditor {
		a.host.OpenToolWindow()
	}
	a.startConversationIn(p, a.agentsView.catalog[at], "", inEditor)
}

// ShowHistory shows the recorded sessions in the Agent tool window.
func (a *Chat) ShowHistory(p *Project) {
	a.chooseAgentsTab(p, agentsTabHistory)
	a.host.OpenToolWindow()
}

// Resume goes on with a recorded session in p, sending resume's prompt as its next turn unless
// that is empty.
func (a *Chat) Resume(p *Project, resume aiwindow.Resume) {
	a.queueResumePrompt(resume)
	a.resumeRecorded(p, resume.PluginID, resume.AgentID, resume.SessionID, resume.InEditor)
}

// InUse reports whether a conversation is open or starting, so its agent's plugin has to run and
// the user would miss the Chat.
func (a *Chat) InUse() bool {
	return len(a.agentsView.conversations) > 0 || len(a.agentsView.starts) > 0 || len(a.agentsView.runs) > 0
}

// RecordsChanged shows the recorded sessions again after something else read their files.
func (a *Chat) RecordsChanged() {
	if p := a.project(); p != nil {
		a.reloadAgentHistoryViews(p)
	}
}

// SyncRecords reads the session records that changed, unless that was done just before, and
// RefreshRecords reads them for a user who asked.
func (a *Chat) SyncRecords() { a.syncAgentRecords(false) }

func (a *Chat) RefreshRecords() {
	a.agentsView.recordSync.requested = true
	a.syncAgentRecords(true)
}

// project is the open project, nil without one.
func (a *Chat) project() *Project { return a.host.Project() }

func (a *Chat) language() i18n.Language { return a.host.Language() }

// background runs work on its own goroutine and applies the function it returns on the window
// thread. When p is not nil the work belongs to that project: its context ends when the project
// closes, and a result that arrives after that is dropped. A zero timeout leaves it unbounded.
func (a *Chat) background(p *Project, timeout time.Duration, work func(ctx context.Context) func(*Chat)) context.CancelFunc {
	parent := context.Background()
	if p != nil {
		parent = p.Context
	}
	return a.host.Background(parent, timeout, func(ctx context.Context) func() {
		apply := work(ctx)
		if apply == nil {
			return nil
		}
		return func() {
			if p == nil || a.project() == p {
				apply(a)
			}
		}
	})
}

// within runs apply under the user action op, then restores the one in progress.
func (a *Chat) within(op Operation, apply func(*Chat)) {
	a.host.Within(op, func() { apply(a) })
}

func (a *Chat) performed(action string, surface Surface) { a.host.Performed(action, surface) }

func (a *Chat) operationFailed(operation string, err error) { a.host.OperationFailed(operation, err) }

func (a *Chat) operationRejected(operation, reason string) {
	a.host.OperationRejected(operation, reason)
}

func (a *Chat) backgroundFailed(operation string, err error) { a.host.BackgroundFailed(operation, err) }

func (a *Chat) backgroundFailedIn(ctx context.Context, operation string, err error) {
	a.host.BackgroundFailedIn(ctx, operation, err)
}

func (a *Chat) notify(message string) { a.host.Notify(message) }

func (a *Chat) notifyError(message string) { a.host.NotifyError(message) }

const (
	// contentPad is the space between the edge of a tool window and what it says.
	contentPad = 16
	// splitterWidth is the width of a splitter's handle.
	splitterWidth = 8
	// hostCallTimeout bounds asking the window about its files.
	hostCallTimeout = 2 * time.Second
)

// codePalette colors code by the look the window last painted with.
func (a *Chat) codePalette() *markdowncode.Palette {
	a.code.Use(a.colors.Dark, a.look.Syntax)
	return &a.code
}

// panelMessage fills a tool window with one message in its middle.
func (a *Chat) panelMessage(message string, color gfx.Color) {
	ui.Column().Fill().Center().PadX(contentPad).Children(func() {
		ui.Paragraph(message, 3).FillWidth().TextCenter().Color(color)
	})
}

// toolIconButton declares an icon button of a tool window, marked while on.
func (a *Chat) toolIconButton(label string, icon gfx.Icon, on, disabled bool) (ui.Box, bool) {
	side := a.look.ToolButton
	button := ui.Button(label).Icon(icon).IconOnly().Ghost().Size(side, side).Disabled(disabled).Tooltip(label)
	if on {
		button = button.Background(a.colors.Active)
	}
	return button, !disabled && button.Clicked()
}

// sameFolder reports whether path, as a session recorded it, names the folder root.
func sameFolder(path, root string) bool {
	abs, err := filepath.Abs(wslpath.ToNative(path))
	return err == nil && filepath.Clean(abs) == filepath.Clean(root)
}
