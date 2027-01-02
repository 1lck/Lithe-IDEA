package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/trash"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/aiwindow"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// What the conversations of a workspace ask of the window around them, answered with what Lithe
// offers every plugin.

const (
	// hostTimeout bounds a request that Lithe answers by itself, and editorInterval is the
	// shortest time between two readings of what its editor has open.
	hostTimeout    = 20 * time.Second
	editorInterval = time.Second
	// idleAfter is how long a conversation stays unused before its agent's CLI ends.
	idleAfter = 15 * time.Minute
	// resolveToolFunction finds the CLI of an agent; protocol/README.md describes it.
	// toolNotFound is its error when the CLI is not installed.
	resolveToolFunction = "agentAdapter.resolveTool"
	toolNotFound        = "tool.notFound"
)

var _ agentchat.Host = (*workspace)(nil)

// editor is what Lithe's editor had open when it was last read.
type editor struct {
	files    []string
	writable bool
	at       time.Time
	reading  bool
	// failed says that the last read did, which is worth one line of the log, not one a second.
	failed bool
}

// document is a document Lithe has open. Path is relative to the workspace, and absent outside it.
type document struct {
	DocumentID string
	Version    uint64
	Path       string
	IsReadOnly bool
}

func (w *workspace) host() *lithe.Host { return w.m.backend.Handle().Host() }

// resource names a file of the workspace to Lithe.
func (w *workspace) resource(path string) (map[string]string, error) {
	place := w.place.Load()
	relative, err := filepath.Rel(place.root, path)
	if err != nil || !filepath.IsLocal(relative) {
		return nil, errors.New("the file is outside the workspace")
	}
	return map[string]string{"rootID": place.rootID, "path": filepath.ToSlash(relative)}, nil
}

// ask has Lithe do something, away from the windows' thread.
func (w *workspace) ask(operation string, request func(host *lithe.Host, workspace lithe.WorkspaceContext) error) {
	w.Background(w.project.Context, 0, func(ctx context.Context) func() {
		if err := request(w.host(), w.place.Load().reference); err != nil {
			w.BackgroundFailedIn(ctx, operation, err)
		}
		return nil
	})
}

// Backends are none: a channel to an agent's plugin starts its backend.
func (w *workspace) Backends() agentchat.Backends { return nil }

func (w *workspace) Language() i18n.Language { return w.language }

// windows are the tool window and the editor tabs of the workspace that are open.
func (w *workspace) windows(yield func(*chatWindow) bool) {
	if w.window != nil && !yield(w.window) {
		return
	}
	for _, tab := range w.tabs {
		if tab.window != nil && !yield(tab.window) {
			return
		}
	}
}

// Invalidate leaves out what is out of sight, which repaints when it comes back.
func (w *workspace) Invalidate() {
	for window := range w.windows {
		if !window.around.hidden {
			window.wakes.Invalidate()
		}
	}
}

func (w *workspace) TextInput(id gfx.ID) *app.TextInput {
	for window := range w.windows {
		if input := window.page.TextInput(app.TextInputContext{ID: id}); input != nil {
			return input
		}
	}
	return nil
}

func (w *workspace) ChosenSize(key string, v *float32, dragging bool) {
	if kept, ok := w.m.sizes[key]; !ok {
		w.m.sizes[key] = *v
	} else if !dragging && kept != *v {
		w.m.sizes[key] = *v
	}
}

func (w *workspace) Background(parent context.Context, timeout time.Duration, work func(context.Context) func()) context.CancelFunc {
	op := w.op
	ctx, cancel := context.WithCancel(coreapi.WithOrigin(parent, coreapi.Origin{Operation: op.ID, Trigger: op.Trigger}))
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	w.m.working++
	go func() {
		defer cancel()
		apply := work(ctx)
		w.m.guest.Post(func() {
			w.m.working--
			if apply != nil {
				w.Within(op, apply)
				w.Within(agentchat.Operation{}, w.chat.SendReady)
				w.Invalidate()
			}
			w.m.settle()
		})
	}()
	return cancel
}

