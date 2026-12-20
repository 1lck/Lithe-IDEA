package workbench

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/wslpath"
)

// The AI management window (aiwindow) is one window of the application, as the log window is:
// the first workbench of the window makes its controller and every project tab shares it. It
// reads the recorded sessions, their usage and the agent library through the agent kernel, and
// hands what belongs to a project, resuming a session, back to the workbench.

// The agent kernel is what the AI management window reads and changes.
var _ aiwindow.Source = (*agents.Client)(nil)
var _ aiwindow.Source = aiWindowSource{}

// aiWindowSource wraps the agent kernel for the AI management window so user actions that call
// into a plugin backend activate only the target agent's backend on demand when Core reports that
// backend is stopped, then retry with the original user-action context.
type aiWindowSource struct {
	aiwindow.Source
	ensure func(ctx context.Context, pluginID, agentID string) error
}

func isAgentUsageBackendUnavailable(err error) bool {
	var coreErr *core.Error
	return errors.As(err, &coreErr) && coreErr.Details == "agentUsage.backendUnavailable"
}

func (s aiWindowSource) RefreshRateLimits(ctx context.Context, pluginID, agentID string) (agents.RateSnapshot, error) {
	snapshot, err := s.Source.RefreshRateLimits(ctx, pluginID, agentID)
	if err == nil || s.ensure == nil || !isAgentUsageBackendUnavailable(err) {
		return snapshot, err
	}
	if ensureErr := s.ensure(ctx, pluginID, agentID); ensureErr != nil {
		if ctx.Err() != nil {
			return agents.RateSnapshot{}, ctx.Err()
		}
		return agents.RateSnapshot{}, err
	}
	return s.Source.RefreshRateLimits(ctx, pluginID, agentID)
}

func (s aiWindowSource) RefreshExchangeRates(ctx context.Context, pluginID, agentID string, currencies []string) ([]agents.ExchangeRate, error) {
	rates, err := s.Source.RefreshExchangeRates(ctx, pluginID, agentID, currencies)
	if err == nil || s.ensure == nil || !isAgentUsageBackendUnavailable(err) {
		return rates, err
	}
	if ensureErr := s.ensure(ctx, pluginID, agentID); ensureErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return s.Source.RefreshExchangeRates(ctx, pluginID, agentID, currencies)
}

func (s aiWindowSource) Export(ctx context.Context, query agents.ExportQuery) (agents.Exported, error) {
	exported, err := s.Source.Export(ctx, query)
	if err == nil || s.ensure == nil || !isAgentBackendUnavailable(err) {
		return exported, err
	}
	pluginID, agentID, ok := strings.Cut(query.Agent, "/")
	if !ok || pluginID == "" || agentID == "" {
		return agents.Exported{}, err
	}
	if ensureErr := s.ensure(ctx, pluginID, agentID); ensureErr != nil {
		if ctx.Err() != nil {
			return agents.Exported{}, ctx.Err()
		}
		return agents.Exported{}, err
	}
	return s.Source.Export(ctx, query)
}

func (a *App) ensureAIWindowAgentBackend(ctx context.Context, pluginID, agentID string) error {
	if a.plugins == nil {
		return pluginservice.ErrBackendUnavailable
	}
	return a.plugins.EnsureAgentBackend(ctx, pluginID, agentID)
}

func (a *App) newAIWindowSource() aiwindow.Source {
	return aiWindowSource{
		Source: a.agentKernel,
		ensure: a.ensureAIWindowAgentBackend,
	}
}

// aiWindowAgents is the catalog the AI management window paints from its own thread: every tab
// publishes it when it configures the agents, since they all configure the same plugins.
type aiWindowAgents = atomic.Pointer[[]aiwindow.Agent]

// pendingAgentResume is a recorded session to resume once the project of its folder is open and
// the tab has configured its agents.
type pendingAgentResume struct {
	resume aiwindow.Resume
}

