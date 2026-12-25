package workbench

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/trash"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// This file is the window's side of the Agent conversations: agentchat keeps and draws them, and
// asks the window for the rest through chatHost.

// chatHost is what the conversations of a workbench need of it.
type chatHost struct{ a *App }

var _ agentchat.Host = chatHost{}

// newAgentChat makes the conversations of the workbench.
func (a *App) newAgentChat() *agentchat.Chat {
	options := agentchat.Options{Host: chatHost{a}, Kernel: a.agentKernel, Now: a.now}
	if a.aiWindow != nil {
		options.AIWindow = a.aiWindow
	}
	return agentchat.New(options)
}

func (h chatHost) Backends() agentchat.Backends {
	if h.a.plugins == nil {
		return nil
	}
	return h.a.plugins
}

// paintAgentChat hands the conversations the look this paint uses.
func (a *App) paintAgentChat() {
	look := agentchat.Look{
		Theme: a.theme, Mono: a.fonts.editor.face, ToolButton: a.chromeMetrics().headerButton,
		Colors: agentchat.Palette{
			Dark: a.colors.Dark, Panel: a.colors.Panel, Editor: a.colors.Editor, Line: a.colors.Line,
			Hover: a.colors.Hover, Active: a.colors.Active, Selection: a.colors.Selection,
			Text: a.colors.Text, Subtle: a.colors.Subtle, Accent: a.colors.Accent,
			Success: a.colors.Success, Warning: a.colors.Warning,
		},
	}
	if snapshot := a.themes.rendered; snapshot != nil {
		look.Syntax = snapshot.Syntax
	}
	a.chat.SetLook(look)
}

// chatProject is p as the conversations know it, one value while p is open; nil without one.
func (p *project) chatProject() *agentchat.Project {
	if p == nil {
		return nil
	}
	if p.chat == nil {
		p.chat = &agentchat.Project{Root: p.root, Context: p.ctx, Remote: p.remote != nil, Workspace: chatWorkspace{p}}
	}
	return p.chat
}

// chatWorkspace answers the conversations about an open project.
type chatWorkspace struct{ p *project }

func (w chatWorkspace) SafeMode() bool { return w.p.safeMode() }

func (w chatWorkspace) Repository() string {
	if w.p.git.status.RepositoryRoot == "" {
		return ""
	}
	return w.p.git.repositoryRoot(w.p.root)
}

func (w chatWorkspace) Branch() string { return w.p.git.branch() }

func (w chatWorkspace) Changes() []core.GitChange { return w.p.git.status.Changes }

// workspaceOf is the project of the workbench chat stands for.
func workspaceOf(chat *agentchat.Project) *project { return chat.Workspace.(chatWorkspace).p }

func (h chatHost) Language() i18n.Language { return h.a.language() }

func (h chatHost) Invalidate() { h.a.invalidator.Invalidate() }

func (h chatHost) TextInput(id gfx.ID) *app.TextInput {
	return h.a.root.TextInput(app.TextInputContext{ID: id})
}

func (h chatHost) ChosenSize(key string, v *float32, dragging bool) {
	h.a.chosenSize(key, v, dragging)
}

func (h chatHost) Background(parent context.Context, timeout time.Duration, work func(context.Context) func()) context.CancelFunc {
	return h.a.backgroundIn(parent, timeout, func(ctx context.Context) func(*App) {
		apply := work(ctx)
		if apply == nil {
			return nil
		}
		return func(*App) { apply() }
	})
}

func (h chatHost) Operation() agentchat.Operation {
	return agentchat.Operation{ID: h.a.op.id, Trigger: h.a.op.trigger}
}

func (h chatHost) Within(op agentchat.Operation, apply func()) {
	h.a.within(operation{id: op.ID, trigger: op.Trigger}, func(*App) { apply() })
}

func (h chatHost) Performed(action string, surface agentchat.Surface) {
	h.a.performed(action, chatSurface(surface))
}

// chatSurface is the surface of the workbench a conversation's action came from.
func chatSurface(surface agentchat.Surface) actionSurface {
	switch surface {
	case agentchat.SurfaceMenu:
		return surfaceMenu
	case agentchat.SurfaceShortcut:
		return surfaceShortcut
	case agentchat.SurfaceDragDrop:
		return surfaceDragDrop
	}
	return surfaceButton
}

