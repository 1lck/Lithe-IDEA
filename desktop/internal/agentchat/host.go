package agentchat

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Backends starts the backend of a plugin's agent when it does not run yet.
type Backends interface {
	EnsureAgentBackend(ctx context.Context, pluginID, agentID string) error
}

// Host is what the conversations need of the window they show in: its repaints and background
// work, its records and notifications, the open project, the tool window and editor tabs they
// draw in, and the few things they ask the rest of the window to open. The window implements it;
// nothing in this package reaches the window another way.
//
// A method runs on the window thread unless it takes a context, which work on another goroutine
// calls.
type Host interface {
	// Backends starts the backends of the plugins the agents come from, nil in a window
	// without plugins.
	Backends() Backends
	// Language is the language of the window's text.
	Language() i18n.Language
	// Invalidate asks for a repaint.
	Invalidate()
	// TextInput is the native text input of the field with id, nil while it has none.
	TextInput(id gfx.ID) *app.TextInput
	// ChosenSize keeps the size at v the user drags, under key, across restarts.
	ChosenSize(key string, v *float32, dragging bool)

	// Background runs work on its own goroutine under parent, for at most timeout when that is
	// positive, and applies the function it returns, unless that is nil, on the window thread.
	// Both belong to the user action in progress. The answer cancels the work.
	Background(parent context.Context, timeout time.Duration, work func(ctx context.Context) func()) context.CancelFunc
	// Operation is the user action in progress, zero when there is none.
	Operation() Operation
	// Within runs apply under the user action op, then restores the one in progress.
	Within(op Operation, apply func())

	// Performed records a user action, by its stable name, and starts its operation.
	Performed(action string, surface Surface)
	// OperationFailed, OperationRejected and BackgroundFailed record what a user action or
	// background work ran into; BackgroundFailedIn does so from another goroutine.
	OperationFailed(operation string, err error)
	OperationRejected(operation, reason string)
	BackgroundFailed(operation string, err error)
	BackgroundFailedIn(ctx context.Context, operation string, err error)
	// Notify warns the user and NotifyError tells of a failure, each in one line; NotifyActions
	// also offers what to do.
	Notify(message string)
	NotifyError(message string)
	NotifyActions(notice Notice)

	// Project is the open project, nil without one. It stays the same value while the project
	// is open, and another project is another value.
	Project() *Project
	// RefuseRemote tells the user that operation runs only on this computer, and reports it,
	// when p is a remote workspace.
	RefuseRemote(p *Project, operation string) bool
	// AskToTrust asks the user to trust p, which is in safe mode; proceed runs once they do.
	AskToTrust(p *Project, proceed func())

	// ToolWindowOpen reports whether the Agent tool window shows, OpenToolWindow shows it, and
	// ToolWindowWidth is the width it has.
	ToolWindowOpen() bool
	OpenToolWindow()
	ToolWindowWidth() float32

	// An editor tab of a conversation goes by the conversation's tab number. OpenTab adds it to
	// the group files open in, SelectTab shows it and has files open beside it, and CloseTab
	// takes it away, showing its neighbor; OpenTab and CloseTab report whether they did. HasTab
	// reports whether there is a tab, TabSelected whether its group shows it, and SelectedTab is
	// the tab the group files open in shows, zero when it shows something else.
	OpenTab(p *Project, id int) bool
	SelectTab(p *Project, id int)
	CloseTab(p *Project, id int) bool
	HasTab(p *Project, id int) bool
	TabSelected(p *Project, id int) bool
	SelectedTab(p *Project) int

	// Chats are the conversations of every project tab of the window, this one's among them.
	Chats() []*Chat

	// OpenFile opens the file at path in the editor, at a one-based line unless that is zero.
	OpenFile(p *Project, path string, line int)
	// OpenFiles are the paths of the files open in the editor.
	OpenFiles(p *Project) []string
	// CanInsertCode reports whether a file is open that InsertCode can put code into: at its
	// caret, in place of its selection, as one edit.
	CanInsertCode(p *Project) bool
	InsertCode(p *Project, code string)
	// OpenURL opens an address in the user's browser.
	OpenURL(url string) error
	// OpenTerminal runs a program in a new terminal of p and shows it.
	OpenTerminal(p *Project, program Program)
	// TerminalEnvironment is what a terminal adds to the environment of the programs it runs,
	// as NAME=value.
	TerminalEnvironment() []string

	// ShowsDiffs reports whether CompareTexts and ShowDiff work. OpenWorkingDiff opens the
	// change of the working tree of the repository at root in a Diff tab, stepping through
	// files, or every change when there are none; ShowDiff opens a comparison Core made. Both
	// report whether the tab opened.
	ShowsDiffs() bool
	OpenWorkingDiff(p *Project, root string, change core.GitChange, files []core.GitChange) bool
	ShowDiff(p *Project, diff Diff) bool

	// OpenSettings opens a page of the settings, and OpenPluginSettings the page of an
	// installed plugin.
	OpenSettings(page SettingsPage)
	OpenPluginSettings(pluginID string)
	// OpenAIWindow opens the AI management window, at recovery when that is not nil.
	OpenAIWindow(recovery *agents.CLIRecovery)
	// ResumeElsewhere resumes a session of another folder in that folder's project tab.
	ResumeElsewhere(resume aiwindow.Resume)

	// Alerts is how the user wants to hear of a conversation that waits for them, and IdleAfter
	// how long one stays unused before its CLI rests, zero for never.
	Alerts() Alerts
	IdleAfter() time.Duration
	// Icon is an agent's icon on the light and on the dark look.
	Icon(agent agents.CatalogAgent) (light, dark gfx.Icon)
	// Grammars are the editor's.
	Grammars() *syntax.Registry

	// ResolveTool finds the executable of a tool of a plugin for the workspace root, "" for the
	// tools every workspace shares.
	ResolveTool(ctx context.Context, root, pluginID, tool string) (Tool, error)
	// DocumentURI is the URI of a path as Core writes it.
	DocumentURI(ctx context.Context, path string) (string, error)
	// CompareTexts is Core's comparison of two texts.
	CompareTexts(ctx context.Context, before, after string) (core.GitDiffFile, error)
	// FindFiles are the paths of the files of the workspace root whose names match query.
	FindFiles(ctx context.Context, root, query string, limit int) ([]string, error)
	// Worktrees are the directories of the worktrees of the repository at root.
	Worktrees(ctx context.Context, root string) ([]string, error)
	// MoveToTrash moves a file to the system's trash.
	MoveToTrash(ctx context.Context, path string) error
}