func (w *workspace) Operation() agentchat.Operation { return w.op }

func (w *workspace) Within(op agentchat.Operation, apply func()) {
	previous := w.op
	w.op = op
	defer func() { w.op = previous }()
	apply()
}

func (w *workspace) Performed(action string, _ agentchat.Surface) {
	w.op = agentchat.Operation{ID: coreapi.NewOperation(), Trigger: action}
}

func (w *workspace) OperationFailed(operation string, err error) { w.m.failed(operation, err) }

func (w *workspace) OperationRejected(operation, reason string) { w.m.failedWith(operation, reason) }

func (w *workspace) BackgroundFailed(operation string, err error) { w.m.failed(operation, err) }

func (w *workspace) BackgroundFailedIn(_ context.Context, operation string, err error) {
	w.m.failed(operation, err)
}

func (w *workspace) Notify(message string) {
	w.NotifyActions(agentchat.Notice{Title: message, Kind: ui.ToastWarning})
}

func (w *workspace) NotifyError(message string) {
	w.NotifyActions(agentchat.Notice{Title: message, Kind: ui.ToastError})
}

func (w *workspace) NotifyActions(notice agentchat.Notice) {
	text := notice.Title
	if notice.Detail != "" {
		text += "\n\n" + notice.Detail
	}
	message := map[string]any{"text": text}
	if notice.Act != nil {
		actions := []string{notice.Action}
		if notice.Dismiss != "" {
			actions = append(actions, notice.Dismiss)
		}
		message["actions"] = actions
	}
	w.Background(w.project.Context, 0, func(ctx context.Context) func() {
		window := w.host().Window()
		show := window.ShowInformation
		switch notice.Kind {
		case ui.ToastWarning:
			show = window.ShowWarning
		case ui.ToastError:
			show = window.ShowError
		}
		var answer struct{ SelectedIndex *int }
		if err := decode(&answer)(show(w.place.Load().reference, message)); err != nil {
			w.BackgroundFailedIn(ctx, "chat_message", err)
			return nil
		}
		if notice.Act == nil || answer.SelectedIndex == nil || *answer.SelectedIndex != 0 {
			return nil
		}
		return notice.Act
	})
}

func (w *workspace) Project() *agentchat.Project { return w.project }

func (w *workspace) RefuseRemote(p *agentchat.Project, operation string) bool {
	if p.Remote {
		w.OperationRejected(operation, "remote_workspace")
		w.NotifyActions(agentchat.Notice{Title: i18n.Shared(w.language, "desktop.remote.workspace.localOnly"), Kind: ui.ToastInfo})
	}
	return p.Remote
}

// AskToTrust only resumes the blocked operation after Lithe confirms the decision
// and publishes the trusted workspace. The module never grants trust itself.
func (w *workspace) AskToTrust(p *agentchat.Project, proceed func()) {
	if p != w.project || p.Remote || proceed == nil {
		return
	}
	w.requestTrust(proceed)
}

func (w *workspace) ToolWindowOpen() bool { return w.window != nil && !w.window.around.hidden }

func (w *workspace) OpenToolWindow() {
	if w.ToolWindowOpen() {
		return
	}
	w.ask("chat_show", func(host *lithe.Host, workspace lithe.WorkspaceContext) error {
		return host.Window().ShowView(conversationsWindow, &workspace)
	})
}

func (w *workspace) ToolWindowWidth() float32 {
	if w.window == nil {
		return 0
	}
	return w.window.shown.Region().Width
}

// OpenTab only makes room for the tab: SelectTab, which always follows, has Lithe open it.
func (w *workspace) OpenTab(_ *agentchat.Project, id int) bool {
	w.tabs[id] = &chatTab{}
	return true
}