func (h chatHost) OperationFailed(operation string, err error) { h.a.operationFailed(operation, err) }

func (h chatHost) OperationRejected(operation, reason string) {
	h.a.operationRejected(operation, reason)
}

func (h chatHost) BackgroundFailed(operation string, err error) { h.a.backgroundFailed(operation, err) }

func (h chatHost) BackgroundFailedIn(ctx context.Context, operation string, err error) {
	h.a.backgroundFailedIn(ctx, operation, err)
}

func (h chatHost) Notify(message string) { h.a.notify(message) }

func (h chatHost) NotifyError(message string) { h.a.notifyError(message) }

func (h chatHost) NotifyActions(notice agentchat.Notice) {
	var dismiss func(*App)
	if notice.Dismiss != "" {
		dismiss = func(*App) {}
	}
	h.a.notifyActions(notice.Title, notice.Detail, notice.Kind, notice.Action, func(*App) { notice.Act() }, notice.Dismiss, dismiss)
}

func (h chatHost) Project() *agentchat.Project { return h.a.project.chatProject() }

func (h chatHost) RefuseRemote(p *agentchat.Project, operation string) bool {
	return h.a.refuseRemote(workspaceOf(p), operation)
}

func (h chatHost) AskToTrust(p *agentchat.Project, proceed func()) {
	h.a.askToTrustProject(workspaceOf(p), proceed)
}

func (h chatHost) ToolWindowOpen() bool { return h.a.chrome.isOpen(catalogIndex[itemAgents]) }

func (h chatHost) OpenToolWindow() { h.a.openToolWindow(itemAgents) }

// ToolWindowWidth is the width shellMain assigned to the whole tool window, which declares the
// header before the conversation. The stream measures the same width at its frame.
func (h chatHost) ToolWindowWidth() float32 {
	plan := h.a.layout.frame
	index := catalogIndex[itemAgents]
	for position, open := range h.a.chrome.open {
		if open != index {
			continue
		}
		switch slot(position) {
		case slotLeftTop, slotLeftBottom:
			return plan.leftW
		case slotRightTop, slotRightBottom:
			return plan.rightW
		case slotBottomLeft:
			if plan.bottomRight {
				return plan.bottomLeftW
			}
		case slotBottomRight:
			if plan.bottomLeft {
				return plan.bottomRoom - plan.bottomLeftW
			}
		}
		break
	}
	return plan.width
}

// A conversation's editor tab is a member of a tab group, named for the conversation's tab
// number.

// agentMemberPrefix starts the member name of a conversation's editor tab.
const agentMemberPrefix = "agent:"

// agentMember is the member name of the conversation's editor tab number id.
func agentMember(id int) string { return agentMemberPrefix + strconv.Itoa(id) }