// newAIWindow makes the controller of the AI management window, nil when the workbench has no
// agent kernel. Only the first workbench of the window makes one.
func (a *App) newAIWindow() *aiwindow.Controller {
	if a.agentKernel == nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	shown := a.aiAgents
	probeKernel, _ := a.aiKernel.(ai.ProbeKernel)
	return aiwindow.NewController(aiwindow.WindowOptions{
		Source:          a.newAIWindowSource(),
		GlobalProviders: a.agentKernel,
		ProbeKernel:     probeKernel,
		ProviderKeys:    a.providerKeys,
		Language:        func() i18n.Language { return i18n.Language(a.shared.language.Load()) },
		Dark:            a.shared.dark.Load,
		Appearance:      a.themeSnapshot,
		Agents: func() []aiwindow.Agent {
			if list := shown.Load(); list != nil {
				return *list
			}
			return nil
		},
		SyncRecords: func() {
			a.post(func(a *App) {
				a.agentsView.recordSync.requested = true
				a.syncAgentRecords(true)
			})
		},
		OnActivate: func() {
			a.post(func(a *App) { a.resumeAgentRecordSync() })
		},
		Resume: func(resume aiwindow.Resume) {
			a.post(func(a *App) { a.resumeFromAIWindow(resume) })
		},
		OpenTerminal: func(key string) {
			a.post(func(a *App) { a.openAgentTerminalFromAIWindow(key) })
		},
		// The CLIs need no project: the window resolves, updates and installs them itself.
		CLIs:        aiWindowCLIs{app: a},
		CheckLatest: func() bool { return a.agentVersionCheckOff == nil || !a.agentVersionCheckOff.Load() },
		// A check starts a library server the way an agent Lithe started does, with the login
		// shell's PATH, so it finds the same programs.
		ServerEnvironment: aiWindowServerEnvironment,
		OpenURL:           openURL,
		OpenMarketplace: func() {
			a.post(func(a *App) { a.openSettingsPage(surfaceButton, settingsMarketplace) })
		},
		View: func(view aiwindow.View) {
			a.post(func(a *App) { a.viewFromAIWindow(view) })
		},
		OpenSessionSettings: func() {
			a.post(func(a *App) { a.openSessionSettingsFromAIWindow() })
		},
		Home:   home,
		Now:    a.now,
		Failed: a.aiWindowFailed,
		Record: a.aiWindowRecorded,
		Store:  a.store,
	})
}

// aiWindowServerEnvironment is what a check of a library stdio server adds beneath its own
// variables: the login shell's PATH, when there is one. The shell's other variables may hold
// secrets the server has no need of, so they stay out. A PATH longer than Core takes (32 KiB) is
// left out too: the server then gets the one Core inherited, which starts with the same entries.
func aiWindowServerEnvironment() map[string]string {
	if path := loginenv.Path(); path != "" && len(path) <= 32*1024 {
		return map[string]string{"PATH": path}
	}
	return nil
}

