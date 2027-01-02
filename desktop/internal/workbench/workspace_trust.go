package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Workspace trust follows IntelliJ IDEA's trusted projects. Before a folder Lithe has no
// decision for opens, the user is asked to trust it, to preview it in safe mode or not to open
// it; trusting may cover every project of the parent folder. The decision is machine-local,
// kept by Core in the toolchain catalog of the preference directory (toolchains/global.json),
// never in the project. In safe mode the project's code is not run (#2208):
//   - models are not loaded, and Core refuses the plans that would run the build tool, a wrapper
//     or a build extension (plugin.build.untrustedWorkspace);
//   - Core plans no language server, build provider process or version control provider that
//     may run the project's code (plugin.launch.untrustedWorkspace); a language server whose
//     plugin declares it runs none still starts;
//   - no Git runs, since the repository's configuration can name programs Git runs: the window
//     reads no status, and Core refuses any Git of the project's requests
//     (git_untrusted_workspace, core.WithProjectCodeAllowed).
//
// A run, build, test or reload the user asks for first asks to trust the project; the notice
// above the editor, the Git and version control windows and the language server status offer
// it too. Trusting the project loads and starts what safe mode left out (applyProjectTrust).
//
// A remote workspace is trusted the same way, but its decision is Core's record for the
// connection and the host folder (remote_trust.go, remoteconn.ReadTrust), not the catalog's for
// its placeholder. Trusted, its Git runs on the host (remote_git.go); the features that would run
// the host's project on this computer stay off whatever its trust.

// workspaceTrustTimeout bounds reading or saving a trust decision: a Core call and a look at
// the workspace folder.
const workspaceTrustTimeout = 10 * time.Second

// projectTrust is the trust of an open project.
type projectTrust struct {
	// codeAllowed tells the plans built on background goroutines whether the project's code may
	// run (BuildPlanRequest.ProjectCodeAllowed and the like).
	codeAllowed atomic.Bool
	// revision distinguishes status reads across a change in trust on the same session.
	revision uint64
	// asking is set while the question to trust the project is shown, so a second action does
	// not queue a second question.
	asking bool
}

// allowed reports whether the project's code may run; any goroutine may ask.
func (t *projectTrust) allowed() bool { return t.codeAllowed.Load() }

// safeMode reports whether p is open without trust.
func (p *project) safeMode() bool { return p != nil && !p.standalone && !p.trust.allowed() }

// openProjectByTrust opens the folder at root once its trust is known. A trusted folder opens at
// once; one the user previewed in safe mode before opens in safe mode; for one with no
// decision the user is asked first, and "Don't Open" leaves the open project as it was. A
// decision that cannot be read opens the folder in safe mode, from where it can be trusted.
func (a *App) openProjectByTrust(root string) {
	if a.trustEveryWorkspace {
		a.openProjectWithTrust(root, true)
		return
	}
	kernel, globalRoot := a.kernel, a.globalToolchainRoot()
	a.background(nil, workspaceTrustTimeout, func(ctx context.Context) func(*App) {
		trust, err := toolchain.ReadWorkspaceTrust(ctx, kernel, globalRoot, root)
		return func(a *App) {
			switch {
			case err != nil:
				a.backgroundFailed("workspace_trust_read", err)
				a.openProjectWithTrust(root, false)
			case trust.State == core.WorkspaceTrusted:
				a.openProjectWithTrust(root, true)
			case trust.State == core.WorkspaceDistrusted:
				a.openProjectWithTrust(root, false)
			default:
				a.askToOpenUntrusted(trust)
			}
		}
	})
}