func (w *workspace) SelectTab(_ *agentchat.Project, id int) {
	tab, conversation := w.tabs[id], w.chat.TabConversation(id)
	if tab == nil || conversation == nil {
		return
	}
	request := map[string]any{"viewID": conversationsWindow, "key": w.tabKey(id), "title": tabTitle(conversation.Title())}
	w.Background(w.project.Context, 0, func(ctx context.Context) func() {
		if _, err := w.host().Editor().OpenView(w.place.Load().reference, request); err != nil {
			w.BackgroundFailedIn(ctx, "chat_open_tab", err)
			return func() { w.leaveTab(id, tab) }
		}
		return nil
	})
}

// CloseTab ends the window in the tab, and Lithe closes a tab whose window has ended.
func (w *workspace) CloseTab(_ *agentchat.Project, id int) bool {
	tab := w.tabs[id]
	delete(w.tabs, id)
	if tab != nil && tab.window != nil {
		tab.window.shown.Close()
	}
	return true
}

func (w *workspace) HasTab(_ *agentchat.Project, id int) bool { return w.tabs[id] != nil }

func (w *workspace) TabSelected(_ *agentchat.Project, id int) bool {
	tab := w.tabs[id]
	return tab != nil && tab.window != nil && !tab.window.around.hidden
}

// SelectedTab is the tab in sight, and among several, in groups side by side, the one the user
// acted in last.
func (w *workspace) SelectedTab(p *agentchat.Project) int {
	if w.acting != nil && w.TabSelected(p, w.acting.tab) {
		return w.acting.tab
	}
	selected := 0
	for id := range w.tabs {
		if w.TabSelected(p, id) {
			selected = max(selected, id)
		}
	}
	return selected
}

func (w *workspace) Chats() []*agentchat.Chat {
	chats := make([]*agentchat.Chat, 0, len(w.m.workspaces))
	for _, open := range w.m.workspaces {
		chats = append(chats, open.chat)
	}
	return chats
}

func (w *workspace) OpenFile(_ *agentchat.Project, path string, line int) {
	resource, err := w.resource(path)
	if err != nil {
		w.OperationFailed("chat_open_file", err)
		return
	}
	request := map[string]any{"resource": resource}
	if line > 0 {
		start := map[string]int{"line": line, "column": 1}
		request["range"] = map[string]any{"start": start, "end": start}
	}
	w.ask("chat_open_file", func(host *lithe.Host, workspace lithe.WorkspaceContext) error {
		_, err := host.Editor().Open(workspace, request)
		return err
	})
}

// readEditor reads what the editor has open, for the answers a paint needs at once. The window
// calls it as it paints, so they are as fresh as what the user sees.
func (w *workspace) readEditor() {
	if w.editor.reading || w.project.Remote || time.Since(w.editor.at) < editorInterval {
		return
	}
	w.editor.reading = true
	go func() {
		read, err := w.openEditor()
		w.m.guest.Post(func() {
			if !w.editor.failed {
				w.m.failed("chat_editor", err)
			}
			read.at, read.failed = time.Now(), err != nil
			changed := read.writable != w.editor.writable || !slices.Equal(read.files, w.editor.files)
			w.editor = read
			if changed {
				w.Invalidate()
			}
		})
	}()
}

func (w *workspace) openEditor() (read editor, err error) {
	place, host := w.place.Load(), w.host()
	var open struct{ Documents []document }
	if err := decode(&open)(host.Documents().List(place.reference)); err != nil {
		return editor{}, err
	}
	for _, document := range open.Documents {
		if document.Path != "" {
			read.files = append(read.files, filepath.Join(place.root, filepath.FromSlash(document.Path)))
		}
	}
	var active *document
	if err := decode(&active)(host.Editor().GetActive(place.reference)); err != nil {
		return editor{}, err
	}
	read.writable = active != nil && !active.IsReadOnly
	return read, nil
}

func (w *workspace) OpenFiles(*agentchat.Project) []string { return w.editor.files }

func (w *workspace) CanInsertCode(*agentchat.Project) bool { return w.editor.writable }