// memberAgent is the tab number of a conversation's tab member, false for another member.
func memberAgent(member string) (int, bool) {
	rest, ok := strings.CutPrefix(member, agentMemberPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(rest)
	return id, err == nil && id > 0
}

// selectedAgentTab is the conversation the editor group shows, nil when it shows another tab.
func (a *App) selectedAgentTab(group string) *agentchat.Conversation {
	if a.project == nil {
		return nil
	}
	return a.chat.TabConversation(selectedAgentID(a.project, group))
}

// selectedAgentID is the tab number of the conversation the editor group of p shows, zero when
// it shows another tab.
func selectedAgentID(p *project, group string) int {
	g := p.terms.bench.Group(group)
	if g == nil {
		return 0
	}
	id, _ := memberAgent(g.Selected)
	return id
}

// selectAgentTab shows conversation tab number id in its group; files open in its group after
// it.
func (a *App) selectAgentTab(p *project, id int) {
	member := agentMember(id)
	g := p.terms.bench.GroupOf(member)
	if g == nil {
		return
	}
	if g.Selected != member && !a.reduceTerminals(p, p.terms.bench, core.ActivateEditor(g.ID, member)) {
		return
	}
	p.docs.group = g.ID
	a.focus = focusTarget{}
}

func (h chatHost) OpenTab(p *agentchat.Project, id int) bool {
	_, ok := h.a.placeEditorMember(workspaceOf(p), agentMember(id))
	return ok
}

func (h chatHost) SelectTab(p *agentchat.Project, id int) { h.a.selectAgentTab(workspaceOf(p), id) }

func (h chatHost) CloseTab(chat *agentchat.Project, id int) bool {
	p, member := workspaceOf(chat), agentMember(id)
	g := p.terms.bench.GroupOf(member)
	if g == nil {
		return true
	}
	group := g.ID
	if !h.a.reduceTerminals(p, p.terms.bench, core.CloseEditor(group, member, emptyPolicy(group), core.SelectAdjacent)) {
		return false
	}
	h.a.focusSelected(p, group)
	return true
}

func (h chatHost) HasTab(p *agentchat.Project, id int) bool {
	return workspaceOf(p).terms.bench.GroupOf(agentMember(id)) != nil
}

func (h chatHost) TabSelected(p *agentchat.Project, id int) bool {
	member := agentMember(id)
	g := workspaceOf(p).terms.bench.GroupOf(member)
	return g != nil && g.Selected == member
}

func (h chatHost) SelectedTab(chat *agentchat.Project) int {
	p := workspaceOf(chat)
	return selectedAgentID(p, p.docs.group)
}

func (h chatHost) Chats() []*agentchat.Chat {
	if h.a.sessions == nil || len(h.a.sessions.list) == 0 {
		return []*agentchat.Chat{h.a.chat}
	}
	chats := make([]*agentchat.Chat, len(h.a.sessions.list))
	for i, tab := range h.a.sessions.list {
		chats[i] = tab.chat
	}
	return chats
}

func (h chatHost) OpenFile(p *agentchat.Project, path string, line int) {
	h.a.openFileAt(workspaceOf(p), path, line)
}

func (h chatHost) OpenFiles(p *agentchat.Project) []string {
	var paths []string
	for _, d := range workspaceOf(p).docs.list {
		if !d.virtual && !d.scratch && d.path != "" {
			paths = append(paths, d.path)
		}
	}
	return paths
}

func (h chatHost) CanInsertCode(p *agentchat.Project) bool {
	return writableAgentInsertDocument(workspaceOf(p)) != nil
}

func (h chatHost) InsertCode(p *agentchat.Project, code string) {
	h.a.insertAgentCodeIntoEditor(workspaceOf(p), code)
}

func (h chatHost) OpenURL(url string) error { return openURL(url) }

func (h chatHost) OpenTerminal(p *agentchat.Project, program agentchat.Program) {
	t := h.a.newTerminalWith(workspaceOf(p), terminalOptions{
		shell: program.Path, args: program.Args, env: program.Environment,
		dir: program.Directory, title: program.Title, activate: true,
	})
	if t == nil {
		return
	}
	h.a.openToolWindow(itemTerminal)
	h.a.focusTerminal(t.id)
}

func (h chatHost) TerminalEnvironment() []string {
	return h.a.terminalEnvironment(termview.Program{})
}

func (h chatHost) ShowsDiffs() bool {
	_, compares := h.a.kernel.(historyComparer)
	_, reviews := h.a.reviewKernel()
	return compares && reviews
}

func (h chatHost) OpenWorkingDiff(chat *agentchat.Project, root string, change core.GitChange, files []core.GitChange) bool {
	p := workspaceOf(chat)
	if len(files) == 0 {
		files = h.a.changeSiblings(p, root)
	}
	return h.a.openWorkingDiff(p, root, change, files, diffOrigin{treeOrder: true}, surfaceButton) != nil
}

func (h chatHost) ShowDiff(chat *agentchat.Project, diff agentchat.Diff) bool {
	p := workspaceOf(chat)
	changes := make([]core.GitChange, len(diff.Files))
	for i, file := range diff.Files {
		changes[i] = core.GitChange{Path: file.Path, Status: file.Status, Worktree: true}
	}
	saved := &savedSource{before: diff.Before, after: diff.After, files: diff.Files}
	return h.a.showDiff(p, p.root, diff.ID, changes[diff.Target], changes, diffOrigin{saved: saved}) != nil
}

func (h chatHost) OpenSettings(page agentchat.SettingsPage) {
	switch page {
	case agentchat.SettingsAgents:
		h.a.openSettingsPage(surfaceButton, settingsAgents)
	case agentchat.SettingsMarketplace:
		h.a.openSettingsPage(surfaceButton, settingsMarketplace)
	}
}

func (h chatHost) OpenPluginSettings(pluginID string) {
	h.a.openInstalledPluginSettings(surfaceNotification, pluginID)
}

func (h chatHost) OpenAIWindow(recovery *agents.CLIRecovery) {
	if recovery == nil {
		h.a.openAIWindow(aiwindow.PageLast)
		return
	}
	h.a.openCLIRecovery(*recovery)
}

func (h chatHost) ResumeElsewhere(resume aiwindow.Resume) { h.a.resumeFromAIWindow(resume) }

func (h chatHost) Alerts() agentchat.Alerts {
	switch h.a.agentAlertsMode() {
	case settingswindow.AgentAlertsIndicators:
		return agentchat.AlertsIndicators
	case settingswindow.AgentAlertsToast:
		return agentchat.AlertsToast
	}
	return agentchat.AlertsInPanel
}

// agentAlertsMode returns the active background session alert preference.
func (a *App) agentAlertsMode() string {
	return a.workbenchPreferences().AgentAlertsMode.Value
}

func agentIdleDuration(minutes string) time.Duration {
	if minutes == settingswindow.AgentIdleNever {
		return 0
	}
	count, err := strconv.Atoi(minutes)
	if err != nil {
		// Core resolves the preference to one of its choices; without an answer nothing rests.
		return 0
	}
	return time.Duration(count) * time.Minute
}

func (h chatHost) IdleAfter() time.Duration {
	return agentIdleDuration(h.a.workbenchPreferences().AgentIdleMinutes.Value)
}

func (h chatHost) Icon(agent agents.CatalogAgent) (light, dark gfx.Icon) {
	return h.a.agentIcons(agent)
}

func (h chatHost) Grammars() *syntax.Registry { return h.a.syntaxRegistry() }

// ResolveTool resolves the tool of an agent like any tool its plugin requires (plugin_tools.go),
// so a CLI installed with the plugin's installer is found without being on PATH.
func (h chatHost) ResolveTool(ctx context.Context, root, pluginID, tool string) (agentchat.Tool, error) {
	selection, err := h.a.resolvePluginToolSelection(ctx, root, pluginID, tool)
	if err != nil {
		return agentchat.Tool{}, err
	}
	return agentchat.Tool{Path: selection.Executable, Environment: applyToolchainSelection(nil, selection)}, nil
}

func (h chatHost) DocumentURI(ctx context.Context, path string) (string, error) {
	return h.a.kernel.PluginDocumentURI(ctx, path, "auto")
}

func (h chatHost) CompareTexts(ctx context.Context, before, after string) (core.GitDiffFile, error) {
	comparer, ok := h.a.kernel.(historyComparer)
	if !ok {
		return core.GitDiffFile{}, errors.ErrUnsupported
	}
	return comparer.CompareTexts(ctx, before, after)
}

// workspaceFileFinder is the kernel's search for files by name.
type workspaceFileFinder interface {
	FindWorkspaceFiles(context.Context, core.WorkspaceFindRequest) (core.WorkspaceFindPage, error)
}

func (h chatHost) FindFiles(ctx context.Context, root, query string, limit int) ([]string, error) {
	finder, ok := h.a.kernel.(workspaceFileFinder)
	if !ok {
		return nil, nil
	}
	page, err := finder.FindWorkspaceFiles(ctx, core.WorkspaceFindRequest{Root: root, Query: query, Limit: &limit})
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(page.Matches))
	for _, match := range page.Matches {
		paths = append(paths, match.Path)
	}
	return paths, nil
}

func (h chatHost) Worktrees(ctx context.Context, root string) ([]string, error) {
	worktrees, err := h.a.kernel.GitWorktrees(ctx, root)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, worktree := range worktrees {
		if !worktree.IsBare && worktree.Path != "" {
			paths = append(paths, worktree.Path)
		}
	}
	return paths, nil
}

func (h chatHost) MoveToTrash(ctx context.Context, path string) error {
	return trash.Move(ctx, path)
}