// askToOpenUntrusted asks before a folder with no trust decision opens: "Trust and Open
// Project", as IDEA asks. The parent folder is offered when Core may trust it as a location.
func (a *App) askToOpenUntrusted(trust toolchain.WorkspaceTrust) {
	language := a.language()
	prompt := &pluginPrompt{
		title: i18n.SharedFormat(language, "desktop.trust.openTitle", map[string]string{"project": filepath.Base(trust.Root)}),
		text:  i18n.Shared(language, "desktop.trust.openText"),
		actions: []string{
			i18n.Shared(language, "desktop.trust.dontOpen"),
			i18n.Shared(language, "desktop.trust.previewSafeMode"),
			i18n.Shared(language, "desktop.trust.trustProject"),
		},
	}
	if trust.OfferedLocation != nil {
		home, _ := os.UserHomeDir()
		folder := *trust.OfferedLocation
		short := trustFolderLabel(folder, home)
		prompt.check = i18n.SharedFormat(language, "desktop.trust.location", map[string]string{"folder": short})
		if short != welcomeShorten(filepath.FromSlash(folder), home) {
			prompt.checkFull = i18n.SharedFormat(language, "desktop.trust.location", map[string]string{"folder": filepath.FromSlash(folder)})
		}
	}
	var opening *pluginFolderOpen
	if a.sessions != nil {
		opening = a.sessions.pluginOpens[a]
	}
	if opening != nil {
		opening.prompt = prompt
	}
	prompt.onAnswer = func(choice *int) {
		if opening != nil {
			opening.prompt = nil
			if opening.ctx.Err() != nil {
				choice = nil
			}
		}
		if choice == nil || *choice == 0 {
			a.openingRoot = ""
			// A project tab made to open the folder has nothing to show without it.
			if a.project == nil {
				a.sessions.leave(a)
			}
			if a.sessions != nil && !a.sessions.closing {
				a.sessions.saveWorkspaceSession()
				a.sessions.settleRestoredFocus()
			}
			return
		}
		trusted := *choice == 2
		a.saveWorkspaceTrust(trust, trusted, trusted && prompt.checked, func(saved bool) {
			a.openProjectWithTrust(trust.Root, trusted && saved)
		})
	}
	if opening != nil && opening.ctx.Err() != nil {
		prompt.onAnswer(nil)
		return
	}
	a.prompts.queue = append(a.prompts.queue, prompt)
	if a.sessions != nil {
		a.sessions.settleRestoredFocus()
	}
}

// trustFolderMaxRunes bounds the displayed path excerpt, not the label's rendered width.
const trustFolderMaxRunes = 48

// trustFolderLabel is how the checkbox names folder: under home as "~" plus the rest, as IDEA
// writes it, and a longer one with its middle left out, so its start and its own name stay.
func trustFolderLabel(folder, home string) string {
	label := []rune(welcomeShorten(filepath.FromSlash(folder), home))
	if len(label) <= trustFolderMaxRunes {
		return string(label)
	}
	head := trustFolderMaxRunes / 3
	tail := trustFolderMaxRunes - head - 1
	return string(label[:head]) + "…" + string(label[len(label)-tail:])
}

// saveWorkspaceTrust records the user's decision and calls done with whether it was kept. A
// decision that cannot be saved is told and logged; the caller then treats the workspace as
// not trusted, since nothing on disk says it is.
func (a *App) saveWorkspaceTrust(trust toolchain.WorkspaceTrust, trusted, location bool, done func(saved bool)) {
	kernel := a.kernel
	if trusted {
		a.performed("workspace.trust.grant", surfaceButton)
	} else {
		a.performed("workspace.trust.distrust", surfaceButton)
	}
	a.background(nil, workspaceTrustTimeout, func(ctx context.Context) func(*App) {
		_, err := trust.Save(ctx, kernel, trusted, location)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("workspace_trust_save", err)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.trust.saveFailed", map[string]string{"reason": err.Error()}))
			}
			done(err == nil)
		}
	})
}

// requireProjectTrust runs proceed at once in a trusted project. In safe mode it first asks
// to trust the project ("Trust Project" or "Stay in Safe Mode"); proceed runs once the trust
// is saved, and not at all when the user stays in safe mode.
func (a *App) requireProjectTrust(p *project, proceed func()) {
	if p == nil {
		return
	}
	if !p.safeMode() {
		proceed()
		return
	}
	a.askToTrustProject(p, proceed)
}

// askToTrustProject asks to trust the open project p in safe mode, from the notice above the
// editor or before an action that runs project code; then, when set, it runs proceed.
func (a *App) askToTrustProject(p *project, proceed func()) {
	if p.trust.asking || a.remoteTrustUnreachable(p) {
		return
	}
	p.trust.asking = true
	prompt := a.projectTrustPrompt()
	prompt.onAnswer = func(choice *int) {
		p.trust.asking = false
		if choice == nil || *choice != 1 || a.project != p {
			return
		}
		if p.remote != nil {
			a.trustRemoteProject(p, proceed)
			return
		}
		a.trustOpenProject(p, func(trusted bool) {
			if trusted && proceed != nil {
				proceed()
			}
		})
	}
	a.prompts.queue = append(a.prompts.queue, prompt)
}