func (w *workspace) InsertCode(_ *agentchat.Project, code string) {
	w.ask("chat_insert_code", func(host *lithe.Host, workspace lithe.WorkspaceContext) error {
		var active *document
		if err := decode(&active)(host.Editor().GetActive(workspace)); err != nil {
			return err
		}
		if active == nil {
			return errors.New("no document is open")
		}
		var selected struct {
			Version    uint64
			Selections []any
		}
		if err := decode(&selected)(host.Editor().GetSelections(workspace, map[string]any{"documentID": active.DocumentID})); err != nil {
			return err
		}
		_, err := host.Editor().ReplaceSelections(workspace, map[string]any{
			"documentID": active.DocumentID, "expectedVersion": selected.Version,
			"selections": selected.Selections, "replacements": []string{code},
		})
		return err
	})
}

func (w *workspace) OpenURL(url string) error { return app.OpenURL(url) }

func (w *workspace) OpenTerminal(_ *agentchat.Project, program agentchat.Program) {
	environment := map[string]string{}
	for _, entry := range program.Environment {
		if name, value, ok := strings.Cut(entry, "="); ok {
			environment[name] = value
		}
	}
	w.ask("chat_terminal", func(host *lithe.Host, workspace lithe.WorkspaceContext) error {
		_, err := host.Terminal().Create(workspace, map[string]any{
			"executable": program.Path, "arguments": program.Args, "title": program.Title, "environment": environment,
		})
		return err
	})
}

func (w *workspace) TerminalEnvironment() []string {
	return []string{"TERM_PROGRAM=Lithe", "CLICOLOR=1"}
}

// ShowWorkspaceChanges is independent of the saved comparison for an individual file.
func (w *workspace) ShowWorkspaceChanges() {
	w.ask("chat_workspace_changes", func(host *lithe.Host, workspace lithe.WorkspaceContext) error {
		if err := requireAction(host, "editor/showWorkspaceChanges"); err != nil {
			return err
		}
		_, err := host.Editor().ShowWorkspaceChanges(workspace)
		return err
	})
}

// ShowDiff shows the file the diff opens at; a plugin's diff is of one file.
func (w *workspace) ShowDiff(_ *agentchat.Project, diff agentchat.Diff) bool {
	file := diff.Files[diff.Target]
	var before, after strings.Builder
	for _, line := range file.Lines {
		if line.OldLine != nil {
			before.WriteString(line.Content + "\n")
		}
		if line.NewLine != nil {
			after.WriteString(line.Content + "\n")
		}
	}
	w.ask("chat_diff", func(host *lithe.Host, workspace lithe.WorkspaceContext) error {
		_, err := host.Editor().ShowDiff(workspace, map[string]any{
			"title": filepath.Base(file.Path), "original": before.String(), "modified": after.String(),
			"originalTitle": diff.Before, "modifiedTitle": diff.After,
		})
		return err
	})
	return true
}

func (w *workspace) OpenMarketplace() { w.openSettings("marketplace", "") }

func (w *workspace) OpenPluginSettings(id string) { w.openSettings("plugin", id) }

func (w *workspace) OpenAIWindow(*agents.CLIRecovery) {
	w.ask("chat_management", func(host *lithe.Host, _ lithe.WorkspaceContext) error {
		return host.Window().ShowView(managementWindow, nil)
	})
}

// ResumeElsewhere never launches a recorded session in the source project's directory.
func (w *workspace) ResumeElsewhere(resume aiwindow.Resume) {
	if resume.Cwd == "" {
		if !w.resumeInPlace(resume, w.place.Load()) {
			w.chat.ReleaseViewer(resume.PluginID, resume.AgentID, resume.SessionID)
		}
		return
	}
	for _, other := range w.m.workspaces {
		if other.resumeInPlace(resume, other.place.Load()) {
			return
		}
	}
	w.openForResume(resume)
}

