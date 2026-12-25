package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

// A project can be closed and reopened at the same path while a sheet is up.
// Recheck the host's original context and generation, not just the path.
func (a *App) checkWorkflowSource(ctx context.Context, p *project, ref pluginservice.ContextRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.project != p || a.closingProject || p.pluginContext != ref {
		return hostError(pluginservice.CodeContextExpired, "The workspace changed during the request.")
	}
	if a.plugins != nil && a.plugins.Contexts != nil {
		current, err := a.plugins.Contexts.Lookup(ref)
		if err != nil || !sameProjectRoot(current.Path, p.root) {
			return hostError(pluginservice.CodeContextExpired, "The workspace is no longer open.")
		}
	}
	return nil
}

// RequestTrust uses the same question and persistence path as the safe-mode banner.
// Only the host knows which project and plugin the request belongs to.
func (w pluginWorkbench) RequestTrust(ctx context.Context, root, caller string) (bool, error) {
	return onWindowAsync(w.app, ctx, func(a *App, finish func(bool, error)) {
		p, err := a.localProjectAt(root)
		if err != nil {
			finish(false, err)
			return
		}
		ref := p.pluginContext
		if err := a.checkWorkflowSource(ctx, p, ref); err != nil {
			finish(false, err)
			return
		}
		if p.trust.allowed() {
			finish(true, nil)
			return
		}
		if p.trust.asking {
			finish(false, hostError(pluginservice.CodeBusy, "A trust decision is already pending."))
			return
		}
		a.raiseWorkflowWindow()
		p.trust.asking = true
		prompt := a.projectTrustPrompt()
		prompt.text = i18n.SharedFormat(a.language(), "desktop.pluginHost.messageFrom", map[string]string{"plugin": caller}) + "\n" + p.root + "\n\n" + prompt.text
		stop := context.AfterFunc(ctx, func() {
			a.post(func(a *App) {
				if prompt.onAnswer != nil {
					a.dropPrompt(prompt)
					prompt.onAnswer(nil)
				}
			})
		})
		prompt.onAnswer = func(choice *int) {
			stop()
			prompt.onAnswer = nil
			if err := a.checkWorkflowSource(ctx, p, ref); err != nil || choice == nil || *choice != 1 {
				p.trust.asking = false
				finish(false, err)
				return
			}
			a.trustOpenProject(p, func(trusted bool) {
				p.trust.asking = false
				finish(trusted, nil)
			})
		}
		a.prompts.queue = append(a.prompts.queue, prompt)
	})
}

// OpenFolder never treats a path as a user gesture. A picker selection is itself
// a gesture; a path from a backend must first be shown in full and confirmed.
func (w pluginWorkbench) OpenFolder(ctx context.Context, root, caller, path string) (bool, error) {
	var source *project
	var ref pluginservice.ContextRef
	prompt, err := onWindow(w.app, ctx, func(a *App) (*pluginPrompt, error) {
		p, err := a.localProjectAt(root)
		if err != nil {
			return nil, err
		}
		source, ref = p, p.pluginContext
		if err := a.checkWorkflowSource(ctx, source, ref); err != nil {
			return nil, err
		}
		a.raiseWorkflowWindow()
		language := a.language()
		return &pluginPrompt{
			title: i18n.SharedFormat(language, "desktop.pluginHost.messageFrom", map[string]string{"plugin": caller}),
			text:  path, mono: true,
			actions: []string{i18n.Shared(language, "desktop.projectOpen.cancel"), i18n.Shared(language, "native.openProject")},
		}, nil
	})
	if err != nil {
		return false, err
	}
	if path == "" {
		path, err = app.OpenDirectory(app.OpenDirectoryOptions{Title: prompt.title + " — " + prompt.actions[1]})
		if errors.Is(err, app.ErrCanceled) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	} else {
		choice, err := w.app.askUser(ctx, prompt)
		if err != nil || choice == nil || *choice != 1 {
			return false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !filepath.IsAbs(path) {
		return false, hostError(pluginservice.CodeInvalidParams, "An absolute local folder is required.")
	}
	path = filepath.Clean(path)
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return false, hostError(pluginservice.CodeNotFound, "The selected folder is unavailable.")
	}
	return onWindowAsync(w.app, ctx, func(a *App, finish func(bool, error)) {
		if err := a.checkWorkflowSource(ctx, source, ref); err != nil {
			finish(false, err)
			return
		}
		s := a.sessions
		if s == nil || s.closing || a.closingProject || a.documentOnly {
			finish(false, hostError(pluginservice.CodeUnavailable, "The workspace cannot open another project."))
			return
		}
		if open := s.showing(path); open != nil {
			if open.closingProject || open.project.remote != nil {
				finish(false, hostError(pluginservice.CodeUnavailable, "The destination is unavailable."))
				return
			}
			open.raiseWorkflowWindow()
			finish(true, nil)
			return
		}
		for _, tab := range s.list {
			if tab.openingRoot != "" && sameProjectRoot(path, tab.openingRoot) {
				finish(false, hostError(pluginservice.CodeBusy, "The folder is already opening."))
				return
			}
		}
		// Keep the source project and its unsaved work intact. The new tab runs
		// the ordinary project-open trust checks with no inherited decision.
		s.openTabWith(path, func(tab *App) {
			if s.pluginOpens == nil {
				s.pluginOpens = make(map[*App]*pluginFolderOpen)
			}
			opening := &pluginFolderOpen{ctx: ctx, path: path, finish: finish}
			s.pluginOpens[tab] = opening
			opening.stop = context.AfterFunc(ctx, func() {
				a.post(func(*App) {
					if s.pluginOpens[tab] == opening && opening.prompt != nil {
						tab.dropPrompt(opening.prompt)
						opening.prompt.onAnswer(nil)
					}
				})
			})
		})
	})
}

// pluginFolderOpen belongs to the window thread until the tab opens or leaves.
type pluginFolderOpen struct {
	ctx    context.Context
	path   string
	prompt *pluginPrompt
	stop   func() bool
	finish func(bool, error)
}

func (s *windowSessions) finishPluginOpen(tab *App, opened bool) {
	if request := s.pluginOpens[tab]; request != nil {
		delete(s.pluginOpens, tab)
		request.stop()
		request.finish(opened && sameProjectRoot(request.path, tab.project.root), request.ctx.Err())
	}
}