// projectTrustPrompt is the host's question, never supplied by a plugin.
func (a *App) projectTrustPrompt() *pluginPrompt {
	language := a.language()
	return &pluginPrompt{
		title: i18n.Shared(language, "desktop.trust.title"),
		text:  i18n.Shared(language, "desktop.trust.actionText"),
		actions: []string{
			i18n.Shared(language, "desktop.trust.stayInSafeMode"),
			i18n.Shared(language, "desktop.trust.trustProject"),
		},
	}
}

// trustOpenProject saves a confirmed local decision, reporting failure as well as success.
func (a *App) trustOpenProject(p *project, done func(bool)) {
	kernel, globalRoot, root := a.kernel, a.globalToolchainRoot(), p.root
	a.background(p, workspaceTrustTimeout, func(ctx context.Context) func(*App) {
		trust, err := toolchain.ReadWorkspaceTrust(ctx, kernel, globalRoot, root)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("workspace_trust_read", err)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.trust.saveFailed", map[string]string{"reason": err.Error()}))
				done(false)
				return
			}
			a.saveWorkspaceTrust(trust, true, false, func(saved bool) {
				if saved && a.project == p {
					a.applyProjectTrust(p, true)
				}
				done(saved && a.project == p && p.trust.allowed())
			})
		}
	})
}

// reloadProjectTrust reads the trust of the open project again, after the settings window
// changed it, and applies it.
func (a *App) reloadProjectTrust(p *project) {
	if p != nil && p.remote != nil {
		a.reloadRemoteTrust(p)
		return
	}
	if p == nil || a.trustEveryWorkspace {
		return
	}
	kernel, globalRoot, root := a.kernel, a.globalToolchainRoot(), p.root
	a.background(p, workspaceTrustTimeout, func(ctx context.Context) func(*App) {
		trust, err := toolchain.ReadWorkspaceTrust(ctx, kernel, globalRoot, root)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("workspace_trust_read", err)
				return
			}
			if a.project == p {
				a.applyProjectTrust(p, trust.State == core.WorkspaceTrusted)
			}
		}
	})
}

// applyProjectTrust makes trusted the trust of p. Leaving safe mode loads what safe mode left
// out: Git and the version control provider, the models, and through them the run
// configurations of the title bar, and the language servers Core planned none for or that
// failed for want of the workspace's tools. Entering it again stops Git at once, both the status
// and the watch of the repository's metadata; the language servers already running keep running
// until the project closes.
func (a *App) applyProjectTrust(p *project, trusted bool) {
	was := p.trust.allowed()
	p.trust.codeAllowed.Store(trusted)
	if trusted == was {
		return
	}
	p.trust.revision++
	if a.project == p && a.plugins != nil && a.plugins.Contexts != nil {
		a.plugins.Contexts.SetTrusted(p.root, trusted)
		a.refreshServerTrust(p, trusted)
	}
	p.build.savedMarkerStamps = nil
	p.build.watchMarkerStamps = nil
	if a.project == p {
		a.publishBuildNativeConfigs(p)
	}
	if !trusted {
		a.cancelBuildBackendActivation(p)
		a.clearFileGitMenu()
		a.clearFileVcsMenu()
		a.closeVcsAnnotates(p)
		a.clearVcsGutters(p)
		a.closeVcsConsoleFind(p)
		p.comparePicker.close()
		a.closeGitObservation(p)
		a.closeVcsObservation(p)
		// The working copies may change while watches are suspended. Invalidate
		// unfinished detection and reads before another trusted session starts.
		p.vcs.generation++
		p.vcs.detected, p.vcs.detecting, p.vcs.redetectPending = false, false, false
		p.vcs.replaceDetection(a.vcsWindowsShown(), core.VcsDetection{})
		p.nested.invalidateDiscovery()
		a.loadGit(p)
		return
	}
	a.loadGit(p)
	a.startGitObservation(p)
	a.armAutoFetch(p)
	a.publishAutoFetchRepos()
	a.publishBranchProtectionRepos()
	a.loadNestedRepos(p)
	if p.remote != nil {
		// A remote workspace's Git runs on its host; its build tools and language servers do not
		// run yet, so trusting it starts nothing else.
		return
	}
	a.scheduleVcsRedetect(p)
	for index := range p.build.instances {
		instance := &p.build.instances[index]
		if instance.modelUntrusted {
			instance.modelUntrusted, instance.modelStopped, instance.modelError = false, false, ""
		}
	}
	a.loadTitleRunConfigs(p)
	a.activatePluginBuildBackends(p)
	a.retryFailedPluginServers()
}