func (w *workspace) Alerts() agentchat.Alerts {
	switch w.m.settings.get().Alerts {
	case alertsPanel:
		return agentchat.AlertsInPanel
	case alertsToast:
		return agentchat.AlertsToast
	}
	return agentchat.AlertsIndicators
}

func (w *workspace) IdleAfter() time.Duration {
	switch w.m.settings.get().IdleMinutes {
	case idleNever:
		return 0
	case "5":
		return 5 * time.Minute
	case "30":
		return 30 * time.Minute
	case "60":
		return time.Hour
	}
	return idleAfter
}

func (w *workspace) StartsInEditor() bool { return w.m.settings.get().Place != placeSidebar }

// StartPermissions may run on any goroutine.
func (w *workspace) StartPermissions() string {
	switch choice := w.m.settings.get().Permissions; choice {
	case agents.StartFull:
		return choice
	case permissionsAgent:
		return ""
	}
	return agents.StartAuto
}

func (w *workspace) FavoriteModels() []string {
	return slices.Clone(w.m.settings.get().FavoriteModels)
}

func (w *workspace) SaveFavoriteModels(models []string) {
	kept := slices.Clone(models)
	w.Background(w.project.Context, hostTimeout, func(ctx context.Context) func() {
		if err := w.m.changeSettings(func(s *agentSettings) { s.FavoriteModels = kept }); err != nil {
			w.BackgroundFailedIn(ctx, "chat_favorite_models", err)
		}
		return nil
	})
}

func (w *workspace) LastAgent() string {
	return w.m.settings.get().LastAgent
}

func (w *workspace) SaveLastAgent(agentKey string) {
	w.Background(w.project.Context, hostTimeout, func(ctx context.Context) func() {
		if err := w.m.changeSettings(func(s *agentSettings) { s.LastAgent = agentKey }); err != nil {
			w.BackgroundFailedIn(ctx, "chat_last_agent", err)
		}
		return nil
	})
}

func (w *workspace) Icon(agent agents.CatalogAgent) (light, dark gfx.Icon) {
	if icon := w.m.plugins.Load().icons[agent.Key()]; icon != nil {
		return icon.light, icon.dark
	}
	return icons.Bot, icons.Bot
}

func (w *workspace) Grammars() *syntax.Registry { return w.m.grammars() }

func (w *workspace) ResolveTool(ctx context.Context, root, plugin, tool string) (agentchat.Tool, error) {
	if set := w.m.plugins.Load(); set.managed[plugin] != nil {
		return w.cliLease(ctx, set, root, plugin, tool)
	}
	params := map[string]any{"tool": tool}
	if root != "" {
		params["context"] = w.place.Load().reference
	}
	timeout := hostTimeout
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
	}
	var found struct {
		Executable  string
		Environment map[string]string
	}
	err := w.m.channels.Call(plugin, resolveToolFunction, params, &found, timeout)
	var failure *adapter.Failure
	if errors.As(err, &failure) && failure.Code == toolNotFound {
		return agentchat.Tool{}, &coreapi.ToolUnavailableError{Tool: tool, Code: failure.Code}
	}
	if err != nil {
		return agentchat.Tool{}, err
	}
	return agentchat.Tool{Path: found.Executable, Environment: found.Environment}, nil
}

func (w *workspace) FindFiles(ctx context.Context, query string, limit int) ([]string, error) {
	root := w.place.Load().root
	page, err := w.m.client.FindWorkspaceFiles(ctx, core.WorkspaceFindRequest{Root: root, Query: query, Limit: &limit})
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(page.Matches))
	for at, match := range page.Matches {
		paths[at] = filepath.Join(root, filepath.FromSlash(match.Path))
	}
	return paths, nil
}

func (w *workspace) Worktrees(context.Context) ([]string, error) {
	repository, err := w.readRepository()
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(repository.Worktrees))
	for at, worktree := range repository.Worktrees {
		paths[at] = worktree.Root
	}
	return paths, nil
}

func (w *workspace) MoveToTrash(ctx context.Context, path string) error { return trash.Move(ctx, path) }