// AIWindow is what the conversations need of the AI management window, which shows the same
// recorded sessions and gets a CLI that no longer runs to run again.
type AIWindow interface {
	// IsOpen reports whether the window shows.
	IsOpen() bool
	// RecordsSynced tells it that the session files were read: changed says one had changed, and
	// requested that the user asked for it there.
	RecordsSynced(requested, changed bool, failure error)
	// ReportCLIRecovery keeps how to get an agent's CLI to run again, and CLIRecovery is what was
	// kept for the agent key names.
	ReportCLIRecovery(recovery agents.CLIRecovery)
	CLIRecovery(key string) (agents.CLIRecovery, bool)
}

// InspectorSize is the key the width of the plan and changes beside a conversation is kept
// under (Host.ChosenSize).
const InspectorSize = "agents.inspector"

// Surface is the part of the window a user action was started from.
type Surface string

const (
	SurfaceMenu     Surface = "menu"
	SurfaceShortcut Surface = "shortcut"
	SurfaceButton   Surface = "button"
	SurfaceDragDrop Surface = "drag_drop"
)

// Alerts is how a conversation the user does not see tells that it waits for them. Its own views
// always show it; each choice adds to the one before.
type Alerts int

const (
	// AlertsInPanel adds nothing.
	AlertsInPanel Alerts = iota
	// AlertsIndicators puts a dot on its editor tab and on the tool window's button.
	AlertsIndicators
	// AlertsToast notifies once.
	AlertsToast
)

// Operation is a user action in progress: the records, background work and requests it causes
// carry it. The zero value is none.
type Operation struct {
	ID, Trigger string
}

// Notice is a notification that offers what to do: the button Action runs Act. Dismiss is the
// label of a second button that only closes it, absent when that is empty.
type Notice struct {
	Title, Detail string
	Kind          ui.ToastKind
	Action        string
	Act           func()
	Dismiss       string
}

// Program is a program to run in a terminal, whose tab shows Title.
type Program struct {
	Path        string
	Args        []string
	Environment []string
	Directory   string
	Title       string
}

// Tool is the executable a tool resolved to and the variables it needs.
type Tool struct {
	Path        string
	Environment map[string]string
}

// Diff is a comparison Core made of the files a session changed, for a read-only Diff tab that
// opens at the file Target. ID tells the tabs apart; Before and After name the two sides.
type Diff struct {
	ID            string
	Before, After string
	Files         []core.GitDiffFile
	Target        int
}

// SettingsPage is a page of the settings a conversation leads to.
type SettingsPage int

const (
	SettingsAgents SettingsPage = iota
	SettingsMarketplace
)

// Project is a folder the window has open.
type Project struct {
	Root string
	// Context ends when the project closes.
	Context context.Context
	// Remote says the folder is on another computer, where no agent runs.
	Remote bool
	Workspace
}

// Workspace is what the window knows of an open project by now.
type Workspace interface {
	// SafeMode says the user did not trust the project yet.
	SafeMode() bool
	// Repository is the root of the Git repository the project is in, "" when it is in none, and
	// Branch the branch checked out there.
	Repository() string
	Branch() string
	// Changes are the changes Git lists in the repository.
	Changes() []core.GitChange
}

// Look is how the window looks: the conversations take the one it last painted with.
type Look struct {
	Theme  gfx.Theme
	Colors Palette
	// Syntax colors code, nil for the Lithe scheme, in the face Mono.
	Syntax *syntax.Theme
	Mono   gfx.MonoFace
	// ToolButton is the side of an icon button in a tool window.
	ToolButton float32
}

// Palette is the window's colors the conversations use.
type Palette struct {
	Dark                     bool
	Panel, Editor, Line      gfx.Color
	Hover, Active, Selection gfx.Color
	Text, Subtle, Accent     gfx.Color
	Success, Warning         gfx.Color
}