// skipUntrustedModel keeps the model of instance unloaded in safe mode, since loading it runs
// the build tool. The Build window says so in place of the model, and a reload asks to trust.
func (a *App) skipUntrustedModel(instance *buildInstance) {
	instance.modelUntrusted, instance.modelStopped = true, true
	instance.modelError = i18n.Shared(a.language(), "desktop.trust.modelSafeMode")
}

// safeModePanel declares what a tool window shows in safe mode in place of what it would read by
// running project code: message, and the button that asks to trust the project.
func (a *App) safeModePanel(p *project, message string) {
	ui.Column().Fill().Center().Gap(8).PadX(shellContentPad).Children(func() {
		ui.Paragraph(message, 3).FillWidth().TextCenter().Color(a.colors.Subtle)
		ui.Key("trust")
		if ui.Button(i18n.Shared(a.language(), "desktop.trust.bannerLink")).Ghost().Disabled(p.trust.asking).Clicked() {
			ui.After(func() { a.askToTrustProject(p, nil) })
		}
	})
}

// remoteLocalOnlyPanel declares what a tool window that reads or runs the project on this
// computer shows in a remote workspace: that it does not work there yet. Trust does not change
// it, so it has no button.
func (a *App) remoteLocalOnlyPanel() {
	ui.Column().Fill().Center().PadX(shellContentPad).Children(func() {
		ui.Paragraph(i18n.Shared(a.language(), "desktop.remote.workspace.localOnly"), 3).FillWidth().TextCenter().Color(a.colors.Subtle)
	})
}

// safeModeNotice declares the notice above the editor of a project in safe mode, with the link
// that asks to trust it, as IDEA's editor notification does. A remote workspace's notice also
// stands over its empty editor: in safe mode it says so, with the link, and trusted it says what
// works in a remote workspace, with none.
func (a *App) safeModeNotice(p *project) {
	background, border, foreground := gfx.RGB24(0xFFF6E9), gfx.RGB24(0xF4CD9A), gfx.RGB24(0x000000)
	if a.colors.Dark {
		background, border, foreground = gfx.RGB24(0x44321D), gfx.RGB24(0x694820), gfx.RGB24(0xD1D3D9)
	}
	language := a.language()
	ui.Column().FillWidth().Shrink(0).Background(background).Children(func() {
		ui.Part("top")
		ui.Row().FillWidth().Height(1).Shrink(0).Background(border)
		ui.Row().FillWidth().Gap(conflictGap).PadX(conflictPadX).PadY(conflictPadY).Items(ui.Center).Children(func() {
			ui.Icon(icons.BannerWarning).Size(conflictIcon, conflictIcon).Shrink(0).Color(gfx.RGB24(0xFFFFFF))
			text, link := i18n.Shared(language, "desktop.trust.banner"), true
			switch {
			case p.remote != nil && p.safeMode():
				text = i18n.Shared(language, "desktop.remote.workspace.safeBanner")
			case p.remote != nil:
				text, link = i18n.Shared(language, "desktop.remote.workspace.banner"), false
			}
			ui.Paragraph(text, conflictMaxRows).FontSize(13).Color(foreground).Grow(1).Shrink(1)
			if link {
				ui.Key("trust")
				if ui.Button(i18n.Shared(language, "desktop.trust.bannerLink")).Link().Disabled(p.trust.asking).Clicked() {
					ui.After(func() { a.askToTrustProject(p, nil) })
				}
			}
		})
		ui.Part("bottom")
		ui.Row().FillWidth().Height(1).Shrink(0).Background(border)
	})
}
