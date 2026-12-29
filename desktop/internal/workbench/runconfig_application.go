package workbench

import (
	"context"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func (p *project) applicationLauncher(key core.RunTypeKey) *core.ApplicationLauncher {
	kind := p.runConfigs.runTypeKind(key)
	if kind == nil {
		return nil
	}
	return kind.Launcher
}

// A workspace launcher also works immediately after opening a project, with no
// documents in the editor. The existing server can already be starting.
func (a *App) startApplicationLanguage(p *project, launcher core.ApplicationLauncher) {
	if a.project == p && p.remote == nil && p.trust.allowed() && launcher.LanguageID != "" {
		a.startPluginServer(launcher.LanguageID)
	}
}

func (a *App) awaitApplication(ctx context.Context, p *project, key core.RunTypeKey, launcher core.ApplicationLauncher) error {
	if p.remote != nil || !p.trust.allowed() {
		return pluginservice.ErrContextExpired
	}
	if launcher.LanguageID == "" {
		return ctx.Err()
	}
	_, err := a.waitReadyPluginServer(ctx, p, key.PluginID, launcher.LanguageID)
	return err
}

func (a *App) launchApplicationRun(p *project, op *buildOperation, id string, key core.RunTypeKey, launcher core.ApplicationLauncher) {
	a.startApplicationLanguage(p, launcher)
	root, plugins := p.root, a.plugins
	var debug *core.RunLaunchDebug
	if op.debug != nil {
		debug = &op.debug.launch
	}
	a.background(p, 0, func(ctx context.Context) func(*App) {
		bounded, cancel := context.WithTimeout(ctx, min(5*time.Minute, runPreparationTimeout))
		defer cancel()
		prepare, release := op.bind(bounded)
		defer release()
		if err := a.awaitApplication(prepare, p, key, launcher); err != nil {
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		plan, cleanup, err := plugins.PrepareApplication(prepare, root, key, launcher, id, debug)
		if err != nil {
			return func(a *App) { a.finishBuildError(p, op, err) }
		}
		defer cleanup()
		spec, err := a.processRunSpec(prepare, root, plan, false)
		if err == nil {
			err = prepare.Err()
		}
		if err != nil {
			return func(a *App) {
				if errors.Is(err, errRunRuntimeMissing) {
					err = errors.New(i18n.SharedFormat(a.language(), "desktop.runConfig.runtimeUnavailable", map[string]string{"name": plan.Executable.RuntimeVersion}))
				}
				a.finishBuildError(p, op, err)
			}
		}
		if !p.trust.allowed() || !op.beginLaunch() {
			return func(a *App) { a.finishBuildError(p, op, context.Canceled) }
		}
		return a.runDeclaredProcess(ctx, p, op, spec)
	})
}