// openAIWindow shows the AI management window on page. The window opens from the queue drained
// in OnWake, as the log window does, because a window cannot open while this one paints.
func (a *App) openAIWindow(page aiwindow.Page) {
	if a.aiWindow == nil {
		return
	}
	a.post(func(a *App) {
		if err := a.openAIWindowNow(page); err != nil {
			a.operationFailed("ai_window_open", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.manageFailed", map[string]string{"error": err.Error()}))
		}
	})
}

// openAIWindowNow opens the AI management window on the window thread.
func (a *App) openAIWindowNow(page aiwindow.Page) error {
	if a.aiWindowOpen != nil {
		if err := a.aiWindowOpen(page); err != nil {
			return err
		}
		a.syncAgentRecords(false)
		return nil
	}
	if a.application == nil {
		return nil
	}
	if err := a.aiWindow.Open(a.application, page); err != nil {
		return err
	}
	a.syncAgentRecords(false)
	return nil
}

// publishAIWindowAgents hands the AI management window the agents this tab configured, with
// their icons on both palettes, and repaints it.
func (a *App) publishAIWindowAgents() {
	if a.aiAgents == nil {
		return
	}
	catalog := a.agentsView.catalog
	list := make([]aiwindow.Agent, 0, len(catalog))
	for _, agent := range catalog {
		light, dark := a.agentIcons(agent.Key())
		entry := aiwindow.Agent{
			Key:       agent.Key(),
			PluginID:  agent.PluginID,
			AgentID:   agent.AgentID,
			Name:      agent.DisplayName,
			Icon:      light,
			DarkIcon:  dark,
			MayResume: agent.MayRun && agent.HasMode("native") && agent.HasForm("conversation"),
			// The Agents page shows what the plugin declares and the user granted, as the catalog
			// holds it; the slice is copied, since the page reads it on its own thread.
			Tool:            agent.Tool,
			Forms:           append([]string(nil), agent.Forms...),
			MayRun:          agent.MayRun,
			MayReadSessions: agent.MayReadSessions,
			ReadsSessions:   agent.ReadsSessions,
			Updatable:       agent.Update != nil,
			// How the CLI updates, whether the plugin can name its newest version and what it
			// offers for a CLI that is missing, as the plugin declares them; the slices are copied
			// for the same reason.
			ChecksLatestVersion: agent.ChecksLatestVersion,
		}
		// The usage features the plugin implements: the allowance cards offer the others too and
		// say the plugin does not support them.
		if agent.Usage != nil {
			entry.Usage = *agent.Usage
		}
		if agent.Update != nil {
			entry.UpdateArguments = append([]string(nil), agent.Update.Arguments...)
		}
		if agent.Install != nil {
			entry.Install = &aiwindow.Install{Installers: append([]string(nil), agent.Install.Installers...), URL: agent.Install.URL}
		}
		list = append(list, entry)
	}
	a.aiAgents.Store(&list)
	if a.aiWindow != nil {
		a.aiWindow.Invalidate()
	}
}

// resumeFromAIWindow resumes a session the AI management window asked for in the tab of its
// folder. A folder no tab shows opens in this window first, as Open Project opens it (here when
// the shown tab has no project, in a new tab otherwise), and the session resumes once the project
// is open. A session with no folder resumes in the project shown.
func (a *App) resumeFromAIWindow(resume aiwindow.Resume) {
	s := a.sessions
	shown := a.shownTab()
	if resume.Cwd == "" {
		if shown.project == nil {
			shown.operationRejected("agents_resume", "no_project")
			shown.notify(i18n.Shared(shown.language(), "desktop.agents.noProject"))
			return
		}
		shown.showMainWindow()
		shown.queueResumePrompt(resume)
		shown.resumeRecorded(shown.project, resume.PluginID, resume.AgentID, resume.SessionID, resume.InEditor)
		return
	}
	if open := s.showing(resume.Cwd); open != nil {
		s.activate(open)
		open.showMainWindow()
		open.queueResumePrompt(resume)
		open.resumeRecorded(open.project, resume.PluginID, resume.AgentID, resume.SessionID, resume.InEditor)
		return
	}
	shown.showMainWindow()
	if info, err := os.Stat(wslpath.ToNative(resume.Cwd)); err != nil || !info.IsDir() {
		// A folder that is gone opens no tab; the viewer the message was typed under keeps it.
		shown.operationRejected("agents_resume", "folder_missing")
		shown.notifyError(shown.text.Errors.FolderMissing(resume.Cwd))
		shown.releaseResumeViewer(resume.PluginID, resume.AgentID, resume.SessionID)
		return
	}
	if shown.project == nil || s == nil {
		shown.pendingResume = pendingAgentResume{resume: resume}
		shown.openProjectHere(resume.Cwd)
		return
	}
	s.openTabWith(resume.Cwd, func(tab *App) { tab.pendingResume = pendingAgentResume{resume: resume} })
}

// viewFromAIWindow shows a recorded session's conversation, at the words a search found in it when
// the window names the hit, in an editor tab of the tab that shows the session's folder, or of the
// tab shown when none does: the History tab lists the sessions of every folder, so a conversation
// does not need its own folder open. Without a project to open the tab in it is refused.
func (a *App) viewFromAIWindow(view aiwindow.View) {
	s, shown := a.sessions, a.shownTab()
	tab := shown
	if view.Session.Cwd != "" {
		if open := s.showing(view.Session.Cwd); open != nil {
			tab = open
			s.activate(open)
		}
	}
	if tab.project == nil {
		shown.operationRejected("agents_view", "no_project")
		shown.notify(i18n.Shared(shown.language(), "desktop.aiWindow.sessions.viewNeedsProject"))
		return
	}
	tab.showMainWindow()
	if view.Hit != nil {
		tab.openHistoryHitInEditor(tab.project, *view.Hit)
		return
	}
	tab.openHistoryInEditor(tab.project, view.Session)
}

// openSessionSettingsFromAIWindow opens the settings page where the user allows an agent's plugin
// to read its sessions, which the Sessions page asks for, in the tab shown.
func (a *App) openSessionSettingsFromAIWindow() {
	shown := a.shownTab()
	shown.openSettingsPage(surfaceButton, settingsAgents)
}

// resumePendingAgent resumes the session the AI management window asked for once project p is
// the project of its folder and the tab has configured its agents. Another project drops it.
func (a *App) resumePendingAgent(p *project) {
	resume := a.pendingResume.resume
	if resume.SessionID == "" || p == nil {
		return
	}
	if !sameProjectRoot(resume.Cwd, p.root) {
		a.pendingResume = pendingAgentResume{}
		return
	}
	if !a.agentsView.configured {
		// applyAgentCatalog tries again.
		return
	}
	a.pendingResume = pendingAgentResume{}
	a.queueResumePrompt(resume)
	a.resumeRecorded(p, resume.PluginID, resume.AgentID, resume.SessionID, resume.InEditor)
}

// publishSharedText hands the log and AI management windows the catalog and the language this
// workbench paints.
func (a *App) publishSharedText() {
	a.shared.text.Store(a.text)
	a.shared.language.Store(uint32(a.language()))
}

// showMainWindow brings the workbench's window in front of the AI management window.
func (a *App) showMainWindow() {
	if a.window != nil {
		a.window.Show()
	}
}

// aiWindowFailed logs a call of the AI management window that failed, from its thread, by the
// operation and the error's code alone. The code stands in for the message too: the window
// hands over no message, because Core's can name a library path or a server.
func (a *App) aiWindowFailed(operation, code string) {
	// The window names Core's codes, and timeout and unknown for the errors that have none.
	domain := "lithe.core"
	if code == "timeout" || code == "unknown" {
		domain = "go"
	}
	a.emitAs("", backgroundFailedLevel, backgroundFailedEvent, map[string]any{"operation": operation, "error": code, "error_code": code, "error_domain": domain})
}

// aiWindowRecorded logs a change the user made in the AI management window, from its thread,
// under an operation of its own, by the window's fixed action id. Which agents and how many
// entries changed Core records in its own agent.library facts.
func (a *App) aiWindowRecorded(action string) {
	a.emitAs(core.NewOperation(), core.LevelInfo, "app.action.performed", map[string]any{"action": action, "surface": string(surfaceButton)})
}
